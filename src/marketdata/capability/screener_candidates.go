package capability

import (
	"math"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type screenerCandidate struct {
	hit          screenerScanHit
	series       *screener.Series
	numbers      map[string]float64
	scalarBounds map[string]int
	strings      map[string]string
	present      bool
	settledTDX   bool // 目标日已有通达信盘后定稿 K 线（仅定稿事实可覆盖四池）
}

func scanCandidateCodes(panel *screener.Panel, quotes map[string]market.MarketSnapshotRow, data screenerScanData, day string, requested []string) []string {
	observed := make([]string, 0, len(quotes))
	for code := range quotes {
		observed = append(observed, code)
	}
	for _, pool := range data.pools {
		for code := range pool {
			observed = append(observed, code)
		}
	}
	return screener.CandidateCodes(panel, day, observed, requested)
}

func buildScanCandidates(panel *screener.Panel, quotes map[string]market.MarketSnapshotRow, data screenerScanData,
	codes []string, day string, maxBars int, needs map[string]bool, spec screener.ScreenSpec, customs []screener.CustomIndicatorSpec) []screenerCandidate {
	needDaily, needChip := screenerDerivedNeeds(spec, customs)
	candidates := make([]screenerCandidate, 0, len(codes))
	for _, code := range codes {
		q, quoted := quotes[code]
		c := screenerCandidate{
			hit:     screenerScanHit{Code: code, Board: scanStockBoard(code), SignalDate: day, TriggerDate: day},
			numbers: map[string]float64{}, strings: map[string]string{},
		}
		_, barPresent := panel.ByCode[code].BarAtDate(day)
		if panel.Coverage.HasTargetTDX && !barPresent {
			if s := panel.ByCode[code]; s != nil {
				c.hit.Name = s.Name
			}
			candidates = append(candidates, c)
			continue
		}
		poolPresent := false
		if !panel.Coverage.HasTargetTDX {
			for _, pool := range data.pools {
				if _, ok := pool[code]; ok {
					poolPresent = true
					break
				}
			}
		}
		c.present = quoted || barPresent || poolPresent
		c.settledTDX = panel.Coverage.HasTargetTDX && barPresent
		c.applyQuote(q, day)
		if c.number("list_days") == nil {
			if days := screener.ComputeListDays(data.listDates[code], day); days != nil {
				c.numbers["list_days"] = float64(*days)
			}
		}
		c.applyAux(data, day)
		c.series = panel.ByCode[code]
		if c.present && (quoted || len(c.numbers) > 0 || len(c.scalarBounds) > 0) {
			live := screener.LiveBar{Date: day, Name: c.hit.Name, IsST: c.numbers["is_st"] == 1, Scalars: c.numbers, ScalarBounds: c.scalarBounds}
			if quoted && !panel.Coverage.HasTargetTDX {
				live.Open, live.High, live.Low, live.Close = q.Open, q.High, q.Low, q.Price
				live.PrevClose, live.Volume, live.Amount = q.PreClose, q.Volume, q.Amount
				if v, ok := c.numbers["in_zt"]; ok {
					b := v != 0
					live.InZT = &b
				}
				if v, ok := c.numbers["in_dt"]; ok {
					b := v != 0
					live.InDT = &b
				}
			}
			c.attachLiveBar(code, live, quoted && !panel.Coverage.HasTargetTDX && q.Suspended)
		}
		if c.hit.Name == "" && c.series != nil {
			c.hit.Name = c.series.Name
		}
		c.applySeries(day, maxBars, needs[screener.DatasetPools], q, needDaily, needChip)
		c.hit.Amount, c.hit.Turnover = c.number("amount"), c.number("turnover")
		c.hit.TotalMV, c.hit.FloatMV = c.number("total_mv"), c.number("float_mv")
		c.hit.VWAP = c.dailyVWAP(day)
		c.applyPoolRatios()
		c.strings["code"], c.strings["name"] = code, c.hit.Name
		c.strings["board"], c.strings["industry"] = c.hit.Board, c.hit.Industry
		candidates = append(candidates, c)
	}
	return candidates
}

func (c *screenerCandidate) attachLiveBar(code string, live screener.LiveBar, suspended bool) {
	c.series = screener.WithLiveBar(c.series, code, live)
	index := c.series.Len() - 1
	if suspended && index >= 0 && c.series.Dates[index] == live.Date {
		// WithLiveBar returns a private series for the target bar.
		if len(c.series.Suspended) == 0 {
			c.series.Suspended = make([]bool, c.series.Len())
		}
		c.series.Suspended[index] = true
	}
}

func (c *screenerCandidate) dailyVWAP(day string) *float64 {
	for index := c.series.Len() - 1; index >= 0 && c.series.Dates[index] >= day; index-- {
		if c.series.Dates[index] == day {
			if value, ok := c.series.DailyVWAPAt(index); ok {
				return &value
			}
			break
		}
	}
	return nil
}

// Inspect the effective rules and compiled identifier dependencies once per
// scan. UsedIdents includes referenced custom bodies, including indirect ones.
func screenerDerivedNeeds(spec screener.ScreenSpec, customs []screener.CustomIndicatorSpec) (daily, chip bool) {
	inspect := func(field string) {
		switch strings.ToLower(strings.TrimSpace(field)) {
		case "chip_profit_ratio":
			chip = true
		case "pct_5d", "pct_10d", "pct_20d", "pct_60d", "pct_120d", "pct_250d", "pos_60d",
			"drawdown_20d", "drawdown_60d", "vol_ratio_5d", "vol_ratio_20d", "bias_20", "atr14_pct",
			"consec_up", "zt_count_10d", "zt_count_20d":
			daily = true
		}
	}
	inspectExpr := func(expr string) {
		if strings.TrimSpace(expr) == "" {
			return
		}
		if p, err := screener.CompileWithCustom(expr, customs); err == nil {
			for _, field := range p.UsedIdents() {
				inspect(field)
			}
		}
	}
	for _, rule := range screener.EffectiveRuleTree(spec).ActiveRules() {
		inspect(rule.Field)
		switch rule.Field {
		case "expr":
			if expr, ok := rule.Value.(string); ok {
				inspectExpr(expr)
			}
		case "block":
			if expr, _, err := screener.CompileBlockRule(*rule); err == nil {
				inspectExpr(expr)
			}
		default:
			if expr, matched, err := screener.CompileIndicatorFieldRule(*rule); matched && err == nil {
				inspectExpr(expr)
			}
		}
	}
	inspect(spec.SortBy)
	inspectExpr(spec.SortBy)
	inspectExpr(spec.SortExpr)
	inspect(spec.GroupBy)
	return daily, chip
}

func (c *screenerCandidate) applyQuote(q market.MarketSnapshotRow, day string) {
	c.hit.Name, c.hit.Industry = q.Name, q.Industry
	for field, value := range map[string]*float64{
		"price": q.Price, "amount": q.Amount, "volume": q.Volume, "amplitude": q.Amplitude,
		"turnover": q.Turnover, "volume_ratio": q.VolumeRatio, "speed": q.Speed, "float_mv": q.FloatMV, "total_mv": q.TotalMV,
		"main_net": q.MainNet, "main_net_pct": q.MainNetPct, "pe_ttm": q.PE, "pe_static": q.PEStatic, "pb": q.PB,
		"dividend_yield": q.DividendYield,
	} {
		c.putNumber(field, value)
	}
	if q.Suspended {
		c.numbers["suspended"] = 1
	} else if q.Volume != nil && *q.Volume >= 0 {
		c.numbers["suspended"] = scanBool(*q.Volume == 0)
	}
	if q.IsST || q.Name != "" {
		c.numbers["is_st"] = scanBool(q.IsST || strings.Contains(strings.ToUpper(q.Name), "ST"))
	}
	if days := screener.ComputeListDays(q.ListDate, day); days != nil {
		c.numbers["list_days"] = float64(*days)
	}
}

func (c *screenerCandidate) applyAux(data screenerScanData, day string) {
	code := c.hit.Code
	if row, ok := data.financials[code]; ok {
		for field, value := range map[string]*float64{
			"roe": row.ROE, "revenue": row.Revenue, "revenue_yoy": row.RevenueYoY, "revenue_qoq": row.RevenueQoQ,
			"net_profit": row.NetProfit, "profit_yoy": row.ProfitYoY, "profit_qoq": row.ProfitQoQ, "gross_margin": row.GrossMargin,
			"eps": row.EPS, "bps": row.BPS, "op_cash_per_share": row.OpCashPerShare,
		} {
			c.putNumber(field, value)
		}
		if c.hit.Industry == "" {
			c.hit.Industry = row.Industry
		}
	}
	if data.lhb.CoversMarket(code) {
		row, listed := data.lhbRows[code]
		c.numbers["in_lhb"] = scanBool(listed)
		c.putNumber("lhb_net_buy", row.NetBuy)
		c.putNumber("lhb_deal_ratio", row.DealRatio)
	}
	if row, ok := data.flows[code]; ok {
		c.putNumber("sina_net_amount", row.NetAmount)
		c.putNumber("sina_net_pct", row.NetPct)
	}
	if data.conceptsLoaded {
		c.strings["concept_tags"] = data.concepts[code]
	}
	if data.constituentsLoaded {
		c.strings["index_tags"] = data.constituents[code]
	}
	if data.marginLoaded {
		if row, ok := data.margin[code]; ok {
			c.putNumber("margin_balance", row.MarginBalance)
			c.putNumber("margin_net_buy", row.MarginNetBuy)
		}
	}
	if data.northboundLoaded && data.northboundSnap.CoversMarket(code) {
		if row, ok := data.northbound[code]; ok {
			// 有记录但 A_SHARES_RATIO 缺失时保留未知，绝不补 0%
			c.putNumber("northbound_ratio", row.NorthboundRatio)
		} else if data.northboundSnap.Complete {
			c.numbers["northbound_ratio"] = 0
		}
	}
	if data.forecastLoaded {
		if row, ok := data.forecast[code]; ok {
			c.strings["earnings_forecast_type"] = row.ForecastType
			c.putNumber("forecast_profit_yoy", row.ProfitYoY)
		}
	}
	if data.unlockLoaded {
		if days, ok := data.unlock[code]; ok {
			c.numbers["unlock_days"] = float64(days)
		} else if data.unlockComplete && data.unlockWindowDays > 0 {
			if c.scalarBounds == nil {
				c.scalarBounds = map[string]int{}
			}
			c.scalarBounds["unlock_days"] = data.unlockWindowDays
		}
	}
	if data.reduceLoaded {
		if data.reduce[code] {
			c.numbers["reduce_plan"] = 1
		} else if data.reduceComplete {
			c.numbers["reduce_plan"] = 0
		}
	}
	if data.buybackLoaded {
		if data.buyback[code] {
			c.numbers["buyback_active"] = 1
		} else if data.buybackComplete {
			c.numbers["buyback_active"] = 0
		}
	}
	if data.pledgeLoaded && data.pledgeSnap.CoversMarket(code) {
		if row, ok := data.pledge[code]; ok {
			// 有质押记录但比例缺失时保留未知，绝不补 0%
			c.putNumber("pledge_ratio", row.PledgeRatio)
		} else if data.pledgeSnap.Complete {
			c.numbers["pledge_ratio"] = 0
		}
	}
	if data.surveyLoaded {
		if cnt, ok := data.survey[code]; ok {
			c.numbers["inst_survey_30d"] = float64(cnt)
		} else if data.surveyComplete {
			c.numbers["inst_survey_30d"] = 0
		}
	}
	if data.hotrankLoaded {
		if rank, ok := data.hotrank[code]; ok {
			c.numbers["hot_rank"] = float64(rank)
		} else if data.hotrankMaxRank > 0 {
			if c.scalarBounds == nil {
				c.scalarBounds = map[string]int{}
			}
			c.scalarBounds["hot_rank"] = data.hotrankMaxRank
		}
	}
	if data.valuationLoaded {
		curPE := c.number("pe_ttm")
		curPB := c.number("pb")
		if (curPE == nil || curPB == nil) && data.valuationDay != nil {
			if dr, ok := data.valuationDay[code]; ok {
				if curPE == nil {
					curPE = dr.PETTM
				}
				if curPB == nil {
					curPB = dr.PB
				}
			}
		}
		if sh, ok := data.valuationHist.ByCode[code]; ok {
			c.putNumber("pe_percentile_3y", valuation.Rank3Y(curPE, sh.PE, day))
			c.putNumber("pb_percentile_3y", valuation.Rank3Y(curPB, sh.PB, day))
		}
	}
	for _, kind := range []string{"zt", "zb", "yzt", "dt"} {
		pool, available := data.pools[kind]
		if !available {
			continue
		}
		row, found := pool[code]
		c.numbers["in_"+kind] = scanBool(found)
		if !found {
			continue
		}
		c.present = true
		if c.hit.Name == "" {
			c.hit.Name = row.Name
		}
		if c.hit.Industry == "" {
			c.hit.Industry = row.Industry
		}
		for field, value := range map[string]*int{
			"board_count": row.BoardCount, "prev_board": row.PrevBoard, "days": row.Days,
			"boards": row.Boards,
		} {
			c.putCount(field, value)
		}
		suspended := c.numbers["suspended"] == 1
		for field, value := range map[string]*float64{
			"price": row.Price, "amount": row.Amount, "turnover": row.Turnover,
			"float_mv": row.FloatMV, "amplitude": row.Amplitude,
		} {
			if _, known := c.numbers[field]; !known {
				c.putNumber(field, value)
			}
		}
		if !suspended {
			if _, known := c.numbers["change_pct"]; !known {
				c.putNumber("change_pct", row.ChangePct)
			}
		}
		if kind == "zt" {
			c.putCount("seal_breaks", row.SealBreaks)
		}
		c.putNumber("seal_fund", row.SealFund)
		c.putNumber("suc_rate", row.SucRate)
		if row.Promoted != nil {
			c.numbers["promoted"] = scanBool(*row.Promoted)
		}
		if row.Again != nil {
			c.numbers["again"] = scanBool(*row.Again)
		}
		for field, value := range map[string]string{
			"first_seal": row.FirstSeal, "last_seal": row.LastSeal, "reason": row.Reason, "board_type": row.BoardType,
		} {
			if c.strings[field] == "" && value != "" {
				c.strings[field] = value
			}
		}
	}
}

func (c *screenerCandidate) applyPoolRatios() {
	if seal := c.numbers["seal_fund"]; seal > 0 {
		if amount := c.numbers["amount"]; amount > 0 {
			c.numbers["seal_amount_ratio"] = math.Round(seal/amount*10000) / 100
		}
		if mv := c.numbers["float_mv"]; mv > 0 {
			c.numbers["seal_mv_ratio"] = math.Round(seal/mv*10000) / 100
		}
	}
}

func (c *screenerCandidate) applySeries(day string, maxBars int, poolNeeded bool, q market.MarketSnapshotRow, needDaily, needChip bool) {
	price, open, preClose, high, low := c.number("price"), q.Open, q.PreClose, q.High, q.Low
	suspended := q.Suspended
	bar, hasBar := c.series.BarAtDate(day)
	if hasBar {
		price, open, preClose, high, low = &bar.Close, &bar.Open, &bar.PrevClose, &bar.High, &bar.Low
		suspended = suspended || (c.settledTDX && bar.Volume == 0)
	}
	derived, _ := contract.DeriveQuoteRow(c.hit.Code, suspended, price, open, preClose, high, low, q.LimitUp)
	c.hit.ChangeAmount, c.hit.ChangePct, c.hit.OpenPct = derived.ChangeAmount, derived.ChangePct, derived.OpenPct
	c.hit.Amplitude, c.hit.LimitUpDistPct = derived.Amplitude, derived.LimitUpDistPct
	c.putNumber("limit_up_dist_pct", derived.LimitUpDistPct)
	if suspended {
		delete(c.numbers, "change_pct")
		delete(c.numbers, "amplitude")
	} else {
		if derived.ChangePct != nil {
			c.putNumber("change_pct", derived.ChangePct)
		} else if source := c.number("change_pct"); source != nil {
			c.hit.ChangePct = source
		}
		if derived.Amplitude != nil {
			c.putNumber("amplitude", derived.Amplitude)
		} else if source := c.number("amplitude"); source != nil && *source >= 0 {
			c.hit.Amplitude = source
		} else {
			delete(c.numbers, "amplitude")
		}
	}

	if c.series.Len() == 0 || c.series.Dates[c.series.Len()-1] != day {
		c.hit.Close = c.number("price")
		c.hit.VolumeHands = c.number("volume")
		return
	}
	idx := c.series.Len() - 1
	if hasBar {
		close := math.Round(bar.Close*100) / 100
		c.hit.Close = &close
		c.numbers["price"] = bar.Close
		c.putNumber("amount", &bar.Amount)
		c.putNumber("volume", &bar.Volume)
		if _, known := c.numbers["is_st"]; !known && bar.Name != "" {
			c.numbers["is_st"] = scanBool(bar.IsST)
		}
		c.putNumber("in_zt", &bar.IsZT)
		c.putNumber("in_dt", &bar.IsDT)
	}
	if volume, ok := c.numbers["volume"]; ok {
		v := math.Round(volume*100) / 100
		c.hit.VolumeHands = &v
		if _, known := c.numbers["suspended"]; !known {
			c.numbers["suspended"] = scanBool(volume == 0)
		}
	}
	if c.hit.Close == nil {
		c.hit.Close = c.number("price")
	}
	if poolNeeded {
		for _, kind := range []string{"zt", "dt"} {
			field := "in_" + kind
			if v, ok := c.numbers[field]; ok {
				// A same-day pool fills an unknown flag; the settled bar has priority.
				c.series = c.series.WithPoolLimitFlag(idx, kind == "zt", v)
			}
		}
	}
	for field, values := range map[string][]float64{"turnover": c.series.Turnover, "float_mv": c.series.FloatMV, "total_mv": c.series.TotalMV} {
		if idx < len(values) {
			c.putNumber(field, &values[idx])
		}
	}
	if maxBars > 1 && (needDaily || needChip) {
		d := screener.ComputeDerivedMetricsFor(c.series, idx, needDaily, needChip)
		for field, value := range map[string]*float64{
			"pct_5d": d.Pct5D, "pct_10d": d.Pct10D, "pct_20d": d.Pct20D, "pct_60d": d.Pct60D,
			"pct_120d": d.Pct120D, "pct_250d": d.Pct250D, "pos_60d": d.Pos60D,
			"drawdown_20d": d.Drawdown20D, "drawdown_60d": d.Drawdown60D, "vol_ratio_5d": d.VolRatio5D,
			"vol_ratio_20d": d.VolRatio20D, "bias_20": d.Bias20, "atr14_pct": d.ATR14Pct, "chip_profit_ratio": d.ChipProfitRatio,
		} {
			c.putNumber(field, value)
		}
		c.putCount("consec_up", d.ConsecUp)
		c.putCount("zt_count_10d", d.ZTCount10D)
		c.putCount("zt_count_20d", d.ZTCount20D)
	}
}

func (c screenerCandidate) number(field string) *float64 {
	if value, ok := c.numbers[field]; ok {
		return &value
	}
	return nil
}

func (c screenerCandidate) boolean(field string) *bool {
	value, ok := c.numbers[field]
	if !ok {
		return nil
	}
	b := value != 0
	return &b
}

func (c screenerCandidate) putNumber(field string, value *float64) {
	if value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0) {
		c.numbers[field] = *value
	}
}

func (c screenerCandidate) putCount(field string, value *int) {
	if value != nil {
		c.numbers[field] = float64(*value)
	}
}

func scanStockBoard(code string) string {
	normalized, _ := contract.NormalizeCode(code)
	return contract.BoardForCode(normalized)
}

func scanBool(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

func sortScreenerCandidates(rows []screenerCandidate, spec screener.ScreenSpec) {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		cmp := 0
		var knownA, knownB bool
		switch {
		case spec.SortExpr != "":
			x, y := a.hit.SortScore, b.hit.SortScore
			knownA, knownB = x != nil, y != nil
			if knownA && knownB {
				cmp = compareNumbers(*x, *y)
			}
		case a.strings[spec.SortBy] != "" || b.strings[spec.SortBy] != "":
			x, y := a.strings[spec.SortBy], b.strings[spec.SortBy]
			knownA, knownB = x != "", y != ""
			cmp = strings.Compare(x, y)
		default:
			x, xOK := a.numbers[spec.SortBy]
			y, yOK := b.numbers[spec.SortBy]
			knownA, knownB = xOK, yOK
			cmp = compareNumbers(x, y)
		}
		if knownA != knownB {
			return knownA
		}
		if !knownA || cmp == 0 {
			return a.hit.Code < b.hit.Code
		}
		if spec.SortDir == "asc" {
			return cmp < 0
		}
		return cmp > 0
	})
}

func compareNumbers(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
