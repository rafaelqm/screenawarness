package core

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// maxStep limita quanto um único intervalo pode somar. Se o computador dormir,
// o tempo parado não entra na conta.
const maxStep = 5 * time.Second

type Notice struct {
	Over  bool
	Title string
	Text  string
}

type Tracker struct {
	mu    sync.Mutex
	path  string
	st    *State
	dirty bool
	carry time.Duration

	syncErr  string
	lastSync time.Time
	syncNow  chan struct{}
}

func Open(path string) (*Tracker, error) {
	st, err := loadState(path)
	return &Tracker{path: path, st: st, syncNow: make(chan struct{}, 1)}, err
}

func (t *Tracker) Save() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.saveLocked()
}

func (t *Tracker) saveLocked() error {
	if !t.dirty {
		return nil
	}
	if err := saveState(t.path, t.st); err != nil {
		return err
	}
	t.dirty = false
	return nil
}

// Tick registra que o app esteve em uso por dt. Com app nil (tela bloqueada,
// computador ocioso) nada é contado. Devolve o aviso a mostrar, se houver.
func (t *Tracker) Tick(now time.Time, dt time.Duration, app *Detected) *Notice {
	t.mu.Lock()
	defer t.mu.Unlock()
	if app == nil || dt <= 0 {
		return nil
	}
	t.carry += min(dt, maxStep)
	secs := int(t.carry / time.Second)
	if secs == 0 {
		return nil
	}
	t.carry -= time.Duration(secs) * time.Second

	a := t.st.Apps[app.Key]
	if a == nil {
		a = &App{Key: app.Key}
		t.st.Apps[app.Key] = a
	}
	a.Name, a.Game = app.Name, app.Game

	dayKey := now.Format(dayFormat)
	if t.st.Days[dayKey] == nil {
		t.st.prune(now)
	}
	d := t.st.day(dayKey)
	h := d.Usage[now.Hour()]
	if h == nil {
		h = map[string]int{}
		d.Usage[now.Hour()] = h
	}
	h[a.Key] = min(h[a.Key]+secs, 3600)
	t.st.Pending[cell{dayKey, now.Hour(), a.Key}] = true
	t.dirty = true
	return t.evaluate(now, d, a)
}

func (t *Tracker) used(d *Day) (total, games int, perApp map[string]int) {
	perApp = map[string]int{}
	for _, apps := range d.Usage {
		for key, s := range apps {
			perApp[key] += s
			a := t.st.Apps[key]
			if a == nil || a.Ignored() {
				continue
			}
			total += s
			if a.IsGame() {
				games += s
			}
		}
	}
	return
}

func (l Limits) forDay(now time.Time) (games, total *int) {
	if wd := now.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return l.GamesWeekend, l.TotalWeekend
	}
	return l.GamesWeekday, l.TotalWeekday
}

func (t *Tracker) evaluate(now time.Time, d *Day, a *App) *Notice {
	if a.Ignored() {
		return nil
	}
	total, games, perApp := t.used(d)
	gamesLimit, totalLimit := t.st.Limits.forDay(now)

	type check struct {
		scope, subject string
		used           int
		limit          *int
	}
	// Do mais específico para o mais geral: se dois vencem juntos, aparece um só.
	checks := []check{{"app:" + a.Key, a.Name, perApp[a.Key], a.Limit}}
	if a.IsGame() {
		checks = append(checks, check{"games", "jogos", games, gamesLimit})
	}
	checks = append(checks, check{"total", "computador", total, totalLimit})

	var soon, over *Notice
	for _, c := range checks {
		if c.limit == nil {
			delete(d.Warn, c.scope)
			continue
		}
		w := d.Warn[c.scope]
		limit := *c.limit * 60
		before := t.st.Limits.WarnBefore * 60
		kind := ""
		switch {
		case c.used >= limit:
			if !w.Over || c.used-w.LastOver >= t.st.Limits.Repeat*60 {
				kind = "over"
				w.Over, w.Soon, w.LastOver = true, true, c.used
				if over == nil {
					over = &Notice{true, "Seu tempo de hoje acabou",
						fmt.Sprintf("Você já usou %s de %s hoje. O limite combinado é %s. Hora de fazer uma pausa!",
							formatDuration(c.used), c.subject, formatDuration(limit))}
				}
			}
		case limit-c.used <= before && before < limit:
			w.Over = false // o limite foi aumentado depois do aviso
			if !w.Soon {
				kind = "soon"
				w.Soon = true
				if soon == nil {
					soon = &Notice{false, "Seu tempo está acabando",
						fmt.Sprintf("Faltam %s de %s para o limite de hoje (%s). Vá salvando o que estiver fazendo.",
							formatDuration(limit-c.used), c.subject, formatDuration(limit))}
				}
			}
		default:
			w = warnState{}
		}
		d.Warn[c.scope] = w
		if kind != "" {
			al := Alert{At: now.Truncate(time.Second), Day: now.Format(dayFormat), Kind: kind,
				Scope: c.scope, Used: c.used, Limit: *c.limit}
			d.Alerts = append(d.Alerts, al)
			if t.st.Server.Token != "" {
				t.st.PendingAlerts = append(t.st.PendingAlerts, al)
			}
			_ = t.saveLocked()
			t.kick()
		}
	}
	if over != nil {
		return over
	}
	return soon
}

// Summary é o texto do ícone perto do relógio.
func (t *Tracker) Summary(now time.Time) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.st.Days[now.Format(dayFormat)]
	if d == nil {
		d = &Day{}
	}
	total, games, _ := t.used(d)
	gl, tl := t.st.Limits.forDay(now)
	line := func(label string, used int, limit *int) string {
		s := label + ": " + formatDuration(used)
		if limit != nil {
			s += " de " + formatDuration(*limit*60)
		}
		return s
	}
	return strings.Join([]string{"Tempo de Tela", line("Jogos", games, gl), line("Total", total, tl)}, "\n")
}

func (t *Tracker) Configured() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st.PINHash != ""
}

func (t *Tracker) kick() {
	select {
	case t.syncNow <- struct{}{}:
	default:
	}
}

func formatDuration(secs int) string {
	m := secs / 60
	switch {
	case secs > 0 && m == 0:
		return "menos de 1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh%02d", m/60, m%60)
}
