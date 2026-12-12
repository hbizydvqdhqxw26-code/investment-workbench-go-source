package capability

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"math"
	"slices"
	"sort"
)

// Frozen acb5035c reference for exact JSON arithmetic parity.
func legacyMarketObservations(days []screener.DaySlice) map[string]*marketDailyObservations {
	days = slices.Clone(days)
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	out := map[string]*marketDailyObservations{}
	history := map[string][]float64{}
	previousDrop := map[string]bool{}
	// Only the immediately preceding market slice may supply a prior VWAP.
	type priorTrade struct{ vwap, amount float64 }
	previousTrades := map[string]priorTrade{}
	amounts, concentrations := []*float64{}, []*float64{}
	ptr := func(v float64) *float64 { return &v }
	mean := func(xs []*float64, n, minN int) *float64 {
		if len(xs) < minN {
			return nil
		}
		xs = xs[max(0, len(xs)-n):]
		sum := 0.0
		for _, x := range xs {
			if x == nil {
				return nil
			}
			sum += *x
		}
		return ptr(sum / float64(len(xs)))
	}
	median := func(xs []float64) *float64 {
		if len(xs) == 0 {
			return nil
		}
		sort.Float64s(xs)
		return ptr((xs[(len(xs)-1)/2] + xs[len(xs)/2]) / 2)
	}
	for _, day := range days {
		if len(day.Rows) == 0 {
			history = map[string][]float64{}
			previousDrop = map[string]bool{}
			previousTrades = map[string]priorTrade{}
			amounts = append(amounts, nil)
			concentrations = append(concentrations, nil)
			continue
		}
		o := &marketDailyObservations{}
		up, down, above, hi, lo := 0, 0, 0, 0, 0
		pcts, returns5, amts, dip := []float64{}, []float64{}, []float64{}, []float64{}
		nextDrop, seen := map[string]bool{}, map[string]bool{}
		nextTrades := map[string]priorTrade{}
		aboveVWAP, upBelowVWAP, large, largeAbove := 0, 0, 0, 0
		abovePrevVWAP, prevLarge, prevLargeAbove := 0, 0, 0
		for _, r := range day.Rows {
			code, kind, ok := contract.ClassifyCode(r.Market + r.Code)
			if !ok || kind != contract.KindStock || seen[code] {
				continue
			}
			if r.Close <= 0 || r.PrevClose <= 0 || math.IsNaN(r.Close) || math.IsNaN(r.PrevClose) || math.IsInf(r.Close, 0) || math.IsInf(r.PrevClose, 0) {
				// A present but invalid price cannot be treated as a suspension:
				// its return or adjustment is unknown, so future RI must restart.
				delete(history, code)
				delete(previousDrop, code)
				continue
			}
			seen[code] = true
			o.ValidSamples++
			// TDX volume is shares; dailyVWAP takes hands. Reuse its unit
			// and price-range guards, and never treat a missing amount as zero.
			volumeHands := float64(r.Volume) / 100
			vwap := dailyVWAP(r.TradeAmount(), &volumeHands, positiveDailyNumber(r.Low), positiveDailyNumber(r.High))
			if vwap != nil {
				o.VWAPSamples++
				nextTrades[code] = priorTrade{*vwap, r.AmountYuan}
				if r.Close > *vwap {
					aboveVWAP++
				}
				if r.Close > r.PrevClose && r.Close < *vwap {
					upBelowVWAP++
				}
				if r.AmountYuan >= 1e9 {
					large++
					if r.Close > *vwap {
						largeAbove++
					}
				}
			}
			if prev, ok := previousTrades[code]; ok {
				o.PrevVWAPSamples++
				if r.Close > prev.vwap {
					abovePrevVWAP++
				}
				if prev.amount >= 1e9 {
					prevLarge++
					if r.Close > prev.vwap {
						prevLargeAbove++
					}
				}
			}
			pct := (r.Close/r.PrevClose - 1) * 100
			pcts = append(pcts, pct)
			if pct > 0 {
				up++
			} else if pct < 0 {
				down++
			}
			if pct <= -7 {
				o.Drop7Count++
			}
			if previousDrop[code] {
				dip = append(dip, pct)
			}
			dn := market.LimitDownPriceFor(r.PrevClose, code, r.Name, day.Date)
			if pct <= -7 && !(r.High == r.Low && dn > 0 && r.Close <= dn+0.005) {
				nextDrop[code] = true
			}
			xs := history[code]
			base := 1.0
			if len(xs) > 0 {
				base = xs[len(xs)-1]
			}
			ri := base * r.Close / r.PrevClose
			xs = append(xs, ri)
			if len(xs) >= 20 {
				o.MA20Samples++
				sum := 0.0
				for _, v := range xs[len(xs)-20:] {
					sum += v
				}
				if ri > sum/20 {
					above++
				}
			}
			if len(xs) > 5 {
				returns5 = append(returns5, (ri/xs[len(xs)-6]-1)*100)
			}
			if len(xs) >= 60 {
				o.Window60Samples++
				w := xs[len(xs)-60 : len(xs)-1]
				if ri >= slices.Max(w) {
					hi++
				}
				if ri <= slices.Min(w) {
					lo++
				}
			}
			history[code] = slices.Clone(xs[max(0, len(xs)-60):])
			if !r.AmountMissing && r.AmountYuan >= 0 && !math.IsNaN(r.AmountYuan) && !math.IsInf(r.AmountYuan, 0) {
				amts = append(amts, r.AmountYuan)
			}
		}
		previousDrop = nextDrop
		previousTrades = nextTrades
		if o.ValidSamples == 0 {
			history = map[string][]float64{}
			amounts = append(amounts, nil)
			concentrations = append(concentrations, nil)
			continue
		}
		if o.MA20Samples > 0 {
			o.AboveMA20Share = ptr(float64(above) / float64(o.MA20Samples))
		}
		if o.VWAPSamples > 0 {
			o.CloseAboveVWAPShare = ptr(float64(aboveVWAP) / float64(o.VWAPSamples))
			o.UpButBelowVWAPCount, o.Amt10YiCount = &upBelowVWAP, &large
		}
		if large > 0 {
			o.Amt10YiAboveVWAPShare = ptr(float64(largeAbove) / float64(large))
		}
		if o.PrevVWAPSamples > 0 {
			o.CloseAbovePrevVWAPShare = ptr(float64(abovePrevVWAP) / float64(o.PrevVWAPSamples))
			o.PrevAmt10YiCount = &prevLarge
		}
		if prevLarge > 0 {
			o.PrevAmt10YiAbovePrevVWAPShare = ptr(float64(prevLargeAbove) / float64(prevLarge))
		}
		if o.Window60Samples > 0 {
			o.NewHighLowNet = ptr(float64(hi-lo) / float64(o.Window60Samples))
		}
		if up+down > 0 {
			o.UpRatio = ptr(float64(up) / float64(up+down))
		}
		o.DownRatio = ptr(float64(down) / float64(o.ValidSamples))
		o.MedianPct = median(pcts)
		o.Median5dPct = median(returns5)
		o.DipSamples = len(dip)
		if len(dip) > 0 {
			sum := 0.0
			for _, v := range dip {
				sum += v
			}
			o.DipFeedbackPct = ptr(sum / float64(len(dip)))
		}
		o.AmountSamples = len(amts)
		if len(amts) > 0 {
			sort.Sort(sort.Reverse(sort.Float64Slice(amts)))
			top20 := 0.0
			for _, v := range amts[:min(20, len(amts))] {
				top20 += v
			}
			o.Top20AmountYi = ptr(top20 / 1e8)
		}
		var amount *float64
		if len(amts) == o.ValidSamples {
			sum := 0.0
			for _, v := range amts {
				sum += v
			}
			amount = ptr(sum)
			o.AmountYi = ptr(sum / 1e8)
			if prev := mean(amounts, 20, 20); prev != nil && *prev > 0 {
				o.AmountRatio20 = ptr(sum / *prev)
			}
			if prev := mean(amounts, 250, 60); prev != nil && *prev > 0 {
				o.AmountRatio250 = ptr(sum / *prev)
			}
			if sum > 0 {
				top := 0.0
				for _, v := range amts[:min(50, len(amts))] {
					top += v
				}
				o.Top50Share = ptr(top / sum)
			}
		}
		if prev := mean(concentrations, 5, 5); prev != nil && o.Top50Share != nil {
			o.Top50VsPrev5 = ptr(*o.Top50Share - *prev)
		}
		amounts = append(amounts, amount)
		concentrations = append(concentrations, o.Top50Share)
		out[day.Date] = o
	}
	return out
}
