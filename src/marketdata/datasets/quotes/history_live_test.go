//go:build live

package quotes_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"gorm.io/gorm"
)

func TestHistoricalQuotesTDXLive(t *testing.T) {
	ctx := context.Background()
	dates := []string{"2026-11-18", "2026-11-19", "2026-11-20"}
	conn := testsupport.TempDB(t)
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	t.Cleanup(sources.Use(store))

	// Force the dated provider while keeping its real daily packages and share archive.
	noCurrentQuotes := func(context.Context) ([]market.UniverseSecurity, string, error) {
		return nil, "", errors.New("current quotes disabled for historical acceptance")
	}
	clock := testkit.ResolveClock(testkit.At("2026-11-22 16:00"), testkit.Calendar{})
	r := quotes.NewResolver(clock, store, noCurrentQuotes, market.FetchMarketQuotes)
	r.Breaker = resolve.NewBreaker()
	r.Backfill = resolve.NewBackfiller(0, func(ctx context.Context, key resolve.Key) {
		env := r.Resolve(ctx, key)
		t.Logf("%s: status=%s provider=%s tried=%+v", key.Date, env.Status, env.Provider, env.Tried)
	})
	t.Cleanup(quotes.Use(r))
	if have, missing := quotes.Coverage(ctx, dates); have != 0 || missing != len(dates) {
		t.Fatalf("before backfill: %d/%d", have, missing)
	}
	quotes.Prefetch(ctx, dates)
	r.Backfill.Wait()
	if have, missing := quotes.Coverage(ctx, dates); missing != 0 {
		for _, date := range dates {
			rec, ok, err := store.Get(ctx, resolve.Key{Dataset: quotes.DatasetID, Date: date})
			t.Logf("%s: stored=%t provider=%s status=%s issues=%+v error=%v", date, ok, rec.Provider, rec.Status, rec.Issues, err)
		}
		t.Fatalf("after backfill: %d/%d", have, missing)
	}

	var liveCalls atomic.Int32
	reopened := quotes.NewResolver(clock, resolve.NewReadOnlyGormStore(func() *gorm.DB { return conn }),
		func(ctx context.Context) ([]market.UniverseSecurity, string, error) {
			liveCalls.Add(1)
			return noCurrentQuotes(ctx)
		}, market.FetchMarketQuotes)
	for _, date := range dates {
		env := reopened.Resolve(resolve.WithOffline(ctx), resolve.Key{Date: date})
		if env.Status != contract.StatusOK || env.Provider != quotes.SourceTDX || env.FetchedAt == "" || len(env.Value.Indices) != 5 || len(env.Value.Rows) < 5_000 {
			t.Fatalf("%s: status=%s provider=%s rows=%d indices=%d issues=%+v", date, env.Status, env.Provider, len(env.Value.Rows), len(env.Value.Indices), env.Issues)
		}
		rows := env.Value.Rows
		i := slices.IndexFunc(rows, func(row market.MarketSnapshotRow) bool { return row.Code == "sz001330" })
		if i < 0 || rows[i].Turnover == nil || rows[i].FloatMV == nil || rows[i].TotalMV == nil {
			t.Fatalf("%s: screening fields missing for sz001330", date)
		}
		t.Logf("%s: %d screening rows, %d indices; turnover=%.4f%% floatMV=%.2f totalMV=%.2f",
			date, len(rows), len(env.Value.Indices), *rows[i].Turnover, *rows[i].FloatMV, *rows[i].TotalMV)
	}
	if n := liveCalls.Load(); n != 0 {
		t.Fatalf("offline reads made %d live quote attempts", n)
	}
}
