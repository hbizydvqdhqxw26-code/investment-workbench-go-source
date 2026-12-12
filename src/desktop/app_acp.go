package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"go-stock/backend/acpclient"
	"go-stock/backend/apppath"
	"go-stock/backend/chat"
	"go-stock/backend/data"

	"github.com/google/uuid"
)

const acpPermissionEvent = "acp:permission"

type pendingPermissionEntry struct {
	ch        chan acpclient.PermissionDecision
	toolKey   string
	view      acpclient.PermissionPromptView
	needTitle bool
	needArgs  bool
	started   bool
	emitting  bool
	dirty     bool
}

type acpDesktopRuntime struct {
	mu      sync.Mutex
	service *acpclient.SessionService
	// activeTurn maps ACP UI session ID → active sidebar turn ID for ai:chat events.
	activeTurn map[string]string
	// listeners allows internal callers (e.g. workflow AgentExecutor) to collect live events.
	listeners map[string]func(acpclient.Event)
	// pendingPermissions maps permission request ID → active prompt state.
	pendingPermissions map[string]*pendingPermissionEntry
	toolCalls          map[string]map[string]*acpclient.ToolCallSnapshot
	appCtx             func() context.Context
	emitEvent          func(context.Context, string, ...any) bool
	launchMCP          func() map[string]acpclient.MCPLaunchConfig
}

var desktopACP struct {
	mu      sync.Mutex
	runtime *acpDesktopRuntime
}

func newACPDesktopRuntime(
	appCtx func() context.Context,
	emitEvent func(context.Context, string, ...any) bool,
	launchMCP func() map[string]acpclient.MCPLaunchConfig,
) *acpDesktopRuntime {
	if emitEvent == nil {
		emitEvent = data.EmitEvent
	}
	if launchMCP == nil {
		launchMCP = desktopMCPLaunchMap
	}
	rt := &acpDesktopRuntime{
		activeTurn:         make(map[string]string),
		listeners:          make(map[string]func(acpclient.Event)),
		pendingPermissions: make(map[string]*pendingPermissionEntry),
		toolCalls:          make(map[string]map[string]*acpclient.ToolCallSnapshot),
		appCtx:             appCtx,
		emitEvent:          emitEvent,
		launchMCP:          launchMCP,
	}
	rt.service = acpclient.NewSessionService(acpclient.ServiceOptions{
		Emit: rt.handleEvent,
		Permission: acpclient.PermissionBroker{
			Decide: rt.decidePermission,
		},
	})
	return rt
}

func (r *acpDesktopRuntime) currentAppCtx() context.Context {
	if r.appCtx != nil && r.appCtx() != nil {
		return r.appCtx()
	}
	return context.Background()
}

func applyToolSnapshotToPermission(entry *pendingPermissionEntry, snap *acpclient.ToolCallSnapshot) bool {
	if entry == nil || snap == nil {
		return false
	}
	changed := false
	if entry.needTitle {
		if name := snap.DisplayName(); name != "" && entry.view.Title != name {
			entry.view.Title = name
			changed = true
		}
	}
	if entry.needArgs {
		if snap.ArgsJSON != "" && snap.ArgsJSON != "{}" && entry.view.Args != snap.ArgsJSON {
			entry.view.Args = snap.ArgsJSON
			changed = true
		}
	}
	return changed
}

// flushPermissionPrompt emits the latest view for reqID without holding r.mu
// across emitEvent, preserving strict monotonic order when tool_call arrives
// concurrently with or after session/request_permission.
func (r *acpDesktopRuntime) flushPermissionPrompt(reqID string, start bool) (emitted bool, failed bool) {
	for {
		r.mu.Lock()
		entry := r.pendingPermissions[reqID]
		if entry == nil {
			r.mu.Unlock()
			return emitted, false
		}
		if start {
			entry.started = true
			start = false
		} else if !entry.started {
			r.mu.Unlock()
			return emitted, false
		}
		if entry.emitting || !entry.dirty {
			r.mu.Unlock()
			return emitted, false
		}
		entry.emitting = true
		entry.dirty = false
		view := entry.view
		r.mu.Unlock()

		ok := r.emitEvent(r.currentAppCtx(), acpPermissionEvent, view)

		r.mu.Lock()
		if cur := r.pendingPermissions[reqID]; cur == entry {
			cur.emitting = false
		}
		r.mu.Unlock()

		if !ok {
			return emitted, true
		}
		emitted = true
	}
}

func (r *acpDesktopRuntime) handleEvent(ev acpclient.Event) {
	if ev.Phase != acpclient.PhaseLive {
		return
	}
	r.mu.Lock()
	listener := r.listeners[ev.UIID]
	turnID := r.activeTurn[ev.UIID]
	var snap *acpclient.ToolCallSnapshot
	var flushPermIDs []string
	if ev.Kind == acpclient.EventTool && (turnID != "" || listener != nil || len(r.pendingPermissions) > 0) {
		if r.toolCalls[ev.UIID] == nil {
			r.toolCalls[ev.UIID] = make(map[string]*acpclient.ToolCallSnapshot)
		}
		id := acpclient.ToolCallID(ev)
		if merged, ok := acpclient.ApplyToolCallUpdate(r.toolCalls[ev.UIID][id], ev); ok {
			snap = merged
			r.toolCalls[ev.UIID][id] = snap
			toolKey := ev.UIID + "\x00" + id
			for reqID, entry := range r.pendingPermissions {
				if entry.toolKey != toolKey {
					continue
				}
				if snap.IsTerminal {
					select {
					case entry.ch <- acpclient.PermissionDecision{Choice: acpclient.PermissionCancel}:
					default:
					}
					delete(r.pendingPermissions, reqID)
					continue
				}
				if applyToolSnapshotToPermission(entry, snap) {
					entry.dirty = true
					if entry.started {
						flushPermIDs = append(flushPermIDs, reqID)
					}
				}
			}
		}
	}
	r.mu.Unlock()

	if listener != nil {
		listener(ev)
	}
	if turnID != "" {
		if ce, ok := mapACPEventToChat(turnID, ev, snap); ok {
			r.emitEvent(r.currentAppCtx(), "ai:chat", ce)
		}
	}
	for _, reqID := range flushPermIDs {
		r.flushPermissionPrompt(reqID, false)
	}
}

func mapACPEventToChat(turnID string, ev acpclient.Event, snap *acpclient.ToolCallSnapshot) (chat.Event, bool) {
	ce := chat.Event{ID: turnID, ACPKind: string(ev.Kind), Payload: acpclient.UpdateRawJSON(ev), Text: acpclient.SummarizeUpdate(ev)}
	switch ev.Kind {
	case acpclient.EventDelta, acpclient.EventReasoning:
		text, plain := acpclient.MessageText(ev)
		if plain && text == "" {
			return chat.Event{}, false
		}
		ce.Text = text
		ce.Type = "acp_event"
		if plain {
			ce.Type = string(ev.Kind)
		}
	case acpclient.EventNotice:
		ce.Type = "step"
	case acpclient.EventTool:
		if snap == nil {
			return chat.Event{}, false
		}
		ce.Type, ce.CallID, ce.Name, ce.Args, ce.Result = "tool", snap.ID, snap.DisplayName(), snap.ArgsJSON, snap.ResultText
		switch snap.Status {
		case "completed":
			ce.Status = "ok"
		case "failed":
			ce.Status, ce.Error = "error", snap.ResultText
			if ce.Error == "" {
				ce.Error = "工具调用失败"
			}
		default:
			ce.Status = "running"
		}
	case acpclient.EventContext:
		u := acpclient.UsageOf(ev)
		compressing := false
		ce.Type, ce.Used, ce.Limit, ce.Compressing = "context", &u.Used, &u.Size, &compressing
	case acpclient.EventPlan, acpclient.EventConfig, acpclient.EventCommands,
		acpclient.EventSessionInfo, acpclient.EventUserMessage, acpclient.EventCompaction,
		acpclient.EventSubagent, acpclient.EventSessionMessage:
		ce.Type = "acp_event"
	default:
		return chat.Event{}, false
	}
	return ce, true
}

func (r *acpDesktopRuntime) decidePermission(ctx context.Context, req acpclient.PermissionRequest) acpclient.PermissionDecision {
	reqID := uuid.NewString()
	ch := make(chan acpclient.PermissionDecision, 1)

	r.mu.Lock()
	view := acpclient.DescribePermissionRequest(reqID, req)
	entry := &pendingPermissionEntry{
		ch:        ch,
		toolKey:   req.UIID + "\x00" + view.ToolCallID,
		view:      view,
		needTitle: view.Title == "",
		needArgs:  view.Args == "" || view.Args == "{}",
		dirty:     true,
	}
	if snap := r.toolCalls[req.UIID][view.ToolCallID]; snap != nil {
		if snap.IsTerminal {
			r.mu.Unlock()
			return acpclient.PermissionDecision{Choice: acpclient.PermissionCancel}
		}
		applyToolSnapshotToPermission(entry, snap)
	}
	r.pendingPermissions[reqID] = entry
	r.mu.Unlock()

	cleanup := func() {
		r.mu.Lock()
		delete(r.pendingPermissions, reqID)
		r.mu.Unlock()
	}

	if _, failed := r.flushPermissionPrompt(reqID, true); failed {
		cleanup()
		return acpclient.PermissionDecision{Choice: acpclient.PermissionReject}
	}

	select {
	case decision := <-ch:
		cleanup()
		return decision
	case <-ctx.Done():
		cleanup()
		return acpclient.PermissionDecision{Choice: acpclient.PermissionCancel}
	}
}

func (r *acpDesktopRuntime) respondPermission(requestID, choice, optionID string) bool {
	r.mu.Lock()
	entry, ok := r.pendingPermissions[requestID]
	if ok {
		delete(r.pendingPermissions, requestID)
	}
	r.mu.Unlock()
	if !ok {
		return false
	}
	decision := acpclient.ParsePermissionDecision(choice, optionID)
	select {
	case entry.ch <- decision:
	default:
	}
	return true
}

func (r *acpDesktopRuntime) subscribe(uiID string, fn func(acpclient.Event)) func() {
	r.mu.Lock()
	r.listeners[uiID] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.listeners, uiID)
		delete(r.toolCalls, uiID)
		r.mu.Unlock()
	}
}

func (r *acpDesktopRuntime) closeAll() error {
	r.mu.Lock()
	pending := r.pendingPermissions
	r.pendingPermissions = make(map[string]*pendingPermissionEntry)
	r.toolCalls = make(map[string]map[string]*acpclient.ToolCallSnapshot)
	r.activeTurn = make(map[string]string)
	r.mu.Unlock()
	for _, entry := range pending {
		select {
		case entry.ch <- acpclient.PermissionDecision{Choice: acpclient.PermissionCancel}:
		default:
		}
	}
	return r.service.CloseAll()
}

func (a *App) ensureACPRuntime() *acpDesktopRuntime {
	desktopACP.mu.Lock()
	defer desktopACP.mu.Unlock()
	if desktopACP.runtime == nil {
		desktopACP.runtime = newACPDesktopRuntime(func() context.Context { return a.ctx }, nil, nil)
	}
	return desktopACP.runtime
}

func (a *App) stopDesktopACPSessions() {
	desktopACP.mu.Lock()
	rt := desktopACP.runtime
	desktopACP.runtime = nil
	desktopACP.mu.Unlock()
	if rt != nil {
		_ = rt.closeAll()
	}
}

// defaultACPWorkspaceDir returns the desktop workspace directory and ensures it
// exists so LaunchFactory.Resolve always sees a valid absolute working directory.
func defaultACPWorkspaceDir() (string, error) {
	dir := filepath.Join(apppath.DataDir(), "workspace")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("prepare ACP workspace directory: %w", err)
	}
	return dir, nil
}

// resolveACPLaunchSpec fills omitted Argv from the built-in catalog by agentID
// and defaults an empty CWD to the desktop workspace directory.
func resolveACPLaunchSpec(agentID string, launch acpclient.LaunchSpec) (acpclient.LaunchSpec, error) {
	resolved := launch
	resolved.Argv = slices.Clone(launch.Argv)
	if len(resolved.Argv) == 0 && strings.TrimSpace(agentID) != "" {
		if decl, ok := (acpclient.AgentCatalog{}).LookupBuiltin(agentID); ok {
			resolved.Argv = slices.Clone(decl.Argv)
		}
	}
	if strings.TrimSpace(resolved.CWD) == "" {
		dir, err := defaultACPWorkspaceDir()
		if err != nil {
			return acpclient.LaunchSpec{}, err
		}
		resolved.CWD = dir
	}
	return resolved, nil
}

// ListACPAgents returns the static catalog of supported ACP agents.
func (a *App) ListACPAgents() []acpclient.AgentDeclaration {
	return acpclient.AgentCatalog{}.Builtins()
}

// ProbeACPAgents checks whether each built-in ACP agent executable is available
// on this host without spawning any agent subprocess.
func (a *App) ProbeACPAgents() []acpclient.AgentProbeStatus {
	cwd, err := defaultACPWorkspaceDir()
	if err != nil {
		cwd = ""
	}
	return acpclient.AgentCatalog{}.Probe(cwd, acpclient.LaunchFactory{})
}

// ACPChatStream runs one sidebar conversation turn over ACP and emits chat.Event
// messages on ai:chat so the existing frontend chat stream can consume it.
func (a *App) ACPChatStream(turnID, sessionID, agentID string, launch acpclient.LaunchSpec, prompt string) {
	rt := a.ensureACPRuntime()
	parent := rt.currentAppCtx()

	publish := func(ev chat.Event) {
		ev.ID = turnID
		rt.emitEvent(parent, "ai:chat", ev)
	}
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(prompt) == "" {
		publish(chat.Event{Type: "error", Error: "ACP 会话 ID 或提示词为空"})
		return
	}

	rt.mu.Lock()
	rt.activeTurn[sessionID] = turnID
	rt.toolCalls[sessionID] = make(map[string]*acpclient.ToolCallSnapshot)
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		if rt.activeTurn[sessionID] == turnID {
			delete(rt.activeTurn, sessionID)
			delete(rt.toolCalls, sessionID)
			for reqID, entry := range rt.pendingPermissions {
				if strings.HasPrefix(entry.toolKey, sessionID+"\x00") {
					select {
					case entry.ch <- acpclient.PermissionDecision{Choice: acpclient.PermissionCancel}:
					default:
					}
					delete(rt.pendingPermissions, reqID)
				}
			}
		}
		rt.mu.Unlock()
	}()

	terminal, err := rt.service.PromptText(parent, sessionID, prompt)
	if errors.Is(err, acpclient.ErrSessionUnavailable) {
		resolvedLaunch, resolveErr := resolveACPLaunchSpec(agentID, launch)
		if resolveErr != nil {
			publish(chat.Event{Type: "error", Error: fmt.Sprintf("启动 ACP 会话失败：%v", resolveErr)})
			return
		}
		_, openErr := rt.service.NewSession(parent, acpclient.SessionRequest{
			UIID:    sessionID,
			AgentID: agentID,
			Launch:  resolvedLaunch,
		}, rt.launchMCP())
		if openErr != nil {
			publish(chat.Event{Type: "error", Error: fmt.Sprintf("启动 ACP 会话失败：%v", openErr)})
			return
		}
		terminal, err = rt.service.PromptText(parent, sessionID, prompt)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			publish(chat.Event{Type: "cancelled"})
			return
		}
		publish(chat.Event{Type: "error", Error: err.Error()})
		return
	}
	switch terminal.Kind {
	case acpclient.EventDone:
		publish(chat.Event{Type: "done"})
	case acpclient.EventCancelled:
		publish(chat.Event{Type: "cancelled"})
	default:
		publish(chat.Event{Type: "error", Error: fmt.Sprintf("ACP 异常结束：%s", terminal.StopReason)})
	}
}

// CancelACPChat sends protocol-level session/cancel to an active ACP turn.
func (a *App) CancelACPChat(sessionID string) error {
	rt := a.ensureACPRuntime()
	return rt.service.Cancel(rt.currentAppCtx(), sessionID)
}

// CloseACPSession tears down one ACP session and its subprocess tree.
func (a *App) CloseACPSession(sessionID string) error {
	return a.ensureACPRuntime().service.Close(sessionID)
}

// RespondACPPermission delivers the user's permission decision for acp:permission.
func (a *App) RespondACPPermission(requestID, choice, optionID string) bool {
	return a.ensureACPRuntime().respondPermission(requestID, choice, optionID)
}
