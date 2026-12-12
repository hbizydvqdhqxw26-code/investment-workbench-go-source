package capability

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"

	"gorm.io/gorm"
)

func observationSpeedFixture(count, stocks int) []screener.DaySlice {
	days := make([]screener.DaySlice, count)
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, market.TradingLocation)
	for i := range days {
		days[i].Date = start.AddDate(0, 0, i).Format(time.DateOnly)
		if i == 65 {
			continue
		}
		for j := range stocks {
			if j == 3 && i%7 == 0 {
				continue
			}
			close := 10 + float64((i*7+j*13)%31)/10
			row := market.TDXDailyRow{Date: days[i].Date, Market: "sh", Code: fmt.Sprintf("600%03d", j), Name: "样本", Close: close, PrevClose: 10, High: 14, Low: 9, AmountYuan: close * 1e8, Volume: 1e8}
			if j == 5 && i == 90 {
				row.PrevClose = 0
			}
			if j == 6 && i == 120 {
				row.AmountMissing = true
			}
			days[i].Rows = append(days[i].Rows, row)
		}
	}
	return days
}

func TestMarketObservationsExactLegacyParity(t *testing.T) {
	days := observationSpeedFixture(280, 80)
	want, err := json.Marshal(legacyMarketObservations(days))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(marketObservations(days))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("market observations JSON differs from acb5035c")
	}
	before := testing.AllocsPerRun(1, func() { legacyMarketObservations(days) })
	after := testing.AllocsPerRun(1, func() { marketObservations(days) })
	if after >= before*0.9 {
		t.Fatalf("per-stock/day allocations remain: before=%.0f after=%.0f", before, after)
	}
}

func BenchmarkMarketObservations(b *testing.B) {
	days := observationSpeedFixture(280, 500)
	for _, tc := range []struct {
		name string
		run  func([]screener.DaySlice) map[string]*marketDailyObservations
	}{{"legacy", legacyMarketObservations}, {"ring", marketObservations}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tc.run(days)
			}
		})
	}
}

type observationReadStore struct {
	*resolve.GormStore
	raw atomic.Int32
}

func (s *observationReadStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	if key.Dataset == "raw.tdx.day" {
		s.raw.Add(1)
	}
	return s.GormStore.Get(ctx, key)
}

func TestMarketObservationsPersistAndReadOnlyHit(t *testing.T) {
	dao := testsupport.TempDB(t)
	store := &observationReadStore{GormStore: resolve.NewGormStore(func() *gorm.DB { return dao })}
	t.Cleanup(sources.Use(store))
	oldCalendar := market.TradingDayLookup
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(d time.Time) (bool, string, error) {
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday, "", nil
	}
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	cache := sources.Cache()
	const day = "2026-11-27"
	if err := cache.Keep(t.Context(), "tdx.day", day, "rows", []byte(`[{"Date":"2026-11-27","Market":"sh","Code":"600519","Close":10,"PrevClose":10,"AmountYuan":100,"Volume":10,"High":10,"Low":10}]`)); err != nil {
		t.Fatal(err)
	}
	rows := map[string]*marketHistoryRow{day: {Date: day}}
	if gaps := addMarketHistoryObservations(t.Context(), rows, []string{day}); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	want, _ := json.Marshal(rows[day].TDX)
	var count int64
	if err := dao.Table("resolve_records").Where("dataset = ?", "market.tdx_obs").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("persisted=%d err=%v", count, err)
	}
	sources.Configure(resolve.ReadOnly(store))
	store.raw.Store(0)
	rows[day].TDX = nil
	if gaps := addMarketHistoryObservations(t.Context(), rows, []string{day}); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	got, _ := json.Marshal(rows[day].TDX)
	if !bytes.Equal(got, want) || store.raw.Load() != 0 {
		t.Fatalf("read-only cache changed JSON or read raw: reads=%d", store.raw.Load())
	}
	if err := dao.Table("resolve_records").Where("dataset = ?", "market.tdx_obs").Update("basis", "obsolete").Error; err != nil {
		t.Fatal(err)
	}
	rows[day].TDX = nil
	addMarketHistoryObservations(t.Context(), rows, []string{day})
	got, _ = json.Marshal(rows[day].TDX)
	if !bytes.Equal(got, want) || store.raw.Load() == 0 {
		t.Fatal("obsolete Basis did not recompute from raw inputs")
	}
	// Backfilling an earlier day changes the per-day window hash and updates the same canonical row.
	sources.Configure(store)
	const prevDay = "2026-11-26"
	if err := sources.Cache().Keep(t.Context(), "tdx.day", prevDay, "rows", []byte(`[{"Date":"2026-11-26","Market":"sh","Code":"600519","Close":10,"PrevClose":10,"AmountYuan":100,"Volume":10,"High":10,"Low":10}]`)); err != nil {
		t.Fatal(err)
	}
	twoRows := map[string]*marketHistoryRow{prevDay: {Date: prevDay}, day: {Date: day}}
	if gaps := addMarketHistoryObservations(t.Context(), twoRows, []string{prevDay, day}); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	if err := dao.Table("resolve_records").Where("dataset = ?", "market.tdx_obs").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected 1 canonical row per day after backfill, got %d err=%v", count, err)
	}
	// Narrower query (--days 1) reuses the cached day written by --days 2 with 0 raw reads.
	sources.Configure(resolve.ReadOnly(store))
	store.raw.Store(0)
	narrow := map[string]*marketHistoryRow{day: {Date: day}}
	if gaps := addMarketHistoryObservations(t.Context(), narrow, []string{day}); len(gaps) > 0 || narrow[day].TDX == nil || store.raw.Load() != 0 {
		t.Fatalf("cross-window cache miss: gaps=%v tdx=%+v raw=%d", gaps, narrow[day].TDX, store.raw.Load())
	}
}

func TestMarketStyleOfflineFourIndices(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	useClosedDailyBars(t, func(string, string, int) kline.Series {
		t.Error("complete local style called online daily bars")
		return kline.Series{}
	})
	const day = "2026-11-27"
	bars := []market.TDXDailyRow{}
	for _, idx := range styleIndices {
		bars = append(bars, market.TDXDailyRow{Date: day, Market: idx.code[:2], Code: idx.code[2:], Close: 110, PrevClose: 100})
	}
	raw, _ := json.Marshal(bars)
	if err := sources.Cache().Keep(t.Context(), "tdx.day", day, "indices", raw); err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []context.Context{resolve.WithOffline(t.Context()), t.Context()} {
		rows := map[string]*marketHistoryRow{day: {Date: day, StylePct: map[string]float64{}}}
		sum, gaps := addMarketHistoryStyle(ctx, rows, []string{day})
		if len(gaps) != 0 || len(rows[day].StylePct) != 4 || len(sum) != 5 {
			t.Fatalf("summary=%v rows=%v gaps=%v", sum, rows[day].StylePct, gaps)
		}
		for _, idx := range styleIndices {
			if v := rows[day].StylePct[idx.name]; v < 9.999 || v > 10.001 {
				t.Fatalf("%s=%g", idx.name, v)
			}
		}
	}
}
