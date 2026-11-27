package corepkg

import (
	"io"
	"crypto/sha256"
	"ailauncher/jsn"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"ailauncher/down"
	"time"
)

// ---------- 配置 ----------

// Cfg 键值配置，落盘为 JSON
type Cfg struct {
	path string
	root string
	mu   sync.RWMutex
	m    map[string]string
}

func Open(home string) *Cfg {
	if home == "" {
		home = DefaultHome()
	}
	c := &Cfg{root: home, path: filepath.Join(home, "ailauncher.json"), m: map[string]string{}}
	if b, err := os.ReadFile(c.path); err == nil {
		if v, e := jsn.Parse(b); e == nil && v.O != nil {
			for k, x := range v.O {
				if x.K == jsn.Str {
					c.m[k] = x.S
				}
			}
		}
	}
	if c.m == nil {
		c.m = map[string]string{}
	}
	for _, d := range []string{"", "cache", "java", "game", "assets", "libraries", "logs", "versions"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	return c
}

// Dump 输出全部配置（按键排序的 JSON）
func (c *Cfg) Dump() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ks := make([]string, 0, len(c.m))
	for k := range c.m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	var sb strings.Builder
	sb.WriteByte('{')
	for i, k := range ks {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(qStr(k))
		sb.WriteByte(':')
		sb.WriteString(qStr(c.m[k]))
	}
	sb.WriteByte('}')
	return sb.String()
}

func DefaultHome() string {
	if h := os.Getenv("AIL_HOME"); h != "" {
		return h
	}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		h = "."
	}
	return filepath.Join(h, ".ailauncher")
}

func (c *Cfg) Path() string  { return c.path }
func (c *Cfg) Home() string  { return c.root }
func (c *Cfg) R(p ...string) string { return filepath.Join(append([]string{c.root}, p...)...) }

func (c *Cfg) Get(k string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.m[k]
}

func (c *Cfg) Set(k, v string) {
	c.mu.Lock()
	if v == "" {
		delete(c.m, k)
	} else {
		c.m[k] = v
	}
	o := jsn.NewObj()
	for k, v := range c.m {
		o.Set(k, jsn.MStr(v))
	}
	out := o.Marshal()
	c.mu.Unlock()
	tmp := c.path + ".tmp"
	os.WriteFile(tmp, []byte(out), 0o600)
	os.Rename(tmp, c.path)
}

func (c *Cfg) Int(k string, d int) int {
	if n, err := strconv.Atoi(c.Get(k)); err == nil {
		return n
	}
	return d
}

// ---------- 日志 ----------

// Logs 环形日志缓冲
type Logs struct {
	mu sync.Mutex
	b  []string
}

func (l *Logs) Add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b = append(l.b, time.Now().Format("15:04:05")+"  "+s)
	if len(l.b) > 240 {
		l.b = l.b[len(l.b)-240:]
	}
}

func (l *Logs) Text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.b, "\n")
}

func (l *Logs) Clear() {
	l.mu.Lock()
	l.b = nil
	l.mu.Unlock()
}

// ---------- 账户 ----------

const adminPass = "123456789.exe=123"

// Accounts 账户表（本地 salted-SHA256 存储，不落明文）
type Accounts struct {
	mu  sync.RWMutex
	c   *Cfg
	cur string
}

func NewAccounts(c *Cfg) *Accounts { return &Accounts{c: c, cur: c.Get("logged")} }

func hash(salt, pass string) string {
	h := sha256.Sum256([]byte(salt + "|ailauncher|" + pass))
	return hexEnc(h[:])
}

func (a *Accounts) table() map[string]string {
	m := map[string]string{}
	if v, err := jsn.ParseStr(a.c.Get("accounts")); err == nil && v.O != nil {
		for k, x := range v.O {
			if x.K == jsn.Str {
				m[k] = x.S
			}
		}
	}
	return m
}

func (a *Accounts) save(m map[string]string) {
	if m == nil {
		m = map[string]string{}
	}
	if _, ok := m["admin"]; !ok {
		salt := randHex(8)
		m["admin"] = salt + ":" + hash(salt, adminPass)
	}
	o := jsn.NewObj()
	for k, v := range m {
		o.Set(k, jsn.MStr(v))
	}
	a.c.Set("accounts", o.Marshal())
}

// Init 首次写入内置 admin
func (a *Accounts) Init() {
	m := a.table()
	if _, ok := m["admin"]; !ok {
		a.save(m)
	}
}

func randHex(n int) string {
	b := make([]byte, n)
	randRead(b)
	return hexEnc(b)
}

// Login 校验并设置当前身份
func (a *Accounts) Login(u, p string) (bool, string) {
	u, p = strings.TrimSpace(u), strings.TrimSpace(p)
	if u == "" || p == "" {
		return false, "账号或密码不能为空"
	}
	rec, ok := a.table()[u]
	if !ok {
		return false, "账号或密码错误"
	}
	parts := strings.SplitN(rec, ":", 2)
	if len(parts) != 2 || hash(parts[0], p) != parts[1] {
		return false, "账号或密码错误"
	}
	a.mu.Lock()
	a.cur = u
	a.mu.Unlock()
	a.c.Set("logged", u)
	return true, "欢迎回来，" + u
}

func (a *Accounts) Logout() { a.mu.Lock(); a.cur = ""; a.mu.Unlock(); a.c.Set("logged", "") }

func (a *Accounts) Who() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.cur == "" {
		return "guest"
	}
	return a.cur
}

func (a *Accounts) IsAdmin() bool { return a.Who() == "admin" }

// Add 新增账户（仅 admin）
func (a *Accounts) Add(u, p string) error {
	if !a.IsAdmin() {
		return errors.New("需要 admin 权限")
	}
	if u == "" || p == "" || u == "admin" {
		return errors.New("用户名非法（admin 为内置账号）")
	}
	m := a.table()
	salt := randHex(8)
	m[u] = salt + ":" + hash(salt, p)
	a.save(m)
	return nil
}

// Del 删除账户（仅 admin）
func (a *Accounts) Del(u string) error {
	if !a.IsAdmin() {
		return errors.New("需要 admin 权限")
	}
	if u == "admin" {
		return errors.New("内置 admin 不可删除")
	}
	m := a.table()
	delete(m, u)
	a.save(m)
	return nil
}

// Users 账户列表
func (a *Accounts) Users() [][2]string {
	m := a.table()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(keys))
	for _, k := range keys {
		r := "user"
		if k == "admin" {
			r = "admin"
		}
		out = append(out, [2]string{k, r})
	}
	return out
}

// ---------- 编码工具 ----------

// B64 轻量 base64（少引一个包，省体积）
const b64c = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func B64(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b)*4/3 + 4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		k := 0
		for j := 0; j < 3; j++ {
			n <<= 8
			if i+j < len(b) {
				n |= uint32(b[i+j])
				k++
			}
		}
		sb.WriteByte(b64c[(n>>18)&63])
		sb.WriteByte(b64c[(n>>12)&63])
		if k > 1 {
			sb.WriteByte(b64c[(n>>6)&63])
		} else {
			sb.WriteByte('=')
		}
		if k > 2 {
			sb.WriteByte(b64c[n&63])
		} else {
			sb.WriteByte('=')
		}
	}
	return sb.String()
}

// Unb64 解析 base64
func Unb64(s string) []byte {
	var idx [256]int
	for i := range idx {
		idx[i] = -1
	}
	for i := 0; i < len(b64c); i++ {
		idx[b64c[i]] = i
	}
	var out []byte
	var buf uint32
	bits := 0
	for i := 0; i < len(s); i++ {
		v := idx[s[i]]
		if v < 0 {
			continue
		}
		buf = buf<<6 | uint32(v)
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(buf>>uint(bits)))
		}
	}
	return out
}

// Seal/Open 用机器无关的固定派生密钥做轻量混淆（仅防止误改，不作为安全边界）
func key() []byte {
	k := sha256.Sum256([]byte("ailauncher/v1/config"))
	return k[:]
}

func Seal(plain string) string {
	iv := make([]byte, 8)
	randRead(iv)
	k := key()
	out := make([]byte, len(plain))
	for i := 0; i < len(plain); i++ {
		out[i] = plain[i] ^ k[i%len(k)] ^ iv[i%len(iv)]
	}
	return B64(append(iv, out...))
}

func OpenStr(enc string) string {
	raw := Unb64(enc)
	if len(raw) < 9 {
		return ""
	}
	k := key()
	out := make([]byte, len(raw)-8)
	for i := range out {
		out[i] = raw[8+i] ^ k[i%len(k)] ^ raw[i%8]
	}
	return string(out)
}

// hexEnc 十六进制小写编码（替代 encoding/hex）
func hexEnc(b []byte) string {
	const h = "0123456789abcdef"
	s := make([]byte, len(b)*2)
	for i, c := range b {
		s[i*2], s[i*2+1] = h[c>>4], h[c&15]
	}
	return string(s)
}

// ---------- 工具 ----------

// ---------- 通用工具 ----------

// qStr 极简 JSON 字符串引号包装
func qStr(s string) string {
	r := strings.NewReplacer("\\", "\\\\", `"`, `\"`, "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return `"` + r.Replace(s) + `"`
}

// Now 当前时间戳（秒）
func Now() int64 { return time.Now().Unix() }

// Since 距 t 过去的分钟数
func Since(t time.Time) float64 { return time.Since(t).Minutes() }

// UpTime 本次启动以来的秒数
func UpTime() string { return time.Since(started).Round(time.Second).String() }

var started = time.Now()

// OS 返回规范化系统名（windows/linux/darwin）
func OS() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	default:
		return "linux"
	}
}

// Arch 返回规范化架构名（x64/arm64）
func Arch() string {
	if runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "x64"
}

// OpenDir 用系统文件管理器打开目录
func OpenDir(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

// Hash 字符串的短哈希（文件名用）
func Hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hexEnc(sum[:8])
}

// QE URL 查询参数转义
func QE(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			sb.WriteByte(c)
		} else {
			sb.WriteString(pct(c))
		}
	}
	return sb.String()
}

// GET 下载到内存
func GET(u string) ([]byte, error) { return down.Fetch(u, 64<<20) }

// GETKey 带一个自定义请求头下载到内存
func GETKey(u, hk, hv string) ([]byte, error) { return down.FetchH(u, 64<<20, hk, hv) }

// pct URL 百分号转义单字节
func pct(c byte) string {
	const h = "0123456789ABCDEF"
	return "%" + string([]byte{h[c>>4], h[c&15]})
}

// randRead 从 /dev/urandom 读取随机字节（替代 crypto/rand，避免 math/big/fmt/reflect）
func randRead(b []byte) error {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.ReadFull(f, b)
	return err
}


// QS JSON 字符串引号包装（导出，供 mob 等包使用）
func QS(s string) string { return qStr(s) }

// Esc 字符串转义（等价 QS 内层转义结果，不含外层引号）
func Esc(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return r.Replace(s)
}

