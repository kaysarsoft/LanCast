package audio

// 本机系统声音共享：
//
// 使用 PulseAudio 的 monitor 源采集本机正在播放的声音（可同时混合多个输出设备的监听源），
// 交给 ffmpeg 实时编码为 MP3，通过内存广播分发给所有 /audio 观看连接。
//
// 采集进程按需启动：只有在「配置开启声音共享 + 共享运行中 + 至少有一个声音观看连接」时才运行，
// 暂停/停止共享、关闭声音共享或无人收听时会自动结束 ffmpeg，避免空闲占用 CPU。
// 进程异常退出后自动重试，并把错误信息提供给接口/后台展示。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"lancast/internal/capture"
	"lancast/internal/conf"
)

const (
	chunkSize    = 4096
	subBuffer    = 32
	maxMonitors  = 4
	mimeTypeMP3  = "audio/mpeg"
	pactlTimeout = 3 * time.Second
	ffTimeout    = 5 * time.Second
)

// 订阅失败的原因（供 HTTP 层区分状态码）。
var (
	ErrDisabled   = errors.New("未开启声音共享")
	ErrNotRunning = errors.New("共享未在运行")
)

// Subscription 是一个声音观看连接（/audio 请求）的订阅。
type Subscription struct {
	C  <-chan []byte // 实时 MP3 字节块
	ch chan []byte
}

// Status 描述声音采集的当前状态。
type Status struct {
	Available bool   // 运行环境是否可用（ffmpeg / libmp3lame / 监听源）
	Active    bool   // ffmpeg 采集进程是否正在运行
	Source    string // 当前采集的 PulseAudio 监听源
	Error     string // 不可用或最近一次失败的原因
}

// Manager 管理声音采集进程与订阅者广播。
type Manager struct {
	hub  *capture.Hub
	stop <-chan struct{}
	wake chan struct{}

	mu           sync.Mutex
	subs         map[*Subscription]struct{}
	cmd          *exec.Cmd
	starting     bool // 正在启动 ffmpeg，避免并发重复启动
	killed       bool // 当前进程是否由我们主动结束
	backoffUntil time.Time
	lastErr      string
	source       string

	ffOnce sync.Once
	ffPath string
	ffErr  error

	monMu        sync.Mutex
	monChecked   time.Time
	monCachedErr error
}

// NewManager 创建声音采集管理器（需调用 Run 启动调度协程）。
func NewManager(hub *capture.Hub, stop <-chan struct{}) *Manager {
	return &Manager{
		hub:  hub,
		stop: stop,
		wake: make(chan struct{}, 1),
		subs: make(map[*Subscription]struct{}),
	}
}

// Run 启动后台调度：按配置、共享状态与订阅者数量启停 ffmpeg 进程。
func (m *Manager) Run() {
	go func() {
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-m.stop:
				m.stopProcess()
				return
			case <-m.wake:
			case <-ticker.C:
			}
			m.reconcile()
		}
	}()
}

// Subscribe 新增一个声音订阅。返回错误时 HTTP 层可直接提示原因。
func (m *Manager) Subscribe() (*Subscription, error) {
	cfg := conf.Get()
	if !cfg.Audio {
		return nil, ErrDisabled
	}
	if m.hub.State() != capture.StateRunning {
		return nil, ErrNotRunning
	}
	if err := m.checkFFmpeg(); err != nil {
		return nil, err
	}
	// 监听源列表通过 pactl 子进程查询，走 monitorErr 的 5 秒缓存，避免每次连接都起一个进程
	if err := m.monitorErr(); err != nil {
		return nil, err
	}
	sub := &Subscription{ch: make(chan []byte, subBuffer)}
	sub.C = sub.ch
	m.mu.Lock()
	m.subs[sub] = struct{}{}
	m.mu.Unlock()
	m.signal()
	m.reconcile()
	return sub, nil
}

// Unsubscribe 移除声音订阅（连接断开时调用）。
func (m *Manager) Unsubscribe(s *Subscription) {
	if s == nil {
		return
	}
	m.mu.Lock()
	if _, ok := m.subs[s]; ok {
		delete(m.subs, s)
		close(s.ch)
	}
	m.mu.Unlock()
	m.signal()
}

// Status 返回当前声音采集状态（供状态接口与后台展示）。
func (m *Manager) Status() Status {
	ferr := m.checkFFmpeg()
	var merr error
	if m.subCount() == 0 {
		// 当前无人收听时也检查监听源是否可用，便于后台提前提示
		merr = m.monitorErr()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{
		Available: ferr == nil,
		Active:    m.cmd != nil,
		Source:    m.source,
	}
	switch {
	case ferr != nil:
		st.Available = false
		st.Error = ferr.Error()
	case m.lastErr != "":
		st.Error = m.lastErr
	case merr != nil:
		st.Available = false
		st.Error = merr.Error()
	}
	return st
}

// MimeType 返回音频流的 Content-Type。
func (m *Manager) MimeType() string { return mimeTypeMP3 }

func (m *Manager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) subCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.subs)
}

// reconcile 检查是否应该运行采集进程，并启动/停止 ffmpeg。
func (m *Manager) reconcile() {
	cfg := conf.Get()
	want := cfg.Audio && m.hub.State() == capture.StateRunning && m.subCount() > 0

	m.mu.Lock()
	if !want {
		cmd := m.cmd
		if cmd != nil {
			m.killed = true
			m.cmd = nil
		}
		m.mu.Unlock()
		if cmd != nil {
			killProcess(cmd)
			log.Println("声音采集已停止")
		}
		return
	}
	if m.cmd != nil || m.starting {
		m.mu.Unlock()
		return
	}
	if time.Now().Before(m.backoffUntil) {
		m.mu.Unlock()
		return
	}
	m.starting = true
	m.mu.Unlock()
	m.startProcess()
}

func (m *Manager) startProcess() {
	defer func() {
		m.mu.Lock()
		m.starting = false
		m.mu.Unlock()
	}()
	if err := m.checkFFmpeg(); err != nil {
		m.fail(err)
		return
	}
	mons, err := resolveMonitors()
	if err != nil {
		m.fail(err)
		return
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	for _, mon := range mons {
		args = append(args, "-f", "pulse", "-i", mon)
	}
	if len(mons) > 1 {
		args = append(args, "-filter_complex", mixFilter(len(mons)))
	}
	args = append(args,
		"-vn", "-ac", "2", "-ar", "44100",
		"-c:a", "libmp3lame", "-b:a", "96k",
		"-id3v2_version", "0", "-write_xing", "0",
		"-flush_packets", "1", "-f", "mp3", "pipe:1",
	)

	cmd := exec.Command(m.ffPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.fail(fmt.Errorf("无法读取 ffmpeg 输出: %w", err))
		return
	}
	eb := &tailBuffer{max: 1024}
	cmd.Stderr = eb
	if err := cmd.Start(); err != nil {
		m.fail(fmt.Errorf("启动 ffmpeg 失败: %w", err))
		return
	}

	src := strings.Join(mons, " + ")
	m.mu.Lock()
	stopNow := m.shouldStopLocked()
	if stopNow {
		// 启动期间刚好被停止/关闭共享：稍后直接结束本次启动的进程
		m.killed = true
	} else {
		m.cmd = cmd
		m.killed = false
		m.lastErr = ""
		m.source = src
	}
	m.mu.Unlock()
	if stopNow {
		killProcess(cmd)
	} else {
		log.Printf("声音采集已启动: %s", src)
	}
	go m.readLoop(cmd, stdout, eb)
}

func (m *Manager) shouldStopLocked() bool {
	cfg := conf.Get()
	return !cfg.Audio || m.hub.State() != capture.StateRunning || len(m.subs) == 0
}

func (m *Manager) readLoop(cmd *exec.Cmd, r io.Reader, eb *tailBuffer) {
	buf := make([]byte, chunkSize)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			m.broadcast(chunk)
		}
		if err != nil {
			break
		}
	}
	werr := cmd.Wait()

	m.mu.Lock()
	self := m.cmd == cmd
	killed := m.killed
	var errText string
	if self {
		m.cmd = nil
		if !killed {
			errText = strings.TrimSpace(eb.String())
			if errText == "" && werr != nil {
				errText = werr.Error()
			}
			if errText == "" {
				errText = "ffmpeg 已退出"
			}
			m.lastErr = errText
			m.backoffUntil = time.Now().Add(2 * time.Second)
		}
	}
	m.mu.Unlock()

	if self && !killed {
		log.Printf("声音采集进程异常退出: %s（2 秒后重试）", errText)
		m.signal()
	}
}

func (m *Manager) broadcast(chunk []byte) {
	m.mu.Lock()
	for s := range m.subs {
		select {
		case s.ch <- chunk:
		default:
			// 观看端消费太慢：丢弃这一小块，避免拖慢其它观看端
		}
	}
	m.mu.Unlock()
}

func (m *Manager) fail(err error) {
	log.Printf("声音采集不可用: %v", err)
	m.mu.Lock()
	m.lastErr = err.Error()
	m.backoffUntil = time.Now().Add(3 * time.Second)
	m.mu.Unlock()
}

func (m *Manager) stopProcess() {
	m.mu.Lock()
	cmd := m.cmd
	if cmd != nil {
		m.killed = true
		m.cmd = nil
	}
	m.mu.Unlock()
	if cmd != nil {
		killProcess(cmd)
	}
}

func killProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}

// checkFFmpeg 检查 ffmpeg 是否存在且带 libmp3lame 编码器（只检查一次）。
func (m *Manager) checkFFmpeg() error {
	m.ffOnce.Do(func() {
		p, err := exec.LookPath("ffmpeg")
		if err != nil {
			m.ffErr = errors.New("未找到 ffmpeg，无法共享本机声音（请先安装 ffmpeg）")
			return
		}
		m.ffPath = p
		ctx, cancel := contextWithTimeout(ffTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, p, "-hide_banner", "-encoders").Output()
		if err != nil {
			m.ffErr = fmt.Errorf("无法执行 ffmpeg: %v", err)
			return
		}
		if !strings.Contains(string(out), "libmp3lame") {
			m.ffErr = errors.New("当前 ffmpeg 缺少 MP3 编码器（libmp3lame），无法共享本机声音")
		}
	})
	return m.ffErr
}

func (m *Manager) monitorErr() error {
	m.monMu.Lock()
	defer m.monMu.Unlock()
	if time.Since(m.monChecked) < 5*time.Second {
		return m.monCachedErr
	}
	_, err := resolveMonitors()
	m.monChecked = time.Now()
	m.monCachedErr = err
	return err
}

// resolveMonitors 通过 pactl 枚举 PulseAudio 的所有输出设备监听源（*.monitor）。
func resolveMonitors() ([]string, error) {
	ctx, cancel := contextWithTimeout(pactlTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pactl", "list", "short", "sources")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("无法读取系统音频设备（PulseAudio 未运行或缺少 pactl）")
	}
	var mons []string
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimSpace(fields[1])
		if strings.HasSuffix(name, ".monitor") {
			mons = append(mons, name)
		}
	}
	if len(mons) == 0 {
		return nil, errors.New("未找到系统声音监听源（没有可用的声音输出设备）")
	}
	if len(mons) > maxMonitors {
		mons = mons[:maxMonitors]
	}
	return mons, nil
}

// mixFilter 生成把多个监听源合并为一条立体声音轨的滤镜：
// 各输入先统一为立体声，再用 amerge 合并后左右声道分别相加。
func mixFilter(n int) string {
	var fc strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&fc, "[%d:a]aformat=channel_layouts=stereo[a%d];", i, i)
	}
	for i := 0; i < n; i++ {
		fmt.Fprintf(&fc, "[a%d]", i)
	}
	var left, right []string
	for i := 0; i < n; i++ {
		left = append(left, fmt.Sprintf("c%d", 2*i))
		right = append(right, fmt.Sprintf("c%d", 2*i+1))
	}
	fmt.Fprintf(&fc, "amerge=inputs=%d,pan=stereo|c0=%s|c1=%s", n, strings.Join(left, "+"), strings.Join(right, "+"))
	return fc.String()
}

// tailBuffer 只保留最后 max 字节，用来记录子进程的 stderr 错误信息。
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}
