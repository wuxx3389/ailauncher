//go:build windows

package tcp

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Windows 极简 TCP：ws2_32.dll 直调（避免 net 包体积）

const (
	wsock32        = "ws2_32.dll"
	afInet         = 2
	sockStream     = 1
	sdBoth         = 2
)

type Conn struct{ h syscall.Handle }
type Listener struct {
	h    syscall.Handle
	Port int
	mu   sync.Mutex
}

var w32 struct {
	startup, socket, bind, listen, accept, connect, send, recv, closeSock, htons, addr, getaddr, freeaddr *syscall.Proc
	loaded sync.Once
	err    error
}

func load() error {
	w32.loaded.Do(func() {
		d, e := syscall.LoadDLL(wsock32)
		if e != nil {
			w32.err = e
			return
		}
		get := func(n string) *syscall.Proc {
			p, e := d.FindProc(n)
			if e != nil {
				w32.err = e
			}
			return p
		}
		w32.startup = get("WSAStartup")
		w32.socket = get("socket")
		w32.bind = get("bind")
		w32.listen = get("listen")
		w32.accept = get("accept")
		w32.connect = get("connect")
		w32.send = get("send")
		w32.recv = get("recv")
		w32.closeSock = get("closesocket")
		w32.htons = get("htons")
		w32.addr = get("inet_addr")
		w32.getaddr = get("getaddrinfo")
		w32.freeaddr = get("freeaddrinfo")
		var data [400]byte
		r0, _, _ := w32.startup.Call(uintptr(0x202), uintptr(unsafe.Pointer(&data[0])))
		if r0 != 0 && w32.err == nil {
			w32.err = errors.New("WSAStartup 失败")
		}
	})
	return w32.err
}

type sockaddrIn struct {
	family int16
	port   uint16 // 网络序
	addr   [4]byte
	zero   [8]byte
}

func htons(n uint16) uint16 { return n<<8 | n>>8 }

func (c *Conn) Read(p []byte) (int, error) {
	n, _, e := w32.recv.Call(uintptr(c.h), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), 0)
	if n == 0 {
		return 0, io.EOF
	}
	if int32(n) < 0 && e != syscall.Errno(10035) {
		return 0, errors.New("recv 失败")
	}
	return int(n), nil
}

func (c *Conn) Write(p []byte) (int, error) {
	n, _, _ := w32.send.Call(uintptr(c.h), uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), 0)
	return int(n), nil
}

func (c *Conn) Close() error {
	w32.closeSock.Call(uintptr(c.h))
	return nil
}

func (c *Conn) SetReadDeadline(t time.Time) error  { return nil }
func (c *Conn) SetWriteDeadline(t time.Time) error { return nil }

func Listen(addr string) (*Listener, error) {
	if e := load(); e != nil {
		return nil, e
	}
	host, port, err := split(addr)
	if err != nil {
		return nil, err
	}
	h, _, _ := w32.socket.Call(afInet, sockStream, 0)
	if int32(h) < 0 {
		return nil, errors.New("socket 失败")
	}
	sa := sockaddrIn{family: afInet, port: htons(uint16(port))}
	if host != "" && host != "0.0.0.0" {
		copy(sa.addr[:], mustIP4(host))
	}
	if r, _, _ := w32.bind.Call(h, uintptr(unsafe.Pointer(&sa)), 16); r != 0 {
		w32.closeSock.Call(h)
		return nil, errors.New("bind 失败")
	}
	if r, _, _ := w32.listen.Call(h, 16); r != 0 {
		w32.closeSock.Call(h)
		return nil, errors.New("listen 失败")
	}
	return &Listener{h: syscall.Handle(h), Port: port}, nil
}

func (l *Listener) Accept() (*Conn, error) {
	h, _, _ := w32.accept.Call(uintptr(l.h), 0, 0, 0)
	if int32(h) < 0 {
		return nil, errors.New("accept 失败")
	}
	return &Conn{h: syscall.Handle(h)}, nil
}

func (l *Listener) Close() error {
	w32.closeSock.Call(uintptr(l.h))
	return nil
}

func DialTimeout(addr string, d time.Duration) (*Conn, error) {
	if e := load(); e != nil {
		return nil, e
	}
	host, port, err := split(addr)
	if err != nil {
		return nil, err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	ip := mustIP4(host)
	if ip == nil {
		ip = resolveWin(host)
		if ip == nil {
			return nil, errors.New("无法解析主机: " + host)
		}
	}
	h, _, _ := w32.socket.Call(afInet, sockStream, 0)
	if int32(h) < 0 {
		return nil, errors.New("socket 失败")
	}
	sa := sockaddrIn{family: afInet, port: htons(uint16(port))}
	copy(sa.addr[:], ip)
	if r, _, _ := w32.connect.Call(h, uintptr(unsafe.Pointer(&sa)), 16); r != 0 {
		w32.closeSock.Call(h)
		return nil, errors.New("连接失败: " + addr)
	}
	return &Conn{h: syscall.Handle(h)}, nil
}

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
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, errors.New("端口错误: " + addr)
	}
	return strings.Trim(addr[:i], "[]"), port, nil
}

func mustIP4(host string) []byte {
	p := strings.Split(host, ".")
	if len(p) != 4 {
		return nil
	}
	b := make([]byte, 4)
	for i, s := range p {
		n, e := strconv.Atoi(s)
		if e != nil || n < 0 || n > 255 {
			return nil
		}
		b[i] = byte(n)
	}
	return b
}

func resolveWin(host string) []byte {
	var res uintptr
	cp, _ := syscall.BytePtrFromString(host)
	if r, _, _ := w32.getaddr.Call(uintptr(unsafe.Pointer(cp)), uintptr(unsafe.Pointer(syscall.StringBytePtr("25565"))), 0, uintptr(unsafe.Pointer(&res))); r != 0 || res == 0 {
		return nil
	}
	defer w32.freeaddr.Call(res)
	// sockaddr_in 第 4-7 字节是地址
	type sa4 struct{ data [16]byte }
	sa := (*sa4)(unsafe.Pointer(res))
	out := make([]byte, 4)
	copy(out, sa.data[4:8])
	return out
}
