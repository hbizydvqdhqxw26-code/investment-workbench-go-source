package exrights

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	kline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// ForwardBasis 公共层唯一的前复权口径（与 TickFlow adjust=forward 一致；腾讯等差、扶摇 adjust=forward 混合，均不采用）。
const ForwardBasis = "前复权（等比）：除权参考价 = (前收 − 每股现金 + 每股配股 × 配股价) / (1 + 每股送转 + 每股配股)，" +
	"因子 = 参考价 / 前收，前收取不复权日线中除权日前一根收盘；某日前复权价 = 不复权价 × 该日之后全部因子之积。" +
	"基准日为窗口最后一根；成交量、成交额不复权；Raw* 字段保留实际成交价"

const forwardDataset = "exrights.forward"

// 股权分置改革实施期：对价在各源口径不一（扶摇记成送股或现金、与 TickFlow 差 13.7% 的样本都在这段），窗口跨过时标口径未核实。
const (
	shareReformFirst = "2005-04-29"
	shareReformLast  = "2007-12-31"
)

// Forward 把升序的不复权日线按除权事件换成前复权，基准日为最后一根。
// 只用除权日落在 (首根, 末根] 的事件；除权日之前停牌时取停牌前最后一根收盘作前收。
// 遇到因子未知的事件（配股条款缺失、参考价无效）时，丢掉该事件之前的各根并给出结构化缺口，不按因子 1 静默计算。
func Forward(bars []kline.Bar, events []Event) ([]kline.Bar, []contract.Issue) {
	if len(bars) == 0 {
		return nil, nil
	}
	factors, gaps, issues := adjustmentFactors(bars, events)
	if factors == nil {
		return nil, issues
	}
	cut := 0
	for _, gap := range gaps {
		cut = max(cut, gap.at)
		issues = append(issues, gap.issue(bars[gap.at].Day, "之前", "前复权"))
	}
	out := make([]kline.Bar, len(bars)-cut)
	mult := 1.0
	for i := len(bars) - 1; i >= cut; i-- {
		out[i-cut] = scaleBar(bars[i], mult)
		mult *= factors[i]
	}
	return out, shareReformIssue(out[0].Day, out[len(out)-1].Day, issues)
}

type factorGap struct {
	at           int
	date, reason string
}

func (g factorGap) issue(day, direction, adjustment string) contract.Issue {
	return contract.Issue{Code: "exrights_unpriced_event", Severity: contract.SeverityWarn,
		Detail: fmt.Sprintf("%s 的除权因子未知（%s），%s %s的日线不给%s价", g.date, g.reason, day, direction, adjustment)}
}

func adjustmentFactors(bars []kline.Bar, events []Event) ([]float64, []factorGap, []contract.Issue) {
	closes := make([]float64, len(bars))
	for i, bar := range bars {
		v, err := strconv.ParseFloat(bar.Close, 64)
		if err != nil || !(v > 0) || (i > 0 && bar.Day <= bars[i-1].Day) {
			return nil, nil, []contract.Issue{{Code: "exrights_bad_bars", Severity: contract.SeverityError,
				Detail: fmt.Sprintf("不复权日线 %s 收盘价或日期顺序无效", bar.Day)}}
		}
		closes[i] = v
	}
	var issues []contract.Issue
	var gaps []factorGap
	factors := make([]float64, len(bars)) // factors[i]：第 i 根是除权日时，作用于它之前各根的因子
	for i := range factors {
		factors[i] = 1
	}
	prevAt, prevRef := -1, 0.0
	first, last := bars[0].Day, bars[len(bars)-1].Day
	for _, event := range events {
		if event.ExDate <= first || event.ExDate > last {
			continue
		}
		at := sort.Search(len(bars), func(i int) bool { return bars[i].Day >= event.ExDate })
		prevClose := closes[at-1]
		if at == prevAt { // 同一段停牌里的第二个事件：前收取上一个事件的参考价
			prevClose = prevRef
		}
		ref := (prevClose - event.CashPerShare + event.RightsPerShare*event.RightsPrice) /
			(1 + event.BonusPerShare + event.RightsPerShare)
		if event.Unpriced || !(ref > 0) || math.IsInf(ref, 0) {
			reason := "配股条款缺失"
			if !event.Unpriced {
				reason = fmt.Sprintf("除权参考价无效（%g）", ref)
			}
			gaps = append(gaps, factorGap{at: at, date: event.ExDate, reason: reason})
			prevAt = -1
			continue
		}
		factors[at] *= ref / prevClose
		prevAt, prevRef = at, ref
	}
	return factors, gaps, issues
}

func shareReformIssue(first, last string, issues []contract.Issue) []contract.Issue {
	if first <= shareReformLast && last >= shareReformFirst {
		issues = append(issues, contract.Issue{Code: "exrights_share_reform_unverified", Severity: contract.SeverityWarn,
			Detail: "窗口跨过股权分置改革实施期（2005–2007），股改对价的复权口径未核实"})
	}
	return issues
}

func scaleBar(bar kline.Bar, mult float64) kline.Bar {
	price := func(raw string) string {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || raw == "" {
			return ""
		}
		return strconv.FormatFloat(math.Round(v*mult*1e4)/1e4, 'f', -1, 64)
	}
	if bar.RawClose == "" {
		bar.RawOpen, bar.RawHigh, bar.RawLow, bar.RawClose = bar.Open, bar.High, bar.Low, bar.Close
	}
	bar.Open, bar.High, bar.Low, bar.Close = price(bar.RawOpen), price(bar.RawHigh), price(bar.RawLow), price(bar.RawClose)
	bar.PreClose, bar.ChangePercent, bar.ChangeValue, bar.AvgPrice = "", "", "", ""
	return bar
}

// ClosedForward 截至 lastDay（含）最近 limit 根已收盘个股日线的前复权（基准日 = 返回的最后一根）。
// 不复权日线读 datasets/kline，事件读本数据集。
func ClosedForward(ctx context.Context, code, lastDay string, limit int) resolve.Envelope[kline.Series] {
	env := resolve.Envelope[kline.Series]{Key: resolve.Key{Dataset: forwardDataset, Subject: code, Date: lastDay},
		Status: contract.StatusUnavailable, Basis: ForwardBasis}
	if _, kind, valid := contract.ClassifyCode(code); !valid || kind != contract.KindStock {
		env.Issues = append(env.Issues, contract.Issue{Code: "exrights_stock_only", Severity: contract.SeverityError, Detail: "前复权只支持 A 股个股"})
		return env
	}
	raw := kline.ClosedUnadjusted(ctx, code, lastDay, limit)
	env.Issues, env.Tried = append(env.Issues, raw.Issues...), append(env.Tried, raw.Tried...)
	if !raw.HasValue() || len(raw.Value.Bars) == 0 || raw.Value.Adjustment != "none" {
		return env
	}
	last := raw.Value.Bars[len(raw.Value.Bars)-1].Day
	events := Through(ctx, code, last)
	env.Issues, env.Tried = append(env.Issues, events.Issues...), append(env.Tried, events.Tried...)
	if !events.HasValue() {
		env.Issues = append(env.Issues, contract.Issue{Code: "exrights_events_unavailable", Severity: contract.SeverityError,
			Detail: "除权事件不可用，不给前复权日线"})
		return env
	}
	bars, issues := Forward(raw.Value.Bars, events.Value.Events)
	env.Issues = append(env.Issues, issues...)
	if len(bars) == 0 {
		return env
	}
	provider := raw.Provider + "+" + events.Provider
	env.Value = kline.Series{Code: code, Source: provider, Adjustment: "qfq", Bars: bars}
	env.Provider, env.AsOf, env.Key.Date = provider, last, last
	env.Status = contract.StatusPartial
	if raw.Status == contract.StatusOK && events.Status == contract.StatusOK && len(issues) == 0 {
		env.Status = contract.StatusOK
	}
	return env
}
