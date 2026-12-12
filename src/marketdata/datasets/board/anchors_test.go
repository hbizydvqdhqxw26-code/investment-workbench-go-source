package board

import (
	"context"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"testing"
	"time"
)

func TestSectorAnchorsDoNotRetryOtherDatesOrHideFailure(t *testing.T) {
	oldCalendar := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	for _, tc := range []struct {
		name, body string
		failed     bool
	}{
		{"transport", "", true},
		{"empty", `{"errno":0,"data":[]}`, false},
		{"provider", `{"errno":403,"msg":"denied"}`, true},
		{"missing payload", `{}`, true},
		{"valid", `{"errno":0,"data":[{"symbol_code":"bank","symbol_name":"bank","c_time":"10:00","article_id":1}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clsAnchorCache.Lock()
			clear(clsAnchorCache.m)
			clsAnchorCache.Unlock()
			calls := 0
			get := func(context.Context, string, string) ([]byte, error) {
				calls++
				if tc.name == "transport" {
					time.Sleep(80 * time.Millisecond)
					return nil, errors.New("controlled slow failure")
				}
				return []byte(tc.body), nil
			}
			t.Cleanup(market.UseSourceGetter(get))
			start := time.Now()
			rows, err := SectorAnchors(context.Background(), "2026-01-08")
			t.Logf("case=%s calls=%d duration=%s", tc.name, calls, time.Since(start))
			if calls != 1 || (err != nil) != tc.failed {
				t.Fatalf("calls=%d, err=%v; exact-date errors must not become empty or trigger date retries", calls, err)
			}
			if tc.name == "valid" && (len(rows) != 1 || rows[0].CTime != "2026-01-08 10:00:00") {
				t.Fatalf("rows=%+v", rows)
			}
		})
	}
}
