// Package capture 负责屏幕/窗口抓取、缩放渲染与 JPEG 编码。
//
// 多端（多操作系统）实现按构建标签拆分：
//   - Linux cgo：capture_x11.go（//go:build linux && cgo，cgo + X11/XWayland，支持指定窗口与 XFixes 指针）
//   - Linux 无 cgo：capture_linux.go（//go:build linux && !cgo，可编译的降级占位实现）
//   - Windows：capture_windows.go（//go:build windows，纯 Go syscall 调用 GDI32/User32，无 cgo）
//   - 其它平台：capture_stub.go（//go:build !windows && !linux，可编译，抓屏返回不可用）
//
// 本文件没有构建标签：Cursor / WindowInfo 等公共类型在所有平台与 CGO 组合下都可用。
package capture

import (
	"strconv"
	"strings"
)

// Cursor 表示某一时刻的鼠标指针（RGBA 像素 + 位置）。
type Cursor struct {
	X, Y       int // 指针热点在屏幕上的坐标
	W, H       int // 指针图像尺寸
	HotX, HotY int // 热点在图像内的偏移
	Serial     uint64
	RGBA       []byte
}

// WindowInfo 描述一个可选的投屏窗口（JSON 给后台选择用）。
type WindowInfo struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Class  string `json:"class,omitempty"`
	PID    uint64 `json:"pid,omitempty"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ParseWindowID 解析配置里的窗口 ID（支持 "0x..." 十六进制和十进制）。
func ParseWindowID(s string) (uint64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return v, true
}
