//go:build windows
// +build windows

package main

import "golang.org/x/sys/windows"

// stillActive 进程还没退出（GetExitCodeProcess 的 STILL_ACTIVE）。
const stillActive = 259

// processAlive 报告 pid 对应的进程是否仍在运行。
// 打不开句柄（进程不存在或已退出）即视为不存活；拒绝访问说明进程存在、只是权限不够，
// 按存活处理——宁可少报一次 WARN，也不把在跑实例的标记当垃圾。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == stillActive
}
