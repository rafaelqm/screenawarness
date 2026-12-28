package main

import (
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"tempodetela/core"
)

var (
	gdi32 = windows.NewLazySystemDLL("gdi32.dll")

	pRegisterClassExW  = user32.NewProc("RegisterClassExW")
	pCreateWindowExW   = user32.NewProc("CreateWindowExW")
	pDestroyWindow     = user32.NewProc("DestroyWindow")
	pDefWindowProcW    = user32.NewProc("DefWindowProcW")
	pGetMessageW       = user32.NewProc("GetMessageW")
	pTranslateMessage  = user32.NewProc("TranslateMessage")
	pDispatchMessageW  = user32.NewProc("DispatchMessageW")
	pPostQuitMessage   = user32.NewProc("PostQuitMessage")
	pShowWindow        = user32.NewProc("ShowWindow")
	pSetWindowPos      = user32.NewProc("SetWindowPos")
	pSetTimer          = user32.NewProc("SetTimer")
	pBeginPaint        = user32.NewProc("BeginPaint")
	pEndPaint          = user32.NewProc("EndPaint")
	pFillRect          = user32.NewProc("FillRect")
	pDrawTextW         = user32.NewProc("DrawTextW")
	pMessageBeep       = user32.NewProc("MessageBeep")
	pLoadCursorW       = user32.NewProc("LoadCursorW")
	pMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW   = user32.NewProc("GetMonitorInfoW")
	pGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	pCreateSolidBrush  = gdi32.NewProc("CreateSolidBrush")
	pCreateFontW       = gdi32.NewProc("CreateFontW")
	pSelectObject      = gdi32.NewProc("SelectObject")
	pDeleteObject      = gdi32.NewProc("DeleteObject")
	pSetTextColor      = gdi32.NewProc("SetTextColor")
	pSetBkMode         = gdi32.NewProc("SetBkMode")
	pRoundRect         = gdi32.NewProc("RoundRect")
	pGetStockObject    = gdi32.NewProc("GetStockObject")
)

type rect struct{ left, top, right, bottom int32 }

func (r rect) contains(x, y int32) bool {
	return x >= r.left && x < r.right && y >= r.top && y < r.bottom
}

type wndClass struct {
	size, style               uint32
	proc                      uintptr
	clsExtra, wndExtra        int32
	instance, icon, cursor, b uintptr
	menu, name                *uint16
	iconSm                    uintptr
}

type message struct {
	hwnd           uintptr
	msg            uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type paintStruct struct {
	hdc       uintptr
	erase     int32
	paint     rect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}

// Estado do aviso na tela. Só a thread de avisos o usa.
var popup struct {
	notice  core.Notice
	scale   float64
	button  rect
	seconds int
}

const (
	popupW, popupH = 480, 210
	colorCard      = 0xFFFFFF
	colorBorder    = 0xC8C8C8
	colorInk       = 0x191919
	colorText      = 0x555555
	colorSoon      = 0x15B3FB // COLORREF é 0x00BBGGRR
	colorOver      = 0x3D3CDC
	colorButton    = 0xE07D25
)

// startPopups cria a thread que mostra os avisos, um por vez.
func startPopups() chan<- core.Notice {
	ch := make(chan core.Notice, 4)
	go func() {
		runtime.LockOSThread()
		class, _ := windows.UTF16PtrFromString("TempoDeTelaAviso")
		cursor, _, _ := pLoadCursorW.Call(0, 32512)
		wc := wndClass{proc: windows.NewCallback(popupProc), name: class, cursor: cursor}
		wc.size = uint32(unsafe.Sizeof(wc))
		if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			log.Print("aviso: ", err)
			return
		}
		for n := range ch {
			showPopup(class, n)
		}
	}()
	return ch
}

func showPopup(class *uint16, n core.Notice) {
	const (
		exStyle       = 0x8 | 0x80 | 0x08000000 // sempre visível, fora da barra, sem roubar o foco
		wsPopup       = 0x80000000
		nearest       = 2
		showNoFocus   = 8
		noActivate    = 0x10
		topmost       = ^uintptr(0)
		beepWarning   = 0x30
		timerInterval = 1000
	)
	mon, _, _ := pMonitorFromWindow.Call(uintptr(windows.GetForegroundWindow()), nearest)
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))

	title, _ := windows.UTF16PtrFromString("Tempo de Tela")
	hwnd, _, err := pCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		wsPopup, uintptr(mi.work.left), uintptr(mi.work.top), popupW, popupH, 0, 0, 0, 0)
	if hwnd == 0 {
		log.Print("aviso: ", err)
		return
	}
	popup.notice, popup.scale, popup.seconds = n, 1, 0
	if pGetDpiForWindow.Find() == nil {
		if dpi, _, _ := pGetDpiForWindow.Call(hwnd); dpi != 0 {
			popup.scale = float64(dpi) / 96
		}
	}
	w, h := px(popupW), px(popupH)
	popup.button = rect{w - px(170), h - px(60), w - px(24), h - px(20)}
	x := (mi.work.left + mi.work.right - w) / 2
	pSetWindowPos.Call(hwnd, topmost, uintptr(x), uintptr(mi.work.top+px(40)), uintptr(w), uintptr(h), noActivate)
	pShowWindow.Call(hwnd, showNoFocus)
	pMessageBeep.Call(beepWarning)
	pSetTimer.Call(hwnd, 1, timerInterval, 0)

	var m message
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func px(v int) int32 { return int32(float64(v) * popup.scale) }

func popupProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	const (
		wmDestroy, wmPaint, wmTimer, wmLButtonUp = 0x2, 0xF, 0x113, 0x202
		wmMouseActivate, maNoActivate            = 0x21, 3
		topmost                                  = ^uintptr(0)
		noMoveSizeActivate                       = 0x1 | 0x2 | 0x10
	)
	switch msg {
	case wmMouseActivate:
		return maNoActivate
	case wmPaint:
		paintPopup(hwnd)
		return 0
	case wmTimer:
		// Jogos em janela sem borda também se põem na frente; o aviso volta ao topo.
		pSetWindowPos.Call(hwnd, topmost, 0, 0, 0, 0, noMoveSizeActivate)
		popup.seconds++
		// Fecha sozinho: em alguns jogos não dá para tirar o mouse do jogo.
		if limit := map[bool]int{false: 20, true: 60}[popup.notice.Over]; popup.seconds >= limit {
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmLButtonUp:
		if popup.button.contains(int32(int16(lParam)), int32(int16(lParam>>16))) {
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func paintPopup(hwnd uintptr) {
	const (
		wordBreak, centerLine = 0x10, 0x1 | 0x4 | 0x20
		transparent, nullPen  = 1, 8
	)
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	pSetBkMode.Call(hdc, transparent)

	fill := func(r rect, color uintptr) {
		b, _, _ := pCreateSolidBrush.Call(color)
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), b)
		pDeleteObject.Call(b)
	}
	text := func(s string, r rect, size, weight int, color, flags uintptr) {
		face, _ := windows.UTF16PtrFromString("Segoe UI")
		font, _, _ := pCreateFontW.Call(uintptr(-px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0,
			uintptr(unsafe.Pointer(face)))
		old, _, _ := pSelectObject.Call(hdc, font)
		pSetTextColor.Call(hdc, color)
		u := windows.StringToUTF16(s)
		pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), flags)
		pSelectObject.Call(hdc, old)
		pDeleteObject.Call(font)
	}

	w, h := px(popupW), px(popupH)
	accent := uintptr(colorSoon)
	if popup.notice.Over {
		accent = colorOver
	}
	fill(rect{0, 0, w, h}, colorBorder)
	fill(rect{1, 1, w - 1, h - 1}, colorCard)
	fill(rect{0, 0, w, px(8)}, accent)
	text(popup.notice.Title, rect{px(24), px(24), w - px(24), px(60)}, 24, 600, colorInk, 0)
	text(popup.notice.Text, rect{px(24), px(66), w - px(24), h - px(64)}, 17, 400, colorText, wordBreak)

	b, _, _ := pCreateSolidBrush.Call(colorButton)
	pen, _, _ := pGetStockObject.Call(nullPen)
	oldB, _, _ := pSelectObject.Call(hdc, b)
	oldP, _, _ := pSelectObject.Call(hdc, pen)
	r := popup.button
	pRoundRect.Call(hdc, uintptr(r.left), uintptr(r.top), uintptr(r.right), uintptr(r.bottom), uintptr(px(10)), uintptr(px(10)))
	pSelectObject.Call(hdc, oldP)
	pSelectObject.Call(hdc, oldB)
	pDeleteObject.Call(b)
	text("OK, entendi", r, 16, 600, colorCard, centerLine)
}
