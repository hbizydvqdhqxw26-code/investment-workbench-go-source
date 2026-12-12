package acpclient

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

var (
	ErrProtocolVersion         = errors.New("Agent selected an unsupported ACP protocol version")
	ErrSessionExists           = errors.New("UI session already owns an ACP binding")
	ErrSessionUnavailable      = errors.New("ACP session is unavailable")
	ErrSessionLimit            = errors.New("ACP process limit reached")
	ErrBindingMismatch         = errors.New("ACP restore requires the original UI session, Agent and working directory")
	ErrRestoreUnsupported      = errors.New("Agent does not advertise the requested restore operation")
	ErrMCPCapability           = errors.New("Agent does not support the requested MCP transport")
	ErrMCPConfig               = errors.New("invalid ACP MCP server declaration")
	ErrSystemPromptUnsupported = errors.New("Agent does not admit the requested system prompt mode")
	ErrDisconnected            = errors.New("ACP transport disconnected; turn outcome is unknown")
	ErrProcessCleanup          = errors.New("ACP process shutdown reported an error")
	ErrSessionID               = errors.New("Agent returned an empty ACP session ID")
)

const authRequiredCode = -32000

type SessionState string

const (
	SessionNew           SessionState = "new"
	SessionLoaded        SessionState = "loaded"
	SessionResumed       SessionState = "resumed"
	SessionRestoreFailed SessionState = "restore_failed"
)

type RestoreMode string

const (
	RestoreLoad   RestoreMode = "load"
	RestoreResume RestoreMode = "resume"
)

type Binding struct {
	UIID            string
	AgentID         string
	Version         string
	CWD             string
	SessionID       acp.SessionId
	State           SessionState
	CapabilityStage CapabilityStage
	Capabilities    acp.AgentCapabilities
	ConfigOptions   []acp.SessionConfigOption
	Modes           *acp.SessionModeState
}

type SessionRequest struct {
	UIID         string
	AgentID      string
	Launch       LaunchSpec
	MCPServers   []acp.McpServer
	SystemPrompt *acp.SystemPrompt
}

type ServiceOptions struct {
	Launcher      LaunchFactory
	Permission    PermissionBroker
	MaxSessions   int
	MaxPrompts    int
	CancelGrace   time.Duration
	ShutdownGrace time.Duration
	// Emit and Diagnostic may be called on SDK goroutines. They must return
	// promptly and must not synchronously invoke service operations.
	Emit       func(Event)
	Diagnostic func(Diagnostic)
}

const (
	defaultMaxSessions   = 4
	defaultMaxPrompts    = 2
	defaultCancelGrace   = 2 * time.Second
	defaultShutdownGrace = 3 * time.Second
)

type SessionService struct {
	options    ServiceOptions
	permission permissionBroker
	prompts    chan struct{}
	mu         sync.Mutex
	sessions   map[string]*sessionRuntime
}

type sessionRuntime struct {
	service      *SessionService
	uiID         string
	process      *stdio.ClientProcess
	stderr       stderrCounter
	stopOpening  context.CancelFunc
	lifetime     context.Context
	stopLifetime context.CancelFunc
	opened       chan struct{}
	operation    chan struct{}
	cleanup      sync.Once
	cleanupErr   error

	mu      sync.Mutex
	id      acp.SessionId
	phase   EventPhase
	ready   bool
	closing bool
	active  *promptRun
}

func NewSessionService(opts ServiceOptions) *SessionService {
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = defaultMaxSessions
	}
	if opts.MaxPrompts <= 0 {
		opts.MaxPrompts = defaultMaxPrompts
	}
	if opts.CancelGrace <= 0 {
		opts.CancelGrace = defaultCancelGrace
	}
	if opts.ShutdownGrace <= 0 {
		opts.ShutdownGrace = defaultShutdownGrace
	}
	if opts.Permission.Audit == nil {
		opts.Permission.Audit = func(a PermissionAudit) {
			slog.Info("ACP permission decision", "choice", a.Choice, "reason", a.Reason, "at", a.At)
		}
	}
	return &SessionService{options: opts, permission: newPermissionBroker(opts.Permission),
		prompts: make(chan struct{}, opts.MaxPrompts), sessions: make(map[string]*sessionRuntime)}
}

// NewSession creates a fresh binding. On Windows launches are the existing
// mcpbridge.LaunchConfig values. Only the Agent starts the declared MCP command.
func (s *SessionService) NewSession(ctx context.Context, req SessionRequest, launches map[string]MCPLaunchConfig) (Binding, error) {
	req.MCPServers = slices.Clone(req.MCPServers)
	for _, name := range slices.Sorted(maps.Keys(launches)) {
		launch := launches[name]
		req.MCPServers = append(req.MCPServers, acp.McpServer{Stdio: &acp.McpServerStdio{
			Name: name, Command: launch.Command, Args: slices.Clone(launch.Args), Env: []acp.EnvVariable{},
		}})
	}
	return s.open(ctx, req, Binding{}, "")
}

// Restore requests the specified continuation mode once. The returned binding
// retains its prior ACP ID on failure, and the caller can explicitly create a
// fresh session if it chooses.
func (s *SessionService) Restore(ctx context.Context, req SessionRequest, previous Binding, mode RestoreMode) (Binding, error) {
	previous.State = SessionRestoreFailed
	if previous.UIID != req.UIID || previous.AgentID != req.AgentID || previous.SessionID == "" ||
		filepath.Clean(previous.CWD) != filepath.Clean(req.Launch.CWD) {
		return previous, s.failure(nil, restoreOperation(mode), ErrBindingMismatch, nil)
	}
	if mode != RestoreLoad && mode != RestoreResume {
		return previous, s.failure(nil, restoreOperation(mode), ErrRestoreUnsupported, nil)
	}
	return s.open(ctx, req, previous, mode)
}

func restoreOperation(mode RestoreMode) Operation {
	if mode == RestoreLoad {
		return opLoad
	}
	return opResume
}

func (s *SessionService) open(ctx context.Context, req SessionRequest, binding Binding, mode RestoreMode) (Binding, error) {
	if strings.TrimSpace(req.UIID) == "" || strings.TrimSpace(req.AgentID) == "" {
		return binding, s.failure(nil, opLaunch, ErrBindingMismatch, nil)
	}
	command, err := s.options.Launcher.Resolve(req.Launch)
	if err != nil {
		return binding, s.failure(nil, opLaunch, err, nil)
	}
	openCtx, stopOpening := context.WithCancel(ctx)
	defer stopOpening()
	if err := openCtx.Err(); err != nil {
		return binding, err
	}
	rt, err := s.reserve(req.UIID, binding.SessionID, mode, stopOpening)
	if err != nil {
		return binding, s.failure(nil, opLaunch, err, nil)
	}
	keep := false
	defer func() {
		close(rt.opened)
		if !keep {
			_ = rt.dispose()
		}
	}()

	command.Stderr = &rt.stderr
	// A descendant can inherit stderr and keep exec.Cmd.Wait's copy
	// goroutine alive after the direct Agent exits. Bound that drain so
	// the SDK can release the process tree even when stdout also stays open.
	command.WaitDelay = s.options.ShutdownGrace
	proc, err := startClient(rt.lifetime, rt, command, acp.ConnectionOptions{
		Logger: slog.New(sdkDiagnostics{emit: s.diagnose}),
	})
	if err != nil {
		return binding, s.failure(rt, opLaunch, nil, err)
	}
	rt.process = proc
	conn := proc.Connection
	init, err := conn.Initialize(openCtx, acp.InitializeRequest{
		ProtocolVersion: acp.WireProtocolVersion,
		ClientInfo:      &acp.Implementation{Name: "guanlan", Version: "1"},
		ClientCapabilities: acp.ClientCapabilities{
			Plan: &acp.PlanCapabilities{},
			Session: &acp.ClientSessionCapabilities{
				Compaction: &acp.CompactionCapabilities{},
				Notices:    &acp.NoticeCapabilities{},
			},
		},
	})
	if err != nil {
		return binding, s.failure(rt, opInitialize, nil, err)
	}
	if init.ProtocolVersion != acp.WireProtocolVersion {
		return binding, s.failure(rt, opInitialize, ErrProtocolVersion, nil)
	}

	op := opNew
	if mode != "" {
		op = restoreOperation(mode)
	}
	if err := validateSessionOptions(req, init.AgentCapabilities); err != nil {
		return binding, s.failure(rt, op, err, nil)
	}
	updated, err := rt.bind(openCtx, req, binding.SessionID, command.Dir, init, mode)
	if err != nil {
		return binding, err
	}

	rt.mu.Lock()
	if rt.closing || openCtx.Err() != nil {
		rt.mu.Unlock()
		return binding, s.failure(rt, op, context.Canceled, nil)
	}
	rt.phase, rt.ready = PhaseLive, true
	rt.mu.Unlock()
	keep = true
	go rt.watch()
	return updated, nil
}

func (s *SessionService) reserve(uiID string, id acp.SessionId, mode RestoreMode, stopOpening context.CancelFunc) (*sessionRuntime, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[uiID]; exists {
		return nil, ErrSessionExists
	}
	if len(s.sessions) >= s.options.MaxSessions {
		return nil, ErrSessionLimit
	}
	lifetime, cancel := context.WithCancel(context.Background())
	phase := PhaseLive
	if mode == RestoreLoad {
		phase = PhaseReplay
	}
	rt := &sessionRuntime{service: s, uiID: uiID, id: id, phase: phase, stopOpening: stopOpening,
		lifetime: lifetime, stopLifetime: cancel, opened: make(chan struct{}), operation: make(chan struct{}, 1)}
	s.sessions[uiID] = rt
	return rt, nil
}

func validateSessionOptions(req SessionRequest, caps acp.AgentCapabilities) error {
	if prompt := req.SystemPrompt; prompt != nil {
		capability := caps.SessionCapabilities.SystemPrompt
		if capability == nil || (prompt.Mode != acp.SystemPromptModeAppend &&
			(prompt.Mode != acp.SystemPromptModeOverride || capability.Mode == nil || capability.Mode.Override == nil)) {
			return ErrSystemPromptUnsupported
		}
	}
	names := make(map[string]bool, len(req.MCPServers))
	for _, server := range req.MCPServers {
		if err := server.Validate(); err != nil {
			return ErrMCPConfig
		}
		var name string
		switch {
		case server.Stdio != nil:
			name = server.Stdio.Name
			if !filepath.IsAbs(server.Stdio.Command) {
				return ErrMCPConfig
			}
		case server.Http != nil:
			name = server.Http.Name
			if !caps.McpCapabilities.Http {
				return ErrMCPCapability
			}
		case server.Sse != nil:
			name = server.Sse.Name
			if !caps.McpCapabilities.Sse {
				return ErrMCPCapability
			}
		}
		if strings.TrimSpace(name) == "" || names[name] {
			return ErrMCPConfig
		}
		names[name] = true
	}
	return nil
}

func (r *sessionRuntime) bind(ctx context.Context, req SessionRequest, id acp.SessionId, cwd string, init acp.InitializeResponse, mode RestoreMode) (Binding, error) {
	binding := Binding{
		UIID: req.UIID, AgentID: req.AgentID, CWD: cwd, SessionID: id,
		Capabilities: init.AgentCapabilities, CapabilityStage: CapabilityAdvertised,
	}
	if init.AgentInfo != nil {
		binding.Version = init.AgentInfo.Version
	}
	servers := req.MCPServers
	if servers == nil {
		servers = []acp.McpServer{}
	}
	conn := r.process.Connection
	var op Operation
	var err error
	switch mode {
	case RestoreLoad:
		op = opLoad
		if !init.AgentCapabilities.LoadSession {
			return Binding{}, r.service.failure(r, op, ErrRestoreUnsupported, nil)
		}
		var response acp.LoadSessionResponse
		response, err = conn.LoadSession(ctx, acp.LoadSessionRequest{
			SessionId: id, Cwd: cwd, McpServers: servers, SystemPrompt: req.SystemPrompt,
		})
		binding.State, binding.ConfigOptions, binding.Modes = SessionLoaded, response.ConfigOptions, response.Modes
	case RestoreResume:
		op = opResume
		if init.AgentCapabilities.SessionCapabilities.Resume == nil {
			return Binding{}, r.service.failure(r, op, ErrRestoreUnsupported, nil)
		}
		var response acp.ResumeSessionResponse
		response, err = conn.ResumeSession(ctx, acp.ResumeSessionRequest{
			SessionId: id, Cwd: cwd, McpServers: servers, SystemPrompt: req.SystemPrompt,
		})
		binding.State, binding.ConfigOptions, binding.Modes = SessionResumed, response.ConfigOptions, response.Modes
	default:
		op = opNew
		var response acp.NewSessionResponse
		response, err = conn.NewSessionWithResponseHook(ctx, acp.NewSessionRequest{
			Cwd: cwd, McpServers: servers, SystemPrompt: req.SystemPrompt,
		}, func(_ context.Context, response acp.NewSessionResponse) error {
			if strings.TrimSpace(string(response.SessionId)) == "" {
				return ErrSessionID
			}
			r.mu.Lock()
			r.id = response.SessionId
			r.mu.Unlock()
			return nil
		})
		binding.SessionID, binding.State = response.SessionId, SessionNew
		binding.ConfigOptions, binding.Modes = response.ConfigOptions, response.Modes
	}
	if err != nil {
		if rpcCode(err) == authRequiredCode {
			r.service.diagnose(Diagnostic{Operation: op, RPCCode: rpcCode(err)})
			return Binding{}, &AuthRequiredError{Methods: authMethods(init.AuthMethods)}
		}
		return Binding{}, r.service.failure(r, op, nil, err)
	}
	return binding, nil
}

func (s *SessionService) get(uiID string) *sessionRuntime {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[uiID]
}

func (r *sessionRuntime) watch() {
	<-r.process.Connection.Done()
	r.mu.Lock()
	unexpected := !r.closing
	r.mu.Unlock()
	if unexpected {
		r.service.diagnose(Diagnostic{Operation: opDisconnect})
	}
	_ = r.dispose()
}

func (r *sessionRuntime) dispose() error {
	r.cleanup.Do(func() {
		r.mu.Lock()
		r.closing = true
		r.mu.Unlock()
		r.stopOpening()
		<-r.opened
		if r.process != nil {
			ctx, cancel := context.WithTimeout(context.Background(), r.service.options.ShutdownGrace)
			if err := r.process.Shutdown(ctx); err != nil && !isExpectedShutdownExit(err) {
				r.cleanupErr = r.service.failure(r, opClose, ErrProcessCleanup, nil)
			}
			cancel()
		}
		r.stopLifetime()
		if n := r.stderr.bytes.Load(); n != 0 {
			r.service.diagnose(Diagnostic{Operation: opClose, StderrBytes: n})
		}
		r.service.mu.Lock()
		delete(r.service.sessions, r.uiID)
		r.service.mu.Unlock()
	})
	return r.cleanupErr
}

// isExpectedShutdownExit reports whether err from ClientProcess.Shutdown only
// reflects a non-zero exit status or graceful-deadline fallback whose forced
// process-tree termination succeeded without pipe/job errors.
func isExpectedShutdownExit(err error) bool {
	if err == nil {
		return true
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, sub := range multi.Unwrap() {
			if !isExpectedShutdownExit(sub) {
				return false
			}
		}
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr)
}

func (s *SessionService) diagnose(d Diagnostic) {
	if s.options.Diagnostic != nil {
		s.options.Diagnostic(d)
		return
	}
	slog.Debug("ACP diagnostic", "operation", d.Operation, "rpc_code", d.RPCCode, "stderr_bytes", d.StderrBytes)
}

func (s *SessionService) failure(rt *sessionRuntime, op Operation, cause, source error) error {
	code := rpcCode(source)
	if cause == nil {
		switch {
		case errors.Is(source, context.Canceled):
			cause = context.Canceled
		case errors.Is(source, context.DeadlineExceeded):
			cause = context.DeadlineExceeded
		case errors.Is(source, ErrSessionID):
			cause = ErrSessionID
		case errors.Is(source, acp.ErrPeerClosed), errors.Is(source, acp.ErrConnectionClosed):
			cause = ErrDisconnected
		}
	}
	diagnostic := Diagnostic{Operation: op, RPCCode: code}
	if rt != nil {
		diagnostic.StderrBytes = rt.stderr.bytes.Load()
	}
	s.diagnose(diagnostic)
	return &safeOperationError{op: op, code: code, cause: cause}
}

func (r *sessionRuntime) SessionUpdate(_ context.Context, notification acp.SessionNotification) error {
	r.mu.Lock()
	matches, phase := r.id != "" && r.id == notification.SessionId && !r.closing, r.phase
	r.mu.Unlock()
	if matches && r.service.options.Emit != nil {
		if event, ok := (EventMapper{}).Update(r.uiID, phase, notification); ok {
			r.service.options.Emit(event)
		}
	}
	return nil
}

func (r *sessionRuntime) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	r.mu.Lock()
	run := r.active
	matches := r.ready && r.id == req.SessionId && run != nil
	closing := r.closing
	r.mu.Unlock()
	broker := r.service.permission
	if !matches {
		return broker.reject(req, PermissionWrongSession), nil
	}
	if closing {
		return broker.finish(req, PermissionDecision{Choice: PermissionCancel}, PermissionTurnCancelled), nil
	}
	decisionCtx, cancel := context.WithCancel(run.permissions)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	if ctx.Err() != nil {
		cancel()
	}
	return broker.request(decisionCtx, PermissionRequest{UIID: r.uiID, Request: req}), nil
}
