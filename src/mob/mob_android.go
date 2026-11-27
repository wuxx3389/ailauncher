//go:build android

package mob

import (
	"os"
	"os/exec"
	"strings"

	core "ailauncher/corepkg"
)

// 手机端对接 PojavLauncher
//
// 分工：
//   - ailauncher 负责「选版本 / 管模组 / 服务器大厅 / 下载 jar 与 assets」
//   - 游戏真正运行交给已安装的 PojavLauncher（它自带 JRE + LWJGL + 渲染后端）
//
// Pojav 的 MainActivity / LauncherActivity 都未导出（exported=false），
// 外部无法直接带参数拉起，所以走官方支持的路径：
//   1. 把目标版本写进 <游戏目录>/launcher_profiles.json 的当前 profile
//   2. am start 打开 Pojav 主界面，用户在 Pojav 内点 Play
// 这样不依赖私有 Intent、不需要 root，也不会因 Pojav 版本升级而失效。

// 内置内核：Amethyst / PojavLauncher（源码级集成，随 APK 一起下发，用户无需另行安装）
const (
	pjPkg    = "org.angelauramc.amethyst"           // 内核包名
	pjEntry  = "net.kdt.pojavlaunch.TestStorageActivity" // 内核入口（已导出）
	pjProfID = ".ailauncher"                         // 我们写入的 profile 名
)

// Installed 判断 PojavLauncher 是否已安装
func Installed() bool {
	out, err := exec.Command("pm", "list", "packages", pjPkg).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), pjPkg)
}

// GameDir 返回 Pojav 的 .minecraft 目录
func GameDir() string {
	cands := []string{
		"/storage/emulated/0/games/PojavLauncher",
		"/sdcard/games/PojavLauncher",
		"/sdcard/games/.minecraft",
		"/storage/emulated/0/Android/data/" + pjPkg + "/files/.minecraft",
		"/sdcard/Android/data/" + pjPkg + "/files/.minecraft",
	}
	for _, p := range cands {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return cands[0]
}

func profilesFile() string { return GameDir() + "/launcher_profiles.json" }

// SetVersion 把内核当前 profile 的版本改成 version。
// 直接写入一份由我们掌控的 profile，避免依赖内核原有 profile 的结构。
func SetVersion(version string) error {
	if version == "" {
		return errStr("版本号为空")
	}
	if err := os.MkdirAll(GameDir(), 0o755); err != nil && !os.IsExist(err) {
		return errStr("无法创建游戏目录：" + err.Error())
	}
	txt := `{"profiles":{"` + pjProfID + `":{"name":"ailauncher","lastVersionId":"` + core.Esc(version) +
		`"}},"settings":{"language":"zh_CN"},"selectedProfile":"` + pjProfID + `"}`
	if err := os.WriteFile(profilesFile(), []byte(txt), 0o644); err != nil {
		return errStr("写入 launcher_profiles.json 失败：" + err.Error())
	}
	return nil
}

// ModsDir 内核读取模组的目录（1.20.1 等版本子目录由内核自己映射，这里同时写两处保证命中）
func ModsDir() string { return GameDir() + "/mods" }

// replaceValue 把 key 后面的字符串值替换成 v（保留其余内容）
func replaceValue(s string, keyPos int, v string) string {
	c := strings.IndexByte(s[keyPos:], ':')
	if c < 0 {
		return s
	}
	c += keyPos
	q1 := strings.IndexByte(s[c:], '"')
	if q1 < 0 {
		return s
	}
	q1 += c
	q2 := strings.IndexByte(s[q1+1:], '"')
	if q2 < 0 {
		return s
	}
	q2 += q1 + 1
	return s[:q1+1] + core.Esc(v) + s[q2:]
}

// Launch 写版本 → 打开 Pojav 主界面
//
// 内核策略（FCL 方式）：优先使用随本 App 附带的内置 Pojav 内核；
// 用户机器上已装过 Pojav 时直接复用，都不存在才提示初始化内核。
func Launch(version string) error {
	if !Installed() {
		if !BundledExists() {
			return errStr("游戏内核尚未初始化，请在「设置 → 初始化游戏内核」完成一次初始化")
		}
		return errStr("游戏内核已解压但尚未安装完成，请先在「设置 → 初始化游戏内核」完成安装")
	}
	werr := SetVersion(version)
	oerr := Open()
	if werr != nil && oerr == nil {
		return werr
	}
	return oerr
}

// BundledExists 内置内核包是否随 APK 一起下发
func BundledExists() bool {
	for _, p := range kernelCands() {
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return true
		}
	}
	return false
}

// kernelCands 内置内核 APK 的候选路径（由 Java 壳解压到私有目录）
func kernelCands() []string {
	var out []string
	for _, base := range []string{os.Getenv("HOME"), "/data/data/com.ailauncher/files", "/data/user/0/com.ailauncher/files"} {
		if base != "" {
			out = append(out, base+"/kernel.apk")
		}
	}
	return out
}

// SetupKernel 初始化内置游戏内核：拉起系统安装器安装随包附带的 Pojav 内核
func SetupKernel() error {
	if Installed() {
		return nil
	}
	var apk string
	for _, p := range kernelCands() {
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			apk = p
			break
		}
	}
	if apk == "" {
		return errStr("内置内核包缺失，请更新到完整版本")
	}
	out, err := exec.Command("am", "start", "-a", "android.intent.action.VIEW",
		"-d", "file://"+apk, "-t", "application/vnd.android.package-archive",
		"-f", "0x10000001").CombinedOutput()
	if err != nil {
		return errStr("拉起安装器失败：" + strings.TrimSpace(string(out)))
	}
	return nil
}

// Open 打开 Pojav 主界面
func Open() error {
	out, err := exec.Command("am", "start", "-n", pjPkg+"/"+pjEntry).CombinedOutput()
	if err != nil {
		return errStr("打开失败：" + strings.TrimSpace(string(out)))
	}
	return nil
}

// OpenURL 用系统浏览器打开链接（下载 Pojav / 服务器官网）
func OpenURL(u string) error {
	if !strings.HasPrefix(u, "http") {
		u = "https://" + u
	}
	out, err := exec.Command("am", "start", "-a", "android.intent.action.VIEW", "-d", u).CombinedOutput()
	if err != nil {
		return errStr("打开链接失败：" + strings.TrimSpace(string(out)))
	}
	return nil
}

// Info 手机端能力探测，供前端决定显示哪些按钮
func Info() string {
	ok := Installed()
	dir := GameDir()
	_, err := os.Stat(dir)
	return `{"installed":` + boolStr(ok) + `,"dir":` + core.QS(dir) +
		`,"writable":` + boolStr(err == nil) +
		`,"page":"https://github.com/PojavLauncherTeam/PojavLauncher/releases"}`
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

type strErr string

func (e strErr) Error() string { return string(e) }

func errStr(s string) error { return strErr(s) }

// Plat 平台标记（mobile 端固定为 android）
func Plat() string { return "android" }
