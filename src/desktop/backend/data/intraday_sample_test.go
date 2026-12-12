package data

// 盘中留存（intraday_sample.go）的离线验收：组装口径、按格覆盖、同刻对齐（含午休与漏采）、
// 指标带改成「昨同期」，以及定时任务只在连续竞价时段写入。不联网。

import (
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
)

func useIntradaySampleDB(t *testing.T) {
	t.Helper()
	conn := testsupport.TempDB(t)
	if err := conn.AutoMigrate(&models.IntradayMarketSample{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
}

func sampleRow(date string, minute, up, zt int) models.IntradayMarketSample {
	return models.IntradayMarketSample{TradeDate: date, Minute: minute, Up: intPtr(up), ZT: intPtr(zt)}
}

func TestContinuousElapsedAcrossLunch(t *testing.T) {
	cases := []struct {
		clock     string
		elapsed   int
		inSession bool
	}{
		{"2026-11-13 09:20", 0, false},
		{"2026-11-13 09:30", 0, true},
		{"2026-11-13 10:10", 40, true},
		{"2026-11-13 11:30", 120, true},
		{"2026-11-13 12:15", 120, true},
		{"2026-11-13 13:00", 120, true},
		{"2026-11-13 13:20", 140, true},
		{"2026-11-13 15:00", 240, true},
		{"2026-11-13 15:05", 240, false},
	}
	for _, c := range cases {
		at := shTime(t, c.clock)
		elapsed, in := market.ContinuousElapsed(at.Hour()*60 + at.Minute())
		if elapsed != c.elapsed || in != c.inSession {
			t.Fatalf("%s：应为 %d/%v，实际 %d/%v", c.clock, c.elapsed, c.inSession, elapsed, in)
		}
	}
}

func TestBuildIntradaySampleKeepsUnknownAsNull(t *testing.T) {
	now := shTime(t, "2026-11-13 10:12")
	ov := &MarketOverview{
		Date: "2026-11-13", Up: 3100, Down: 1800, Flat: 100, Sample: 5000, LimitUp: 50,
		Median: floatPtr(0.21), AmountTotal: floatPtr(4.2e11), AsOf: "2026-11-13 10:11:58",
		Indices: []MarketIndexQuote{{Code: "sh000001", ChangePct: floatPtr(0.45)}},
	}
	pool := &PoolSnapshot{
		Date:   "20261113",
		Counts: PoolCounts{ZT: 41, ZB: 0, DT: 3, SealRate: 100, MaxBoard: 5, LianBan: 9},
		Errors: map[string]string{"ZB": "空 body"},
	}
	row, ok := BuildIntradaySample(now, ov, pool)
	if !ok {
		t.Fatal("两路都是当天数据，应写入")
	}
	if row.TradeDate != "2026-11-13" || row.Minute != 10*60+10 {
		t.Fatalf("时间格不对：%s %d", row.TradeDate, row.Minute)
	}
	if row.Up == nil || *row.Up != 3100 || row.ShIndexPct == nil || *row.ShIndexPct != 0.45 {
		t.Fatalf("广度没有照抄：%+v", row)
	}
	if row.ZT == nil || *row.ZT != 41 || row.DT == nil {
		t.Fatalf("涨停/跌停池取到了，应写入：%+v", row)
	}
	if row.ZB != nil || row.SealRate != nil {
		t.Fatal("炸板池没取到：炸板数与封板率都应为 NULL，不能写 0 和 100%")
	}

	stale := *ov
	stale.Stale = true
	row, ok = BuildIntradaySample(now, &stale, pool)
	if !ok || row.Up != nil || row.ZT == nil {
		t.Fatalf("快照过期时只留空广度，池子照写：ok=%v %+v", ok, row)
	}
	yesterday := &PoolSnapshot{Date: "20261112", Counts: PoolCounts{ZT: 30}}
	if _, ok := BuildIntradaySample(now, &stale, yesterday); ok {
		t.Fatal("两路都不是当天的数据，不应写空行")
	}
}

func TestSaveIntradaySampleOverwritesSameBucket(t *testing.T) {
	useIntradaySampleDB(t)
	if err := SaveIntradaySample(sampleRow("2026-11-12", 610, 3000, 30)); err != nil {
		t.Fatal(err)
	}
	if err := SaveIntradaySample(sampleRow("2026-11-12", 610, 3050, 31)); err != nil {
		t.Fatal(err)
	}
	var rows []models.IntradayMarketSample
	db.Dao.Find(&rows)
	if len(rows) != 1 || *rows[0].Up != 3050 || *rows[0].ZT != 31 {
		t.Fatalf("同一格应只留后一次：%+v", rows)
	}
}

func TestCollectIntradaySampleOnlyInContinuousSession(t *testing.T) {
	useIntradaySampleDB(t)
	installFixedTradingCalendar(t)
	prevOv, prevPool := intradayOverview, intradayPool
	t.Cleanup(func() { intradayOverview, intradayPool = prevOv, prevPool })
	intradayOverview = func() MarketOverview {
		return MarketOverview{Date: "2026-11-13", Up: 3000, Down: 1900, Flat: 100, Sample: 5000}
	}
	intradayPool = func() PoolSnapshot { return PoolSnapshot{Date: "20261113", Counts: PoolCounts{ZT: 33}} }

	for _, clock := range []string{"2026-11-13 09:20", "2026-11-13 12:10", "2026-11-13 15:05", "2026-11-14 10:00"} {
		wrote, err := CollectIntradaySample(shTime(t, clock))
		if wrote || err != nil {
			t.Fatalf("%s 不在连续竞价时段，不应采样：%v %v", clock, wrote, err)
		}
	}
	wrote, err := CollectIntradaySample(shTime(t, "2026-11-13 10:05"))
	if !wrote || err != nil {
		t.Fatalf("盘中应写入：%v %v", wrote, err)
	}
	var n int64
	db.Dao.Model(&models.IntradayMarketSample{}).Count(&n)
	if n != 1 {
		t.Fatalf("应只有 1 行，实际 %d", n)
	}
}

func TestDefaultIntradayCollectorsUseFreshSnapshots(t *testing.T) {
	const day = "2026-11-13"
	clk := testkit.At(day + " 10:00")
	resolveClock := testkit.ResolveClock(clk, testkit.Calendar{})

	stage := 1
	quoteSrc := &testkit.Provider[market.MarketQuotes]{
		ID: "mock-quotes",
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			if stage == 1 {
				return market.MarketQuotes{
					Provider: "mock-quotes",
					AsOf:     day + " 10:00:00",
					Universe: 2,
					Rows: []market.MarketSnapshotRow{
						{Code: "sh600519", Name: "茅台", Price: ptr(10.5), PreClose: ptr(10.0), ChangePct: ptr(5.0), AsOf: day + " 10:00:00"},
						{Code: "sz000001", Name: "平安", Price: ptr(9.5), PreClose: ptr(10.0), ChangePct: ptr(-5.0), AsOf: day + " 10:00:00"},
					},
				}, resolve.Meta{Provider: "mock-quotes", AsOf: day + " 10:00:00", FetchedAt: day + " 10:00:00"}, nil
			}
			return market.MarketQuotes{
				Provider: "mock-quotes",
				AsOf:     day + " 10:05:00",
				Universe: 2,
				Rows: []market.MarketSnapshotRow{
					{Code: "sh600519", Name: "茅台", Price: ptr(10.8), PreClose: ptr(10.0), ChangePct: ptr(8.0), AsOf: day + " 10:05:00"},
					{Code: "sz000001", Name: "平安", Price: ptr(10.2), PreClose: ptr(10.0), ChangePct: ptr(2.0), AsOf: day + " 10:05:00"},
				},
			}, resolve.Meta{Provider: "mock-quotes", AsOf: day + " 10:05:00", FetchedAt: day + " 10:05:00"}, nil
		},
	}
	qr := resolve.New(quotes.Spec(), resolveClock, resolve.NewMemStore(), 0, quoteSrc)
	qr.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(qr))

	mr := resolve.New(minute.Spec(resolveClock), resolveClock, resolve.NewMemStore(), 0)
	mr.Breaker = resolve.NewBreaker()
	t.Cleanup(minute.Use(mr))

	poolSpec := pools.Spec()
	poolSpec.Validate = func(resolve.Request, market.PoolSnapshot) resolve.Verdict {
		return resolve.Verdict{Usable: true, Complete: true}
	}
	poolSrc := &testkit.Provider[market.PoolSnapshot]{
		ID: "mock-pools",
		Reply: func(resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
			if stage == 1 {
				return market.PoolSnapshot{Date: "20261113", Counts: market.PoolCounts{ZT: 10}, FetchedAt: day + " 10:00:00"},
					resolve.Meta{Provider: "mock-pools", FetchedAt: day + " 10:00:00"}, nil
			}
			return market.PoolSnapshot{Date: "20261113", Counts: market.PoolCounts{ZT: 25}, FetchedAt: day + " 10:05:00"},
				resolve.Meta{Provider: "mock-pools", FetchedAt: day + " 10:05:00"}, nil
		},
	}
	pr := resolve.New(poolSpec, resolveClock, resolve.NewMemStore(), 0, poolSrc)
	pr.Breaker = resolve.NewBreaker()
	t.Cleanup(pools.Use(pr))

	// Seed 10:00:00 memos.
	if ov0 := GetMarketOverview(); ov0.AsOf != day+" 10:00:00" || ov0.Up != 1 {
		t.Fatalf("seed overview failed: %+v", ov0)
	}
	if p0 := GetPoolSnapshot(""); p0.Counts.ZT != 10 {
		t.Fatalf("seed pool failed: %+v", p0)
	}

	// 5 minutes later (expired memos): default intraday collectors must wait for fresh snapshots, not record 10:00:00 SWR.
	stage = 2
	clk.Advance(5 * time.Minute)
	ov := intradayOverview()
	if ov.AsOf != day+" 10:05:00" || ov.Up != 2 {
		t.Fatalf("intradayOverview must wait for fresh 10:05:00 quotes, got AsOf=%q Up=%d", ov.AsOf, ov.Up)
	}
	pool := intradayPool()
	if pool.Counts.ZT != 25 {
		t.Fatalf("intradayPool must wait for fresh 10:05:00 pools, got ZT=%d", pool.Counts.ZT)
	}
}

func shTime(t *testing.T, raw string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", raw, TradingLocation)
	if err != nil {
		t.Fatalf("测试时刻解析失败（%s）：%v", raw, err)
	}
	return at
}
func ptr(v float64) *float64 { return &v }
