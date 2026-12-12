package acpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	acp "github.com/caelis-labs/acp-go-sdk"
)

// Wire-shaped fixtures are decoded by the pinned SDK and sent through its
// official connection, never a second JSON-RPC transport implementation.
func (a *fakeAgent) mappingScenario(ctx context.Context, id acp.SessionId, scenario string) error {
	updates := []string{}
	switch scenario {
	case "all-updates":
		updates = []string{
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"正文"}}`,
			`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"思考"}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"读取文件","status":"pending","rawInput":{"path":"a.txt"}}`,
			`{"sessionUpdate":"plan","entries":[{"content":"检查文件","priority":"high","status":"pending"}]}`,
			`{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"p1","entries":[{"content":"更新计划","priority":"medium","status":"in_progress"}]}}`,
			`{"sessionUpdate":"plan_update","plan":{"type":"markdown","planId":"p1","content":"完成检查"}}`,
			`{"sessionUpdate":"plan_removed","planId":"p1"}`,
			`{"sessionUpdate":"usage_update","used":7,"size":0}`,
			`{"sessionUpdate":"config_option_update","configOptions":[{"type":"select","id":"model","name":"模型","currentValue":"a","options":[{"value":"a","name":"A"}]},{"type":"select","id":"grouped","name":"分组","currentValue":"b","options":[{"group":"g","name":"G","options":[{"value":"b","name":"B"}]}]},{"type":"boolean","id":"enabled","name":"启用","currentValue":false}]}`,
			`{"sessionUpdate":"current_mode_update","currentModeId":"code"}`,
			`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"review","description":"审查"}]}`,
			`{"sessionUpdate":"session_info_update","title":"会话标题","updatedAt":null}`,
			`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"用户消息"}}`,
			`{"sessionUpdate":"notice","severity":"warning","title":"提示","description":"详情"}`,
			`{"sessionUpdate":"compaction_update","compactionId":"c1","status":"in_progress","summary":null}`,
			`{"sessionUpdate":"subagent_update","sessionId":"child","title":"子智能体","description":null}`,
			`{"sessionUpdate":"session_message","messageId":"m1","content":[{"type":"text","text":"会话消息"}],"senderSessionId":null}`,
		}
	case "tool-merge":
		updates = []string{
			`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"读取文件","kind":"read","status":"pending","rawInput":{"path":"a.txt"}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"in_progress","rawInput":{}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"文件内容"}}]}`,
		}
	case "permission-mapping":
		updates = []string{`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"读取文件","status":"pending","rawInput":{"path":"a.txt"}}`}
	case "rich-content":
		updates = []string{
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":""}}`,
			`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":""}}`,
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"image","mimeType":"image/png","data":"YWJj"}}`,
			`{"sessionUpdate":"agent_thought_chunk","content":{"type":"audio","mimeType":"audio/wav","data":"YWJj"}}`,
		}
	}
	for _, raw := range updates {
		var update acp.SessionUpdate
		if err := json.Unmarshal([]byte(raw), &update); err != nil {
			return fmt.Errorf("decode fixture: %w", err)
		}
		if err := a.send(ctx, id, update); err != nil {
			return err
		}
	}
	if scenario == "permission-mapping" {
		outcome, err := a.connection.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: id, ToolCall: acp.ToolCallUpdate{ToolCallId: "t1"},
			Options: []acp.PermissionOption{
				{OptionId: "no", Name: "拒绝一次", Kind: acp.PermissionOptionKindRejectOnce},
				{OptionId: "all", Name: "始终允许", Kind: acp.PermissionOptionKindAllowAlways},
				{OptionId: "yes", Name: "允许一次", Kind: acp.PermissionOptionKindAllowOnce},
			},
		})
		if err != nil {
			return err
		}
		choice := "cancelled"
		if outcome.Outcome.Selected != nil {
			choice = string(outcome.Outcome.Selected.OptionId)
		}
		return a.send(ctx, id, acp.UpdateAgentMessageText(choice))
	}
	return nil
}

func TestACPMappingFixturesProcess(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		count int
	}{{"all-updates", 17}, {"tool-merge", 3}, {"rich-content", 4}} {
		t.Run(scenario.name, func(t *testing.T) {
			events := new(testEvents)
			service, request, ctx := newTestService(t, scenario.name, ServiceOptions{Emit: events.add})
			if _, err := service.NewSession(ctx, request, nil); err != nil {
				t.Fatal(err)
			}
			result, err := service.PromptText(ctx, request.UIID, scenario.name)
			if err != nil || result.Kind != EventDone {
				t.Fatalf("prompt: %+v %v", result, err)
			}
			got := events.drain()
			if len(got) != scenario.count {
				t.Fatalf("SDK dropped fixture update: got %d want %d: %+v", len(got), scenario.count, got)
			}
		})
	}
}
