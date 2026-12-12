package workflow

import (
	"encoding/json"
	"time"
)

type NodeKind string

const (
	NodeTrigger NodeKind = "trigger"
	NodeData    NodeKind = "data"
	NodeScript  NodeKind = "script"
	NodeAgent   NodeKind = "agent"
	NodeOutput  NodeKind = "output"
)

type OutputKind string

const (
	OutputReport   OutputKind = "report"
	OutputTimeline OutputKind = "timeline"
)

// Workflow stores the graph and node settings. DependsOn lists incoming edges by node ID.
type Workflow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Nodes []Node `json:"nodes"`
}

type Node struct {
	ID        string          `json:"id"`
	Kind      NodeKind        `json:"kind"`
	Title     string          `json:"title,omitempty"`
	DependsOn []string        `json:"depends_on,omitempty"`
	Config    json.RawMessage `json:"config,omitempty"`
	Data      string          `json:"data,omitempty"`
	ScriptID  string          `json:"script_id,omitempty"`
	Prompt    string          `json:"prompt,omitempty"`
	Output    OutputKind      `json:"output,omitempty"`
	// Temporary nodes run only when explicitly selected in a branch.
	Temporary bool `json:"temporary,omitempty"`
}

type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
	RunCanceled  RunStatus = "canceled"
)

type Run struct {
	ID           string             `json:"id"`
	WorkflowID   string             `json:"workflow_id"`
	Day          string             `json:"day"`
	ParentRunID  string             `json:"parent_run_id,omitempty"`
	BranchNodeID string             `json:"branch_node_id,omitempty"`
	Status       RunStatus          `json:"status"`
	StartedAt    time.Time          `json:"started_at"`
	FinishedAt   *time.Time         `json:"finished_at,omitempty"`
	Input        json.RawMessage    `json:"input,omitempty"`
	Nodes        map[string]NodeRun `json:"nodes"`
	Error        string             `json:"error,omitempty"`
}

type NodeRun struct {
	Definition Node             `json:"definition"`
	Status     RunStatus        `json:"status"`
	Input      NodeInput        `json:"input"`
	Output     json.RawMessage  `json:"output,omitempty"`
	Candidate  *ScriptCandidate `json:"candidate,omitempty"`
	StartedAt  time.Time        `json:"started_at"`
	ElapsedMS  int64            `json:"elapsed_ms"`
	Reused     bool             `json:"reused,omitempty"`
	Error      string           `json:"error,omitempty"`
}

// NodeInput is the common script and agent input. Upstream is keyed by dependency node ID.
type NodeInput struct {
	Day      string                     `json:"day"`
	Trigger  json.RawMessage            `json:"trigger,omitempty"`
	Config   json.RawMessage            `json:"config,omitempty"`
	Upstream map[string]json.RawMessage `json:"upstream"`
}

type Language string

const (
	LanguageNode   Language = "node"
	LanguagePython Language = "python"
)

type ScriptCandidate struct {
	Language Language `json:"language"`
	Body     string   `json:"body"`
}

type Script struct {
	ID       string   `json:"id"`
	Language Language `json:"language"`
	Body     string   `json:"body"`
}

type TimelineKind string

const (
	TimelineManual TimelineKind = "note"
	TimelineOutput TimelineKind = "workflow"
)

type TimelineNote struct {
	Text     string          `json:"text"`
	Entities []string        `json:"entities,omitempty"`
	Snapshot json.RawMessage `json:"snapshot,omitempty"`
}

type TimelineEvent struct {
	ID     string       `json:"id"`
	Day    string       `json:"day"`
	At     time.Time    `json:"at"`
	Kind   TimelineKind `json:"kind"`
	RunID  string       `json:"run_id,omitempty"`
	NodeID string       `json:"node_id,omitempty"`
	TimelineNote
}
