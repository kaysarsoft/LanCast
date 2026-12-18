package capture

import (
	"bytes"
	"math"
	"sync"
	"time"
)

// 共享运行状态：由后台「开始共享 / 暂停共享 / 停止共享」控制。
const (
	StateRunning = "running"
	StatePaused  = "paused"
	StateStopped = "stopped"
)

func validState(s string) bool {
	return s == StateRunning || s == StatePaused || s == StateStopped
}

// Hub 是帧分发中心：抓屏协程发布最新一帧，所有 HTTP 观看协程共享读取。
type Hub struct {
	mu           sync.Mutex
	seq          uint64
	jpeg         []byte
	ts           time.Time // 最近一次发布新帧的时间
	aliveTs      time.Time // 抓屏协程最近一次正常工作的时刻（画面静止时也会更新）
	clients      int
	stamps       []time.Time // 最近若干帧的时间戳，用于估算实际帧率
	encodeMS     float64
	total        uint64
	sharingState string        // running / paused / stopped
	notifyCh     chan struct{} // 状态变化（新帧/观看者进出/共享状态）时 close 并换新的，用来唤醒等待者

	// 最近一帧的源尺寸与输出尺寸（全屏或指定窗口模式下可能不同）
	srcW, srcH int
	outW, outH int
}

func NewHub() *Hub {
	return &Hub{notifyCh: make(chan struct{}), aliveTs: time.Now(), sharingState: StateRunning}
}

// State 返回当前共享状态（running / paused / stopped）。
func (h *Hub) State() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sharingState
}

// SetState 修改共享状态并唤醒抓屏协程、流协程与状态查询；返回是否发生了变化。
func (h *Hub) SetState(state string) bool {
	if !validState(state) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sharingState == state {
		return false
	}
	h.sharingState = state
	h.aliveTs = time.Now()
	if state != StateRunning {
		// 暂停/停止后不再保留旧画面，避免新接入的观看端拿到暂停前的缓存帧
		h.jpeg = nil
		h.stamps = nil
		h.encodeMS = 0
	}
	h.signalLocked()
	return true
}

// WaitRunning 在共享被暂停/停止时阻塞等待恢复运行；期间定期刷新存活时间。
// 返回 true 表示收到进程停止信号。
func (h *Hub) WaitRunning(stop <-chan struct{}) bool {
	for {
		h.mu.Lock()
		if h.sharingState == StateRunning {
			h.mu.Unlock()
			return false
		}
		ch := h.notifyCh
		h.mu.Unlock()
		timer := time.NewTimer(time.Second)
		select {
		case <-ch:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			h.Alive()
		case <-stop:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return true
		}
	}
}

func (h *Hub) signalLocked() {
	close(h.notifyCh)
	h.notifyCh = make(chan struct{})
}

// Publish 发布一帧 JPEG，并记录本帧的源尺寸/输出尺寸。
// 相同内容的重复帧不重复发布；整帧比较放在锁外做，避免长时间占用锁拖慢观看协程。
func (h *Hub) Publish(jpg []byte, encodeDur time.Duration, sw, sh, ow, oh int) {
	now := time.Now()
	h.mu.Lock()
	if h.sharingState != StateRunning {
		// 抓屏过程中被暂停/停止：丢弃在途帧，确保暂停/停止后不再发布新画面
		h.mu.Unlock()
		return
	}
	prev := h.jpeg
	h.mu.Unlock()

	dup := len(prev) > 0 && bytes.Equal(prev, jpg)

	h.mu.Lock()
	if h.sharingState != StateRunning {
		h.mu.Unlock()
		return
	}
	// 仍指向同一帧才说明比较结果有效（若期间被暂停/恢复重置过，则按新帧发布）
	stillSame := len(prev) > 0 && len(h.jpeg) == len(prev) && &h.jpeg[0] == &prev[0]
	if dup && stillSame {
		// 与当前帧内容完全相同：不重复发布（仅刷新抓屏存活时间）
		h.aliveTs = now
		h.mu.Unlock()
		return
	}
	h.seq++
	h.total++
	h.jpeg = jpg
	h.ts = now
	h.aliveTs = now
	h.srcW, h.srcH = sw, sh
	h.outW, h.outH = ow, oh
	h.stamps = append(h.stamps, now)
	if len(h.stamps) > 24 {
		h.stamps = h.stamps[len(h.stamps)-24:]
	}
	ms := float64(encodeDur.Microseconds()) / 1000.0
	h.encodeMS = h.encodeMS*0.8 + ms*0.2
	h.signalLocked()
	h.mu.Unlock()
}

// Alive 标记抓屏协程仍在正常工作。
func (h *Hub) Alive() {
	now := time.Now()
	h.mu.Lock()
	h.aliveTs = now
	h.mu.Unlock()
}

func (h *Hub) ClientJoined() int {
	h.mu.Lock()
	h.clients++
	n := h.clients
	h.signalLocked()
	h.mu.Unlock()
	return n
}

func (h *Hub) ClientLeft() int {
	h.mu.Lock()
	h.clients--
	n := h.clients
	h.signalLocked()
	h.mu.Unlock()
	return n
}

func (h *Hub) HasClients() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clients > 0
}

// IdleWait 在空闲时等待观看者接入，最多阻塞 timeout。
// 返回 gotClient=true 表示有人观看可继续抓屏；stopped=true 表示收到了停止信号；
// 两者都为 false 表示只是超时（调用方借此定期刷新存活时间）。
func (h *Hub) IdleWait(stop <-chan struct{}, timeout time.Duration) (gotClient bool, stopped bool) {
	h.mu.Lock()
	if h.clients > 0 {
		h.mu.Unlock()
		return true, false
	}
	ch := h.notifyCh
	h.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-ch:
		h.mu.Lock()
		g := h.clients > 0
		h.mu.Unlock()
		return g, false
	case <-stop:
		return false, true
	case <-t.C:
		return false, false
	}
}

// Dims 返回最近一帧的源尺寸与输出尺寸；尚无帧时全为 0。
func (h *Hub) Dims() (sw, sh, ow, oh int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.srcW, h.srcH, h.outW, h.outH
}

// Frame 返回当前最新一帧以及一个"状态变化"通知通道。
func (h *Hub) Frame() (seq uint64, jpg []byte, wait <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq, h.jpeg, h.notifyCh
}

func (h *Hub) fpsLocked() float64 {
	n := len(h.stamps)
	if n < 2 {
		return 0
	}
	span := h.stamps[n-1].Sub(h.stamps[0]).Seconds()
	if span <= 0 {
		return 0
	}
	return float64(n-1) / span
}

// Stats 是 /api/stats 返回的结构。
type Stats struct {
	Version      string  `json:"version"`
	SharingState string  `json:"sharing_state"` // running / paused / stopped
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	SourceWidth  int     `json:"source_width"`
	SourceHeight int     `json:"source_height"`
	TargetFPS    int     `json:"target_fps"`
	Quality      int     `json:"quality"`
	Cursor       bool    `json:"cursor"`
	Audio        bool    `json:"audio"`           // 配置是否开启声音共享
	AudioActive  bool    `json:"audio_active"`    // 声音采集进程是否正在运行
	AudioAvail   bool    `json:"audio_available"` // 声音采集环境是否可用
	AudioError   string  `json:"audio_error,omitempty"`
	Seq          uint64  `json:"seq"`
	Age          float64 `json:"age"`       // 距上一帧新画面的秒数（画面静止时变大）
	AliveAge     float64 `json:"alive_age"` // 距抓屏协程上次正常轮询的秒数
	Clients      int     `json:"clients"`
	FPS          float64 `json:"fps"`
	EncodeMS     float64 `json:"encode_ms"`
}

func (h *Hub) Snapshot() Stats {
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	st := Stats{
		SharingState: h.sharingState,
		Seq:          h.seq,
		Clients:      h.clients,
		FPS:          round1(h.fpsLocked()),
		EncodeMS:     round1(h.encodeMS),
		Age:          999,
		AliveAge:     999,
	}
	if !h.ts.IsZero() {
		st.Age = round3(now.Sub(h.ts).Seconds())
	}
	if !h.aliveTs.IsZero() {
		st.AliveAge = round3(now.Sub(h.aliveTs).Seconds())
	}
	return st
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
