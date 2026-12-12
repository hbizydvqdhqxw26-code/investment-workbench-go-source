package minute

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestDelayedSameDayMinuteUsesFresherSource(t *testing.T) {
	const day = "2026-11-23"
	const code = "sh600619"
	from := func(minute int) *fakeSource {
		return &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
			return market.MinuteSeries{Code: code, PreClose: 13.81, Rows: fullDayRows(day, 13.23, true, false, "", minute)}, nil
		}}
	}
	for _, tc := range []struct {
		name string
		now  string
		end  int
		last string
	}{
		{"fast backup", "11:14", 11*60 + 13, "11:13"},
		{"both delayed", "11:14", 11*60 + 8, "11:08"},
		{"lunch break", "12:46", 11*60 + 29, "11:29"},
		{"afternoon reopen", "13:02", 11*60 + 29, "11:29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const tencentStop = 10*60 + 58
			tencent := from(tencentStop)
			if tc.now >= "12:00" {
				tencent = from(tc.end)
			}
			eastmoney := from(tc.end)
			setup(t, day+" "+tc.now, tencent, eastmoney, nil)

			result := Sparks(context.Background(), []string{code})
			if len(result.Items) != 1 {
				t.Fatalf("items=%+v errors=%+v", result.Items, result.Errors)
			}
			item := result.Items[0]
			if item.Points[len(item.Points)-1].Time != tc.last || item.Date != day {
				t.Fatalf("last point=%+v date=%s", item.Points[len(item.Points)-1], item.Date)
			}
			if tc.name == "both delayed" {
				if !item.Stale || !result.Stale || !strings.Contains(result.RetryError, "11:08") {
					t.Fatalf("delayed curve must retain its timestamp and warning: %+v", result)
				}
				return
			}
			if item.Stale || result.Stale || result.RetryError != "" {
				t.Fatalf("valid active curve marked stale: %+v", result)
			}
			if tc.name == "fast backup" && item.Provider != market.TrendProviderEastmoney {
				t.Fatalf("fresher source not selected: %s", item.Provider)
			}
			if tc.now >= "12:00" && eastmoney.calls.Load() != 0 {
				t.Fatal("lunch break should not trigger fallback")
			}
		})
	}
}

func TestUnavailableMinuteIncludesActualAttempts(t *testing.T) {
	const day = "2026-11-23"
	tencent := &fakeSource{reply: ok("2026-11-20")}
	eastmoney := &fakeSource{reply: ok("2026-11-19")}
	setup(t, day+" 10:58", tencent, eastmoney, nil)
	env := Get(context.Background(), "sh600619", day)
	if env.Status != contract.StatusUnavailable {
		t.Fatalf("wrong-session quote was accepted: %s", env.Status)
	}
	result := Sparks(context.Background(), []string{"sh600619"})
	if detail := result.Errors["sh600619"]; !strings.Contains(detail, "2026-11-19") || !strings.Contains(detail, "2026-11-20") {
		t.Fatalf("unavailable minute obscured the provider failures: %q", detail)
	}
}

func TestMinuteComparisonUsesTheActualPreviousSession(t *testing.T) {
	const day = "2026-11-23"
	withMissingFriday := func(_ context.Context, code string) (market.MinuteSeries, error) {
		rows := fullDayRows("2026-11-19", 100, true, false, "", 15*60)
		rows = append(rows, fullDayRows(day, 101, true, false, "", 11*60+30)...)
		return market.MinuteSeries{Code: code, PreClose: 100, Rows: rows}, nil
	}
	setup(t, day+" 11:30", &fakeSource{reply: withMissingFriday}, &fakeSource{reply: withMissingFriday}, nil)
	amount, err := TwoMarketAmount(context.Background())
	if !errors.Is(err, market.ErrTrendPreviousIncomplete) || len(amount.Today) != 121 || amount.PrevDate != "" || amount.PrevAtNow != 0 {
		t.Fatalf("must retain today's valid amount and omit the wrong comparison: %+v, %v", amount, err)
	}
	trend := MarketTrend(context.Background())
	if len(trend.Indices) != 5 || trend.RetryError != "" {
		t.Fatalf("missing older history hid current curves: %+v", trend)
	}
	for _, index := range trend.Indices {
		if index.PrevAtNow != nil || index.PrevDate != "" {
			t.Fatalf("wrong comparison date used: %+v", index)
		}
	}
}
