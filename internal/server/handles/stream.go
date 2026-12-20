package handles

// MJPEG 实时流 GET /stream（以及 /api/v1/stream）：
// 输出 multipart/x-mixed-replace，一帧广播给所有观看端（多端同时观看）。
// 共享暂停时保持连接但不发送画面；共享停止时拒绝新连接并断开已有连接。

import (
	"context"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"lancast/internal/capture"
)

type connCtxKey struct{}

// ConnContext 把底层网络连接存入请求上下文（由 http.Server.ConnContext 调用），
// 供实时流处理器针对观看连接调整 TCP 发送缓冲。
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connCtxKey{}, c)
}

const (
	// MJPEG 单帧头与保活间隔
	frameHeaderPrefix = "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: "
	frameHeaderTail   = "\r\n\r\n"
	frameSeparator    = "\r\n"

	// keepAliveEvery：没有新画面时每隔这么久补发一帧，顺便探测连接是否还在
	keepAliveEvery = 1500 * time.Millisecond
	// streamWaitStep：等待新帧/状态变化时的单次最长阻塞时间
	streamWaitStep = time.Second
)

// Stream 输出 multipart/x-mixed-replace 的 MJPEG 流。
func Stream(c *gin.Context) {
	// 实时流连接调优：禁用 Nagle，并限制内核发送缓冲（约 256KB，不足一帧）。
	// 链路较慢时当前帧写完后直接取 Hub 里的最新帧，避免多帧积压在系统发送队列里导致延迟越拖越大。
	if conn, ok := c.Request.Context().Value(connCtxKey{}).(net.Conn); ok {
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
			_ = tc.SetWriteBuffer(256 << 10)
		}
	}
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
	// 复用同一个计时器，避免每个等待分支都分配 time.After
	timer := time.NewTimer(streamWaitStep)
	defer timer.Stop()
	var hdr [96]byte
	for {
		switch h.State() {
		case capture.StateStopped:
			return
		case capture.StatePaused:
			// 暂停期间不发送任何画面，等待恢复运行或连接断开
			_, _, wait := h.Frame()
			timer.Reset(streamWaitStep)
			select {
			case <-wait:
			case <-timer.C:
			case <-stop:
				return
			case <-ctxDone:
				return
			}
			continue
		}

		seq, jpg, wait := h.Frame()
		changed := seq != lastSeq
		// 无新画面时每 1.5 秒补发一帧保活，顺便探测连接是否还在
		if jpg != nil && (changed || time.Since(lastSent) >= keepAliveEvery) {
			b := append(hdr[:0], frameHeaderPrefix...)
			b = strconv.AppendInt(b, int64(len(jpg)), 10)
			b = append(b, frameHeaderTail...)
			if _, err := c.Writer.Write(b); err != nil {
				return
			}
			if _, err := c.Writer.Write(jpg); err != nil {
				return
			}
			if _, err := c.Writer.Write([]byte(frameSeparator)); err != nil {
				return
			}
			c.Writer.Flush()
			lastSeq, lastSent = seq, time.Now()
			continue
		}
		timer.Reset(streamWaitStep)
		select {
		case <-wait:
		case <-timer.C:
		case <-stop:
			return
		case <-ctxDone:
			return
		}
	}
}
