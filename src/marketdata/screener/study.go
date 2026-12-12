package screener

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// StudyOptions 历史命中验证参数（全部使用同一套编译公式与定点前复权口径）。
type StudyOptions struct {
	ShareCapital map[string]map[string]market.ShareCapital // 可选：代码 -> 日期 -> 当日股本（股）
	StartDate    string                                    // 可选：统计信号起始日期 YYYY-MM-DD（空=全样本）
	EndDate      string                                    // 可选：统计信号结束日期 YYYY-MM-DD（空=全样本）
	CooldownDays int                                       // 单股冷却去重交易日数（默认 10；<=0 时取 10）
	Horizons     []int                                     // 持有期交易日数（默认 [1, 3, 5, 10, 20]）
	ExcludeST    bool                                      // 排除信号当日为 ST 的标的
	MaxHits      int                                       // 返回明细样本上限（默认 200；统计仍基于全量样本）
	MatchStock   func(code string) bool                    // 可选：候选股范围过滤（如板块/自选）；仅筛选信号标的，绝不影响全市场等权基准
}

// StudyHorizonStat 单个持有期的全量收益统计（含等权市场超额）。
type StudyHorizonStat struct {
	Horizon       int     `json:"horizon"`
	Samples       int     `json:"samples"`
	WinCount      int     `json:"winCount"`
	WinRatePct    float64 `json:"winRatePct"`
	MeanPct       float64 `json:"meanPct"`
	MedianPct     float64 `json:"medianPct"`
	P10Pct        float64 `json:"p10Pct"`
	P90Pct        float64 `json:"p90Pct"`
	MarketMeanPct float64 `json:"marketMeanPct"`
	ExcessMeanPct float64 `json:"excessMeanPct"`
}

// StudyGroupStat 按年份或按信号日的聚合分布（揭示信号集中度与跨年稳定性）。
type StudyGroupStat struct {
	Key          string             `json:"key"`
	RawSignals   int                `json:"rawSignals"`
	DedupSignals int                `json:"dedupSignals"`
	TradableHits int                `json:"tradableHits"`
	PendingCount int                `json:"pendingCount"`
	Horizons     []StudyHorizonStat `json:"horizons,omitempty"`
}

// StudyHit 单条历史命中样本（带精确触发日期、可交易性判定、持有期收益与公式依据，支持点击直达 K 线）。
type StudyHit struct {
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	SignalDate       string          `json:"signalDate"`
	TriggerDate      string          `json:"triggerDate"`
	EntryDate        string          `json:"entryDate,omitempty"`
	SignalClose      float64         `json:"signalClose"`
	EntryOpen        *float64        `json:"entryOpen,omitempty"`
	Tradable         bool            `json:"tradable"`
	EntryPending     bool            `json:"entryPending,omitempty"`
	EntryNote        string          `json:"entryNote,omitempty"`
	UntradableReason string          `json:"untradableReason,omitempty"`
	Returns          map[int]float64 `json:"returns,omitempty"` // horizon -> %
	Evidence         []HitEvidence   `json:"evidence,omitempty"`
	KeyBars          []KeyBarRef     `json:"keyBars,omitempty"`
}

// StudyResult 同引擎历史命中验证结果。
type StudyResult struct {
	Expressions      []string           `json:"expressions"`
	StartDate        string             `json:"startDate"`
	EndDate          string             `json:"endDate"`
	TradingDays      int                `json:"tradingDays"`
	RequiredBars     int                `json:"requiredBars"`
	WarmupWarning    string             `json:"warmupWarning,omitempty"`
	UniverseCount    int                `json:"universeCount"`
	CooldownDays     int                `json:"cooldownDays"`
	RawSignals       int                `json:"rawSignals"`
	DedupSignals     int                `json:"dedupSignals"`
	EvaluatedPairs   int                `json:"evaluatedPairs,omitempty"`
	UnknownPairs     int                `json:"unknownPairs,omitempty"`
	TradableSignals  int                `json:"tradableSignals"`
	PendingCount     int                `json:"pendingCount"`
	UntradableCount  int                `json:"untradableCount"`
	PointInTimeQFQ   bool               `json:"pointInTimeQfq"`
	EntryBenchmark   string             `json:"entryBenchmark"`
	Horizons         []StudyHorizonStat `json:"horizons"`
	ByYear           []StudyGroupStat   `json:"byYear,omitempty"`
	BySignalDate     []StudyGroupStat   `json:"bySignalDate,omitempty"`
	Hits             []StudyHit         `json:"hits"`
	HitsTruncated    bool               `json:"hitsTruncated,omitempty"`
	CalendarFallback bool               `json:"calendarFallback,omitempty"`
	MissingDates     []string           `json:"missingDates,omitempty"`
}

// PointInTimeQFQ 以 endIdx 当日为基准点向前做链式前复权，截取最多 maxBars 根 K 线。
// 要求输入 s 为未复权（AdjustNone）原始序列：endIdx 之后发生的除权除息绝不参与计算，
// 保证历史回放当日看到的是当时真实可观测的绝对价格与连续前复权曲线。
func (s *Series) PointInTimeQFQ(endIdx, maxBars int) *Series {
	if s == nil || endIdx < 0 || endIdx >= len(s.Dates) {
		return nil
	}
	end := endIdx + 1
	start := s.windowStart(end, maxBars)
	n := end - start
	// Evaluation only reads the bar slices; sliceBars gives every window fresh
	// mutable caches. Skip adjustment only when its factor would stay exactly 1.
	unchanged := len(s.Close) >= end && len(s.PrevClose) >= end
	for i := start; unchanged && i < end; i++ {
		if s.marketGapAt(i) || s.suspendedAt(i) || !finite(s.Close[i]) || s.Close[i] <= 0 {
			unchanged = false
		} else if i > start && (!finite(s.PrevClose[i]) || s.PrevClose[i] <= 0 || math.Abs(s.Close[i-1]-s.PrevClose[i])/s.Close[i-1] > 1e-4) {
			unchanged = false
		}
	}
	if unchanged {
		sub := s.sliceBars(start, end)
		sub.Scalars, sub.ScalarBounds = nil, nil
		// applyChainAdjust initializes absent raw fields even when every factor is 1.
		if len(sub.rawOpen) == 0 {
			sub.rawOpen = sub.Open
		}
		if len(sub.rawHigh) == 0 {
			sub.rawHigh = sub.High
		}
		if len(sub.rawLow) == 0 {
			sub.rawLow = sub.Low
		}
		if len(sub.rawClose) == 0 {
			sub.rawClose = sub.Close
		}
		if len(sub.rawPrevClose) == 0 {
			sub.rawPrevClose = sub.PrevClose
		}
		return sub
	}
	cloneF := func(src []float64) []float64 {
		if len(src) < end {
			return nil
		}
		cp := make([]float64, n)
		copy(cp, src[start:end])
		return cp
	}
	sub := s.sliceBars(start, end)
	sub.Open, sub.High, sub.Low = cloneF(s.Open), cloneF(s.High), cloneF(s.Low)
	sub.Close, sub.PrevClose = cloneF(s.Close), cloneF(s.PrevClose)
	sub.Volume, sub.Amount = cloneF(s.Volume), cloneF(s.Amount)
	sub.Turnover, sub.FloatMV, sub.TotalMV = cloneF(s.Turnover), cloneF(s.FloatMV), cloneF(s.TotalMV)
	sub.rawClose = cloneF(s.rawClose)
	sub.IsZT, sub.IsDT = cloneF(s.IsZT), cloneF(s.IsDT)
	sub.Scalars, sub.ScalarBounds = nil, nil
	applyChainAdjust(sub, AdjustQFQ)
	return sub
}

// StudyHistory 统一桌面端、CLI 和 MCP 的回放日期、公式预热与收益行情窗口。
func StudyHistory(ctx context.Context, clock resolve.Clock, programs []*Program, opts StudyOptions, lookback int) (*StudyResult, error) {
	if len(programs) == 0 && opts.MatchStock == nil {
		return nil, fmt.Errorf("请至少提供一个选股范围或一条可回放的选股条件")
	}
	for _, date := range []*string{&opts.StartDate, &opts.EndDate} {
		*date = strings.TrimSpace(*date)
		if *date == "" {
			continue
		}
		day, err := clock.ParseDay(*date)
		if err != nil {
			return nil, fmt.Errorf("回放日期 %q 无效", *date)
		}
		*date = day.Format(resolve.DateLayout)
	}
	if opts.EndDate != "" && opts.StartDate > opts.EndDate {
		return nil, fmt.Errorf("信号起始日期不能晚于截止日期")
	}

	maxReq := 1
	for _, program := range programs {
		maxReq = max(maxReq, program.RequiredBars())
	}
	if lookback <= 0 {
		lookback = max(120, maxReq+60)
	}
	lookback = max(lookback, maxReq+5)
	maxHorizon := 20
	if len(opts.Horizons) > 0 {
		maxHorizon = 0
		for _, h := range opts.Horizons {
			if h <= 0 {
				return nil, fmt.Errorf("持有期必须为正整数交易日")
			}
			maxHorizon = max(maxHorizon, h)
		}
	}

	// 先跨到下一个交易日尝试入场，之后才开始计持有期。
	panel, err := loadStudyPanel(ctx, clock, opts.StartDate, opts.EndDate, lookback, maxReq-1, maxHorizon)
	if err != nil {
		return nil, err
	}
	if opts.ShareCapital != nil {
		AttachShareCapital(panel, opts.ShareCapital)
	}
	result, err := RunStudy(panel, programs, opts)
	if err != nil {
		return nil, err
	}
	if result.TradingDays == 0 {
		return nil, fmt.Errorf("所选信号区间没有可用的本地交易日")
	}
	return result, nil
}

// RunStudy 在未复权历史日线面板上执行同引擎历史命中验证：
//   - 每个回放日按「回放日定点前复权」构造窗口，避免后续除权篡改历史绝对价位命中；
//   - 复用与实时选股完全一致的 Program.evalEvidenceOnWindow；
//   - 按单股冷却期去重，统一按 T+1 开盘买入口径计算可交易性与 1/3/5/10/20 日全收益（含持有期除权）与等权市场超额。
func RunStudy(rawPanel *Panel, programs []*Program, opts StudyOptions) (*StudyResult, error) {
	if rawPanel == nil || len(rawPanel.ByCode) == 0 {
		return nil, fmt.Errorf("历史面板为空，无法执行历史验证")
	}
	cooldown := opts.CooldownDays
	if cooldown <= 0 {
		cooldown = 10
	}
	horizons := opts.Horizons
	if len(horizons) == 0 {
		horizons = []int{1, 3, 5, 10, 20}
	}
	maxHits := opts.MaxHits
	if maxHits <= 0 {
		maxHits = 200
	}
	maxReq := 1
	exprs := make([]string, 0, len(programs))
	for _, p := range programs {
		if p == nil {
			continue
		}
		if p.UsesPureSnapshot() {
			return nil, fmt.Errorf("历史验证暂不支持仅当日快照字段（公式：%s）", p.Source)
		}
		if p.UsesShareCapital() && !panelHasShareCapital(rawPanel) {
			return nil, fmt.Errorf("历史验证引用了换手率/市值字段，但当前历史面板未挂载历史股本数据（gbbq）")
		}
		if p.RequiredBars() > maxReq {
			maxReq = p.RequiredBars()
		}
		exprs = append(exprs, p.Source)
	}
	if len(exprs) == 0 && opts.MatchStock == nil {
		return nil, fmt.Errorf("未提供有效公式")
	}

	cal := rawPanel.Coverage.TargetDates
	if len(cal) == 0 {
		dateSet := map[string]bool{}
		for _, s := range rawPanel.ByCode {
			for _, d := range s.Dates {
				dateSet[d] = true
			}
		}
		for d := range dateSet {
			cal = append(cal, d)
		}
		sort.Strings(cal)
	}

	// 按代码排序，保证输出确定性；全市场等权基准始终在未过滤的完整 rawPanel.ByCode 上计算，
	// 避免板块/自选回放把子池收益误当成全市场基准而算错超额收益。
	allCodes := make([]string, 0, len(rawPanel.ByCode))
	for code := range rawPanel.ByCode {
		allCodes = append(allCodes, code)
	}
	sort.Strings(allCodes)

	evalCodes := allCodes
	if opts.MatchStock != nil {
		evalCodes = make([]string, 0, len(allCodes))
		for _, code := range allCodes {
			if opts.MatchStock(code) {
				evalCodes = append(evalCodes, code)
			}
		}
	}

	// 预先计算每个信号日各持有期的全市场等权可交易收益基准（全市场口径）
	marketBaseline := computeEqualWeightMarketBaseline(rawPanel, allCodes, horizons, opts.StartDate, opts.EndDate)

	type horizonBucket struct {
		rets       []float64
		marketRets []float64
	}
	totalBuckets := make(map[int]*horizonBucket, len(horizons))
	for _, h := range horizons {
		totalBuckets[h] = &horizonBucket{}
	}

	type groupAccum struct {
		raw      int
		dedup    int
		tradable int
		pending  int
		buckets  map[int]*horizonBucket
	}
	getGroup := func(m map[string]*groupAccum, key string) *groupAccum {
		g := m[key]
		if g == nil {
			g = &groupAccum{buckets: make(map[int]*horizonBucket, len(horizons))}
			for _, h := range horizons {
				g.buckets[h] = &horizonBucket{}
			}
			m[key] = g
		}
		return g
	}
	byYearMap := map[string]*groupAccum{}
	byDateMap := map[string]*groupAccum{}

	// 信号窗口交易日数与预热深度均按 <= opts.EndDate 的历史段统计，不把用于算收益的后续行情混入信号窗口
	sigStart := ""
	sigEnd := ""
	sigDays := 0
	availableWarmup := 0
	missingDates := make(map[string]bool, len(rawPanel.Coverage.MissingDates))
	for _, day := range rawPanel.Coverage.MissingDates {
		missingDates[day] = true
	}
	if rawPanel.Coverage.PendingSettlement {
		missingDates[rawPanel.Coverage.TargetDate] = true
	}
	for _, d := range cal {
		if opts.EndDate != "" && d > opts.EndDate {
			continue
		}
		if missingDates[d] {
			availableWarmup = 0
		} else {
			availableWarmup++
		}
		if opts.StartDate != "" && d < opts.StartDate {
			continue
		}
		if sigStart == "" {
			sigStart = d
		}
		sigEnd = d
		sigDays++
	}
	if sigStart == "" && len(cal) > 0 {
		sigStart = cal[0]
		if opts.StartDate != "" && opts.StartDate > sigStart {
			sigStart = opts.StartDate
		}
	}
	if sigEnd == "" && len(cal) > 0 {
		sigEnd = cal[len(cal)-1]
		if opts.EndDate != "" && opts.EndDate < sigEnd {
			sigEnd = opts.EndDate
		}
	}

	res := &StudyResult{
		Expressions:      exprs,
		StartDate:        sigStart,
		EndDate:          sigEnd,
		TradingDays:      sigDays,
		RequiredBars:     maxReq,
		UniverseCount:    len(evalCodes),
		CooldownDays:     cooldown,
		PointInTimeQFQ:   true,
		EntryBenchmark:   "T+1 开盘模拟入场（剔除无成交与涨停开盘），持有期按链式复权计全收益",
		CalendarFallback: rawPanel.Coverage.CalendarFallback,
		MissingDates:     append([]string(nil), rawPanel.Coverage.MissingDates...),
	}
	if availableWarmup < maxReq {
		res.WarmupWarning = fmt.Sprintf("截至信号截止日有 %d 个连续归档交易日，公式完整预热需要 %d 日；回放按实际数据求值，递推指标可能存在预热偏差", availableWarmup, maxReq)
	}

	allHits := make([]StudyHit, 0, 256)

	type stockResult struct {
		counts       StudyResult
		hits         []StudyHit
		total        map[int]*horizonBucket
		years, dates map[string]*groupAccum
	}
	evaluateStock := func(code string) stockResult {
		res := &StudyResult{}
		allHits := make([]StudyHit, 0)
		byYearMap, byDateMap := map[string]*groupAccum{}, map[string]*groupAccum{}
		totalBuckets := make(map[int]*horizonBucket, len(horizons))
		for _, h := range horizons {
			totalBuckets[h] = &horizonBucket{}
		}
		s := rawPanel.ByCode[code]
		n := s.Len()
		lastAcceptedIdx := -cooldown - 1

		for t, sigDate := range s.Dates {
			if opts.StartDate != "" && sigDate < opts.StartDate {
				continue
			}
			if opts.EndDate != "" && sigDate > opts.EndDate {
				break
			}
			if math.IsNaN(s.Close[t]) || s.Close[t] <= 0 {
				continue
			}
			if opts.ExcludeST && t < len(s.IsST) && s.IsST[t] {
				continue
			}

			pairOutcome := EvalHit
			hasNonWarmupUnknown := false
			evs := make([]HitEvidence, 0, len(programs))
			var mergedKeyBars []KeyBarRef
			seenKB := map[string]bool{}
			triggerDate := sigDate

			// Build one point-in-time causal prefix of length maxReq ending at signal day t
			// so recursive/cumulative formulas share the exact same deterministic start rule
			// as live scanning (CausalWindow(evalDate, criteriaMaxBars)), independent of how
			// many extra lookback days were loaded for the study horizon.
			var pit *Series
			if len(programs) > 0 {
				pit = s.PointInTimeQFQ(t, maxReq)
			}
			for _, prog := range programs {
				if prog == nil {
					continue
				}
				sub := pit.WindowEndingAt(pit.Len()-1, prog.RequiredBars())
				outcome, ev := prog.evalEvidenceOnWindow(sub)
				//exhaustive:enforce
				switch outcome {
				case EvalMiss:
					pairOutcome = EvalMiss
				case EvalUnknown:
					if pairOutcome == EvalHit {
						pairOutcome = EvalUnknown
					}
					// 逐条件判断：若该公式自身已跨过其最小预热窗口仍输出 Unknown（例如缺历史股本），
					// 必须记为非预热数据缺口，避免被其它长窗口公式的 maxReq 掩盖。
					if t+1 >= prog.RequiredBars() {
						hasNonWarmupUnknown = true
					}
				case EvalHit:
					if pairOutcome == EvalHit && ev != nil {
						evs = append(evs, *ev)
						if triggerDate == sigDate && ev.TriggerDate != "" && ev.TriggerDate != sigDate {
							triggerDate = ev.TriggerDate
						}
						for _, kb := range ev.KeyBars {
							k := kb.Date + "|" + kb.Label
							if !seenKB[k] {
								seenKB[k] = true
								mergedKeyBars = append(mergedKeyBars, kb)
							}
						}
					}
				}
				if pairOutcome == EvalMiss {
					break
				}
			}
			if pairOutcome == EvalUnknown {
				if hasNonWarmupUnknown {
					res.UnknownPairs++
				}
				continue
			}
			res.EvaluatedPairs++
			if pairOutcome != EvalHit {
				continue
			}

			yearKey := sigDate
			if len(yearKey) >= 4 {
				yearKey = yearKey[:4]
			}
			res.RawSignals++
			getGroup(byYearMap, yearKey).raw++
			getGroup(byDateMap, sigDate).raw++

			// 单股冷却去重
			if t-lastAcceptedIdx < cooldown {
				continue
			}
			lastAcceptedIdx = t
			res.DedupSignals++
			getGroup(byYearMap, yearKey).dedup++
			getGroup(byDateMap, sigDate).dedup++

			hit := StudyHit{
				Code:        s.Code,
				Name:        s.Name,
				SignalDate:  sigDate,
				TriggerDate: triggerDate,
				SignalClose: s.Close[t],
				Evidence:    evs,
				KeyBars:     mergedKeyBars,
			}

			// T+1 开盘可交易性与持有期收益
			entryIdx := t + 1
			if entryIdx < n {
				hit.EntryDate = s.Dates[entryIdx]
			}
			entryState, reason := studyEntry(s, entryIdx)
			switch entryState {
			case entryPending:
				hit.EntryPending, hit.EntryNote = true, reason
				res.PendingCount++
				getGroup(byYearMap, yearKey).pending++
				getGroup(byDateMap, sigDate).pending++
			case entryExcluded:
				hit.UntradableReason = reason
				res.UntradableCount++
			}
			if entryState != entryEligible {
				allHits = append(allHits, hit)
				continue
			}

			entryOpen := s.Open[entryIdx]
			hit.EntryOpen = &entryOpen
			hit.Tradable = true
			res.TradableSignals++
			getGroup(byYearMap, yearKey).tradable++
			getGroup(byDateMap, sigDate).tradable++

			hit.Returns = make(map[int]float64, len(horizons))
			for _, h := range horizons {
				ret, ok := forwardTotalReturnPct(s, entryIdx, h)
				if !ok {
					continue
				}
				hit.Returns[h] = math.Round(ret*100) / 100
				mktRet := marketBaseline[sigDate][h]
				totalBuckets[h].rets = append(totalBuckets[h].rets, ret)
				totalBuckets[h].marketRets = append(totalBuckets[h].marketRets, mktRet)
				getGroup(byYearMap, yearKey).buckets[h].rets = append(getGroup(byYearMap, yearKey).buckets[h].rets, ret)
				getGroup(byYearMap, yearKey).buckets[h].marketRets = append(getGroup(byYearMap, yearKey).buckets[h].marketRets, mktRet)
				getGroup(byDateMap, sigDate).buckets[h].rets = append(getGroup(byDateMap, sigDate).buckets[h].rets, ret)
				getGroup(byDateMap, sigDate).buckets[h].marketRets = append(getGroup(byDateMap, sigDate).buckets[h].marketRets, mktRet)
			}
			allHits = append(allHits, hit)
		}
		return stockResult{counts: *res, hits: allHits, total: totalBuckets, years: byYearMap, dates: byDateMap}
	}
	results := make([]stockResult, len(evalCodes))
	workers := min(runtime.GOMAXPROCS(0), 8, len(evalCodes))
	if workers == 1 {
		for i, code := range evalCodes {
			results[i] = evaluateStock(code)
		}
	} else {
		var wg sync.WaitGroup
		for worker := 0; worker < workers; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := worker; i < len(evalCodes); i += workers {
					results[i] = evaluateStock(evalCodes[i])
				}
			}()
		}
		wg.Wait()
	}
	// Append in evalCodes order, preserving the original floating-point summation
	// order as well as hit/evidence order, independently of worker completion.
	for _, part := range results {
		res.UnknownPairs += part.counts.UnknownPairs
		res.EvaluatedPairs += part.counts.EvaluatedPairs
		res.RawSignals += part.counts.RawSignals
		res.DedupSignals += part.counts.DedupSignals
		res.PendingCount += part.counts.PendingCount
		res.UntradableCount += part.counts.UntradableCount
		res.TradableSignals += part.counts.TradableSignals
		allHits = append(allHits, part.hits...)
		for h, b := range part.total {
			totalBuckets[h].rets = append(totalBuckets[h].rets, b.rets...)
			totalBuckets[h].marketRets = append(totalBuckets[h].marketRets, b.marketRets...)
		}
		for _, groups := range []struct{ dst, src map[string]*groupAccum }{{byYearMap, part.years}, {byDateMap, part.dates}} {
			for key, g := range groups.src {
				dst := getGroup(groups.dst, key)
				dst.raw += g.raw
				dst.dedup += g.dedup
				dst.tradable += g.tradable
				dst.pending += g.pending
				for h, b := range g.buckets {
					dst.buckets[h].rets = append(dst.buckets[h].rets, b.rets...)
					dst.buckets[h].marketRets = append(dst.buckets[h].marketRets, b.marketRets...)
				}
			}
		}
	}

	buildStats := func(buckets map[int]*horizonBucket) []StudyHorizonStat {
		out := make([]StudyHorizonStat, 0, len(horizons))
		for _, h := range horizons {
			b := buckets[h]
			out = append(out, summarizeHorizon(h, b.rets, b.marketRets))
		}
		return out
	}

	res.Horizons = buildStats(totalBuckets)

	years := make([]string, 0, len(byYearMap))
	for y := range byYearMap {
		years = append(years, y)
	}
	sort.Strings(years)
	for _, y := range years {
		g := byYearMap[y]
		res.ByYear = append(res.ByYear, StudyGroupStat{
			Key: y, RawSignals: g.raw, DedupSignals: g.dedup, TradableHits: g.tradable, PendingCount: g.pending,
			Horizons: buildStats(g.buckets),
		})
	}

	sigDates := make([]string, 0, len(byDateMap))
	for d := range byDateMap {
		sigDates = append(sigDates, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(sigDates)))
	for _, d := range sigDates {
		g := byDateMap[d]
		res.BySignalDate = append(res.BySignalDate, StudyGroupStat{
			Key: d, RawSignals: g.raw, DedupSignals: g.dedup, TradableHits: g.tradable, PendingCount: g.pending,
			Horizons: buildStats(g.buckets),
		})
	}

	// 明细按信号日倒序、代码升序排列，最新命中在前
	sort.Slice(allHits, func(i, j int) bool {
		if allHits[i].SignalDate != allHits[j].SignalDate {
			return allHits[i].SignalDate > allHits[j].SignalDate
		}
		return allHits[i].Code < allHits[j].Code
	})
	if len(allHits) > maxHits {
		res.HitsTruncated = true
		res.Hits = allHits[:maxHits]
	} else {
		res.Hits = allHits
	}

	return res, nil
}

// Partial symbol/date coverage is allowed: unattached or missing facts stay
// unknown during evaluation. Snapshot scalars alone never qualify as history.
func panelHasShareCapital(panel *Panel) bool {
	if panel == nil {
		return false
	}
	for _, s := range panel.ByCode {
		if s != nil && s.Len() > 0 && len(s.Turnover) == s.Len() && len(s.FloatMV) == s.Len() && len(s.TotalMV) == s.Len() {
			return true
		}
	}
	return false
}

type studyEntryState uint8

const (
	entryPending studyEntryState = iota
	entryExcluded
	entryEligible
)

func studyEntry(s *Series, entryIdx int) (studyEntryState, string) {
	if entryIdx < 0 || entryIdx >= s.Len() {
		return entryPending, "本地尚无 T+1 行情"
	}
	open := s.Open[entryIdx]
	vol := s.Volume[entryIdx]
	if !math.IsNaN(vol) && vol <= 0 {
		return entryExcluded, "T+1 无成交"
	}
	if math.IsNaN(open) || open <= 0 || math.IsNaN(vol) {
		return entryPending, "缺少 T+1 开盘价或成交量"
	}
	if entryIdx < len(s.noPriceLimit) && s.noPriceLimit[entryIdx] {
		return entryEligible, ""
	}
	pc := s.PrevClose[entryIdx]
	if math.IsNaN(pc) || pc <= 0 || entryIdx >= len(s.IsST) {
		return entryPending, "缺少 T+1 昨收或 ST 状态"
	}
	name := ""
	if s.IsST[entryIdx] {
		name = "ST"
	}
	if market.AtLimitUp(open, pc, s.Code, name, s.Dates[entryIdx]) {
		return entryExcluded, "T+1 涨停开盘"
	}
	return entryEligible, ""
}

// forwardTotalReturnPct 计算从 entryIdx 当日开盘买入、持有 h 个交易日到 entryIdx+h 收盘的全收益（%）。
// 自动处理持有期内的除权除息（通过相邻交易日 Close vs PrevClose 的链式后复权因子）。
func forwardTotalReturnPct(s *Series, entryIdx, horizon int) (float64, bool) {
	if horizon <= 0 {
		return 0, false
	}
	exitIdx := entryIdx + horizon
	if entryIdx < 0 || exitIdx >= s.Len() {
		return 0, false
	}
	entryOpen := s.Open[entryIdx]
	exitClose := s.Close[exitIdx]
	if math.IsNaN(entryOpen) || entryOpen <= 0 || math.IsNaN(exitClose) || exitClose <= 0 {
		return 0, false
	}
	// 从 entryIdx 到 exitIdx 累积除权因子（后复权口径）
	hfqFactor := 1.0
	lastValidClose := s.Close[entryIdx]
	for i := entryIdx + 1; i <= exitIdx; i++ {
		c := s.Close[i]
		pc := s.PrevClose[i]
		if math.IsNaN(c) || c <= 0 {
			continue
		}
		if !math.IsNaN(lastValidClose) && lastValidClose > 0 && !math.IsNaN(pc) && pc > 0 {
			if math.Abs(lastValidClose-pc)/lastValidClose > 1e-4 {
				hfqFactor *= lastValidClose / pc
			}
		}
		lastValidClose = c
	}
	adjExit := exitClose * hfqFactor
	return (adjExit/entryOpen - 1.0) * 100.0, true
}

func computeEqualWeightMarketBaseline(rawPanel *Panel, codes []string, horizons []int, startDate, endDate string) map[string]map[int]float64 {
	type sumCnt struct {
		sum float64
		cnt int
	}
	acc := map[string]map[int]*sumCnt{}
	for _, code := range codes {
		s := rawPanel.ByCode[code]
		n := s.Len()
		for t := 0; t+1 < n; t++ {
			d := s.Dates[t]
			if startDate != "" && d < startDate {
				continue
			}
			if endDate != "" && d > endDate {
				break
			}
			if state, _ := studyEntry(s, t+1); state != entryEligible {
				continue
			}
			byH := acc[d]
			if byH == nil {
				byH = make(map[int]*sumCnt, len(horizons))
				for _, h := range horizons {
					byH[h] = &sumCnt{}
				}
				acc[d] = byH
			}
			for _, h := range horizons {
				if ret, ok := forwardTotalReturnPct(s, t+1, h); ok {
					byH[h].sum += ret
					byH[h].cnt++
				}
			}
		}
	}
	out := make(map[string]map[int]float64, len(acc))
	for d, byH := range acc {
		out[d] = make(map[int]float64, len(horizons))
		for _, h := range horizons {
			if sc := byH[h]; sc != nil && sc.cnt > 0 {
				out[d][h] = sc.sum / float64(sc.cnt)
			} else {
				out[d][h] = math.NaN()
			}
		}
	}
	return out
}

func summarizeHorizon(h int, rets, marketRets []float64) StudyHorizonStat {
	n := len(rets)
	if n == 0 {
		return StudyHorizonStat{Horizon: h}
	}
	sorted := make([]float64, n)
	copy(sorted, rets)
	sort.Float64s(sorted)

	wins := 0
	sum := 0.0
	for _, r := range rets {
		if r > 0 {
			wins++
		}
		sum += r
	}
	mean := sum / float64(n)

	mktSum := 0.0
	mktCnt := 0
	for _, mr := range marketRets {
		if !math.IsNaN(mr) {
			mktSum += mr
			mktCnt++
		}
	}
	mktMean := 0.0
	if mktCnt > 0 {
		mktMean = mktSum / float64(mktCnt)
	}

	round2 := func(v float64) float64 { return math.Round(v*100) / 100 }
	return StudyHorizonStat{
		Horizon:       h,
		Samples:       n,
		WinCount:      wins,
		WinRatePct:    round2(float64(wins) / float64(n) * 100.0),
		MeanPct:       round2(mean),
		MedianPct:     round2(market.QuantileOf(sorted, 0.50)),
		P10Pct:        round2(market.QuantileOf(sorted, 0.10)),
		P90Pct:        round2(market.QuantileOf(sorted, 0.90)),
		MarketMeanPct: round2(mktMean),
		ExcessMeanPct: round2(mean - mktMean),
	}
}
