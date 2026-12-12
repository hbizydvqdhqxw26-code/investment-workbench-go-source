package acpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

const testSession acp.SessionId = "fake-session"
const testSecret = "test-only-s3cr3t"

type fakeAgent struct {
	initialized chan struct{}
	connection  *acp.AgentSideConnection
	scenario    string
	child       *exec.Cmd
	cancelled   chan struct{}
}

func TestACPHelper(t *testing.T) {
	index := 0
	for i, arg := range os.Args {
		if arg == "--" {
			index = i + 1
			break
		}
	}
	if index == 0 || index >= len(os.Args) {
		return
	}
	scenario := os.Args[index]
	if scenario == "bom" {
		_, _ = os.Stdout.Write([]byte{0xef, 0xbb, 0xbf})
	}
	if scenario == "child" {
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	fake := &fakeAgent{scenario: scenario, cancelled: make(chan struct{}, 1), initialized: make(chan struct{})}
	if strings.HasPrefix(scenario, "tree-") {
		fake.child = exec.Command(os.Args[0], "-test.run=^TestACPHelper$", "--", "child")
		if scenario == "tree-inherited-exit" {
			fake.child.Stdout, fake.child.Stderr = os.Stdout, os.Stderr
		}
		if err := fake.child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "fixture: child start failed")
			os.Exit(19)
		}
	}
	connection, err := stdio.NewAgentConnection(fake, acp.ConnectionOptions{})
	if err != nil {
		os.Exit(20)
	}
	fake.connection = connection
	close(fake.initialized)
	_ = connection.Wait(context.Background())
	os.Exit(0)
}

func (a *fakeAgent) Initialize(_ context.Context, req acp.InitializeRequest) (acp.InitializeResponse, error) {
	<-a.initialized
	if req.ProtocolVersion != acp.WireProtocolVersion || req.ClientCapabilities.Terminal {
		return acp.InitializeResponse{}, acp.NewInvalidParams(nil)
	}
	response := acp.InitializeResponse{
		ProtocolVersion: acp.WireProtocolVersion,
		AgentInfo:       &acp.Implementation{Name: "fake-agent", Version: "test-version"},
		AgentCapabilities: acp.AgentCapabilities{LoadSession: true, SessionCapabilities: acp.SessionCapabilities{
			Resume: &acp.SessionResumeCapabilities{},
		}},
	}
	switch a.scenario {
	case "unsupported":
		response.AgentCapabilities = acp.AgentCapabilities{}
	case "version":
		response.ProtocolVersion++
	case "auth":
		response.AuthMethods = []acp.AuthMethod{
			{Agent: &acp.AuthMethodAgent{Id: "browser", Name: "Browser"}},
			{Terminal: &acp.AuthMethodTerminalInline{Id: "tty", Name: "TTY", Type: "terminal", Args: []string{"login"}, Env: map[string]any{"TEST": "value"}}},
			{Agent: &acp.AuthMethodAgent{Id: "legacy", Name: "Legacy", Meta: map[string]json.RawMessage{
				"terminal-auth": json.RawMessage("{\"label\":\"CLI\",\"command\":\"legacy-cli\",\"args\":[\"login\"],\"env\":{\"LEGACY\":\"value\"}}"),
			}}},
		}
	}
	return response, nil
}

func (a *fakeAgent) NewSession(_ context.Context, req acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	if a.scenario == "auth" {
		fmt.Fprintf(os.Stderr, "Authorization: Bearer %s\n", testSecret)
		return acp.NewSessionResponse{}, acp.NewAuthRequired(map[string]any{"token": testSecret})
	}
	if a.scenario == "lifecycle" {
		if len(req.McpServers) != 1 || req.McpServers[0].Stdio == nil {
			return acp.NewSessionResponse{}, acp.NewInvalidParams(nil)
		}
		launch := req.McpServers[0].Stdio
		if launch.Name != "guanlan" || launch.Command != filepath.Join(req.Cwd, "guanlan-data.exe") ||
			len(launch.Args) != 1 || launch.Args[0] != "mcp" || launch.Env == nil {
			return acp.NewSessionResponse{}, acp.NewInvalidParams(nil)
		}
	}
	return acp.NewSessionResponse{SessionId: testSession}, nil
}

func (a *fakeAgent) LoadSession(ctx context.Context, req acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	if req.SessionId != testSession {
		return acp.LoadSessionResponse{}, &acp.RequestError{Code: -32002, Message: "not found"}
	}
	return acp.LoadSessionResponse{}, a.send(ctx, req.SessionId, acp.UpdateAgentMessageText("historical reply"))
}

func (a *fakeAgent) ResumeSession(_ context.Context, req acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	if req.SessionId != testSession {
		return acp.ResumeSessionResponse{}, &acp.RequestError{Code: -32002, Message: "not found"}
	}
	return acp.ResumeSessionResponse{}, nil
}

func (a *fakeAgent) SetSessionConfigOption(_ context.Context, req acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	if req.ValueId == nil || req.ValueId.SessionId != testSession || req.ValueId.ConfigId != "reasoning" || req.ValueId.Value != "high" {
		return acp.SetSessionConfigOptionResponse{}, acp.NewInvalidParams(nil)
	}
	return acp.SetSessionConfigOptionResponse{ConfigOptions: []acp.SessionConfigOption{}}, nil
}

func (a *fakeAgent) SetSessionMode(_ context.Context, req acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	if req.SessionId != testSession || req.ModeId != "test-mode" {
		return acp.SetSessionModeResponse{}, acp.NewInvalidParams(nil)
	}
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeAgent) Cancel(_ context.Context, req acp.CancelNotification) error {
	if req.SessionId != testSession {
		return acp.NewInvalidParams(nil)
	}
	select {
	case a.cancelled <- struct{}{}:
	default:
	}
	return nil
}

func (a *fakeAgent) send(ctx context.Context, id acp.SessionId, update acp.SessionUpdate) error {
	return a.connection.SessionUpdate(ctx, acp.SessionNotification{SessionId: id, Update: update})
}

func (a *fakeAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	if req.SessionId != testSession || len(req.Prompt) != 1 || req.Prompt[0].Text == nil {
		return acp.PromptResponse{}, acp.NewInvalidParams(nil)
	}
	text := req.Prompt[0].Text.Text
	response := acp.PromptResponse{StopReason: acp.StopReasonEndTurn}
	switch text {
	case "all-updates", "tool-merge", "permission-mapping", "rich-content":
		return response, a.mappingScenario(ctx, req.SessionId, text)
	case "cancel":
		if err := a.send(ctx, req.SessionId, acp.UpdateAgentMessageText("ready to cancel")); err != nil {
			return response, err
		}
		// Only session/cancel reaches the Agent.Cancel method. A generic
		// JSON-RPC request cancellation or process termination cannot pass.
		<-a.cancelled
		response.StopReason = acp.StopReasonCancelled
	case "unknown-update":
		payload := json.RawMessage("{\"sessionId\":\"fake-session\",\"update\":{\"sessionUpdate\":\"future_variant\",\"token\":\"" + testSecret + "\"}}")
		if err := a.connection.SessionUpdateRaw(ctx, payload); err != nil {
			return response, err
		}
		return response, a.send(ctx, req.SessionId, acp.UpdateAgentMessageText("after unknown"))
	case "first":
		for _, update := range []acp.SessionUpdate{
			acp.UpdateAgentThoughtText("thinking"),
			acp.UpdatePlan(acp.PlanEntry{Content: "Review", Priority: acp.PlanEntryPriorityHigh, Status: acp.PlanEntryStatusPending}),
			{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Size: 120, Used: 7}},
			{ConfigOptionUpdate: &acp.SessionConfigOptionUpdate{SessionUpdate: "config_option_update", ConfigOptions: []acp.SessionConfigOption{}}},
			acp.UpdateAgentMessageText("first"),
		} {
			if err := a.send(ctx, req.SessionId, update); err != nil {
				return response, err
			}
		}
	case "permission":
		outcome, err := a.connection.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall:  acp.ToolCallUpdate{ToolCallId: "sensitive-tool"},
			Options: []acp.PermissionOption{
				{OptionId: "yes", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "all", Name: "Allow always", Kind: acp.PermissionOptionKindAllowAlways},
				{OptionId: "no", Name: "Reject once", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			return response, err
		}
		choice := "cancelled"
		if outcome.Outcome.Selected != nil {
			choice = string(outcome.Outcome.Selected.OptionId)
		}
		return response, a.send(ctx, req.SessionId, acp.UpdateAgentMessageText(choice))
	case "tree":
		return response, a.send(ctx, req.SessionId, acp.UpdateAgentMessageText(fmt.Sprintf("%d,%d", os.Getpid(), a.child.Process.Pid)))
	case "exit", "inherited-exit":
		os.Exit(17)
	case "eof":
		_ = a.connection.Close()
		_ = os.Stdout.Close()
		time.Sleep(time.Hour) // client must clean up even when the process survives EOF
	case "refusal", "max_tokens", "max_turn_requests", "future_stop":
		response.StopReason = acp.StopReason(text)
	default:
		return response, a.send(ctx, req.SessionId, acp.UpdateAgentMessageText(text))
	}
	return response, nil
}

func newTestService(t *testing.T, scenario string, options ServiceOptions) (*SessionService, SessionRequest, context.Context) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	service := NewSessionService(options)
	request := SessionRequest{
		UIID: "ui", AgentID: "fixture",
		Launch: LaunchSpec{Argv: []string{executable, "-test.run=^TestACPHelper$", "--", scenario}, CWD: t.TempDir()},
	}
	t.Cleanup(func() { _ = service.Close(request.UIID) })
	return service, request, ctx
}

type testEvents struct {
	mu   sync.Mutex
	list []Event
}

func (l *testEvents) add(event Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, event)
}

func (l *testEvents) drain() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	events := l.list
	l.list = nil
	return events
}

func TestACPClientProcess(t *testing.T) {
	t.Run("lifecycle", func(t *testing.T) {
		events := new(testEvents)
		ready := make(chan struct{}, 1)
		service, request, ctx := newTestService(t, "lifecycle", ServiceOptions{Emit: func(e Event) {
			events.add(e)
			if e.Text == "ready to cancel" {
				ready <- struct{}{}
			}
		}})
		binding, err := service.NewSession(ctx, request, map[string]MCPLaunchConfig{
			"guanlan": {Command: filepath.Join(request.Launch.CWD, "guanlan-data.exe"), Args: []string{"mcp"}},
		})
		if err != nil || binding.UIID != "ui" || binding.AgentID != "fixture" || binding.SessionID != testSession ||
			binding.Version != "test-version" || binding.CWD != request.Launch.CWD || !binding.Capabilities.LoadSession ||
			binding.Capabilities.SessionCapabilities.Resume == nil || binding.State != SessionNew {
			t.Fatalf("new session: %+v, %v", binding, err)
		}
		for _, input := range []string{"first", "second"} {
			terminal, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock(input)})
			if err != nil || terminal.Kind != EventDone {
				t.Fatalf("%s: %+v, %v", input, terminal, err)
			}
			received := events.drain()
			if len(received) == 0 || received[len(received)-1].Text != input || received[len(received)-1].Kind != EventDelta {
				t.Fatalf("%s updates: %+v", input, received)
			}
			if input == "first" && (len(received) != 5 || received[0].Kind != EventReasoning ||
				received[1].Kind != EventPlan || received[2].Kind != EventContext || received[2].Update.UsageUpdate.Used != 7 ||
				received[2].Update.UsageUpdate.Cost != nil || received[3].Kind != EventConfig) {
				t.Fatalf("bad typed updates: %+v", received)
			}
			if input == "second" && len(received) != 1 {
				t.Fatalf("usage was fabricated for second turn: %+v", received)
			}
		}
		done := make(chan Terminal, 1)
		go func() {
			result, _ := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock("cancel")})
			done <- result
		}()
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("agent did not enter a turn")
		}
		if err := service.Cancel(ctx, "ui"); err != nil {
			t.Fatal(err)
		}
		select {
		case terminal := <-done:
			if terminal.Kind != EventCancelled {
				t.Fatalf("protocol cancel returned %+v", terminal)
			}
		case <-ctx.Done():
			t.Fatal("agent did not receive session/cancel")
		}
		if err := service.Close("ui"); err != nil {
			t.Fatal(err)
		}
		events.drain()
		for _, mode := range []RestoreMode{RestoreLoad, RestoreResume} {
			b, err := service.Restore(ctx, request, binding, mode)
			if err != nil || b.SessionID != binding.SessionID || (mode == RestoreLoad && b.State != SessionLoaded) ||
				(mode == RestoreResume && b.State != SessionResumed) {
				t.Fatalf("restore %s: %+v, %v", mode, b, err)
			}
			history := events.drain()
			if mode == RestoreLoad && (len(history) != 1 || history[0].Phase != PhaseReplay || history[0].Text != "historical reply") {
				t.Fatalf("load did not identify replay: %+v", history)
			}
			if mode == RestoreResume && len(history) != 0 {
				t.Fatalf("resume replayed history: %+v", history)
			}
			if err := service.Close("ui"); err != nil {
				t.Fatal(err)
			}
		}
		binding.SessionID = "missing"
		lost, err := service.Restore(ctx, request, binding, RestoreResume)
		if err == nil || lost.State != SessionRestoreFailed || lost.SessionID != "missing" {
			t.Fatalf("resume failure was hidden: %+v, %v", lost, err)
		}
	})
	t.Run("unknown update between valid messages", func(t *testing.T) {
		events := new(testEvents)
		service, request, ctx := newTestService(t, "updates", ServiceOptions{Emit: events.add})
		if _, err := service.NewSession(ctx, request, nil); err != nil {
			t.Fatal(err)
		}
		for _, input := range []string{"before", "unknown-update", "still connected"} {
			result, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock(input)})
			if err != nil || result.Kind != EventDone {
				t.Fatalf("v1.9.1 connection ended after unknown update: %+v, %v", result, err)
			}
		}
		got := events.drain()
		if len(got) != 3 || got[0].Text != "before" || got[1].Text != "after unknown" || got[2].Text != "still connected" {
			t.Fatalf("unknown-update behavior changed: %+v", got)
		}
		t.Log("caelis v1.9.1 dropped only the unknown session/update; the next valid update and next prompt succeeded over the same stdio connection")
	})
	t.Run("auth and diagnostic redaction", func(t *testing.T) {
		var mu sync.Mutex
		var output bytes.Buffer
		service, request, ctx := newTestService(t, "auth", ServiceOptions{Diagnostic: func(d Diagnostic) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintln(&output, d)
		}})
		request.Launch.Env = map[string]string{"ACP_API_KEY": testSecret}
		_, err := service.NewSession(ctx, request, nil)
		var auth *AuthRequiredError
		if !errors.As(err, &auth) || len(auth.Methods) != 3 ||
			auth.Methods[0].Kind != AuthAgent || auth.Methods[1].Kind != AuthTerminal ||
			auth.Methods[1].Env["TEST"] != "value" || auth.Methods[2].Kind != AuthLegacyTerminal ||
			auth.Methods[2].Command != "legacy-cli" || auth.Methods[2].Env["LEGACY"] != "value" {
			t.Fatalf("auth required and methods: %+v, %v", auth, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if output.Len() == 0 || strings.Contains(output.String(), testSecret) || strings.Contains(err.Error(), testSecret) {
			t.Fatalf("missing or unsafe diagnostics: %q error=%v", output.String(), err)
		}
		t.Logf("secret-free diagnostics: %s", strings.TrimSpace(output.String()))
	})
	t.Run("version and unsupported restore", func(t *testing.T) {
		service, request, ctx := newTestService(t, "version", ServiceOptions{})
		if _, err := service.NewSession(ctx, request, nil); !errors.Is(err, ErrProtocolVersion) {
			t.Fatalf("version negotiation: %v", err)
		}
		service, request, ctx = newTestService(t, "unsupported", ServiceOptions{})
		for _, mode := range []RestoreMode{RestoreLoad, RestoreResume} {
			b, err := service.Restore(ctx, request, Binding{UIID: "ui", AgentID: "fixture", SessionID: testSession, CWD: request.Launch.CWD}, mode)
			if !errors.Is(err, ErrRestoreUnsupported) || b.State != SessionRestoreFailed || b.SessionID != testSession {
				t.Fatalf("unsupported %s: %+v, %v", mode, b, err)
			}
		}
	})
	t.Run("permission defaults denied across stdio", func(t *testing.T) {
		events := new(testEvents)
		audits := make(chan PermissionAudit, 1)
		service, request, ctx := newTestService(t, "permissions", ServiceOptions{Emit: events.add, Permission: PermissionBroker{Audit: func(a PermissionAudit) { audits <- a }}})
		if _, err := service.NewSession(ctx, request, nil); err != nil {
			t.Fatal(err)
		}
		if result, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock("permission")}); err != nil || result.Kind != EventDone {
			t.Fatalf("permission call: %+v, %v", result, err)
		}
		if got := events.drain(); len(got) != 1 || got[0].Text != "no" {
			t.Fatalf("Agent did not receive reject_once: %+v", got)
		}
		select {
		case a := <-audits:
			if a.Reason != PermissionNoHandler {
				t.Fatalf("missing denial reason: %+v", a)
			}
		default:
			t.Fatal("missing denial audit")
		}
	})
	t.Run("abnormal terminal", func(t *testing.T) {
		service, request, ctx := newTestService(t, "stops", ServiceOptions{})
		if _, err := service.NewSession(ctx, request, nil); err != nil {
			t.Fatal(err)
		}
		for _, reason := range []string{"refusal", "max_tokens", "max_turn_requests", "future_stop"} {
			terminal, err := service.Prompt(ctx, "ui", []acp.ContentBlock{acp.TextBlock(reason)})
			if err != nil || terminal.Kind != EventError || terminal.StopReason != acp.StopReason(reason) {
				t.Fatalf("non-success stop %s: %+v, %v", reason, terminal, err)
			}
		}
	})
}
