<p align="center">
  <img src="docs/logo.svg" alt="LanCast logo" width="150">
</p>

<p align="center">
  <em>🖥️ 轻量的局域网屏幕共享服务，把本机画面与声音实时投到浏览器，单文件开箱即用。</em>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Source--Available-f5b83d?style=flat-square" alt="license"></a>
  <a href="https://github.com/kaysarsoft/LanCast/actions/workflows/go.yml"><img src="https://img.shields.io/badge/build-passing-35d07f?style=flat-square" alt="build"></a>
  <a href="https://gitee.com/kaysarsoft/LanCast/releases"><img src="https://img.shields.io/github/v/tag/kaysarsoft/LanCast?style=flat-square&label=release&color=5ab0ff&sort=semver" alt="release"></a>
  <a href="#下载安装"><img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20Web-7c8cf8?style=flat-square" alt="platform"></a>
  <a href="#使用说明"><img src="https://img.shields.io/badge/access-browser%20direct-e05d44?style=flat-square" alt="access"></a>
</p>
<p align="center">
  <a href="https://go.dev"><img src="https://img.shields.io/badge/go-1.25%2B-00ADD8?style=flat-square" alt="go"></a>
  <a href="#使用说明"><img src="https://img.shields.io/badge/quality-1080P-35d07f?style=flat-square" alt="quality"></a>
  <a href="#功能特性"><img src="https://img.shields.io/badge/codec-4%3A4%3A4-5ab0ff?style=flat-square" alt="codec"></a>
  <a href="#功能特性"><img src="https://img.shields.io/badge/latency-~50ms-f5b83d?style=flat-square" alt="latency"></a>
  <a href="https://kaysar.top"><img src="https://img.shields.io/badge/author-kaysar.top-e05d44?style=flat-square" alt="author"></a>
</p>

<p align="center">
  <a href="https://gitee.com/kaysarsoft/LanCast">Gitee</a> ·
  <a href="https://github.com/kaysarsoft/LanCast">GitHub</a> ·
  <a href="https://gitee.com/kaysarsoft/LanCast/releases">版本下载</a> ·
  <a href="https://kaysar.top">kaysar.top</a>
</p>

## 功能特性

- **浏览器直接观看**：`/` 为自适应观看页，`/stream` 输出 MJPEG 实时流（默认 1080P，JPEG 采用 **4:4:4 无色度抽样**，彩色文字与细线边缘更清晰），`/audio` 输出系统声音（MP3）。
- **后台管理**：`/admin` 管理开始/暂停/停止共享、访问码、清晰度、画质、帧率、鼠标指针、投屏来源与后台密码。
- **整屏 / 指定窗口**：可共享整个桌面，也可只抓取某个程序窗口（被遮挡也能看）。
- **系统声音**：Linux 通过 PulseAudio + ffmpeg 采集并随画面共享；Windows 暂未适配。
- **局域网安全**：支持访问码（`?k=访问码`）、后台登录会话、PBKDF2 密码哈希。
- **轻量高效**：纯 Go 单文件（Windows 无需运行库）；无人观看或画面静止时自动跳过抓屏/编码。
- **自动检查更新**：启动后及每 6 小时比对 Gitee / GitHub 最新版本。
- **多端接口**：`/api/v1/info` 可发现服务能力，供原生或第三方客户端使用。

## 下载安装

### 选择安装包

到 [Gitee Releases](https://gitee.com/kaysarsoft/LanCast/releases) 或 [GitHub Releases](https://github.com/kaysarsoft/LanCast/releases) 下载对应平台压缩包：

| 平台 | 架构 | 安装包 |
| --- | --- | --- |
| Windows（x64） | amd64 | `lancast-windows-amd64.zip` |
| Windows（ARM） | arm64 | `lancast-windows-arm64.zip` |
| Linux / 银河麒麟（x86_64） | amd64 | `lancast-linux-amd64.tar.gz` |
| Linux / 银河麒麟（aarch64） | arm64 | `lancast-linux-arm64.tar.gz` |

> Linux 安装包以 **glibc 2.28** 为目标编译，兼容银河麒麟 V10 SP1。

### Windows

1. 解压到固定目录，例如 `C:\LanCast`。
2. 双击 `start_lancast.vbs` 后台启动（不弹黑窗）；也可运行 `start.bat` 或命令行 `lancast-server.exe --port 5678`。
3. 首次启动自动生成 `lancast.db`（配置与账号都保存在此文件）。
4. 放行防火墙 TCP 5678（首次弹窗选「专用网络」；或管理员执行）：
   ```bat
   netsh advfirewall firewall add rule name="LanCast 5678" dir=in action=allow protocol=TCP localport=5678
   ```
5. 局域网设备访问：
   - 观看页：`http://<本机IP>:5678/`
   - 后台：`http://<本机IP>:5678/admin`
6. 停止服务双击 `stop_lancast.vbs`。开机自启：把 `start_lancast.vbs` 快捷方式放入 `shell:startup`。

### Linux（银河麒麟 V10 SP1 / Ubuntu / Debian 等）

**一键安装（推荐，需 systemd 与 X11 桌面会话）：**

```bash
curl -fsSL "https://v4.gh-proxy.org/https://raw.githubusercontent.com/kaysarsoft/LanCast/master/install.sh" -o install.sh && sudo bash install.sh
```

国内访问 GitHub 慢时可换 Gitee 源：

```bash
curl -fsSL "https://gitee.com/kaysarsoft/LanCast/raw/master/install.sh" -o install.sh && sudo bash install.sh
```

安装到 `/opt/lancast` 并注册 systemd 服务；完成后任意目录运行 `lancast` 打开管理菜单：

```text
1、安装   2、更新   3、卸载   4、查看状态
5、重置密码   6、启动   7、停止   8、重启   0、退出
```

普通用户可运行 `lancast` 看状态，写操作请用 `sudo lancast`。脚本默认以桌面登录用户运行服务以便抓取 X11 屏幕；可通过 `LANCAST_USER`、`LANCAST_DISPLAY`、`LANCAST_PORT` 覆盖。

**手动安装（精简）：**

```bash
sudo apt install -y libx11-6 libxfixes3 pulseaudio-utils ffmpeg   # 后两项为可选声音依赖
tar -xzf lancast-linux-amd64.tar.gz && cd lancast-linux-amd64
sha256sum -c lancast-server.sha256
bash start.sh --port 5678        # 前台启动；或 nohup ./lancast-server --port 5678 > lancast.log 2>&1 &
sudo ufw allow 5678/tcp          # 放行防火墙（或使用 firewall-cmd / 麒麟安全中心）
bash stop.sh                     # 停止
```

> 需要在已登录的 **X11 图形桌面** 中运行（`DISPLAY=:0`）；纯 SSH、无图形会话或纯 Wayland 下无法抓屏。

## 使用说明

- 后台地址：`http://<本机IP>:5678/admin`，默认账号 **`admin`**，默认密码 **`kaysar123`**（首次登录请立即修改）。
- 观看页快捷键：`F` 全屏 · `空格` 暂停 · `M` 切换 1:1/适应 · `A` 声音。
- 后台「画面与清晰度」可调整输出宽度、JPEG 画质（默认 95）、帧率上限（默认 20）与鼠标指针；抓屏与编码并行执行，渲染时自动做轻度边缘锐化并以 4:4:4 无色度抽样编码，保存后立即生效。
- 观看页显示发虚时，可点顶部「1:1 原始」按原生像素显示（或按 `F` 全屏），避免浏览器缩放导致文字变软。
- 后台「投屏来源」支持整屏或指定程序窗口；Windows 声音暂不可用，不影响画面。
- 忘记后台密码：停止服务后删除 `lancast.db`（含 `-wal`/`-shm`）再启动，恢复默认设置与密码。
- 升级：停止服务 → 替换可执行文件（保留 `lancast.db`）→ 重新启动。

## 命令行参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `--db lancast.db` | `lancast.db` | SQLite 数据库路径（自动创建） |
| `--port 5678` | 数据库值 | 等价于 `--listen 0.0.0.0:端口`，仅本次启动生效 |
| `--listen 0.0.0.0:5678` | `0.0.0.0:5678` | 监听地址，仅本次启动生效 |
| `--display :0` | 数据库值/`:0` | 抓屏的 X11 显示，仅本次启动生效 |
| `--fps 20` | `20` | 目标帧率上限（1–60） |
| `--width 1920` | `1920` | 输出宽度（默认 1080P），`0` = 原始分辨率 |
| `--quality 95` | `95` | JPEG 画质（1–100） |
| `--cursor=false` | `true` | 关闭鼠标指针叠加 |
| `--no-auth` / `--token <码>` | — | 本次启动强制关闭/设置访问码（不改写数据库） |
| `--version` | — | 显示版本号 |

## HTTP 接口

所有接口统一在 `/api/v1` 下（旧 `/api/*` 地址保持兼容）：

| 路径 | 说明 |
| --- | --- |
| `GET /api/v1/info` | 无需鉴权，返回名称、版本、最新版本、共享状态、画面尺寸与端点 |
| `GET /stream` · `/audio` | MJPEG 视频流 / MP3 声音流（需访问码时用 `?k=` 或 Bearer） |
| `GET /api/v1/stats` | 帧率、观看人数、编码耗时、共享与声音状态 |
| `POST /api/v1/admin/login` | 后台登录，返回 `token` 并下发 Cookie |
| `GET/PUT /api/v1/admin/config` | 读取 / 修改运行配置 |
| `GET /api/v1/admin/stats` | 后台运行状态 |
| `GET /api/v1/admin/sources` | 可选投屏窗口列表 |
| `POST /api/v1/admin/sharing/{start,pause,stop}` | 开始 / 暂停 / 停止共享 |
| `GET/POST /api/v1/admin/update[/check]` | 查看 / 立即检查最新版本 |
| `GET /api/v1/admin/logs` · `POST /api/v1/admin/password` | 最近操作日志 / 修改密码 |

```bash
# 发现服务
curl -s http://127.0.0.1:5678/api/v1/info

# 后台登录并修改清晰度、画质
TOKEN=$(curl -s -X POST http://127.0.0.1:5678/api/v1/admin/login \
  -H 'Content-Type: application/json' -d '{"username":"admin","password":"kaysar123"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
curl -s -X PUT http://127.0.0.1:5678/api/v1/admin/config \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"width":1920,"quality":95,"fps":20}'
```

## 源码构建

```bash
# Windows（纯 Go，无 CGO）
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o lancast-server.exe .

# Linux（X11 抓屏使用 CGO）
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o lancast-server .

# 交叉编译 Linux（zig cc，目标 glibc 2.28）
ZIG=/path/to/zig bash scripts/build-linux-x11.sh arm64   # 或 amd64
```

- 依赖：Go 1.25+；Linux 本地构建需 gcc 与 libx11-dev（交叉编译用 zig）；声音需 `pulseaudio-utils` + 带 `libmp3lame` 的 `ffmpeg`。
- Web 框架 Gin · ORM GORM + 纯 Go SQLite（`glebarez/sqlite`）· CLI Cobra · 前端 `go:embed` 内嵌。
- GitHub Actions 自动构建 Windows/Linux × amd64/arm64 四个平台的安装包；Linux ARM 版本需在银河麒麟真机实测后再发布。

<details>
<summary><b>目录结构</b>（点击展开）</summary>

```text
LanCast/
├── cmd/                 cobra 命令与启动参数
├── internal/
│   ├── bootstrap/       启动编排、抓屏主循环
│   ├── capture/         抓屏（X11 cgo / Windows GDI）、缩放与 JPEG 渲染、帧广播
│   ├── audio/           PulseAudio 采集与 MP3 广播
│   ├── server/          Gin 路由、鉴权中间件、接口处理、内嵌前端页面
│   ├── op/              设置、会话、日志、密码哈希等业务存储
│   ├── conf/            配置结构、默认值、版本常量
│   ├── model/ · db/     GORM 模型与 SQLite 初始化
│   ├── update/          版本检查（Gitee / GitHub）
│   └── platform/        Windows 控制台兼容处理
├── pkg/utils/           局域网 IP 等工具
├── docs/index.html      产品介绍静态页
├── install.sh           Linux 一键安装/管理脚本
├── scripts/             Linux X11 交叉编译脚本
├── build.bat · start.bat / build.sh · start.sh · stop.sh
├── start_lancast.vbs · stop_lancast.vbs
└── .github/workflows/   四平台自动构建
```

</details>

## 常见问题

- **打不开页面**：确认服务已启动、设备在同一局域网、防火墙已放行端口；先用本机 `http://127.0.0.1:5678/` 排查。
- **画面模糊**：确认输出宽度为 `1920`（默认）或「原始分辨率」，JPEG 画质保持 `95`（可调到 100）；彩色文字发虚多由 4:2:0 色度抽样引起，本程序已改用 4:4:4；观看端点「1:1 原始」或按 `F` 全屏按点对点显示最清晰。
- **画面卡顿 / 帧率低**：调低输出宽度或画质；无人观看时服务会自动挂起抓屏，几乎不占 CPU。
- **画面延迟大 / 鼠标跟手差**：优先用有线网络或 5GHz Wi-Fi；把帧率上限调到 20–25 更跟手，链路较差时可适当降低画质（如 90）以减小单帧体积。
- **没有声音**：确认后台开启「共享本机声音」；Linux 需 PulseAudio 与 `ffmpeg -encoders | grep libmp3lame`；浏览器禁止自动播放时点一下观看页的「声音」按钮；Windows 暂不支持。
- **版本检查失败**：需要本机能访问 Gitee 或 GitHub；失败不影响画面共享，可稍后点「立即检查更新」重试。
- **Linux 无法抓屏**：确认运行在图形桌面 X11 会话中且 `echo $DISPLAY` 有值（通常 `:0`）。

## 许可协议

本项目为 **“源码可见（Source-Available）”** 项目：允许阅读、学习及非商业原样使用，**禁止商业使用、二次开发（修改/改编/衍生）及分发衍生作品**；商业使用或二次开发请联系作者取得书面授权。详见 [LICENSE](LICENSE)。

Copyright © 2026 [kaysarsoft / kaysar](https://kaysar.top) · [Gitee](https://gitee.com/kaysarsoft/LanCast) · [GitHub](https://github.com/kaysarsoft/LanCast)
