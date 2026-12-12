// Package margin provides a resolve-native daily snapshot of A-share margin trading (两融).
package margin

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
	DatasetID       = "margin.daily"
	Basis           = "每日全市场融资融券明细：东财数据中心 RPTA_WEB_RZRQ_GGMX（按交易日串行分页，T日两融终值于T+1开市前披露，选股按可用日<=求值日防穿越）+code-v2"
	SourceEastmoney = "eastmoney-margin"
)

type Row struct {
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Date          string   `json:"date"`
	MarginBalance *float64 `json:"margin_balance,omitempty"` // 融资余额（元）
	MarginNetBuy  *float64 `json:"margin_net_buy,omitempty"` // 融资净买入（元）
	MarginBuy     *float64 `json:"margin_buy,omitempty"`     // 融资买入额（元）
	MarginRepay   *float64 `json:"margin_repay,omitempty"`   // 融资偿还额（元）
}

type DailySnapshot struct {
	Date          string `json:"date"`                     // 实际统计交易日 T
	AvailableDate string `json:"available_date,omitempty"` // 交易所公开披露可用日（T+1 交易日开市前）
	Rows          []Row  `json:"rows"`
	Provider      string `json:"provider,omitempty"`
}

// AvailableDateFor returns the first trading date on which statDate's official exchange margin
// statistics are publicly available (SZSE/SSE margin rules §5.1: disclosed before open on T+1).
// Uses the authoritative trading calendar (Fuyao -> SZSE -> holiday-cn) exclusively; returns "" when unavailable.
func AvailableDateFor(statDate string, clk resolve.Clock) string {
	if statDate == "" {
		return ""
	}
	if next, err := clk.AddTradingDays(statDate, 1); err == nil && next > statDate {
		return next
	}
	return ""
}

func Spec() resolve.DatasetSpec[DailySnapshot] {
	return resolve.DatasetSpec[DailySnapshot]{
		ID:            DatasetID,
		Basis:         Basis,
		FinalizeAfter: 18 * time.Hour, // T+1 早盘前交易所/东财方完成前一交易日两融终值发布
		LiveTTL:       func(resolve.Phase) time.Duration { return 30 * time.Minute },
		Budget:        45 * time.Second,
		Validate: func(req resolve.Request, v DailySnapshot) resolve.Verdict {
			usable := v.Date == req.Key.Date && len(v.Rows) > 0
			return resolve.Verdict{Usable: usable, Complete: usable && len(v.Rows) >= 1500}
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
	return resolve.New(Spec(), clock, sources.Cache().Store, pace, eastmoneyProvider{get: get, clock: clock})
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
	env := defaultResolver().Resolve(ctx, resolve.Key{Date: date})
	return env.Value, env
}

// SettledOn reads a locally finalized margin snapshot for date without network traffic.
func SettledOn(ctx context.Context, date string) (DailySnapshot, bool) {
	env, ok := defaultResolver().Cached(resolve.WithOffline(ctx), resolve.Key{Date: date})
	return env.Value, ok && env.Layer == resolve.LayerFrozen && env.Status == contract.StatusOK
}

// LatestForEval returns the latest margin snapshot whose official disclosure time is <= evalDate.
// Because exchange margin data for day T is only published before open on T+1, day T's own
// statistics are never returned when evaluating at cutoff T (prevents T+1 look-ahead bias).
func LatestForEval(ctx context.Context, evalDate string) (DailySnapshot, bool) {
	if evalDate == "" {
		return DailySnapshot{}, false
	}
	r := defaultResolver()
	clk := r.Clock.ForContext(ctx)
	prev, err := clk.PrevTradingDay(evalDate)
	if err != nil || prev == "" || prev >= evalDate {
		return DailySnapshot{}, false
	}
	dates := []string{prev}
	if prevs, err := clk.TradingDaysBack(prev, 3); err == nil && len(prevs) > 0 {
		dates = prevs
	}
	eligible := func(snap DailySnapshot) bool {
		if snap.Date == "" || snap.Date >= evalDate || len(snap.Rows) == 0 {
			return false
		}
		avail := snap.AvailableDate
		if avail == "" {
			avail = AvailableDateFor(snap.Date, clk)
		}
		return avail != "" && avail <= evalDate
	}
	for _, d := range dates {
		if d >= evalDate {
			continue
		}
		if resolve.Offline(ctx) {
			if snap, ok := SettledOn(ctx, d); ok && eligible(snap) {
				return snap, true
			}
			continue
		}
		snap, env := Daily(ctx, d)
		if (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && eligible(snap) {
			return snap, true
		}
		if cached, ok := SettledOn(ctx, d); ok && eligible(cached) {
			return cached, true
		}
	}
	return DailySnapshot{}, false
}
