package acpclient

import (
	"context"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

type PermissionChoice string

const (
	PermissionAllowOnce PermissionChoice = "allow_once"
	PermissionReject    PermissionChoice = "reject"
	PermissionCancel    PermissionChoice = "cancel"
)

type PermissionReason string

const (
	PermissionUserDecision    PermissionReason = "user_decision"
	PermissionNoHandler       PermissionReason = "no_handler"
	PermissionTimedOut        PermissionReason = "timeout"
	PermissionTurnCancelled   PermissionReason = "turn_cancelled"
	PermissionInvalidDecision PermissionReason = "invalid_decision"
	PermissionWrongSession    PermissionReason = "no_matching_turn"
	PermissionOverloaded      PermissionReason = "decision_handlers_busy"
)

type PermissionRequest struct {
	UIID    string
	Request acp.RequestPermissionRequest
}

type PermissionDecision struct {
	Choice   PermissionChoice
	OptionID acp.PermissionOptionId
}

// PermissionAudit is safe to log. It excludes Agent-provided tool contents and IDs.
type PermissionAudit struct {
	Choice PermissionChoice
	Reason PermissionReason
	At     time.Time
}

// PermissionBroker is the host's approval policy. Decide must observe its context
// and return promptly when it expires. Audit callbacks must return promptly.
type PermissionBroker struct {
	Timeout time.Duration
	Clock   func() time.Time
	Decide  func(context.Context, PermissionRequest) PermissionDecision
	Audit   func(PermissionAudit)
}

const defaultPermissionTimeout = 30 * time.Second
const maxPendingPermissionCallbacks = 16

type permissionBroker struct {
	PermissionBroker
	pending chan struct{}
}

func newPermissionBroker(config PermissionBroker) permissionBroker {
	if config.Timeout <= 0 {
		config.Timeout = defaultPermissionTimeout
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	return permissionBroker{PermissionBroker: config, pending: make(chan struct{}, maxPendingPermissionCallbacks)}
}

func (b permissionBroker) request(ctx context.Context, req PermissionRequest) acp.RequestPermissionResponse {
	switch {
	case ctx.Err() != nil:
		return b.finish(req.Request, PermissionDecision{Choice: PermissionCancel}, PermissionTurnCancelled)
	case b.Decide == nil:
		return b.reject(req.Request, PermissionNoHandler)
	}
	select {
	case b.pending <- struct{}{}:
	default:
		return b.reject(req.Request, PermissionOverloaded)
	}

	decisionCtx, cancel := context.WithTimeout(ctx, b.Timeout)
	defer cancel()
	decisions := make(chan PermissionDecision, 1)
	// A late reply cannot block the callback or override the timeout denial.
	go func() {
		defer func() { <-b.pending }()
		decisions <- b.Decide(decisionCtx, req)
	}()
	var decision PermissionDecision
	select {
	case decision = <-decisions:
	case <-decisionCtx.Done():
	}
	if ctx.Err() != nil {
		return b.finish(req.Request, PermissionDecision{Choice: PermissionCancel}, PermissionTurnCancelled)
	}
	if decisionCtx.Err() != nil {
		return b.reject(req.Request, PermissionTimedOut)
	}

	switch decision.Choice {
	case PermissionAllowOnce:
		if chosen(req.Request.Options, acp.PermissionOptionKindAllowOnce, decision.OptionID, true) != "" {
			return b.finish(req.Request, decision, PermissionUserDecision)
		}
	case PermissionReject, PermissionCancel:
		return b.finish(req.Request, decision, PermissionUserDecision)
	}
	return b.reject(req.Request, PermissionInvalidDecision)
}

func (b permissionBroker) reject(req acp.RequestPermissionRequest, reason PermissionReason) acp.RequestPermissionResponse {
	return b.finish(req, PermissionDecision{Choice: PermissionReject}, reason)
}

func (b permissionBroker) finish(req acp.RequestPermissionRequest, decision PermissionDecision, reason PermissionReason) acp.RequestPermissionResponse {
	if b.Audit != nil {
		b.Audit(PermissionAudit{Choice: decision.Choice, Reason: reason, At: b.Clock()})
	}
	var id acp.PermissionOptionId
	switch decision.Choice {
	case PermissionAllowOnce:
		id = chosen(req.Options, acp.PermissionOptionKindAllowOnce, decision.OptionID, true)
	case PermissionReject:
		id = chosen(req.Options, acp.PermissionOptionKindRejectOnce, "", false)
	}
	if id != "" {
		return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
			Selected: &acp.RequestPermissionOutcomeSelected{Outcome: "selected", OptionId: id},
		}}
	}
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
		Cancelled: &acp.RequestPermissionOutcomeCancelled{Outcome: "cancelled"},
	}}
}

func chosen(options []acp.PermissionOption, kind acp.PermissionOptionKind, id acp.PermissionOptionId, exact bool) acp.PermissionOptionId {
	for _, opt := range options {
		if opt.Kind != kind || opt.OptionId == "" || (exact && opt.OptionId != id) {
			continue
		}
		// A duplicated option ID is ambiguous on the wire, even when one
		// of its entries claims to be a reject option.
		count := 0
		for _, other := range options {
			if other.OptionId == opt.OptionId {
				count++
			}
		}
		if count == 1 {
			return opt.OptionId
		}
	}
	return ""
}
