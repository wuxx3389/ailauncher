//go:build linux

package ui

// clipText Linux 下暂不支持读取剪贴板（X11 无剪贴板协议，需要窗口属主协商），返回空串。
func clipText() string { return "" }
