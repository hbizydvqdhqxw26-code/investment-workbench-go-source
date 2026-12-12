package capability

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type dailyTestCalendar struct{}

func (dailyTestCalendar) IsTradingDay(day time.Time) (bool, bool) {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, true
}

func TestDailyBarsMergesArchiveWithOnlineGap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE tdx_daily_bars(market, code, trade_date, open, high, low, close, volume_shares, amount_yuan);
		INSERT INTO tdx_daily_bars VALUES ('sz','300308','2026-11-25',10,12,9,11,1250,20000),
			('sz','300308','2026-11-26',98,100,97,99,2000,200000), ('sh','300308','2026-11-24',98,100,97,99,1000,98000);
		CREATE TABLE tdx_index_daily(symbol, trade_date, open, high, low, close, volume_hands, amount_yuan);
		INSERT INTO tdx_index_daily VALUES ('sh000001','2026-11-25',3200,3300,3100,3250,2324,NULL)`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("daily fixture: %v / %v", err, closeErr)
	}
	now := time.Date(2026, 11, 26, 14, 0, 0, 0, market.TradingLocation)
	clock := resolve.Clock{Now: func() time.Time { return now }, Calendar: dailyTestCalendar{}, Location: market.TradingLocation}
	calls := 0
	source := AnomalySource{HistoryDB: path}
	useClosedDailyBars(t, func(code, last string, limit int) kline.Series {
		calls++
		if code != "sz300308" || last != "2026-11-25" || limit != 60 {
			t.Fatalf("unexpected upstream request %s %s %d", code, last, limit)
		}
		return kline.Series{Code: code, Source: "tencent", Adjustment: "none", Bars: []kline.Bar{
			{Day: "2026-11-24", Open: "9", High: "11", Low: "8", Close: "10", Volume: "24", VolumeUnit: "hands"},
			{Day: "2026-11-25", Open: "98", High: "100", Low: "97", Close: "99"},
		}}
	})
	in := DailyBarsInput{Code: "sz300308", StartDate: "2026-11-24"}
	p, err := source.dailyBars(t.Context(), in, clock)
	if err != nil || p.Status != "ok" || p.Layer != "live" || calls != 1 {
		t.Fatalf("daily packet = %+v, %v, calls %d", p, err, calls)
	}
	rows := p.Data.CurrentState.(*dailyBarsState).Rows
	if len(rows) != 2 || rows[0].Close != 10 || rows[0].Amount != nil || rows[0].Provider != "tencent" ||
		rows[1].Close != 11 || rows[1].Volume == nil || *rows[1].Volume != 12.5 || rows[1].Provider != "tdx-cache" {
		t.Fatalf("daily rows = %+v", rows)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}

	in = DailyBarsInput{Code: "sh000001", StartDate: "2026-11-25", EndDate: "2026-11-25"}
	p, err = source.dailyBars(t.Context(), in, clock)
	if err != nil || p.Status != "ok" || p.Layer != "frozen" || calls != 1 {
		t.Fatalf("index packet = %+v, %v, calls %d", p, err, calls)
	}
	bar := p.Data.CurrentState.(*dailyBarsState).Rows[0]
	if bar.Close != 3250 || bar.Amount != nil || bar.Volume == nil || *bar.Volume != 2324 || p.Units["close"] != "点" {
		t.Fatalf("index bar = %+v", bar)
	}
	in.EndDate = "2026-11-26"
	p, err = source.dailyBars(t.Context(), in, clock)
	if err != nil || p.Status != "partial" || calls != 1 || p.Data.CurrentState.(*dailyBarsState).MissingDates[0] != "2026-11-26" {
		t.Fatalf("premature daily packet = %+v, %v, calls %d", p, err, calls)
	}
}

// useClosedDailyBars 替换已收盘不复权日线来源；返回空序列视为来源不可用。
func useClosedDailyBars(t *testing.T, fetch func(code, lastDay string, limit int) kline.Series) {
	t.Helper()
	old := closedDailyBars
	t.Cleanup(func() { closedDailyBars = old })
	closedDailyBars = func(_ context.Context, code, lastDay string, limit int) resolve.Envelope[kline.Series] {
		series := fetch(code, lastDay, limit)
		if len(series.Bars) == 0 {
			return resolve.Envelope[kline.Series]{Status: contract.StatusUnavailable}
		}
		return resolve.Envelope[kline.Series]{Status: contract.StatusOK, Provider: series.Source, Value: series}
	}
}

func TestDailyBarsUnavailablePacketPassesC06(t *testing.T) {
	now := time.Date(2026, 11, 26, 16, 0, 0, 0, market.TradingLocation)
	clock := resolve.Clock{Now: func() time.Time { return now }, Calendar: dailyTestCalendar{}, Location: market.TradingLocation}
	useClosedDailyBars(t, func(string, string, int) kline.Series { return kline.Series{} })
	p, err := AnomalySource{}.dailyBars(t.Context(), DailyBarsInput{Code: "sz300308", Limit: 3}, clock)
	if err != nil || p.Status != contract.StatusUnavailable || p.Data != nil || p.Errors["daily_bars"] == "" || p.Errors["missing_dates"] != "" {
		t.Fatalf("没有任何日线时应为不带 data 的 unavailable: %+v, %v", p, err)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}
