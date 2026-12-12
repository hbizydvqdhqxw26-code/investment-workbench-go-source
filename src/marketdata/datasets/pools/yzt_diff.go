package pools

import (
	"context"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// YZTDiffReason 是两份昨涨停名单差异的原因，由当日 / 前一交易日盘后包（有成交才在包里）直接判定。
type YZTDiffReason string

const (
	YZTSuspendedToday YZTDiffReason = "suspended_today" // 今天无成交：本口径不计入，东财仍列出
	YZTResumedToday   YZTDiffReason = "resumed_today"   // 前一交易日无成交、今天复牌：东财按该股自己的上一交易日算
	YZTBeijing        YZTDiffReason = "beijing"         // 北交所：同花顺涨停名单不含
	YZTUnexplained    YZTDiffReason = "unexplained"     // 以上都不是：需要查来源
)

// YZTDiff 是只出现在一个来源里的一只昨涨停股。
type YZTDiff struct {
	Code   string        `json:"code"`
	Name   string        `json:"name,omitempty"`
	OnlyIn string        `json:"only_in"`
	Reason YZTDiffReason `json:"reason"`
}

// diffYZT 对比同花顺拼出的昨涨停（ours）与东财昨涨停名单（theirs）；today / prev 为当日、前一交易日有成交的代码（带市场前缀）。
func diffYZT(ours, theirs []market.PoolStock, today, prev map[string]bool) []YZTDiff {
	codes := func(list []market.PoolStock) map[string]market.PoolStock {
		m := make(map[string]market.PoolStock, len(list))
		for _, s := range list {
			m[s.Code] = s
		}
		return m
	}
	a, b := codes(ours), codes(theirs)
	var out []YZTDiff
	add := func(s market.PoolStock, onlyIn string) {
		symbol, _ := contract.NormalizeCode(s.Code)
		reason := YZTUnexplained
		switch {
		case strings.HasPrefix(symbol, "bj"):
			reason = YZTBeijing
		case !today[symbol]:
			reason = YZTSuspendedToday
		case !prev[symbol]:
			reason = YZTResumedToday
		}
		out = append(out, YZTDiff{Code: s.Code, Name: s.Name, OnlyIn: onlyIn, Reason: reason})
	}
	for code, s := range a {
		if _, ok := b[code]; !ok {
			add(s, SourceTHS)
		}
	}
	for code, s := range b {
		if _, ok := a[code]; !ok {
			add(s, SourceEastmoney)
		}
	}
	slices.SortFunc(out, func(x, y YZTDiff) int { return strings.Compare(x.OnlyIn+x.Code, y.OnlyIn+y.Code) })
	return out
}

// tradedSymbols 读某个已收盘交易日的盘后包（本地有就不联网），返回有成交的代码集合。
func tradedSymbols(ctx context.Context, day string) (map[string]bool, error) {
	rows, err := sources.TDXDay(ctx, day, true) // tdx_daily_package
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.Date == day && row.Volume > 0 {
			out[row.Market+row.Code] = true
		}
	}
	return out, nil
}

// probeYZTDiff 给已收盘日的同花顺结果附上与东财昨涨停名单的差异；任一份没有或不是已收盘日时不比。
func probeYZTDiff(ctx context.Context, r *resolve.Resolver[market.PoolSnapshot], req resolve.Request, res *ProbeResult, ours, theirs *market.PoolSnapshot) {
	if req.Settlement != resolve.Settled || ours == nil || theirs == nil || ours.YZT == nil || theirs.YZT == nil {
		return
	}
	prevDay, err := r.Clock.PrevTradingDay(req.Key.Date)
	if err != nil {
		res.YZTDiffError = err.Error()
		return
	}
	today, err := tradedSymbols(ctx, req.Key.Date)
	if err != nil {
		res.YZTDiffError = err.Error()
		return
	}
	prev, err := tradedSymbols(ctx, prevDay)
	if err != nil {
		res.YZTDiffError = err.Error()
		return
	}
	res.YZTDiff = diffYZT(ours.YZT, theirs.YZT, today, prev)
}
