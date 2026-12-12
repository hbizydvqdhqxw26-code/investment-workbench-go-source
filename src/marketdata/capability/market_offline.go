package capability

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// storedMarketTrend projects finalized minute facts with the request's local
// calendar. Both record validation and period comparisons use that calendar.
func storedMarketTrend(ctx context.Context, codes []string) market.MarketTrend {
	clock := resolve.OfflineSystemClock().ForContext(ctx)
	day := minute.SessionDay(clock)
	var out market.MarketTrend
	if day == "" {
		out.Error = "本地交易日历未覆盖分时日期"
		out.Amount.TodayIncomplete = out.Error
		return out
	}
	r := resolve.New(minute.Spec(clock), clock, sources.Cache().Store, 0)
	dates := []string{day}
	rows := make(map[string]resolve.Envelope[market.MinuteSeries])
	var providers, gaps []string
	for _, code := range append(slices.Clone(codes), market.ShanghaiCode, market.ShenzhenCompositeCode) {
		if _, loaded := rows[code]; loaded {
			continue
		}
		stored, _ := r.StoredSubject(ctx, code, dates)
		row := stored[day]
		switch row.Provider {
		case minute.SourceTencent:
			row.Provider = market.TrendProviderTencent
		case minute.SourceEastmoney:
			row.Provider = market.TrendProviderEastmoney
		case minute.SourceTickFlow:
			row.Provider = "TickFlow"
		}
		rows[code] = row
		out.FetchedAt = max(out.FetchedAt, row.FetchedAt)
		if row.Provider != "" && !slices.Contains(providers, row.Provider) {
			providers = append(providers, row.Provider)
		}
	}
	previous, _ := clock.PrevTradingDay(day)
	earlier, _ := clock.PrevTradingDay(previous)
	for _, code := range codes {
		row := rows[code]
		trend, err := market.IndexTrendFrom(row.Value, row.Provider)
		if err != nil {
			gaps = append(gaps, market.IndexName(code)+"本地分时未取到")
			continue
		}
		if trend.PrevDate != previous {
			trend.PrevDate, trend.PrevAtNowTime = "", ""
			trend.PrevAtNow, trend.PrevChangePctAtNow = nil, nil
		} else if !slices.Contains(row.Value.Days(), earlier) {
			trend.PrevChangePctAtNow = nil
		}
		out.Indices = append(out.Indices, trend)
		last := trend.Points[len(trend.Points)-1].Time
		at, _ := contract.NormalizeAsOf(last+":00", day, "")
		out.AsOf = max(out.AsOf, at)
	}
	sh, sz := rows[market.ShanghaiCode], rows[market.ShenzhenCompositeCode]
	provider := sh.Provider
	if sz.Provider != sh.Provider {
		provider += "、" + sz.Provider
	}
	amount, err := market.TwoMarketAmountTrend(sh.Value, sz.Value, provider)
	if err != nil && !errors.Is(err, market.ErrTrendPreviousIncomplete) {
		amount.TodayIncomplete = err.Error()
	}
	for _, row := range []resolve.Envelope[market.MinuteSeries]{sh, sz} {
		for _, issue := range row.Issues {
			if issue.Code == "minute_incomplete" {
				amount.TodayIncomplete = issue.Detail
			}
		}
	}
	if amount.PrevDate != "" && amount.PrevDate != previous {
		amount.PrevDate, amount.Prev = "", nil
		amount.PrevTotal, amount.PrevAtNow, amount.DiffPct = 0, 0, 0
		gaps = append(gaps, market.ErrTrendPreviousIncomplete.Error())
	}
	if amount.TodayIncomplete != "" {
		gaps = append(gaps, "两市成交额 "+amount.TodayIncomplete)
	}
	at, _ := contract.NormalizeAsOf(amount.LastTime+":00", amount.TodayDate, "")
	out.AsOf = max(out.AsOf, at)
	out.Error, out.Provider = strings.Join(gaps, "；"), strings.Join(providers, "、")
	out.Amount = amount
	return out
}
