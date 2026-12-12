package mcpbridge

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UIServerArg 桌面可执行文件以这个唯一参数启动时，只在 stdio 上提供界面 MCP（guanlan_ui_execute），
// 不起窗口、不开库、不写日志文件。取数工具由独立的 guanlan-data mcp 提供，两者是两个 MCP 服务。
const UIServerArg = "--mcp-ui"

type uiInput struct {
	CommandID string          `json:"commandId"`
	Params    json.RawMessage `json:"params,omitempty"`
}

// ServeUI 在 stdio 上运行界面 MCP，直到客户端断开或 ctx 结束。每次调用经命名管道转给正在运行的观澜桌面；
// 桌面没开时返回 ErrDesktopUnavailable（isError），服务本身不退出。
func ServeUI(ctx context.Context) error {
	return newUIServer().Run(ctx, &mcp.StdioTransport{})
}

func newUIServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "guanlan-desktop-ui", Title: "Guanlan Desktop UI", Version: "1.0.0"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	mcp.AddTool(server, &mcp.Tool{
		Name:  "guanlan_ui_execute",
		Title: "Execute Guanlan Desktop UI Command",
		// 会改变桌面界面状态；破坏性命令已被白名单排除，需确认的命令由桌面二次确认。
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), IdempotentHint: false, OpenWorldHint: new(false)},
		Description: "Invoke a Guanlan desktop command enabled by the running application, " +
			"such as stock.openContext. Parameters depend on the command. Guanlan applies " +
			"its own validation and user confirmation. This tool requires a running desktop.",
		InputSchema: map[string]any{
			"type":                 "object",
			"required":             []string{"commandId"},
			"additionalProperties": false,
			"properties": map[string]any{
				"commandId": map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"params":    map[string]any{"type": "object"},
			},
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input uiInput) (*mcp.CallToolResult, any, error) {
		result, err := CallDesktopUI(ctx, input.CommandID, input.Params)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(result)}}}, nil, nil
	})
	return server
}
