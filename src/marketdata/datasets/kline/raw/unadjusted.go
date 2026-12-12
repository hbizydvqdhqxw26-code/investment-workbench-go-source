package raw

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 已收盘不复权日线（CLI / MCP 共用）：TickFlow klines/batch（有 Key 走付费端点，否则 free-api 零 Key）
// → 腾讯 fqkline/get 不复权 day 分支（沪深，缺成交额）。价格为实际成交价，不做任何复权换算。
// 个股不填昨收：除权除息日交易所昨收参考价不等于上一根收盘价；指数没有除权，由相邻交易日收盘推出昨收。

// tencentMaxCount 腾讯不复权分支单次窗口 ≤ market.TencentDailyMaxDays 个自然日；按 1.5 倍自然日 + 15 天节假日余量折算。
const tencentMaxCount = (market.TencentDailyMaxDays - tencentSpareDays) * 2 / 3

const tencentSpareDays = 15

type (
	tickFlowDailyFetch func(ctx context.Context, code string, lastDay time.Time, count int) ([]market.DailyRawBar, error)
	tencentDailyFetch  func(ctx context.Context, code string, start, end time.Time) ([]market.TencentDailyBar, error)
)

var (
	unadjustedMu sync.Mutex
	unadjusted   *resolve.Resolver[Series]
)

// NewUnadjustedResolver 组装唯一的已收盘不复权日线源链。
func NewUnadjustedResolver(clock resolve.Clock, stores ...resolve.Store) *resolve.Resolver[Series] {
	r := newUnadjustedResolver(clock, market.FetchTickFlowDailyRaw, market.TencentDailyRaw)
	r.Providers = append(r.Providers, dailyFuyaoProvider(clock),
		dailyTDXProvider(clock, SourceTDXIndex, contract.KindIndex, 4), dailyTDXProvider(clock, SourceTDXStock, contract.KindStock, 5))
	if len(stores) > 0 {
		r.Store = stores[0]
	}
	return r
}

func newUnadjustedResolver(clock resolve.Clock, tickFlow tickFlowDailyFetch, tencent tencentDailyFetch) *resolve.Resolver[Series] {
	return resolve.New(Spec(), clock, nil, 0,
		NewProvider(ProviderSpec{
			Name: SourceTickFlow, Priority: 1, Timeout: TickFlowTimeout,
			Supports: unadjustedOnly(SupportsTickFlow),
			Fetch: func(ctx context.Context, q Query, _ resolve.Request) (Series, error) {
				last, err := clock.ParseDay(q.ClosedDay)
				if err != nil {
					return Series{}, err
				}
				rows, err := tickFlow(ctx, q.Code, last, q.Asked)
				// An explicit empty reply can end a known source's history.
				if q.OnlySource == SourceTickFlow && errors.Is(err, market.ErrTickFlowNoDailyRows) {
					err = nil
				}
				if err != nil {
					return Series{}, err
				}
				result := unadjustedSeries(clock, q, SourceTickFlow, rawBars(rows))
				result.HistoryExhausted = len(rows) == 0
				return result, nil
			},
		}),
		NewProvider(ProviderSpec{
			Name: SourceTencent, Priority: 2, Timeout: TencentTimeout,
			Supports: unadjustedOnly(func(q Query, req resolve.Request) bool {
				return q.Asked <= tencentMaxCount && SupportsTencent(q, req)
			}),
			Fetch: func(ctx context.Context, q Query, _ resolve.Request) (Series, error) {
				last, err := clock.ParseDay(q.ClosedDay)
				if err != nil {
					return Series{}, err
				}
				rows, err := tencent(ctx, q.Code, last.AddDate(0, 0, -(q.Asked*3/2+tencentSpareDays)), last)
				if err != nil {
					return Series{}, err
				}
				rows = rows[max(0, len(rows)-q.Asked):]
				bars := make([]Bar, 0, len(rows))
				for _, row := range rows {
					bars = append(bars, rawBar(row.Date, row.Open, row.High, row.Low, row.Close, row.Volume, nil))
				}
				return unadjustedSeries(clock, q, SourceTencent, bars), nil
			},
		}),
	)
}

func rawBars(rows []market.DailyRawBar) []Bar {
	bars := make([]Bar, 0, len(rows))
	for _, row := range rows {
		bars = append(bars, rawBar(row.Date, row.Open, row.High, row.Low, row.Close, row.VolumeHands, row.AmountYuan))
	}
	return bars
}

func dailyFuyaoProvider(clock resolve.Clock) resolve.Provider[Series] {
	return NewProvider(ProviderSpec{
		Name: SourceFuyao, Priority: 3, Timeout: FuyaoTimeout,
		Supports: unadjustedOnly(SupportsFuyao(func() bool { return market.ProviderAPIKey(market.ProviderKeyFuyao) != "" })),
		Fetch: func(ctx context.Context, q Query, _ resolve.Request) (Series, error) {
			last, err := clock.ParseDay(q.ClosedDay)
			if err != nil {
				return Series{}, err
			}
			route := market.FuyaoStockDay
			if _, kind, _ := contract.ClassifyCode(q.Code); kind == contract.KindIndex || kind == contract.KindBoard {
				route = market.FuyaoIndexDay
			}
			first, _ := market.FuyaoDailyRange(route, q.Asked, last, clock.Now().In(market.TradingLocation))
			rows, err := market.FetchFuyaoDailyRaw(ctx, q.Code, first, last)
			if err != nil {
				return Series{}, err
			}
			rows = rows[max(0, len(rows)-q.Asked):]
			return unadjustedSeries(clock, q, SourceFuyao, rawBars(rows)), nil
		},
	})
}

func dailyTDXProvider(clock resolve.Clock, name string, want contract.CodeKind, priority int) resolve.Provider[Series] {
	return NewProvider(ProviderSpec{
		Name: name, Priority: priority, Timeout: TDXTimeout, RepairTimeout: RepairBudget,
		Supports: unadjustedOnly(func(q Query, _ resolve.Request) bool {
			_, kind, valid := contract.ClassifyCode(q.Code)
			return valid && kind == want && q.Repair
		}),
		Fetch: func(ctx context.Context, q Query, _ resolve.Request) (Series, error) {
			rows, last, err := market.ReadTDXArchiveDaily(ctx, q.Code, q.ClosedDay, q.Asked, clock.Now())
			if err != nil {
				return Series{}, err
			}
			result := unadjustedSeries(clock, q, name, rawBars(rows))
			result.HistoryExhausted = last
			return result, nil
		},
	})
}

func unadjustedOnly(supports func(Query, resolve.Request) bool) func(Query, resolve.Request) bool {
	return func(q Query, req resolve.Request) bool {
		return q.Adjust == "none" && q.ClosedDay != "" && supports(q, req)
	}
}

func rawBar(day string, open, high, low, close float64, volumeHands, amountYuan *float64) Bar {
	price := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	bar := Bar{Day: day, Open: price(open), High: price(high), Low: price(low), Close: price(close),
		RawOpen: price(open), RawHigh: price(high), RawLow: price(low), RawClose: price(close)}
	if volumeHands != nil {
		bar.Volume, bar.VolumeUnit = price(*volumeHands), "hands"
	}
	if amountYuan != nil {
		bar.Amount = price(*amountYuan)
	}
	return bar
}

// unadjustedSeries 只为指数补昨收：指数不停牌，同一来源相邻两根即相邻交易日；交易日历可用时再核一次。
func unadjustedSeries(clock resolve.Clock, q Query, source string, bars []Bar) Series {
	if _, kind, _ := contract.ClassifyCode(q.Code); kind == contract.KindIndex {
		for i := 1; i < len(bars); i++ {
			if prev, err := clock.PrevTradingDay(bars[i].Day); err != nil || prev == bars[i-1].Day {
				bars[i].PreClose = bars[i-1].Close
			}
		}
	}
	return Series{Code: q.Code, Source: source, Adjustment: "none", Bars: bars}
}

func defaultUnadjusted() *resolve.Resolver[Series] {
	unadjustedMu.Lock()
	defer unadjustedMu.Unlock()
	if unadjusted == nil {
		unadjusted = NewUnadjustedResolver(resolve.SystemClock())
	}
	return unadjusted
}

// UseUnadjusted 替换已收盘不复权日线解析器，返回还原函数。
func UseUnadjusted(r *resolve.Resolver[Series]) func() {
	unadjustedMu.Lock()
	old := unadjusted
	unadjusted = r
	unadjustedMu.Unlock()
	return func() {
		unadjustedMu.Lock()
		unadjusted = old
		unadjustedMu.Unlock()
	}
}

// ClosedUnadjusted 返回截至 lastDay（含，上海日期）最近 limit 根已收盘不复权日线，按日期升序。
// 指数多取一根用来推出窗口首根的昨收，返回前裁回 limit 根。
func ClosedUnadjusted(ctx context.Context, code, lastDay string, limit int) resolve.Envelope[Series] {
	return closedUnadjusted(ctx, code, lastDay, limit, "", false)
}

func closedUnadjusted(ctx context.Context, code, lastDay string, limit int, onlySource string, repair bool) resolve.Envelope[Series] {
	r := defaultUnadjusted()
	asked := limit
	if _, kind, _ := contract.ClassifyCode(code); kind == contract.KindIndex && limit < MaxCount {
		asked++
	}
	before := ""
	if last, err := r.Clock.ParseDay(lastDay); err == nil {
		before = last.AddDate(0, 0, 1).Format(resolve.DateLayout)
	}
	env := ResolveDay(ctx, r, Query{Code: code, Adjust: "none", Count: limit, Asked: asked,
		Before: before, ClosedDay: lastDay, UpperDay: lastDay, OnlySource: onlySource, Repair: repair}, lastDay)
	if bars := env.Value.Bars; len(bars) > limit {
		env.Value.Bars = bars[len(bars)-limit:]
	}
	return env
}
