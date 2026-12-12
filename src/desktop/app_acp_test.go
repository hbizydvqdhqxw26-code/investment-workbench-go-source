package main

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go-stock/backend/acpclient"
	"go-stock/backend/chat"
)

func TestACPMappingExhaustive(t *testing.T) {
	fset := token.NewFileSet()
	declarations, err := parser.ParseFile(fset, "backend/acpclient/events.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := parser.ParseFile(fset, "app_acp.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	mapped := map[string]bool{}
	for _, decl := range mapping.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "mapACPEventToChat" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			clause, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, expr := range clause.List {
				if sel, ok := expr.(*ast.SelectorExpr); ok {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "acpclient" {
						mapped[sel.Sel.Name] = true
					}
				}
			}
			return true
		})
	}
	count := 0
	for _, decl := range declarations.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		isKind := false
		for _, spec := range gen.Specs {
			v := spec.(*ast.ValueSpec)
			if v.Type != nil {
				typ, ok := v.Type.(*ast.Ident)
				isKind = ok && typ.Name == "EventKind"
			} else if len(v.Values) > 0 {
				isKind = false
			}
			if !isKind {
				continue
			}
			for _, name := range v.Names {
				switch name.Name {
				case "EventDone", "EventCancelled", "EventError":
					continue
				}
				count++
				if !mapped[name.Name] {
					t.Errorf("non-terminal EventKind %s has no explicit application mapping", name.Name)
				}
			}
		}
	}
	if count == 0 {
		t.Fatal("no EventKind constants parsed")
	}
	t.Logf("go/ast checked %d non-terminal EventKinds against application mapping", count)
}

func TestACPMappingEndToEnd(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "acphelper.test.exe")
	build := exec.Command("go", "test", "-c", "-o", helper, "./backend/acpclient")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile real helper: %v\n%s", err, out)
	}
	for _, scenario := range []string{"all-updates", "tool-merge", "rich-content", "timeout", "allow-once", "terminal-cancels"} {
		t.Run(scenario, func(t *testing.T) {
			cwd := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var mu sync.Mutex
			var events []chat.Event
			var views []acpclient.PermissionPromptView
			audits := make(chan acpclient.PermissionAudit, 4)
			var rt *acpDesktopRuntime
			rt = newACPDesktopRuntime(func() context.Context { return ctx }, func(_ context.Context, name string, args ...any) bool {
				mu.Lock()
				if name == "ai:chat" {
					events = append(events, args[0].(chat.Event))
				}
				if name == acpPermissionEvent {
					views = append(views, args[0].(acpclient.PermissionPromptView))
				}
				mu.Unlock()
				if name == acpPermissionEvent {
					v := args[0].(acpclient.PermissionPromptView)
					ready := v.Title != "" && v.Args != "" && v.Args != "{}"
					if scenario == "allow-once" && ready && !rt.respondPermission(v.RequestID, "allow_once", "yes") {
						t.Error("user response rejected")
					}
					if scenario == "terminal-cancels" && ready {
						// Supplemental application race check: the permission itself
						// crosses real stdio; inject a terminal notification while its
						// UI callback is pending to deterministically test cancellation.
						ev := acpclient.Event{UIID: "ui", Kind: acpclient.EventTool, Phase: acpclient.PhaseLive}
						if err := json.Unmarshal([]byte(`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}`), &ev.Update); err != nil {
							t.Error(err)
						}
						rt.handleEvent(ev)
					}
				}
				return true
			}, func() map[string]acpclient.MCPLaunchConfig { return nil })
			rt.service = acpclient.NewSessionService(acpclient.ServiceOptions{Emit: rt.handleEvent, Permission: acpclient.PermissionBroker{
				Timeout: 250 * time.Millisecond, Decide: rt.decidePermission, Audit: func(a acpclient.PermissionAudit) { audits <- a },
			}})
			desktopACP.mu.Lock()
			previous := desktopACP.runtime
			desktopACP.runtime = rt
			desktopACP.mu.Unlock()
			t.Cleanup(func() {
				if err := rt.closeAll(); err != nil {
					t.Error(err)
				}
				desktopACP.mu.Lock()
				desktopACP.runtime = previous
				desktopACP.mu.Unlock()
			})
			prompt := scenario
			if scenario == "timeout" || scenario == "allow-once" || scenario == "terminal-cancels" {
				prompt = "permission-mapping"
			}
			(&App{}).ACPChatStream("turn", "ui", "fixture", acpclient.LaunchSpec{Argv: []string{helper, "-test.run=^TestACPHelper$", "--", prompt}, CWD: cwd}, prompt)
			mu.Lock()
			got := append([]chat.Event(nil), events...)
			prompts := append([]acpclient.PermissionPromptView(nil), views...)
			mu.Unlock()
			if len(got) == 0 || got[len(got)-1].Type != "done" {
				t.Fatalf("stream did not complete: %+v", got)
			}
			for _, e := range got {
				if e.ID != "turn" {
					t.Fatalf("wrong turn ID: %+v", e)
				}
			}
			switch scenario {
			case "all-updates":
				want := map[string]string{"delta": "delta", "reasoning": "reasoning", "tool": "tool", "plan": "acp_event", "context": "context", "config": "acp_event", "commands": "acp_event", "session_info": "acp_event", "user_message": "acp_event", "notice": "step", "compaction": "acp_event", "subagent": "acp_event", "session_message": "acp_event"}
				counts := map[string]int{}
				for _, e := range got[:len(got)-1] {
					if want[e.ACPKind] != e.Type || !json.Valid(e.Payload) {
						t.Errorf("wrong mapping/payload: %+v", e)
					}
					if e.ACPKind != "tool" && e.Text == "" {
						t.Errorf("empty summary: %+v", e)
					}
					counts[e.ACPKind]++
					var payload map[string]any
					if err := json.Unmarshal(e.Payload, &payload); err != nil {
						t.Fatal(err)
					}
					if discriminator, ok := payload["sessionUpdate"].(string); !ok || discriminator == "" {
						t.Errorf("missing raw discriminator: %s", e.Payload)
					}
					if e.ACPKind == "notice" && (payload["title"] != "提示" || payload["description"] != "详情") {
						t.Errorf("notice payload altered: %s", e.Payload)
					}
					if e.ACPKind == "context" && (payload["used"] != float64(7) || payload["size"] != float64(0)) {
						t.Errorf("usage payload altered: %s", e.Payload)
					}
					if e.ACPKind == "context" && (e.Used == nil || *e.Used != 7 || e.Limit == nil || *e.Limit != 0 || e.Compressing == nil || *e.Compressing) {
						t.Errorf("bad usage: %+v", e)
					}
					if e.ACPKind == "notice" && !strings.Contains(e.Text, "详情") {
						t.Errorf("notice lost: %+v", e)
					}
				}
				for kind := range want {
					if counts[kind] == 0 {
						t.Errorf("missing kind %s", kind)
					}
				}
				if len(got) != 18 || counts["plan"] != 4 || counts["config"] != 2 {
					t.Fatalf("dropped update: counts=%v events=%d", counts, len(got))
				}
				t.Logf("real App.ACPChatStream -> stdio helper -> ai:chat: %d updates, 13 kinds, payloads retained; counts=%v", len(got)-1, counts)
			case "tool-merge":
				if len(got) != 4 {
					t.Fatalf("want 3 tool events + done: %+v", got)
				}
				for i, status := range []string{"running", "running", "ok"} {
					e := got[i]
					if e.Type != "tool" || e.CallID != "t1" || e.Name != "读取文件" || e.Args != `{"path":"a.txt"}` || e.Status != status {
						t.Errorf("merge %d: %+v", i, e)
					}
				}
				if got[2].Result != "文件内容" {
					t.Errorf("missing output: %+v", got[2])
				}
				t.Log("same callId=t1, name/args retained; running -> running -> ok; Result=文件内容")
			case "rich-content":
				if len(got) != 3 || got[0].Type != "acp_event" || got[0].ACPKind != "delta" || got[1].Type != "acp_event" || got[1].ACPKind != "reasoning" {
					t.Fatalf("rich/empty content mapping: %+v", got)
				}
			default:
				if len(prompts) == 0 {
					t.Fatalf("permission prompts missing: %+v", prompts)
				}
				reqID := prompts[0].RequestID
				for i, p := range prompts {
					if p.RequestID != reqID {
						t.Fatalf("multiple permission request IDs emitted: %+v", prompts)
					}
					if i > 0 && ((prompts[i-1].Title != "" && p.Title == "") || (prompts[i-1].Args != "" && p.Args == "")) {
						t.Fatalf("permission prompt regressed from populated to empty: %+v", prompts)
					}
				}
				v := prompts[len(prompts)-1]
				if v.Title != "读取文件" || v.Args != `{"path":"a.txt"}` || len(v.Options) != 3 || v.Options[0].ID != "no" || v.Options[2].ID != "yes" {
					t.Fatalf("permission fallback/options lost: %+v (all=%+v)", v, prompts)
				}
				choice, reason, reply := acpclient.PermissionReject, acpclient.PermissionTimedOut, "no"
				if scenario == "allow-once" {
					choice, reason, reply = acpclient.PermissionAllowOnce, acpclient.PermissionUserDecision, "yes"
				}
				if scenario == "terminal-cancels" {
					choice, reason, reply = acpclient.PermissionCancel, acpclient.PermissionUserDecision, "cancelled"
				}
				select {
				case a := <-audits:
					if a.Choice != choice || a.Reason != reason {
						t.Errorf("audit: %+v", a)
					}
				case <-ctx.Done():
					t.Fatal("missing permission audit")
				}
				if got[len(got)-2].Text != reply {
					t.Errorf("helper received wrong permission: %+v", got)
				}
				if rt.respondPermission(v.RequestID, "allow_once", "yes") {
					t.Error("late decision accepted")
				}
				t.Logf("helper received %s; audit=%s/%s; emissions=%d; title+args restored; server option order retained", reply, choice, reason, len(prompts))
			}
			rt.mu.Lock()
			defer rt.mu.Unlock()
			if len(rt.toolCalls) != 0 || len(rt.pendingPermissions) != 0 {
				t.Errorf("turn state leaked: tools=%v pending=%v", rt.toolCalls, rt.pendingPermissions)
			}
		})
	}
}

func TestACPEventOptionalFields(t *testing.T) {
	b, err := json.Marshal(chat.Event{ID: "eino", Type: "delta", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]any{"id": "eino", "type": "delta", "text": "hello"}) {
		t.Fatalf("Eino JSON changed: %s", b)
	}
}

func TestACPToolStatusMapping(t *testing.T) {
	for _, tc := range []struct{ status, want string }{{"", "running"}, {"pending", "running"}, {"in_progress", "running"}, {"completed", "ok"}, {"failed", "error"}} {
		got, ok := mapACPEventToChat("t", acpclient.Event{Kind: acpclient.EventTool}, &acpclient.ToolCallSnapshot{ID: "call", Status: tc.status})
		if !ok || got.Status != tc.want || got.Name != "tool_call" || (tc.status == "failed" && got.Error == "") {
			t.Fatalf("status %s: %+v", tc.status, got)
		}
	}
}

func makeTestPermissionReq(t *testing.T) acpclient.PermissionRequest {
	t.Helper()
	req := acpclient.PermissionRequest{UIID: "ui"}
	raw := `{"sessionId":"s1","toolCall":{"toolCallId":"t1"},"options":[{"optionId":"no","name":"拒绝一次","kind":"reject_once"},{"optionId":"all","name":"始终允许","kind":"allow_always"},{"optionId":"yes","name":"允许一次","kind":"allow_once"}]}`
	if err := json.Unmarshal([]byte(raw), &req.Request); err != nil {
		t.Fatal(err)
	}
	return req
}

func makeTestToolEvent(t *testing.T, raw string) acpclient.Event {
	t.Helper()
	ev := acpclient.Event{UIID: "ui", Kind: acpclient.EventTool, Phase: acpclient.PhaseLive}
	if err := json.Unmarshal([]byte(raw), &ev.Update); err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestACPPermissionOrderIndependent(t *testing.T) {
	const toolJSON = `{"sessionUpdate":"tool_call","toolCallId":"t1","title":"读取文件","status":"pending","rawInput":{"path":"a.txt"}}`
	const doneJSON = `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}`

	runCase := func(t *testing.T, order string) acpclient.PermissionPromptView {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		emitted := make(chan acpclient.PermissionPromptView, 4)
		var rt *acpDesktopRuntime
		rt = newACPDesktopRuntime(func() context.Context { return ctx }, func(_ context.Context, name string, args ...any) bool {
			if name == acpPermissionEvent {
				v := args[0].(acpclient.PermissionPromptView)
				emitted <- v
				if order == "permission-before-tool-reentrant" && v.Title == "" {
					rt.handleEvent(makeTestToolEvent(t, toolJSON))
				}
			}
			return true
		}, func() map[string]acpclient.MCPLaunchConfig { return nil })
		rt.mu.Lock()
		rt.activeTurn["ui"] = "turn-1"
		rt.mu.Unlock()

		decisionCh := make(chan acpclient.PermissionDecision, 1)
		switch order {
		case "tool-before-permission":
			rt.handleEvent(makeTestToolEvent(t, toolJSON))
			go func() { decisionCh <- rt.decidePermission(ctx, makeTestPermissionReq(t)) }()
			v := <-emitted
			if !rt.respondPermission(v.RequestID, "allow_once", "yes") {
				t.Fatal("respondPermission failed")
			}
			dec := <-decisionCh
			if dec.Choice != acpclient.PermissionAllowOnce || string(dec.OptionID) != "yes" {
				t.Fatalf("unexpected decision: %+v", dec)
			}
			return v

		case "permission-before-tool":
			go func() { decisionCh <- rt.decidePermission(ctx, makeTestPermissionReq(t)) }()
			first := <-emitted
			if first.Title != "" || first.Args != "" {
				t.Fatalf("expected initial permission before tool to be empty, got %+v", first)
			}
			rt.handleEvent(makeTestToolEvent(t, toolJSON))
			enriched := <-emitted
			if enriched.RequestID != first.RequestID {
				t.Fatalf("enriched requestId mismatch: first=%s enriched=%s", first.RequestID, enriched.RequestID)
			}
			if !rt.respondPermission(enriched.RequestID, "allow_once", "yes") {
				t.Fatal("respondPermission failed")
			}
			dec := <-decisionCh
			if dec.Choice != acpclient.PermissionAllowOnce || string(dec.OptionID) != "yes" {
				t.Fatalf("unexpected decision: %+v", dec)
			}
			return enriched

		case "permission-before-tool-reentrant":
			go func() { decisionCh <- rt.decidePermission(ctx, makeTestPermissionReq(t)) }()
			first := <-emitted
			enriched := <-emitted
			if first.Title != "" || enriched.RequestID != first.RequestID {
				t.Fatalf("unexpected reentrant sequence: first=%+v enriched=%+v", first, enriched)
			}
			if !rt.respondPermission(enriched.RequestID, "allow_once", "yes") {
				t.Fatal("respondPermission failed")
			}
			dec := <-decisionCh
			if dec.Choice != acpclient.PermissionAllowOnce || string(dec.OptionID) != "yes" {
				t.Fatalf("unexpected decision: %+v", dec)
			}
			return enriched
		default:
			t.Fatalf("unknown order %s", order)
			return acpclient.PermissionPromptView{}
		}
	}

	toolFirst := runCase(t, "tool-before-permission")
	permFirst := runCase(t, "permission-before-tool")
	reentrant := runCase(t, "permission-before-tool-reentrant")

	for name, v := range map[string]acpclient.PermissionPromptView{
		"tool-before-permission":           toolFirst,
		"permission-before-tool":           permFirst,
		"permission-before-tool-reentrant": reentrant,
	} {
		if v.ToolCallID != "t1" || v.Title != "读取文件" || v.Args != `{"path":"a.txt"}` || len(v.Options) != 3 || v.Options[0].ID != "no" || v.Options[2].ID != "yes" {
			t.Fatalf("%s mismatch: %+v", name, v)
		}
	}
	// Strip RequestID and verify order-invariance byte-for-byte.
	toolFirst.RequestID, permFirst.RequestID, reentrant.RequestID = "", "", ""
	if !reflect.DeepEqual(toolFirst, permFirst) || !reflect.DeepEqual(toolFirst, reentrant) {
		t.Fatalf("order-dependent prompt views: toolFirst=%+v permFirst=%+v reentrant=%+v", toolFirst, permFirst, reentrant)
	}

	t.Run("terminal-before-permission", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		emitted := 0
		rt := newACPDesktopRuntime(func() context.Context { return ctx }, func(_ context.Context, name string, _ ...any) bool {
			if name == acpPermissionEvent {
				emitted++
			}
			return true
		}, func() map[string]acpclient.MCPLaunchConfig { return nil })
		rt.mu.Lock()
		rt.activeTurn["ui"] = "turn-1"
		rt.mu.Unlock()
		rt.handleEvent(makeTestToolEvent(t, toolJSON))
		rt.handleEvent(makeTestToolEvent(t, doneJSON))
		dec := rt.decidePermission(ctx, makeTestPermissionReq(t))
		if dec.Choice != acpclient.PermissionCancel || emitted != 0 {
			t.Fatalf("expected immediate cancel with 0 prompts, got dec=%+v emitted=%d", dec, emitted)
		}
	})
}
