package capability

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

type MarketInput struct {
	View    string `json:"view,omitempty" jsonschema:"state for breadth and index quotes, process for intraday indices and turnover, full for both (default), positions for 250-day historical percentiles and prev-day comparisons, history for breadth, ladder, broad-index returns and archived daily price/amount distributions, or background for one-shot review background (5-index 60d trend skeleton + breadth/turnover + 250d positions + recent history)"`
	Days    int    `json:"days,omitempty" jsonschema:"Number of recent trading days for history (default 20, max 30) or background view (default 15, max 30)"`
	EndDate string `json:"end_date,omitempty" jsonschema:"Optional inclusive cutoff date YYYY-MM-DD for history or background view; prevents leaking today's figures when writing pre-result expectations"`
}

// MarketState projects the same overview and trends the workbench uses, using s for local archive lookups.
func (s AnomalySource) MarketState(ctx context.Context, in MarketInput) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	switch strings.ToLower(strings.TrimSpace(in.View)) {
	case "background":
		return s.marketBackgroundPacket(ctx, in.EndDate, in.Days), nil
	case "positions":
		return marketPositionsPacket(ctx, in.EndDate, s.HistoryDB), nil
	}
	return MarketState(ctx, in)
}

// MarketState projects the same overview and trends the workbench uses.
func MarketState(ctx context.Context, in MarketInput) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	view := strings.ToLower(strings.TrimSpace(in.View))
	if view == "background" {
		return (AnomalySource{}).marketBackgroundPacket(ctx, in.EndDate, in.Days), nil
	}
	if view == "positions" {
		return marketPositionsPacket(ctx, in.EndDate, ""), nil
	}
	if view == "history" {
		return marketHistoryPacket(ctx, in.EndDate, in.Days), nil
	}
	trendForView := func() market.MarketTrend {
		if resolve.Offline(ctx) {
			return storedMarketTrend(ctx, market.TrendIndexCodes())
		}
		return minute.MarketTrend(ctx)
	}
	if view == "" || view == "full" {
		// full 视图同时需要 state 与 process：先并行拉 quotes 与 MarketTrend，再用同一份 trend.Amount 填概览成交额，避免重复算两市成交额。
		var trend market.MarketTrend
		var trendReady chan struct{}
		trendReady = make(chan struct{})
		trendFn := func() market.MarketTrend {
			defer close(trendReady)
			trend = trendForView()
			return trend
		}
		overviewFn := func() market.MarketOverview {
			ov := market.OverviewFrom(quotes.Get(ctx))
			<-trendReady
			minute.FillOverviewAmountFromTrend(trend, &ov)
			return ov
		}
		return readMarketState(ctx, in, overviewFn, trendFn)
	}
	overview := func() market.MarketOverview {
		ov := market.OverviewFrom(quotes.Get(ctx))
		if resolve.Offline(ctx) {
			minute.FillOverviewAmountFromTrend(storedMarketTrend(ctx, nil), &ov)
		} else {
			minute.FillOverviewAmount(ctx, &ov)
		}
		return ov
	}
	return readMarketState(ctx, in, overview, trendForView)
}

func readMarketState(ctx context.Context, in MarketInput, overviewFn func() market.MarketOverview, trendFn func() market.MarketTrend) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	view := strings.ToLower(strings.TrimSpace(in.View))
	state, process := view != "process", view != "state"
	switch view {
	case "", "full", "state", "process":
	default:
		return Packet{
			Layer: "live", Projection: "market_state", Params: map[string]any{"view": view},
			Status: "unavailable", Errors: map[string]string{"view": "view 须为 state、process、full、positions、history 或 background"},
			Note: text("未读取行情，视图参数无效。"),
		}, nil
	}
	var overviewCh chan market.MarketOverview
	var trendCh chan market.MarketTrend
	// The shared fetches can still complete and populate the cache for other consumers.
	if state {
		ch := make(chan market.MarketOverview, 1)
		overviewCh = ch
		go func() { ch <- overviewFn() }()
	}
	if process {
		ch := make(chan market.MarketTrend, 1)
		trendCh = ch
		go func() { ch <- trendFn() }()
	}

	var overview market.MarketOverview
	var trend market.MarketTrend
	for overviewCh != nil || trendCh != nil {
		select {
		case <-ctx.Done():
			return Packet{}, ctx.Err()
		case overview = <-overviewCh:
			overviewCh = nil
		case trend = <-trendCh:
			trendCh = nil
		}
	}
	return marketStatePacket(overview, trend, view), nil
}

type marketCurrent struct {
	Overview       *market.MarketOverview    `json:"overview"`
	Indices        []market.MarketIndexQuote `json:"indices"`
	AmountSH       *float64                  `json:"amount_sh"`
	AmountSZ       *float64                  `json:"amount_sz"`
	AmountTotal    *float64                  `json:"amount_total"`
	AmountAsOf     *string                   `json:"amount_as_of,omitempty"`
	AmountProvider *string                   `json:"amount_provider,omitempty"`
	AmountScope    string                    `json:"amount_scope"`
}

const (
	amountScopeSHSZ = "sh_sz_index_total"
	amountScopeAllA = "all_a_stocks_incl_bj"
)

type marketProcess struct {
	Indices []market.IndexTrend  `json:"indices"`
	Amount  *marketAmountProcess `json:"amount"`
}

type marketAmountProcess struct {
	AmountScope     string               `json:"amount_scope"`
	Today           []market.AmountPoint `json:"today"`
	Prev            []market.AmountPoint `json:"prev"`
	TodayTotal      float64              `json:"today_total"`
	TodaySH         float64              `json:"today_sh"`
	TodaySZ         float64              `json:"today_sz"`
	PrevTotal       *float64             `json:"prev_total"`
	PrevAtNow       *float64             `json:"prev_at_now"`
	DiffPct         *float64             `json:"diff_pct"`
	TodayDate       string               `json:"today_date"`
	PrevDate        *string              `json:"prev_date"`
	LastTime        string               `json:"last_time"`
	Provider        *string              `json:"provider"`
	TodayIncomplete *string              `json:"today_incomplete,omitempty"`
}

func projectMarketAmount(amount market.AmountTrend) *marketAmountProcess {
	p := &marketAmountProcess{
		AmountScope: amountScopeSHSZ,
		Today:       amount.Today, Prev: []market.AmountPoint{}, TodayTotal: amount.TodayTotal,
		TodaySH: amount.TodaySH, TodaySZ: amount.TodaySZ, TodayDate: amount.TodayDate,
		LastTime: amount.LastTime, Provider: text(amount.Provider), TodayIncomplete: text(amount.TodayIncomplete),
	}
	if len(amount.Prev) > 0 {
		p.Prev, p.PrevDate = amount.Prev, text(amount.PrevDate)
		p.PrevTotal, p.PrevAtNow = &amount.PrevTotal, &amount.PrevAtNow
		if amount.PrevAtNow > 0 && amount.TodayTotal > 0 {
			p.DiffPct = &amount.DiffPct
		}
	}
	return p
}

func marketStatePacket(overview market.MarketOverview, trend market.MarketTrend, view string) Packet {
	stateRequested, processRequested := view != "process", view != "state"
	p := Packet{
		Layer: "live", Projection: "market_state", Params: map[string]any{}, Status: "unavailable",
		Errors: map[string]string{}, Units: map[string]string{
			"amount": contract.UnitYuan, "amount_sh": contract.UnitYuan, "amount_sz": contract.UnitYuan, "amount_total": contract.UnitYuan,
			"cum": contract.UnitYuan, "today_total": contract.UnitYuan, "today_sh": contract.UnitYuan, "today_sz": contract.UnitYuan,
			"prev_total": contract.UnitYuan, "prev_at_now": contract.UnitYuan, "change_pct": contract.UnitPercent, "diff_pct": contract.UnitPercent,
			"sample": contract.UnitHouse, "universe": contract.UnitHouse, "quoted": contract.UnitHouse, "unknown": contract.UnitHouse,
			"up": contract.UnitHouse, "down": contract.UnitHouse, "flat": contract.UnitHouse, "suspended": contract.UnitHouse,
			"limit_up": contract.UnitHouse, "limit_down": contract.UnitHouse, "median": contract.UnitPercent, "count": contract.UnitHouse,
		},
	}
	if view != "" {
		p.Params["view"] = view
	}
	if overview.Error != "" {
		p.Errors["overview"] = overview.Error
	}
	if overview.IndexErr != "" {
		p.Errors["index_quotes"] = overview.IndexErr
	}
	if trend.Error != "" {
		p.Errors["trend"] = trend.Error
	}
	if trend.RetryError != "" && trend.RetryError != trend.Error {
		p.Errors["trend_retry"] = trend.RetryError
	}
	gaps := []string{}
	// state 只取概览；full 同时展示分时，以包里同一份分时累计为准。
	current := marketCurrent{
		Indices: overview.Indices, AmountSH: overview.AmountSH, AmountSZ: overview.AmountSZ,
		AmountTotal: overview.AmountTotal, AmountAsOf: normalizedTime(overview.AmountAsOf, ""),
		AmountProvider: text(overview.AmountProvider),
		AmountScope:    amountScopeSHSZ,
	}
	if sh, sz, total, asOf := market.TwoMarketAmounts(trend.Amount); total != nil {
		current.AmountSH, current.AmountSZ, current.AmountTotal = sh, sz, total
		current.AmountAsOf, current.AmountProvider = normalizedTime(asOf, ""), text(trend.Amount.Provider)
	}
	process := marketProcess{Indices: trend.Indices}
	if current.Indices == nil {
		current.Indices = []market.MarketIndexQuote{}
	}
	if process.Indices == nil {
		process.Indices = []market.IndexTrend{}
	}

	overviewStatus, quoteStatus, trendStatus := "ok", "ok", "ok"
	breadthAsOf := normalizedTime(overview.AsOf, "")
	breadthFetched := normalizedTime(overview.FetchedAt, "")
	quoteFetched := normalizedTime(overview.IndexFetchedAt, "")
	trendAsOf := normalizedTime(trend.AsOf, "")
	trendFetched := normalizedTime(trend.FetchedAt, "")
	quoteDays := map[string]bool{}
	var latestQuote string
	for _, index := range current.Indices {
		if at := normalizedTime(index.AsOf, ""); at != nil {
			quoteDays[(*at)[:10]] = true
			if *at > latestQuote {
				latestQuote = *at
			}
		} else {
			quoteDays[""] = true
		}
	}
	trendDays := map[string]bool{}
	for _, index := range process.Indices {
		if validDay(index.Date) {
			trendDays[index.Date] = true
		} else {
			trendDays[""] = true
		}
	}
	if len(trend.Amount.Today) > 0 {
		process.Amount = projectMarketAmount(trend.Amount)
		if validDay(trend.Amount.TodayDate) {
			trendDays[trend.Amount.TodayDate] = true
		} else {
			trendDays[""] = true
		}
	}
	if !stateRequested {
		overviewStatus = "not_requested"
	} else if overview.Quoted == 0 {
		overviewStatus = "unavailable"
		gaps = append(gaps, "全市场快照未取得")
	} else {
		// Indices and turnover are described separately because their clocks can differ.
		breadth := overview
		breadth.Indices = nil
		breadth.AmountSH, breadth.AmountSZ, breadth.AmountTotal = nil, nil, nil
		breadth.AmountAsOf, breadth.AmountProvider = "", ""
		current.Overview = &breadth
		overviewRealErr := strings.TrimSpace(overview.Error) != "" && strings.TrimSpace(overview.Error) != market.SeededUniverseNote
		switch {
		case overview.Stale:
			overviewStatus = "stale"
		case overviewRealErr || overview.Unknown > 0 || overview.Sample == 0 || breadthAsOf == nil:
			overviewStatus = "partial"
		}
		if overview.Unknown > 0 || overviewRealErr {
			gaps = append(gaps, "全市场证券覆盖有缺口")
		}
		if breadthAsOf == nil {
			gaps = append(gaps, "全市场快照行情时点未知")
		}
		if overview.Sample == 0 {
			gaps = append(gaps, "没有可参与涨跌分布的报价样本")
		}
	}
	if !stateRequested {
		quoteStatus = "not_requested"
	} else if len(current.Indices) == 0 {
		quoteStatus = "unavailable"
		gaps = append(gaps, "五指数报价未取得")
	} else if len(current.Indices) < 5 || overview.IndexErr != "" || len(quoteDays) != 1 || quoteDays[""] {
		quoteStatus = "partial"
		gaps = append(gaps, "五指数报价存在缺项或时点不齐")
	}
	if !processRequested {
		trendStatus = "not_requested"
	} else if len(process.Indices) == 0 && process.Amount == nil {
		trendStatus = "unavailable"
		gaps = append(gaps, "分时过程未取得")
	} else if trend.Error != "" || len(process.Indices) < 5 || process.Amount == nil || len(trendDays) != 1 || trendDays[""] || trendAsOf == nil {
		trendStatus = "partial"
		gaps = append(gaps, "分时指数或两市量能存在缺项")
	}
	days := map[string]bool{}
	if breadthAsOf != nil {
		days[(*breadthAsOf)[:10]] = true
	}
	if current.AmountAsOf != nil {
		days[(*current.AmountAsOf)[:10]] = true
	}
	for day := range quoteDays {
		if day != "" {
			days[day] = true
		}
	}
	for day := range trendDays {
		if day != "" {
			days[day] = true
		}
	}
	if len(days) > 1 {
		gaps = append(gaps, "各来源交易日不同，保留各自时点")
	}
	if len(days) == 1 {
		for day := range days {
			p.AsOf = text(day)
		}
	}
	// A packet with independent source clocks has no single collection time.
	switch {
	case !stateRequested:
		p.FetchedAt = trendFetched
	case breadthFetched != nil && quoteFetched != nil && *breadthFetched == *quoteFetched:
		if !processRequested || (trendFetched != nil && *breadthFetched == *trendFetched) {
			p.FetchedAt = breadthFetched
		}
	}
	names := []string{overview.Provider, trend.Provider}
	if current.AmountProvider != nil {
		names = append(names, *current.AmountProvider)
	}
	var providers []string
	for _, label := range names {
		for _, name := range strings.Split(label, "、") {
			if name != "" && !slices.Contains(providers, name) {
				providers = append(providers, name)
			}
		}
	}
	p.Provider = text(strings.Join(providers, " + "))
	if p.Provider == nil && len(current.Indices) > 0 {
		p.Provider = text("market index quotes")
	}
	p.Note = text("快照、指数报价和分时各自保留来源时点。")
	if p.Provider == nil {
		p.Note = text("可用行情来源未确认，详见各路错误。")
	}
	switch {
	case current.Overview == nil && len(current.Indices) == 0 && current.AmountTotal == nil && len(process.Indices) == 0 && process.Amount == nil:
		return p
	case overview.Stale:
		p.Status = "stale"
	case (stateRequested && (overviewStatus != "ok" || quoteStatus != "ok")) ||
		(processRequested && trendStatus != "ok") || len(days) > 1:
		p.Status = "partial"
	default:
		p.Status = "ok"
	}
	p.Data = &Result{
		CurrentState: current, Process: process, Gaps: gaps,
		Evidence: map[string]any{
			"overview":     map[string]any{"status": overviewStatus, "provider": text(overview.Provider), "as_of": breadthAsOf, "fetched_at": breadthFetched},
			"index_quotes": map[string]any{"status": quoteStatus, "as_of": text(latestQuote), "fetched_at": quoteFetched},
			"trend":        map[string]any{"status": trendStatus, "provider": text(trend.Provider), "as_of": trendAsOf, "fetched_at": trendFetched},
		},
	}
	if !stateRequested {
		p.Data.CurrentState = nil
	}
	if !processRequested {
		p.Data.Process = nil
	}
	return p
}

func normalizeMarketEndDate(ctx context.Context, raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	day := normYMD10(trimmed)
	if !validDay(day) {
		return "", "end_date 须为有效上海日期 YYYY-MM-DD"
	}
	today := resolve.SystemClock().ForContext(ctx).Today()
	if today != "" && day > today {
		return "", "end_date 不能晚于上海今日 " + today
	}
	return day, ""
}

// positionsNow 是 positions 视图的基准时刻；单测换成固定时刻。
var positionsNow = func(ctx context.Context) time.Time { return resolve.SystemClock().ForContext(ctx).Now() }

// marketPositionsPacket 复用桌面「短线情绪 / 涨跌分布 / 大盘温度」同源的 250 日分位与昨同期对照（人机同源）。
// historyDB 是本机 stock.db（只读打开，取昨同刻盘中留存）；为空或打不开时同期基准写明缺口，其余指标照常给出。
func marketPositionsPacket(ctx context.Context, rawEndDate, historyDB string) Packet {
	endDay, errMsg := normalizeMarketEndDate(ctx, rawEndDate)
	if errMsg != "" {
		return Packet{
			Layer: "live", Projection: "market_state", Params: map[string]any{"view": "positions", "end_date": strings.TrimSpace(rawEndDate)},
			Status: contract.StatusUnavailable, Errors: map[string]string{"end_date": errMsg},
			Note: text("未读取 positions，截止日期参数无效。"),
		}
	}
	if endDay != "" {
		today := resolve.SystemClock().ForContext(ctx).Today()
		if today != "" && endDay < today {
			return Packet{
				Layer: "live", Projection: "market_state", Params: map[string]any{"view": "positions", "end_date": endDay},
				Status: contract.StatusUnavailable,
				Errors: map[string]string{"end_date": "positions 视图依赖当日实时快照与盘中留存，不支持历史截止日期；回看历史背景请改用 --view history --end-date 或 --view background --end-date"},
				Note:   text("为防止把今天的数据冒充历史截止日，positions 视图不接受早于今天的 end_date。"),
			}
		}
	}
	var sampleDB *gorm.DB // 打不开时为 nil：各指标的同期基准写明「本机盘中留存库未打开」
	if historyDB != "" {
		if dao, closeDB, err := OpenHistoryReadOnly(historyDB); err == nil {
			defer closeDB()
			sampleDB = dao
		}
	}
	if prepareDailyOnline(ctx) {
		ctx = resolve.WithPreparation(ctx)
	}
	base := getPrevMetricsPacket(ctx, positionsNow(ctx), "", sampleDB)
	asOfRaw, tradeDate, prevDate, phase, metrics, units, errs := base.AsOf, base.TradeDate, base.PrevDate, base.Phase, base.Metrics, base.Units, base.Errors
	if errs == nil {
		errs = map[string]string{}
	}
	gaps := []string{}
	for _, metric := range metrics {
		samples := 0
		if metric.Position != nil {
			samples = metric.Position.Samples
		}
		if samples < PositionWindow {
			gaps = append(gaps, fmt.Sprintf("%s %d/%d 个分位样本", metric.ID, samples, PositionWindow))
		} else if metric.Value == nil {
			gaps = append(gaps, fmt.Sprintf("%s 缺当前值：%s", metric.ID, metric.ValueReason))
		}
	}
	status := contract.StatusOK
	if metrics == nil {
		status = contract.StatusUnavailable
	} else if len(errs) > 0 || len(gaps) > 0 {
		status = contract.StatusPartial
	}
	params := map[string]any{"view": "positions"}
	if endDay != "" {
		params["end_date"] = endDay
	}
	return Packet{
		Layer:      "live",
		Provider:   text("桌面同源 PrevMetrics + 250日分位归档"),
		Projection: "market_state",
		Params:     params,
		AsOf:       normalizedTime(tradeDate, asOfRaw),
		Status:     status,
		Errors:     errs,
		Units:      units,
		Note:       text("与桌面端「大盘温度 / 涨跌分布 / 短线情绪」完全同源的今日值、昨同期基准与 250 日历史分位。"),
		Data: &Result{
			CurrentState: map[string]any{
				"trade_date":   tradeDate,
				"prev_date":    prevDate,
				"phase":        phase,
				"metrics":      metrics,
				"amount_scope": amountScopeSHSZ,
			},
			Gaps: gaps,
		},
	}
}

type marketHistoryRow struct {
	TDX        *marketDailyObservations `json:"tdx_observations,omitempty"`
	StylePct   map[string]float64       `json:"style_pct"`
	Date       string                   `json:"date"`
	Up         *int                     `json:"up,omitempty"`
	Down       *int                     `json:"down,omitempty"`
	Flat       *int                     `json:"flat,omitempty"`
	UpRatioPct *float64                 `json:"up_ratio_pct,omitempty"`
	AmountYi   *float64                 `json:"amount_yi,omitempty"`
	ZTCount    *int                     `json:"zt_count,omitempty"`
	MaxBoard   *int                     `json:"max_board,omitempty"`
	LianBan    *int                     `json:"lian_ban,omitempty"`
}

var styleIndices = [...]struct{ name, code string }{
	{"sz50", "sh000016"}, {"hs300", "sh000300"}, {"zz500", "sh000905"}, {"zz1000", "sh000852"},
}

func addMarketHistoryStyle(ctx context.Context, rows map[string]*marketHistoryRow, dates []string) (map[string]float64, []string) {
	summary := map[string]float64{}
	gaps := []string{}
	if len(dates) == 0 {
		return summary, gaps
	}
	local := resolve.WithOffline(ctx)
	archived := make(map[string][]market.TDXDailyRow, len(dates))
	legacy := make(map[string][]market.TDXDailyRow)
	for _, day := range dates {
		cache := sources.TDXCache(ctx)
		idxRows, err := sources.ReadTDXIndexDay(local, cache, day)
		if err != nil && resolve.Preparing(ctx) {
			idxRows, _ = sources.ReadTDXIndexDay(ctx, cache, day)
		}
		archived[day] = idxRows
		hasBroad := false
		for _, row := range idxRows {
			if row.Date == day && row.Market+row.Code == "sh000300" && row.Close > 0 {
				hasBroad = true
				break
			}
		}
		// Pre-split tdx.day/rows archives (<= 2026-11-30) carried the 4 sh000* style indices.
		if !hasBroad {
			legacy[day], _ = sources.TDXDay(local, day, true)
		}
	}
	var values [len(styleIndices)]map[string]float64
	var wg sync.WaitGroup
	for i, idx := range styleIndices {
		wg.Go(func() {
			stored := index.StoredDays(local, idx.code, dates)
			bars := make([]kline.Bar, 0, len(dates))
			for _, day := range dates {
				var close, prev float64
				for _, row := range archived[day] {
					if row.Date == day && row.Market+row.Code == idx.code && row.Close > 0 {
						close, prev = row.Close, row.PrevClose
						break
					}
				}
				if close <= 0 {
					if row, ok := stored[day]; ok && row.HasValue() {
						close, prev = row.Value.Close, row.Value.PrevClose
					}
				}
				if close <= 0 {
					for _, row := range legacy[day] {
						if row.Date == day && row.Market+row.Code == idx.code && row.Close > 0 {
							close, prev = row.Close, row.PrevClose
							break
						}
					}
				}
				if close > 0 {
					bars = append(bars, kline.Bar{Day: day, Close: strconv.FormatFloat(close, 'g', -1, 64), PreClose: strconv.FormatFloat(prev, 'g', -1, 64)})
				}
			}
			values[i] = marketStyleChanges(ctx, bars)
			if len(values[i]) < len(dates) && (!resolve.Offline(ctx) || sources.Cache().Store != nil) {
				// 指数多取一根推出窗口首日昨收（datasets/kline 内处理）。
				fetch := closedDailyBars
				if resolve.Offline(ctx) {
					fetch = storedIndexBars
				}
				for day, pct := range marketStyleChanges(ctx, fetch(ctx, idx.code, dates[len(dates)-1], len(dates)).Value.Bars) {
					if _, exists := values[i][day]; !exists {
						values[i][day] = pct
					}
				}
			}
		})
	}
	wg.Wait()
	for i, idx := range styleIndices {
		factor, covered := 1.0, 0
		for _, day := range dates {
			if pct, ok := values[i][day]; ok {
				rows[day].StylePct[idx.name] = pct
				factor *= 1 + pct/100
				covered++
			}
		}
		if covered == len(dates) {
			summary[idx.name] = (factor - 1) * 100
		} else {
			gaps = append(gaps, fmt.Sprintf("%s 日涨幅覆盖 %d/%d，窗口收益未知", idx.name, covered, len(dates)))
		}
	}
	large, largeOK := summary["hs300"]
	small, smallOK := summary["zz1000"]
	if largeOK && smallOK {
		summary["large_vs_small_spread_pct"] = large - small
	}
	return summary, gaps
}

func marketStyleChanges(ctx context.Context, bars []kline.Bar) map[string]float64 {
	out := map[string]float64{}
	clock := resolve.SystemClock().ForContext(ctx)
	prevDate := ""
	var prevClose float64
	for _, bar := range bars {
		day := normYMD10(bar.Day)
		close, valid := contract.Num(bar.Close)
		if !validDay(day) || !valid || close <= 0 {
			continue
		}
		if base, ok := contract.Num(bar.PreClose); ok && base > 0 {
			out[day] = (close/base - 1) * 100
		} else if prevClose > 0 {
			if prev, err := clock.PrevTradingDay(day); err == nil && prev == prevDate {
				out[day] = (close/prevClose - 1) * 100
			}
		}
		prevDate, prevClose = day, close
	}
	return out
}

// marketHistoryPacket 复用桌面宽度、连板天梯和指数日线，按日期对齐；支持可选截止日期 end_date 防止未来数据泄露。
func marketHistoryPacket(ctx context.Context, rawEndDate string, days int) Packet {
	if days <= 0 {
		days = 20
	}
	if days > 30 {
		days = 30
	}
	endDay, errMsg := normalizeMarketEndDate(ctx, rawEndDate)
	if errMsg != "" {
		return Packet{
			Layer: "frozen", Projection: "market_state",
			Params: map[string]any{"view": "history", "days": days, "end_date": strings.TrimSpace(rawEndDate)},
			Status: contract.StatusUnavailable, Errors: map[string]string{"end_date": errMsg},
			Note: text("未读取历史序列，截止日期参数无效。"),
		}
	}
	clock := resolve.SystemClock().ForContext(ctx)
	end := latestSettledTDXDay(clock)
	if endDay != "" && (end == "" || end > endDay) {
		end = endDay
	}
	expected, _ := clock.TradingDaysBack(end, days)
	if prepareDailyOnline(ctx) {
		ctx, _ = sources.PrepareTDXDates(resolve.WithPreparation(ctx), clock, expected, nil)
	}
	bh := breadth.History(ctx, endDay, days)
	ladderDays, ladderErrs := pools.LadderDaysEndingAt(ctx, end, min(days, 15))

	byDate := map[string]*marketHistoryRow{}
	ensure := func(d string) *marketHistoryRow {
		if r, ok := byDate[d]; ok {
			return r
		}
		r := &marketHistoryRow{Date: d, StylePct: map[string]float64{}}
		byDate[d] = r
		return r
	}
	for _, b := range bh.Days {
		d := normYMD10(b.Date)
		if d == "" || (endDay != "" && d > endDay) {
			continue
		}
		r := ensure(d)
		u, dn, fl := b.Up, b.Down, b.Flat
		r.Up, r.Down, r.Flat = &u, &dn, &fl
		if tot := b.Up + b.Down + b.Flat; tot > 0 {
			pct := float64(b.Up) * 100 / float64(tot)
			r.UpRatioPct = &pct
		}
		if b.AmountYuan != nil && *b.AmountYuan > 0 {
			yi := *b.AmountYuan / 1e8
			r.AmountYi = &yi
		}
	}
	for _, ld := range ladderDays {
		d := normYMD10(ld.Date)
		if d == "" || (endDay != "" && d > endDay) {
			continue
		}
		r := ensure(d)
		zt := ld.Total
		r.ZTCount = &zt
		maxB, lb := 0, 0
		for _, st := range ld.Steps {
			if st.Boards > maxB {
				maxB = st.Boards
			}
			if st.Boards >= 2 {
				lb += st.Count
			}
		}
		r.MaxBoard = &maxB
		r.LianBan = &lb
	}
	for _, day := range expected {
		ensure(day)
	}
	dates := slices.Sorted(maps.Keys(byDate))
	if endDay != "" {
		filtered := dates[:0]
		for _, d := range dates {
			if d <= endDay {
				filtered = append(filtered, d)
			}
		}
		dates = filtered
	}
	dates = dates[max(0, len(dates)-days):]
	styleSummary, styleGaps := addMarketHistoryStyle(ctx, byDate, dates)
	styleGaps = append(styleGaps, addMarketHistoryObservations(ctx, byDate, dates)...)
	rows := make([]marketHistoryRow, 0, len(dates))
	var latest string
	for _, d := range dates {
		row := byDate[d]
		if row.Up != nil || row.ZTCount != nil || row.TDX != nil || len(row.StylePct) > 0 {
			rows = append(rows, *row)
			latest = d
		}
	}
	errs := map[string]string{}
	if bh.Error != "" {
		errs["breadth_history"] = bh.Error
	}
	for k, v := range ladderErrs {
		errs["ladder_"+k] = v
	}
	status := contract.StatusOK
	if len(rows) == 0 {
		status = contract.StatusEmpty
	} else if len(errs) > 0 || len(styleGaps) > 0 {
		status = contract.StatusPartial
	}
	params := map[string]any{"view": "history", "days": days}
	if endDay != "" {
		params["end_date"] = endDay
	}
	return Packet{
		Layer:      "frozen",
		Provider:   text("桌面同源 BreadthHistory + LadderHistory + Index Daily K-line"),
		Projection: "market_state",
		Params:     params,
		AsOf:       normalizedTime(latest, ""),
		Status:     status,
		Errors:     errs,
		Units:      map[string]string{"amount_yi": "亿元（沪深京全 A 个股成交额合计，含北交、不含基金/ETF）", "style_pct": contract.UnitPercent, "style_summary": contract.UnitPercent, "large_vs_small_spread_pct": contract.UnitPercent},
		Note:       text("按交易日对齐涨跌宽度、沪深京全 A 个股成交额合计（amount_yi，含北交；与 state/full 的沪深两市指数成交额 amount_total 口径不同）、涨停/连板高度和宽基涨跌幅。窗口累计收益使用每日涨幅复利计算。tdx_observations 为本地 TDX 有效股票样本的独立统计，与四池口径分列；share 为0至1，pct 为百分数。MA20/60日使用有效个股日，除权按收盘/交易所昨收连乘；previous_drop7_mean_pct 为前交易日跌幅≥7%且非一字跌停样本的今日均涨幅。成交额比值分母不含当日，缺额或缺日保留 null；窗口覆盖不足不推断阶段。VWAP 为成交额除以成交股数，经价格范围校验；当日及前日比较分母分别为 vwap_samples、prev_vwap_samples，前日比较不跨缺日。amt10yi 为成交额至少 10 亿元的有效 VWAP 样本，prev_amt10yi 还要求今日有效收盘；对应占比以各自 count 为分母。top20_amount_yi 为当日有效成交额前 20 只股票的合计，单位亿元。"),
		Data: &Result{
			CurrentState: map[string]any{"series": rows, "style_summary": styleSummary, "amount_scope": amountScopeAllA},
			Process:      rows,
			Gaps:         styleGaps,
		},
	}
}
