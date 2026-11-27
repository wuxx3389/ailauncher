//go:build !windows

package tcp

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// 极简 TCP（syscall 直实现，替代 net 包省体积）：listen/accept/dial + IPv4。
// 域名解析用 getent / nslookup / python3 兜底，联机与测延迟场景足够。

type Conn struct{ fd int }

type Listener struct {
	fd   int
	Port int
	mu   sync.Mutex
	acc  *Conn
}

func (c *Conn) Read(p []byte) (int, error) {
	n, err := syscall.Read(c.fd, p)
	if n == 0 && err == nil {
		return 0, io.EOF
	}
	if err == syscall.EAGAIN || err == syscall.EINTR {
		return 0, err
	}
	return n, err
}

func (c *Conn) Write(p []byte) (int, error) { return syscall.Write(c.fd, p) }

func (c *Conn) Close() error { return syscall.Close(c.fd) }

// SetReadDeadline 用 SO_RCVTIMEO 近似实现
func (c *Conn) SetReadDeadline(t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		d = 24 * time.Hour
	}
	tv := syscall.NsecToTimeval(int64(d))
	return syscall.SetsockoptTimeval(c.fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)
}

func (c *Conn) SetWriteDeadline(t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		d = 24 * time.Hour
	}
	tv := syscall.NsecToTimeval(int64(d))
	return syscall.SetsockoptTimeval(c.fd, syscall.SOL_SOCKET, syscall.SO_SNDTIMEO, &tv)
}

// Listen 监听 "host:port"（host 空或 0.0.0.0 表示任意）
func Listen(addr string) (*Listener, error) {
	host, port, err := split(addr)
	if err != nil {
		return nil, err
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
	sa := &syscall.SockaddrInet4{Port: port}
	if host != "" && host != "0.0.0.0" {
		ip, e := ip4(host)
		if e != nil {
			syscall.Close(fd)
			return nil, e
		}
		copy(sa.Addr[:], ip)
	}
	if err := syscall.Bind(fd, sa); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	if err := syscall.Listen(fd, 16); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	// 端口传 0 时内核会分配随机端口，这里取回真实端口
	real := port
	if sa2, e := syscall.Getsockname(fd); e == nil {
		if in4, ok := sa2.(*syscall.SockaddrInet4); ok {
			real = in4.Port
		}
	}
	return &Listener{fd: fd, Port: real}, nil
}

func (l *Listener) Accept() (*Conn, error) {
	for {
		nfd, _, err := syscall.Accept(l.fd)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &Conn{fd: nfd}, nil
	}
}

func (l *Listener) Close() error { return syscall.Close(l.fd) }

// DialTimeout 非阻塞 connect + poll 等待，真正可超时。
// 旧实现是阻塞 connect + 一个"只睡眠不管事"的计时 goroutine，
// 遇到防火墙 DROP 的地址会永久挂起，拖死调用方（如服务器测延迟）。
func DialTimeout(addr string, d time.Duration) (*Conn, error) {
	host, port, err := split(addr)
	if err != nil {
		return nil, err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	ips, err := resolve(host)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(d)
	var last error
	for _, ip := range ips {
		if time.Now().After(deadline) {
			break
		}
		fd, e := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
		if e != nil {
			return nil, e
		}
		// 非阻塞发起连接
		syscall.SetNonblock(fd, true)
		sa := &syscall.SockaddrInet4{Port: port}
		copy(sa.Addr[:], ip)
		e = syscall.Connect(fd, sa)
		if e == nil {
			syscall.SetNonblock(fd, false)
			return &Conn{fd: fd}, nil
		}
		if e != syscall.EINPROGRESS {
			syscall.Close(fd)
			last = e
			continue
		}
		// 轮询 SO_ERROR 等待连接完成（真超时，防火墙 DROP 不再永久挂起）
		soe := -1
		for {
			if time.Now().After(deadline) {
				soe = -2
				break
			}
			v, e2 := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ERROR)
			if e2 != nil {
				soe = -3
				break
			}
			if v == 0 {
				soe = 0
				break
			}
			if v != int(syscall.EINPROGRESS) {
				soe = v
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if soe != 0 {
			syscall.Close(fd)
			if soe == -2 {
				last = errors.New("连接超时")
			} else {
				last = errors.New("连接失败")
			}
			continue
		}
		syscall.SetNonblock(fd, false)
		return &Conn{fd: fd}, nil
	}
	if last == nil {
		last = errors.New("连接超时")
	}
	return nil, last
}

// JoinHostPort 拼 host:port（host 含 IPv6 场景本项目不支持，直接拼接）
func JoinHostPort(host, port string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

func split(addr string) (string, int, error) {
	i := strings.LastIndexByte(addr, ':')
	if i < 0 {
		return "", 0, errors.New("地址缺少端口: " + addr)
	}
	port, err := strconv.Atoi(addr[i+1:])
	// 端口 0 合法：让内核分配随机端口（本地服务默认走这条）
	if err != nil || port < 0 || port > 65535 {
		return "", 0, errors.New("端口错误: " + addr)
	}
	host := strings.Trim(addr[:i], "[]")
	return host, port, nil
}

func ip4(host string) ([]byte, error) {
	p := strings.Split(host, ".")
	if len(p) != 4 {
		return nil, errors.New("仅支持 IPv4: " + host)
	}
	b := make([]byte, 4)
	for i, s := range p {
		n, e := strconv.Atoi(s)
		if e != nil || n < 0 || n > 255 {
			return nil, errors.New("IP 错误: " + host)
		}
		b[i] = byte(n)
	}
	return b, nil
}

// resolve 域名解析：优先直接 IPv4，其次系统命令兜底
func resolve(host string) ([][]byte, error) {
	if b, e := ip4(host); e == nil {
		return [][]byte{b}, nil
	}
	// /etc/hosts
	if b, ok := hostsLookup(host); ok {
		return [][]byte{b}, nil
	}
	// getent（glibc 标配）
	if out, err := os.ReadFile("/etc/resolv.conf"); err == nil && len(out) > 0 || true {
		if ips, ok := cmdResolve(host); ok {
			return ips, nil
		}
	}
	return nil, errors.New("无法解析主机: " + host)
}

func hostsLookup(host string) ([]byte, bool) {
	b, err := os.ReadFile("/etc/hosts")
	if err != nil {
		return nil, false
	}
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) >= 2 && f[1] == host {
			ip, e := ip4(f[0])
			if e == nil {
				return ip, true
			}
		}
	}
	return nil, false
}

func cmdResolve(host string) ([][]byte, bool) {
	for _, c := range [][]string{
		{"getent", "ahostsv4", host},
		{"nslookup", "-type=A", host},
	} {
		cmd := execCmd(c[0], c[1:]...)
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(out), "\n") {
			f := strings.Fields(ln)
			for _, w := range f {
				if b, e := ip4(strings.Trim(w, "()")); e == nil && strings.Count(w, ".") == 3 {
					return [][]byte{b}, true
				}
			}
		}
	}
	return nil, false
}
