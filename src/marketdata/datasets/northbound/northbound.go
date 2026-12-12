// Package northbound provides a resolve-native snapshot of northbound (陆股通) A-share holdings.
package northbound

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID       = "northbound.snapshot"
	Basis           = "陆股通（北向资金）个股持股占比：东财 RPT_MUTUAL_HOLDSTOCKNORTH_STA + RPT_MUTUAL_DEAL_HISTORY 实测北向交易日披露闸门（季末后第5个真实北向交易日可用，仅读 A_SHARES_RATIO，仅覆盖沪深）"
	SourceEastmoney = "eastmoney-northbound"

	// HKEX circular ce_HKSCC_NOM_217_2024: starting 2024-08-19, individual northbound holdings
	// switched from T+1 daily disclosure to quarterly disclosure on the 5th northbound trading day after quarter-end.
	quarterlyReformDate = "2024-08-19"
	minCompleteRows     = 1500
)

type Row struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	HoldDate        string   `json:"hold_date"`
	NorthboundRatio *float64 `json:"northbound_ratio,omitempty"` // 占 A 股总股本比例（%，严格取 A_SHARES_RATIO）
	HoldShares      *float64 `json:"hold_shares,omitempty"`
	HoldMarketCap   *float64 `json:"hold_market_cap,omitempty"`
}

type Snapshot struct {
	AsOf           string   `json:"as_of"`
	HoldDate       string   `json:"hold_date"`                // 实际最新披露统计日（如 2026-09-30）
	AvailableDate  string   `json:"available_date,omitempty"` // 由 RPT_MUTUAL_DEAL_HISTORY 实测第5个北向交易日确定的公开可用日
	Complete       bool     `json:"complete,omitempty"`       // 与 Spec().Validate 完整阈值一致（全分页校验通过且 >=1500 只）
	Rows           []Row    `json:"rows"`
	Provider       string   `json:"provider,omitempty"`
	CoveredMarkets []string `json:"covered_markets,omitempty"` // sh / sz（北交所不在沪深股通覆盖范围内）
}

// CoversMarket reports whether this northbound snapshot covers the stock's exchange.
func (s Snapshot) CoversMarket(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) < 2 {
		return false
	}
	mkt := code[:2]
	if len(s.CoveredMarkets) == 0 {
		return mkt == "sh" || mkt == "sz"
	}
	return slices.Contains(s.CoveredMarkets, mkt)
}

func Spec() resolve.DatasetSpec[Snapshot] {
	return resolve.DatasetSpec[Snapshot]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: 30 * time.Minute,
		LiveTTL:       func(resolve.Phase) time.Duration { return 12 * time.Hour },
		Budget:        45 * time.Second,
		Validate: func(req resolve.Request, v Snapshot) resolve.Verdict {
			usable := v.AsOf == req.Key.Date &&
				v.HoldDate != "" &&
				v.AvailableDate != "" &&
				v.HoldDate < v.AvailableDate &&
				v.AvailableDate <= req.Key.Date &&
				len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && v.Complete && len(v.Rows) >= minCompleteRows}
		},
		Empty: func(req resolve.Request) Snapshot {
			return Snapshot{AsOf: req.Key.Date, Rows: []Row{}, CoveredMarkets: []string{"sh", "sz"}}
		},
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

func AsOf(ctx context.Context, date string) (Snapshot, resolve.Envelope[Snapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// LatestStored returns the newest stored snapshot whose recorded AvailableDate <= evalDate without network traffic.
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
	for _, d := range dates {
		env, ok := stored[d]
		if !ok || (env.Status != contract.StatusOK && env.Status != contract.StatusPartial) || len(env.Value.Rows) == 0 {
			continue
		}
		if env.Value.HoldDate != "" && env.Value.AvailableDate != "" &&
			env.Value.HoldDate < env.Value.AvailableDate && env.Value.AvailableDate <= target {
			snap := env.Value
			// 与 Spec().Validate 保持一致：仅 StatusOK 且达到完整行数才允许缺席推零
			snap.Complete = env.Status == contract.StatusOK && snap.Complete && len(snap.Rows) >= minCompleteRows
			return snap, true
		}
	}
	return Snapshot{}, false
}
