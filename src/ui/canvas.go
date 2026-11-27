//go:build !android

package ui

// 软件渲染画布与控件：BGRX 像素缓冲（X11 ZPixmap 与 Win32 DIB 通用）

import "ailauncher/web"

// ---- 颜色 ----
type C uint32 // 0xAARRGGBB

const (
	cBg     C = 0xff14161c
	cPanel  C = 0xff1c2028
	cPanel2 C = 0xff232833
	cBorder C = 0xff2c3340
	cText   C = 0xffe8ecf2
	cDim    C = 0xff9aa4b2
	cGreen  C = 0xff50f0a0
	cBlue   C = 0xff3d8bff
	cWarn   C = 0xfff0b040
	cRed    C = 0xffff5f5f
	cDark   C = 0xff10131a
)

func shade(c C, f byte) C { // f=0..100 暗化百分比
	r := byte((c >> 16) & 0xff)
	g := byte((c >> 8) & 0xff)
	b := byte(c & 0xff)
	k := byte(100 - f)
	return C(0xff000000) | C(uint32(r)*uint32(k)/100)<<16 | C(uint32(g)*uint32(k)/100)<<8 | C(uint32(b)*uint32(k)/100)
}

// ---- 事件 ----
type Events struct {
	W, H    int
	MX, MY  int
	Click   bool
	Release bool
	Wheel   int // +1 向上，-1 向下
	Key     rune
	Back    bool
	Enter   bool
	Esc     bool
	Paste   bool
	Closed  bool
}

// ---- 画布 ----
type Canvas struct {
	W, H int
	px   []byte // BGRX
}

func NewCanvas(w, h int) *Canvas { return &Canvas{W: w, H: h, px: make([]byte, w*h*4)} }

func (c *Canvas) set(x, y int, col C) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	i := (y*c.W + x) * 4
	c.px[i] = byte(col & 0xff)
	c.px[i+1] = byte((col >> 8) & 0xff)
	c.px[i+2] = byte((col >> 16) & 0xff)
}

func (c *Canvas) Clear(col C) {
	for y := 0; y < c.H; y++ {
		for x := 0; x < c.W; x++ {
			c.set(x, y, col)
		}
	}
}

func (c *Canvas) Rect(x, y, w, h int, col C) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			c.set(i, j, col)
		}
	}
}

func (c *Canvas) Border(x, y, w, h int, col C) {
	c.Rect(x, y, w, 1, col)
	c.Rect(x, y+h-1, w, 1, col)
	c.Rect(x, y, 1, h, col)
	c.Rect(x+w-1, y, 1, h, col)
}

func (c *Canvas) RRect(x, y, w, h, r int, col C) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			dx, dy := 0, 0
			if i < x+r {
				dx = x + r - i
			} else if i >= x+w-r {
				dx = i - (x + w - 1 - r)
			}
			if j < y+r {
				dy = y + r - j
			} else if j >= y+h-r {
				dy = j - (y + h - 1 - r)
			}
			if dx*dx+dy*dy > r*r {
				continue
			}
			c.set(i, j, col)
		}
	}
}

// Text 绘制一行文本（16px 点阵），返回宽度
func (c *Canvas) Text(x, y int, s string, col C) int {
	cx := x
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			if r == 32 {
				cx += 8
				continue
			}
			g, ok = glyphs['□']
			if !ok {
				cx += 16
				continue
			}
		}
		w := 8
		if g.wide {
			w = 16
		}
		for row := 0; row < 16; row++ {
			bits := uint32(g.rows[row])
			for px := 0; px < w; px++ {
				if bits&(1<<uint(px)) != 0 {
					c.set(cx+px, y+row, col)
				}
			}
		}
		cx += w
	}
	return cx - x
}

func (c *Canvas) TextC(x, y, w int, s string, col C) { c.Text(x+(w-c.TextW(s))/2, y, s, col) }
func (c *Canvas) TextW(s string) int {
	n := 0
	for _, r := range s {
		if g, ok := glyphs[r]; ok && g.wide {
			n += 16
		} else {
			n += 8
		}
	}
	return n
}

// ---- 控件 ----
type Button struct {
	X, Y, W, H int
	Label      string
	Col        C
	Disabled   bool
	Hidden     bool
	Fire       bool // 本帧被点击
}

func (b *Button) Draw(c *Canvas, ev *Events) {
	b.Fire = false
	if b.Hidden {
		return
	}
	col := b.Col
	if b.Disabled {
		col = shade(b.Col, 45)
	}
	hover := ev.MX >= b.X && ev.MX < b.X+b.W && ev.MY >= b.Y && ev.MY < b.Y+b.H
	if hover && !b.Disabled {
		col = shade(b.Col, 12)
	}
	c.RRect(b.X, b.Y, b.W, b.H, 8, col)
	c.TextC(b.X, b.Y+(b.H-16)/2, b.W, b.Label, cText)
	if hover && !b.Disabled && ev.Click {
		b.Fire = true
	}
}

type Input struct {
	X, Y, W int
	Label   string
	Buf     []rune
	Focus   bool
	MaxLen  int
}

func (in *Input) Draw(c *Canvas, ev *Events) {
	c.Text(in.X, in.Y-20, in.Label, cDim)
	col := cBorder
	if in.Focus {
		col = cGreen
	}
	c.RRect(in.X, in.Y, in.W, 34, 8, cPanel2)
	c.Border(in.X, in.Y, in.W, 34, col)
	s := string(in.Buf)
	if in.Focus && (frame/30)%2 == 0 {
		s += "_"
	}
	c.Text(in.X+10, in.Y+9, s, cText)
	if ev.Click {
		in.Focus = ev.MX >= in.X && ev.MX < in.X+in.W && ev.MY >= in.Y && ev.MY < in.Y+34
	}
	if in.Focus {
		if ev.Back && len(in.Buf) > 0 {
			in.Buf = in.Buf[:len(in.Buf)-1]
		}
		if ev.Paste {
			in.Buf = append(in.Buf, []rune(clipText())...)
			if in.MaxLen > 0 && len(in.Buf) > in.MaxLen {
				in.Buf = in.Buf[:in.MaxLen]
			}
		}
		if ev.Key >= 32 && ev.Key < 0x2e80 && (in.MaxLen == 0 || len(in.Buf) < in.MaxLen) {
			in.Buf = append(in.Buf, ev.Key)
		}
	}
}

type Cycle struct {
	X, Y, W int
	Label   string
	Options []string
	Idx     int
	On      func(i int)
}

func (cy *Cycle) Draw(c *Canvas, ev *Events) {
	c.Text(cy.X, cy.Y-20, cy.Label, cDim)
	c.RRect(cy.X, cy.Y, cy.W, 34, 8, cPanel2)
	if len(cy.Options) > 0 {
		c.Text(cy.X+12, cy.Y+9, cy.Options[cy.Idx%len(cy.Options)], cText)
	}
	// 左右箭头
	left := cy.X + cy.W - 64
	right := cy.X + cy.W - 32
	c.TextC(left, cy.Y+9, 24, "<", cDim)
	c.TextC(right, cy.Y+9, 24, ">", cDim)
	if ev.Click {
		if ev.MX >= left && ev.MX < left+24 && ev.MY >= cy.Y && ev.MY < cy.Y+34 {
			if len(cy.Options) > 0 {
				cy.Idx = (cy.Idx - 1 + len(cy.Options)) % len(cy.Options)
				if cy.On != nil {
					cy.On(cy.Idx)
				}
			}
		}
		if ev.MX >= right && ev.MX < right+24 && ev.MY >= cy.Y && ev.MY < cy.Y+34 {
			if len(cy.Options) > 0 {
				cy.Idx = (cy.Idx + 1) % len(cy.Options)
				if cy.On != nil {
					cy.On(cy.Idx)
				}
			}
		}
	}
}

// ---- 后端接口 ----
type rpcFn func(method string, arg string) string

// ---- 全局 UI 状态 ----
var (
	frame int
)

type glyph struct {
	wide bool
	rows [16]uint16
}

type AppUI struct {
	h       rpcFn
	ver     string
	page    int
	log     string
	state   map[string]string
	verList []string // "id|type"
	verSel  int
	modList []string // "name|desc|src|id"
	modSearchBuf  Input
	modSearchList []string // 搜索结果 "name|desc|src|id"
	modSearching  bool
	srvList []string // "name|host|desc|ping|status"
	lanList []string
	admin   bool
	pendList []string
	logScroll int
	verScroll int
	modScroll int
	srvScroll int
	busy    bool
	inPlayer  Input
	inHost    Input
	inPort    Input
	inCode    Input
	inUser    Input
	inPass    Input
	inPubName Input
	inPubHost Input
	inPubPort Input
	inPubDesc Input
}

func NewAppUI(h web.Handler, ver string) *AppUI {
	return &AppUI{h: func(m, a string) string { return string(h(m, []byte(a))) }, ver: ver}
}
