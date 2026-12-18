# LanCast · 局域网屏幕共享（Go 版，多端模式）

> **许可协议（重要）**：本项目源代码公开，但**禁止商业使用**、**禁止二次开发（修改、改编、制作衍生作品）及分发衍生作品**，详见 [LICENSE](LICENSE)。本项目属于“源码可见（Source-Available）”项目，**不是 OSI 认可的开源许可证**；如需商业使用或二次开发，请联系作者取得书面授权。

**LanCast** 把本机的屏幕画面（Linux 为 X11/XWayland 桌面，Windows 为 GDI 抓屏）与**本机系统声音**（Linux PulseAudio，Windows 暂未适配）实时共享给同一局域网内的 **Windows / 手机 / 平板 / 其它原生客户端**。  
观看端不用装任何软件，浏览器打开一个网址即可观看（只读，不传键盘鼠标）；后台可管理访问码、清晰度、帧率、指针、**是否共享声音**与操作日志。

工程采用模块化分层结构：`cmd` → `internal/bootstrap` → `internal/server`（Gin 路由 + handles + middlewares）→ `internal/op`（业务存储）→ `internal/model` + `internal/db`（GORM + SQLite）→ `internal/conf`；抓屏/渲染/广播在 `internal/capture`，系统声音采集与广播在 `internal/audio`，版本检查在 `internal/update`，通用工具在 `pkg/utils`，前端静态资源内嵌（`internal/server/web`），编译后是 **单文件可执行程序**。

## 多端模式设计

```
                        ┌──────────── 服务端（本机，采集端） ────────────┐
                        │ capture(X11/XFixes) → render(缩放/指针/JPEG)   │
                        │ audio(PulseAudio monitor → ffmpeg MP3)         │
                        │        → hub / 音频广播 → Gin HTTP + SQLite    │
                        └───────────────────┬───────────────────────────┘
              ┌─────────────────────────────┼──────────────────────────────┐
              ▼                             ▼                              ▼
   观看端（多终端同时在线）          管理端（浏览器）              开放 API / 原生客户端
   Windows / 手机 / 平板          /admin 后台页面               /api/v1/info 服务发现
   浏览器：/、/stream、/audio      Cookie 会话登录               /api/v1/stream、/audio、/stats
   PC / 手机自适应观看页          改访问码/清晰度/声音/密码     Bearer token（登录返回）
```

- **观看端 Web**：`/` 是自适应观看页（`viewport` + 移动端媒体查询），Windows Edge/Chrome、手机、平板浏览器都能直接打开；`/stream` 为 `multipart/x-mixed-replace` 的 MJPEG 实时流，`/audio` 为本机系统声音的 MP3 实时流（`audio/mpeg`）。一个抓屏协程编码一帧、一个声音采集进程编码音频，分别广播给所有在线观看端；观看页工具栏带「声音」按钮（也可按 `A`）显示是否共享声音并可静音。
- **管理端 Web**：`/admin` 独立后台页面（账号登录、开始/暂停/停止共享、访问码开关/内容、清晰度/画质/帧率/指针、**是否共享本机声音**、投屏来源（整屏或指定程序窗口）、运行状态（含声音共享状态）、**软件版本与自动更新检查**、最近操作、修改密码）。
- **原生 / 第三方客户端**：统一走 `/api/v1/*`；`GET /api/v1/info` 无需登录即可发现能力与端点；观看访问码可用 `?k=`、`X-Share-Token` 或 `Authorization: Bearer <访问码>`；后台登录返回 `token`（同时下发 Cookie），后续用 `Authorization: Bearer <token>` 即可，不依赖浏览器 Cookie。
- **向后兼容**：旧地址 `/api/stats`、`/api/admin/*`、`/api/config` 全部保留；客户端可逐步迁移到 `/api/v1`。

## 目录结构

```
LanCast/
├── main.go                       仅调用 cmd.Execute()
├── cmd/
│   ├── root.go                   cobra 根命令（版本、Use、RunE）
│   └── server.go                 启动参数（--db/--port/--no-auth/...）→ bootstrap.Run
├── internal/
│   ├── bootstrap/
│   │   ├── bootstrap.go          启动编排：DB → 配置 → 抓屏 → 路由 → 横幅 → 优雅退出
│   │   └── capture.go            抓屏主循环（空闲挂起、变化检测、按帧率节拍）
│   ├── conf/
│   │   ├── config.go             Config / 默认值 / 校验 / ConfigPatch / 命令行覆盖
│   │   ├── const.go              版本号、默认后台账号、会话时长等常量
│   │   └── token.go              随机访问码生成
│   ├── model/models.go           GORM 模型：Setting / Admin / Session / Log
│   ├── db/db.go                  GORM + 纯 Go SQLite 初始化、WAL、AutoMigrate
│   ├── op/
│   │   ├── init.go               首次建库导入旧 config.json
│   │   ├── setting.go            设置读写（settings 表）与运行时配置更新
│   │   ├── sharing.go            共享状态持久化（settings 表 sharing_state）
│   │   ├── password.go           PBKDF2 哈希、默认账号、校验/生成哈希
│   │   ├── session.go            后台会话（sessions 表，重启不掉登录）
│   │   └── log.go                操作日志（logs 表，保留最近 300 条）
│   ├── capture/
│   │   ├── capture_x11.go        Linux cgo 调 X11：整屏/指定窗口抓取、窗口枚举（_NET_CLIENT_LIST）、XFixes 指针
│   │   ├── capture_linux.go      Linux 无 cgo 降级占位实现
│   │   ├── capture_windows.go    Windows 纯 Go GDI 抓屏：BitBlt / PrintWindow / EnumWindows / DrawIconEx
│   │   ├── capture_stub.go       其它平台占位实现
│   │   ├── cursor.go             公共类型 Cursor / WindowInfo / ParseWindowID（无构建标签）
│   │   ├── render.go             双线性缩放、指针叠加、JPEG 编码
│   │   └── hub.go                帧分发中心（一帧广播给所有观看端）
│   ├── audio/
│   │   └── manager.go            本机系统声音采集：PulseAudio monitor 源 → ffmpeg(MP3) → 订阅者广播
│   ├── update/
│   │   └── update.go             版本检查：并行查询 Gitee / GitHub 的 Release / Tag，比较当前版本
│   ├── platform/
│   │   ├── console_windows.go    Windows 控制台关闭快速编辑（防止日志阻塞导致后台无响应）
│   │   └── console_other.go      非 Windows 空实现
│   └── server/
│       ├── router.go             路由装配：观看端 / 管理端 / 开放 API v1
│       ├── middlewares/
│       │   ├── access.go         观看访问码校验（?k= / X-Share-Token / Bearer）
│       │   └── admin.go          后台会话校验（Cookie / Bearer）
│       ├── handles/              base/index/stats/stream/audio/auth/config/admin/sources/sharing/update 接口实现
│       └── web/                  embed.go + static/index.html + static/admin.html
├── pkg/utils/net.go              局域网 IP 探测等通用工具
├── docs/index.html               产品介绍与下载页（单文件静态网页，可直接用 Gitee/GitHub Pages 托管）
├── install.sh                     Linux 一键安装 / 更新 / 卸载管理脚本（systemd，默认 GitHub 加速代理下载）
├── scripts/build-linux-x11.sh    Linux X11+CGO 交叉编译脚本（zig cc，glibc 2.28）
├── scripts/release.sh            发布 Release 到 Gitee / GitHub 并上传四个平台安装包附件
├── .github/workflows/go.yml      GitHub Actions：Windows/Linux × amd64/arm64 四端打包（仅 Artifacts，不发布 Release）
├── build.sh / start.sh / stop.sh                     Linux 编译与启停
├── build.bat / start.bat                             Windows 编译与一键启动
├── start_lancast.vbs / stop_lancast.vbs    Windows 后台启停脚本
├── lancast.db               SQLite 数据库（运行时生成，唯一数据源）
├── config.json.bak               旧版 JSON 配置（运行时导入后改名留档）
```

## 安装教程

> 适用于下载官方编译好的安装包直接部署；想从源码自行编译见下方「多端构建」章节。

### 1. 获取安装包

到 Gitee 或 GitHub 的**版本列表（Releases）**下载对应平台的安装包（当前版本 **v1.0.0**）：

- Gitee 版本列表：<https://gitee.com/kaysarsoft/LanCast/releases>
- GitHub 版本列表：<https://github.com/kaysarsoft/LanCast/releases>

打开页面后找到最新版本（如 `v1.0.0`），在「附件 / Assets」中按设备下载：

| 设备 | 架构判断 | 安装包 |
| --- | --- | --- |
| 普通 Windows 电脑（x64） | 64 位 Intel/AMD | `lancast-windows-amd64.zip` |
| Windows ARM 设备（如骁龙本） | ARM64 | `lancast-windows-arm64.zip` |
| 银河麒麟 / Ubuntu 等 Linux（x86_64） | `uname -m` 显示 `x86_64` | `lancast-linux-amd64.tar.gz` |
| 银河麒麟 ARM 等 Linux（aarch64） | `uname -m` 显示 `aarch64` | `lancast-linux-arm64.tar.gz` |

安装包内已包含可执行文件、启停脚本、README 与 SHA256 校验文件；Linux 包用 zig 以 **glibc 2.28** 为目标交叉编译，兼容银河麒麟 V10 SP1。

### 2. Windows 安装

**系统要求**：Windows 10 / 11（amd64 或 arm64），无需安装 Go、gcc、数据库或其它运行库（数据库为程序自带的 SQLite 文件）。

1. 解压 `lancast-windows-amd64.zip`（ARM 设备用 `lancast-windows-arm64.zip`）到任意固定目录，例如 `C:\LanCast`。不要直接放在压缩包里双击运行。
2. 校验文件（可选）：`certutil -hashfile lancast-server.exe SHA256`，与同目录 `lancast-server.sha256` 中的哈希对比。
3. 启动服务（任选其一）：
   - **双击 `start_lancast.vbs`**：在后台隐藏窗口启动 `lancast-server.exe --port 5678`（无黑窗，推荐日常使用）；
   - **双击 `start.bat`**：弹出控制台窗口运行服务并自动打开观看页；
   - 命令行：在目录中执行 `lancast-server.exe --port 5678`。
4. 首次启动会在程序同目录自动生成 `lancast.db`（全部配置与账号数据都在这个文件里，请勿随意删除）。
5. 若弹出 Windows 防火墙提示，请勾选「专用网络」并允许访问；没弹窗但其它设备访问不到时，可用管理员命令行放行端口：
   ```bat
   netsh advfirewall firewall add rule name="LanCast 5678" dir=in action=allow protocol=TCP localport=5678
   ```
6. 查看本机 IP（`ipconfig`），在同一个局域网内的电脑、手机、平板浏览器打开：
   - 观看页：`http://<本机IP>:5678/`
   - 后台管理：`http://<本机IP>:5678/admin`
7. 停止服务：双击 `stop_lancast.vbs`（或关闭 `start.bat` 打开的控制台窗口）。
8. 开机自启（可选）：按 `Win+R` 输入 `shell:startup` 打开启动文件夹，把 `start_lancast.vbs` 的快捷方式放进去即可。

> - 改端口：编辑 `start_lancast.vbs` 里的 `--port 5678`（同时放行新端口）。
> - 移动程序目录后，`lancast.db` 也一起带走即可保留原有设置与密码。
> - Windows 端**暂不支持共享本机声音**（后台「是否共享本机声音」显示不可用），不影响画面共享。

### 3. Linux 安装（银河麒麟 V10 SP1 / Ubuntu / Debian 等）

#### 3.0 一键安装脚本（推荐，systemd + root）

脚本会自动识别架构（x86_64 → amd64，aarch64 → arm64），从 GitHub Release 下载对应安装包（默认走 GitHub 加速代理 `https://v4.gh-proxy.org/`，失败自动回退 GitHub 直连与 Gitee 版本列表），校验 SHA256，解压安装到 `/opt/lancast`，写入并启动 systemd 服务 `lancast`，同时生成管理命令 `lancast`：

```bash
curl -fsSL "https://v4.gh-proxy.org/https://raw.githubusercontent.com/kaysarsoft/LanCast/master/install.sh" -o install.sh && sudo bash install.sh
```

国内访问 GitHub 慢也可以用 Gitee 源码：

```bash
curl -fsSL "https://gitee.com/kaysarsoft/LanCast/raw/master/install.sh" -o install.sh && sudo bash install.sh
```

执行后按提示选择下载源即可完成安装；安装完成会显示观看地址、后台地址、默认账号密码与数据文件位置。常用管理命令：

```bash
sudo lancast                  # 打开交互菜单（安装/更新/卸载/启动/停止/重启/状态/重置后台密码）
sudo bash install.sh install  # 直接安装（默认 /opt/lancast；可加路径如 sudo bash install.sh install /data）
sudo bash install.sh update   # 更新（保留 lancast.db）
sudo bash install.sh uninstall # 卸载（会删除 lancast.db）
sudo bash install.sh status   # 查看运行状态
```

> - 脚本默认以 `sudo` 时的用户（`SUDO_USER`）或检测到的桌面会话用户运行服务，以便抓取 X11 屏幕；如未识别正确，可指定 `LANCAST_USER=<桌面用户名> sudo -E bash install.sh install`；显示/端口可用 `LANCAST_DISPLAY=:0`、`LANCAST_PORT=5678` 覆盖。
> - 需要系统使用 systemd，并已登录 X11 图形桌面；防火墙仍需放行 TCP 5678（见下方手动安装第 4 步）。

#### 3.1 手动安装（不使用脚本）

**系统要求**：x86_64 或 aarch64（ARM64），glibc ≥ 2.28，当前登录的是 **X11 图形桌面**（银河麒麟 V10 SP1 默认即为 X11；纯 Wayland 会话可能无法抓取完整屏幕，请在登录界面切换为 X11/Xorg 会话），并能访问本机 X 显示（`DISPLAY=:0`）。仅通过 SSH 登录、没有图形会话时无法抓屏。

**运行依赖**（桌面系统一般已自带 X11；声音可选）：

```bash
# Debian / Ubuntu / 银河麒麟（apt 系）
sudo apt update
sudo apt install -y libx11-6 libxfixes3          # X11 抓屏与指针（libXfixes 可选，缺失时只是不显示指针）
sudo apt install -y pulseaudio-utils ffmpeg      # 可选：共享系统声音（ffmpeg 需带 libmp3lame）
```

1. 上传并解压安装包：
   ```bash
   tar -xzf lancast-linux-amd64.tar.gz      # x86_64 用 amd64；ARM 用 lancast-linux-arm64.tar.gz
   cd lancast-linux-amd64
   ```
2. 校验并确认可执行文件：
   ```bash
   sha256sum -c lancast-server.sha256
   file lancast-server                       # 应显示 ELF 64-bit LSB executable, ARM aarch64 或 x86-64
   ```
3. 启动服务：
   ```bash
   bash start.sh                             # 前台运行并打印观看地址/后台地址（Ctrl+C 或另开终端执行 stop.sh 停止）
   # 或后台常驻（关闭终端不退出）：
   nohup ./lancast-server --port 5678 > lancast.log 2>&1 &
   ```
   首次启动会在当前目录自动生成 `lancast.db`；`bash start.sh` 会优先使用同目录已编译好的 `lancast-server`。
4. 放行防火墙 5678 端口（按系统实际使用的防火墙选一种）：
   ```bash
   sudo ufw allow 5678/tcp                                                   # Ubuntu / Debian（ufw）
   sudo firewall-cmd --permanent --add-port=5678/tcp && sudo firewall-cmd --reload   # firewalld / 麒麟部分版本
   ```
   银河麒麟若开启了「安全中心 → 防火墙」，也在图形界面里放行 TCP 5678。
5. 在同一局域网的 Windows / 手机 / 平板浏览器打开：
   - 观看页：`http://<本机IP>:5678/`
   - 后台管理：`http://<本机IP>:5678/admin`
6. 停止服务：
   ```bash
   bash stop.sh                              # 读取 lancast.pid 校验进程后停止
   ```
7. 开机自启（可选，systemd）：把目录放到 `/opt/lancast`，新建 `/etc/systemd/system/lancast.service`（把 `User` 和 `XAUTHORITY` 换成实际登录桌面的用户）：
   ```ini
   [Unit]
   Description=LanCast screen sharing server
   After=network.target graphical.target

   [Service]
   User=youruser
   WorkingDirectory=/opt/lancast
   Environment=DISPLAY=:0
   Environment=XAUTHORITY=/home/youruser/.Xauthority
   ExecStart=/opt/lancast/lancast-server --port 5678
   Restart=on-failure

   [Install]
   WantedBy=multi-user.target
   ```
   ```bash
   sudo systemctl daemon-reload && sudo systemctl enable --now lancast
   ```
   > systemd 服务必须运行在有桌面会话的用户下并带上 `DISPLAY`/`XAUTHORITY`；如果启动后抓屏报错，先确认桌面用户已登录且 X11 会话正常。

### 4. 首次登录与配置

1. 浏览器打开 `http://<本机IP>:5678/admin`，默认账号 **`admin`**，默认密码 **`kaysar123`**；
2. 登录后第一时间在「修改后台密码」里改成自己的密码；
3. 常用设置（保存即生效，无需重启）：
   - **访问码**：开启后观看地址需带 `?k=访问码`，防止同局域网未授权的人观看；
   - **清晰度 / 帧率 / JPEG 画质**：按网络情况调整，卡顿就调小；
   - **是否共享本机声音**：Linux 需 PulseAudio + ffmpeg，Windows 暂不支持；
   - **投屏来源**：整屏共享，或指定某个程序窗口；
   - **开始 / 暂停 / 停止共享**：状态会保存，重启后保持。

### 5. 验证安装是否成功

```bash
curl -s http://127.0.0.1:5678/api/v1/info
```

返回 JSON 中包含 `"name":"LanCast"`、`"version":"1.0.0"` 即服务正常；再从同局域网另一台设备的浏览器打开 `http://<本机IP>:5678/`，能看到实时画面即安装成功。

### 6. 升级与卸载

- **升级**：先停止服务 → 用新版本安装包中的可执行文件替换旧文件（保留 `lancast.db`）→ 重新启动。不要删除 `lancast.db`，否则设置与后台密码会恢复默认。
- **卸载**：停止服务后直接删除整个程序目录即可，LanCast 不写注册表、不装系统服务（自行添加的开机自启快捷方式 / systemd 服务需一并删除）。

### 7. 安装常见问题

- **打不开页面**：确认服务已启动（启动日志有 `LanCast v1.0.0 已启动` 与访问地址）；确认两台设备在同一局域网；确认防火墙已放行端口；用本机 `http://127.0.0.1:5678/` 先排除网络问题。
- **提示端口被占用**：换成其它端口启动，例如 `lancast-server.exe --port 5679` / `bash start.sh --port 5679`，并同步放行新端口。
- **Linux 启动报缺少 X11 / 无法抓屏**：确认在图形桌面会话里运行、`echo $DISPLAY` 有值（通常 `:0`）；SSH 远程执行需在桌面用户的图形会话环境中运行，或加 `--display :0`。
- **Linux 上没声音 / 声音不可用**：安装 `ffmpeg`（需带 `libmp3lame`）与 `pulseaudio-utils`，用 `pactl list short sources` 确认存在 `*.monitor`；声音不可用不影响画面共享。
- **后台密码忘了**：停止服务，删除程序目录下的 `lancast.db`（以及 `lancast.db-wal`、`lancast.db-shm`）后重新启动，会恢复默认账号 `admin` / `kaysar123` 与默认设置。
- **杀毒/安全软件拦截**：Windows 首次运行 exe/vbs 可能在 SmartScreen 或安全软件中询问，确认来源后选择允许/信任。

## 快速开始（源码目录运行）

```bash
cd LanCast
bash start.sh --port 5678       # 已有二进制直接跑；没有会先自动编译
```

启动后终端会打印地址，例如：

- 观看地址（Windows / 手机 / 平板）：`http://<本机IP>:5678/`
- 后台管理：`http://<本机IP>:5678/admin`，账号 **admin**，默认密码见 `internal/conf/const.go` 的 `DefaultAdminPassword`（首次登录后请立即修改）
- 开放 API 发现：`http://<本机IP>:5678/api/v1/info`

观看页操作：按 `F` 全屏、`空格` 暂停、`M` 切换 1:1、`A` 开关声音（工具栏「声音」按钮会显示当前是否共享声音/已静音/已关闭）。停止共享：Linux 执行 `bash stop.sh`，Windows 双击 `stop_lancast.vbs`。

## 多端构建（Windows / Linux）

抓屏层按操作系统用构建标签拆分（`internal/capture/`），数据库统一为纯 Go SQLite 驱动，便于各平台独立编译与打包：

- `capture_x11.go`（`linux && cgo`）：X11/XWayland 抓屏、XFixes 指针、`_NET_CLIENT_LIST` 窗口枚举；需要 gcc 与 `libx11-dev`（`CGO_ENABLED=1`）
- `capture_linux.go`（`linux && !cgo`）：Linux 未启用 cgo 时的降级占位实现（可编译、能启动服务，抓屏返回不可用）
- `capture_windows.go`（`windows`）：纯 Go syscall 调用 GDI32/User32，**不需要 cgo / C 编译器**；整屏 `BitBlt`、指定窗口 `PrintWindow`、窗口枚举 `EnumWindows`，鼠标指针用 `DrawIconEx` 直接画进画面（读取 DIB 前调用 `GdiFlush` 避免读到上一帧/重复帧）
- `capture_stub.go`（`!windows && !linux`）：其它平台可编译通过，启动时提示抓屏不可用
- `cursor.go`（无构建标签）：`Cursor` / `WindowInfo` / `ParseWindowID` 公共定义，所有平台与 CGO 组合都能引用，Linux 无 CGO 也不会出现 `undefined: Cursor`
- SQLite 改为纯 Go 驱动 `github.com/glebarez/sqlite`（底层 `modernc.org/sqlite`），不再依赖 `mattn/go-sqlite3` 的 cgo

### 本地编译 Windows

```bat
build.bat                      :: 输出 lancast-server.exe（默认 windows/amd64）
build.bat windows arm64        :: 交叉编译 Windows ARM64
```

```bash
# 或直接使用 go
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o lancast-server.exe .
```

Windows 运行：`lancast-server.exe --port 5678`（首次启动自动创建 `lancast.db`，默认账号 `admin` / 默认密码同 Linux 版）；也可双击 `start.bat` 一键启动并打开观看页。

Windows 启停脚本（与 `lancast-server.exe` 放在同一目录，风格仿照 alist 的极简 vbs）：
- `start_lancast.vbs`：双击后在后台隐藏启动 `lancast-server.exe --port 5678`，数据保存在脚本同目录。
- `stop_lancast.vbs`：双击后结束 `lancast-server.exe` 进程。
- 需要改端口时编辑 `start_lancast.vbs` 中的 `--port 5678`。

### 本地 / CI 交叉编译 Linux（X11+CGO，兼容银河麒麟 V10 SP1）

银河麒麟 V10 SP1 为 glibc 2.28，因此 Linux 产物使用 zig cc 以 `glibc 2.28` 为目标交叉编译（自动下载 Debian buster 的 X11 头文件与 libX11，并校验 ELF 的 GLIBC 符号版本不超过 2.28）：

```bash
ZIG=/path/to/zig bash scripts/build-linux-x11.sh amd64   # 输出 dist/lancast-server-linux-amd64
ZIG=/path/to/zig bash scripts/build-linux-x11.sh arm64   # 输出 dist/lancast-server-linux-arm64
```

麒麟本机已装 gcc 与 `libx11-dev` 时，仍可直接 `bash build.sh` 本地编译（`CGO_ENABLED=1`）。

GitHub Actions（`.github/workflows/go.yml`）在 push / PR / 手动触发时自动构建 **Windows amd64、Windows arm64、Linux amd64、Linux arm64** 四个安装包并上传为 Artifacts（zip / tar.gz）。工作流只有 `contents: read` 权限，**不创建 Release、不把安装包挂到 Release**；需在银河麒麟 ARM 真机实测通过后才由维护者手动发布。安装包产物名：`lancast-linux-amd64.tar.gz`、`lancast-linux-arm64.tar.gz`、`lancast-windows-amd64.zip`、`lancast-windows-arm64.zip`（包内可执行文件 `lancast-server` / `lancast-server.exe`）。

| 平台 | 抓屏 | 鼠标指针 | 指定窗口 | 声音共享 |
| --- | --- | --- | --- | --- |
| Linux（X11/XWayland，CGO） | cgo + X11 `XGetImage` | XFixes 像素叠加 | `_NET_CLIENT_LIST` + `XGetImage` | PulseAudio monitor + ffmpeg |
| Linux（无 CGO 降级） | 占位（不可抓屏） | 无 | 无 | 同左 |
| Windows | GDI `BitBlt` | `DrawIconEx` 画入画面 | `PrintWindow` + `EnumWindows` | 暂未适配（缺少 ffmpeg 只代表声音不可用，后台显示「不可用」，画面共享不受影响） |

> Windows 构建产物在 Git Bash 下没有 `start.sh`/`stop.sh`，可直接运行 exe，或使用 `start.bat`、`start_lancast.vbs` / `stop_lancast.vbs`；Linux 使用 `bash start.sh` / `bash stop.sh`。

### 发布 Release（Gitee + GitHub，四个附件）

先在银河麒麟 ARM 真机实测通过，并把本次代码推送到 Gitee（由 Gitee 同步到 GitHub，确认两个仓库 `master` 已一致）后，在仓库根目录执行：

```bash
# 1. 把四个安装包放到 dist/release/（从 GitHub Actions Artifacts 下载并解压出来）
# 2. 设置令牌（GitHub 令牌需 Contents 读写权限；Gitee 私人令牌需 projects 权限）
export GITHUB_TOKEN=...
export GITEE_TOKEN=...

# 3. 先 dry-run 预览版本、标签、附件 SHA256 与发布说明
bash scripts/release.sh --dry-run

# 4. 正式发布（交互确认需输入 yes；加 -y 跳过确认）
bash scripts/release.sh
```

- 脚本默认读取 `internal/conf/const.go` 的 `Version`（当前 `1.0.0`），标签为 `v1.0.0`，Release 标题为 `LanCast v1.0.0`；自动生成发布说明（含四个平台附件表、SHA256 与安装提示），也可用 `--notes-file notes.md` 指定。
- 附件固定为 `lancast-linux-amd64.tar.gz`、`lancast-linux-arm64.tar.gz`、`lancast-windows-amd64.zip`、`lancast-windows-arm64.zip`，默认依次在 `dist/release`、`dist`、仓库根目录查找，也可用 `--assets-dir DIR` 指定。
- 默认同时发布到 GitHub 与 Gitee；只设置其中一个令牌时自动只发布该平台，也可用 `--only github` 或 `--only gitee` 明确指定。
- 其他参数：`--tag vX.Y.Z` 指定标签、`--branch master` 指定目标分支、`--prerelease` 标记预发布、`--dry-run` 只校验并打印计划（不发网络请求）、`-y` 跳过确认。
- 已存在同名 Release 时可安全重跑：会更新标题与说明，删除并重新上传同名附件，不会留下重复附件。
- 发布后客户端启动会自动检查 Gitee / GitHub 的 Release；以后发布新版本只需把 `Version` 改成新版本号并推送，再用本脚本发布对应标签，旧版客户端会提示发现新版本。

## 数据库（SQLite + GORM）

数据库文件默认在程序同目录的 `lancast.db`（`--db` 可改），WAL 模式，GORM 自动建表/迁移（兼容旧版库表结构）。

| 表          | 字段                                                         | 存放内容                                                                         |
| ---------- | ---------------------------------------------------------- | ---------------------------------------------------------------------------- |
| `settings` | `key`, `value`                                             | 运行设置：`listen` / `display` / `fps` / `width` / `quality` / `cursor` / `audio` / `token` / `source_mode` / `window_id` / `sharing_state` |
| `admins`   | `id=1`, `username`, `pass_salt`, `pass_hash`, `updated_at` | 后台账号与加盐密码哈希（不存明文）                                                            |
| `sessions` | `id`, `username`, `created_at`, `expires_at`               | 后台登录会话（32 字节随机 ID，12 小时有效，重启后仍有效）                                            |
| `logs`     | `id`, `ts`, `action`, `detail`                             | 后台操作日志（登录/失败、改设置、改密码、退出；保留最近 300 条）                                          |

- **首次启动**：自动建库建表；若目录里存在旧版 `config.json`，会把设置与后台账号哈希导入数据库，随后旧文件改名为 `config.json.bak`（之后数据库是唯一数据源）。
- **命令行参数**（`--port`、`--no-auth` 等）只对本次运行生效，不回写数据库；后台页面「保存并应用」才写入 `settings` 表。
- **忘记后台密码**：停服务后删除 `lancast.db`（连同 `-wal` / `-shm`）再启动，恢复默认设置和默认密码；或用 SQLite 工具改 `admins` 表。

## 版本与自动更新检查

- **当前版本**：`1.0.0`，定义在 `internal/conf/const.go` 的 `Version`；显示在后台页顶部（`LanCast 后台 v1.0.0`）与「软件版本」卡片，也在 `GET /api/v1/info` 的 `version` 字段返回，命令行 `lancast-server --version` 同样输出。
- **仓库地址**：Gitee `https://gitee.com/kaysarsoft/LanCast`、GitHub `https://github.com/kaysarsoft/LanCast`（常量在 `internal/update/update.go`）。
- **自动识别是否最新版**：软件启动后立即在后台检查一次（不阻塞启动与共享），之后每 **6 小时**自动检查；也可在后台「软件版本」卡片点「立即检查更新」。
  - 并行查询两个仓库的 `releases/latest`（取 `tag_name`）；仓库没有 Release 时退回 `tags` 列表，取其中最高的合法版本号；两边都查到版本时取较高者。
  - 与当前版本按 `主.次.修订` 数值比较：`latest > current` → 后台状态显示「发现新版本 vX.Y.Z」并给出发布页链接；否则显示「已是最新」；两个仓库都没有发布 Release/Tag 时也视为已是最新（提示“仓库暂未发布 Release/Tag”）。
  - 单次检查总超时 6 秒；网络失败（断网/超时/限流）只在后台「软件版本」卡片提示“检查失败：原因”，**不影响屏幕共享**，下次自动检查或手动重试即可。
  - 控制台启动日志也会打印检查结果（`发现新版本 v…` / `当前已是最新版本 v…` / `版本检查失败`）。
- **发布新版本让客户端识别**：发布前把 `internal/conf/const.go` 的 `Version` 改成新版本号并推送代码；然后把四个平台安装包放到 `dist/release/`，执行 `bash scripts/release.sh` 在 Gitee / GitHub 创建同名 Release（标签如 `v1.0.1`、`v1.1.0`，`v` 可省略）并上传附件，客户端即可识别为最新版本。

## 后台管理（/admin）

浏览器打开 `http://<本机IP>:5678/admin`，用账号 `admin` 和当前密码登录后可以：

| 功能         | 说明                                                        |
| ---------- | --------------------------------------------------------- |
| 共享控制       | **开始共享 / 暂停共享 / 停止共享**：暂停时停止抓屏，观看端显示“共享已暂停”；停止时彻底停止抓屏、断开并拒绝视频流，观看端显示“共享已停止”；点击「开始共享」才恢复。状态会写入数据库，重启服务后仍保持暂停/停止，不会自动开始共享（首次启动默认运行中） |
| 访问码开关      | 启用后观看地址必须带访问码；关闭后局域网内知道地址即可观看                             |
| 访问码内容      | 自定义（1~32 位、不含空白），留空保存自动生成 6 位随机码；「随机」按钮可现场生成              |
| 清晰度 / 输出宽度 | 原始分辨率(2160×1440) / 1920 / 1600 / 1440 / 1280 / 1024 / 800 |
| JPEG 画质    | 30–95 滑杆，越高越清晰、越费带宽                                       |
| 帧率上限       | 1–60 fps                                                  |
| 叠加鼠标指针     | 开 / 关                                                     |
| 是否共享本机声音   | 开 / 关（默认开启）：开启后本机系统声音随画面一起共享给观看端，观看页显示「声音」按钮并可静音；需要系统运行 PulseAudio 并安装带 `libmp3lame` 的 `ffmpeg` |
| 投屏来源       | **整屏共享（全屏）** 或 **指定程序窗口**；列出当前可抓取的窗口（标题/类名/尺寸），点「刷新列表」重新扫描；指定窗口被遮挡也能看，最小化/关闭时临时回退整屏 |
| 运行状态       | 实时输出分辨率、实测帧率、观看人数、编码耗时、声音共享状态（已关闭 / 已开启 / 共享中 / 不可用）、当前观看地址（每 2 秒刷新） |
| 修改后台密码     | 输入当前密码 + 新密码（6~64 位），保存为新的加盐哈希，其它设备会话自动失效                 |
| 软件版本       | 显示当前版本、仓库最新版本、上次检查时间与来源；状态徽标（已是最新 / 发现新版本 / 检查失败）；「立即检查更新」按钮；Gitee / GitHub 仓库链接 |
| 最近操作       | 显示 `logs` 表里的最近记录（每 10 秒刷新）                               |

所有设置**保存即生效**（写入 SQLite，无需重启）；修改访问码后，已打开的观看页需用新地址刷新。

**账号安全**：密码只保存 `PBKDF2-HMAC-SHA256`（10 万次迭代 + 16 字节随机盐）哈希；会话是 32 字节随机 ID，Cookie 为 `HttpOnly + SameSite=Lax`（12 小时），也支持 `Authorization: Bearer`；登录失败延迟 0.35 秒。

## HTTP 接口（多端统一）

| 方法与路径                                             | 鉴权         | 作用                                                          |
| ------------------------------------------------- | ---------- | ----------------------------------------------------------- |
| `GET /api/v1/info`                                | 无          | 多端发现：名称 `LanCast`、版本、最新版本（`latest_version` / `update_available`）、模式、是否需访问码、共享状态、声音共享状态（`audio`/`audio_active`/`audio_available`/`audio_error`）、画面尺寸、端点列表 |
| `GET /`                                           | 观看访问码（若启用） | 观看页（PC/手机/平板自适应）                                            |
| `GET /stream`（v1：`/api/v1/stream`）                | 观看访问码（若启用） | MJPEG 实时流 `multipart/x-mixed-replace`                       |
| `GET /audio`（v1：`/api/v1/audio`）                  | 观看访问码（若启用） | 本机系统声音 MP3 实时流 `audio/mpeg`；未开启声音共享返回 404，暂停/停止共享返回 503 |
| `GET /api/stats`（v1：`/api/v1/stats`）              | 观看访问码（若启用） | 状态：帧率、耗时、观看人数、输出尺寸、共享状态、声音共享状态                              |
| `GET /admin`                                      | 无（页面内登录）   | 后台管理页                                                       |
| `POST /api/admin/login`（v1：`/api/v1/admin/login`） | 无          | `{username,password}` → 下发 Cookie 并返回 `{ok,username,token}` |
| `POST /api/admin/logout`（v1 同）                    | 会话（可选）     | 退出登录、删除会话、清 Cookie                                          |
| `GET /api/admin/session`（v1 同）                    | 无          | `{logged_in, username}`                                     |
| `GET /api/admin/stats`（v1 同）                      | 后台会话       | 后台运行状态（不受观看访问码限制）                                           |
| `GET /api/admin/config`（v1 同）                     | 后台会话       | 查看配置（含输出尺寸、访问码状态、数据库路径）                                     |
| `PUT/POST /api/admin/config`（v1 同）                | 后台会话       | 修改配置（只传要改的字段），立即生效并写入 `settings` 表                          |
| `GET /api/admin/logs`（v1 同）                       | 后台会话       | 最近 12 条操作日志（`logs` 表）                                       |
| `POST /api/admin/password`（v1 同）                  | 后台会话       | `{old_password,new_password}` 修改密码并踢其它会话                    |
| `GET /api/admin/sources`（v1 同）                    | 后台会话       | 当前投屏来源（`source_mode`/`window_id`）与可抓取的窗口列表（`windows`）        |
| `GET /api/admin/sharing`（v1 同）                    | 后台会话       | 当前共享状态（`sharing_state`: `running` / `paused` / `stopped`）       |
| `POST /api/admin/sharing/start`（v1 同）             | 后台会话       | 开始/恢复共享                                                   |
| `POST /api/admin/sharing/pause`（v1 同）             | 后台会话       | 暂停共享（观看端显示“共享已暂停”）                                       |
| `POST /api/admin/sharing/stop`（v1 同）              | 后台会话       | 停止共享（观看端显示“共享已停止”，视频流断开）                               |
| `GET /api/admin/update`（v1 同）                     | 后台会话       | 当前版本与最近一次版本检查结果（`current`/`latest`/`has_update`/`checked`/`checked_at`/`error`/`release_url`/`source`/`gitee_url`/`github_url`/`interval_seconds`），不联网 |
| `POST /api/admin/update/check`（v1 同）              | 后台会话       | 立即联网检查是否为最新版并返回最新结果（最长约 6 秒）                              |
| `GET/PUT/POST /api/config`                        | 后台会话       | 兼容旧地址，行为同 `/api/admin/config`                               |

鉴权方式：

- **观看访问码**：`?k=<访问码>`、请求头 `X-Share-Token: <访问码>` 或 `Authorization: Bearer <访问码>`（当访问码为空时全部放行）。
- **后台会话**：浏览器 Cookie `ss_admin`，或请求头 `Authorization: Bearer <登录返回的 token / 会话 ID>`。

共享状态（`sharing_state`）会同时出现在 `/api/stats`、`/api/admin/stats` 与 `/api/v1/info`：

- `running`：运行中，正常抓屏推流。
- `paused`：已暂停，停止抓屏但保持观看端连接；观看页显示“共享已暂停”，恢复后自动继续。
- `stopped`：已停止，彻底停止抓屏；拒绝新的 `/stream` 连接（HTTP 503）并断开已有流；观看页显示“共享已停止”，点击后台「开始共享」后自动恢复。

共享状态持久化在 `settings` 表的 `sharing_state` 键：点击停止/暂停共享后，即使重启服务进程仍保持停止/暂停，不会重新采集屏幕或推流，直到在后台点击「开始共享」；全新数据库首次启动默认为 `running`。

声音共享（`audio` 配置，默认 `true`，持久化在 `settings` 表的 `audio` 键）：

- 采集方式：`pactl list short sources` 枚举 PulseAudio 的所有输出设备监听源（`*.monitor`，最多 4 个），用 `ffmpeg -f pulse -i <monitor> ... -c:a libmp3lame -b:a 96k -flush_packets 1 -f mp3 pipe:1` 实时编码为 MP3，一个采集进程广播给所有 `/audio` 连接。
- 按需启动：只有在「配置开启声音 + 共享运行中 + 至少一个观看端在听」时才启动 ffmpeg；关闭声音共享、暂停/停止共享或无人收听时自动结束进程，异常退出后 2 秒自动重试。
- 观看页：工具栏「声音」按钮显示当前状态（`声音开` / `已静音` / `点击开声音`（浏览器拦截自动播放时）/ `声音已关闭` / `声音不可用`），点击或按 `A` 开关；本地暂停、服务端暂停/停止时自动停止声音，恢复运行后自动重连。
- 依赖：系统运行 PulseAudio（提供 `pactl`）且 `ffmpeg` 带 `libmp3lame` 编码器；缺少时后台运行状态显示“不可用”，观看端按钮显示“声音不可用”，不影响画面共享。
- 后台接口：`GET /api/admin/stats` 返回 `audio`（配置开关）、`audio_active`（采集进程是否运行）、`audio_available`（环境是否可用）、`audio_error`（不可用原因）；`PUT /api/admin/config` 传 `{"audio":true/false}` 即可开关。

```bash
# 登录并把返回的 token 存到变量（原生客户端用 Bearer；浏览器自动用 Cookie）
TOKEN=$(curl -s -X POST http://127.0.0.1:5678/api/v1/admin/login \
  -H 'Content-Type: application/json' -d '{"username":"admin","password":"当前密码"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')

# 开启访问码（自定义），并把清晰度改成 1280 / 画质 70 / 15fps
curl -s -X PUT http://127.0.0.1:5678/api/v1/admin/config \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"access_code_enabled":true,"access_code":"abc123","width":1280,"quality":70,"fps":15}'

# 投屏指定程序窗口（窗口 id 从 /api/admin/sources 获取）；切回整屏用 {"source_mode":"screen"}
curl -s -X PUT http://127.0.0.1:5678/api/v1/admin/config \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"source_mode":"window","window_id":"0x4e00004"}'

# 暂停 / 停止 / 开始共享（后台会话）
curl -s -X POST http://127.0.0.1:5678/api/v1/admin/sharing/pause -H "Authorization: Bearer $TOKEN"
curl -s -X POST http://127.0.0.1:5678/api/v1/admin/sharing/stop  -H "Authorization: Bearer $TOKEN"
curl -s -X POST http://127.0.0.1:5678/api/v1/admin/sharing/start -H "Authorization: Bearer $TOKEN"

# 关闭 / 开启本机声音共享
curl -s -X PUT http://127.0.0.1:5678/api/v1/admin/config \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{"audio":false}'

# 观看端原生客户端：带 Bearer 访问码读状态 / 拉流 / 听声音
curl -s http://127.0.0.1:5678/api/v1/stats -H 'Authorization: Bearer abc123'
curl -s http://127.0.0.1:5678/api/v1/stream -H 'Authorization: Bearer abc123' -o stream.mjpeg
curl -s http://127.0.0.1:5678/api/v1/audio -H 'Authorization: Bearer abc123' -o audio.mp3

# 发现服务能力（无需鉴权）
curl -s http://127.0.0.1:5678/api/v1/info
```

`access_code` 传空但 `access_code_enabled:true` 时会自动生成 6 位随机访问码；越界参数会被收敛（如 fps 999 → 60）；`source_mode` 只支持 `screen` / `window`，选 `window` 必须带 `window_id`；修改 `listen`/`display` 返回 400 提示需重启。

## 命令行参数（cobra）

| 参数                      | 默认              | 说明                                  |
| ----------------------- | --------------- | ----------------------------------- |
| `--db lancast.db`  | lancast.db | SQLite 数据库文件路径，不存在时自动创建             |
| `--config config.json`  | config.json     | 旧版 JSON 配置路径，仅首次建库时导入（导入后改名 `.bak`） |
| `--port 5678`           | 数据库值            | 等价于 `--listen 0.0.0.0:端口`，只对本次运行生效  |
| `--listen 0.0.0.0:5678` | 数据库值            | 监听地址，只对本次运行生效                       |
| `--display :0`          | 数据库值/`:0`       | 要抓取的 X 显示，只对本次运行生效                  |
| `--fps 12`              | 12              | 目标帧率上限（1–60）                        |
| `--width 1440`          | 1440            | 输出画面宽度，`0` = 原始分辨率 2160×1440        |
| `--quality 75`          | 75              | JPEG 质量（1–95）                       |
| `--cursor=false`        | true            | 关掉鼠标指针叠加                            |
| `--no-auth`             | –               | 本次启动强制关闭访问码（不改写数据库）                 |
| `--token <码>`           | –               | 本次启动设置访问码（不改写数据库）                   |
| `--version`             | –               | 显示版本号                               |

## 想改后端代码时改哪里

| 想做的事                            | 改哪里                                                               |
| ------------------------------- | ----------------------------------------------------------------- |
| 改默认端口 / 帧率 / 画质 / 默认访问码         | `internal/conf/config.go` 的 `DefaultConfig()`                     |
| 改版本号 / 默认后台账号密码 / 会话时长 / 哈希迭代次数 | `internal/conf/const.go`                                          |
| 改自动更新检查逻辑 / 仓库地址                 | `internal/update/update.go`（`GiteeRepo`、`GitHubRepo`、`CheckInterval`） |
| 改数据库表结构、日志保留条数                  | `internal/model/models.go`、`internal/op/log.go`                   |
| 改登录逻辑、新增后台接口                    | `internal/server/handles/`；路由在 `internal/server/router.go`        |
| 改鉴权（访问码 / 后台会话）                 | `internal/server/middlewares/access.go`、`admin.go`                |
| 改启动流程 / 横幅                      | `internal/bootstrap/bootstrap.go`、`cmd/server.go`                 |
| 改抓屏方式、多显示器、区域裁剪                 | `internal/capture/capture_x11.go`（Linux，C 部分在顶部）、`capture_windows.go`（Windows） |
| 改缩放算法、指针样式、JPEG 参数              | `internal/capture/render.go`                                      |
| 改抓屏循环、帧率节拍、空闲策略                 | `internal/bootstrap/capture.go`                                   |
| 改广播 / 多客户端逻辑                    | `internal/capture/hub.go`                                         |
| 改系统声音采集（监听源 / 编码参数 / 启停）        | `internal/audio/manager.go`；音频流接口在 `internal/server/handles/audio.go` |
| 改后台界面 / 观看页                     | `internal/server/web/static/admin.html`、`index.html`（改完重新编译才内嵌生效） |

改完执行 `bash build.sh` 重新编译即可（如 Go 装在 `~/.local/go`，脚本会自动找到）。

## 编译环境与依赖

- Go 1.25+；Linux 编译 X11 抓屏需 gcc（或交叉编译用 zig）与 libX11 运行库；Windows 纯 Go 编译，无需 C 编译器。
- 声音共享（可选）：PulseAudio（`pactl`）+ `ffmpeg`（需带 `libmp3lame` 编码器）；未安装/未运行时仅声音不可用，画面共享不受影响；Windows 端声音暂未适配。
- Web 框架：**Gin**（路由 / 中间件 / JSON）；ORM：**GORM + github.com/glebarez/sqlite**（底层 modernc.org/sqlite，纯 Go 无 cgo）；CLI：**Cobra**；前端通过 `go:embed` 内嵌。
- XFixes 用 `dlopen("libXfixes.so.3")` 动态加载，不需要 `-dev` 头文件和软链接；没装 XFixes 也能跑，只是没有鼠标指针。
- 编译命令：Linux 见 `build.sh`（`CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o lancast-server .`）；Windows 见 `build.bat`（`CGO_ENABLED=0`）。

## 常见问题

- **Windows 打不开/没反应**：先看本机 IP 是否变了（`hostname -I`，例如 `192.168.x.x`），以启动横幅打印的地址为准；确认两台设备在同一局域网；若后台开启了访问码，地址必须带 `?k=访问码`。
- **打不开后台 / 忘记密码**：后台地址是 `http://<IP>:5678/admin`；忘记密码按上面「数据库」一节删除 `lancast.db` 后重启恢复默认。
- **画面卡/帧率低**：机器负载高时会掉帧；在后台把清晰度调小（如 1280）或画质调低立竿见影。
- **无观看者时**：服务不抓屏不编码，几乎不占 CPU；有人打开观看页立即恢复，首帧约 0.2–0.6 秒。
- **没有声音 / 声音按钮显示“声音已关闭”**：后台「画面与清晰度」里确认「是否共享本机声音」已勾选并保存；观看页若显示“点击开声音”是浏览器禁止自动播放，点一下按钮即可；显示“声音不可用”请检查本机 PulseAudio（`pactl list short sources` 应有 `*.monitor`）与 `ffmpeg -encoders | grep libmp3lame`。
- **软件版本显示“检查失败”/一直没检查到**：检查更新需要本机能访问 Gitee 或 GitHub（任一可达即可）；断网、超时或接口限流都会显示失败原因，不影响共享；稍后点「立即检查更新」重试。仓库还没有发布任何 Release/Tag 时会显示“当前已是最新版本（仓库暂未发布 Release/Tag）”。
- **端口占用**：`bash start.sh --port 5679`（本次运行生效），或停服务后改数据库里的 listen。
- **停止服务**：`bash stop.sh`（校验 `/proc/<pid>/cmdline` 后才杀，避免误杀）。

## 许可协议

本项目采用自定义的 **“源码非商业禁止演绎许可协议 v1.0”**（完整条款见 [LICENSE](LICENSE)）：

- **允许**：阅读、学习、研究源代码；非商业目的下原样运行、复制、分发（须保留版权声明、协议全文与来源链接）。
- **禁止**：任何商业使用（含企业内部生产经营、收费服务、商业产品集成、广告/打赏/会员获利等）；任何二次开发（修改、改编、翻译、重构、拆分、合并、制作衍生作品）及分发衍生版本；移除署名与协议声明。
- **例外**：作者本人及获得作者书面授权的主体；如需商业使用或二次开发，请联系作者取得书面授权。
- **性质说明**：本协议不是 OSI 认可的开源许可证，本项目属于“源码可见（Source-Available）”项目。

Copyright (c) 2026 kaysarsoft（凯撒）· https://gitee.com/kaysarsoft/LanCast · https://github.com/kaysarsoft/LanCast
