package cmd

// 命令行入口（使用 cobra）。

import (
	"os"

	"github.com/spf13/cobra"

	"lancast/internal/conf"
	"lancast/internal/platform"
)

var rootCmd = &cobra.Command{
	Use:     "lancast-server",
	Short:   "LanCast 局域网屏幕共享服务（Go 版，多端模式）",
	Long:    "LanCast 把本机屏幕通过 HTTP MJPEG 共享给同一局域网内的 Windows / 手机 / 平板等浏览器，\n后台可管理访问码、清晰度、帧率、指针，数据保存在 SQLite。",
	Version: conf.Version,
	// 运行出错时只打印错误本身，不刷一大段 usage
	SilenceUsage: true,
	RunE:         runServer,
}

// Execute 执行根命令。
func Execute() {
	// Windows 控制台关闭快速编辑，避免点击控制台窗口导致日志写入阻塞、后台请求无响应
	platform.DisableConsoleQuickEdit()
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
