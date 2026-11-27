//go:build windows

package ui

// Win32 自绘窗口（纯 syscall，无 cgo）：软件渲染 DIB + BitBlt 上屏。
//
// 针对 Windows 11（含家庭中文版 22H2）做了以下适配：
//   - Per-Monitor V2 DPI 感知 + WM_DPICHANGED 重算 DIB（125%/150%/175% 缩放下不再糊）
//   - Immersive Dark Mode：标题栏/边框跟随深色主题
//   - WS_EX_APPWINDOW：任务栏有独立图标，Alt+Tab 正常
//   - 完整键盘 / 输入法 / Ctrl+V 粘贴（机房常用复制服务器地址）
//   - WM_GETMINMAXINFO 最小尺寸、WM_SIZE / WM_DPICHANGED 同步 DIB
//   - 触摸屏/触控板：WM_MOUSEWHEEL 走屏幕坐标转客户区
//   - 16ms 节流事件循环，空闲不重绘，避免机房电脑 CPU 空转

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	shcore = syscall.NewLazyDLL("shcore.dll")
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")

	procRegCls     = user32.NewProc("RegisterClassExW")
	procCreate     = user32.NewProc("CreateWindowExW")
	procDefProc    = user32.NewProc("DefWindowProcW")
	procPeek       = user32.NewProc("PeekMessageW")
	procTrans      = user32.NewProc("TranslateMessage")
	procDisp       = user32.NewProc("DispatchMessageW")
	procBeginP     = user32.NewProc("BeginPaint")
	procEndP       = user32.NewProc("EndPaint")
	procInval      = user32.NewProc("InvalidateRect")
	procUpdate     = user32.NewProc("UpdateWindow")
	procShowWindow = user32.NewProc("ShowWindow")
	procPostQuit   = user32.NewProc("PostQuitMessage")
	procGetDC      = user32.NewProc("GetDC")
	procRelDC      = user32.NewProc("ReleaseDC")
	procSetTitle   = user32.NewProc("SetWindowTextW")
	procSetCursor  = user32.NewProc("SetCursor")
	procLoadCursor = user32.NewProc("LoadCursorW")
	procGetModule  = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	procSetProcDP  = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDPI     = user32.NewProc("GetDpiForWindow")
	procGetKeySt   = user32.NewProc("GetKeyState")
	procGetLastErr = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLastError")

	procBitBlt = gdi32.NewProc("BitBlt")
	procDIB    = gdi32.NewProc("CreateDIBSection")
	procSelObj = gdi32.NewProc("SelectObject")
	procDelObj = gdi32.NewProc("DeleteObject")
	procDelDC  = gdi32.NewProc("DeleteDC")
	procCompat = gdi32.NewProc("CreateCompatibleDC")

	procSetDpiAware = shcore.NewProc("SetProcessDpiAwareness")
	procDwSetAttr   = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsThickFrame       = 0x00040000
	wsMaximizeBox      = 0x00010000
	wsMinimizeBox      = 0x00020000

	wsExAppWindow = 0x00040000

	wmCreate     = 0x0001
	wmDestroy    = 0x0002
	wmSize       = 0x0005
	wmActivate   = 0x0006
	wmSetFocus   = 0x0007
	wmPaint      = 0x000F
	wmClose      = 0x0010
	wmQueryEnd   = 0x0011
	wmEraseBkgnd = 0x0014
	wmSetCursor  = 0x0020
	wmGetMinMax  = 0x0024
	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmChar       = 0x0102
	wmSysKeyDown = 0x0104
	wmMouseMove  = 0x0200
	wmLButtonDn  = 0x0201
	wmLButtonUp  = 0x0202
	wmMouseWheel = 0x020A
	wmIMEStart   = 0x0281
	wmIMEChar    = 0x0286
	wmDpiChanged = 0x02E0

	idcArrow = 32512

	pmRemove = 1
	srccopy  = 0x00CC0020

	vkBack    = 8
	vkReturn  = 13
	vkEscape  = 27
	vkControl = 0x11
	vkV       = 0x56
)

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type bmpHeader struct {
	size, w, h       uint32
	planes, bitcount uint16
	comp, sizeImage  uint32
	xppm, yppm       int32
	clrUsed, clrImp  uint32
}

type paintStruct struct {
	hdc        uintptr
	fErase     int32
	rcPaint    [4]int32
	fRestore   int32
	fIncUpdate int32
	reserved   [32]byte
}

type wndClassEx struct {
	cbSize                      uint32
	style                       uint32
	lpfnWndProc                 uintptr
	cbClsExtra, cbWndExtra      int32
	hInstance, hIcon, hCursor   uintptr
	hbrBackground, lpszMenuName uintptr
	lpszClassName, hIconSm      uintptr
}

// wndProc 回调必须常驻，避免被 GC 回收
var gWndProc = syscall.NewCallback(wndProc)

var gWin *Window

// dpiAware 必须在建窗前调用：Per-Monitor V2（Win10 1703+），失败退回 Win8.1 的 API。
func dpiAware() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	if r, _, _ := procSetProcDP.Call(^uintptr(3)); r != 0 {
		return
	}
	procSetDpiAware.Call(2) // PROCESS_PER_MONITOR_DPI_AWARE
}

// darkTitle 让 Win10 1809+/Win11 使用深色标题栏，与界面底色一致。
func darkTitle(hwnd uintptr) {
	const dwmUseImmersiveDarkMode = 20
	var on int32 = 1
	procDwSetAttr.Call(hwnd, dwmUseImmersiveDarkMode, uintptr(unsafe.Pointer(&on)), 4)
	const dwmAttrBorderColor = 34
	bg := uint32(0x001C1614) // COLORREF 为 0x00BBGGRR
	procDwSetAttr.Call(hwnd, dwmAttrBorderColor, uintptr(unsafe.Pointer(&bg)), 4)
}

func utf16Ptr(s string) uintptr {
	p, _ := syscall.UTF16FromString(s)
	if len(p) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&p[0]))
}

func (w *Window) natOpen() error {
	gWin = w
	x := &win32{w: 960, h: 640}
	w.pf = x

	dpiAware()

	hInst, _, _ := procGetModule.Call(0)
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	clsName, _ := syscall.UTF16FromString("AILWND")
	cls := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		style:         0x0023, // CS_VREDRAW | CS_HREDRAW（不开 CS_OWNDC）
		lpfnWndProc:   gWndProc,
		hInstance:     hInst,
		hCursor:       cursor,
		hbrBackground: 0,
		lpszClassName: uintptr(unsafe.Pointer(&clsName[0])),
		hIcon:         iconHandle(),
		hIconSm:       iconHandle(),
	}
	if r, _, _ := procRegCls.Call(uintptr(unsafe.Pointer(&cls))); r == 0 {
		e, _, _ := procGetLastErr.Call()
		return errors.New("RegisterClassExW 失败 err=" + utoa(uint64(e)))
	}

	// CreateWindowExW(exStyle, lpClassName, lpWindowName, style, x, y, w, h, parent, menu, inst, param)
	// 注意：第 2 参是【类名】，第 3 参才是窗口标题。
	const winStyle = uintptr(wsOverlappedWindow | wsVisible | wsThickFrame | wsMinimizeBox | wsMaximizeBox)
	h, _, _ := procCreate.Call(
		uintptr(wsExAppWindow),
		uintptr(unsafe.Pointer(&clsName[0])),
		utf16Ptr("ailauncher"),
		winStyle, 0, 0, 1010, 733, 0, 0, hInst, 0)
	if h == 0 {
		e, _, _ := procGetLastErr.Call()
		return errors.New("CreateWindowExW 失败 err=" + utoa(uint64(e)))
	}
	x.hwnd = h
	darkTitle(h)
	procShowWindow.Call(h, 5) // SW_SHOW
	procUpdate.Call(h)
	return nil
}

type win32 struct {
	hwnd  uintptr
	w, h  int
	screenDC uintptr // 一次性拿到的窗口 DC（CS_OWNDC 时长期有效）
	oldDIB   uintptr // 建 DIB 时被替换下来的原位图，销毁时要选回
	memDC uintptr
	dib   uintptr
	bits  []byte
	ev    Events
	done  bool
}

func (x *win32) dpi() int {
	if r, _, _ := procGetDPI.Call(x.hwnd); r > 0 {
		return int(r)
	}
	return 96
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	var x *win32
	if gWin != nil {
		x, _ = gWin.pf.(*win32)
	}
	switch m {
	case wmEraseBkgnd:
		// 全部由 BitBlt 覆盖，屏蔽系统刷背景，消除启动闪烁/黑块
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if x != nil && x.memDC != 0 && x.w > 0 && x.h > 0 {
			procBitBlt.Call(hdc, 0, 0, uintptr(x.w), uintptr(x.h), x.memDC, 0, 0, srccopy)
		}
		procEndP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmSize:
		if x != nil {
			nw, nh := int(uint16(lp)), int(uint16(lp>>16))
			if nw > 0 && nh > 0 && (nw != x.w || nh != x.h) {
				x.resize(nw, nh)
			}
		}
		return 0
	case wmDpiChanged:
		if x != nil {
			nw, nh := int(uint16(lp)), int(uint16(lp>>16))
			if nw > 0 && nh > 0 {
				x.resize(nw, nh)
			}
		}
		return 1
	case wmGetMinMax:
		// MINMAXINFO 前 8 字节是 ptReserved/ptMaxSize/ptMaxPosition，索引 2/3 是 ptMinTrackSize
		if x != nil && lp != 0 {
			mmi := (*[5]int32)(unsafe.Pointer(lp))
			s := int32(x.dpi())
			mmi[2] = 760 * s / 96
			mmi[3] = 520 * s / 96
		}
		return 0
	case wmSetCursor:
		c, _, _ := procLoadCursor.Call(0, idcArrow)
		procSetCursor.Call(c)
		return 1
	case wmQueryEnd:
		return 0 // 关机/注销时允许结束
	case wmClose:
		procPostQuit.Call(0)
		return 0
	}
	r, _, _ := procDefProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

// resize 重建 DIB（窗口尺寸或 DPI 变化都走这里）
func (x *win32) resize(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	x.w, x.h = w, h
	x.bits = nil
	x.makeDIB()
}

// makeDIB 创建与窗口等大的 32 位 top-down DIB，并选进内存 DC。
// 关键：选新位图前先记下被替换下来的旧位图，删除前要选回去，否则内存 DC 会持有已释放句柄。
func (x *win32) makeDIB() {
	if x.memDC == 0 {
		return
	}
	if x.dib != 0 {
		procSelObj.Call(x.memDC, x.oldDIB)
		procDelObj.Call(x.dib)
		x.dib, x.oldDIB = 0, 0
	}
	if x.screenDC == 0 {
		x.screenDC, _, _ = procGetDC.Call(x.hwnd)
	}
	type bmiT struct {
		h bmpHeader
		c [1]uint32
	}
	var bmi bmiT
	bmi.h.size = 40
	bmi.h.w = uint32(x.w)
	bmi.h.h = uint32(int32(-x.h)) // 负高度 = top-down，与 Canvas 行序一致
	bmi.h.planes = 1
	bmi.h.bitcount = 32
	var bits uintptr
	dib, _, _ := procDIB.Call(x.screenDC, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == 0 {
		return
	}
	x.dib = dib
	x.bits = unsafe.Slice((*byte)(unsafe.Pointer(bits)), x.w*x.h*4)
	x.oldDIB, _, _ = procSelObj.Call(x.memDC, dib)
}

func (x *win32) poll(ev *Events) bool {
	if x.memDC == 0 {
		x.screenDC, _, _ = procGetDC.Call(x.hwnd)
		x.memDC, _, _ = procCompat.Call(x.screenDC)
		x.makeDIB()
	}
	var m msg
	for {
		r, _, _ := procPeek.Call(0, uintptr(unsafe.Pointer(&m)), 0, 0, pmRemove)
		if r == 0 {
			break
		}
		switch m.message {
		case wmMouseMove:
			x.ev.MX, x.ev.MY = int(int16(uint16(m.lParam))), int(int16(uint16(m.lParam>>16)))
		case wmLButtonDn:
			x.ev.MX, x.ev.MY = int(int16(uint16(m.lParam))), int(int16(uint16(m.lParam>>16)))
			x.ev.Click = true
		case wmLButtonUp:
			x.ev.MX, x.ev.MY = int(int16(uint16(m.lParam))), int(int16(uint16(m.lParam>>16)))
			x.ev.Release = true
		case wmMouseWheel:
			d := int16(uint16(m.wParam >> 16))
			// lParam 是屏幕坐标，需转成客户区坐标后再送 UI 判定命中区域
			px, py := int32(int16(uint16(m.lParam))), int32(int16(uint16(m.lParam>>16)))
			x.ev.MX, x.ev.MY = clientPt(m.hwnd, px, py)
			if d > 0 {
				x.ev.Wheel = 1
			} else if d < 0 {
				x.ev.Wheel = -1
			}
		case wmChar, wmIMEChar:
			c := rune(m.wParam)
			if m.wParam >= 32 && c != 0x7f && c != 0xffff {
				x.ev.Key = c
			}
		case wmKeyDown, wmSysKeyDown:
			switch int(m.wParam) {
			case vkBack:
				x.ev.Back = true
			case vkReturn:
				x.ev.Enter = true
			case vkEscape:
				x.ev.Esc = true
			case vkV:
				if r, _, _ := procGetKeySt.Call(vkControl); int16(r) < 0 {
					x.ev.Paste = true
				}
			}
		case wmPaint:
			var ps paintStruct
			hdc, _, _ := procBeginP.Call(m.hwnd, uintptr(unsafe.Pointer(&ps)))
			if x.memDC != 0 && x.w > 0 && x.h > 0 {
				procBitBlt.Call(hdc, 0, 0, uintptr(x.w), uintptr(x.h), x.memDC, 0, 0, srccopy)
			}
			procEndP.Call(m.hwnd, uintptr(unsafe.Pointer(&ps)))
		case wmClose, wmDestroy:
				x.ev.Closed = true
		default:
			procTrans.Call(uintptr(unsafe.Pointer(&m)))
			procDisp.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	*ev = x.ev
	x.ev.Click, x.ev.Release, x.ev.Wheel = false, false, 0
	x.ev.Key, x.ev.Back, x.ev.Enter, x.ev.Esc, x.ev.Paste = 0, false, false, false, false
	return !x.ev.Closed
}

// clientPt 把屏幕坐标换成客户区坐标（POINT 结构，两个 int32）
func clientPt(hwnd uintptr, x, y int32) (int, int) {
	pt := [2]int32{x, y}
	user32.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	return int(pt[0]), int(pt[1])
}

func (x *win32) blit(px []byte) {
	if x.bits == nil || len(px) < x.w*x.h*4 {
		return
	}
	copy(x.bits, px[:x.w*x.h*4])
	// DIB 是 32 位 BGRA，A 通道必须为不透明：
	// Canvas 的 alpha 是 0（X11 真彩色不读 alpha），若原样上传，Win32 会把它当
	// "完全透明" 处理，BitBlt 之后整屏就是纯黑——这正是之前黑屏的根因。
	for i := 3; i < len(x.bits); i += 4 {
		x.bits[i] = 0xFF
	}
	// 直接 BitBlt 到窗口 DC 上屏。
	// 不走 InvalidateRect + WM_PAINT：WM_PAINT 是"伪消息"，只有在消息队列
	// 空了的时候才会被合成，而我们每帧都在 PeekMessage 轮询，队列几乎不可能空，
	// 结果就是 WM_PAINT 迟迟不来、界面永远停在第一帧（甚至纯黑）。
	x.present()
}

// present 把内存 DIB 直接贴到窗口客户区
func (x *win32) present() {
	if x.hwnd == 0 || x.memDC == 0 || x.w <= 0 || x.h <= 0 {
		return
	}
	hdc, _, _ := procGetDC.Call(x.hwnd)
	if hdc == 0 {
		return
	}
	procBitBlt.Call(hdc, 0, 0, uintptr(x.w), uintptr(x.h), x.memDC, 0, 0, srccopy)
	procRelDC.Call(x.hwnd, hdc)
}

func (x *win32) size() (int, int) { return x.w, x.h }

func (x *win32) setTitle(s string) {
	procSetTitle.Call(x.hwnd, utf16Ptr(s))
}

// utoa 极简无符号转十进制，避免为一条错误信息引入 strconv
func utoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
