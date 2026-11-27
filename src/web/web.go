package web

import (
	"os"
	"bufio"
	"io"
	"ailauncher/tcp"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 极简 RPC over TCP：一行 JSON 请求 {"m":"Launch","a":{...}}，一行 JSON 响应。
// 只监听 127.0.0.1，随机端口，通过 webview 的 Bind 把端口交给前端。

type Handler func(method string, arg []byte) []byte

var (
	ln      *tcp.Listener
	once    sync.Once
	addr    string
	hit     int64 // 最近一次页面访问时间（Unix 秒），用于桌面端判断浏览器是否还开着
	serveEr error

	// Version 由 main 注入，用于响应头（便于用户/排查确认在跑哪一版）
	Version = "1.2"
)

// Err 返回 Serve 失败原因（端口被占用等）
func Err() error { return serveEr }

// Alive 最近 8 秒内是否有页面请求
func Alive() bool {
	n := atomic.LoadInt64(&hit)
	return n > 0 && time.Now().Unix()-n < 8
}

// Serve 启动本地服务。GET / 返回页面（page），POST / 处理 RPC。
// 页面由本服务同源提供，避免 data: URL 页面 XHR 被浏览器禁止的问题。
func Serve(h Handler, page string) (string, error) {
	once.Do(func() {
		pg = page
		a0 := "127.0.0.1:0"
		if p := os.Getenv("AIL_PORT"); p != "" {
			a0 = "127.0.0.1:" + p
		}
		l, err := tcp.Listen(a0)
		if err != nil {
			serveEr = err
			return
		}
		ln, addr = l, "127.0.0.1:"+strconv.Itoa(l.Port)
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go loop(c, h)
			}
		}()
	})
	if serveEr != nil {
		return "", serveEr
	}
	return addr, nil
}

var pg string

func loop(c *tcp.Conn, h Handler) {
	defer c.Close()
	br := bufio.NewReaderSize(c, 8192)
	for {
		if !serveOne(c, br, h) {
			return
		}
	}
}

// serveOne 处理单个 HTTP 请求，返回 false 表示连接应关闭。
// 极简 HTTP 服务端：读到头结束（\r\n\r\n），取 Content-Length，再读完整请求体。
// 支持 keep-alive：处理完不关连接，继续等下一个请求（浏览器会复用连接）。
func serveOne(c *tcp.Conn, br *bufio.Reader, h Handler) bool {
	c.SetReadDeadline(time.Now().Add(30 * time.Second))
	clen := -1
	first := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return false
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break // 头结束
		}
		if first == "" {
			first = line
		}
		if len(line) > 15 && strings.EqualFold(line[:14], "content-length") {
			if i := strings.IndexByte(line, ':'); i > 0 {
				clen, _ = strconv.Atoi(strings.TrimSpace(line[i+1:]))
			}
		}
	}
	// CORS 预检：直接放行
	if strings.HasPrefix(first, "OPTIONS") {
		c.Write([]byte("HTTP/1.1 204 No Content\r\nAccess-Control-Allow-Origin: *\r\nAccess-Control-Allow-Methods: POST, OPTIONS\r\nAccess-Control-Allow-Headers: *\r\nConnection: close\r\n\r\n"))
		return false
	}
	// GET / 返回页面本体（同源，前端 XHR 不再有跨源问题）
	if strings.HasPrefix(first, "GET") {
		atomic.StoreInt64(&hit, time.Now().Unix())
		body := []byte(pg)
		c.SetWriteDeadline(time.Now().Add(60 * time.Second))
		c.Write([]byte("HTTP/1.1 200 OK\r\nX-Ailauncher: " + Version + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: " +
			strconv.Itoa(len(body)) + "\r\nConnection: keep-alive\r\n\r\n"))
		c.Write(body)
		return true
	}
	if clen < 0 || clen > 8<<20 {
		return false
	}
	buf := make([]byte, clen)
	if clen > 0 {
		if _, err := io.ReadFull(br, buf); err != nil {
			return false
		}
	}
	atomic.StoreInt64(&hit, time.Now().Unix())
	out := h(Field(buf, "m"), buf)
	c.SetWriteDeadline(time.Now().Add(60 * time.Second))
	c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nAccess-Control-Allow-Origin: *\r\nAccess-Control-Allow-Headers: *\r\nContent-Length: " +
		strconv.Itoa(len(out)+1) + "\r\nConnection: keep-alive\r\n\r\n"))
	c.Write(out)
	c.Write([]byte("\n"))
	return true
}

// ---------- 极简 JSON 读写（请求体只含 method + 扁平的字符串/数字参数） ----------

// Field 从请求里取顶层字符串字段
func Field(b []byte, key string) string {
	k := `"` + key + `"`
	i := strings.Index(string(b), k)
	if i < 0 {
		return ""
	}
	rest := string(b)[i+len(k):]
	j := strings.IndexByte(rest, ':')
	if j < 0 {
		return ""
	}
	rest = strings.TrimLeft(rest[j+1:], " \r\n\t")
	if strings.HasPrefix(rest, `"`) {
		rest = rest[1:]
		end := 0
		for end < len(rest) {
			if rest[end] == '\\' {
				end += 2
				continue
			}
			if rest[end] == '"' {
				break
			}
			end++
		}
		s := rest[:end]
		s = strings.ReplaceAll(s, `\"`, `"`)
		s = strings.ReplaceAll(s, `\\`, `\`)
		s = strings.ReplaceAll(s, `\n`, "\n")
		return s
	}
	// 数字
	end := 0
	for end < len(rest) && (rest[end] == '-' || (rest[end] >= '0' && rest[end] <= '9') || rest[end] == '.') {
		end++
	}
	return rest[:end]
}

// Quote 生成安全的 JSON 字符串
func Quote(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if r < 0x20 {
				sb.WriteString(`\u` + hex4(int(r)))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// Obj 拼 JSON 对象
func Obj(kv ...string) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i := 0; i+1 < len(kv); i += 2 {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(Quote(kv[i]))
		sb.WriteByte(':')
		sb.WriteString(kv[i+1])
	}
	sb.WriteByte('}')
	return sb.String()
}

// Str 值包装
func Str(s string) string { return Quote(s) }

// Arr 数组包装
func Arr(items []string) string {
	return "[" + strings.Join(items, ",") + "]"
}

// ---------- 外部进程 ----------

// Detach 让子进程脱离父进程（Windows 用 DETACHED_PROCESS）
func Detach(cmd *exec.Cmd) { detach(cmd) }

// SortedKeys 排序 map 键
func SortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

var _ = io.Copy

// hex4 4 位十六进制（JSON \u 转义用）
func hex4(n int) string {
	const h = "0123456789abcdef"
	return string([]byte{h[(n>>12)&15], h[(n>>8)&15], h[(n>>4)&15], h[n&15]})
}
