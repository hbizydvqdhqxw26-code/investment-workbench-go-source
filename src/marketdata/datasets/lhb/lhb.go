// Package lhb resolves the daily dragon-tiger list through shared data sources.
package lhb

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID       = "lhb.daily"
	Basis           = "每日全市场龙虎榜上榜明细：东财数据中心全市场日榜为主源（同股同日多原因合并去重，金额取成交额最大行），深交所官方竞价公开信息为备源+code-v2"
	SourceEastmoney = "eastmoney-lhb"
	SourceSZSE      = "szse-lhb"
)

type Row struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	TradeDate string   `json:"trade_date"`
	Reason    string   `json:"reason,omitempty"`
	NetBuy    *float64 `json:"net_buy,omitempty"`    // yuan
	BuyAmt    *float64 `json:"buy_amt,omitempty"`    // yuan
	SellAmt   *float64 `json:"sell_amt,omitempty"`   // yuan
	DealAmt   *float64 `json:"deal_amt,omitempty"`   // yuan
	DealRatio *float64 `json:"deal_ratio,omitempty"` // percent
	NetRatio  *float64 `json:"net_ratio,omitempty"`  // percent
}

type DailySnapshot struct {
	Seats          []models.LhbSeatDetailData `json:"seats,omitempty"`
	Date           string                     `json:"date"`
	Rows           []Row                      `json:"rows"`
	Provider       string                     `json:"provider,omitempty"`
	CoveredMarkets []string                   `json:"covered_markets,omitempty"` // sh / sz / bj
}

// CoversMarket 判断该龙虎榜快照是否覆盖 code 所在交易所（如 sh600519 -> sh）。
func (s DailySnapshot) CoversMarket(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) < 2 {
		return false
	}
	mkt := code[:2]
	if len(s.CoveredMarkets) == 0 {
		return s.Provider == SourceEastmoney
	}
	return slices.Contains(s.CoveredMarkets, mkt)
}

// CoversAllMarkets 判断快照是否同时覆盖沪深京全市场（备源仅深交所时返回 false，禁止按全市场定稿）。
func (s DailySnapshot) CoversAllMarkets() bool {
	if len(s.CoveredMarkets) == 0 {
		return s.Provider == SourceEastmoney
	}
	return slices.Contains(s.CoveredMarkets, "sh") &&
		slices.Contains(s.CoveredMarkets, "sz") &&
		slices.Contains(s.CoveredMarkets, "bj")
}

func Spec() resolve.DatasetSpec[DailySnapshot] {
	return resolve.DatasetSpec[DailySnapshot]{
		ID: DatasetID, Basis: Basis, FinalizeAfter: 2 * time.Hour,
		LiveTTL: func(resolve.Phase) time.Duration { return 10 * time.Minute },
		Budget:  25 * time.Second, Lead: 12 * time.Second,
		Validate: func(req resolve.Request, v DailySnapshot) resolve.Verdict {
			usable := v.Date == req.Key.Date && len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && v.CoversAllMarkets()}
		},
		Empty: func(req resolve.Request) DailySnapshot { return DailySnapshot{Date: req.Key.Date, Rows: []Row{}} },
	}
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[DailySnapshot]
)

func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[DailySnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace,
		eastmoneyProvider{get: get, clock: clock}, szseProvider{get: get, clock: clock}, storedCodeProvider{store: sources.Cache().Store})
}

func defaultResolver() *resolve.Resolver[DailySnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil, 0)
	}
	return current
}

// Use replaces the resolver and returns a restore function for tests.
func Use(r *resolve.Resolver[DailySnapshot]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

func Daily(ctx context.Context, date string) (DailySnapshot, resolve.Envelope[DailySnapshot]) {
	if resolve.Offline(ctx) {
		r := NewResolver(resolve.SystemClock(), nil, 0)
		var env resolve.Envelope[DailySnapshot]
		if date == "" {
			env, _ = r.LatestStored(ctx, resolve.Key{})
		} else {
			rows, _ := r.Stored(ctx, []string{date})
			env = rows[date]
			if !env.HasValue() {
				env, _ = r.Cached(ctx, resolve.Key{Date: date})
			}
		}
		if !env.HasValue() {
			env.Status = contract.StatusUnavailable
		}
		return env.Value, env
	}
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// SettledOn reads a finalized day locally, without network or backfill.
func SettledOn(ctx context.Context, date string) (DailySnapshot, bool) {
	env, ok := defaultResolver().Cached(resolve.WithOffline(ctx), resolve.Key{Date: date})
	return env.Value, ok && env.Layer == resolve.LayerFrozen && env.Status == contract.StatusOK
}
