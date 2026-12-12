package minute

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bensema/gotdx/proto"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	TDXHistoryDataset = "minute.history"
	SourceTDXHistory  = "tdx-history-minute"
	tdxHistoryBasis   = "minute_sample：通达信采样价、vendor_avg 供应商均价、成交量（手）；序号按完整交易时段推定时间"
)

type TDXHistoryPoint struct {
	Date      string  `json:"date"`
	Time      string  `json:"time"`
	Seq       int     `json:"seq"`
	Price     float64 `json:"price"`
	VendorAvg float64 `json:"vendor_avg"`
	Volume    int     `json:"volume"`
}

// History resolves a specific trading day's original TongdaXin price samples.
func History(ctx context.Context, code, day string) resolve.Envelope[HistorySeries[TDXHistoryPoint]] {
	r := newTDXHistoryResolver(resolve.SystemClock(), sources.Cache().Store, market.FetchTDXHistoryMinutes)
	return r.Resolve(ctx, resolve.Key{Subject: code, Date: day})
}

func newTDXHistoryResolver(clock resolve.Clock, store resolve.Store, fetch func(context.Context, string, string) ([]byte, error)) *resolve.Resolver[HistorySeries[TDXHistoryPoint]] {
	return NewHistoryResolver(clock, store, TDXHistoryDataset, tdxHistoryBasis, SourceTDXHistory, true, fetch, decodeTDXHistory)
}

func decodeTDXHistory(body []byte, code, day string) (HistorySeries[TDXHistoryPoint], error) {
	var raw proto.GetHistoryMinuteTimeDataReply
	if err := json.Unmarshal(body, &raw); err != nil {
		return HistorySeries[TDXHistoryPoint]{}, err
	}
	rows, err := tdxHistoryPoints(raw, code, day)
	if err != nil {
		return HistorySeries[TDXHistoryPoint]{}, err
	}
	return HistorySeries[TDXHistoryPoint]{Rows: rows, AsOf: day + " " + rows[len(rows)-1].Time, Complete: true}, nil
}

// tdxHistoryPoints 把一只证券一天的通达信历史分时回复转成按完整交易时段推定时间的点（Seq 1 为 09:31，240 为 15:00）。
func tdxHistoryPoints(raw proto.GetHistoryMinuteTimeDataReply, code, day string) ([]TDXHistoryPoint, error) {
	times := market.HistoryMinuteTimes(false)
	if len(raw.List) != len(times) || len(raw.List) != int(raw.Count) {
		return nil, fmt.Errorf("通达信 %s %s 返回 %d 点，需 %d 点才能推定时间", code, day, len(raw.List), len(times))
	}
	rows := make([]TDXHistoryPoint, len(times))
	for i, point := range raw.List {
		if point.Price <= 0 || point.Avg <= 0 || point.Vol < 0 {
			return nil, fmt.Errorf("通达信 %s %s 第 %d 点价格、均价或成交量无效", code, day, i+1)
		}
		rows[i] = TDXHistoryPoint{Date: day, Time: times[i], Seq: i + 1, Price: point.Price, VendorAvg: point.Avg, Volume: point.Vol}
	}
	return rows, nil
}
