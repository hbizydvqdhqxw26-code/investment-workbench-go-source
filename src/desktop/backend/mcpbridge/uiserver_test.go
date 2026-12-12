package mcpbridge

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// 界面 MCP 只有一个工具；桌面没开（或非 Windows）时调用给 isError 与 ErrDesktopUnavailable，服务不退出。
func TestUIServerSurfaceAndDesktopUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", t.TempDir()) // Windows 上指向空目录：没有桌面发布的管道凭据
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := newUIServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "ui-surface-test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "guanlan_ui_execute" || list.Tools[0].Annotations == nil {
		t.Fatalf("tools = %+v, %v", list, err)
	}
	for range 2 {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "guanlan_ui_execute", Arguments: map[string]any{"commandId": "stock.openContext"}})
		if err != nil || !res.IsError || len(res.Content) != 1 {
			t.Fatalf("call = %+v, %v", res, err)
		}
		text, _ := res.Content[0].(*mcp.TextContent)
		if text == nil || !strings.Contains(text.Text, ErrDesktopUnavailable.Error()) {
			t.Fatalf("desktop-unavailable text = %+v", res.Content[0])
		}
	}
	// 缺 commandId 由 SDK 按 InputSchema 拦截，不进入桌面调用。
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "guanlan_ui_execute", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatalf("missing commandId must be rejected by the input schema: %+v", res)
	} else if err == nil && strings.Contains(res.Content[0].(*mcp.TextContent).Text, ErrDesktopUnavailable.Error()) {
		t.Fatal("missing commandId reached the desktop call")
	}
}
