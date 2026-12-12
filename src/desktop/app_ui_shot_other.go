//go:build !windows

package main

import "errors"

// 一键报问题的窗口截图只有 Windows 实现（Win32 PrintWindow）。
// 其它平台不阻断上报：JSON 照写，包里记 screenshot_error。
func captureAppWindowPNG() ([]byte, error) {
	return nil, errors.New("当前平台不支持窗口截图（只有 Windows 实现）")
}
