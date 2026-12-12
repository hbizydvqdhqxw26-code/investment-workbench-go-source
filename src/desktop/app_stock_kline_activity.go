package main

import "go-stock/backend/data"

func (a *App) GetStockDailyKLineWithActivity(stockCode, stockName string, limit int, adjustFlag string) *data.KLineSourceResult {
	if limit <= 0 {
		limit = 420
	}
	if limit > 5000 {
		limit = 5000
	}
	if result, handled := data.SharedDailyKLine(a.ctx, stockCode, "101", limit, adjustFlag, "", ""); handled {
		return result
	}
	return data.FetchKLineWithFallback(stockCode, stockName, "101", limit, "", adjustFlag)
}

func (a *App) refreshDailyCharts() {
	if a.ctx != nil && a.ctx.Err() == nil {
		wailsEmit(a.ctx, "market:dayk", map[string]string{"code": "*", "adjust": ""})
	}
}
