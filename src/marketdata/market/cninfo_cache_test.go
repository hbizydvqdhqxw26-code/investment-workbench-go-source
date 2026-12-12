package market

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCNINFODirectoryCacheSharesRefreshAndExpires(t *testing.T) {
	var cache cninfoDirectoryCache
	var calls atomic.Int32
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	read := func() (map[string]CNINFOStock, error) {
		return cache.read(t.Context(), func() time.Time { return now }, func(context.Context) (map[string]CNINFOStock, error) {
			calls.Add(1)
			return map[string]CNINFOStock{"300308": {Code: "300308", OrgID: "fixture"}}, nil
		})
	}
	var requests sync.WaitGroup
	for range 16 {
		requests.Go(func() {
			stocks, err := read()
			if err != nil || stocks["300308"].OrgID != "fixture" {
				t.Errorf("cache lookup = %v, %v", stocks, err)
			}
		})
	}
	requests.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent lookups fetched %d times", got)
	}
	now = now.Add(cninfoStockDirectoryTTL)
	if _, err := read(); err != nil || calls.Load() != 2 {
		t.Fatalf("expired directory: %v, fetches %d", err, calls.Load())
	}
}
