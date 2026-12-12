package market

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// FetchTickFlowHistoryMinute requests native unadjusted 1m bars for one Shanghai date.
func FetchTickFlowHistoryMinute(ctx context.Context, code, day string) ([]byte, error) {
	if len(code) != 8 {
		return nil, fmt.Errorf("TickFlow 证券代码无效：%s", code)
	}
	start, err := time.ParseInLocation(time.DateOnly, day, TradingLocation)
	if err != nil {
		return nil, err
	}
	key := ProviderAPIKey(ProviderKeyTickFlow)
	if key == "" {
		return nil, fmt.Errorf("未配置 TickFlow Key")
	}
	params := url.Values{
		"symbols": {tickFlowSymbol(code)}, "period": {"1m"}, "adjust": {"none"},
		"count":      {strconv.Itoa(tickFlowMinuteRowsPerDay)},
		"start_time": {strconv.FormatInt(start.UnixMilli(), 10)},
		"end_time":   {strconv.FormatInt(start.AddDate(0, 0, 1).UnixMilli()-1, 10)},
	}
	body, _, err := readTickFlow(ctx, egressJSONClient, tickFlowURL, params.Encode(), key, "TickFlow 原生 1m")
	return body, err
}
