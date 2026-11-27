//go:build windows

package ui

// 从 exe 自身的 RT_GROUP_ICON 资源里取图标，交给窗口类使用。
// 这样任务栏、Alt+Tab、标题栏都显示我们自绘的图标，而不是系统默认空白图标。

import (
	"syscall"
	"unsafe"
)

var (
	procLoadImage  = user32.NewProc("LoadImageW")
	procFindRes    = user32.NewProc("FindResourceW")
	procLoadRes    = user32.NewProc("LoadResource")
	procLockRes    = user32.NewProc("LockResource")
	procSizeofRes  = user32.NewProc("SizeofResource")
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	imageIcon   = 1
	lrDefaultSz = 0x00000040
)

// iconHandle 返回 exe 内嵌图标句柄；找不到就返回 0（系统给默认图标）。
func iconHandle() uintptr {
	hInst, _, _ := procGetModule.Call(0)
	if hInst == 0 {
		return 0
	}
	// 优先按 IDI_APPLICATION 式的第一个资源句柄加载（ID 一般从 1 开始）
	for id := uintptr(1); id <= 4; id++ {
		h, _, _ := procLoadImage.Call(hInst, id, imageIcon, 0, 0, lrDefaultSz)
		if h != 0 {
			return h
		}
	}
	// 退化：枚举 RT_GROUP_ICON 的第一项
	hRes, _, _ := procFindRes.Call(hInst, 1, rtGroupIcon)
	if hRes == 0 {
		return 0
	}
	hData, _, _ := procLoadRes.Call(hInst, hRes)
	if hData == 0 {
		return 0
	}
	p, _, _ := procLockRes.Call(hData)
	if p == 0 {
		return 0
	}
	// GRPICONDIR 结构：reserved(2) type(2) count(2)，随后的 GRPICONDIRENTRY 共 14 字节
	b := unsafe.Slice((*byte)(unsafe.Pointer(p)), 6+14)
	if len(b) < 20 || b[2] != 0 || b[3] != 1 || b[4] == 0 {
		return 0
	}
	iconID := uintptr(b[18]) | uintptr(b[19])<<8
	h, _, _ := procLoadImage.Call(hInst, iconID, imageIcon, 0, 0, lrDefaultSz)
	return h
}

var _ = syscall.Handle(0)
