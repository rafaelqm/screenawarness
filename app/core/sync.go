package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	Version   = "1.0.0"
	syncEvery = 2 * time.Minute
	maxRows   = 2000
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	status  int
}

func (e *apiError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("o servidor respondeu com erro %d", e.status)
}

func call(ctx context.Context, base, key, fn string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/rest/v1/rpc/"+fn, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", key)
	res, err := httpClient.Do(req)
	if err != nil {
		return errors.New("sem conexão com o servidor")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return errors.New("a conexão com o servidor caiu")
	}
	if res.StatusCode/100 != 2 {
		e := &apiError{status: res.StatusCode}
		_ = json.Unmarshal(b, e)
		return e
	}
	return json.Unmarshal(b, out)
}

func cleanURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("endereço do servidor inválido")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return "", errors.New("o endereço do servidor deve começar com https://")
	}
	return u.Scheme + "://" + u.Host, nil
}

// Pair troca o código mostrado no painel por um token deste computador.
func (t *Tracker) Pair(ctx context.Context, rawURL, key, code string) error {
	base, err := cleanURL(rawURL)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if strings.HasPrefix(key, "sb_secret_") {
		return errors.New("essa é a chave secreta; use a chave publicável (sb_publishable_…)")
	}
	t.mu.Lock()
	limits := t.st.Limits
	t.mu.Unlock()
	var r struct{ Token, Name string }
	if err := call(ctx, base, key, "pair_device", map[string]any{"p_code": code, "p_limits": limits}, &r); err != nil {
		return err
	}
	if r.Token == "" {
		return errors.New("o servidor não devolveu a autorização")
	}
	t.mu.Lock()
	t.st.Server = Server{URL: base, Key: key, Token: r.Token, Name: r.Name}
	// Envia também o histórico contado antes da conexão.
	t.st.PendingAlerts = nil
	for day, d := range t.st.Days {
		for h, apps := range d.Usage {
			for app := range apps {
				t.st.Pending[cell{day, h, app}] = true
			}
		}
		t.st.PendingAlerts = append(t.st.PendingAlerts, d.Alerts...)
	}
	t.dirty = true
	err = t.saveLocked()
	t.mu.Unlock()
	if err != nil {
		return err
	}
	// O pareamento já valeu; uma falha aqui aparece na tela e é repetida depois.
	_ = t.SyncOnce(ctx, time.Now())
	return nil
}

type usageRow struct {
	Day     string `json:"day"`
	Hour    int    `json:"hour"`
	App     string `json:"app"`
	Seconds int    `json:"seconds"`
}

// SyncOnce envia o que está pendente e aplica limites e categorias do painel.
func (t *Tracker) SyncOnce(ctx context.Context, now time.Time) error {
	t.mu.Lock()
	srv := t.st.Server
	if srv.Token == "" {
		t.mu.Unlock()
		return nil
	}
	rows, apps := []usageRow{}, []App{}
	sent := map[string]bool{}
	for c := range t.st.Pending {
		if len(rows) == maxRows {
			break
		}
		a := t.st.Apps[c.App]
		d := t.st.Days[c.Day]
		if a == nil || d == nil {
			delete(t.st.Pending, c)
			continue
		}
		rows = append(rows, usageRow{c.Day, c.Hour, c.App, d.Usage[c.Hour][c.App]})
		if !sent[c.App] {
			sent[c.App] = true
			apps = append(apps, *a)
		}
	}
	alerts := append([]Alert{}, t.st.PendingAlerts[:min(len(t.st.PendingAlerts), 500)]...)
	t.mu.Unlock()

	var r struct {
		Limits *Limits    `json:"limits"`
		Apps   []App      `json:"apps"`
		Usage  []usageRow `json:"usage"`
	}
	err := call(ctx, srv.URL, srv.Key, "agent_sync", map[string]any{
		"p_token": srv.Token,
		"p_payload": map[string]any{"today": now.Format(dayFormat), "version": Version,
			"apps": apps, "usage": rows, "alerts": alerts},
	}, &r)

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.st.Server.Token != srv.Token {
		return nil // foi desconectado enquanto o envio acontecia
	}
	if err != nil {
		t.syncErr = err.Error()
		return err
	}
	t.syncErr, t.lastSync, t.dirty = "", now, true
	for _, row := range rows {
		// Se o app continuou em uso durante o envio, a linha segue pendente.
		if t.st.Days[row.Day] == nil || t.st.Days[row.Day].Usage[row.Hour][row.App] == row.Seconds {
			delete(t.st.Pending, cell{row.Day, row.Hour, row.App})
		}
	}
	t.st.PendingAlerts = t.st.PendingAlerts[len(alerts):]
	if r.Limits != nil && r.Limits.validate() == nil {
		t.st.Limits = *r.Limits
	}
	for _, a := range r.Apps {
		if cur := t.st.Apps[a.Key]; cur != nil {
			cur.Category, cur.Limit = a.Category, a.Limit
		} else {
			t.st.Apps[a.Key] = &a
		}
	}
	// Recupera o dia se os dados locais foram apagados.
	for _, u := range r.Usage {
		if t.st.Apps[u.App] == nil || u.Hour < 0 || u.Hour > 23 {
			continue
		}
		d := t.st.day(u.Day)
		if d.Usage[u.Hour] == nil {
			d.Usage[u.Hour] = map[string]int{}
		}
		d.Usage[u.Hour][u.App] = max(d.Usage[u.Hour][u.App], u.Seconds)
	}
	return t.saveLocked()
}

// RunSync sincroniza até ctx terminar, a cada dois minutos ou logo após um aviso.
func (t *Tracker) RunSync(ctx context.Context) {
	tick := time.NewTicker(syncEvery)
	defer tick.Stop()
	for {
		_ = t.SyncOnce(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-t.syncNow:
		}
	}
}
