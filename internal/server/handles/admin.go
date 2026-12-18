package handles

// 后台状态、操作日志、修改密码接口（路由已挂 AdminAuth 中间件）。

import (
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

// AdminStats GET /api/admin/stats 后台查看运行状态（不受观看访问码限制）
func AdminStats(c *gin.Context) {
	jsonOK(c, http.StatusOK, buildStats())
}

// AdminLogs GET /api/admin/logs 最近操作日志（logs 表）
func AdminLogs(c *gin.Context) {
	logs, err := op.RecentLogs(12)
	if err != nil {
		jsonErr(c, http.StatusInternalServerError, "读取日志失败: "+err.Error())
		return
	}
	jsonOK(c, http.StatusOK, logs)
}

// AdminPassword POST /api/admin/password  {old_password, new_password}
func AdminPassword(c *gin.Context) {
	sid := middlewares.CurrentSID(c)
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 16<<10))
	if err != nil {
		jsonErr(c, http.StatusBadRequest, "读取请求失败")
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		jsonErr(c, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !op.VerifyPassword(conf.Get(), req.OldPassword) {
		time.Sleep(350 * time.Millisecond)
		jsonErr(c, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if len(req.NewPassword) < 6 || len(req.NewPassword) > 64 {
		jsonErr(c, http.StatusBadRequest, "新密码长度需为 6~64 位")
		return
	}
	saltHex, hashHex := op.HashPassword(req.NewPassword)
	if err := op.SetPassword(saltHex, hashHex); err != nil {
		jsonErr(c, http.StatusInternalServerError, "保存新密码到数据库失败: "+err.Error())
		return
	}
	op.DestroyOtherSessions(sid) // 其它设备上的后台会话失效
	addLog("修改密码", "来自 "+clientIP(c.Request))
	log.Printf("后台密码已修改: %s", clientIP(c.Request))
	jsonOK(c, http.StatusOK, gin.H{"ok": true})
}
