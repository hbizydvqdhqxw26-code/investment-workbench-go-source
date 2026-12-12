//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	log "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
)

func startDailyUpdate(ctx context.Context) {
	root := os.Getenv("GUANLAN_PROJECT_ROOT")
	if root == "" {
		root = `D:/workspace/projects/2026-11_guanlan`
	}
	script := filepath.Join(root, "src", "research", "Invoke-DailyUpdate.ps1")
	if _, err := os.Stat(script); err != nil {
		return
	}
	go func() {
		cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if output, err := cmd.CombinedOutput(); err != nil {
			log.SugaredLogger.Warnf("历史日更启动补跑失败：%v；输出已保留在日更目录", err)
		} else {
			log.SugaredLogger.Infof("历史日更启动补跑：%s", output)
		}
	}()
}
