package acpclient

import (
	"context"
	"errors"
	"strings"

	acp "github.com/caelis-labs/acp-go-sdk"
)

// PermissionOptionView is a wire-safe summary of one ACP permission option.
type PermissionOptionView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// PermissionPromptView is emitted to the desktop UI without leaking SDK types
// outside backend/acpclient.
type PermissionPromptView struct {
	RequestID  string                 `json:"requestId"`
	UIID       string                 `json:"uiId"`
	Title      string                 `json:"title,omitempty"`
	Args       string                 `json:"args,omitempty"`
	ToolCallID string                 `json:"toolCallId,omitempty"`
	Options    []PermissionOptionView `json:"options"`
}

// DescribePermissionRequest projects an incoming ACP permission request into
// a plain UI-safe struct.
func DescribePermissionRequest(requestID string, req PermissionRequest, fallbackTitle ...string) PermissionPromptView {
	title := ""
	if req.Request.ToolCall.Title != nil {
		title = strings.TrimSpace(*req.Request.ToolCall.Title)
	}
	if title == "" && len(fallbackTitle) > 0 {
		title = fallbackTitle[0]
	}
	args := ""
	if req.Request.ToolCall.RawInput != nil {
		args = string(boundedJSON(req.Request.ToolCall.RawInput))
	}
	opts := make([]PermissionOptionView, 0, len(req.Request.Options))
	for _, opt := range req.Request.Options {
		opts = append(opts, PermissionOptionView{
			ID:   string(opt.OptionId),
			Name: opt.Name,
			Kind: string(opt.Kind),
		})
	}
	return PermissionPromptView{
		RequestID:  requestID,
		UIID:       req.UIID,
		Title:      title,
		Args:       args,
		ToolCallID: string(req.Request.ToolCall.ToolCallId),
		Options:    opts,
	}
}

// ParsePermissionDecision converts a UI reply into an acpclient decision.
func ParsePermissionDecision(choice, optionID string) PermissionDecision {
	switch PermissionChoice(strings.TrimSpace(choice)) {
	case PermissionAllowOnce:
		return PermissionDecision{
			Choice:   PermissionAllowOnce,
			OptionID: acp.PermissionOptionId(strings.TrimSpace(optionID)),
		}
	case PermissionCancel:
		return PermissionDecision{Choice: PermissionCancel}
	default:
		return PermissionDecision{Choice: PermissionReject}
	}
}

// PromptText sends a single plain-text prompt turn on an existing ACP session.
func (s *SessionService) PromptText(ctx context.Context, uiID string, text string) (Terminal, error) {
	if strings.TrimSpace(text) == "" {
		return Terminal{Kind: EventError}, ErrEmptyPrompt
	}
	return s.Prompt(ctx, uiID, []acp.ContentBlock{acp.TextBlock(text)})
}

// CloseAll terminates every active ACP session managed by this service.
func (s *SessionService) CloseAll() error {
	s.mu.Lock()
	ids := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	var errs []error
	for _, id := range ids {
		if err := s.Close(id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
