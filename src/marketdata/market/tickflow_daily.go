package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrTickFlowNoDailyRows identifies TickFlow's explicit empty history reply.
var ErrTickFlowNoDailyRows = errors.New("TickFlow 未返回任何日线")

// DailyRawBar 是在线源原样给出的一根不复权日线：价格为实际成交价；成交量（手）与成交额（元）未给出时为 nil。
// 不含昨收：除权除息日的交易所昨收参考价不等于上一根收盘价，不能由相邻两根推出。
type DailyRawBar struct {
	Date        string
	Open        float64
	High        float64
	Low         float64
	Close       float64
	VolumeHands *float64
	AmountYuan  *float64
}

// FetchTickFlowDailyRaw reads unadjusted tickflow_klines (period "1d", adjust "none") ending on lastDay (inclusive).
// 经行情出口（与腾讯等在线源 JSON 同一通道）。有 TickFlow Key 走付费端点；无 Key 或付费端点鉴权失败（401/403）时走 free-api（零 Key）。
// 实测（2026-12-04，600519.SH / 000905.SH）：timestamp 为上海零点毫秒，volume 为手，amount 为元。
func FetchTickFlowDailyRaw(ctx context.Context, code string, lastDay time.Time, count int) ([]DailyRawBar, error) {
	if len(code) != 8 || !(strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz") || strings.HasPrefix(code, "bj")) {
		return nil, fmt.Errorf("TickFlow 日线不支持 %s", code)
	}
	if count <= 0 {
		return nil, fmt.Errorf("TickFlow 日线根数须为正")
	}
	last := time.Date(lastDay.Year(), lastDay.Month(), lastDay.Day(), 0, 0, 0, 0, standardTradingLocation)
	symbol := tickFlowSymbol(code)
	params := url.Values{
		"symbols":  {symbol},
		"period":   {"1d"},
		"adjust":   {"none"},
		"count":    {strconv.Itoa(count)},
		"end_time": {strconv.FormatInt(last.AddDate(0, 0, 1).UnixMilli()-1, 10)},
	}
	rawKey := params.Encode()
	body, err := recordedFetch(ctx, "kline.tickflow", rawKey, func(ctx context.Context) ([]byte, error) {
		if key := ProviderAPIKey(ProviderKeyTickFlow); key != "" {
			body, status, err := readTickFlow(ctx, egressJSONClient, tickFlowURL, rawKey, key, "TickFlow 日线")
			if status != http.StatusUnauthorized && status != http.StatusForbidden {
				return body, err
			}
		}
		body, _, err := readTickFlow(ctx, egressJSONClient, tickFlowFreeURL, rawKey, "", "TickFlow 免费日线")
		return body, err
	})
	if err != nil {
		return nil, err
	}
	return parseTickFlowDaily(body, symbol, last.Format(time.DateOnly), count)
}

func parseTickFlowDaily(body []byte, symbol, lastDay string, count int) ([]DailyRawBar, error) {
	var reply struct {
		Data map[string]struct {
			Timestamp []int64    `json:"timestamp"`
			Open      []float64  `json:"open"`
			High      []float64  `json:"high"`
			Low       []float64  `json:"low"`
			Close     []float64  `json:"close"`
			Volume    []*float64 `json:"volume"`
			Amount    []*float64 `json:"amount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("TickFlow 日线格式异常: %w", err)
	}
	columns, found := reply.Data[symbol]
	if reply.Data != nil && len(reply.Data) == 0 {
		return nil, ErrTickFlowNoDailyRows
	}
	if !found || len(reply.Data) != 1 {
		return nil, fmt.Errorf("TickFlow 未返回 %s 的日线", symbol)
	}
	n := len(columns.Timestamp)
	if n > count || len(columns.Open) != n || len(columns.High) != n || len(columns.Low) != n || len(columns.Close) != n {
		return nil, fmt.Errorf("TickFlow %s 日线列长度不一致", symbol)
	}
	bars := make([]DailyRawBar, 0, n)
	var previous int64
	for i, stamp := range columns.Timestamp {
		// TickFlow labels dates at UTC+08:00 midnight, including the DST era.
		at := time.UnixMilli(stamp).In(standardTradingLocation)
		day := at.Format(time.DateOnly)
		if stamp <= previous || at.Hour() != 0 || at.Minute() != 0 || at.Second() != 0 || at.Nanosecond() != 0 || day > lastDay {
			return nil, fmt.Errorf("TickFlow %s 日线日期无效或越界: %s", symbol, day)
		}
		previous = stamp
		if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
			historical, inHistoricalWindow := historicalWeekendSession(at)
			if !inHistoricalWindow {
				return nil, fmt.Errorf("TickFlow %s 日线落在周末休市日: %s", symbol, day)
			}
			if !historical.Known {
				// Some early rows are carry-forwards. Rows without a verified
				// session cannot disqualify the other candles in the response.
				continue
			}
		}
		bar := DailyRawBar{Date: day, Open: columns.Open[i], High: columns.High[i], Low: columns.Low[i], Close: columns.Close[i]}
		if bar.Open <= 0 || bar.Close <= 0 || bar.Low <= 0 || bar.Low > min(bar.Open, bar.Close) || bar.High < max(bar.Open, bar.Close) {
			return nil, fmt.Errorf("TickFlow %s 日线价格无效: %s", symbol, day)
		}
		if len(columns.Volume) == n && columns.Volume[i] != nil && *columns.Volume[i] >= 0 {
			bar.VolumeHands = columns.Volume[i]
		}
		if len(columns.Amount) == n && columns.Amount[i] != nil && *columns.Amount[i] >= 0 {
			bar.AmountYuan = columns.Amount[i]
		}
		if bar.VolumeHands != nil && bar.AmountYuan != nil && (*bar.VolumeHands > 0) != (*bar.AmountYuan > 0) {
			// 一边为零、另一边为正不是确认的无成交，只保留为正的一边。
			if *bar.VolumeHands == 0 {
				bar.VolumeHands = nil
			} else {
				bar.AmountYuan = nil
			}
		}
		bars = append(bars, bar)
	}
	return bars, nil
}
