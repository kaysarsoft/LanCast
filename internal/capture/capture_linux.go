//go:build linux && !cgo

// Linux 未启用 cgo 时的降级抓屏实现：保持 API 一致使项目能编译、能启动 HTTP 服务，
// 但实际抓屏返回不可用。需要真正抓屏请使用启用 cgo 的构建（见 capture_x11.go）。
// Cursor 结构体定义在无构建标签的 cursor.go 中，因此本构建组合也能找到 Cursor。

package capture

import "errors"

var errCaptureUnsupported = errors.New("当前 Linux 构建未启用 cgo：无法抓屏，请使用启用 CGO 并安装 libx11-dev 的构建（或改用 Windows 构建）")

// Capture 是占位实现：保持 API 一致使项目能编译，实际抓屏不可用。
type Capture struct{ W, H int }

// OpenCapture 在未启用 cgo 的 Linux 构建上返回错误。
func OpenCapture(display string) (*Capture, error) {
	_ = display
	return nil, errCaptureUnsupported
}

func (c *Capture) Grab() (data []byte, bpl int, ok bool) { return nil, 0, false }

func (c *Capture) GrabWindow(id uint64) (data []byte, bpl, w, h, wx, wy int, ok bool) {
	return nil, 0, 0, 0, 0, 0, false
}

func (c *Capture) Cursor() *Cursor { return nil }

// ListWindows 在未启用 cgo 的 Linux 构建上返回错误。
func ListWindows(display string) ([]WindowInfo, error) {
	_ = display
	return nil, errCaptureUnsupported
}
