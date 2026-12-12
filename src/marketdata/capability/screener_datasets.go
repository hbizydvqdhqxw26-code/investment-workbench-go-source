package capability

import (
	"context"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/margin"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/northbound"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type screenerScanData struct {
	listDates  map[string]string
	financials map[string]financials.Row
	lhb        lhb.DailySnapshot
	lhbRows    map[string]lhb.Row
	flows      map[string]moneyflow.Row
	pools      map[string]map[string]market.PoolStock
	poolLayer  string

	conceptsLoaded      bool
	conceptsComplete    bool
	concepts            map[string]string
	constituentsLoaded  bool
	constituentsCovered []string
	constituents        map[string]string
	marginLoaded        bool
	margin              map[string]margin.Row
	northboundLoaded    bool
	northboundSnap      northbound.Snapshot
	northbound          map[string]northbound.Row
	forecastLoaded      bool
	forecast            map[string]events.ForecastRow
	unlockLoaded        bool
	unlockComplete      bool
	unlockWindowDays    int
	unlock              map[string]int
	reduceLoaded        bool
	reduceComplete      bool
	reduce              map[string]bool
	buybackLoaded       bool
	buybackComplete     bool
	buyback             map[string]bool
	pledgeLoaded        bool
	pledgeSnap          events.PledgeSnapshot
	pledge              map[string]events.PledgeRow
	surveyLoaded        bool
	surveyComplete      bool
	survey              map[string]int
	hotrankLoaded       bool
	hotrankMaxRank      int
	hotrank             map[string]int
	valuationLoaded     bool
	valuationHist       valuation.History3YResult
	valuationDay        map[string]valuation.Row

	providers []string
}

func screenerScanDatasets(draft screener.ScreenSpecDraftValidation, customs []screener.CustomIndicatorSpec) (map[string]bool, int, int, bool) {
	needs := make(map[string]bool, len(draft.RequiredDatasets))
	maxBars := max(1, draft.RequiredBars)
	criteriaMaxBars := 1
	usesShareCap := false
	for _, dataset := range draft.RequiredDatasets {
		needs[dataset] = true
	}
	// The default change_pct sort can be supplied by the daily panel alone.
	// Recompute quote dependencies for actual rules and the effective sort.
	delete(needs, screener.DatasetQuotes)
	spec := draft.Normalized
	needs[screener.DatasetQuotes] = spec.Exclude.ExcludeNewDays > 0 || spec.Exclude.ExcludeSuspended || spec.GroupBy == "industry"
	inspect := func(field string, isCriteria bool) {
		if field == "chip_profit_ratio" {
			usesShareCap = true
		}
		switch field {
		case "price", "open", "high", "low", "close", "o", "h", "l", "c", "prev_close",
			"amount", "volume", "pct", "change_pct", "amplitude", "v", "is_st":
			return
		}
		if def, ok := screener.FieldByID(field); ok {
			if def.Dataset == screener.DatasetQuotes || def.Dataset == screener.DatasetValuation {
				needs[screener.DatasetQuotes] = true
			}
			if def.Dataset != "" && def.Dataset != screener.DatasetQuotes {
				needs[def.Dataset] = true
			}
		}
		if bars := screener.DerivedFieldMinBars(field); bars > 0 {
			maxBars = max(maxBars, bars)
			if isCriteria {
				criteriaMaxBars = max(criteriaMaxBars, bars)
			}
		}
	}
	var criteriaExprs []string
	for _, rule := range screener.EffectiveRuleTree(spec).ActiveRules() {
		switch rule.Field {
		case "expr":
			if src, ok := rule.Value.(string); ok && strings.TrimSpace(src) != "" {
				criteriaExprs = append(criteriaExprs, src)
			}
			continue
		case "block":
			if src, _, err := screener.CompileBlockRule(*rule); err == nil && strings.TrimSpace(src) != "" {
				criteriaExprs = append(criteriaExprs, src)
			}
			continue
		default:
			if indExpr, matched, err := screener.CompileIndicatorFieldRule(*rule); matched && err == nil && indExpr != "" {
				criteriaExprs = append(criteriaExprs, indExpr)
				continue
			}
		}
		inspect(rule.Field, true)
	}
	inspectProgram := func(expr string, isCriteria bool) {
		prog, _ := screener.CompileWithCustom(expr, customs)
		if prog == nil {
			return
		}
		req := prog.RequiredBars()
		maxBars = max(maxBars, req)
		if isCriteria {
			criteriaMaxBars = max(criteriaMaxBars, req)
		}
		for _, ident := range prog.UsedIdents() {
			inspect(ident, isCriteria)
		}
		if prog.UsesShareCapital() {
			usesShareCap = true
			needs[screener.DatasetQuotes] = true
		}
	}
	for _, expr := range criteriaExprs {
		inspectProgram(expr, true)
	}
	if spec.SortExpr != "" {
		inspectProgram(spec.SortExpr, false)
	} else {
		inspect(spec.SortBy, false)
	}
	switch spec.GroupBy {
	case "board_count", "board_type", "reason":
		needs[screener.DatasetPools] = true
	}
	return needs, maxBars, criteriaMaxBars, usesShareCap
}

func loadScreenerScanData(ctx context.Context, day, sessionDay string, needs map[string]bool) screenerScanData {
	var data screenerScanData
	if day == "" {
		return data
	}
	local := resolve.WithOffline(ctx)
	// Each loader owns disjoint fields. Provider slices have one writer per
	// slot and are merged in the original order after all loaders finish.
	loads := []struct {
		dataset string
		load    func() []string
	}{
		{screener.DatasetLHB, func() []string {
			var providers []string
			var found bool
			data.lhb, found = lhb.SettledOn(local, day)
			if !found && !resolve.Offline(ctx) {
				if snap, env := lhb.Daily(ctx, day); usableScreenerStatus(env.Status) && snap.Date == day {
					data.lhb, found = snap, true
				}
			}
			if data.lhb.Date == day && (found || len(data.lhb.Rows) > 0) {
				providers = append(providers, data.lhb.Provider)
				data.lhbRows = screenerRowsByCode(data.lhb.Rows, func(r lhb.Row) string {
					if r.TradeDate != "" && snapshotTradeDateOf(r.TradeDate) != day {
						return ""
					}
					return r.Code
				})
			} else {
				data.lhb = lhb.DailySnapshot{}
			}
			return providers
		}},
		{screener.DatasetMoneyFlowSina, func() []string {
			var providers []string
			snap, found := moneyflow.SettledOn(local, day)
			if !found && !resolve.Offline(ctx) && day == sessionDay {
				if live, env := moneyflow.AsOf(ctx, day); usableScreenerStatus(env.Status) && live.Date == day {
					snap, found = live, true
				}
			}
			if snap.Date == day && (found || len(snap.Rows) > 0) {
				providers = append(providers, snap.Provider)
				data.flows = screenerRowsByCode(snap.Rows, func(r moneyflow.Row) string { return r.Code })
			}
			return providers
		}},
		{screener.DatasetPools, func() []string {
			var providers []string
			var poolData screenerScanData
			if resolve.Offline(ctx) {
				snap, _ := pools.SettledOn(local, day)
				poolData.loadPools(snap, day)
			} else {
				poolData.loadPools(pools.Snapshot(ctx, day), day)
			}
			data.pools, data.poolLayer = poolData.pools, poolData.poolLayer
			providers = poolData.providers

			return providers
		}},
		{screener.DatasetConcepts, func() []string {
			var providers []string
			snap, ok := concepts.LatestStored(local, day)
			complete := ok && snap.Complete
			if !(ok && snap.Complete && snap.AsOf == day) && !resolve.Offline(ctx) {
				if live, env := concepts.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.AsOf <= day {
					snap, ok = live, true
					complete = env.Status == contract.StatusOK && live.Complete
				}
			}
			if ok && len(snap.Rows) > 0 && snap.AsOf <= day {
				data.conceptsLoaded = true
				data.conceptsComplete = complete
				providers = append(providers, snap.Provider)
				data.concepts = make(map[string]string, len(snap.Rows))
				for _, row := range snap.Rows {
					if code, ok := contract.NormalizeCode(row.Code); ok && len(row.Concepts) > 0 {
						data.concepts[code] = strings.Join(row.Concepts, ",")
					}
				}
			}
			return providers
		}},
		{screener.DatasetConstituents, func() []string {
			var providers []string
			snap, ok := constituents.LatestStored(local, day)
			complete := ok && snap.AsOf == day && constituents.Spec().Validate(resolve.Request{Key: resolve.Key{Date: day}}, snap).Complete
			if !complete && !resolve.Offline(ctx) {
				if live, env := constituents.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.AsOf <= day {
					snap, ok = live, true
				}
			}
			if ok && len(snap.Rows) > 0 && snap.AsOf <= day {
				data.constituentsLoaded = true
				data.constituentsCovered = append([]string(nil), snap.CoveredIndexes...)
				providers = append(providers, snap.Provider)
				data.constituents = make(map[string]string, len(snap.Rows))
				for _, row := range snap.Rows {
					if code, ok := contract.NormalizeCode(row.Code); ok && len(row.Indexes) > 0 {
						data.constituents[code] = strings.Join(row.Indexes, ",")
					}
				}
			}
			return providers
		}},
		{screener.DatasetMargin, func() []string {
			var providers []string
			if snap, ok := margin.LatestForEval(ctx, day); ok && len(snap.Rows) > 0 {
				data.marginLoaded = true
				providers = append(providers, snap.Provider)
				data.margin = screenerRowsByCode(snap.Rows, func(r margin.Row) string { return r.Code })
			}
			return providers
		}},
		{screener.DatasetNorthbound, func() []string {
			var providers []string
			snap, ok := northbound.LatestStored(local, day)
			complete := ok && snap.AvailableDate == day && northbound.Spec().Validate(resolve.Request{Key: resolve.Key{Date: day}}, snap).Complete
			if !complete && !resolve.Offline(ctx) {
				if live, env := northbound.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 &&
					live.AvailableDate != "" && live.AvailableDate <= day {
					snap, ok = live, true
				}
			}
			if ok && len(snap.Rows) > 0 && snap.AvailableDate != "" && snap.AvailableDate <= day {
				data.northboundLoaded = true
				data.northboundSnap = snap
				providers = append(providers, snap.Provider)
				data.northbound = screenerRowsByCode(snap.Rows, func(r northbound.Row) string { return r.Code })
			}
			return providers
		}},
		{screener.DatasetEventsForecast, func() []string {
			var providers []string
			if snap, ok := events.ForecastAsOf(ctx, day); ok {
				data.forecastLoaded = true
				providers = append(providers, snap.Provider)
				data.forecast = screenerRowsByCode(snap.Rows, func(r events.ForecastRow) string {
					if r.NoticeDate != "" && r.NoticeDate > day {
						return ""
					}
					return r.Code
				})
			}
			return providers
		}},
		{screener.DatasetEventsUnlock, func() []string {
			var providers []string
			if snap, ok := events.UnlockAsOf(ctx, day); ok {
				data.unlockLoaded = true
				data.unlockComplete = snap.Complete
				data.unlockWindowDays = snap.WindowDays
				if data.unlockWindowDays <= 0 {
					data.unlockWindowDays = events.UnlockWindowDays
				}
				providers = append(providers, snap.Provider)
				data.unlock = make(map[string]int, len(snap.Rows))
				for _, r := range snap.Rows {
					if code, ok := contract.NormalizeCode(r.Code); ok {
						data.unlock[code] = r.UnlockDays
					}
				}
			}
			return providers
		}},
		{screener.DatasetEventsReduce, func() []string {
			var providers []string
			if snap, ok := events.ReduceAsOf(ctx, day); ok {
				data.reduceLoaded = true
				data.reduceComplete = snap.Complete
				providers = append(providers, snap.Provider)
				data.reduce = make(map[string]bool, len(snap.Rows))
				for _, r := range snap.Rows {
					if r.LatestNoticeDate != "" && r.LatestNoticeDate > day {
						continue
					}
					if code, ok := contract.NormalizeCode(r.Code); ok {
						data.reduce[code] = true
					}
				}
			}
			return providers
		}},
		{screener.DatasetEventsBuyback, func() []string {
			var providers []string
			if snap, ok := events.BuybackAsOf(ctx, day); ok {
				data.buybackLoaded = true
				data.buybackComplete = snap.Complete
				providers = append(providers, snap.Provider)
				data.buyback = make(map[string]bool, len(snap.Rows))
				for _, r := range snap.Rows {
					if code, ok := contract.NormalizeCode(r.Code); ok {
						data.buyback[code] = true
					}
				}
			}
			return providers
		}},
		{screener.DatasetEventsPledge, func() []string {
			var providers []string
			if snap, ok := events.PledgeAsOf(ctx, day); ok && snap.AvailableDate != "" && snap.AvailableDate <= day {
				data.pledgeLoaded = true
				data.pledgeSnap = snap
				providers = append(providers, snap.Provider)
				data.pledge = screenerRowsByCode(snap.Rows, func(r events.PledgeRow) string { return r.Code })
			}
			return providers
		}},
		{screener.DatasetEventsSurvey, func() []string {
			var providers []string
			if snap, ok := events.SurveyAsOf(ctx, day); ok {
				data.surveyLoaded = true
				data.surveyComplete = snap.Complete
				providers = append(providers, snap.Provider)
				data.survey = make(map[string]int, len(snap.Rows))
				for _, r := range snap.Rows {
					if code, ok := contract.NormalizeCode(r.Code); ok {
						data.survey[code] = r.SurveyCount30D
					}
				}
			}
			return providers
		}},
		{screener.DatasetHotRank, func() []string {
			var providers []string
			snap, ok := hotrank.SettledOn(local, day)
			if !ok && !resolve.Offline(ctx) {
				if live, env := hotrank.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.Date == day {
					snap, ok = live, true
				}
			}
			if ok && len(snap.Rows) > 0 && snap.Date == day {
				data.hotrankLoaded = true
				// 严格采用连续名次前缀 1..K，绝不将残缺榜单扩充为 MaxRank=100
				data.hotrankMaxRank = snap.MaxRank
				providers = append(providers, snap.Provider)
				data.hotrank = make(map[string]int, len(snap.Rows))
				for _, r := range snap.Rows {
					if code, ok := contract.NormalizeCode(r.Code); ok && r.Rank > 0 {
						data.hotrank[code] = r.Rank
					}
				}
			}
			return providers
		}},
		{screener.DatasetValuation, func() []string {
			var providers []string
			hist := valuation.LoadHistory3Y(ctx, day)
			data.valuationHist = hist
			if len(hist.ByCode) > 0 {
				data.valuationLoaded = true
				providers = append(providers, valuation.SourceEastmoney)
				if ds, ok := valuation.ForEval(ctx, day); ok {
					data.valuationDay = screenerRowsByCode(ds.Rows, func(r valuation.Row) string { return r.Code })
				}
			}
			return providers
		}},
	}
	providers := make([][]string, len(loads))
	var wg sync.WaitGroup
	for i, task := range loads {
		if needs[task.dataset] {
			wg.Add(1)
			go func() { defer wg.Done(); providers[i] = task.load() }()
		}
	}
	wg.Wait()
	for _, names := range providers {
		data.providers = append(data.providers, names...)
	}

	return data
}

func usableScreenerStatus(status string) bool {
	return status == contract.StatusOK || status == contract.StatusPartial || status == contract.StatusEmpty
}

func (data *screenerScanData) loadPools(snap market.PoolSnapshot, day string) {
	if strings.ReplaceAll(snap.Date, "-", "") != strings.ReplaceAll(day, "-", "") ||
		!usableScreenerStatus(snap.Status) || snap.Errors["date"] != "" {
		return
	}
	data.pools = make(map[string]map[string]market.PoolStock, 4)
	collections := map[string][]market.PoolStock{"zt": snap.ZT, "zb": snap.ZB, "dt": snap.DT, "yzt": snap.YZT}
	for kind, rows := range collections {
		if snap.Errors[strings.ToUpper(kind)] == "" && snap.Errors[kind] == "" &&
			(snap.Status != contract.StatusPartial || rows != nil) {
			data.pools[kind] = screenerRowsByCode(rows, func(r market.PoolStock) string { return r.Code })
		}
	}
	data.poolLayer = snap.Layer
	data.providers = append(data.providers, snap.Provider)
}

func screenerRowsByCode[T any](rows []T, codeOf func(T) string) map[string]T {
	out := make(map[string]T, len(rows))
	for _, row := range rows {
		if code, ok := contract.NormalizeCode(codeOf(row)); ok {
			out[code] = row
		}
	}
	return out
}

// Standalone CLI/MCP can reconstruct historical share counts from same-day
// settled market caps and raw quote prices when no desktop GBBQ source is configured.
func screenerArchivedShareCapital(ctx context.Context, dates []string) map[string]map[string]market.ShareCapital {
	out := map[string]map[string]market.ShareCapital{}
	for _, day := range dates {
		snap, _, ok := quotes.SettledOn(ctx, day)
		if !ok || snapshotTradeDateOf(snap.AsOf) != day {
			continue
		}
		for _, row := range snap.Rows {
			if row.Price == nil || *row.Price <= 0 || (row.AsOf != "" && !market.SnapshotRowPostCloseOf(row, day)) {
				continue
			}
			code, ok := contract.NormalizeCode(row.Code)
			if !ok {
				continue
			}
			var capital market.ShareCapital
			if row.FloatMV != nil && *row.FloatMV > 0 {
				capital.Float = *row.FloatMV / *row.Price
			}
			if row.TotalMV != nil && *row.TotalMV > 0 {
				capital.Total = *row.TotalMV / *row.Price
			}
			if capital.Float == 0 && capital.Total == 0 {
				continue
			}
			if out[code] == nil {
				out[code] = map[string]market.ShareCapital{}
			}
			out[code][day] = capital
		}
	}
	return out
}
