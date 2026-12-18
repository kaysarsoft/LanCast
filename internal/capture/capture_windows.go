//go:build windows

package capture

// Windows 抓屏实现：纯 Go 通过 syscall 调用 GDI32/User32，不需要 cgo / C 编译器。
//
//   - Grab()：BitBlt 桌面 DC 到 32bpp 顶朝下 DIB（像素布局 BGRX，与 Linux X11 实现一致），
//     若配置开启「鼠标指针」则在帧上 DrawIconEx 叠加当前光标
//   - GrabWindow()：PrintWindow(PW_RENDERFULLCONTENT) 抓取指定程序窗口，失败/最小化时返回 false，
//     由上层自动回退整屏
//   - ListWindows()：EnumWindows 枚举可见、有标题、尺寸合理的顶层窗口

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"lancast/internal/conf"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procPrintWindow              = user32.NewProc("PrintWindow")
	procGetCursorInfo            = user32.NewProc("GetCursorInfo")
	procDrawIconEx               = user32.NewProc("DrawIconEx")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procGdiFlush           = gdi32.NewProc("GdiFlush")
)

const (
	smCXScreen = 0
	smCYScreen = 1

	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000

	gwCursorShowing = 1
	diNormal        = 3

	pwRenderFullContent = 2
)

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type rect struct {
	left, top, right, bottom int32
}

type cursorInfo struct {
	cbSize    uint32
	flags     uint32
	hCursor   uintptr
	ptScreenX int32
	ptScreenY int32
}

// dibSurface 是一块与屏幕兼容的 32bpp 顶朝下 DIB 画布（可反复复用）。
type dibSurface struct {
	hdc     uintptr
	hbitmap uintptr
	old     uintptr
	bits    unsafe.Pointer
	w, h    int
}

func newDIBSurface(w, h int) (*dibSurface, error) {
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("GetDC 失败")
	}
	defer procReleaseDC.Call(0, screenDC)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, errors.New("CreateCompatibleDC 失败")
	}
	bi := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(w),
		biHeight:      -int32(h), // 负数 = 顶朝下存储
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}
	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		procDeleteDC.Call(memDC)
		return nil, errors.New("CreateDIBSection 失败")
	}
	old, _, _ := procSelectObject.Call(memDC, hbmp)
	return &dibSurface{hdc: memDC, hbitmap: hbmp, old: old, bits: bits, w: w, h: h}, nil
}

func (s *dibSurface) free() {
	if s == nil {
		return
	}
	if s.hdc != 0 {
		if s.old != 0 {
			procSelectObject.Call(s.hdc, s.old)
		}
		procDeleteDC.Call(s.hdc)
		s.hdc = 0
	}
	if s.hbitmap != 0 {
		procDeleteObject.Call(s.hbitmap)
		s.hbitmap = 0
	}
	s.bits = nil
}

// Capture 是 Windows 上的抓屏器（非线程安全，只在抓屏协程里使用）。
type Capture struct {
	W, H    int
	surf    *dibSurface // 整屏抓取复用的 DIB 画布
	winSurf *dibSurface // 指定窗口抓取复用的 DIB 画布（尺寸随窗口变化时重建）
	buf     []byte
}

// enableDPIAwareness 让进程按物理像素工作（高 DPI 缩放下抓屏/鼠标坐标才准确）。
func enableDPIAwareness() {
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
		p.Call(^uintptr(3))
		return
	}
	if p := user32.NewProc("SetProcessDPIAware"); p.Find() == nil {
		p.Call()
	}
}

// OpenCapture 初始化 Windows 抓屏器（display 参数在 Windows 上忽略）。
func OpenCapture(display string) (*Capture, error) {
	_ = display
	enableDPIAwareness()
	w, _, _ := procGetSystemMetrics.Call(smCXScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYScreen)
	if int32(w) <= 0 || int32(h) <= 0 {
		return nil, errors.New("读取屏幕尺寸失败")
	}
	c := &Capture{W: int(int32(w)), H: int(int32(h))}
	if _, err := c.surface(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Capture) surface() (*dibSurface, error) {
	if c.surf != nil && c.surf.w == c.W && c.surf.h == c.H {
		return c.surf, nil
	}
	if c.surf != nil {
		c.surf.free()
		c.surf = nil
	}
	s, err := newDIBSurface(c.W, c.H)
	if err != nil {
		return nil, err
	}
	c.surf = s
	return s, nil
}

// drawCursor 把当前鼠标指针画到画布上（仅整屏抓取时调用）。
func drawCursor(hdc uintptr) {
	ci := cursorInfo{cbSize: uint32(unsafe.Sizeof(cursorInfo{}))}
	r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if r == 0 || ci.flags&gwCursorShowing == 0 || ci.hCursor == 0 {
		return
	}
	procDrawIconEx.Call(hdc, uintptr(ci.ptScreenX), uintptr(ci.ptScreenY), ci.hCursor, 0, 0, 0, 0, diNormal)
}

// Grab 抓取一帧整屏画面（像素布局 BGRX，bpl = 宽 * 4）。
func (c *Capture) Grab() (data []byte, bpl int, ok bool) {
	s, err := c.surface()
	if err != nil {
		return nil, 0, false
	}
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, 0, false
	}
	r, _, _ := procBitBlt.Call(s.hdc, 0, 0, uintptr(c.W), uintptr(c.H), screenDC, 0, 0, srcCopy|captureBlt)
	procReleaseDC.Call(0, screenDC)
	if r == 0 {
		return nil, 0, false
	}
	if conf.Get().Cursor {
		drawCursor(s.hdc)
	}
	// GDI 绘图可能被批处理：读取 DIB 内存前必须 GdiFlush，否则会读到上一帧/半更新帧（画面重复或滞后）
	procGdiFlush.Call()
	n := c.W * 4 * c.H
	if cap(c.buf) < n {
		c.buf = make([]byte, n)
	}
	c.buf = c.buf[:n]
	copy(c.buf, unsafe.Slice((*byte)(s.bits), n))
	return c.buf, c.W * 4, true
}

// GrabWindow 抓取指定窗口的内容；窗口最小化/隐藏或抓取失败时返回 false，由上层回退整屏抓取。
func (c *Capture) GrabWindow(id uint64) (data []byte, bpl, w, h, wx, wy int, ok bool) {
	hwnd := uintptr(id)
	if hwnd == 0 {
		return nil, 0, 0, 0, 0, 0, false
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return nil, 0, 0, 0, 0, 0, false
	}
	if v, _, _ := procIsIconic.Call(hwnd); v != 0 {
		return nil, 0, 0, 0, 0, 0, false
	}
	var rc rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return nil, 0, 0, 0, 0, 0, false
	}
	w, h = int(rc.right-rc.left), int(rc.bottom-rc.top)
	if w < 1 || h < 1 || w > 8192 || h > 8192 {
		return nil, 0, 0, 0, 0, 0, false
	}
	// 复用窗口画布：窗口尺寸不变时不再每帧 CreateDIBSection/DeleteObject
	s := c.winSurf
	if s == nil || s.w != w || s.h != h {
		if s != nil {
			s.free()
			c.winSurf = nil
		}
		ns, err := newDIBSurface(w, h)
		if err != nil {
			return nil, 0, 0, 0, 0, 0, false
		}
		c.winSurf = ns
		s = ns
	}
	r, _, _ := procPrintWindow.Call(hwnd, s.hdc, pwRenderFullContent)
	if r == 0 {
		if r, _, _ = procPrintWindow.Call(hwnd, s.hdc, 0); r == 0 {
			return nil, 0, 0, 0, 0, 0, false
		}
	}
	// PrintWindow 同样可能被 GDI 批处理，拷贝像素前刷新
	procGdiFlush.Call()
	n := w * 4 * h
	if cap(c.buf) < n {
		c.buf = make([]byte, n)
	}
	c.buf = c.buf[:n]
	copy(c.buf, unsafe.Slice((*byte)(s.bits), n))
	return c.buf, w * 4, w, h, int(rc.left), int(rc.top), true
}

// Cursor 在 Windows 实现中由 Grab 直接绘制到画面上，这里返回 nil。
func (c *Capture) Cursor() *Cursor { return nil }

var (
	enumMu  sync.Mutex
	enumOut []WindowInfo
	enumCB  = syscall.NewCallback(enumWindowsProc)
)

func enumWindowsProc(hwnd, lparam uintptr) uintptr {
	_ = lparam
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return 1
	}
	tl, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if int32(tl) <= 0 {
		return 1
	}
	var rc rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return 1
	}
	w, h := int(rc.right-rc.left), int(rc.bottom-rc.top)
	if w < 160 || h < 100 {
		return 1
	}
	tbuf := make([]uint16, int(int32(tl))+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&tbuf[0])), uintptr(len(tbuf)))
	title := syscall.UTF16ToString(tbuf)
	cbuf := make([]uint16, 256)
	procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cbuf[0])), uintptr(len(cbuf)))
	className := syscall.UTF16ToString(cbuf)
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	enumOut = append(enumOut, WindowInfo{
		ID:     fmt.Sprintf("0x%x", hwnd),
		Title:  title,
		Class:  className,
		PID:    uint64(pid),
		X:      int(rc.left),
		Y:      int(rc.top),
		Width:  w,
		Height: h,
	})
	return 1
}

// ListWindows 枚举当前可投屏的顶层窗口（display 参数在 Windows 上忽略）。
func ListWindows(display string) ([]WindowInfo, error) {
	_ = display
	enumMu.Lock()
	defer enumMu.Unlock()
	enumOut = make([]WindowInfo, 0, 32)
	r, _, err := procEnumWindows.Call(enumCB, 0)
	if r == 0 {
		return nil, fmt.Errorf("枚举窗口失败: %v", err)
	}
	out := make([]WindowInfo, len(enumOut))
	copy(out, enumOut)
	return out, nil
}
