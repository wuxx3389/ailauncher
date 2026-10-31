package mir

import (
	"strings"
)

// 镜像策略：官方源永远第一；镜像只作为"同一个文件"的备用地址，不做任何中转与代理。

const (
	// 中国大陆镜像（BMCLAPI，镜像 Mojang 文件）
	bmcl = "bmclapi2.bangbang93.com"
)

// 官方域名 → 镜像域名
var table = [][2]string{
	{"piston-meta.mojang.com", bmcl},
	{"piston-data.mojang.com", bmcl},
	{"launchermeta.mojang.com", bmcl},
	{"launcher.mojang.com", bmcl},
	{"libraries.minecraft.net", bmcl + "/maven"},
	{"resources.download.minecraft.net", bmcl + "/assets"},
	{"maven.minecraftforge.net", bmcl + "/maven"},
	{"meta.fabricmc.net", "bmclapi2.bangbang93.com/fabric-meta"},
}

// Sources 下拉选项
type Source struct {
	ID   string
	Name string
	Kind string
	Note string
}

func List() []Source {
	return []Source{
		{"official", "官方源（直连 Mojang / Modrinth / CurseForge）", "official", "默认。完全不经过任何中转"},
		{"bmclapi", "官方优先 + BMCLAPI 镜像回退", "mirror", "官方失败时自动换到中国大陆镜像"},
		{"auto", "自动测速（先官方，超时切镜像）", "mirror", "网络不稳时推荐"},
	}
}

// OfficialURL 返回官方源标识（占位，保持接口稳定）
func OfficialURL() string { return "official" }

// For 返回某文件的备用地址；mode 为 official 时返回空（纯直连）
func For(rawurl, mode string) []string {
	if mode == "" || mode == "official" {
		return nil
	}
	for _, kv := range table {
		if strings.Contains(rawurl, kv[0]) {
			n := strings.Replace(rawurl, kv[0], kv[1], 1)
			if strings.Contains(kv[0], "resources") {
				n = strings.Replace(n, "/assets/assets", "/assets", 1)
			}
			if n != rawurl {
				return []string{n}
			}
		}
	}
	return nil
}
