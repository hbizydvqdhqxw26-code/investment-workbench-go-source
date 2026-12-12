package capability

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

var backgroundIndices = [...]struct{ code, name string }{
	{"sh000001", "上证指数"},
	{"sz399001", "深证成指"},
	{"sz399006", "创业板指"},
	{"sh000688", "科创50"},
	{"bj899050", "北证50"},
}

type indexTrendSummary struct {
	Code             string   `json:"code"`
	Name             string   `json:"name"`
	AsOf             string   `json:"as_of,omitempty"`
	Close            *float64 `json:"close"`
	ChangePct        *float64 `json:"change_pct"`
	MA5              *float64 `json:"ma5"`
	MA10             *float64 `json:"ma10"`
	MA20             *float64 `json:"ma20"`
	MA20Slope5d      *float64 `json:"ma20_slope_5d"`
	MA60             *float64 `json:"ma60"`
	AboveMA20        *bool    `json:"above_ma20"`
	AboveMA60        *bool    `json:"above_ma60"`
	Pos20dPct        *float64 `json:"pos_20d_pct"`
	Pos60dPct        *float64 `json:"pos_60d_pct"`
	From20dHighPct   *float64 `json:"from_20d_high_pct"`
	From60dHighPct   *float64 `json:"from_60d_high_pct"`
	BarsCount        int      `json:"bars_count"`
	IntradayAppended bool     `json:"intraday_appended,omitempty"`
	Provider         string   `json:"provider,omitempty"`
	Error            string   `json:"error,omitempty"`
}

// marketBackgroundPacket 一次返回复盘第 1 步所需的全部背景事实：
// 五大指数 60 日趋势骨架 + 当日广度与两市成交 + 250 日分位对照 + 近 N 日节奏序列。
// 传入早于今天的 end_date 时进入严格历史截止模式，屏蔽当日实时 state 与 positions，杜绝写预期前泄露当天结果。
func (s AnomalySource) marketBackgroundPacket(ctx context.Context, rawEndDate string, days int) Packet {
	if days <= 0 {
		days = 15
	}
	if days > 30 {
		days = 30
	}
	endDay, errMsg := normalizeMarketEndDate(ctx, rawEndDate)
	if errMsg != "" {
		return Packet{
			Layer: "frozen", Projection: "market_state",
			Params: map[string]any{"view": "background", "days": days, "end_date": strings.TrimSpace(rawEndDate)},
			Status: contract.StatusUnavailable, Errors: map[string]string{"end_date": errMsg},
			Note: text("未读取复盘背景包，截止日期参数无效。"),
		}
	}
	today := resolve.SystemClock().ForContext(ctx).Today()
	historicalMode := endDay != "" && (today == "" || endDay < today)

	var (
		wg       sync.WaitGroup
		statePkt Packet
		stateErr error
		posPkt   Packet
		histPkt  Packet
		barPkts  [len(backgroundIndices)]Packet
		barErrs  [len(backgroundIndices)]error
	)

	if !historicalMode {
		wg.Go(func() { statePkt, stateErr = MarketState(ctx, MarketInput{View: "state"}) })
		wg.Go(func() { posPkt = marketPositionsPacket(ctx, "", s.HistoryDB) })
	}
	wg.Go(func() { histPkt = marketHistoryPacket(ctx, endDay, days) })
	// 限制 5 只指数日线的并发为 2，避免在线兜底时瞬间击穿 TickFlow 限流桶。
	barSem := make(chan struct{}, 2)
	for i, idx := range backgroundIndices {
		wg.Go(func() {
			barSem <- struct{}{}
			defer func() { <-barSem }()
			barPkts[i], barErrs[i] = s.DailyBars(ctx, DailyBarsInput{Code: idx.code, EndDate: endDay, Limit: 65})
		})
	}
	wg.Wait()

	errs := map[string]string{}
	gaps := []string{}

	var (
		overview    any
		amountSH    *float64
		amountSZ    *float64
		amountTotal *float64
		amountAsOf  *string
		quoteByCode = map[string]market.MarketIndexQuote{}
	)
	if !historicalMode {
		if stateErr != nil {
			errs["state"] = stateErr.Error()
			gaps = append(gaps, "当日广度与指数报价失败："+stateErr.Error())
		} else {
			for k, v := range statePkt.Errors {
				errs["state_"+k] = v
			}
			if statePkt.Data != nil {
				gaps = append(gaps, statePkt.Data.Gaps...)
				if cur, ok := statePkt.Data.CurrentState.(marketCurrent); ok {
					overview = cur.Overview
					amountSH, amountSZ, amountTotal, amountAsOf = cur.AmountSH, cur.AmountSZ, cur.AmountTotal, cur.AmountAsOf
					for _, q := range cur.Indices {
						quoteByCode[q.Code] = q
					}
				}
			}
		}
	}

	var positionsState any
	if !historicalMode {
		for k, v := range posPkt.Errors {
			errs["positions_"+k] = v
		}
		if posPkt.Data != nil {
			positionsState = posPkt.Data.CurrentState
			gaps = append(gaps, posPkt.Data.Gaps...)
		} else if posPkt.Status == contract.StatusUnavailable {
			gaps = append(gaps, "250 日位置分位不可用")
		}
	}

	var historyRows any
	var styleSummary any
	for k, v := range histPkt.Errors {
		errs["history_"+k] = v
	}
	if histPkt.Data != nil {
		historyRows = histPkt.Data.Process
		if cs, ok := histPkt.Data.CurrentState.(map[string]any); ok {
			styleSummary = cs["style_summary"]
		}
		if historicalMode {
			if rows, ok := histPkt.Data.Process.([]marketHistoryRow); ok && len(rows) > 0 {
				lastRow := rows[len(rows)-1]
				overview = map[string]any{
					"date":             lastRow.Date,
					"up":               lastRow.Up,
					"down":             lastRow.Down,
					"flat":             lastRow.Flat,
					"up_ratio_pct":     lastRow.UpRatioPct,
					"amount_yi":        lastRow.AmountYi,
					"amount_scope":     amountScopeAllA,
					"zt_count":         lastRow.ZTCount,
					"max_board":        lastRow.MaxBoard,
					"lian_ban":         lastRow.LianBan,
					"tdx_observations": lastRow.TDX,
				}
			}
		}
		gaps = append(gaps, histPkt.Data.Gaps...)
	} else if histPkt.Status == contract.StatusUnavailable {
		gaps = append(gaps, "近 N 日历史序列不可用")
	}

	indexTrends := make([]indexTrendSummary, 0, len(backgroundIndices))
	indexOK := 0
	for i, idx := range backgroundIndices {
		var livePtr *market.MarketIndexQuote
		if !historicalMode {
			if q, ok := quoteByCode[idx.code]; ok {
				qCopy := q
				livePtr = &qCopy
			}
		}
		var bars []dailyBar
		provider := ""
		errMsg := ""
		if barErrs[i] != nil {
			errMsg = barErrs[i].Error()
		} else {
			if barPkts[i].Provider != nil {
				provider = *barPkts[i].Provider
			}
			if barPkts[i].Data != nil {
				if st, ok := barPkts[i].Data.CurrentState.(*dailyBarsState); ok && st != nil {
					bars = st.Rows
				}
			}
			if len(bars) == 0 && len(barPkts[i].Errors) > 0 {
				for _, v := range barPkts[i].Errors {
					errMsg = v
					break
				}
			}
		}
		summary := summarizeIndexTrend(idx.code, idx.name, bars, livePtr, provider, errMsg)
		if summary.Close != nil && summary.MA20 != nil {
			indexOK++
		} else {
			gaps = append(gaps, fmt.Sprintf("%s（%s）60 日趋势日线不完整（%d 根）", idx.name, idx.code, summary.BarsCount))
		}
		if summary.Error != "" {
			errs["index_"+idx.code] = summary.Error
		}
		indexTrends = append(indexTrends, summary)
	}

	var asOf *string
	if historicalMode {
		if histPkt.AsOf != nil && *histPkt.AsOf != "" {
			asOf = histPkt.AsOf
		} else {
			asOf = text(endDay)
		}
	} else {
		for _, cand := range []*string{statePkt.AsOf, posPkt.AsOf, histPkt.AsOf} {
			if cand != nil && *cand != "" {
				asOf = cand
				break
			}
		}
	}

	status := contract.StatusOK
	if overview == nil && positionsState == nil && historyRows == nil && indexOK == 0 {
		status = contract.StatusUnavailable
	} else if len(errs) > 0 || len(gaps) > 0 || indexOK < len(backgroundIndices) {
		status = contract.StatusPartial
	}

	layer := "live"
	providerText := "market_state(state+positions+history) + daily_bars(5 indices)"
	noteText := "一键盘后/盘中背景包：合并五大指数 60 日均线与区间位置、当日广度、250 日分位对照与近 N 日节奏序列。注意成交额双口径：amount_sh_sz_yuan 为沪深两市指数合计（不含北交），process[].amount_yi 为沪深京全 A 个股成交额合计（含北交）。"
	params := map[string]any{"view": "background", "days": days}
	if endDay != "" {
		params["end_date"] = endDay
	}
	evidence := map[string]any{
		"history_status":    histPkt.Status,
		"indices_ready":     indexOK,
		"indices_total":     len(backgroundIndices),
		"historical_cutoff": historicalMode,
	}
	if historicalMode {
		layer = "frozen"
		providerText = "market_state(history) + daily_bars(5 indices, cutoff=" + endDay + ")"
		noteText = fmt.Sprintf("历史截止模式（end_date=%s）：五大指数 60 日趋势与历史宽度/梯队序列均严格截止至该日，已屏蔽当日实时 state 与 positions，避免写预期前泄露今日结果。", endDay)
	} else {
		evidence["state_status"] = statePkt.Status
		evidence["positions_status"] = posPkt.Status
	}

	return Packet{
		Layer:      layer,
		Provider:   text(providerText),
		Projection: "market_state",
		Params:     params,
		AsOf:       asOf,
		Status:     status,
		Errors:     errs,
		Units: map[string]string{
			"close":                     contract.UnitPoint,
			"ma5":                       contract.UnitPoint,
			"ma10":                      contract.UnitPoint,
			"ma20":                      contract.UnitPoint,
			"ma20_slope_5d":             contract.UnitPoint,
			"ma60":                      contract.UnitPoint,
			"change_pct":                contract.UnitPercent,
			"pos_20d_pct":               contract.UnitPercent,
			"pos_60d_pct":               contract.UnitPercent,
			"from_20d_high_pct":         contract.UnitPercent,
			"from_60d_high_pct":         contract.UnitPercent,
			"amount_sh_sz_yuan":         "元（沪深两市指数成交额合计，不含北交）",
			"amount_sh_yuan":            contract.UnitYuan,
			"amount_sz_yuan":            contract.UnitYuan,
			"history_amount_yi":         "亿元（沪深京全 A 个股成交额合计，含北交、不含基金/ETF）",
			"style_summary":             contract.UnitPercent,
			"large_vs_small_spread_pct": contract.UnitPercent,
		},
		Note: text(noteText),
		Data: &Result{
			CurrentState: map[string]any{
				"indices":              indexTrends,
				"overview":             overview,
				"amount_sh_sz_yuan":    amountTotal,
				"amount_sh_yuan":       amountSH,
				"amount_sz_yuan":       amountSZ,
				"amount_as_of":         amountAsOf,
				"amount_scope":         amountScopeSHSZ,
				"history_amount_scope": amountScopeAllA,
				"positions":            positionsState,
				"style_summary":        styleSummary,
			},
			Process:  historyRows,
			Evidence: evidence,
			Gaps:     gaps,
		},
	}
}

func summarizeIndexTrend(code, name string, rawBars []dailyBar, live *market.MarketIndexQuote, provider, errMsg string) indexTrendSummary {
	out := indexTrendSummary{
		Code:     code,
		Name:     name,
		Provider: provider,
		Error:    errMsg,
	}
	if live != nil && live.Name != "" {
		out.Name = live.Name
	}

	bars := make([]dailyBar, 0, len(rawBars)+1)
	for _, b := range rawBars {
		if b.Close > 0 && !math.IsNaN(b.Close) && !math.IsInf(b.Close, 0) {
			bars = append(bars, b)
		}
	}
	if live != nil && live.Price != nil && *live.Price > 0 && !math.IsNaN(*live.Price) && !math.IsInf(*live.Price, 0) {
		qDay := normYMD10(live.AsOf)
		if validDay(qDay) && (len(bars) == 0 || qDay > bars[len(bars)-1].Date) {
			p := *live.Price
			bars = append(bars, dailyBar{Date: qDay, Close: p, High: &p, Low: &p})
			out.IntradayAppended = true
		}
	}

	n := len(bars)
	out.BarsCount = n
	if n == 0 {
		if live != nil && live.Price != nil && *live.Price > 0 {
			c := roundTo(*live.Price, 2)
			out.Close = &c
			if live.ChangePct != nil && !math.IsNaN(*live.ChangePct) && !math.IsInf(*live.ChangePct, 0) {
				chg := roundTo(*live.ChangePct, 2)
				out.ChangePct = &chg
			}
			out.AsOf = normYMD10(live.AsOf)
		}
		return out
	}

	last := bars[n-1]
	out.AsOf = last.Date
	c := roundTo(last.Close, 2)
	out.Close = &c
	if live != nil && live.ChangePct != nil && normYMD10(live.AsOf) == last.Date && !math.IsNaN(*live.ChangePct) && !math.IsInf(*live.ChangePct, 0) {
		chg := roundTo(*live.ChangePct, 2)
		out.ChangePct = &chg
	} else if n >= 2 && bars[n-2].Close > 0 {
		chg := roundTo((last.Close/bars[n-2].Close-1)*100, 2)
		out.ChangePct = &chg
	}

	meanClose := func(endIdx, win int) (float64, bool) {
		if endIdx+1 < win || win <= 0 {
			return 0, false
		}
		sum := 0.0
		for i := endIdx - win + 1; i <= endIdx; i++ {
			sum += bars[i].Close
		}
		return sum / float64(win), true
	}
	if v, ok := meanClose(n-1, 5); ok {
		r := roundTo(v, 2)
		out.MA5 = &r
	}
	if v, ok := meanClose(n-1, 10); ok {
		r := roundTo(v, 2)
		out.MA10 = &r
	}
	if v, ok := meanClose(n-1, 20); ok {
		r := roundTo(v, 2)
		out.MA20 = &r
		above := last.Close > v
		out.AboveMA20 = &above
		if prev, okPrev := meanClose(n-6, 20); okPrev {
			sl := roundTo(v-prev, 2)
			out.MA20Slope5d = &sl
		}
	}
	if v, ok := meanClose(n-1, 60); ok {
		r := roundTo(v, 2)
		out.MA60 = &r
		above := last.Close > v
		out.AboveMA60 = &above
	}

	rangePos := func(win int) (*float64, *float64) {
		if n < win {
			return nil, nil
		}
		hi, lo := 0.0, math.MaxFloat64
		for i := n - win; i < n; i++ {
			h := bars[i].Close
			if bars[i].High != nil && *bars[i].High > 0 {
				h = *bars[i].High
			}
			l := bars[i].Close
			if bars[i].Low != nil && *bars[i].Low > 0 {
				l = *bars[i].Low
			}
			if h > hi {
				hi = h
			}
			if l < lo {
				lo = l
			}
		}
		var posPtr, fromHiPtr *float64
		if hi > lo {
			p := roundTo((last.Close-lo)/(hi-lo)*100, 1)
			posPtr = &p
		}
		if hi > 0 {
			fh := roundTo((last.Close/hi-1)*100, 2)
			fromHiPtr = &fh
		}
		return posPtr, fromHiPtr
	}
	out.Pos20dPct, out.From20dHighPct = rangePos(20)
	out.Pos60dPct, out.From60dHighPct = rangePos(60)
	return out
}

func roundTo(v float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return math.Round(v*scale) / scale
}
