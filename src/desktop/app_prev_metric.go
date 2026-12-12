package main

// app_prev_metric.go — 阶段 1 的 Go 绑定（R-WB-205/206，规格《指标带前一交易日》FR-05/FR-06）。
// 前端与侧栏模型都经这两个绑定读「前一交易日」与时点，不各自推日期、不拿昨收冒充盘中同期。

import (
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
)

// GetMarketTempMetrics returns turnover and Shanghai index metrics for the temperature panel.
func (a *App) GetMarketTempMetrics() capability.PrevMetricPacket {
	return capability.GetMarketTempMetricsPacket(resolve.SystemClock().Now(), db.Dao)
}

// GetSentimentMetrics returns the five pool-backed sentiment metrics without waiting on full-market quotes or trends.
func (a *App) GetSentimentMetrics() capability.PrevMetricPacket {
	return capability.GetSentimentMetricsPacket(resolve.SystemClock().Now(), db.Dao)
}

// GetBreadthMetrics returns the four breadth metrics without waiting on pools or intraday trends.
func (a *App) GetBreadthMetrics() capability.PrevMetricPacket {
	return capability.GetBreadthMetricsPacket(resolve.SystemClock().Now(), db.Dao)
}

// GetPrevMetrics 阶段 1：11 项核心指标的今日值与前一交易日基准（prev_close / prev_same_time）。
// asOf 为空取当前时刻；显式时点用于当天或最近交易日。
func (a *App) GetPrevMetrics(asOf string) capability.PrevMetricPacket {
	raw := strings.TrimSpace(asOf)
	at := time.Now()
	if raw != "" {
		parsed, err := capability.ParsePrevMetricTime(raw)
		if err != nil {
			return capability.PrevMetricPacket{AsOf: raw, Errors: map[string]string{"as_of": err.Error()}}
		}
		at = parsed
	}
	return capability.GetPrevMetricsPacket(at, db.Dao)
}
