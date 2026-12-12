package main

import (
	"time"

	"go-stock/backend/data"
)

const klineHistoryWarmupBars = 250

// GetStockKLineHistoryPage returns older bars plus the existing leftmost candle,
// prefixed with up to 250 warmup bars so indicator windows never blank at the left edge.
// The chart compares that overlapping candle before it joins a continuation.
func (a *App) GetStockKLineHistoryPage(code, _ string, klt string, limit int, adjust, pivot, provider string) *data.KLineSourceResult {
	if limit < 1 || limit > 400 || provider == "" {
		return &data.KLineSourceResult{Note: "历史续页参数无效"}
	}
	date, err := time.Parse(time.DateOnly, pivot)
	if err != nil || pivot != date.Format(time.DateOnly) {
		return &data.KLineSourceResult{Note: "历史续页起点日期无效"}
	}
	if provider == "eastmoney" || provider == "tdx-mac" {
		return &data.KLineSourceResult{Note: "当前来源暂不支持可核对的同源历史续页"}
	}
	fetchLimit := limit + 1 + klineHistoryWarmupBars
	result, _ := data.SharedDailyKLine(a.ctx, code, klt, fetchLimit, adjust, pivot, provider)
	if result == nil {
		return &data.KLineSourceResult{Note: "当前数据源暂未返回可核对的历史续页"}
	}
	return result
}
