package java

import (
	"strconv"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	core "ailauncher/corepkg"
	"ailauncher/down"
	"ailauncher/ht"
	"ailauncher/mir"
)

// Adoptium（Eclipse Temurin）官方分发接口，按"游戏需要的 Java 大版本"自动取
const adoptium = "https://api.adoptium.net/v3/binary/latest/{M}/ga/{O}/{A}/jre/hotspot/normal/eclipse"

// 国内镜像：清华 TUNA 同步的 Adoptium 目录（失败自动回落官方）
const tuna = "https://mirrors.tuna.tsinghua.edu.cn/Adoptium/{M}/jre/{A}/linux/"

func exeName() string {
	if runtime.GOOS == "windows" {
		return "java.exe"
	}
	return "java"
}

func plat() (string, string) {
	a := runtime.GOARCH
	if a == "amd64" {
		a = "x64"
	}
	return runtime.GOOS, a
}

// Find 找本机可用的指定大版本 Java
func Find(c *core.Cfg, major int) string {
	exe := exeName()
	root := c.R("java")
	if es, err := os.ReadDir(root); err == nil {
		for _, e := range es {
			if !strings.HasPrefix(e.Name(), "j"+strconv.Itoa(major)) {
				continue
			}
			p := filepath.Join(root, e.Name(), "bin", exe)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath(exe); err == nil && majorOf(p) == major {
		return p
	}
	for _, env := range []string{"JAVA_HOME", "JDK_HOME"} {
		if h := os.Getenv(env); h != "" {
			p := filepath.Join(h, "bin", exe)
			if _, err := os.Stat(p); err == nil && majorOf(p) == major {
				return p
			}
		}
	}
	return ""
}

// majorOf 解析 java -version（解析失败视为可用，避免误判）
func majorOf(p string) int {
	cmd := exec.Command(p, "-version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return -1
	}
	s := string(out)
	i := strings.Index(s, `version "`)
	if i < 0 {
		return 0
	}
	s = s[i+9:]
	if strings.HasPrefix(s, "1.") {
		return 8
	}
	n := 0
	for k := 0; k < len(s) && s[k] >= '0' && s[k] <= '9'; k++ {
		n = n*10 + int(s[k]-'0')
	}
	return n
}

// Ensure 缺什么装什么：本地优先，其次 Adoptium 官方，最后清华镜像
func Ensure(c *core.Cfg, major int, log func(string)) (string, error) {
	if major <= 0 {
		major = 17
	}
	if p := Find(c, major); p != "" {
		log("Java "+strconv.Itoa(major)+" 已就绪："+p)
		return p, nil
	}
	goos, arch := plat()
	dir := c.R("java", "j"+strconv.Itoa(major))
	os.MkdirAll(dir, 0o755)
	pkg := filepath.Join(dir, "jre.pkg")

	cands := []string{tpl(adoptium, major, goos, arch)}
	// 镜像地址需要具体文件名：先查目录列表，再拼直链
	if runtime.GOOS == "linux" {
		if u := tunaFile(major, arch, "jre"); u != "" {
			cands = append(cands, u)
		}
		if u := tunaFile(major, arch, "jdk"); u != "" {
			cands = append(cands, u)
		}
	}
	var last error
	for i, u := range cands {
		if i > 0 {
			log("官方源失败，切换到镜像：" + down.Name(u))
		}
		log("下载 Java " + strconv.Itoa(major) + " ← " + u)
		if err := down.Get(u, pkg, "", 0, nil, log); err != nil {
			last = err
			log("失败：" + err.Error())
			continue
		}
		if err := Unpack(pkg, dir); err != nil {
			last = err
			log("解压失败：" + err.Error())
			continue
		}
		if p, err := locate(dir); err == nil {
			log("Java " + strconv.Itoa(major) + " 安装完成")
			return p, nil
		}
	}
	if last == nil {
		last = errors.New("无可用的 Java 下载源")
	}
	return "", errors.New("自动安装 Java " + strconv.Itoa(major) + " 失败：" + fmtErr(last) + "（可手动装 JRE " + strconv.Itoa(major) + " 后重试）")
}

// tunaFile 从镜像目录页里找出最新 Linux tar.gz（kind=jre/jdk）
func tunaFile(major int, arch, kind string) string {
	base := strings.Replace(tpl(tuna, major, "", arch), "/jre/", "/"+kind+"/", 1)
	r, err := ht.Get(base)
	if err != nil {
		return ""
	}
	defer r.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	s := string(b)
	best := ""
	for {
		i := strings.Index(s, `href="`)
		if i < 0 {
			break
		}
		s = s[i+6:]
		j := strings.IndexByte(s, '"')
		if j < 0 {
			break
		}
		name := s[:j]
		// 匹配 OpenJDK{M}U-{kind}_...：文件名里 kind 形如 jre_x64 / jdk_x64
		if strings.HasSuffix(name, ".tar.gz") && (strings.Contains(name, "_"+kind+"_") || strings.Contains(name, "-"+kind+"_")) &&
			(best == "" || name > best) {
			best = name
		}
	}
	if best == "" {
		return ""
	}
	return base + best
}

func locate(root string) (string, error) {
	want := exeName()
	var hit string
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil || hit != "" {
			return nil
		}
		if !fi.IsDir() && strings.EqualFold(fi.Name(), want) {
			hit = p
		}
		return nil
	})
	if hit == "" {
		return "", errors.New("包内未找到 java 可执行文件")
	}
	if runtime.GOOS != "windows" {
		os.Chmod(hit, 0o755)
	}
	return hit, nil
}

// Unpack 解压 zip/tar.gz 到 dst，并去掉一层顶层目录
func Unpack(p, dst string) error {
	os.MkdirAll(dst, 0o755)
	tmp := filepath.Join(dst, "_x")
	os.RemoveAll(tmp)
	os.MkdirAll(tmp, 0o755)
	if err := tryUnpack(p, tmp); err != nil {
		return err
	}
	// 上移：若只有一个顶层目录则取其内容
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return err
	}
	src := tmp
	if len(entries) == 1 && entries[0].IsDir() {
		src = filepath.Join(tmp, entries[0].Name())
	}
	es, _ := os.ReadDir(src)
	for _, e := range es {
		os.Rename(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()))
	}
	os.RemoveAll(tmp)
	os.Remove(p)
	return nil
}

func tryUnpack(p, dst string) error {
	low := strings.ToLower(p)
	// 1) 系统 tar（bsdtar 支持全部格式；GNU tar 只支持 tar*）
	flags := "-xf"
	if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
		flags = "-xzf"
	}
	c := exec.Command("tar", flags, p, "-C", dst)
	if err := c.Run(); err == nil {
		return nil
	}
	// 2) unzip（zip 格式）
	if !strings.HasSuffix(low, ".zip") {
		return errors.New("无法解压 " + p + "（缺少 tar 支持）")
	}
	if err := exec.Command("unzip", "-oq", p, "-d", dst).Run(); err == nil {
		return nil
	}
	// 3) python3 兜底（绝大多数 Linux 预装）
	if err := exec.Command("python3", "-m", "zipfile", "-e", p, dst).Run(); err == nil {
		return nil
	}
	return errors.New("解压失败：请安装 unzip 或 bsdtar")
}
func Installed(c *core.Cfg) []string {
	var out []string
	if es, err := os.ReadDir(c.R("java")); err == nil {
		for _, e := range es {
			if e.IsDir() {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

var _ = mir.OfficialURL

// fmtErr 把任意错误转为字符串（替代 fmt 的 %v）
func fmtErr(e error) string {
	if e == nil {
		return "未知"
	}
	return e.Error()
}

// tpl 模板替换（{M}=主版本 {O}=系统 {A}=架构，替代 fmt.Sprintf 去 reflect）
func tpl(s string, major int, a, b string) string {
	return strings.NewReplacer("{M}", strconv.Itoa(major), "{O}", a, "{A}", b).Replace(s)
}
