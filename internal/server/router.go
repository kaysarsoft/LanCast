package server

// 路由装配：观看端 / 管理端 / 多端统一 API v1。

import (
	"time"

	"github.com/gin-gonic/gin"

	"lancast/internal/audio"
	"lancast/internal/capture"
	"lancast/internal/server/handles"
	"lancast/internal/server/middlewares"
)

// NewRouter 组装全部 HTTP 路由。
//
// 多端结构：
//   - 观看端（PC / 手机 / 平板浏览器、原生播放器）：/、/stream、/audio、/api/stats（受观看访问码保护）
//   - 管理端：/admin 页面 + /api/admin/*（后台账号会话；支持 Cookie 或 Bearer token）
//   - 开放 API v1：/api/v1/* 与旧地址并行，返回结构稳定，供第三方/原生客户端使用
func NewRouter(hub *capture.Hub, am *audio.Manager, sw, sh int, started time.Time, stop <-chan struct{}) *gin.Engine {
	handles.Init(hub, am, sw, sh, started, stop)

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.HandleMethodNotAllowed = true
	// 局域网直连场景不解析 X-Forwarded-For（直接使用 RemoteAddr），省去每请求的代理信任判断
	_ = r.SetTrustedProxies(nil)

	// ---------- 观看端（若启用访问码，需 ?k= / X-Share-Token / Authorization: Bearer） ----------
	r.GET("/", middlewares.AccessAuth(), handles.Index)
	r.GET("/stream", middlewares.AccessAuth(), handles.Stream)
	r.GET("/audio", middlewares.AccessAuth(), handles.AudioStream)
	r.GET("/api/stats", middlewares.AccessAuth(), handles.Stats)
	r.GET("/favicon.ico", handles.Favicon)

	// ---------- 管理端页面与登录入口 ----------
	r.GET("/admin", handles.AdminPage)
	r.POST("/api/admin/login", handles.AdminLogin)
	r.POST("/api/admin/logout", handles.AdminLogout)
	r.GET("/api/admin/session", handles.AdminSession)

	// ---------- 管理端接口（需后台登录） ----------
	admin := r.Group("/api/admin", middlewares.AdminAuth())
	admin.GET("/stats", handles.AdminStats)
	admin.GET("/config", handles.AdminConfig)
	admin.PUT("/config", handles.AdminConfig)
	admin.POST("/config", handles.AdminConfig)
	admin.GET("/logs", handles.AdminLogs)
	admin.POST("/password", handles.AdminPassword)
	admin.GET("/sources", handles.Sources)
	admin.GET("/sharing", handles.AdminSharing)
	admin.POST("/sharing/start", handles.AdminSharingStart)
	admin.POST("/sharing/pause", handles.AdminSharingPause)
	admin.POST("/sharing/stop", handles.AdminSharingStop)
	admin.GET("/update", handles.AdminUpdate)
	admin.POST("/update/check", handles.AdminUpdateCheck)

	// 兼容旧地址 /api/config（同样需要后台登录）
	r.GET("/api/config", middlewares.AdminAuth(), handles.AdminConfig)
	r.PUT("/api/config", middlewares.AdminAuth(), handles.AdminConfig)
	r.POST("/api/config", middlewares.AdminAuth(), handles.AdminConfig)

	// ---------- 多端统一 API v1 ----------
	v1 := r.Group("/api/v1")
	v1.GET("/info", handles.Info)
	v1.GET("/stats", middlewares.AccessAuth(), handles.Stats)
	v1.GET("/stream", middlewares.AccessAuth(), handles.Stream)
	v1.GET("/audio", middlewares.AccessAuth(), handles.AudioStream)
	v1.POST("/admin/login", handles.AdminLogin)
	v1.POST("/admin/logout", handles.AdminLogout)
	v1.GET("/admin/session", handles.AdminSession)
	v1Admin := v1.Group("/admin", middlewares.AdminAuth())
	v1Admin.GET("/stats", handles.AdminStats)
	v1Admin.GET("/config", handles.AdminConfig)
	v1Admin.PUT("/config", handles.AdminConfig)
	v1Admin.POST("/config", handles.AdminConfig)
	v1Admin.GET("/logs", handles.AdminLogs)
	v1Admin.POST("/password", handles.AdminPassword)
	v1Admin.GET("/sources", handles.Sources)
	v1Admin.GET("/sharing", handles.AdminSharing)
	v1Admin.POST("/sharing/start", handles.AdminSharingStart)
	v1Admin.POST("/sharing/pause", handles.AdminSharingPause)
	v1Admin.POST("/sharing/stop", handles.AdminSharingStop)
	v1Admin.GET("/update", handles.AdminUpdate)
	v1Admin.POST("/update/check", handles.AdminUpdateCheck)

	r.NoRoute(handles.NotFound)
	r.NoMethod(handles.MethodNotAllowed)
	return r
}
