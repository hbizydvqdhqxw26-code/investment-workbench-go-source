package capability

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

// marketDailyObservations contains measured distributions, never a phase or cycle.
// Shares are 0..1; pct fields are percentage points. Every window is backward-only.
type marketDailyObservations struct {
	ValidSamples                  int      `json:"valid_samples"`
	MA20Samples                   int      `json:"ma20_samples"`
	Window60Samples               int      `json:"window60_samples"`
	AmountSamples                 int      `json:"amount_samples"`
	DipSamples                    int      `json:"previous_drop7_samples_observed_today"`
	AboveMA20Share                *float64 `json:"above_ma20_share"`
	NewHighLowNet                 *float64 `json:"new_high_low_net_share"`
	MedianPct                     *float64 `json:"median_pct"`
	Median5dPct                   *float64 `json:"median_5d_pct"`
	Drop7Count                    int      `json:"drop7_count"`
	UpRatio                       *float64 `json:"up_share_excluding_flat"`
	DownRatio                     *float64 `json:"down_share"`
	DipFeedbackPct                *float64 `json:"previous_drop7_mean_pct"`
	AmountYi                      *float64 `json:"amount_yi"`
	AmountRatio20                 *float64 `json:"amount_ratio_prev20"`
	AmountRatio250                *float64 `json:"amount_ratio_prev250"`
	Top50Share                    *float64 `json:"top50_amount_share"`
	Top50VsPrev5                  *float64 `json:"top50_share_minus_prev5_mean"`
	VWAPSamples                   int      `json:"vwap_samples"`
	PrevVWAPSamples               int      `json:"prev_vwap_samples"`
	CloseAboveVWAPShare           *float64 `json:"close_above_vwap_share"`
	UpButBelowVWAPCount           *int     `json:"up_but_below_vwap_count"`
	CloseAbovePrevVWAPShare       *float64 `json:"close_above_prev_vwap_share"`
	Amt10YiCount                  *int     `json:"amt10yi_count"`
	Amt10YiAboveVWAPShare         *float64 `json:"amt10yi_above_vwap_share"`
	PrevAmt10YiCount              *int     `json:"prev_amt10yi_count"`
	PrevAmt10YiAbovePrevVWAPShare *float64 `json:"prev_amt10yi_above_prev_vwap_share"`
	Top20AmountYi                 *float64 `json:"top20_amount_yi"`
}

var marketObservationsSpec = resolve.DatasetSpec[*marketDailyObservations]{
	ID: "market.tdx_obs", Basis: "tdx-observations-v1:backward-RI60-MA20-amount250-VWAP",
}

type marketReturnWindow struct {
	values  [60]float64
	n, next int
}

func (w *marketReturnWindow) ago(offset int) float64 {
	return w.values[(w.next+len(w.values)-1-offset)%len(w.values)]
}

func (w *marketReturnWindow) append(value float64) {
	w.values[w.next] = value
	w.next = (w.next + 1) % len(w.values)
	w.n = min(w.n+1, len(w.values))
}

// addMarketHistoryObservations reads the existing raw daily archive. It does not
// run the research engine, read its caches, or synchronously download years of data.
func addMarketHistoryObservations(ctx context.Context, rows map[string]*marketHistoryRow, dates []string) []string {
	if len(dates) == 0 {
		return nil
	}
	local := resolve.WithOffline(ctx)
	stored, err := sources.TDXStoredDates(local, dates[len(dates)-1], len(dates)+250)
	if err != nil || len(stored) == 0 {
		return []string{"本地 TDX 日线无覆盖，独立价格/成交统计未知"}
	}
	expected, err := resolve.SystemClock().ForContext(ctx).TradingDaysBack(dates[len(dates)-1], len(dates)+250)
	if err != nil || len(expected) == 0 {
		return []string{"交易日历不可用，未跨缺日计算 TDX 窗口统计"}
	}
	sort.Strings(expected)
	available := map[string]bool{}
	firstStored := ""
	for _, d := range stored {
		day := normYMD10(d)
		available[day] = true
		if firstStored == "" || day < firstStored {
			firstStored = day
		}
	}
	expectedIdx := make(map[string]int, len(expected))
	for i, d := range expected {
		expectedIdx[d] = i
	}
	// Fingerprint each day's own 250-day availability window in Basis so
	// different --days spans reuse one canonical row per day while gap fills invalidate.
	dayBasis := make(map[string]string, len(dates))
	for _, day := range dates {
		idx, ok := expectedIdx[day]
		if !ok {
			continue
		}
		win := expected[max(0, idx-250) : idx+1]
		var b strings.Builder
		for _, d := range win {
			if d < firstStored {
				continue
			}
			b.WriteString(d)
			if available[d] {
				b.WriteString(":1,")
			} else {
				b.WriteString(":0,")
			}
		}
		sum := sha256.Sum256([]byte(b.String()))
		dayBasis[day] = fmt.Sprintf("%s|w:%x", marketObservationsSpec.Basis, sum[:8])
	}
	store := sources.Cache().Store
	if store != nil && !resolve.ForceRefresh(ctx) {
		cached, _ := store.Many(local, marketObservationsSpec.ID, "", "", dates)
		hits := 0
		for _, day := range dates {
			rec, ok := cached[day]
			wantBasis := dayBasis[day]
			var observation *marketDailyObservations
			if ok && rec.Finalized && wantBasis != "" && rec.Basis == wantBasis &&
				json.Unmarshal(rec.Payload, &observation) == nil && observation != nil && observation.ValidSamples > 0 {
				rows[day].TDX = observation
				hits++
			}
		}
		if hits == len(dates) {
			return nil
		}
	}
	days := make([]screener.DaySlice, 0, len(expected))
	for _, day := range expected {
		// Before the archive began there is no observed window to interrupt.
		// Missing days inside its coverage still break the rolling calculation.
		if day < firstStored {
			continue
		}
		ds := screener.DaySlice{Date: day}
		if available[day] {
			ds.Rows, _ = sources.TDXDay(local, day, true)
		}
		days = append(days, ds)
	}
	observations := marketObservations(days)
	missing := 0
	for _, day := range dates {
		rows[day].TDX = observations[day]
		if rows[day].TDX == nil {
			missing++
		} else if wantBasis := dayBasis[day]; wantBasis != "" && resolve.Writable(store) {
			if body, err := json.Marshal(rows[day].TDX); err == nil {
				_ = store.Put(ctx, resolve.Record{Key: resolve.Key{Dataset: marketObservationsSpec.ID, Date: day},
					Payload: body, Basis: wantBasis, Status: contract.StatusOK, Provider: "tdx.daily", Finalized: true})
			}
		}
	}
	if missing > 0 {
		return []string{fmt.Sprintf("TDX 描述统计缺 %d/%d 个请求日；窗口不足字段保留 null", missing, len(dates))}
	}
	return nil
}

// marketObservations keeps the research branch's independent arithmetic: RI is
// compounded close/exchange-preclose; MA20 and highs/lows use valid stock days.
// An absent market day breaks windows. Missing amounts are unknown, not zero.
func marketObservations(days []screener.DaySlice) map[string]*marketDailyObservations {
	days = slices.Clone(days)
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	out := map[string]*marketDailyObservations{}
	history := map[string]*marketReturnWindow{}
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
			history = map[string]*marketReturnWindow{}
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
			if xs == nil {
				xs = &marketReturnWindow{}
				history[code] = xs
			}
			base := 1.0
			if xs.n > 0 {
				base = xs.ago(0)
			}
			ri := base * r.Close / r.PrevClose
			xs.append(ri)
			if xs.n >= 20 {
				o.MA20Samples++
				sum := 0.0
				for offset := 19; offset >= 0; offset-- {
					sum += xs.ago(offset)
				}
				if ri > sum/20 {
					above++
				}
			}
			if xs.n > 5 {
				returns5 = append(returns5, (ri/xs.ago(5)-1)*100)
			}
			if xs.n >= 60 {
				o.Window60Samples++
				high, low := xs.ago(1), xs.ago(1)
				for offset := 2; offset < 60; offset++ {
					high, low = max(high, xs.ago(offset)), min(low, xs.ago(offset))
				}
				if ri >= high {
					hi++
				}
				if ri <= low {
					lo++
				}
			}
			if !r.AmountMissing && r.AmountYuan >= 0 && !math.IsNaN(r.AmountYuan) && !math.IsInf(r.AmountYuan, 0) {
				amts = append(amts, r.AmountYuan)
			}
		}
		previousDrop = nextDrop
		previousTrades = nextTrades
		if o.ValidSamples == 0 {
			history = map[string]*marketReturnWindow{}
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
