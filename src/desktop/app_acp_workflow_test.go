package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go-stock/backend/acpclient"
	"go-stock/backend/chat"
	"go-stock/backend/workflow"
)

func TestDesktopWorkflowAgentExecutorDispatch(t *testing.T) {
	t.Run("offline default returns structured section", func(t *testing.T) {
		exec := &desktopWorkflowAgentExecutor{}
		res, err := exec.Execute(t.Context(), workflow.AgentRequest{
			WorkflowID: "daily",
			RunID:      "r1",
			NodeID:     "summary",
			Prompt:     "汇总今日复盘",
		})
		if err != nil {
			t.Fatal(err)
		}
		var sec workflow.ReviewSection
		if err := json.Unmarshal(res.Output, &sec); err != nil || sec.Markdown == "" {
			t.Fatalf("unexpected offline section: %s, err=%v", res.Output, err)
		}
	})

	t.Run("eino mode forwards upstream input and extracts script candidate", func(t *testing.T) {
		var capturedPrompt string
		exec := &desktopWorkflowAgentExecutor{
			runEino: func(_ context.Context, aiConfigID int, prompt string) (string, error) {
				if aiConfigID != 7 {
					t.Errorf("expected aiConfigID=7, got %d", aiConfigID)
				}
				capturedPrompt = prompt
				return `{"markdown":"## 结论\n缩量修复","script":{"language":"node","body":"console.log('{}')"}}`, nil
			},
		}
		res, err := exec.Execute(t.Context(), workflow.AgentRequest{
			WorkflowID: "daily",
			RunID:      "r2",
			NodeID:     "branch1",
			Prompt:     "换个维度统计炸板",
			Input: workflow.NodeInput{
				Day:    "2026-11-26",
				Config: json.RawMessage(`{"runtime":"eino","ai_config_id":7}`),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(capturedPrompt, "2026-11-26") || !strings.Contains(capturedPrompt, "换个维度统计炸板") {
			t.Fatalf("prompt missing context: %s", capturedPrompt)
		}
		if res.Script == nil || res.Script.Language != workflow.LanguageNode || res.Script.Body != "console.log('{}')" {
			t.Fatalf("expected extracted script candidate, got %+v", res.Script)
		}
	})

	t.Run("permission broker denies when UI unavailable and accepts explicit response", func(t *testing.T) {
		offlineRT := newACPDesktopRuntime(nil, func(context.Context, string, ...any) bool { return false }, nil)
		defer func() { _ = offlineRT.closeAll() }()
		dec := offlineRT.decidePermission(t.Context(), acpclient.PermissionRequest{UIID: "s1"})
		if dec.Choice != acpclient.PermissionReject {
			t.Fatalf("expected reject without UI, got %+v", dec)
		}

		var liveRT *acpDesktopRuntime
		liveRT = newACPDesktopRuntime(nil, func(_ context.Context, event string, payload ...any) bool {
			if event != acpPermissionEvent || len(payload) != 1 {
				return false
			}
			view := payload[0].(acpclient.PermissionPromptView)
			go liveRT.respondPermission(view.RequestID, "allow_once", "opt-1")
			return true
		}, nil)
		defer func() { _ = liveRT.closeAll() }()
		dec = liveRT.decidePermission(t.Context(), acpclient.PermissionRequest{UIID: "s2"})
		if dec.Choice != acpclient.PermissionAllowOnce || dec.OptionID != "opt-1" {
			t.Fatalf("expected allow_once opt-1, got %+v", dec)
		}
	})

	t.Run("builtin ACP catalog lists all 5 targets", func(t *testing.T) {
		app := NewApp()
		agents := app.ListACPAgents()
		if len(agents) != 5 {
			t.Fatalf("expected 5 builtin ACP agents, got %d", len(agents))
		}
	})

	t.Run("builtin daily-review writes report.md and timeline.jsonl on disk", func(t *testing.T) {
		root := t.TempDir()
		app := NewApp()
		service, err := newWorkflowApp(context.Background(), root, nil, workflow.RunnerOptions{
			Agent: newDesktopWorkflowAgentExecutor(app),
			Data: func(_ context.Context, name string, _ workflow.NodeInput) (json.RawMessage, error) {
				if name != "pool_snapshot" {
					t.Errorf("unexpected capability %q", name)
				}
				return json.RawMessage(`{"status":"ok","zt_count":52}`), nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = service.store.Close() })
		app.ctx = context.WithValue(context.Background(), workflowAppKey{}, service)

		started, err := app.RunWorkflow(workflow.RunRequest{WorkflowID: "daily-review", Day: "2026-11-26"})
		if err != nil {
			t.Fatal(err)
		}
		finished := awaitAppWorkflow(t, app, started.ID)
		if finished.Status != workflow.RunSucceeded {
			t.Fatalf("daily-review run failed: %+v", finished)
		}
		doc, err := app.GetDailyReviewDoc("2026-11-26")
		if err != nil {
			t.Fatalf("GetDailyReviewDoc: %v", err)
		}
		reportPath := filepath.Join(root, "reviews", "2026-11-26", "report.md")
		onDisk, err := os.ReadFile(reportPath)
		if err != nil || string(onDisk) != doc {
			t.Fatalf("report.md mismatch: err=%v disk=%q", err, onDisk)
		}
		if !strings.Contains(doc, "# 2026-11-26 复盘") ||
			!strings.Contains(doc, `<!-- guanlan-source {"run_id":"`+finished.ID+`","node_id":"analysis"} -->`) {
			t.Fatalf("unexpected daily-review report.md:\n%s", doc)
		}

		ev, err := app.AppendTimelineNote(workflow.TimelineNote{
			Text:     "@贵州茅台 尾盘放量回封",
			Entities: []string{"sh600519"},
			Snapshot: json.RawMessage(`{"quotes":{"sh600519":{"price":1520.5,"changePercent":2.31,"time":"14:55:00"}}}`),
		})
		if err != nil {
			t.Fatalf("AppendTimelineNote: %v", err)
		}
		timelinePath := filepath.Join(root, "reviews", ev.Day, "timeline.jsonl")
		rawLine, err := os.ReadFile(timelinePath)
		if err != nil || !strings.Contains(string(rawLine), "sh600519") || !strings.Contains(string(rawLine), "1520.5") {
			t.Fatalf("timeline.jsonl missing persisted note/snapshot: err=%v body=%q", err, rawLine)
		}
	})

	t.Run("resolveACPLaunchSpec fills builtin Argv and default workspace CWD", func(t *testing.T) {
		spec, err := resolveACPLaunchSpec("codex", acpclient.LaunchSpec{})
		if err != nil {
			t.Fatalf("resolveACPLaunchSpec: %v", err)
		}
		if len(spec.Argv) == 0 || spec.Argv[0] != "codex-acp" {
			t.Fatalf("expected codex builtin Argv, got %+v", spec.Argv)
		}
		if !filepath.IsAbs(spec.CWD) {
			t.Fatalf("expected absolute default CWD, got %q", spec.CWD)
		}
		if fi, err := os.Stat(spec.CWD); err != nil || !fi.IsDir() {
			t.Fatalf("expected default CWD directory to exist: %q err=%v", spec.CWD, err)
		}
	})

	t.Run("ProbeACPAgents reports all 5 builtin targets without error", func(t *testing.T) {
		app := NewApp()
		statuses := app.ProbeACPAgents()
		if len(statuses) != 5 {
			t.Fatalf("expected 5 probed agents, got %d", len(statuses))
		}
		for _, s := range statuses {
			t.Logf("ACP probe: id=%s available=%v path=%q reason=%q", s.ID, s.Available, s.ExecutablePath, s.Reason)
		}
	})
}

func TestDesktopACPSubprocessSidebarAndWorkflowSolidify(t *testing.T) {
	nodeExe, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed on PATH")
	}

	// Minimal real ACP v1 stdio agent in Node: handles initialize, session/new
	// (recording injected mcpServers), and session/prompt (issuing a real
	// session/request_permission, emitting agent_message_chunk, and returning end_turn).
	agentDir := t.TempDir()
	agentScript := filepath.Join(agentDir, "fake-acp-agent.mjs")
	const scriptBody = `import {createInterface} from "node:readline";
const rl = createInterface({input: process.stdin, crlfDelay: Infinity});
const send = obj => process.stdout.write(JSON.stringify(obj) + "\n");
let nextId = 100;
let mcpCount = 0;
const pending = new Map();

rl.on("line", line => {
  if (!line.trim()) return;
  const msg = JSON.parse(line);
  if (msg.id != null && !msg.method && pending.has(msg.id)) {
    const resolve = pending.get(msg.id);
    pending.delete(msg.id);
    resolve(msg);
    return;
  }
  if (msg.method === "initialize") {
    send({
      jsonrpc: "2.0",
      id: msg.id,
      result: {
        protocolVersion: 1,
        agentCapabilities: {loadSession: false, mcpCapabilities: {http: false, sse: false}},
        agentInfo: {name: "fake-acp-node", version: "1.0.0"}
      }
    });
    return;
  }
  if (msg.method === "session/new") {
    mcpCount = Array.isArray(msg.params?.mcpServers) ? msg.params.mcpServers.length : 0;
    send({jsonrpc: "2.0", id: msg.id, result: {sessionId: "acp-sess-1"}});
    return;
  }
  if (msg.method === "session/prompt") {
    const promptText = JSON.stringify(msg.params?.prompt ?? []);
    const permId = nextId++;
    pending.set(permId, permResp => {
      const outcome = permResp?.result?.outcome?.outcome ?? "unknown";
      let replyText = "ACP_OK mcp=" + mcpCount + " perm=" + outcome;
      if (promptText.includes("SOLIDIFY_DEMO")) {
        replyText = JSON.stringify({
          markdown: "## ACP 临时探索结论\n双倍涨停数已核验（mcp=" + mcpCount + "）",
          script: {
            language: "node",
            body: "import {readFileSync} from 'node:fs'; const inp = JSON.parse(readFileSync(0,'utf8')); console.log(JSON.stringify({doubled: (inp.upstream.pools.zt_count || 0) * 2}));"
          }
        });
      }
      send({
        jsonrpc: "2.0",
        method: "session/update",
        params: {
          sessionId: msg.params.sessionId,
          update: {sessionUpdate: "agent_message_chunk", content: {type: "text", text: replyText}}
        }
      });
      send({jsonrpc: "2.0", id: msg.id, result: {stopReason: "end_turn"}});
    });
    send({
      jsonrpc: "2.0",
      id: permId,
      method: "session/request_permission",
      params: {
        sessionId: msg.params.sessionId,
        toolCall: {toolCallId: "tc-1", title: "写入固化脚本"},
        options: [
          {optionId: "allow-once", name: "允许本次", kind: "allow_once"},
          {optionId: "reject-once", name: "拒绝", kind: "reject_once"}
        ]
      }
    });
  }
});
`
	if err := os.WriteFile(agentScript, []byte(scriptBody), 0o600); err != nil {
		t.Fatal(err)
	}

	var (
		mu         sync.Mutex
		chatEvents []chat.Event
		permSeen   bool
	)
	var rt *acpDesktopRuntime
	rt = newACPDesktopRuntime(
		nil,
		func(_ context.Context, event string, payload ...any) bool {
			switch event {
			case acpPermissionEvent:
				if len(payload) == 1 {
					view := payload[0].(acpclient.PermissionPromptView)
					mu.Lock()
					permSeen = true
					mu.Unlock()
					go rt.respondPermission(view.RequestID, "allow_once", "allow-once")
					return true
				}
			case "ai:chat":
				if len(payload) == 1 {
					if ce, ok := payload[0].(chat.Event); ok {
						mu.Lock()
						chatEvents = append(chatEvents, ce)
						mu.Unlock()
					}
					return true
				}
			}
			return true
		},
		func() map[string]acpclient.MCPLaunchConfig {
			return map[string]acpclient.MCPLaunchConfig{
				"guanlan_desktop": {Command: nodeExe, Args: []string{"-e", ""}},
			}
		},
	)
	t.Cleanup(func() { _ = rt.closeAll() })

	// Inject this isolated ACP runtime into the desktop singleton for this test.
	desktopACP.mu.Lock()
	prevRT := desktopACP.runtime
	desktopACP.runtime = rt
	desktopACP.mu.Unlock()
	t.Cleanup(func() {
		desktopACP.mu.Lock()
		desktopACP.runtime = prevRT
		desktopACP.mu.Unlock()
	})

	app := NewApp()

	// Chain A: Sidebar ACPChatStream with empty CWD (proves BLOCKED.md fix)
	app.ACPChatStream("turn-acp-1", "ui-sess-1::acp:fake", "fake", acpclient.LaunchSpec{
		Argv: []string{nodeExe, agentScript},
	}, "看看今日情绪")
	if err := app.CloseACPSession("ui-sess-1::acp:fake"); err != nil {
		t.Fatalf("CloseACPSession: %v", err)
	}

	mu.Lock()
	gotPerm := permSeen
	var joined strings.Builder
	var sawDone bool
	for _, ev := range chatEvents {
		if ev.Type == "delta" {
			joined.WriteString(ev.Text)
		}
		if ev.Type == "done" {
			sawDone = true
		}
		if ev.Type == "error" {
			t.Errorf("unexpected ACPChatStream error event: %s", ev.Error)
		}
	}
	mu.Unlock()

	if !gotPerm {
		t.Fatal("expected acp:permission round-trip during ACPChatStream")
	}
	if !sawDone || !strings.Contains(joined.String(), "ACP_OK mcp=1 perm=selected") {
		t.Fatalf("unexpected sidebar ACP output: done=%v text=%q", sawDone, joined.String())
	}

	// Chain B: Workflow temporary ACP node (empty CWD) -> RunWorkflowBranch -> SolidifyScriptNode
	wfRoot := t.TempDir()
	service, err := newWorkflowApp(context.Background(), wfRoot, nil, workflow.RunnerOptions{
		Agent: newDesktopWorkflowAgentExecutor(app),
		Data: func(_ context.Context, _ string, _ workflow.NodeInput) (json.RawMessage, error) {
			return json.RawMessage(`{"zt_count":52}`), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.store.Close() })
	app.ctx = context.WithValue(context.Background(), workflowAppKey{}, service)

	nodeCfg, err := json.Marshal(workflowAgentNodeConfig{
		Runtime: "acp",
		AgentID: "fake",
		Launch:  acpclient.LaunchSpec{Argv: []string{nodeExe, agentScript}}, // CWD intentionally empty
	})
	if err != nil {
		t.Fatal(err)
	}
	wf := workflow.Workflow{
		ID:    "acp-solidify-e2e",
		Title: "ACP 探索并固化测试",
		Nodes: []workflow.Node{
			{ID: "start", Kind: workflow.NodeTrigger},
			{ID: "pools", Kind: workflow.NodeData, Data: "pool_snapshot", DependsOn: []string{"start"}},
			{ID: "explore", Kind: workflow.NodeAgent, Title: "临时探索", Prompt: "SOLIDIFY_DEMO", Config: nodeCfg, DependsOn: []string{"pools"}, Temporary: true},
		},
	}
	if err := app.SaveWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	baseRun, err := app.RunWorkflow(workflow.RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	baseDone := awaitAppWorkflow(t, app, baseRun.ID)
	if baseDone.Status != workflow.RunSucceeded {
		t.Fatalf("base run failed: %+v", baseDone)
	}

	branchRun, err := app.RunWorkflowBranch(workflow.RunBranchRequest{
		WorkflowID:  wf.ID,
		SourceRunID: baseDone.ID,
		NodeID:      "explore",
	})
	if err != nil {
		t.Fatal(err)
	}
	branchDone := awaitAppWorkflow(t, app, branchRun.ID)
	if branchDone.Status != workflow.RunSucceeded {
		t.Fatalf("ACP branch run failed: %+v", branchDone)
	}
	if branchDone.Nodes["explore"].Candidate == nil {
		t.Fatalf("expected ACP branch run to capture script candidate, got %+v", branchDone.Nodes["explore"])
	}

	solid, err := app.SolidifyScriptNode(workflow.SolidifyRequest{
		WorkflowID:  wf.ID,
		NodeID:      "explore",
		SourceRunID: branchDone.ID,
	})
	if err != nil {
		t.Fatalf("SolidifyScriptNode failed: %v", err)
	}
	if !strings.Contains(string(solid.Output), `"doubled":104`) {
		t.Fatalf("expected dry-run output doubled=104, got %s", solid.Output)
	}
	if solid.Workflow.Nodes[2].Kind != workflow.NodeScript || solid.Workflow.Nodes[2].Temporary || solid.Workflow.Nodes[2].ScriptID != solid.ScriptID {
		t.Fatalf("node was not solidified into permanent script: %+v", solid.Workflow.Nodes[2])
	}
}

// TestLiveCodexACPSidebarRound runs one real end-to-end sidebar ACP turn against
// the locally installed codex-acp executable with Guanlan's unified Dual-MCP
// launcher attached. Opt-in via GUANLAN_LIVE_CODEX_ACP=1 so CI stays offline.
func TestLiveCodexACPSidebarRound(t *testing.T) {
	if os.Getenv("GUANLAN_LIVE_CODEX_ACP") != "1" {
		t.Skip("set GUANLAN_LIVE_CODEX_ACP=1 to run live codex-acp sidebar round")
	}

	var (
		mu          sync.Mutex
		deltas      strings.Builder
		steps       []string
		errorsSeen  []string
		permsSeen   []string
		sawDone     bool
		sawCanceled bool
	)
	var rt *acpDesktopRuntime
	rt = newACPDesktopRuntime(
		nil,
		func(_ context.Context, event string, payload ...any) bool {
			switch event {
			case acpPermissionEvent:
				if len(payload) == 1 {
					view := payload[0].(acpclient.PermissionPromptView)
					mu.Lock()
					permsSeen = append(permsSeen, view.Title)
					mu.Unlock()
					t.Logf("[LIVE ACP permission] title=%q options=%+v", view.Title, view.Options)
					go rt.respondPermission(view.RequestID, "allow_once", "")
					return true
				}
			case "ai:chat":
				if len(payload) == 1 {
					if ce, ok := payload[0].(chat.Event); ok {
						mu.Lock()
						switch ce.Type {
						case "delta":
							deltas.WriteString(ce.Text)
						case "step":
							steps = append(steps, ce.Text)
						case "done":
							sawDone = true
						case "cancelled":
							sawCanceled = true
						case "error":
							errorsSeen = append(errorsSeen, ce.Error)
						}
						mu.Unlock()
					}
				}
			}
			return true
		},
		nil,
	)
	t.Cleanup(func() { _ = rt.closeAll() })

	desktopACP.mu.Lock()
	prevRT := desktopACP.runtime
	desktopACP.runtime = rt
	desktopACP.mu.Unlock()
	t.Cleanup(func() {
		desktopACP.mu.Lock()
		desktopACP.runtime = prevRT
		desktopACP.mu.Unlock()
	})

	app := NewApp()
	sessionID := "live-sidebar::acp:codex"
	prompt := "请用一句话回复：确认已通过观澜侧栏 ACP 协议连通 Codex，并给出 1+1 的结果。不要修改任何文件。"
	t.Logf("[LIVE ACP] starting App.ACPChatStream -> agent=codex session=%s", sessionID)
	app.ACPChatStream("live-turn-1", sessionID, "codex", acpclient.LaunchSpec{}, prompt)

	mu.Lock()
	t.Logf("[LIVE ACP] done=%v canceled=%v steps=%d perms=%v errors=%v", sawDone, sawCanceled, len(steps), permsSeen, errorsSeen)
	t.Logf("[LIVE ACP] reply:\n%s", deltas.String())
	replyText := deltas.String()
	gotDone := sawDone
	gotErrs := append([]string(nil), errorsSeen...)
	mu.Unlock()

	closeErr := app.CloseACPSession(sessionID)
	t.Logf("[LIVE ACP] CloseACPSession err=%v", closeErr)

	if len(gotErrs) > 0 {
		t.Fatalf("live codex ACP returned errors: %v", gotErrs)
	}
	if !gotDone || strings.TrimSpace(replyText) == "" {
		t.Fatalf("expected non-empty live codex reply and done=true; done=%v text=%q", gotDone, replyText)
	}
	if closeErr != nil {
		t.Fatalf("CloseACPSession: %v", closeErr)
	}
}
