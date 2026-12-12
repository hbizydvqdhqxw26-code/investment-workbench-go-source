//go:build windows

package main

// 显示器工作区查询：Wails v2.15 的 runtime.Screen 只有尺寸、没有坐标（internal/frontend.Screen），
// 判「保存的位置是否还落在现存显示器里」只能问系统。这里只调 user32 的信息查询 API，
// 不接管任何窗口消息——拖动/缩放/贴靠仍由 Wails 的 HTCAPTION/HTxxx 处理。

import (
	"syscall"
	"unsafe"
)

var (
	windowChromeUser32           = syscall.NewLazyDLL("user32.dll")
	procWindowChromeEnumMonitors = windowChromeUser32.NewProc("EnumDisplayMonitors")
	procWindowChromeMonitorInfoW = windowChromeUser32.NewProc("GetMonitorInfoW")
)

// monitorInfoWorkAreaOffset 是 MONITORINFO.rcWork 的字节偏移：
// cbSize(4) + rcMonitor(16) = 20；结构总长 4+16+16+4 = 40。
const (
	monitorInfoSize           = 40
	monitorInfoWorkAreaOffset = 20
)

// windowMonitorWorkAreas 返回各显示器工作区（去掉任务栏后的可用区域）的绝对坐标；
// 查询失败返回空切片，调用方按「没有显示器信息」原样放行。
func windowMonitorWorkAreas() []windowRect {
	var out []windowRect
	cb := syscall.NewCallback(func(hmon uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		mi := make([]byte, monitorInfoSize)
		*(*uint32)(unsafe.Pointer(&mi[0])) = monitorInfoSize
		if ret, _, _ := procWindowChromeMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi[0]))); ret == 0 {
			return 1 // 继续枚举
		}
		left := *(*int32)(unsafe.Pointer(&mi[monitorInfoWorkAreaOffset]))
		top := *(*int32)(unsafe.Pointer(&mi[monitorInfoWorkAreaOffset+4]))
		right := *(*int32)(unsafe.Pointer(&mi[monitorInfoWorkAreaOffset+8]))
		bottom := *(*int32)(unsafe.Pointer(&mi[monitorInfoWorkAreaOffset+12]))
		if right > left && bottom > top {
			out = append(out, windowRect{
				X:      int(left),
				Y:      int(top),
				Width:  int(right - left),
				Height: int(bottom - top),
			})
		}
		return 1
	})
	procWindowChromeEnumMonitors.Call(0, 0, cb, 0)
	return out
}
