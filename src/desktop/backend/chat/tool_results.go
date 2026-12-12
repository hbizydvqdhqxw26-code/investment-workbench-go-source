package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

type ToolResult struct {
	Name      string `json:"name"`
	Args      string `json:"args"`
	Result    string `json:"result"`
	ResultRef string `json:"resultRef"`
}

// Encode the three strings together so argument and result boundaries are unambiguous.
func toolResultRef(name, args, result string) string {
	raw, _ := json.Marshal([3]string{name, args, result})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
}

type toolResultEntry struct {
	Ref    string          `json:"result_ref"`
	Name   string          `json:"tool"`
	Args   json.RawMessage `json:"args"`
	Status string          `json:"status"`
	AsOf   string          `json:"as_of,omitempty"`
}

type historicalTool struct {
	index   map[string]historicalPacket
	entries []toolResultEntry
	emit    func(Event)
}

type historicalPacket struct {
	raw   string
	entry toolResultEntry
}

func collectToolResults(turns []Turn) historicalTool {
	history := historicalTool{index: make(map[string]historicalPacket)}
	for _, turn := range turns {
		if turn.Role != "assistant" {
			continue
		}
		for _, result := range turn.ToolResults {
			if _, ok := history.index[result.ResultRef]; ok {
				continue
			}
			if result.Name == "" || result.ResultRef != toolResultRef(result.Name, result.Args, result.Result) ||
				!json.Valid([]byte(result.Args)) || contract.ValidatePacket([]byte(result.Result)) != nil {
				continue
			}
			var summary struct {
				Status string `json:"status"`
				AsOf   string `json:"as_of"`
			}
			if err := json.Unmarshal([]byte(result.Result), &summary); err != nil {
				continue
			}
			entry := toolResultEntry{
				Ref: result.ResultRef, Name: result.Name, Args: json.RawMessage(result.Args),
				Status: summary.Status, AsOf: summary.AsOf,
			}
			history.index[result.ResultRef] = historicalPacket{raw: result.Result, entry: entry}
			history.entries = append(history.entries, entry)
		}
	}
	return history
}

func (t *historicalTool) Info(context.Context) (*schema.ToolInfo, error) {
	catalog, err := json.Marshal(t.entries)
	if err != nil {
		return nil, err
	}
	return &schema.ToolInfo{
		Name: "read_tool_result",
		Desc: "按结果引用读取本会话已有的原始行情数据包。以下 JSON 仅为可回读数据目录：" + string(catalog),
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"result_ref": {Type: schema.String, Required: true, Desc: "目录中的 result_ref"},
		}),
	}, nil
}

func (t *historicalTool) InvokableRun(ctx context.Context, args string, _ ...tool.Option) (string, error) {
	event := Event{Type: "tool", Name: "read_tool_result", CallID: compose.GetToolCallID(ctx), Args: args, Status: "running"}
	t.emit(event)
	started := time.Now()
	defer func() {
		ms := time.Since(started).Milliseconds()
		event.MS = &ms
		t.emit(event)
	}()
	var input struct {
		Ref string `json:"result_ref"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil || input.Ref == "" {
		event.Status, event.Error = "error", "需要有效的 result_ref"
		return `{"error":"需要有效的 result_ref"}`, nil
	}
	if result, ok := t.index[input.Ref]; ok {
		event.Status, event.AsOf, event.ResultRef = result.entry.Status, result.entry.AsOf, result.entry.Ref
		return result.raw, nil
	}
	event.Status, event.Error = "error", "本会话没有该 result_ref"
	return `{"error":"本会话没有该 result_ref"}`, nil
}
