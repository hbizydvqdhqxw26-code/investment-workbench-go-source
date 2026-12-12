package capability

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type marketPositionCoverage struct {
	Date   string         `json:"date"`
	Status string         `json:"status"`
	Target int            `json:"target"`
	Counts map[string]int `json:"samples"`
}

func readMarketPositionCoverage(ctx context.Context) *marketPositionCoverage {
	date, err := resolve.SystemClock().ForContext(ctx).LatestDay()
	if err != nil {
		return nil
	}
	const n = market.PositionWindow + 1
	b := breadth.History(ctx, date, n)
	amount, _ := index.TwoMarketAmount(ctx, date, n)
	pct, _ := index.PctHistory(ctx, "sh000001", date, n)
	if len(b.Days)+len(amount)+len(pct) == 0 {
		return nil
	}
	series := map[string][]market.DatedValue{
		"up_count": {}, "down_count": {}, "flat_count": {}, "median_pct": {},
		"amount_total": amount, "sh_index_pct": pct,
	}
	for _, row := range b.Days {
		for _, metric := range []struct {
			key   string
			value float64
		}{
			{"up_count", float64(row.Up)}, {"down_count", float64(row.Down)}, {"flat_count", float64(row.Flat)},
		} {
			series[metric.key] = append(series[metric.key], market.DatedValue{Date: row.Date, Value: metric.value})
		}
		if row.MedianPct != nil {
			series["median_pct"] = append(series["median_pct"], market.DatedValue{Date: row.Date, Value: *row.MedianPct})
		}
	}
	out := &marketPositionCoverage{
		Date: date, Target: market.PositionWindow, Status: contract.StatusOK, Counts: make(map[string]int, len(series)),
	}
	for key, values := range series {
		n := market.PositionOf(nil, "", values, date, "", "close").Samples
		out.Counts[key] = n
		if n < out.Target {
			out.Status = contract.StatusPartial
		}
	}
	return out
}
