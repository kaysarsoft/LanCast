package handles

// 后台共享控制接口：开始共享 / 暂停共享 / 停止共享（路由已挂 AdminAuth 中间件）。
// 状态取值为 running（运行中）/ paused（已暂停）/ stopped（已停止），并持久化到 settings 表，
// 重启服务后保持上次状态，直到在后台点击「开始共享」。

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"screenshare/internal/capture"
	"screenshare/internal/op"
)

func sharingStateLabel(state string) string {
	switch state {
	case capture.StatePaused:
		return "已暂停"
	case capture.StateStopped:
		return "已停止"
	default:
		return "运行中"
	}
}

// AdminSharing GET /api/admin/sharing 查询当前共享状态。
func AdminSharing(c *gin.Context) {
	st := hubRef().State()
	jsonOK(c, http.StatusOK, gin.H{
		"sharing_state": st,
		"state_label":   sharingStateLabel(st),
	})
}

func setSharingState(c *gin.Context, state, action string) {
	h := hubRef()
	cur := h.State()
	if cur == state {
		jsonOK(c, http.StatusOK, gin.H{
			"ok":            true,
			"changed":       false,
			"sharing_state": cur,
			"state_label":   sharingStateLabel(cur),
		})
		return
	}
	// 先持久化状态，重启服务后仍保持“已暂停/已停止”，不会被自动恢复为运行中
	if err := op.SaveSharingState(state); err != nil {
		jsonErr(c, http.StatusInternalServerError, "保存共享状态失败: "+err.Error())
		return
	}
	h.SetState(state)
	ip := clientIP(c.Request)
	log.Printf("后台%s: %s", action, ip)
	addLog(action, "来自 "+ip)
	cur = h.State()
	jsonOK(c, http.StatusOK, gin.H{
		"ok":            true,
		"changed":       true,
		"sharing_state": cur,
		"state_label":   sharingStateLabel(cur),
	})
}

// AdminSharingStart POST /api/admin/sharing/start 开始/恢复共享。
func AdminSharingStart(c *gin.Context) {
	setSharingState(c, capture.StateRunning, "开始共享")
}

// AdminSharingPause POST /api/admin/sharing/pause 暂停共享（观看端显示“共享已暂停”）。
func AdminSharingPause(c *gin.Context) {
	setSharingState(c, capture.StatePaused, "暂停共享")
}

// AdminSharingStop POST /api/admin/sharing/stop 停止共享（观看端显示“共享已停止”，流断开）。
func AdminSharingStop(c *gin.Context) {
	setSharingState(c, capture.StateStopped, "停止共享")
}
