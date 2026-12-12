// Package concepts provides a resolve-native daily snapshot of A-share stock concept tags.
package concepts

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
	DatasetID               = "concepts.daily"
	Basis                   = "全市场个股核心概念归属：东财 F10 核心题材 RPT_F10_CORETHEME_BOARDTYPE（IS_PRECISE=1，串行分页 pageSize=5000，按日定稿缓存）+code-v2"
	SourceEastmoney         = "eastmoney-concepts"
	minConceptsCompleteRows = 3000
)

type Row struct {
	Code     string   `json:"code"`
	Concepts []string `json:"concepts"`
}

type Snapshot struct {
	AsOf        string       `json:"as_of"`
	Complete    bool         `json:"complete,omitempty"`
	Rows        []Row        `json:"rows"`
	Boards      []BoardMeta  `json:"boards,omitempty"`
	Memberships []Membership `json:"memberships,omitempty"`
	Provider    string       `json:"provider,omitempty"`
}

func Spec() resolve.DatasetSpec[Snapshot] {
	return resolve.DatasetSpec[Snapshot]{
		SessionSnapshot: true,
		ID:              DatasetID,
		Basis:           Basis,
		FinalizeAfter:   30 * time.Minute,
		LiveTTL:         func(resolve.Phase) time.Duration { return 12 * time.Hour },
		Budget:          90 * time.Second,
		Validate: func(req resolve.Request, v Snapshot) resolve.Verdict {
			sameDay := v.AsOf == req.Key.Date
			return resolve.Verdict{Usable: sameDay && len(v.Rows) > 0, Complete: sameDay && v.Complete && len(v.Rows) >= minConceptsCompleteRows}
		},
		Empty: func(req resolve.Request) Snapshot { return Snapshot{AsOf: req.Key.Date, Rows: []Row{}} },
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
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, eastmoneyProvider{get: get, clock: clock})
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

func Latest(ctx context.Context) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{})
	return env.Value, env
}

// AsOf resolves the concepts snapshot strictly for evalDate (stored archive for past days, live fetch only on today).
func AsOf(ctx context.Context, evalDate string) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: evalDate})
	return env.Value, env
}

// LatestStored returns the newest complete finalized snapshot not later than evalDate (within 10 trading days) without network traffic.
func LatestStored(ctx context.Context, evalDate string) (Snapshot, bool) {
	r := defaultResolver()
	ctx = resolve.WithOffline(ctx)
	clk := r.Clock.ForContext(ctx)
	target := evalDate
	if target == "" {
		var err error
		if target, err = clk.LatestDay(); err != nil {
			return Snapshot{}, false
		}
	}
	dates, err := clk.TradingDaysBack(target, 10)
	if err != nil && len(dates) == 0 {
		dates = []string{target}
	}
	stored, _ := r.Stored(ctx, dates)
	for _, date := range dates {
		env, ok := stored[date]
		if !ok || (env.Status != contract.StatusOK && env.Status != contract.StatusPartial) || len(env.Value.Rows) == 0 {
			continue
		}
		if env.Value.AsOf == "" || env.Value.AsOf > target {
			continue
		}
		v := r.Spec.Validate(resolve.Request{Key: env.Key}, env.Value)
		if v.Usable && v.Complete {
			return env.Value, true
		}
	}
	return Snapshot{}, false
}
