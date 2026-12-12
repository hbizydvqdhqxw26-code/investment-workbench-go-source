package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability/mcpserver"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectTools(ctx context.Context, source capability.AnomalySource, emit func(Event)) ([]tool.BaseTool, func(), error) {
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := mcpserver.New(source).Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, nil, err
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "guanlan-sidebar", Version: "1.0.0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = server.Close()
		return nil, nil, err
	}
	closeSession := func() {
		closeBoth := func() {
			_ = client.Close()
			_ = server.Close()
		}
		if ctx.Err() != nil {
			// MCP Close waits for in-flight handlers. Shared market fetches may still
			// finish for the workbench cache after the user cancels this turn.
			go closeBoth()
			return
		}
		closeBoth()
	}
	var tools []tool.BaseTool
	for definition, listErr := range client.Tools(ctx, nil) {
		if listErr != nil {
			closeSession()
			return nil, nil, listErr
		}
		params, err := toolSchema(definition)
		if err != nil {
			closeSession()
			return nil, nil, err
		}
		tools = append(tools, &readTool{
			client: client,
			info:   &schema.ToolInfo{Name: definition.Name, Desc: definition.Description, ParamsOneOf: params},
			emit:   emit,
		})
	}
	return tools, closeSession, nil
}

// BuiltinTools 列出进程内行情工具（与 connectTools 同一个 mcpserver，不读 ai-agent.json）。
// 只做目录展示：建一次内存传输、列完即关，不发任何取数请求。
func BuiltinTools(ctx context.Context) ([]AgentCapability, error) {
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := mcpserver.New(capability.AnomalySource{}).Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, err
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "guanlan-catalog", Version: "1.0.0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = server.Close()
		return nil, err
	}
	defer func() {
		_ = client.Close()
		_ = server.Close()
	}()
	out := []AgentCapability{}
	for definition, listErr := range client.Tools(ctx, nil) {
		if listErr != nil {
			return nil, listErr
		}
		out = append(out, AgentCapability{Name: definition.Name, Description: definition.Description})
	}
	return out, nil
}

func toolSchema(definition *mcp.Tool) (*schema.ParamsOneOf, error) {
	encoded, err := json.Marshal(definition.InputSchema)
	if err != nil {
		return nil, err
	}
	var input jsonschema.Schema
	if err := json.Unmarshal(encoded, &input); err != nil {
		return nil, fmt.Errorf("读取 %s 参数定义：%w", definition.Name, err)
	}
	return schema.NewParamsOneOfByJSONSchema(&input), nil
}

type readTool struct {
	client *mcp.ClientSession
	info   *schema.ToolInfo
	emit   func(Event)
}

func (t *readTool) Info(context.Context) (*schema.ToolInfo, error) {
	return t.info, nil
}

func (t *readTool) InvokableRun(ctx context.Context, args string, _ ...tool.Option) (string, error) {
	if args == "" {
		args = "{}"
	}
	event := Event{Type: "tool", Name: t.info.Name, CallID: compose.GetToolCallID(ctx), Args: args, Status: "running"}
	t.emit(event)
	started := time.Now()
	result, err := t.client.CallTool(ctx, &mcp.CallToolParams{Name: t.info.Name, Arguments: json.RawMessage(args)})
	ms := time.Since(started).Milliseconds()
	event.MS = &ms
	if err != nil {
		event.Status, event.Error = "error", err.Error()
		t.emit(event)
		return "", err
	}
	// The MCP server emits the original C06 JSON as text. Reading the text preserves
	// integers that would be rounded by decoding StructuredContent into interface{}.
	var text string
	for _, content := range result.Content {
		if item, ok := content.(*mcp.TextContent); ok {
			if text != "" {
				text += "\n"
			}
			text += item.Text
		}
	}
	var summary struct {
		Status string `json:"status"`
		AsOf   string `json:"as_of"`
	}
	// unavailable 的 C06 包带 isError=true，正文仍是完整包：按包内 status 记录，结果与引用照常保留。
	// 只有 SDK 前置入参拦截等非 C06 文本才记为 error。
	packetError := result.IsError && json.Unmarshal([]byte(text), &summary) == nil && summary.Status != ""
	if result.IsError && !packetError {
		event.Status, event.Error = "error", text
	} else {
		if err := json.Unmarshal([]byte(text), &summary); err != nil {
			event.Status, event.Error = "error", err.Error()
			t.emit(event)
			return "", fmt.Errorf("读取 %s 工具结果：%w", t.info.Name, err)
		}
		event.Status, event.AsOf = summary.Status, summary.AsOf
		event.Result = text
		event.ResultRef = toolResultRef(t.info.Name, args, text)
	}
	t.emit(event)
	return windowModelResult(t.info.Name, text, event.ResultRef), nil
}

// Large window results remain complete in the sidebar evidence. The model gets
// coverage and endpoint samples, and can issue a smaller query for details.
func windowModelResult(name, raw, ref string) string {
	const modelWindowBytes = 24_000
	if len(raw) <= modelWindowBytes || ref == "" {
		return raw
	}
	switch name {
	case "historical_bars", "fund_flow_history", "futures_history", "policy_news_archive", "stock_research_reports":
	default:
		return raw
	}
	var packet map[string]json.RawMessage
	var data struct {
		State json.RawMessage   `json:"current_state"`
		Rows  []json.RawMessage `json:"process"`
		Gaps  []string          `json:"gaps"`
	}
	if json.Unmarshal([]byte(raw), &packet) != nil || json.Unmarshal(packet["data"], &data) != nil || len(data.State) == 0 {
		return raw
	}
	state := data.State
	rows := data.Rows
	if name == "historical_bars" {
		var series map[string]json.RawMessage
		if json.Unmarshal(state, &series) == nil && json.Unmarshal(series["rows"], &rows) == nil {
			delete(series, "rows")
			state, _ = json.Marshal(series)
		}
	} else if name == "stock_research_reports" {
		if json.Unmarshal(state, &rows) == nil {
			state = nil
		}
	}
	if len(state) > 4_000 {
		state = nil
	}
	result := struct {
		State  json.RawMessage   `json:"current_state,omitempty"`
		Rows   []json.RawMessage `json:"sample_rows"`
		Gaps   []string          `json:"gaps"`
		Ref    string            `json:"result_ref"`
		Notice string            `json:"notice"`
	}{state, []json.RawMessage{}, data.Gaps, ref, "完整结果已留在侧栏证据。sample_rows 仅为样例；请按明确的日期小窗或更小页查询所需明细。"}
	for i, row := range rows {
		if (i < 2 || i >= len(rows)-2) && len(row) <= 2_000 {
			result.Rows = append(result.Rows, row)
		}
	}
	packet["data"], _ = json.Marshal(result)
	if output, err := json.Marshal(packet); err == nil {
		return string(output)
	}
	return raw
}
