package contract

// 指标注册表（阶段 1，R-WB-205/206 规格《指标带前一交易日》FR-01）。
//
// 指标名、单位、精度、对比口径与好坏方向只写在 contracts/indicators.json；
// 这里给 Go 侧一份等值清单，供数据包按 id 组装与校验，G1 测试逐字段对照样例文件，
// 两边不会各写一份还悄悄漂移。前端直接读同一份 JSON，不另写字表。

import (
	"encoding/json"
	"fmt"
	"regexp"
)

const (
	// ComparePrevClose 前一交易日终值。
	ComparePrevClose = "prev_close"
	// ComparePrevSameTime 前一交易日同一时刻的累计值。
	ComparePrevSameTime = "prev_same_time"

	// HigherIsUp 数值变大偏好。
	HigherIsUp = "up"
	// HigherIsDown 数值变小偏好。
	HigherIsDown = "down"
	// HigherIsNone 不判断好坏，只看变化。
	HigherIsNone = "none"
)

// IndicatorDef 一个指标的元数据。字段与 contracts/indicators.json 的键一一对应。
type IndicatorDef struct {
	ID          string `json:"id"`
	Panel       string `json:"panel"`
	Label       string `json:"label"`
	Unit        string `json:"unit"`
	Precision   int    `json:"precision"`
	CompareMode string `json:"compare_mode"`
	HigherIs    string `json:"higher_is"`
	Source      string `json:"source"`
}

// IndicatorRegistry contracts/indicators.json 的顶层结构。
type IndicatorRegistry struct {
	Rule       string         `json:"rule"`
	Maintainer string         `json:"maintainer"`
	Indicators []IndicatorDef `json:"indicators"`
}

// IndicatorDefinitions 返回首批 11 个指标的元数据（与 contracts/indicators.json 一致）。
// 顺序就是面板与模型看到的顺序。
func IndicatorDefinitions() []IndicatorDef {
	return []IndicatorDef{
		{ID: "zt_count", Panel: "sentiment", Label: "涨停数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财涨停池（GetPoolSnapshot）"},
		{ID: "zb_count", Panel: "sentiment", Label: "炸板数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsDown, Source: "东财炸板池（GetPoolSnapshot）"},
		{ID: "dt_count", Panel: "sentiment", Label: "跌停数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsDown, Source: "东财跌停池（GetPoolSnapshot）"},
		{ID: "seal_rate", Panel: "sentiment", Label: "封板率", Unit: UnitPercent, Precision: 1, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财涨停池/炸板池（GetPoolSnapshot）"},
		{ID: "max_board", Panel: "sentiment", Label: "最高板", Unit: UnitBoard, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财涨停池（GetPoolSnapshot）"},
		{ID: "up_count", Panel: "breadth", Label: "上涨家数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财全市场快照（GetMarketOverview）· 历史取本地复盘批次"},
		{ID: "flat_count", Panel: "breadth", Label: "平盘家数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsNone, Source: "东财全市场快照（GetMarketOverview）· 历史取本地复盘批次"},
		{ID: "down_count", Panel: "breadth", Label: "下跌家数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsDown, Source: "东财全市场快照（GetMarketOverview）· 历史取本地复盘批次"},
		{ID: "median_pct", Panel: "breadth", Label: "涨跌中位数", Unit: UnitPercent, Precision: 2, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财全市场快照（GetMarketOverview）"},
		{ID: "amount_total", Panel: "markettemp", Label: "两市成交额", Unit: UnitYuan, Precision: 0, CompareMode: ComparePrevSameTime, HigherIs: HigherIsNone, Source: "东财分时 trends2（GetMarketTrend）"},
		{ID: "sh_index_pct", Panel: "markettemp", Label: "上证指数涨幅", Unit: UnitPercent, Precision: 2, CompareMode: ComparePrevSameTime, HigherIs: HigherIsUp, Source: "东财分时 trends2（GetMarketTrend）"},
	}
}

var indicatorIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ValidateIndicatorRegistry 校验注册表结构：必填字段、id 唯一且为小写蛇形、
// panel/compare_mode/higher_is 取值合法、precision 非负且不超过 6、unit 在 C04 词表内。
// 返回按文件顺序排列的指标清单。
func ValidateIndicatorRegistry(raw []byte) ([]IndicatorDef, error) {
	var reg IndicatorRegistry
	if err := json.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("指标注册表不是合法 JSON：%w", err)
	}
	if len(reg.Indicators) == 0 {
		return nil, fmt.Errorf("指标注册表没有 indicators 数组")
	}
	seen := make(map[string]bool, len(reg.Indicators))
	for i, d := range reg.Indicators {
		pos := fmt.Sprintf("indicators[%d]", i)
		if d.ID == "" {
			return nil, fmt.Errorf("%s 缺 id", pos)
		}
		if !indicatorIDPattern.MatchString(d.ID) {
			return nil, fmt.Errorf("%s id=%q 不是小写蛇形（^[a-z][a-z0-9_]*$）", pos, d.ID)
		}
		if seen[d.ID] {
			return nil, fmt.Errorf("%s id=%q 重复", pos, d.ID)
		}
		seen[d.ID] = true
		if d.Panel == "" {
			return nil, fmt.Errorf("%s（%s）缺 panel", pos, d.ID)
		}
		if d.Label == "" {
			return nil, fmt.Errorf("%s（%s）缺 label", pos, d.ID)
		}
		if d.Unit == "" {
			return nil, fmt.Errorf("%s（%s）缺 unit", pos, d.ID)
		}
		if !UnitKnown(d.Unit) {
			return nil, fmt.Errorf("%s（%s）unit=%q 不在 units.json 词表内", pos, d.ID, d.Unit)
		}
		if d.Precision < 0 || d.Precision > 6 {
			return nil, fmt.Errorf("%s（%s）precision=%d 超出 0–6", pos, d.ID, d.Precision)
		}
		if d.CompareMode != ComparePrevClose && d.CompareMode != ComparePrevSameTime {
			return nil, fmt.Errorf("%s（%s）compare_mode=%q 不是 %s/%s", pos, d.ID, d.CompareMode, ComparePrevClose, ComparePrevSameTime)
		}
		if d.HigherIs != HigherIsUp && d.HigherIs != HigherIsDown && d.HigherIs != HigherIsNone {
			return nil, fmt.Errorf("%s（%s）higher_is=%q 不是 up/down/none", pos, d.ID, d.HigherIs)
		}
		if d.Source == "" {
			return nil, fmt.Errorf("%s（%s）缺 source", pos, d.ID)
		}
	}
	return reg.Indicators, nil
}
