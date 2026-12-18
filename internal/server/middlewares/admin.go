package middlewares

// 后台会话中间件：Cookie 或 Authorization: Bearer <session id>（方便原生/第三方管理端接入）。

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"screenshare/internal/conf"
	"screenshare/internal/op"
)

const (
	// ContextAdminSID 是当前后台会话 ID 在 gin.Context 里的键名。
	ContextAdminSID = "admin_session_id"
)

// SessionID 从请求中取后台会话 ID：优先 Authorization: Bearer，其次 Cookie。
func SessionID(r *http.Request) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		if sid := strings.TrimSpace(strings.TrimPrefix(a, "Bearer ")); sid != "" {
			return sid
		}
	}
	if ck, err := r.Cookie(conf.AdminCookieName); err == nil {
		return ck.Value
	}
	return ""
}

// AdminAuth 校验后台登录状态，未登录时返回 401 JSON。
func AdminAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		sid := SessionID(c.Request)
		if sid == "" || !op.ValidateSession(sid) {
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录或登录已过期，请重新登录"})
			return
		}
		c.Set(ContextAdminSID, sid)
		c.Next()
	}
}

// CurrentSID 返回通过 AdminAuth 校验后的会话 ID。
func CurrentSID(c *gin.Context) string {
	if v, ok := c.Get(ContextAdminSID); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
