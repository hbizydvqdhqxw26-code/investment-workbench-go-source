package main

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"go-stock/backend/data"
)

// GetScreenerCatalog 返回选股筛选器字段目录、范围与扩展槽元数据。
func (a *App) GetScreenerCatalog() data.ScreenerCatalog {
	return data.GetScreenerCatalog()
}

// ValidateScreenSpecDraft 校验筛选草案并返回规范化结果与编译预览。
func (a *App) ValidateScreenSpecDraft(spec data.ScreenSpec) data.ScreenSpecDraftValidation {
	return data.ValidateScreenSpecDraft(spec)
}

// RunStockScreener 执行实时选股筛选，返回命中列表、分布直方图与聚合指标。
func (a *App) RunStockScreener(spec data.ScreenSpec) data.ScreenerResult {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return data.RunStockScreener(ctx, spec)
}

// ListDynamicBoards 返回全部动态板块规范列表。
func (a *App) ListDynamicBoards() ([]data.ScreenSpec, error) {
	return data.ListDynamicBoards()
}

// SaveDynamicBoard 保存或更新一个动态板块。
func (a *App) SaveDynamicBoard(spec data.ScreenSpec) (data.ScreenSpec, error) {
	return data.SaveDynamicBoard(spec)
}

// DeleteDynamicBoard 按 ID 删除动态板块。
func (a *App) DeleteDynamicBoard(id string) error {
	return data.DeleteDynamicBoard(id)
}

// EvaluateDynamicBoardSummaries 一次性评估全部动态板块的实时家数与平均涨跌幅。
func (a *App) EvaluateDynamicBoardSummaries() ([]data.DynamicBoardSummary, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return data.EvaluateDynamicBoardSummaries(ctx)
}

// GetDynamicBoardState 返回单个动态板块当前已确认的在池成员与最近状态。
func (a *App) GetDynamicBoardState(boardID string) (data.DynamicBoardState, error) {
	return data.GetDynamicBoardState(boardID)
}

// ListDynamicBoardEvents 返回单个或全部动态板块的入池/出池变动事件记录（最新在前）。
func (a *App) ListDynamicBoardEvents(boardID string, limit int) ([]data.DynamicBoardEvent, error) {
	return data.ListDynamicBoardEvents(boardID, limit)
}

// RunDynamicBoardTick 手动触发一次时钟驱动的动态板块状态机评估并推送前端事件。
func (a *App) RunDynamicBoardTick() (data.DynamicBoardTickReport, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return data.RunDynamicBoardTick(ctx)
}

// StudyStockScreener 同引擎历史命中验证（回放日定点前复权 + 冷却去重 + T+1 可交易性 + 1/3/5/10/20日统计）。
func (a *App) StudyStockScreener(req data.ScreenerStudyRequest) (*screener.StudyResult, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return data.StudyStockScreener(ctx, req)
}

// ListCustomIndicators 返回全部已保存的自定义指标定义。
func (a *App) ListCustomIndicators() ([]screener.CustomIndicatorSpec, error) {
	return data.ListCustomIndicators()
}

// SaveCustomIndicator 校验并原子保存或更新一个自定义指标。
func (a *App) SaveCustomIndicator(spec screener.CustomIndicatorSpec) (screener.CustomIndicatorSpec, error) {
	return data.SaveCustomIndicator(spec)
}

// DeleteCustomIndicator 按 ID 删除自定义指标。
func (a *App) DeleteCustomIndicator(id string) error {
	return data.DeleteCustomIndicator(id)
}

// ValidateCustomIndicatorDraft 静态解析并校验自定义指标草案（支持通达信多行公式粘贴）。
func (a *App) ValidateCustomIndicatorDraft(rawFormula string, spec screener.CustomIndicatorSpec) data.CustomIndicatorDraftResult {
	return data.ValidateCustomIndicatorDraft(rawFormula, spec)
}

// EvalCustomIndicators 单股求值自定义指标（超级图表复用与选股器同一套 Go 引擎，零双引擎漂移）。
func (a *App) EvalCustomIndicators(req data.EvalCustomIndicatorsRequest) ([]screener.EvalCustomIndicatorResult, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return data.EvalCustomIndicators(ctx, req)
}
