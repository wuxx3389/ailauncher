//go:build !android

package main

// 桌面端：不绑定任何手机端逻辑，二进制与 v1.0 保持一致
func (a *app) plat() string { return "desktop" }

func (a *app) handleExtra(string, func(string) string) ([]byte, bool) { return nil, false }

func (a *app) launchMob(ver, url string) string { return `{"err":"unsupported"}` }

// extraModsDirs 桌面端没有外部内核，模组只落在自管目录
func (a *app) extraModsDirs(mc string) []string { return nil }
