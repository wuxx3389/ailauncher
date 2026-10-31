package lobby

import (
	"errors"
	"ailauncher/tcp"
	"strconv"
	"strings"
	"sync"
	"time"

	core "ailauncher/corepkg"
)

// 服务器大厅：内置推荐 + 玩家提交（提交后必须 admin 审核通过才展示）

type Entry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Desc    string `json:"desc"`
	Ver     string `json:"ver"`
	Max     int    `json:"max"`
	Ping    int    `json:"ping"`
	Status  string `json:"status"`
	By      string `json:"by"`
	Time    int64  `json:"time"`
}

var mu sync.Mutex

func builtin() []Entry {
	return []Entry{
		{ID: "hypixel", Name: "Hypixel", Host: "mc.hypixel.net", Port: 25565, Ver: "1.8 – 1.21",
			Desc: "全球最大的小游戏服：BedWars、SkyWars、SkyBlock", Max: 90000, Status: "approved"},
		{ID: "mccentral", Name: "MC Central", Host: "play.mccentral.org", Port: 25565, Ver: "1.8 – 1.21",
			Desc: "老牌生存服，社区活跃、插件完善", Max: 3000, Status: "approved"},
		{ID: "purpleprison", Name: "Purple Prison", Host: "play.purpleprison.net", Port: 25565, Ver: "1.8 – 1.21",
			Desc: "监狱玩法，适合喜欢长期 grind 的玩家", Max: 2000, Status: "approved"},
		{ID: "2b2t", Name: "2b2t", Host: "2b2t.org", Port: 25565, Ver: "1.20+",
			Desc: "最老的无政府服务器，无规则、无回档", Max: 500, Status: "approved"},
		{ID: "mcfallout", Name: "MC Fallout", Host: "mcfallout.net", Port: 25565, Ver: "1.20+",
			Desc: "Fallout 主题 RPG 服，任务与自定义装备", Max: 800, Status: "approved"},
	}
}

func load(c *core.Cfg) []Entry {
	var extra []Entry
	extra = decodeEntries(c.Get("servers"))
	return append(builtin(), extra...)
}

func store(c *core.Cfg, all []Entry) {
	var extra []Entry
	for _, e := range all {
		if e.By != "" && e.Status != "deleted" {
			extra = append(extra, e)
		}
	}
	c.Set("servers", encodeEntries(extra))
}

// List 大厅展示（只含已通过审核），并实时测延迟
func List(c *core.Cfg, q, ver string) []Entry {
	mu.Lock()
	all := load(c)
	mu.Unlock()
	out := make([]Entry, 0, len(all))
	ql := strings.ToLower(q)
	for _, e := range all {
		if e.Status != "approved" {
			continue
		}
		if ql != "" && !strings.Contains(strings.ToLower(e.Name+e.Desc+e.Host), ql) {
			continue
		}
		if ver != "" && e.Ver != "" && !strings.Contains(e.Ver, ver) {
			continue
		}
		out = append(out, e)
	}
	sem := make(chan int, 8)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		sem <- 1
		go func(e *Entry) {
			defer wg.Done()
			defer func() { <-sem }()
			e.Ping = ping(e.Host, e.Port)
		}(&out[i])
	}
	wg.Wait()
	sortEntries(out)
	return out
}

func ping(host string, port int) int {
	st := time.Now()
	c, err := tcp.DialTimeout(tcp.JoinHostPort(host, strconv.Itoa(port)), 1500*time.Millisecond)
	if err != nil {
		return -1
	}
	c.Close()
	return int(time.Since(st).Milliseconds())
}

// Publish 玩家提交（进入 pending）
func Publish(c *core.Cfg, e Entry, who string) error {
	e.Name = strings.TrimSpace(e.Name)
	e.Host = strings.TrimSpace(e.Host)
	e.Desc = strings.TrimSpace(e.Desc)
	if e.Name == "" || e.Host == "" {
		return errors.New("服务器名称和地址不能为空")
	}
	if e.Port == 0 {
		e.Port = 25565
	}
	if strings.ContainsAny(e.Host, " /\\") || strings.Contains(e.Host, "://") {
		return errors.New("地址只填域名或 IP，不要带 http:// 或路径")
	}
	mu.Lock()
	defer mu.Unlock()
	all := load(c)
	for _, x := range all {
		if strings.EqualFold(x.Host, e.Host) && x.Port == e.Port {
			if x.Status == "approved" {
				return errors.New("这个服务器已经在列表里了")
			}
			return errors.New("这个服务器已在审核队列中")
		}
	}
	e.ID = "u" + strconv.FormatInt(time.Now().UnixNano()%1e10, 36)
	e.Status = "pending"
	e.By = who
	e.Time = time.Now().Unix()
	store(c, append(all, e))
	return nil
}

// Pending 待审列表（admin 可见）
func Pending(c *core.Cfg) []Entry {
	mu.Lock()
	defer mu.Unlock()
	var out []Entry
	for _, e := range load(c) {
		if e.By != "" && e.Status != "deleted" {
			out = append(out, e)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Time > out[j-1].Time; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Moderate admin 审核
func Moderate(c *core.Cfg, id, act string) error {
	if id == "" {
		return errors.New("缺少条目")
	}
	mu.Lock()
	defer mu.Unlock()
	all := load(c)
	hit := false
	for i := range all {
		if all[i].ID != id {
			continue
		}
		hit = true
		switch act {
		case "approve":
			all[i].Status = "approved"
		case "reject":
			all[i].Status = "rejected"
		case "delete":
			all[i].Status = "deleted"
		default:
			return errors.New("未知操作")
		}
	}
	if !hit {
		return errors.New("条目不存在")
	}
	store(c, all)
	return nil
}

// ---------- 管道分隔行格式存取（比 JSON/gob 更省体积） ----------

func encodeEntries(es []Entry) string {
	var sb strings.Builder
	for _, e := range es {
		f := []string{e.ID, e.Name, e.Host, strconv.Itoa(e.Port), e.Desc, e.Ver,
			strconv.Itoa(e.Max), strconv.Itoa(e.Ping), e.Status, e.By, strconv.FormatInt(e.Time, 10)}
		for i := range f {
			f[i] = strings.NewReplacer("|", "/", "\n", " ").Replace(f[i])
		}
		sb.WriteString(strings.Join(f, "|") + "\n")
	}
	return sb.String()
}

func decodeEntries(s string) []Entry {
	var es []Entry
	for _, ln := range strings.Split(s, "\n") {
		f := strings.Split(ln, "|")
		if len(f) < 11 {
			continue
		}
		port, _ := strconv.Atoi(f[3])
		max, _ := strconv.Atoi(f[6])
		ping, _ := strconv.Atoi(f[7])
		tm, _ := strconv.ParseInt(f[10], 10, 64)
		es = append(es, Entry{ID: f[0], Name: f[1], Host: f[2], Port: port, Desc: f[4],
			Ver: f[5], Max: max, Ping: ping, Status: f[8], By: f[9], Time: tm})
	}
	return es
}

// sortEntries 按在线优先、延迟升序插入排序（不用 sort.Slice 以避免 reflect）
func sortEntries(es []Entry) {
	for i := 1; i < len(es); i++ {
		for j := i; j > 0; j-- {
			a, b := es[j-1], es[j]
			ao, bo := a.Ping > 0, b.Ping > 0
			if ao != bo {
				if bo {
					es[j], es[j-1] = a, b
				} else {
					es[j], es[j-1] = b, a
				}
				continue
			}
			if a.Ping >= b.Ping {
				break
			}
			es[j], es[j-1] = b, a
		}
	}
}
