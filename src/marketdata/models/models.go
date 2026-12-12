package models

import "time"

// LhbSeatItem 龙虎榜单个席位（营业部/机构）买卖明细
type LhbSeatItem struct {
	OperateDeptName string  `json:"operateDeptName"` // 营业部/席位名称
	Buy             float64 `json:"buy"`             // 买入金额（元）
	Sell            float64 `json:"sell"`            // 卖出金额（元）
	Net             float64 `json:"net"`             // 净额（元）
	BuyRatio        float64 `json:"buyRatio"`        // 买入占总成交比例
	SellRatio       float64 `json:"sellRatio"`       // 卖出占总成交比例
	SeatType        string  `json:"seatType"`        // 席位类型：机构/北向资金/游资/散户/量化/营业部
	HotMoneyName    string  `json:"hotMoneyName"`    // 命中的游资昵称/席位标签（普通营业部为空）
	Tier            string  `json:"tier"`            // 游资量级/梯队（如"元老级百亿"）
	Style           string  `json:"style"`           // 操作风格描述
	RiskLevel       string  `json:"riskLevel"`       // 风险等级
}

// LhbHotMoneyStockAction 游资在单只股票上的动向
type LhbHotMoneyStockAction struct {
	StockCode  string  `json:"stockCode"`
	StockName  string  `json:"stockName"`
	ChangeRate float64 `json:"changeRate"` // 当日涨跌幅(%)
	ClosePrice float64 `json:"closePrice"`
	Buy        float64 `json:"buy"`  // 该游资此股买入金额（元）
	Sell       float64 `json:"sell"` // 该游资此股卖出金额（元）
	Net        float64 `json:"net"`
}

// LhbHotMoneyActivity 单个游资当日全部动向
type LhbHotMoneyActivity struct {
	HotMoneyName string                   `json:"hotMoneyName"`
	Tier         string                   `json:"tier"`
	Style        string                   `json:"style"`
	RiskLevel    string                   `json:"riskLevel"`
	TotalBuy     float64                  `json:"totalBuy"` // 当日合计买入（元）
	TotalSell    float64                  `json:"totalSell"`
	Stocks       []LhbHotMoneyStockAction `json:"stocks"`
}

// LhbInstitutionStockAction 机构席位在单只股票上的动向
type LhbInstitutionStockAction struct {
	StockCode  string  `json:"stockCode"`
	StockName  string  `json:"stockName"`
	ChangeRate float64 `json:"changeRate"`
	BuyCount   int     `json:"buyCount"`  // 买入侧机构席位数
	SellCount  int     `json:"sellCount"` // 卖出侧机构席位数
	Buy        float64 `json:"buy"`       // 机构合计买入（元）
	Sell       float64 `json:"sell"`
	Net        float64 `json:"net"`
}

// LhbDeptCrossActivity 同一营业部当日在多只龙虎榜个股上的买卖汇总（用于席位交叉比对与换仓线索）
type LhbDeptCrossActivity struct {
	OperateDeptName string                   `json:"operateDeptName"`
	SeatType        string                   `json:"seatType"`               // 游资/量化/散户/营业部
	HotMoneyName    string                   `json:"hotMoneyName,omitempty"` // 命中的游资/量化/散户标签（普通营业部为空）
	StockCount      int                      `json:"stockCount"`             // 涉及不同上榜股数
	BuyStockCount   int                      `json:"buyStockCount"`          // 有买入的上榜股数
	SellStockCount  int                      `json:"sellStockCount"`         // 有卖出的上榜股数
	IsTwoWay        bool                     `json:"isTwoWay"`               // 是否同时出现在不同股票的净买与净卖侧（换仓线索）
	TotalBuy        float64                  `json:"totalBuy"`               // 当日合计买入（元）
	TotalSell       float64                  `json:"totalSell"`              // 当日合计卖出（元）
	Net             float64                  `json:"net"`                    // 合计净买（元）
	Stocks          []LhbHotMoneyStockAction `json:"stocks"`
}

// LhbDailySummary 当日龙虎榜游资/机构动向汇总
type LhbDailySummary struct {
	Date                string                      `json:"date"`
	StockCount          int                         `json:"stockCount"` // 当日上榜个股数
	HotMoneyActivities  []LhbHotMoneyActivity       `json:"hotMoneyActivities"`
	InstitutionActions  []LhbInstitutionStockAction `json:"institutionActions"`
	DeptCrossActivities []LhbDeptCrossActivity      `json:"deptCrossActivities,omitempty"`
}

type LhbSeatDetailData struct {
	StockCode   string        `json:"stockCode"`
	TradeDate   string        `json:"tradeDate"`
	Explanation string        `json:"explanation"` // 上榜原因
	ChangeRate  float64       `json:"changeRate"`  // 当日涨跌幅(%)
	ClosePrice  float64       `json:"closePrice"`
	AccumAmount float64       `json:"accumAmount"` // 市场总成交额
	BuySeats    []LhbSeatItem `json:"buySeats"`
	SellSeats   []LhbSeatItem `json:"sellSeats"`
}

type LongTigerRankData struct {
	ACCUMAMOUNT      float64 `json:"ACCUM_AMOUNT"`
	BILLBOARDBUYAMT  float64 `json:"BILLBOARD_BUY_AMT"`
	BILLBOARDDEALAMT float64 `json:"BILLBOARD_DEAL_AMT"`
	BILLBOARDNETAMT  float64 `json:"BILLBOARD_NET_AMT"`
	BILLBOARDSELLAMT float64 `json:"BILLBOARD_SELL_AMT"`
	CHANGERATE       float64 `json:"CHANGE_RATE"`
	CLOSEPRICE       float64 `json:"CLOSE_PRICE"`
	DEALAMOUNTRATIO  float64 `json:"DEAL_AMOUNT_RATIO"`
	DEALNETRATIO     float64 `json:"DEAL_NET_RATIO"`
	EXPLAIN          string  `json:"EXPLAIN"`
	EXPLANATION      string  `json:"EXPLANATION"`
	FREEMARKETCAP    float64 `json:"FREE_MARKET_CAP"`
	SECUCODE         string  `json:"SECUCODE" gorm:"index"`
	SECURITYCODE     string  `json:"SECURITY_CODE"`
	SECURITYNAMEABBR string  `json:"SECURITY_NAME_ABBR"`
	SECURITYTYPECODE string  `json:"SECURITY_TYPE_CODE"`
	TRADEDATE        string  `json:"TRADE_DATE" gorm:"index"`
	TURNOVERRATE     float64 `json:"TURNOVERRATE"`
}

func (l LongTigerRankData) TableName() string {
	return "long_tiger_rank"
}

// BKFundFlow 板块资金流向数据
type BKFundFlow struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	Code      string    `json:"code" gorm:"size:20;index:idx_bk_code_time"`           // 板块代码 BK0475
	Name      string    `json:"name" gorm:"size:50"`                                  // 板块名称
	NetInflow int64     `json:"netInflow"`                                            // 主力净流入金额（元）
	SnapTime  string    `json:"snapTime" gorm:"size:19;index:idx_bk_code_time;index"` // 快照时间 YYYY-MM-DD HH:MM:SS
	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
}

func (BKFundFlow) TableName() string {
	return "bk_fund_flow"
}

// BKFundFlowPoint 板块资金流向数据点（前端折线图用）
type BKFundFlowPoint struct {
	SnapTime  string `json:"snapTime"`
	NetInflow int64  `json:"netInflow"`
}

// ConceptFundFlow 概念资金流向数据
type ConceptFundFlow struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	Code      string    `json:"code" gorm:"size:20;index:idx_concept_code_time"`           // 概念代码
	Name      string    `json:"name" gorm:"size:50"`                                       // 概念名称
	NetInflow int64     `json:"netInflow"`                                                 // 主力净流入金额（元）
	SnapTime  string    `json:"snapTime" gorm:"size:19;index:idx_concept_code_time;index"` // 快照时间 YYYY-MM-DD HH:MM:SS
	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
}

func (ConceptFundFlow) TableName() string {
	return "concept_fund_flow"
}

// FundFlowDaily 板块/概念主力资金的日度收盘值，永久保留。
// 由盘中快照（bk_fund_flow / concept_fund_flow）汇总而来：每个交易日每个板块取连续竞价开始以后
// 最后一次采集的值。源只给当日累计值、不给行情时点，所以 LastSnapTime 是本机采集时刻；
// Complete 表示那次采集已在下午收盘之后，值可视为当日终值，否则是盘中最后看到的值。
type FundFlowDaily struct {
	ID           uint      `json:"id" gorm:"primarykey"`
	BoardType    string    `json:"boardType" gorm:"size:10;uniqueIndex:idx_fund_flow_daily_key,priority:1"` // industry / concept
	Code         string    `json:"code" gorm:"size:20;uniqueIndex:idx_fund_flow_daily_key,priority:2"`
	Name         string    `json:"name" gorm:"size:50"`
	TradeDate    string    `json:"tradeDate" gorm:"size:10;uniqueIndex:idx_fund_flow_daily_key,priority:3;index"` // YYYY-MM-DD
	NetInflow    int64     `json:"netInflow"`                                                                     // 主力净流入（元），当日累计
	LastSnapTime string    `json:"lastSnapTime" gorm:"size:19"`                                                   // 取值所用快照的采集时刻
	Complete     bool      `json:"complete"`                                                                      // 采集时刻是否已在下午收盘之后
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (FundFlowDaily) TableName() string {
	return "fund_flow_daily"
}

// IntradayMarketSample 盘中每 5 分钟留存一次的全市场广度与四池计数，永久保留（每天约 50 行）。
// 用途是「今天此刻 vs 前一交易日同一时刻」：收盘值别处已有，盘中值不留就永远只能比昨收。
// Minute 是采样时刻所在的 5 分钟格（当天第几分钟，取整到 5）。源没取到的字段存 NULL，不拿 0 顶；
// 广度来自全市场快照，四池来自东财池子，两路各自记取数时刻（BreadthAsOf / PoolFetchedAt）。
type IntradayMarketSample struct {
	ID            uint      `json:"id" gorm:"primarykey"`
	TradeDate     string    `json:"tradeDate" gorm:"size:10;uniqueIndex:idx_intraday_market_sample_key,priority:1"` // YYYY-MM-DD
	Minute        int       `json:"minute" gorm:"uniqueIndex:idx_intraday_market_sample_key,priority:2"`
	Up            *int      `json:"up"`
	Down          *int      `json:"down"`
	Flat          *int      `json:"flat"`
	Sample        *int      `json:"sample"`    // 参与涨跌统计的只数（= 涨 + 平 + 跌）
	Median        *float64  `json:"median"`    // 全市场涨跌幅中位数（百分数）
	LimitUp       *int      `json:"limitUp"`   // 快照按涨幅数出的涨停只数（与涨停池口径不同）
	LimitDown     *int      `json:"limitDown"` // 快照按跌幅数出的跌停只数
	AmountTotal   *float64  `json:"amountTotal"`
	ShIndexPct    *float64  `json:"shIndexPct"`
	ZT            *int      `json:"zt"`
	ZB            *int      `json:"zb"`
	DT            *int      `json:"dt"`
	LianBan       *int      `json:"lianBan"`
	SealRate      *float64  `json:"sealRate"`
	MaxBoard      *int      `json:"maxBoard"`
	YRate         *float64  `json:"yRate"` // 昨涨停今日晋级率（百分数）
	BreadthAsOf   string    `json:"breadthAsOf" gorm:"size:19"`
	PoolFetchedAt string    `json:"poolFetchedAt" gorm:"size:19"`
	SampledAt     time.Time `json:"sampledAt"`
}

func (IntradayMarketSample) TableName() string {
	return "intraday_market_sample"
}
