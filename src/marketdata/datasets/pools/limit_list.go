package pools

import (
	"math"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 名单层：只用通达信盘后包算出涨停、炸板、跌停与连板数（见 docs/四池名单计算与细节分层方案.md 第 3 节）。
// 价格一律化成分比"等于"：有涨跌幅限制的日子价格到不了限制价以外，越过的就是当天没有限制，自然不进池。
// 范围：沪深 A 股，排除北交所、ST、退市整理期——与同花顺三池实际给出的范围一致。

// PackageDay 一个交易日的盘后包行（Date 为 YYYY-MM-DD）。
type PackageDay struct {
	Date string
	Rows []market.TDXDailyRow
}

// ListStock 名单层的一只股票。Boards 为连板数，链往前碰到最早一份盘后包仍涨停时为 nil（未知）。
type ListStock struct {
	Code       string  `json:"code"` // sh600000
	Name       string  `json:"name"`
	Close      float64 `json:"close"`
	High       float64 `json:"high"`
	LimitPrice float64 `json:"limit_price"` // 涨停池、炸板池为涨停价，跌停池为跌停价
	OneWord    bool    `json:"one_word,omitempty"`
	Boards     *int    `json:"boards,omitempty"`
}

// ListDay 一天的名单层。Unknown 是范围内当天有成交、却因前收盘价缺失而无法判定的股票。
type ListDay struct {
	Date    string      `json:"date"`
	ZT      []ListStock `json:"zt"`
	ZB      []ListStock `json:"zb"`
	DT      []ListStock `json:"dt"`
	Unknown []string    `json:"unknown,omitempty"`
}

// chain 一只股票截至某天的连续涨停数；known=false 表示链起点在已知数据之外。
type chain struct {
	n     int
	known bool
}

// ListState 连板链截至某个交易日的状态。零值表示还没有任何数据：此后第一次见到就涨停的股票连板数未知。
type ListState struct {
	chains map[string]chain
}

// LimitLists 按交易日升序逐日算名单层。days 必须是连续的交易日，第一天的连板链没有更早的数据，
// 其中的涨停股连板数为未知，并沿链传下去，直到链断。返回与 days 一一对应。
func LimitLists(days []PackageDay) []ListDay {
	var state ListState
	out := make([]ListDay, 0, len(days))
	for _, day := range days {
		var list ListDay
		list, state = state.Next(day)
		out = append(out, list)
	}
	return out
}

// Next 用下一个交易日的行算出当天名单，并返回接上当天之后的状态；s 本身不变（盘中可反复对同一状态算最新行情）。
// 停牌（不在当天的行里，或成交量为 0）的日子跳过，不算中断。
// 连板链按每只股票自己当天的涨跌幅规则判涨停，不受四池范围限制（如 ST 期间的 5% 涨停也接链）。
func (s ListState) Next(day PackageDay) (ListDay, ListState) {
	chains := s.chains
	list := ListDay{Date: day.Date, ZT: []ListStock{}, ZB: []ListStock{}, DT: []ListStock{}}
	next := make(map[string]chain, len(chains))
	for code, c := range chains {
		next[code] = c // 今天停牌的沿用昨天的链
	}
	for _, row := range day.Rows {
		code, kind, ok := contract.ClassifyCode(row.Market + row.Code)
		if !ok || kind != contract.KindStock || row.Date != day.Date || row.Volume == 0 || row.Close <= 0 {
			continue
		}
		name := strings.TrimSpace(row.Name)
		inScope := listScope(code, name)
		if row.PrevClose <= 0 {
			// 前收盘缺失：判不了，链也就断在未知上。
			next[code] = chain{known: false}
			if inScope && !market.IsIPOWithoutPriceLimit(code, name, day.Date) {
				list.Unknown = append(list.Unknown, code)
			}
			continue
		}
		up := cents(market.LimitPriceFor(row.PrevClose, code, name, day.Date))
		down := cents(market.LimitDownPriceFor(row.PrevClose, code, name, day.Date))
		closeC, highC := cents(row.Close), cents(row.High)
		isZT := up > 0 && closeC == up
		if !isZT {
			next[code] = chain{n: 0, known: true}
		} else {
			prev, seen := chains[code]
			switch {
			case !seen:
				// 之前从没出现过就涨停：第一天之前没有数据，或停牌跨过了第一天。
				// 新股首日无涨跌幅限制（N），不会走到这里。
				next[code] = chain{known: false}
			case prev.known:
				next[code] = chain{n: prev.n + 1, known: true}
			default:
				next[code] = chain{known: false}
			}
		}
		if !inScope {
			continue
		}
		stock := ListStock{Code: code, Name: name, Close: row.Close, High: row.High}
		switch {
		case isZT:
			stock.LimitPrice = float64(up) / 100
			stock.OneWord = cents(row.Open) == up && highC == up && cents(row.Low) == up
			if c := next[code]; c.known {
				stock.Boards = ptrInt(c.n)
			}
			list.ZT = append(list.ZT, stock)
		case up > 0 && highC == up:
			stock.LimitPrice = float64(up) / 100
			list.ZB = append(list.ZB, stock)
		case down > 0 && closeC == down:
			stock.LimitPrice = float64(down) / 100
			list.DT = append(list.DT, stock)
		}
	}
	for _, l := range [][]ListStock{list.ZT, list.ZB, list.DT} {
		slices.SortFunc(l, func(a, b ListStock) int { return strings.Compare(a.Code, b.Code) })
	}
	slices.Sort(list.Unknown)
	return list, ListState{chains: next}
}

func listScope(code, name string) bool {
	if contract.BoardForCode(code) == "北交所" {
		return false
	}
	upper := strings.ToUpper(name)
	return !strings.Contains(upper, "ST") && !strings.Contains(name, "退")
}

func cents(v float64) int64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return int64(math.Round(v * 100))
}
