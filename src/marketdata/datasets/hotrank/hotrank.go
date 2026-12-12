// Package hotrank provides a resolve-native market popularity rank snapshot.
package hotrank

import (
	"context"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "hotrank.snapshot"
	Basis     = "A股人气热榜 TOP100：同花顺热榜 ths_hot_list（零Key单接口，含人气排名、热度与概念标签）+code-v2"
	SourceTHS = "ths-hotrank"
	TopLimit  = 100
)

type Row struct {
	Code     string   `json:"code"`
	Name     string   `json:"name"`
	Rank     int      `json:"rank"`
	Heat     *float64 `json:"heat,omitempty"`
	RankChg  *int     `json:"rank_chg,omitempty"`
	Concepts []string `json:"concepts,omitempty"`
	Tag      string   `json:"tag,omitempty"`
}

type Snapshot struct {
	Date     string `json:"date"`
	Rows     []Row  `json:"rows"`
	MaxRank  int    `json:"max_rank"`
	Provider string `json:"provider,omitempty"`
}

func Spec() resolve.DatasetSpec[Snapshot] {
	return resolve.DatasetSpec[Snapshot]{
		SessionSnapshot: true,
		ID:              DatasetID,
		Basis:           Basis,
		FinalizeAfter:   30 * time.Minute,
		LiveTTL:         func(resolve.Phase) time.Duration { return 10 * time.Minute },
		Budget:          12 * time.Second,
		Validate: func(req resolve.Request, v Snapshot) resolve.Verdict {
			usable := v.Date == req.Key.Date && len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && len(v.Rows) >= TopLimit && v.MaxRank >= TopLimit}
		},
		Empty: func(req resolve.Request) Snapshot { return Snapshot{Date: req.Key.Date, Rows: []Row{}} },
	}
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[Snapshot]
)

func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[Snapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, thsProvider{get: get, clock: clock})
}

func defaultResolver() *resolve.Resolver[Snapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil, 0)
	}
	return current
}

// Use replaces the resolver and returns a restore function for tests.
func Use(r *resolve.Resolver[Snapshot]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

func Get(ctx context.Context) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{})
	return env.Value, env
}

// AsOf resolves the hotrank snapshot strictly for evalDate (reads archive for past days, live fetch only on today).
func AsOf(ctx context.Context, evalDate string) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: evalDate})
	return env.Value, env
}

// SettledOn reads a locally cached snapshot for date (memory or store) without network traffic.
func SettledOn(ctx context.Context, date string) (Snapshot, bool) {
	if date == "" {
		return Snapshot{}, false
	}
	r := defaultResolver()
	offlineCtx := resolve.WithOffline(ctx)
	if env, ok := r.Cached(offlineCtx, resolve.Key{Date: date}); ok &&
		(env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && len(env.Value.Rows) > 0 && env.Value.Date == date {
		return env.Value, true
	}
	env := r.Resolve(offlineCtx, resolve.Key{Date: date})
	if (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && len(env.Value.Rows) > 0 && env.Value.Date == date {
		return env.Value, true
	}
	return Snapshot{}, false
}
