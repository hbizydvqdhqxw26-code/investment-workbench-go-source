package data

import (
	"context"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"

	"gorm.io/gorm/clause"
)

// 盘中广度与四池计数的 5 分钟留存（intraday_market_sample，《看板信息架构》五/六节第 1 项）。
//
// 指标带的成交额、上证涨幅能比「昨日同一时刻」，是因为分时接口自带前一日的分钟序列；
// 上涨家数、涨停、炸板这些没有现成的历史分钟数据，本机不留，盘中就永远只能比昨收。
// 所以连续竞价期间每 5 分钟把全市场快照与四池计数各留一行，第二天起指标带就能按同一时刻对比。

// IntradaySampleCron 每 5 分钟的第 20 秒采一次（给行情快照留出刷新时间）；是否在连续竞价由
// CollectIntradaySample 按交易日历再判一次，这里的小时范围只是让夜里不白白唤醒。
const IntradaySampleCron = "CRON_TZ=Asia/Shanghai 20 */5 9-15 * * 1-5"

// IntradaySampleBucket 采样时刻所在的 5 分钟格：当天第几分钟，向下取整到 5。
func IntradaySampleBucket(t time.Time) int {
	local := t.In(TradingLocation)
	m := local.Hour()*60 + local.Minute()
	return m - m%capability.IntradaySampleStep
}

// BuildIntradaySample 用一份全市场快照与一份池子快照组装一行留存。纯计算：不取数、不读时钟。
// 快照日期不是 now 当天、或快照已过期的那一路整组留空；两路都留空时返回 ok=false，不写空行。
func BuildIntradaySample(now time.Time, ov *MarketOverview, pool *PoolSnapshot) (models.IntradayMarketSample, bool) {
	local := now.In(TradingLocation)
	day := local.Format(time.DateOnly)
	row := models.IntradayMarketSample{
		TradeDate: day,
		Minute:    IntradaySampleBucket(local),
		SampledAt: local,
	}
	breadth := false
	if ov != nil && ov.Date == day && !ov.Stale && ov.Sample > 0 {
		breadth = true
		row.Up, row.Down, row.Flat, row.Sample = intPtr(ov.Up), intPtr(ov.Down), intPtr(ov.Flat), intPtr(ov.Sample)
		row.LimitUp, row.LimitDown = intPtr(ov.LimitUp), intPtr(ov.LimitDown)
		row.Median = copyFloat(ov.Median)
		row.AmountTotal = copyFloat(ov.AmountTotal)
		for _, q := range ov.Indices {
			if q.Code == "sh000001" {
				row.ShIndexPct = copyFloat(q.ChangePct)
			}
		}
		row.BreadthAsOf = ov.AsOf
	}
	pools := false
	if pool != nil && pool.Date == local.Format("20060102") {
		c := pool.Counts
		ok := func(name string) bool { return pool.Errors[name] == "" }
		if ok("ZT") {
			pools = true
			row.ZT, row.LianBan, row.MaxBoard = intPtr(c.ZT), intPtr(c.LianBan), intPtr(c.MaxBoard)
		}
		if ok("ZB") {
			pools = true
			row.ZB = intPtr(c.ZB)
		}
		if ok("ZT") && ok("ZB") {
			row.SealRate = floatPtr(c.SealRate)
		}
		if ok("DT") {
			pools = true
			row.DT = intPtr(c.DT)
		}
		if ok("YZT") {
			pools = true
			row.YRate = floatPtr(c.YRate)
		}
		row.PoolFetchedAt = pool.FetchedAt
	}
	return row, breadth || pools
}

// SaveIntradaySample 按（交易日, 时间格）写入；同一格重复采样时用后一次覆盖。
func SaveIntradaySample(row models.IntradayMarketSample) error {
	if db.Dao == nil {
		return fmt.Errorf("数据库未打开")
	}
	return db.Dao.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "trade_date"}, {Name: "minute"}},
		UpdateAll: true,
	}).Create(&row).Error
}

// 取数深口：单测替换它们，不联网。
var (
	intradayOverview = getFreshMarketOverview
	intradayPool     = func() PoolSnapshot { return pools.Snapshot(resolve.WithFresh(context.Background()), "") }
)

// CollectIntradaySample 定时任务入口：只在连续竞价时段（含上午、下午两个收盘时刻）采样。
// 返回是否写入了一行；不在时段内返回 false, nil。
func CollectIntradaySample(now time.Time) (bool, error) {
	if TradingPhaseAt(now) != PhaseContinuous {
		return false, nil
	}
	ov := intradayOverview()
	pool := intradayPool()
	row, ok := BuildIntradaySample(now, &ov, &pool)
	if !ok {
		return false, fmt.Errorf("全市场快照与池子都不是当天的数据（快照 %q：%s；池子 %q：%v）",
			ov.Date, firstNonEmptyStr(ov.Error, "日期不符或已过期"), pool.Date, pool.Errors)
	}
	if err := SaveIntradaySample(row); err != nil {
		return false, err
	}
	return true, nil
}

// RunIntradaySample 给 cron 用：结果只记日志。
func RunIntradaySample() {
	wrote, err := CollectIntradaySample(time.Now())
	if err != nil {
		logger.SugaredLogger.Warnf("盘中广度留存失败：%v", err)
		return
	}
	if wrote {
		logger.SugaredLogger.Debugf("盘中广度留存：已写入")
	}
}

// minuteClock 当天第几分钟 → HH:MM。
func minuteClock(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func intPtr(v int) *int { return &v }

func copyFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func floatPtr(v float64) *float64 {
	return &v
}
