package workflow

import (
	"context"
	"errors"
	"io/fs"
)

const dailyReviewID = "daily-review"

func dailyReviewTemplate() Workflow {
	return Workflow{ID: dailyReviewID, Title: "每日复盘", Nodes: []Node{
		{ID: "close", Kind: NodeTrigger, Title: "发起收盘复盘"},
		{ID: "pools", Kind: NodeData, Title: "目标交易日四池", Data: dailyPoolsCapability, DependsOn: []string{"close"}},
		{ID: "analysis", Kind: NodeAgent, Title: "复盘分析", Prompt: "根据本交易日已验证的数据写复盘，逐条标出缺口和证据。", DependsOn: []string{"pools"}},
		{ID: "report", Kind: NodeOutput, Title: "写入每日报告", Output: OutputReport, DependsOn: []string{"analysis"}},
	}}
}

func (r *Runner) workflow(ctx context.Context, id string) (Workflow, error) {
	wf, err := r.store.GetWorkflow(ctx, id)
	if id == dailyReviewID && errors.Is(err, fs.ErrNotExist) {
		return dailyReviewTemplate(), nil
	}
	return wf, err
}

func (r *Runner) ListWorkflows(ctx context.Context) ([]Workflow, error) {
	list, err := r.store.ListWorkflows(ctx)
	if err != nil {
		return nil, err
	}
	for _, wf := range list {
		if wf.ID == dailyReviewID {
			return list, nil
		}
	}
	return append([]Workflow{dailyReviewTemplate()}, list...), nil
}
