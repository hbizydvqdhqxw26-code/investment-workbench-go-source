package tdx

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	gotdx "github.com/bensema/gotdx"
	"github.com/bensema/gotdx/types"
)

// StockBasic 通达信代码表里的一只股票或场内基金（代码+名称+昨收+小数位+量单位）。
type StockBasic struct {
	StockCode    string  // 带市场前缀的小写代码，如 sh600519 / sz000001 / bj430047
	Code         string  // 不带前缀的纯代码，如 600519
	Name         string  // 证券名称
	Market       string  // 市场标识：SH/SZ/BJ
	PreClose     float64 // 昨收价
	DecimalPoint int8    // 价格小数位数
	VolUnit      uint16  // 成交量单位
}

// StockMarkets 沪深京三个市场，顺序与 gotdx examples/stock_all 一致。
var StockMarkets = []types.Market{types.MarketSZ, types.MarketSH, types.MarketBJ}

// StockList 用 client 拉取单个市场的全部证券，只留股票（types.IsStock 过滤指数/债券）与场内基金。
func StockList(client *gotdx.Client, market types.Market) ([]StockBasic, error) {
	items, err := client.StockAll(market.Uint8())
	if err != nil {
		return nil, err
	}
	marketStr := market.String()
	rows := make([]StockBasic, 0, len(items))
	for _, item := range items {
		// types.IsStock 要求 代码.SH/SZ/BJ 格式
		if !types.IsStock(item.Code+"."+marketStr) && !contract.IsOnExchangeFund(item.Code) {
			continue
		}
		rows = append(rows, StockBasic{
			StockCode:    strings.ToLower(marketStr) + item.Code,
			Code:         item.Code,
			Name:         item.Name,
			Market:       marketStr,
			PreClose:     item.PreClose,
			DecimalPoint: item.DecimalPoint,
			VolUnit:      item.VolUnit,
		})
	}
	return rows, nil
}

// NewMainClient 按拨测结果新建一个主行情客户端（尚未连接，首个请求时由 gotdx 连上）。
func NewMainClient() *gotdx.Client {
	addr, pool := DialAddresses("main", gotdx.MainHosts())
	return gotdx.New(ClientOptions(addr, pool)...)
}

// FetchStockLists 新开一条主行情连接取沪深京代码表，用完断开；单市场失败重连后重试一次，
// 重试仍失败的市场计入返回的错误，已取到的市场照常返回。
func FetchStockLists() ([]StockBasic, error) {
	client := NewMainClient()
	defer func() { client.Disconnect() }()
	var rows []StockBasic
	var errs []error
	for _, market := range StockMarkets {
		list, err := StockList(client, market)
		if err != nil {
			client.Disconnect()
			client = NewMainClient()
			list, err = StockList(client, market)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", market.String(), err))
			continue
		}
		rows = append(rows, list...)
	}
	return rows, errors.Join(errs...)
}
