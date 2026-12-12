package screener

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// BlockParamDef 形态积木的单个可调参数定义。
type BlockParamDef struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Default float64 `json:"default"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Step    float64 `json:"step,omitempty"`
	Unit    string  `json:"unit,omitempty"`
	Integer bool    `json:"integer,omitempty"`
}

// PatternBlock 可参数化的中文技术/短线形态积木（确定性编译为白名单时间序列公式）。
type PatternBlock struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Category     string          `json:"category"` // 均线趋势 | 突破量价 | 指标信号 | 短线结构
	Description  string          `json:"description"`
	Params       []BlockParamDef `json:"params,omitempty"`
	ChartOverlay string          `json:"chartOverlay,omitempty"`
	ChartPane    string          `json:"chartPane,omitempty"` // 对应超级图表副图 study ID
	Glossary     *TermGlossary   `json:"glossary,omitempty"`  // 单真源术语解释（附公式口径与防误读红线）
	HistoryMode  string          `json:"historyMode"`         // point_in_time | snapshot_only
	DefaultExpr  string          `json:"defaultExpr"`

	compile func(params map[string]float64) (expr string, summary string, err error)
}

func resolveBlockParams(defs []BlockParamDef, raw map[string]float64) (map[string]float64, error) {
	out := make(map[string]float64, len(defs))
	for _, d := range defs {
		v := d.Default
		if raw != nil {
			if got, ok := raw[d.Key]; ok {
				if math.IsNaN(got) || math.IsInf(got, 0) {
					return nil, fmt.Errorf("参数 %s 数值非法", d.Label)
				}
				v = got
			}
		}
		if d.Integer {
			v = math.Round(v)
		}
		if v < d.Min || v > d.Max {
			return nil, fmt.Errorf("参数 %s 需在 [%s, %s] 之间", d.Label, fmtNum(d.Min), fmtNum(d.Max))
		}
		out[d.Key] = v
	}
	return out, nil
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func fmtInt(v float64) int {
	return int(math.Round(v))
}

func compileSignalLookback(expr, signal string, n int) (string, string, error) {
	if n > 1 {
		return fmt.Sprintf("count(%s, %d) >= 1", expr, n), fmt.Sprintf("近%d日出现%s", n, signal), nil
	}
	return expr, "当日" + signal, nil
}

// Compile 按给定参数编译积木，返回白名单时间序列公式与中文摘要。
func (b PatternBlock) Compile(params map[string]float64) (expr string, summary string, err error) {
	resolved, err := resolveBlockParams(b.Params, params)
	if err != nil {
		return "", "", err
	}
	if b.compile == nil {
		return "", "", fmt.Errorf("形态积木 %s 未配置编译器", b.ID)
	}
	return b.compile(resolved)
}

var patternBlocks = func() []PatternBlock {
	raw := []PatternBlock{
		// -------------------- 均线趋势 (7) --------------------
		{
			ID: "ma_bull_align", Name: "均线多头排列", Category: "均线趋势",
			Description: "短中长期均线依次向上多头排列，收盘站稳短期均线之上",
			Params: []BlockParamDef{
				{Key: "short", Label: "短期均线", Default: 5, Min: 2, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "mid", Label: "中期均线", Default: 10, Min: 3, Max: 120, Step: 1, Unit: "日", Integer: true},
				{Key: "long", Label: "长期均线", Default: 20, Min: 5, Max: 250, Step: 1, Unit: "日", Integer: true},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				s, m, l := fmtInt(p["short"]), fmtInt(p["mid"]), fmtInt(p["long"])
				if !(s < m && m < l) {
					return "", "", fmt.Errorf("均线周期须满足 短期 < 中期 < 长期")
				}
				return fmt.Sprintf("close >= ma(close, %d) and ma(close, %d) > ma(close, %d) and ma(close, %d) > ma(close, %d)", s, s, m, m, l),
					fmt.Sprintf("MA%d/MA%d/MA%d多头排列", s, m, l), nil
			},
		},
		{
			ID: "ma_bear_align", Name: "均线空头排列", Category: "均线趋势",
			Description: "短中长期均线依次向下空头排列",
			Params: []BlockParamDef{
				{Key: "short", Label: "短期均线", Default: 5, Min: 2, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "mid", Label: "中期均线", Default: 10, Min: 3, Max: 120, Step: 1, Unit: "日", Integer: true},
				{Key: "long", Label: "长期均线", Default: 20, Min: 5, Max: 250, Step: 1, Unit: "日", Integer: true},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				s, m, l := fmtInt(p["short"]), fmtInt(p["mid"]), fmtInt(p["long"])
				if !(s < m && m < l) {
					return "", "", fmt.Errorf("均线周期须满足 短期 < 中期 < 长期")
				}
				return fmt.Sprintf("close <= ma(close, %d) and ma(close, %d) < ma(close, %d) and ma(close, %d) < ma(close, %d)", s, s, m, m, l),
					fmt.Sprintf("MA%d/MA%d/MA%d空头排列", s, m, l), nil
			},
		},
		{
			ID: "ma_golden_cross", Name: "均线金叉", Category: "均线趋势",
			Description: "快线上穿慢线，趋势拐点信号",
			Params: []BlockParamDef{
				{Key: "fast", Label: "快线周期", Default: 5, Min: 2, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "slow", Label: "慢线周期", Default: 20, Min: 5, Max: 250, Step: 1, Unit: "日", Integer: true},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				f, s := fmtInt(p["fast"]), fmtInt(p["slow"])
				if f >= s {
					return "", "", fmt.Errorf("快线周期须小于慢线周期")
				}
				return fmt.Sprintf("cross(ma(close, %d), ma(close, %d))", f, s),
					fmt.Sprintf("MA%d金叉MA%d", f, s), nil
			},
		},
		{
			ID: "ma_dead_cross", Name: "均线死叉", Category: "均线趋势",
			Description: "快线下穿慢线，趋势转弱信号",
			Params: []BlockParamDef{
				{Key: "fast", Label: "快线周期", Default: 5, Min: 2, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "slow", Label: "慢线周期", Default: 20, Min: 5, Max: 250, Step: 1, Unit: "日", Integer: true},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				f, s := fmtInt(p["fast"]), fmtInt(p["slow"])
				if f >= s {
					return "", "", fmt.Errorf("快线周期须小于慢线周期")
				}
				return fmt.Sprintf("cross_down(ma(close, %d), ma(close, %d))", f, s),
					fmt.Sprintf("MA%d死叉MA%d", f, s), nil
			},
		},
		{
			ID: "above_ma", Name: "站上 N 日均线", Category: "均线趋势",
			Description: "收盘站上均线且均线拐头向上",
			Params: []BlockParamDef{
				{Key: "n", Label: "均线周期", Default: 20, Min: 5, Max: 250, Step: 5, Unit: "日", Integer: true},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				return fmt.Sprintf("close >= ma(close, %d) and ma(close, %d) >= ref(ma(close, %d), 1)", n, n, n),
					fmt.Sprintf("站上走平/向上的%d日均线", n), nil
			},
		},
		{
			ID: "pullback_ma", Name: "缩量回踩均线", Category: "均线趋势",
			Description: "均线向上、盘中回踩至均线附近不有效跌破且成交量萎缩",
			Params: []BlockParamDef{
				{Key: "n", Label: "支撑均线", Default: 20, Min: 5, Max: 120, Step: 5, Unit: "日", Integer: true},
				{Key: "band", Label: "偏离容差", Default: 2.0, Min: 0.5, Max: 8.0, Step: 0.5, Unit: "%"},
				{Key: "vol_ratio", Label: "最大缩量比", Default: 0.85, Min: 0.3, Max: 1.2, Step: 0.05, Unit: "倍"},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				lo := 1.0 - p["band"]/100.0
				hi := 1.0 + p["band"]/100.0
				vr := p["vol_ratio"]
				return fmt.Sprintf("ma(close, %d) > ref(ma(close, %d), 1) and low <= ma(close, %d) * %s and close >= ma(close, %d) * %s and volume <= ma(volume, 5) * %s",
						n, n, n, fmtNum(hi), n, fmtNum(lo), fmtNum(vr)),
					fmt.Sprintf("缩量回踩%d日线(±%s%%)", n, fmtNum(p["band"])), nil
			},
		},
		{
			ID: "ma_converge", Name: "均线粘合蓄势", Category: "均线趋势",
			Description: "5/10/20 日均线高度收拢粘合，等待变盘突破",
			Params: []BlockParamDef{
				{Key: "spread", Label: "最大发散幅度", Default: 3.0, Min: 0.5, Max: 10.0, Step: 0.5, Unit: "%"},
			},
			ChartOverlay: "MA", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				sp := p["spread"] / 100.0
				return fmt.Sprintf("(max(ma(close, 5), max(ma(close, 10), ma(close, 20))) - min(ma(close, 5), min(ma(close, 10), ma(close, 20)))) / ma(close, 20) <= %s", fmtNum(sp)),
					fmt.Sprintf("5/10/20日均线粘合≤%s%%", fmtNum(p["spread"])), nil
			},
		},

		// -------------------- 突破量价 (7) --------------------
		{
			ID: "new_high", Name: "创 N 日新高", Category: "突破量价",
			Description: "收盘价创近 N 个交易日新高",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 60, Min: 5, Max: 250, Step: 5, Unit: "日", Integer: true},
			},
			ChartOverlay: "PRICE_CHANNEL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				return fmt.Sprintf("close > ref(hhv(high, %d), 1)", n),
					fmt.Sprintf("收盘创%d日新高", n), nil
			},
		},
		{
			ID: "new_low", Name: "创 N 日新低", Category: "突破量价",
			Description: "收盘价创近 N 个交易日新低",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 60, Min: 5, Max: 250, Step: 5, Unit: "日", Integer: true},
			},
			ChartOverlay: "PRICE_CHANNEL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				return fmt.Sprintf("close < ref(llv(low, %d), 1)", n),
					fmt.Sprintf("收盘创%d日新低", n), nil
			},
		},
		{
			ID: "vol_breakout_high", Name: "放量突破前高", Category: "突破量价",
			Description: "成交量显著放大并收盘突破近 N 日高点",
			Params: []BlockParamDef{
				{Key: "n", Label: "前高天数", Default: 20, Min: 5, Max: 250, Step: 5, Unit: "日", Integer: true},
				{Key: "vol_mult", Label: "放量倍数", Default: 1.5, Min: 1.1, Max: 5.0, Step: 0.1, Unit: "倍"},
			},
			ChartOverlay: "VOL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				vm := p["vol_mult"]
				return fmt.Sprintf("close > ref(hhv(high, %d), 1) and volume >= ma(volume, 20) * %s", n, fmtNum(vm)),
					fmt.Sprintf("%s倍放量突破%d日高点", fmtNum(vm), n), nil
			},
		},
		{
			ID: "gentle_vol_expand", Name: "温和放量上攻", Category: "突破量价",
			Description: "量能温和放大且收盘收阳上涨",
			Params: []BlockParamDef{
				{Key: "n", Label: "均量周期", Default: 10, Min: 3, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "mult", Label: "最小放量倍数", Default: 1.3, Min: 1.05, Max: 4.0, Step: 0.1, Unit: "倍"},
			},
			ChartOverlay: "VOL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				m := p["mult"]
				return fmt.Sprintf("pct > 0 and close > open and volume >= ma(volume, %d) * %s and volume <= ma(volume, %d) * 3.5", n, fmtNum(m), n),
					fmt.Sprintf("相对%d日均量温和放量≥%s倍", n, fmtNum(m)), nil
			},
		},
		{
			ID: "extreme_shrink_vol", Name: "极致缩量/地量", Category: "突破量价",
			Description: "成交量显著萎缩至近期均量之下，抛压枯竭特征",
			Params: []BlockParamDef{
				{Key: "n", Label: "均量周期", Default: 20, Min: 5, Max: 120, Step: 5, Unit: "日", Integer: true},
				{Key: "ratio", Label: "最大量能比", Default: 0.6, Min: 0.15, Max: 0.9, Step: 0.05, Unit: "倍"},
			},
			ChartOverlay: "VOL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				r := p["ratio"]
				return fmt.Sprintf("volume > 0 and volume <= ma(volume, %d) * %s", n, fmtNum(r)),
					fmt.Sprintf("缩量至%d日均量%s倍以下", n, fmtNum(r)), nil
			},
		},
		{
			ID: "bottom_vol_surge", Name: "底部放量启动", Category: "突破量价",
			Description: "处于阶段相对低位且突然放量收阳启动",
			Params: []BlockParamDef{
				{Key: "lookback", Label: "区间天数", Default: 60, Min: 20, Max: 250, Step: 10, Unit: "日", Integer: true},
				{Key: "pos_max", Label: "最高位置分位", Default: 35, Min: 10, Max: 60, Step: 5, Unit: "%"},
				{Key: "vol_mult", Label: "放量倍数", Default: 1.8, Min: 1.2, Max: 5.0, Step: 0.1, Unit: "倍"},
			},
			ChartOverlay: "VOL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				lb := fmtInt(p["lookback"])
				pos := p["pos_max"] / 100.0
				vm := p["vol_mult"]
				return fmt.Sprintf("hhv(high, %d) > llv(low, %d) and (close - llv(low, %d)) / (hhv(high, %d) - llv(low, %d)) <= %s and pct >= 2 and volume >= ma(volume, 20) * %s",
						lb, lb, lb, lb, lb, fmtNum(pos), fmtNum(vm)),
					fmt.Sprintf("%d日低位(%s%%内)%s倍放量启动", lb, fmtNum(p["pos_max"]), fmtNum(vm)), nil
			},
		},
		{
			ID: "sideways_base", Name: "平台横盘蓄势", Category: "突破量价",
			Description: "近 N 日振幅收窄在箱体内震荡，筹码沉淀充分",
			Params: []BlockParamDef{
				{Key: "n", Label: "箱体天数", Default: 15, Min: 5, Max: 90, Step: 5, Unit: "日", Integer: true},
				{Key: "range_pct", Label: "箱体最大振幅", Default: 12.0, Min: 3.0, Max: 30.0, Step: 1.0, Unit: "%"},
			},
			ChartOverlay: "PRICE_CHANNEL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				rg := p["range_pct"] / 100.0
				return fmt.Sprintf("llv(low, %d) > 0 and (hhv(high, %d) - llv(low, %d)) / llv(low, %d) <= %s", n, n, n, n, fmtNum(rg)),
					fmt.Sprintf("%d日横盘箱体振幅≤%s%%", n, fmtNum(p["range_pct"])), nil
			},
		},

		// -------------------- 指标信号 (7) --------------------
		{
			ID: "macd_golden_cross", Name: "MACD 金叉", Category: "指标信号",
			Description:  "MACD 的 DIF 上穿 DEA 形成金叉",
			ChartOverlay: "MACD", HistoryMode: HistoryPointInTime,
			compile: func(_ map[string]float64) (string, string, error) {
				return "cross(macd_dif(), macd_dea())", "MACD金叉", nil
			},
		},
		{
			ID: "macd_golden_above_zero", Name: "MACD 水上金叉", Category: "指标信号",
			Description:  "DIF 与 DEA 均位于零轴上方且发生金叉，主升浪常见形态",
			ChartOverlay: "MACD", HistoryMode: HistoryPointInTime,
			compile: func(_ map[string]float64) (string, string, error) {
				return "cross(macd_dif(), macd_dea()) and macd_dif() > 0 and macd_dea() > 0", "MACD零轴上方金叉", nil
			},
		},
		{
			ID: "macd_turn_red", Name: "MACD 柱翻红", Category: "指标信号",
			Description:  "MACD 能量柱由绿翻红，动能由空转多",
			ChartOverlay: "MACD", HistoryMode: HistoryPointInTime,
			compile: func(_ map[string]float64) (string, string, error) {
				return "macd_hist() > 0 and ref(macd_hist(), 1) <= 0", "MACD红柱初现", nil
			},
		},
		{
			ID: "kdj_low_golden_cross", Name: "KDJ 低位金叉", Category: "指标信号",
			Description: "K 线上穿 D 线且 J 值处于低位区域",
			Params: []BlockParamDef{
				{Key: "j_max", Label: "J值上限", Default: 35, Min: 0, Max: 60, Step: 5, Unit: ""},
			},
			ChartOverlay: "KDJ", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				jm := p["j_max"]
				return fmt.Sprintf("cross(kdj_k(), kdj_d()) and kdj_j() <= %s", fmtNum(jm)),
					fmt.Sprintf("KDJ低位金叉(J≤%s)", fmtNum(jm)), nil
			},
		},
		{
			ID: "rsi_oversold", Name: "RSI 超卖", Category: "指标信号",
			Description: "短期 RSI 落入超卖区间，适合左侧博弈反弹",
			Params: []BlockParamDef{
				{Key: "n", Label: "RSI周期", Default: 6, Min: 3, Max: 30, Step: 1, Unit: "日", Integer: true},
				{Key: "threshold", Label: "超卖阈值", Default: 25, Min: 5, Max: 45, Step: 5, Unit: ""},
			},
			ChartOverlay: "RSI", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				th := p["threshold"]
				return fmt.Sprintf("rsi(%d) <= %s", n, fmtNum(th)),
					fmt.Sprintf("RSI(%d)≤%s超卖", n, fmtNum(th)), nil
			},
		},
		{
			ID: "boll_break_upper", Name: "突破布林上轨", Category: "指标信号",
			Description: "收盘价突破布林带上轨，进入强趋势加速段",
			Params: []BlockParamDef{
				{Key: "n", Label: "布林周期", Default: 20, Min: 10, Max: 60, Step: 5, Unit: "日", Integer: true},
				{Key: "k", Label: "标准差倍数", Default: 2.0, Min: 1.0, Max: 3.0, Step: 0.5, Unit: "倍"},
			},
			ChartOverlay: "BOLL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				k := p["k"]
				return fmt.Sprintf("cross(close, boll_up(%d, %s))", n, fmtNum(k)),
					fmt.Sprintf("突破BOLL(%d,%s)上轨", n, fmtNum(k)), nil
			},
		},
		{
			ID: "boll_squeeze", Name: "布林带极度缩口", Category: "指标信号",
			Description: "布林上下轨带宽收窄，预示即将选择方向",
			Params: []BlockParamDef{
				{Key: "n", Label: "布林周期", Default: 20, Min: 10, Max: 60, Step: 5, Unit: "日", Integer: true},
				{Key: "width_pct", Label: "最大带宽", Default: 10.0, Min: 2.0, Max: 25.0, Step: 1.0, Unit: "%"},
			},
			ChartOverlay: "BOLL", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				w := p["width_pct"] / 100.0
				return fmt.Sprintf("boll_mid(%d) > 0 and (boll_up(%d, 2) - boll_dn(%d, 2)) / boll_mid(%d) <= %s", n, n, n, n, fmtNum(w)),
					fmt.Sprintf("BOLL(%d)缩口≤%s%%", n, fmtNum(p["width_pct"])), nil
			},
		},

		// -------------------- 短线结构 (5) --------------------
		{
			ID: "recent_zt", Name: "涨停基因(近期有涨停)", Category: "短线结构",
			Description: "近 N 个交易日内至少出现过指定次数的涨停板，股性活跃",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 10, Min: 2, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "min_count", Label: "最少涨停次数", Default: 1, Min: 1, Max: 10, Step: 1, Unit: "次", Integer: true},
			},
			HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n, mc := fmtInt(p["n"]), fmtInt(p["min_count"])
				if mc > n {
					return "", "", fmt.Errorf("涨停次数不能大于回看天数")
				}
				return fmt.Sprintf("count(is_zt, %d) >= %d", n, mc),
					fmt.Sprintf("近%d日至少%d次涨停", n, mc), nil
			},
		},
		{
			ID: "first_zt_pullback", Name: "涨停回调不破启动位", Category: "短线结构",
			Description: "近 N 日内有过涨停、今日未涨停且回踩不跌破最近涨停板开盘价",
			Params: []BlockParamDef{
				{Key: "lookback", Label: "回看天数", Default: 5, Min: 2, Max: 20, Step: 1, Unit: "日", Integer: true},
			},
			HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				lb := fmtInt(p["lookback"])
				return fmt.Sprintf("exist(is_zt, %d) and is_zt == 0 and close >= valuewhen(is_zt, open)", lb),
					fmt.Sprintf("近%d日涨停后回踩不破启动位", lb), nil
			},
		},
		{
			ID: "engulf_prev_bear", Name: "阳包阴反包", Category: "短线结构",
			Description: "昨日收阴线，今日放量阳线实体完全反包昨日开盘价",
			Params: []BlockParamDef{
				{Key: "vol_mult", Label: "量能倍数", Default: 1.0, Min: 0.5, Max: 3.0, Step: 0.1, Unit: "倍"},
			},
			HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				vm := p["vol_mult"]
				return fmt.Sprintf("ref(close, 1) < ref(open, 1) and close > open and open <= ref(close, 1) and close >= ref(open, 1) and volume >= ref(volume, 1) * %s", fmtNum(vm)),
					fmt.Sprintf("阳包阴反包(量≥昨%s倍)", fmtNum(vm)), nil
			},
		},
		{
			ID: "long_lower_shadow", Name: "长下影金针探底", Category: "短线结构",
			Description: "下影线长度明显大于实体且下影占全日跌幅显著，下方承接强",
			Params: []BlockParamDef{
				{Key: "shadow_ratio", Label: "下影/实体倍数", Default: 2.0, Min: 1.2, Max: 5.0, Step: 0.2, Unit: "倍"},
			},
			HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				sr := p["shadow_ratio"]
				return fmt.Sprintf("high > low and (min(open, close) - low) >= max(abs(close - open), close * 0.005) * %s and (min(open, close) - low) / (high - low) >= 0.5", fmtNum(sr)),
					fmt.Sprintf("长下影探底(下影≥%s倍实体)", fmtNum(sr)), nil
			},
		},
		{
			ID: "consec_up_days", Name: "连续 N 日上涨", Category: "短线结构",
			Description: "连续多日收涨（pct > 0），资金持续推升",
			Params: []BlockParamDef{
				{Key: "n", Label: "连涨天数", Default: 3, Min: 2, Max: 10, Step: 1, Unit: "日", Integer: true},
			},
			HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				return fmt.Sprintf("every(pct > 0, %d)", n),
					fmt.Sprintf("连续%d日上涨", n), nil
			},
		},

		// -------------------- 观澜原式 --------------------
		{
			ID: "td_yellow_trend", Name: "顶底·黄K多头启动", Category: "观澜原式",
			Description: "观澜原式顶底互斥锁存：黄K锁存启动多头，可只取刚翻黄当日",
			Params: []BlockParamDef{
				{Key: "just_turned", Label: "仅刚翻黄", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
			},
			ChartOverlay: "tdSignal", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				if fmtInt(p["just_turned"]) == 1 {
					return "td_yellow > 0 and ref(td_yellow, 1) == 0", "黄K刚翻黄", nil
				}
				return "td_yellow > 0", "顶底黄K多头启动", nil
			},
		},
		{
			ID: "td_yellow_out_block", Name: "顶底·黄转出警示", Category: "观澜原式",
			Description: "黄K锁存解除转出警示，可叠加收盘跌破 MA5 过滤盘中毛刺",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 1, Min: 1, Max: 20, Step: 1, Unit: "日", Integer: true},
				{Key: "require_below_ma5", Label: "需收盘破MA5", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
			},
			ChartOverlay: "tdSignal", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				if fmtInt(p["require_below_ma5"]) == 1 {
					return compileSignalLookback("(td_yellow_out > 0 and close < ma(close, 5))", "有效黄转出（破MA5）", n)
				}
				return compileSignalLookback("td_yellow_out > 0", "黄转出", n)
			},
		},
		{
			ID: "td_bottom_signal", Name: "顶底·底确认转折", Category: "观澜原式",
			Description: "回看窗口内出现底确认，可选择同时纳入弱反抽信号",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 1, Min: 1, Max: 20, Step: 1, Unit: "日", Integer: true},
				{Key: "include_weak_rec", Label: "纳入弱反抽", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
			},
			ChartOverlay: "tdSignal", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				if p["include_weak_rec"] == 1 {
					return compileSignalLookback("(td_bottom_confirm > 0 or td_weak_rec > 0)", "底确认或弱反抽", n)
				}
				return compileSignalLookback("td_bottom_confirm > 0", "底确认", n)
			},
		},
		{
			ID: "boxz_breakout_block", Name: "横盘突破Z·箱体突破☆", Category: "观澜原式",
			Description: "观澜原式箱体突破☆，可只取五线粘合的◆共振突破",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 5, Min: 1, Max: 60, Step: 1, Unit: "日", Integer: true},
				{Key: "resonance", Label: "仅限共振◆", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
				{Key: "require_yang", Label: "仅限阳线", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
				{Key: "min_break_pct", Label: "最小越顶幅度", Default: 0, Min: 0, Max: 10, Step: 0.5, Unit: "%"},
			},
			ChartOverlay: "boxZ", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				base, summary := "boxz_breakout > 0", "箱体突破☆"
				if fmtInt(p["resonance"]) == 1 {
					base, summary = "boxz_resonance > 0", "箱体共振突破◆"
				}
				pred := base
				if fmtInt(p["require_yang"]) == 1 {
					pred += " and close > open"
					summary += "（仅限阳线）"
				}
				if pct := p["min_break_pct"]; pct > 0 {
					pred += " and close >= boxz_upper * " + fmtNum(1+pct/100)
					summary += fmt.Sprintf("（越顶幅度≥%s%%）", fmtNum(pct))
				}
				if pred != base {
					pred = "(" + pred + ")"
				}
				return fmt.Sprintf("count(%s, %d) >= 1", pred, n), fmt.Sprintf("近%d日%s", n, summary), nil
			},
		},
		{
			ID: "pvol_heap_surge", Name: "完美量能·WMA5堆量上行", Category: "观澜原式",
			Description: "PVOL 的 WMA5 堆量倍数超过阈值且仍在上行，主升堆量特征",
			Params: []BlockParamDef{
				{Key: "threshold", Label: "堆量阈值", Default: 2.0, Min: 0.5, Max: 10.0, Step: 0.1, Unit: "倍"},
			},
			ChartPane: "perfectVol", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("pvol_heap_wma5 > %s and pvol_heap_wma5_up > 0", fmtNum(p["threshold"])),
					fmt.Sprintf("WMA5堆量>%s倍且上行", fmtNum(p["threshold"])), nil
			},
		},
		{
			ID: "pvol_liang_wang_block", Name: "完美量能·250 日量王", Category: "观澜原式",
			Description: "回看窗口内出现完美量能的 250 日量王信号（含当日，非全历史天量）",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 1, Min: 1, Max: 20, Step: 1, Unit: "日", Integer: true},
				{Key: "exclude_prev_oneword", Label: "排除前日一字板", Default: 0, Min: 0, Max: 1, Step: 1, Integer: true},
			},
			ChartPane: "perfectVol", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				n := fmtInt(p["n"])
				if fmtInt(p["exclude_prev_oneword"]) == 1 {
					return compileSignalLookback("(pvol_liang_wang > 0 and ref(high, 1) > ref(low, 1))", "250 日量王（排除前日一字板）", n)
				}
				return compileSignalLookback("pvol_liang_wang > 0", "250 日量王", n)
			},
		},
		{
			ID: "pvol_fake_yin_block", Name: "完美量能·假阴真阳", Category: "观澜原式",
			Description: "回看窗口内出现收盘低于开盘、同时高于前收的交易日",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 1, Min: 1, Max: 20, Step: 1, Unit: "日", Integer: true},
				{Key: "min_pct", Label: "最小涨幅", Default: 0, Min: 0, Max: 10, Step: 0.5, Unit: "%"},
				{Key: "max_drop_pct", Label: "最大实体跌幅（0不限）", Default: 0, Min: 0, Max: 15, Step: 0.5, Unit: "%"},
			},
			ChartPane: "perfectVol", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				const base = "pvol_fake_yin > 0"
				pred, summary := base, "假阴真阳"
				if pct := p["min_pct"]; pct > 0 {
					pred += " and pct >= " + fmtNum(pct)
					summary += fmt.Sprintf("（涨幅≥%s%%）", fmtNum(pct))
				}
				if drop := p["max_drop_pct"]; drop > 0 {
					pred += " and open > 0 and (open - close) / open * 100 <= " + fmtNum(drop)
					summary += fmt.Sprintf("（实体跌幅≤%s%%）", fmtNum(drop))
				}
				if pred != base {
					pred = "(" + pred + ")"
				}
				return compileSignalLookback(pred, summary, fmtInt(p["n"]))
			},
		},
		{
			ID: "fish_golden_cross", Name: "捕捞季节·有效金叉", Category: "观澜原式",
			Description: "回看窗口内出现有效金叉，可按当日 XYS1 与开口差过滤",
			Params: []BlockParamDef{
				{Key: "n", Label: "回看天数", Default: 1, Min: 1, Max: 20, Step: 1, Unit: "日", Integer: true},
				{Key: "max_xys1", Label: "XYS1上限（10不限）", Default: 10, Min: -10, Max: 10, Step: 0.5},
				{Key: "min_spread", Label: "最小开口差", Default: 0.02, Min: 0.02, Max: 1, Step: 0.02},
			},
			ChartPane: "fish", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				expr, summary := "fish_gold > 0", "当日捕捞有效金叉"
				if n := fmtInt(p["n"]); n > 1 {
					expr = fmt.Sprintf("count(fish_gold > 0, %d) >= 1", n)
					summary = fmt.Sprintf("近 %d 日出现捕捞有效金叉", n)
				}
				if mx := p["max_xys1"]; mx < 10 {
					expr += fmt.Sprintf(" and fish_xys1 <= %g", mx)
					summary += fmt.Sprintf("，当日 XYS1≤%g", mx)
				}
				if spread := p["min_spread"]; spread > 0.02 {
					expr += fmt.Sprintf(" and (fish_xys1 - fish_xys2) >= %g", spread)
					summary += fmt.Sprintf("，当日开口差≥%g", spread)
				}
				return expr, summary, nil
			},
		},
		{
			ID: "fish_big_fish_block", Name: "捕捞季节·大鱼彩柱", Category: "观澜原式",
			Description: "捕捞季节四档叠柱达到指定档位（3=大鱼，4=绿柱）",
			Params: []BlockParamDef{
				{Key: "min_level", Label: "最低叠柱档位", Default: 3, Min: 1, Max: 4, Step: 1, Unit: "档", Integer: true},
			},
			ChartPane: "fish", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("fish_level >= %d", fmtInt(p["min_level"])),
					fmt.Sprintf("捕捞季节叠柱≥%d档", fmtInt(p["min_level"])), nil
			},
		},

		// -------------------- 超级图表通用指标 (6) --------------------
		{
			ID: "supertrend_bull", Name: "超级趋势·翻多站稳", Category: "指标信号",
			Description: "超级趋势方向为正（多头），价站稳多头止损轨",
			Params: []BlockParamDef{
				{Key: "n", Label: "周期", Default: 10, Min: 2, Max: 100, Step: 1, Unit: "日", Integer: true},
				{Key: "mult", Label: "ATR倍数", Default: 3.0, Min: 0.5, Max: 10.0, Step: 0.5, Unit: "倍"},
			},
			ChartOverlay: "supertrend", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("supertrend_dir(%d, %s) > 0", fmtInt(p["n"]), fmtNum(p["mult"])),
					fmt.Sprintf("超级趋势(%d,%s)翻多", fmtInt(p["n"]), fmtNum(p["mult"])), nil
			},
		},
		{
			ID: "vwap_above", Name: "VWAP·站上成交量加权均价", Category: "指标信号",
			Description: "收盘价站上滚动成交量加权均价，当日偏强",
			Params: []BlockParamDef{
				{Key: "n", Label: "周期", Default: 20, Min: 2, Max: 250, Step: 5, Unit: "日", Integer: true},
			},
			ChartOverlay: "vwap", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("close >= vwap(%d)", fmtInt(p["n"])),
					fmt.Sprintf("站上%d日VWAP", fmtInt(p["n"])), nil
			},
		},
		{
			ID: "donchian_breakout", Name: "唐奇安通道·突破上轨", Category: "指标信号",
			Description: "收盘价突破前一日唐奇安通道上轨",
			Params: []BlockParamDef{
				{Key: "n", Label: "周期", Default: 20, Min: 2, Max: 250, Step: 5, Unit: "日", Integer: true},
			},
			ChartOverlay: "donchian", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("close > ref(donchian_up(%d), 1)", fmtInt(p["n"])),
					fmt.Sprintf("突破%d日唐奇安上轨", fmtInt(p["n"])), nil
			},
		},
		{
			ID: "bbi_bull_turn", Name: "BBI多空指标·站上且上拐", Category: "指标信号",
			Description:  "收盘站上 BBI 且 BBI 较前一日上行",
			ChartOverlay: "bbi", HistoryMode: HistoryPointInTime,
			compile: func(_ map[string]float64) (string, string, error) {
				return "close >= bbi(3, 6, 12, 24) and bbi(3, 6, 12, 24) > ref(bbi(3, 6, 12, 24), 1)", "站上BBI且上拐", nil
			},
		},
		{
			ID: "dmi_bull_strength", Name: "DMI趋向·多头占优且ADX走强", Category: "指标信号",
			Description: "+DI 高于 -DI 且 ADX 达到强度下限，多头趋势占优",
			Params: []BlockParamDef{
				{Key: "n", Label: "周期", Default: 14, Min: 2, Max: 100, Step: 1, Unit: "日", Integer: true},
				{Key: "adx_min", Label: "ADX下限", Default: 20, Min: 0, Max: 100, Step: 5},
			},
			ChartPane: "dmi", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("dmi_pdi(%d) > dmi_mdi(%d) and dmi_adx(%d) >= %s", fmtInt(p["n"]), fmtInt(p["n"]), fmtInt(p["n"]), fmtNum(p["adx_min"])),
					fmt.Sprintf("DMI多头(ADX≥%s)", fmtNum(p["adx_min"])), nil
			},
		},
		{
			ID: "cci_oversold_rebound", Name: "CCI顺势指标·超卖上穿拐点", Category: "指标信号",
			Description: "CCI 自低位上穿阈值，超卖拐点信号",
			Params: []BlockParamDef{
				{Key: "n", Label: "周期", Default: 14, Min: 2, Max: 100, Step: 1, Unit: "日", Integer: true},
				{Key: "level", Label: "上穿阈值", Default: -100, Min: -500, Max: 500, Step: 10},
			},
			ChartPane: "cci", HistoryMode: HistoryPointInTime,
			compile: func(p map[string]float64) (string, string, error) {
				return fmt.Sprintf("cross(cci(%d), %s)", fmtInt(p["n"]), fmtNum(p["level"])),
					fmt.Sprintf("CCI(%d)上穿%s", fmtInt(p["n"]), fmtNum(p["level"])), nil
			},
		},
	}

	for i := range raw {
		expr, _, err := raw[i].Compile(nil)
		if err == nil {
			raw[i].DefaultExpr = expr
		}
	}
	return raw
}()

var patternBlockIndex = func() map[string]PatternBlock {
	m := make(map[string]PatternBlock, len(patternBlocks))
	for _, b := range patternBlocks {
		m[b.ID] = b
	}
	return m
}()

// attachBlockGlossary 按 ChartOverlay/ChartPane 挂载单真源术语词条深拷贝（含 Summary/FormulaHint/Caveat）。
func attachBlockGlossary(b PatternBlock) PatternBlock {
	if b.Glossary != nil {
		g := cloneTermGlossary(*b.Glossary)
		b.Glossary = &g
		return b
	}
	for _, key := range []string{b.ChartOverlay, b.ChartPane} {
		if key == "" {
			continue
		}
		if g, ok := TermGlossaryLookup(key); ok {
			b.Glossary = &g
			return b
		}
	}
	return b
}

// Blocks 返回全部内置中文形态积木目录（术语词条深拷贝挂载）。
func Blocks() []PatternBlock {
	out := make([]PatternBlock, len(patternBlocks))
	for i, b := range patternBlocks {
		out[i] = attachBlockGlossary(b)
	}
	return out
}

// BlockByID 按 ID 查找形态积木（术语词条深拷贝挂载）。
func BlockByID(id string) (PatternBlock, bool) {
	b, ok := patternBlockIndex[strings.TrimSpace(id)]
	if !ok {
		return PatternBlock{}, false
	}
	return attachBlockGlossary(b), true
}
