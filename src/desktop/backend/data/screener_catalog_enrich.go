package data

import (
	"context"
	"math"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/margin"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/northbound"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

// auxDatasetNeeds 声明本次选股求值按需懒加载的辅助数据集与多周期派生窗口深度。
type auxDatasetNeeds struct {
	financials   bool
	lhb          bool
	moneyflow    bool
	concepts     bool
	constituents bool
	margin       bool
	northbound   bool
	forecast     bool
	unlock       bool
	reduce       bool
	buyback      bool
	pledge       bool
	survey       bool
	hotrank      bool
	valuation    bool
	derivedDays  int
}

func computeAuxDatasetNeeds(fields []string) auxDatasetNeeds {
	var needs auxDatasetNeeds
	for _, field := range fields {
		needs.derivedDays = max(needs.derivedDays, screener.DerivedFieldMinBars(field))
		if def, ok := screener.FieldByID(field); ok {
			switch def.Dataset {
			case screener.DatasetFinancials:
				needs.financials = true
			case screener.DatasetLHB:
				needs.lhb = true
			case screener.DatasetMoneyFlowSina:
				needs.moneyflow = true
			case screener.DatasetConcepts:
				needs.concepts = true
			case screener.DatasetConstituents:
				needs.constituents = true
			case screener.DatasetMargin:
				needs.margin = true
			case screener.DatasetNorthbound:
				needs.northbound = true
			case screener.DatasetEventsForecast:
				needs.forecast = true
			case screener.DatasetEventsUnlock:
				needs.unlock = true
			case screener.DatasetEventsReduce:
				needs.reduce = true
			case screener.DatasetEventsBuyback:
				needs.buyback = true
			case screener.DatasetEventsPledge:
				needs.pledge = true
			case screener.DatasetEventsSurvey:
				needs.survey = true
			case screener.DatasetHotRank:
				needs.hotrank = true
			case screener.DatasetValuation:
				needs.valuation = true
			}
		}
	}
	return needs
}

type auxDatasetStatus struct {
	financialsLoaded           bool
	financialsWarning          string
	lhbLoaded                  bool
	lhbSnap                    lhb.DailySnapshot
	moneyflowLoaded            bool
	conceptsLoaded             bool
	conceptsComplete           bool
	constituentsLoaded         bool
	constituentsCovered        []string
	marginLoaded               bool
	northboundLoaded           bool
	northboundSnap             northbound.Snapshot
	forecastLoaded             bool
	unlockLoaded               bool
	unlockComplete             bool
	unlockWindowDays           int
	reduceLoaded               bool
	reduceComplete             bool
	buybackLoaded              bool
	buybackComplete            bool
	pledgeLoaded               bool
	pledgeSnap                 events.PledgeSnapshot
	surveyLoaded               bool
	surveyComplete             bool
	hotrankLoaded              bool
	hotrankMaxRank             int
	valuationLoaded            bool
	valuationHistoryIncomplete bool
}

func (s auxDatasetStatus) lhbCovers(code string) bool {
	return s.lhbLoaded && s.lhbSnap.CoversMarket(code)
}

func (s auxDatasetStatus) northboundCovers(code string) bool {
	return s.northboundLoaded && s.northboundSnap.CoversMarket(code)
}

func (s auxDatasetStatus) pledgeCovers(code string) bool {
	return s.pledgeLoaded && s.pledgeSnap.CoversMarket(code)
}

// enrichCandidatesAuxDatasets 按需懒加载全部辅助数据集与多周期日线派生指标。
// 未被规则、公式或排序引用的数据集绝不触发任何读库或网络请求；所有截面严格按 evalDate / NoticeDate 防未来信息穿越。
func enrichCandidatesAuxDatasets(
	ctx context.Context,
	candidates []resolvedCandidate,
	needs auxDatasetNeeds,
	evalDate, sessionDay string,
	panel *screener.Panel,
	poolUnavail map[string]bool,
) auxDatasetStatus {
	var status auxDatasetStatus
	if len(candidates) == 0 {
		return status
	}

	if needs.financials {
		codes := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			if !candidate.missing {
				codes = append(codes, candidate.row.Code)
			}
		}
		byCode, _, warning := screener.FinancialRowsOn(ctx, evalDate, sessionDay, codes)
		status.financialsWarning = warning
		if len(byCode) > 0 {
			status.financialsLoaded = true
			for i := range candidates {
				if fr, found := byCode[candidates[i].row.Code]; found {
					r := &candidates[i].row
					r.ReportDate = fr.ReportDate
					r.NoticeDate = fr.NoticeDate
					r.Quarter = fr.Quarter
					r.EPS = fr.EPS
					r.BPS = fr.BPS
					r.ROE = fr.ROE
					r.Revenue = fr.Revenue
					r.RevenueYoY = fr.RevenueYoY
					r.RevenueQoQ = fr.RevenueQoQ
					r.NetProfit = fr.NetProfit
					r.ProfitYoY = fr.ProfitYoY
					r.ProfitQoQ = fr.ProfitQoQ
					r.GrossMargin = fr.GrossMargin
					r.OpCashPerShare = fr.OpCashPerShare
					if r.Industry == "" && fr.Industry != "" {
						r.Industry = fr.Industry
					}
				}
			}
		}
	}

	if needs.lhb && evalDate != "" {
		var snap lhb.DailySnapshot
		var ok bool
		if resolve.Offline(ctx) {
			snap, ok = lhb.SettledOn(ctx, evalDate)
		} else {
			got, env := lhb.Daily(ctx, evalDate)
			if got.Date == evalDate && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) {
				snap, ok = got, true
			} else {
				snap, ok = lhb.SettledOn(ctx, evalDate)
			}
		}
		if snap.Date == evalDate && (ok || len(snap.Rows) > 0) {
			status.lhbLoaded = true
			status.lhbSnap = snap
			byCode := make(map[string]lhb.Row, len(snap.Rows))
			for _, lr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(lr.Code); code != "" {
					byCode[code] = lr
				}
			}
			for i := range candidates {
				if lr, found := byCode[candidates[i].row.Code]; found {
					r := &candidates[i].row
					r.InLHB = true
					r.LhbNetBuy = lr.NetBuy
					r.LhbDealRatio = lr.DealRatio
					r.LhbReason = lr.Reason
				}
			}
		}
	}

	if needs.moneyflow {
		var snap moneyflow.MarketFlow
		var ok bool
		dateMatches := func(mf moneyflow.MarketFlow) bool {
			return len(mf.Rows) > 0 && (evalDate == "" || mf.Date == evalDate)
		}
		if resolve.Offline(ctx) {
			if evalDate != "" {
				if got, found := moneyflow.SettledOn(ctx, evalDate); found && dateMatches(got) {
					snap, ok = got, true
				}
			}
		} else {
			got, env := moneyflow.AsOf(ctx, evalDate)
			if (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && dateMatches(got) {
				snap, ok = got, true
			} else if evalDate != "" {
				if settled, found := moneyflow.SettledOn(ctx, evalDate); found && dateMatches(settled) {
					snap, ok = settled, true
				}
			}
		}
		if ok && dateMatches(snap) {
			status.moneyflowLoaded = true
			byCode := make(map[string]moneyflow.Row, len(snap.Rows))
			for _, mr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(mr.Code); code != "" {
					byCode[code] = mr
				}
			}
			for i := range candidates {
				if mr, found := byCode[candidates[i].row.Code]; found {
					r := &candidates[i].row
					r.SinaNetAmount = mr.NetAmount
					r.SinaNetPct = mr.NetPct
				}
			}
		}
	}

	if needs.concepts {
		var snap concepts.Snapshot
		var ok, complete bool
		if resolve.Offline(ctx) {
			snap, ok = concepts.LatestStored(ctx, evalDate)
			complete = ok && snap.Complete
		} else {
			got, env := concepts.AsOf(ctx, evalDate)
			if len(got.Rows) > 0 && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && (evalDate == "" || got.AsOf <= evalDate) {
				snap, ok = got, true
				complete = env.Status == contract.StatusOK && got.Complete
			} else {
				snap, ok = concepts.LatestStored(ctx, evalDate)
				complete = ok && snap.Complete
			}
		}
		if ok && len(snap.Rows) > 0 && (evalDate == "" || snap.AsOf <= evalDate) {
			status.conceptsLoaded = true
			status.conceptsComplete = complete
			byCode := make(map[string]string, len(snap.Rows))
			for _, cr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(cr.Code); code != "" && len(cr.Concepts) > 0 {
					byCode[code] = strings.Join(cr.Concepts, ",")
				}
			}
			for i := range candidates {
				if tags, found := byCode[candidates[i].row.Code]; found {
					candidates[i].row.ConceptTags = tags
				}
			}
		}
	}

	if needs.constituents {
		var snap constituents.Snapshot
		var ok bool
		if resolve.Offline(ctx) {
			snap, ok = constituents.LatestStored(ctx, evalDate)
		} else {
			got, env := constituents.AsOf(ctx, evalDate)
			if len(got.Rows) > 0 && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && (evalDate == "" || got.AsOf <= evalDate) {
				snap, ok = got, true
			} else {
				snap, ok = constituents.LatestStored(ctx, evalDate)
			}
		}
		if ok && len(snap.Rows) > 0 && (evalDate == "" || snap.AsOf <= evalDate) {
			status.constituentsLoaded = true
			status.constituentsCovered = append([]string(nil), snap.CoveredIndexes...)
			byCode := make(map[string]string, len(snap.Rows))
			for _, ir := range snap.Rows {
				if code := contract.NormalizeQuoteInput(ir.Code); code != "" && len(ir.Indexes) > 0 {
					byCode[code] = strings.Join(ir.Indexes, ",")
				}
			}
			for i := range candidates {
				if tags, found := byCode[candidates[i].row.Code]; found {
					candidates[i].row.IndexTags = tags
				}
			}
		}
	}

	if needs.margin && evalDate != "" {
		if snap, ok := margin.LatestForEval(ctx, evalDate); ok && len(snap.Rows) > 0 {
			status.marginLoaded = true
			byCode := make(map[string]margin.Row, len(snap.Rows))
			for _, mr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(mr.Code); code != "" {
					byCode[code] = mr
				}
			}
			for i := range candidates {
				if mr, found := byCode[candidates[i].row.Code]; found {
					candidates[i].row.MarginBalance = mr.MarginBalance
					candidates[i].row.MarginNetBuy = mr.MarginNetBuy
				}
			}
		}
	}

	if needs.northbound && evalDate != "" {
		var snap northbound.Snapshot
		var ok bool
		if resolve.Offline(ctx) {
			snap, ok = northbound.LatestStored(ctx, evalDate)
		} else {
			got, env := northbound.AsOf(ctx, evalDate)
			if len(got.Rows) > 0 && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) &&
				got.AvailableDate != "" && got.AvailableDate <= evalDate {
				snap, ok = got, true
			} else {
				snap, ok = northbound.LatestStored(ctx, evalDate)
			}
		}
		if ok && len(snap.Rows) > 0 && snap.AvailableDate != "" && snap.AvailableDate <= evalDate {
			status.northboundLoaded = true
			status.northboundSnap = snap
			byCode := make(map[string]northbound.Row, len(snap.Rows))
			for _, nr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(nr.Code); code != "" {
					byCode[code] = nr
				}
			}
			for i := range candidates {
				code := candidates[i].row.Code
				if !snap.CoversMarket(code) {
					continue
				}
				if nr, found := byCode[code]; found {
					// 有记录但 A_SHARES_RATIO 缺失时保留 nil（按未知处理），绝不伪装为 0%
					candidates[i].row.NorthboundRatio = nr.NorthboundRatio
				} else if snap.Complete {
					zero := 0.0
					candidates[i].row.NorthboundRatio = &zero
				}
			}
		}
	}

	if needs.forecast && evalDate != "" {
		if snap, ok := events.ForecastAsOf(ctx, evalDate); ok {
			status.forecastLoaded = true
			byCode := make(map[string]events.ForecastRow, len(snap.Rows))
			for _, fr := range snap.Rows {
				if fr.NoticeDate != "" && fr.NoticeDate > evalDate {
					continue
				}
				if code := contract.NormalizeQuoteInput(fr.Code); code != "" {
					byCode[code] = fr
				}
			}
			for i := range candidates {
				if fr, found := byCode[candidates[i].row.Code]; found {
					candidates[i].row.EarningsForecastType = fr.ForecastType
					candidates[i].row.ForecastProfitYoY = fr.ProfitYoY
				}
			}
		}
	}

	if needs.unlock && evalDate != "" {
		if snap, ok := events.UnlockAsOf(ctx, evalDate); ok {
			status.unlockLoaded = true
			status.unlockComplete = snap.Complete
			status.unlockWindowDays = snap.WindowDays
			if status.unlockWindowDays <= 0 {
				status.unlockWindowDays = events.UnlockWindowDays
			}
			byCode := make(map[string]int, len(snap.Rows))
			for _, ur := range snap.Rows {
				if code := contract.NormalizeQuoteInput(ur.Code); code != "" {
					byCode[code] = ur.UnlockDays
				}
			}
			for i := range candidates {
				if days, found := byCode[candidates[i].row.Code]; found {
					v := days
					candidates[i].row.UnlockDays = &v
				}
			}
		}
	}

	if needs.reduce && evalDate != "" {
		if snap, ok := events.ReduceAsOf(ctx, evalDate); ok {
			status.reduceLoaded = true
			status.reduceComplete = snap.Complete
			byCode := make(map[string]bool, len(snap.Rows))
			for _, rr := range snap.Rows {
				if rr.LatestNoticeDate != "" && rr.LatestNoticeDate > evalDate {
					continue
				}
				if code := contract.NormalizeQuoteInput(rr.Code); code != "" {
					byCode[code] = true
				}
			}
			for i := range candidates {
				if byCode[candidates[i].row.Code] {
					v := true
					candidates[i].row.ReducePlan = &v
				} else if snap.Complete {
					v := false
					candidates[i].row.ReducePlan = &v
				}
			}
		}
	}

	if needs.buyback && evalDate != "" {
		if snap, ok := events.BuybackAsOf(ctx, evalDate); ok {
			status.buybackLoaded = true
			status.buybackComplete = snap.Complete
			byCode := make(map[string]bool, len(snap.Rows))
			for _, br := range snap.Rows {
				if code := contract.NormalizeQuoteInput(br.Code); code != "" {
					byCode[code] = true
				}
			}
			for i := range candidates {
				if byCode[candidates[i].row.Code] {
					v := true
					candidates[i].row.BuybackActive = &v
				} else if snap.Complete {
					v := false
					candidates[i].row.BuybackActive = &v
				}
			}
		}
	}

	if needs.pledge && evalDate != "" {
		if snap, ok := events.PledgeAsOf(ctx, evalDate); ok && snap.AvailableDate != "" && snap.AvailableDate <= evalDate {
			status.pledgeLoaded = true
			status.pledgeSnap = snap
			byCode := make(map[string]events.PledgeRow, len(snap.Rows))
			for _, pr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(pr.Code); code != "" {
					byCode[code] = pr
				}
			}
			for i := range candidates {
				code := candidates[i].row.Code
				if !snap.CoversMarket(code) {
					continue
				}
				if pr, found := byCode[code]; found {
					// 有质押记录但比例为空时保留 nil（未知），绝不补 0%
					candidates[i].row.PledgeRatio = pr.PledgeRatio
				} else if snap.Complete {
					zero := 0.0
					candidates[i].row.PledgeRatio = &zero
				}
			}
		}
	}

	if needs.survey && evalDate != "" {
		if snap, ok := events.SurveyAsOf(ctx, evalDate); ok {
			status.surveyLoaded = true
			status.surveyComplete = snap.Complete
			byCode := make(map[string]int, len(snap.Rows))
			for _, sr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(sr.Code); code != "" {
					byCode[code] = sr.SurveyCount30D
				}
			}
			for i := range candidates {
				if cnt, found := byCode[candidates[i].row.Code]; found {
					v := cnt
					candidates[i].row.InstSurvey30D = &v
				} else if snap.Complete {
					zero := 0
					candidates[i].row.InstSurvey30D = &zero
				}
			}
		}
	}

	if needs.hotrank {
		var snap hotrank.Snapshot
		var ok bool
		if resolve.Offline(ctx) {
			if evalDate != "" {
				snap, ok = hotrank.SettledOn(ctx, evalDate)
			}
		} else if evalDate != "" {
			got, env := hotrank.AsOf(ctx, evalDate)
			if len(got.Rows) > 0 && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) && got.Date == evalDate {
				snap, ok = got, true
			} else {
				snap, ok = hotrank.SettledOn(ctx, evalDate)
			}
		} else {
			got, env := hotrank.Get(ctx)
			if len(got.Rows) > 0 && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) {
				snap, ok = got, true
			}
		}
		if ok && len(snap.Rows) > 0 && (evalDate == "" || snap.Date == evalDate) {
			status.hotrankLoaded = true
			// 严格使用连续名次前缀 1..K，绝不把截断榜单伪装为 MaxRank=100
			status.hotrankMaxRank = snap.MaxRank
			byCode := make(map[string]int, len(snap.Rows))
			for _, hr := range snap.Rows {
				if code := contract.NormalizeQuoteInput(hr.Code); code != "" && hr.Rank > 0 {
					byCode[code] = hr.Rank
				}
			}
			for i := range candidates {
				if rank, found := byCode[candidates[i].row.Code]; found {
					v := rank
					candidates[i].row.HotRank = &v
				}
			}
		}
	}

	if needs.valuation && evalDate != "" {
		hist := valuation.LoadHistory3Y(ctx, evalDate)
		status.valuationHistoryIncomplete = hist.TargetMonths > 0 && hist.ReadyMonths < hist.TargetMonths
		if len(hist.ByCode) > 0 {
			status.valuationLoaded = true
			// 若候选股当日 PE/PB 缺失（例如离线历史收盘日回放），尝试从当日已缓存估值快照补齐当前 PE/PB
			var dayVals map[string]valuation.Row
			for i := range candidates {
				r := &candidates[i].row
				curPE, curPB := r.PE, r.PB
				if curPE == nil || curPB == nil {
					if dayVals == nil {
						dayVals = map[string]valuation.Row{}
						if ds, ok := valuation.ForEval(ctx, evalDate); ok {
							for _, dr := range ds.Rows {
								if code := contract.NormalizeQuoteInput(dr.Code); code != "" {
									dayVals[code] = dr
								}
							}
						}
					}
					if dr, ok := dayVals[r.Code]; ok {
						if curPE == nil {
							curPE = dr.PETTM
						}
						if curPB == nil {
							curPB = dr.PB
						}
					}
				}
				if sh, found := hist.ByCode[r.Code]; found {
					r.PEPercentile3Y = valuation.Rank3Y(curPE, sh.PE, evalDate)
					r.PBPercentile3Y = valuation.Rank3Y(curPB, sh.PB, evalDate)
				}
			}
		}
	}

	if needs.derivedDays > 0 && panel != nil {
		for i := range candidates {
			item := &candidates[i]
			base := panel.ByCode[item.row.Code]
			series := screener.WithLiveBar(base, item.row.Code, item.live)
			if series == nil || series.Len() == 0 {
				continue
			}
			idx := -1
			for k := len(series.Dates) - 1; k >= 0; k-- {
				if series.Dates[k] == evalDate {
					idx = k
					break
				}
				if series.Dates[k] < evalDate {
					break
				}
			}
			if idx < 0 {
				continue
			}
			dm := screener.ComputeDerivedMetrics(series, idx)
			r := &item.row
			if r.Amplitude == nil {
				r.Amplitude = dm.Amplitude
			}
			r.Pct5D = dm.Pct5D
			r.Pct10D = dm.Pct10D
			r.Pct20D = dm.Pct20D
			r.Pct60D = dm.Pct60D
			r.Pct120D = dm.Pct120D
			r.Pct250D = dm.Pct250D
			r.Drawdown20D = dm.Drawdown20D
			r.Drawdown60D = dm.Drawdown60D
			r.Pos60D = dm.Pos60D
			r.VolRatio5D = dm.VolRatio5D
			r.VolRatio20D = dm.VolRatio20D
			r.ConsecUp = dm.ConsecUp
			r.ZTCount10D = dm.ZTCount10D
			r.ZTCount20D = dm.ZTCount20D
			r.Bias20 = dm.Bias20
			r.ATR14Pct = dm.ATR14Pct
			r.ChipProfitRatio = dm.ChipProfitRatio
		}
	}

	// 将补齐后的辅助标量及有界缺席边界写回 live.Scalars / live.ScalarBounds，保证公式与标量规则同口径
	for i := range candidates {
		item := &candidates[i]
		if item.live.Scalars == nil {
			item.live.Scalars = map[string]float64{}
		}
		attachExtendedScalars(&item.row, item.live.Scalars, status, poolUnavail)
		if item.row.UnlockDays == nil && status.unlockLoaded && status.unlockComplete && status.unlockWindowDays > 0 {
			if item.live.ScalarBounds == nil {
				item.live.ScalarBounds = map[string]int{}
			}
			item.live.ScalarBounds["unlock_days"] = status.unlockWindowDays
		}
		if item.row.HotRank == nil && status.hotrankLoaded && status.hotrankMaxRank > 0 {
			if item.live.ScalarBounds == nil {
				item.live.ScalarBounds = map[string]int{}
			}
			item.live.ScalarBounds["hot_rank"] = status.hotrankMaxRank
		}
	}
	return status
}

func attachExtendedScalars(row *ScreenerRow, scalars map[string]float64, status auxDatasetStatus, poolUnavail map[string]bool) {
	setPtr := func(k string, p *float64) {
		if p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) {
			scalars[k] = *p
		}
	}
	setIntPtr := func(k string, p *int) {
		if p != nil {
			scalars[k] = float64(*p)
		}
	}
	setBoolPtr := func(k string, p *bool) {
		if p != nil {
			scalars[k] = boolToFloat(*p)
		}
	}
	setPtr("pe_ttm", row.PE)
	setPtr("pe_static", row.PEStatic)
	setPtr("pb", row.PB)
	setPtr("dividend_yield", row.DividendYield)
	setPtr("roe", row.ROE)
	setPtr("revenue_yoy", row.RevenueYoY)
	setPtr("profit_yoy", row.ProfitYoY)
	setPtr("gross_margin", row.GrossMargin)
	setPtr("sina_net_amount", row.SinaNetAmount)
	setPtr("sina_net_pct", row.SinaNetPct)
	setPtr("chip_profit_ratio", row.ChipProfitRatio)
	if !poolUnavail["zt"] {
		setPtr("seal_amount_ratio", row.SealAmountRatio)
		setPtr("seal_mv_ratio", row.SealMVRatio)
	}
	if status.lhbCovers(row.Code) {
		scalars["in_lhb"] = boolToFloat(row.InLHB)
		setPtr("lhb_net_buy", row.LhbNetBuy)
	}
	setPtr("margin_balance", row.MarginBalance)
	setPtr("margin_net_buy", row.MarginNetBuy)
	if status.northboundCovers(row.Code) {
		setPtr("northbound_ratio", row.NorthboundRatio)
	}
	setPtr("forecast_profit_yoy", row.ForecastProfitYoY)
	setIntPtr("unlock_days", row.UnlockDays)
	if status.reduceLoaded {
		setBoolPtr("reduce_plan", row.ReducePlan)
	}
	if status.buybackLoaded {
		setBoolPtr("buyback_active", row.BuybackActive)
	}
	if status.pledgeCovers(row.Code) {
		setPtr("pledge_ratio", row.PledgeRatio)
	}
	if status.surveyLoaded {
		setIntPtr("inst_survey_30d", row.InstSurvey30D)
	}
	setIntPtr("hot_rank", row.HotRank)
	setPtr("pe_percentile_3y", row.PEPercentile3Y)
	setPtr("pb_percentile_3y", row.PBPercentile3Y)
}

func computeListDays(listDate, refDate string) *int {
	return screener.ComputeListDays(listDate, refDate)
}

func computePoolRatios(row *ScreenerRow) {
	if row.SealFund == nil || *row.SealFund <= 0 {
		return
	}
	if row.Amount != nil && *row.Amount > 0 {
		v := math.Round((*row.SealFund / *row.Amount)*10000) / 100
		row.SealAmountRatio = &v
	}
	if row.FloatMV != nil && *row.FloatMV > 0 {
		v := math.Round((*row.SealFund / *row.FloatMV)*10000) / 100
		row.SealMVRatio = &v
	}
}
