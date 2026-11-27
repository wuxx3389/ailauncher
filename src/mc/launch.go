package mc

import (
	"strconv"
	mcjava "ailauncher/java"
	"os"
	"runtime"
	"strings"

	"ailauncher/jsn"
)

// ---------- 启动参数 ----------

// Args 组装 java 命令行（官方 arguments 规则求值）
func (p *Plan) Args(java string) []string {
	c := p.Cfg
	player := c.Get("player")
	if player == "" {
		player = "Steve"
	}
	mem := c.Int("mem_mb", 2048)
	if mem < 512 {
		mem = 512
	}
	natives := c.R("versions", p.ID, "natives")
	a := []string{
		"-Xmx" + strconv.Itoa(mem) + "M",
		"-Xms" + strconv.Itoa(mem/2) + "M",
		"-XX:+UseG1GC",
		"-XX:+ParallelRefProcEnabled",
		"-XX:MaxGCPauseMillis=50",
		"-Djava.library.path=" + natives,
		"-Dminecraft.launcher.brand=ailauncher",
		"-Dminecraft.launcher.version=1.1",
		"-cp", p.classpath(),
	}
	if cp := p.Meta.Get("mainClass"); cp != nil {
		a = append(a, cp.S2("net.minecraft.client.main.Main"))
	} else {
		a = append(a, "net.minecraft.client.main.Main")
	}
	return append(a, p.gameArgs(player)...)
}

func (p *Plan) classpath() string {
	sep := ":"
	if runtime.GOOS == "windows" {
		sep = ";"
	}
	parts := []string{p.Jar()}
	libs := p.Meta.Get("libraries")
	if libs != nil {
		for i := 0; i < libs.Len(); i++ {
			l := libs.At(i)
			if !rulesOK(l.Get("rules")) {
				continue
			}
			if a := l.Path("downloads.artifact.path"); a != nil && a.S2("") != "" {
				parts = append(parts, p.Cfg.R("libraries", a.S2("")))
			}
		}
	}
	return strings.Join(parts, sep)
}

func (p *Plan) vars(player string) map[string]string {
	sep := ":"
	if runtime.GOOS == "windows" {
		sep = ";"
	}
	idxName := ""
	if x := p.Meta.Get("assetIndex"); x != nil {
		idxName = x.Get("id").S2("")
	}
	return map[string]string{
		"auth_player_name":    player,
		"version_name":        p.ID,
		"game_directory":      p.Cfg.R("game", p.ID),
		"assets_root":         p.Cfg.R("assets"),
		"assets_index_name":   idxName,
		"auth_uuid":           "00000000000000000000000000000000",
		"auth_access_token":   "0",
		"clientid":            "0",
		"xuid":                "0",
		"user_type":           "legacy",
		"version_type":        "ailauncher",
		"user_properties":     "{}",
		"game_assets":         p.Cfg.R("assets", "virtual", "legacy"),
		"auth_session":        "0",
		"library_directory":   p.Cfg.R("libraries"),
		"classpath_separator": sep,
		"launcher_name":       "ailauncher",
		"launcher_version":    "1.1",
		"natives_directory":   p.Cfg.R("versions", p.ID, "natives"),
		"classpath":           p.classpath(),
		"resolution_width":    "854",
		"resolution_height":   "480",
	}
}

func (p *Plan) gameArgs(player string) []string {
	vars := p.vars(player)
	if args := p.Meta.Get("arguments"); args != nil {
		if g := args.Get("game"); g != nil {
			var out []string
			for i := 0; i < g.Len(); i++ {
				out = append(out, eval(g.At(i), vars)...)
			}
			out = dropUnresolved(out, vars)
			if len(out) > 0 {
				return out
			}
		}
	}
	// 1.12 及以前：模板字符串
	if tpl := p.Meta.Get("minecraftArguments").S2(""); tpl != "" {
		var out []string
		for _, f := range strings.Fields(tpl) {
			f = strings.ReplaceAll(f, "${", "")
			f = strings.TrimSuffix(f, "}")
			for k, v := range vars {
				f = strings.ReplaceAll(f, k, v)
			}
			out = append(out, f)
		}
		return out
	}
	return []string{"--username", player, "--version", p.ID, "--gameDir", vars["game_directory"],
		"--assetsDir", vars["assets_root"], "--assetIndex", vars["assets_index_name"],
		"--uuid", vars["auth_uuid"], "--accessToken", "0"}
}

func eval(v *jsn.Value, vars map[string]string) []string {
	if v == nil {
		return nil
	}
	switch v.K {
	case jsn.Str:
		return []string{subst(v.S, vars)}
	case jsn.Obj:
		if r := v.Get("rules"); r != nil && !rulesOK(r) {
			return nil
		}
		val := v.Get("value")
		if val == nil {
			return nil
		}
		if val.K == jsn.Arr {
			var out []string
			for i := 0; i < val.Len(); i++ {
				out = append(out, eval(val.At(i), vars)...)
			}
			return out
		}
		return []string{subst(val.S2(""), vars)}
	}
	return nil
}

func subst(s string, vars map[string]string) string {
	for k, v := range vars {
		if strings.Contains(s, "${"+k+"}") {
			s = strings.ReplaceAll(s, "${"+k+"}", v)
		}
	}
	return s
}

// dropUnresolved 丢弃变量表中不存在的 ${...} 占位符及其配对的 --flag
func dropUnresolved(args []string, vars map[string]string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		s := args[i]
		if len(s) > 3 && strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}") {
			key := s[2 : len(s)-1]
			if _, ok := vars[key]; !ok {
				// 连同前面的 --flag 一起丢弃
				if len(out) > 0 && strings.HasPrefix(out[len(out)-1], "--") {
					out = out[:len(out)-1]
				}
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

// ---------- 启动 ----------

// Run 解压 natives 并拉起游戏
func (p *Plan) Run(java string, args []string, log func(string)) error {
	natives := p.Cfg.R("versions", p.ID, "natives")
	os.MkdirAll(natives, 0o755)
	libs := p.Meta.Get("libraries")
	if libs != nil {
		for i := 0; i < libs.Len(); i++ {
			l := libs.At(i)
			n := l.Get("natives")
			if n == nil {
				continue
			}
			k := n.Get(OSName())
			if k == nil {
				continue
			}
			if f := l.Get("downloads.classifiers").Get(k.S2("")); f != nil {
				mcjava.Unpack(p.Cfg.R("libraries", f.Get("path").S2("")), natives)
			}
		}
	}
	return execGame(p.Cfg, p.ID, java, args, log)
}

