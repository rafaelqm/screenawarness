package core

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Preset vem do arquivo servidor.json ao lado do programa e só preenche a tela
// de configuração.
type Preset struct {
	URL  string `json:"url"`
	Key  string `json:"key"`
	Code string `json:"code"`
}

type web struct {
	t      *Tracker
	key    string
	preset Preset
	pinMu  sync.Mutex // uma tentativa de PIN por vez
}

// Handler serve as páginas locais. Os dados exigem key, sorteada a cada
// execução, para que um site aberto no navegador não consiga lê-los.
func Handler(t *Tracker, files fs.FS, key string, preset Preset) http.Handler {
	w := &web{t: t, key: key, preset: preset}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	mux.HandleFunc("GET /api/status", w.auth(w.status))
	mux.HandleFunc("GET /api/report", w.auth(w.report))
	mux.HandleFunc("POST /api/limits", w.auth(w.limits))
	mux.HandleFunc("POST /api/app", w.auth(w.app))
	mux.HandleFunc("POST /api/pair", w.auth(w.pair))
	mux.HandleFunc("POST /api/unpair", w.auth(w.unpair))
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.Error(rw, "host inválido", http.StatusForbidden)
			return
		}
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Referrer-Policy", "no-referrer")
		rw.Header().Set("X-Frame-Options", "DENY")
		mux.ServeHTTP(rw, r)
	})
}

func (w *web) auth(h func(*http.Request) (any, error)) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		var out any
		var err error
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Key")), []byte(w.key)) != 1 {
			rw.WriteHeader(http.StatusForbidden)
			out = map[string]string{"error": "Abra esta página pelo ícone do Tempo de Tela."}
		} else if out, err = h(r); err != nil {
			rw.WriteHeader(http.StatusBadRequest)
			out = map[string]string{"error": err.Error()}
		}
		_ = json.NewEncoder(rw).Encode(out)
	}
}

func (w *web) status(*http.Request) (any, error) {
	w.t.mu.Lock()
	defer w.t.mu.Unlock()
	st := w.t.st
	s := map[string]any{
		"pin_set": st.PINHash != "", "paired": st.Server.Token != "", "name": st.Server.Name,
		"limits": st.Limits, "sync_error": w.t.syncErr, "last_sync": nil,
		"preset": w.preset, "version": Version,
	}
	if !w.t.lastSync.IsZero() {
		s["last_sync"] = w.t.lastSync
	}
	return s, nil
}

func (w *web) report(r *http.Request) (any, error) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	w.t.mu.Lock()
	defer w.t.mu.Unlock()
	apps, rows, alerts := []App{}, []usageRow{}, []Alert{}
	for _, a := range w.t.st.Apps {
		apps = append(apps, *a)
	}
	for day, d := range w.t.st.Days {
		if day < from || day > to {
			continue
		}
		for h, m := range d.Usage {
			for app, s := range m {
				rows = append(rows, usageRow{day, h, app, s})
			}
		}
		alerts = append(alerts, d.Alerts...)
	}
	return map[string]any{"apps": apps, "usage": rows, "alerts": alerts}, nil
}

func hashPIN(pin, salt string) string {
	k, err := pbkdf2.Key(sha256.New, pin, []byte(salt), 200_000, 32)
	if err != nil {
		panic(err) // só com parâmetros inválidos
	}
	return hex.EncodeToString(k)
}

// checkPIN confere o PIN dos pais ou, na primeira vez, o define.
func (w *web) checkPIN(pin string) error {
	w.pinMu.Lock()
	defer w.pinMu.Unlock()
	w.t.mu.Lock()
	salt, want := w.t.st.PINSalt, w.t.st.PINHash
	w.t.mu.Unlock()
	if want == "" {
		if len(pin) < 4 {
			return errors.New("crie um PIN com pelo menos 4 caracteres")
		}
		salt = rand.Text()
		h := hashPIN(pin, salt)
		w.t.mu.Lock()
		defer w.t.mu.Unlock()
		w.t.st.PINSalt, w.t.st.PINHash, w.t.dirty = salt, h, true
		return w.t.saveLocked()
	}
	if subtle.ConstantTimeCompare([]byte(hashPIN(pin, salt)), []byte(want)) != 1 {
		time.Sleep(time.Second)
		return errors.New("PIN incorreto")
	}
	return nil
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v); err != nil {
		return errors.New("dados inválidos")
	}
	return nil
}

var errManaged = errors.New("este computador está conectado: mude os limites no painel")

func (w *web) limits(r *http.Request) (any, error) {
	var in struct {
		PIN    string `json:"pin"`
		Limits Limits `json:"limits"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.Limits.validate(); err != nil {
		return nil, err
	}
	if err := w.checkPIN(in.PIN); err != nil {
		return nil, err
	}
	w.t.mu.Lock()
	defer w.t.mu.Unlock()
	if w.t.st.Server.Token != "" {
		return nil, errManaged
	}
	w.t.st.Limits, w.t.dirty = in.Limits, true
	return true, w.t.saveLocked()
}

func (w *web) app(r *http.Request) (any, error) {
	var in struct {
		PIN string `json:"pin"`
		App App    `json:"app"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if c := in.App.Category; c != nil && *c != "game" && *c != "other" && *c != "ignored" {
		return nil, errors.New("categoria inválida")
	}
	if l := in.App.Limit; l != nil && (*l < 1 || *l > 1440) {
		return nil, errors.New("o limite deve ficar entre 1 minuto e 24 horas")
	}
	if err := w.checkPIN(in.PIN); err != nil {
		return nil, err
	}
	w.t.mu.Lock()
	defer w.t.mu.Unlock()
	if w.t.st.Server.Token != "" {
		return nil, errManaged
	}
	a := w.t.st.Apps[in.App.Key]
	if a == nil {
		return nil, errors.New("app não encontrado")
	}
	a.Category, a.Limit, w.t.dirty = in.App.Category, in.App.Limit, true
	return true, w.t.saveLocked()
}

func (w *web) pair(r *http.Request) (any, error) {
	var in struct{ PIN, URL, Key, Code string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := w.checkPIN(in.PIN); err != nil {
		return nil, err
	}
	return true, w.t.Pair(r.Context(), in.URL, in.Key, in.Code)
}

func (w *web) unpair(r *http.Request) (any, error) {
	var in struct{ PIN string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := w.checkPIN(in.PIN); err != nil {
		return nil, err
	}
	w.t.mu.Lock()
	defer w.t.mu.Unlock()
	w.t.st.Server, w.t.st.PendingAlerts, w.t.dirty = Server{}, nil, true
	w.t.syncErr, w.t.lastSync = "", time.Time{}
	return true, w.t.saveLocked()
}
