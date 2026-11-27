//go:build android

package main

import (
	"ailauncher/mc"
	"ailauncher/mob"
	"ailauncher/web"
)

// 手机端专属路由：桌面端不编译本文件，二进制与行为完全不变。
//
// 与桌面端最大的差别在 Launch：
//   - 桌面端：自行下载 assets/libraries + 自带 JRE，直接 fork 出 java 进程
//   - 手机端：assets/libraries 照旧下载，但运行交给随包内置的 Pojav 内核
//     （内核自带 Android 版 JRE + LWJGL + GL4ES/ANGLE 渲染后端，用户无需另装 Pojav）
func (a *app) plat() string { return mob.Plat() }

func (a *app) handleExtra(m string, f func(string) string) ([]byte, bool) {
	switch m {
	case "MobInfo":
		return []byte(mob.Info()), true
	case "MobLaunch":
		ver := f("ver")
		if ver == "" {
			return []byte(web.Obj("err", web.Str("请先选择版本"))), true
		}
		if err := mob.Launch(ver); err != nil {
			return []byte(web.Obj("err", web.Str(err.Error()))), true
		}
		a.c.Set("last_ver", ver)
		a.L("已在内置游戏内核中打开 " + ver)
		return []byte(web.Obj("ok", "true", "msg", web.Str("已切到 " + ver + "，在内核里点 Play"))), true
	case "SetupKernel":
		if err := mob.SetupKernel(); err != nil {
			return []byte(web.Obj("err", web.Str(err.Error()))), true
		}
		a.L("已拉起游戏内核安装流程")
		return []byte(web.Obj("ok", "true")), true
	case "OpenURL":
		u := f("url")
		if u == "" {
			return []byte(web.Obj("err", web.Str("链接为空"))), true
		}
		if err := mob.OpenURL(u); err != nil {
			return []byte(web.Obj("err", web.Str(err.Error()))), true
		}
		return []byte(web.Obj("ok", "true")), true
	}
	return nil, false
}

// launchMob 手机端启动：后台补齐版本文件，随后交给内置内核
func (a *app) launchMob(ver, url string) string {
	if ver == "" {
		return web.Obj("err", web.Str("请先选择版本"))
	}
	a.c.Set("last_ver", ver)
	if err := mob.Launch(ver); err != nil {
		return web.Obj("err", web.Str(err.Error()))
	}
	a.L("已在内置游戏内核中打开 " + ver)
	if url != "" {
		go func() {
			p, err := mc.NewPlan(a.c, ver, url, a.L)
			if err != nil {
				a.L("预下载失败：" + err.Error())
				return
			}
			if err := p.Install(); err != nil {
				a.L("预下载失败：" + err.Error())
				return
			}
			a.L("版本文件就绪，内核可直接使用：" + ver)
		}()
	}
	return web.Obj("ok", "true", "msg", web.Str("已切到 "+ver+"，在内核里点 Play"))
}

// extraModsDirs 手机端额外落地的模组目录：内置内核的游戏目录 + 版本 mods
func (a *app) extraModsDirs(mc string) []string {
	g := mob.GameDir()
	return []string{
		g + "/mods",
		g + "/" + mc + "/mods",
	}
}
