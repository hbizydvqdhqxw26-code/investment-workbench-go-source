package sources

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type countedTDXStore struct {
	resolve.Store
	gets     atomic.Int32
	errorDay string
}

func (s *countedTDXStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	s.gets.Add(1)
	if s.errorDay != "" && key.Date == s.errorDay {
		return resolve.Record{}, false, errors.New("fixture store read error")
	}
	return s.Store.Get(ctx, key)
}

func TestReadTDXDayMemoBoundedLRU(t *testing.T) {
	oldCapacity := maxTDXDayMemos
	maxTDXDayMemos = 3
	t.Cleanup(func() { maxTDXDayMemos = oldCapacity })
	store := &countedTDXStore{Store: resolve.NewMemStore(), errorDay: "2026-11-28"}
	t.Cleanup(Use(store))
	cache := resolve.RawCache{Store: store}
	ctx := resolve.WithOffline(t.Context())
	days := []string{"2026-11-19", "2026-11-20", "2026-11-23", "2026-11-24", "2026-11-25"}
	for _, day := range days {
		body := fmt.Appendf(nil, `[{"Date":%q,"Market":"sh","Code":"600519","Close":1500}]`, day)
		if err := cache.Keep(ctx, "tdx.day", day, "rows", body); err != nil {
			t.Fatal(err)
		}
	}
	read := func(day string) {
		t.Helper()
		rows, err := ReadTDXDay(ctx, cache, day, true)
		if err != nil || len(rows) != 1 || rows[0].Date != day {
			t.Errorf("day=%s rows=%+v err=%v", day, rows, err)
		}
	}
	for _, day := range days {
		read(day)
	}
	if got := len(tdxDays); got != 3 {
		t.Fatalf("retained %d memos for capacity 3", got)
	}
	read(days[2]) // Touch the oldest retained day, then insert the first one again.
	read(days[0])
	read(days[2])
	if got := store.gets.Load(); got != 6 {
		t.Fatalf("warm day was not retained or evicted day did not reach Store.Get: calls=%d", got)
	}
	read(days[3])
	if got := store.gets.Load(); got != 7 {
		t.Fatalf("least recently used day did not reach Store.Get: calls=%d", got)
	}

	const corruptDay = "2026-11-26"
	if err := cache.Keep(ctx, "tdx.day", corruptDay, "rows", []byte("broken JSON")); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{corruptDay, "2026-11-27", store.errorDay} {
		if _, err := ReadTDXDay(ctx, cache, day, true); err == nil {
			t.Errorf("expected read error for %s", day)
		}
		if _, ok := tdxDays[tdxDayKey{store: store, day: day}]; ok {
			t.Errorf("failed day %s retained a memo", day)
		}
	}

	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for j := range 20 {
				read(days[(i+j)%len(days)])
			}
		})
	}
	wg.Wait()
	if got := len(tdxDays); got != 3 {
		t.Fatalf("concurrent reads retained %d memos for capacity 3", got)
	}
}

func TestReadTDXDayMemoPreservesRowsAndReceipt(t *testing.T) {
	store := &countedTDXStore{Store: resolve.NewMemStore()}
	t.Cleanup(Use(store))
	cache := resolve.RawCache{Store: store, Now: func() time.Time { return time.Date(2026, 11, 19, 17, 0, 0, 0, market.TradingLocation) }}
	if err := cache.Keep(t.Context(), "tdx.day", "2026-11-19", "rows", []byte(`[{"Date":"2026-11-19","Market":"sh","Code":"600519","Close":1500}]`)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			ctx, receipt := resolve.WithFetchRecord(resolve.WithOffline(t.Context()))
			rows, err := ReadTDXDay(ctx, cache, "2026-11-19", true)
			if err != nil || len(rows) != 1 || rows[0].Close != 1500 || receipt.Latest() != "2026-11-19 17:00:00" {
				t.Errorf("rows=%+v receipt=%s err=%v", rows, receipt.Latest(), err)
				return
			}
			rows[0].Close = 1
		})
	}
	wg.Wait()
	if n := store.gets.Load(); n != 1 {
		t.Fatalf("Store.Get calls=%d, want 1", n)
	}
	Configure(store)
	if _, err := ReadTDXDay(resolve.WithOffline(t.Context()), cache, "2026-11-19", true); err != nil {
		t.Fatal(err)
	}
	if n := store.gets.Load(); n != 2 {
		t.Fatalf("store switch retained memo: gets=%d", n)
	}
}

func TestReadTDXDayMemoRefreshAndStoreIsolation(t *testing.T) {
	old := TDXFetch
	t.Cleanup(func() { TDXFetch = old })
	calls := 0
	TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		calls++
		return []market.TDXDailyRow{{Market: "sh", Code: "600519", Close: float64(calls)}}, nil
	}
	first := resolve.RawCache{Store: resolve.NewMemStore()}
	second := resolve.RawCache{Store: resolve.NewMemStore()}
	t.Cleanup(Use(first.Store))
	read := func(ctx context.Context, c resolve.RawCache, settled bool, want float64) {
		t.Helper()
		rows, err := ReadTDXDay(ctx, c, "2026-11-19", settled)
		if err != nil || len(rows) != 1 || rows[0].Close != want {
			t.Fatalf("rows=%+v err=%v want=%v", rows, err, want)
		}
	}
	read(t.Context(), first, true, 1)
	read(t.Context(), second, true, 2)
	read(t.Context(), first, true, 1)
	read(resolve.WithForceRefresh(t.Context()), first, true, 3)
	read(t.Context(), first, true, 3)
	read(t.Context(), first, false, 4)
	read(t.Context(), first, false, 5)
	if calls != 5 {
		t.Fatalf("fetch calls=%d", calls)
	}
}
