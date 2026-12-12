// Package moneyflow provides a resolve-native market snapshot.
package moneyflow

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"sync"
	"time"
)

const (
	DatasetID  = "moneyflow.sina"
	Basis      = "全市场个股资金流截面：新浪资金流接口 MoneyFlow.ssl_bkzj_ssggzj（零 Key，独立于东财风控面，比例统一换算为百分数 %）+code-v2"
	SourceSina = "sina-moneyflow"
)

// Row uses yuan for amounts and per-share values, and percent for ratios.
type Row struct {
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Amount     *float64 `json:"amount,omitempty"`
	NetAmount  *float64 `json:"net_amount,omitempty"`
	NetPct     *float64 `json:"net_pct,omitempty"`
	MainNet    *float64 `json:"main_net,omitempty"`
	MainNetPct *float64 `json:"main_net_pct,omitempty"`
	RetailNet  *float64 `json:"retail_net,omitempty"`
	RetailPct  *float64 `json:"retail_pct,omitempty"`
}
type MarketFlow struct {
	Date     string `json:"date"`
	Rows     []Row  `json:"rows"`
	Provider string `json:"provider,omitempty"`
}

func Spec() resolve.DatasetSpec[MarketFlow] {
	return resolve.DatasetSpec[MarketFlow]{
		SessionSnapshot: true,
		ID:              DatasetID, Basis: Basis, FinalizeAfter: 20 * time.Minute,
		LiveTTL: func(resolve.Phase) time.Duration { return 3 * time.Minute },
		Budget:  35 * time.Second,
		Validate: func(req resolve.Request, v MarketFlow) resolve.Verdict {
			sameDay := v.Date == req.Key.Date
			valid := 0
			for _, row := range v.Rows {
				if row.Code != "" && row.NetAmount != nil && row.MainNet != nil {
					valid++
				}
			}
			return resolve.Verdict{Usable: sameDay && len(v.Rows) > 0, Complete: sameDay && len(v.Rows) >= 500 && valid*5 >= len(v.Rows)*4}
		},
		Empty: func(req resolve.Request) MarketFlow { return MarketFlow{Date: req.Key.Date, Rows: []Row{}} },
	}
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[MarketFlow]
)

func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[MarketFlow] {
	if get == nil {
		get = market.SourceBytesGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, sinaProvider{get: get, clock: clock})
}

func defaultResolver() *resolve.Resolver[MarketFlow] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil, 0)
	}
	return current
}

// Use replaces the resolver and returns a restore function for tests.
func Use(r *resolve.Resolver[MarketFlow]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

func Get(ctx context.Context) (MarketFlow, resolve.Envelope[MarketFlow]) {
	return AsOf(ctx, "")
}

// AsOf resolves the requested session without substituting a different trading day.
func AsOf(ctx context.Context, date string) (MarketFlow, resolve.Envelope[MarketFlow]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// SettledOn reads a finalized day locally, without network or backfill.
func SettledOn(ctx context.Context, date string) (MarketFlow, bool) {
	env, ok := defaultResolver().Cached(resolve.WithOffline(ctx), resolve.Key{Date: date})
	return env.Value, ok && env.Layer == resolve.LayerFrozen && env.Status == contract.StatusOK
}
