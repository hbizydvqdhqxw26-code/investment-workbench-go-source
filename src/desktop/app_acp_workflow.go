package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"go-stock/backend/acpclient"
	"go-stock/backend/workflow"
)

type workflowAgentNodeConfig struct {
	Runtime    string               `json:"runtime,omitempty"` // "acp" | "eino" | ""
	AgentID    string               `json:"agent_id,omitempty"`
	Launch     acpclient.LaunchSpec `json:"launch,omitempty"`
	AIConfigID int                  `json:"ai_config_id,omitempty"`
}

type desktopWorkflowAgentExecutor struct {
	acpRuntime func() *acpDesktopRuntime
	runEino    func(ctx context.Context, aiConfigID int, prompt string) (string, error)
}

func newDesktopWorkflowAgentExecutor(a *App) workflow.AgentExecutor {
	return &desktopWorkflowAgentExecutor{
		acpRuntime: a.ensureACPRuntime,
		runEino:    a.runWorkflowEino,
	}
}

func (e *desktopWorkflowAgentExecutor) Execute(ctx context.Context, req workflow.AgentRequest) (workflow.AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return workflow.AgentResult{}, err
	}
	var cfg workflowAgentNodeConfig
	if len(req.Input.Config) > 0 {
		if err := json.Unmarshal(req.Input.Config, &cfg); err != nil {
			return workflow.AgentResult{}, fmt.Errorf("parse workflow agent node config: %w", err)
		}
	}

	prompt := buildWorkflowAgentPrompt(req)
	mode := strings.ToLower(strings.TrimSpace(cfg.Runtime))
	if mode == "" && (strings.TrimSpace(cfg.AgentID) != "" || len(cfg.Launch.Argv) > 0) {
		mode = "acp"
	} else if mode == "" && cfg.AIConfigID > 0 {
		mode = "eino"
	}

	switch mode {
	case "acp":
		return e.executeACP(ctx, req, cfg, prompt)
	case "eino":
		if e.runEino == nil {
			return workflow.AgentResult{}, fmt.Errorf("eino workflow executor is unavailable")
		}
		text, err := e.runEino(ctx, cfg.AIConfigID, prompt)
		if err != nil {
			return workflow.AgentResult{}, err
		}
		return packWorkflowAgentText(text)
	default:
		out, err := json.Marshal(workflow.ReviewSection{
			Markdown: "未配置 ACP Agent 或对话连接（离线兜底）；上游数据与固化脚本输出已保留在本次运行记录中。",
		})
		return workflow.AgentResult{Output: out}, err
	}
}

func (e *desktopWorkflowAgentExecutor) executeACP(
	ctx context.Context,
	req workflow.AgentRequest,
	cfg workflowAgentNodeConfig,
	prompt string,
) (workflow.AgentResult, error) {
	if e.acpRuntime == nil {
		return workflow.AgentResult{}, fmt.Errorf("ACP runtime is unavailable")
	}
	rt := e.acpRuntime()
	uiID := fmt.Sprintf("wf:%s:%s", req.RunID, req.NodeID)

	var (
		mu   sync.Mutex
		body strings.Builder
	)
	unsub := rt.subscribe(uiID, func(ev acpclient.Event) {
		if ev.Kind == acpclient.EventDelta && ev.Text != "" {
			mu.Lock()
			body.WriteString(ev.Text)
			mu.Unlock()
		}
	})
	defer unsub()

	resolvedLaunch, err := resolveACPLaunchSpec(cfg.AgentID, cfg.Launch)
	if err != nil {
		return workflow.AgentResult{}, fmt.Errorf("resolve ACP workflow launch: %w", err)
	}
	if _, err := rt.service.NewSession(ctx, acpclient.SessionRequest{
		UIID:    uiID,
		AgentID: cfg.AgentID,
		Launch:  resolvedLaunch,
	}, rt.launchMCP()); err != nil {
		return workflow.AgentResult{}, fmt.Errorf("open ACP workflow session: %w", err)
	}
	defer func() { _ = rt.service.Close(uiID) }()

	terminal, err := rt.service.PromptText(ctx, uiID, prompt)
	if err != nil {
		return workflow.AgentResult{}, err
	}
	if terminal.Kind != acpclient.EventDone {
		return workflow.AgentResult{}, fmt.Errorf("ACP workflow node ended abnormally: %s (%s)", terminal.Kind, terminal.StopReason)
	}

	mu.Lock()
	text := strings.TrimSpace(body.String())
	mu.Unlock()
	return packWorkflowAgentText(text)
}

func buildWorkflowAgentPrompt(req workflow.AgentRequest) string {
	var b strings.Builder
	if p := strings.TrimSpace(req.Prompt); p != "" {
		b.WriteString(p)
		b.WriteString("\n\n")
	}
	raw, err := json.Marshal(req.Input)
	if err == nil && len(raw) > 0 {
		b.WriteString("上游节点输入（JSON）：\n")
		b.Write(raw)
	}
	return b.String()
}

func packWorkflowAgentText(text string) (workflow.AgentResult, error) {
	// If the Agent returned a valid JSON object matching AgentResult or ReviewSection, preserve it.
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") && json.Valid([]byte(trimmed)) {
		var envelope struct {
			Markdown string                   `json:"markdown"`
			Script   *workflow.ScriptCandidate `json:"script"`
		}
		if err := json.Unmarshal([]byte(trimmed), &envelope); err == nil && (envelope.Markdown != "" || envelope.Script != nil) {
			out, err := json.Marshal(workflow.ReviewSection{Markdown: envelope.Markdown})
			return workflow.AgentResult{Output: out, Script: envelope.Script}, err
		}
	}
	out, err := json.Marshal(workflow.ReviewSection{Markdown: trimmed})
	return workflow.AgentResult{Output: out}, err
}
