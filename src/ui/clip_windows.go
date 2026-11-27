//go:build windows

package ui

import (
	"syscall"
	"unsafe"
)

var k32 = syscall.NewLazyDLL("kernel32.dll")

// clipText 读取 Windows 剪贴板文本（GetClipboardData CF_UNICODETEXT）。
// 机房/办公电脑常用 Ctrl+V 粘贴用户名或服务器地址，必须支持。
func clipText() string {
	procOpen := user32.NewProc("OpenClipboard")
	procClose := user32.NewProc("CloseClipboard")
	procGet := user32.NewProc("GetClipboardData")
	procLock := k32.NewProc("GlobalLock")
	procUnlock := k32.NewProc("GlobalUnlock")
	const cfUnicodeText = 13
	if r, _, _ := procOpen.Call(0); r == 0 {
		return ""
	}
	defer procClose.Call()
	h, _, _ := procGet.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	p, _, _ := procLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procUnlock.Call(h)
	// UTF-16，读取到 NUL 为止（上限 4096 字符，防止超大剪贴板卡死）
	var out []uint16
	for i := 0; i < 4096; i++ {
		c := *(*uint16)(unsafe.Pointer(p + uintptr(i*2)))
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return syscall.UTF16ToString(out)
}
