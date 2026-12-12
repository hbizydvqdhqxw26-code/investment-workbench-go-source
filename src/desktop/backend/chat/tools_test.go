package chat

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/cloudwego/eino/components/tool"
)

func TestLargeWindowEvidenceShowsOnlySamplesToModel(t *testing.T) {
	var rows []map[string]any
	for i := range 40 {
		rows = append(rows, map[string]any{"id": i, "detail": strings.Repeat("x", 900)})
	}
	raw, err := json.Marshal(map[string]any{
		"status": "partial", "params": map[string]any{"window": map[string]int{"rows": 40}},
		"data": map[string]any{"current_state": map[string]any{"code": "sh600519", "rows": rows}, "gaps": []string{"one date missing"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := windowModelResult("historical_bars", string(raw), "result-example")
	var summary struct {
		Data struct {
			Samples []struct{ ID int } `json:"sample_rows"`
			Ref     string             `json:"result_ref"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(got), &summary); err != nil || summary.Data.Ref != "result-example" ||
		len(summary.Data.Samples) != 4 || summary.Data.Samples[3].ID != 39 || !strings.Contains(got, `"window":{"rows":40}`) ||
		!strings.Contains(got, "one date missing") || strings.Contains(got, `"id":20`) {
		t.Fatalf("bad model summary: %s, %v", got, err)
	}
}

func TestToolCompletionCarriesOriginalPacket(t *testing.T) {
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	var events []Event
	tools, closeSession, err := connectTools(context.Background(), capability.AnomalySource{}, func(event Event) {
		events = append(events, event)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeSession()

	for _, name := range []string{"historical_snapshot", "get_current_time"} {
		t.Run(name, func(t *testing.T) {
			events = nil
			for _, candidate := range tools {
				tool := candidate.(*readTool)
				if tool.info.Name != name {
					continue
				}
				result, err := tool.InvokableRun(context.Background(), "{}")
				if err != nil {
					t.Fatal(err)
				}
				if len(events) != 2 || events[0].Status != "running" || events[0].Result != "" || events[1].Status == "running" {
					t.Fatalf("expected running and completion before return, got %+v", events)
				}
				raw, err := json.Marshal(events[0])
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(raw, &fields); err != nil {
					t.Fatal(err)
				}
				if _, present := fields["result"]; present {
					t.Fatalf("running event includes result: %s", raw)
				}
				if err := contract.ValidatePacket([]byte(result)); err != nil {
					t.Fatal(err)
				}
				event := events[1]
				if name == "historical_snapshot" && event.Status != "unavailable" {
					t.Fatalf("fixture did not exercise unavailable C06: %s", event.Status)
				}
				if event.Result != result || event.Args != "{}" || event.ResultRef != toolResultRef(name, event.Args, result) {
					t.Fatal("completion did not carry original tool result and stable reference")
				}
				receipt := ToolResult{Name: name, Args: event.Args, Result: event.Result, ResultRef: event.ResultRef}
				corrupt := receipt
				corrupt.Result += " "
				if toolResultRef(name, event.Args, corrupt.Result) == receipt.ResultRef {
					t.Fatal("reference failed to distinguish changed result")
				}
				for _, tc := range []struct {
					turn  Turn
					found bool
				}{
					{Turn{Role: "assistant", ToolResults: []ToolResult{receipt}}, true},
					{Turn{Role: "assistant"}, false},
					{Turn{Role: "assistant", ToolResults: []ToolResult{corrupt}}, false},
					{Turn{Role: "user", ToolResults: []ToolResult{receipt}}, false},
				} {
					prior := collectToolResults([]Turn{tc.turn})
					var reads []Event
					prior.emit = func(event Event) { reads = append(reads, event) }
					if (len(prior.entries) == 1) != tc.found {
						t.Fatalf("unexpected history catalog: %+v", prior.entries)
					}
					if tc.found {
						info, err := prior.Info(context.Background())
						if err != nil || !strings.Contains(info.Desc, receipt.ResultRef) ||
							strings.Contains(info.Desc, "current_state") || strings.Contains(info.Desc, "fetched_at") ||
							prior.entries[0].Status != event.Status || prior.entries[0].AsOf != event.AsOf {
							t.Fatalf("incorrect result directory: %+v / %v", info, err)
						}
					}
					refArgs, _ := json.Marshal(map[string]string{"result_ref": receipt.ResultRef})
					replayed, err := prior.InvokableRun(context.Background(), string(refArgs))
					if err != nil || (tc.found && replayed != result) || (!tc.found && replayed != `{"error":"本会话没有该 result_ref"}`) {
						t.Fatalf("read_tool_result did not honor this conversation's valid references: %v", err)
					}
					if len(reads) != 2 || reads[0].Status != "running" || reads[1].MS == nil || reads[1].Args != string(refArgs) {
						t.Fatalf("missing read lifecycle: %+v", reads)
					}
					if tc.found {
						if reads[1].Status != event.Status || reads[1].AsOf != event.AsOf || reads[1].ResultRef != receipt.ResultRef || reads[1].Result != "" {
							t.Fatalf("read event lost original evidence or duplicated its body: %+v", reads[1])
						}
					} else if reads[1].Status != "error" || reads[1].Error == "" {
						t.Fatalf("failed historical read was not shown: %+v", reads[1])
					}
					missing, _ := prior.InvokableRun(context.Background(), "{}")
					if missing != `{"error":"需要有效的 result_ref"}` {
						t.Fatalf("missing reference was not explained: %s", missing)
					}
				}
				return
			}
			t.Fatalf("tool %s not registered", name)
		})
	}
}

// unavailable 的 C06 包带 isError=true：侧栏仍按包内 status 记录，结果与引用照常保留；
// 只有 SDK 前置入参拦截（非 C06 文本）才记为 error。
func TestReadToolKeepsUnavailablePacketEvidence(t *testing.T) {
	var events []Event
	tools, closeSession, err := connectTools(t.Context(), capability.AnomalySource{}, func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	defer closeSession()
	var review tool.InvokableTool
	for _, item := range tools {
		info, _ := item.Info(t.Context())
		if info != nil && info.Name == "review_market" {
			review = item.(tool.InvokableTool)
		}
	}
	if review == nil {
		t.Fatal("review_market not registered")
	}
	last := func() Event { return events[len(events)-1] }
	if _, err := review.InvokableRun(t.Context(), `{"date":"2026-02-30"}`); err != nil {
		t.Fatal(err)
	}
	if got := last(); got.Status != "unavailable" || got.Error != "" || got.Result == "" || got.ResultRef == "" {
		t.Fatalf("unavailable packet lost evidence: %+v", got)
	}
	if _, err := review.InvokableRun(t.Context(), `{"date":"2026-11-30","view":"nope"}`); err != nil {
		t.Fatal(err)
	}
	if got := last(); got.Status != "error" || got.Error == "" || got.Result != "" {
		t.Fatalf("SDK input rejection must be an error event: %+v", got)
	}
}
