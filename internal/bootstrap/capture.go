package bootstrap

// 编码主循环：从抓屏协程取最新原始画面 -> 判断变化 -> 渲染编码 -> 发布；
// 抓屏本身在 framePump 的独立协程中与这里的编码并行执行，没有观看者/暂停时自动挂起。

import (
	"bytes"
	"log"
	"time"

	"lancast/internal/capture"
	"lancast/internal/conf"
)

// cursorKey 用来判断鼠标指针是否发生了变化（位置或形状）。
type cursorKey struct {
	Serial uint64
	X, Y   int
}

// captureLoop 是核心循环：取帧 -> 判断变化 -> 编码 -> 发布；没有观看者时挂起省 CPU。
func captureLoop(cap *capture.Capture, hub *capture.Hub, stop <-chan struct{}) {
	render := &capture.Renderer{}
	pump := newFramePump(cap, stop)

	var lastRaw []byte
	var lastKey cursorKey
	hasLast := false
	lastSource := ""

	// 停用抓屏并清空与当前画面相关的缓存（暂停/停止/无人观看时调用）
	reset := func() {
		pump.setActive(false)
		hasLast = false
		lastSource = ""
		lastRaw = lastRaw[:0]
	}
	defer reset()

	for {
		select {
		case <-stop:
			return
		default:
		}

		// 共享被后台暂停/停止：不抓屏不编码，等待恢复运行
		if hub.State() != capture.StateRunning {
			reset()
			hub.Alive()
			if hub.WaitRunning(stop) {
				return
			}
			continue
		}

		// 没有观看者：不抓屏不编码，等有人接入再继续
		if !hub.HasClients() {
			reset()
			got, stopped := hub.IdleWait(stop, 400*time.Millisecond)
			hub.Alive() // 空闲等待不算抓屏异常
			if stopped {
				return
			}
			if got {
				reset() // 新观看者接入：丢弃之前缓存的状态，从最新画面开始
			}
			continue
		}

		// 有人观看且共享运行中：开启抓屏并等待下一帧原始画面
		pump.setActive(true)
		frame, ok := pump.next(stop)
		if !ok {
			return
		}
		if !frame.ok {
			// 抓屏失败的重试节奏与提示由抓屏协程负责
			continue
		}
		hub.Alive()

		if frame.source != lastSource {
			hasLast = false
			lastSource = frame.source
		}

		var key cursorKey
		if frame.cursor != nil {
			key = cursorKey{Serial: frame.cursor.Serial, X: frame.cursor.X, Y: frame.cursor.Y}
		}

		// 画面与指针的变化分别判断：
		//   - 都没变：跳过编码，直接取下一帧（抓屏节奏由抓屏协程控制）
		//   - 仅指针移动/显隐：复用干净基帧，跳过整帧缩放/换色，只重新贴指针并编码
		//   - 画面有变化：完整渲染
		rawSame := hasLast && bytes.Equal(frame.data, lastRaw)
		keySame := key == lastKey
		if rawSame && keySame {
			pump.recycle(frame.data)
			continue
		}

		// 记录变化（lastRaw 是独立副本，因为原始帧缓冲下一轮会被抓屏协程复用）
		if !rawSame {
			lastRaw = append(lastRaw[:0], frame.data...)
		}
		lastKey, hasLast = key, true

		cfg := conf.Get()
		outW, outH := conf.OutDims(cfg, frame.sw, frame.sh)
		t0 := time.Now()
		var (
			jpg []byte
			err error
		)
		if rawSame {
			jpg, err = render.RenderCursor(frame.cursor, outW, outH, cfg.Quality)
		}
		if !rawSame || err != nil {
			jpg, err = render.Render(frame.data, frame.bpl, frame.sw, frame.sh, frame.cursor, outW, outH, cfg.Quality)
		}
		// Render/RenderCursor 在返回前已完成编码并拷贝出独立结果，此时可归还原始画面缓冲
		pump.recycle(frame.data)
		if err != nil {
			log.Printf("帧处理异常: %v", err)
			continue
		}
		hub.Publish(jpg, time.Since(t0), frame.sw, frame.sh, outW, outH)
	}
}

// sleepOrStop 用调用方复用的计时器休眠 d；期间收到停止信号则返回 false。d<=0 立即返回 true。
func sleepOrStop(timer *time.Timer, stop <-chan struct{}, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
	select {
	case <-timer.C:
		return true
	case <-stop:
		return false
	}
}
