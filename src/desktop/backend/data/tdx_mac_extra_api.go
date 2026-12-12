package data

// MACBoardListItem MAC 板块列表项（含板块指数与代表个股）
type MACBoardListItem struct {
	Market      uint16  `md:"-"`
	Code        string  `md:"板块代码"`
	Name        string  `md:"板块名称"`
	Price       float64 `md:"板块指数"`
	RiseSpeed   float64 `md:"涨速"`
	SymbolCode  string  `md:"代表股代码"`
	SymbolName  string  `md:"代表股名称"`
	SymbolPrice float64 `md:"代表股价格"`
}

// MACBoardMemberQuote MAC 板块成分股报价
type MACBoardMemberQuote struct {
	Market       uint16  `md:"-"`
	Symbol       string  `md:"股票代码"`
	Name         string  `md:"股票名称"`
	Close        float64 `md:"最新价"`
	ChangePct    float64 `md:"涨跌幅(%)"`
	TurnoverRate float64 `md:"换手率(%)"`
	VolumeRatio  float64 `md:"量比"`
	PETTM        float64 `md:"PE(TTM)"`
	Amount       float64 `md:"成交额(元)"`
}

// MACMarketMonitorItem MAC 市场监控（异动）条目
type MACMarketMonitorItem struct {
	Index       uint16 `md:"序号"`
	Market      uint16 `md:"-"`
	Code        string `md:"代码"`
	Name        string `md:"名称"`
	Time        string `md:"时间"`
	Desc        string `md:"异动描述"`
	Value       string `md:"异动值"`
	UnusualType uint8  `md:"异动类型码"`
}

// MACSymbolInfoData MAC 单只股票盘口摘要
type MACSymbolInfoData struct {
	StockCode     string  `md:"股票代码"`
	Name          string  `md:"股票名称"`
	DateTime      string  `md:"数据时间"`
	PreClose      float64 `md:"昨收"`
	Open          float64 `md:"今开"`
	High          float64 `md:"最高"`
	Low           float64 `md:"最低"`
	Close         float64 `md:"最新"`
	ChangePct     float64 `md:"涨跌幅(%)"`
	Momentum      float64 `md:"涨速"`
	Vol           uint32  `md:"成交量"`
	Amount        float64 `md:"成交额(元)"`
	InsideVolume  uint32  `md:"内盘"`
	OutsideVolume uint32  `md:"外盘"`
	Turnover      float64 `md:"换手率(%)"`
	VR            float64 `md:"量比"`
	Avg           float64 `md:"均价"`
}

// ---------- 工具处理函数 ----------
