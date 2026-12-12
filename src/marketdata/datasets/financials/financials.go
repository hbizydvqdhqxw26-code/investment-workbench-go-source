// Package financials provides a resolve-native market snapshot.
package financials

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
	DatasetID       = "financials.snapshot"
	Basis           = "全市场最新已披露财报快照：东财业绩报表 RPT_LICO_FN_CPD（ISNEW=1，串行分页，按日定稿缓存），附报告期与披露日+code-v2"
	SourceEastmoney = "eastmoney-yjbb"
)

// Row uses yuan for amounts and per-share values, and percent for ratios.
type Row struct {
	Code           string   `json:"code"`
	Name           string   `json:"name"`
	ReportDate     string   `json:"report_date,omitempty"`
	NoticeDate     string   `json:"notice_date,omitempty"`
	Quarter        string   `json:"quarter,omitempty"`
	Industry       string   `json:"industry,omitempty"`
	EPS            *float64 `json:"eps,omitempty"`
	DeductEPS      *float64 `json:"deduct_eps,omitempty"`
	BPS            *float64 `json:"bps,omitempty"`
	ROE            *float64 `json:"roe,omitempty"`
	Revenue        *float64 `json:"revenue,omitempty"`
	RevenueYoY     *float64 `json:"revenue_yoy,omitempty"`
	RevenueQoQ     *float64 `json:"revenue_qoq,omitempty"`
	NetProfit      *float64 `json:"net_profit,omitempty"`
	ProfitYoY      *float64 `json:"profit_yoy,omitempty"`
	ProfitQoQ      *float64 `json:"profit_qoq,omitempty"`
	GrossMargin    *float64 `json:"gross_margin,omitempty"`
	OpCashPerShare *float64 `json:"op_cash_per_share,omitempty"`
}
type MarketSnapshot struct {
	AsOf     string `json:"as_of"`
	Rows     []Row  `json:"rows"`
	Provider string `json:"provider,omitempty"`
}

func Spec() resolve.DatasetSpec[MarketSnapshot] {
	return resolve.DatasetSpec[MarketSnapshot]{
		ID: DatasetID, SessionSnapshot: true, Basis: Basis, FinalizeAfter: 30 * time.Minute,
		LiveTTL: func(resolve.Phase) time.Duration { return 6 * time.Hour },
		Budget:  125 * time.Second,
		Validate: func(req resolve.Request, v MarketSnapshot) resolve.Verdict {
			sameDay := v.AsOf == req.Key.Date
			valid := 0
			for _, row := range v.Rows {
				if row.Code != "" && (row.Revenue != nil || row.NetProfit != nil || row.ROE != nil) {
					valid++
				}
			}
			return resolve.Verdict{Usable: sameDay && len(v.Rows) > 0, Complete: sameDay && valid >= 3000}
		},
		Empty: func(req resolve.Request) MarketSnapshot { return MarketSnapshot{AsOf: req.Key.Date, Rows: []Row{}} },
	}
}

var (
	mu      sync.Mutex
	current *resolve.Resolver[MarketSnapshot]
)

func NewResolver(clock resolve.Clock, get Getter, pace time.Duration) *resolve.Resolver[MarketSnapshot] {
	if get == nil {
		get = market.SourceJSONGet
	}
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, eastmoneyProvider{get: get, clock: clock})
}

func defaultResolver() *resolve.Resolver[MarketSnapshot] {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil, 0)
	}
	return current
}

// Use replaces the resolver and returns a restore function for tests.
func Use(r *resolve.Resolver[MarketSnapshot]) func() {
	mu.Lock()
	old := current
	current = r
	mu.Unlock()
	return func() { mu.Lock(); current = old; mu.Unlock() }
}

func Latest(ctx context.Context) (MarketSnapshot, resolve.Envelope[MarketSnapshot]) {
	return AsOf(ctx, "")
}

// AsOf resolves an explicit session date, including the latest pre-open session.
func AsOf(ctx context.Context, date string) (MarketSnapshot, resolve.Envelope[MarketSnapshot]) {
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// LatestStored returns the newest complete finalized snapshot in ten trading days.
// Calendar lookup is also offline, so a local miss never causes network traffic.
func LatestStored(ctx context.Context) (MarketSnapshot, bool) {
	r := defaultResolver()
	ctx = resolve.WithOffline(ctx)
	clk := r.Clock.ForContext(ctx)
	latest, err := clk.LatestDay()
	if err != nil {
		return MarketSnapshot{}, false
	}
	dates, err := clk.TradingDaysBack(latest, 10)
	if err != nil && len(dates) == 0 {
		return MarketSnapshot{}, false
	}
	stored, _ := r.Stored(ctx, dates)
	for _, date := range dates {
		env, ok := stored[date]
		settlement, _ := clk.SettlementOf(date, r.Spec.FinalizeAfter)
		if !ok || settlement != resolve.Settled || env.Layer != resolve.LayerFrozen || env.Status != contract.StatusOK {
			continue
		}
		// Stored includes incomplete records too; verify the persisted finalization flag.
		record, found, readErr := r.Store.Get(ctx, env.Key)
		if readErr != nil || !found || !record.Finalized {
			continue
		}
		v := r.Spec.Validate(resolve.Request{Key: env.Key}, env.Value)
		if v.Usable && v.Complete {
			return env.Value, true
		}
	}
	return MarketSnapshot{}, false
}
