package capability

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestPercentileOfUsesMidRank(t *testing.T) {
	hist := []float64{1, 2, 3, 4}
	cases := map[float64]float64{0: 0, 1: 12.5, 3: 62.5, 2.5: 50, 5: 100}
	for v, want := range cases {
		if got := market.PercentileOf(v, hist); math.Abs(got-want) > 1e-9 {
			t.Errorf("market.PercentileOf(%v) = %v，应为 %v", v, got, want)
		}
	}
	if got := market.PercentileOf(7, []float64{7, 7, 7}); got != 50 {
		t.Errorf("与历史全部相等应在 50 分位，实际 %v", got)
	}
}

func days(n int, from time.Time, value func(i int) float64) []datedValue {
	out := make([]datedValue, n)
	for i := range out {
		out[i] = datedValue{Date: from.AddDate(0, 0, -i).Format(time.DateOnly), Value: value(i)}
	}
	return out
}

func TestPositionOfFiltersAndCountsSamples(t *testing.T) {
	v := 30.0
	hist := []datedValue{
		{Date: "2026-11-13", Value: 999}, // 基准日当天：不能算进历史
		{Date: "2026-11-07", Value: math.NaN()},
		{Date: "2026-11-08", Value: math.Inf(1)},
		{Date: "2026-11-14", Value: 999}, // 之后的日子
		{Date: "2026-11-12", Value: 10},
		{Date: "2026-11-12", Value: 999}, // 同一天第二次出现：只取第一次
		{Date: "2026-11-11", Value: 20},
		{Date: "2026-11-10", Value: 40},
		{Date: "2026-11-09", Value: 50},
		{Date: "2026-11-06", Value: 30},
	}
	pos := positionOf(&v, "", hist, "2026-11-13", "无历史")
	if pos.Samples != 5 || pos.From != "2026-11-06" || pos.To != "2026-11-12" || pos.Basis != "close" {
		t.Fatalf("样本应为 5 天（11-06 至 11-12），实际 %+v", pos)
	}
	if pos.Pct == nil || math.Abs(*pos.Pct-50) > 1e-9 {
		t.Fatalf("30 在 [10 20 40 50 30] 里应为 50 分位，实际 %v", pos.Pct)
	}

	short := positionOf(&v, "", hist[4:8], "2026-11-13", "无历史")
	if short.Pct != nil || short.Samples != 3 || !strings.Contains(short.Reason, "不足") {
		t.Fatalf("3 天样本不应给分位，只报样本数，实际 %+v", short)
	}

	unknown := positionOf(nil, "盘前未开盘", hist, "2026-11-13", "无历史")
	if unknown.Pct != nil || unknown.Samples != 5 || unknown.Reason != "盘前未开盘" {
		t.Fatalf("今日值未知时不给分位、沿用今日值的原因，实际 %+v", unknown)
	}

	empty := positionOf(&v, "", nil, "2026-11-13", "四池归档里没有更早的交易日")
	if empty.Pct != nil || empty.Samples != 0 || empty.Reason != "四池归档里没有更早的交易日" {
		t.Fatalf("没有历史时写明原因，实际 %+v", empty)
	}
}

func TestPositionOfKeepsMostRecentWindow(t *testing.T) {
	base := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	// 最近 250 天都是 100，更早的 50 天是 0：窗口外的低值不能拉低分位
	hist := days(PositionWindow+50, base, func(i int) float64 {
		if i < PositionWindow {
			return 100
		}
		return 0
	})
	v := 100.0
	pos := positionOf(&v, "", hist, "2026-11-13", "")
	if pos.Samples != PositionWindow || pos.To != "2026-11-12" {
		t.Fatalf("应只取最近 %d 天，实际 %+v", PositionWindow, pos)
	}
	if pos.Pct == nil || *pos.Pct != 50 {
		t.Fatalf("窗口内全部相等应为 50 分位，实际 %v", pos.Pct)
	}
}

func TestHistoryValuesSkipIncomparableDays(t *testing.T) {
	breadth := breadthHistoryValues([]market.BreadthHistoryDay{
		{Date: "2026-11-10", Up: 1, Status: "ok", Phase: "close"},
		{Date: "2026-11-09", Up: 2, Status: "ok"},
		{Date: "2026-11-06", Up: 3, Status: "partial", Phase: "close"},
		{Date: "2026-11-05", Up: 4, Status: "ok", Phase: "intraday"},
		{Date: "2026-11-04", Up: 5, Status: "ok", Phase: "mixed"},
	}, func(d *market.BreadthHistoryDay) float64 { return float64(d.Up) })
	if len(breadth) != 1 || breadth[0].Value != 1 {
		t.Fatalf("只应保留标明已收盘的完整定稿日，实际 %+v", breadth)
	}

	pools := poolHistoryValues([]PoolHistoryDay{
		{Date: "2026-11-10", Counts: market.PoolCounts{ZT: 40, ZB: 5, SealRate: 88}},
		{Date: "2026-11-09", Counts: market.PoolCounts{ZT: 30, ZB: 9, SealRate: 76}, Errors: map[string]string{"ZB": "炸板池缺失"}},
	}, []string{"ZT", "ZB"}, func(c market.PoolCounts) float64 { return c.SealRate })
	if len(pools) != 1 || pools[0].Date != "2026-11-10" {
		t.Fatalf("封板率要涨停、炸板两池都完好，缺一池的日子不算，实际 %+v", pools)
	}
}

func TestBuildPrevMetricsAddsPositions(t *testing.T) {
	var poolDays []PoolHistoryDay
	var breadthDays []market.BreadthHistoryDay
	base := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 8; i++ {
		date := base.AddDate(0, 0, -i).Format(time.DateOnly)
		poolDays = append(poolDays, PoolHistoryDay{Date: date, Counts: market.PoolCounts{ZT: 20 + i*5, ZB: 5, DT: 3, SealRate: 80, MaxBoard: 4}})
		breadthDays = append(breadthDays, market.BreadthHistoryDay{Date: date, Up: 1000 + i*400, Down: 3000, Flat: 100, Status: "ok", Phase: "close"})
	}
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:        shTime(t, "2026-11-11 15:30"),
		TradeDate:   shTime(t, "2026-11-11 00:00"),
		PrevDate:    shTime(t, "2026-11-10 00:00"),
		Phase:       market.PhaseClosed,
		TodayPool:   &market.PoolSnapshot{Date: "20261111", Counts: market.PoolCounts{ZT: 40, ZB: 6, DT: 2, SealRate: 86.96, MaxBoard: 7}},
		PrevPool:    &market.PoolSnapshot{Date: "20261110", Counts: market.PoolCounts{ZT: 20, ZB: 5, DT: 3, SealRate: 80, MaxBoard: 4}},
		Overview:    &market.MarketOverview{Up: 3200, Down: 1600, Flat: 200, Sample: 5000, Quoted: 5000, Median: ptr(0.35), Date: "2026-11-11"},
		Breadth:     breadthDays,
		PoolHistory: poolDays,
	})
	zt := metricByID(t, packet, "zt_count").Position
	if zt == nil || zt.Samples != 8 || zt.Pct == nil {
		t.Fatalf("涨停数应基于 8 天归档给出分位，实际 %+v", zt)
	}
	// 历史涨停 20..55，今日 40：比它小的 20 25 30 35 共 4 天，相等 1 天 → (4 + 0.5) / 8
	if math.Abs(*zt.Pct-56.25) > 1e-9 {
		t.Fatalf("涨停数分位应为 56.25，实际 %v", *zt.Pct)
	}
	up := metricByID(t, packet, "up_count").Position
	if up == nil || up.Samples != 8 || up.Pct == nil {
		t.Fatalf("上涨家数应基于 8 天广度给出分位，实际 %+v", up)
	}
	med := metricByID(t, packet, "median_pct").Position
	if med == nil || med.Pct != nil || med.Samples != 0 || med.Reason == "" {
		t.Fatalf("涨跌中位数没有逐日历史：不给分位并写原因，实际 %+v", med)
	}
}

func TestLoadPoolHistoryReadsStoreAndReportsGaps(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-12 20:00"), testkit.Calendar{})
	snaps := map[string]market.PoolSnapshot{}
	put := func(day string, errs map[string]string) {
		snap := market.PoolSnapshot{Date: strings.ReplaceAll(day, "-", ""), ZT: []market.PoolStock{{Code: "600001"}}, Errors: errs}
		snap.Counts = market.PoolCounts{ZT: 1, ZB: 2}
		snaps["|"+day] = snap
	}
	put("2026-11-10", nil)
	put("2026-11-11", map[string]string{"ZB": "炸板池原件损坏"})
	put("2026-11-12", nil)
	r := resolve.New(pools.Spec(), clock, nil, 0, testkit.Fixed("fixture", snaps))
	t.Cleanup(pools.Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))

	got, note := loadPoolHistory(t.Context(), "20261111", 2)
	if note != "" || len(got) != 2 || got[0].Date != "2026-11-10" || got[1].Date != "2026-11-11" {
		t.Fatalf("应读出不晚于 11-11 的两个交易日（旧到新），实际 %+v（%s）", got, note)
	}
	if got[1].Errors["ZB"] == "" || got[1].Counts.ZT != 1 {
		t.Fatalf("坏掉的炸板池要留在 Errors 里，其它池照常计数，实际 %+v", got[1])
	}
	if vals := poolHistoryValues(got, []string{"ZB"}, func(c market.PoolCounts) float64 { return float64(c.ZB) }); len(vals) != 1 {
		t.Fatalf("炸板数分位不应计入炸板池损坏的那天，实际 %+v", vals)
	}
	got, note = loadPoolHistory(t.Context(), "2026-11-12", 5)
	if len(got) != 3 || !strings.Contains(note, "3/5") {
		t.Fatalf("历史不足要如实写明并交给后台补数，实际 %d 天（%s）", len(got), note)
	}
	r.Backfill.Wait()
}
