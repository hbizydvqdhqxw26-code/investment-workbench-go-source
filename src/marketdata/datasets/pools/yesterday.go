package pools

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const liveQuoteMaxLagMinutes = 10

func (p thsProvider) previousZT(ctx context.Context, date string) ([]market.PoolStock, error) {
	get := sources.Cache().Getter("ths.pools", date, true, p.get, okResponseFor(date)) // 前一交易日已收盘：读本地，没有才在线取
	// Read the preceding official list directly. Resolving the previous
	// snapshot here would recursively request its own previous trading day.
	ymd := compact(date)
	rows, err := market.FetchTHSLimitUpRows(ctx, get, ymd) // ths_pool limit_up
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []market.PoolStock{}, nil
	}
	heights, _ := thsHeights(ctx, get, ymd)
	stocks := thsLimitStocks(rows, heights, 0)
	if !validPreviousZT(stocks) {
		return nil, fmt.Errorf("前一交易日 %s 的涨停名单含无效或重复证券代码", date)
	}
	return stocks, nil
}

func validPreviousZT(stocks []market.PoolStock) bool {
	seen := make(map[string]bool, len(stocks))
	for _, stock := range stocks {
		code, kind, ok := contract.ClassifyCode(stock.Code)
		if !ok || kind != contract.KindStock || seen[code] {
			return false
		}
		seen[code] = true
	}
	return true
}

type yesterdayQuote struct {
	name                              string
	price, previous, high, low, limit float64
	amount, turnover, floatMV         *float64
	volume                            *float64 // 当日成交量；明确为 0 = 没有成交（停牌）
}

func (p thsProvider) loadDayQuotes(ctx context.Context, req resolve.Request) (map[string]yesterdayQuote, bool, string, error) {
	source := SourceTHSTDX
	if req.Settlement == resolve.Live {
		source = SourceTHSLive
	}
	switch req.Settlement {
	case resolve.Settled:
		daily, err := p.fetchTDX(ctx, req.Key.Date) // tdx_daily_package
		if err != nil {
			return nil, false, source, err
		}
		quotes := make(map[string]yesterdayQuote, len(daily))
		for _, row := range daily {
			symbol, kind, ok := contract.ClassifyCode(row.Market + row.Code)
			if row.Date == req.Key.Date && ok && kind == contract.KindStock {
				volume := float64(row.Volume)
				quotes[symbol] = yesterdayQuote{name: row.Name, price: row.Close, previous: row.PrevClose,
					high: row.High, low: row.Low, amount: row.TradeAmount(), volume: &volume}
			}
		}
		return quotes, false, source, nil
	case resolve.Live:
		rows, stale, err := p.liveQuotes(ctx) // 全市场行情（与概览、榜单同一份）
		if err != nil {
			return nil, false, source, err
		}
		quotes := make(map[string]yesterdayQuote, len(rows))
		for _, row := range rows {
			if isLiveQuoteFresh(p.clock, row.AsOf, req.Key.Date) {
				quotes[row.Code] = liveYesterdayQuote(row)
			}
		}
		return quotes, stale, source, nil
	default:
		return nil, false, source, nil
	}
}

// isLiveQuoteFresh 检查盘中单股报价的 AsOf 是否为当日且未明显落后于当前交易分钟，
// 防止刷新成功包中夹带早盘旧价（如 10:30 仍回 09:45 封板价）参与现价补齐与晋级率计算。
func isLiveQuoteFresh(clock resolve.Clock, asOf, day string) bool {
	if !strings.HasPrefix(asOf, day) {
		return false
	}
	loc := clock.Location
	if loc == nil {
		loc = market.TradingLocation
	}
	parsed, err := time.ParseInLocation(time.DateTime, strings.TrimSpace(asOf), loc)
	if err != nil {
		return false
	}
	now := clock.Now().In(loc)
	if now.Format(time.DateOnly) != day {
		return true
	}
	session := market.TradingSessionBounds()
	tradingMinutes := func(minute int) int {
		morning := max(0, min(minute, session.MorningClose)-session.Open)
		afternoon := max(0, min(minute, session.Close)-session.AfternoonOpen)
		return morning + afternoon
	}
	lag := tradingMinutes(now.Hour()*60+now.Minute()) - tradingMinutes(parsed.Hour()*60+parsed.Minute())
	return lag <= liveQuoteMaxLagMinutes
}

// enrichPoolRowsFromQuotes 用同一份当日行情补齐同花顺三池缺失的数值列（成交额、现价、涨幅、振幅、换手、流通市值）。
// 仅在原字段为 nil 时填入，不覆盖同花顺已有值和真实 0。
func enrichPoolRowsFromQuotes(rows []market.PoolStock, quotes map[string]yesterdayQuote) {
	if len(rows) == 0 || len(quotes) == 0 {
		return
	}
	for i := range rows {
		code, _ := contract.NormalizeCode(rows[i].Code)
		q, found := quotes[code]
		if !found {
			continue
		}
		if rows[i].Price == nil && validQuotePrice(q.price) {
			v := q.price
			rows[i].Price = &v
		}
		if rows[i].ChangePct == nil && validQuotePrice(q.price) && validQuotePrice(q.previous) {
			pct := math.Round((q.price/q.previous-1)*10000) / 100
			rows[i].ChangePct = &pct
		}
		if rows[i].Amount == nil && q.amount != nil {
			v := *q.amount
			rows[i].Amount = &v
		}
		if rows[i].Turnover == nil && q.turnover != nil {
			v := *q.turnover
			rows[i].Turnover = &v
		}
		if rows[i].FloatMV == nil && q.floatMV != nil {
			v := *q.floatMV
			rows[i].FloatMV = &v
		}
		if rows[i].Amplitude == nil && validQuotePrice(q.previous) && q.high > 0 && q.low > 0 && q.high >= q.low {
			amp := math.Round((q.high-q.low)/q.previous*10000) / 100
			rows[i].Amplitude = &amp
		}
	}
}

func (p thsProvider) yesterdayPool(ctx context.Context, req resolve.Request, todayZT []market.PoolStock,
	quotes map[string]yesterdayQuote, source string, quotesErr error) ([]market.PoolStock, string, []string, error) {
	prevDate, err := p.clock.ForContext(ctx).PrevTradingDay(req.Key.Date)
	if err != nil {
		return nil, "", nil, err
	}
	stocks, err := p.previousZT(ctx, prevDate)
	if err != nil {
		return nil, "", nil, err
	}
	if source == "" {
		source = SourceTHSTDX
		if req.Settlement == resolve.Live {
			source = SourceTHSLive
		}
	}
	if len(stocks) == 0 {
		return []market.PoolStock{}, source, nil, nil
	}
	if quotesErr != nil {
		return nil, "", nil, quotesErr
	}
	return buildYesterdayPool(req.Key.Date, stocks, quotes, todayZT, req.Settlement == resolve.Settled, source)
}

func liveYesterdayQuote(row market.MarketSnapshotRow) yesterdayQuote {
	value := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	return yesterdayQuote{name: row.Name, price: value(row.Price), previous: value(row.PreClose),
		high: value(row.High), low: value(row.Low), limit: value(row.LimitUp),
		amount: row.Amount, turnover: row.Turnover, floatMV: row.FloatMV, volume: row.Volume}
}

// buildYesterdayPool 返回昨涨停池、实际来源、今天停牌（无成交）被排除的代码，以及无法核对的缺口。
// 停牌的口径：已收盘日不在当日盘后包里（盘后包只收有成交的证券），或成交量明确为 0。停牌股不进池、不算晋级率分母。
func buildYesterdayPool(date string, stocks []market.PoolStock, quotes map[string]yesterdayQuote, todayZT []market.PoolStock,
	settled bool, source string) ([]market.PoolStock, string, []string, error) {
	var unavailable, suspended []string
	promotedToday := make(map[string]bool, len(todayZT))
	for _, stock := range todayZT {
		promotedToday[stock.Code] = true
	}
	result := make([]market.PoolStock, 0, len(stocks))
	for _, stock := range stocks {
		yzt := market.PoolStock{Code: stock.Code, Name: stock.Name, PrevBoard: stock.BoardCount, FirstSeal: stock.FirstSeal}
		code, _ := contract.NormalizeCode(stock.Code)
		q, found := quotes[code]
		if (settled && !found) || (found && q.volume != nil && *q.volume == 0) {
			suspended = append(suspended, stock.Code)
			continue
		}
		if !found || !validQuotePrice(q.price) || !validQuotePrice(q.previous) {
			unavailable = append(unavailable, stock.Code)
		} else {
			yzt.Price, yzt.Amount, yzt.Turnover = &q.price, q.amount, q.turnover
			pct := math.Round((q.price/q.previous-1)*10000) / 100
			yzt.ChangePct = &pct
			if q.high > 0 && q.low > 0 && q.high >= q.low {
				amp := math.Round((q.high-q.low)/q.previous*10000) / 100
				yzt.Amplitude = &amp
			}
			if settled {
				// A complete same-day limit-up list proves promotion even if
				// corporate actions or exchange rules leave the limit price unknown.
				if todayZT != nil {
					promoted := promotedToday[stock.Code]
					yzt.Promoted = &promoted
					if q.name != "" {
						limit := market.LimitPriceFor(q.previous, stock.Code, q.name, date)
						if limit > 0 && (q.price >= limit-0.001) == promoted {
							yzt.LimitPrice = &limit
						}
					}
				}
			} else if validQuotePrice(q.limit) {
				yzt.LimitPrice = &q.limit
			}
			if _, known := market.PoolStockPromotion(yzt); !known {
				unavailable = append(unavailable, stock.Code)
			}
		}
		result = append(result, yzt)
	}
	if len(unavailable) > 0 {
		return result, source, suspended, fmt.Errorf("昨涨停 %d 只缺少可核对的今价、昨收或晋级依据：%s", len(unavailable), strings.Join(unavailable, "、"))
	}
	return result, source, suspended, nil
}

func validQuotePrice(v float64) bool { return v > 0 && !math.IsInf(v, 0) }
