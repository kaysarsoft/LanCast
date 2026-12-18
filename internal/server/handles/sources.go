package handles

// 后台「投屏来源」接口：列出当前可选择的程序窗口。

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"screenshare/internal/capture"
	"screenshare/internal/conf"
)

// Sources GET /api/admin/sources（以及 /api/v1/admin/sources）
// 返回当前投屏来源设置与可选的窗口列表（每个请求单独连一次 X 显示，不影响抓屏协程）。
func Sources(c *gin.Context) {
	cfg := conf.Get()
	wins, err := capture.ListWindows(cfg.Display)
	if err != nil {
		jsonErr(c, http.StatusInternalServerError, "读取窗口列表失败: "+err.Error())
		return
	}
	jsonOK(c, http.StatusOK, gin.H{
		"source_mode": cfg.SourceMode,
		"window_id":   cfg.WindowID,
		"windows":     wins,
	})
}
