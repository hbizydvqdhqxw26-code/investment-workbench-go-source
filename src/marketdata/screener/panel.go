package screener

import (
	"container/list"
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// AdjustMode 日线复权口径。
type AdjustMode string

const (
	AdjustQFQ  AdjustMode = "qfq"  // 前复权（与日K图一致）
	AdjustHFQ  AdjustMode = "hfq"  // 后复权（长历史统计常用）
	AdjustNone AdjustMode = "none" // 不复权

	// tdxVolumeToHands 通达信盘后包（g4day）原始成交量单位为股（沪深京全市场一致），
	// 实时快照（腾讯/东财/扶摇）与日 K 均以手为单位，这里统一换算为手。
	tdxVolumeToHands = 100.0
)

// DaySlice 单个交易日的全市场盘后截面。
type DaySlice struct {
	Date string
	Rows []market.TDXDailyRow
}

// LiveBar 盘中实时快照拼出的当日临时 K 线及标量字段。
// 所有行情字段均为指针：nil 表示来源未提供（映射为 math.NaN()），绝不伪造数值。
type LiveBar struct {
	Date         string
	Name         string
	Open         *float64
	High         *float64
	Low          *float64
	Close        *float64
	PrevClose    *float64
	Volume       *float64 // 单位：手
	Amount       *float64 // 单位：元
	IsST         bool
	InZT         *bool
	InDT         *bool
	Scalars      map[string]float64
	ScalarBounds map[string]int
}

// PanelCoverage 面板实际加载的历史日线覆盖情况、阶段定稿状态与日历诊断。
type PanelCoverage struct {
	WantDays          int
	HaveDays          int
	TargetDate        string // 本轮目标交易日（由交易时钟按阶段自动判定或显式指定）
	HistoricalEnd     string // 盘后历史面板截止日（盘中或盘后待定稿为上一交易日；盘后包到齐为 TargetDate）
	HasTargetTDX      bool   // 目标交易日的通达信盘后包是否已到齐
	PendingSettlement bool   // 目标日尚无盘后包（盘中/待定稿），需拼当日有效快照
	FirstDate         string
	LastDate          string
	TargetDates       []string // 升序目标交易日序列（含 TargetDate）
	MissingDates      []string // 历史区间（<= HistoricalEnd）缺失盘后包的交易日（升序）
	BackfillDates     []string // 应送入后台补数的已收盘缺失日（升序；盘中绝不含今天）
	CalendarError     string   // 交易日历不可用时的显式错误（绝不静默吞掉）
	CalendarFallback  bool     // 离线无本地交易日历缓存时，交易日轴按已归档通达信日线日期推导
	Truncated         bool     // 实际日历深度小于 WantDays
}

// Panel 全市场按股转置后的日线时间序列面板。
type Panel struct {
	ByCode   map[string]*Series
	Coverage PanelCoverage
}

type panelArchive struct {
	cache resolve.RawCache
	dates []string // Finalized package dates, ascending. Nil means no usable index.
}

func (a panelArchive) has(date string) bool {
	_, ok := slices.BinarySearch(a.dates, date)
	return ok
}

func (a panelArchive) latestThrough(date string, count int) []string {
	end := len(a.dates)
	if date != "" {
		var exact bool
		end, exact = slices.BinarySearch(a.dates, date)
		if exact {
			end++
		}
	}
	return a.dates[max(0, end-count):end]
}

func (a panelArchive) signature(calendar []string) string {
	var b strings.Builder
	for _, date := range calendar {
		if a.has(date) {
			b.WriteString(date)
			b.WriteByte(',')
		}
	}
	return b.String()
}

type panelCacheKey struct {
	store                          resolve.Store
	targetDate, historicalEnd      string
	wantDays                       int
	adjust                         AdjustMode
	hasTargetTDX, calendarFallback bool
	calendar, storedDates, codes   string
}

type cachedPanel struct {
	key              panelCacheKey
	base             *Panel
	extra            int
	olderDates       []string
	olderStoredDates string
}

const maxCachedPanels = 4

type panelSnapshots struct {
	sync.Mutex
	recent list.List
}

var panelCache panelSnapshots

func (s *panelSnapshots) lookup(key panelCacheKey) *cachedPanel {
	s.Lock()
	defer s.Unlock()
	for e := s.recent.Front(); e != nil; e = e.Next() {
		entry := e.Value.(*cachedPanel)
		if entry.key == key {
			s.recent.MoveToFront(e)
			return entry
		}
	}
	return nil
}

func (s *panelSnapshots) remember(entry *cachedPanel) {
	s.Lock()
	defer s.Unlock()
	for e := s.recent.Front(); e != nil; e = e.Next() {
		if e.Value.(*cachedPanel).key == entry.key {
			e.Value = entry
			s.recent.MoveToFront(e)
			return
		}
	}
	s.recent.PushFront(entry)
	if s.recent.Len() > maxCachedPanels {
		s.recent.Remove(s.recent.Back())
	}
}

func clonePanelView(base *Panel) *Panel {
	view := &Panel{ByCode: make(map[string]*Series, len(base.ByCode)), Coverage: base.Coverage}
	view.Coverage.TargetDates = slices.Clone(base.Coverage.TargetDates)
	view.Coverage.MissingDates = slices.Clone(base.Coverage.MissingDates)
	view.Coverage.BackfillDates = slices.Clone(base.Coverage.BackfillDates)
	for code, series := range base.ByCode {
		// sliceBars shares the immutable bar data and initializes new mutable
		// fields without copying a used sync.Once, sync.Map, or atomic.Pointer.
		view.ByCode[code] = series.sliceBars(0, series.Len())
	}
	return view
}

// SetCustomIndicators compiles once and registers the same definitions on every stock.
// Failed compilation leaves the previous registration intact.
func (p *Panel) SetCustomIndicators(specs []CustomIndicatorSpec) error {
	registry, err := compileCustomRegistry(specs)
	if err != nil {
		return err
	}
	for _, series := range p.ByCode {
		series.setCustomRegistry(&registry)
	}
	return nil
}

// SetCustomIndicators replaces this stock's definitions and drops its old evaluation cache.
func (s *Series) SetCustomIndicators(specs []CustomIndicatorSpec) error {
	registry, err := compileCustomRegistry(specs)
	if err != nil {
		return err
	}
	s.setCustomRegistry(&registry)
	return nil
}

type customSeriesCache struct {
	registry *customRegistry
	results  sync.Map // *CompiledCustomIndicator -> *customIndicatorCacheEntry
}

func (s *Series) setCustomRegistry(registry *customRegistry) {
	s.custom.Store(&customSeriesCache{registry: registry})
}

func (s *Series) inheritCustomIndicators(base *Series) {
	if base != nil {
		if cache := base.custom.Load(); cache != nil {
			s.setCustomRegistry(cache.registry)
		}
	}
}

func (s *Series) evalCustomReference(name string, bound *CompiledCustomIndicator) []float64 {
	n := s.Len()
	cache := s.custom.Load()
	if cache == nil && bound == nil {
		return nanSlice(n)
	}
	id, key, ok := splitCustomReference(name)
	compiled := bound
	if cache != nil {
		compiled = (*cache.registry)[id]
	}
	if !ok || compiled == nil {
		return nanSlice(n)
	}
	output, ok := compiled.outputByKey[key]
	if !ok || output.kind == "none" {
		return nanSlice(n)
	}
	base, start := s.historySpan()
	end := start + n
	results := &s.customBound
	if cache != nil {
		results = &cache.results
	}
	if end == base.Len() {
		shared := base.custom.Load()
		switch {
		case cache != nil && shared != nil && shared.registry == cache.registry:
			results = &shared.results
		case cache == nil:
			results = &base.customBound
		}
	}
	raw, found := results.Load(compiled)
	if !found {
		raw, _ = results.LoadOrStore(compiled, &customIndicatorCacheEntry{})
	}
	entry := raw.(*customIndicatorCacheEntry)
	entry.once.Do(func() {
		view := compiled.evaluationView(base, end)
		entry.values = make([][]float64, len(compiled.steps))
		for _, out := range compiled.outputs {
			entry.values[out.slot] = view.customLocals[out.slot]
		}
	})
	return entry.values[output.slot][start:end]
}

// LoadPanel 自动按交易阶段与目标日盘后包是否到齐，从 resolve.RawCache 离线构建全市场日线面板：
//   - 目标日盘后包已到齐：历史面板加载至 targetDate 做前复权（HasTargetTDX=true, PendingSettlement=false）；
//   - 盘中 / 午休 / 收盘但盘后包未到：历史面板只加载至上一交易日做前复权，绝不把今天插成缺失日破坏历史复权，
//     标记 PendingSettlement=true，由调用方拼接带日期校验的当日快照；仅当已过定稿时刻才把 targetDate 加入 BackfillDates。
//
// Returned bar slices are read-only. Each caller owns its series headers and derived state.
func LoadPanel(ctx context.Context, clock resolve.Clock, targetDate string, wantDays int, adjust AdjustMode) *Panel {
	return loadPanel(ctx, clock, targetDate, wantDays, adjust, nil)
}

// LoadPanelForCodes builds only the requested stocks; an empty code list keeps
// the full market. Day coverage still describes the original market packages.
// Historical studies must use LoadPanel to retain their full-market baseline.
func LoadPanelForCodes(ctx context.Context, clock resolve.Clock, targetDate string, wantDays int, adjust AdjustMode, codes []string) *Panel {
	var selected map[string]bool
	if len(codes) > 0 {
		selected = make(map[string]bool, len(codes))
		for _, code := range codes {
			if normalized, ok := contract.NormalizeCode(code); ok {
				selected[normalized] = true
			}
		}
	}
	return loadPanel(ctx, clock, targetDate, wantDays, adjust, selected)
}

func loadPanel(ctx context.Context, clock resolve.Clock, targetDate string, wantDays int, adjust AdjustMode, selected map[string]bool) *Panel {
	if wantDays <= 0 {
		wantDays = 120
	}
	offlineCtx := resolve.WithOffline(ctx)
	if resolve.Offline(ctx) {
		if _, isOnlineCal := clock.Calendar.(resolve.MarketCalendar); isOnlineCal {
			clock.Calendar = resolve.OfflineMarketCalendar{}
		}
	}

	archive := panelArchive{cache: sources.TDXCache(ctx)}
	archive.dates, _ = sources.ArchivedTDXDates(offlineCtx, archive.cache, false)
	slices.Reverse(archive.dates)
	calendarFallback := false
	targetDate = strings.TrimSpace(targetDate)
	if targetDate == "" {
		latest, err := clock.LatestDay()
		if err != nil {
			stored := archive.latestThrough("", 1)
			if len(stored) == 0 {
				return &Panel{
					ByCode: map[string]*Series{},
					Coverage: PanelCoverage{
						WantDays:      wantDays,
						CalendarError: err.Error(),
					},
				}
			}
			latest = stored[0]
			calendarFallback = true
		}
		targetDate = latest
	}

	var targetRows []market.TDXDailyRow
	hasTargetTDX := archive.has(targetDate)
	if len(archive.dates) == 0 {
		if rows, err := sources.ReadTDXDay(offlineCtx, archive.cache, targetDate, true); err == nil {
			targetRows = rows
		}
		hasTargetTDX = len(targetRows) > 0
	}
	return loadPanelHistory(offlineCtx, clock, archive, targetDate, wantDays, adjust, calendarFallback, hasTargetTDX, targetRows, selected)
}

func loadPanelHistory(ctx context.Context, clock resolve.Clock, archive panelArchive, targetDate string, wantDays int, adjust AdjustMode,
	calendarFallback, hasTargetTDX bool, targetRows []market.TDXDailyRow, selected map[string]bool,
) *Panel {
	histEnd := targetDate
	histWant := wantDays
	if !hasTargetTDX {
		prevDay, err := clock.PrevTradingDay(targetDate)
		if err != nil {
			idx, _ := slices.BinarySearch(archive.dates, targetDate)
			if idx == 0 {
				return &Panel{
					ByCode: map[string]*Series{},
					Coverage: PanelCoverage{
						WantDays:          wantDays,
						TargetDate:        targetDate,
						PendingSettlement: true,
						CalendarError:     err.Error(),
					},
				}
			}
			prevDay = archive.dates[idx-1]
			calendarFallback = true
		}
		histEnd = prevDay
		if histWant > 1 {
			histWant--
		}
	}

	descDates, calErr := clock.TradingDaysBack(histEnd, histWant)
	slices.Reverse(descDates)
	ascHistDates := descDates
	if calErr != nil && len(descDates) == 0 {
		stored := archive.latestThrough(histEnd, histWant)
		if len(stored) == 0 {
			return &Panel{
				ByCode: map[string]*Series{},
				Coverage: PanelCoverage{
					WantDays:          wantDays,
					TargetDate:        targetDate,
					HistoricalEnd:     histEnd,
					HasTargetTDX:      hasTargetTDX,
					PendingSettlement: !hasTargetTDX,
					CalendarError:     calErr.Error(),
				},
			}
		}
		ascHistDates = stored
		calendarFallback = true
		calErr = nil
	}

	scopedCodes := make([]string, 0, len(selected))
	for code := range selected {
		scopedCodes = append(scopedCodes, code)
	}
	slices.Sort(scopedCodes)
	scopeKey := ""
	if selected != nil {
		scopeKey = "codes:" + strings.Join(scopedCodes, ",")
	}
	key := panelCacheKey{
		store: archive.cache.Store, targetDate: targetDate, historicalEnd: histEnd, wantDays: wantDays, adjust: adjust,
		hasTargetTDX: hasTargetTDX, calendarFallback: calendarFallback,
		codes: scopeKey, calendar: strings.Join(ascHistDates, ","), storedDates: archive.signature(ascHistDates),
	}
	cacheable := len(archive.dates) > 0 && hasTargetTDX == archive.has(targetDate) && reflect.ValueOf(key.store).Comparable()
	var panel *Panel
	if cacheable {
		if entry := panelCache.lookup(key); entry != nil {
			older := suspensionPanelDates(clock, ascHistDates, entry.extra)
			if slices.Equal(older, entry.olderDates) && archive.signature(older) == entry.olderStoredDates {
				panel = clonePanelView(entry.base)
			}
		}
	}
	if panel == nil {
		if hasTargetTDX && len(targetRows) == 0 {
			rows, err := sources.ReadTDXDay(ctx, archive.cache, targetDate, true)
			if err != nil || len(rows) == 0 {
				// A metadata row can exist even if its payload is unusable.
				return loadPanelHistory(ctx, clock, archive, targetDate, wantDays, adjust, calendarFallback, false, nil, selected)
			}
			targetRows = rows
		}
		loadDays := func(dates []string) []DaySlice {
			days := make([]DaySlice, 0, len(dates))
			for _, date := range dates {
				if len(archive.dates) != 0 && !archive.has(date) {
					continue
				}
				rows := targetRows
				if date != targetDate || !hasTargetTDX {
					var err error
					rows, err = sources.ReadTDXDay(ctx, archive.cache, date, true)
					if err != nil || len(rows) == 0 {
						cacheable = false
						continue
					}
				}
				days = append(days, DaySlice{Date: date, Rows: rows})
			}
			return days
		}
		days := loadDays(ascHistDates)
		panel = buildPanelForCodes(ascHistDates, days, adjust, selected)
		var extra int
		var olderDates []string
		if histWant > 1 && len(ascHistDates) > 0 && !calendarFallback {
			panel, extra, olderDates = extendPanelForSuspensions(clock, panel, ascHistDates, days, adjust, loadDays, selected)
		}
		if cacheable {
			panelCache.remember(&cachedPanel{key: key, base: panel, extra: extra, olderDates: olderDates, olderStoredDates: archive.signature(olderDates)})
			panel = clonePanelView(panel)
		}
	}

	targetDates := panel.Coverage.TargetDates
	if !hasTargetTDX {
		targetDates = append(targetDates, targetDate)
	}
	settlement, _ := clock.SettlementOf(targetDate, market.TDXDailyFinalizeAfter)
	backfill := append([]string(nil), panel.Coverage.MissingDates...)
	if !hasTargetTDX && settlement == resolve.Settled {
		backfill = append(backfill, targetDate)
	}

	panel.Coverage.WantDays = wantDays
	panel.Coverage.TargetDate = targetDate
	panel.Coverage.HistoricalEnd = histEnd
	panel.Coverage.HasTargetTDX = hasTargetTDX
	panel.Coverage.PendingSettlement = !hasTargetTDX
	panel.Coverage.TargetDates = targetDates
	panel.Coverage.BackfillDates = backfill
	panel.Coverage.CalendarFallback = calendarFallback
	if calErr != nil {
		panel.Coverage.CalendarError = calErr.Error()
	}
	if len(targetDates) < wantDays {
		panel.Coverage.Truncated = true
	}
	return panel
}

// Load only the extra cached dates needed to offset suspensions in the
// requested calendar window. The base coverage and backfill budget stay tied
// to the requested dates.
func extendPanelForSuspensions(clock resolve.Clock, panel *Panel, dates []string, days []DaySlice, adjust AdjustMode,
	loadDays func([]string) []DaySlice, selected map[string]bool,
) (*Panel, int, []string) {
	extra := 0
	for _, s := range panel.ByCode {
		if s.Len() != len(dates) {
			continue
		}
		suspended := 0
		for _, missing := range s.Suspended {
			if missing {
				suspended++
			}
		}
		if suspended < len(dates) {
			extra = max(extra, suspended)
		}
	}
	older := suspensionPanelDates(clock, dates, extra)
	olderDays := loadDays(older)
	if len(olderDays) == 0 {
		return panel, extra, older
	}
	extended := buildPanelForCodes(append(older, dates...), append(olderDays, days...), adjust, selected)
	extended.Coverage = panel.Coverage
	return extended, extra, older
}

func suspensionPanelDates(clock resolve.Clock, dates []string, extra int) []string {
	if extra == 0 {
		return nil
	}
	previous, err := clock.PrevTradingDay(dates[0])
	if err != nil {
		return nil
	}
	older, _ := clock.TradingDaysBack(previous, extra)
	slices.Reverse(older)
	return older
}

// loadStudyPanel 用本地盘后档案为同一次研究装载信号区间、预热数据和 T+1 之后的收益数据。
func loadStudyPanel(ctx context.Context, clock resolve.Clock, startDate, endDate string, lookback, warmup, maxHorizon int) (*Panel, error) {
	offlineCtx := resolve.WithOffline(ctx)
	clock = clock.ForContext(offlineCtx)
	stored, err := sources.TDXStoredDates(offlineCtx, "", 1)
	if err != nil {
		return nil, fmt.Errorf("读取本地通达信盘后日线日期：%w", err)
	}
	if len(stored) == 0 {
		return nil, fmt.Errorf("本地尚无可用历史通达信盘后日线")
	}
	latestDate := stored[0]
	if calLatest, err := clock.LatestDay(); err == nil && calLatest != "" && calLatest < latestDate {
		latestDate = calLatest
	}
	signalEnd := endDate
	if signalEnd == "" || signalEnd > latestDate {
		signalEnd = latestDate
	}
	if startDate > signalEnd {
		return nil, fmt.Errorf("所选信号区间没有可用的本地交易日，最新盘后日期为 %s", latestDate)
	}
	if startDate != "" {
		// 页面日期范围优先；预热占用的 K 线应在起始日前加载。
		dates := studyForwardDates(offlineCtx, clock, startDate, signalEnd, 0)
		lookback = len(dates) + 1 + warmup
	}
	loadEnd := signalEnd
	postDates := studyForwardDates(offlineCtx, clock, signalEnd, latestDate, maxHorizon+1)
	if len(postDates) > 0 {
		loadEnd = postDates[len(postDates)-1]
	}
	panel := LoadPanel(offlineCtx, clock, loadEnd, lookback+len(postDates), AdjustNone)
	if len(panel.ByCode) == 0 && panel.Coverage.CalendarError != "" {
		return nil, fmt.Errorf("交易日历不可用：%s", panel.Coverage.CalendarError)
	}
	if len(panel.ByCode) == 0 {
		return nil, fmt.Errorf("所选信号区间没有可用的本地通达信盘后日线")
	}
	return panel, nil
}

func studyForwardDates(offlineCtx context.Context, clock resolve.Clock, endDate, latestDate string, limit int) []string {
	if endDate == "" || latestDate == "" || endDate >= latestDate {
		return nil
	}
	loc := clock.Location
	if loc == nil {
		loc = market.TradingLocation
	}
	endT, err1 := time.ParseInLocation(time.DateOnly, endDate, loc)
	latestT, err2 := time.ParseInLocation(time.DateOnly, latestDate, loc)
	if err1 == nil && err2 == nil && clock.Calendar != nil {
		var out []string
		calOK := true
		for d := endT.AddDate(0, 0, 1); !d.After(latestT) && (limit == 0 || len(out) < limit); d = d.AddDate(0, 0, 1) {
			isTrading, known := clock.Calendar.IsTradingDay(d)
			if !known {
				calOK = false
				break
			}
			if isTrading {
				out = append(out, d.Format(time.DateOnly))
			}
		}
		if calOK {
			return out
		}
	}
	// 无本地日历缓存时，直接从本地已归档的通达信日线日期中按升序取 endDate 之后的交易日
	storedDesc, err := sources.TDXStoredDates(offlineCtx, latestDate, 0)
	if err != nil || len(storedDesc) == 0 {
		return nil
	}
	var after []string
	for i := len(storedDesc) - 1; i >= 0 && (limit == 0 || len(after) < limit); i-- {
		if storedDesc[i] > endDate {
			after = append(after, storedDesc[i])
		}
	}
	return after
}

// LoadSettledDay 仅在目标交易日的通达信盘后包已落本地缓存时构建单日定稿面板（严格离线、不读更早历史）。
// 若目标日盘后包尚未到齐，返回 nil。用于纯 L1 策略与 L2 策略在盘后定稿后共享同一套真实候选集与量价事实。
func LoadSettledDay(ctx context.Context, targetDate string) *Panel {
	targetDate = strings.TrimSpace(targetDate)
	if targetDate == "" {
		return nil
	}
	rows, err := sources.TDXDay(resolve.WithOffline(ctx), targetDate, true)
	if err != nil || len(rows) == 0 {
		return nil
	}
	panel := BuildPanelWithCalendar([]string{targetDate}, []DaySlice{{Date: targetDate, Rows: rows}}, AdjustNone)
	panel.Coverage.WantDays = 1
	panel.Coverage.TargetDate = targetDate
	panel.Coverage.HistoricalEnd = targetDate
	panel.Coverage.HasTargetTDX = true
	panel.Coverage.PendingSettlement = false
	return panel
}

// BuildPanel 把按日截面转置为按股升序时间序列（按输入截面自身的日期集对齐），并基于 PrevClose 做链式复权。
func BuildPanel(days []DaySlice, adjust AdjustMode) *Panel {
	seen := make(map[string]bool, len(days))
	cal := make([]string, 0, len(days))
	for _, ds := range days {
		if ds.Date != "" && !seen[ds.Date] {
			seen[ds.Date] = true
			cal = append(cal, ds.Date)
		}
	}
	sort.Strings(cal)
	return BuildPanelWithCalendar(cal, days, adjust)
}

// BuildPanelWithCalendar 按给定的目标交易日历构建全市场面板：
// 1. 成交量由股统一换算为手；
// 2. 在复权前用原始未复权价 + 历史名称 + market.AtLimitUp/AtLimitDown 计算逐日涨跌停事实；
// 3. 目标日历中整日缺失的交易日向已有标的插入 NaN 占位槽，绝不压缩时间轴；
// 4. 按 PrevClose 做链式复权，已知停牌可跨越，市场日包缺口阻断复权。
func BuildPanelWithCalendar(calendarDates []string, days []DaySlice, adjust AdjustMode) *Panel {
	return buildPanelForCodes(calendarDates, days, adjust, nil)
}

func buildPanelForCodes(calendarDates []string, days []DaySlice, adjust AdjustMode, selected map[string]bool) *Panel {
	cal := make([]string, len(calendarDates))
	copy(cal, calendarDates)
	sort.Strings(cal)

	dayByDate := make(map[string][]market.TDXDailyRow, len(days))
	for _, ds := range days {
		if ds.Date != "" && len(ds.Rows) > 0 {
			dayByDate[ds.Date] = ds.Rows
		}
	}

	capacity := 6000
	if selected != nil {
		capacity = len(selected)
	}
	byCode := make(map[string]*Series, capacity)
	haveDays := 0
	missing := make([]string, 0)
	firstHave, lastHave := "", ""

	for _, date := range cal {
		rows, present := dayByDate[date]
		if !present {
			missing = append(missing, date)
			// 对已上市并已出现过的标的插入 NaN 占位槽，防止 ref(x, 1) 跨越缺失交易日压缩序列
			for _, s := range byCode {
				appendMissingBar(s, date, true, false)
			}
			continue
		}
		haveDays++
		if firstHave == "" {
			firstHave = date
		}
		lastHave = date

		seenToday := make(map[string]bool, min(len(rows), capacity))
		for _, r := range rows {
			bare := strings.TrimSpace(r.Code)
			code := strings.ToLower(strings.TrimSpace(r.Market)) + bare
			if selected != nil && !selected[code] {
				continue
			}
			// 交易所前缀与 6 位代码联合校验，排除上证指数 sh000001 等与深市代码同号的指数行
			_, kind, ok := contract.ClassifyCode(code)
			if len(bare) != 6 || !ok || kind != contract.KindStock {
				continue
			}
			if seenToday[code] {
				continue
			}
			seenToday[code] = finite(r.Close) && r.Close > 0
			if !seenToday[code] {
				continue
			}
			s := byCode[code]
			if s == nil {
				s = &Series{Code: code}
				byCode[code] = s
			}
			if r.Name != "" {
				s.Name = r.Name
			}
			if r.Open <= 0 && r.High <= 0 && r.Low <= 0 && r.Volume == 0 {
				// TDX 明确停牌行与整包存在但个股缺行使用相同占位语义。
				appendMissingBar(s, date, false, true)
				continue
			}
			o := posOrNaN(r.Open)
			h := posOrNaN(r.High)
			l := posOrNaN(r.Low)
			c := r.Close
			pc := posOrNaN(r.PrevClose)

			ztVal, dtVal := LimitFlags(code, r.Name, date, c, pc, false, false)

			s.Dates = append(s.Dates, date)
			s.MarketGap = append(s.MarketGap, false)
			s.Suspended = append(s.Suspended, false)
			s.Open = append(s.Open, o)
			s.High = append(s.High, h)
			s.Low = append(s.Low, l)
			s.Close = append(s.Close, c)
			s.PrevClose = append(s.PrevClose, pc)
			s.Volume = append(s.Volume, float64(r.Volume)/tdxVolumeToHands)
			s.Amount = append(s.Amount, ptrNonNegOrNaN(r.TradeAmount()))
			s.IsST = append(s.IsST, strings.Contains(strings.ToUpper(r.Name), "ST"))
			s.noPriceLimit = append(s.noPriceLimit, market.IsIPOWithoutPriceLimit(code, r.Name, date))
			s.IsZT = append(s.IsZT, ztVal)
			s.IsDT = append(s.IsDT, dtVal)
		}
		// 个股维度缺行对齐：全市场日包存在、但某只已上市股票当日缺行时，同样插入 NaN 占位槽，
		// 防止 REF(x, 1) 静默跳过缺行日读到更早的 K 线。
		for code, s := range byCode {
			if traded, hasRow := seenToday[code]; !traded {
				appendMissingBar(s, date, false, !hasRow)
			}
		}
	}

	for _, s := range byCode {
		applyChainAdjust(s, adjust)
	}

	return &Panel{
		ByCode: byCode,
		Coverage: PanelCoverage{
			WantDays:     len(cal),
			HaveDays:     haveDays,
			FirstDate:    firstHave,
			LastDate:     lastHave,
			TargetDates:  cal,
			MissingDates: missing,
		},
	}
}

func appendMissingBar(s *Series, date string, marketGap, suspended bool) {
	nan := math.NaN()
	if s.sourceCache != nil {
		s.sourceCache = nil
		s.sourceOnce = sync.Once{}
	}
	for _, values := range []*[]float64{
		&s.Turnover, &s.FloatMV, &s.TotalMV,
		&s.rawOpen, &s.rawHigh, &s.rawLow, &s.rawClose, &s.rawPrevClose,
	} {
		if len(*values) > 0 {
			*values = append(*values, nan)
		}
	}
	s.MarketGap = append(s.MarketGap, make([]bool, len(s.Dates)-len(s.MarketGap))...)
	s.Suspended = append(s.Suspended, make([]bool, len(s.Dates)-len(s.Suspended))...)
	s.Dates = append(s.Dates, date)
	s.MarketGap = append(s.MarketGap, marketGap)
	s.Suspended = append(s.Suspended, suspended)
	s.Open = append(s.Open, nan)
	s.High = append(s.High, nan)
	s.Low = append(s.Low, nan)
	s.Close = append(s.Close, nan)
	s.PrevClose = append(s.PrevClose, nan)
	s.Volume = append(s.Volume, nan)
	s.Amount = append(s.Amount, nan)
	s.IsST = append(s.IsST, false)
	s.noPriceLimit = append(s.noPriceLimit, false)
	s.IsZT = append(s.IsZT, nan)
	s.IsDT = append(s.IsDT, nan)
}

// AttachShareCapital attaches exact date-keyed capital facts, never forward-filling
// missing dates. Volume is raw hands; market values always use raw yuan prices.
func AttachShareCapital(panel *Panel, capByCode map[string]map[string]market.ShareCapital) {
	if panel == nil {
		return
	}
	for _, s := range panel.ByCode {
		if s == nil {
			continue
		}
		byDate := capByCode[s.Code]
		if len(byDate) == 0 {
			continue
		}
		n := len(s.Dates)
		s.sourceCache = nil
		s.sourceOnce = sync.Once{}
		if cache := s.custom.Load(); cache != nil {
			s.setCustomRegistry(cache.registry)
		}
		s.customBound.Clear()
		s.Turnover, s.FloatMV, s.TotalMV = nanSlice(n), nanSlice(n), nanSlice(n)
		prices := s.Close
		if len(s.rawClose) == n {
			prices = s.rawClose
		}
		for i, date := range s.Dates {
			capital, ok := byDate[date]
			if !ok {
				continue
			}
			v, c := seriesValue(s.Volume, i), seriesValue(prices, i)
			if finite(capital.Float) && capital.Float > 0 {
				if finite(v) && v >= 0 {
					s.Turnover[i] = v * 100 / capital.Float * 100
				}
				if finite(c) && c > 0 {
					s.FloatMV[i] = c * capital.Float
				}
			}
			if finite(capital.Total) && capital.Total > 0 && finite(c) && c > 0 {
				s.TotalMV[i] = c * capital.Total
			}
		}
	}
}

func posOrNaN(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return math.NaN()
	}
	return v
}

func ptrPosOrNaN(p *float64) float64 {
	if p == nil {
		return math.NaN()
	}
	return posOrNaN(*p)
}

func ptrNonNegOrNaN(p *float64) float64 {
	if p == nil || *p < 0 || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return math.NaN()
	}
	return *p
}

// applyChainAdjust 利用每日盘后包自带的 PrevClose 与前一日 Close 的比值做精确除权除息还原。
// 停牌槽保持 NaN，复牌日的交易所昨收与停牌前最近一根成交 K 线相接。
// 日包缺口或无效价格阻断跨缺口的复权传递（缺口另一侧置 NaN）。
func applyChainAdjust(s *Series, mode AdjustMode) {
	// 盘后建板及历史回放都在调整 OHLC 前保留原价与交易所昨收。
	for _, price := range []struct {
		raw   *[]float64
		trade []float64
	}{
		{&s.rawOpen, s.Open}, {&s.rawHigh, s.High}, {&s.rawLow, s.Low},
		{&s.rawClose, s.Close}, {&s.rawPrevClose, s.PrevClose},
	} {
		if len(*price.raw) == 0 {
			*price.raw = append([]float64(nil), price.trade...)
		}
	}
	n := s.Len()
	if n < 2 || mode == AdjustNone {
		return
	}
	if mode != AdjustQFQ && mode != AdjustHFQ {
		return
	}
	factors := nanSlice(n)
	start, step := 0, 1
	if mode == AdjustQFQ {
		start, step = n-1, -1
	}
	anchor, factor := -1, 1.0
	for i := start; i >= 0 && i < n; i += step {
		if s.suspendedAt(i) {
			continue
		}
		if s.marketGapAt(i) || !finite(s.Close[i]) || s.Close[i] <= 0 {
			factor = math.NaN()
		} else if anchor >= 0 && finite(factor) {
			prev, next := min(anchor, i), max(anchor, i)
			prevC, curPrev := s.Close[prev], s.PrevClose[next]
			if !finite(curPrev) || curPrev <= 0 {
				factor = math.NaN()
			} else if math.Abs(prevC-curPrev)/prevC > 1e-4 {
				if mode == AdjustQFQ {
					factor *= curPrev / prevC
				} else {
					factor *= prevC / curPrev
				}
			}
		}
		anchor, factors[i] = i, factor
	}
	for i := 0; i < n; i++ {
		f := factors[i]
		if f == 1.0 {
			continue
		}
		if math.IsNaN(f) {
			s.Open[i] = math.NaN()
			s.High[i] = math.NaN()
			s.Low[i] = math.NaN()
			s.Close[i] = math.NaN()
			s.PrevClose[i] = math.NaN()
			continue
		}
		s.Open[i] *= f
		s.High[i] *= f
		s.Low[i] *= f
		s.Close[i] *= f
		if !math.IsNaN(s.PrevClose[i]) {
			s.PrevClose[i] *= f
		}
	}
}

// LimitFlags 按当日行情与四池标记计算三态涨跌停（1=是，0=否，NaN=未知）。
// 当现价与昨收均有效时以 market.AtLimitUp/AtLimitDown 为准；若四池明确标出涨/跌停则确认 1；
// 缺现价或昨收且未入池时返回 NaN（未知），绝不把缺数当成未涨停。
func LimitFlags(code, name, date string, closeVal, prevCloseVal float64, poolZT, poolDT bool) (zt, dt float64) {
	zt, dt = math.NaN(), math.NaN()
	if market.IsIPOWithoutPriceLimit(code, name, date) {
		return 0, 0
	}
	if !math.IsNaN(closeVal) && closeVal > 0 && !math.IsNaN(prevCloseVal) && prevCloseVal > 0 {
		zt = boolNum(market.AtLimitUp(closeVal, prevCloseVal, code, name, date))
		dt = boolNum(market.AtLimitDown(closeVal, prevCloseVal, code, name, date))
	}
	if poolZT {
		zt = 1
	}
	if poolDT {
		dt = 1
	}
	return zt, dt
}

func liveLimitFlags(code string, live LiveBar, c, pc float64) (zt, dt float64) {
	return LimitFlags(code, live.Name, live.Date, c, pc, live.InZT != nil && *live.InZT, live.InDT != nil && *live.InDT)
}

// WithLiveBar 在不修改历史基线序列的前提下，按优先级将当日行情与历史盘后序列对齐：
// 1. 盘后优先：若 base 已包含 live.Date 的完整盘后 K 线，保留其 OHLCV，绝不用残缺快照覆盖；仅挂载标量并补齐 NaN 空位。
// 2. 盘中追加：若 live.Date > lastDate，严格按实际字段追加（缺失字段保持 NaN，绝不造假开/高/低/0量）。
// 3. 缺价不冒充：即使当日停牌/缺现价，也追加 live.Date 的 NaN 槽位，避免 EvalAtDate 退化为拿旧 K 线报命中。
func WithLiveBar(base *Series, code string, live LiveBar) *Series {
	o := ptrPosOrNaN(live.Open)
	h := ptrPosOrNaN(live.High)
	l := ptrPosOrNaN(live.Low)
	c := ptrPosOrNaN(live.Close)
	pc := ptrPosOrNaN(live.PrevClose)
	v := ptrNonNegOrNaN(live.Volume)
	a := ptrNonNegOrNaN(live.Amount)
	zt, dt := liveLimitFlags(code, live, c, pc)

	if base == nil || base.Len() == 0 {
		if live.Date == "" {
			out := &Series{Code: code, Scalars: live.Scalars, ScalarBounds: live.ScalarBounds}
			out.inheritCustomIndicators(base)
			return out
		}
		out := &Series{
			Code:         code,
			Dates:        []string{live.Date},
			Open:         []float64{o},
			High:         []float64{h},
			Low:          []float64{l},
			Close:        []float64{c},
			rawOpen:      []float64{o},
			rawHigh:      []float64{h},
			rawLow:       []float64{l},
			rawClose:     []float64{c},
			rawPrevClose: []float64{pc},
			PrevClose:    []float64{pc},
			Volume:       []float64{v},
			Amount:       []float64{a},
			IsST:         []bool{live.IsST},
			noPriceLimit: []bool{market.IsIPOWithoutPriceLimit(code, live.Name, live.Date)},
			IsZT:         []float64{zt},
			IsDT:         []float64{dt},
			Scalars:      live.Scalars,
			ScalarBounds: live.ScalarBounds,
		}
		out.inheritCustomIndicators(base)
		fillLiveCapital(out, 0, live.Scalars)
		return out
	}

	n := base.Len()
	lastDate := base.Dates[n-1]

	if live.Date == "" || live.Date < lastDate {
		cp := base.WindowEndingAt(n-1, 0)
		cp.history, cp.historyOffset = nil, 0
		cp.Scalars = live.Scalars
		cp.ScalarBounds = live.ScalarBounds
		return cp
	}

	// 同日已有盘后 K 线：盘后数据优先，绝不拿残缺快照覆盖已有有效 OHLCV
	if live.Date == lastDate {
		out := cloneSeries(base, n)
		if math.IsNaN(out.Open[n-1]) && !math.IsNaN(o) {
			out.Open[n-1] = o
		}
		if math.IsNaN(out.High[n-1]) && !math.IsNaN(h) {
			out.High[n-1] = h
		}
		if math.IsNaN(out.Low[n-1]) && !math.IsNaN(l) {
			out.Low[n-1] = l
		}
		if math.IsNaN(out.Close[n-1]) && !math.IsNaN(c) {
			out.Close[n-1] = c
			out.MarketGap[n-1], out.Suspended[n-1] = false, false
		}
		if math.IsNaN(out.PrevClose[n-1]) && !math.IsNaN(pc) {
			out.PrevClose[n-1] = pc
		}
		if math.IsNaN(out.Volume[n-1]) && !math.IsNaN(v) {
			out.Volume[n-1] = v
		}
		if math.IsNaN(out.Amount[n-1]) && !math.IsNaN(a) {
			out.Amount[n-1] = a
		}
		// 同日已有盘后 K 线时，盘后定稿涨跌停事实优先，绝不用盘中快照的 InZT/InDT 覆写已确认未封板（0）的定稿事实
		if math.IsNaN(out.IsZT[n-1]) {
			if !math.IsNaN(out.Close[n-1]) && !math.IsNaN(out.PrevClose[n-1]) {
				out.IsZT[n-1] = boolNum(market.AtLimitUp(out.Close[n-1], out.PrevClose[n-1], code, out.Name, live.Date))
			} else if math.IsNaN(out.Close[n-1]) && !math.IsNaN(zt) {
				out.IsZT[n-1] = zt
			}
		}
		if math.IsNaN(out.IsDT[n-1]) {
			if !math.IsNaN(out.Close[n-1]) && !math.IsNaN(out.PrevClose[n-1]) {
				out.IsDT[n-1] = boolNum(market.AtLimitDown(out.Close[n-1], out.PrevClose[n-1], code, out.Name, live.Date))
			} else if math.IsNaN(out.Close[n-1]) && !math.IsNaN(dt) {
				out.IsDT[n-1] = dt
			}
		}
		out.Scalars = live.Scalars
		out.ScalarBounds = live.ScalarBounds
		for _, price := range []struct {
			values []float64
			live   float64
		}{
			{out.rawOpen, o}, {out.rawHigh, h}, {out.rawLow, l}, {out.rawClose, c}, {out.rawPrevClose, pc},
		} {
			if math.IsNaN(price.values[n-1]) {
				price.values[n-1] = price.live
			}
		}
		fillLiveCapital(out, n-1, live.Scalars)
		return out
	}

	// 新交易日（live.Date > lastDate）：追加当日槽位，并在当日除权时对前序做前复权缩放
	out := cloneSeries(base, n+1)
	prev := n - 1
	for prev >= 0 && base.suspendedAt(prev) {
		prev--
	}
	if prev >= 0 && !base.marketGapAt(prev) && finite(pc) && base.Close[prev] > 0 && math.Abs(base.Close[prev]-pc)/base.Close[prev] > 1e-4 {
		factor := pc / base.Close[prev]
		for i := 0; i < n; i++ {
			if !math.IsNaN(out.Open[i]) {
				out.Open[i] *= factor
			}
			if !math.IsNaN(out.High[i]) {
				out.High[i] *= factor
			}
			if !math.IsNaN(out.Low[i]) {
				out.Low[i] *= factor
			}
			if !math.IsNaN(out.Close[i]) {
				out.Close[i] *= factor
			}
			if !math.IsNaN(out.PrevClose[i]) {
				out.PrevClose[i] *= factor
			}
		}
	}
	out.Dates[n] = live.Date
	out.Open[n] = o
	out.High[n] = h
	out.Low[n] = l
	out.Close[n] = c
	out.rawOpen[n], out.rawHigh[n], out.rawLow[n] = o, h, l
	out.rawClose[n] = c
	out.rawPrevClose[n] = pc
	out.PrevClose[n] = pc
	out.Volume[n] = v
	out.Amount[n] = a
	out.IsST[n] = live.IsST
	out.noPriceLimit[n] = market.IsIPOWithoutPriceLimit(code, live.Name, live.Date)
	out.IsZT[n] = zt
	out.IsDT[n] = dt
	out.Scalars = live.Scalars
	out.ScalarBounds = live.ScalarBounds
	fillLiveCapital(out, n, live.Scalars)
	return out
}

func fillLiveCapital(s *Series, idx int, scalars map[string]float64) {
	if value, ok := scalars["turnover"]; len(s.Turnover) == 0 && ok && finite(value) {
		s.Turnover = nanSlice(s.Len())
	}
	for name, values := range map[string][]float64{"turnover": s.Turnover, "float_mv": s.FloatMV, "total_mv": s.TotalMV} {
		if idx < len(values) && math.IsNaN(values[idx]) {
			if value, ok := scalars[name]; ok && finite(value) {
				values[idx] = value
			}
		}
	}
}

// WindowCoverage 计算在目标日往前最多 maxBars 个交易日窗口内的实际盘后包覆盖与缺口天数，
// 避免无关动态板块共享更长面板时的远期缺口影响当前策略的覆盖统计与状态。
func (p *Panel) WindowCoverage(maxBars int) (haveDays, missingDays int) {
	if p == nil {
		return 0, 0
	}
	target := p.Coverage.TargetDates
	if len(target) == 0 {
		return p.Coverage.HaveDays, len(p.Coverage.MissingDates)
	}
	start := 0
	if maxBars > 0 && len(target) > maxBars {
		start = len(target) - maxBars
	}
	winStart := target[start]
	histEnd := p.Coverage.HistoricalEnd
	if histEnd == "" {
		histEnd = target[len(target)-1]
	}
	missSet := make(map[string]bool, len(p.Coverage.MissingDates))
	for _, d := range p.Coverage.MissingDates {
		missSet[d] = true
	}
	for _, d := range target[start:] {
		if d > histEnd {
			continue
		}
		if d >= winStart {
			if missSet[d] {
				missingDays++
			} else {
				haveDays++
			}
		}
	}
	return haveDays, missingDays
}

// SettledBar 单只标的在指定交易日的盘后定稿截面；缺失字段为 math.NaN()（含三态 IsZT/IsDT：1=是，0=否，NaN=未知）。
type SettledBar struct {
	Code      string
	Name      string
	Date      string
	Open      float64
	High      float64
	Low       float64
	Close     float64
	PrevClose float64
	Volume    float64
	Amount    float64
	IsST      bool
	IsZT      float64
	IsDT      float64
}

// BarAtDate 读取序列在指定交易日的定稿行情（保留三态 NaN）；若该日不存在或无有效收盘价返回 ok=false。
func (s *Series) BarAtDate(date string) (SettledBar, bool) {
	if s == nil || date == "" {
		return SettledBar{}, false
	}
	for i := len(s.Dates) - 1; i >= 0; i-- {
		if s.Dates[i] < date {
			break
		}
		if s.Dates[i] == date {
			if math.IsNaN(s.Close[i]) || s.Close[i] <= 0 {
				return SettledBar{}, false
			}
			zt, dt := math.NaN(), math.NaN()
			if i < len(s.IsZT) {
				zt = s.IsZT[i]
			}
			if i < len(s.IsDT) {
				dt = s.IsDT[i]
			}
			st := i < len(s.IsST) && s.IsST[i]
			return SettledBar{
				Code:      s.Code,
				Name:      s.Name,
				Date:      date,
				Open:      s.Open[i],
				High:      s.High[i],
				Low:       s.Low[i],
				Close:     s.Close[i],
				PrevClose: s.PrevClose[i],
				Volume:    s.Volume[i],
				Amount:    s.Amount[i],
				IsST:      st,
				IsZT:      zt,
				IsDT:      dt,
			}, true
		}
	}
	return SettledBar{}, false
}

// WithPoolLimitFlag fills a missing historical limit flag in a fresh series view.
func (s *Series) WithPoolLimitFlag(index int, limitUp bool, value float64) *Series {
	values := s.IsDT
	if limitUp {
		values = s.IsZT
	}
	if index < 0 || index >= len(values) || !math.IsNaN(values[index]) {
		return s
	}
	out := s.sliceBars(0, s.Len())
	out.inheritCustomIndicators(s)
	values = slices.Clone(values)
	values[index] = value
	if limitUp {
		out.IsZT = values
	} else {
		out.IsDT = values
	}
	return out
}

func cloneSeries(base *Series, size int) *Series {
	cloneAligned := func(values []float64) []float64 {
		out := nanSlice(size)
		copy(out, values)
		return out
	}
	cloneOptional := func(values []float64) []float64 {
		if len(values) == 0 {
			return nil
		}
		return cloneAligned(values)
	}
	out := &Series{
		Code:         base.Code,
		Name:         base.Name,
		Dates:        make([]string, size),
		MarketGap:    make([]bool, size),
		Suspended:    make([]bool, size),
		Open:         make([]float64, size),
		High:         make([]float64, size),
		Low:          make([]float64, size),
		Close:        make([]float64, size),
		PrevClose:    make([]float64, size),
		Volume:       make([]float64, size),
		Amount:       make([]float64, size),
		Turnover:     cloneOptional(base.Turnover),
		FloatMV:      cloneOptional(base.FloatMV),
		TotalMV:      cloneOptional(base.TotalMV),
		rawOpen:      cloneAligned(base.rawOpen),
		rawHigh:      cloneAligned(base.rawHigh),
		rawLow:       cloneAligned(base.rawLow),
		rawClose:     cloneOptional(base.rawClose),
		rawPrevClose: cloneAligned(base.rawPrevClose),
		IsST:         make([]bool, size),
		noPriceLimit: make([]bool, size),
		IsZT:         make([]float64, size),
		IsDT:         make([]float64, size),
	}
	out.inheritCustomIndicators(base)
	copy(out.Dates, base.Dates)
	copy(out.MarketGap, base.MarketGap)
	copy(out.Suspended, base.Suspended)
	copy(out.Open, base.Open)
	copy(out.High, base.High)
	copy(out.Low, base.Low)
	copy(out.Close, base.Close)
	copy(out.PrevClose, base.PrevClose)
	copy(out.Volume, base.Volume)
	copy(out.Amount, base.Amount)
	copy(out.IsST, base.IsST)
	copy(out.noPriceLimit, base.noPriceLimit)
	copy(out.IsZT, base.IsZT)
	copy(out.IsDT, base.IsDT)
	if out.rawClose == nil {
		out.rawClose = nanSlice(size)
		copy(out.rawClose, base.Close)
	}
	return out
}

// BarInput 单股单根 K 线输入（供超级图表等单股自定义指标求值直接构造 Series，不触发二次拉取）。
type BarInput struct {
	Date                string
	Open                float64
	High                float64
	Low                 float64
	Close               float64
	PrevClose           float64
	Volume              float64
	Amount              float64
	Turnover            float64
	RawOpen             float64
	RawHigh             float64
	RawLow              float64
	RawClose            float64
	AvgPrice            float64 // 与本柱 OHLC 同复权口径的成交均价（图表路径设置 HasAvgPrice 后生效，缺测为 NaN）
	HasAvgPrice         bool
	AvgPriceEstimated   bool
	UnverifiedPrevClose bool // 不复权缓存（如 tdx-cache）无交易所除权昨收时置 true，禁止用前一日收盘冒充昨收
}

// NewSeriesFromBars 从单股 K 线切片构造可用于公式与自定义指标求值的 *Series（缺测字段须传 math.NaN()）。
func NewSeriesFromBars(code string, bars []BarInput) *Series {
	n := len(bars)
	out := &Series{
		Code:         strings.ToLower(strings.TrimSpace(code)),
		Dates:        make([]string, n),
		Open:         nanSlice(n),
		High:         nanSlice(n),
		Low:          nanSlice(n),
		Close:        nanSlice(n),
		PrevClose:    nanSlice(n),
		Volume:       nanSlice(n),
		Amount:       nanSlice(n),
		Turnover:     nanSlice(n),
		rawOpen:      nanSlice(n),
		rawHigh:      nanSlice(n),
		rawLow:       nanSlice(n),
		rawClose:     nanSlice(n),
		rawPrevClose: nanSlice(n),
		IsZT:         nanSlice(n),
		IsDT:         nanSlice(n),
	}
	hasTurnover := false
	hasAvgPrice := false
	for _, b := range bars {
		if b.HasAvgPrice {
			hasAvgPrice = true
			break
		}
	}
	if hasAvgPrice {
		out.avgPrice = nanSlice(n)
		out.avgPriceEstimated = make([]bool, n)
	}
	for i, b := range bars {
		out.Dates[i] = b.Date
		out.Open[i] = b.Open
		out.High[i] = b.High
		out.Low[i] = b.Low
		out.Close[i] = b.Close
		out.Volume[i] = b.Volume
		out.Amount[i] = b.Amount
		if hasAvgPrice {
			if b.HasAvgPrice && finite(b.AvgPrice) && b.AvgPrice > 0 {
				out.avgPrice[i] = b.AvgPrice
				out.avgPriceEstimated[i] = b.AvgPriceEstimated
			}
		}
		if finite(b.Turnover) {
			out.Turnover[i] = b.Turnover
			hasTurnover = true
		}
		// 保留逐根原价缺测状态（NaN），避免把前复权价填进 rawClose 破坏原价/复权跨界昨收守卫
		if finite(b.RawOpen) {
			out.rawOpen[i] = b.RawOpen
		}
		if finite(b.RawHigh) {
			out.rawHigh[i] = b.RawHigh
		}
		if finite(b.RawLow) {
			out.rawLow[i] = b.RawLow
		}
		if finite(b.RawClose) {
			out.rawClose[i] = b.RawClose
		}
		if b.UnverifiedPrevClose {
			out.strictPrevClose = true
			continue
		}
		// 交易所原始昨收优先保留（除权日用于原式假阴真阳判定），缺测时仅在相邻两根同为原价或同无原价时回退前一日收盘
		if finite(b.PrevClose) && b.PrevClose > 0 {
			out.rawPrevClose[i] = b.PrevClose
		} else if i > 0 && finite(b.RawClose) == finite(bars[i-1].RawClose) {
			if prev := sourceRawOrPrice(out.rawClose, out.Close, i-1); finite(prev) && prev > 0 {
				out.rawPrevClose[i] = prev
			}
		}
		// 计算口径昨收（用于 pct）必须与当根 Close 同复权口径：
		// 已知原始收盘与当根收盘时按同日复权比换算交易所昨收；未传原始价时按单口径采信；口径冲突则留缺测。
		if finite(b.PrevClose) && b.PrevClose > 0 {
			if finite(b.RawClose) {
				if b.RawClose > 0 && finite(b.Close) && b.Close > 0 {
					out.PrevClose[i] = b.PrevClose * (b.Close / b.RawClose)
				}
			} else {
				out.PrevClose[i] = b.PrevClose
			}
		} else if i > 0 && finite(bars[i-1].Close) && bars[i-1].Close > 0 {
			out.PrevClose[i] = bars[i-1].Close
		}
	}
	if !hasTurnover {
		out.Turnover = nil
	}
	return out
}
