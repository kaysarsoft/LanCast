package bootstrap

// 抓屏主循环：按配置抓取整屏或指定程序窗口 -> 判断变化 -> 编码 -> 发布；
// 没有观看者时挂起省 CPU。

import (
	"bytes"
	"log"
	"time"

	"screenshare/internal/capture"
	"screenshare/internal/conf"
)

// cursorKey 用来判断鼠标指针是否发生了变化（位置或形状）。
type cursorKey struct {
	Serial uint64
	X, Y   int
}

// captureLoop 是核心循环：抓屏 -> 判断变化 -> 编码 -> 发布；没有观看者时挂起省 CPU。
func captureLoop(cap *capture.Capture, hub *capture.Hub, stop <-chan struct{}) {
	render := &capture.Renderer{}
	var lastRaw []byte
	var lastKey cursorKey
	hasLast := false
	lastChange := time.Now()
	fails := 0
	lastSource := ""
	windowWarned := false

	for {
		select {
		case <-stop:
			return
		default:
		}

		// 共享被后台暂停/停止：不抓屏不编码，等待恢复运行
		if hub.State() != capture.StateRunning {
			hub.Alive()
			if hub.WaitRunning(stop) {
				return
			}
			hasLast = false
			lastSource = ""
			lastRaw = lastRaw[:0]
			lastChange = time.Now()
			continue
		}

		// 没有观看者：不抓屏不编码，等有人接入再继续
		if !hub.HasClients() {
			got, stopped := hub.IdleWait(stop, 400*time.Millisecond)
			hub.Alive() // 空闲等待不算抓屏异常
			if stopped {
				return
			}
			if !got {
				continue
			}
			hasLast = false
			lastSource = ""
			lastRaw = lastRaw[:0]
			lastChange = time.Now()
			continue
		}

		tick := time.Now()
		cfg := conf.Get()
		fps := cfg.FPS
		if fps < 1 {
			fps = 1
		}
		if fps > 60 {
			fps = 60
		}
		interval := time.Second / time.Duration(fps)

		// 抓取来源：整屏 或 配置指定的某个程序窗口（窗口消失时临时回退整屏）
		var (
			data         []byte
			bpl, sw, sh  int
			ok           bool
			winX, winY   int
			windowActive bool
		)
		source := "screen"
		if cfg.SourceMode == "window" {
			windowActive = true
			source = "window:" + cfg.WindowID
			if id, valid := capture.ParseWindowID(cfg.WindowID); valid {
				data, bpl, sw, sh, winX, winY, ok = cap.GrabWindow(id)
			}
			if !ok {
				if !windowWarned {
					log.Printf("提示: 无法抓取窗口 %s（可能已最小化或关闭），暂时回退整屏共享", cfg.WindowID)
					windowWarned = true
				}
				windowActive = false
				source = "screen-fallback"
				data, bpl, ok = cap.Grab()
				sw, sh = cap.W, cap.H
			} else {
				windowWarned = false
			}
		} else {
			data, bpl, ok = cap.Grab()
			sw, sh = cap.W, cap.H
		}
		if !ok {
			fails++
			if fails == 1 || fails == 50 {
				log.Println("警告: 抓屏失败（XGetImage 返回空），稍后重试…")
			}
			sleepOrStop(stop, 80*time.Millisecond)
			continue
		}
		fails = 0
		hub.Alive()
		if source != lastSource {
			hasLast = false
			lastSource = source
		}

		var cur *capture.Cursor
		var key cursorKey
		if cfg.Cursor {
			cur = cap.Cursor()
			if cur != nil {
				if windowActive {
					// 窗口抓取得到的是窗口内相对坐标：只有指针位于窗口范围内才叠加，并换算成窗口内坐标
					if cur.X >= winX && cur.X < winX+sw && cur.Y >= winY && cur.Y < winY+sh {
						adj := *cur
						adj.X -= winX
						adj.Y -= winY
						cur = &adj
					} else {
						cur = nil
					}
				}
				if cur != nil {
					key = cursorKey{Serial: cur.Serial, X: cur.X, Y: cur.Y}
				}
			}
		}

		// 画面和指针都没变：跳过编码，空闲时把轮询降到 ≤10 次/秒
		if hasLast && key == lastKey && bytes.Equal(data, lastRaw) {
			wait := interval
			if time.Since(lastChange) > 1500*time.Millisecond && wait < 100*time.Millisecond {
				wait = 100 * time.Millisecond
			}
			sleepOrStop(stop, wait-time.Since(tick))
			continue
		}

		// 记录变化（lastRaw 是独立副本，因为 data 指向的缓冲区下一帧会被复用）
		lastRaw = append(lastRaw[:0], data...)
		lastKey, hasLast, lastChange = key, true, tick

		outW, outH := conf.OutDims(cfg, sw, sh)
		t0 := time.Now()
		jpg, err := render.Render(data, bpl, sw, sh, cur, outW, outH, cfg.Quality)
		if err != nil {
			log.Printf("帧处理异常: %v", err)
			sleepOrStop(stop, 100*time.Millisecond)
			continue
		}
		hub.Publish(jpg, time.Since(t0), sw, sh, outW, outH)

		// 按目标帧率节拍休眠；处理超时就立即进入下一轮
		sleepOrStop(stop, interval-time.Since(tick))
	}
}

// sleepOrStop 休眠 d；期间收到停止信号则返回 false。d<=0 立即返回 true。
func sleepOrStop(stop <-chan struct{}, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-stop:
		return false
	}
}
