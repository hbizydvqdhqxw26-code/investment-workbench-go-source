package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
)

type SolidifyRequest struct {
	WorkflowID  string           `json:"workflow_id"`
	NodeID      string           `json:"node_id"`
	SourceRunID string           `json:"source_run_id"`
	Script      *ScriptCandidate `json:"script,omitempty"`
}

type SolidifyResult struct {
	Workflow Workflow        `json:"workflow"`
	ScriptID string          `json:"script_id"`
	Output   json.RawMessage `json:"output"`
}

func (r *Runner) Solidify(ctx context.Context, req SolidifyRequest) (SolidifyResult, error) {
	source, err := r.GetRun(ctx, req.SourceRunID)
	if err != nil {
		return SolidifyResult{}, err
	}
	sample, ok := source.Nodes[req.NodeID]
	if source.WorkflowID != req.WorkflowID || source.Status == RunRunning || !ok ||
		sample.Status != RunSucceeded || sample.Definition.Kind != NodeAgent || !sample.Definition.Temporary {
		return SolidifyResult{}, errors.New("solidification requires a successful temporary agent node from a finished run of this workflow")
	}
	candidate := req.Script
	if candidate == nil {
		candidate = sample.Candidate
	}
	if candidate == nil || strings.TrimSpace(candidate.Body) == "" {
		return SolidifyResult{}, errors.New("no exploration script to solidify")
	}
	script := Script{ID: newID(), Language: candidate.Language, Body: candidate.Body}
	output, err := r.executeScript(ctx, script, sample.Input)
	if err != nil {
		return SolidifyResult{}, fmt.Errorf("script dry-run: %w", err)
	}

	var wf Workflow
	err = r.store.lock(ctx, func() error {
		var err error
		wf, err = readJSON[Workflow](r.store.workflowPath(req.WorkflowID))
		if err != nil {
			return err
		}
		for i, node := range wf.Nodes {
			if node.ID != req.NodeID {
				continue
			}
			if !sameNode(node, sample.Definition) {
				return errors.New("exploration node changed since the source run")
			}
			node.Kind = NodeScript
			node.ScriptID = script.ID
			node.Prompt = ""
			node.Temporary = false
			wf.Nodes[i] = node
			graph, err := planGraph(wf.Nodes)
			if err != nil {
				return err
			}
			permanent := map[string]bool{}
			for _, current := range wf.Nodes {
				if !current.Temporary {
					permanent[current.ID] = true
				}
			}
			if err := graph.validateSelection(permanent); err != nil {
				return err
			}
			if _, _, err := graph.branch(node.ID, source.Nodes); err != nil {
				return fmt.Errorf("solidification dependencies: %w", err)
			}
			// Publish the immutable script first, then atomically replace the graph.
			// A crash between writes can leave an unreferenced script, never a broken node.
			if err := r.store.writeScript(ctx, script); err != nil {
				return err
			}
			return r.store.writeWorkflow(ctx, wf)
		}
		return errors.New("exploration node no longer exists")
	})
	if err != nil {
		return SolidifyResult{}, err
	}
	return SolidifyResult{Workflow: wf, ScriptID: script.ID, Output: output}, nil
}

// Execute the verified bytes from a private directory in both the dry-run and
// the recurring run, including when the workspace file is edited concurrently.
func (r *Runner) executeScript(ctx context.Context, script Script, input NodeInput) (json.RawMessage, error) {
	ext, err := extension(script.Language)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "guanlan-workflow-script-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "script"+ext)
	if err := atomicfile.Write(path, strings.NewReader(script.Body), 0o600); err != nil {
		return nil, err
	}
	return r.opts.Scripts.Execute(ctx, script.Language, path, raw)
}
