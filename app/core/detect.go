package core

import "strings"

// Detected identifica o app em primeiro plano.
type Detected struct {
	Key  string
	Name string
	Game bool
}

// Pastas em que cada loja instala jogos. O nome da pasta seguinte é o do jogo,
// o que junta o jogo e o iniciador dele em um item só.
var gameFolders = []string{
	`\steamapps\common\`,
	`\xboxgames\`,
	`\epic games\`,
	`\riot games\`,
	`\rockstar games\`,
	`\ea games\`,
	`\origin games\`,
	`\ubisoft game launcher\games\`,
	`\gog galaxy\games\`,
	`\gog games\`,
}

var notGames = map[string]bool{
	"launcher": true, "epic online services": true, "directxredist": true,
	"riot client": true, "social club": true, "steamworks shared": true,
	"wallpaper_engine": true, "gamesave": true,
}

type known struct {
	name string
	game bool
}

var knownApps = map[string]known{
	"robloxplayerbeta.exe":  {"Roblox", true},
	"robloxstudiobeta.exe":  {"Roblox Studio", false},
	"minecraft.windows.exe": {"Minecraft", true},
	"minecraftlauncher.exe": {"Minecraft Launcher", false},
	"overwatch.exe":         {"Overwatch", true},
	"wow.exe":               {"World of Warcraft", true},
	"hearthstone.exe":       {"Hearthstone", true},
	"genshinimpact.exe":     {"Genshin Impact", true},
	"starrail.exe":          {"Honkai: Star Rail", true},
	"zenlesszonezero.exe":   {"Zenless Zone Zero", true},
	"osu!.exe":              {"osu!", true},
	"growtopia.exe":         {"Growtopia", true},
	"hd-player.exe":         {"BlueStacks", true},
}

// Partes do próprio Windows: não são "uso de app".
var systemApps = map[string]bool{
	"explorer.exe": true, "lockapp.exe": true, "logonui.exe": true, "dwm.exe": true,
	"searchhost.exe": true, "searchapp.exe": true, "startmenuexperiencehost.exe": true,
	"shellexperiencehost.exe": true, "shellhost.exe": true, "textinputhost.exe": true,
	"applicationframehost.exe": true, "consent.exe": true, "credentialuibroker.exe": true,
	"tempodetela.exe": true,
}

// Detect recebe o caminho do executável, o título da janela e a descrição
// gravada no executável. O título só serve para reconhecer o Minecraft Java e
// não é guardado. Devolve nil para partes do Windows.
func Detect(path, title, description string) *Detected {
	lower := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	exe := lower[strings.LastIndex(lower, `\`)+1:]
	if exe == "" || systemApps[exe] {
		return nil
	}
	if k, ok := knownApps[exe]; ok {
		return &Detected{exe, k.name, k.game}
	}
	if (exe == "javaw.exe" || exe == "java.exe") && strings.HasPrefix(title, "Minecraft") &&
		!strings.Contains(title, "Launcher") {
		return &Detected{"minecraft-java", "Minecraft Java", true}
	}
	for _, f := range gameFolders {
		i := strings.Index(lower, f)
		if i < 0 {
			continue
		}
		rest := path[i+len(f):]
		end := strings.IndexAny(rest, `\/`)
		if end <= 0 {
			break
		}
		folder := rest[:end]
		if notGames[strings.ToLower(folder)] {
			break
		}
		return &Detected{cut("jogo:"+strings.ToLower(folder), 120), cut(folder, 120), true}
	}
	name := strings.TrimSpace(description)
	if name == "" {
		name = path[strings.LastIndexAny(path, `\/`)+1:]
		if strings.HasSuffix(exe, ".exe") {
			name = name[:len(name)-4]
		}
	}
	return &Detected{cut(exe, 120), cut(name, 120), false}
}

func cut(s string, n int) string {
	r := []rune(strings.ToValidUTF8(s, ""))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
