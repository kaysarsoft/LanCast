package handles

// 观看页、后台页面、图标与多端发现接口。

import (
	"bytes"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"screenshare/internal/conf"
	"screenshare/internal/server/web"
)

// Index GET / 观看页（电脑/手机/平板浏览器均可直接观看）。
func Index(c *gin.Context) {
	page := bytes.Replace(web.IndexHTML, []byte("__TOKEN__"), []byte(conf.Get().Token), 1)
	// 把当前共享状态写入页面，暂停/停止时打开观看页即可直接显示对应提示，不去请求视频流
	page = bytes.Replace(page, []byte("__STATE__"), []byte(hubRef().State()), 1)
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
	jsonOK(c, http.StatusOK, gin.H{
		"name":                 "screen-share-go",
		"version":              conf.Version,
		"api_version":          "v1",
		"mode":                 "multi-terminal",
		"protocol":             "mjpeg",
		"sharing_state":        hubRef().State(),
		"access_code_required": cfg.Token != "",
		"auth":                 []string{"cookie", "bearer"},
		"size":                 gin.H{"width": ow, "height": oh, "source_width": sw, "source_height": sh},
		"uptime_seconds":       int(time.Since(startedAt()).Seconds()),
		"endpoints": gin.H{
			"viewer": "/",
			"stream": "/stream",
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
