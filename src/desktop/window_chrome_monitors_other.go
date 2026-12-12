//go:build !windows

package main

// 非 Windows 没有逐显示器的坐标查询（Wails 的 Screen 也不带坐标），
// 按「没有显示器信息」处理：clampWindowRect 原样放行，位置由系统自行处理。

func windowMonitorWorkAreas() []windowRect { return nil }
