package handles

// 处理函数公共状态与辅助。

import (
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"screenshare/internal/audio"
	"screenshare/internal/capture"
	"screenshare/internal/conf"
	"screenshare/internal/op"
)

var (
	hub      *capture.Hub
	audioMgr *audio.Manager
	srcW     int
	srcH     int
	started  time.Time
	stopCh   <-chan struct{}
	stateMu  sync.RWMutex
)

// Init 注入处理函数需要的运行状态（由 server.NewRouter 调用一次）。
func Init(h *capture.Hub, am *audio.Manager, sw, sh int, st time.Time, stop <-chan struct{}) {
	stateMu.Lock()
	hub, audioMgr, srcW, srcH, started, stopCh = h, am, sw, sh, st, stop
	stateMu.Unlock()
}

func hubRef() *capture.Hub {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return hub
}

func audioMgrRef() *audio.Manager {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return audioMgr
}

func dims() (int, int) {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return srcW, srcH
}

func startedAt() time.Time {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return started
}

func stopChRef() <-chan struct{} {
	stateMu.RLock()
	defer stateMu.RUnlock()
	return stopCh
}

// configView 是后台接口返回的配置视图：可公开的配置项 + 派生出的实际画面尺寸。
// 管理员密码哈希等敏感字段不会出现在这里。
type configView struct {
	Listen            string `json:"listen"`
	Display           string `json:"display"`
	FPS               int    `json:"fps"`
	Width             int    `json:"width"`
	Quality           int    `json:"quality"`
	Cursor            bool   `json:"cursor"`
	Audio             bool   `json:"audio"` // 是否共享本机系统声音
	Token             string `json:"token"`
	AccessCodeEnabled bool   `json:"access_code_enabled"` // 是否启用了访问码（token 非空）
	AccessCode        string `json:"access_code"`         // 访问码内容，未启用时为空
	OutWidth          int    `json:"out_width"`
	OutHeight         int    `json:"out_height"`
	SourceWidth       int    `json:"source_width"`
	SourceHeight      int    `json:"source_height"`
	SourceMode        string `json:"source_mode"`
	WindowID          string `json:"window_id"`
	DBPath            string `json:"db_path,omitempty"`
}

func view() configView {
	cfg := conf.Get()
	sw, sh := dims()
	// 若是窗口模式且已有帧，用实际抓取的源尺寸（窗口大小）计算输出尺寸
	if hsw, hsh, _, _ := hubRef().Dims(); hsw > 0 && hsh > 0 {
		sw, sh = hsw, hsh
	}
	ow, oh := conf.OutDims(cfg, sw, sh)
	return configView{
		Listen:            cfg.Listen,
		Display:           cfg.Display,
		FPS:               cfg.FPS,
		Width:             cfg.Width,
		Quality:           cfg.Quality,
		Cursor:            cfg.Cursor,
		Audio:             cfg.Audio,
		Token:             cfg.Token,
		AccessCodeEnabled: cfg.Token != "",
		AccessCode:        cfg.Token,
		OutWidth:          ow,
		OutHeight:         oh,
		SourceWidth:       sw,
		SourceHeight:      sh,
		SourceMode:        cfg.SourceMode,
		WindowID:          cfg.WindowID,
		DBPath:            conf.DBPath(),
	}
}

// buildStats 汇总运行状态（观看端 /api/stats 与后台 /api/admin/stats 共用）。
func buildStats() capture.Stats {
	cfg := conf.Get()
	sw, sh := dims()
	ow, oh := conf.OutDims(cfg, sw, sh)
	h := hubRef()
	if hsw, hsh, how, hoh := h.Dims(); hsw > 0 && hsh > 0 {
		sw, sh, ow, oh = hsw, hsh, how, hoh
	}
	st := h.Snapshot()
	st.Version = conf.Version
	st.Width, st.Height = ow, oh
	st.SourceWidth, st.SourceHeight = sw, sh
	st.TargetFPS = cfg.FPS
	st.Quality = cfg.Quality
	st.Cursor = cfg.Cursor
	st.Audio = cfg.Audio
	if am := audioMgrRef(); am != nil {
		as := am.Status()
		st.AudioActive = as.Active
		st.AudioAvail = as.Available
		st.AudioError = as.Error
	}
	return st
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func addLog(action, detail string) {
	if err := op.AddLog(action, detail); err != nil {
		log.Printf("写入操作日志失败: %v", err)
	}
}

func jsonOK(c *gin.Context, code int, v any) {
	c.Header("Cache-Control", "no-store")
	c.JSON(code, v)
}

func jsonErr(c *gin.Context, code int, msg string) {
	c.Header("Cache-Control", "no-store")
	c.JSON(code, gin.H{"error": msg})
}

func tokenState(tok string) string {
	if tok == "" {
		return "关闭"
	}
	return "开启"
}
