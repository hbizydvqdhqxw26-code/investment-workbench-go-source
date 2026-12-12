package data

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/apppath"
)

type (
	MarketSnapshotRow    = market.MarketSnapshotRow
	MarketSnapshotBundle = market.MarketSnapshotBundle
	MarketRankRequest    = market.MarketRankRequest
	MarketRankResult     = market.MarketRankResult
	MarketIndexQuote     = market.MarketIndexQuote
	MarketOverview       = market.MarketOverview
	TrendPoint           = market.TrendPoint
	IndexTrend           = market.IndexTrend
	AmountPoint          = market.AmountPoint
	AmountTrend          = market.AmountTrend
	MarketTrend          = market.MarketTrend
	BoardRankRow         = market.BoardRankRow
	BoardRankResult      = market.BoardRankResult
	BKConstituentsFetch  = market.BKConstituentsFetch
	BreadthBin           = market.BreadthBin
)

const (
	EastmoneyBoardQuoteSource = market.EastmoneyBoardQuoteSource
	BKConstituentsOK          = market.BKConstituentsOK
	BKConstituentsEmpty       = market.BKConstituentsEmpty
	BKConstituentsPartial     = market.BKConstituentsPartial
	BKConstituentsUnavailable = market.BKConstituentsUnavailable
)

func ConfigureMarketSnapshotCache() {
	egress.Configure(apppath.File("market-egress.json"))
	market.ConfigureTradingCalendarCache(apppath.File("trading-calendar.json"))
	market.ConfigureCNINFODirectoryCache(apppath.File("cninfo-directory.json"))
	market.ConfigureProviderKeysFile(apppath.File("market-api-keys.json"))
	ConfigureDynamicBoardsFile(apppath.File("dynamic-boards.json"))
	ConfigureCustomIndicatorsFile(apppath.File("custom-indicators.json"))
	lhb.ConfigureHotMoneySeatsFile(apppath.File("hot_money_seats.json"))
}

// 全市场行情读 datasets/quotes（来源顺序、缓存、过期、换源、收盘定稿由解析器负责），以下都从同一份行情算出。
func GetMarketRank(req MarketRankRequest) MarketRankResult {
	q, st := quotes.Get(context.Background())
	return market.RankFrom(q, st, req)
}

func GetMarketTrend() MarketTrend { return minute.MarketTrend(context.Background()) }

// GetMarketOverview 五个指数 + 涨跌家数来自全市场行情；两市成交额用当日分时（上证 + 深证综指），带时点与来源。
func GetMarketOverview() MarketOverview {
	ov := market.OverviewFrom(quotes.Get(context.Background()))
	minute.FillOverviewAmount(context.Background(), &ov)
	return ov
}

// getFreshMarketOverview 供定时留存等低频采集器使用：盘中缓存过期时等待共享刷新完成，不记录 SWR 旧快照。
func getFreshMarketOverview() MarketOverview {
	ctx := resolve.WithFresh(context.Background())
	ov := market.OverviewFrom(quotes.GetFresh(ctx))
	minute.FillOverviewAmount(ctx, &ov)
	return ov
}

type BoardRankApi struct{}

func NewBoardRankApi() *BoardRankApi { return &BoardRankApi{} }

func (*BoardRankApi) GetBoardRank(boardType, sortBy string, asc bool, limit int) BoardRankResult {
	return board.ReadRank(context.Background(), boardType, sortBy, asc, limit)
}

func msPrefixed(code string) string {
	normalized, _ := contract.NormalizeCode(code)
	return normalized
}
