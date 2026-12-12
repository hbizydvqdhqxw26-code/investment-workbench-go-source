package data

// @Author spark
// @Date 2024/12/10 9:21
// @Desc
//-----------------------------------------------------------------------------------
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/atomicfile"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"go-stock/backend/apppath"
	"go-stock/backend/db"
	"go-stock/backend/models"
	url2 "net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/convertor"
	"github.com/duke-git/lancet/v2/slice"
	"github.com/duke-git/lancet/v2/strutil"
	"github.com/go-resty/resty/v2"
	"github.com/robertkrimen/otto"
	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"
)

const sinaStockUrl = "http://hq.sinajs.cn/rn=%d&list=%s"

const tushareApiUrl = "http://api.tushare.pro"

type StockDataApi struct {
	client *resty.Client
	config *SettingConfig
}
type StockInfo struct {
	gorm.Model
	Date     string  `json:"日期" gorm:"index"`
	Time     string  `json:"时间" gorm:"index" `
	Code     string  `json:"股票代码" gorm:"index"`
	Name     string  `json:"股票名称" gorm:"index"`
	PrePrice float64 `json:"上次当前价格"`
	Price    string  `json:"当前价格"`
	Volume   string  `json:"成交的股票数"`
	Amount   string  `json:"成交金额"`
	Open     string  `json:"今日开盘价"`
	PreClose string  `json:"昨日收盘价"`
	High     string  `json:"今日最高价"`
	Low      string  `json:"今日最低价"`
	Bid      string  `json:"竞买价"`
	Ask      string  `json:"竞卖价"`
	B1P      string  `json:"买一报价"`
	B1V      string  `json:"买一申报"`
	B2P      string  `json:"买二报价"`
	B2V      string  `json:"买二申报"`
	B3P      string  `json:"买三报价"`
	B3V      string  `json:"买三申报"`
	B4P      string  `json:"买四报价"`
	B4V      string  `json:"买四申报"`
	B5P      string  `json:"买五报价"`
	B5V      string  `json:"买五申报"`
	A1P      string  `json:"卖一报价"`
	A1V      string  `json:"卖一申报"`
	A2P      string  `json:"卖二报价"`
	A2V      string  `json:"卖二申报"`
	A3P      string  `json:"卖三报价"`
	A3V      string  `json:"卖三申报"`
	A4P      string  `json:"卖四报价"`
	A4V      string  `json:"卖四申报"`
	A5P      string  `json:"卖五报价"`
	A5V      string  `json:"卖五申报"`
	Market   string  `json:"市场"`
	BA       string  `json:"盘前盘后"`
	BAChange string  `json:"盘前盘后涨跌幅"`

	//以下是字段值需二次计算
	ChangePercent     float64 `json:"changePercent"`     //涨跌幅
	ChangePrice       float64 `json:"changePrice"`       //涨跌额
	HighRate          float64 `json:"highRate"`          //最高涨跌
	LowRate           float64 `json:"lowRate"`           //最低涨跌
	CostPrice         float64 `json:"costPrice"`         //成本价
	CostVolume        int64   `json:"costVolume"`        //持仓数量
	Profit            float64 `json:"profit"`            //总盈亏率
	ProfitAmount      float64 `json:"profitAmount"`      //总盈亏金额
	ProfitAmountToday float64 `json:"profitAmountToday"` //今日盈亏金额

	Sort               int64   `json:"sort"` //排序
	AlarmChangePercent float64 `json:"alarmChangePercent"`
	AlarmPrice         float64 `json:"alarmPrice"`

	// 量比：仅沪深A股有值（腾讯行情直接提供），港股/美股/北交所为空
	VolumeRatio string `json:"量比" gorm:"-"`
	// Provider 记录本行实际取数源（腾讯/新浪），避免腾讯失败回退新浪时被代码前缀误判导致五档委量放大 100 倍
	Provider string `json:"-" gorm:"-"`

	Groups []GroupStock `gorm:"-:all"`
}

func (receiver StockInfo) TableName() string {
	return "stock_info"
}

type TushareRequest struct {
	ApiName string `json:"api_name"`
	Token   string `json:"token"`
	Params  any    `json:"params"`
	Fields  string `json:"fields"`
}
type TushareResponse struct {
	RequestId string `json:"request_id"`
	Code      int    `json:"code"`
	Data      any    `json:"data"`
	Msg       string `json:"msg"`
}

/*
	字段	类型	说明
	ts_code	str	TS代码
	symbol	str	股票代码
	name	str	股票名称
	area	str	地域
	industry	str	所属行业
	fullname	str	股票全称
	enname	str	英文全称
	cnspell	str	拼音缩写
	market	str	市场类型
	exchange	str	交易所代码
	curr_type	str	交易货币
	list_status	str	上市状态 L上市 D退市 P暂停上市
	list_date	str	上市日期
	delist_date	str	退市日期
	is_hs	str	是否沪深港通标的，N否 H沪股通 S深股通
	act_name	str	实控人名称
	act_ent_type	str	实控人企业性质*/

type StockBasic = securitycatalog.StockBasic

// 基础信息表的来源标记取值，写在 origin 列上。
const (
	OriginJSON = "json" // 基础信息 JSON 全量刷新写入/维护的行
	OriginTDX  = "tdx"  // 通达信同步新建的行（之后由通达信自己更新名称/市场）
)

type FollowedStock struct {
	StockCode          string
	Name               string
	Volume             int64
	CostPrice          float64
	Price              float64
	PriceChange        float64
	ChangePercent      float64
	AlarmChangePercent float64
	AlarmPrice         float64
	Time               time.Time
	Sort               int64
	Cron               *string
	IsDel              soft_delete.DeletedAt `gorm:"softDelete:flag"`
	Groups             []GroupStock          `gorm:"foreignKey:StockCode;references:StockCode"`
	AiConfigId         int
	EntryPrice         float64
	TakeProfitPrice    float64
	StopLossPrice      float64
}

func (receiver FollowedStock) TableName() string {
	return "followed_stock"
}

// TradingRecord 交易日志结构体
type TradingRecord struct {
	ID              uint   `gorm:"primaryKey"`
	StockCode       string `gorm:"index"`
	StockName       string
	Direction       string `gorm:"index"` // 买入/卖出
	Price           float64
	Volume          int64
	Amount          float64   `gorm:"-"` // 计算字段: Price * Volume
	TradingTime     time.Time `gorm:"index"`
	Reason          string    `gorm:"type:text"`
	StopLossPrice   float64
	TakeProfitPrice float64
	Fee             float64
	MarketValue     float64
	Mindset         string `gorm:"type:text"`
	// RecordedClosePrice 价格快照数值，性质由 RecordedPriceKind 决定；空 kind 表示升级前写入、性质不明的历史值，
	// 读取时不再当作已核验收盘价使用（C11）。写入只发生在新增与显式更正时。
	RecordedClosePrice float64 `json:"recordedClosePrice" gorm:"column:recorded_close_price"`
	// RecordedPriceKind 快照性质：close=有交易日与来源依据的收盘价，quote=当日盘中报价（隔日不再当收盘价）
	RecordedPriceKind string `json:"recordedPriceKind" gorm:"column:recorded_price_kind;size:8"`
	// RecordedPriceDate 快照对应的交易日（yyyy-MM-dd），与 kind 一起构成核验依据
	RecordedPriceDate string `json:"recordedPriceDate" gorm:"column:recorded_price_date;size:10"`
	// RecordedPriceSource 快照来源：kline=日K收盘，realtime=实时行情
	RecordedPriceSource string `json:"recordedPriceSource" gorm:"column:recorded_price_source;size:16"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (receiver TradingRecord) TableName() string {
	return "trading_records"
}

// TradingRecordListQuery 交易日志列表查询（与前端分页、筛选参数一致）
type TradingRecordListQuery struct {
	Page      int    `json:"page"`
	PageSize  int    `json:"pageSize"`
	Keyword   string `json:"keyword"`   // 股票代码或名称模糊匹配
	Direction string `json:"direction"` // 买入 / 卖出，空表示全部
	StartDate string `json:"startDate"` // yyyy-MM-dd，交易时间起始（含当日 0 点）
	EndDate   string `json:"endDate"`   // yyyy-MM-dd，交易时间结束（含当日）
}

// TradingRecordPageData 交易日志分页结果
type TradingRecordPageData struct {
	List       []TradingRecordItem `json:"list"`
	Total      int64               `json:"total"`
	Page       int                 `json:"page"`
	PageSize   int                 `json:"pageSize"`
	TotalPages int                 `json:"totalPages"`
}

// TradingRecordItem 交易日志项（包含盈亏信息）
type TradingRecordItem struct {
	TradingRecord
	ClosePrice    float64 `json:"closePrice"`    // 行内价格：按 ClosePriceKind 判断口径
	ProfitAmount  float64 `json:"profitAmount"`  // 盈亏金额
	ProfitPercent float64 `json:"profitPercent"` // 盈亏收益率
	// ClosePriceKind 行内价格性质（C11）：close=交易日收盘（来源见 ClosePriceSource）、quote=盘中/实时报价、
	// snapshot=库内已核验快照、trade=取不到行情时回退的成交价（只用于展示与计算，不落库）。
	ClosePriceKind string `json:"closePriceKind"`
	// ClosePriceDate 行内价格对应的交易日
	ClosePriceDate string `json:"closePriceDate"`
	// ClosePriceSource 行内价格来源：kline / realtime / recorded
	ClosePriceSource string `json:"closePriceSource"`
	// ProfitKnown 盈亏是否建立在真实行情价上；回退成交价（trade）算出的盈亏记 false
	ProfitKnown bool `json:"profitKnown"`
}

// 估值状态（C06）：全有报价 ok、部分缺 partial、全缺 unavailable。
const (
	TradingValuationOK          = "ok"
	TradingValuationPartial     = "partial"
	TradingValuationUnavailable = "unavailable"
)

// TradingValuation 组合估值的覆盖范围（C11 估值）：哪些持仓估到了、哪些没有、数值是否可用。
type TradingValuation struct {
	State                string            `json:"state"`                // ok / partial / unavailable
	UnpricedCodes        []string          `json:"unpricedCodes"`        // 缺报价的持仓代码（原写法）
	UnpricedCount        int               `json:"unpricedCount"`        // 缺报价的持仓数
	ValuedHoldingsCost   float64           `json:"valuedHoldingsCost"`   // 已估值持仓的成交成本
	UnvaluedHoldingsCost float64           `json:"unvaluedHoldingsCost"` // 未估值持仓的成交成本
	CurrentValueKnown    bool              `json:"currentValueKnown"`    // false 时 CurrentValue 不是组合市值
	TotalProfitKnown     bool              `json:"totalProfitKnown"`     // false 时 TotalProfit 只覆盖已估值部分
	ProfitRateKnown      bool              `json:"profitRateKnown"`      // false 时收益率不可用
	Errors               map[string]string `json:"errors,omitempty"`     // 代码 → 未估值原因
}

type TradingRecordStatistics struct {
	TotalBuyAmount  float64 `json:"totalBuyAmount"`
	TotalSellAmount float64 `json:"totalSellAmount"`
	TotalProfit     float64 `json:"totalProfit"`
	ProfitRate      float64 `json:"profitRate"`
	HoldingsAmount  float64 `json:"holdingsAmount"`
	CurrentValue    float64 `json:"currentValue"`
	StockCount      int64   `json:"stockCount"`
	// 以下四项是 C11 核算的拆分口径：已实现盈亏、未实现盈亏、上下两段合计的手续费、已卖份额成本
	RealizedProfit   float64 `json:"realizedProfit"`
	UnrealizedProfit float64 `json:"unrealizedProfit"`
	TotalFee         float64 `json:"totalFee"`
	CostOfSoldShares float64 `json:"costOfSoldShares"`
	// Valuation 是估值覆盖范围：缺报价的持仓不按 0 计入市值，也不参与盈亏
	Valuation TradingValuation `json:"valuation"`
	// 当日交易盈亏与收益（基于今日交易记录计算）
	TodayBuyAmount      float64 `json:"todayBuyAmount"`      // 今日买入总额
	TodaySellAmount     float64 `json:"todaySellAmount"`     // 今日卖出总额
	TodayRealizedProfit float64 `json:"todayRealizedProfit"` // 今日已实现盈亏（卖出）
	TodayFloatingProfit float64 `json:"todayFloatingProfit"` // 今日浮动盈亏（今日买入按现价计算）
	TodayProfit         float64 `json:"todayProfit"`         // 今日总盈亏 = 已实现 + 浮动
	TodayProfitRate     float64 `json:"todayProfitRate"`     // 今日收益率
}

type TushareStockBasicResponse struct {
	TushareResponse
	Data StockBasicResponse `json:"data"`
}

type StockBasicResponse struct {
	Fields  []string `json:"fields"`
	Items   [][]any  `json:"items"`
	HasMore bool     `json:"has_more"`
	Count   int      `json:"count"`
}

func NewStockDataApi() *StockDataApi {
	return &StockDataApi{
		client: SharedHTTPClient,
		config: GetSettingConfig(),
	}
}

// GetIndexBasic 获取指数信息
func (receiver StockDataApi) GetIndexBasic() {
	res := &TushareStockBasicResponse{}
	fields := "ts_code,name,market,publisher,category,base_date,base_point,list_date,fullname,index_type,weight_rule,desc"
	_, err := receiver.client.R().
		SetHeader("content-type", "application/json").
		SetBody(&TushareRequest{
			ApiName: "index_basic",
			Token:   receiver.config.TushareToken,
			Params:  nil,
			Fields:  fields}).
		SetResult(res).
		Post(tushareApiUrl)
	if err != nil {
		logger.SugaredLogger.Error(err.Error())
		return
	}
	if res.Code != 0 {
		logger.SugaredLogger.Error(res.Msg)
		return
	}
	//ioutil.WriteFile("index_basic.json", resp.Body(), 0666)

	for _, item := range res.Data.Items {
		data := map[string]any{}
		for _, field := range strings.Split(fields, ",") {
			idx := slice.IndexOf(res.Data.Fields, field)
			if idx == -1 {
				continue
			}
			data[field] = item[idx]
		}
		index := &IndexBasic{}
		jsonData, _ := json.Marshal(data)
		err := json.Unmarshal(jsonData, index)
		if err != nil {
			continue
		}
		index.ID = 0
		db.Dao.Model(&IndexBasic{}).FirstOrCreate(index, &IndexBasic{TsCode: index.TsCode}).Where("ts_code = ?", index.TsCode).Updates(index)
	}

}

// map转换为结构体

func (receiver StockDataApi) GetStockBaseInfo() {
	res := &TushareStockBasicResponse{}
	fields := "ts_code,symbol,name,area,industry,cnspell,market,list_date,act_name,act_ent_type,fullname,exchange,list_status,curr_type,enname,delist_date,is_hs"
	resp, err := receiver.client.R().
		SetHeader("content-type", "application/json").
		SetBody(&TushareRequest{
			ApiName: "stock_basic",
			Token:   receiver.config.TushareToken,
			Params:  nil,
			Fields:  fields,
		}).
		SetResult(res).
		Post(tushareApiUrl)
	// 传输失败时 resty 返回 nil resp，取 body 前先挡一下（历史写法在这里会 panic）。
	var body []byte
	if resp != nil {
		body = resp.Body()
	}
	// 校验通过才写缓存：错误响应（40101「您上传Token！」、网络失败、空响应）
	// 绝不能覆盖已入库的 stock_basic.json。
	if !storeStockBasicCache(body, err, res) {
		return
	}
	for _, item := range res.Data.Items {
		stock := &StockBasic{}
		data := map[string]any{}
		for _, field := range strings.Split(fields, ",") {
			//logger.SugaredLogger.Infof("field: %s", field)
			idx := slice.IndexOf(res.Data.Fields, field)
			if idx == -1 {
				continue
			}
			data[field] = item[idx]
		}
		jsonData, _ := json.Marshal(data)
		err := json.Unmarshal(jsonData, stock)
		if err != nil {
			continue
		}
		stock.ID = 0
		db.Dao.Model(&StockBasic{}).FirstOrCreate(stock, &StockBasic{TsCode: stock.TsCode}).Where("ts_code = ?", stock.TsCode).Updates(stock)
	}
	securitycatalog.ResetStockIndustryIndex()
}

// stockBasicCacheFile 个股基础信息缓存（Tushare stock_basic 的原始响应）。
// 路径与游资名录同一套约定（apppath.File）：落统一数据目录，不依赖进程 CWD
// （macOS 双击启动时 cwd 是只读的 "/"）。
var stockBasicCacheFile = func() string { return apppath.File("stock_basic.json") }

// storeStockBasicCache 先校验再原子写缓存；返回这份响应能不能继续用于更新库。
// 任一校验不通过都不动磁盘（R-WB-146：错误响应曾直接覆盖已入库缓存）。
func storeStockBasicCache(body []byte, err error, res *TushareStockBasicResponse) bool {
	switch {
	case err != nil:
		logger.SugaredLogger.Errorf("GetStockBaseInfo 请求失败，保留已有缓存：%v", err)
		return false
	case len(bytes.TrimSpace(body)) == 0:
		logger.SugaredLogger.Errorf("GetStockBaseInfo 响应为空，保留已有缓存")
		return false
	case res == nil || res.Code != 0:
		code, msg := 0, ""
		if res != nil {
			code, msg = res.Code, res.Msg
		}
		logger.SugaredLogger.Errorf("GetStockBaseInfo 返回错误码 %d：%s（保留已有缓存）", code, msg)
		return false
	case len(res.Data.Items) == 0:
		logger.SugaredLogger.Warnf("GetStockBaseInfo 没有数据项，保留已有缓存")
		return false
	}
	if werr := atomicfile.Write(stockBasicCacheFile(), bytes.NewReader(body), 0o644); werr != nil {
		logger.SugaredLogger.Errorf("写入 stock_basic.json 缓存失败：%v", werr)
	}
	return true
}

const (
	QuoteProviderTencent = market.QuoteProviderTencent
	QuoteProviderSina    = market.QuoteProviderSina
)

func QuoteProvider(raw string) string {
	if code, ok := contract.NormalizeQuoteCode(raw); ok {
		raw = code
	}
	return market.QuoteProvider(raw)
}

func (receiver StockDataApi) GetStockCodeRealTimeData(StockCodes ...string) (*[]StockInfo, error) {
	return receiver.getRealtimeQuotes(true, StockCodes...)
}

// GetStockCodeRealTimeDataReadOnly 与 GetStockCodeRealTimeData 同一取数实现，但不写 stock_info 行情缓存。
// 只读查询路径（如交易账列表）用它，保证查询不改库。
func (receiver StockDataApi) GetStockCodeRealTimeDataReadOnly(StockCodes ...string) (*[]StockInfo, error) {
	return receiver.getRealtimeQuotes(false, StockCodes...)
}

func (receiver StockDataApi) getRealtimeQuotes(persist bool, stockCodes ...string) (*[]StockInfo, error) {
	codes := make([]string, 0, len(stockCodes))
	for _, raw := range stockCodes {
		code, ok := contract.NormalizeQuoteCode(raw)
		if !ok {
			// Keep older desktop-only source identifiers accepted by the previous adapter.
			code = contract.NormalizeQuoteInput(raw)
		}
		codes = append(codes, code)
	}
	batch := market.ReadSecurityQuotes(context.Background(), receiver.client, codes)
	infos := make([]StockInfo, 0, len(batch.Rows))
	for _, row := range batch.Rows {
		info, err := desktopStockQuote(row, nil)
		if err != nil {
			return &infos, err
		}
		infos = append(infos, *info)
		if persist && db.Dao != nil {
			go func() {
				var count int64
				db.Dao.Model(&StockInfo{}).Where("code = ?", info.Code).Count(&count)
				if count == 0 {
					db.Dao.Model(&StockInfo{}).Create(info)
				} else {
					db.Dao.Model(&StockInfo{}).Where("code = ?", info.Code).Updates(info)
				}
			}()
		}
	}
	// Existing batch consumers may use the successful rows after a symbol
	// misses. Preserve a transport error when none of the providers succeeded.
	if len(infos) == 0 {
		for _, provider := range []string{QuoteProviderTencent, QuoteProviderSina} {
			if err := batch.ProviderErrors[provider]; err != nil {
				return &infos, err
			}
		}
	}
	return &infos, nil
}

func (receiver StockDataApi) Follow(stockCode string) string {
	//logger.SugaredLogger.Infof("Follow %s", stockCode)
	stockInfos, err := receiver.GetStockCodeRealTimeData(stockCode)
	if err != nil || len(*stockInfos) == 0 {
		logger.SugaredLogger.Error(err)
		return "关注失败"
	}
	stockInfo := (*stockInfos)[0]
	price, _ := convertor.ToFloat(stockInfo.Price)
	res := BatchAddToWatchlistGroupWithDB(db.Dao, BatchWatchlistRequest{Items: []BatchWatchlistItem{{Code: stockCode, Name: stockInfo.Name, Price: price}}})
	if !res.Ok || len(res.Failed) > 0 {
		return "关注失败"
	}
	if len(res.NewlyFollowed) == 0 {
		return "已经关注了"
	}
	return "关注成功"
}

// watchlistMatchCandidates builds storage lookup keys in strict priority order:
// trimmed exact key first (never mutating legacy keys like "hk700"), then legacy
// US "us<TICKER>", lowercase, and canonical contract form as fallbacks.
func watchlistMatchCandidates(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	seen := make(map[string]struct{}, 4)
	out := make([]string, 0, 4)
	add := func(k string) {
		if k == "" {
			return
		}
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	add(trimmed)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "gb_") && len(trimmed) > 3 {
		add("us" + strings.ToUpper(trimmed[3:]))
	}
	add(lower)
	add(contract.NormalizeQuoteInput(trimmed))
	return out
}

func deleteByCandidateKeys(raw string, hasAnyExact func(exact string) (bool, error), tryDelete func(key string) *gorm.DB) (bool, error) {
	candidates := watchlistMatchCandidates(raw)
	if len(candidates) == 0 {
		return false, nil
	}
	res := tryDelete(candidates[0])
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	if hasAnyExact != nil {
		exists, err := hasAnyExact(candidates[0])
		if err != nil {
			return false, err
		}
		if exists {
			return false, nil
		}
	}
	for _, key := range candidates[1:] {
		res := tryDelete(key)
		if res.Error != nil {
			return false, res.Error
		}
		if res.RowsAffected > 0 {
			return true, nil
		}
	}
	return false, nil
}

func unfollowStockWithDB(dao *gorm.DB, stockCode string) string {
	if dao == nil {
		return "取消关注失败：自选数据库未打开"
	}
	if strings.TrimSpace(stockCode) == "" {
		return "取消关注失败：代码不能为空"
	}
	deleted, err := deleteByCandidateKeys(
		stockCode,
		func(exact string) (bool, error) {
			var count int64
			err := dao.Unscoped().Model(&FollowedStock{}).Where("stock_code = ?", exact).Count(&count).Error
			return count > 0, err
		},
		func(key string) *gorm.DB {
			return dao.Model(&FollowedStock{}).Where("stock_code = ?", key).Delete(&FollowedStock{})
		},
	)
	if err != nil {
		return fmt.Sprintf("取消关注失败：%v", err)
	}
	if !deleted {
		return "取消关注失败：未找到对应自选记录"
	}
	return "取消关注成功"
}

func (receiver StockDataApi) UnFollow(stockCode string) string {
	return unfollowStockWithDB(db.Dao, stockCode)
}

func (receiver StockDataApi) GetFollowList(groupId int) ([]FollowedStock, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("自选股数据库未打开")
	}
	result := []FollowedStock{}
	query := db.Dao.Model(&FollowedStock{}).Order("sort asc,time desc")
	if groupId != 0 {
		infos, err := NewStockGroupApi(db.Dao).GetGroupStockByGroupId(groupId)
		if err != nil {
			return nil, err
		}
		codes := lo.Map(infos, func(info GroupStock, _ int) string { return info.StockCode })
		query = query.Where("stock_code in ?", codes)
	}
	if err := query.Find(&result).Error; err != nil {
		return nil, fmt.Errorf("读取自选股：%w", err)
	}
	return result, nil
}

func (receiver StockDataApi) GetStockList(key string) ([]StockBasic, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("证券数据库未打开")
	}
	result := securitycatalog.Search(context.Background(), db.Dao, key)
	if result.FirstError != nil {
		return nil, result.FirstError
	}
	if key != "" {
		funds, err := NewFundApi().getFundList(securitycatalog.FundLookupKey(key))
		if err != nil {
			if len(result.Rows) == 0 {
				return nil, fmt.Errorf("补充搜索场内基金：%w", err)
			}
			logger.SugaredLogger.Warnf("补充搜索场内基金失败：%v", err)
		}
		result.Rows = securitycatalog.AddFunds(result.Rows, funds, "基金基础库")
	}
	rows := make([]StockBasic, len(result.Rows))
	for i, row := range result.Rows {
		rows[i] = row.StockBasic
	}
	return rows, nil
}

func GB18030ToUTF8(raw []byte) string {
	return market.DecodeGB18030(raw)
}

func ParseTxStockData(raw string) (*StockInfo, error) {
	row, err := market.ParseTencentSecurityQuote(raw)
	return desktopStockQuote(row, err)
}

func ParseFullSingleStockData(raw string) (*StockInfo, error) {
	row, err := market.ParseSinaSecurityQuote(raw)
	return desktopStockQuote(row, err)
}

func desktopStockQuote(row market.SecurityQuote, err error) (*StockInfo, error) {
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(row.Fields)
	if err != nil {
		return nil, err
	}
	var info StockInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	info.Provider = strings.TrimSpace(row.Provider)
	return &info, nil
}

type IndexBasic = securitycatalog.IndexBasic

type RealTimeStockPriceInfo struct {
	StockCode string
	Price     string `json:"当前价格"`
	Time      time.Time
}

func (receiver StockDataApi) GetKLineData(stockCode string, kLineType string, days int64) *[]KLineData {
	url := fmt.Sprintf("http://quotes.sina.cn/cn/api/json_v2.php/CN_MarketDataService.getKLineData?symbol=%s&scale=%s&ma=yes&datalen=%d", stockCode, kLineType, days)
	K := &[]KLineData{}
	_, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "quotes.sina.cn").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		SetResult(K).
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("err:%s", err.Error())
		return K
	}
	return K
}
func (receiver StockDataApi) GetHK_KLineData(stockCode string, kLineType string, days int64) *[]KLineData {

	//logger.SugaredLogger.Infof("GetHK_KLineData stockCode:%s,kLineType:%s,days:%d", stockCode, kLineType, days)
	if strutil.HasPrefixAny(stockCode, []string{"gb_", "GB_"}) {
		stockCode = strings.Replace(stockCode, "gb_", "us", 1) + ".OQ"
	}

	url := fmt.Sprintf("https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=%s,%s,,,%d,qfq", stockCode, kLineType, days)
	//logger.SugaredLogger.Infof("url:%s", url)
	K := &[]KLineData{}
	res := make(map[string]interface{})
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "web.ifzq.gtimg.cn").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return K
	}
	//logger.SugaredLogger.Infof("resp:%s", resp.Body())
	json.Unmarshal(resp.Body(), &res)
	code, _ := convertor.ToInt(res["code"])
	if code != 0 {
		return K
	}
	if res["data"] != nil && code == 0 {
		data := res["data"].(map[string]interface{})[stockCode].(map[string]interface{})
		if data != nil {
			var day []any
			if data["qfqday"] != nil {
				day = data["qfqday"].([]any)
			}
			if data["day"] != nil {
				day = data["day"].([]any)
			}
			for _, v := range day {
				if v != nil {
					vv := v.([]any)
					KLine := &KLineData{
						Day:    convertor.ToString(vv[0]),
						Open:   convertor.ToString(vv[1]),
						Close:  convertor.ToString(vv[2]),
						High:   convertor.ToString(vv[3]),
						Low:    convertor.ToString(vv[4]),
						Volume: convertor.ToString(vv[5]),
					}
					*K = append(*K, *KLine)
				}
			}
		}
	}
	return K
}

func (receiver StockDataApi) GetCommonKLineData(stockCode string, kLineType string, days int64) *[]KLineData {

	url := fmt.Sprintf("https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=%s,%s,,,%d,qfq", stockCode, kLineType, days)
	//logger.SugaredLogger.Infof("url:%s", url)
	K := &[]KLineData{}
	res := make(map[string]interface{})
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "web.ifzq.gtimg.cn").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return K
	}
	//logger.SugaredLogger.Infof("resp:%s", resp.Body())
	json.Unmarshal(resp.Body(), &res)
	code, _ := convertor.ToInt(res["code"])
	if code != 0 {
		return K
	}
	if res["data"] != nil && code == 0 {
		data := res["data"].(map[string]interface{})[stockCode].(map[string]interface{})
		if data != nil {
			var day []any
			if data["qfqday"] != nil {
				day = data["qfqday"].([]any)
			}
			if data["day"] != nil {
				day = data["day"].([]any)
			}
			for _, v := range day {
				if v != nil {
					vv := v.([]any)
					KLine := &KLineData{
						Day:    convertor.ToString(vv[0]),
						Open:   convertor.ToString(vv[1]),
						Close:  convertor.ToString(vv[2]),
						High:   convertor.ToString(vv[3]),
						Low:    convertor.ToString(vv[4]),
						Volume: convertor.ToString(vv[5]),
					}
					*K = append(*K, *KLine)
				}
			}
		}
	}
	return K
}

// GetStockHistoryMoneyData 获取股票历史资金流向数据
func (receiver StockDataApi) GetStockHistoryMoneyData(stockCode string) []models.StockMoneyDataHis {

	stockCode = contract.EastmoneySecID(stockCode)
	var hisData []models.StockMoneyDataHis
	if stockCode == "" {
		return hisData
	}

	baseURL := "https://push2his.eastmoney.com/api/qt/stock/fflow/daykline/get"

	params := url2.Values{}
	params.Set("cb", "data")
	params.Set("lmt", "0")
	params.Set("klt", "101")
	params.Set("fields1", "f1,f2,f3,f7")
	params.Set("fields2", "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61,f62,f63,f64,f65")
	params.Set("ut", "b2884a393a59ad64002292a3e90d46a5")
	params.Set("secid", stockCode)
	params.Set("_", fmt.Sprintf("%d", time.Now().UnixMilli()))
	reqURL := fmt.Sprintf("%s?%s", baseURL, params.Encode())
	//
	//// 配置强制 IPv4 优先的 Transport，解决 IPv6 连接问题
	//dialer := &net.Dialer{
	//	Timeout:       10 * time.Second,
	//	KeepAlive:     30 * time.Second,
	//	DualStack:     false, // 禁用双栈
	//	FallbackDelay: -1,    // 禁用 Happy Eyeballs
	//}
	//receiver.client.SetTransport(&http.Transport{
	//	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
	//		// 强制只使用 IPv4
	//		host, port, err := net.SplitHostPort(addr)
	//		if err != nil {
	//			return nil, err
	//		}
	//		// 解析 A 记录（IPv4）
	//		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	//		if err != nil {
	//			return nil, err
	//		}
	//		if len(ips) == 0 {
	//			return nil, fmt.Errorf("no IPv4 address found for %s", host)
	//		}
	//		ipv4 := ips[0].String()
	//		return dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ipv4, port))
	//	},
	//	TLSClientConfig: &tls.Config{
	//		MinVersion: tls.VersionTLS12,
	//		ServerName: "push2.eastmoney.com",
	//	},
	//	DisableCompression:  true, // 禁用自动压缩，手动处理 gzip
	//	MaxIdleConns:        100,
	//	MaxIdleConnsPerHost: 10,
	//	IdleConnTimeout:     90 * time.Second,
	//	ForceAttemptHTTP2:   false, // 强制使用 HTTP/1.1
	//})

	//logger.SugaredLogger.Infof("url:%s", reqURL)
	req := receiver.client.SetHeader("User-Agent", getRandomUA()).R()
	setEastMoneyKlineBrowserHeaders(req, "https://quote.eastmoney.com")
	// 使用缓存的 Cookie，pageURL 参数传空字符串由函数内部使用默认值
	//cookieHeader, err := FetchEastMoneyCookiesViaChromedp("", time.Second*3, reqURL)
	//if err == nil {
	//	//logger.SugaredLogger.Infof("Cookie: %s", cookieHeader)
	//	req.SetHeader("Cookie", cookieHeader)
	//}

	resp, err := req.Get(reqURL)
	if err != nil {
		logger.SugaredLogger.Errorf("GetStockHistoryMoneyData 取数失败：%s", err.Error())
		return nil
	}
	body := string(resp.Body())
	//logger.SugaredLogger.Infof("resp:%s", body)
	vm := otto.New()
	vm.Run("function data(res){return res};")
	val, err := vm.Run(body)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	value, err := val.Export()
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	marshal, err := json.Marshal(value)
	if err != nil {
		return hisData
	}
	var resData models.StockHistoryMoneyDataResp
	err = json.Unmarshal(marshal, &resData)
	if err != nil {
		return hisData
	}
	if len(resData.Data.Klines) > 0 {
		for _, v := range resData.Data.Klines {
			vals := strings.Split(v, ",")
			//logger.SugaredLogger.Infof("kline:%v", vals)
			hisData = append(hisData, models.StockMoneyDataHis{
				Date: convertor.ToString(vals[0]),
				F62:  convertor.ToString(vals[1]),
				F84:  convertor.ToString(vals[2]),
				F78:  convertor.ToString(vals[3]),
				F72:  convertor.ToString(vals[4]),
				F66:  convertor.ToString(vals[5]),
				F184: convertor.ToString(vals[6]),
				F87:  convertor.ToString(vals[7]),
				F81:  convertor.ToString(vals[8]),
				F75:  convertor.ToString(vals[9]),
				F69:  convertor.ToString(vals[10]),
				F2:   convertor.ToString(vals[11]),
				F3:   convertor.ToString(vals[12]),
			})
		}
	}

	return hisData

}

// GetStockMoneyData 获取个股资金流数据
func (receiver StockDataApi) GetStockMoneyData() models.StockMoneyDataResp {

	var resData models.StockMoneyDataResp
	url := "https://push2.eastmoney.com/api/qt/clist/get?cb=data&fid=f62&po=1&pz=50&pn=1&np=1&fltt=2&invt=2&ut=8dec03ba335b81bf4ebdf7b29ec27d15&fs=m:0+t:6+f:!2,m:0+t:13+f:!2,m:0+t:80+f:!2,m:1+t:2+f:!2,m:1+t:23+f:!2,m:0+t:7+f:!2,m:1+t:3+f:!2&fields=f12,f14,f2,f3,f62,f184,f66,f69,f72,f75,f78,f81,f84,f87,f204,f205,f124,f1,f13,f100,f265"
	req := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut) * time.Second)

	setEastMoneyKlineBrowserHeaders(req, "https://quote.eastmoney.com")
	// 使用缓存的 Cookie，pageURL 参数传空字符串由函数内部使用默认值
	//cookieHeader, err := FetchEastMoneyCookiesViaChromedp("", time.Second*3, quoteEastMoneyPage)
	//if err == nil {
	//	//logger.SugaredLogger.Infof("Cookie: %s", cookieHeader)
	//	req.SetHeader("Cookie", cookieHeader)
	//}

	resp, err := req.
		SetHeader("Host", "push2.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetStockMoneyData 取数失败：%s", err.Error())
		return models.StockMoneyDataResp{}
	}
	body := string(resp.Body())
	//logger.SugaredLogger.Infof("resp:%s", body)
	vm := otto.New()
	vm.Run("function data(res){return res};")
	val, err := vm.Run(body)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	value, err := val.Export()
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	marshal, err := json.Marshal(value)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return models.StockMoneyDataResp{}
	}
	err = json.Unmarshal(marshal, &resData)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return models.StockMoneyDataResp{}
	}
	return resData
}

// GetMutualTop10Deal 获取互联互通（沪股通/深股通/港股通）十大成交股数据
// mutualType: 001=沪股通十大成交股, 002=港股通(沪)十大成交股 , 003=深股通十大成交股, 004=港股通(深)十大成交股
// tradeDate: 交易日期，格式如 2026-03-16
func (receiver StockDataApi) GetMutualTop10Deal(mutualType, tradeDate string, page, pageSize int) *models.MutualTop10DealResp {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}

	filter := fmt.Sprintf("(MUTUAL_TYPE=\"%s\")(TRADE_DATE='%s')", mutualType, tradeDate)
	encodedFilter := url2.QueryEscape(filter)

	url := fmt.Sprintf("https://datacenter-web.eastmoney.com/web/api/data/v1/get?callback=data&sortColumns=RANK&sortTypes=1&pageSize=%d&pageNumber=%d&reportName=RPT_MUTUAL_TOP10DEAL&columns=ALL&source=WEB&client=WEB&filter=%s&_=%d",
		pageSize, page, encodedFilter, time.Now().UnixMilli())

	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal err:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}

	body := string(resp.Body())
	//logger.SugaredLogger.Infof("GetMutualTop10Deal resp:%s", body)

	vm := otto.New()
	// 将 JSONP 回调 data(...) 转成普通对象
	_, err = vm.Run("function data(res){return res};")
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal vm func error:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}
	val, err := vm.Run(body)
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal vm run error:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}
	value, err := val.Export()
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal export error:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}

	marshal, err := json.Marshal(value)
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal marshal error:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}

	var resData models.MutualTop10DealResp
	err = json.Unmarshal(marshal, &resData)
	if err != nil {
		//logger.SugaredLogger.Errorf("GetMutualTop10Deal unmarshal error:%s", err.Error())
		return &models.MutualTop10DealResp{}
	}
	return &resData
}

// 获取股票概念题材信息
func (receiver StockDataApi) GetStockConceptInfo(stockCode string) models.StockConceptInfoResp {
	//601138.SH
	if !strutil.ContainsAny(stockCode, []string{"."}) {
		stockCode = contract.SuffixCode(stockCode)
	}
	url := "https://datacenter.eastmoney.com/securities/api/data/v1/get?reportName=RPT_F10_CORETHEME_BOARDTYPE&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CNEW_BOARD_CODE%2CBOARD_NAME%2CSELECTED_BOARD_REASON%2CIS_PRECISE%2CBOARD_RANK%2CBOARD_YIELD%2CDERIVE_BOARD_CODE&quoteColumns=f3~05~NEW_BOARD_CODE~BOARD_YIELD&filter=(SECUCODE%3D%22" + stockCode + "%22)(IS_PRECISE%3D%221%22)&pageNumber=1&pageSize=&sortTypes=1&sortColumns=BOARD_RANK&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	//logger.SugaredLogger.Infof("url:%s", url2.QueryEscape(url))
	var data models.StockConceptInfoResp
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter.eastmoney.com").
		SetHeader("Referer", "https://emweb.securities.eastmoney.com/").
		SetHeader("Origin", "https://emweb.securities.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetStockConceptInfo 取数失败：%s", err.Error())
		return models.StockConceptInfoResp{}
	}
	err = json.Unmarshal(resp.Body(), &data)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return models.StockConceptInfoResp{}
	}
	return data
}

func (receiver StockDataApi) GetStockFinancialInfo(stockCode string) *models.StockFinancialInfoResp {

	if !strutil.ContainsAny(stockCode, []string{"."}) {
		stockCode = contract.SuffixCode(stockCode)
	}

	url := "https://datacenter.eastmoney.com/securities/api/data/v1/get?reportName=RPT_F10_FINANCE_DUPONT&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CORG_CODE%2CORG_TYPE%2CREPORT_DATE%2CREPORT_TYPE%2CREPORT_DATE_NAME%2CSECURITY_TYPE_CODE%2CNOTICE_DATE%2CUPDATE_DATE%2CCURRENCY%2CNETPROFIT%2CTOTAL_OPERATE_INCOME%2CTOTAL_ASSETS%2CTOTAL_LIABILITIES%2CTOTAL_CURRENT_ASSETS%2CTOTAL_NONCURRENT_ASSETS%2CPARENT_NETPROFIT%2CSALE_NPR%2CTOTAL_ASSETS_TR%2CJROA%2CPARENT_NETPROFIT_RATIO%2CEQUITY_MULTIPLIER%2CROE%2CDEBT_ASSET_RATIO%2CTOTAL_INCOME%2CTOTAL_COST%2CTOTAL_EXPENSE%2CMONETARYFUNDS%2CTRADE_FINASSET%2CNOTE_RECE%2CACCOUNTS_RECE%2CFINANCE_RECE%2COTHER_RECE%2CINVENTORY%2CCREDITOR_INVEST%2CLONG_EQUITY_INVEST%2CINVEST_REALESTATE%2CFIXED_ASSET%2CCIP%2CUSERIGHT_ASSET%2CINTANGIBLE_ASSET%2CDEVELOP_EXPENSE%2CGOODWILL%2CLONG_PREPAID_EXPENSE%2CDEFER_TAX_ASSET%2CINVEST_INCOME%2CEXCHANGE_INCOME%2CFAIRVALUE_CHANGE_INCOME%2CASSET_DISPOSAL_INCOME%2COPERATE_COST%2CSURRENDER_VALUE%2CNET_COMPENSATE_EXPENSE%2CNET_CONTRACT_RESERVE%2CPOLICY_BONUS_EXPENSE%2COPERATE_TAX_ADD%2CINCOME_TAX%2CASSET_IMPAIRMENT_INCOME%2CCREDIT_IMPAIRMENT_INCOME%2CNONBUSINESS_EXPENSE%2CFINANCE_EXPENSE%2CSALE_EXPENSE%2CMANAGE_EXPENSE%2CRESEARCH_EXPENSE%2CINTEREST_NI%2CFEE_COMMISSION_NI%2CEARNED_PREMIUM%2CBUSINESS_MANAGE_EXPENSE%2COTHER_CREDITOR_INVEST%2COTHER_EQUITY_INVEST%2CLONG_RECE%2CAVAILABLE_SALE_FINASSET%2CHOLD_MATURITY_INVEST%2CFEE_COMMISSION_EXPENSE&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=12&sortTypes=-1&sortColumns=REPORT_DATE&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	//logger.SugaredLogger.Infof("url:%s", url)
	var data models.StockFinancialInfoResp
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter.eastmoney.com").
		SetHeader("Referer", "https://emweb.securities.eastmoney.com/").
		SetHeader("Origin", "https://emweb.securities.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0").
		//SetResult(&data).
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetStockFinancialInfo 取数失败：%s", err.Error())
		return &models.StockFinancialInfoResp{}
	}
	//logger.SugaredLogger.Infof("resp:%s", string(resp.Body()))
	err = json.Unmarshal(resp.Body(), &data)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return &models.StockFinancialInfoResp{}
	}
	//logger.SugaredLogger.Infof("data:%v", data)
	return &data
}

func (receiver StockDataApi) GetStockHolderNum(stockCode string) *models.StockHolderNumResp {
	if !strutil.ContainsAny(stockCode, []string{"."}) {
		stockCode = contract.SuffixCode(stockCode)
	}
	url := "https://datacenter.eastmoney.com/securities/api/data/v1/get?reportName=RPT_F10_EH_HOLDERNUM&columns=SECUCODE%2CSECURITY_CODE%2CEND_DATE%2CHOLDER_TOTAL_NUM%2CTOTAL_NUM_RATIO%2CAVG_FREE_SHARES%2CAVG_FREESHARES_RATIO%2CHOLD_FOCUS%2CPRICE%2CAVG_HOLD_AMT%2CHOLD_RATIO_TOTAL%2CFREEHOLD_RATIO_TOTAL&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=12&sortTypes=-1&sortColumns=END_DATE&source=HSF10&client=PC&v=" + strconv.Itoa(time.Now().Nanosecond())
	//logger.SugaredLogger.Infof("url:%s", url)
	var data models.StockHolderNumResp
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter.eastmoney.com").
		SetHeader("Referer", "https://emweb.securities.eastmoney.com/").
		SetHeader("Origin", "https://emweb.securities.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0").
		//SetResult(&data).
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetStockHolderNum 取数失败：%s", err.Error())
		return &models.StockHolderNumResp{}
	}
	err = json.Unmarshal(resp.Body(), &data)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return &models.StockHolderNumResp{}
	}
	return &data
}

func (receiver StockDataApi) GetIndustryValuation(bkName string) *models.IndustryValuationResp {
	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?callback=data&reportName=RPT_VALUEINDUSTRY_STA&columns=ALL&quoteColumns=&source=WEB&client=WEB&pageNumber=1&filter=%28BOARD_NAME%3D%22" + url2.QueryEscape(bkName) + "%22%29&_=" + strconv.Itoa(time.Now().Nanosecond())
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetIndustryValuation 取数失败：%s", err.Error())
		return nil
	}
	body := string(resp.Body())
	//logger.SugaredLogger.Infof("resp:%s", body)
	vm := otto.New()
	vm.Run("function data(res){return res};")
	val, err := vm.Run(body)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	value, err := val.Export()
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	marshal, err := json.Marshal(value)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	//logger.SugaredLogger.Infof("data:%s", string(marshal))
	data := models.IndustryValuationResp{}
	err = json.Unmarshal(marshal, &data)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
	}
	return &data
}

func (receiver StockDataApi) GetAllStocks(page int, pageSize int, name string, technicalIndicators models.TechnicalIndicators) *models.AllStocksResp {
	indicators := ""
	// 将 TechnicalIndicators 转换为 map 并遍历构建查询条件
	indicatorConditions := []string{}

	// 使用反射获取结构体字段值
	v := reflect.ValueOf(technicalIndicators)
	t := reflect.TypeOf(technicalIndicators)

	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		value := v.Field(i)

		// 只处理布尔类型的字段
		if value.Kind() == reflect.Bool && value.Bool() {
			// 获取 JSON 标签作为字段名
			jsonTag := field.Tag.Get("json")
			if jsonTag != "" {
				// 构建查询条件格式：(FIELD_NAME="1")
				condition := fmt.Sprintf("(%s=\"1\")", jsonTag)
				indicatorConditions = append(indicatorConditions, condition)
			}
		}
		if value.Kind() == reflect.Int && value.Int() != 0 {
			// 获取 JSON 标签作为字段名
			jsonTag := field.Tag.Get("json")
			operator := field.Tag.Get("operator")

			if jsonTag != "" {
				// 构建查询条件格式：如 (UPP_DAYS>=3)
				condition := fmt.Sprintf("(%s%s%d)", jsonTag, operator, value.Int())
				indicatorConditions = append(indicatorConditions, condition)
			}
		}
	}
	// 拼接所有条件
	if len(indicatorConditions) > 0 {
		indicators = strings.Join(indicatorConditions, "")
	}
	//logger.SugaredLogger.Infof("indicators:%s", indicators)

	//logger.SugaredLogger.Infof("GetAllStocks page:%d,pageSize:%d,name:%s", page, pageSize, name)
	search := ""
	if name != "" {
		search = fmt.Sprintf("(SECURITY_NAME_ABBR in (\"%s\"))", name)
	}
	url := "https://data.eastmoney.com/dataapi/xuangu/list?st=CHANGE_RATE&sr=-1&ps=" + convertor.ToString(pageSize) + "&p=" + convertor.ToString(page) + "&sty=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CNEW_PRICE%2CCHANGE_RATE%2CVOLUME_RATIO%2CHIGH_PRICE%2CLOW_PRICE%2CPRE_CLOSE_PRICE%2CVOLUME%2CDEAL_AMOUNT%2CTURNOVERRATE%2CMARKET%2CCONCEPT%2CINDUSTRY&filter=%28MARKET+in+%28%22%E4%B8%8A%E4%BA%A4%E6%89%80%E4%B8%BB%E6%9D%BF%22%2C%22%E6%B7%B1%E4%BA%A4%E6%89%80%E4%B8%BB%E6%9D%BF%22%2C%22%E6%B7%B1%E4%BA%A4%E6%89%80%E5%88%9B%E4%B8%9A%E6%9D%BF%22%2C%22%E4%B8%8A%E4%BA%A4%E6%89%80%E7%A7%91%E5%88%9B%E6%9D%BF%22%2C%22%E4%B8%8A%E4%BA%A4%E6%89%80%E9%A3%8E%E9%99%A9%E8%AD%A6%E7%A4%BA%E6%9D%BF%22%2C%22%E6%B7%B1%E4%BA%A4%E6%89%80%E9%A3%8E%E9%99%A9%E8%AD%A6%E7%A4%BA%E6%9D%BF%22%2C%22%E5%8C%97%E4%BA%AC%E8%AF%81%E5%88%B8%E4%BA%A4%E6%98%93%E6%89%80%22%29%29" + url2.QueryEscape(search+indicators) + "&source=SELECT_SECURITIES&client=WEB&hyversion=v2"
	//logger.SugaredLogger.Infof("url:%s", url)
	ctx := context.Background()
	if timeout := time.Duration(receiver.config.CrawlTimeOut) * time.Second; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	resp, err := receiver.client.R().SetContext(ctx).
		SetHeader("Host", "data.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	// 传输失败时 resty 返回 nil resp：以前这里只注释不 return，下一行 resp.Body() 直接空指针 panic。
	// 返回空结果，交给调用方按「没有数据」处理（WB-RESP-NIL-GUARD）。
	if err != nil {
		logger.SugaredLogger.Errorf("GetAllStocks 取数失败(page=%d)：%s", page, err.Error())
		return &models.AllStocksResp{}
	}
	if resp == nil {
		logger.SugaredLogger.Errorf("GetAllStocks 没有拿到响应(page=%d)", page)
		return &models.AllStocksResp{}
	}
	data := models.AllStocksResp{}
	// 传输信息先落下来：返回前无论解析成功与否，调用方都能拿到本次响应的字节数与状态码。
	data.BodyBytes = len(resp.Body())
	data.HTTPStatus = resp.StatusCode()
	err = json.Unmarshal(resp.Body(), &data)
	if err != nil {
		//logger.SugaredLogger.Errorf("err:%s", err.Error())
		return &data
	}
	//for _, info := range data.Result.Data {
	//	toAllStockInfo := info.ToAllStockInfo()
	//	oldInfo := NewStockDataApi().GetStockInfoByCode(info.SECUCODE)
	//	toAllStockInfo.ID = oldInfo.ID
	//	err := NewStockDataApi().AddAllStockInfo(toAllStockInfo)
	//	if err != nil {
	//		logger.SugaredLogger.Errorf("err:%s", err.Error())
	//	}
	//}
	return &data
}

// JSONToMarkdownTable 将JSON数据转换为Markdown表格
func JSONToMarkdownTable(jsonData []byte) (string, error) {
	var data []map[string]interface{}
	err := json.Unmarshal(jsonData, &data)
	if err != nil {
		return "", err
	}

	if len(data) == 0 {
		return "", nil
	}

	// 获取表头
	headers := []string{}
	for key := range data[0] {
		headers = append(headers, key)
	}

	// 构建表头行
	headerRow := "|"
	for _, header := range headers {
		headerRow += fmt.Sprintf(" %s |", header)
	}
	headerRow += "\n"

	// 构建分隔行
	separatorRow := "|"
	for range headers {
		separatorRow += " --- |"
	}
	separatorRow += "\n"

	// 构建数据行
	bodyRows := ""
	for _, rowData := range data {
		bodyRow := "|"
		for _, header := range headers {
			value := rowData[header]
			bodyRow += fmt.Sprintf(" %v |", value)
		}
		bodyRows += bodyRow + "\n"
	}

	return headerRow + separatorRow + bodyRows, nil
}

type KLineData struct {
	Day               string            `json:"day" md:"时间/日期"`
	Open              string            `json:"open" md:"开盘价"`
	Close             string            `json:"close" md:"收盘价"`
	High              string            `json:"high" md:"最高价"`
	Low               string            `json:"low" md:"最低价"`
	Volume            string            `json:"volume" md:"成交量"`
	VolumeUnit        string            `json:"volumeUnit,omitempty" md:"-"`
	VolumeAdjusted    bool              `json:"volumeAdjusted,omitempty" md:"-"` // Published adjusted volume; original traded count is unverified.
	Amount            string            `json:"amount" md:"成交额"`
	AvgPrice          string            `json:"avgPrice,omitempty" md:"-"`
	AvgPriceEstimated bool              `json:"avgPriceEstimated,omitempty" md:"-"`
	RawOpen           string            `json:"rawOpen,omitempty" md:"-"`
	RawHigh           string            `json:"rawHigh,omitempty" md:"-"`
	RawLow            string            `json:"rawLow,omitempty" md:"-"`
	RawClose          string            `json:"rawClose,omitempty" md:"-"`
	PreClose          string            `json:"preClose,omitempty" md:"-"`
	ChangePercent     string            `json:"changePercent" md:"涨跌幅"`
	ChangeValue       string            `json:"changeValue" md:"涨跌额"`
	Amplitude         string            `json:"amplitude" md:"振幅"`
	TurnoverRate      string            `json:"turnoverRate" md:"换手率"`
	TurnoverSource    string            `json:"turnoverSource,omitempty" md:"-"`
	VolumeRatio       string            `json:"volumeRatio" md:"量比"`
	MA                map[string]string `json:"ma,omitempty" md:"均线"` // 周期 -> 均线值，如 "5":"12.34"，由 GetKLineWithMA 填充
}

// AllStockInfoQuery 分页查询参数
type AllStockInfoQuery struct {
	Page          int    `form:"page" json:"page"`                 // 页码
	PageSize      int    `form:"pageSize" json:"pageSize"`         // 每页大小
	SecurityCode  string `form:"securityCode" json:"securityCode"` // 股票代码筛选
	SecurityName  string `form:"securityName" json:"securityName"` // 股票名称筛选
	Market        string `form:"market" json:"market"`             // 交易所筛选
	Industry      string `form:"industry" json:"industry"`         // 行业筛选
	Concept       string `form:"concept" json:"concept"`           // 概念筛选
	MinPrice      string `form:"minPrice" json:"minPrice"`         // 最低价筛选
	MaxPrice      string `form:"maxPrice" json:"maxPrice"`         // 最高价筛选
	MinChange     string `form:"minChange" json:"minChange"`       // 最小涨跌幅筛选
	MaxChange     string `form:"maxChange" json:"maxChange"`       // 最大涨跌幅筛选
	SearchKeyWord string `form:"searchKeyWord" json:"searchKeyWord"`
}

// AllStockInfoPageData 分页查询结果
type AllStockInfoPageData struct {
	List       []models.AllStockInfo `json:"list"`
	Total      int64                 `json:"total"`
	Page       int                   `json:"page"`
	PageSize   int                   `json:"pageSize"`
	TotalPages int                   `json:"totalPages"`
}

// GetStockRZRQInfo 获取融资融券信息
func (receiver StockDataApi) GetStockRZRQInfo(stockCode string) models.StockRZRQInfoResp {
	var StockRZRQInfoResp models.StockRZRQInfoResp
	if !strutil.ContainsAny(stockCode, []string{"."}) {
		stockCode = contract.SuffixCode(stockCode)
	}
	filter := url2.QueryEscape(fmt.Sprintf("(SECUCODE=\"%s\")", stockCode))
	url := "https://datacenter.eastmoney.com/securities/api/data/v1/get?reportName=RPT_RZRQ_STOCKS_DETAIL&columns=MARKET_NAME%2CMARKET_CODE%2CTRADE_DATE%2CSECURITY_CODE%2CSECUCODE%2CSECURITY_NAME_ABBR%2CFIN_BALANCE%2CFIN_BUY_AMT%2CFIN_REPAY_AMT%2CLOAN_BALANCE%2CLOAN_SELL_VOL%2CLOAN_REPAY_VOL%2CMARGIN_BALANCE%2CLOAN_BALANCE_VOL%2CFIN_NETBUY_AMT&quoteColumns=&filter=" + filter + "&pageNumber=1&pageSize=50&sortTypes=-1&sortColumns=TRADE_DATE&source=Datacenter&client=PC&v=" + convertor.ToString(time.Now().Unix())
	resp, err := NewSharedRequest(time.Duration(receiver.config.CrawlTimeOut)*time.Second).
		SetHeader("Host", "datacenter.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36 Edg/119.0.0.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("err:%s", err.Error())
		return StockRZRQInfoResp
	}
	json.Unmarshal(resp.Body(), &StockRZRQInfoResp)
	return StockRZRQInfoResp
}

// ---------------------------------------------------------------- 交易账：身份、价格、核算（C11）

// 行内价格性质（C11）：close=有交易日与来源依据的收盘价、quote=盘中/实时报价、
// snapshot=库内已核验快照、trade=取不到行情时回退的成交价（只参与展示与计算，不落库）。
const (
	tradingPriceClose    = "close"
	tradingPriceQuote    = "quote"
	tradingPriceSnapshot = "snapshot"
	tradingPriceTrade    = "trade"
)

// tradingSettlePrice 一笔记录的行内价格及性质。
type tradingSettlePrice struct {
	Price  float64
	Kind   string
	Date   string
	Source string
}

// tradingMarketPrice 持仓估值用的现价与昨收。
type tradingMarketPrice struct {
	Price    float64
	PreClose float64
	Ok       bool
}

// 交易账取价入口：生产为真实接口，用例替换这两个函数注入行情；取数与解析只有下面一份实现。
var (
	tradingLedgerQuoteFn = func(receiver StockDataApi, apiCode string) tradingMarketPrice {
		stockDatas, err := receiver.GetStockCodeRealTimeDataReadOnly(apiCode)
		if err != nil || stockDatas == nil || len(*stockDatas) == 0 {
			return tradingMarketPrice{}
		}
		stock := (*stockDatas)[0]
		price, _ := convertor.ToFloat(stock.Price)
		if price == 0 {
			price, _ = convertor.ToFloat(stock.A1P)
		}
		if price <= 0 {
			return tradingMarketPrice{}
		}
		preClose, _ := convertor.ToFloat(stock.PreClose)
		return tradingMarketPrice{Price: price, PreClose: preClose, Ok: true}
	}
	tradingLedgerCloseFn = func(receiver StockDataApi, apiCode string, tradingTime time.Time) (float64, bool) {
		date := tradingTime.In(market.TradingLocation).Format("2006-01-02")
		daysSince := int(time.Since(tradingTime).Hours()/24) + 10
		if daysSince < 30 {
			daysSince = 30
		}
		if daysSince > 1000 {
			daysSince = 1000
		}
		klines := receiver.GetCommonKLineData(apiCode, "day", int64(daysSince))
		if klines == nil {
			return 0, false
		}
		for _, k := range *klines {
			if k.Day != date {
				continue
			}
			if close, _ := convertor.ToFloat(k.Close); close > 0 {
				return close, true
			}
			return 0, false
		}
		return 0, false
	}
)

// tradingLedgerCode 是交易账证券代码的唯一入口（C02）：返回行情接口代码与「身份是否可确认」。
//
//  1. 去掉历史展示形态「600000 - 浦发银行」的后缀，原串仍留在 StockCode 上可追溯；
//  2. A 股（裸 6 位、前后缀市场写法、东财 secid）交给 contract.NormalizeCode，号段只在契约里维护；
//  3. 带显式市场前缀的非 A 股（hk/us/gb_）小写原样，港股数字部分补足 5 位；
//  4. 导入文件给了市场名（上海/深圳/北京/港股/美股）而代码没有前缀时，只为这些明确的市场补前缀。
//
// 号段推断不在本函数里做：解析不出时 ok=false，调用方按未估值处理，不会猜一个市场。
func tradingLedgerCode(raw, marketHint string) (string, bool) {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, " - "); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" {
		return "", false
	}
	if code, ok := contract.NormalizeCode(s); ok {
		return code, true
	}
	low := strings.ToLower(s)
	for _, prefix := range []string{"hk", "us", "gb_"} {
		if !strings.HasPrefix(low, prefix) {
			continue
		}
		rest := low[len(prefix):]
		if rest == "" {
			return "", false
		}
		if prefix == "hk" && tradingLedgerDigits(rest) {
			for len(rest) < 5 {
				rest = "0" + rest
			}
		}
		return prefix + rest, true
	}
	// 没有前缀的写法：只有导入文件明确给出市场名时才补前缀。
	if !tradingLedgerDigits(s) {
		return "", false
	}
	digits := s
	hint := strings.ToUpper(marketHint)
	switch {
	case strings.Contains(marketHint, "港") || strings.Contains(hint, "HK"):
		for len(digits) < 5 {
			digits = "0" + digits
		}
		return "hk" + digits, true
	case strings.Contains(marketHint, "美") || strings.Contains(hint, "US"):
		return "gb_" + strings.ToLower(digits), true
	}
	if len(digits) != 6 {
		return "", false
	}
	switch {
	case strings.Contains(marketHint, "上海"), strings.Contains(marketHint, "沪"), strings.Contains(hint, "SH"):
		return "sh" + digits, true
	case strings.Contains(marketHint, "深圳"), strings.Contains(marketHint, "深"), strings.Contains(hint, "SZ"):
		return "sz" + digits, true
	case strings.Contains(marketHint, "北京"), strings.Contains(marketHint, "京"), strings.Contains(hint, "BJ"):
		return "bj" + digits, true
	}
	return "", false
}

// tradingLedgerDigits 判断是否全为数字。
func tradingLedgerDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// tradingRecordRecordedSnapshot 核验库内价格快照：只有 kind=close、日期等于交易日、数值大于 0 时才可当收盘价用。
// kind 为空的是升级前写入的历史值，性质无法核验，不参与计算。
func tradingRecordRecordedSnapshot(r TradingRecord) (tradingSettlePrice, bool) {
	if r.RecordedClosePrice <= 0 || r.RecordedPriceKind != tradingPriceClose {
		return tradingSettlePrice{}, false
	}
	date := r.TradingTime.In(market.TradingLocation).Format("2006-01-02")
	if r.RecordedPriceDate != date {
		return tradingSettlePrice{}, false
	}
	return tradingSettlePrice{Price: r.RecordedClosePrice, Kind: tradingPriceSnapshot, Date: date, Source: r.RecordedPriceSource}, true
}

// tradingRecordRowPrice 明细行的行内价格：先看库内已核验快照（不联网），当日/未来取实时报价，
// 历史记录取交易日收盘；都取不到时回退成交价并标 trade。只计算，不写库。
func (receiver StockDataApi) tradingRecordRowPrice(r TradingRecord, cache map[string]tradingSettlePrice) tradingSettlePrice {
	if snap, ok := tradingRecordRecordedSnapshot(r); ok {
		return snap
	}
	apiCode, identified := tradingLedgerCode(r.StockCode, "")
	date := r.TradingTime.In(market.TradingLocation).Format("2006-01-02")
	key := apiCode + "|" + date
	if p, hit := cache[key]; hit {
		return p
	}
	var p tradingSettlePrice
	now := time.Now().In(market.TradingLocation)
	switch {
	case !identified:
		p = tradingSettlePrice{Price: r.Price, Kind: tradingPriceTrade}
	case date == now.Format(time.DateOnly) || r.TradingTime.After(now):
		if q := tradingLedgerQuoteFn(receiver, apiCode); q.Ok {
			p = tradingSettlePrice{Price: q.Price, Kind: tradingPriceQuote, Date: date, Source: "realtime"}
		} else {
			p = tradingSettlePrice{Price: r.Price, Kind: tradingPriceTrade}
		}
	default:
		if close, ok := tradingLedgerCloseFn(receiver, apiCode, r.TradingTime); ok {
			p = tradingSettlePrice{Price: close, Kind: tradingPriceClose, Date: date, Source: "kline"}
		} else {
			p = tradingSettlePrice{Price: r.Price, Kind: tradingPriceTrade}
		}
	}
	cache[key] = p
	return p
}

// tradingLedgerLot 买入批次（FIFO 的唯一数据形态）：剩余股数、成交单价、每股分摊的买入费。
type tradingLedgerLot struct {
	RecordID uint
	Volume   int64
	Price    float64
	UnitFee  float64
	IsToday  bool
}

// tradingLedgerLeg 一行明细的核算结果。
type tradingLedgerLeg struct {
	Volume   int64
	Cost     float64
	Fee      float64
	Realized float64
}

// tradingLedgerBook 交易核算的唯一产物：明细行与总账都从这里取数，不各算一套。
type tradingLedgerBook struct {
	Legs            map[uint]tradingLedgerLeg
	Lots            map[string][]tradingLedgerLot
	RawCode         map[string]string
	TotalBuyAmount  float64
	TotalSellAmount float64
	TotalBuyFee     float64
	TotalSellFee    float64
	RealizedProfit  float64
	CostOfSold      float64
	BuyFeeOfSold    float64
}

// runTradingLedger 按交易时间正序跑一遍 FIFO：批次、已实现盈亏、买入费在已卖与剩余份额之间的分摊都只在这里算。
// records 须已按 trading_time、id 升序；身份键由 tradingLedgerCode 给出，因此同一证券的不同写法落在同一批次上。
func runTradingLedger(records []TradingRecord) *tradingLedgerBook {
	book := &tradingLedgerBook{
		Legs:    make(map[uint]tradingLedgerLeg, len(records)),
		Lots:    make(map[string][]tradingLedgerLot),
		RawCode: make(map[string]string),
	}
	todayStr := time.Now().In(market.TradingLocation).Format(time.DateOnly)
	for _, r := range records {
		identity, _ := tradingLedgerCode(r.StockCode, "")
		if _, ok := book.RawCode[identity]; !ok {
			book.RawCode[identity] = r.StockCode
		}
		if r.Direction == "买入" {
			unitFee := 0.0
			if r.Volume > 0 && r.Fee > 0 {
				unitFee = r.Fee / float64(r.Volume)
			}
			book.TotalBuyAmount += r.Price * float64(r.Volume)
			book.TotalBuyFee += r.Fee
			book.Lots[identity] = append(book.Lots[identity], tradingLedgerLot{
				RecordID: r.ID,
				Volume:   r.Volume,
				Price:    r.Price,
				UnitFee:  unitFee,
				IsToday:  r.TradingTime.In(market.TradingLocation).Format("2006-01-02") == todayStr,
			})
			book.Legs[r.ID] = tradingLedgerLeg{Volume: r.Volume, Cost: r.Price * float64(r.Volume), Fee: r.Fee}
			continue
		}
		// 卖出：按 FIFO 扣批次，成交成本与已卖份额的买入费一起算出来
		remaining := r.Volume
		var cost, buyFee float64
		lots := book.Lots[identity]
		for i := range lots {
			if remaining <= 0 {
				break
			}
			lot := &lots[i]
			if lot.Volume <= 0 {
				continue
			}
			take := remaining
			if take > lot.Volume {
				take = lot.Volume
			}
			cost += float64(take) * lot.Price
			buyFee += float64(take) * lot.UnitFee
			lot.Volume -= take
			remaining -= take
		}
		book.Lots[identity] = lots
		effective := r.Volume - remaining
		if effective < r.Volume {
			logger.SugaredLogger.Warnf("交易日志: 股票 %s 卖出 %d 股超出持仓 %d 股，仅按 %d 股计算",
				r.StockCode, r.Volume, effective, effective)
		}
		if effective <= 0 {
			book.Legs[r.ID] = tradingLedgerLeg{}
			continue
		}
		revenue := r.Price * float64(effective)
		realized := revenue - cost - buyFee - r.Fee
		book.TotalSellAmount += revenue
		book.TotalSellFee += r.Fee
		book.RealizedProfit += realized
		book.CostOfSold += cost
		book.BuyFeeOfSold += buyFee
		book.Legs[r.ID] = tradingLedgerLeg{Volume: effective, Cost: cost, Fee: r.Fee, Realized: realized}
	}
	// 买入行只保留还没卖出的份额：成本与买入费按剩余股数计，已卖部分已在卖出行扣过。
	for _, lots := range book.Lots {
		for _, lot := range lots {
			if lot.Volume <= 0 {
				// 已全部卖出：这一行的盈亏已经计入卖出行，本行不再计
				book.Legs[lot.RecordID] = tradingLedgerLeg{}
				continue
			}
			book.Legs[lot.RecordID] = tradingLedgerLeg{
				Volume: lot.Volume,
				Cost:   float64(lot.Volume) * lot.Price,
				Fee:    float64(lot.Volume) * lot.UnitFee,
			}
		}
	}
	return book
}

// GetTradingRecordList 获取交易日志列表（分页、关键词、方向、交易日期范围）
func (receiver StockDataApi) GetTradingRecordList(query TradingRecordListQuery) (*TradingRecordPageData, error) {
	var records []TradingRecord
	q := db.Dao.Model(&TradingRecord{})

	page := query.Page
	pageSize := query.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	if kw := strings.TrimSpace(query.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("stock_code LIKE ? OR stock_name LIKE ?", like, like)
	}
	if dir := strings.TrimSpace(query.Direction); dir != "" {
		q = q.Where("direction = ?", dir)
	}
	if sd := strings.TrimSpace(query.StartDate); sd != "" {
		if start, err := time.ParseInLocation(time.DateOnly, sd, market.TradingLocation); err == nil {
			q = q.Where(sqliteInstant("trading_time")+" >= julianday(?)", start.Format(time.RFC3339))
		}
	}
	if ed := strings.TrimSpace(query.EndDate); ed != "" {
		if end, err := time.ParseInLocation(time.DateOnly, ed, market.TradingLocation); err == nil {
			q = q.Where(sqliteInstant("trading_time")+" < julianday(?)", end.AddDate(0, 0, 1).Format(time.RFC3339))
		}
	}

	var total int64
	err := q.Count(&total).Error
	if err != nil {
		logger.SugaredLogger.Errorf("获取交易日志总数失败: %s", err.Error())
		return nil, err
	}

	offset := (page - 1) * pageSize
	err = q.Offset(offset).Limit(pageSize).Order("trading_time DESC, id DESC").Find(&records).Error
	if err != nil {
		logger.SugaredLogger.Errorf("获取交易日志列表失败: %s", err.Error())
		return nil, err
	}

	var allGlobal []TradingRecord
	if err := db.Dao.Model(&TradingRecord{}).Order("trading_time ASC, id ASC").Find(&allGlobal).Error; err != nil {
		logger.SugaredLogger.Errorf("获取交易日志全局序失败: %s", err.Error())
		return nil, err
	}

	// 查询路径只读：批次、已实现盈亏、费用分摊全部来自 runTradingLedger，
	// 行内价格也只计算与返回，不写 recorded_close_price（C11）。
	book := runTradingLedger(allGlobal)

	closeCache := make(map[string]tradingSettlePrice)
	items := make([]TradingRecordItem, 0, len(records))
	for _, r := range records {
		r.Amount = r.Price * float64(r.Volume)
		item := TradingRecordItem{TradingRecord: r}
		price := receiver.tradingRecordRowPrice(r, closeCache)
		item.ClosePrice = price.Price
		item.ClosePriceKind = price.Kind
		item.ClosePriceDate = price.Date
		item.ClosePriceSource = price.Source
		item.ProfitKnown = price.Kind != tradingPriceTrade

		leg := book.Legs[r.ID]
		if r.Direction == "卖出" {
			item.ProfitAmount = leg.Realized
			if leg.Cost+leg.Fee > 0 {
				item.ProfitPercent = leg.Realized / (leg.Cost + leg.Fee) * 100
			}
		} else if leg.Volume > 0 {
			// 浮动盈亏 = (行内价格 - 买入价) * 剩余股数 - 剩余份额分摊的买入费
			item.ProfitAmount = (price.Price-r.Price)*float64(leg.Volume) - leg.Fee
			if leg.Cost > 0 {
				item.ProfitPercent = item.ProfitAmount / leg.Cost * 100
			}
		}
		items = append(items, item)
	}

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if totalPages < 1 {
		totalPages = 1
	}

	return &TradingRecordPageData{
		List:       items,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}
func (receiver StockDataApi) GetTradingRecordStatistics() (*TradingRecordStatistics, error) {
	// 统计基于全部记录：FIFO 需要完整历史才能算持仓成本与已实现盈亏。
	var records []TradingRecord
	err := db.Dao.Model(&TradingRecord{}).Order("trading_time ASC, id ASC").Find(&records).Error
	if err != nil {
		logger.SugaredLogger.Errorf("获取交易日志统计失败: %s", err.Error())
		return nil, err
	}

	// 批次、已实现盈亏、买卖费用分摊只有 runTradingLedger 一份实现，明细与总账共用。
	book := runTradingLedger(records)

	// 当日口径：买入额、卖出额与已实现盈亏都从同一份核算结果里取
	todayStr := time.Now().In(market.TradingLocation).Format(time.DateOnly)
	todayBuyAmount := 0.0
	todaySellAmount := 0.0
	todayRealizedProfit := 0.0
	todayCostOfSold := 0.0
	todayBuyFee := 0.0
	for _, r := range records {
		if r.TradingTime.In(market.TradingLocation).Format("2006-01-02") != todayStr {
			continue
		}
		leg := book.Legs[r.ID]
		switch r.Direction {
		case "买入":
			todayBuyAmount += r.Price * float64(r.Volume)
			todayBuyFee += r.Fee
		case "卖出":
			if leg.Volume <= 0 {
				continue
			}
			todaySellAmount += r.Price * float64(leg.Volume)
			todayRealizedProfit += leg.Realized
			todayCostOfSold += leg.Cost
		}
	}

	// 持仓估值：缺报价的持仓不计入市值、不参与盈亏，只在回包里点名（C11 估值）
	valuation := TradingValuation{Errors: map[string]string{}}
	holdingsCost := 0.0
	holdingsValue := 0.0
	unrealizedProfit := 0.0
	todayFloatingProfit := 0.0
	stockCount := int64(0)
	identities := make([]string, 0, len(book.Lots))
	for identity := range book.Lots {
		identities = append(identities, identity)
	}
	sort.Strings(identities)
	for _, identity := range identities {
		var volume int64
		var cost, fee float64
		var todayVolume int64
		var todayCost float64
		for _, lot := range book.Lots[identity] {
			if lot.Volume <= 0 {
				continue
			}
			volume += lot.Volume
			cost += float64(lot.Volume) * lot.Price
			fee += float64(lot.Volume) * lot.UnitFee
			if lot.IsToday {
				todayVolume += lot.Volume
				todayCost += float64(lot.Volume) * lot.Price
			}
		}
		if volume <= 0 {
			continue
		}
		stockCount++
		holdingsCost += cost
		rawCode := book.RawCode[identity]
		market := tradingLedgerQuoteFn(receiver, identity)
		if !market.Ok {
			valuation.UnpricedCodes = append(valuation.UnpricedCodes, rawCode)
			valuation.UnvaluedHoldingsCost += cost + fee
			valuation.Errors[rawCode] = "无报价"
			continue
		}
		valuation.ValuedHoldingsCost += cost + fee
		value := market.Price * float64(volume)
		holdingsValue += value
		unrealizedProfit += value - cost - fee
		// 当日浮动：历史持仓按 (现价 - 昨收)，今日买入未卖出部分按 (现价 - 买入价)
		if historicalVolume := volume - todayVolume; historicalVolume > 0 && market.PreClose > 0 {
			todayFloatingProfit += (market.Price - market.PreClose) * float64(historicalVolume)
		}
		if todayVolume > 0 {
			todayFloatingProfit += market.Price*float64(todayVolume) - todayCost
		}
	}
	valuation.UnpricedCount = len(valuation.UnpricedCodes)
	switch {
	case valuation.UnpricedCount == 0:
		valuation.State = TradingValuationOK
	case valuation.ValuedHoldingsCost <= 0:
		valuation.State = TradingValuationUnavailable
	default:
		valuation.State = TradingValuationPartial
	}

	totalProfit := book.RealizedProfit + unrealizedProfit
	denom := holdingsCost + book.CostOfSold
	if denom <= 0 && book.TotalBuyAmount > 0 {
		denom = book.TotalBuyAmount
	}
	profitRate := 0.0
	if denom > 0 {
		profitRate = totalProfit / denom * 100
	}

	valuation.CurrentValueKnown = valuation.State != TradingValuationUnavailable
	valuation.TotalProfitKnown = valuation.State == TradingValuationOK
	valuation.ProfitRateKnown = valuation.State != TradingValuationUnavailable && denom > 0
	if !valuation.ProfitRateKnown {
		profitRate = 0
	}

	// 当日总盈亏 = 已实现盈亏（扣卖出手续费）+ 浮动盈亏 - 今日买入手续费
	todayProfit := todayRealizedProfit + todayFloatingProfit - todayBuyFee
	todayDenom := todayBuyAmount + todayCostOfSold
	todayProfitRate := 0.0
	if todayDenom > 0 {
		todayProfitRate = todayProfit / todayDenom * 100
	}

	return &TradingRecordStatistics{
		TotalBuyAmount:      book.TotalBuyAmount,
		TotalSellAmount:     book.TotalSellAmount,
		TotalProfit:         totalProfit,
		ProfitRate:          profitRate,
		HoldingsAmount:      holdingsCost,
		CurrentValue:        holdingsValue,
		StockCount:          stockCount,
		RealizedProfit:      book.RealizedProfit,
		UnrealizedProfit:    unrealizedProfit,
		TotalFee:            book.TotalBuyFee + book.TotalSellFee,
		CostOfSoldShares:    book.CostOfSold,
		Valuation:           valuation,
		TodayBuyAmount:      todayBuyAmount,
		TodaySellAmount:     todaySellAmount,
		TodayRealizedProfit: todayRealizedProfit,
		TodayFloatingProfit: todayFloatingProfit,
		TodayProfit:         todayProfit,
		TodayProfitRate:     todayProfitRate,
	}, nil
}

// TradingRecordImportResult 交易日志批量导入结果
type TradingRecordImportResult struct {
	Total    int    `json:"total"`    // 文件总记录数
	Imported int    `json:"imported"` // 成功导入条数
	Skipped  int    `json:"skipped"`  // 跳过（已存在/重复）条数
	Failed   int    `json:"failed"`   // 解析失败条数
	Message  string `json:"message"`  // 汇总提示
}

// tradingImportAliases 规范字段 → 各券商导出表头别名（按优先级从高到低）。
// 用于抹平不同券商/不同导出口径的列名差异，典型如东方财富：
//   - 成交明细（历史成交）：买卖标志 / 成交价格
//   - 交割单（对账单）  ：发生日期 / 业务名称(证券买入、证券卖出) / 佣金 / 过户费 / 其他费
var tradingImportAliases = map[string][]string{
	"date":        {"成交日期", "发生日期", "交割日期", "委托日期"},
	"time":        {"成交时间", "委托时间"},
	"code":        {"证券代码"},
	"name":        {"证券名称"},
	"market":      {"市场名称", "交易市场"},
	"direction":   {"操作", "买卖标志", "业务名称"},
	"price":       {"成交均价", "成交价格"},
	"volume":      {"成交数量"},
	"fee":         {"手续费", "佣金"},
	"stampTax":    {"印花税"},
	"transferFee": {"过户费"},
	"otherFee":    {"其他杂费", "其他费"},
	// 成交编号用于区分同一秒内同价同量的多笔真实成交（交割单无「成交时间」时尤其重要）
	"ref": {"成交编号", "合同编号", "委托编号"},
}

// normalizeTradingDirection 将券商导出的方向字段归一化为「买入」/「卖出」。
// 兼容 操作/买卖标志 的 买入、卖出，以及东方财富交割单 业务名称 的 证券买入、证券卖出、融资买入 等；
// 红利入账、利息归本、银行转存、申购中签、新股入账 等非交易业务返回空串（导入时跳过）。
func normalizeTradingDirection(v string) string {
	switch {
	case strings.Contains(v, "买入"):
		return "买入"
	case strings.Contains(v, "卖出"):
		return "卖出"
	}
	return ""
}

// tradingRecordTemplateHeader 导入模板表头（列顺序与 parseTradingImportFile 解析所需列对齐）。
var tradingRecordTemplateHeader = []string{
	"成交日期", "成交时间", "证券代码", "证券名称", "市场名称", "操作", "成交均价", "成交数量", "手续费", "印花税", "其他杂费",
}

// tradingRecordTemplateExamples 模板示例数据行（日期用 2026-08-12 形式，解析器自动去 - 兼容）。
var tradingRecordTemplateExamples = [][]interface{}{
	{"2026-08-12", "09:31:05", "600519", "贵州茅台", "上海Ａ股", "买入", 1685.50, 200, 5.74, 0.00, 0.01},
	{"2026-08-15", "10:22:41", "300750", "宁德时代", "深圳Ａ股", "买入", 182.30, 300, 1.09, 0.00, 0.00},
	{"2026-08-20", "14:05:18", "600519", "贵州茅台", "上海Ａ股", "卖出", 1720.00, 200, 4.30, 3.44, 0.01},
}
