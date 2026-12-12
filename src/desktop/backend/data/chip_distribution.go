package data

// ChipBin 表示某个价位区间的筹码占比/数量（用于筹码图/筹码分布）。
type ChipBin struct {
	Price float64 `json:"price"` // 价位（使用该 bin 的中心价）
	Vol   float64 `json:"vol"`   // 该价位筹码量（相对量，来源于成交量累计）
	Ratio float64 `json:"ratio"` // 占比（Vol / SumVol）
}

// ChipDistributionResult 输出给前端/AI 的筹码分布结果。
type ChipDistributionResult struct {
	StockCode   string    `json:"stockCode"`
	Days        int       `json:"days"`
	Bins        int       `json:"bins"`
	Current     float64   `json:"current"`     // 最新收盘价（取最后一根 K）
	AvgCost     float64   `json:"avgCost"`     // 平均成本（加权均价）
	ProfitRatio float64   `json:"profitRatio"` // 获利筹码占比（价位 <= Current）
	MinPrice    float64   `json:"minPrice"`
	MaxPrice    float64   `json:"maxPrice"`
	SumVol      float64   `json:"sumVol"`
	Items       []ChipBin `json:"items"`
}

// ChipDistributionCalculator 使用历史 K 线 + 换手率近似计算筹码分布：
//   - 用换手率对历史筹码做衰减（保留比例 = 1 - turnover）
//   - 将当日成交量按以「成本中枢」为中心的高斯核落在 [low, high] 与各 bin 的交集上；
//     成本中枢优先为日 VWAP（成交额/成交量），否则典型价 (H+L+C)/3 等，与前端 StockLightweightKlineChart 一致。
//
// 该方法是工程上常用近似（无需依赖第三方“筹码”私有接口）。
type ChipDistributionCalculator struct{}
