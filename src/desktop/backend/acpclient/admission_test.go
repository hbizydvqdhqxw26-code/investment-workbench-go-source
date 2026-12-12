package acpclient

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func TestACPAdmissionAndConfig(t *testing.T) {
	ready := make(chan struct{}, 1)
	service, request, ctx := newTestService(t, "admission", ServiceOptions{
		MaxSessions: 2, MaxPrompts: 1,
		Emit: func(e Event) {
			if e.Text == "ready to cancel" {
				ready <- struct{}{}
			}
		},
	})
	if _, err := service.NewSession(ctx, request, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.NewSession(ctx, request, nil); !errors.Is(err, ErrSessionExists) {
		t.Fatalf("same UI session got a second binding: %v", err)
	}
	second := request
	second.UIID = "second"
	if _, err := service.NewSession(ctx, second, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close(second.UIID) })
	third := request
	third.UIID = "third"
	if _, err := service.NewSession(ctx, third, nil); !errors.Is(err, ErrSessionLimit) {
		t.Fatalf("process limit was bypassed: %v", err)
	}

	finished := make(chan Terminal, 1)
	go func() {
		terminal, _ := service.Prompt(ctx, request.UIID, []acp.ContentBlock{acp.TextBlock("cancel")})
		finished <- terminal
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("first prompt did not start")
	}
	for _, uiID := range []string{request.UIID, second.UIID} {
		blocked, cancel := context.WithTimeout(ctx, 35*time.Millisecond)
		result, err := service.Prompt(blocked, uiID, []acp.ContentBlock{acp.TextBlock("must not dispatch")})
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || result.Kind != EventError {
			t.Fatalf("prompt limit for %q: %+v, %v", uiID, result, err)
		}
	}
	if err := service.Cancel(ctx, request.UIID); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-finished:
		if result.Kind != EventCancelled {
			t.Fatalf("first prompt did not cancel: %+v", result)
		}
	case <-ctx.Done():
		t.Fatal("first prompt did not finish")
	}
	result, err := service.Prompt(ctx, second.UIID, []acp.ContentBlock{acp.TextBlock("after cancellation")})
	if err != nil || result.Kind != EventDone {
		t.Fatalf("prompt capacity was not restored: %+v, %v", result, err)
	}

	cfg, err := service.SetConfigOption(ctx, request.UIID, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{ConfigId: "reasoning", Value: "high", SessionId: "untrusted"},
	})
	if err != nil || !reflect.DeepEqual(cfg.ConfigOptions, []acp.SessionConfigOption{}) {
		t.Fatalf("set config option: %+v, %v", cfg, err)
	}
	if err := service.SetMode(ctx, request.UIID, "test-mode"); err != nil {
		t.Fatal(err)
	}
}

func TestACPUnsupportedSessionOptions(t *testing.T) {
	service, request, ctx := newTestService(t, "unsupported", ServiceOptions{})
	request.SystemPrompt = &acp.SystemPrompt{Mode: acp.SystemPromptModeAppend}
	if _, err := service.NewSession(ctx, request, nil); !errors.Is(err, ErrSystemPromptUnsupported) {
		t.Fatalf("unsupported system prompt was not rejected: %v", err)
	}
	request.SystemPrompt = nil
	request.MCPServers = []acp.McpServer{{Http: &acp.McpServerHttpInline{Name: "test", Type: "http", Url: "http://127.0.0.1:1"}}}
	if _, err := service.NewSession(ctx, request, nil); !errors.Is(err, ErrMCPCapability) {
		t.Fatalf("unsupported HTTP MCP was not rejected: %v", err)
	}
}

func TestACPStdoutBOM(t *testing.T) {
	service, request, ctx := newTestService(t, "bom", ServiceOptions{})
	if _, err := service.NewSession(ctx, request, nil); err != nil {
		t.Fatalf("initialize response after a UTF-8 BOM: %v", err)
	}
	if terminal, err := service.Prompt(ctx, request.UIID, []acp.ContentBlock{acp.TextBlock("hello")}); err != nil || terminal.Kind != EventDone {
		t.Fatalf("stdio after BOM: %+v, %v", terminal, err)
	}
}
