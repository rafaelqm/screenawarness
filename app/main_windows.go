// Tempo de Tela: conta o tempo de uso dos apps e avisa quando o limite passa.
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"tempodetela/core"
)

//go:embed web
var webFiles embed.FS

// Servidor usado quando não há servidor.json ao lado do programa.
//
//go:embed servidor-padrao.json
var defaultServer []byte

//go:embed icone.ico
var icon []byte

const (
	saveEvery = 15 * time.Second
	// Sem teclado, mouse ou controle por este tempo, a contagem para.
	idleLimit = 5 * time.Minute
	// Em tela cheia pode ser um vídeo ou um controle que o Windows não informa.
	idleLimitFullscreen = 30 * time.Minute
)

func main() {
	background := slices.Contains(os.Args[1:], "--background")
	dir := dataDir()
	urlFile := filepath.Join(dir, "endereco.txt")

	name, _ := windows.UTF16PtrFromString(`Local\TempoDeTela`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		// Já está rodando: só mostra o relatório.
		if !background {
			if u, err := os.ReadFile(urlFile); err == nil {
				openURL(string(u))
			}
		}
		return
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		fatal("Não foi possível criar a pasta de dados: " + err.Error())
	}
	if f, err := os.OpenFile(filepath.Join(dir, "erros.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
		log.SetOutput(f)
	}
	tracker, err := core.Open(filepath.Join(dir, "dados.json"))
	if err != nil {
		log.Print("dados: ", err)
	}

	files, err := fs.Sub(webFiles, "web")
	if err != nil {
		fatal(err.Error())
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal("Não foi possível abrir a página local: " + err.Error())
	}
	key := rand.Text()
	go func() { log.Print(http.Serve(ln, core.Handler(tracker, files, key, readPreset()))) }()
	page := "http://" + ln.Addr().String() + "/#k=" + key
	if err := os.WriteFile(urlFile, []byte(page), 0o600); err != nil {
		log.Print("endereço: ", err)
	}

	go tracker.RunSync(context.Background())
	popups := startPopups()
	go watch(tracker, popups)
	if !background {
		openURL(page)
	}

	systray.Run(func() {
		systray.SetIcon(icon)
		systray.SetTooltip("Tempo de Tela")
		open := systray.AddMenuItem("Ver meu tempo de hoje", "")
		config := systray.AddMenuItem("Configurações (pais)", "")
		systray.SetOnTapped(func() { openURL(page) })
		go func() {
			for {
				select {
				case <-open.ClickedCh:
					openURL(page)
				case <-config.ClickedCh:
					openURL(page + "&config=1")
				}
			}
		}()
		go func() {
			for {
				systray.SetTooltip(tracker.Summary(time.Now()))
				time.Sleep(20 * time.Second)
			}
		}()
	}, func() {
		if err := tracker.Save(); err != nil {
			log.Print("salvar: ", err)
		}
	})
}

func watch(t *core.Tracker, popups chan<- core.Notice) {
	s := newSampler()
	last, lastSave := time.Now(), time.Now()
	for range time.Tick(time.Second) {
		now := time.Now()
		dt := now.Sub(last)
		last = now
		if n := t.Tick(now, dt, s.sample(now)); n != nil {
			select {
			case popups <- *n:
			default: // já há avisos na fila
			}
		}
		if now.Sub(lastSave) >= saveEvery {
			lastSave = now
			if err := t.Save(); err != nil {
				log.Print("salvar: ", err)
			}
		}
	}
}

func dataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, "TempoDeTela")
}

func readPreset() (p core.Preset) {
	if err := json.Unmarshal(defaultServer, &p); err != nil {
		log.Print("servidor-padrao.json: ", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "servidor.json")); err == nil {
		if err := json.Unmarshal(b, &p); err != nil {
			log.Print("servidor.json: ", err)
		}
	}
	return
}

func openURL(u string) {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return
	}
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		log.Print("abrir navegador: ", err)
	}
}

func fatal(msg string) {
	text, _ := windows.UTF16PtrFromString(msg)
	title, _ := windows.UTF16PtrFromString("Tempo de Tela")
	_, _ = windows.MessageBox(0, text, title, windows.MB_ICONERROR)
	os.Exit(1)
}
