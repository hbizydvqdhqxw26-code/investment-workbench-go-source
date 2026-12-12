package contract

// 单位（C04）：包里只放基本单位，换算成亿或万只在视图格式化时做。
// 词表与字段基本单位表以 contracts/vectors/units.json 为准，G1 测试逐项对照本文件。
const (
	UnitYuan            = "元"
	UnitLot             = "手"
	UnitShare           = "股"
	UnitPercent         = "百分数（3.5 表示 3.5%）"
	UnitPercentagePoint = "百分点"
	UnitTimes           = "倍"
	UnitHouse           = "家"
	UnitItem            = "只"
	UnitCall            = "次"
	UnitDay             = "天"
	UnitBoard           = "板"
	UnitRecord          = "条"
	UnitPoint           = "点"
)

// UnitVocabulary 返回合法单位值，顺序与 units.json 的 vocabulary 相同。
func UnitVocabulary() []string {
	return []string{UnitYuan, UnitLot, UnitShare, UnitPercent, UnitPercentagePoint, UnitTimes, UnitHouse, UnitItem, UnitCall, UnitDay, UnitBoard, UnitRecord, UnitPoint}
}

// BaseUnits 返回字段到基本单位的对应，内容与 units.json 的 base 相同。
// 返回副本，调用方改了不会影响其它消费者。
func BaseUnits() map[string]string {
	return map[string]string{
		"price":            UnitYuan,
		"change_amount":    UnitYuan,
		"amount":           UnitYuan,
		"volume":           UnitLot,
		"orderbook_volume": UnitLot,
		"pct":              UnitPercent,
		"amp":              UnitPercent,
		"turnover":         UnitPercent,
		"market_cap":       UnitYuan,
		"net_inflow":       UnitYuan,
		"volume_ratio":     UnitTimes,
	}
}

// UnitKnown 判断单位值是否在词表内。
func UnitKnown(unit string) bool {
	for _, u := range UnitVocabulary() {
		if u == unit {
			return true
		}
	}
	return false
}
