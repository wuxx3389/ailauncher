package netplay

import (
	"os/exec"
	"errors"
	"io"
	"ailauncher/tcp"
	"strconv"
	"strings"
	"sync"
	"time"

	core "ailauncher/corepkg"
)

// 联机：房主在本机开一个 TCP 转发端口，把外部连接转发到"对局域网开放"的 Minecraft 端口。
// 客户端直接连房主的公网地址（P2P），不经过任何中转服务器。

type Room struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Addr    string `json:"addr"`
	MC      int    `json:"mc"`
	Players int    `json:"players"`
	Mode    string `json:"mode"`
	Time    int64  `json:"time"`
}

var store struct{ mu sync.Mutex }

var (
	mu      sync.Mutex
	ln      *tcp.Listener
	cur     string
	clients int
)

// Code 生成房间码（去掉了易混淆字符）
func Code() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	n := time.Now().UnixNano()
	b := make([]byte, 6)
	for i := range b {
		b[i] = abc[int(n>>(uint(i)*6))%len(abc)]
	}
	return string(b)
}

// LocalIP 内网地址
func LocalIP() string {
	out, err := exec.Command("hostname", "-I").Output()
	if err == nil {
		f := strings.Fields(string(out))
		for _, s := range f {
			if strings.HasPrefix(s, "192.168.") || strings.HasPrefix(s, "10.") {
				return s
			}
		}
		if len(f) > 0 {
			return f[0]
		}
	}
	return "127.0.0.1"
}
func Host(c *core.Cfg, code, name string, port, mcPort int, log func(string)) (string, error) {
	if port == 0 {
		port = 25565
	}
	if mcPort == 0 {
		mcPort = c.Int("mc_port", 25566)
	}
	if code == "" {
		code = Code()
	}
	mu.Lock()
	if ln != nil {
		ln.Close()
	}
	l, err := tcp.Listen(":" + strconv.Itoa(port))
	if err != nil {
		mu.Unlock()
		return "", errors.New(strconv.Itoa(port) + " 端口被占用：" + fmtErr(err))
	}
	ln, cur, clients = l, code, 0
	mu.Unlock()

	host := c.Get("public_host")
	if host == "" {
		host = LocalIP()
	}
	addr := tcp.JoinHostPort(host, strconv.Itoa(port))
	log("房间 " + code + " 已开启：" + addr + " → 127.0.0.1:" + strconv.Itoa(mcPort))
	save(c, Room{Code: code, Name: name, Addr: addr, MC: mcPort, Mode: "p2p", Time: time.Now().Unix()})
	go serve(l, mcPort, log)
	return addr, nil
}

func serve(l *tcp.Listener, mcPort int, log func(string)) {
	for {
		cc, err := l.Accept()
		if err != nil {
			return
		}
		go func(cc *tcp.Conn) {
			defer cc.Close()
			sc, err := tcp.DialTimeout("127.0.0.1:"+strconv.Itoa(mcPort), 4*time.Second)
			if err != nil {
				log("转发失败：本机 " + strconv.Itoa(mcPort) + " 没有在监听，请先在游戏里对局域网开放")
				return
			}
			defer sc.Close()
			mu.Lock()
			clients++
			n := clients
			mu.Unlock()
			log("有玩家接入，当前 " + strconv.Itoa(n) + " 人")
			go pipe(sc, cc)
			pipe(cc, sc)
			mu.Lock()
			clients--
			mu.Unlock()
		}(cc)
	}
}

func pipe(dst, src *tcp.Conn) {
	buf := make([]byte, 16<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			dst.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// Join 连接房间：先探测连通性，再写入 last_server
func Join(c *core.Cfg, codeOrAddr, code string, log func(string)) (string, error) {
	addr := codeOrAddr
	if addr == "" && code != "" {
		for _, r := range List(c) {
			if r.Code == code {
				addr = r.Addr
			}
		}
	}
	if addr == "" {
		return "", errors.New("没找到这个房间，请直接填房主地址 IP:端口")
	}
	if !strings.Contains(addr, ":") {
		addr += ":25565"
	}
	conn, err := tcp.DialTimeout(addr, 5*time.Second)
	if err != nil {
		return "", errors.New("连不上 " + addr + "：" + fmtErr(err) + "（确认房主已开房且端口已放行）")
	}
	conn.Close()
	c.Set("last_server", addr)
	log("联机直连成功：" + addr)
	return addr, nil
}

// List 本地房间记录
func List(c *core.Cfg) []Room {
	store.mu.Lock()
	defer store.mu.Unlock()
	return list(c)
}

func list(c *core.Cfg) []Room {
	var rs []Room
	rs = decodeRooms(c.Get("rooms"))
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && rs[j].Time > rs[j-1].Time; j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
	return rs
}

func save(c *core.Cfg, r Room) {
	store.mu.Lock()
	rs := list(c)
	dup := false
	for i := range rs {
		if rs[i].Code == r.Code {
			rs[i], dup = r, true
		}
	}
	if !dup {
		rs = append(rs, r)
	}
	if len(rs) > 12 {
		rs = rs[len(rs)-12:]
	}
	store.mu.Unlock()
	c.Set("rooms", encodeRooms(rs))
}

var _ = io.Copy

// ---------- 管道分隔行格式存取 ----------

func encodeRooms(rs []Room) string {
	var sb strings.Builder
	for _, r := range rs {
		f := []string{r.Code, r.Name, r.Addr, strconv.Itoa(r.MC), strconv.Itoa(r.Players),
			r.Mode, strconv.FormatInt(r.Time, 10)}
		for i := range f {
			f[i] = strings.NewReplacer("|", "/", "\n", " ").Replace(f[i])
		}
		sb.WriteString(strings.Join(f, "|") + "\n")
	}
	return sb.String()
}

func decodeRooms(s string) []Room {
	var rs []Room
	for _, ln := range strings.Split(s, "\n") {
		f := strings.Split(ln, "|")
		if len(f) < 7 {
			continue
		}
		mc, _ := strconv.Atoi(f[3])
		pl, _ := strconv.Atoi(f[4])
		tm, _ := strconv.ParseInt(f[6], 10, 64)
		rs = append(rs, Room{Code: f[0], Name: f[1], Addr: f[2], MC: mc, Players: pl, Mode: f[5], Time: tm})
	}
	return rs
}

// fmtErr 任意错误转字符串
func fmtErr(e error) string {
	if e == nil {
		return "未知"
	}
	return e.Error()
}
