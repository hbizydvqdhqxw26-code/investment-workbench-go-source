//go:build !windows
// +build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// processAlive 报告 pid 对应的进程是否仍在运行：信号 0 只做存在性探测，
// ESRCH = 已退出；EPERM = 进程存在但属于别的用户，按存活处理。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
