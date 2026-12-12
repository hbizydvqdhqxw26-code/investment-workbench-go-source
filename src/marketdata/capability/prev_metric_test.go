package capability

// prev_metric_test.go — 阶段 1（R-WB-205/206）的离线验收：
// 前一交易日跨周末/长假、盘前/盘中/收盘时点，以及「昨日同一时刻」对比基准的反例。
// 全程用固定日程替换 market.TradingDayLookup，不发起真实请求。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// usePrevMetricCalendar 固定日程：周末休市，closedDates 里的工作日休市，其余开市。
func usePrevMetricCalendar(t *testing.T, closedDates ...string) {
	t.Helper()
	closed := make(map[string]bool, len(closedDates))
	for _, d := range closedDates {
		closed[d] = true
	}
	market.ClearCalendarFailure()
	old := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		local := at.In(market.TradingLocation)
		if wd := local.Weekday(); wd == time.Saturday || wd == time.Sunday {
			return false, "周末休市", nil
		}
		if closed[local.Format("2006-01-02")] {
			return false, "法定节假日(测试)", nil
		}
		return true, "", nil
	}
	t.Cleanup(func() {
		market.TradingDayLookup = old
		market.ClearCalendarFailure()
	})
}

func shTime(t *testing.T, raw string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", raw, market.TradingLocation)
	if err != nil {
		t.Fatalf("测试时刻解析失败（%s）：%v", raw, err)
	}
	return at
}

// 卡面验收 1：周一、节后首日、盘前 09:10、盘中 10:30、收盘 15:05。
func TestPrevTradingDayBoundaryScenarios(t *testing.T) {
	usePrevMetricCalendar(t, "2026-10-01", "2026-10-02", "2026-10-05", "2026-10-06", "2026-10-07", "2026-11-11")

	cases := []struct {
		name        string
		at          string
		wantPrev    string
		wantSession string
	}{
		{"周一盘中：前一日是上周五", "2026-11-16 10:30", "2026-11-13", "2026-11-16"},
		{"节后首日盘前：跨国庆长假", "2026-10-08 09:10", "2026-09-30", "2026-10-08"},
		{"盘前 09:10：基准日仍是当天", "2026-11-12 09:10", "2026-11-10", "2026-11-12"},
		{"盘中 10:30", "2026-11-12 10:30", "2026-11-10", "2026-11-12"},
		{"收盘 15:05", "2026-11-12 15:05", "2026-11-10", "2026-11-12"},
		{"周六：前一交易日是周五", "2026-11-14 10:00", "2026-11-13", "2026-11-13"},
		{"节假日当天：前一交易日是节前最后一天", "2026-11-11 10:00", "2026-11-10", "2026-11-10"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			at := shTime(t, c.at)
			prev, verdict, err := market.PrevTradingDay(at)
			if err != nil {
				t.Fatalf("PrevTradingDay(%s)：%v", c.at, err)
			}
			if !verdict.Known {
				t.Fatalf("PrevTradingDay(%s)：固定日程下结论应已知", c.at)
			}
			if got := prev.Format("2006-01-02"); got != c.wantPrev {
				t.Fatalf("PrevTradingDay(%s)=%s，应为 %s", c.at, got, c.wantPrev)
			}
			session, _, err := market.SessionDate(at)
			if err != nil {
				t.Fatalf("SessionDate(%s)：%v", c.at, err)
			}
			if got := session.Format("2006-01-02"); got != c.wantSession {
				t.Fatalf("SessionDate(%s)=%s，应为 %s", c.at, got, c.wantSession)
			}
		})
	}
}

// 盘前（连续竞价 09:30 前）指标带退到上一交易日：显示上一交易日收盘，而不是当天空值。
func TestPrevMetricDatesPreOpenUsesLastSession(t *testing.T) {
	usePrevMetricCalendar(t, "2026-11-11")
	cases := []struct {
		name      string
		at        string
		wantTrade string
		wantPrev  string
		wantShift bool
	}{
		{"09:10 盘前：基准日退到上一交易日", "2026-11-12 09:10", "2026-11-10", "2026-11-09", true},
		{"09:25 盘前竞价：仍显示上一交易日", "2026-11-12 09:25", "2026-11-10", "2026-11-09", true},
		{"09:31 连续竞价：恢复当日", "2026-11-12 09:31", "2026-11-12", "2026-11-10", false},
		{"周六：本来就是上一交易日", "2026-11-14 10:00", "2026-11-13", "2026-11-12", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			trade, prev, phase, shifted, reason := prevMetricDates(shTime(t, c.at))
			if reason != "" {
				t.Fatalf("prevMetricDates(%s)：%s", c.at, reason)
			}
			if got := trade.Format("2006-01-02"); got != c.wantTrade {
				t.Fatalf("基准日=%s，应为 %s", got, c.wantTrade)
			}
			if got := prev.Format("2006-01-02"); got != c.wantPrev {
				t.Fatalf("前一交易日=%s，应为 %s", got, c.wantPrev)
			}
			if shifted != c.wantShift {
				t.Fatalf("shifted=%v，应为 %v", shifted, c.wantShift)
			}
			if shifted && phase != market.PhaseClosed {
				t.Fatalf("盘前退到上一交易日后 phase 应为 closed，实际 %v", phase)
			}
		})
	}
}

func TestPrevMetricPanelPreOpenBoundaries(t *testing.T) {
	usePrevMetricCalendar(t)
	for _, at := range []string{"09:10", "09:15", "09:25", "09:29", "09:30", "09:31"} {
		t.Run(at, func(t *testing.T) {
			clock := testkit.ResolveClock(testkit.At("2026-12-02 "+at), testkit.Calendar{})
			dao := testsupport.TempDB(t)
			if err := dao.AutoMigrate(&models.IntradayMarketSample{}); err != nil {
				t.Fatal(err)
			}
			poolStore, breadthStore := resolve.NewMemStore(), resolve.NewMemStore()
			for i, day := range []string{"2026-11-30", "2026-12-01"} {
				zt := make([]market.PoolStock, i+1)
				for n := range zt {
					zt[n] = market.PoolStock{Code: fmt.Sprintf("sz00%04d", n+1), Name: "样本", Boards: intPtr(1)}
				}
				testkit.Put(t, poolStore, resolve.Key{Dataset: pools.DatasetID, Date: day}, market.PoolSnapshot{
					Date: strings.ReplaceAll(day, "-", ""), ZT: zt, ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{},
					Counts: market.PoolCounts{ZT: len(zt), MaxBoard: 1},
				}, "fixture", pools.Basis)
				testkit.Put(t, breadthStore, resolve.Key{Dataset: breadth.DatasetID, Date: day}, market.BreadthHistoryDay{
					Date: day, Up: 2000 + i*100, Down: 2500 - i*100, Flat: 500, Sample: 5000, Status: contract.StatusOK, Phase: "close",
				}, "fixture", breadth.Basis)
			}
			useWaited(t, pools.Use, resolve.New(pools.Spec(), clock, poolStore, 0))
			useWaited(t, breadth.Use, resolve.New(breadth.Spec(), clock, breadthStore, 0))
			useWaited(t, quotes.Use, resolve.New(quotes.Spec(), clock, resolve.NewMemStore(), 0))
			useWaited(t, index.Use, resolve.New(index.Spec(), clock, resolve.NewMemStore(), 0))
			down := func(context.Context, string, int) (market.MinuteSeries, error) {
				return market.MinuteSeries{}, errors.New("offline fixture has no minute rows")
			}
			t.Cleanup(minute.Use(minute.NewResolver(clock, resolve.NewMemStore(), down, down)))
			prevPoolMu.Lock()
			oldCache := prevPoolCache
			prevPoolCache.snap = nil
			prevPoolMu.Unlock()
			t.Cleanup(func() {
				prevPoolMu.Lock()
				prevPoolCache = oldCache
				prevPoolMu.Unlock()
			})
			for _, panel := range []string{"sentiment", "breadth", "markettemp"} {
				t.Run(panel, func(t *testing.T) {
					wantShift := at < "09:15" || (panel == "markettemp" && at < "09:30")
					wantTrade, wantPrev := "2026-12-02", "2026-12-01"
					wantPhase := market.PhaseContinuous
					if wantShift {
						wantTrade, wantPrev, wantPhase = "2026-12-01", "2026-11-30", market.PhaseClosed
					} else if at < "09:30" {
						wantPhase = market.TradingPhase(resolve.PhaseAuction)
					}
					trade, prev, phase, shifted, reason := prevMetricDatesForPanel(t.Context(), clock.Now(), panel)
					if reason != "" || trade.Format(time.DateOnly) != wantTrade || prev.Format(time.DateOnly) != wantPrev || phase != wantPhase || shifted != wantShift {
						t.Errorf("dates=(%s,%s,%s,%v,%q) want=(%s,%s,%s,%v)", trade.Format(time.DateOnly), prev.Format(time.DateOnly), phase, shifted, reason, wantTrade, wantPrev, wantPhase, wantShift)
					}
					packet := getPrevMetricsPacket(t.Context(), clock.Now(), panel, dao)
					if packet.TradeDate != wantTrade || packet.PrevDate != wantPrev || packet.Phase != string(wantPhase) {
						t.Errorf("packet dates=(%s,%s,%s) want=(%s,%s,%s)", packet.TradeDate, packet.PrevDate, packet.Phase, wantTrade, wantPrev, wantPhase)
					}
					if panel != "markettemp" {
						id, wantValue := "zt_count", 2.0
						if panel == "breadth" {
							id, wantValue = "up_count", 2100
						}
						if wantShift {
							wantValue = 1
							if panel == "breadth" {
								wantValue = 2000
							}
						}
						m := metricByID(t, packet, id)
						if m.PrevValue == nil || *m.PrevValue != wantValue || m.PrevStatus != PrevStatusOK || m.PrevDate != wantPrev {
							t.Errorf("%s prev=%v status=%s date=%s want=%v/ok/%s", id, m.PrevValue, m.PrevStatus, m.PrevDate, wantValue, wantPrev)
						}
					}
				})
			}
		})
	}
}

func TestPrevTradingDayCalendarUnavailable(t *testing.T) {
	market.ClearCalendarFailure()
	old := market.TradingDayLookup
	market.TradingDayLookup = func(time.Time) (bool, string, error) {
		return false, "", errors.New("calendar unavailable")
	}
	t.Cleanup(func() {
		market.TradingDayLookup = old
		market.ClearCalendarFailure()
	})

	at := shTime(t, "2026-11-12 10:30")
	if day, verdict, err := market.PrevTradingDay(at); err == nil {
		t.Fatalf("日历不可用时应返回错误，实际得到 %s", day.Format("2006-01-02"))
	} else if verdict.Known {
		t.Fatal("日历不可用时结论不应标成已知")
	}
}

func metricByID(t *testing.T, packet PrevMetricPacket, id string) PrevMetric {
	t.Helper()
	for _, m := range packet.Metrics {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("指标包里没有 %s", id)
	return PrevMetric{}
}

func approx(t *testing.T, label string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s：值为 null，期望 %v", label, want)
	}
	if diff := *got - want; diff > 1e-6 || diff < -1e-6 {
		t.Fatalf("%s：得到 %v，期望 %v", label, *got, want)
	}
}

func ptr(v float64) *float64 { return &v }

func buildFullTencentDaysJSON(days [][3]string) string {
	var blocks []string
	for _, d := range days {
		var pts []string
		for mod := 9*60 + 30; mod <= 11*60+30; mod++ {
			pts = append(pts, fmt.Sprintf(`"%02d%02d %s 1 0"`, mod/60, mod%60, d[1]))
		}
		for mod := 13*60 + 1; mod < 15*60; mod++ {
			pts = append(pts, fmt.Sprintf(`"%02d%02d %s 1 0"`, mod/60, mod%60, d[1]))
		}
		pts = append(pts, fmt.Sprintf(`"1500 %s 1 %s"`, d[1], d[2]))
		blocks = append(blocks, fmt.Sprintf(`{"date":"%s","data":[%s]}`, d[0], strings.Join(pts, ",")))
	}
	return "[" + strings.Join(blocks, ",") + "]"
}

func buildFullEastmoneyTrendsJSON(days [][3]string) []byte {
	var pts []string
	for _, d := range days {
		for mod := 9*60 + 30; mod <= 11*60+30; mod++ {
			pts = append(pts, fmt.Sprintf(`"%s %02d:%02d,%s,1,0"`, d[0], mod/60, mod%60, d[1]))
		}
		for mod := 13*60 + 1; mod < 15*60; mod++ {
			pts = append(pts, fmt.Sprintf(`"%s %02d:%02d,%s,1,0"`, d[0], mod/60, mod%60, d[1]))
		}
		pts = append(pts, fmt.Sprintf(`"%s 15:00,%s,1,%s"`, d[0], d[1], d[2]))
	}
	return []byte(`{"data":{"preClose":100,"trends":[` + strings.Join(pts, ",") + `]}}`)
}

func TestMarketTempMetricsReadOnlineWithoutOverviewOrHistory(t *testing.T) {
	usePrevMetricCalendar(t)
	clock := testkit.ResolveClock(testkit.At("2026-11-22 19:00"), testkit.Calendar{})
	t.Cleanup(index.Use(resolve.New[index.IndexDay](index.Spec(), clock, resolve.NewMemStore(), 0)))
	// 大盘温度读「当日分时」数据集：每个代码一次（腾讯在前、东财在后），两市成交额 = 上证 + 深证综指按分钟相加。
	minutes := minute.NewResolver(clock, nil, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	minutes.Breaker = resolve.NewBreaker()
	t.Cleanup(minute.Use(minutes))
	amountUnavailable := true
	tencentDays := buildFullTencentDaysJSON([][3]string{{"20261120", "102", "123"}, {"20261119", "100", "57"}, {"20261118", "97", "23"}})
	emTrends := buildFullEastmoneyTrendsJSON([][3]string{{"2026-11-18", "97", "23"}, {"2026-11-19", "100", "57"}, {"2026-11-20", "102", "123"}})
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		switch {
		case strings.Contains(endpoint, "secid=0.899050"), strings.Contains(endpoint, "bj899050"):
			return nil, errors.New("Beijing index unavailable")
		case strings.Contains(endpoint, "/appstock/app/day/query?code=sz399106"):
			return nil, io.ErrUnexpectedEOF
		case strings.Contains(endpoint, "secid=0.399106"):
			if amountUnavailable {
				return nil, io.ErrUnexpectedEOF
			}
			return emTrends, nil
		case strings.Contains(endpoint, "/appstock/app/day/query?code="):
			code := endpoint[strings.LastIndex(endpoint, "=")+1:]
			return []byte(`{"code":0,"data":{"` + code + `":{"data":` + tencentDays + `}}}`), nil
		default:
			t.Errorf("unexpected source request: %s", endpoint)
			return nil, errors.New("unrelated source request")
		}
	}))

	failed := GetMarketTempMetricsPacket(clock.Now(), nil)
	missing := metricByID(t, failed, "amount_total")
	if missing.Value != nil || failed.RetryError == "" {
		t.Fatalf("an incomplete live packet must request a retry: %+v", failed)
	}
	approx(t, "index remains available", metricByID(t, failed, "sh_index_pct").Value, 2)

	amountUnavailable = false
	packet := GetMarketTempMetricsPacket(clock.Now(), nil)
	if packet.TradeDate != "2026-11-20" || len(packet.Metrics) != 2 || packet.RetryError != "" {
		t.Fatalf("expected only two metrics for Friday, got %+v", packet)
	}
	amount := metricByID(t, packet, "amount_total")
	approx(t, "live turnover", amount.Value, 246)
	approx(t, "previous same time turnover", amount.PrevValue, 114)
	approx(t, "live index change", metricByID(t, packet, "sh_index_pct").Value, 2)
	if amount.Position == nil || amount.Position.Samples != 0 {
		t.Fatalf("empty history must not suppress the current value: %+v", amount.Position)
	}
}

// 卡面验收 2：昨日全天 10000 亿、昨日 10:30 累计 3800 亿、今日 10:30 累计 4200 亿，
// 对比基准必须是 3800 亿（+10.53%），不能是昨收 10000 亿（-58%）。
func TestBuildPrevMetricsAmountUsesPrevSameTime(t *testing.T) {
	prevPoints := []market.AmountPoint{
		{Time: "09:30", Cum: 5e10},
		{Time: "10:30", Cum: 3.8e11},
		{Time: "15:00", Cum: 1e12},
	}
	trend := &market.MarketTrend{Amount: market.AmountTrend{
		Today:      []market.AmountPoint{{Time: "10:30", Cum: 4.2e11}},
		Prev:       prevPoints,
		TodayTotal: 4.2e11,
		PrevTotal:  1e12,
		PrevAtNow:  market.PrevAmountAt(prevPoints, "10:30"),
		TodayDate:  "2026-11-11",
		PrevDate:   "2026-11-10",
		LastTime:   "10:30",
	}}
	if trend.Amount.PrevAtNow != 3.8e11 {
		t.Fatalf("夹具昨日同期累计应 3.8e11，实际 %v", trend.Amount.PrevAtNow)
	}

	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-11 10:30"),
		TradeDate: shTime(t, "2026-11-11 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseContinuous,
		Trend:     trend,
	})
	m := metricByID(t, packet, "amount_total")
	approx(t, "amount_total.value", m.Value, 4.2e11)
	approx(t, "amount_total.prev_value", m.PrevValue, 3.8e11)
	if m.PrevAt != "10:30" || m.PrevAsOf != "2026-11-10 10:30" {
		t.Fatalf("昨日同期时点应 10:30 / 2026-11-10 10:30，实际 %q / %q", m.PrevAt, m.PrevAsOf)
	}
	if m.PrevStatus != PrevStatusOK {
		t.Fatalf("昨日同期应可用，实际 %q（%s）", m.PrevStatus, m.PrevReason)
	}
	if m.PrevValue != nil && *m.PrevValue == 1e12 {
		t.Fatal("对比基准错用了昨收 10000 亿")
	}
	approx(t, "amount_total.delta_pct", m.DeltaPct, 10.526315789473685)
	if m.DeltaPct != nil && *m.DeltaPct < 0 {
		t.Fatalf("今日 4200 亿 vs 昨同期 3800 亿应为正增长，实际 %v", *m.DeltaPct)
	}
}

func TestBuildPrevMetricsAmountUnavailableWithoutPrevMinutes(t *testing.T) {
	trend := &market.MarketTrend{Amount: market.AmountTrend{
		Today:      []market.AmountPoint{{Time: "10:30", Cum: 4.2e11}},
		TodayTotal: 4.2e11,
		TodayDate:  "2026-11-11",
		PrevDate:   "2026-11-10",
		LastTime:   "10:30",
	}}
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-11 10:30"),
		TradeDate: shTime(t, "2026-11-11 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseContinuous,
		Trend:     trend,
	})
	m := metricByID(t, packet, "amount_total")
	if m.PrevStatus != PrevStatusUnavailable || m.PrevValue != nil {
		t.Fatalf("昨日分时缺失时应 unavailable 且 prev_value=null，实际 %q / %v", m.PrevStatus, m.PrevValue)
	}
	if !strings.Contains(m.PrevReason, "没有分时") {
		t.Fatalf("原因要写明昨日分时缺失，实际 %q", m.PrevReason)
	}
}

// 盘前：今日值为空，前一交易日值照常给；成交额回退为前一交易日终值并标成「昨收」（prev_at 为空）。
func TestBuildPrevMetricsPreOpenKeepsPrevClose(t *testing.T) {
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-12 09:10"),
		TradeDate: shTime(t, "2026-11-12 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseClosed,
		PrevPool: &market.PoolSnapshot{
			Date:   "20261110",
			Counts: market.PoolCounts{ZT: 32, ZB: 5, DT: 3, SealRate: 86.5, MaxBoard: 6},
		},
		Breadth: []market.BreadthHistoryDay{{Date: "2026-11-10", Up: 3000, Down: 1800, Flat: 200}},
		Trend: &market.MarketTrend{Amount: market.AmountTrend{
			Today:      []market.AmountPoint{{Time: "15:00", Cum: 1e12}},
			TodayTotal: 1e12,
			TodayDate:  "2026-11-10",
			PrevDate:   "2026-11-09",
			PrevAtNow:  9e11,
			LastTime:   "15:00",
		}},
		PrevIndex: &market.IndexTrend{Code: "sh000001", Date: "2026-11-10", ChangePct: 0.82, PrevDate: "2026-11-09"},
	})

	for _, id := range []string{"zt_count", "zb_count", "dt_count", "seal_rate", "max_board", "up_count", "flat_count", "down_count", "median_pct", "amount_total", "sh_index_pct"} {
		m := metricByID(t, packet, id)
		if m.Value != nil {
			t.Fatalf("盘前 %s 今日值应为 null，实际 %v", id, *m.Value)
		}
		if m.ValueReason == "" {
			t.Fatalf("盘前 %s 今日值为空时要写原因", id)
		}
	}

	zt := metricByID(t, packet, "zt_count")
	approx(t, "盘前 zt_count.prev_value", zt.PrevValue, 32)
	if zt.PrevAsOf != "2026-11-10" {
		t.Fatalf("prev_close 的 prev_as_of 应为前一交易日日期，实际 %q", zt.PrevAsOf)
	}

	amount := metricByID(t, packet, "amount_total")
	approx(t, "盘前 amount_total.prev_value", amount.PrevValue, 1e12)
	if amount.PrevAt != "" || amount.PrevAsOf != "2026-11-10" {
		t.Fatalf("盘前成交额应回退为昨收（prev_at 空、prev_as_of 只到日期），实际 %q / %q", amount.PrevAt, amount.PrevAsOf)
	}

	idx := metricByID(t, packet, "sh_index_pct")
	approx(t, "盘前 sh_index_pct.prev_value", idx.PrevValue, 0.82)
	if idx.PrevAt != "" {
		t.Fatalf("盘前指数涨幅应回退为昨收，prev_at 应为空，实际 %q", idx.PrevAt)
	}
}

// 收盘 15:05：昨日同期匹配到 15:00，即昨日全天值，但明确标成同期 15:00。
func TestBuildPrevMetricsAfterCloseMatchesPrevCloseMinute(t *testing.T) {
	prevPoints := []market.AmountPoint{{Time: "10:30", Cum: 3.8e11}, {Time: "15:00", Cum: 1e12}}
	trend := &market.MarketTrend{Amount: market.AmountTrend{
		Today:      []market.AmountPoint{{Time: "15:00", Cum: 1.1e12}},
		Prev:       prevPoints,
		TodayTotal: 1.1e12,
		PrevTotal:  1e12,
		PrevAtNow:  market.PrevAmountAt(prevPoints, "15:00"),
		TodayDate:  "2026-11-11",
		PrevDate:   "2026-11-10",
		LastTime:   "15:00",
	}}
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-11 15:05"),
		TradeDate: shTime(t, "2026-11-11 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseClosed,
		Trend:     trend,
	})
	m := metricByID(t, packet, "amount_total")
	approx(t, "amount_total.prev_value", m.PrevValue, 1e12)
	if m.PrevAt != "15:00" || m.PrevAsOf != "2026-11-10 15:00" {
		t.Fatalf("收盘后应匹配昨日 15:00，实际 %q / %q", m.PrevAt, m.PrevAsOf)
	}
	approx(t, "amount_total.delta_pct", m.DeltaPct, 10)
}

func TestBuildPrevMetricsSentimentAndBreadth(t *testing.T) {
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-11 14:00"),
		TradeDate: shTime(t, "2026-11-11 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseContinuous,
		TodayPool: &market.PoolSnapshot{
			Date:   "20261111",
			Counts: market.PoolCounts{ZT: 40, ZB: 6, DT: 2, SealRate: 86.96, MaxBoard: 7},
		},
		PrevPool: &market.PoolSnapshot{
			Date:   "20261110",
			Counts: market.PoolCounts{ZT: 32, ZB: 5, DT: 3, SealRate: 86.49, MaxBoard: 6},
		},
		Overview: &market.MarketOverview{Up: 3200, Down: 1600, Flat: 200, Sample: 5000, Quoted: 5000, Median: ptr(0.35), Date: "2026-11-11"},
		Breadth:  []market.BreadthHistoryDay{{Date: "2026-11-10", Up: 3000, Down: 1800, Flat: 200}},
	})
	checks := map[string]struct {
		value, prev float64
	}{
		"zt_count":   {40, 32},
		"zb_count":   {6, 5},
		"dt_count":   {2, 3},
		"seal_rate":  {86.96, 86.49},
		"max_board":  {7, 6},
		"up_count":   {3200, 3000},
		"flat_count": {200, 200},
		"down_count": {1600, 1800},
		"median_pct": {0.35, 0},
	}
	for id, want := range checks {
		m := metricByID(t, packet, id)
		approx(t, id+".value", m.Value, want.value)
		if id == "median_pct" {
			if m.PrevValue != nil || m.PrevStatus != PrevStatusUnavailable {
				t.Fatalf("涨跌中位数没有历史字段，应为 unavailable 且 null，实际 %q / %v", m.PrevStatus, m.PrevValue)
			}
			if m.PrevReason == "" {
				t.Fatal("涨跌中位数不可用时要写原因")
			}
			continue
		}
		approx(t, id+".prev_value", m.PrevValue, want.prev)
		if m.PrevStatus != PrevStatusOK {
			t.Fatalf("%s 应可用，实际 %q（%s）", id, m.PrevStatus, m.PrevReason)
		}
	}
}

func TestAmountTotalPositionUsesOnlyComparableTwoMarketHistory(t *testing.T) {
	days := make([]market.BreadthHistoryDay, 0, 10)
	for i := 1; i <= 10; i++ {
		amt := float64(1_000_000_000_000 + i*100_000_000_000)
		days = append(days, market.BreadthHistoryDay{
			Date:       "2026-10-" + string(rune('0'+i/10)) + string(rune('0'+i%10)),
			Up:         2500,
			Down:       2500,
			Flat:       100,
			Sample:     5100,
			Status:     "ok",
			AmountYuan: &amt,
		})
	}
	in := PrevMetricInputs{
		AsOf:      shTime(t, "2026-11-11 14:55"),
		TradeDate: shTime(t, "2026-11-11 00:00"),
		PrevDate:  shTime(t, "2026-11-10 00:00"),
		Phase:     market.PhaseClosed,
		Breadth:   days,
		Trend: &market.MarketTrend{
			Amount: market.AmountTrend{
				TodayDate:  "2026-11-11",
				PrevDate:   "2026-11-10",
				Today:      []market.AmountPoint{{Time: "14:55"}},
				TodayTotal: 1.75e12,
				PrevTotal:  1.60e12,
				PrevAtNow:  1.60e12,
				LastTime:   "14:55",
			},
		},
	}
	packet := BuildPrevMetrics(in)
	m := metricByID(t, packet, "amount_total")
	if m.Position == nil || m.Position.Pct != nil || m.Position.Samples != 0 {
		t.Fatalf("A 股总额含北交所，不能混入两市分位，实际 %+v", m.Position)
	}
	for _, day := range days {
		in.AmountHistory = append(in.AmountHistory, datedValue{Date: day.Date, Value: *day.AmountYuan})
	}
	m = metricByID(t, BuildPrevMetrics(in), "amount_total")
	if m.Position == nil || m.Position.Pct == nil || m.Position.Samples != 10 {
		t.Fatalf("两市成交额应使用相同口径的日线，实际 %+v", m.Position)
	}
	if *m.Position.Pct < 60 || *m.Position.Pct > 80 {
		t.Fatalf("1.75 万亿在 1.1~2.0 万亿十日样本里分位应在 60~80，实际 %.2f", *m.Position.Pct)
	}
}

// 收盘后两市成交额未到尾点或中间缺分钟：大盘温度顶部指标不得把截断额当成今值，且自身必须带 RetryError；
// 正常盘中累计、仅缺前一日、以及不相关指数出错仍保持原行为。
func TestMarketTempMetricsRejectsSettledIncompleteTurnover(t *testing.T) {
	usePrevMetricCalendar(t)
	buildDay := func(date string, price float64, skipClock string, stopMinute int) []market.MinuteRow {
		var rows []market.MinuteRow
		add := func(mod int) {
			clock := fmt.Sprintf("%02d:%02d", mod/60, mod%60)
			if clock == skipClock {
				return
			}
			v, a := 100.0, 1000.0
			rows = append(rows, market.MinuteRow{Date: date, Time: clock, Price: price, Volume: &v, Amount: &a})
		}
		for mod := 9*60 + 30; mod <= 11*60+30 && mod <= stopMinute; mod++ {
			add(mod)
		}
		for mod := 13*60 + 1; mod <= 15*60 && mod <= stopMinute; mod++ {
			add(mod)
		}
		return rows
	}

	const day = "2026-11-20"
	basePrev := func(code string) []market.MinuteRow {
		return append(buildDay("2026-11-18", 98, "", 15*60), buildDay("2026-11-19", 100, "", 15*60)...)
	}

	runCase := func(t *testing.T, now string, fetch func(context.Context, string, int) (market.MinuteSeries, error)) PrevMetricPacket {
		t.Helper()
		clock := testkit.ResolveClock(testkit.At(now), testkit.Calendar{})
		t.Cleanup(index.Use(resolve.New[index.IndexDay](index.Spec(), clock, resolve.NewMemStore(), 0)))
		down := func(context.Context, string, int) (market.MinuteSeries, error) {
			return market.MinuteSeries{}, errors.New("down")
		}
		minutes := minute.NewResolver(clock, resolve.NewMemStore(), fetch, down)
		minutes.Breaker = resolve.NewBreaker()
		t.Cleanup(minute.Use(minutes))
		return GetMarketTempMetricsPacket(clock.Now(), nil)
	}

	t.Run("settled_both_stop_at_14_55", func(t *testing.T) {
		packet := runCase(t, day+" 15:20", func(_ context.Context, code string, _ int) (market.MinuteSeries, error) {
			rows := append(basePrev(code), buildDay(day, 101, "", 14*60+55)...)
			return market.MinuteSeries{Code: code, PreClose: 100, Rows: rows}, nil
		})
		m := metricByID(t, packet, "amount_total")
		if m.Value != nil || m.ValueReason == "" || m.PrevAt != "" || packet.RetryError == "" {
			t.Fatalf("收盘仅到 14:55 时顶部成交额不得采用截断值且须触发重试：metric=%+v retry=%q", m, packet.RetryError)
		}
	})

	t.Run("settled_middle_gap_10_15", func(t *testing.T) {
		packet := runCase(t, day+" 15:20", func(_ context.Context, code string, _ int) (market.MinuteSeries, error) {
			rows := append(basePrev(code), buildDay(day, 101, "10:15", 15*60)...)
			return market.MinuteSeries{Code: code, PreClose: 100, Rows: rows}, nil
		})
		m := metricByID(t, packet, "amount_total")
		if m.Value != nil || m.ValueReason == "" || m.PrevAt != "" || packet.RetryError == "" {
			t.Fatalf("中间缺 10:15 时顶部成交额不得采用截断值且须触发重试：metric=%+v retry=%q", m, packet.RetryError)
		}
	})

	t.Run("intraday_continuous_14_55_still_valid", func(t *testing.T) {
		packet := runCase(t, day+" 14:55", func(_ context.Context, code string, _ int) (market.MinuteSeries, error) {
			rows := append(basePrev(code), buildDay(day, 101, "", 14*60+55)...)
			return market.MinuteSeries{Code: code, PreClose: 100, Rows: rows}, nil
		})
		m := metricByID(t, packet, "amount_total")
		if m.Value == nil || *m.Value != 472000 || m.PrevAt != "14:55" || packet.RetryError != "" {
			t.Fatalf("盘中 14:55 连续累计应正常展示：metric=%+v retry=%q", m, packet.RetryError)
		}
	})

	t.Run("prev_day_missing_only_keeps_today_amount", func(t *testing.T) {
		packet := runCase(t, day+" 15:20", func(_ context.Context, code string, _ int) (market.MinuteSeries, error) {
			return market.MinuteSeries{Code: code, PreClose: 100, Rows: buildDay(day, 101, "", 15*60)}, nil
		})
		m := metricByID(t, packet, "amount_total")
		if m.Value == nil || *m.Value != 482000 || packet.RetryError != "" {
			t.Fatalf("仅缺前一日时顶部成交额应保留可靠当日额且不触发重试：metric=%+v retry=%q", m, packet.RetryError)
		}
	})
}

func TestSentimentMetricsSkipQuotesAndTrend(t *testing.T) {
	usePrevMetricCalendar(t)
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})

	forbiddenQuotes := &testkit.Provider[market.MarketQuotes]{ID: "forbidden-quotes", Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
		return market.MarketQuotes{}, resolve.Meta{}, errors.New("quotes must not be called")
	}}
	useWaited(t, quotes.Use, resolve.New(quotes.Spec(), clock, resolve.NewMemStore(), 0, forbiddenQuotes))
	forbiddenBreadth := &testkit.Provider[market.BreadthHistoryDay]{ID: "forbidden-breadth", Reply: func(resolve.Request) (market.BreadthHistoryDay, resolve.Meta, error) {
		return market.BreadthHistoryDay{}, resolve.Meta{}, errors.New("breadth must not be called")
	}}
	useWaited(t, breadth.Use, resolve.New(breadth.Spec(), clock, resolve.NewMemStore(), 0, forbiddenBreadth))
	forbiddenIndex := &testkit.Provider[index.IndexDay]{ID: "forbidden-index", Reply: func(resolve.Request) (index.IndexDay, resolve.Meta, error) {
		return index.IndexDay{}, resolve.Meta{}, errors.New("index must not be called")
	}}
	useWaited(t, index.Use, resolve.New(index.Spec(), clock, resolve.NewMemStore(), 0, forbiddenIndex))
	var minuteCalls int
	minResolver := minute.NewResolver(clock, resolve.NewMemStore(),
		func(context.Context, string, int) (market.MinuteSeries, error) {
			minuteCalls++
			return market.MinuteSeries{}, errors.New("minute must not be called")
		},
		func(context.Context, string, int) (market.MinuteSeries, error) {
			minuteCalls++
			return market.MinuteSeries{}, errors.New("minute must not be called")
		})
	t.Cleanup(minute.Use(minResolver))

	poolStore := resolve.NewMemStore()
	intPtr := func(v int) *int { return &v }
	seedPool := func(day string, ztCount, zbCount, dtCount, maxBoard int) {
		snap := market.PoolSnapshot{
			Date: strings.ReplaceAll(day, "-", ""),
			ZT:   make([]market.PoolStock, ztCount),
			ZB:   make([]market.PoolStock, zbCount),
			DT:   make([]market.PoolStock, dtCount),
			YZT:  []market.PoolStock{},
			Counts: market.PoolCounts{
				ZT: ztCount, ZB: zbCount, DT: dtCount, MaxBoard: maxBoard,
			},
		}
		for i := range snap.ZT {
			snap.ZT[i] = market.PoolStock{Code: fmt.Sprintf("sz00%04d", i+1), Name: "示例", Boards: intPtr(1)}
		}
		if len(snap.ZT) > 0 {
			snap.ZT[0].Boards = intPtr(maxBoard)
		}
		testkit.Put(t, poolStore, resolve.Key{Dataset: pools.DatasetID, Date: day}, snap, "test-pools", pools.Basis)
	}
	seedPool("2026-11-20", 64, 36, 10, 5)
	seedPool("2026-11-19", 50, 20, 8, 4)
	useWaited(t, pools.Use, resolve.New(pools.Spec(), clock, poolStore, 0))

	prevPoolMu.Lock()
	prevPoolCache = struct {
		date string
		at   time.Time
		snap *market.PoolSnapshot
	}{}
	prevPoolMu.Unlock()

	packet := GetSentimentMetricsPacket(clock.Now(), nil)
	if forbiddenQuotes.Calls() != 0 || forbiddenBreadth.Calls() != 0 || forbiddenIndex.Calls() != 0 || minuteCalls != 0 {
		t.Fatalf("sentiment metrics touched unrelated sources: quotes=%d breadth=%d index=%d minute=%d",
			forbiddenQuotes.Calls(), forbiddenBreadth.Calls(), forbiddenIndex.Calls(), minuteCalls)
	}
	if len(packet.Metrics) != 5 {
		t.Fatalf("expected 5 sentiment metrics, got %d: %+v", len(packet.Metrics), packet.Metrics)
	}
	zt := metricByID(t, packet, "zt_count")
	approx(t, "today zt_count", zt.Value, 64)
	approx(t, "prev zt_count", zt.PrevValue, 50)
	approx(t, "zt delta", zt.Delta, 14)
}

func TestBreadthMetricsSkipPoolsAndTrend(t *testing.T) {
	usePrevMetricCalendar(t)
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})

	forbiddenPools := &testkit.Provider[market.PoolSnapshot]{ID: "forbidden-pools", Reply: func(resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
		return market.PoolSnapshot{}, resolve.Meta{}, errors.New("pools must not be called")
	}}
	useWaited(t, pools.Use, resolve.New(pools.Spec(), clock, resolve.NewMemStore(), 0, forbiddenPools))
	forbiddenIndex := &testkit.Provider[index.IndexDay]{ID: "forbidden-index", Reply: func(resolve.Request) (index.IndexDay, resolve.Meta, error) {
		return index.IndexDay{}, resolve.Meta{}, errors.New("index must not be called")
	}}
	useWaited(t, index.Use, resolve.New(index.Spec(), clock, resolve.NewMemStore(), 0, forbiddenIndex))
	var minuteCalls int
	minResolver := minute.NewResolver(clock, resolve.NewMemStore(),
		func(context.Context, string, int) (market.MinuteSeries, error) {
			minuteCalls++
			return market.MinuteSeries{}, errors.New("minute must not be called")
		},
		func(context.Context, string, int) (market.MinuteSeries, error) {
			minuteCalls++
			return market.MinuteSeries{}, errors.New("minute must not be called")
		})
	t.Cleanup(minute.Use(minResolver))

	useWaited(t, quotes.Use, resolve.New(quotes.Spec(), clock, resolve.NewMemStore(), 0))
	useWaited(t, breadth.Use, resolve.New(breadth.Spec(), clock, resolve.NewMemStore(), 0))

	packet := GetBreadthMetricsPacket(clock.Now(), nil)
	if forbiddenPools.Calls() != 0 || forbiddenIndex.Calls() != 0 || minuteCalls != 0 {
		t.Fatalf("breadth metrics touched unrelated sources: pools=%d index=%d minute=%d",
			forbiddenPools.Calls(), forbiddenIndex.Calls(), minuteCalls)
	}
	if len(packet.Metrics) != 4 {
		t.Fatalf("expected 4 breadth metrics, got %d: %+v", len(packet.Metrics), packet.Metrics)
	}
}

func TestSameTimeSampleAlignment(t *testing.T) {
	conn := testsupport.TempDB(t)
	if err := conn.AutoMigrate(&models.IntradayMarketSample{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	at := func(clock string) int {
		v := shTime(t, "2026-11-12 "+clock)
		return v.Hour()*60 + v.Minute()
	}
	for _, clock := range []string{"10:00", "10:05", "10:10", "11:25", "11:30", "13:00", "13:05"} {
		if err := conn.Create(&models.IntradayMarketSample{TradeDate: "2026-11-12", Minute: at(clock), Up: intPtr(3000), ZT: intPtr(30)}).Error; err != nil {
			t.Fatal(err)
		}
	}

	got, reason := SameTimeSample(conn, "2026-11-12", shTime(t, "2026-11-13 10:12"))
	if got == nil || got.Minute != at("10:10") {
		t.Fatalf("10:12 应对齐到昨日 10:10，实际 %+v（%s）", got, reason)
	}
	got, _ = SameTimeSample(conn, "2026-11-12", shTime(t, "2026-11-13 12:15"))
	if got == nil || got.Minute != at("11:30") {
		t.Fatalf("午休应对齐到上午收盘那一格，实际 %+v", got)
	}
	got, _ = SameTimeSample(conn, "2026-11-12", shTime(t, "2026-11-13 13:03"))
	if got == nil || got.Minute != at("13:00") {
		t.Fatalf("13:03 应对齐到 13:00，实际 %+v", got)
	}
	// 昨日下午只留到 13:05：14:00 拿它比就不是同期了。
	if got, reason := SameTimeSample(conn, "2026-11-12", shTime(t, "2026-11-13 14:00")); got != nil || !strings.Contains(reason, "13:05") {
		t.Fatalf("留存断档时不应冒充同期：%+v（%s）", got, reason)
	}
	if got, reason := SameTimeSample(conn, "2026-11-12", shTime(t, "2026-11-13 15:20")); got != nil || reason == "" {
		t.Fatalf("收盘后不做同刻对比：%+v（%s）", got, reason)
	}
	if got, reason := SameTimeSample(conn, "2026-11-11", shTime(t, "2026-11-13 10:12")); got != nil || !strings.Contains(reason, "2026-11-11") {
		t.Fatalf("没有那天的留存应写明：%+v（%s）", got, reason)
	}
}

func TestBuildPrevMetricsUsesSameTimeSample(t *testing.T) {
	sample := &models.IntradayMarketSample{
		TradeDate: "2026-11-10", Minute: 14 * 60,
		Up: intPtr(2500), Down: intPtr(2300), Flat: intPtr(200), Median: ptr(0.05),
		ZT: intPtr(25), DT: intPtr(4), MaxBoard: intPtr(6),
		// 炸板与封板率没留存：这两项照旧比昨收
	}
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:       shTime(t, "2026-11-11 14:02"),
		TradeDate:  shTime(t, "2026-11-11 00:00"),
		PrevDate:   shTime(t, "2026-11-10 00:00"),
		Phase:      market.PhaseContinuous,
		TodayPool:  &market.PoolSnapshot{Date: "20261111", Counts: market.PoolCounts{ZT: 40, ZB: 6, DT: 2, SealRate: 86.96, MaxBoard: 7}},
		PrevPool:   &market.PoolSnapshot{Date: "20261110", Counts: market.PoolCounts{ZT: 32, ZB: 5, DT: 3, SealRate: 86.49, MaxBoard: 6}},
		Overview:   &market.MarketOverview{Up: 3200, Down: 1600, Flat: 200, Sample: 5000, Quoted: 5000, Median: ptr(0.35), Date: "2026-11-11"},
		Breadth:    []market.BreadthHistoryDay{{Date: "2026-11-10", Up: 3000, Down: 1800, Flat: 200}},
		PrevSample: sample,
	})
	sameTime := map[string]float64{"zt_count": 25, "dt_count": 4, "max_board": 6, "up_count": 2500, "down_count": 2300, "flat_count": 200, "median_pct": 0.05}
	for id, want := range sameTime {
		m := metricByID(t, packet, id)
		approx(t, id+".prev_value", m.PrevValue, want)
		if m.CompareMode != contract.ComparePrevSameTime || m.PrevAt != "14:00" || m.PrevAsOf != "2026-11-10 14:00" || m.PrevStatus != PrevStatusOK {
			t.Fatalf("%s 应改成昨同期 14:00：%+v", id, m)
		}
	}
	up := metricByID(t, packet, "up_count")
	approx(t, "up_count.delta", up.Delta, 700)
	for id, want := range map[string]float64{"zb_count": 5, "seal_rate": 86.49} {
		m := metricByID(t, packet, id)
		approx(t, id+".prev_value", m.PrevValue, want)
		if m.CompareMode != contract.ComparePrevClose || m.PrevAt != "" {
			t.Fatalf("%s 没有留存，应保持昨收：%+v", id, m)
		}
	}
}

func TestBuildPrevMetricsMedianFromCloseSample(t *testing.T) {
	packet := BuildPrevMetrics(PrevMetricInputs{
		AsOf:            shTime(t, "2026-11-11 15:30"),
		TradeDate:       shTime(t, "2026-11-11 00:00"),
		PrevDate:        shTime(t, "2026-11-10 00:00"),
		Phase:           market.PhaseClosed,
		Overview:        &market.MarketOverview{Up: 3200, Down: 1600, Flat: 200, Sample: 5000, Quoted: 5000, Median: ptr(0.35), Date: "2026-11-11"},
		PrevCloseSample: &models.IntradayMarketSample{TradeDate: "2026-11-10", Minute: market.MinuteAfternoonClose, Median: ptr(-0.4)},
	})
	m := metricByID(t, packet, "median_pct")
	approx(t, "median_pct.prev_value", m.PrevValue, -0.4)
	if m.CompareMode != contract.ComparePrevClose || m.PrevStatus != PrevStatusOK {
		t.Fatalf("收盘后中位数应比昨日收盘那一格：%+v", m)
	}
}

func TestIndexTwoMarketAmountAndMedianPosition(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-17 16:00"), testkit.Calendar{})
	r := resolve.New(index.Spec(), clock, resolve.NewMemStore(), 0)
	t.Cleanup(index.Use(r))
	dates := []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13", "2026-11-16", "2026-11-17"}
	for i, d := range dates {
		for _, symbol := range []string{index.ShanghaiSymbol, index.ShenzhenSymbol} {
			close := 3400 + float64(i)*10
			row := index.IndexDay{Date: d, Symbol: symbol, Close: close, PrevClose: close - 10,
				AmountYuan: 5e11 + float64(i)*1e11}
			testkit.Put(t, r.Store, resolve.Key{Dataset: index.DatasetID, Subject: symbol, Date: d}, row, "fixture", index.Basis)
		}
	}

	amts, errMsg := index.TwoMarketAmount(t.Context(), dates[len(dates)-1], len(dates))
	if errMsg != "" || len(amts) != len(dates) {
		t.Fatalf("expected %d two-market amounts, got %d (err=%q)", len(dates), len(amts), errMsg)
	}
	if amts[0].Value != 1e12 || amts[5].Value != 2e12 {
		t.Fatalf("unexpected sh+sz amounts: first=%v last=%v", amts[0].Value, amts[5].Value)
	}

	medDays := make([]market.BreadthHistoryDay, 0, len(dates))
	for i, d := range dates {
		v := float64(-2 + i)
		medDays = append(medDays, market.BreadthHistoryDay{Date: d, Status: "ok", Phase: "close", MedianPct: &v})
	}
	medVals := breadthMedianHistoryValues(medDays)
	if len(medVals) != len(dates) {
		t.Fatalf("expected %d median history values, got %d", len(dates), len(medVals))
	}
}
