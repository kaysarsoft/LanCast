package handles

// 后台登录、退出、会话查询。
// 浏览器用 Cookie（HttpOnly + SameSite=Lax），原生/第三方客户端可用登录返回的 token 走 Authorization: Bearer。

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"screenshare/internal/conf"
	"screenshare/internal/op"
	"screenshare/internal/server/middlewares"
)

// AdminLogin POST /api/admin/login  {username, password}
func AdminLogin(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 16<<10))
	if err != nil {
		jsonErr(c, http.StatusBadRequest, "读取请求失败")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		jsonErr(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	cfg := conf.Get()
	ip := clientIP(c.Request)
	userOK := subtle.ConstantTimeCompare([]byte(req.Username), []byte(cfg.AdminUser)) == 1
	passOK := op.VerifyPassword(cfg, req.Password)
	if !userOK || !passOK {
		time.Sleep(350 * time.Millisecond) // 拖慢暴力尝试
		log.Printf("后台登录失败: %s（账号 %q）", ip, req.Username)
		addLog("登录失败", "账号 "+req.Username+"，来自 "+ip)
		jsonErr(c, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	sid := op.CreateSession(cfg.AdminUser)
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     conf.AdminCookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   conf.AdminSessionTTL,
	})
	addLog("登录成功", "来自 "+ip)
	log.Printf("后台登录成功: %s", ip)
	jsonOK(c, http.StatusOK, gin.H{"ok": true, "username": cfg.AdminUser, "token": sid})
}

// AdminLogout POST /api/admin/logout
func AdminLogout(c *gin.Context) {
	if sid := middlewares.SessionID(c.Request); sid != "" {
		op.DestroySession(sid)
	}
	addLog("退出登录", "来自 "+clientIP(c.Request))
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     conf.AdminCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	jsonOK(c, http.StatusOK, gin.H{"ok": true})
}

// AdminSession GET /api/admin/session
func AdminSession(c *gin.Context) {
	sid := middlewares.SessionID(c.Request)
	if sid == "" || !op.ValidateSession(sid) {
		jsonOK(c, http.StatusOK, gin.H{"logged_in": false})
		return
	}
	jsonOK(c, http.StatusOK, gin.H{"logged_in": true, "username": conf.Get().AdminUser})
}
