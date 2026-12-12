package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunnerAcceptedCancelWinsTerminalCommit(t *testing.T) {
	ctx := context.Background()
	accepted := make(chan bool, 1)
	var runner *Runner
	store := openTestStore(t, t.TempDir())
	runner = NewRunner(store, RunnerOptions{Emit: func(_ context.Context, name string, payload any) {
		if name == EventRun {
			run := payload.(Run)
			if run.Status == RunRunning && len(run.Nodes) == 1 {
				accepted <- runner.Cancel(run.ID)
			}
		}
	}})
	wf := Workflow{ID: "late-cancel", Title: "Late cancel", Nodes: []Node{{ID: "only", Kind: NodeTrigger}}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	start, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	run := awaitRun(t, runner, start.ID)
	if !<-accepted || run.Status != RunCanceled {
		t.Fatalf("accepted cancellation disagrees with terminal snapshot: %s, %s", run.Status, run.Error)
	}
}

func TestRunnerOtherInstanceCannotBranchFromActiveRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	first, second := openTestStore(t, root), openTestStore(t, root)
	snapshot := make(chan string, 1)
	release := make(chan struct{})
	owner := NewRunner(first, RunnerOptions{Emit: func(ctx context.Context, name string, payload any) {
		if name == EventRun {
			run := payload.(Run)
			if run.Status == RunRunning && len(run.Nodes) == 1 {
				snapshot <- run.ID
				select {
				case <-ctx.Done():
				case <-release:
				}
			}
		}
	}})
	defer close(release)
	wf := Workflow{ID: "shared", Title: "Shared store", Nodes: []Node{
		{ID: "first", Kind: NodeTrigger},
		{ID: "next", Kind: NodeAgent, DependsOn: []string{"first"}, Temporary: true},
	}}
	if err := first.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	other := NewRunner(second, RunnerOptions{})
	job, err := owner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		owner.Cancel(job.ID)
		awaitRun(t, owner, job.ID)
	})
	select {
	case id := <-snapshot:
		run, err := other.GetRun(ctx, id)
		if err != nil || run.Status != RunRunning {
			t.Errorf("another runner saw a live snapshot as %s: %v", run.Status, err)
		}
		branch, err := other.StartBranch(ctx, RunBranchRequest{WorkflowID: wf.ID, SourceRunID: id, NodeID: "next"})
		if err == nil {
			other.Cancel(branch.ID)
			awaitRun(t, other, branch.ID)
			t.Error("another runner could branch from an unfinished source")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestTimelineSurvivesSQLiteWriterContentionWithoutDuplicateRetry(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := openTestStore(t, root)
	blocker, err := sql.Open("sqlite", filepath.Join(root, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	conn, err := blocker.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	note, appendErr := store.AppendTimelineNote(ctx, TimelineNote{Text: "index contention"})
	if _, err := conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if appendErr != nil {
		t.Errorf("committed note returned an error that would cause a duplicate retry: %v", appendErr)
	}
	items, err := store.ListTimelineEvents(ctx, note.Day)
	if err != nil || len(items) != 1 || items[0].ID != note.ID {
		t.Fatalf("durable note = %#v, %v", items, err)
	}
	// An indexed lookup must first reconcile the interrupted index update.
	if _, err := store.ListWorkflows(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	err = store.db.QueryRow("SELECT COUNT(*) FROM workflow_index WHERE kind = 'timeline' AND id = ?", note.ID).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("repaired timeline index count = %d, %v", count, err)
	}
}

func TestScriptOversizeJSONIsRejected(t *testing.T) {
	path := writeNodeScript(t, "process.stdin.resume(); process.stdin.on('end', () => console.log(JSON.stringify('x'.repeat(9 * 1024 * 1024))));")
	output, err := (ScriptExecutor{}).Execute(context.Background(), LanguageNode, path, json.RawMessage("null"))
	if err == nil || !strings.Contains(err.Error(), "stdout exceeded") {
		t.Fatalf("oversized real process stdout was accepted: %d bytes, %v", len(output), err)
	}
}

func TestRunnerExecutesTheVerifiedScriptBytes(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())
	script := Script{ID: "approved", Language: LanguageNode, Body: "console.log(42);"}
	if err := store.lock(ctx, func() error { return store.writeScript(ctx, script) }); err != nil {
		t.Fatal(err)
	}
	original := store.scriptPath(script.ID, ".mjs")
	runner := NewRunner(store, RunnerOptions{Scripts: ScriptExecutor{Command: func(language Language, path string) (string, []string, error) {
		if err := os.WriteFile(original, []byte("console.log(99);"), 0o600); err != nil {
			return "", nil, err
		}
		return scriptCommand(language, path)
	}}})
	wf := Workflow{ID: "script-only", Title: "Approved script", Nodes: []Node{{ID: "calc", Kind: NodeScript, ScriptID: script.ID}}}
	if err := store.SaveWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	start, err := runner.Start(ctx, RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	run := awaitRun(t, runner, start.ID)
	if run.Status != RunSucceeded || string(run.Nodes["calc"].Output) != "42" {
		t.Fatalf("executed bytes other than the ones validated by the manifest: %#v", run.Nodes["calc"])
	}
}

func TestScriptDefaultPythonRuntime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.py")
	const body = "import json, sys\nprint(json.dumps({'total': json.load(sys.stdin) * 2}))\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := (ScriptExecutor{}).Execute(context.Background(), LanguagePython, path, json.RawMessage("17"))
	var result struct{ Total int }
	if err != nil || json.Unmarshal(output, &result) != nil || result.Total != 34 {
		t.Fatalf("Python JSON stdio output = %s, %v", output, err)
	}
}
