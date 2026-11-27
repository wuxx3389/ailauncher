//go:build linux && !android

package ui

// 纯 syscall 直连 X11（无 cgo / 无依赖），软件渲染 PutImage

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type x11 struct {
	c       net.Conn
	ridBase uint32
	ridCur  uint32
	root    uint32
	win     uint32
	gc      uint32
	visual  uint32
	white   uint32
	depth   byte
	wmDel   uint32
	netWmName uint32
	buf     []byte
	rbuf    []byte
	w, h    int
}

// 预定义原子（X11 协议固定编号，无需 InternAtom）
const (
	atomWmName  = 39 // WM_NAME
	atomStr     = 31 // STRING
	atomAtom    = 4  // ATOM
	atomWmClass = 67 // WM_CLASS
)

// netWmName 由 internAtom 填充
func (x *x11) init() { x.netWmName = x.internAtom("_NET_WM_NAME") }

func (x *x11) rid() uint32 { x.ridCur++; return x.ridBase + x.ridCur }

func appendU16(b []byte, v uint16) []byte { return append(b, byte(v), byte(v>>8)) }
func appendU32m(vs ...uint32) []byte {
	var b []byte
	for _, v := range vs {
		b = append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	return b
}

func appendU32(b []byte, v uint32) []byte {
	return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// req 拼一个请求：op, sub, 4 字节字数（含头）自动计算
func (x *x11) req(op, sub byte, body ...byte) {
	total := 4 + len(body) // 请求头 4 字节（op+sub+len16）
	n := (total + 3) / 4
	x.buf = append(x.buf, op, sub)
	x.buf = appendU16(x.buf, uint16(n))
	x.buf = append(x.buf, body...)
	for i := total; i < n*4; i++ {
		x.buf = append(x.buf, 0)
	}
}

func (x *x11) flush() {
	if len(x.buf) > 0 {
		writeFull(x.c, x.buf) // Write 可能部分写入，必须写全
		x.buf = x.buf[:0]
	}
}

func (x *x11) handshake() error {
	init := []byte{'l', 0}
	init = appendU16(init, 11) // proto major
	init = appendU16(init, 0)  // minor
	init = appendU16(init, 0)  // auth name len
	init = appendU16(init, 0)  // auth data len
	init = append(init, 0, 0)  // pad
	if _, err := x.c.Write(init); err != nil {
		return err
	}
	head := make([]byte, 8)
	if err := readFull(x.c, head); err != nil {
		return err
	}
	if head[0] != 1 {
		return errors.New("X11 连接被拒绝")
	}
	extra := int(binary.LittleEndian.Uint16(head[6:])) * 4
	b := make([]byte, extra)
	if err := readFull(x.c, b); err != nil {
		return err
	}
	x.ridBase = binary.LittleEndian.Uint32(b[4:])
	vendorLen := int(binary.LittleEndian.Uint16(b[16:]))
	formatsLen := int(b[21])
	off := 32
	off += vendorLen
	off += (4 - vendorLen%4) % 4
	off += formatsLen * 8
	if off+40 > len(b) {
		return errors.New("X11 握手数据不足")
	}
	scr := b[off:]
	x.root = binary.LittleEndian.Uint32(scr[0:])
	// root visual（screen+32）、root_depth（screen+38）、白像素（screen+16）
	if len(scr) >= 40 {
		x.visual = binary.LittleEndian.Uint32(scr[32:])
		x.depth = scr[38]
		x.white = binary.LittleEndian.Uint32(scr[16:])
	}
	return nil
}

func writeFull(c net.Conn, b []byte) error {
	got := 0
	for got < len(b) {
		n, err := c.Write(b[got:])
		if err != nil {
			return err
		}
		got += n
	}
	return nil
}

func readFull(c net.Conn, b []byte) error {
	got := 0
	for got < len(b) {
		n, err := c.Read(b[got:])
		if err != nil {
			return err
		}
		got += n
	}
	return nil
}

func (x *x11) internAtom(name string) uint32 {
	x.req(16, 0, func() []byte {
		b := appendU16(nil, uint16(len(name)))
		b = append(b, 0, 0)
		return append(b, name...)
	}()...)
	x.flush()
	rep := make([]byte, 32)
	if err := readFull(x.c, rep); err != nil || rep[0] != 1 {
		return 0
	}
	return binary.LittleEndian.Uint32(rep[8:])
}

func (w *Window) natOpen() error {
	disp := os.Getenv("DISPLAY")
	n := 0
	host := ""
	if i := strings.LastIndex(disp, ":"); i >= 0 {
		host = disp[:i]
		rest := disp[i+1:]
		if j := strings.Index(rest, "."); j >= 0 {
			rest = rest[:j]
		}
		n, _ = strconv.Atoi(rest)
	}
	var c net.Conn
	var err error
	if host == "" {
		c, err = net.Dial("unix", "/tmp/.X11-unix/X"+strconv.Itoa(n))
	} else {
		c, err = net.Dial("tcp", host+":"+strconv.Itoa(6000+n))
	}
	if err != nil {
		return errors.New("无法连接图形显示 " + disp + "：" + err.Error())
	}
	x := &x11{c: c, w: 960, h: 640}
	if err := x.handshake(); err != nil {
		c.Close()
		return err
	}
	w.pf = x
	win := x.rid()
	gc := x.rid()
	x.win, x.gc = win, gc
	x.netWmName = x.internAtom("_NET_WM_NAME")
	wmProto := x.internAtom("WM_PROTOCOLS")
	x.wmDel = x.internAtom("WM_DELETE_WINDOW")
	utf8 := x.internAtom("UTF8_STRING")
	// CreateWindow：深度用 root 深度，visual 用 CopyFromParent
	body := []byte{}
	body = appendU32(body, win)
	body = appendU32(body, x.root) // parent window
	body = appendU16(body, 0)      // x
	body = appendU16(body, 0)      // y
	body = appendU16(body, uint16(960))
	body = appendU16(body, uint16(640))
	body = appendU16(body, 0)     // border
	body = appendU16(body, 1)     // InputOutput
	body = appendU32(body, 0)     // visual CopyFromParent
	body = appendU32(body, 0x802) // CW_BACK_PIXEL | CW_EVENT_MASK
	body = appendU32(body, 0)     // 背景像素 = 黑
	body = appendU32(body, 1|4|8|0x40|0x8000|0x20000)
	x.req(1, 0, body...)
	// CreateGC：cid, drawable, mask(值列表位掩码，无值也必须写)
	x.req(55, 0, appendU32m(gc, win, 0)...)
	// WM 属性
	x.changeProp(x.netWmName, utf8, 8, []byte("ailauncher "+w.ui.ver))
	if wmProto != 0 && x.wmDel != 0 {
		x.changeProp(wmProto, atomAtom, 32, appendU32(nil, x.wmDel))
	}
	x.changeProp(atomWmClass, atomStr, 8, []byte("ailauncher\x00AILauncher\x00"))
	// MapWindow
	x.req(8, 0, appendU32m(win)...)
	x.flush()
	return nil
}

// changeProp 发送 ChangeProperty 请求
func (x *x11) changeProp(prop, typ, format uint32, data []byte) {
	var units uint32
	if format == 32 {
		units = uint32(len(data) / 4)
	} else {
		units = uint32(len(data))
	}
	body := appendU32m(x.win, prop, typ)
	body = append(body, byte(format), 0, 0, 0)
	body = appendU32(body, units)
	body = append(body, data...)
	x.req(18, 0, body...)
}

func (x *x11) setTitle(s string) {}

func (x *x11) blit(px []byte) {
	rowBytes := x.w * 4
	// 单请求上限 65535 words（262140 字节），留出 36 字节头
	chunkRows := 262000 / rowBytes
	if chunkRows < 1 {
		chunkRows = 1
	}
	if chunkRows > x.h {
		chunkRows = x.h
	}
	// 预分配缓冲，避免多次增长
	need := (36 + chunkRows*rowBytes) * ((x.h + chunkRows - 1) / chunkRows)
	x.buf = make([]byte, 0, need)
	y := 0
	for y < x.h {
		rows := x.h - y
		if rows > chunkRows {
			rows = chunkRows
		}
		data := px[y*rowBytes : (y+rows)*rowBytes]
		body := appendU32m(x.win, x.gc)
		body = appendU16(body, uint16(x.w))
		body = appendU16(body, uint16(rows))
		body = appendU16(body, 0)         // dst-x
		body = appendU16(body, uint16(y)) // dst-y
		body = append(body, 0, 24)        // leftPad(1) + depth(1)
		body = appendU16(body, 0)         // pad(2)
		n := 1 + (len(body)+len(data))/4 // 1 word 请求头 + body + 像素数据
		x.buf = append(x.buf, 72, 2)
		x.buf = appendU16(x.buf, uint16(n))
		x.buf = append(x.buf, body...)
		x.buf = append(x.buf, data...)
		y += rows
	}
	x.flush()
}

// poll 处理 X 事件：一次可能读到多个事件或半个事件，用内部缓冲拼完整
func (x *x11) poll(ev *Events) bool {
	// 先把缓冲里已有的完整事件处理掉
	for len(x.rbuf) >= 32 {
		if !x.dispatch(x.rbuf[:32], ev) {
			return false
		}
		x.rbuf = x.rbuf[32:]
	}
	deadline := time.Now().Add(2 * time.Millisecond)
	for time.Now().Before(deadline) {
		x.c.SetReadDeadline(deadline)
		tmp := make([]byte, 8192)
		n, err := x.c.Read(tmp)
		if n > 0 {
			x.rbuf = append(x.rbuf, tmp[:n]...)
			for len(x.rbuf) >= 32 {
				if !x.dispatch(x.rbuf[:32], ev) {
					return false
				}
				x.rbuf = x.rbuf[32:]
			}
		}
		if err != nil {
			break
		}
	}
	return true
}

// dispatch 处理一个 32 字节事件
func (x *x11) dispatch(hdr []byte, ev *Events) bool {
	code := hdr[0] & 0x7f
	switch code {
	case 0: // Error：忽略
	case 2: // KeyPress
		kc := hdr[1]
		if kc == 22 || kc == 119 {
			ev.Back = true
		} else if kc == 36 || kc == 108 {
			ev.Enter = true
		} else if ch, ok := keymapX11[kc]; ok {
			ev.Key = ch
		}
	case 4: // ButtonPress
		switch hdr[1] {
		case 1:
			ev.MX = int(int16(binary.LittleEndian.Uint16(hdr[24:])))
			ev.MY = int(int16(binary.LittleEndian.Uint16(hdr[26:])))
			ev.Click = true
		case 4:
			ev.Wheel = 1
		case 5:
			ev.Wheel = -1
		}
	case 5: // ButtonRelease
		if hdr[1] == 1 {
			ev.MX = int(int16(binary.LittleEndian.Uint16(hdr[24:])))
			ev.MY = int(int16(binary.LittleEndian.Uint16(hdr[26:])))
			ev.Release = true
		}
	case 6: // MotionNotify
		ev.MX = int(int16(binary.LittleEndian.Uint16(hdr[24:])))
		ev.MY = int(int16(binary.LittleEndian.Uint16(hdr[26:])))
	case 33: // ClientMessage
		if x.wmDel != 0 && binary.LittleEndian.Uint32(hdr[8:]) == x.wmDel &&
			binary.LittleEndian.Uint32(hdr[12:]) == 32 &&
			binary.LittleEndian.Uint32(hdr[16:]) == x.wmDel {
			ev.Closed = true
			return false
		}
	}
	return true
}

// Xvfb/evdev 常用键码映射
var keymapX11 = map[byte]rune{
	10: '1', 11: '2', 12: '3', 13: '4', 14: '5', 15: '6', 16: '7', 17: '8', 18: '9', 19: '0',
	24: 'q', 25: 'w', 26: 'e', 27: 'r', 28: 't', 29: 'y', 30: 'u', 31: 'i', 32: 'o', 33: 'p',
	38: 'a', 39: 's', 40: 'd', 41: 'f', 42: 'g', 43: 'h', 44: 'j', 45: 'k', 46: 'l',
	52: 'z', 53: 'x', 54: 'c', 55: 'v', 56: 'b', 57: 'n', 58: 'm',
	59: ',', 60: '.', 61: '/', 20: '-', 21: '=', 34: '[', 35: ']', 51: '\\',
	65: ' ', 36: '\n',
}

func (x *x11) size() (int, int) { return x.w, x.h }
