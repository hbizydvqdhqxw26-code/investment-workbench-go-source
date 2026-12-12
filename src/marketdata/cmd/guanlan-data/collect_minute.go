package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 全市场分时特征：保持最近 minuteCollectDays 个交易日齐全（盘面全景的历史基线），每次最多现算 minuteCollectPerRun 天
// （通达信历史分时全市场一天 21–28 秒），没齐就隔 collectBacklogRetry 再来；齐了排到下一个交易日收盘定稿后。
// 每次跑完删掉最近 RawRetentionDays 个交易日以前的原始分时，特征保留。
const (
	minuteCollectDays   = 60
	minuteCollectPerRun = 10
)

func minuteCollectOpen() time.Duration {
	return time.Duration(market.TradingSessionBounds().Close)*time.Minute + minute.FeaturesSpec().FinalizeAfter
}

func nextMinuteCollect(now time.Time, watermark string, _ bool) time.Time {
	return nextBackfillCollect(now, watermark, minuteCollectOpen())
}

func collectMinute(ctx context.Context, _ *sql.DB, now time.Time, _ string) (product.CollectOutcome, error) {
	out, detail, err := collectBackfill(ctx, now, minuteCollectOpen(), minuteCollectDays, minuteCollectPerRun, "分时特征",
		func(ctx context.Context, day string) bool {
			env, ok := minute.FeaturesCached(ctx, day)
			return ok && env.Status == "ok"
		},
		func(ctx context.Context, day string) backfillDay {
			env := minute.Features(ctx, day)
			got := backfillDay{rows: len(env.Value.Rows), complete: env.Status == "ok"}
			switch {
			case got.complete:
			case env.HasValue():
				got.gap = fmt.Sprintf("分时特征 %s 取到 %d/%d 只，%d 只所在批次未取到，下次重取", day, len(env.Value.Rows), env.Value.Requested, len(env.Value.Failed))
			default:
				got.gap = fmt.Sprintf("分时特征 %s 未取到：%s", day, issueText(env.Issues))
			}
			return got
		})
	if err != nil {
		return out, err
	}
	target := detail["target"].(string)
	if retained, err := collectClock(now).TradingDaysBack(target, minute.RawRetentionDays); err == nil && len(retained) == minute.RawRetentionDays {
		pruned, err := minute.PruneRawBefore(ctx, retained[len(retained)-1])
		detail["raw_pruned"], detail["raw_kept_from"] = pruned, retained[len(retained)-1]
		if err != nil {
			out.Gaps = append(out.Gaps, "原始分时过期删除失败："+err.Error())
		}
	}
	out.Detail = detail
	return out, nil
}
