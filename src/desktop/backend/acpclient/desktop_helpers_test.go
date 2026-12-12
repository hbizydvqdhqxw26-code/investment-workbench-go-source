package acpclient

import (
	"testing"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func TestDesktopPermissionHelpers(t *testing.T) {
	title := "Run python script"
	view := DescribePermissionRequest("req-1", PermissionRequest{
		UIID: "ui-1",
		Request: acp.RequestPermissionRequest{
			ToolCall: acp.ToolCallUpdate{Title: &title},
			Options: []acp.PermissionOption{
				{OptionId: "allow-1", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "deny-1", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
			},
		},
	})
	if view.RequestID != "req-1" || view.UIID != "ui-1" || view.Title != title || len(view.Options) != 2 {
		t.Fatalf("unexpected permission view: %+v", view)
	}
	if dec := ParsePermissionDecision("allow_once", "allow-1"); dec.Choice != PermissionAllowOnce || dec.OptionID != "allow-1" {
		t.Fatalf("unexpected allow_once parse: %+v", dec)
	}
	if dec := ParsePermissionDecision("cancel", ""); dec.Choice != PermissionCancel {
		t.Fatalf("unexpected cancel parse: %+v", dec)
	}
	if dec := ParsePermissionDecision("unknown", ""); dec.Choice != PermissionReject {
		t.Fatalf("unknown choice must default to reject: %+v", dec)
	}
}

func TestDesktopPermissionFallbackAndOptionOrder(t *testing.T) {
	view := DescribePermissionRequest("r", PermissionRequest{UIID: "s", Request: acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{ToolCallId: "t", RawInput: map[string]any{"path": "a"}},
		Options: []acp.PermissionOption{
			{OptionId: "no", Name: "拒绝一次", Kind: acp.PermissionOptionKindRejectOnce},
			{OptionId: "yes", Name: "允许一次", Kind: acp.PermissionOptionKindAllowOnce},
		},
	}}, "读取文件")
	if view.Title != "读取文件" || view.Args != `{"path":"a"}` || view.ToolCallID != "t" || len(view.Options) != 2 ||
		view.Options[0].ID != "no" || view.Options[0].Name != "拒绝一次" || view.Options[0].Kind != "reject_once" ||
		view.Options[1].ID != "yes" || view.Options[1].Name != "允许一次" || view.Options[1].Kind != "allow_once" {
		t.Fatalf("permission description lost protocol fields: %+v", view)
	}
}
