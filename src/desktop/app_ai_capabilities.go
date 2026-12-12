package main

import (
	"context"

	"go-stock/backend/apppath"
	"go-stock/backend/chat"
)

func (a *App) GetAgentCapabilities() chat.AgentCapabilities {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	result := chat.ReadAgentCapabilities(ctx, apppath.File("ai-agent.json"))
	tools, err := chat.BuiltinTools(ctx)
	if err != nil {
		// 内置工具读不出来不该拖垮整个能力页：把原因写进 error，技能/外部 MCP 照常显示
		reason := "读取内置行情工具：" + err.Error()
		if result.Error == "" {
			result.Error = reason
		} else {
			result.Error += "；" + reason
		}
		return result
	}
	result.BuiltinTools = tools
	return result
}

func (a *App) InspectAgentMCP(name string) (chat.AgentMCPInspection, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return chat.InspectConfiguredMCP(ctx, apppath.File("ai-agent.json"), name)
}

func (a *App) OpenAgentResource(kind string, index int) error {
	path, err := chat.PrepareAgentResource(apppath.File("ai-agent.json"), kind, index)
	if err != nil {
		return err
	}
	return openAgentResource(path)
}
