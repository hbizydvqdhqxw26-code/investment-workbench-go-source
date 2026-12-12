package market

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// FuturesNetPosition 东财 RPT_FUTU_NET_POSITION 的一行；源缺的字段为 nil。
type FuturesNetPosition struct {
	TradeDate     string
	SettlePrice   *float64
	LongPosition  *int64
	LongChange    *int64
	ShortPosition *int64
	ShortChange   *int64
	NetPosition   *int64
	IndexClose    *float64
	IndexChange   *float64
	Basis         *float64
}

// fetchEastMoneyNetPositionBody 取某合约最近 days 个交易日的原始响应（按交易日降序）。
func FetchEastMoneyNetPositionBody(ctx context.Context, contract string, days int) (string, error) {
	filter := fmt.Sprintf("(SECURITY_CODE=\"%s\")", contract)
	u := "https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_FUTU_NET_POSITION&columns=ALL" +
		fmt.Sprintf("&pageSize=%d&pageNumber=1&source=WEB&client=WEB&sortColumns=TRADE_DATE&sortTypes=-1&filter=", days) +
		url.QueryEscape(filter)
	raw, err := marketJSONGet(ctx, u, "https://data.eastmoney.com/")
	return string(raw), err
}

// ParseEastMoneyNetPosition 解析 RPT_FUTU_NET_POSITION 响应，返回按交易日升序的记录。
// 响应不成功是错误；成功但没有数据返回空切片。交易日不是 YYYY-MM-DD 开头的行视为坏数据报错。
func ParseEastMoneyNetPosition(body string) ([]FuturesNetPosition, error) {
	if !gjson.Valid(body) {
		return nil, fmt.Errorf("响应不是合法 JSON")
	}
	if !gjson.Get(body, "success").Bool() {
		return nil, fmt.Errorf("响应不成功：%s", gjson.Get(body, "message").String())
	}
	arr := gjson.Get(body, "result.data").Array()
	records := make([]FuturesNetPosition, 0, len(arr))
	for _, item := range arr {
		date := item.Get("TRADE_DATE").String()
		if len(date) < 10 {
			return nil, fmt.Errorf("交易日格式异常：%q", date)
		}
		if _, err := time.Parse(time.DateOnly, date[:10]); err != nil {
			return nil, fmt.Errorf("交易日格式异常：%q", date)
		}
		records = append(records, FuturesNetPosition{
			TradeDate:     date[:10],
			SettlePrice:   optionalFuturesFloat(item, "SETTLE_PRICE"),
			LongPosition:  optionalFuturesInt(item, "TOTAL_LONG_POSITION"),
			LongChange:    optionalFuturesInt(item, "LP_CHANGE_TOTAL"),
			ShortPosition: optionalFuturesInt(item, "TOTAL_SHORT_POSITION"),
			ShortChange:   optionalFuturesInt(item, "SP_CHANGE_TOTAL"),
			NetPosition:   optionalFuturesInt(item, "NET_POSITION"),
			IndexClose:    optionalFuturesFloat(item, "CLOSE_PRICE"),
			IndexChange:   optionalFuturesFloat(item, "CLOSE_PRICE_CHANGE"),
			Basis:         optionalFuturesFloat(item, "BASIS"),
		})
	}
	// 接口按日期降序返回，反转为升序
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}
	return records, nil
}

func optionalFuturesFloat(item gjson.Result, key string) *float64 {
	v := item.Get(key)
	if !v.Exists() || v.Type == gjson.Null || (v.Type == gjson.String && strings.TrimSpace(v.Str) == "") {
		return nil
	}
	f := v.Float()
	return &f
}

func optionalFuturesInt(item gjson.Result, key string) *int64 {
	v := item.Get(key)
	if !v.Exists() || v.Type == gjson.Null || (v.Type == gjson.String && strings.TrimSpace(v.Str) == "") {
		return nil
	}
	n := v.Int()
	return &n
}
