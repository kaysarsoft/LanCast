package handles

// 本机声音实时流 GET /audio（以及 /api/v1/audio）：
// 输出 audio/mpeg（MP3）持续流，与视频流一样由多个观看端共享同一条音频广播。
// 配置关闭声音共享时返回 404；共享暂停/停止时返回 503 并断开已有音频连接。

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"screenshare/internal/audio"
	"screenshare/internal/capture"
	"screenshare/internal/conf"
)

// AudioStream 输出本机系统声音的 MP3 实时流。
func AudioStream(c *gin.Context) {
	if !conf.Get().Audio {
		jsonErr(c, http.StatusNotFound, "未开启声音共享")
		return
	}
	h := hubRef()
	if st := h.State(); st != capture.StateRunning {
		c.Header("Cache-Control", "no-store")
		c.Header("Retry-After", "2")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error":         "共享未在运行",
			"sharing_state": st,
		})
		return
	}
	am := audioMgrRef()
	if am == nil {
		jsonErr(c, http.StatusServiceUnavailable, "声音共享未初始化")
		return
	}
	sub, err := am.Subscribe()
	if err != nil {
		switch {
		case errors.Is(err, audio.ErrDisabled):
			jsonErr(c, http.StatusNotFound, err.Error())
		case errors.Is(err, audio.ErrNotRunning):
			c.Header("Cache-Control", "no-store")
			c.Header("Retry-After", "2")
			jsonErr(c, http.StatusServiceUnavailable, err.Error())
		default:
			jsonErr(c, http.StatusServiceUnavailable, "声音共享不可用: "+err.Error())
		}
		return
	}
	defer am.Unsubscribe(sub)

	c.Header("Content-Type", am.MimeType())
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Header("X-Sharing-State", h.State())
	c.Status(http.StatusOK)
	c.Writer.Flush()

	ctxDone := c.Request.Context().Done()
	stop := stopChRef()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case chunk, ok := <-sub.C:
			if !ok {
				return
			}
			if _, err := c.Writer.Write(chunk); err != nil {
				return
			}
			c.Writer.Flush()
		case <-ticker.C:
			if h.State() != capture.StateRunning || !conf.Get().Audio {
				return
			}
		case <-stop:
			return
		case <-ctxDone:
			return
		}
	}
}
