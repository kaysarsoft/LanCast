package handles

// MJPEG 实时流 GET /stream（以及 /api/v1/stream）：
// 输出 multipart/x-mixed-replace，一帧广播给所有观看端（多端同时观看）。
// 共享暂停时保持连接但不发送画面；共享停止时拒绝新连接并断开已有连接。

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"screenshare/internal/capture"
)

// Stream 输出 multipart/x-mixed-replace 的 MJPEG 流。
func Stream(c *gin.Context) {
	h := hubRef()
	if h.State() == capture.StateStopped {
		c.Header("Cache-Control", "no-store")
		c.Header("Retry-After", "2")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error":         "共享已停止",
			"sharing_state": capture.StateStopped,
		})
		return
	}
	ip := clientIP(c.Request)
	c.Header("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Header("X-Sharing-State", h.State())
	c.Status(http.StatusOK)
	c.Writer.Flush()

	n := h.ClientJoined()
	log.Printf("观看者接入: %s（当前 %d 人）", ip, n)
	defer func() {
		left := h.ClientLeft()
		log.Printf("观看者断开: %s（剩余 %d 人）", ip, left)
	}()

	ctxDone := c.Request.Context().Done()
	stop := stopChRef()
	var lastSeq uint64
	var lastSent time.Time
	for {
		switch h.State() {
		case capture.StateStopped:
			return
		case capture.StatePaused:
			// 暂停期间不发送任何画面，等待恢复运行或连接断开
			_, _, wait := h.Frame()
			select {
			case <-wait:
			case <-time.After(time.Second):
			case <-stop:
				return
			case <-ctxDone:
				return
			}
			continue
		}

		seq, jpg, wait := h.Frame()
		if jpg != nil {
			changed := seq != lastSeq
			// 无新画面时每 1.5 秒补发一帧保活，顺便探测连接是否还在
			if changed || time.Since(lastSent) >= 1500*time.Millisecond {
				if _, err := fmt.Fprintf(c.Writer, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(jpg)); err != nil {
					return
				}
				if _, err := c.Writer.Write(jpg); err != nil {
					return
				}
				if _, err := c.Writer.Write([]byte("\r\n")); err != nil {
					return
				}
				c.Writer.Flush()
				lastSeq, lastSent = seq, time.Now()
				continue
			}
		}
		select {
		case <-wait:
		case <-time.After(time.Second):
		case <-stop:
			return
		case <-ctxDone:
			return
		}
	}
}
