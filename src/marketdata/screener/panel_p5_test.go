package screener

import (
	"reflect"
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestLoadPanelForCodesScopesBuildAndSuspensionBackfill(t *testing.T) {
	const target = "2026-11-20"
	clock := testkit.ResolveClock(testkit.At(target+" 20:00"), testkit.Calendar{})
	dates, err := clock.TradingDaysBack(target, 7)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(dates)
	var olderReads []string
	store := &panelReadCountingStore{MemStore: resolve.NewMemStore(), onRead: func(date string) {
		if date < dates[3] {
			olderReads = append(olderReads, date)
		}
	}}
	t.Cleanup(sources.Use(store))
	for i, date := range dates {
		active := market.TDXDailyRow{Market: "sh", Code: "600001", Open: 10, High: 11, Low: 9, Close: 10, PrevClose: 10, Volume: 1000}
		partial := active
		partial.Code = "600002"
		stopped := market.TDXDailyRow{Market: "sh", Code: "600003", Close: 10, PrevClose: 10}
		rows := []market.TDXDailyRow{active, stopped}
		if i <= 3 {
			rows = append(rows, partial)
		}
		storePanelTestDay(t, resolve.RawCache{Store: store}, date, rows)
	}
	ctx := resolve.WithOffline(t.Context())
	scoped := LoadPanelForCodes(ctx, clock, target, 4, AdjustQFQ, []string{"600001", "sh600001"})
	if len(scoped.ByCode) != 1 || scoped.ByCode["sh600001"].Len() != 4 || len(olderReads) != 0 {
		t.Fatalf("scope built %d stocks, older reads %v", len(scoped.ByCode), olderReads)
	}
	full := LoadPanel(ctx, clock, target, 4, AdjustQFQ)
	if len(full.ByCode) != 3 || full.ByCode["sh600001"].Len() != 7 || !slices.Equal(olderReads, dates[:3]) {
		t.Fatalf("partial suspension extension differs: %v / %+v", olderReads, full.Coverage)
	}
	if !reflect.DeepEqual(scoped.Coverage, full.Coverage) {
		t.Fatalf("market coverage changed: %+v / %+v", scoped.Coverage, full.Coverage)
	}
	olderReads = nil
	stopped := LoadPanelForCodes(ctx, clock, target, 4, AdjustQFQ, []string{"sh600003"})
	if len(stopped.ByCode) != 1 || stopped.ByCode["sh600003"].Len() != 4 || len(olderReads) != 0 {
		t.Fatalf("fully suspended stock extended: %+v, reads %v", stopped, olderReads)
	}
	if s := LoadPanelForCodes(ctx, clock, target, 4, AdjustQFQ, []string{"sh600002"}).ByCode["sh600002"]; s.Len() != 7 || slices.Contains(s.MarketGap, true) {
		t.Fatalf("existing package with missing stock became market gap: %+v", s)
	}
	if got := LoadPanelForCodes(ctx, clock, target, 4, AdjustQFQ, []string{"invalid"}); len(got.ByCode) != 0 || got.Coverage.HaveDays != 4 {
		t.Fatalf("invalid scope leaked all-market cache or lost coverage: %+v", got)
	}
	if got := LoadPanelForCodes(ctx, clock, target, 4, AdjustQFQ, nil); len(got.ByCode) != 3 {
		t.Fatal("empty scope must retain full market")
	}
}

func TestExtendPanelIgnoresFullySuspendedStocks(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	dates := []string{"2026-11-19", "2026-11-20"}
	rows := []market.TDXDailyRow{{Market: "sh", Code: "600001", Close: 10, PrevClose: 10}}
	days := []DaySlice{{Date: dates[0], Rows: rows}, {Date: dates[1], Rows: rows}}
	panel := BuildPanelWithCalendar(dates, days, AdjustNone)
	got, extra, older := extendPanelForSuspensions(clock, panel, dates, days, AdjustNone, func(d []string) []DaySlice {
		if len(d) > 0 {
			t.Fatalf("fully suspended stock requested %v", d)
		}
		return nil
	}, nil)
	if got != panel || extra != 0 || len(older) != 0 {
		t.Fatalf("full suspension requested %d extra dates", extra)
	}
}
