package capability

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestPositionsHave250SamplesWithoutEnv(t *testing.T) {
	for _, setting := range os.Environ() {
		name, _, _ := strings.Cut(setting, "=")
		if strings.HasPrefix(strings.ToUpper(name), "WB_") {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})
	in := PrevMetricInputs{
		AsOf: clock.Now(), TradeDate: clock.Now(), PrevDate: clock.Now().AddDate(0, 0, -1), Phase: market.PhaseClosed,
		Overview:  &market.MarketOverview{Date: "2026-11-20", Up: 2100, Down: 2800, Flat: 100, Sample: 5000, Median: ptr(0.4)},
		Trend:     &market.MarketTrend{Amount: market.AmountTrend{TodayDate: "2026-11-20", Today: []market.AmountPoint{{Time: "15:00"}}, TodayTotal: 1.3e12}},
		PrevIndex: &market.IndexTrend{Code: index.ShanghaiSymbol, Date: "2026-11-20", ChangePct: 0.4},
	}
	packet := buildWithStoredPositions(t, clock, in)
	for _, id := range []string{"up_count", "down_count", "flat_count", "median_pct", "amount_total", "sh_index_pct"} {
		position := metricByID(t, packet, id).Position
		if position == nil || position.Pct == nil || position.Samples != market.PositionWindow || position.To != "2026-11-19" {
			t.Fatalf("%s should use 250 preceding settled sessions, got %+v", id, position)
		}
		from, err := clock.ParseDay(position.From)
		if err != nil || !from.Before(clock.Now().AddDate(0, -10, 0)) {
			t.Fatalf("%s has an invalid history start %q (%v)", id, position.From, err)
		}
	}
	if got := packet.TradeDate; got != clock.Now().Format(time.DateOnly) {
		t.Fatalf("packet date = %s", got)
	}
}

// 离线重启：实时快照 / 分时都取不到，但基准日已收盘、本地已存当天结果，
// 六项指标的今日值、昨值与分位都应来自本地，而不是空着。
func TestSettledDayUsesStoredValuesWhenLiveIsUnavailable(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	in := PrevMetricInputs{
		AsOf: clock.Now(), TradeDate: clock.Now(), PrevDate: clock.Now().AddDate(0, 0, -1), Phase: market.PhaseClosed,
		OverviewReason: "offline", TrendReason: "offline", PrevIndexReason: "offline",
	}
	packet := buildWithStoredPositions(t, clock, in)
	for _, id := range []string{"up_count", "down_count", "flat_count", "median_pct", "amount_total", "sh_index_pct"} {
		m := metricByID(t, packet, id)
		if m.Value == nil {
			t.Fatalf("%s today value should come from the stored settled day, reason %q", id, m.ValueReason)
		}
		if m.PrevValue == nil {
			t.Fatalf("%s prev value should come from the stored previous day, reason %q", id, m.PrevReason)
		}
		if m.Position == nil || m.Position.Pct == nil || m.Position.Samples != market.PositionWindow {
			t.Fatalf("%s position should be available offline, got %+v", id, m.Position)
		}
	}
	if v := *metricByID(t, packet, "up_count").Value; v != 2000 {
		t.Fatalf("up_count = %v, want stored 2000", v)
	}
	if v := *metricByID(t, packet, "amount_total").Value; v != 1.4e12 {
		t.Fatalf("amount_total = %v, want stored two-market 1.4e12", v)
	}
}

func buildWithStoredPositions(t *testing.T, clock resolve.Clock, in PrevMetricInputs) PrevMetricPacket {
	t.Helper()
	ctx := t.Context()
	tradingDays, err := clock.TradingDaysBack("2026-11-20", index.DefaultHistoryDepth+1)
	if err != nil {
		t.Fatal(err)
	}
	store := resolve.NewMemStore()
	rows := map[string]market.BreadthHistoryDay{}
	for _, day := range tradingDays {
		rows["|"+day] = market.BreadthHistoryDay{
			Date: day, Up: 2000, Down: 2890, Flat: 110, Sample: 5000,
			Source: "tdx-daily-package", Status: "ok", Phase: "close", MedianPct: ptr(-0.4), AmountYuan: ptr(1.5e12),
		}
	}
	breadthResolver := resolve.New(breadth.Spec(), clock, nil, 0, testkit.Fixed("tdx-daily-package", rows))
	indexResolver := resolve.New(index.Spec(), clock, store, 0)
	t.Cleanup(breadth.Use(breadthResolver))
	t.Cleanup(index.Use(indexResolver))
	t.Cleanup(sources.Use(store))
	for i, day := range tradingDays {
		for _, symbol := range []string{index.ShanghaiSymbol, index.ShenzhenSymbol} {
			close := 3000 - float64(i)
			testkit.Put(t, store, resolve.Key{Dataset: index.DatasetID, Subject: symbol, Date: day}, index.IndexDay{
				Date: day, Symbol: symbol, Close: close, PrevClose: close - 1, AmountYuan: 7e11,
			}, "tdx-daily-package", index.Basis)
		}
	}
	loadMarketPositionHistory(ctx, &in)
	return BuildPrevMetrics(in)
}

// 在线为准：联网时今值 / 昨值用实时（分时累计到元），不被本地日线（万元精度）覆盖；
// 断网时才用本地。分位两种情况都有。
func TestLiveValuesWinAndStoredOnlyFillsOffline(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	base := PrevMetricInputs{AsOf: clock.Now(), TradeDate: clock.Now(), PrevDate: clock.Now().AddDate(0, 0, -1), Phase: market.PhaseClosed}
	online := base
	online.Overview = &market.MarketOverview{Date: "2026-11-20", Up: 2001, Down: 2889, Flat: 110, Sample: 5000, Median: ptr(-0.41)}
	online.Trend = &market.MarketTrend{Amount: market.AmountTrend{
		TodayDate: "2026-11-20", PrevDate: "2026-11-19", Today: []market.AmountPoint{{Time: "15:00"}}, LastTime: "15:00",
		TodayTotal: 1.4e12 + 2534.67, PrevAtNow: 1.4e12 - 2577.49,
	}}
	online.PrevIndex = &market.IndexTrend{Code: index.ShanghaiSymbol, Date: "2026-11-20", PrevDate: "2026-11-19", ChangePct: 0.0334, PrevAtNowTime: "15:00", PrevChangePctAtNow: ptr(0.0331)}
	offline := base
	a, b := buildWithStoredPositions(t, clock, online), buildWithStoredPositions(t, clock, offline)
	for _, id := range []string{"up_count", "down_count", "flat_count", "median_pct", "amount_total", "sh_index_pct"} {
		on, off := metricByID(t, a, id), metricByID(t, b, id)
		if on.Value == nil || off.Value == nil || on.PrevValue == nil || off.PrevValue == nil {
			t.Fatalf("%s should have values online and offline: online %+v offline %+v", id, on, off)
		}
		if on.Position == nil || on.Position.Pct == nil || off.Position == nil || off.Position.Pct == nil {
			t.Fatalf("%s should have positions online and offline", id)
		}
	}
	if v := *metricByID(t, a, "amount_total").Value; v != 1.4e12+2534.67 {
		t.Fatalf("online amount = %v, want the live intraday total", v)
	}
	if v := *metricByID(t, a, "amount_total").PrevValue; v != 1.4e12-2577.49 {
		t.Fatalf("online prev amount = %v, want the live intraday total", v)
	}
	if v := *metricByID(t, b, "amount_total").Value; v != 1.4e12 {
		t.Fatalf("offline amount = %v, want the stored daily value", v)
	}
	if v := *metricByID(t, a, "up_count").Value; v != 2001 {
		t.Fatalf("online up_count = %v, want live snapshot 2001", v)
	}
}
