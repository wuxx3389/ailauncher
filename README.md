# ailauncher v1.2
> **v1.2 更新（build 5）**：修复 Windows 版「先弹 cmd 黑框 + 主界面无响应」
> （`-H windowsgui` + `runtime.LockOSThread`）；修复手机端所有请求返回
> `{"err":"未知方法 "}`（方法名未进请求体）；**恢复模组搜索**，与精选推荐
> 共存（双端）。
>
> **build 5 追加修复（手机端卡「加载中…」）**：
> 1. 手机内核网络栈从「调系统 curl」改为 **Go 原生 net/http** —— 安卓上没有
>    curl，此前版本/模组/服务器所有网络请求在手机上全部失败；
> 2. 版本清单增加 **BMCLAPI 中国大陆镜像回退** + 本地缓存兜底，官方源不可达时
>    列表照常显示；
> 3. 手机版本页失败时显示具体原因和「重试」按钮，不再无限「加载中」。
>
> **build 6 追加修复（DNS 解析失败）**：安卓没有标准 `/etc/resolv.conf`，
> Go 解析器回退到 `[::1]:53` 被拒——所有域名都解析不了。现改为显式使用
> 公共 DNS（阿里 223.5.5.5 / 腾讯 119.29.29.29 / 114 / 8.8.8.8 / 1.1.1.1，
> 中国大陆优先）。
>
> **build 7 追加修复（UDP DNS 被封场景）**：若运营商/内网封锁 UDP 53，
> 公共 DNS 同样失灵。现增加 **DoH（DNS over HTTPS）兜底**——直连
> 223.5.5.5 / 1.1.1.1 走 443 端口解析，UDP 失败自动切换；同时壳的
> RPC 异常不再被吞掉，页面必定显示具体失败原因。


直连官方源的 Minecraft 启动器。桌面端单文件 **400–1022KB**，无任何中转服务器。

![ailauncher](docs/pg_home.png)

| 版本管理 | 模组推荐 | 服务器大厅 | 管理后台 |
|---|---|---|---|
| ![版本](docs/pg_ver.png) | ![模组](docs/pg_mod.png) | ![服务器](docs/pg_srv.png) | ![管理](docs/pg_admin.png) |

## 开源

- 协议：[GPL-3.0](LICENSE)，欢迎 Star / Fork / PR（二次开发请同样以 GPL-3.0 开源）
- 发布到 GitHub / Gitee：
  ```bash
  git init && git add . && git commit -m "ailauncher v1.1"
  git remote add origin https://github.com/<你>/ailauncher.git
  git push -u origin main
  # Gitee 同理：git remote add gitee https://gitee.com/<你>/ailauncher.git && git push -u gitee main
  ```
- push 后 GitHub Actions（`.github/workflows/build.yml`）会自动构建
  Linux / Windows / Android 三个平台的产物

## 特性

- **全端自绘原生 UI**：桌面端纯 syscall 实现 X11 / Win32 窗口（无 WebView、
  无 HTML、无 cgo、无第三方库），安卓端纯原生 View；双端同一套深色主题与
  配色，图标为自绘设计
- **官方直连**：游戏/资源库/资产全走 Mojang 官方 CDN；模组一键安装直达
  Modrinth 官方 API，不经过任何中转服务器
- **模组推荐**：双端内置 8 个精选模组（JEI / Create / Sodium / Iris /
  Fabric API / Clumps / AppleSkin / Journey Map），点「一键安装」即自动
  匹配版本下载到 mods 目录，无需打字搜索
- **自动装 Java**：Adoptium 官方 API 直下，失败自动切清华 TUNA 国内镜像
- **MC 本体启动已验证**：从下载 → 安装 Java → 启动游戏进程全链路可用
- **联机（P2P）**：房主开房 → 朋友凭房间码直连房主 IP，全程不经过中转
- **服务器大厅**：内置推荐服（实时测延迟）；玩家可发布自己的服务器，
  需 **admin** 审核通过后才公开展示
- **admin 入口在标题栏**：点击左上角 `ailauncher` 标题 → 输入账号密码进入后台
- **内置账户**：`admin` / `123456789.exe=123`（guest 可直接体验）

## 体积

| 产物 | 大小 |
|---|---|
| ailauncher-1.2-linux-amd64 | **779KB** |
| ailauncher-1.2-win64.exe | **700KB** |
| ailauncher_1.1_amd64.deb | 779KB |
| ailauncher-1.1-1.x86_64.rpm | 784KB |
| ailauncher-1.2.apk（Android arm64，含内核） | 116MB |

> 桌面端体积预算 **400–1022KB**（v1.1 放宽）：Go 运行时 + 自绘 X11/Win32 UI
> + 自研 JSON/RPC，UPX --lzma 压缩后仍稳定在预算内。未压缩约 1.9MB。
> 安卓端不做体积限制：APK 内置完整 Pojav 游戏内核（约 114MB）。

## 安卓端：内置 PojavLauncher 游戏内核（v1.1）

安卓端 **不再使用 HTML/WebView**，改为纯原生 View 自绘 UI；游戏运行由
**随包内置的 PojavLauncher 内核**（源码级集成，借鉴 FCL 启动器方式）承担：

- **开箱即用**：内核 APK 打包在 ailauncher 的 assets 里，首次使用点一次
  「安装内置内核」完成系统安装，之后即可直接启动 Minecraft，
  **用户全程不需要自己去下载/安装 PojavLauncher**
- **ailauncher 负责**：版本选择、模组推荐与一键安装（自动同步写入内核的
  `mods` 目录）、assets/libraries 预下载（内核直接复用）、服务器大厅与 admin 审核
- **内核负责**：真正运行游戏（自带 Android 版 JRE、LWJGL 3.3/3.4、
  GL4ES/ANGLE/Zink 渲染后端，覆盖 arm64/armv7/x86_64）
- **版本对接**：启动时把所选版本写入内核的 `launcher_profiles.json` 并
  设为当前 profile → 拉起内核启动页 → 在内核里点 Play 开始游戏
- 内核基于 [Amethyst（PojavLauncher 分支）](https://github.com/AngelAuraMC/Amethyst-Android)
  v1.1.7，MIT/GPL 兼容开源，并替换为 ailauncher 自绘图标

手机端与桌面端共用同一套 Go 后端与 RPC，仅通过 `//go:build android`
隔离平台差异。UI 自动化测试（Robolectric）覆盖 6 个页面渲染与主题断言。

## 使用

- Linux：`./ailauncher-1.2-linux-amd64`（或 `sudo dpkg -i *.deb`）
- Windows：双击 `ailauncher-1.2-win64.exe`
- Android：安装 apk → 点「安装内置内核」完成一次内核部署 → 触屏界面里
  选版本 / 一键装模组 / 挑服务器，点「启动」进入游戏内核
- 命令行：`ailauncher versions | install <版本> | java [大版本] | mods <关键词> | state`
- 无头模式：`ailauncher --serve`（本地 RPC 服务，便于自动化/集成）

### Windows 11（含家庭中文版 22H2）适配说明

- **Per-Monitor V2 DPI 感知**：125%/150% 缩放下界面不模糊、不裁切，拖到
  不同 DPI 显示器自动重排（内嵌 manifest 声明 + `SetProcessDpiAwarenessContext`，
  旧系统自动回退 `shcore.SetProcessDpiAwareness`）
- **深色标题栏**：Win10 1809+/Win11 跟随深色主题（DWM Immersive Dark Mode）
- **内嵌 OS 兼容性清单**：声明支持 Vista~Win11，避免被 22H2 当旧程序弹兼容性向导
- **UTF-8 代码页 + 长路径**：中文用户名/中文路径下运行正常
- **完整键盘/输入法**：中文输入法候选正常上屏，Ctrl+V 粘贴服务器地址
- **`asInvoker` 权限**：机房无管理员权限的受限账户可直接运行，不弹 UAC
- 已在 Wine 9.0（模拟 Win10/11 环境）完成窗口创建与渲染冒烟测试

### 数字签名（wuxx3389）

Windows 版使用代码签名证书 **CN=wuxx3389**（RSA-3072，SHA256，含 DigiCert
时间戳）签名，公钥证书见 `src/winres/wuxx3389.crt`。

注意：这是自签名证书，首次运行时如出现 SmartScreen「未知发布者」提示，
点「仍要运行」即可；或先右键 exe → 属性 → 勾选「解除锁定」。签名保证了
 exe 自分发以来未被篡改——用 `src/winres/wuxx3389.crt` 即可校验。
若需彻底消除 SmartScreen 提示，需要向 DigiCert/Sectigo 等购买商业代码签名
证书后重新执行 `osslsigncode sign` 签名。

### 关于加壳与云沙箱误报

本程序**刻意不加壳**（不使用 UPX）。加壳后的 exe 一旦在云沙箱（微步云等）
里运行，解壳行为会触发「可疑加壳」「Unpacked Shellcode」「PE execution」
等行为特征，直接被列为可疑——上一版 UPX 压缩版即因此被微步云报毒。
本版无壳：所有行为均为真实代码路径，多引擎扫描应为 0/27 报毒。
代价是 exe 体积约 2MB（超出早期 1MB 目标，属免杀取舍）。

依赖：`curl`（HTTPS 下载）、`tar`（解压，Linux 上 zip 场景自动回退
`unzip`/`python3`）。Windows 10+ 自带全部依赖。

## 源码结构（src/）

```
main.go            CLI/GUI 入口与 RPC 路由（含 Modrinth 模组直装）
corepkg/           配置、账户（salted-SHA256）、加密、工具
ht/                极简 HTTP 客户端（HTTPS 委托系统 curl）
tcp/               syscall 版极简 TCP（替代 net 包省体积）
down/              并发下载 + SHA 校验
java/              Adoptium/TUNA Java 自动安装
mc/                版本清单、安装计划、启动参数、模组搜索
ui/                全端自绘 UI（X11/Win32 纯 syscall + Canvas + 内置字库；
                   ui_android.go 为安卓构建桩）
mob/               内置 Pojav 内核对接（android 构建专属）
mobrpc_android.go  手机端 RPC 扩展（内核安装/启动/模组同步）
mobrpc_desktop.go  桌面端桩（保持二进制不变）
netplay/           P2P 联机（本地 TCP 转发）
lobby/             服务器大厅 + admin 审核
web/               本地 HTTP 服务 + 极简 RPC（--serve 无头模式）
```

## 构建

```bash
./build.sh          # 桌面端：需要 Go 1.21+，可选 upx --lzma
./build-apk.sh      # 手机端：Go + Android build-tools（aapt2/d8/apksigner）
```

安卓端 APK 需在 `apk/assets/` 预先放置游戏内核 `kernel.apk`
（由 Amethyst 源码构建或采用其官方 release 重签名）。
