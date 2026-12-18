//go:build !windows

package platform

// DisableConsoleQuickEdit 在非 Windows 平台为空操作。
func DisableConsoleQuickEdit() {}
