package middlewares

// 观看端访问码中间件。

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"screenshare/internal/conf"
)

const denyHTML = `<!DOCTYPE html><meta charset="utf-8"><body style="background:#0b0d10;color:#e8eef5;font-family:sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;margin:0"><div style="text-align:center"><h2 style="font-weight:600">访问码不正确</h2><p style="color:#93a1b1">请使用启动时终端里打印的完整链接（包含 ?k=…）打开。</p></div></body>`

// ViewToken 从请求中取出观看访问码：?k=、X-Share-Token 或 Authorization: Bearer。
func ViewToken(r *http.Request) string {
	if k := r.URL.Query().Get("k"); k != "" {
		return k
	}
	if k := r.Header.Get("X-Share-Token"); k != "" {
		return k
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	return ""
}

// AccessAuth 校验观看访问码：token 为空表示不校验；失败时 /api/* 返回 JSON 401，页面返回 HTML 401。
func AccessAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		tok := conf.Get().Token
		if tok == "" || subtle.ConstantTimeCompare([]byte(ViewToken(c.Request)), []byte(tok)) == 1 {
			c.Next()
			return
		}
		c.Header("Cache-Control", "no-store")
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "访问码不正确"})
			return
		}
		c.Abort()
		c.Data(http.StatusUnauthorized, "text/html; charset=utf-8", []byte(denyHTML))
	}
}
