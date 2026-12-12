package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/workflow"
)

func TestAppWorkflowRecoversInterruptedRun(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "reviews", "2026-11-26", "runs", "interrupted.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{\"id\":\"interrupted\",\"day\":\"2026-11-26\",\"workflow_id\":\"daily-review\",\"status\":\"running\",\"nodes\":{}}")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	service, err := newWorkflowApp(context.Background(), root, nil, workflow.RunnerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer service.store.Close()
	app := &App{ctx: context.WithValue(context.Background(), workflowAppKey{}, service)}
	run, err := app.GetWorkflowRun("interrupted")
	if err != nil || run.Status != workflow.RunFailed || run.FinishedAt == nil {
		t.Fatalf("interrupted snapshot remained active: %#v, %v", run, err)
	}
	persisted, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(persisted), "\"status\": \"failed\"") {
		t.Fatalf("interruption was not persisted: %s, %v", persisted, err)
	}
}

func TestAppWorkflowOfflineEndToEnd(t *testing.T) {
	fixed := func() time.Time { return time.Date(2026, time.November, 26, 11, 8, 0, 0, market.TradingLocation) }
	events := make(chan string, 24)
	dataStarted := make(chan struct{})
	opts := workflow.RunnerOptions{
		Data: func(ctx context.Context, key string, input workflow.NodeInput) (json.RawMessage, error) {
			if key == "wait" {
				close(dataStarted)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return json.RawMessage("6"), nil
		},
		Emit: func(_ context.Context, event string, _ any) { events <- event },
	}
	service, err := newWorkflowApp(context.Background(), t.TempDir(), fixed, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.store.Close() })
	ctx := context.WithValue(context.Background(), workflowAppKey{}, service)
	app := &App{ctx: ctx}

	initial, err := app.ListWorkflows()
	if err != nil || len(initial) != 1 || initial[0].ID != "daily-review" {
		t.Fatalf("default workflow = %#v, %v", initial, err)
	}
	wf := workflow.Workflow{ID: "offline", Title: "离线复盘", Nodes: []workflow.Node{
		{ID: "start", Kind: workflow.NodeTrigger},
		{ID: "data", Kind: workflow.NodeData, Data: "fixture", DependsOn: []string{"start"}},
		{ID: "report", Kind: workflow.NodeOutput, Output: workflow.OutputReport, DependsOn: []string{"data"}},
		{ID: "timeline", Kind: workflow.NodeOutput, Title: "盘中提示", Output: workflow.OutputTimeline, DependsOn: []string{"data"}},
		{ID: "explore", Kind: workflow.NodeAgent, DependsOn: []string{"data"}, Temporary: true},
	}}
	if err := app.SaveWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	list, err := app.ListWorkflows()
	if err != nil || len(list) != 2 || list[1].ID != wf.ID {
		t.Fatalf("saved workflow = %#v, %v", list, err)
	}
	ready, err := app.RunWorkflow(workflow.RunRequest{WorkflowID: wf.ID, Day: "2026-11-26"})
	if err != nil {
		t.Fatal(err)
	}
	full := awaitAppWorkflow(t, app, ready.ID)
	if full.Status != workflow.RunSucceeded || len(full.Nodes) != 4 {
		t.Fatalf("daily run = %#v", full)
	}
	doc, err := app.GetDailyReviewDoc(full.Day)
	if err != nil || !strings.Contains(doc, `guanlan-source {"run_id":"`+full.ID+`","node_id":"data"}`) {
		t.Fatalf("saved report = %q, %v", doc, err)
	}

	replayed, err := app.RunWorkflowBranch(workflow.RunBranchRequest{WorkflowID: wf.ID, SourceRunID: full.ID, NodeID: "explore"})
	if err != nil {
		t.Fatal(err)
	}
	branch := awaitAppWorkflow(t, app, replayed.ID)
	if branch.Status != workflow.RunSucceeded || !branch.Nodes["data"].Reused {
		t.Fatalf("branch = %#v", branch)
	}
	solid, err := app.SolidifyScriptNode(workflow.SolidifyRequest{
		WorkflowID: wf.ID, NodeID: "explore", SourceRunID: branch.ID,
		Script: &workflow.ScriptCandidate{Language: workflow.LanguageNode,
			Body: `import {readFileSync} from "node:fs"; console.log(JSON.parse(readFileSync(0,"utf8")).upstream.data * 3);`},
	})
	if err != nil || string(solid.Output) != "18" || solid.Workflow.Nodes[4].ScriptID != solid.ScriptID {
		t.Fatalf("solidify = %#v, %v", solid, err)
	}

	event, err := app.AppendTimelineNote(workflow.TimelineNote{Text: "观察", Snapshot: json.RawMessage("{\"median\":0.27}")})
	if err != nil {
		t.Fatal(err)
	}
	items, err := app.ListTimelineEvents(full.Day)
	if err != nil || len(items) != 2 || items[0].RunID != full.ID || items[1].ID != event.ID ||
		!strings.Contains(string(items[1].Snapshot), "0.27") {
		t.Fatalf("timeline = %#v, %v", items, err)
	}
	count := len(events)
	timelineEvents := 0
	for range count {
		if <-events == workflow.EventTimeline {
			timelineEvents++
		}
	}
	if timelineEvents != 2 {
		t.Fatalf("timeline notifications = %d", timelineEvents)
	}

	wf.ID = "cancel-app"
	wf.Nodes = []workflow.Node{{ID: "wait", Kind: workflow.NodeData, Data: "wait"}}
	if err := app.SaveWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	started, err := app.RunWorkflow(workflow.RunRequest{WorkflowID: wf.ID, Day: full.Day})
	if err != nil {
		t.Fatal(err)
	}
	defer app.CancelWorkflowRun(started.ID)
	select {
	case <-dataStarted:
	case <-time.After(4 * time.Second):
		t.Fatal("cancelable run never reached its provider")
	}
	ok, err := app.CancelWorkflowRun(started.ID)
	if err != nil || !ok {
		t.Fatalf("cancel = %t, %v", ok, err)
	}
	if run := awaitAppWorkflow(t, app, started.ID); run.Status != workflow.RunCanceled {
		t.Fatalf("canceled run = %#v", run)
	}
}

func awaitAppWorkflow(t *testing.T, app *App, id string) workflow.Run {
	t.Helper()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()
	for {
		run, err := app.GetWorkflowRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != workflow.RunRunning {
			return run
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatalf("run %s did not finish", id)
		}
	}
}
