package acpclient

import (
	"encoding/json"
	"strings"
	"testing"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func decodeUpdate(t *testing.T, raw string) Event {
	t.Helper()
	var u acp.SessionUpdate
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	ev, ok := (EventMapper{}).Update("ui", PhaseLive, acp.SessionNotification{SessionId: "s", Update: u})
	if !ok {
		t.Fatalf("unmapped update %s", raw)
	}
	return ev
}

func TestACPContentDescriptions(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"type":"text","text":"verbatim\ntext"}`, "verbatim\ntext"},
		{`{"type":"image","mimeType":"image/png","data":"YWJj"}`, "图片"},
		{`{"type":"audio","mimeType":"audio/wav","data":"YWJj"}`, "音频"},
		{`{"type":"resource_link","name":"report","uri":"file:///a"}`, "资源链接：report"},
		{`{"type":"resource","resource":{"uri":"file:///a","text":"hello"}}`, "文本资源 file:///a：hello"},
		{`{"type":"resource","resource":{"uri":"file:///b","blob":"YWJj"}}`, "二进制资源 file:///b"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var b acp.ContentBlock
			if err := json.Unmarshal([]byte(tc.raw), &b); err != nil {
				t.Fatal(err)
			}
			if got := DescribeContentBlock(b); !strings.Contains(got, tc.want) {
				t.Fatalf("%q want %q", got, tc.want)
			}
			ev := decodeUpdate(t, `{"sessionUpdate":"agent_message_chunk","content":`+tc.raw+`}`)
			if ev.Text == "" {
				t.Fatal("content dropped by EventMapper")
			}
		})
	}
}

func TestACPToolSnapshotIncremental(t *testing.T) {
	initial := decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","name":"read","kind":"read","status":"pending","rawInput":{"x":1},"locations":[{"path":"a","line":3}]}`)
	s, ok := ApplyToolCallUpdate(nil, initial)
	if !ok || s.DisplayName() != "read" || len(s.Locations) != 1 || *s.Locations[0].Line != 3 {
		t.Fatalf("upsert: %+v", s)
	}
	next := decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","rawInput":{},"content":[{"type":"content","content":{"type":"text","text":"result"}},{"type":"diff","path":"new","newText":"new file"},{"type":"diff","path":"old","oldText":"before","newText":"after"},{"type":"terminal","terminalId":"term"},{"type":"session","sessionId":"child"}]}`)
	merged, ok := ApplyToolCallUpdate(s, next)
	if !ok || merged.ArgsJSON != `{"x":1}` || merged.DisplayName() != "read" || !merged.IsTerminal || s.IsTerminal {
		t.Fatalf("merge mutated previous or lost fields: old=%+v new=%+v", s, merged)
	}
	for _, want := range []string{"result", "新文件 new", "文件差异 old", "终端：term", "会话：child"} {
		if !strings.Contains(merged.ResultText, want) {
			t.Errorf("missing %s in %s", want, merged.ResultText)
		}
	}
	post := decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","content":[{"type":"content","content":{"type":"text","text":"post hook"}}]}`)
	s, _ = ApplyToolCallUpdate(merged, post)
	if s.ResultText != "post hook" || !s.IsTerminal {
		t.Fatalf("post-completion content replacement: %+v", s)
	}
	s, _ = ApplyToolCallUpdate(s, decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","content":[],"locations":[],"rawOutput":{"ok":true}}`))
	if s.ResultText != `{"ok":true}` || len(s.Locations) != 0 {
		t.Fatalf("rawOutput fallback / clear locations: %+v", s)
	}
	s, _ = ApplyToolCallUpdate(s, decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","content":[],"title":"","name":"","kind":"","status":"failed"}`))
	if s.DisplayName() != "tool_call" || s.ResultText != "" || !s.IsTerminal {
		t.Fatalf("clear / fallback: %+v", s)
	}
	for _, tc := range []struct {
		s    ToolCallSnapshot
		want string
	}{
		{ToolCallSnapshot{Title: "title", Name: "name", Kind: "read"}, "title"},
		{ToolCallSnapshot{Name: "name", Kind: "read"}, "name"},
		{ToolCallSnapshot{Kind: "read"}, "read"},
		{ToolCallSnapshot{}, "tool_call"},
	} {
		if tc.s.DisplayName() != tc.want {
			t.Errorf("display name %+v", tc)
		}
	}
}

func TestACPRawPayloadBounded(t *testing.T) {
	large := strings.Repeat("A", maxContentString+1)
	ev := decodeUpdate(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"image","mimeType":"image/png","data":"`+large+`"}}`)
	b := UpdateRawJSON(ev)
	if !json.Valid(b) || len(b) > 1024 || !strings.Contains(string(b), "truncated") || ev.Update.AgentMessageChunk.Content.Image.Data != large {
		t.Fatalf("unsafe payload / mutated input: %s", b)
	}
	ev = decodeUpdate(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t","rawOutput":{"nested":[{"data":"`+large+`"}]}}`)
	s, _ := ApplyToolCallUpdate(nil, ev)
	if len(s.ResultText) > 1024 || !strings.Contains(s.ResultText, "truncated") {
		t.Fatal("raw output not bounded")
	}
	usage := decodeUpdate(t, `{"sessionUpdate":"usage_update","used":18446744073709551615,"size":0,"cost":{"amount":0.25,"currency":"USD"}}`)
	if !strings.Contains(string(UpdateRawJSON(usage)), "18446744073709551615") {
		t.Fatal("uint64 precision lost")
	}
	u := UsageOf(usage)
	if u.Size != 0 || u.Cost == nil || u.Cost.Amount != 0.25 || !strings.Contains(SummarizeUpdate(usage), "USD") {
		t.Fatalf("usage=%+v", u)
	}
}

func TestACPNullableSummaries(t *testing.T) {
	for _, tc := range []struct{ base, field, value, label string }{
		{`"sessionUpdate":"session_info_update"`, "title", `"new"`, "标题"},
		{`"sessionUpdate":"compaction_update","compactionId":"c","status":"completed"`, "summary", `[]`, "摘要"},
		{`"sessionUpdate":"subagent_update","sessionId":"child"`, "description", `"new"`, "描述"},
		{`"sessionUpdate":"session_message","messageId":"m"`, "content", `[]`, "内容"},
	} {
		for _, state := range []struct{ suffix, want string }{
			{"", tc.label + "不变"}, {`,"` + tc.field + `":null`, tc.label + "清空"}, {`,"` + tc.field + `":` + tc.value, tc.label + "="},
		} {
			ev := decodeUpdate(t, "{"+tc.base+state.suffix+"}")
			got := SummarizeUpdate(ev)
			if !strings.Contains(got, state.want) {
				t.Errorf("%s: %s want %s", tc.field, got, state.want)
			}
			if strings.ContainsAny(got, "\r\n") {
				t.Errorf("multiline summary: %q", got)
			}
		}
	}
	n := decodeUpdate(t, `{"sessionUpdate":"notice","severity":"warning","title":"title","description":"detail"}`)
	if !strings.Contains(n.Text, "detail") || NoticeOf(n).Severity != "warning" {
		t.Fatalf("notice dropped: %+v", n)
	}
}
