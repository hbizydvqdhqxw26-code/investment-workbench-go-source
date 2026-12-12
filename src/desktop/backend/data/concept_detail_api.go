package data

// @Author spark
// @Date 2026/8/6
// @Desc 同花顺概念详情页数据抓取
// -----------------------------------------------------------------------------------

// ConceptPlate 概念板块字典项
type ConceptPlate struct {
	Code string `json:"code"` // 概念代码，如 307550
	Name string `json:"name"` // 概念名称，如 冰雪产业
}

// IndustryPlate 行业板块字典项
type IndustryPlate struct {
	Code string `json:"code"` // 行业代码，如 881121
	Name string `json:"name"` // 行业名称，如 半导体
}
