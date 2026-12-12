package main

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"go-stock/backend/apppath"
	"go-stock/backend/data"
	"go-stock/backend/workflow"
)

type workflowApp struct {
	store  *workflow.Store
	runner *workflow.Runner
	emit   func(context.Context, string, any)
}

type workflowAppKey struct{}

var desktopWorkflows struct {
	sync.Mutex
	service *workflowApp
}

func newWorkflowApp(ctx context.Context, root string, now func() time.Time, opts workflow.RunnerOptions) (*workflowApp, error) {
	store, err := workflow.OpenStore(ctx, root, now)
	if err != nil {
		return nil, err
	}
	if err := store.RecoverInterruptedRuns(ctx); err != nil {
		_ = store.Close()
		return nil, err
	}
	if opts.Emit == nil {
		opts.Emit = func(ctx context.Context, event string, payload any) {
			data.EmitEvent(ctx, event, payload)
		}
	}
	return &workflowApp{store: store, runner: workflow.NewRunner(store, opts), emit: opts.Emit}, nil
}

func (a *App) workflows() (*workflowApp, context.Context, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if service, ok := ctx.Value(workflowAppKey{}).(*workflowApp); ok {
		return service, ctx, nil
	}
	desktopWorkflows.Lock()
	defer desktopWorkflows.Unlock()
	if desktopWorkflows.service == nil {
		service, err := newWorkflowApp(ctx, filepath.Join(apppath.DataDir(), "workspace"), nil, workflow.RunnerOptions{
			Agent: newDesktopWorkflowAgentExecutor(a),
		})
		if err != nil {
			return nil, ctx, err
		}
		desktopWorkflows.service = service
	}
	return desktopWorkflows.service, ctx, nil
}

func (a *App) ListWorkflows() ([]workflow.Workflow, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return nil, err
	}
	return s.runner.ListWorkflows(ctx)
}

func (a *App) SaveWorkflow(definition workflow.Workflow) error {
	s, ctx, err := a.workflows()
	if err != nil {
		return err
	}
	return s.store.SaveWorkflow(ctx, definition)
}

func (a *App) RunWorkflow(req workflow.RunRequest) (workflow.Run, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return workflow.Run{}, err
	}
	return s.runner.Start(ctx, req)
}

func (a *App) RunWorkflowBranch(req workflow.RunBranchRequest) (workflow.Run, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return workflow.Run{}, err
	}
	return s.runner.StartBranch(ctx, req)
}

func (a *App) CancelWorkflowRun(runID string) (bool, error) {
	s, _, err := a.workflows()
	if err != nil {
		return false, err
	}
	return s.runner.Cancel(runID), nil
}

func (a *App) GetWorkflowRun(runID string) (workflow.Run, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return workflow.Run{}, err
	}
	return s.runner.GetRun(ctx, runID)
}

func (a *App) SolidifyScriptNode(req workflow.SolidifyRequest) (workflow.SolidifyResult, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return workflow.SolidifyResult{}, err
	}
	return s.runner.Solidify(ctx, req)
}

func (a *App) ListTimelineEvents(day string) ([]workflow.TimelineEvent, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return nil, err
	}
	return s.store.ListTimelineEvents(ctx, day)
}

func (a *App) AppendTimelineNote(note workflow.TimelineNote) (workflow.TimelineEvent, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return workflow.TimelineEvent{}, err
	}
	event, err := s.store.AppendTimelineNote(ctx, note)
	if err == nil {
		s.emit(ctx, workflow.EventTimeline, event)
	}
	return event, err
}

func (a *App) GetDailyReviewDoc(day string) (string, error) {
	s, ctx, err := a.workflows()
	if err != nil {
		return "", err
	}
	return s.store.GetDailyReviewDoc(ctx, day)
}
