package market

import (
	"math"
	"sort"
)

const (
	PositionWindow     = 250
	PositionMinSamples = 5
)

// MetricPosition 一个指标今日值在历史里的位置。
type MetricPosition struct {
	Pct     *float64 `json:"pct"`              // 0–100；样本不足或今日值未知时为 null
	Samples int      `json:"samples"`          // 参与比较的历史交易日数
	From    string   `json:"from,omitempty"`   // 样本最早日期 YYYY-MM-DD
	To      string   `json:"to,omitempty"`     // 样本最晚日期 YYYY-MM-DD
	Basis   string   `json:"basis"`            // 历史值的口径，如 close 或固定上海时点
	Reason  string   `json:"reason,omitempty"` // 没有分位时的原因
}

type DatedValue struct {
	Date  string // YYYY-MM-DD
	Value float64
}

// PercentileOf 中位秩分位（0–100）：hist 里比 v 小的占比，加上与 v 相等的一半。hist 不能为空。
func PercentileOf(v float64, hist []float64) float64 {
	var below, equal int
	for _, h := range hist {
		switch {
		case h < v:
			below++
		case h == v:
			equal++
		}
	}
	return (float64(below) + float64(equal)/2) / float64(len(hist)) * 100
}

// QuantileOf 对已升序排列的样本切片计算线性插值分位数（q∈[0,1]，如 0.10/0.50/0.90）。
func QuantileOf(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	if q < 0 {
		q = 0
	}
	if q > 1 {
		q = 1
	}
	pos := q * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// PositionOf 用历史序列算今日值的位置。hist 可无序、可含基准日及之后的日子（会被剔除）；
// 同一天出现多次只取第一次。noHistory 是完全没有历史时写给界面的原因。
func PositionOf(value *float64, valueReason string, hist []DatedValue, tradeDate, noHistory, basis string) *MetricPosition {
	seen := make(map[string]bool, len(hist))
	usable := make([]DatedValue, 0, len(hist))
	for _, h := range hist {
		if h.Date == "" || h.Date >= tradeDate || seen[h.Date] || math.IsNaN(h.Value) || math.IsInf(h.Value, 0) {
			continue
		}
		seen[h.Date] = true
		usable = append(usable, h)
	}
	sort.Slice(usable, func(i, j int) bool { return usable[i].Date > usable[j].Date })
	if len(usable) > PositionWindow {
		usable = usable[:PositionWindow]
	}
	pos := &MetricPosition{Samples: len(usable), Basis: basis}
	if len(usable) == 0 {
		pos.Reason = noHistory
		return pos
	}
	pos.From, pos.To = usable[len(usable)-1].Date, usable[0].Date
	switch {
	case value == nil || math.IsNaN(*value) || math.IsInf(*value, 0):
		pos.Reason = valueReason
		if pos.Reason == "" {
			pos.Reason = "今日值未知"
		}
	case len(usable) < PositionMinSamples:
		pos.Reason = "历史样本不足 5 天，暂不给分位"
	default:
		values := make([]float64, len(usable))
		for i, h := range usable {
			values[i] = h.Value
		}
		pct := PercentileOf(*value, values)
		pos.Pct = &pct
	}
	return pos
}
