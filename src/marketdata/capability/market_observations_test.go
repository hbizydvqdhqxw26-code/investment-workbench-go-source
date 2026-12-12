package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"math"
	"testing"
	"time"
)

func TestMarketHistoryRetainsIndependentPriceAndAmountFacts(t *testing.T) {
	days := make([]screener.DaySlice, 21)
	for i := range days {
		days[i].Date = fmt.Sprintf("2026-11-%02d", i+1)
		for j := 0; j < 52; j++ {
			close, prev := 10.0, 10.0
			if i == 19 && j == 0 {
				close = 9.2
			}
			if i == 20 && j == 0 {
				close = 10.12
				prev = 9.2
			}
			days[i].Rows = append(days[i].Rows, market.TDXDailyRow{Market: "sh", Code: fmt.Sprintf("600%03d", j), Name: "样本", Close: close, PrevClose: prev, High: close + 0.1, Low: close - 0.1, AmountYuan: 100, Volume: 1000})
		}
	}
	got := marketObservations(days)["2026-11-21"]
	check := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Fatalf("%s = %v, want %g", name, got, want)
		}
	}
	check("above MA20", got.AboveMA20Share, 1.0/52)
	check("top50", got.Top50Share, 50.0/52)
	check("prior decline feedback percent", got.DipFeedbackPct, 10)
	check("amount ratio20 excludes today", got.AmountRatio20, 1)
	if got.DipSamples != 1 || got.MA20Samples != 52 || got.ValidSamples != 52 {
		t.Fatalf("coverage: %+v", got)
	}
	raw, err := json.Marshal(marketHistoryRow{Date: "2026-11-21", TDX: got})
	if err != nil || len(raw) == 0 {
		t.Fatal(err)
	}
	days = append(days, screener.DaySlice{Date: "2026-11-22", Rows: []market.TDXDailyRow{{Market: "sh", Code: "600000", Close: 100, PrevClose: 10.12}}})
	again, _ := json.Marshal(marketObservations(days)["2026-11-21"])
	first, _ := json.Marshal(got)
	if string(again) != string(first) {
		t.Fatal("future observations changed a past day")
	}
}

func TestMarketObservationMissingDayAndAmountStayUnknown(t *testing.T) {
	days := []screener.DaySlice{
		{Date: "2026-11-23", Rows: []market.TDXDailyRow{{Market: "sh", Code: "600000", Close: 9, PrevClose: 10, High: 9, Low: 9, AmountYuan: 10}}},
		{Date: "2026-11-24"},
		{Date: "2026-11-25", Rows: []market.TDXDailyRow{{Market: "sh", Code: "600000", Close: 9.9, PrevClose: 9, AmountMissing: true}}},
	}
	got := marketObservations(days)["2026-11-25"]
	if got.DipFeedbackPct != nil || got.AboveMA20Share != nil || got.Top50Share != nil || got.AmountRatio20 != nil {
		t.Fatalf("missing inputs became values: %+v", got)
	}
	if got.AmountSamples != 0 || got.ValidSamples != 1 {
		t.Fatalf("coverage: %+v", got)
	}
}

func TestMarketHistoryReadsArchivedObservationsWithoutFetching(t *testing.T) {
	_, dates := seedCapabilityTDXStore(t)
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(day time.Time) (bool, string, error) {
		return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, "", nil
	}
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		t.Fatal("history observations fetched outside the existing archive")
		return nil, nil
	}
	day := dates[len(dates)-1]
	rows := map[string]*marketHistoryRow{day: {Date: day}}
	gaps := addMarketHistoryObservations(t.Context(), rows, []string{day})
	got := rows[day].TDX
	if len(gaps) != 0 || got == nil || got.AboveMA20Share == nil || *got.AboveMA20Share != 1 || got.MA20Samples != 1 || got.Top50Share == nil || *got.Top50Share != 1 {
		t.Fatalf("archive integration: %+v gaps=%v", got, gaps)
	}
}

func TestMarketHistoryAmountWarmupUsesAvailableArchive(t *testing.T) {
	oldCalendar := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(d time.Time) (bool, string, error) {
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday, "", nil
	}
	for _, tc := range []struct {
		name  string
		days  int
		gap   bool
		known bool
	}{
		{"59 prior days", 60, false, false},
		{"60 prior days", 61, false, true},
		{"250 prior days", 251, false, true},
		{"internal missing day", 61, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(sources.Use(resolve.NewMemStore()))
			oldFetch := sources.TDXFetch
			t.Cleanup(func() { sources.TDXFetch = oldFetch })
			sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
				return []market.TDXDailyRow{{Date: day, Market: "sh", Code: "600000", Close: 10, PrevClose: 10, High: 10, Low: 10, AmountYuan: 100, Volume: 100}}, nil
			}
			const end = "2026-11-27"
			dates, err := resolve.SystemClock().TradingDaysBack(end, tc.days)
			if err != nil {
				t.Fatal(err)
			}
			for i, day := range dates {
				if tc.gap && i == len(dates)/2 {
					continue
				}
				if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
					t.Fatal(err)
				}
			}
			sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
				t.Fatal("archive observation attempted network fetch")
				return nil, nil
			}
			rows := map[string]*marketHistoryRow{end: {Date: end}}
			addMarketHistoryObservations(t.Context(), rows, []string{end})
			got := rows[end].TDX
			if got == nil || (got.AmountRatio250 != nil) != tc.known {
				t.Fatalf("known=%v, observations=%+v", tc.known, got)
			}
			if tc.known && math.Abs(*got.AmountRatio250-1) > 1e-9 {
				t.Fatalf("ratio = %g, want 1", *got.AmountRatio250)
			}
		})
	}
}

func TestMarketObservationInvalidPriceBreaksStockReturnWindow(t *testing.T) {
	days := make([]screener.DaySlice, 7)
	for i := range days {
		r := market.TDXDailyRow{Market: "sh", Code: "600000", Close: 10, PrevClose: 10, High: 10, Low: 10, AmountYuan: 100}
		if i == 5 {
			r.Close, r.PrevClose = 20, 0
		}
		if i == 6 {
			r.Close, r.PrevClose = 20, 20
		}
		days[i] = screener.DaySlice{Date: fmt.Sprintf("2026-11-%02d", i+1), Rows: []market.TDXDailyRow{r}}
		if i == 5 {
			days[i].Rows = append(days[i].Rows, market.TDXDailyRow{Market: "sh", Code: "600001", Close: 10, PrevClose: 10, AmountYuan: 100})
		}
	}
	got := marketObservations(days)["2026-11-07"]
	if got.Median5dPct != nil {
		t.Fatalf("return crosses an unknown price adjustment: got %g, want null", *got.Median5dPct)
	}
	if got.MedianPct == nil || *got.MedianPct != 0 {
		t.Fatal("valid current-day return should remain 0")
	}
}

func TestMarketObservationsVWAPAndLargeAmountFacts(t *testing.T) {
	rows := func() []market.TDXDailyRow {
		return []market.TDXDailyRow{
			{Market: "sh", Code: "600001", Close: 11, PrevClose: 10.5, Low: 8, High: 12, AmountYuan: 1e9, Volume: 1e8},
			{Market: "sh", Code: "600002", Close: 9, PrevClose: 8, Low: 8, High: 12, AmountYuan: 2e9, Volume: 2e8},
			{Market: "sh", Code: "600003", Close: 10, PrevClose: 10, Low: 8, High: 12, AmountYuan: 5e8, Volume: 5e7},
		}
	}
	days := []screener.DaySlice{{Date: "2026-11-26", Rows: rows()}, {Date: "2026-11-27", Rows: rows()}}
	wire := func(o *marketDailyObservations) map[string]any {
		t.Helper()
		raw, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first := marketObservations(days)
	got := wire(first["2026-11-27"])
	for key, want := range map[string]float64{
		"close_above_vwap_share": 1.0 / 3, "up_but_below_vwap_count": 1,
		"close_above_prev_vwap_share": 1.0 / 3, "amt10yi_count": 2,
		"amt10yi_above_vwap_share": 0.5, "prev_amt10yi_count": 2,
		"prev_amt10yi_above_prev_vwap_share": 0.5, "top20_amount_yi": 35,
	} {
		value, ok := got[key].(float64)
		if !ok || math.Abs(value-want) > 1e-9 {
			t.Errorf("%s=%v, want %g", key, got[key], want)
		}
	}
	// No prior observed day, a missing market day, or a missing stock row must
	// never be bridged by an older per-stock VWAP.
	for _, key := range []string{"close_above_prev_vwap_share", "prev_amt10yi_count", "prev_amt10yi_above_prev_vwap_share"} {
		if wire(first["2026-11-26"])[key] != nil {
			t.Errorf("first-day %s should be null", key)
		}
	}
	days = append(days, screener.DaySlice{Date: "2026-11-30"}, screener.DaySlice{Date: "2026-12-01", Rows: rows()})
	again := marketObservations(days)
	before, _ := json.Marshal(first["2026-11-27"])
	after, _ := json.Marshal(again["2026-11-27"])
	if string(before) != string(after) {
		t.Fatal("future rows changed past observations")
	}
	for _, key := range []string{"close_above_prev_vwap_share", "prev_amt10yi_count", "prev_amt10yi_above_prev_vwap_share"} {
		if wire(again["2026-12-01"])[key] != nil {
			t.Errorf("%s crossed a market gap", key)
		}
	}
	days[0].Rows = days[0].Rows[:1]
	days[1].Rows = days[1].Rows[1:]
	for _, key := range []string{"close_above_prev_vwap_share", "prev_amt10yi_count"} {
		if wire(marketObservations(days)["2026-11-27"])[key] != nil {
			t.Errorf("%s crossed a stock gap", key)
		}
	}
	invalid := rows()
	invalid[0].Volume, invalid[1].AmountMissing, invalid[2].AmountYuan = 0, true, 1e12
	got = wire(marketObservations([]screener.DaySlice{{Date: "2026-11-27", Rows: invalid}})["2026-11-27"])
	for _, key := range []string{"close_above_vwap_share", "up_but_below_vwap_count", "amt10yi_count", "amt10yi_above_vwap_share"} {
		if v, ok := got[key]; !ok || v != nil {
			t.Errorf("invalid/no VWAP sample %s=%v, want explicit null", key, v)
		}
	}
}

func TestMarketObservationsTop20IsAnAmountSum(t *testing.T) {
	var rows []market.TDXDailyRow
	for i := 1; i <= 21; i++ {
		rows = append(rows, market.TDXDailyRow{Market: "sh", Code: fmt.Sprintf("600%03d", i), Close: 10, PrevClose: 10, AmountYuan: float64(i) * 1e8})
	}
	raw, _ := json.Marshal(marketObservations([]screener.DaySlice{{Date: "2026-11-27", Rows: rows}})["2026-11-27"])
	var got map[string]any
	json.Unmarshal(raw, &got)
	if got["top20_amount_yi"] != float64(230) {
		t.Fatalf("top20 sum = %s", raw)
	}
}

func TestMarketHistoryEndDateKeepsVWAPFactsBeforeFutureArchive(t *testing.T) {
	_, dates := seedCapabilityTDXStore(t)
	oldCalendar := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	market.TradingDayLookup = func(d time.Time) (bool, string, error) {
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday, "", nil
	}
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		t.Error("historical facts attempted online TDX fetch")
		return nil, fmt.Errorf("unexpected fetch")
	}
	cutoff := dates[len(dates)-2]
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return nil, fmt.Errorf("unrelated market source unavailable in fixture")
	}))
	p, err := MarketState(t.Context(), MarketInput{View: "history", EndDate: cutoff, Days: 2})
	if err != nil || p.Data == nil {
		t.Fatalf("history = %+v, %v", p, err)
	}
	series := p.Data.CurrentState.(map[string]any)["series"].([]marketHistoryRow)
	if len(series) == 0 {
		t.Fatal("historical facts not returned")
	}
	for _, row := range series {
		if row.Date > cutoff {
			t.Fatalf("future row leaked: %+v", row)
		}
	}
	last := series[len(series)-1]
	if last.Date != cutoff || last.TDX == nil || last.TDX.CloseAboveVWAPShare == nil || last.TDX.Top20AmountYi == nil {
		t.Fatalf("cutoff VWAP facts absent: %+v", last)
	}
	rows := map[string]*marketHistoryRow{cutoff: {Date: cutoff}}
	addMarketHistoryObservations(t.Context(), rows, []string{cutoff})
	a, _ := json.Marshal(last.TDX)
	b, _ := json.Marshal(rows[cutoff].TDX)
	if string(a) != string(b) {
		t.Fatalf("history included future archive data: %s vs %s", a, b)
	}
}
