package main

import (
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tempodetela/core"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	xinput   = windows.NewLazySystemDLL("xinput1_4.dll")

	pGetWindowTextW       = user32.NewProc("GetWindowTextW")
	pGetLastInputInfo     = user32.NewProc("GetLastInputInfo")
	pGetTickCount         = kernel32.NewProc("GetTickCount")
	pUserNotifState       = shell32.NewProc("SHQueryUserNotificationState")
	pXInputGetState       = xinput.NewProc("XInputGetState")
	enumChildrenCallback  = windows.NewCallback(findOtherProcess)
	notificationFullState = map[uint32]bool{2: true, 3: true, 4: true} // tela cheia, D3D, apresentação
)

type sampler struct {
	names       map[string]string // caminho -> descrição do executável
	lastPad     time.Time
	padPresent  [4]bool
	nextPadScan time.Time
}

func newSampler() *sampler { return &sampler{names: map[string]string{}} }

// sample devolve o app em uso agora, ou nil se ninguém está usando o computador.
func (s *sampler) sample(now time.Time) *core.Detected {
	s.readPads(now)
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return nil
	}
	limit := idleLimit
	var state uint32
	if r, _, _ := pUserNotifState.Call(uintptr(unsafe.Pointer(&state))); r == 0 && notificationFullState[state] {
		limit = idleLimitFullscreen
	}
	if idle() > limit && now.Sub(s.lastPad) > limit {
		return nil
	}

	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 {
		return nil
	}
	path := processPath(pid)
	if equalBase(path, "ApplicationFrameHost.exe") {
		// Apps da Microsoft Store ficam dentro de uma janela de outro processo.
		search := childSearch{frame: pid}
		windows.EnumChildWindows(hwnd, enumChildrenCallback, unsafe.Pointer(&search))
		if search.found == 0 {
			return nil
		}
		path = processPath(search.found)
	}
	if path == "" {
		return nil
	}
	desc, ok := s.names[path]
	if !ok {
		desc = fileDescription(path)
		s.names[path] = desc
	}
	return core.Detect(path, windowText(hwnd), desc)
}

type childSearch struct{ frame, found uint32 }

func findOtherProcess(hwnd windows.HWND, search *childSearch) uintptr {
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(hwnd, &pid)
	if pid != 0 && pid != search.frame {
		search.found = pid
		return 0
	}
	return 1
}

func equalBase(path, name string) bool {
	return strings.EqualFold(filepath.Base(path), name)
}

func processPath(pid uint32) string {
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
		defer windows.CloseHandle(h)
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
			return windows.UTF16ToString(buf[:n])
		}
	}
	// Alguns jogos com antitrapaça recusam a consulta; a lista de processos
	// ainda informa o nome do executável.
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == pid {
			return windows.UTF16ToString(e.ExeFile[:])
		}
	}
	return ""
}

func windowText(hwnd windows.HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := pGetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func fileDescription(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	info := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&info[0])) != nil {
		return ""
	}
	var langs *[2]uint16
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&info[0]), `\VarFileInfo\Translation`,
		unsafe.Pointer(&langs), &n) != nil || n < 4 {
		return ""
	}
	var text *uint16
	if windows.VerQueryValue(unsafe.Pointer(&info[0]),
		`\StringFileInfo\`+hex4(langs[0])+hex4(langs[1])+`\FileDescription`,
		unsafe.Pointer(&text), &n) != nil || n == 0 {
		return ""
	}
	return windows.UTF16PtrToString(text)
}

func hex4(v uint16) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>12], digits[v>>8&15], digits[v>>4&15], digits[v&15]})
}

func idle() time.Duration {
	info := struct{ size, tick uint32 }{size: 8}
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	now, _, _ := pGetTickCount.Call()
	// A subtração em 32 bits continua certa quando o contador dá a volta (49 dias).
	return time.Duration(uint32(now)-info.tick) * time.Millisecond
}

type gamepadState struct {
	packet         uint32
	buttons        uint16
	leftT, rightT  uint8
	lx, ly, rx, ry int16
}

// readPads trata o controle de Xbox como atividade: o Windows não o inclui na
// contagem de ociosidade. A folga ignora o ruído de um controle parado.
func (s *sampler) readPads(now time.Time) {
	if pXInputGetState.Find() != nil {
		return
	}
	scan := now.After(s.nextPadScan) // consultar controle ausente é lento
	if scan {
		s.nextPadScan = now.Add(10 * time.Second)
	}
	for i := range s.padPresent {
		if !s.padPresent[i] && !scan {
			continue
		}
		var g gamepadState
		r, _, _ := pXInputGetState.Call(uintptr(i), uintptr(unsafe.Pointer(&g)))
		s.padPresent[i] = r == 0
		if r != 0 {
			continue
		}
		moved := func(v int16) bool { return v > 9000 || v < -9000 }
		if g.buttons != 0 || g.leftT > 30 || g.rightT > 30 ||
			moved(g.lx) || moved(g.ly) || moved(g.rx) || moved(g.ry) {
			s.lastPad = now
		}
	}
}
