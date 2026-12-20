package bootstrap

// 启动流程：
// 初始化数据库 -> 读取/导入配置 -> 打开 X11 抓屏 -> 启动抓屏协程 -> 启动 HTTP 服务 -> 等待退出信号。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"lancast/internal/audio"
	"lancast/internal/capture"
	"lancast/internal/conf"
	"lancast/internal/db"
	"lancast/internal/op"
	"lancast/internal/server"
	"lancast/internal/server/handles"
	"lancast/internal/update"
	"lancast/pkg/utils"
)

// Run 启动整个服务，直到收到 SIGINT/SIGTERM。
func Run(opts conf.CLIOptions) error {
	// 1) SQLite 数据库（首次建库自动导入旧 config.json）
	if err := db.Init(opts.DBPath); err != nil {
		return err
	}
	defer db.Close()
	if err := op.InitStore(opts.LegacyConfigPath); err != nil {
		return err
	}

	// 2) 运行配置：数据库设置 + 命令行本次运行覆盖（命令行不回写数据库）
	cfg, err := op.RuntimeConfig()
	if err != nil {
		return fmt.Errorf("读取数据库设置失败: %w", err)
	}
	cfg = opts.Overrides.Apply(cfg)
	if op.EnsureAdminDefaults(&cfg) {
		cfg.Normalize()
	}
	conf.SetRuntime(cfg, opts.DBPath)
	// 启动后台检查最新版本（并行查询 Gitee / GitHub，不阻塞启动）
	update.Start(conf.Version)

	// 3) X11 抓屏
	cap, err := capture.OpenCapture(cfg.Display)
	if err != nil {
		return err
	}

	hub := capture.NewHub()
	// 恢复上次持久化的共享状态：停止/暂停后即使重启服务也不会自动继续共享，直到后台点击「开始共享」
	if st, err := op.LoadSharingState(); err != nil {
		log.Printf("警告: 读取共享状态失败（按运行中处理）: %v", err)
	} else if st != capture.StateRunning {
		hub.SetState(st)
	}
	stopCh := make(chan struct{})
	// 本机声音共享：按需启动 ffmpeg 采集系统声音并广播给 /audio 观看连接
	audioMgr := audio.NewManager(hub, stopCh)
	audioMgr.Run()
	go captureLoop(cap, hub, stopCh)

	// 4) HTTP 服务（观看端 / 管理端 / 开放 API v1）
	router := server.NewRouter(hub, audioMgr, cap.W, cap.H, time.Now(), stopCh)
	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           router,
		ConnContext:       handles.ConnContext,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		close(stopCh)
		return fmt.Errorf("无法监听 %s（%v）。可换端口: --port 5679", cfg.Listen, err)
	}

	// 5) pid 文件（供 stop.sh 使用）
	pidPath := "lancast.pid"
	_ = os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0o644)
	defer func() {
		if b, err := os.ReadFile(pidPath); err == nil && strings.TrimSpace(string(b)) == strconv.Itoa(os.Getpid()) {
			_ = os.Remove(pidPath)
		}
	}()

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 服务异常退出: %v", err)
		}
	}()

	printBanner(cfg, opts.DBPath, cap.W, cap.H, hub, audioMgr)

	// 6) 等待退出信号
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("正在停止共享…")
	close(stopCh)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	log.Println("已停止")
	return nil
}

func printBanner(cfg conf.Config, dbPath string, srcW, srcH int, hub *capture.Hub, am *audio.Manager) {
	_, portStr, _ := net.SplitHostPort(cfg.Listen)
	q := "/"
	if cfg.Token != "" {
		q = "/?k=" + cfg.Token
	}
	host := utils.LanIP()
	if h, p, err := net.SplitHostPort(cfg.Listen); err == nil && h != "" && h != "0.0.0.0" && h != "::" {
		if host == "" || host == "127.0.0.1" {
			host = h
		}
		portStr = p
	}
	ow, oh := conf.OutDims(cfg, srcW, srcH)
	line := strings.Repeat("=", 62)
	fmt.Println(line)
	fmt.Printf("  LanCast v%s 已启动（局域网屏幕共享 · 多端模式）\n", conf.Version)
	fmt.Printf("  本机自测 : http://127.0.0.1:%s%s\n", portStr, q)
	if host != "" {
		fmt.Printf("  Windows  : http://%s:%s%s\n", host, portStr, q)
		fmt.Printf("  手机/平板: 同一局域网浏览器打开上面的观看地址\n")
		fmt.Printf("  后台管理 : http://%s:%s/admin （账号 %s）\n", host, portStr, cfg.AdminUser)
		fmt.Printf("  开放 API : http://%s:%s/api/v1/info\n", host, portStr)
	}
	fmt.Printf("  画面     : %dx%d -> %dx%d @ ≤%dfps, JPEG 质量 %d, 指针叠加 %s\n", srcW, srcH, ow, oh, cfg.FPS, cfg.Quality, onOff(cfg.Cursor))
	if cfg.SourceMode == "window" {
		fmt.Printf("  投屏来源 : 指定窗口 %s（最小化/关闭时自动回退整屏）\n", cfg.WindowID)
	} else {
		fmt.Println("  投屏来源 : 整屏（全屏桌面）")
	}
	if cfg.Audio {
		st := am.Status()
		switch {
		case !st.Available:
			fmt.Printf("  声音     : 配置已开启，但当前不可用：%s\n", st.Error)
		case st.Active:
			fmt.Printf("  声音     : 共享本机系统声音（%s）\n", st.Source)
		default:
			fmt.Println("  声音     : 共享本机系统声音（有观看端接入时自动采集，观看端可静音）")
		}
	} else {
		fmt.Println("  声音     : 不共享本机声音（后台「共享本机声音」可开启）")
	}
	switch hub.State() {
	case capture.StatePaused:
		fmt.Println("  共享状态 : 已暂停（后台点击「开始共享」恢复）")
	case capture.StateStopped:
		fmt.Println("  共享状态 : 已停止（后台点击「开始共享」恢复）")
	}
	if cfg.Token == "" {
		fmt.Println("  提示     : 未启用访问码，同一局域网内知道地址即可观看（可在后台开启）")
	}
	fmt.Printf("  数据库   : %s (SQLite)\n", absPath(dbPath))
	fmt.Println("  停止共享 : 在本对话中告知，或执行 bash stop.sh")
	fmt.Println(line)
}

func onOff(b bool) string {
	if b {
		return "开"
	}
	return "关"
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}
