package main

import (
	"strings"

	"github.com/duke-git/lancet/v2/convertor"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/data"
)

// WatchQuote 自选表用的富行情：只取腾讯实时行情里稳定存在的字段，单位在前端不再猜。
// 成交量与五档委托量换成"手"，成交额按"元"；停牌时派生字段留空。
type WatchQuote struct {
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Price         float64  `json:"price"`
	PreClose      float64  `json:"preClose"`
	Open          float64  `json:"open"`
	High          float64  `json:"high"`
	Low           float64  `json:"low"`
	Volume        float64  `json:"volume"`
	Amount        float64  `json:"amount"`
	VolumeRatio   float64  `json:"volumeRatio"`
	ChangePercent *float64 `json:"changePercent"`
	ChangeAmount  *float64 `json:"changeAmount"`
	OpenPct       *float64 `json:"openPct,omitempty"`
	Amplitude     *float64 `json:"amplitude,omitempty"`
	BidVolume     float64  `json:"bidVolume"`
	AskVolume     float64  `json:"askVolume"`
	// Date/Time 源给的行情日期与时刻。两段分开保留：Time 有的源是纯时刻、有的源已带日期，
	// 由包层（wb_* ）按需合成，不在这里改写源的写法（WB-AI-TIME-GO-20261108-01）。
	Date string `json:"date"`
	Time string `json:"time"`
	// 这一行实际取自哪个数据商（腾讯/新浪），由后端分流决定并写在这里。
	// 视图与模型都直接用，不按代码前缀猜（WB-034）。
	Provider string `json:"provider"`
}

// GetWatchQuotes 批量取自选表所需行情。与 GetStocksRealtimeQuotes 的区别是字段更全，
// 供工作台自选表使用；原方法保持不动，避免影响已有页面。
func (a *App) GetWatchQuotes(codes []string) []WatchQuote {
	quotes := make([]WatchQuote, 0)
	seen := make(map[string]bool, len(codes))
	clean := make([]string, 0, len(codes))
	for _, c := range codes {
		c = strings.TrimSpace(c)
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		clean = append(clean, c)
	}
	if len(clean) == 0 {
		return quotes
	}
	infos, err := data.NewStockDataApi().GetStockCodeRealTimeDataReadOnly(clean...)
	if err != nil || infos == nil {
		return quotes
	}
	for _, info := range *infos {
		if q, ok := watchQuoteFromStockInfo(info); ok {
			quotes = append(quotes, q)
		}
	}
	return quotes
}

func watchQuoteFromStockInfo(info data.StockInfo) (WatchQuote, bool) {
	price := watchPrice(info.Price)
	displayPrice := price
	// 买卖盘可作展示参考，涨跌额和涨跌幅仍只用实际报价。
	if displayPrice == nil {
		displayPrice = watchPrice(info.A1P)
	}
	if displayPrice == nil {
		displayPrice = watchPrice(info.B1P)
	}
	if displayPrice == nil {
		return WatchQuote{}, false
	}
	preClose, open := watchPrice(info.PreClose), watchPrice(info.Open)
	high, low := watchPrice(info.High), watchPrice(info.Low)
	shares, _ := contract.Num(info.Volume)
	volume := shares / 100
	amount, _ := contract.Num(info.Amount)
	ratio, _ := contract.Num(info.VolumeRatio)
	asOf, _ := contract.NormalizeAsOf(info.Date+" "+info.Time, info.Date, "")
	_, mainland := contract.NormalizeCode(info.Code)
	suspended := mainland && market.SnapshotRowSuspended(open, high, low, preClose, &volume, asOf)
	d, normalized := contract.DeriveQuoteRow(info.Code, suspended, price, open, preClose, high, low, nil)
	code := info.Code
	if normalized {
		code = d.Code
	}
	provider := strings.TrimSpace(info.Provider)
	if provider == "" {
		provider = data.QuoteProvider(code)
	}
	return WatchQuote{
		Code: code, Name: info.Name, Price: *displayPrice, PreClose: watchPriceOrZero(preClose),
		Open: watchPriceOrZero(open), High: watchPriceOrZero(high), Low: watchPriceOrZero(low),
		Volume: volume, Amount: amount, VolumeRatio: ratio,
		ChangeAmount: d.ChangeAmount, ChangePercent: d.ChangePct, OpenPct: d.OpenPct, Amplitude: d.Amplitude,
		BidVolume: market.SecurityLevelVolumeHands(sumLevels(info.B1V, info.B2V, info.B3V, info.B4V, info.B5V), provider),
		AskVolume: market.SecurityLevelVolumeHands(sumLevels(info.A1V, info.A2V, info.A3V, info.A4V, info.A5V), provider),
		Time:      info.Time, Date: info.Date, Provider: provider,
	}, true
}

// QuoteProvider 让前端问「这个代码实际走哪个数据商」，返回腾讯/新浪，合约返回空串。
// 直接转 data.QuoteProvider：与取数侧同一条规则（WB-035），页脚来源不再写死单边（WB-036）。
func (a *App) QuoteProvider(code string) string {
	return data.QuoteProvider(code)
}

// GetWatchMetrics 自选表的在线指标：资金、涨停、龙虎榜、区间与波动。
// 全部在线取，取不到的字段是 nil，前端显示"—"而不是 0。
func (a *App) GetWatchMetrics(codes []string) []data.OnlineMetrics {
	return data.GetWatchMetrics(codes)
}

// GetMarketRank 全市场榜单：按指标排序取前 N。数据来自进程内共享的全市场快照
// （代码表 30 分钟、行情 15 秒），多个榜单/温度组件同时打开时只打一轮行情接口。
func (a *App) GetMarketRank(req data.MarketRankRequest) data.MarketRankResult {
	return data.GetMarketRank(req)
}

// GetMarketOverview 大盘温度：五个指数 + 两市成交额 + 涨跌家数/涨跌停（由同一份快照计数）。
func (a *App) GetMarketOverview() data.MarketOverview {
	return data.GetMarketOverview()
}

// GetMarketTrend 大盘温度走势：五个指数当日分时 + 两市成交额今日/昨日累计。
func (a *App) GetMarketTrend() data.MarketTrend {
	return data.GetMarketTrend()
}

// GetBreadthHistory 涨跌分布的历史日度广度：只读本地复盘批次，不采集、不写回。
func (a *App) GetBreadthHistory(days int) data.BreadthHistory {
	return data.GetBreadthHistory(days)
}

// GetPoolSnapshot 池子快照：东财涨停/炸板/跌停/昨涨停四池 + 同花顺涨停原因。
// date 为空取最近一个有数据的交易日；短线情绪、涨停池、连板天梯共用这一份。
func (a *App) GetPoolSnapshot(date string) data.PoolSnapshot {
	return data.GetPoolSnapshot(date)
}

// GetLadderHistory 连板天梯：近 days 个交易日的涨停池按连板数分组，最新在前。
// 交易日从指数日K取，每天一份涨停池；某天失败就缺那一天，不补 0。
func (a *App) GetLadderHistory(days int) capability.LadderHistory {
	return capability.GetLadderHistory(days)
}

func watchPrice(raw string) *float64 {
	v, ok := contract.Num(raw)
	if !ok || v <= 0 {
		return nil
	}
	return &v
}

func watchPriceOrZero(price *float64) float64 {
	if price == nil {
		return 0
	}
	return *price
}

func sumLevels(values ...string) float64 {
	total := 0.0
	for _, raw := range values {
		v, _ := convertor.ToFloat(raw)
		if v > 0 {
			total += v
		}
	}
	return total
}
