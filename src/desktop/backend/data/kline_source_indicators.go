package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"go-stock/backend/db"
	"math"
	"strings"
)

// PopulateKLineSourceIndicators attaches Go single-source 4-group source indicators
// (reusing backend/screener) onto result, aligned 1:1 with *result.Data, and ensures
// single-source ChangePercent/ChangeValue plus canonical security Name are populated.
func PopulateKLineSourceIndicators(result *KLineSourceResult, code, klt string, managed bool) {
	if result != nil && strings.TrimSpace(result.Name) == "" {
		if name := securitycatalog.LookupName(db.Dao, code); name != "" {
			result.Name = name
		}
	}
	if !hasOnlineDayRows(result) {
		return
	}
	populateKLineChangeFieldsOnResult(result, 0)
	rows := *result.Data
	period := strings.TrimSpace(klt)
	if period == "" {
		period = "101"
	}
	basis := klineSourcePriceBasis(result, code, managed)
	verifiedFrom, verifiedEnd := klineSourceVerifiedBounds(rows, result.ProviderQFQSince, result.ProviderQFQThrough)
	inputs := klineSourceBarInputs(rows, result.Source, code, result.Adjustment, managed)
	result.SourceIndicators = screener.ComputeChartSourceIndicators(code, inputs, screener.SourceIndicatorOptions{
		Period:       period,
		PriceBasis:   basis,
		VerifiedFrom: verifiedFrom,
		VerifiedEnd:  verifiedEnd,
		Now:          resolve.SystemClock().Now(),
	})
}

func klineSourcePriceBasis(result *KLineSourceResult, code string, managed bool) string {
	if onlineDayBoard(code) {
		return "board"
	}
	if onlineDayIndex(code) {
		return "index"
	}
	if onlineDayETF(code) {
		return "etf"
	}
	if !managed {
		return "qfq"
	}
	if result.Adjustment != "qfq" {
		return "display-only"
	}
	if result.ProviderQFQ {
		return "provider-qfq"
	}
	if result.Source == "eastmoney" || result.OriginalQFQ {
		return "qfq"
	}
	return "display-only"
}

func onlineDayBoard(code string) bool {
	if _, ok := contract.ParseTHSBoardCode(code); ok {
		return true
	}
	_, ok := contract.NormalizeBoardCode(strings.TrimPrefix(strings.TrimSpace(code), "90."))
	return ok
}

func klineSourceVerifiedBounds(rows []KLineData, since, through string) (from, end int) {
	n := len(rows)
	end = n
	if through != "" {
		for i, row := range rows {
			if row.Day > through {
				end = i
				break
			}
		}
	}
	if since != "" {
		from = n
		for i, row := range rows {
			if row.Day >= since {
				from = i
				break
			}
		}
	}
	if from > end {
		from = end
	}
	return from, end
}

func klineSourceBarInputs(rows []KLineData, source, code, adjust string, managed bool) []screener.BarInput {
	inputs := make([]screener.BarInput, len(rows))
	isIndex := onlineDayIndex(code)
	isETF := onlineDayETF(code)
	isBoard := onlineDayBoard(code)
	_, isAShareKind, isAShare := contract.ClassifyCode(code)
	isAShare = isAShare && isAShareKind == contract.KindStock
	estimatedTurnover := !managed && (source == "tdx" || source == "tdx-mac" || source == "tdx-mac-ex")
	isTDXDaily := source == "tdx-cache" || source == "tdx-online" || source == "tdx-index-cache" || source == "tdx-index-online"
	for i, row := range rows {
		open, okO := onlineDayNumber(row.Open)
		high, okH := onlineDayNumber(row.High)
		low, okL := onlineDayNumber(row.Low)
		closeP, okC := onlineDayNumber(row.Close)
		if !okO {
			open = math.NaN()
		}
		if !okH {
			high = math.NaN()
		}
		if !okL {
			low = math.NaN()
		}
		if !okC {
			closeP = math.NaN()
		}

		vol := math.NaN()
		var rawVol float64
		hasRawVol := false
		if !row.VolumeAdjusted {
			if v, ok := kLineNonnegative(row.Volume); ok {
				rawVol, hasRawVol = v, true
				switch strings.ToLower(strings.TrimSpace(row.VolumeUnit)) {
				case "shares":
					vol = v / 100.0
				case "hands":
					vol = v
				default:
					if !managed {
						if source == "sina" {
							vol = v / 100.0
						} else {
							vol = v
						}
					}
				}
			}
		}

		amt := math.NaN()
		if a, ok := kLineNonnegative(row.Amount); ok {
			if !(a == 0 && hasRawVol && rawVol > 0) {
				amt = a
			}
		}

		rawOpen, okRO := klinePositiveFloat(row.RawOpen)
		rawHigh, okRH := klinePositiveFloat(row.RawHigh)
		rawLow, okRL := klinePositiveFloat(row.RawLow)
		rawClose, okRC := klinePositiveFloat(row.RawClose)
		completeRaw := okRO && okRH && okRL && okRC
		if !completeRaw {
			rawOpen, rawHigh, rawLow, rawClose = math.NaN(), math.NaN(), math.NaN(), math.NaN()
		}

		preClose := math.NaN()
		if completeRaw || adjust == "none" {
			if pc, ok := klinePositiveFloat(row.PreClose); ok {
				preClose = pc
			}
		}

		turnover := math.NaN()
		if !isIndex && !isETF && !isBoard && !estimatedTurnover && !row.VolumeAdjusted {
			if tr, ok := kLineNonnegative(row.TurnoverRate); ok {
				turnover = tr
			}
		}

		avgPrice := math.NaN()
		avgEstimated := false
		if !isIndex && !isBoard && !row.VolumeAdjusted {
			if ap, ok := klinePositiveFloat(row.AvgPrice); ok {
				avgPrice = ap
				avgEstimated = row.AvgPriceEstimated
			} else if adjust == "none" && !isTDXDaily && isAShare && !math.IsNaN(vol) && vol > 0 && !math.IsNaN(amt) && amt > 0 {
				avgPrice = amt / (vol * 100.0)
			}
		}

		inputs[i] = screener.BarInput{
			Date:              strings.TrimSpace(row.Day),
			Open:              open,
			High:              high,
			Low:               low,
			Close:             closeP,
			PrevClose:         preClose,
			Volume:            vol,
			Amount:            amt,
			Turnover:          turnover,
			RawOpen:           rawOpen,
			RawHigh:           rawHigh,
			RawLow:            rawLow,
			RawClose:          rawClose,
			AvgPrice:          avgPrice,
			HasAvgPrice:       true,
			AvgPriceEstimated: avgEstimated,
		}
	}
	return inputs
}

func klinePositiveFloat(raw string) (float64, bool) {
	v, ok := onlineDayNumber(raw)
	return v, ok && v > 0
}
