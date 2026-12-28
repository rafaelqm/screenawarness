package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var (
	roblox = &Detected{"robloxplayerbeta.exe", "Roblox", true}
	chrome = &Detected{"chrome.exe", "Google Chrome", false}
	monday = time.Date(2026, 12, 28, 15, 0, 0, 0, time.Local)
)

func ptr[T any](v T) *T { return &v }

func open(t *testing.T) *Tracker {
	t.Helper()
	tr, err := Open(filepath.Join(t.TempDir(), "dados.json"))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// run usa o app por n segundos e devolve os avisos com o segundo em que saíram.
func run(tr *Tracker, at *time.Time, n int, app *Detected) map[int]*Notice {
	out := map[int]*Notice{}
	for i := 1; i <= n; i++ {
		*at = at.Add(time.Second)
		if x := tr.Tick(*at, time.Second, app); x != nil {
			out[i] = x
		}
	}
	return out
}

func TestAvisosDeLimite(t *testing.T) {
	tr := open(t)
	tr.st.Limits = Limits{GamesWeekday: ptr(20), WarnBefore: 5, Repeat: 10}
	at := monday
	if n := run(tr, &at, 3600, chrome); len(n) != 0 {
		t.Fatalf("outro app não conta no limite de jogos: %v", n)
	}
	n := run(tr, &at, 45*60, roblox)
	for sec, over := range map[int]bool{15 * 60: false, 20 * 60: true, 30 * 60: true, 40 * 60: true} {
		if n[sec] == nil || n[sec].Over != over {
			t.Errorf("aviso aos %ds: %+v", sec, n[sec])
		}
	}
	if len(n) != 4 {
		t.Errorf("esperava 4 avisos, vieram %d", len(n))
	}
	if !strings.Contains(n[20*60].Text, "20 min de jogos") {
		t.Error(n[20*60].Text)
	}
	tr.st.Limits.GamesWeekday = ptr(60)
	if n := run(tr, &at, 15*60, roblox); len(n) != 2 || n[600] == nil || n[900] == nil || !n[900].Over {
		t.Errorf("limite aumentado deve avisar de novo: %v", n)
	}
}

func TestFimDeSemanaLimitePorAppEIgnorado(t *testing.T) {
	tr := open(t)
	tr.st.Limits = Limits{GamesWeekday: ptr(1), TotalWeekend: ptr(3), Repeat: 15}
	at := monday.AddDate(0, 0, -1) // domingo
	if n := run(tr, &at, 120, roblox); len(n) != 0 {
		t.Fatalf("limite de semana aplicado no domingo: %v", n)
	}
	tr.st.Apps[roblox.Key].Limit = ptr(3)
	n := run(tr, &at, 60, roblox)
	if len(n) != 1 || !strings.Contains(n[60].Text, "de Roblox") {
		t.Fatalf("dois limites juntos devem gerar um aviso, o do app: %v", n)
	}
	if a := tr.st.day(at.Format(dayFormat)).Alerts; len(a) != 2 {
		t.Errorf("os dois limites devem ir para o relatório: %v", a)
	}
	tr.st.Apps[roblox.Key].Category = ptr("ignored")
	if total, _, _ := tr.used(tr.st.day(at.Format(dayFormat))); total != 0 {
		t.Errorf("app ignorado contou %d", total)
	}
}

func TestContagem(t *testing.T) {
	tr := open(t)
	at := time.Date(2026, 12, 28, 23, 59, 50, 0, time.Local)
	run(tr, &at, 20, roblox) // vira a meia-noite
	tr.Tick(at, 8*time.Hour, roblox)
	tr.Tick(at, time.Second, nil)
	a, b := tr.st.Days["2026-12-28"], tr.st.Days["2026-12-29"]
	if a.Usage[23][roblox.Key] != 9 || b.Usage[0][roblox.Key] != 11+5 {
		t.Errorf("%v %v", a.Usage, b.Usage)
	}
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(tr.path)
	if err != nil || again.st.Days["2026-12-29"].Usage[0][roblox.Key] != 16 || len(again.st.Pending) != 2 {
		t.Fatalf("%v %+v", err, again.st)
	}
	again.dirty = true
	_ = again.Save()
	_ = os.WriteFile(tr.path, []byte("{lixo"), 0o600)
	if rec, err := Open(tr.path); err != nil || len(rec.st.Days) != 2 {
		t.Errorf("não recuperou a cópia: %v", err)
	}
}

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		path, title, desc string
		want              *Detected
	}{
		{`C:\Program Files (x86)\Steam\steamapps\common\Stardew Valley\Stardew Valley.exe`, "", "", &Detected{"jogo:stardew valley", "Stardew Valley", true}},
		{`D:\Epic Games\Fortnite\FortniteGame\Binaries\Win64\FortniteClient-Win64-Shipping.exe`, "", "x", &Detected{"jogo:fortnite", "Fortnite", true}},
		{`C:\Program Files (x86)\Epic Games\Launcher\Portal\EpicGamesLauncher.exe`, "", "Epic Games Launcher", &Detected{"epicgameslauncher.exe", "Epic Games Launcher", false}},
		{`C:\Users\a\AppData\Local\Roblox\Versions\v1\RobloxPlayerBeta.exe`, "", "", &Detected{"robloxplayerbeta.exe", "Roblox", true}},
		{`C:\java\bin\javaw.exe`, "Minecraft 1.21", "OpenJDK", &Detected{"minecraft-java", "Minecraft Java", true}},
		{`C:\java\bin\javaw.exe`, "Planilha", "OpenJDK", &Detected{"javaw.exe", "OpenJDK", false}},
		{`C:\x\MeuApp.exe`, "", "", &Detected{"meuapp.exe", "MeuApp", false}},
		{`ab`, "", "", &Detected{"ab", "ab", false}},
		{`C:\Windows\explorer.exe`, "", "", nil},
		{``, "", "", nil},
	} {
		got := Detect(c.path, c.title, c.desc)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v", c.path, got)
		}
	}
}

func TestPaginaLocal(t *testing.T) {
	tr := open(t)
	srv := httptest.NewServer(Handler(tr, fstest.MapFS{"index.html": {Data: []byte("ok")}}, "k", Preset{}))
	defer srv.Close()
	do := func(method, path, key, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("X-Key", key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var v any
		_ = json.NewDecoder(res.Body).Decode(&v)
		b, _ := json.Marshal(v)
		return res.StatusCode, string(b)
	}
	const lim = `{"pin":"%","limits":{"games_limit_weekday":90,"warn_before_minutes":10,"repeat_minutes":15}}`
	for _, c := range []struct {
		method, path, key, body string
		want                    int
	}{
		{"GET", "/api/report?from=2026-01-01&to=2026-12-31", "errada", "", 403},
		{"GET", "/api/report?from=2026-01-01&to=2026-12-31", "k", "", 200},
		{"POST", "/api/limits", "k", strings.Replace(lim, "%", "12", 1), 400},
		{"POST", "/api/limits", "k", strings.Replace(lim, "%", "1234", 1), 200}, // define o PIN
		{"POST", "/api/limits", "k", strings.Replace(lim, "%", "9999", 1), 400},
		{"POST", "/api/limits", "k", strings.Replace(strings.Replace(lim, "%", "1234", 1), "90", "0", 1), 400},
		{"GET", "/", "", "", 200},
	} {
		if got, body := do(c.method, c.path, c.key, c.body); got != c.want {
			t.Errorf("%s %s: %d %s", c.method, c.path, got, body)
		}
	}
	if g := tr.st.Limits.GamesWeekday; g == nil || *g != 90 {
		t.Error("limite não foi salvo")
	}
}

// Usa um Supabase de teste, se TDT_URL, TDT_KEY e TDT_CODE estiverem definidos.
func TestServidor(t *testing.T) {
	url, code := os.Getenv("TDT_URL"), os.Getenv("TDT_CODE")
	if url == "" {
		t.Skip("sem servidor de teste")
	}
	ctx, now := context.Background(), time.Now()
	tr := open(t)
	at := now
	run(tr, &at, 100, roblox)
	tr.st.Limits.GamesWeekend, tr.st.Apps[roblox.Key].Limit = ptr(77), ptr(33)
	if err := tr.Pair(ctx, url, os.Getenv("TDT_KEY"), "ERRADO00"); err == nil {
		t.Fatal("aceitou código errado")
	}
	if err := tr.Pair(ctx, url, os.Getenv("TDT_KEY"), code); err != nil {
		t.Fatal(err)
	}
	if tr.syncErr != "" || len(tr.st.Pending) != 0 {
		t.Fatalf("%q %v", tr.syncErr, tr.st.Pending)
	}
	if g, a := tr.st.Limits.GamesWeekend, tr.st.Apps[roblox.Key].Limit; g == nil || *g != 77 || a == nil || *a != 33 {
		t.Errorf("a conexão perdeu os limites locais: %v %v", g, a)
	}
	// Dados locais apagados: o dia volta do servidor.
	tr.st.Days = map[string]*Day{}
	if err := tr.SyncOnce(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, games, _ := tr.used(tr.st.day(at.Format(dayFormat))); games != 100 {
		t.Errorf("recuperou %d", games)
	}
}
