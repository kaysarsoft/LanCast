package cmd

// server 命令的参数与执行（保持 `screen-share-server --port 5678` 这种直接可用的形式）。

import (
	"github.com/spf13/cobra"

	"screenshare/internal/bootstrap"
	"screenshare/internal/conf"
)

var (
	flagConfig  string
	flagDB      string
	flagListen  string
	flagPort    int
	flagDisplay string
	flagFPS     int
	flagWidth   int
	flagQuality int
	flagCursor  bool
	flagNoAuth  bool
	flagToken   string
)

func init() {
	f := rootCmd.Flags()
	f.StringVar(&flagConfig, "config", "config.json", "旧版 JSON 配置文件路径（仅首次建库时导入，导入后改名为 .bak）")
	f.StringVar(&flagDB, "db", "screen-share.db", "SQLite 数据库文件路径（不存在时自动创建）")
	f.StringVar(&flagListen, "listen", "", "监听地址，如 0.0.0.0:5678（本次运行生效，默认取数据库）")
	f.IntVar(&flagPort, "port", 0, "监听端口（固定监听 0.0.0.0:端口，本次运行生效）")
	f.StringVar(&flagDisplay, "display", "", "X 显示名，如 :0（本次运行生效，默认取数据库或 $DISPLAY）")
	f.IntVar(&flagFPS, "fps", 0, "目标帧率上限 1-60（本次运行生效）")
	f.IntVar(&flagWidth, "width", -1, "输出画面宽度，0 = 原始分辨率（本次运行生效）")
	f.IntVar(&flagQuality, "quality", 0, "JPEG 质量 1-95（本次运行生效）")
	f.BoolVar(&flagCursor, "cursor", true, "是否叠加鼠标指针（--cursor=false 关闭）")
	f.BoolVar(&flagNoAuth, "no-auth", false, "本次启动关闭访问码")
	f.StringVar(&flagToken, "token", "", "本次启动设置访问码")
}

func runServer(cmd *cobra.Command, args []string) error {
	f := cmd.Flags()
	opts := conf.CLIOptions{
		LegacyConfigPath: flagConfig,
		DBPath:           flagDB,
	}
	if f.Changed("listen") {
		v := flagListen
		opts.Overrides.Listen = &v
	}
	if f.Changed("port") {
		v := flagPort
		opts.Overrides.Port = &v
	}
	if f.Changed("display") {
		v := flagDisplay
		opts.Overrides.Display = &v
	}
	if f.Changed("fps") {
		v := flagFPS
		opts.Overrides.FPS = &v
	}
	if f.Changed("width") {
		v := flagWidth
		opts.Overrides.Width = &v
	}
	if f.Changed("quality") {
		v := flagQuality
		opts.Overrides.Quality = &v
	}
	if f.Changed("cursor") {
		v := flagCursor
		opts.Overrides.Cursor = &v
	}
	if f.Changed("token") {
		v := flagToken
		opts.Overrides.Token = &v
	}
	if flagNoAuth {
		v := true
		opts.Overrides.NoAuth = &v
	}
	return bootstrap.Run(opts)
}
