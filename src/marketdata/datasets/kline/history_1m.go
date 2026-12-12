package kline

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	MinuteBarsDataset = "kline.history.1m"
	SourceMinuteBars  = "tickflow-native-1m"
	minuteBarsBasis   = "native_1m_ohlcv：TickFlow 未复权分钟线，量（手）、额（元）；开盘起连续且累计量为正时有 cum_vwap"
)

type MinuteBar struct {
	Date    string   `json:"date"`
	Time    string   `json:"time"`
	Open    float64  `json:"open"`
	High    float64  `json:"high"`
	Low     float64  `json:"low"`
	Close   float64  `json:"close"`
	Volume  float64  `json:"volume"`
	Amount  float64  `json:"amount"`
	CumVWAP *float64 `json:"cum_vwap"`
}

// History1m resolves a day's TickFlow-native, unadjusted bars, including the opening point.
func History1m(ctx context.Context, code, day string) resolve.Envelope[minute.HistorySeries[MinuteBar]] {
	return newMinuteBarsResolver(resolve.SystemClock(), sources.Cache().Store).
		Resolve(ctx, resolve.Key{Subject: code, Date: day})
}

func newMinuteBarsResolver(clock resolve.Clock, store resolve.Store) *resolve.Resolver[minute.HistorySeries[MinuteBar]] {
	return minute.NewHistoryResolver(clock, store, MinuteBarsDataset, minuteBarsBasis, SourceMinuteBars, false,
		market.FetchTickFlowHistoryMinute, decodeMinuteBars)
}

type tickFlowMinuteColumns struct {
	Timestamp []int64    `json:"timestamp"`
	Open      []*float64 `json:"open"`
	High      []*float64 `json:"high"`
	Low       []*float64 `json:"low"`
	Close     []*float64 `json:"close"`
	Volume    []*float64 `json:"volume"`
	Amount    []*float64 `json:"amount"`
}

func decodeMinuteBars(body []byte, code, day string) (minute.HistorySeries[MinuteBar], error) {
	var empty minute.HistorySeries[MinuteBar]
	var reply struct {
		Data map[string]tickFlowMinuteColumns `json:"data"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return empty, err
	}
	col := reply.Data[code[2:]+"."+strings.ToUpper(code[:2])]
	n := len(col.Timestamp)
	if n == 0 {
		return empty, fmt.Errorf("TickFlow 未返回 %s %s 的原生 1m 行情", code, day)
	}
	if len(col.Open) != n || len(col.High) != n || len(col.Low) != n || len(col.Close) != n || len(col.Volume) != n || len(col.Amount) != n {
		return empty, fmt.Errorf("TickFlow %s %s 的 1m 响应列长度不一致", code, day)
	}
	times := market.HistoryMinuteTimes(true)
	rows := make([]MinuteBar, 0, n)
	lastIndex := -1
	continuous := true
	var volume, amount float64
	for i, stamp := range col.Timestamp {
		at := time.UnixMilli(stamp).In(market.TradingLocation)
		label := at.Format("15:04:05")
		index, valid := slices.BinarySearch(times, label)
		if at.Format(time.DateOnly) != day || at.Nanosecond() != 0 || !valid || index <= lastIndex {
			return empty, fmt.Errorf("TickFlow %s %s 的 1m 时间无效、重复或越界：%s", code, day, at.Format(time.RFC3339Nano))
		}
		open, high, low, close := col.Open[i], col.High[i], col.Low[i], col.Close[i]
		lots, yuan := col.Volume[i], col.Amount[i]
		if open == nil || high == nil || low == nil || close == nil || lots == nil || yuan == nil ||
			*low <= 0 || *low > min(*open, *close) || *high < max(*open, *close) || *lots < 0 || *yuan < 0 ||
			(*lots == 0 && *yuan != 0) {
			return empty, fmt.Errorf("TickFlow %s %s %s 的 1m 价量额无效", code, day, label)
		}
		row := MinuteBar{Date: day, Time: label, Open: *open, High: *high, Low: *low, Close: *close, Volume: *lots, Amount: *yuan}
		continuous = continuous && index == lastIndex+1
		if continuous {
			volume += row.Volume
			amount += row.Amount
			if volume > 0 {
				vwap := amount / (100 * volume)
				row.CumVWAP = &vwap
			}
		}
		rows = append(rows, row)
		lastIndex = index
	}
	return minute.HistorySeries[MinuteBar]{Rows: rows, AsOf: day + " " + rows[n-1].Time, Complete: continuous && n == len(times)}, nil
}
