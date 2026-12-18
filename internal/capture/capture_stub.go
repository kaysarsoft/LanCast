//go:build !windows && !linux

// 其它非 Windows/Linux 平台的占位实现（Linux 的降级实现见 capture_linux.go）。
// Cursor 结构体定义在无构建标签的 cursor.go 中，所有平台都能找到。

package capture

import "errors"

var errCaptureUnsupported = errors.New("当前平台不支持抓屏：Linux 需要启用 cgo 并安装 X11 开发库（libx11-dev），Windows 可直接支持")

// Capture 是占位实现：保持 API 一致使项目能编译，实际抓屏不可用。
type Capture struct{ W, H int }

// OpenCapture 在不支持的平台上返回错误。
func OpenCapture(display string) (*Capture, error) {
	_ = display
	return nil, errCaptureUnsupported
}

func (c *Capture) Grab() (data []byte, bpl int, ok bool) { return nil, 0, false }

func (c *Capture) GrabWindow(id uint64) (data []byte, bpl, w, h, wx, wy int, ok bool) {
	return nil, 0, 0, 0, 0, 0, false
}

func (c *Capture) Cursor() *Cursor { return nil }

// ListWindows 在不支持的平台上返回错误。
func ListWindows(display string) ([]WindowInfo, error) {
	_ = display
	return nil, errCaptureUnsupported
}
