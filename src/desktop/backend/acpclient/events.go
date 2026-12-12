package acpclient

import acp "github.com/caelis-labs/acp-go-sdk"

type EventKind string

const (
	EventDelta          EventKind = "delta"
	EventReasoning      EventKind = "reasoning"
	EventTool           EventKind = "tool"
	EventPlan           EventKind = "plan"
	EventContext        EventKind = "context"
	EventConfig         EventKind = "config"
	EventCommands       EventKind = "commands"
	EventSessionInfo    EventKind = "session_info"
	EventUserMessage    EventKind = "user_message"
	EventNotice         EventKind = "notice"
	EventCompaction     EventKind = "compaction"
	EventSubagent       EventKind = "subagent"
	EventSessionMessage EventKind = "session_message"
	EventDone           EventKind = "done"
	EventCancelled      EventKind = "cancelled"
	EventError          EventKind = "error"
)

type EventPhase string

const (
	PhaseLive   EventPhase = "live"
	PhaseReplay EventPhase = "replay"
)

// Event retains the SDK's full typed payload, including tool IDs, rich content,
// dynamic config options and nullable usage fields. Text is a streaming convenience.
type Event struct {
	UIID      string
	SessionID acp.SessionId
	Phase     EventPhase
	Kind      EventKind
	Text      string
	Update    acp.SessionUpdate
}

type Terminal struct {
	Kind       EventKind
	StopReason acp.StopReason
}

type EventMapper struct{}

func (EventMapper) Update(uiID string, phase EventPhase, notification acp.SessionNotification) (Event, bool) {
	update := notification.Update
	event := Event{UIID: uiID, SessionID: notification.SessionId, Phase: phase, Update: update}
	switch {
	case update.AgentMessageChunk != nil:
		event.Kind, event.Text = EventDelta, textOf(update.AgentMessageChunk.Content)
	case update.AgentThoughtChunk != nil:
		event.Kind, event.Text = EventReasoning, textOf(update.AgentThoughtChunk.Content)
	case update.UserMessageChunk != nil:
		event.Kind, event.Text = EventUserMessage, textOf(update.UserMessageChunk.Content)
	case update.ToolCall != nil || update.ToolCallUpdate != nil:
		event.Kind = EventTool
	case update.Plan != nil || update.PlanUpdate != nil || update.PlanRemoved != nil:
		event.Kind = EventPlan
	case update.UsageUpdate != nil:
		event.Kind = EventContext
	case update.ConfigOptionUpdate != nil || update.CurrentModeUpdate != nil:
		event.Kind = EventConfig
	case update.AvailableCommandsUpdate != nil:
		event.Kind = EventCommands
	case update.SessionInfoUpdate != nil:
		event.Kind = EventSessionInfo
	case update.Notice != nil:
		event.Kind = EventNotice
		event.Text = SummarizeUpdate(event)
	case update.CompactionUpdate != nil || update.CompactionSummaryChunk != nil:
		event.Kind = EventCompaction
	case update.SubagentUpdate != nil:
		event.Kind = EventSubagent
	case update.SessionMessage != nil || update.SessionMessageChunk != nil:
		event.Kind = EventSessionMessage
	default:
		return Event{}, false
	}
	return event, true
}

func textOf(block acp.ContentBlock) string {
	return DescribeContentBlock(block)
}

func (EventMapper) Terminal(reason acp.StopReason) Terminal {
	kind := EventError
	switch reason {
	case acp.StopReasonEndTurn:
		kind = EventDone
	case acp.StopReasonCancelled:
		kind = EventCancelled
	}
	return Terminal{Kind: kind, StopReason: reason}
}
