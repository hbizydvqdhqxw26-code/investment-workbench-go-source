package kline

import (
	"context"
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/exrights"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func sampleDailyBar(day, price string) Bar {
	return Bar{Day: day, Open: price, High: price, Low: price, Close: price, Volume: "10", VolumeUnit: "hands", Amount: "10000"}
}

func dailyTestReaders() dailyReaders {
	return dailyReaders{
		history: func(_ context.Context, request raw.HistoryRequest) (resolve.Envelope[Series], bool) {
			bars := []Bar{sampleDailyBar("2026-11-30", "20"), sampleDailyBar("2026-12-01", "10")}
			return resolve.Envelope[Series]{Status: contract.StatusOK, Provider: SourceTickFlow, Value: Series{Bars: bars}}, true
		},
		events: func(_ context.Context, _, _ string) resolve.Envelope[exrights.Events] {
			value := exrights.Events{Events: []exrights.Event{{ExDate: "2026-12-01", BonusPerShare: 1}}}
			return resolve.Envelope[exrights.Events]{Status: contract.StatusOK, Provider: exrights.SourceGBBQ, Value: value}
		},
		shares: func(_ context.Context, _, _ string) (sources.ShareHistory, error) {
			return sources.ShareHistory{Through: "2026-12-01", Events: []sources.ShareEvent{{Day: "2026-12-01", Float: 20000}}}, nil
		},
	}
}

func TestDailyEntryAdjustments(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	for _, tc := range []struct{ adjust, first, last string }{
		{"none", "20", "10"}, {"qfq", "10", "10"}, {"hfq", "20", "20"},
	} {
		out := daily(context.Background(), DailyRequest{Code: "sh600519", Count: 2, Through: "2026-12-01", Adjust: tc.adjust}, clock, dailyTestReaders())
		bars := out.Value.Bars
		if len(bars) != 2 || out.Value.Adjustment != tc.adjust || bars[0].Close != tc.first || bars[1].Close != tc.last ||
			bars[0].RawClose != "20" || bars[1].RawClose != "10" || bars[0].Source != SourceTickFlow {
			t.Fatalf("%s: %+v", tc.adjust, out)
		}
	}
	page := daily(context.Background(), DailyRequest{Code: "sh600519", Count: 1, Through: "2026-11-30",
		Adjust: "qfq", AdjustmentThrough: "2026-12-01", OnlySource: SourceTickFlow}, clock, dailyTestReaders())
	if len(page.Value.Bars) != 1 || page.Value.Bars[0].Close != "10" || page.Value.Bars[0].RawClose != "20" {
		t.Fatalf("pagination retains the visible chart's QFQ anchor: %+v", page)
	}
}

func TestDailyProvisionalBar(t *testing.T) {
	for _, tc := range []struct {
		at, through string
		want        bool
	}{
		{"2026-12-04 10:15", "", true},
		{"2026-12-04 12:15", "", false},
		{"2026-12-04 15:30", "", false},
		{"2026-12-05 10:15", "", false},
		{"2026-12-04 10:15", "2026-12-01", false},
	} {
		clock := testkit.ResolveClock(testkit.At(tc.at), testkit.Calendar{})
		readers := dailyTestReaders()
		called := false
		var closedThrough string
		history := readers.history
		readers.history = func(ctx context.Context, req raw.HistoryRequest) (resolve.Envelope[Series], bool) {
			closedThrough = req.Through
			return history(ctx, req)
		}
		readers.quote = func(_ context.Context, _, day string) (Bar, bool) {
			called = true
			bar := sampleDailyBar(day, "11")
			bar.Provisional, bar.Source = true, SourceTencent
			return bar, true
		}
		out := daily(context.Background(), DailyRequest{Code: "sh600519", Count: 3, Through: tc.through, IncludeProvisional: true}, clock, readers)
		if called != tc.want || out.Value.Provisional != tc.want {
			t.Fatalf("%s through=%s: %+v", tc.at, tc.through, out)
		}
		if tc.want {
			last := out.Value.Bars[len(out.Value.Bars)-1]
			if !last.Provisional || last.Day != "2026-12-04" || closedThrough >= last.Day {
				t.Fatalf("provisional quote must stay outside the raw history request: %s %+v", closedThrough, last)
			}
		}
	}
}

func TestTurnoverFromShareCapital(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	out := daily(context.Background(), DailyRequest{Code: "sh600519", Through: "2026-12-01", Count: 2}, clock, dailyTestReaders())
	bars := out.Value.Bars
	if len(bars) != 2 || bars[0].TurnoverRate != "" || bars[1].TurnoverRate != "5" ||
		!slices.ContainsFunc(out.Issues, func(issue contract.Issue) bool { return issue.Code == "kline_turnover_unavailable" }) {
		t.Fatalf("turnover uses 1000 traded shares / 20000 floating shares: %+v", out)
	}
}

func TestPeriodAggregation(t *testing.T) {
	// 11/30 and 12/01 share an ISO week and cross a month, with the rest
	// of the week lacking trades. Adjust daily before computing extrema:
	// scaling a weekly raw high after the midweek event would retain 20.
	bars := []Bar{sampleDailyBar("2026-11-30", "20"), sampleDailyBar("2026-12-01", "10"), sampleDailyBar("2026-12-07", "9")}
	bars, _ = exrights.Forward(bars, []exrights.Event{{ExDate: "2026-12-01", BonusPerShare: 1}})
	week := aggregateDaily(bars, Week)
	month := aggregateDaily(bars, Month)
	if len(week) != 2 || week[0].Day != "2026-12-01" || week[0].High != "10" ||
		week[0].RawHigh != "20" || week[0].Volume != "20" ||
		len(month) != 2 || month[0].Day != "2026-11-30" || month[1].Day != "2026-12-07" {
		t.Fatalf("week %+v; month %+v", week, month)
	}
}

func TestDailyChainSingleImplementation(t *testing.T) {
	r := NewUnadjustedResolver(testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{}))
	var names []string
	for _, provider := range r.Providers {
		names = append(names, provider.Name())
	}
	slices.Sort(names)
	want := []string{SourceFuyao, SourceTencent, SourceTickFlow, SourceTDXIndex, SourceTDXStock}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("registered raw sources: %v, want %v", names, want)
	}
}
