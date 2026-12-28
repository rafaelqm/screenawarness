// Package core contém tudo que não depende do Windows: contagem, limites,
// armazenamento, sincronização e as páginas locais.
package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	dayFormat     = "2006-01-02"
	retentionDays = 60
)

// Limits são minutos por dia; nil significa sem limite. As chaves JSON são as
// mesmas da tabela devices.
type Limits struct {
	GamesWeekday *int `json:"games_limit_weekday"`
	GamesWeekend *int `json:"games_limit_weekend"`
	TotalWeekday *int `json:"total_limit_weekday"`
	TotalWeekend *int `json:"total_limit_weekend"`
	WarnBefore   int  `json:"warn_before_minutes"`
	Repeat       int  `json:"repeat_minutes"`
}

func (l Limits) validate() error {
	for _, v := range []*int{l.GamesWeekday, l.GamesWeekend, l.TotalWeekday, l.TotalWeekend} {
		if v != nil && (*v < 1 || *v > 1440) {
			return errors.New("os limites devem ficar entre 1 minuto e 24 horas")
		}
	}
	if l.WarnBefore < 0 || l.WarnBefore > 120 || l.Repeat < 1 || l.Repeat > 240 {
		return errors.New("intervalo de aviso inválido")
	}
	return nil
}

type App struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Game bool   `json:"game"` // detecção automática
	// Category é a escolha dos pais: "game", "other", "ignored" ou nil (automático).
	Category *string `json:"category"`
	Limit    *int    `json:"limit_minutes"`
}

func (a App) IsGame() bool {
	if a.Category != nil {
		return *a.Category == "game"
	}
	return a.Game
}

func (a App) Ignored() bool { return a.Category != nil && *a.Category == "ignored" }

type Alert struct {
	At    time.Time `json:"at"`
	Day   string    `json:"day"`
	Kind  string    `json:"kind"`  // "soon" ou "over"
	Scope string    `json:"scope"` // "games", "total" ou "app:<chave>"
	Used  int       `json:"used_seconds"`
	Limit int       `json:"limit_minutes"`
}

type warnState struct {
	Soon     bool `json:"soon"`
	Over     bool `json:"over"`
	LastOver int  `json:"last_over"` // segundos usados quando o último aviso apareceu
}

type Day struct {
	Usage  map[int]map[string]int `json:"usage"` // hora -> app -> segundos
	Alerts []Alert                `json:"alerts"`
	Warn   map[string]warnState   `json:"warn"`
}

type Server struct {
	URL   string `json:"url"`
	Key   string `json:"key"`
	Token string `json:"token"`
	Name  string `json:"name"`
}

type cell struct {
	Day  string
	Hour int
	App  string
}

func (c cell) MarshalText() ([]byte, error) {
	return []byte(fmt.Sprintf("%s|%02d|%s", c.Day, c.Hour, c.App)), nil
}

func (c *cell) UnmarshalText(b []byte) error {
	s := string(b)
	if len(s) < 15 {
		return errors.New("célula inválida")
	}
	c.Day, c.App = s[:10], s[14:]
	_, err := fmt.Sscanf(s[11:13], "%d", &c.Hour)
	return err
}

type State struct {
	PINSalt string          `json:"pin_salt"`
	PINHash string          `json:"pin_hash"`
	Server  Server          `json:"server"`
	Limits  Limits          `json:"limits"`
	Apps    map[string]*App `json:"apps"`
	Days    map[string]*Day `json:"days"`
	// O que ainda não chegou ao servidor.
	Pending       map[cell]bool `json:"pending"`
	PendingAlerts []Alert       `json:"pending_alerts"`
}

func newState() *State {
	return &State{
		Limits:  Limits{WarnBefore: 10, Repeat: 15},
		Apps:    map[string]*App{},
		Days:    map[string]*Day{},
		Pending: map[cell]bool{},
	}
}

func (s *State) day(key string) *Day {
	d := s.Days[key]
	if d == nil {
		d = &Day{Usage: map[int]map[string]int{}, Warn: map[string]warnState{}}
		s.Days[key] = d
	}
	return d
}

func (s *State) prune(now time.Time) {
	oldest := now.AddDate(0, 0, -retentionDays).Format(dayFormat)
	for k := range s.Days {
		if k < oldest {
			delete(s.Days, k)
		}
	}
	for c := range s.Pending {
		if c.Day < oldest {
			delete(s.Pending, c)
		}
	}
}

func readState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := newState()
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	for _, d := range s.Days {
		if d.Usage == nil {
			d.Usage = map[int]map[string]int{}
		}
		if d.Warn == nil {
			d.Warn = map[string]warnState{}
		}
	}
	return s, nil
}

// loadState usa a cópia de segurança se o arquivo principal estiver corrompido
// (por exemplo, por falta de energia durante a gravação).
func loadState(path string) (*State, error) {
	s, err := readState(path)
	if err == nil {
		return s, nil
	}
	if b, berr := readState(path + ".bak"); berr == nil {
		return b, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return newState(), nil
	}
	// Guarda o arquivo ilegível em vez de sobrescrevê-lo.
	_ = os.Rename(path, path+".corrompido")
	return newState(), err
}

func saveState(path string, s *State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		_ = os.Remove(path + ".bak")
		_ = os.Rename(path, path+".bak")
	}
	return os.Rename(tmp, path)
}
