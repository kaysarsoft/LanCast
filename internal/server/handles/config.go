package handles

// 后台配置接口：GET/PUT/POST /api/admin/config（兼容旧地址 /api/config 与 /api/v1/admin/config）。

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"screenshare/internal/conf"
	"screenshare/internal/op"
)

// AdminConfig 读取或修改设置（路由已挂 AdminAuth 中间件）。
func AdminConfig(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead:
		jsonOK(c, http.StatusOK, view())
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			jsonErr(c, http.StatusBadRequest, "读取请求失败")
			return
		}
		var patch conf.ConfigPatch
		if err := json.Unmarshal(body, &patch); err != nil {
			jsonErr(c, http.StatusBadRequest, "请求体不是合法 JSON: "+err.Error())
			return
		}
		if _, err := op.UpdateSetting(patch); err != nil {
			jsonErr(c, http.StatusBadRequest, err.Error())
			return
		}
		v := view()
		srcText := "整屏"
		if v.SourceMode == "window" {
			srcText = "窗口(" + v.WindowID + ")"
		}
		audioText := "关闭"
		if v.Audio {
			audioText = "开启"
		}
		detail := fmt.Sprintf("来源=%s 帧率=%d 宽度=%d 质量=%d 指针=%v 声音=%s 访问码=%s，来自 %s",
			srcText, v.FPS, v.Width, v.Quality, v.Cursor, audioText, tokenState(v.Token), clientIP(c.Request))
		log.Printf("后台修改设置: %s", detail)
		addLog("修改设置", detail)
		jsonOK(c, http.StatusOK, v)
	default:
		c.Header("Allow", "GET, PUT, POST")
		jsonErr(c, http.StatusMethodNotAllowed, "不支持的请求方法")
	}
}
