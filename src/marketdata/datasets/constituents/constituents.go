// Package constituents provides a resolve-native daily snapshot of major A-share index constituents.
package constituents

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
	DatasetID      = "constituents.daily"
	Basis          = "五大宽基指数成分股归属（沪深300/中证500/中证1000/科创50/创业板指）：中证官网官方 .xls + 国证官网官方 .xlsx（零Key，按日定稿缓存）+code-v2"
	SourceOfficial = "official-index-constituents"
)

// IndexDef describes one tracked benchmark index.
type IndexDef struct {
	Code     string // 6位指数代码
	Label    string // 选股器标准枚举标签
	Provider string // csi | cni
	MinCount int    // 完整性下限
}

// TrackedIndexes matches screener catalog index_tags enum options.
var TrackedIndexes = []IndexDef{
	{Code: "000300", Label: "沪深300", Provider: "csi", MinCount: 280},
	{Code: "000905", Label: "中证500", Provider: "csi", MinCount: 480},
	{Code: "000852", Label: "中证1000", Provider: "csi", MinCount: 950},
	{Code: "000688", Label: "科创50", Provider: "csi", MinCount: 45},
	{Code: "399006", Label: "创业板指", Provider: "cni", MinCount: 95},
}

type Row struct {
	Code    string   `json:"code"`
	Indexes []string `json:"indexes"` // 如 ["沪深300", "创业板指"]
}

type Snapshot struct {
	AsOf           string         `json:"as_of"`
	Rows           []Row          `json:"rows"`
	IndexCounts    map[string]int `json:"index_counts,omitempty"`
	Provider       string         `json:"provider,omitempty"`
	CoveredIndexes []string       `json:"covered_indexes,omitempty"`
}

func Spec() resolve.DatasetSpec[Snapshot] {
	return resolve.DatasetSpec[Snapshot]{
		SessionSnapshot: true,
		ID:              DatasetID,
		Basis:           Basis,
		FinalizeAfter:   30 * time.Minute,
		LiveTTL:         func(resolve.Phase) time.Duration { return 12 * time.Hour },
		Budget:          45 * time.Second,
		Validate: func(req resolve.Request, v Snapshot) resolve.Verdict {
			sameDay := v.AsOf == req.Key.Date
			usable := sameDay && len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && len(v.CoveredIndexes) >= len(TrackedIndexes)}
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
		get = market.SourceBytesGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, officialProvider{get: get, clock: clock})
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

// AsOf resolves the constituents snapshot strictly for evalDate (stored archive for past days, live fetch only on today).
func AsOf(ctx context.Context, evalDate string) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: evalDate})
	return env.Value, env
}

// LatestStored returns the newest stored snapshot not later than evalDate (within 15 trading days) without network traffic.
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
	dates, err := clk.TradingDaysBack(target, 15)
	if err != nil && len(dates) == 0 {
		dates = []string{target}
	}
	stored, _ := r.Stored(ctx, dates)
	var partialFallback *Snapshot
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
		if v.Usable && partialFallback == nil {
			cp := env.Value
			partialFallback = &cp
		}
	}
	if partialFallback != nil {
		return *partialFallback, true
	}
	return Snapshot{}, false
}
