package capability

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 指标在已有历史里的位置（分位），给指标格回答「这个数高不高」（《可视化组件规划》第一步）。
//
// 口径：
//   - 历史只取严格早于基准日的交易日，最多 PositionWindow 天，取最近的那些；
//   - 只用可比的收盘值：广度定稿要 status=ok 且 phase=close，四池归档要对应池子没有取数错误；
//   - 样本少于 PositionMinSamples 时只报样本数，不给分位：几天的分位没有意义；
//   - 分位用中位秩：比今日值小的占比，加上与今日值相等的一半；今日值未知时不给分位；
//   - 盘中的今日值是半天的累计，和历史收盘值比会偏低。Basis 写明历史是收盘值，界面据此提示。
//
// 研究框架要的是 250 日分位；本机历史补齐之前，样本数如实写出，不假装是 250 日。

const (
	PositionWindow     = market.PositionWindow
	PositionMinSamples = market.PositionMinSamples
	positionBasisClose = "close"
)

type MetricPosition = market.MetricPosition
type datedValue = market.DatedValue

func positionOf(value *float64, valueReason string, hist []datedValue, tradeDate, noHistory string) *MetricPosition {
	return market.PositionOf(value, valueReason, hist, tradeDate, noHistory, positionBasisClose)
}

// PoolHistoryDay 一个交易日的四池计数；Errors 按池子记取数错误（与 market.PoolSnapshot 同口径）。
type PoolHistoryDay struct {
	Date   string // YYYY-MM-DD
	Counts market.PoolCounts
	Errors map[string]string
}

// loadPoolHistory 截至 maxDay（YYYYMMDD 或 YYYY-MM-DD，含）最近 limit 个交易日的四池计数。
func loadPoolHistory(ctx context.Context, maxDay string, limit int) ([]PoolHistoryDay, string) {
	days, reason := pools.History(ctx, maxDay, limit)
	out := make([]PoolHistoryDay, 0, len(days))
	for _, d := range days {
		out = append(out, PoolHistoryDay{Date: d.Date, Counts: d.Counts, Errors: d.Errors})
	}
	return out, reason
}

// poolHistoryValues 取四池历史里某指标的逐日值；涉及的池子有取数错误的日子不算。
func poolHistoryValues(days []PoolHistoryDay, pools []string, pick func(market.PoolCounts) float64) []datedValue {
	out := make([]datedValue, 0, len(days))
	for _, d := range days {
		bad := false
		for _, p := range pools {
			if d.Errors[p] != "" {
				bad = true
				break
			}
		}
		if !bad {
			out = append(out, datedValue{Date: d.Date, Value: pick(d.Counts)})
		}
	}
	return out
}

// breadthHistoryValues 取广度定稿库里完整的收盘日。
func breadthHistoryValues(days []market.BreadthHistoryDay, pick func(*market.BreadthHistoryDay) float64) []datedValue {
	out := make([]datedValue, 0, len(days))
	for i := range days {
		d := &days[i]
		if d.Status != "ok" || d.Phase != "close" {
			continue
		}
		out = append(out, datedValue{Date: normalizeHistoryDate(d.Date), Value: pick(d)})
	}
	return out
}

// breadthMedianHistoryValues 取广度归档里含有效涨跌中位数（%）的收盘日序列，用于涨跌中位数历史分位。
func breadthMedianHistoryValues(days []market.BreadthHistoryDay) []datedValue {
	out := make([]datedValue, 0, len(days))
	for i := range days {
		d := &days[i]
		if d.Status != "ok" || d.Phase != "close" || d.MedianPct == nil {
			continue
		}
		out = append(out, datedValue{Date: normalizeHistoryDate(d.Date), Value: *d.MedianPct})
	}
	return out
}
