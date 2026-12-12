package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 定稿四池：交易日盘后包就绪（16:41）后取当天，当晚采到的才不是补录档；并把同花顺仍能回溯的日子（约 250 个交易日）
// 全部补进本地——同花顺的窗口每天往前滚，滚出去的日子就再也取不到了。2026-12-08 实测同花顺一天约 0.5 秒、无限频；
// 每天另需当天盘后包（已有则读本地），每次最多补 poolsCollectPerRun 天，没齐隔 collectBacklogRetry 再来。
const poolsCollectPerRun = 50

var (
	poolsCollectDone  = pools.SettledOn
	poolsCollectFetch = func(ctx context.Context, day string) market.PoolSnapshot { return pools.Snapshot(ctx, day) }
)

func poolsCollectOpen() time.Duration {
	return time.Duration(market.TradingSessionBounds().Close)*time.Minute + pools.Spec().FinalizeAfter
}

func nextPoolsCollect(now time.Time, watermark string, _ bool) time.Time {
	return nextBackfillCollect(now, watermark, poolsCollectOpen())
}

func collectPools(ctx context.Context, _ *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	// 回补窗口不超过同花顺可回溯的深度：以今天为 0，最近定稿日在盘前是上一交易日，窗口最早一天的深度仍在边界内。
	out, detail, err := collectBackfill(ctx, now, poolsCollectOpen(), pools.HistoryDepth(), poolsCollectPerRun, "定稿四池",
		func(ctx context.Context, day string) bool {
			_, ok := poolsCollectDone(ctx, day)
			return ok
		},
		func(ctx context.Context, day string) backfillDay {
			snap := poolsCollectFetch(ctx, day)
			got := backfillDay{rows: len(snap.ZT) + len(snap.ZB) + len(snap.DT),
				complete: snap.Status == contract.StatusOK && snap.Layer == resolve.LayerFrozen}
			if !got.complete {
				got.gap = fmt.Sprintf("定稿四池 %s 未取齐（%s）：%s", day, snap.Status, issueText(snap.Issues))
			}
			return got
		})
	out.Detail = detail
	return out, err
}
