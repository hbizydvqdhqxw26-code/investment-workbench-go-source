package screener

import (
	"math"
	"testing"
	"time"
)

func TestQuoteWindowYTD(t *testing.T) {
	trailing := []BarInput{
		{Date: "2026-01-20", Open: 8, Close: 11},
		{Date: "2026-02-02", Open: 11, Close: 12.5},
	}
	for _, tc := range []struct {
		name, anchor string
		prior        []BarInput
	}{
		{name: "january start without anchor"},
		{name: "last prior-year close", anchor: "2025-12-31", prior: []BarInput{
			{Date: "2025-12-30", Close: 9},
			{Date: "2025-12-31", Close: 10},
		}},
		{name: "skip invalid year-end close", anchor: "2025-12-30", prior: []BarInput{
			{Date: "2025-12-30", Close: 10},
			{Date: "2025-12-31", Close: math.Inf(1)},
		}},
		{name: "multi-year gap", prior: []BarInput{{Date: "2024-12-31", Close: 10}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bars := append(tc.prior, trailing...)
			rows := ComputeChartSourceIndicators("sh600000", bars, SourceIndicatorOptions{Period: "101"})
			o := rows[len(rows)-1].Overview
			if o == nil || o.YTDAnchorDate != tc.anchor || o.WindowBars != len(bars) || o.WindowComplete {
				t.Fatalf("unexpected overview: %+v", o)
			}
			if tc.anchor == "" {
				if o.YTD != nil {
					t.Fatalf("unexpected YTD without prior-year close: %v", *o.YTD)
				}
			} else {
				checkQuoteWindowValue(t, "YTD", o.YTD, 25)
				if !closeEnoughForQuoteWindow(rows[len(rows)-2].Overview.YTD, 10) {
					t.Fatal("first 2026 row must use its own closing price")
				}
			}
		})
	}
}

func TestQuoteWindowCoverageAndReturns(t *testing.T) {
	for _, tc := range []struct {
		period string
		target int
		step   int
	}{{"101", 250, 1}, {"102", 52, 7}, {"103", 12, 31}} {
		t.Run(tc.period, func(t *testing.T) {
			bars := make([]BarInput, tc.target+1)
			for i := range bars {
				close := float64(10 + i)
				bars[i] = BarInput{
					Date: time.Date(2025, 1, 1+i*tc.step, 0, 0, 0, 0, time.UTC).Format(time.DateOnly),
					Open: close, Close: close, Low: close - 1, High: close + 1, Volume: 100,
				}
			}
			bars[tc.target].Volume = 200
			rows := ComputeChartSourceIndicators("sh600000", bars, SourceIndicatorOptions{Period: tc.period})
			partial, complete, last := rows[tc.target-2].Overview, rows[tc.target-1].Overview, rows[tc.target].Overview
			if partial.WindowComplete || partial.WindowBars != tc.target-1 ||
				!complete.WindowComplete || complete.WindowBars != tc.target || complete.WindowTargetBars != tc.target ||
				last.WindowBars != tc.target || !last.WindowComplete {
				t.Fatalf("unexpected window coverage: partial=%+v complete=%+v last=%+v", partial, complete, last)
			}
			checkQuoteWindowValue(t, "window low", last.WindowLow, 10)
			checkQuoteWindowValue(t, "window high", last.WindowHigh, float64(11+tc.target))
			checkQuoteWindowValue(t, "previous close", last.PrevClose, float64(9+tc.target))
			checkQuoteWindowValue(t, "change value", last.ChangeVal, 1)
			checkQuoteWindowValue(t, "volume ratio", last.VolRatio, 2)
			avgBars := 12.0
			if tc.period == "101" {
				avgBars = 30
				checkQuoteWindowValue(t, "1w", last.Perf1W, 500.0/255)
				checkQuoteWindowValue(t, "1m", last.Perf1M, 2100.0/239)
				checkQuoteWindowValue(t, "3m", last.Perf3M, 6300.0/197)
				checkQuoteWindowValue(t, "6m", last.Perf6M, 12600.0/134)
				checkQuoteWindowValue(t, "1y", last.Perf1Y, 2500)
			}
			checkQuoteWindowValue(t, "average volume", last.AvgVol, 100+100/avgBars)
		})
	}
}

func TestQuoteWindowIntradayAndCalendarReturns(t *testing.T) {
	bars := []BarInput{
		{Date: "2026-01-26 15:00", Close: 9, Low: 8, High: 10},
		{Date: "2026-02-02 09:35", Close: 12, Low: 10, High: 14},
		{Date: "2026-02-02 09:40", Close: 13, Low: 12, High: 13},
	}
	rows := ComputeChartSourceIndicators("sh600000", bars, SourceIndicatorOptions{Period: "5"})
	o := rows[2].Overview
	if o.WindowTargetBars != 0 || o.WindowBars != 3 || o.WindowComplete || o.Perf1Y != nil || o.Perf1M != nil {
		t.Fatalf("unexpected minute coverage: %+v", o)
	}
	checkQuoteWindowValue(t, "day low", o.DayLow, 10)
	checkQuoteWindowValue(t, "day high", o.DayHigh, 14)
	checkQuoteWindowValue(t, "day position", o.DayPosPct, 75)
	checkQuoteWindowValue(t, "window low", o.WindowLow, 8)
	checkQuoteWindowValue(t, "7 calendar days", o.Perf1W, 400.0/9)

	bars[0].Date = "2026-01-27 15:00"
	short := ComputeChartSourceIndicators("sh600000", bars, SourceIndicatorOptions{Period: "5"})[2].Overview
	if short.Perf1W != nil {
		t.Fatal("six calendar days cannot produce a one-week return")
	}
}

func checkQuoteWindowValue(t *testing.T, name string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil, want %g", name, want)
	}
	if !closeEnoughForQuoteWindow(got, want) {
		t.Fatalf("%s: got %g, want %g", name, *got, want)
	}
}

func closeEnoughForQuoteWindow(got *float64, want float64) bool {
	return got != nil && math.Abs(*got-want) < 1e-9
}
