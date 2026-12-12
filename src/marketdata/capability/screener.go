package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

const (
	screenerDefaultLimit = 50
	screenerMaxLimit     = 200
)

// ScreenerScanInput 通用公式选股入参（复用桌面端同一套 AST 公式引擎与通达信日线面板）。
type ScreenerScanInput struct {
	Spec             *screener.ScreenSpec `json:"spec,omitempty"`
	SpecJSON         string               `json:"spec_json,omitempty"`
	Codes            []string             `json:"codes,omitempty"`
	ExcludeSuspended bool                 `json:"exclude_suspended,omitempty"`
	ExcludeNewDays   int                  `json:"exclude_new_days,omitempty"`
	ExcludeBoards    []string             `json:"exclude_boards,omitempty"`
	SortBy           string               `json:"sort_by,omitempty"`
	SortExpr         string               `json:"sort_expr,omitempty"`
	SortDir          string               `json:"sort_dir,omitempty"`
	GroupBy          string               `json:"group_by,omitempty"`
	Expressions      []string             `json:"expressions,omitempty" jsonschema:"1 to 8 time-series expressions; optional with spec, group_by or sort_expr. Supports C > VWAP and C > REF(VWAP, 1). Catalog IDs such as change_pct belong in spec.rules[].field."`
	Date             string               `json:"date,omitempty" jsonschema:"Optional target trading date YYYY-MM-DD; empty uses latest trading day"`
	Board            string               `json:"board,omitempty" jsonschema:"Optional board filter: 主板, 创业板, 科创板, 北交所"`
	ExcludeST        bool                 `json:"exclude_st,omitempty" jsonschema:"Exclude ST stocks on target date"`
	Offline          bool                 `json:"offline,omitempty" jsonschema:"Strict offline mode (read only local TDX daily packages; never fetch live quotes)"`
	Limit            int                  `json:"limit,omitempty" jsonschema:"Max returned hits (1 to 200, default 50)"`
	HistoryDB        string               `json:"-"`
}

// ScreenerStudyInput 同引擎历史命中验证入参（回放日定点前复权 + 冷却去重 + T+1 开盘可交易性 + 1/3/5/10/20日统计）。
type ScreenerStudyInput struct {
	Spec          *screener.ScreenSpec `json:"spec,omitempty"`
	SpecJSON      string               `json:"spec_json,omitempty"`
	Codes         []string             `json:"codes,omitempty"`
	ExcludeBoards []string             `json:"exclude_boards,omitempty"`
	Expressions   []string             `json:"expressions,omitempty" jsonschema:"1 to 8 whitelist time-series expressions (daily OHLCV/indicators/limit flags)"`
	LookbackDays  int                  `json:"lookback_days,omitempty" jsonschema:"Trading days to load from local TDX archive (default 120)"`
	StartDate     string               `json:"start_date,omitempty" jsonschema:"Optional inclusive start date YYYY-MM-DD"`
	EndDate       string               `json:"end_date,omitempty" jsonschema:"Optional inclusive end date YYYY-MM-DD (default latest archived trading day)"`
	Board         string               `json:"board,omitempty" jsonschema:"Optional board filter: 主板, 创业板, 科创板, 北交所"`
	ExcludeST     bool                 `json:"exclude_st,omitempty" jsonschema:"Exclude ST stocks on signal date"`
	CooldownDays  int                  `json:"cooldown_days,omitempty" jsonschema:"Per-stock cooldown dedup trading days (default 10)"`
	Horizons      []int                `json:"horizons,omitempty" jsonschema:"Forward holding horizons in trading days (default [1,3,5,10,20])"`
	MaxHits       int                  `json:"max_hits,omitempty" jsonschema:"Max hit sample rows returned (default 50, max 200)"`
}

// DynamicBoardsInput 读取动态板块定义、当前在池成员与最近入池/出池事件（只读读取单文件 dynamic-boards.json）。
type DynamicBoardsInput struct {
	BoardID     string `json:"board_id,omitempty" jsonschema:"Optional exact dynamic board ID; empty returns all boards"`
	EventsLimit int    `json:"events_limit,omitempty" jsonschema:"Max recent enter/exit events returned (default 30, max 200)"`
	BoardsFile  string `json:"-"` // 动态板块是观澜桌面的用户资料：只读调用方显式给出的文件，不猜观澜数据目录
}

type screenerScanHit struct {
	Amount         *float64               `json:"amount"`
	VWAP           *float64               `json:"vwap"`
	Turnover       *float64               `json:"turnover"`
	TotalMV        *float64               `json:"total_mv"`
	FloatMV        *float64               `json:"float_mv"`
	Code           string                 `json:"code"`
	Name           string                 `json:"name"`
	Board          string                 `json:"board"`
	Industry       string                 `json:"industry,omitempty"`
	SortScore      *float64               `json:"sort_score,omitempty"`
	SignalDate     string                 `json:"signal_date"`
	TriggerDate    string                 `json:"trigger_date"`
	Close          *float64               `json:"close,omitempty"`
	ChangeAmount   *float64               `json:"change_amount,omitempty"`
	ChangePct      *float64               `json:"change_pct,omitempty"`
	OpenPct        *float64               `json:"open_pct,omitempty"`
	Amplitude      *float64               `json:"amplitude,omitempty"`
	LimitUpDistPct *float64               `json:"limit_up_dist_pct,omitempty"`
	VolumeHands    *float64               `json:"volume_hands,omitempty"`
	KeyBars        []screener.KeyBarRef   `json:"key_bars,omitempty"`
	Evidence       []screener.HitEvidence `json:"evidence"`
}

// ScreenerScan 使用与桌面端完全一致的公式引擎执行选股并返回结构化命中依据（哪天、哪根K线、哪些数值）。
func ScreenerScan(ctx context.Context, in ScreenerScanInput) (Packet, error) {
	if !in.Offline && prepareDailyOnline(ctx) {
		return screenerScanWithClock(ctx, resolve.SystemClock(), in)
	}
	return screenerScanWithClock(ctx, screener.ScanClock(ctx), in)
}

func screenerScanWithClock(ctx context.Context, clk resolve.Clock, in ScreenerScanInput) (Packet, error) {
	ctx = screener.WithScanClock(ctx, clk)
	limit := in.Limit
	spec, hasSpec, specErr := readScreenSpec(in.Spec, in.SpecJSON)
	if limit <= 0 {
		limit = spec.Limit
	}
	if limit <= 0 {
		limit = screenerDefaultLimit
	}
	if limit > screenerMaxLimit {
		limit = screenerMaxLimit
	}
	board := strings.TrimSpace(in.Board)
	targetDate := strings.TrimSpace(in.Date)

	p := Packet{
		Layer:      "frozen",
		Projection: "stock_screener",
		Status:     contract.StatusUnavailable,
		Errors:     map[string]string{},
		Params: map[string]any{
			"expressions": in.Expressions,
			"date":        targetDate,
			"board":       board,
			"exclude_st":  in.ExcludeST,
			"offline":     in.Offline,
			"limit":       limit,
		},
		Units: map[string]string{
			"close":        "元（前复权）",
			"change_pct":   "%",
			"volume_hands": "手",
		},
		Note: text("与桌面端共用同一套白名单时间序列公式引擎与通达信盘后日线面板，命中条目附具体触发日期、关键 K 线与数值依据。"),
	}

	if board != "" && board != "主板" && board != "创业板" && board != "科创板" && board != "北交所" {
		p.Errors["board"] = "板别须为主板、创业板、科创板或北交所"
		return p, nil
	}
	if specErr != nil {
		p.Errors["spec"] = specErr.Error()
		return p, nil
	}
	statisticsOnly := len(in.Expressions) == 0 && (strings.TrimSpace(in.GroupBy) != "" || strings.TrimSpace(in.SortExpr) != "")
	if len(in.Expressions) > 8 || (!hasSpec && len(in.Expressions) == 0 && !statisticsOnly) {
		p.Errors["expressions"] = "须提供 1 至 8 条选股公式，或传入 spec"
		return p, nil
	}
	spec = mergeScreenSpec(spec, board, in.ExcludeST, in.Codes, in.ExcludeBoards)
	spec.Exclude.ExcludeSuspended = spec.Exclude.ExcludeSuspended || in.ExcludeSuspended
	if in.ExcludeNewDays != 0 {
		spec.Exclude.ExcludeNewDays = in.ExcludeNewDays
	}
	for dest, value := range map[*string]string{
		&spec.SortBy: in.SortBy, &spec.SortExpr: in.SortExpr, &spec.SortDir: in.SortDir, &spec.GroupBy: in.GroupBy,
	} {
		if value != "" {
			*dest = value
		}
	}
	var extraRules []screener.ScreenRule
	for _, expr := range in.Expressions {
		if strings.TrimSpace(expr) != "" {
			extraRules = append(extraRules, screener.ScreenRule{Field: "expr", Op: "eval", Value: expr, Enabled: true})
		}
	}
	if !hasSpec && len(extraRules) == 0 && !statisticsOnly {
		p.Errors["expressions"] = "未提供有效公式"
		return p, nil
	}
	spec = appendScreenExpressions(spec, extraRules)
	customs, _ := loadCustomIndicatorsReadOnly("")
	draft := screener.ValidateDraftWithCustom(spec, customs)
	rawCodes := len(spec.Scope.Codes)
	spec = draft.Normalized
	if rawCodes > 0 && len(spec.Scope.Codes) == 0 {
		p.Errors["scope"] = "scope.codes 中无有效证券代码"
		return p, nil
	}
	if (spec.Scope.Kind == "board" || spec.Scope.Kind == "group") && len(spec.Scope.Codes) == 0 {
		p.Errors["scope"] = "独立选股没有桌面板块或分组成员表，请提供 scope.codes 或 codes"
		return p, nil
	}
	if !draft.Valid {
		key := "spec"
		if !hasSpec && !screener.ValidateDraftWithCustom(screener.ScreenSpec{Rules: spec.Rules}, customs).Valid {
			key = "expressions"
		}
		p.Errors[key] = strings.Join(draft.Errors, "；")
		return p, nil
	}
	p.Params["spec"] = spec
	needs, maxReq, criteriaMaxBars, usesShareCap := screenerScanDatasets(draft, customs)
	panelWant := max(maxReq, screener.ListingProofBars(spec.Exclude.ExcludeNewDays))
	usesSnapshot := needs[screener.DatasetQuotes]

	if !in.Offline && prepareDailyOnline(ctx) && prepareScanDay(clk.ForContext(ctx), targetDate) {
		var ready bool
		ctx, ready = prepareDailyWindow(ctx, &p, clk, targetDate, panelWant, nil,
			[]string{"screen", "scan", "--date", targetDate, "--spec-json", normalizedScreenSpecArg(spec)})
		if !ready {
			return p, nil
		}
	}
	loadCtx := resolve.WithOffline(ctx)
	clk = clk.ForContext(loadCtx)
	var panel *screener.Panel
	if len(spec.Scope.Codes) > 0 {
		panel = screener.LoadPanelForCodes(loadCtx, clk, targetDate, panelWant, screener.AdjustQFQ, spec.Scope.Codes)
	} else {
		panel = screener.LoadPanel(loadCtx, clk, targetDate, panelWant, screener.AdjustQFQ)
	}
	if panel == nil {
		p.Errors["panel"] = "无法加载本地通达信盘后日线面板"
		return p, nil
	}
	if len(customs) > 0 {
		_ = panel.SetCustomIndicators(customs)
	}
	auxCtx := ctx
	if in.Offline {
		auxCtx = loadCtx
	}
	if usesShareCap && len(panel.Coverage.TargetDates) > 0 {
		capDates := panel.Coverage.TargetDates
		shareCap, _ := sources.ShareCapitalSeries(auxCtx, capDates)
		if len(shareCap) == 0 && len(capDates) > 1 {
			shareCap = screenerArchivedShareCapital(loadCtx, capDates)
		}
		if len(shareCap) > 0 {
			screener.AttachShareCapital(panel, shareCap)
		}
	}
	if panel.Coverage.CalendarError != "" && len(panel.ByCode) == 0 {
		p.Errors["calendar"] = panel.Coverage.CalendarError
		return p, nil
	}

	evalDate := panel.Coverage.TargetDate
	if evalDate == "" {
		evalDate = panel.Coverage.LastDate
	}

	// 快照挂载严格按目标交易日对齐：
	// - 目标日已有通达信盘后包且公式依赖快照字段：优先读本地同日收盘定稿（quotes.SettledOn）；仅当目标日为当前交易日且非离线时，才允许读同日已收盘的 quotes.Get，绝不把今日快照贴到历史日；
	// - 目标日为当前交易日且盘后包尚未到齐（盘中/待定稿）且非离线：读 quotes.Get 并逐股校验日期等于 evalDate。
	quoteRows := map[string]market.MarketSnapshotRow{}
	quoteAsOf := ""
	quoteProvider := "tdx-daily-package"
	sessionDay := clk.SessionDay(quotes.Spec().FinalizeAfter)
	if usesSnapshot || !panel.Coverage.HasTargetTDX || in.Offline || resolve.Offline(ctx) {
		snap, st, frozen := quotes.SettledOn(loadCtx, evalDate)
		snapOK := frozen && st.Error == "" && snapshotTradeDateOf(snap.AsOf) == evalDate && len(snap.Rows) > 0
		if !snapOK && !in.Offline && !resolve.Offline(ctx) && (evalDate == "" || evalDate == sessionDay) {
			snap, st = quotes.Get(ctx)
			frozen = false
			day := snapshotTradeDateOf(snap.AsOf)
			snapOK = st.Error == "" && day != "" && (evalDate == "" || evalDate == day) &&
				(!panel.Coverage.HasTargetTDX || market.SnapshotIsPostClose(snap.AsOf))
			if snapOK && evalDate == "" {
				evalDate = day
			}
		}
		if snapOK {
			quoteAsOf = snap.AsOf
			if !frozen {
				p.Layer = "live"
			}
			if snap.Provider != "" {
				quoteProvider += "+" + snap.Provider
			}
			for _, row := range snap.Rows {
				if row.AsOf != "" && (snapshotTradeDateOf(row.AsOf) != evalDate ||
					(panel.Coverage.HasTargetTDX && !market.SnapshotRowPostCloseOf(row, evalDate))) {
					continue
				}
				if code, ok := contract.NormalizeCode(row.Code); ok {
					quoteRows[code] = row
				}
			}
		}
	}

	aux := loadScreenerScanData(auxCtx, evalDate, sessionDay, needs)
	if spec.Exclude.ExcludeNewDays > 0 && in.HistoryDB != "" {
		aux.listDates = readScreenerListDates(ctx, in.HistoryDB)
	}
	var financialsWarning string
	codes := scanCandidateCodes(panel, quoteRows, aux, evalDate, spec.Scope.Codes)
	if needs[screener.DatasetFinancials] {
		var providers []string
		aux.financials, providers, financialsWarning = screener.FinancialRowsOn(auxCtx, evalDate, sessionDay, codes)
		aux.providers = append(aux.providers, providers...)
	}
	if aux.poolLayer == "live" {
		p.Layer = "live"
	}
	for _, provider := range aux.providers {
		if provider != "" {
			quoteProvider += "+" + provider
		}
	}
	candidates := buildScanCandidates(panel, quoteRows, aux, codes, evalDate, maxReq, needs, spec, customs)
	if len(candidates) == 0 && spec.Scope.Kind != "codes" {
		p.Errors["panel"] = "本地尚无可用历史通达信盘后日线"
		return p, nil
	}
	hits, groups, funnel, evaluable, unknown, bjUnknownByField, unknownItems := evaluateScreenerScan(candidates, draft, board, aux, customs, criteriaMaxBars)
	totalMatched := len(hits)
	truncated := totalMatched > limit
	if truncated {
		hits = hits[:limit]
	}

	gaps := []string{}
	if panel.Coverage.CalendarFallback {
		gaps = append(gaps, "本地无交易日历缓存，交易日轴按已归档通达信日线日期推导")
	}
	targetDates := panel.Coverage.TargetDates
	missingDates := panel.Coverage.MissingDates
	if len(targetDates) > maxReq {
		start := targetDates[len(targetDates)-maxReq]
		i, _ := slices.BinarySearch(missingDates, start)
		missingDates = missingDates[i:]
	}
	if len(missingDates) > 0 {
		gaps = append(gaps, fmt.Sprintf("缺失 %d 个历史交易日盘后包：%s", len(missingDates), strings.Join(missingDates, ",")))
	}
	if len(targetDates) < maxReq {
		gaps = append(gaps, fmt.Sprintf("本地可用历史 %d 日，短于公式建议窗口 %d 日", len(targetDates), maxReq))
	}
	if usesSnapshot && len(quoteRows) == 0 && unknown > 0 {
		msg := fmt.Sprintf("目标日 %s 缺少同日收盘/实时快照字段，无法判定快照条件", evalDate)
		gaps = append(gaps, msg)
		p.Errors["quotes"] = msg
	}
	if needs[screener.DatasetLHB] && unknown > 0 {
		if aux.lhb.Date != evalDate {
			msg := fmt.Sprintf("目标日 %s 缺少龙虎榜数据，相关条件按未知处理", evalDate)
			gaps = append(gaps, msg)
			p.Errors["lhb"] = msg
		} else if !aux.lhb.CoversAllMarkets() {
			msg := fmt.Sprintf("目标日 %s 龙虎榜仅覆盖市场 %s，未覆盖市场按未知处理", evalDate, strings.Join(aux.lhb.CoveredMarkets, "/"))
			gaps = append(gaps, msg)
			p.Errors["lhb"] = msg
		}
	}
	if financialsWarning != "" || (needs[screener.DatasetFinancials] && len(aux.financials) == 0 && unknown > 0) {
		msg := fmt.Sprintf("目标日 %s 缺少财务快照或已披露财报，相关条件按未知处理", evalDate)
		if financialsWarning != "" {
			msg += "：" + financialsWarning
		}
		gaps = append(gaps, msg)
		p.Errors["financials"] = msg
	}
	if needs[screener.DatasetMoneyFlowSina] && len(aux.flows) == 0 && unknown > 0 {
		msg := fmt.Sprintf("目标日 %s 缺少新浪资金流数据，相关条件按未知处理", evalDate)
		gaps = append(gaps, msg)
		p.Errors["moneyflow"] = msg
	}
	fieldHasUnknown := func(fieldID string) bool {
		for _, step := range funnel {
			if step.UnknownCount <= 0 {
				continue
			}
			if step.Field == fieldID {
				return true
			}
			if step.Field == "expr" || step.Field == "block" {
				for _, expr := range draft.CompiledExprs {
					if strings.Contains(expr, fieldID) {
						return true
					}
				}
			}
		}
		return false
	}
	if fieldHasUnknown("main_net") || fieldHasUnknown("main_net_pct") {
		gaps = append(gaps, screener.MainFlowCoverageNote)
		p.Errors["main_flow"] = screener.MainFlowCoverageNote
	}
	if needs[screener.DatasetEventsPledge] && unknown > 0 && fieldHasUnknown("pledge_ratio") {
		if !aux.pledgeLoaded {
			msg := fmt.Sprintf("目标日 %s 缺少股权质押数据，相关条件按未知处理", evalDate)
			gaps = append(gaps, msg)
			p.Errors["pledge"] = msg
		} else if bjUnknownByField["pledge_ratio"] && len(aux.pledgeSnap.CoveredMarkets) > 0 && !slices.Contains(aux.pledgeSnap.CoveredMarkets, "bj") {
			msg := fmt.Sprintf("股权质押统计仅覆盖 %s（北交所无中登统计数据，按未知处理）", strings.Join(aux.pledgeSnap.CoveredMarkets, "/"))
			gaps = append(gaps, msg)
			p.Errors["pledge"] = msg
		}
	}
	if needs[screener.DatasetNorthbound] && unknown > 0 && fieldHasUnknown("northbound_ratio") {
		if !aux.northboundLoaded {
			msg := fmt.Sprintf("目标日 %s 缺少北向持股数据，相关条件按未知处理", evalDate)
			gaps = append(gaps, msg)
			p.Errors["northbound"] = msg
		} else if bjUnknownByField["northbound_ratio"] && len(aux.northboundSnap.CoveredMarkets) > 0 && !slices.Contains(aux.northboundSnap.CoveredMarkets, "bj") {
			msg := fmt.Sprintf("北向持股仅覆盖 %s（北交所不属沪深股通标的，按未知处理）", strings.Join(aux.northboundSnap.CoveredMarkets, "/"))
			gaps = append(gaps, msg)
			p.Errors["northbound"] = msg
		}
	}
	if needs[screener.DatasetValuation] && unknown > 0 &&
		(fieldHasUnknown("pe_percentile_3y") || fieldHasUnknown("pb_percentile_3y")) &&
		aux.valuationHist.ReadyMonths < aux.valuationHist.TargetMonths {
		msg := fmt.Sprintf("3年估值分位已就绪 %d/%d 个历史月度截面（不足5个正值样本的标的按未知处理）", aux.valuationHist.ReadyMonths, aux.valuationHist.TargetMonths)
		gaps = append(gaps, msg)
		p.Errors["valuation"] = msg
	}
	if unknown > 0 {
		for _, step := range funnel {
			if step.UnknownCount <= 0 {
				continue
			}
			switch {
			case step.ID == "exclude_list_days" && p.Errors["list_date"] == "":
				msg := fmt.Sprintf("有 %d 只标的缺少上市日期，次新排雷按未知处理", step.UnknownCount)
				gaps = append(gaps, msg)
				p.Errors["list_date"] = msg
			case step.Kind == "scope" && spec.Scope.Kind == "pool" && p.Errors["pools"] == "":
				msg := fmt.Sprintf("目标日 %s 缺少短线池(%s)数据，范围判定按未知处理", evalDate, spec.Scope.Value)
				gaps = append(gaps, msg)
				p.Errors["pools"] = msg
			}
		}
		gaps = append(gaps, fmt.Sprintf("有 %d 只标的因缺历史或快照字段判定为未知", unknown))
	}

	asOfStr := ""
	if evalDate != "" {
		asOfStr = postCloseAsOf(evalDate)
	}
	if quoteAsOf != "" {
		asOfStr = quoteAsOf
	} else if p.Layer == "live" {
		asOfStr = evalDate
	}
	p.Provider = text(quoteProvider)
	if asOfStr != "" || evalDate != "" {
		p.AsOf = normalizedTime(asOfStr, evalDate)
	}

	if evaluable == 0 && !hasSpec {
		p.Status = contract.StatusUnavailable
		p.Data = nil
		if len(gaps) > 0 {
			p.Errors["coverage"] = strings.Join(gaps, "；")
		} else {
			p.Errors["coverage"] = "当前目标日无可用于判定的标的"
		}
		return p, nil
	}

	status := contract.StatusOK
	switch {
	case len(gaps) > 0:
		status = contract.StatusPartial
	case totalMatched == 0:
		status = contract.StatusEmpty
	}

	p.Status = status
	state := map[string]any{
		"target_date":        evalDate,
		"has_target_tdx":     panel.Coverage.HasTargetTDX,
		"pending_settlement": panel.Coverage.PendingSettlement,
		"universe_count":     len(panel.ByCode),
		"evaluable_count":    evaluable,
		"unknown_count":      unknown,
		"matched_count":      totalMatched,
		"returned_count":     len(hits),
		"truncated":          truncated,
		"hits":               hits,
		"rule_funnel":        funnel,
	}
	if spec.GroupBy != "" {
		state["groups"] = groups
	}
	if len(unknownItems) > 0 {
		state["unknown_items"] = unknownItems
	}
	p.Data = &Result{
		CurrentState: state,
		Process: map[string]any{
			"required_bars": maxReq,
			"have_days":     panel.Coverage.HaveDays,
			"first_date":    panel.Coverage.FirstDate,
			"last_date":     panel.Coverage.LastDate,
		},
		Evidence: map[string]any{
			"expressions": in.Expressions,
			"adjust":      string(screener.AdjustQFQ),
		},
		Gaps: gaps,
	}
	return p, nil
}

func readScreenerListDates(ctx context.Context, path string) map[string]string {
	dao, closeDB, err := OpenHistoryReadOnly(path)
	if err != nil {
		return nil
	}
	defer closeDB()
	var rows []struct{ TsCode, ListDate string }
	if err := dao.WithContext(ctx).Table("tushare_stock_basic").Select("ts_code, list_date").
		Where("list_date <> ''").Find(&rows).Error; err != nil {
		return nil
	}
	dates := make(map[string]string, len(rows))
	for _, row := range rows {
		code, validCode := contract.NormalizeCode(row.TsCode)
		date, validDate := contract.NormalizeAsOf(row.ListDate, "", "")
		if validCode && validDate && len(date) == len("2006-01-02") && (dates[code] == "" || date > dates[code]) {
			dates[code] = date
		}
	}
	return dates
}

// ScreenerStudy uses finalized TDX packages for historical validation.
func ScreenerStudy(ctx context.Context, in ScreenerStudyInput) (Packet, error) {
	if prepareDailyOnline(ctx) {
		return screenerStudyWithClock(ctx, resolve.SystemClock(), in)
	}
	return screenerStudyWithClock(ctx, resolve.OfflineSystemClock(), in)
}

func screenerStudyWithClock(ctx context.Context, clk resolve.Clock, in ScreenerStudyInput) (Packet, error) {
	board := strings.TrimSpace(in.Board)
	maxHits := in.MaxHits
	if maxHits <= 0 {
		maxHits = screenerDefaultLimit
	}
	if maxHits > screenerMaxLimit {
		maxHits = screenerMaxLimit
	}
	cooldown := in.CooldownDays
	if cooldown <= 0 {
		cooldown = 10
	}
	horizons := in.Horizons
	if len(horizons) == 0 {
		horizons = []int{1, 3, 5, 10, 20}
	}

	p := Packet{
		Layer:      "frozen",
		Projection: "screener_study",
		Status:     contract.StatusUnavailable,
		Errors:     map[string]string{},
		Params: map[string]any{
			"expressions":   in.Expressions,
			"lookback_days": in.LookbackDays,
			"start_date":    strings.TrimSpace(in.StartDate),
			"end_date":      strings.TrimSpace(in.EndDate),
			"board":         board,
			"exclude_st":    in.ExcludeST,
			"cooldown_days": cooldown,
			"horizons":      horizons,
			"max_hits":      maxHits,
		},
		Units: map[string]string{
			"win_rate_pct":    "%",
			"mean_pct":        "%",
			"median_pct":      "%",
			"excess_mean_pct": "%（相对同日全市场可交易等权收益）",
		},
		Note: text("同引擎历史命中验证：每个回放日按回放日定点前复权求值，按 T+1 开盘模拟入场，区分无成交、涨停开盘与待验证，持有期按链式复权计全收益。"),
	}

	if board != "" && board != "主板" && board != "创业板" && board != "科创板" && board != "北交所" {
		p.Errors["board"] = "板别须为主板、创业板、科创板或北交所"
		return p, nil
	}
	spec, hasSpec, err := readScreenSpec(in.Spec, in.SpecJSON)
	if err != nil {
		p.Errors["spec"] = err.Error()
		return p, nil
	}
	spec = mergeScreenSpec(spec, board, in.ExcludeST, in.Codes, in.ExcludeBoards)
	if len(spec.Scope.Codes) > 0 && (spec.Scope.Kind == "board" || spec.Scope.Kind == "group") {
		spec.Scope.Kind = "codes"
	}
	customs, _ := loadCustomIndicatorsReadOnly("")
	draft := screener.ValidateDraftWithCustom(spec, customs)
	if !draft.Valid {
		p.Errors["spec"] = strings.Join(draft.Errors, "；")
		return p, nil
	}
	spec = draft.Normalized
	if hasSpec || len(in.Codes) > 0 || len(in.ExcludeBoards) > 0 {
		p.Params["spec"] = spec
	}
	programs, matchStock, err := screener.CompileStudySpecWithCustom(spec, in.Expressions, customs)
	if err != nil {
		key := "expressions"
		if hasSpec {
			key = "spec"
		}
		p.Errors[key] = err.Error()
		return p, nil
	}
	if !hasSpec && len(programs) == 0 {
		p.Errors["expressions"] = "须提供至少 1 条技术公式"
		return p, nil
	}

	if prepareDailyOnline(ctx) {
		clock := clk.ForContext(ctx)
		end := latestSettledTDXDay(clock)
		signalEnd := strings.TrimSpace(in.EndDate)
		start := strings.TrimSpace(in.StartDate)
		if signalEnd == "" || end != "" && signalEnd > end {
			signalEnd = end
		}
		last := signalEnd
		available := countTradingWindow(clock, signalEnd, end, 0)
		if trading, _ := clock.IsTradingDay(signalEnd); trading {
			available--
		}
		if steps := min(slices.Max(horizons)+1, available); steps > 0 {
			if horizon, err := clock.AddTradingDays(signalEnd, steps); err == nil {
				last = horizon
			}
		}
		required := 1
		for _, program := range programs {
			required = max(required, program.RequiredBars())
		}
		lookback := in.LookbackDays
		if lookback <= 0 {
			lookback = max(120, required+60)
		}
		lookback = max(lookback, required+5)
		if n := countTradingWindow(clock, start, last, required-1); n > 0 {
			lookback = n
		} else if extra := countTradingWindow(clock, signalEnd, last, 0); extra > 1 {
			lookback += extra - 1
		}
		var ready bool
		ctx, ready = prepareDailyWindow(ctx, &p, clock, last, lookback, nil,
			[]string{"screen", "study", "--from", start, "--to", in.EndDate, "--spec-json", normalizedScreenSpecArg(spec)})
		if !ready {
			return p, nil
		}
	}
	ctx = resolve.WithOffline(ctx)
	if board != "" || spec.Scope.Kind != "codes" && len(spec.Scope.Codes) > 0 {
		compiledFilter := matchStock
		matchStock = func(code string) bool {
			return (board == "" || scanStockBoard(code) == board) &&
				(len(spec.Scope.Codes) == 0 || slices.Contains(spec.Scope.Codes, code)) &&
				(compiledFilter == nil || compiledFilter(code))
		}
	}
	opts := screener.StudyOptions{
		StartDate:    in.StartDate,
		EndDate:      in.EndDate,
		CooldownDays: cooldown,
		Horizons:     horizons,
		ExcludeST:    spec.ExcludeST,
		MaxHits:      maxHits,
		MatchStock:   matchStock,
	}
	usesShareCap := false
	for _, prog := range programs {
		if prog.UsesShareCapital() {
			usesShareCap = true
			stored, _ := sources.TDXStoredDates(ctx, "", 0)
			opts.ShareCapital, _ = sources.ShareCapitalSeries(ctx, stored)
			if len(opts.ShareCapital) == 0 {
				opts.ShareCapital = screenerArchivedShareCapital(ctx, stored)
			}
			break
		}
	}
	study, err := screener.StudyHistory(ctx, clk, programs, opts, in.LookbackDays)
	if err != nil {
		p.Errors["study"] = err.Error()
		return p, nil
	}

	gaps := []string{}
	if study.CalendarFallback {
		gaps = append(gaps, "本地无交易日历缓存，交易日轴按已归档通达信日线日期推导")
	}
	if len(study.MissingDates) > 0 {
		gaps = append(gaps, fmt.Sprintf("缺失 %d 个交易日盘后包：%s", len(study.MissingDates), strings.Join(study.MissingDates, ",")))
	}
	if study.WarmupWarning != "" {
		gaps = append(gaps, study.WarmupWarning)
	}
	if study.UnknownPairs > 0 {
		if usesShareCap {
			msg := fmt.Sprintf("有 %d 个标的日因缺少历史股本或同日市值档案无法判定换手/市值条件", study.UnknownPairs)
			gaps = append(gaps, msg)
			p.Errors["share_capital"] = msg
		} else {
			gaps = append(gaps, fmt.Sprintf("有 %d 个标的日因历史样本不足无法判定", study.UnknownPairs))
		}
	}

	if study.PendingCount > 0 {
		gaps = append(gaps, fmt.Sprintf("%d 条信号缺少 T+1 入场行情，等待验证", study.PendingCount))
	}

	p.Provider = text("tdx-daily-package")
	if study.EndDate != "" {
		p.AsOf = normalizedTime(postCloseAsOf(study.EndDate), study.EndDate)
	}

	if study.EvaluatedPairs == 0 && study.UnknownPairs > 0 {
		p.Status = contract.StatusUnavailable
		p.Data = nil
		if len(p.Errors) == 0 {
			p.Errors["coverage"] = strings.Join(gaps, "；")
		}
		return p, nil
	}

	status := contract.StatusOK
	switch {
	case len(gaps) > 0:
		status = contract.StatusPartial
	case study.RawSignals == 0:
		status = contract.StatusEmpty
	}

	p.Status = status
	p.Data = &Result{
		CurrentState: map[string]any{
			"start_date":       study.StartDate,
			"end_date":         study.EndDate,
			"trading_days":     study.TradingDays,
			"universe_count":   study.UniverseCount,
			"evaluated_pairs":  study.EvaluatedPairs,
			"unknown_pairs":    study.UnknownPairs,
			"raw_signals":      study.RawSignals,
			"dedup_signals":    study.DedupSignals,
			"tradable_signals": study.TradableSignals,
			"untradable_count": study.UntradableCount,
			"pending_count":    study.PendingCount,
			"horizons":         study.Horizons,
		},
		Process: map[string]any{
			"by_year":        study.ByYear,
			"by_signal_date": study.BySignalDate,
		},
		Evidence: map[string]any{
			"point_in_time_qfq": study.PointInTimeQFQ,
			"entry_benchmark":   study.EntryBenchmark,
			"hits_truncated":    study.HitsTruncated,
			"hits":              study.Hits,
		},
		Gaps: gaps,
	}
	return p, nil
}

// DynamicBoards 只读读取单文件 dynamic-boards.json，返回动态板块规范、当前已确认成员与入池/出池事件。
func DynamicBoards(_ context.Context, in DynamicBoardsInput) (Packet, error) {
	boardID := strings.TrimSpace(in.BoardID)
	eventsLimit := in.EventsLimit
	if eventsLimit <= 0 {
		eventsLimit = 30
	}
	if eventsLimit > 200 {
		eventsLimit = 200
	}
	path := strings.TrimSpace(in.BoardsFile)

	p := Packet{
		Layer:      "frozen",
		Projection: "dynamic_boards",
		Status:     contract.StatusUnavailable,
		Errors:     map[string]string{},
		Params: map[string]any{
			"board_id":     boardID,
			"events_limit": eventsLimit,
		},
		Note: text("只读查询 dynamic-boards.json 中的动态板块配置、当前已确认在池成员与最近入池/出池事件。"),
	}

	if path == "" {
		p.Errors["boards_file"] = "独立资料目录无动态板块档案。CLI 可传 --boards-file 查询，或用 data import 显式导入"
		return p, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			p.Provider = text("dynamic-boards-store")
			p.Status = contract.StatusEmpty
			p.Data = &Result{
				CurrentState: map[string]any{"boards": []any{}, "board_count": 0},
				Process:      map[string]any{"recent_events": []any{}},
				Evidence:     map[string]any{"file": path},
				Gaps:         []string{"尚未创建动态板块配置文件"},
			}
			return p, nil
		}
		p.Errors["boards_file"] = err.Error()
		return p, nil
	}

	var doc screener.DynamicBoardsDocument[json.RawMessage]
	if err := json.Unmarshal(raw, &doc); err != nil {
		p.Errors["boards_file"] = "解析 dynamic-boards.json 失败：" + err.Error()
		return p, nil
	}

	items := make([]map[string]any, 0, len(doc.Boards))
	events := make([]screener.DynamicBoardEvent, 0)
	gaps := []string{}
	latestAt := ""

	for _, board := range doc.Boards {
		if boardID != "" && board.ID != boardID {
			continue
		}
		entry := map[string]any{"spec": board}
		if rawState, ok := doc.States[board.ID]; ok {
			var state *screener.DynamicBoardState
			err := json.Unmarshal(rawState, &state)
			if err != nil || state == nil {
				detail := "板块状态为 null"
				if err != nil {
					detail = err.Error()
				}
				p.Errors["board_state:"+board.ID] = detail
				gap := fmt.Sprintf("动态板块 %s 的状态无法读取：%s", board.ID, detail)
				gaps = append(gaps, gap)
				p.Issues = append(p.Issues, contract.Issue{
					Code: "dynamic_board_state_invalid", Severity: contract.SeverityError, Detail: gap,
				})
				continue
			}
			entry["state"] = map[string]any{
				"last_target_date":  state.LastTargetDate,
				"last_eval_at":      state.LastEvalAt,
				"last_data_status":  state.LastDataStatus,
				"last_settled_date": state.LastSettledDate,
				"member_count":      len(state.Members),
				"members":           state.Members,
			}
			if state.LastEvalAt > latestAt {
				latestAt = state.LastEvalAt
			}
			events = append(events, state.RecentEvents...)
		}
		items = append(items, entry)
	}

	sort.SliceStable(events, func(i, j int) bool {
		return events[i].At > events[j].At
	})
	if len(events) > eventsLimit {
		events = events[:eventsLimit]
	}

	p.Provider = text("dynamic-boards-store")
	status := contract.StatusOK
	switch {
	case len(gaps) > 0 && len(items) == 0:
		// C06 requires a null data payload for unavailable packets.
		return p, nil
	case len(gaps) > 0:
		status = contract.StatusPartial
	case len(items) == 0:
		status = contract.StatusEmpty
	}
	if latestAt != "" {
		p.AsOf = normalizedTime(latestAt, "")
	}
	p.Status = status
	p.Data = &Result{
		CurrentState: map[string]any{
			"board_count": len(items),
			"boards":      items,
		},
		Process: map[string]any{
			"event_count":   len(events),
			"recent_events": events,
		},
		Evidence: map[string]any{
			"file": path,
		},
		Gaps: gaps,
	}
	return p, nil
}

func postCloseAsOf(day string) string {
	closeMin := market.TradingSessionBounds().Close
	return fmt.Sprintf("%s %02d:%02d:00", day, closeMin/60, closeMin%60)
}

func snapshotTradeDateOf(asOf string) string {
	if d := market.SnapshotTradeDate(asOf); d != "" {
		return d
	}
	s := strings.TrimSpace(asOf)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return ""
}

// ScreenerCatalogInput 选股器字段目录与中文形态积木查询入参（纯只读元数据，零外网调用）。
type ScreenerCatalogInput struct {
	Domain     string `json:"domain,omitempty" jsonschema:"Optional domain filter: quote_valuation, financials, capital_chips, technical_pattern, sentiment_pool, basic_events"`
	ReadyOnly  bool   `json:"ready_only,omitempty" jsonschema:"Only return ready (Batch 1 implemented) fields; default false includes Batch 2 planned slots"`
	WithBlocks *bool  `json:"with_blocks,omitempty" jsonschema:"Include parameterized Chinese pattern blocks (default true)"`
}

// ScreenerCatalog 返回与桌面端同源的 6 大域字段注册表、40 个参数化中文形态积木、25 个内置指标术语词典与自定义指标，供 AI 精准拼装公式与筛选规则。
func ScreenerCatalog(_ context.Context, in ScreenerCatalogInput) (Packet, error) {
	domain := strings.TrimSpace(in.Domain)
	all := screener.Catalog()
	if in.ReadyOnly {
		all = screener.ReadyCatalog()
	}
	fields := make([]screener.FieldDef, 0, len(all))
	domainCounts := map[string]int{}
	readyCount := 0
	for _, f := range all {
		if domain != "" && f.Domain != domain {
			continue
		}
		fields = append(fields, f)
		domainCounts[f.Domain]++
		if f.Status == screener.FieldStatusReady {
			readyCount++
		}
	}
	includeBlocks := in.WithBlocks == nil || *in.WithBlocks
	var blocks []screener.PatternBlock
	if includeBlocks {
		blocks = screener.Blocks()
	}
	glossary := screener.IndicatorGlossary()
	customs, _ := loadCustomIndicatorsReadOnly("")
	return Packet{
		Layer:      "frozen",
		Projection: "screener_catalog",
		Status:     contract.StatusOK,
		Provider:   text("screener-catalog"),
		Errors:     map[string]string{},
		Params: map[string]any{
			"domain":      domain,
			"ready_only":  in.ReadyOnly,
			"with_blocks": includeBlocks,
		},
		Note: text("与桌面端共用同一份 6 大域字段注册表、40 个中文形态积木、25 个超级图表指标术语词典与自定义指标清单；历史回放仅支持 historyMode=point_in_time 的字段。"),
		Data: &Result{
			CurrentState: map[string]any{
				"total_fields":            len(fields),
				"ready_fields":            readyCount,
				"domain_counts":           domainCounts,
				"fields":                  fields,
				"indicator_glossary_cnt":  len(glossary),
				"indicator_glossary":      glossary,
				"custom_indicators_count": len(customs),
				"custom_indicators":       customs,
			},
			Process: map[string]any{
				"block_count": len(blocks),
				"blocks":      blocks,
			},
			Evidence: map[string]any{
				"source": "backend/screener",
			},
			Gaps: []string{},
		},
	}, nil
}

// ScreenerIndicatorsInput 只读查询内置 25 项指标术语词典与本地已保存自定义指标的入参。
type ScreenerIndicatorsInput struct {
	IndicatorID    string `json:"indicator_id,omitempty" jsonschema:"Optional built-in or custom indicator ID filter"`
	IndicatorsFile string `json:"-"`
}

var customIndicatorsPathOverride string

func loadCustomIndicatorsReadOnly(path string) ([]screener.CustomIndicatorSpec, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		if customIndicatorsPathOverride == "" {
			// 自定义指标是观澜桌面的用户资料：没有显式给文件时只返回内置词典，不猜观澜数据目录。
			return []screener.CustomIndicatorSpec{}, nil
		}
		target = customIndicatorsPathOverride
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			return []screener.CustomIndicatorSpec{}, nil
		}
		return nil, err
	}
	var doc struct {
		Version    int                            `json:"version"`
		Indicators []screener.CustomIndicatorSpec `json:"indicators"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Indicators == nil {
		return []screener.CustomIndicatorSpec{}, nil
	}
	return doc.Indicators, nil
}

// ScreenerIndicators 只读返回超级图表 25 个内置指标术语词典与本地 custom-indicators.json 中的自定义指标。
func ScreenerIndicators(_ context.Context, in ScreenerIndicatorsInput) (Packet, error) {
	filterID := strings.TrimSpace(in.IndicatorID)
	glossary := screener.IndicatorGlossary()
	customs, err := loadCustomIndicatorsReadOnly(in.IndicatorsFile)
	errs := map[string]string{}
	if err != nil {
		errs["indicators_file"] = "解析 custom-indicators.json 失败：" + err.Error()
		customs = []screener.CustomIndicatorSpec{}
	}
	if filterID != "" {
		filteredGlossary := make([]screener.IndicatorGlossaryEntry, 0, 1)
		for _, g := range glossary {
			if strings.EqualFold(g.ID, filterID) || strings.EqualFold(g.Abbr, filterID) {
				filteredGlossary = append(filteredGlossary, g)
			}
		}
		filteredCustoms := make([]screener.CustomIndicatorSpec, 0, 1)
		for _, c := range customs {
			if strings.EqualFold(c.ID, filterID) || strings.EqualFold(c.Abbr, filterID) {
				filteredCustoms = append(filteredCustoms, c)
			}
		}
		glossary = filteredGlossary
		customs = filteredCustoms
	}
	return Packet{
		Layer:      "frozen",
		Projection: "screener_indicators",
		Status:     contract.StatusOK,
		Provider:   text("screener-indicators"),
		Errors:     errs,
		Params: map[string]any{
			"indicator_id": filterID,
		},
		Note: text("只读返回超级图表 25 项内置指标术语词典（含公式口径、图例说明与防误读红线）及桌面端 custom-indicators.json 自定义指标定义。"),
		Data: &Result{
			CurrentState: map[string]any{
				"builtin_count":     len(glossary),
				"builtin_glossary":  glossary,
				"custom_count":      len(customs),
				"custom_indicators": customs,
			},
			Evidence: map[string]any{
				"source": "backend/screener + custom-indicators.json",
			},
			Gaps: []string{},
		},
	}, nil
}
