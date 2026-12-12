package acpclient

import (
	"context"
	"errors"
	"sync"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

var (
	ErrEmptyPrompt   = errors.New("ACP prompt is empty")
	ErrSessionConfig = errors.New("invalid ACP session config option")
	ErrCancelTimeout = errors.New("Agent did not complete the cancelled ACP turn")
)

type promptRun struct {
	dispatched      chan struct{}
	done            chan struct{}
	written         bool
	permissions     context.Context
	stopPermissions context.CancelFunc

	mu         sync.Mutex
	cancelSent bool
}

func (s *SessionService) Prompt(ctx context.Context, uiID string, content []acp.ContentBlock) (Terminal, error) {
	failed := Terminal{Kind: EventError}
	if len(content) == 0 {
		return failed, ErrEmptyPrompt
	}
	rt := s.get(uiID)
	id, err := rt.acquire(ctx)
	if err != nil {
		return failed, err
	}
	defer rt.release()
	if err := take(ctx, rt.lifetime, s.prompts); err != nil {
		return failed, err
	}
	defer func() { <-s.prompts }()

	conn := rt.process.Connection
	request, err := acp.PrepareClientRequest[acp.PromptResponse](conn, acp.AgentMethodSessionPrompt,
		acp.PromptRequest{SessionId: id, Prompt: content})
	if err != nil {
		return failed, s.failure(rt, opPrompt, nil, err)
	}
	defer request.Abandon()

	permissionCtx, stopPermissions := context.WithCancel(rt.lifetime)
	run := &promptRun{dispatched: make(chan struct{}), done: make(chan struct{}),
		permissions: permissionCtx, stopPermissions: stopPermissions}
	rt.mu.Lock()
	if rt.closing {
		rt.mu.Unlock()
		stopPermissions()
		return failed, ErrSessionUnavailable
	}
	rt.active = run
	rt.mu.Unlock()
	defer rt.finishTurn(run)

	// Dispatch waits for the SDK writer, so a concurrent Cancel cannot send
	// the session/cancel notification ahead of the prompt.
	err = request.Dispatch(ctx, acp.DispatchOptions{})
	run.written = err == nil
	close(run.dispatched)
	if err != nil {
		if acp.RequestMayHaveBeenSubmitted(err) {
			_ = rt.dispose()
		}
		return failed, s.failure(rt, opPrompt, nil, err)
	}

	response, err := request.Wait(ctx)
	if err != nil && ctx.Err() != nil {
		cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.options.CancelGrace)
		cancelErr := rt.cancelTurn(cancelCtx, run)
		if cancelErr == nil {
			response, err = request.Wait(cancelCtx)
		}
		cancel()
		if cancelErr != nil || err != nil {
			_ = rt.dispose()
			return failed, s.failure(rt, opPrompt, ErrCancelTimeout, err)
		}
	}
	if err != nil {
		return failed, s.failure(rt, opPrompt, nil, err)
	}
	return (EventMapper{}).Terminal(response.StopReason), nil
}

func (r *sessionRuntime) acquire(ctx context.Context) (acp.SessionId, error) {
	if r == nil {
		return "", ErrSessionUnavailable
	}
	select {
	case <-r.opened:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := take(ctx, r.lifetime, r.operation); err != nil {
		return "", err
	}
	r.mu.Lock()
	id, ready := r.id, r.ready && !r.closing
	r.mu.Unlock()
	if !ready {
		r.release()
		return "", ErrSessionUnavailable
	}
	return id, nil
}

func (r *sessionRuntime) release() { <-r.operation }

func take(ctx, lifetime context.Context, semaphore chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-lifetime.Done():
		return ErrSessionUnavailable
	case semaphore <- struct{}{}:
	}
	if ctx.Err() != nil {
		<-semaphore
		return ctx.Err()
	}
	return nil
}

func (r *sessionRuntime) finishTurn(run *promptRun) {
	// Join the cancel send before exposing the session to its next prompt.
	run.mu.Lock()
	close(run.done)
	run.mu.Unlock()
	run.stopPermissions()
	r.mu.Lock()
	r.active = nil
	r.mu.Unlock()
}

// Cancel sends session/cancel for the active turn. If the Agent ignores it,
// the service closes that process after the configured grace window.
func (s *SessionService) Cancel(ctx context.Context, uiID string) error {
	rt := s.get(uiID)
	if rt == nil {
		return ErrSessionUnavailable
	}
	rt.mu.Lock()
	run := rt.active
	rt.mu.Unlock()
	if run == nil {
		return nil
	}
	cancelCtx, cancel := context.WithTimeoutCause(ctx, s.options.CancelGrace, ErrCancelTimeout)
	defer cancel()
	err := rt.cancelTurn(cancelCtx, run)
	if err != nil && errors.Is(context.Cause(cancelCtx), ErrCancelTimeout) {
		if rt.abortTurn(run) {
			_ = rt.dispose()
		}
		return s.failure(rt, opCancel, ErrCancelTimeout, nil)
	}
	return err
}

func (r *sessionRuntime) cancelTurn(ctx context.Context, run *promptRun) error {
	select {
	case <-run.dispatched:
	case <-ctx.Done():
		return ctx.Err()
	}
	if !run.written {
		return nil
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	select {
	case <-run.done:
		return nil
	default:
	}
	if run.cancelSent {
		return nil
	}
	run.stopPermissions()
	err := r.process.Connection.Cancel(ctx, acp.CancelNotification{SessionId: r.id})
	if err != nil {
		return r.service.failure(r, opCancel, nil, err)
	}
	run.cancelSent = true
	go r.awaitCancellation(run)
	return nil
}

func (r *sessionRuntime) awaitCancellation(run *promptRun) {
	timer := time.NewTimer(r.service.options.CancelGrace)
	defer timer.Stop()
	select {
	case <-run.done:
		return
	case <-timer.C:
	}
	if r.abortTurn(run) {
		r.service.diagnose(Diagnostic{Operation: opCancel})
		_ = r.dispose()
	}
}

func (r *sessionRuntime) abortTurn(run *promptRun) bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	select {
	case <-run.done:
		return false
	default:
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != run {
		return false
	}
	r.closing = true
	run.stopPermissions()
	return true
}

// Close releases the session's process and all its descendants. An active
// prompt gets a bounded protocol-cancel opportunity before shutdown.
func (s *SessionService) Close(uiID string) error {
	rt := s.get(uiID)
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	rt.closing = true
	run := rt.active
	rt.mu.Unlock()
	if run != nil {
		ctx, cancel := context.WithTimeout(context.Background(), s.options.CancelGrace)
		if rt.cancelTurn(ctx, run) == nil {
			select {
			case <-run.done:
			case <-ctx.Done():
			}
		}
		cancel()
	}
	return rt.dispose()
}

func (s *SessionService) SetConfigOption(ctx context.Context, uiID string, request acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	rt := s.get(uiID)
	id, err := rt.acquire(ctx)
	if err != nil {
		return acp.SetSessionConfigOptionResponse{}, err
	}
	defer rt.release()
	if err := request.Validate(); err != nil {
		return acp.SetSessionConfigOptionResponse{}, ErrSessionConfig
	}
	if request.Boolean != nil {
		value := *request.Boolean
		value.SessionId = id
		request.Boolean = &value
	} else {
		value := *request.ValueId
		value.SessionId = id
		request.ValueId = &value
	}
	response, err := rt.process.Connection.SetSessionConfigOption(ctx, request)
	if err != nil {
		return response, s.failure(rt, opSetConfig, nil, err)
	}
	return response, nil
}

func (s *SessionService) SetMode(ctx context.Context, uiID string, mode acp.SessionModeId) error {
	rt := s.get(uiID)
	id, err := rt.acquire(ctx)
	if err != nil {
		return err
	}
	defer rt.release()
	_, err = rt.process.Connection.SetSessionMode(ctx, acp.SetSessionModeRequest{SessionId: id, ModeId: mode})
	if err != nil {
		return s.failure(rt, opSetMode, nil, err)
	}
	return nil
}
