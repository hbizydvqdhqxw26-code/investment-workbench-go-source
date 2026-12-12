package main

import (
	"context"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// collectBacklogRetry 回补没齐时，下一次采集的间隔。
const collectBacklogRetry = 10 * time.Minute

func collectClock(now time.Time) resolve.Clock {
	clk := resolve.SystemClock()
	clk.Now = func() time.Time { return now }
	return clk
}

// collectSettledTarget 当前已定稿的最近交易日：今天过了 open（自当天零点起）是今天，否则是上一个交易日。
func collectSettledTarget(now time.Time, open time.Duration) (string, error) {
	clk := collectClock(now)
	today := clk.Today()
	local := now.In(market.TradingLocation)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, market.TradingLocation)
	if trading, known := clk.IsTradingDay(today); known && trading && !local.Before(midnight.Add(open)) {
		return today, nil
	}
	return clk.PrevTradingDay(today)
}

// nextBackfillCollect 没齐（水位落后于最近定稿日）就隔 collectBacklogRetry 再来；齐了排到下一个交易日 open 起的发布窗口。
func nextBackfillCollect(now time.Time, watermark string, open time.Duration) time.Time {
	if target, err := collectSettledTarget(now, open); err == nil && watermark < target {
		return now.Add(collectBacklogRetry)
	}
	return nextWindowCollect(now, watermark, open, futuresCollectClose, futuresCollectRetry)
}

// backfillDay 一天的处理结果。
type backfillDay struct {
	rows     int
	complete bool
	gap      string
}

// collectBackfill 保持截至最近定稿日的 window 个交易日齐全：已齐的跳过（done 只读本地），
// 未齐的每次最多处理 perRun 天（fetch 可联网），其余记为待回补；全部齐了才推进水位。
func collectBackfill(ctx context.Context, now time.Time, open time.Duration, window, perRun int, what string,
	done func(context.Context, string) bool, fetch func(context.Context, string) backfillDay) (product.CollectOutcome, map[string]any, error) {
	target, err := collectSettledTarget(now, open)
	if err != nil {
		return product.CollectOutcome{}, nil, err
	}
	days, err := collectClock(now).TradingDaysBack(target, window)
	if err != nil {
		return product.CollectOutcome{}, nil, err
	}
	var out product.CollectOutcome
	var computed, pending []string
	complete := 0
	for _, day := range days {
		if done(ctx, day) {
			complete++
			continue
		}
		if len(computed) == perRun || ctx.Err() != nil {
			pending = append(pending, day)
			continue
		}
		computed = append(computed, day)
		got := fetch(ctx, day)
		out.Rows += got.rows
		if got.complete {
			complete++
		} else if got.gap != "" {
			out.Gaps = append(out.Gaps, got.gap)
		}
	}
	if len(pending) > 0 {
		out.Gaps = append(out.Gaps, fmt.Sprintf("还有 %d 个交易日的%s待回补（最早 %s）", len(pending), what, pending[len(pending)-1]))
	}
	if complete == len(days) {
		out.Watermark = target
	}
	return out, map[string]any{"target": target, "window_days": len(days), "complete_days": complete, "computed": computed}, nil
}
