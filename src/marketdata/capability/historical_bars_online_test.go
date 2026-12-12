package capability

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestHistoricalBarsOnlineFillPreservesLocal(t *testing.T) {
	in := HistoricalBarsInput{Code: "sh600519", Period: "1d", Time: "15:00:00"}
	start, _ := time.Parse(time.DateOnly, "2025-11-05")
	end := start.AddDate(0, 0, 1)
	localPacket := func(status string) Packet {
		return Packet{
			Layer: "frozen", Provider: text("tickflow"), Projection: "historical_bars", Params: map[string]any{},
			Status: status, Errors: map[string]string{"missing_dates": "local coverage gap"},
			Units: map[string]string{"volume": "手", "amount": "元"},
			Data: &Result{CurrentState: historicalDailyState{
				Code: in.Code, Period: "1d", Adjustment: "none",
				Rows: []map[string]any{{"date": "2025-11-05", "close": 11.0, "source_version": "local-01"}},
			}, Evidence: map[string]any{"source_revision": "local-01"}},
		}
	}
	calls := 0
	fetch := func(_ context.Context, code string, first, last time.Time) ([]market.TencentDailyBar, error) {
		calls++
		if code != in.Code || !first.Equal(start) || !last.Equal(end) {
			t.Fatalf("unexpected online range %s %s %s", code, first, last)
		}
		return []market.TencentDailyBar{
			{Date: "2025-11-05", Close: 999.0},
			{Date: "2025-11-06", Open: 11.0, Close: 12.0, High: 13.0, Low: 10.0},
		}, nil
	}
	ctx := t.Context()
	full := localPacket("ok")
	if err := fillHistoricalBarsOnline(ctx, &full, in, start, end, fetch); err != nil || calls != 0 {
		t.Fatalf("complete local result should not request Tencent: %v, calls %d", err, calls)
	}
	mixed := localPacket("partial")
	if err := fillHistoricalBarsOnline(ctx, &mixed, in, start, end, fetch); err != nil {
		t.Fatal(err)
	}
	state := mixed.Data.CurrentState.(historicalDailyState)
	if mixed.Layer != "live" || mixed.Status != "partial" || *mixed.Provider != "tickflow+tencent" ||
		len(state.Rows) != 2 || state.Rows[0]["close"] != 11.0 || state.Rows[1]["provider"] != "tencent" ||
		state.Rows[1]["amount"] != nil || mixed.Errors["missing_dates"] != "local coverage gap" {
		t.Fatalf("unexpected mixed packet: %+v %+v", mixed, state)
	}
	if _, err := mixed.JSON(); err != nil {
		t.Fatal(err)
	}
	failed := localPacket("partial")
	err := fillHistoricalBarsOnline(ctx, &failed, in, start, end, func(context.Context, string, time.Time, time.Time) ([]market.TencentDailyBar, error) {
		return nil, errors.New("upstream unavailable")
	})
	if err != nil || failed.Layer != "frozen" || *failed.Provider != "tickflow" || failed.Errors["online_fill"] == "" {
		t.Fatalf("online failure must preserve local: %+v %v", failed, err)
	}
}

func TestHistoricalBarsDatePagesAreExclusive(t *testing.T) {
	t.Setenv("WB_SNAPSHOT_CONFIG", t.TempDir()+"/unavailable.json")
	in := HistoricalBarsInput{Code: "sh600519", Period: "1d", StartDate: "2026-11-01", EndDate: "2026-11-13", PageDays: 5, Time: "11:00"}
	read := func() Packet {
		t.Helper()
		raw, err := HistoricalBars(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		var p Packet
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := read()
	if p.Params["start_date"] != "2026-11-09" || p.Params["next_before"] != "2026-11-09" || p.Params["time"] != "11:00:00" {
		t.Fatalf("latest page: %+v", p.Params)
	}
	in.Before = "2026-11-09"
	p = read()
	if p.Params["start_date"] != "2026-11-04" || p.Params["end_date"] != "2026-11-08" || p.Params["time"] != "15:00:00" {
		t.Fatalf("earlier page: %+v", p.Params)
	}
}
