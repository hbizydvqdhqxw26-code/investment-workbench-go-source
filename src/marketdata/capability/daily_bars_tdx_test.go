package capability

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"testing"
)

type dailyTDXCountingStore struct {
	resolve.Store
	reads int
}

func (s *dailyTDXCountingStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	s.reads++
	return s.Store.Get(ctx, key)
}

func TestDailyTDXIndexMissingDoesNotScanStocks(t *testing.T) {
	for _, tc := range []struct {
		code      string
		kind      contract.CodeKind
		wantReads int
	}{
		{"bj899050", contract.KindIndex, 1},
		{"sz399006", contract.KindIndex, 1},
		{"sh510300", contract.KindETF, 0},
	} {
		t.Run(tc.code, func(t *testing.T) {
			store := &dailyTDXCountingStore{Store: resolve.NewMemStore()}
			bar := readDailyTDXDay(t.Context(), resolve.RawCache{Store: store}, "2026-11-19", tc.code, tc.kind)
			if bar.Close != 0 {
				t.Fatalf("unexpected bar: %+v", bar)
			}
			if store.reads != tc.wantReads {
				t.Fatalf("miss read %d partitions; want %d (no ReadTDXDay scan)", store.reads, tc.wantReads)
			}
		})
	}
	t.Run("post_split_sh000_does_not_scan_stocks", func(t *testing.T) {
		store := &dailyTDXCountingStore{Store: resolve.NewMemStore()}
		cache := resolve.RawCache{Store: store}
		if err := cache.Keep(t.Context(), "tdx.day", "2026-12-01", "indices", []byte(`[{"Date":"2026-12-01","Market":"sh","Code":"000300","Close":4000}]`)); err != nil {
			t.Fatal(err)
		}
		store.reads = 0
		if bar := readDailyTDXDay(t.Context(), cache, "2026-12-01", "sh000999", contract.KindIndex); bar.Close != 0 {
			t.Fatalf("unexpected bar: %+v", bar)
		}
		if store.reads != 1 {
			t.Fatalf("post-split sh000 miss read %d partitions; want 1", store.reads)
		}
	})
}

func TestDailyTDXStockAndCompositeFallback(t *testing.T) {
	for _, code := range []string{"sh000001", "sz399106", "sh000300", "sh600519"} {
		t.Run(code, func(t *testing.T) {
			cache := resolve.RawCache{Store: resolve.NewMemStore()}
			body := []byte(`[{"Date":"2026-11-19","Market":"` + code[:2] + `","Code":"` + code[2:] + `","Close":10,"Volume":100}]`)
			if err := cache.Keep(t.Context(), "tdx.day", "2026-11-19", "rows", body); err != nil {
				t.Fatal(err)
			}
			kind := contract.KindIndex
			if code == "sh600519" {
				kind = contract.KindStock
			}
			bar := readDailyTDXDay(t.Context(), cache, "2026-11-19", code, kind)
			if bar.Close != 10 || bar.FetchedAt == "" {
				t.Fatalf("fallback=%+v", bar)
			}
		})
	}
}
