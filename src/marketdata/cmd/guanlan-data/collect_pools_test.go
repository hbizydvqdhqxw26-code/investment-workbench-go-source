package main

import (
	"context"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestPoolsCollectSchedule(t *testing.T) {
	weekdayCalendar(t)
	for _, c := range []struct{ now, watermark, want string }{
		{"2026-12-07 14:00", "2026-12-04", "2026-12-07 16:41"}, // 上一交易日已齐，等今天盘后包就绪
		{"2026-12-07 14:00", "2026-12-03", "2026-12-07 14:10"}, // 还有欠账：隔 10 分钟接着补
		{"2026-12-07 16:50", "2026-12-04", "2026-12-07 17:00"}, // 今天已定稿未取
		{"2026-12-07 16:50", "2026-12-07", "2026-12-08 16:41"},
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.now, market.TradingLocation)
		if got := nextPoolsCollect(at, c.watermark, true).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s watermark %s: next %s, want %s", c.now, c.watermark, got, c.want)
		}
	}
}

// 回补窗口等于同花顺可回溯的深度：每次补 50 天，补满后推进水位；已存的日子不再联网。
func TestPoolsCollectBackfillsWholeTHSWindow(t *testing.T) {
	weekdayCalendar(t)
	now, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-07 17:00", market.TradingLocation)
	stored := map[string]bool{}
	fetched := map[string]int{}
	oldDone, oldFetch := poolsCollectDone, poolsCollectFetch
	t.Cleanup(func() { poolsCollectDone, poolsCollectFetch = oldDone, oldFetch })
	poolsCollectDone = func(_ context.Context, day string) (market.PoolSnapshot, bool) {
		return market.PoolSnapshot{}, stored[day]
	}
	poolsCollectFetch = func(_ context.Context, day string) market.PoolSnapshot {
		fetched[day]++
		if day == "2026-11-30" && fetched[day] == 1 {
			return market.PoolSnapshot{Status: contract.StatusPartial, Layer: resolve.LayerFrozen,
				Issues: []contract.Issue{{Code: "pool_missing:DT", Detail: "跌停池缺失"}}}
		}
		stored[day] = true
		return market.PoolSnapshot{Status: contract.StatusOK, Layer: resolve.LayerFrozen, ZT: make([]market.PoolStock, 3)}
	}
	window := pools.HistoryDepth()
	runs := 0
	for ; runs < 10; runs++ {
		out, err := collectPools(t.Context(), nil, now, "")
		if err != nil {
			t.Fatal(err)
		}
		detail := out.Detail.(map[string]any)
		if detail["window_days"] != window {
			t.Fatalf("window %v, want %d", detail["window_days"], window)
		}
		if runs == 0 && (len(detail["computed"].([]string)) != poolsCollectPerRun || out.Watermark != "" || len(out.Gaps) != 2) {
			t.Fatalf("first run: %+v", out)
		}
		if out.Watermark == "2026-12-07" {
			break
		}
	}
	// 250 天加上 11-30 未取齐重取一次，共 251 次取数，每次 50 天：第 6 次补齐。
	if runs+1 != 6 {
		t.Fatalf("caught up after %d runs, want 6", runs+1)
	}
	if len(fetched) != window || fetched["2026-11-30"] != 2 {
		t.Fatalf("fetched %d days, 2026-11-30 %d times", len(fetched), fetched["2026-11-30"])
	}
}
