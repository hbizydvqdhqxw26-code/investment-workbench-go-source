//go:build windows

package main

import (
	"context"
	"slices"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/acpclient"
	"go-stock/backend/mcpbridge"
)

func (a *App) startDesktopMCPBridge(ctx context.Context, executable string) {
	desktopMCPBridge.mu.Lock()
	desktopMCPBridge.executable = executable
	err := desktopMCPExecutableError(executable)
	if err != nil {
		desktopMCPBridge.running = false
		desktopMCPBridge.lastErr = err.Error()
	}
	desktopMCPBridge.mu.Unlock()
	if err != nil {
		return
	}
	exec := a.ensureMCPUIExecutor()
	allowed := AllowedDesktopUICommands()

	bridge, err := mcpbridge.Listen(ctx, exec, allowed)
	if err != nil {
		desktopMCPBridge.mu.Lock()
		desktopMCPBridge.running = false
		desktopMCPBridge.lastErr = err.Error()
		desktopMCPBridge.mu.Unlock()
		logger.SugaredLogger.Warnf("启动观澜界面 MCP 管道失败：%v", err)
		return
	}

	launch, err := bridge.PublishLauncher()
	if err != nil {
		_ = bridge.Close()
		desktopMCPBridge.mu.Lock()
		desktopMCPBridge.running = false
		desktopMCPBridge.lastErr = err.Error()
		desktopMCPBridge.mu.Unlock()
		logger.SugaredLogger.Warnf("发布观澜界面 MCP 启动器失败：%v", err)
		return
	}

	desktopMCPBridge.mu.Lock()
	prev := desktopMCPBridge.bridge
	desktopMCPBridge.bridge = bridge
	desktopMCPBridge.running = true
	desktopMCPBridge.command = launch.Command
	desktopMCPBridge.args = slices.Clone(launch.Args)
	desktopMCPBridge.lastErr = ""
	desktopMCPBridge.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}
}

func (a *App) stopDesktopMCPBridge() {
	desktopMCPBridge.mu.Lock()
	bridge := desktopMCPBridge.bridge
	exec := desktopMCPBridge.executor
	desktopMCPBridge.bridge = nil
	desktopMCPBridge.running = false
	desktopMCPBridge.command = ""
	desktopMCPBridge.args = nil
	desktopMCPBridge.mu.Unlock()

	if exec != nil {
		exec.CancelAll(mcpbridge.ErrDesktopUnavailable)
	}
	if bridge != nil {
		_ = bridge.Close()
	}
}

// desktopMCPLaunchMap 给 ACP Agent 两个 MCP 服务：guanlan_data 是独立取数 CLI（guanlan-data mcp，只读、不依赖桌面），
// guanlan_desktop 是界面服务（固定启动器调起本程序的 --mcp-ui，转给运行中的窗口）。界面管道没起来时只给取数服务。
func desktopMCPLaunchMap() map[string]acpclient.MCPLaunchConfig {
	desktopMCPBridge.mu.Lock()
	defer desktopMCPBridge.mu.Unlock()
	if desktopMCPBridge.executable == "" || desktopMCPExecutableError(desktopMCPBridge.executable) != nil {
		return nil
	}
	servers := map[string]acpclient.MCPLaunchConfig{
		"guanlan_data": {Command: desktopMCPBridge.executable, Args: []string{"mcp"}},
	}
	if desktopMCPBridge.running && desktopMCPBridge.command != "" {
		servers["guanlan_desktop"] = acpclient.MCPLaunchConfig{Command: desktopMCPBridge.command, Args: slices.Clone(desktopMCPBridge.args)}
	}
	return servers
}
