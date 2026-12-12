package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"golang.org/x/sync/errgroup"
)

var ErrCycle = errors.New("workflow graph contains a cycle")

type RunRequest struct {
	WorkflowID string          `json:"workflow_id"`
	Day        string          `json:"day,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
}

type RunBranchRequest struct {
	WorkflowID  string `json:"workflow_id"`
	SourceRunID string `json:"source_run_id"`
	NodeID      string `json:"node_id"`
}

const (
	EventRun      = "workflow:run"
	EventTimeline = "workflow:timeline"
)

type RunnerOptions struct {
	Data    DataProvider
	Agent   AgentExecutor
	Scripts ScriptExecutor
	// Emit can be called from multiple nodes and runs. It must be safe for concurrent use.
	Emit func(ctx context.Context, event string, payload any)
}

type Runner struct {
	store  *Store
	opts   RunnerOptions
	mu     sync.Mutex
	active map[string]context.CancelFunc
}

func NewRunner(store *Store, opts RunnerOptions) *Runner {
	if opts.Data == nil {
		opts.Data = capabilityData
	}
	if opts.Agent == nil {
		opts.Agent = offlineAgent{}
	}
	if opts.Emit == nil {
		opts.Emit = func(context.Context, string, any) {}
	}
	return &Runner{store: store, opts: opts, active: map[string]context.CancelFunc{}}
}

func (r *Runner) Start(ctx context.Context, req RunRequest) (Run, error) {
	wf, err := r.workflow(ctx, req.WorkflowID)
	if err != nil {
		return Run{}, err
	}
	graph, err := planGraph(wf.Nodes)
	if err != nil {
		return Run{}, err
	}
	day := req.Day
	if day == "" {
		clock := resolve.SystemClock().ForContext(ctx)
		clock.Now = r.store.now
		day, err = clock.LatestDay()
		if err != nil {
			return Run{}, err
		}
	}
	if err := validateDay(day); err != nil {
		return Run{}, err
	}
	if len(req.Input) != 0 && !json.Valid(req.Input) {
		return Run{}, errors.New("workflow trigger input is not valid JSON")
	}
	selected := map[string]bool{}
	for _, node := range wf.Nodes {
		if !node.Temporary {
			selected[node.ID] = true
		}
	}
	if err := graph.validateSelection(selected); err != nil {
		return Run{}, err
	}
	return r.start(ctx, graph, selected, Run{
		WorkflowID: wf.ID, Day: day, Input: slices.Clone(req.Input), Nodes: map[string]NodeRun{},
	})
}

func (r *Runner) StartBranch(ctx context.Context, req RunBranchRequest) (Run, error) {
	wf, err := r.workflow(ctx, req.WorkflowID)
	if err != nil {
		return Run{}, err
	}
	graph, err := planGraph(wf.Nodes)
	if err != nil {
		return Run{}, err
	}
	parent, err := r.GetRun(ctx, req.SourceRunID)
	if err != nil {
		return Run{}, err
	}
	if parent.WorkflowID != wf.ID || parent.Status == RunRunning {
		return Run{}, errors.New("source run must be a completed run of the selected workflow")
	}
	selected, cached, err := graph.branch(req.NodeID, parent.Nodes)
	if err != nil {
		return Run{}, err
	}
	return r.start(ctx, graph, selected, Run{
		WorkflowID: wf.ID, Day: parent.Day, Input: parent.Input, Nodes: cached,
		ParentRunID: parent.ID, BranchNodeID: req.NodeID,
	})
}

func (r *Runner) start(ctx context.Context, graph graphPlan, selected map[string]bool, run Run) (Run, error) {
	run.ID = newID()
	run.StartedAt = r.store.now().In(market.TradingLocation)
	run.Status = RunRunning
	ctx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	err := r.store.saveRun(ctx, run)
	if err == nil {
		r.active[run.ID] = cancel
	}
	r.mu.Unlock()
	if err != nil {
		cancel()
		return Run{}, err
	}

	// The worker and the caller each own their snapshot, including JSON buffers.
	view, err := copyRun(run)
	if err != nil {
		cancel()
		r.finishRun(ctx, run, err)
		return Run{}, err
	}
	go func() {
		defer cancel()
		r.execute(ctx, graph, selected, run)
	}()
	return view, nil
}

func copyRun(run Run) (Run, error) {
	raw, err := json.Marshal(run)
	if err != nil {
		return Run{}, err
	}
	var copy Run
	err = json.Unmarshal(raw, &copy)
	return copy, err
}

func (r *Runner) GetRun(ctx context.Context, id string) (Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.store.GetRun(ctx, id)
}

func (r *Runner) Cancel(runID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	cancel, ok := r.active[runID]
	if ok {
		cancel()
	}
	return ok
}

func (r *Runner) execute(ctx context.Context, graph graphPlan, selected map[string]bool, run Run) {
	persistCtx := context.WithoutCancel(ctx)
	r.emitRun(ctx, run)
	var runErr error
	for _, level := range graph.levels {
		if runErr = ctx.Err(); runErr != nil {
			break
		}
		group, layerCtx := errgroup.WithContext(ctx)
		ids := make([]string, 0, len(level))
		results := make([]NodeRun, len(level))
		for _, id := range level {
			if !selected[id] {
				continue
			}
			i := len(ids)
			ids = append(ids, id)
			group.Go(func() error {
				result, err := r.runNode(layerCtx, run, graph.nodes[id])
				results[i] = result
				return err
			})
		}
		runErr = group.Wait()
		for i, id := range ids {
			run.Nodes[id] = results[i]
		}
		if runErr != nil {
			break
		}
		if len(ids) > 0 {
			if runErr = r.store.saveRun(persistCtx, run); runErr != nil {
				break
			}
			r.emitRun(ctx, run)
		}
	}
	r.finishRun(ctx, run, runErr)
}

func (r *Runner) finishRun(ctx context.Context, run Run, runErr error) {
	now := r.store.now().In(market.TradingLocation)
	run.FinishedAt = &now
	r.mu.Lock()
	run.Status = RunSucceeded
	if err := ctx.Err(); err != nil {
		run.Status = RunCanceled
		run.Error = err.Error()
	} else if runErr != nil {
		run.Status = RunFailed
		run.Error = runErr.Error()
	}

	err := r.store.saveRun(context.WithoutCancel(ctx), run)
	delete(r.active, run.ID)
	r.mu.Unlock()
	if err != nil {
		run.Status = RunFailed
		run.Error = errors.Join(runErr, err).Error()
	}
	r.emitRun(ctx, run)
}

func (r *Runner) emitRun(ctx context.Context, run Run) {
	view, err := copyRun(run)
	if err == nil {
		r.opts.Emit(ctx, EventRun, view)
	}
}

func (r *Runner) runNode(ctx context.Context, run Run, node Node) (NodeRun, error) {
	input := NodeInput{
		Day: run.Day, Trigger: slices.Clone(run.Input), Config: slices.Clone(node.Config),
		Upstream: make(map[string]json.RawMessage, len(node.DependsOn)),
	}
	for _, id := range node.DependsOn {
		input.Upstream[id] = slices.Clone(run.Nodes[id].Output)
	}
	result := NodeRun{Definition: node, Input: input, StartedAt: r.store.now().In(market.TradingLocation), Status: RunSucceeded}
	err := ctx.Err()
	if err == nil {
		// Injected consumers may retain or modify their copy of the input.
		input.Trigger, input.Config = slices.Clone(input.Trigger), slices.Clone(input.Config)
		input.Upstream = make(map[string]json.RawMessage, len(result.Input.Upstream))
		for id, raw := range result.Input.Upstream {
			input.Upstream[id] = slices.Clone(raw)
		}
		result.Output, result.Candidate, err = r.executeNode(ctx, run, node, input)
	}
	result.ElapsedMS = max(0, r.store.now().Sub(result.StartedAt).Milliseconds())
	if err == nil && !json.Valid(result.Output) {
		err = errors.New("node produced invalid JSON")
	}
	if err != nil {
		result.Output, result.Candidate = nil, nil
		result.Status = RunFailed
		if errors.Is(err, context.Canceled) {
			result.Status = RunCanceled
		}
		result.Error = err.Error()
		return result, fmt.Errorf("node %q: %w", node.ID, err)
	}
	result.Output = slices.Clone(result.Output)
	if result.Candidate != nil {
		candidate := *result.Candidate
		result.Candidate = &candidate
	}
	return result, nil
}

func (r *Runner) executeNode(ctx context.Context, run Run, node Node, input NodeInput) (json.RawMessage, *ScriptCandidate, error) {
	switch node.Kind {
	case NodeTrigger:
		if len(input.Trigger) != 0 {
			return input.Trigger, nil, nil
		}
		return json.RawMessage("null"), nil, nil
	case NodeData:
		output, err := r.opts.Data(ctx, node.Data, input)
		return output, nil, err
	case NodeScript:
		script, err := r.store.readScript(ctx, node.ScriptID)
		if err != nil {
			return nil, nil, err
		}
		output, err := r.executeScript(ctx, script, input)
		return output, nil, err
	case NodeAgent:
		result, err := r.opts.Agent.Execute(ctx, AgentRequest{
			WorkflowID: run.WorkflowID, RunID: run.ID, NodeID: node.ID, Prompt: node.Prompt, Input: input,
		})
		return result.Output, result.Script, err
	case NodeOutput:
		output, err := r.executeOutput(ctx, run, node, input)
		return output, nil, err
	default:
		return nil, nil, fmt.Errorf("unsupported node kind %q", node.Kind)
	}
}

type graphPlan struct {
	nodes    map[string]Node
	levels   [][]string
	children map[string][]string
}

func planGraph(nodes []Node) (graphPlan, error) {
	graph := graphPlan{nodes: make(map[string]Node, len(nodes)), children: make(map[string][]string, len(nodes))}
	if len(nodes) == 0 {
		return graph, errors.New("workflow has no nodes")
	}
	for _, node := range nodes {
		if _, duplicate := graph.nodes[node.ID]; duplicate || strings.TrimSpace(node.ID) == "" {
			return graph, fmt.Errorf("missing or duplicate node ID %q", node.ID)
		}
		switch node.Kind {
		case NodeTrigger, NodeData, NodeScript, NodeAgent, NodeOutput:
		default:
			return graph, fmt.Errorf("node %q: unsupported kind %q", node.ID, node.Kind)
		}
		graph.nodes[node.ID] = node
	}

	waiting := make(map[string]int, len(nodes))
	level := []string{}
	for _, node := range nodes {
		seen := make(map[string]bool, len(node.DependsOn))
		for _, id := range node.DependsOn {
			if _, ok := graph.nodes[id]; !ok {
				return graph, fmt.Errorf("node %q depends on missing node %q", node.ID, id)
			}
			if seen[id] {
				return graph, fmt.Errorf("node %q duplicates dependency %q", node.ID, id)
			}
			seen[id] = true
			graph.children[id] = append(graph.children[id], node.ID)
		}
		waiting[node.ID] = len(node.DependsOn)
		if len(node.DependsOn) == 0 {
			level = append(level, node.ID)
		}
	}

	count := 0
	for len(level) != 0 {
		slices.Sort(level)
		graph.levels = append(graph.levels, level)
		count += len(level)
		var next []string
		for _, id := range level {
			for _, child := range graph.children[id] {
				waiting[child]--
				if waiting[child] == 0 {
					next = append(next, child)
				}
			}
		}
		level = next
	}
	if count != len(nodes) {
		var unresolved []string
		for id, count := range waiting {
			if count > 0 {
				unresolved = append(unresolved, id)
			}
		}
		slices.Sort(unresolved)
		return graph, fmt.Errorf("%w; blocked nodes: %s", ErrCycle, strings.Join(unresolved, ", "))
	}
	return graph, nil
}

func (g graphPlan) validateSelection(selected map[string]bool) error {
	if len(selected) == 0 {
		return errors.New("workflow has no permanent nodes")
	}
	reports := 0
	for id := range selected {
		node := g.nodes[id]
		if node.Kind == NodeOutput && node.Output == OutputReport {
			reports++
		}
		if !node.Temporary {
			for _, dep := range node.DependsOn {
				if g.nodes[dep].Temporary {
					return fmt.Errorf("permanent node %q depends on temporary node %q", id, dep)
				}
			}
		}
	}
	if reports > 1 {
		return errors.New("a run may write only one daily report")
	}
	return nil
}

func (g graphPlan) branch(start string, previous map[string]NodeRun) (map[string]bool, map[string]NodeRun, error) {
	node, ok := g.nodes[start]
	if !ok {
		return nil, nil, fmt.Errorf("branch node %q is missing", start)
	}
	selected := map[string]bool{start: true}
	for _, level := range g.levels {
		for _, id := range level {
			if !selected[id] {
				continue
			}
			for _, child := range g.children[id] {
				if node.Temporary || !g.nodes[child].Temporary {
					selected[child] = true
				}
			}
		}
	}
	if err := g.validateSelection(selected); err != nil {
		return nil, nil, err
	}

	cached := map[string]NodeRun{}
	var load func(id string) error
	load = func(id string) error {
		if selected[id] || cached[id].Reused {
			return nil
		}
		item, ok := previous[id]
		if !ok || item.Status != RunSucceeded || !json.Valid(item.Output) {
			return fmt.Errorf("source run has no successful output for dependency %q", id)
		}
		if !sameNode(item.Definition, g.nodes[id]) {
			return fmt.Errorf("dependency %q changed since the source run", id)
		}
		item.Reused = true
		cached[id] = item
		for _, upstream := range g.nodes[id].DependsOn {
			if err := load(upstream); err != nil {
				return err
			}
		}
		return nil
	}
	for id := range selected {
		for _, dep := range g.nodes[id].DependsOn {
			if err := load(dep); err != nil {
				return nil, nil, err
			}
		}
	}
	return selected, cached, nil
}

func sameNode(left, right Node) bool {
	a, errA := json.Marshal(left)
	b, errB := json.Marshal(right)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}
