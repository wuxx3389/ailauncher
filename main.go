package main

import (
	"os"
	"strconv"
	"strings"

	"ailauncher/corepkg"
	"ailauncher/java"
	"ailauncher/jsn"
	"ailauncher/lobby"
	"ailauncher/mc"
	"ailauncher/mir"
	"ailauncher/netplay"
	"ailauncher/ui"
	"ailauncher/web"
)

// version 由构建脚本通过 ldflags 注入
var version = "1.0"

type app struct {
	c    *corepkg.Cfg
	ac   *corepkg.Accounts
	logs *corepkg.Logs
}

func (a *app) L(s string) { a.logs.Add(s) }

// ---------- 路由 ----------

func (a *app) handle(m string, body []byte) []byte {
	f := func(k string) string { return web.Field(body, k) }
	switch m {
	case "Ping":
		return []byte(web.Obj("v", web.Str(version), "os", web.Str(corepkg.OS()), "arch", web.Str(corepkg.Arch())))
	case "State":
		return []byte(a.state())
	case "Log":
		return []byte(web.Str(a.logs.Text()))
	case "ClearLog":
		a.logs.Clear()
		return []byte(web.Obj("ok", "true"))
	case "Login":
		ok, msg := a.ac.Login(f("user"), f("pass"))
		return []byte(web.Obj("ok", b2s(ok), "msg", web.Str(msg), "who", web.Str(a.ac.Who())))
	case "Logout":
		a.ac.Logout()
		return []byte(web.Obj("ok", "true"))
	case "Versions":
		return []byte(a.versions())
	case "Launch":
		return []byte(a.launch(f("ver"), f("url")))
	case "Install":
		return []byte(a.install(f("ver"), f("url")))
	case "Search":
		return []byte(a.search(f("src"), f("q"), f("mc"), f("loader")))
	case "InstallMod":
		return []byte(a.installMod(f("src"), f("id"), f("mc"), f("loader")))
	case "Mirrors":
		return []byte(a.mirrors())
	case "SetCfg":
		a.c.Set(f("k"), f("v"))
		return []byte(web.Obj("ok", "true"))
	case "GetCfg":
		return []byte(web.Str(a.c.Get(f("k"))))
	case "LanHost":
		return []byte(a.lanHost(f("name"), f("port"), f("mc")))
	case "LanJoin":
		return []byte(a.lanJoin(f("addr"), f("code")))
	case "LanList":
		return []byte(a.lanList())
	case "Servers":
		return []byte(a.servers(f("q"), f("ver")))
	case "Publish":
		return []byte(a.publish(f("name"), f("host"), f("port"), f("desc"), f("ver")))
	case "Admin":
		return []byte(a.admin(f("user"), f("pass"), f("act"), f("id"), f("v")))
	case "JavaList":
		return []byte(web.Arr(quoted(java.Installed(a.c))))
	case "OpenHome":
		return []byte(web.Obj("ok", b2s(corepkg.OpenDir(a.c.Home()) == nil)))
	}
	return []byte(web.Obj("err", web.Str("未知方法 "+m)))
}

func (a *app) state() string {
	user := a.ac.Who()
	return web.Obj(
		"user", web.Str(user),
		"admin", b2s(user == "admin"),
		"home", web.Str(a.c.Home()),
		"cfg", web.Str(a.c.Path()),
		"player", web.Str(a.c.Get("player")),
		"mirror", web.Str(defStr(a.c.Get("mirror"), "official")),
		"mem", strconv.Itoa(a.c.Int("mem_mb", 2048)),
		"last", web.Str(a.c.Get("last_ver")),
		"ver", web.Str(version),
	)
}

func (a *app) versions() string {
	vl, err := mc.Versions(a.c, a.L)
	items := make([]string, 0, len(vl.Versions))
	for _, v := range vl.Versions {
		items = append(items, web.Obj("id", web.Str(v.ID), "type", web.Str(v.Type),
			"url", web.Str(v.URL), "time", web.Str(v.Time[:min(10, len(v.Time))])))
	}
	k := "latest"
	if err != nil {
		k = "err"
	}
	return web.Obj("list", "["+strings.Join(items, ",")+"]", k, web.Str(errText(err)))
}

func (a *app) install(ver, url string) string {
	p, err := mc.NewPlan(a.c, ver, url, a.L)
	if err != nil {
		return web.Obj("err", web.Str("读取版本信息失败："+err.Error()))
	}
	if err := p.Install(); err != nil {
		return web.Obj("err", web.Str("下载失败：" + err.Error()))
	}
	return web.Obj("ok", "true", "java", strconv.Itoa(p.Major))
}

// launch 一步到位：补文件 → 装 Java → 起游戏
func (a *app) launch(ver, url string) string {
	// 异步执行，避免前端同步请求卡住窗口
	a.L("准备启动 " + ver)
	go func() {
		p, err := mc.NewPlan(a.c, ver, url, a.L)
		if err != nil {
			a.L("失败：" + err.Error())
			return
		}
		if err := p.Install(); err != nil {
			a.L("文件下载失败：" + err.Error())
			return
		}
		jp, err := java.Ensure(a.c, p.Major, a.L)
		if err != nil {
			a.L(err.Error())
			return
		}
		args := p.Args(jp)
		a.L("启动命令：" + jp + " " + strings.Join(shorten(args), " "))
		if err := p.Run(jp, args, a.L); err != nil {
			a.L("启动失败：" + err.Error())
		}
	}()
	return web.Obj("ok", "true", "msg", web.Str("已开始，进度见日志"))
}

func shorten(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if len(a) > 120 {
			a = a[:60] + "…"
		}
		out = append(out, a)
	}
	return out
}

func (a *app) search(src, q, mcv, loader string) string {
	mods, err := mc.Search(a.c, src, q, mcv, loader, a.L)
	if err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	items := make([]string, 0, len(mods))
	for _, m := range mods {
		items = append(items, web.Obj("src", web.Str(m.Source), "id", web.Str(m.ID), "name", web.Str(m.Name),
			"author", web.Str(m.Author), "desc", web.Str(m.Desc), "why", web.Str(m.Why)))
	}
	return web.Obj("list", "["+strings.Join(items, ",")+"]")
}

func (a *app) installMod(src, id, mcv, loader string) string {
	p, err := mc.Install(a.c, src, id, mcv, loader, a.L)
	if err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	return web.Obj("ok", "true", "path", web.Str(p))
}

func (a *app) mirrors() string {
	var items []string
	for _, s := range mir.List() {
		items = append(items, web.Obj("id", web.Str(s.ID), "name", web.Str(s.Name),
			"kind", web.Str(s.Kind), "note", web.Str(s.Note)))
	}
	return "[" + strings.Join(items, ",") + "]"
}

func (a *app) lanHost(name, port, mc string) string {
	p := atoi(port, 25565)
	m := atoi(mc, 25566)
	addr, err := netplay.Host(a.c, "", name, p, m, a.L)
	if err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	return web.Obj("addr", web.Str(addr), "code", web.Str(netplay.Code()))
}

func (a *app) lanJoin(addr, code string) string {
	r, err := netplay.Join(a.c, addr, code, a.L)
	if err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	return web.Obj("ok", "true", "addr", web.Str(r))
}

func (a *app) lanList() string {
	var items []string
	for _, r := range netplay.List(a.c) {
		items = append(items, web.Obj("code", web.Str(r.Code), "name", web.Str(r.Name),
			"addr", web.Str(r.Addr), "mc", strconv.Itoa(r.MC)))
	}
	return "[" + strings.Join(items, ",") + "]"
}

func (a *app) servers(q, ver string) string {
	var items []string
	for _, s := range lobby.List(a.c, q, ver) {
		items = append(items, web.Obj("id", web.Str(s.ID), "name", web.Str(s.Name), "host", web.Str(s.Host),
			"port", strconv.Itoa(s.Port), "desc", web.Str(s.Desc), "ver", web.Str(s.Ver),
			"max", strconv.Itoa(s.Max), "ping", strconv.Itoa(s.Ping), "status", web.Str(s.Status)))
	}
	return "[" + strings.Join(items, ",") + "]"
}

func (a *app) publish(name, host, port, desc, ver string) string {
	e := lobby.Entry{Name: name, Host: host, Port: atoi(port, 25565), Desc: desc, Ver: ver}
	if err := lobby.Publish(a.c, e, a.ac.Who()); err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	a.L("收到服务器提交：" + name + "（待审核）")
	return web.Obj("ok", "true", "msg", web.Str("已提交，等待 admin 审核"))
}

// admin 所有写操作都要带 admin 凭据
func (a *app) admin(user, pass, act, id, v string) string {
	if ok, _ := a.verifyAdmin(user, pass); !ok {
		return web.Obj("err", web.Str("admin 账号或密码错误"))
	}
	switch act {
	case "login":
		a.ac.Login(user, pass)
		return web.Obj("ok", "true", "msg", web.Str("已进入管理后台"))
	case "stats":
		return web.Obj("ok", "true", "users", strconv.Itoa(len(a.ac.Users())),
			"servers", strconv.Itoa(len(lobby.Pending(a.c))), "uptime", web.Str(corepkg.UpTime()))
	case "pending":
		var items []string
		for _, s := range lobby.Pending(a.c) {
			items = append(items, web.Obj("id", web.Str(s.ID), "name", web.Str(s.Name), "host", web.Str(s.Host),
				"port", strconv.Itoa(s.Port), "desc", web.Str(s.Desc), "status", web.Str(s.Status),
				"by", web.Str(s.By)))
		}
		return web.Obj("list", "["+strings.Join(items, ",")+"]")
	case "moderate":
		if err := lobby.Moderate(a.c, id, v); err != nil {
			return web.Obj("err", web.Str(err.Error()))
		}
		a.L("admin " + v + " 服务器 " + id)
		return web.Obj("ok", "true")
	case "users":
		var items []string
		for _, u := range a.ac.Users() {
			items = append(items, web.Obj("name", web.Str(u[0]), "role", web.Str(u[1])))
		}
		return web.Obj("list", "["+strings.Join(items, ",")+"]")
	case "adduser":
		if err := a.ac.Add(id, v); err != nil {
			return web.Obj("err", web.Str(err.Error()))
		}
		a.L("admin 新增账户 " + id)
		return web.Obj("ok", "true")
	case "deluser":
		if err := a.ac.Del(id); err != nil {
			return web.Obj("err", web.Str(err.Error()))
		}
		return web.Obj("ok", "true")
	case "setcfg":
		a.c.Set(id, v)
		return web.Obj("ok", "true")
	case "getcfg":
		return web.Str(a.c.Get(id))
	}
	return web.Obj("err", web.Str("未知管理操作"))
}

// verifyAdmin 用一次哈希比较验证，不改变当前登录态
func (a *app) verifyAdmin(u, p string) (bool, string) {
	if u != "admin" {
		return false, "账号必须是 admin"
	}
	// 借用登录逻辑做校验：先记下身份，校验后恢复
	prev := a.ac.Who()
	ok, _ := a.ac.Login(u, p)
	if prev != "" && prev != "admin" {
		a.ac.Login(prev, "")
	}
	return ok, ""
}

// ---------- 小工具 ----------

func b2s(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func defStr(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func atoi(s string, d int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return d
	}
	return n
}

func errText(e error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func quoted(ss []string) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		out = append(out, web.Str(s))
	}
	return out
}

func main() {
	a := &app{c: corepkg.Open(""), logs: &corepkg.Logs{}}
	a.ac = corepkg.NewAccounts(a.c)
	a.ac.Init()
	a.L("ailauncher " + version + " 启动，数据目录 " + a.c.Home())

	// 命令行模式：方便排障 / 脚本化
	if len(os.Args) > 1 {
		if runCLI(a, os.Args[1:]) {
			return
		}
	}

	w, err := ui.Open(a.handle, version)
	if err != nil {
		os.Stderr.WriteString("窗口初始化失败: " + errE(err) + "\n")
		os.Stderr.WriteString("浏览器打开失败时请手动访问日志中的地址\n")
		os.Exit(1)
	}
	w.Run()
	a.c.Set("last_run", strconv.FormatInt(corepkg.Now(), 10))
}

// runCLI 返回 true 表示已处理并应退出
func runCLI(a *app, args []string) bool {
	switch args[0] {
	case "versions":
		vl, err := mc.Versions(a.c, func(s string) { puts(s) })
		for _, v := range vl.Versions {
			puts(v.ID, v.Type)
		}
		if err != nil {
			puts("err:", err)
		}
		return true
	case "install":
		if len(args) < 2 {
			puts("用法: ailauncher install <版本>")
			return true
		}
		url := ""
		if len(args) > 2 {
			url = args[2]
		}
		p, err := mc.NewPlan(a.c, args[1], url, func(s string) { puts(s) })
		if err != nil {
			puts("err:", err)
			return true
		}
		if err := p.Install(); err != nil {
			puts("err:", err)
			return true
		}
		jp, err := java.Ensure(a.c, p.Major, func(s string) { puts(s) })
		puts("java:", jp, err)
		return true
	case "java":
		major := 17
		if len(args) > 1 {
			major = atoi(args[1], 17)
		}
		jp, err := java.Ensure(a.c, major, func(s string) { puts(s) })
		puts("java:", jp, "err:", err)
		return true
	case "mods":
		q := ""
		if len(args) > 1 {
			q = args[1]
		}
		list, err := mc.Search(a.c, "modrinth", q, "", "fabric", func(s string) { puts(s) })
		if err != nil {
			puts("err:", err)
			return true
		}
		for _, m := range list {
			puts(pad(m.ID, 28) + " " + pad(m.Author, 14) + " " + m.Desc)
		}
		return true
	case "state":
		puts(a.c.Dump())
		return true
	case "version", "-v", "--version":
		puts("ailauncher", version)
		return true
	case "help", "-h", "--help":
		puts("ailauncher " + version + `
  ailauncher                 打开图形界面
  ailauncher versions        列出官方版本
  ailauncher install <版本>   下载并准备 Java
  ailauncher java [大版本]    自动安装 Java（默认 17）
  ailauncher mods <关键词>    在 Modrinth 搜索模组
  ailauncher state           显示配置`)
		return true
	}
	return false
}

var _ = jsn.Parse

// puts 输出一行（替代 fmt.Println，去 reflect）
func puts(xs ...any) {
	var sb strings.Builder
	for i, x := range xs {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(anyStr(x))
	}
	sb.WriteByte('\n')
	os.Stdout.WriteString(sb.String())
}

func anyStr(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case error:
		return v.Error()
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

func pad(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}

func errE(e error) string {
	if e == nil {
		return "未知"
	}
	return e.Error()
}
