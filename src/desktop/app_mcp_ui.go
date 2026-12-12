package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"go-stock/backend/data"
	"go-stock/backend/mcpbridge"

	"github.com/google/uuid"
)

const mcpUIExecEvent = "mcp:ui:exec"

// DesktopMCPStatus summarizes the unified MCP launcher and UI bridge state.
type DesktopMCPStatus struct {
	Running         bool     `json:"running"`
	Command         string   `json:"command,omitempty"`
	Args            []string `json:"args,omitempty"`
	AllowedCommands []string `json:"allowed_commands"`
	Error           string   `json:"error,omitempty"`
}

type mcpUIExecRequest struct {
	CallID    string          `json:"callId"`
	CommandID string          `json:"commandId"`
	Params    json.RawMessage `json:"params"`
}

type mcpUIExecReply struct {
	result json.RawMessage
	err    error
}

// AllowedDesktopUICommands lists the UI commands an external MCP caller may
// invoke. Destructive settings/deletion commands stay excluded; any command
// marked confirm/non-undoable still goes through the frontend confirmation UI.
func AllowedDesktopUICommands() []string {
	return []string{
		"ui.getState",
		"panel.getSnapshot",
		"history.list",
		"board.children",
		"stock.openContext",
		"board.openContext",
		"board.openIntraday",
		"nav.go",
		"link.setSymbol",
		"link.setSector",
		"panel.point",
		"panel.select",
		"panel.setSymbol",
		"panel.setParams",
		"panel.setNote",
		"chart.openHistorical",
		"chart.drawLevel",
		"chart.drawSegment",
		"chart.markRange",
		"chart.clearAnnotations",
		"chart.setIndicators",
		"table.markRows",
		"table.clearMarks",
		"pool.screen",
		"stage.open",
		"stage.update",
		"stage.addPanel",
		"stage.close",
	}
}

type desktopUIExecutor struct {
	mu      sync.Mutex
	pending map[string]chan mcpUIExecReply
	appCtx  func() context.Context
	emit    func(context.Context, string, ...any) bool
}

func newDesktopUIExecutor(appCtx func() context.Context, emit func(context.Context, string, ...any) bool) *desktopUIExecutor {
	if emit == nil {
		emit = data.EmitEvent
	}
	return &desktopUIExecutor{
		pending: make(map[string]chan mcpUIExecReply),
		appCtx:  appCtx,
		emit:    emit,
	}
}

func (e *desktopUIExecutor) ExecUI(ctx context.Context, cmdID string, params json.RawMessage) (json.RawMessage, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	callID := uuid.NewString()
	ch := make(chan mcpUIExecReply, 1)

	e.mu.Lock()
	e.pending[callID] = ch
	e.mu.Unlock()

	cleanup := func() {
		e.mu.Lock()
		delete(e.pending, callID)
		e.mu.Unlock()
	}

	parentCtx := context.Background()
	if e.appCtx != nil && e.appCtx() != nil {
		parentCtx = e.appCtx()
	}
	if !e.emit(parentCtx, mcpUIExecEvent, mcpUIExecRequest{
		CallID:    callID,
		CommandID: cmdID,
		Params:    params,
	}) {
		cleanup()
		return nil, mcpbridge.ErrDesktopUnavailable
	}

	select {
	case reply := <-ch:
		cleanup()
		return reply.result, reply.err
	case <-ctx.Done():
		cleanup()
		return nil, ctx.Err()
	}
}

func (e *desktopUIExecutor) Complete(callID string, resultJSON string, errMsg string) bool {
	e.mu.Lock()
	ch, ok := e.pending[callID]
	if ok {
		delete(e.pending, callID)
	}
	e.mu.Unlock()
	if !ok {
		return false
	}

	var reply mcpUIExecReply
	if msg := strings.TrimSpace(errMsg); msg != "" {
		reply.err = errors.New(msg)
	} else if trimmed := strings.TrimSpace(resultJSON); trimmed == "" {
		reply.result = json.RawMessage("null")
	} else if !json.Valid([]byte(trimmed)) {
		reply.err = mcpbridge.ErrResultUnavailable
	} else {
		reply.result = json.RawMessage(trimmed)
	}
	select {
	case ch <- reply:
	default:
	}
	return true
}

func (e *desktopUIExecutor) CancelAll(err error) {
	e.mu.Lock()
	pending := e.pending
	e.pending = make(map[string]chan mcpUIExecReply)
	e.mu.Unlock()
	for _, ch := range pending {
		select {
		case ch <- mcpUIExecReply{err: err}:
		default:
		}
	}
}

var desktopMCPBridge struct {
	mu         sync.Mutex
	executor   *desktopUIExecutor
	bridge     desktopMCPBridgeHandle
	running    bool
	command    string
	args       []string
	lastErr    string
	executable string
}

type desktopMCPBridgeHandle interface {
	Close() error
}

func (a *App) ensureMCPUIExecutor() *desktopUIExecutor {
	desktopMCPBridge.mu.Lock()
	defer desktopMCPBridge.mu.Unlock()
	if desktopMCPBridge.executor == nil {
		desktopMCPBridge.executor = newDesktopUIExecutor(func() context.Context { return a.ctx }, nil)
	}
	return desktopMCPBridge.executor
}

// CompleteMCPUIExec is called by the frontend command bridge once
// execute(commandId, params, 'ai') resolves or rejects.
func (a *App) CompleteMCPUIExec(callID string, resultJSON string, errMsg string) {
	a.ensureMCPUIExecutor().Complete(callID, resultJSON, errMsg)
}

// GetMCPConfigStatus reports the active desktop MCP launcher configuration.
func (a *App) GetMCPConfigStatus() DesktopMCPStatus {
	desktopMCPBridge.mu.Lock()
	defer desktopMCPBridge.mu.Unlock()
	status := DesktopMCPStatus{
		Running:         desktopMCPBridge.running,
		Command:         desktopMCPBridge.command,
		Args:            slices.Clone(desktopMCPBridge.args),
		AllowedCommands: AllowedDesktopUICommands(),
		Error:           desktopMCPBridge.lastErr,
	}
	if desktopMCPBridge.executable != "" {
		if err := desktopMCPExecutableError(desktopMCPBridge.executable); err != nil {
			status.Running = false
			status.Error = err.Error()
		}
	}
	return status
}

func desktopMCPExecutableError(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("Guanlan MCP companion %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Guanlan MCP companion is not a regular file: %s", path)
	}
	return nil
}
