//go:build !windows

package main

import (
	"go-stock/backend/acpclient"
)

func (a *App) stopDesktopMCPBridge() {}

func desktopMCPLaunchMap() map[string]acpclient.MCPLaunchConfig {
	return nil
}
