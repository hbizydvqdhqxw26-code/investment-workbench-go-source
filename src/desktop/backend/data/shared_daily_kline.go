package data

import (
	"context"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// SharedDailyKLine adapts the marketdata day/week/month contract to the
// existing Wails chart result.
func SharedDailyKLine(ctx context.Context, code, period string, limit int, flag, through, provider string) (*KLineSourceResult, bool) {
	symbol, kind, ok := contract.ClassifyCode(code)
	_, nativeBoard := contract.ParseTHSBoardCode(symbol)
	if !ok || kind == contract.KindBoard && (!nativeBoard || period != "101") {
		return nil, false
	}
	var interval kline.Period
	switch period {
	case "101":
		interval = kline.Day
	case "102":
		interval = kline.Week
	case "103":
		interval = kline.Month
	default:
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	adjustment := tdxStockKLineAdjustment(flag)
	if kind == contract.KindIndex || nativeBoard {
		adjustment = "none"
	}
	req := kline.DailyRequest{Code: symbol, Through: through, Count: limit, Adjust: adjustment, Period: interval,
		OnlySource: provider, IncludeProvisional: !nativeBoard}
	if through != "" && adjustment == "qfq" {
		req.AdjustmentThrough = resolve.SystemClock().Today()
	}
	env := kline.Daily(ctx, req)
	if !env.HasValue() && env.Status != contract.StatusEmpty && ctx.Err() == nil {
		req.Repair = true
		env = kline.Daily(ctx, req)
	}
	return sharedDailyView(env, symbol, period), true
}

func sharedDailyView(env resolve.Envelope[kline.Series], symbol, period string) *KLineSourceResult {
	s := env.Value
	view := &KLineSourceResult{Source: s.Source, Adjustment: s.Adjustment, Status: env.Status,
		Issues: env.Issues, Note: s.Note, Provisional: s.Provisional, HistoryExhausted: s.HistoryExhausted,
		FetchedAt: env.FetchedAt, Cached: env.Layer == resolve.LayerFrozen || env.Layer == resolve.LayerMemo,
		Stale: env.Status == contract.StatusStale, OriginalQFQ: s.OriginalQFQ}
	if view.Source == "" {
		view.Source = env.Provider
	}
	if env.Status == contract.StatusEmpty {
		empty := []KLineData{}
		view.Data = &empty
		return view
	}
	if !env.HasValue() || len(s.Bars) == 0 {
		return view
	}
	rows := make([]KLineData, len(s.Bars))
	for i, row := range s.Bars {
		rows[i] = KLineData{Day: row.Day, Open: row.Open, High: row.High, Low: row.Low, Close: row.Close,
			RawOpen: row.RawOpen, RawHigh: row.RawHigh, RawLow: row.RawLow, RawClose: row.RawClose,
			Volume: row.Volume, VolumeUnit: row.VolumeUnit, VolumeAdjusted: row.VolumeAdjusted,
			Amount: row.Amount, AvgPrice: row.AvgPrice, AvgPriceEstimated: row.AvgPriceEstimated,
			PreClose: row.PreClose, ChangePercent: row.ChangePercent, ChangeValue: row.ChangeValue,
			Amplitude: row.Amplitude, TurnoverRate: row.TurnoverRate, TurnoverSource: row.TurnoverSource,
			VolumeRatio: row.VolumeRatio}
	}
	view.Data = &rows
	PopulateKLineSourceIndicators(view, symbol, period, true)
	return view
}

func hasOnlineDayRows(result *KLineSourceResult) bool {
	return result != nil && result.Data != nil && len(*result.Data) > 0
}

func onlineDayIndex(symbol string) bool {
	_, kind, valid := contract.ClassifyCode(symbol)
	return valid && kind == contract.KindIndex
}

func onlineDayETF(symbol string) bool {
	_, kind, valid := contract.ClassifyCode(symbol)
	return valid && kind == contract.KindETF
}

func onlineDayNumber(value string) (float64, bool) { return contract.Num(strings.TrimSpace(value)) }
