package workflow

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
)

// AgentExecutor is the seam for Eino and ACP. Deterministic nodes never call it.
type AgentExecutor interface {
	Execute(ctx context.Context, req AgentRequest) (AgentResult, error)
}

type AgentRequest struct {
	WorkflowID string    `json:"workflow_id"`
	RunID      string    `json:"run_id"`
	NodeID     string    `json:"node_id"`
	Prompt     string    `json:"prompt"`
	Input      NodeInput `json:"input"`
}

type AgentResult struct {
	Output json.RawMessage  `json:"output"`
	Script *ScriptCandidate `json:"script,omitempty"`
}

type offlineAgent struct{}

func (offlineAgent) Execute(ctx context.Context, req AgentRequest) (AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return AgentResult{}, err
	}
	output, err := json.Marshal(ReviewSection{
		Markdown: "离线 Stub，未调用模型或生成研判。上游原始数据见本次运行记录。",
	})
	return AgentResult{Output: output}, err
}

// DataProvider receives a capability name and the exact trading day and inputs of the node.
type DataProvider func(ctx context.Context, capabilityName string, input NodeInput) (json.RawMessage, error)

const dailyPoolsCapability = "pool_snapshot"

func capabilityData(ctx context.Context, name string, input NodeInput) (json.RawMessage, error) {
	switch name {
	case dailyPoolsCapability:
		args := capability.PoolInput{View: "summary"}
		if len(input.Config) != 0 {
			if err := json.Unmarshal(input.Config, &args); err != nil {
				return nil, err
			}
		}
		args.Date = input.Day
		return capability.PoolSnapshot(ctx, args).JSON()
	default:
		return nil, fmt.Errorf("unknown workflow data capability %q", name)
	}
}
