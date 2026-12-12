package market

type BreadthHistoryDay struct {
	Date       string   `json:"date"`
	Up         int      `json:"up"`
	Down       int      `json:"down"`
	Flat       int      `json:"flat"`
	Sample     int      `json:"sample"`
	BinCounts  []int    `json:"bin_counts,omitempty"` // msBreadthBinDefs order; 11 bins sum to Sample.
	Source     string   `json:"source"`               // 腾讯全市场 / 统一数据批次 / 采集池
	Status     string   `json:"status"`               // ok / partial
	AsOf       string   `json:"as_of,omitempty"`
	FetchedAt  string   `json:"fetched_at,omitempty"`
	Universe   int      `json:"universe,omitempty"`
	Quoted     int      `json:"quoted,omitempty"`
	Phase      string   `json:"phase,omitempty"`
	Note       string   `json:"note,omitempty"`
	AmountYuan *float64 `json:"amount_yuan,omitempty"`
	MedianPct  *float64 `json:"median_pct,omitempty"`
}

type BreadthHistory struct {
	Days  []BreadthHistoryDay `json:"days"`
	Error string              `json:"error,omitempty"`
}

type IndexQuoteItem struct {
	Provider  string  `json:"provider,omitempty"`
	AsOf      string  `json:"as_of,omitempty"`
	FetchedAt string  `json:"fetched_at,omitempty"`
	SecuCode  string  `json:"secu_code"` // 指数代码
	SecuName  string  `json:"secu_name"` // 指数名称
	LastPx    float64 `json:"last_px"`   // 最新价格
	Change    float64 `json:"change"`    // 涨跌幅(小数, 如0.0152=1.52%)
	ChangePx  float64 `json:"change_px"` // 涨跌点数
}

type BKConstituentStock struct {
	Code             string  `json:"code"`             // 股票代码
	Name             string  `json:"name"`             // 股票名称
	Price            float64 `json:"price"`            // 最新价
	ChangePercent    float64 `json:"changePercent"`    // 涨跌幅 %
	Change           float64 `json:"change"`           // 涨跌额
	Volume           float64 `json:"volume"`           // 成交量（手）
	DealAmount       float64 `json:"dealAmount"`       // 成交额（元）
	TurnoverRate     float64 `json:"turnoverRate"`     // 换手率 %
	VolumeRatio      float64 `json:"volumeRatio"`      // 量比
	FlowMarketCap    float64 `json:"flowMarketCap"`    // 流通市值（元）
	TotalMarketCap   float64 `json:"totalMarketCap"`   // 总市值（元）
	PERatio          float64 `json:"peRatio"`          // 动态市盈率（东财 f9）
	PBRatio          float64 `json:"pbRatio"`          // 市净率（东财 f23）
	MainNetInflow    float64 `json:"mainNetInflow"`    // 主力净流入（元）
	MainNetInflowPct float64 `json:"mainNetInflowPct"` // 主力净流入占比 %
	// 涨停价与是否涨停：口径见 market.LimitPriceFor（R-WB-357），按 ST/板块/日期判，不按涨幅阈值
	LimitPrice float64 `json:"limitPrice"`
	LimitUp    bool    `json:"limitUp"`
}
