package market

// 涨跌分布的当日分档：从全市场快照逐行计算，不另开取数通道。
// 档位按用户看盘习惯分成 11 行：涨停、>7%、5~7%、2~5%、0~2%、0%、
// 0~-2%、-2~-5%、-5~-7%、<-7%、跌停；涨停/跌停先由 msLimitState 拆出，
// 其余按涨跌幅落档，11 行之和等于上涨+平盘+下跌（样本）。
// 历史日度广度不在这里算，见 breadth_history_api.go。

import (
	"math"
	"sort"
)

// BreadthBin 一个涨跌档位。Direction 供前端上色：up / flat / down。
type BreadthBin struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Direction string `json:"direction"`
	Count     int    `json:"count"`
}

type breadthBinDef struct {
	key   string
	label string
	dir   string
}

// 顺序即展示顺序；与益盟「实时涨跌监控」的 11 行一致。
var msBreadthBinDefs = []breadthBinDef{
	{"limit_up", "涨停", "up"},
	{"gt7", ">7%", "up"},
	{"5_7", "5%~7%", "up"},
	{"2_5", "2%~5%", "up"},
	{"0_2", "0%~2%", "up"},
	{"flat", "0%", "flat"},
	{"0_n2", "0%~-2%", "down"},
	{"n2_n5", "-2%~-5%", "down"},
	{"n5_n7", "-5%~-7%", "down"},
	{"lt_n7", "<-7%", "down"},
	{"limit_down", "跌停", "down"},
}

// msBreadthBinIndex 把一只非停牌股票落到 11 档之一。
// 边界取「上含下不含」的习惯：7% 落 5~7，5% 落 2~5，2% 落 0~2，0 落平盘；
// 负侧对称：-2% 落 0~-2，-5% 落 -2~-5，-7% 落 -5~-7。
func msBreadthBinIndex(pct float64, limitUp, limitDown bool) int {
	if limitUp {
		return 0
	}
	if limitDown {
		return 10
	}
	switch {
	case pct > 7:
		return 1
	case pct > 5:
		return 2
	case pct > 2:
		return 3
	case pct > 0:
		return 4
	case pct == 0:
		return 5
	case pct >= -2:
		return 6
	case pct >= -5:
		return 7
	case pct >= -7:
		return 8
	default:
		return 9
	}
}

func msBreadthBins(counts []int) []BreadthBin {
	out := make([]BreadthBin, len(msBreadthBinDefs))
	for i, d := range msBreadthBinDefs {
		c := 0
		if i < len(counts) {
			c = counts[i]
		}
		out[i] = BreadthBin{Key: d.key, Label: d.label, Direction: d.dir, Count: c}
	}
	return out
}

// msTraded 当日有成交：有现价，且成交量不是明确的 0。零成交（停牌、只有早间报价）不算平盘，
// 不进涨 / 跌 / 平家数与中位数（2026-11-20 与通达信盘后包逐只对账：多算的 341 只「平盘」全是零成交）。
func msTraded(r *MarketSnapshotRow) bool {
	return r.Price != nil && *r.Price > 0 && (r.Volume == nil || *r.Volume > 0)
}

// msMedianChange 全市场涨跌幅中位数。只取有现价、有涨跌幅的行；
// 停牌（无现价）与字段缺失不参与，避免把 0 当成平盘算进中位数。
func msMedianChange(rows []MarketSnapshotRow) *float64 {
	vals := make([]float64, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		if !msTraded(r) || r.ChangePct == nil ||
			math.IsNaN(*r.ChangePct) || math.IsInf(*r.ChangePct, 0) {
			continue
		}
		vals = append(vals, *r.ChangePct)
	}
	if len(vals) == 0 {
		return nil
	}
	sort.Float64s(vals)
	n := len(vals)
	var m float64
	if n%2 == 1 {
		m = vals[n/2]
	} else {
		m = (vals[n/2-1] + vals[n/2]) / 2
	}
	m = math.Round(m*100) / 100
	return &m
}
