package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runnerFixture(t *testing.T, opts RunnerOptions) (*Runner, *Store) {
	t.Helper()
	store := openTestStore(t, t.TempDir())
	return NewRunner(store, opts), store
}

func awaitRun(t *testing.T, r *Runner, id string) Run {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	stop := time.NewTimer(8 * time.Second)
	defer stop.Stop()
	for {
		run, err := r.GetRun(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != RunRunning {
			return run
		}
		select {
		case <-tick.C:
		case <-stop.C:
			t.Fatalf("run %s still running", id)
		}
	}
}

func TestRunnerRejectsCycleBeforeExecution(t *testing.T) {
	ctx := context.Background()
	runner, store := runnerFixture(t, RunnerOptions{})
	wf := Workflow{ID: "cyclic", Title: "Cycle", Nodes: []Node{
		{ID: "a", Kind: NodeTrigger, DependsOn: []string{"b"}},
		{ID: "b", Kind: NodeTrigger, DependsOn: []string{"a"}},
	}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	run, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if !errors.Is(err, ErrCycle) || run.ID != "" {
		t.Fatalf("cyclic DAG should fail before creating a run, got id=%q err=%v", run.ID, err)
	}
	t.Logf("cycle rejected before execution: %v", err)
}

func TestRunnerParallelLayersAndFrozenBranch(t *testing.T) {
	ctx := context.Background()
	entered := make(chan string, 8)
	release := make(chan struct{})
	data := func(ctx context.Context, key string, _ NodeInput) (json.RawMessage, error) {
		entered <- key
		select {
		case <-release:
			return json.Marshal(key)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	runner, store := runnerFixture(t, RunnerOptions{Data: data})
	wf := Workflow{ID: "parallel", Title: "Parallel", Nodes: []Node{
		{ID: "summary", Kind: NodeAgent, DependsOn: []string{"left", "right"}},
		{ID: "right", Kind: NodeData, Data: "r", DependsOn: []string{"start"}},
		{ID: "start", Kind: NodeTrigger},
		{ID: "left", Kind: NodeData, Data: "l", DependsOn: []string{"start"}},
	}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	original, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26", Input: json.RawMessage("42")})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Cancel(original.ID)
	names := map[string]bool{}
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for range 2 {
		select {
		case name := <-entered:
			names[name] = true
		case <-timeout.C:
			t.Fatal("same-layer siblings did not start independently")
		}
	}
	close(release)
	full := awaitRun(t, runner, original.ID)
	if !names["l"] || !names["r"] || full.Status != RunSucceeded || string(full.Nodes["summary"].Input.Upstream["right"]) != "\"r\"" {
		t.Fatalf("full run = %#v, entered = %v", full, names)
	}

	wf.Nodes = append(wf.Nodes, Node{ID: "explore", Kind: NodeAgent, DependsOn: []string{"left"}, Temporary: true})
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	branch, err := runner.StartBranch(ctx, RunBranchRequest{WorkflowID: wf.ID, SourceRunID: full.ID, NodeID: "explore"})
	if err != nil {
		t.Fatal(err)
	}
	result := awaitRun(t, runner, branch.ID)
	if result.Status != RunSucceeded || result.ParentRunID != full.ID || len(result.Nodes) != 3 ||
		!result.Nodes["left"].Reused || !result.Nodes["start"].Reused ||
		string(result.Nodes["explore"].Input.Upstream["left"]) != "\"l\"" {
		t.Fatalf("branch did not reuse only frozen dependencies: %#v", result)
	}
	select {
	case key := <-entered:
		t.Fatalf("branch made another data call: %s", key)
	default:
	}
	wf.Nodes[3].Data = "changed"
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.StartBranch(ctx, RunBranchRequest{WorkflowID: wf.ID, SourceRunID: full.ID, NodeID: "explore"}); err == nil {
		t.Fatal("branch reused output from a changed dependency")
	}
}

func TestRunnerCancellationPersistsTerminalState(t *testing.T) {
	ctx := context.Background()
	entered := make(chan struct{})
	runner, store := runnerFixture(t, RunnerOptions{Data: func(ctx context.Context, _ string, _ NodeInput) (json.RawMessage, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	wf := Workflow{ID: "cancel", Title: "Cancel", Nodes: []Node{{ID: "wait", Kind: NodeData, Data: "wait"}}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	start, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Cancel(start.ID)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("data node never entered")
	}
	if !runner.Cancel(start.ID) {
		t.Fatal("active run missing")
	}
	run := awaitRun(t, runner, start.ID)
	if run.Status != RunCanceled || run.Nodes["wait"].Status != RunCanceled || run.FinishedAt == nil {
		t.Fatalf("cancellation was not persisted: %#v", run)
	}
	if runner.Cancel(start.ID) {
		t.Fatal("terminal run was still active")
	}
}

func writeNodeScript(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.mjs")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestScriptTimeoutKillsChildTree(t *testing.T) {
	// The child acknowledges that it started before the test inspects OS process state.
	const script = `import {spawn} from "node:child_process";
import {readFileSync} from "node:fs";
const {marker} = JSON.parse(readFileSync(0, "utf8"));
const source = "require('node:fs').writeFileSync(process.argv[1], String(process.pid)); setInterval(() => {}, 100)";
spawn(process.execPath, ["-e", source, marker], {stdio:"ignore", detached:process.platform === "win32", windowsHide:true});
setInterval(() => {}, 100);
`
	path := writeNodeScript(t, script)
	marker := filepath.Join(t.TempDir(), "child.pid")
	input, err := json.Marshal(map[string]string{"marker": marker})
	if err != nil {
		t.Fatal(err)
	}
	_, err = (ScriptExecutor{Timeout: 2 * time.Second}).Execute(context.Background(), LanguageNode, path, input)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("real script should time out: %v", err)
	}
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("child never started: %v", err)
	}
	var pid int
	if _, err := fmt.Sscan(string(raw), &pid); err != nil || pid <= 0 {
		t.Fatalf("invalid child PID: %q, %v", raw, err)
	}
	if !waitProcessExit(pid) {
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Kill()
		}
		t.Fatalf("child %d survived process-tree cancellation", pid)
	}
	t.Logf("real script: %v; child PID %d exited", context.DeadlineExceeded, pid)
}

func TestScriptRejectsExtraStdout(t *testing.T) {
	path := writeNodeScript(t, `process.stdin.resume(); process.stdin.on("end", () => console.log("{} {}"));`)
	_, err := (ScriptExecutor{}).Execute(context.Background(), LanguageNode, path, json.RawMessage("{}"))
	if err == nil || !strings.Contains(err.Error(), "one JSON value") {
		t.Fatalf("expected JSON stdout validation, got %v", err)
	}
}

func TestSolidifyUsesRealContractAndPreservesNodeOnFailure(t *testing.T) {
	ctx := context.Background()
	agent := agentFunc(func(_ context.Context, req AgentRequest) (AgentResult, error) {
		if string(req.Input.Upstream["seed"]) != "7" {
			return AgentResult{}, errors.New("missing frozen seed")
		}
		return AgentResult{
			Output: json.RawMessage("7"),
			Script: &ScriptCandidate{Language: LanguageNode, Body: `import {readFileSync} from "node:fs"; console.log(JSON.stringify({total: JSON.parse(readFileSync(0,"utf8")).upstream.seed * 2}));`},
		}, nil
	})
	runner, store := runnerFixture(t, RunnerOptions{Agent: agent})
	wf := Workflow{ID: "solidify", Title: "Solidify", Nodes: []Node{
		{ID: "seed", Kind: NodeTrigger},
		{ID: "experiment", Kind: NodeAgent, DependsOn: []string{"seed"}, Temporary: true},
	}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	start, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26", Input: json.RawMessage("7")})
	if err != nil || awaitRun(t, runner, start.ID).Status != RunSucceeded {
		t.Fatalf("failed to run original trigger: %v", err)
	}
	branch, err := runner.StartBranch(ctx, RunBranchRequest{WorkflowID: wf.ID, SourceRunID: start.ID, NodeID: "experiment"})
	if err != nil || awaitRun(t, runner, branch.ID).Status != RunSucceeded {
		t.Fatalf("failed to run experiment: %v", err)
	}
	req := SolidifyRequest{WorkflowID: wf.ID, NodeID: "experiment", SourceRunID: branch.ID}
	req.Script = &ScriptCandidate{Language: LanguageNode, Body: "console.log('not json')"}
	if _, err := runner.Solidify(ctx, req); err == nil {
		t.Fatal("solidified script with invalid stdout")
	}
	unchanged, err := store.GetWorkflow(ctx, wf.ID)
	if err != nil || unchanged.Nodes[1].Kind != NodeAgent || !unchanged.Nodes[1].Temporary {
		t.Fatalf("failed dry-run changed workflow: %#v, %v", unchanged, err)
	}
	req.Script = nil
	result, err := runner.Solidify(ctx, req)
	if err != nil || result.Workflow.Nodes[1].Kind != NodeScript || result.Workflow.Nodes[1].Temporary ||
		!json.Valid(result.Output) {
		t.Fatalf("solidification = %#v, %v", result, err)
	}
	start, err = runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26", Input: json.RawMessage("8")})
	if err != nil {
		t.Fatal(err)
	}
	run := awaitRun(t, runner, start.ID)
	var output struct{ Total int }
	err = json.Unmarshal(run.Nodes["experiment"].Output, &output)
	if run.Status != RunSucceeded || err != nil || output.Total != 16 {
		t.Fatalf("running persisted script = %#v, %v", run, err)
	}
}

type agentFunc func(context.Context, AgentRequest) (AgentResult, error)

func (f agentFunc) Execute(ctx context.Context, req AgentRequest) (AgentResult, error) {
	return f(ctx, req)
}

func TestScriptInjectedRuntimeStillRunsRealProcess(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	executor := ScriptExecutor{Command: func(_ Language, path string) (string, []string, error) {
		return node, []string{path}, nil
	}}
	path := writeNodeScript(t, `import {readFileSync} from "node:fs"; console.log(JSON.stringify(JSON.parse(readFileSync(0, "utf8")) * 2));`)
	output, err := executor.Execute(context.Background(), LanguageNode, path, json.RawMessage("21"))
	if err != nil || string(output) != "42" {
		t.Fatalf("script output = %s, %v", output, err)
	}
}

func TestRunnerInvalidNodeJSONStillPersistsFailure(t *testing.T) {
	ctx := context.Background()
	runner, store := runnerFixture(t, RunnerOptions{Data: func(context.Context, string, NodeInput) (json.RawMessage, error) {
		return json.RawMessage("{"), nil
	}})
	wf := Workflow{ID: "bad-data", Title: "Bad data", Nodes: []Node{{ID: "fetch", Kind: NodeData}}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	start, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	run := awaitRun(t, runner, start.ID)
	if run.Status != RunFailed || run.FinishedAt == nil || run.Nodes["fetch"].Status != RunFailed ||
		!strings.Contains(run.Error, "node produced invalid JSON") {
		t.Fatalf("invalid node output broke the failure record: %#v", run)
	}
}
