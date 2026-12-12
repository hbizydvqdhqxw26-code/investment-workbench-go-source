package sources

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type tdxPreparationKey struct{}

// TDXCache includes packages fetched in this request when the product store is read-only.
func TDXCache(ctx context.Context) resolve.RawCache {
	if cache, ok := ctx.Value(tdxPreparationKey{}).(resolve.RawCache); ok {
		return cache
	}
	return Cache()
}

type tdxRequestStore struct {
	resolve.Store
	local *resolve.MemStore
}

func (s *tdxRequestStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	rec, hit, err := s.local.Get(ctx, key)
	if err != nil || hit || s.Store == nil {
		return rec, hit, err
	}
	return s.Store.Get(ctx, key)
}

func (s *tdxRequestStore) Put(ctx context.Context, rec resolve.Record) error {
	return s.local.Put(ctx, rec)
}

func (s *tdxRequestStore) ListDates(ctx context.Context, dataset, subject, params, end string, limit int) ([]string, error) {
	dates, err := s.local.ListDates(ctx, dataset, subject, params, end, limit)
	if err != nil {
		return nil, err
	}
	if lister, ok := s.Store.(resolve.StoredDateLister); ok {
		stored, err := lister.ListDates(ctx, dataset, subject, params, end, limit)
		if err != nil {
			return nil, err
		}
		dates = append(dates, stored...)
	}
	slices.SortFunc(dates, func(a, b string) int { return strings.Compare(b, a) })
	dates = slices.Compact(dates)
	if limit > 0 && len(dates) > limit {
		dates = dates[:limit]
	}
	return dates, nil
}

type TDXPreparation struct {
	Completed []string `json:"completed_dates"`
	Missing   []string `json:"missing_dates"`
	TimedOut  bool     `json:"budget_exhausted"`
}

// PrepareTDXDates fills only missing finalized packages within the existing
// backfill budget. The returned context reads the same packages for this query.
func PrepareTDXDates(ctx context.Context, clock resolve.Clock, dates []string,
	progress func(string, int, int),
) (context.Context, TDXPreparation) {
	result := TDXPreparation{Completed: []string{}, Missing: []string{}}
	if resolve.Offline(ctx) || len(dates) == 0 {
		return ctx, result
	}
	cache := TDXCache(ctx)
	if !resolve.Writable(cache.Store) {
		cache.Store = &tdxRequestStore{Store: cache.Store, local: resolve.NewMemStore()}
		ctx = context.WithValue(ctx, tdxPreparationKey{}, cache)
	}
	work, cancel := context.WithTimeout(ctx, tdxBackfillTimeout)
	defer cancel()
	stored, _ := ArchivedTDXDates(work, cache, false)
	have := make(map[string]bool, len(stored))
	for _, d := range stored {
		have[d] = true
	}
	pending := slices.DeleteFunc(slices.Clone(dates), func(day string) bool { return have[day] })
	for i, day := range pending {
		if work.Err() != nil {
			break
		}
		if !canPrepareTDXDay(clock, day) {
			continue
		}
		if progress != nil {
			progress(day, i+1, len(pending))
		}
		if rows, err := TDXDay(work, day, true); err == nil && len(rows) > 0 {
			have[day] = true
		}
	}
	for _, day := range dates {
		if have[day] {
			result.Completed = append(result.Completed, day)
		} else {
			result.Missing = append(result.Missing, day)
		}
	}
	result.TimedOut = errors.Is(work.Err(), context.DeadlineExceeded)
	return ctx, result
}

func canPrepareTDXDay(clock resolve.Clock, day string) bool {
	if day < tdxPackageMinDate {
		return false
	}
	state, known := clock.SettlementOf(day, market.TDXDailyFinalizeAfter)
	return known && state == resolve.Settled
}
