//go:build windows

// Windows 控制台初始化：关闭控制台「快速编辑模式」。
// 否则用户不小心点到控制台窗口进入选择状态时，所有向控制台写日志的请求会被阻塞，
// 表现为后台偶发失去响应；关闭后点击窗口不再冻结输出。

package platform

import (
	"syscall"
	"unsafe"
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetStdHandle   = kernel32.NewProc("GetStdHandle")
	procGetConsoleMode = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

const (
	stdInputHandle      = uintptr(0xFFFFFFF6) // (DWORD)-10
	enableInsertMode    = 0x0020
	enableQuickEditMode = 0x0040
	enableExtendedFlags = 0x0080
)

// DisableConsoleQuickEdit 关闭当前进程控制台的快速编辑与插入模式（无控制台或失败时静默忽略）。
func DisableConsoleQuickEdit() {
	h, _, _ := procGetStdHandle.Call(stdInputHandle)
	if h == 0 || h == ^uintptr(0) {
		return
	}
	var mode uint32
	if r, _, _ := procGetConsoleMode.Call(h, uintptr(unsafe.Pointer(&mode))); r == 0 {
		return
	}
	mode &^= enableInsertMode | enableQuickEditMode
	mode |= enableExtendedFlags
	procSetConsoleMode.Call(h, uintptr(mode))
}
