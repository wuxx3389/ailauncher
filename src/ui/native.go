//go:build !android

package ui

// 桌面端自绘原生 UI：无浏览器、无 HTML，软件渲染窗口（X11 / Win32）

import (
	"os"
	"sync"
	"time"

	"ailauncher/jsn"
	"ailauncher/web"
)

const (
	sidebarW = 150
	pageW    = 960 - sidebarW
)

var (
	rpcMu  sync.Mutex
	pending []func()
)

// rpc 异步执行一次后端调用，完成后把回调排入主循环
func (a *AppUI) rpc(method, arg string, done func(res string)) {
	go func() {
		rpcMu.Lock()
		res := a.h(method, arg)
		rpcMu.Unlock()
		if done == nil {
			return
		}
		mu.Lock()
		pending = append(pending, func() { done(res) })
		mu.Unlock()
	}()
}

var mu sync.Mutex

func drainPending() {
	mu.Lock()
	ps := pending
	pending = nil
	mu.Unlock()
	for _, p := range ps {
		p()
	}
}

// Open 创建原生窗口（替代浏览器方案）
func Open(h web.Handler, version string) (*Window, error) {
	w := &Window{ui: NewAppUI(h, version)}
	if err := w.natOpen(); err != nil {
		return nil, err
	}
	w.ui.bootstrap()
	go w.ui.background()
	return w, nil
}

type Window struct {
	ui   *AppUI
	pf   platform
	last time.Time
}

type platform interface {
	blit(px []byte)
	poll(ev *Events) bool // false = 窗口关闭
	setTitle(s string)
	size() (int, int)
}

// Run 主事件循环，阻塞到窗口关闭
func (w *Window) Run() {
	cw, ch := w.pf.size()
	cvs := NewCanvas(cw, ch)
	ev := &Events{}
	// 16ms 轮询（约 60fps 上限），空闲时只画一次，避免空转吃满 CPU
	tick := time.NewTicker(16 * time.Millisecond)
	defer tick.Stop()
	alive := true
	lastMX, lastMY := -1, -1
	for alive {
		<-tick.C
		frame++
		ev.Click, ev.Release, ev.Wheel, ev.Key, ev.Back, ev.Enter, ev.Closed = false, false, 0, 0, false, false, false
		ev.Esc, ev.Paste = false, false
		for i := 0; i < 24; i++ {
			if !w.pf.poll(ev) {
				alive = false
			}
			// 只保留最后一个运动位置，点击/滚轮/按键合并即可
			if !ev.Click && !ev.Release && ev.Wheel == 0 && ev.Key == 0 && !ev.Back && !ev.Enter &&
				!ev.Esc && !ev.Paste && !ev.Closed {
				break
			}
		}
		drainPending()
		// 窗口尺寸可能因 DPI 变化/拖动改变，尺寸变了就重建画布
		if nw, nh := w.pf.size(); nw != cw || nh != ch {
			cw, ch = nw, nh
			cvs = NewCanvas(cw, ch)
			lastMX, lastMY = -1, -1
		}
		quiet := !ev.Click && !ev.Release && ev.Wheel == 0 && ev.Key == 0 && !ev.Back && !ev.Enter &&
			!ev.Esc && !ev.Paste && ev.MX == lastMX && ev.MY == lastMY
		if !quiet || frame%8 == 0 {
			lastMX, lastMY = ev.MX, ev.MY
			w.ui.draw(cvs, ev)
			w.pf.blit(cvs.px)
		}
		if ev.Closed {
			break
		}
	}
	os.Exit(0)
}

// background 周期性刷新服务器延迟与日志
func (a *AppUI) background() {
	for {
		time.Sleep(5 * time.Second)
		a.refreshServers()
		a.refreshLog()
	}
}

func (a *AppUI) bootstrap() {
	a.rpc("State", "{}", func(res string) { a.state = jmap(res) })
	a.rpc("Versions", "{}", func(res string) {
		v, err := jsn.ParseStr(res)
		if err != nil {
			return
		}
		l := v.Get("list")
		if l == nil {
			return
		}
		out := []string{}
		for i := 0; i < l.Len() && i < 400; i++ {
			id := l.At(i).Get("id").S2("")
			tp := l.At(i).Get("type").S2("")
			out = append(out, id+"|"+tp)
		}
		a.verList = out
	})
	a.refreshLog()
	a.refreshServers()
	a.refreshMods()
}

func (a *AppUI) refreshLog() {
	a.rpc("Log", "{}", func(res string) {
		if v, err := jsn.ParseStr(res); err == nil {
			a.log = v.S2("")
		}
	})
}

func (a *AppUI) refreshServers() {
	a.rpc("Servers", "{}", func(res string) {
		v, err := jsn.ParseStr(res)
		if err != nil {
			return
		}
		out := []string{}
		for i := 0; i < v.Len(); i++ {
			e := v.At(i)
			out = append(out, e.Get("name").S2("")+"|"+e.Get("host").S2("")+"|"+e.Get("desc").S2("")+
				"|"+itoa(e.Get("ping").I(0))+"ms|"+e.Get("status").S2(""))
		}
		a.srvList = out
	})
}

func (a *AppUI) refreshMods() {
	a.rpc("Mods", "{}", func(res string) {
		v, err := jsn.ParseStr(res)
		if err != nil {
			return
		}
		out := []string{}
		for i := 0; i < v.Len(); i++ {
			out = append(out, v.At(i).S2(""))
		}
		a.modList = out
	})
}

func jmap(s string) map[string]string {
	v, err := jsn.ParseStr(s)
	if err != nil {
		return nil
	}
	m := map[string]string{}
	for _, k := range []string{"user", "admin", "plat", "home", "player", "mirror", "mem", "last", "ver"} {
		m[k] = v.Get(k).S2("")
	}
	return m
}

// ---- 页面绘制 ----

var navItems = []string{"总览", "版本", "模组", "联机", "服务器", "设置", "管理"}

func (a *AppUI) draw(c *Canvas, ev *Events) {
	c.Clear(cBg)
	if ev.Wheel != 0 {
		switch a.page {
		case 1:
			a.verScroll = clamp(a.verScroll-ev.Wheel*40, 0, 99999)
		case 2:
			a.modScroll = clamp(a.modScroll-ev.Wheel*40, 0, 99999)
		case 4:
			a.srvScroll = clamp(a.srvScroll-ev.Wheel*40, 0, 99999)
		default:
			a.logScroll = clamp(a.logScroll-ev.Wheel*40, 0, 99999)
		}
	}
	// 顶栏
	c.Rect(0, 0, 960, 44, cDark)
	c.Rect(0, 44, 960, 1, cBorder)
	c.Text(24, 14, "ailauncher", cGreen)
	vt := "v" + a.ver
	c.Text(24+c.TextW("ailauncher")+12, 18, vt, cDim)
	if a.state != nil {
		who := "游客"
		if a.state["user"] != "" {
			who = a.state["user"]
		}
		c.Text(960-c.TextW(who)-24, 14, who, cDim)
	}
	// 侧栏
	c.Rect(0, 44, sidebarW, 640-44, cDark)
	for i, n := range navItems {
		y := 64 + i*52
		if i == a.page {
			c.RRect(10, y-6, sidebarW-20, 40, 8, cPanel2)
			c.Rect(10, y-6, 3, 40, cGreen)
		}
		clicked := false
		c.Text(28, y+4, n, cText)
		if ev.Click && ev.MX >= 10 && ev.MX < sidebarW-10 && ev.MY >= y-6 && ev.MY < y+34 {
			clicked = true
		}
		if clicked {
			a.page = i
			a.refreshLog()
		}
	}
	// 内容区
	switch a.page {
	case 0:
		a.pageHome(c, ev)
	case 1:
		a.pageVersions(c, ev)
	case 2:
		a.pageMods(c, ev)
	case 3:
		a.pageNetplay(c, ev)
	case 4:
		a.pageServers(c, ev)
	case 5:
		a.pageSettings(c, ev)
	case 6:
		a.pageAdmin(c, ev)
	}
	// 滚动条区域裁剪提示：内容区覆盖底部
	if a.state != nil && a.busy {
		c.RRect(760, 12, 160, 24, 6, cPanel2)
		c.TextC(760, 17, 160, "加载中…", cWarn)
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

var btnModSearch = Button{Col: cBlue}
var btnLaunch = Button{Col: cBlue}
var btnOther = Button{Col: cPanel2}
var btnClear = Button{Col: cPanel2}
var btnRefresh = Button{Col: cPanel2}

func (a *AppUI) pageHome(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "总览", cText)
	c.Text(X+c.TextW("总览")+16, 70, "直连官方源 · 无中转", cDim)
	// 指标卡
	cards := []string{"官方版本", "推荐服务器", "上次版本", "下载源"}
	vals := []string{"—", "—", "—", "官方"}
	if a.state != nil {
		vals[3] = map[string]string{"official": "官方", "bmclapi": "国内镜像"}[a.state["mirror"]]
		if a.state["last"] != "" {
			vals[2] = a.state["last"]
		}
	}
	if len(a.verList) > 0 {
		vals[0] = itoa(len(a.verList))
	}
	if len(a.srvList) > 0 {
		vals[1] = itoa(len(a.srvList))
	}
	for i := 0; i < 4; i++ {
		x := X + i*192
		c.RRect(x, 100, 176, 84, 10, cPanel)
		c.Border(x, 100, 176, 84, cBorder)
		c.TextC(x, 112, 176, vals[i], cGreen)
		c.TextC(x, 148, 176, cards[i], cDim)
	}
	// 快速开始
	c.RRect(X, 208, 700, 120, 10, cPanel)
	c.Border(X, 208, 700, 120, cBorder)
	c.Text(X+20, 224, "快速开始", cText)
	if a.verSel < len(a.verList) {
		parts := split2(a.verList[a.verSel])
		c.Text(X+20, 252, parts, cDim)
	}
	btnLaunch.X, btnLaunch.Y, btnLaunch.W, btnLaunch.H = X+20, 276, 150, 36
	btnLaunch.Label = "下载并启动"
	btnLaunch.Draw(c, ev)
	if btnLaunch.Fire && !a.busy {
		a.busy = true
		ver := a.curVer()
		a.rpc("Launch", web.Obj("ver", web.Str(ver)), func(res string) {
			a.busy = false
			a.refreshLog()
		})
	}
	btnOther.X, btnOther.Y, btnOther.W, btnOther.H = X+186, 276, 120, 36
	btnOther.Label = "其他版本 →"
	btnOther.Draw(c, ev)
	if btnOther.Fire {
		a.page = 1
	}
	// 日志
	c.RRect(X, 348, 700, 260, 10, cPanel)
	c.Border(X, 348, 700, 260, cBorder)
	c.Text(X+20, 360, "运行日志", cText)
	btnClear.X, btnClear.Y, btnClear.W, btnClear.H = X+590, 356, 90, 26
	btnClear.Label = "清空"
	btnClear.Draw(c, ev)
	if btnClear.Fire {
		a.rpc("ClearLog", "{}", func(string) { a.log = "" })
	}
	a.drawLog(c, X+20, 392, 660, 200)
}

func (a *AppUI) drawLog(c *Canvas, x, y, w, h int) {
	c.Rect(x, y, w, h, cDark)
	c.Border(x, y, w, h, cBorder)
	lines := wrapText(a.log, w-24)
	maxLines := h / 18
	vis := lines
	if len(lines) > maxLines {
		st := clamp(len(lines)-maxLines-a.logScroll/18, 0, len(lines)-maxLines)
		vis = lines[st : st+maxLines]
	}
	for i, ln := range vis {
		c.Text(x+10, y+10+i*18, ln, cDim)
	}
}

// curVer2 取当前选中 MC 版本，无则回退 1.20.1（模组搜索用）
func (a *AppUI) curVer2() string {
	if v := a.curVer(); v != "" {
		return v
	}
	return "1.20.1"
}

func (a *AppUI) curVer() string {
	if a.verSel < len(a.verList) {
		return split2(a.verList[a.verSel])
	}
	return ""
}

func (a *AppUI) pageVersions(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "版本", cText)
	c.Text(X+c.TextW("版本")+16, 70, itoa(len(a.verList))+" 个官方版本 · 点击直接启动", cDim)
	btnRefresh.X, btnRefresh.Y, btnRefresh.W, btnRefresh.H = X+560, 56, 110, 30
	btnRefresh.Label = "刷新"
	btnRefresh.Draw(c, ev)
	if btnRefresh.Fire {
		a.verList = nil
		a.bootstrap()
	}
	y0 := 104
	for i := a.verScroll / 44; i < len(a.verList); i++ {
		y := y0 + (i-a.verScroll/44)*44
		if y > 620 {
			break
		}
		if y < y0-44 {
			continue
		}
		id := split2(a.verList[i])
		hover := ev.MX >= X && ev.MX < X+690 && ev.MY >= y && ev.MY < y+38
		if hover {
			c.RRect(X, y, 690, 38, 8, cPanel2)
		} else {
			c.RRect(X, y, 690, 38, 8, cPanel)
		}
		c.Text(X+14, y+11, id, cText)
		if i < 3 {
			c.Text(X+240, y+11, "最新", cGreen)
		}
		b := Button{X: X + 570, Y: y + 5, W: 100, H: 28, Label: "启动", Col: cBlue}
		b.Draw(c, ev)
		if b.Fire && !a.busy {
			a.busy = true
			a.rpc("Launch", web.Obj("ver", web.Str(id)), func(string) { a.busy = false; a.refreshLog() })
		}
	}
}

func (a *AppUI) pageMods(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "模组", cText)
	c.Text(X+c.TextW("模组")+16, 70, "搜索 + 精选推荐，均可一键安装", cDim)
	// 搜索框（v1.2 恢复搜索，与推荐共存）
	if a.modSearchBuf.MaxLen == 0 {
		a.modSearchBuf.MaxLen = 40
		a.modSearchBuf.Label = "搜索模组（Modrinth，回车或点搜索）"
	}
	a.modSearchBuf.X, a.modSearchBuf.Y, a.modSearchBuf.W = X, 96, 380
	a.modSearchBuf.Draw(c, ev)
	btnModSearch.X, btnModSearch.Y, btnModSearch.W, btnModSearch.H = X+396, 96, 100, 34
	btnModSearch.Label = "搜索"
	btnModSearch.Draw(c, ev)
	if btnModSearch.Fire && !a.modSearching && string(a.modSearchBuf.Buf) != "" {
		a.doModSearch()
	}
	if a.modSearching {
		c.Text(X+520, 106, "搜索中…", cWarn)
	}
	if len(a.modSearchList) > 0 {
		a.drawModResults(c, ev, X)
	} else {
		a.drawModRecs(c, ev, X)
	}
}

// doModSearch 调 Search RPC（默认 Modrinth，MC 版本跟当前选择，加载器 fabric 优先）
func (a *AppUI) doModSearch() {
	a.modSearching = true
	a.modSearchList = nil
	q := string(a.modSearchBuf.Buf)
	mc := a.curVer()
	if mc == "" {
		mc = "1.20.1"
	}
	a.rpc("Search", web.Obj("src", web.Str("modrinth"), "q", web.Str(q), "mc", web.Str(mc), "loader", web.Str("fabric")),
		func(res string) {
			a.modSearching = false
			v, err := jsn.ParseStr(res)
			if err != nil {
				return
			}
			l := v.Get("list")
			if l == nil {
				return
			}
			out := []string{}
			for i := 0; i < l.Len() && i < 30; i++ {
				e := l.At(i)
				out = append(out, e.Get("name").S2("")+"|"+e.Get("desc").S2("")+"|"+
					e.Get("src").S2("")+"|"+e.Get("id").S2(""))
			}
			a.modSearchList = out
		})
}

// drawModResults 搜索结果列表（带一键安装）
func (a *AppUI) drawModResults(c *Canvas, ev *Events, X int) {
	sec := "搜索结果 · " + itoa(len(a.modSearchList)) + " 条"
	c.Text(X, 148, sec, cGreen)
	for i := a.modScroll / 64; i < len(a.modSearchList); i++ {
		y := 172 + (i-a.modScroll/64)*64
		if y > 600 {
			break
		}
		p := splitN(a.modSearchList[i], 4)
		if len(p) < 4 {
			continue
		}
		c.RRect(X, y, 690, 56, 10, cPanel)
		c.Border(X, y, 690, 56, cBorder)
		c.Text(X+16, y+8, p[0], cText)
		w := c.TextW(p[0])
		for _, ln := range wrapText(p[1], 400) {
			c.Text(X+16, y+28, ln, cDim)
			break
		}
		b := Button{X: X + 570, Y: y + 13, W: 100, H: 30, Label: "一键安装", Col: cGreen}
		b.Draw(c, ev)
		if b.Fire && !a.busy {
			a.busy = true
			a.rpc("InstallMod", web.Obj("src", web.Str(p[2]), "id", web.Str(p[3]), "mc", web.Str(a.curVer2()), "loader", web.Str("fabric")),
				func(string) { a.busy = false; a.refreshLog() })
		}
		_ = w
	}
}

// drawModRecs 原精选推荐列表
func (a *AppUI) drawModRecs(c *Canvas, ev *Events, X int) {
	c.Text(X, 148, "精选推荐", cGreen)
	for i := a.modScroll / 84; i < len(a.modList); i++ {
		y := 172 + (i-a.modScroll/84)*84
		if y > 640 {
			break
		}
		p := splitN(a.modList[i], 6)
		if len(p) < 6 {
			continue
		}
		c.RRect(X, y, 690, 76, 10, cPanel)
		c.Border(X, y, 690, 76, cBorder)
		c.Text(X+16, y+10, p[0], cText)
		c.Text(X+16+c.TextW(p[0])+12, y+14, p[4]+" · "+p[5], cGreen)
		for _, ln := range wrapText(p[1], 520) {
			c.Text(X+16, y+34, ln, cDim)
		}
		b := Button{X: X + 560, Y: y + 22, W: 110, H: 32, Label: "一键安装", Col: cGreen}
		b.Draw(c, ev)
		if b.Fire && !a.busy {
			a.busy = true
			a.rpc("InstallMod", web.Obj("src", web.Str(p[2]), "id", web.Str(p[3]), "mc", web.Str(p[4]), "loader", web.Str(p[5])),
				func(string) { a.busy = false; a.refreshLog() })
		}
	}
	if len(a.modList) == 0 {
		c.Text(X, 120, "加载中…", cDim)
	}
}

func (a *AppUI) pageNetplay(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "联机", cText)
	c.Text(X+c.TextW("联机")+16, 70, "局域网 / 演示房间", cDim)
	// 创建房间
	c.RRect(X, 100, 335, 240, 10, cPanel)
	c.Border(X, 100, 335, 240, cBorder)
	a.inPubName.X, a.inPubName.Y, a.inPubName.W = X + 20, 148, 280
	a.inPubName.Label = "房间名"
	a.inPubName.Draw(c, ev)
	a.inPubHost.X, a.inPubHost.Y, a.inPubHost.W = X + 20, 208, 280
	a.inPubHost.Label = "地址 (host:port)"
	a.inPubHost.Draw(c, ev)
	b := Button{X: X + 20, Y: 252, W: 130, H: 34, Label: "创建房间", Col: cBlue}
	b.Draw(c, ev)
	if b.Fire {
		a.rpc("Publish", web.Obj("name", web.Str(string(a.inPubName.Buf)), "host", web.Str(string(a.inPubHost.Buf)),
			"port", web.Str(string(a.inPubPort.Buf)), "desc", web.Str(string(a.inPubDesc.Buf)), "ver", web.Str(a.curVer())),
			func(string) { a.refreshLog() })
	}
	// 加入房间
	c.RRect(X+355, 100, 335, 240, 10, cPanel)
	c.Border(X+355, 100, 335, 240, cBorder)
	a.inHost.X, a.inHost.Y, a.inHost.W = X + 375, 148, 280
	a.inHost.Label = "主机地址"
	a.inHost.Draw(c, ev)
	a.inPort.X, a.inPort.Y, a.inPort.W = X + 375, 208, 130
	a.inPort.Label = "端口"
	a.inPort.Draw(c, ev)
	a.inCode.X, a.inCode.Y, a.inCode.W = X + 525, 208, 130
	a.inCode.Label = "校验码"
	a.inCode.Draw(c, ev)
	b2 := Button{X: X + 375, Y: 252, W: 130, H: 34, Label: "加入房间", Col: cGreen}
	b2.Draw(c, ev)
	if b2.Fire {
		a.rpc("LanJoin", web.Obj("addr", web.Str(string(a.inHost.Buf)+":"+string(a.inPort.Buf)), "code", web.Str(string(a.inCode.Buf))),
			func(string) { a.refreshLog() })
	}
	// 房间列表
	c.RRect(X, 360, 690, 250, 10, cPanel)
	c.Border(X, 360, 690, 250, cBorder)
	c.Text(X+16, 372, "局域网房间", cText)
	for i, ln := range a.lanList {
		if i > 9 {
			break
		}
		c.Text(X+16, 398+i*20, ln, cDim)
	}
	if len(a.lanList) == 0 {
		c.Text(X+16, 398, "暂无房间（演示数据待接入）", cDim)
	}
}

func (a *AppUI) pageServers(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "服务器", cText)
	c.Text(X+c.TextW("服务器")+16, 70, "服务器大厅 · admin 可审核玩家发布", cDim)
	btnRefresh.X, btnRefresh.Y, btnRefresh.W, btnRefresh.H = X+560, 56, 110, 30
	btnRefresh.Label = "刷新列表"
	btnRefresh.Draw(c, ev)
	if btnRefresh.Fire {
		a.refreshServers()
	}
	for i := a.srvScroll / 64; i < len(a.srvList); i++ {
		y := 100 + (i-a.srvScroll/64)*64
		if y > 630 {
			break
		}
		p := splitN(a.srvList[i], 5)
		if len(p) < 5 {
			continue
		}
		c.RRect(X, y, 690, 56, 10, cPanel)
		c.Border(X, y, 690, 56, cBorder)
		c.Text(X+16, y+8, p[0], cText)
		c.Text(X+16+c.TextW(p[0])+12, y+12, p[1], cDim)
		for _, ln := range wrapText(p[2], 420) {
			if ln != "" {
				c.Text(X+16, y+30, ln, cDim)
			}
		}
		st := "已审核"
		col := cGreen
		if p[4] == "pending" {
			st = "待审核"
			col = cWarn
		}
		c.Text(X+470, y+12, st, col)
		c.Text(X+470, y+32, p[3], cDim)
		b := Button{X: X + 570, Y: y + 13, W: 100, H: 30, Label: "复制地址", Col: cPanel2}
		b.Draw(c, ev)
		if b.Fire {
			a.rpc("SetCfg", web.Obj("k", web.Str("clipboard"), "v", web.Str(p[1])), func(string) { a.refreshLog() })
		}
	}
}

func (a *AppUI) pageSettings(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "设置", cText)
	// 玩家名
	a.inPlayer.X, a.inPlayer.Y, a.inPlayer.W = X, 128, 300
	a.inPlayer.Label = "玩家名"
	if a.inPlayer.Buf == nil && a.state != nil {
		d := []rune(a.state["player"])
		if len(d) == 0 {
			d = []rune("Steve")
		}
		a.inPlayer.Buf = d
	}
	a.inPlayer.Draw(c, ev)
	// 内存
	cyc := &Cycle{X: X + 340, Y: 128, W: 240, Label: "内存分配", Options: []string{"1024 MB", "2048 MB", "4096 MB", "8192 MB"}}
	if a.state != nil {
		cyc.Idx = clamp((atoi(a.state["mem"])-1)/1024, 0, 3)
	}
	cyc.Draw(c, ev)
	// 镜像
	cyc2 := &Cycle{X: X, Y: 208, W: 300, Label: "下载源", Options: []string{"官方源 (Mojang/Adoptium)", "国内镜像 (BMCLAPI)"}}
	if a.state != nil && a.state["mirror"] == "bmclapi" {
		cyc2.Idx = 1
	}
	cyc2.Draw(c, ev)
	b := Button{X: X, Y: 260, W: 130, H: 36, Label: "保存设置", Col: cGreen}
	b.Draw(c, ev)
	if b.Fire {
		mir := "official"
		if cyc2.Idx == 1 {
			mir = "bmclapi"
		}
		mem := []string{"1024", "2048", "4096", "8192"}[cyc.Idx]
		a.rpc("SetCfg", web.Obj("k", web.Str("player"), "v", web.Str(string(a.inPlayer.Buf))), nil)
		a.rpc("SetCfg", web.Obj("k", web.Str("mirror"), "v", web.Str(mir)), nil)
		a.rpc("SetCfg", web.Obj("k", web.Str("mem_mb"), "v", web.Str(mem)), func(string) { a.bootstrap(); a.refreshLog() })
	}
	b2 := Button{X: X + 150, Y: 260, W: 130, H: 36, Label: "打开数据目录", Col: cPanel2}
	b2.Draw(c, ev)
	if b2.Fire {
		a.rpc("OpenHome", "{}", nil)
	}
	if a.state != nil {
		c.Text(X, 330, "数据目录："+a.state["home"], cDim)
	}
}

func (a *AppUI) pageAdmin(c *Canvas, ev *Events) {
	X := sidebarW + 24
	c.Text(X, 66, "管理", cText)
	if !a.admin {
		a.inUser.X, a.inUser.Y, a.inUser.W = X, 128, 300
		a.inUser.Label = "账户"
		a.inUser.Draw(c, ev)
		a.inPass.X, a.inPass.Y, a.inPass.W = X, 208, 300
		a.inPass.Label = "密码"
		a.inPass.Draw(c, ev)
		b := Button{X: X, Y: 260, W: 130, H: 36, Label: "登录", Col: cBlue}
		b.Draw(c, ev)
		if b.Fire {
			a.rpc("Login", web.Obj("user", web.Str(string(a.inUser.Buf)), "pass", web.Str(string(a.inPass.Buf))),
				func(string) { a.bootstrap() })
		}
		return
	}
	c.Text(X, 96, "管理员模式 · 待审核服务器", cGreen)
	a.refreshPending()
	for i, ln := range a.pendList {
		if i > 7 {
			break
		}
		y := 130 + i*52
		p := splitN(ln, 3)
		if len(p) < 3 {
			continue
		}
		c.RRect(X, y, 690, 44, 8, cPanel)
		c.Text(X+14, y+14, p[1], cText)
		c.Text(X+240, y+14, p[2], cDim)
		ok := Button{X: X + 480, Y: y + 7, W: 90, H: 30, Label: "通过", Col: cGreen}
		ok.Draw(c, ev)
		no := Button{X: X + 585, Y: y + 7, W: 90, H: 30, Label: "拒绝", Col: cRed}
		no.Draw(c, ev)
		if ok.Fire {
			a.rpc("Admin", web.Obj("act", web.Str("approve"), "id", web.Str(p[0])), func(string) { a.refreshLog() })
		}
		if no.Fire {
			a.rpc("Admin", web.Obj("act", web.Str("reject"), "id", web.Str(p[0])), func(string) { a.refreshLog() })
		}
	}
	b := Button{X: X + 560, Y: 56, W: 110, H: 30, Label: "退出登录", Col: cPanel2}
	b.Draw(c, ev)
	if b.Fire {
		a.rpc("Logout", "{}", func(string) { a.bootstrap() })
	}
}

func (a *AppUI) refreshPending() {
	if a.pendList != nil {
		return
	}
	a.rpc("Admin", web.Obj("act", web.Str("list")), func(res string) {
		v, err := jsn.ParseStr(res)
		if err != nil {
			a.pendList = []string{}
			return
		}
		out := []string{}
		for i := 0; i < v.Len(); i++ {
			e := v.At(i)
			out = append(out, e.Get("id").S2("")+"|"+e.Get("name").S2("")+"|"+e.Get("host").S2(""))
		}
		a.pendList = out
	})
}

// ---- 工具 ----
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func split2(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '|' {
			return s[:i]
		}
	}
	return s
}

func splitN(s string, n int) []string {
	out := make([]string, 0, n)
	cur := []byte{}
	for i := 0; i < len(s); i++ {
		if s[i] == '|' {
			out = append(out, string(cur))
			cur = cur[:0]
		} else {
			cur = append(cur, s[i])
		}
	}
	out = append(out, string(cur))
	return out
}

const maxCols = 640

func wrapText(s string, w int) []string {
	if w > maxCols {
		w = maxCols
	}
	lines := []string{}
	cur := ""
	cw := 0
	for _, r := range s {
		rw := 8
		if g, ok := glyphs[r]; ok && g.wide {
			rw = 16
		}
		if r == '\n' || cw+rw > w {
			lines = append(lines, cur)
			cur = ""
			cw = 0
			if r == '\n' {
				continue
			}
		}
		cur += string(r)
		cw += rw
	}
	lines = append(lines, cur)
	return lines
}
