// Package index 声明沪深两市口径所需的两个指数日线。
package index

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	DatasetID = "index.daily"
	Basis     = "不复权指数日线；涨跌幅 = (收盘 / 昨收 − 1) × 100%；两市成交额 = 上证指数 sh000001 + 深证综指 sz399106（元）"

	ShanghaiSymbol      = "sh000001"
	ShenzhenSymbol      = "sz399106"
	DefaultHistoryDepth = 260

	tdxPace = 2 * time.Second
)

type IndexDay struct {
	Date        string   `json:"date"`
	Symbol      string   `json:"symbol"`
	Open        float64  `json:"open,omitempty"`
	High        float64  `json:"high,omitempty"`
	Low         float64  `json:"low,omitempty"`
	Close       float64  `json:"close"`
	PrevClose   float64  `json:"prev_close,omitempty"`
	AmountYuan  float64  `json:"amount_yuan,omitempty"`
	VolumeHands *float64 `json:"volume_hands,omitempty"`
}

func Spec() resolve.DatasetSpec[IndexDay] {
	return resolve.DatasetSpec[IndexDay]{
		ID: DatasetID, Basis: Basis,
		FinalizeAfter: 10 * time.Minute,
		Budget:        20 * time.Second,
		Lead:          2 * time.Second,
		Validate:      validate,
		Empty: func(req resolve.Request) IndexDay {
			return IndexDay{Date: req.Key.Date, Symbol: req.Key.Subject}
		},
	}
}

func supportedSymbol(symbol string) bool { return symbol == ShanghaiSymbol || symbol == ShenzhenSymbol }

func nonnegative(n float64) bool { return n >= 0 && !math.IsInf(n, 0) }

func complete(row IndexDay) bool { return hasPct(row) && hasAmount(row) }

func hasPct(row IndexDay) bool    { return row.Close > 0 && row.PrevClose > 0 }
func hasAmount(row IndexDay) bool { return row.AmountYuan > 0 }

func validate(req resolve.Request, row IndexDay) resolve.Verdict {
	if !supportedSymbol(req.Key.Subject) || row.Symbol != req.Key.Subject || row.Date != req.Key.Date ||
		row.Close <= 0 || !nonnegative(row.Close) || !nonnegative(row.PrevClose) ||
		!nonnegative(row.AmountYuan) || !nonnegative(row.Open) || !nonnegative(row.High) || !nonnegative(row.Low) {
		return resolve.Verdict{Issues: []contract.Issue{{
			Code: "invalid_index_day", Severity: contract.SeverityError, Detail: "指数日线主体、日期或数值无效",
		}}}
	}
	result := resolve.Verdict{Usable: true, Complete: complete(row)}
	if row.PrevClose == 0 {
		result.Issues = append(result.Issues, contract.Issue{
			Code: "index_prev_close_missing", Severity: contract.SeverityWarn, Detail: "指数昨收缺失",
		})
	}
	if row.AmountYuan == 0 {
		result.Issues = append(result.Issues, contract.Issue{
			Code: "index_amount_missing", Severity: contract.SeverityWarn, Detail: "指数成交额缺失",
		})
	}
	return result
}

var (
	mu         sync.Mutex
	current    *resolve.Resolver[IndexDay]
	background bool
)

// NewResolver 使用给定时钟与库组装指数日线来源。Store 里存的是逐日的原始日线（事实），取全了就不再变；
// 只有收盘价的一份（腾讯）不算取全，下次读到会换来源再取。
func NewResolver(clock resolve.Clock, store resolve.Store) *resolve.Resolver[IndexDay] {
	return resolve.New(Spec(), clock, store, tdxPace,
		&fuyaoProvider{
			clock: clock,
			key:   func() string { return market.ProviderAPIKey(market.ProviderKeyFuyao) },
			fetch: cachedFuyao(func(ctx context.Context, key, subject string, first, last time.Time) ([]byte, error) {
				return market.FetchFuyaoIndexDailyRaw(ctx, nil, "", key, subject, first, last)
			}),
		},
		tdxProvider{clock: clock, fetch: func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
			return sources.TDXDay(ctx, day, true) // 与广度、四池共用同一天的盘后包缓存
		}},
		tencentProvider{clock: clock, fetch: market.TencentDailyRaw},
	)
}

func defaultResolver() (*resolve.Resolver[IndexDay], bool) {
	mu.Lock()
	defer mu.Unlock()
	if current == nil {
		current = NewResolver(resolve.SystemClock(), nil)
	}
	return current, background
}

// ConfigureStore 指定定稿库；只有桌面等可写调用方开启历史补数。
func ConfigureStore(store resolve.Store, writable ...bool) func() {
	return setResolver(NewResolver(resolve.SystemClock(), store), len(writable) > 0 && writable[0])
}

// Use 替换当前解析器，返回还原函数。
func Use(r *resolve.Resolver[IndexDay]) func() { return setResolver(r, true) }

func setResolver(r *resolve.Resolver[IndexDay], backfill bool) func() {
	mu.Lock()
	old, oldBackground := current, background
	current, background = r, backfill && r.Store != nil
	mu.Unlock()
	return func() {
		mu.Lock()
		current, background = old, oldBackground
		mu.Unlock()
	}
}

// StoredDays reads already finalized index rows without queuing backfill.
func StoredDays(ctx context.Context, symbol string, dates []string) map[string]resolve.Envelope[IndexDay] {
	if !supportedSymbol(symbol) || len(dates) == 0 {
		return nil
	}
	r, _ := defaultResolver()
	rows, _ := r.StoredSubject(ctx, symbol, dates)
	return rows
}

// PctHistory 读取截至 endDay 的指数日涨跌幅。准备模式同步补齐，离线模式允许用本地输入重算。
func PctHistory(ctx context.Context, symbol, endDay string, n int) ([]market.DatedValue, string) {
	if !supportedSymbol(symbol) {
		return nil, "不支持的指数代码"
	}
	r, fill := defaultResolver()
	fill = fill && !resolve.Offline(ctx) && !resolve.Preparing(ctx)
	dates, err := settledDates(ctx, r, endDay, n)
	if err != nil && len(dates) == 0 {
		return nil, err.Error()
	}
	values := stored(ctx, r, symbol, dates, hasPct)
	var gaps []resolve.Key
	out := make([]market.DatedValue, 0, len(values))
	for _, day := range dates {
		if row, ok := values[day]; ok {
			out = append(out, market.DatedValue{Date: day, Value: (row.Close/row.PrevClose - 1) * 100})
		} else if fill {
			gaps = append(gaps, recordKey(symbol, day))
		}
	}
	r.Backfill.Enqueue(gaps...)
	slices.Reverse(out)
	return out, historyNote("指数日线", len(out), n, fill)
}

// TwoMarketAmount 只有同日两边均有定稿成交额时才输出合计。
func TwoMarketAmount(ctx context.Context, endDay string, n int) ([]market.DatedValue, string) {
	r, fill := defaultResolver()
	fill = fill && !resolve.Offline(ctx) && !resolve.Preparing(ctx)
	dates, err := settledDates(ctx, r, endDay, n)
	if err != nil && len(dates) == 0 {
		return nil, err.Error()
	}
	sh := stored(ctx, r, ShanghaiSymbol, dates, hasAmount)
	sz := stored(ctx, r, ShenzhenSymbol, dates, hasAmount)
	var gaps []resolve.Key
	out := make([]market.DatedValue, 0, min(len(sh), len(sz)))
	for _, day := range dates {
		a, aOK := sh[day]
		b, bOK := sz[day]
		if aOK && bOK {
			out = append(out, market.DatedValue{Date: day, Value: a.AmountYuan + b.AmountYuan})
		} else if fill {
			// 同一天的两个指数相邻入队，共用通达信盘后包。
			if !aOK {
				gaps = append(gaps, recordKey(ShanghaiSymbol, day))
			}
			if !bOK {
				gaps = append(gaps, recordKey(ShenzhenSymbol, day))
			}
		}
	}
	r.Backfill.Enqueue(gaps...)
	slices.Reverse(out)
	return out, historyNote("两市成交额历史", len(out), n, fill)
}

func recordKey(symbol, date string) resolve.Key {
	return resolve.Key{Dataset: DatasetID, Subject: symbol, Date: date}
}

func settledDates(ctx context.Context, r *resolve.Resolver[IndexDay], endDay string, n int) ([]string, error) {
	clock := r.Clock.ForContext(ctx)
	if n <= 0 {
		return nil, nil
	}
	if endDay == "" {
		var err error
		if endDay, err = clock.LatestDay(); err != nil {
			return nil, err
		}
	}
	// 盘中不包含尚未定稿的当天，让历史窗口仍能容纳 n 个交易日。
	switch state, _ := clock.SettlementOf(endDay, r.Spec.FinalizeAfter); state {
	case resolve.Live, resolve.BeforeOpen:
		prev, err := clock.PrevTradingDay(endDay)
		if err != nil {
			return nil, err
		}
		endDay = prev
	case resolve.FutureDay:
		return nil, fmt.Errorf("指数历史截止日期无效或晚于今天：%s", endDay)
	}
	return clock.TradingDaysBack(endDay, n)
}

// stored 读已存日线，只留 need 用得上的行：每个公式只检查自己用到的格子（涨跌幅不需要成交额）。
func stored(ctx context.Context, r *resolve.Resolver[IndexDay], symbol string, dates []string, need func(IndexDay) bool) map[string]IndexDay {
	items, _ := r.StoredSubject(ctx, symbol, dates)
	rows := make(map[string]IndexDay, len(items))
	for day, item := range items {
		if (item.Status == contract.StatusOK || item.Status == contract.StatusPartial) && need(item.Value) {
			rows[day] = item.Value
		}
	}
	if resolve.Preparing(ctx) || resolve.Offline(ctx) {
		for _, day := range dates {
			if _, ok := rows[day]; ok || ctx.Err() != nil {
				continue
			}
			key := recordKey(symbol, day)
			item, ok := r.Cached(ctx, key)
			if (!ok || !need(item.Value)) && resolve.Preparing(ctx) {
				item = r.Resolve(ctx, key)
				ok = item.Status == contract.StatusOK || item.Status == contract.StatusPartial
			}
			if ok && need(item.Value) {
				rows[day] = item.Value
			}
		}
	}
	return rows
}

func historyNote(label string, have, want int, fill bool) string {
	if have < want && !fill {
		return fmt.Sprintf("%s %d/%d 个交易日", label, have, want)
	}
	if have < want {
		return fmt.Sprintf("%s %d/%d 个交易日，缺口已加入后台补数", label, have, want)
	}
	return ""
}
