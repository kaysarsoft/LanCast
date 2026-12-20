package conf

// 运行配置与命令行参数。

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
)

// Config 是程序的运行配置（内存结构）。
//
// 持久化位置：SQLite 数据库（internal/db + internal/op）
//
//	settings 表：listen / display / fps / width / quality / cursor / token
//	admins   表：AdminUser / AdminPassSalt / AdminPassHash（只存密码哈希）
//
// 注意：listen / display 只在启动时生效（改了需要重启进程），其余项保存后立即生效。
type Config struct {
	Listen  string `json:"listen"`  // 监听地址，如 0.0.0.0:5678
	Display string `json:"display"` // X 显示名，如 :0
	FPS     int    `json:"fps"`     // 目标帧率上限 1-60
	Width   int    `json:"width"`   // 输出画面宽度，0 = 原始分辨率
	Quality int    `json:"quality"` // JPEG 质量 1-100
	Cursor  bool   `json:"cursor"`  // 是否叠加鼠标指针
	Audio   bool   `json:"audio"`   // 是否共享本机系统声音
	Token   string `json:"token"`   // 访问码，空字符串 = 不需要访问码

	// 投屏来源：screen = 整屏；window = 指定的某个程序窗口（WindowID 为 X11 窗口 ID，如 "0x4e00004"）
	SourceMode string `json:"source_mode"`
	WindowID   string `json:"window_id"`

	// 后台管理账号（只保存 PBKDF2-SHA256 哈希，不存明文密码）
	AdminUser     string `json:"admin_user"`
	AdminPassSalt string `json:"admin_pass_salt"` // 十六进制随机盐
	AdminPassHash string `json:"admin_pass_hash"` // 十六进制派生密钥
}

// DefaultConfig 返回默认配置。
func DefaultConfig() Config {
	disp := os.Getenv("DISPLAY")
	if disp == "" {
		disp = ":0"
	}
	return Config{
		Listen:     "0.0.0.0:5678",
		Display:    disp,
		FPS:        20,   // 默认 20fps（抓屏与编码并行后 1080P 可轻松达到，交互延迟更低）
		Width:      1920, // 默认 1080p 输出（不低于源分辨率时保持原尺寸）
		Quality:    95,   // 默认接近无损的 JPEG 画质，避免 1080p 画面发糊（范围 1-100）
		Cursor:     true,
		Audio:      true,
		Token:      "",
		SourceMode: "screen",
		WindowID:   "",
	}
}

// Normalize 把越界的值收敛到合法范围。
func (c *Config) Normalize() {
	if strings.TrimSpace(c.Listen) == "" {
		c.Listen = "0.0.0.0:5678"
	}
	if strings.TrimSpace(c.Display) == "" {
		c.Display = ":0"
	}
	if c.FPS < 1 {
		c.FPS = 1
	}
	if c.FPS > 60 {
		c.FPS = 60
	}
	if c.Width < 0 || (c.Width > 0 && c.Width < 160) {
		c.Width = 0
	}
	if c.Quality < 1 {
		c.Quality = 1
	}
	if c.Quality > 100 {
		c.Quality = 100
	}
	c.Token = strings.TrimSpace(c.Token)
	if len(c.Token) > 32 {
		c.Token = c.Token[:32]
	}
	c.SourceMode = strings.ToLower(strings.TrimSpace(c.SourceMode))
	if c.SourceMode != "window" {
		c.SourceMode = "screen"
	}
	c.WindowID = strings.TrimSpace(c.WindowID)
	if c.SourceMode == "window" && c.WindowID == "" {
		c.SourceMode = "screen" // 数据不完整时回退整屏
	}
}

// OutDims 根据源屏幕尺寸与配置的输出宽度计算实际输出尺寸（保持宽高比，高度取偶数）。
func OutDims(cfg Config, sw, sh int) (int, int) {
	w := cfg.Width
	if w <= 0 || w >= sw {
		return sw, sh
	}
	h := int(math.Round(float64(sh)*float64(w)/float64(sw)/2.0)) * 2
	if h < 2 {
		h = 2
	}
	return w, h
}

// ParseLegacyConfig 读取旧版 config.json（仅首次建库时导入用）。
// 文件不存在时返回默认配置。
func ParseLegacyConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			if err := json.Unmarshal(data, &cfg); err != nil {
				return cfg, fmt.Errorf("解析旧配置文件 %s 失败: %w", path, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return cfg, err
		}
	}
	cfg.Normalize()
	return cfg, nil
}

// ConfigPatch 是后台保存设置时的请求体，字段都可省略（只改传了的字段）。
type ConfigPatch struct {
	FPS               *int    `json:"fps"`
	Width             *int    `json:"width"`
	Quality           *int    `json:"quality"`
	Cursor            *bool   `json:"cursor"`
	Audio             *bool   `json:"audio"`
	Token             *string `json:"token"`
	AccessCode        *string `json:"access_code"`         // 访问码内容（空字符串表示不使用访问码）
	AccessCodeEnabled *bool   `json:"access_code_enabled"` // 是否启用访问码
	Listen            *string `json:"listen"`
	Display           *string `json:"display"`
	SourceMode        *string `json:"source_mode"` // "screen" 全屏 / "window" 指定窗口
	WindowID          *string `json:"window_id"`   // 指定窗口时的 X11 窗口 ID（十六进制字符串）
}

// ErrListenRestart / ErrDisplayRestart 表示需要重启才生效的字段被试图在线修改。
var (
	ErrListenRestart  = errors.New("listen 修改后需要重启进程才生效，请重启后再改")
	ErrDisplayRestart = errors.New("display 修改后需要重启进程才生效，请重启后再改")
)

// ApplyPatch 把 patch 合并到 old 并校验，返回新配置（不落库）。
func ApplyPatch(old Config, p ConfigPatch) (Config, error) {
	next := old
	if p.Listen != nil && strings.TrimSpace(*p.Listen) != old.Listen {
		return old, ErrListenRestart
	}
	if p.Display != nil && strings.TrimSpace(*p.Display) != old.Display {
		return old, ErrDisplayRestart
	}
	if p.FPS != nil {
		next.FPS = *p.FPS
	}
	if p.Width != nil {
		next.Width = *p.Width
	}
	if p.Quality != nil {
		next.Quality = *p.Quality
	}
	if p.Cursor != nil {
		next.Cursor = *p.Cursor
	}
	if p.Audio != nil {
		next.Audio = *p.Audio
	}
	// 访问码：内部统一用 Token 字段表示，Token 为空 = 不启用访问码。
	if p.Token != nil {
		next.Token = strings.TrimSpace(*p.Token)
	}
	if p.AccessCode != nil {
		code := strings.TrimSpace(*p.AccessCode)
		if strings.ContainsAny(code, " \t\r\n") || len(code) > 32 {
			return old, errors.New("访问码需为 1~32 个字符且不能包含空白")
		}
		next.Token = code
	}
	if p.AccessCodeEnabled != nil {
		if *p.AccessCodeEnabled {
			if next.Token == "" {
				next.Token = GenerateToken() // 开启但没填访问码：自动生成随机 6 位
			}
		} else {
			next.Token = ""
		}
	}
	if p.SourceMode != nil {
		m := strings.ToLower(strings.TrimSpace(*p.SourceMode))
		if m == "full" {
			m = "screen"
		}
		if m != "screen" && m != "window" {
			return old, errors.New("source_mode 仅支持 screen（全屏）或 window（指定窗口）")
		}
		next.SourceMode = m
	}
	if p.WindowID != nil {
		next.WindowID = strings.TrimSpace(*p.WindowID)
	}
	if next.SourceMode == "window" && next.WindowID == "" {
		return old, errors.New("选择指定窗口投屏时必须提供 window_id")
	}
	next.Normalize()
	return next, nil
}

// ---------------------------- 运行时配置缓存（并发安全） ----------------------------

var (
	runtimeMu   sync.RWMutex
	runtimeCfg  Config
	runtimePath string
)

// SetRuntime 设置全局运行时配置与数据库路径。
func SetRuntime(cfg Config, dbPath string) {
	cfg.Normalize()
	runtimeMu.Lock()
	runtimeCfg = cfg
	runtimePath = dbPath
	runtimeMu.Unlock()
}

// Get 读取当前生效配置（返回副本）。
func Get() Config {
	runtimeMu.RLock()
	defer runtimeMu.RUnlock()
	return runtimeCfg
}

// Set 替换当前生效配置（由 op 层落库后调用）。
func Set(cfg Config) {
	cfg.Normalize()
	runtimeMu.Lock()
	runtimeCfg = cfg
	runtimeMu.Unlock()
}

// DBPath 返回数据库文件路径。
func DBPath() string {
	runtimeMu.RLock()
	defer runtimeMu.RUnlock()
	return runtimePath
}

// ---------------------------- 命令行覆盖（本次运行生效，不回写数据库） ----------------------------

// CLIOverrides 记录命令行显式传入的参数（nil 表示未传）。
type CLIOverrides struct {
	Listen  *string
	Display *string
	Token   *string
	Port    *int
	FPS     *int
	Width   *int
	Quality *int
	Cursor  *bool
	NoAuth  *bool
}

// CLIOptions 是启动服务所需的参数。
type CLIOptions struct {
	LegacyConfigPath string // 旧版 config.json（仅首次建库导入）
	DBPath           string // SQLite 数据库路径
	Overrides        CLIOverrides
}

// Apply 把命令行覆盖应用到配置上（只改内存，不落库）。
func (o CLIOverrides) Apply(cfg Config) Config {
	if o.Listen != nil {
		cfg.Listen = *o.Listen
	}
	if o.Port != nil && *o.Port > 0 {
		cfg.Listen = fmt.Sprintf("0.0.0.0:%d", *o.Port)
	}
	if o.Display != nil {
		cfg.Display = *o.Display
	}
	if o.FPS != nil {
		cfg.FPS = *o.FPS
	}
	if o.Width != nil {
		cfg.Width = *o.Width
	}
	if o.Quality != nil {
		cfg.Quality = *o.Quality
	}
	if o.Cursor != nil {
		cfg.Cursor = *o.Cursor
	}
	if o.Token != nil {
		cfg.Token = *o.Token
	}
	if o.NoAuth != nil && *o.NoAuth {
		cfg.Token = ""
	}
	cfg.Normalize()
	return cfg
}
