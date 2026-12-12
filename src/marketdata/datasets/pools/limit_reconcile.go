package pools

import (
	"context"
	"fmt"
	"slices"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// ListLookback 对账时连板链往前多看的交易日数：链在这之内断开，连板数就是已知的。
const ListLookback = 40

// ListDiff 一天的计算名单与同花顺三池逐池对账。成员差异与连板数差异都为空才算一致。
type ListDiff struct {
	Date         string              `json:"date"`
	Computed     map[string]int      `json:"computed"` // zt / zb / dt 家数
	THS          map[string]int      `json:"ths"`
	OnlyComputed map[string][]string `json:"only_computed,omitempty"` // 池 → 只在计算名单里的代码
	OnlyTHS      map[string][]string `json:"only_ths,omitempty"`
	BoardDiff    []BoardDiff         `json:"board_diff,omitempty"`
	BoardUnknown []string            `json:"board_unknown,omitempty"` // 计算名单里连板链触底、连板数未知的涨停股
	Unknown      []string            `json:"unknown,omitempty"`       // 前收盘缺失、判不了的股票
	Error        string              `json:"error,omitempty"`
}

// BoardDiff 同一只涨停股两边连板数不同。
type BoardDiff struct {
	Code     string `json:"code"`
	Computed int    `json:"computed"`
	THS      *int   `json:"ths"`
}

// Matches 成员和已知连板数都一致，且两边都取到了。
func (d ListDiff) Matches() bool {
	return d.Error == "" && len(d.OnlyComputed) == 0 && len(d.OnlyTHS) == 0 && len(d.BoardDiff) == 0
}

// ReconcileLists 以 end 为终点、往前 days 个交易日，逐日对比盘后包算出的名单与同花顺三池。
// 盘后包与同花顺原始返回都经本地缓存，已有的不再联网。只读核对，不写四池结果。
func ReconcileLists(ctx context.Context, end string, days int) ([]ListDiff, error) {
	r := defaultResolver()
	var ths thsProvider
	for _, p := range r.Providers {
		if t, ok := p.(thsProvider); ok {
			ths = t
		}
	}
	if ths.get == nil {
		return nil, fmt.Errorf("没有同花顺四池来源")
	}
	clock := r.Clock.ForContext(ctx)
	if settlement, _ := clock.SettlementOf(end, r.Spec.FinalizeAfter); settlement != resolve.Settled {
		return nil, fmt.Errorf("%s 还没定稿（盘后包 %s 后才齐），请对账更早的交易日", end, r.Spec.FinalizeAfter)
	}
	dates, err := clock.TradingDaysBack(end, days+ListLookback)
	if err != nil {
		return nil, err
	}
	slices.Reverse(dates)
	fetchTHS := func(ctx context.Context, day string) (market.PoolSnapshot, error) {
		req := resolve.Request{Key: resolve.Key{Dataset: DatasetID, Date: day}, Settlement: resolve.Settled, Age: clock.TradingAge(day)}
		snap, have, _ := thsLists(ctx, cachedGet("ths.pools", req, ths.get), compact(day))
		if len(have) < 3 {
			return snap, fmt.Errorf("同花顺三池未取齐：%v", snap.Errors)
		}
		return snap, nil
	}
	fetchTDX := func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return sources.TDXDay(ctx, day, true)
	}
	return reconcileLists(ctx, dates, days, fetchTDX, fetchTHS)
}

// reconcileLists dates 为升序连续交易日，只对最后 days 天对账，之前的只用来接连板链。
// 中间缺一份盘后包，链就从下一天重新开始（之前的连板数记为未知），不跨缺口续链。
func reconcileLists(ctx context.Context, dates []string, days int,
	fetchTDX func(context.Context, string) ([]market.TDXDailyRow, error),
	fetchTHS func(context.Context, string) (market.PoolSnapshot, error)) ([]ListDiff, error) {
	start := max(0, len(dates)-days)
	var segment []PackageDay
	computed := map[string]ListDay{}
	packageErr := map[string]string{}
	flush := func() {
		for _, l := range LimitLists(segment) {
			computed[l.Date] = l
		}
		segment = nil
	}
	for _, day := range dates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := fetchTDX(ctx, day)
		if err != nil || len(rows) == 0 {
			flush()
			packageErr[day] = fmt.Sprintf("盘后包不可用：%v", err)
			continue
		}
		segment = append(segment, PackageDay{Date: day, Rows: rows})
	}
	flush()
	out := make([]ListDiff, 0, len(dates)-start)
	for _, day := range dates[start:] {
		if msg, bad := packageErr[day]; bad {
			out = append(out, ListDiff{Date: day, Error: msg})
			continue
		}
		snap, err := fetchTHS(ctx, day)
		if err != nil {
			out = append(out, ListDiff{Date: day, Error: err.Error()})
			continue
		}
		out = append(out, compareList(computed[day], snap))
	}
	return out, nil
}

func compareList(c ListDay, ths market.PoolSnapshot) ListDiff {
	d := ListDiff{Date: c.Date, Computed: map[string]int{}, THS: map[string]int{}, Unknown: c.Unknown}
	pairs := []struct {
		kind string
		mine []ListStock
		them []market.PoolStock
	}{{"zt", c.ZT, ths.ZT}, {"zb", c.ZB, ths.ZB}, {"dt", c.DT, ths.DT}}
	for _, p := range pairs {
		d.Computed[p.kind], d.THS[p.kind] = len(p.mine), len(p.them)
		theirs := map[string]market.PoolStock{}
		for _, s := range p.them {
			if code, ok := contract.NormalizeCode(s.Code); ok {
				theirs[code] = s
			}
		}
		mine := map[string]bool{}
		for _, s := range p.mine {
			mine[s.Code] = true
			t, found := theirs[s.Code]
			if !found {
				d.OnlyComputed = appendKind(d.OnlyComputed, p.kind, s.Code)
				continue
			}
			if p.kind != "zt" {
				continue
			}
			switch {
			case s.Boards == nil:
				d.BoardUnknown = append(d.BoardUnknown, s.Code)
			case t.BoardCount == nil || *t.BoardCount != *s.Boards:
				d.BoardDiff = append(d.BoardDiff, BoardDiff{Code: s.Code, Computed: *s.Boards, THS: t.BoardCount})
			}
		}
		for code := range theirs {
			if !mine[code] {
				d.OnlyTHS = appendKind(d.OnlyTHS, p.kind, code)
			}
		}
	}
	for _, m := range []map[string][]string{d.OnlyComputed, d.OnlyTHS} {
		for _, v := range m {
			slices.Sort(v)
		}
	}
	return d
}

func appendKind(m map[string][]string, kind, code string) map[string][]string {
	if m == nil {
		m = map[string][]string{}
	}
	m[kind] = append(m[kind], code)
	return m
}
