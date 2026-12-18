package handles

// 观看页、后台页面、图标与多端发现接口。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"lancast/internal/conf"
	"lancast/internal/server/web"
	"lancast/internal/update"
)

// Index GET / 观看页（电脑/手机/平板浏览器均可直接观看）。
func Index(c *gin.Context) {
	cfg := conf.Get()
	// 访问码用 JSON 编码后注入脚本变量，避免特殊字符破坏 JS 字符串或造成注入
	tokenJSON, _ := json.Marshal(cfg.Token)
	page := bytes.Replace(web.IndexHTML, []byte("__TOKEN__"), tokenJSON, 1)
	// 把当前共享状态写入页面，暂停/停止时打开观看页即可直接显示对应提示，不去请求视频流
	page = bytes.Replace(page, []byte("__STATE__"), []byte(hubRef().State()), 1)
	// 把是否开启声音共享写入页面，避免首次加载时声音按钮闪烁
	audioFlag := []byte("false")
	if cfg.Audio {
		audioFlag = []byte("true")
	}
	page = bytes.Replace(page, []byte("__AUDIO__"), audioFlag, 1)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", page)
}

// AdminPage GET /admin 后台管理页。
func AdminPage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", web.AdminHTML)
}

// Favicon GET /favicon.ico
func Favicon(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// Info GET /api/v1/info 多端发现接口：返回服务能力与端点，不含敏感信息。
func Info(c *gin.Context) {
	cfg := conf.Get()
	sw, sh := dims()
	ow, oh := conf.OutDims(cfg, sw, sh)
	audioActive, audioAvail, audioErr := false, false, ""
	if am := audioMgrRef(); am != nil {
		as := am.Status()
		audioActive, audioAvail, audioErr = as.Active, as.Available, as.Error
	}
	upd := update.Get(conf.Version)
	jsonOK(c, http.StatusOK, gin.H{
		"name":                 "LanCast",
		"version":              conf.Version,
		"latest_version":       upd.Latest,
		"update_available":     upd.HasUpdate,
		"api_version":          "v1",
		"mode":                 "multi-terminal",
		"protocol":             "mjpeg",
		"sharing_state":        hubRef().State(),
		"audio":                cfg.Audio,
		"audio_active":         audioActive,
		"audio_available":      audioAvail,
		"audio_error":          audioErr,
		"access_code_required": cfg.Token != "",
		"auth":                 []string{"cookie", "bearer"},
		"size":                 gin.H{"width": ow, "height": oh, "source_width": sw, "source_height": sh},
		"uptime_seconds":       int(time.Since(startedAt()).Seconds()),
		"endpoints": gin.H{
			"viewer": "/",
			"stream": "/stream",
			"audio":  "/audio",
			"stats":  "/api/stats",
			"admin":  "/admin",
			"api":    "/api/v1",
		},
	})
}

// NotFound 未知路径统一返回 JSON 404。
func NotFound(c *gin.Context) {
	jsonErr(c, http.StatusNotFound, "not found")
}

// MethodNotAllowed 已知路径但方法不支持。
func MethodNotAllowed(c *gin.Context) {
	jsonErr(c, http.StatusMethodNotAllowed, "不支持的请求方法")
}
