package mc

import (
	"strconv"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	core "ailauncher/corepkg"

	"ailauncher/down"
	"ailauncher/jsn"
	"ailauncher/mir"
)

const (
	metaURL     = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	metaURLB    = "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json"
	metaURLC    = "https://bmclapi2.bangbang93.com/mc/game/version_manifest_v2.json" // 中国大陆镜像
	resourceURL = "https://resources.download.minecraft.net/"
	mrAPI       = "https://api.modrinth.com/v2/"
	cfAPI       = "https://api.curseforge.com/v1/mods/search"
)

// Version 清单条目
type Version struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	URL  string `json:"url"`
	Time string `json:"time"`
}

type VersionList struct {
	Latest   string    `json:"latest"`
	Snapshot string    `json:"snapshot"`
	Versions []Version `json:"versions"`
}

// 平台名
func OSName() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "osx"
	}
	return "linux"
}

func ArchName() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "386":
		return "x86"
	}
	return runtime.GOARCH
}

func NativeKey() string {
	switch runtime.GOOS {
	case "windows":
		return "natives-windows"
	case "darwin":
		if runtime.GOARCH == "arm64" {
			return "natives-macos-arm64"
		}
		return "natives-macos"
	}
	if runtime.GOARCH == "arm64" {
		return "natives-linux-arm64"
	}
	return "natives-linux"
}

// Versions 官方版本清单（带缓存，直连 Mojang）
func Versions(c *core.Cfg, log func(string)) (VersionList, error) {
	var out VersionList
	cache := c.R("cache", "versions.json")
	if st, err := os.Stat(cache); err == nil && core.Since(st.ModTime()) < 3 {
		if b, err := os.ReadFile(cache); err == nil {
			if v, e := jsn.Parse(b); e == nil {
				out = decodeList(v)
				if len(out.Versions) > 0 {
					return out, nil
				}
			}
		}
	}
	var last error
	for _, u := range []string{metaURL, metaURLB, metaURLC} {
		b, err := down.Fetch(u, 8<<20)
		if err != nil {
			last = err
			continue
		}
		v, err := jsn.Parse(b)
		if err != nil {
			last = err
			continue
		}
		out = decodeList(v)
		if len(out.Versions) > 0 {
			os.WriteFile(cache, b, 0o644)
			return out, nil
		}
	}
	// 全部源都失败（含 BMCLAPI 镜像）：用过期的本地缓存兜底，列表永远能给出来
	if b, err := os.ReadFile(cache); err == nil {
		if v, e := jsn.Parse(b); e == nil {
			if old := decodeList(v); len(old.Versions) > 0 {
				log("在线清单不可用（" + errS(last) + "），已使用本地缓存")
				return old, nil
			}
		}
	}
	if last == nil {
		last = errors.New("版本清单为空")
	}
	log("版本清单获取失败：" + last.Error())
	return out, last
}

func errS(e error) string {
	if e == nil {
		return "未知原因"
	}
	return e.Error()
}

func decodeList(v *jsn.Value) VersionList {
	var l VersionList
	l.Latest = v.Path("latest.release").S2("")
	l.Snapshot = v.Path("latest.snapshot").S2("")
	arr := v.Get("versions")
	if arr == nil {
		return l
	}
	for i := 0; i < arr.Len(); i++ {
		it := arr.At(i)
		l.Versions = append(l.Versions, Version{
			ID:   it.Get("id").S2(""),
			Type: it.Get("type").S2(""),
			URL:  it.Get("url").S2(""),
			Time: it.Get("releaseTime").S2(""),
		})
	}
	return l
}

// ---------- 安装计划 ----------

type Plan struct {
	Meta   *jsn.Value
	ID     string
	Major  int
	Cfg    *core.Cfg
	mode   string
	log    func(string)
}

// NewPlan 拉取版本元数据并计算所需 Java 大版本
func NewPlan(c *core.Cfg, version, url string, log func(string)) (*Plan, error) {
	if url == "" {
		vl, err := Versions(c, log)
		if err != nil && len(vl.Versions) == 0 {
			return nil, err
		}
		for _, v := range vl.Versions {
			if v.ID == version {
				url = v.URL
				break
			}
		}
	}
	if url == "" {
		return nil, errors.New("找不到版本 " + version)
	}
	cache := c.R("cache", "meta_"+core.Hash(url)+".json")
	var b []byte
	if x, err := os.ReadFile(cache); err == nil {
		b = x
	} else {
		x, err := down.Fetch(url, 8<<20)
		if err != nil {
			return nil, err
		}
		os.WriteFile(cache, x, 0o644)
		b = x
	}
	m, err := jsn.Parse(b)
	if err != nil {
		return nil, err
	}
	id := m.Get("id").S2(version)
	major := m.Path("javaVersion.majorVersion").I(0)
	if major == 0 {
		major = 8
		if newerThan1_20_5(id) {
			major = 21
		} else if newerThan1_18(id) {
			major = 17
		}
	}
	return &Plan{Meta: m, ID: id, Major: major, Cfg: c, mode: c.Get("mirror"), log: log}, nil
}

func newerThan1_18(id string) bool {
	p := strings.SplitN(id, ".", 3)
	if len(p) < 2 {
		return false
	}
	var a, b int
	a, _ = strconv.Atoi(p[0])
	b, _ = strconv.Atoi(p[1])
	return a > 1 || b >= 18
}

func newerThan1_20_5(id string) bool {
	p := strings.SplitN(id, ".", 3)
	if len(p) < 3 {
		return false
	}
	var b, c int
	_, _ = strconv.Atoi(p[0])
	b, _ = strconv.Atoi(p[1])
	c, _ = strconv.Atoi(strings.SplitN(p[2], "-", 2)[0])
	if b > 20 {
		return true
	}
	return b == 20 && c >= 5
}

func (p *Plan) Jar() string { return p.Cfg.R("game", p.ID, "client.jar") }

type job struct {
	url, path, sha string
	size           int64
}

// Install 下载 client.jar / libraries / natives / asset index / assets，全部官方直链
func (p *Plan) Install() error {
	var jobs []job
	if d := p.Meta.Path("downloads.client"); d != nil {
		jobs = append(jobs, job{d.Get("url").S2(""), p.Jar(), d.Get("sha1").S2(""), int64(d.Get("size").I(0))})
	}
	libs := p.Meta.Get("libraries")
	if libs != nil {
		for i := 0; i < libs.Len(); i++ {
			l := libs.At(i)
			if !rulesOK(l.Get("rules")) {
				continue
			}
			if a := l.Path("downloads.artifact"); a != nil && a.Get("url") != nil {
				jobs = append(jobs, job{a.Get("url").S2(""), p.Cfg.R("libraries", a.Get("path").S2("")),
					a.Get("sha1").S2(""), int64(a.Get("size").I(0))})
			}
			if n := l.Get("natives"); n != nil {
				if k := n.Get(OSName()); k != nil {
					if f := l.Get("downloads.classifiers").Get(k.S2("")); f != nil {
						jobs = append(jobs, job{f.Get("url").S2(""), p.Cfg.R("libraries", f.Get("path").S2("")),
							f.Get("sha1").S2(""), int64(f.Get("size").I(0))})
					}
				}
			}
		}
	}
	idx := p.Meta.Get("assetIndex")
	if idx != nil {
		jobs = append(jobs, job{idx.Get("url").S2(""), p.Cfg.R("assets", "indexes", idx.Get("id").S2("")+".json"),
			idx.Get("sha1").S2(""), int64(idx.Get("size").I(0))})
	}
	if err := p.run(jobs); err != nil {
		return err
	}
	return p.assets()
}

func rulesOK(rules *jsn.Value) bool {
	if rules == nil || rules.K != jsn.Arr || rules.Len() == 0 {
		return true
	}
	osn := OSName()
	ok := false
	for i := 0; i < rules.Len(); i++ {
		r := rules.At(i)
		n := r.Path("os.name").S2("")
		if n == "" || n == osn {
			ok = r.Get("action").S2("") == "allow"
		}
	}
	return ok
}

// run 并发下载，失败的整体返回；已存在且校验通过的直接跳过
func (p *Plan) run(jobs []job) error {
	sem := make(chan int, 8)
	errs := make(chan error, len(jobs)+1)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if j.url == "" || j.path == "" {
			continue
		}
		if down.OK(j.path, j.size, j.sha) {
			continue
		}
		wg.Add(1)
		sem <- 1
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			errs <- down.Get(j.url, j.path, j.sha, j.size, mir.For(j.url, p.mode), p.log)
		}(j)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func (p *Plan) assets() error {
	idx := p.Meta.Get("assetIndex")
	if idx == nil {
		return nil
	}
	b, err := os.ReadFile(p.Cfg.R("assets", "indexes", idx.Get("id").S2("")+".json"))
	if err != nil {
		return err
	}
	v, err := jsn.Parse(b)
	if err != nil {
		return err
	}
	objs := v.Get("objects")
	if objs == nil || objs.O == nil {
		return nil
	}
	type one struct{ h string; s int64 }
	sem := make(chan int, 24)
	errs := make(chan error, len(objs.O)+1)
	var wg sync.WaitGroup
	for _, o := range objs.O {
		h := o.Get("hash").S2("")
		if len(h) < 2 {
			continue
		}
		size := int64(o.Get("size").I(0))
		dst := p.Cfg.R("assets", "objects", h[:2], h)
		if down.OK(dst, size, "") {
			continue
		}
		wg.Add(1)
		sem <- 1
		go func(h, dst string, size int64) {
			defer wg.Done()
			defer func() { <-sem }()
			u := resourceURL + h[:2] + "/" + h
			errs <- down.Get(u, dst, h, size, mir.For(u, p.mode), p.log)
		}(h, dst, size)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// ---------- 模组 ----------

// Mod 搜索结果
type Mod struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Author string `json:"author"`
	Desc   string `json:"desc"`
	Why    string `json:"why"`
}

// Search 直连 Modrinth / CurseForge 官方 API
func Search(c *core.Cfg, src, q, mcv, loader string, log func(string)) ([]Mod, error) {
	switch strings.ToLower(src) {
	case "", "modrinth":
		return modrinth(q, mcv)
	case "curseforge", "cf":
		if c.Get("cf_key") == "" {
			return nil, errors.New("CurseForge 官方 API 需要 key：在 console.curseforge.com 申请后填入设置")
		}
		return curseforge(c, q, mcv)
	}
	return nil, errors.New("未知源：" + src)
}

// API 请求统一走 core.HTTPGet（独立小实现，避免引入 net/http）
func apiGet(u string) ([]byte, error) { return core.GET(u) }

func modrinth(q, mcv string) ([]Mod, error) {
	facets := `[["project_type:mod"]]`
	if mcv != "" {
		facets = `[["versions:` + mcv + `"],["project_type:mod"]]`
	}
	u := mrAPI + "search?limit=20&index=relevance&query=" + core.QE(q) + "&facets=" + core.QE(facets)
	b, err := apiGet(u)
	if err != nil {
		return nil, err
	}
	v, err := jsn.Parse(b)
	if err != nil {
		return nil, err
	}
	hits := v.Get("hits")
	if hits == nil {
		return nil, errors.New("Modrinth 返回格式异常")
	}
	out := make([]Mod, 0, hits.Len())
	for i := 0; i < hits.Len(); i++ {
		h := hits.At(i)
		out = append(out, Mod{
			Source: "modrinth", ID: h.Get("slug").S2(""), Name: h.Get("title").S2(""),
			Author: h.Get("author").S2("-"), Desc: h.Get("description").S2(""),
			Why: "官方 API 直连 · 免 key",
		})
	}
	return out, nil
}

func curseforge(c *core.Cfg, q, mcv string) ([]Mod, error) {
	u := cfAPI + "?gameId=432&classId=6&pageSize=20&searchFilter=" + core.QE(q)
	if mcv != "" {
		u += "&gameVersion=" + core.QE(mcv)
	}
	b, err := core.GETKey(u, "x-api-key", c.Get("cf_key"))
	if err != nil {
		return nil, err
	}
	v, err := jsn.Parse(b)
	if err != nil {
		return nil, err
	}
	data := v.Get("data")
	if data == nil {
		return nil, errors.New("CurseForge 返回格式异常（key 可能无效）")
	}
	out := make([]Mod, 0, data.Len())
	for i := 0; i < data.Len(); i++ {
		d := data.At(i)
		author := "-"
		if a := d.Get("authors").At(0).Get("name"); a != nil {
			author = a.S2("-")
		}
		out = append(out, Mod{
			Source: "curseforge", ID: strconv.Itoa(d.Get("id").I(0)), Name: d.Get("name").S2(""),
			Author: author, Desc: d.Get("summary").S2(""),
			Why: "官方 API 直连 · 文件受作者授权限制",
		})
	}
	return out, nil
}

// Install 安装模组到 versions/<mc>/mods
func Install(c *core.Cfg, src, slug, mcv, loader string, log func(string)) (string, error) {
	dir := c.R("game", mcv, "mods")
	os.MkdirAll(dir, 0o755)
	if strings.HasPrefix(src, "http") {
		p := filepath.Join(dir, down.Name(src))
		return p, down.Get(src, p, "", 0, nil, log)
	}
	if strings.ToLower(src) != "modrinth" {
		return "", errors.New("CurseForge 的 mod 文件需作者允许第三方下载；请粘贴直链或官网下载后放入 mods 目录")
	}
	if loader == "" {
		loader = "fabric"
	}
	u := mrAPI + "project/" + core.QE(slug) + "/version?loaders=" + core.QE(`["`+loader+`"]`)
	if mcv != "" {
		u += "&game_versions=" + core.QE(`["`+mcv+`"]`)
	}
	b, err := apiGet(u)
	if err != nil {
		return "", err
	}
	v, err := jsn.Parse(b)
	if err != nil {
		return "", err
	}
	if v.K != jsn.Arr || v.Len() == 0 {
		return "", errors.New("该模组没有适配当前版本/加载器的文件")
	}
	f := v.At(0).Get("files").At(0)
	if f == nil {
		return "", errors.New("文件列表为空")
	}
	name := f.Get("filename").S2("mod.jar")
	p := filepath.Join(dir, name)
	return p, down.Get(f.Get("url").S2(""), p, f.Path("hashes.sha1").S2(""), int64(f.Get("size").I(0)), nil, log)
}
