package bootstrap

// 抓屏与编码并行：独立抓屏协程按目标帧率持续抓取原始画面（BitBlt / XGetImage ~30ms），
// 编码协程同时把上一帧缩放、锐化并编码为 JPEG（~35ms）。
//
// 以前抓屏和编码串行在同一个循环里，每帧约 70ms+，12fps 就已经吃满；
// 现在两者重叠执行，帧周期降到约 35~40ms，配合默认 20fps，交互延迟明显下降。
//
// 双缓冲 + 容量 1 的「最新帧槽」：编码跟不上时只保留最新一帧，旧帧直接丢弃，
// 不会像队列那样越积越多导致延迟越拖越大；没有观看者/共享暂停时抓屏协程自动挂起。

import (
	"log"
	"sync"
	"time"

	"lancast/internal/capture"
	"lancast/internal/conf"
)

// rawFrame 是一帧待编码的原始画面（BGRX）及来源信息。
// data 指向池化缓冲区，处理完必须通过 recycle 归还；抓屏失败时 ok=false。
type rawFrame struct {
	data        []byte
	bpl, sw, sh int
	source      string
	cursor      *capture.Cursor
	ok          bool
}

// framePump 管理抓屏协程与最新帧槽。
type framePump struct {
	cap  *capture.Capture
	stop <-chan struct{}

	frames chan rawFrame // 容量 1：最新待编码帧
	free   chan []byte   // 容量 2：原始画面双缓冲池

	mu     sync.Mutex
	active bool
	gen    uint64        // 激活代号：停用/恢复后丢弃旧代号抓到的在途帧
	wake   chan struct{} // 从挂起转为激活时 close 唤醒抓屏协程
}

func newFramePump(cap *capture.Capture, stop <-chan struct{}) *framePump {
	p := &framePump{
		cap:    cap,
		stop:   stop,
		frames: make(chan rawFrame, 1),
		free:   make(chan []byte, 2),
		wake:   make(chan struct{}),
	}
	// 两个空缓冲占位，实际大小在首次抓屏时按需分配
	p.free <- nil
	p.free <- nil
	go p.run()
	return p
}

// setActive 开启/关闭抓屏。关闭时清空最新帧槽并回收缓冲，保证恢复后不会拿到旧画面。
func (p *framePump) setActive(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active == on {
		return
	}
	p.active = on
	if !on {
		p.gen++
		for {
			select {
			case old := <-p.frames:
				p.recycle(old.data)
			default:
				return
			}
		}
	}
	// 唤醒挂起的抓屏协程
	close(p.wake)
	p.wake = make(chan struct{})
}

// next 等待下一帧原始画面；stop 关闭时返回 false。
func (p *framePump) next(stop <-chan struct{}) (rawFrame, bool) {
	select {
	case f := <-p.frames:
		return f, true
	case <-stop:
		return rawFrame{}, false
	}
}

// recycle 归还原始画面缓冲。池中始终只有两个缓冲，且归还时该缓冲不在其他任何位置，
// 因此发送必定有空位，不会阻塞也不会丢失缓冲。
func (p *framePump) recycle(buf []byte) {
	if buf == nil {
		return
	}
	p.free <- buf
}

// publishLocked 把新帧放进最新帧槽（调用方持有 p.mu）。
// 槽里已有旧帧则丢弃旧帧并回收其缓冲；若期间被停用/切代则返回 false 由调用方回收缓冲。
func (p *framePump) publishLocked(gen uint64, res rawFrame) bool {
	if !p.active || p.gen != gen {
		return false
	}
	select {
	case old := <-p.frames:
		p.recycle(old.data)
	default:
	}
	select {
	case p.frames <- res:
		return true
	default:
		return false
	}
}

// run 是抓屏协程：按目标帧率抓取画面并投递到最新帧槽。
func (p *framePump) run() {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	fails := 0
	windowWarned := false
	for {
		select {
		case <-p.stop:
			return
		default:
		}

		p.mu.Lock()
		if !p.active {
			wake := p.wake
			p.mu.Unlock()
			select {
			case <-wake:
			case <-p.stop:
				return
			}
			continue
		}
		gen := p.gen
		p.mu.Unlock()

		start := time.Now()
		cfg := conf.Get()
		res := grabFrame(p.cap, cfg)

		// 窗口抓取回退提示（与旧逻辑一致：只在切换时提示一次，恢复正常后重置）
		if cfg.SourceMode == "window" {
			if res.ok && res.source == "screen-fallback" {
				if !windowWarned {
					log.Printf("提示: 无法抓取窗口 %s（可能已最小化或关闭），暂时回退整屏共享", cfg.WindowID)
					windowWarned = true
				}
			} else if res.ok {
				windowWarned = false
			}
		}

		interval := fpsInterval(cfg.FPS)
		if res.ok {
			// 抓屏在途期间被停用/恢复：直接丢弃这一帧
			p.mu.Lock()
			still := p.active && p.gen == gen
			p.mu.Unlock()
			if !still {
				continue
			}
			var buf []byte
			select {
			case buf = <-p.free:
			case <-p.stop:
				return
			}
			// 等缓冲期间状态可能又变了，拷贝前再确认一次
			p.mu.Lock()
			still = p.active && p.gen == gen
			p.mu.Unlock()
			if !still {
				p.recycle(buf)
				continue
			}
			if cap(buf) < len(res.data) {
				buf = make([]byte, len(res.data))
			}
			buf = buf[:len(res.data)]
			copy(buf, res.data)
			res.data = buf
			p.mu.Lock()
			ok := p.publishLocked(gen, res)
			if !ok {
				p.recycle(buf)
			}
			p.mu.Unlock()
			if !ok {
				continue
			}
			fails = 0
		} else {
			fails++
			if fails == 1 || fails == 50 {
				log.Println("警告: 抓屏失败（抓屏接口返回空），稍后重试…")
			}
			interval = 80 * time.Millisecond
		}

		// 按目标帧率节拍休眠；处理超时就立即进入下一轮
		if d := interval - time.Since(start); d > 0 {
			if !sleepOrStop(timer, p.stop, d) {
				return
			}
		}
	}
}

// grabFrame 抓取一帧画面与鼠标指针（只由抓屏协程调用，X11/GDI 句柄不跨协程）。
// 成功时 res.data 指向 Capture 内部复用的缓冲，调用方负责立即拷贝。
func grabFrame(cap *capture.Capture, cfg conf.Config) rawFrame {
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
			windowActive = false
			source = "screen-fallback"
			data, bpl, ok = cap.Grab()
			sw, sh = cap.W, cap.H
		}
	} else {
		data, bpl, ok = cap.Grab()
		sw, sh = cap.W, cap.H
	}
	if !ok {
		return rawFrame{ok: false}
	}

	var cur *capture.Cursor
	if cfg.Cursor {
		cur = cap.Cursor()
		if cur != nil && windowActive {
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
	}
	return rawFrame{
		data:   data,
		bpl:    bpl,
		sw:     sw,
		sh:     sh,
		source: source,
		cursor: cur,
		ok:     true,
	}
}

// fpsInterval 把目标帧率换算成帧间隔（1-60fps）。
func fpsInterval(fps int) time.Duration {
	if fps < 1 {
		fps = 1
	}
	if fps > 60 {
		fps = 60
	}
	return time.Second / time.Duration(fps)
}
