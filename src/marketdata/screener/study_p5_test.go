package screener

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"sort"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// Frozen from 2428918e: independent serial/cloning oracle for P5 parity.
func legacyP5PointInTimeQFQ(s *Series, endIdx, maxBars int) *Series {
	if s == nil || endIdx < 0 || endIdx >= len(s.Dates) {
		return nil
	}
	end := endIdx + 1
	start := s.windowStart(end, maxBars)
	n := end - start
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

func legacyP5RunStudy(rawPanel *Panel, programs []*Program, opts StudyOptions) (*StudyResult, error) {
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

	for _, code := range evalCodes {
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
				pit = legacyP5PointInTimeQFQ(s, t, maxReq)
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

func p5StudyPanel(stocks, bars int, mixed bool) *Panel {
	dates := makeStudyDates(bars)
	days := make([]DaySlice, bars)
	for i, date := range dates {
		rows := make([]market.TDXDailyRow, stocks)
		for j := range rows {
			price, prev := 100+float64(i)/10+float64(j), 100+float64(i-1)/10+float64(j)
			if mixed && j%3 == 0 && i >= bars/2 {
				price /= 2
				prev /= 2
			}
			rows[j] = market.TDXDailyRow{Market: "sh", Code: fmt.Sprintf("%06d", 600000+j), Name: "sample", Open: prev, High: price + 1, Low: prev - 1, Close: price, PrevClose: prev, Volume: 10000, AmountYuan: price * 10000}
			if mixed && j%3 == 1 && i == bars/3 {
				rows[j].Open, rows[j].High, rows[j].Low, rows[j].Volume = 0, 0, 0, 0
			}
		}
		days[i] = DaySlice{Date: date, Rows: rows}
	}
	return BuildPanelWithCalendar(dates, days, AdjustNone)
}

func BenchmarkStudy(b *testing.B) {
	panel := p5StudyPanel(128, 180, false)
	prog, err := Compile("close > ma(close, 20)")
	if err != nil {
		b.Fatal(err)
	}
	opts := StudyOptions{StartDate: panel.Coverage.TargetDates[120], EndDate: panel.Coverage.TargetDates[159], Horizons: []int{1, 3, 5}, MaxHits: 200}
	b.Run("RunStudy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := RunStudy(panel, []*Program{prog}, opts); err != nil {
				b.Fatal(err)
			}
		}
	})
	s := panel.ByCode["sh600000"]
	b.Run("PointInTimeQFQ", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if s.PointInTimeQFQ(159, 120).Len() != 120 {
				b.Fatal("window")
			}
		}
	})
}

// JSON cannot encode NaN. Preserve every numeric bit (including missing slots)
// in the parity projection, so mixed suspension/gap windows compare exactly.
func p5SeriesJSON(t *testing.T, s *Series) []byte {
	t.Helper()
	if s == nil {
		return []byte("null")
	}
	fields := map[string]any{"code": s.Code, "name": s.Name, "dates": s.Dates, "gaps": s.MarketGap, "suspended": s.Suspended, "st": s.IsST, "noLimit": s.noPriceLimit, "scalars": s.Scalars, "bounds": s.ScalarBounds}
	for name, values := range map[string][]float64{"open": s.Open, "high": s.High, "low": s.Low, "close": s.Close, "prev": s.PrevClose, "volume": s.Volume, "amount": s.Amount, "turnover": s.Turnover, "float_mv": s.FloatMV, "total_mv": s.TotalMV, "zt": s.IsZT, "dt": s.IsDT, "rawOpen": s.rawOpen, "rawHigh": s.rawHigh, "rawLow": s.rawLow, "rawClose": s.rawClose, "rawPrev": s.rawPrevClose} {
		var bits []uint64
		if values != nil {
			bits = make([]uint64, len(values))
		}
		for i, v := range values {
			bits[i] = math.Float64bits(v)
		}
		fields[name] = bits
	}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPointInTimeQFQFastPathLegacyParityAndReadonly(t *testing.T) {
	panel := p5StudyPanel(3, 80, true)
	plain := p5StudyPanel(1, 80, false).ByCode["sh600000"]
	plain.Turnover = make([]float64, plain.Len())
	plain.FloatMV = make([]float64, plain.Len())
	plain.TotalMV = make([]float64, plain.Len())
	for i := range plain.Turnover {
		plain.Turnover[i] = 3
		plain.FloatMV[i] = 1e9
		plain.TotalMV[i] = 2e9
	}
	gap := cloneSeries(plain, plain.Len())
	gap.MarketGap = make([]bool, gap.Len())
	gap.MarketGap[30] = true
	gap.Close[30] = math.NaN()
	invalidPrev := cloneSeries(plain, plain.Len())
	invalidPrev.PrevClose[40] = math.NaN()
	threshold := cloneSeries(plain, plain.Len())
	threshold.PrevClose[40] = threshold.Close[39] * (1 + 0.00009)
	for _, s := range []*Series{plain, panel.ByCode["sh600000"], panel.ByCode["sh600001"], gap, invalidPrev, threshold} {
		before := p5SeriesJSON(t, s)
		for end := 0; end < s.Len(); end++ {
			for _, bars := range []int{1, 20, 60, 0} {
				got, want := s.PointInTimeQFQ(end, bars), legacyP5PointInTimeQFQ(s, end, bars)
				if a, b := p5SeriesJSON(t, got), p5SeriesJSON(t, want); !bytes.Equal(a, b) {
					t.Fatalf("PIT mismatch %s end=%d bars=%d\n%s\n%s", s.Code, end, bars, a, b)
				}
			}
		}
		if !bytes.Equal(before, p5SeriesJSON(t, s)) {
			t.Fatal("PIT modified input bars")
		}
	}
	if plain.PointInTimeQFQ(-1, 20) != nil || plain.PointInTimeQFQ(plain.Len(), 20) != nil || (*Series)(nil).PointInTimeQFQ(0, 20) != nil {
		t.Fatal("invalid-window behavior changed")
	}
	view := plain.PointInTimeQFQ(59, 20)
	for _, pair := range [][2][]float64{{view.Open, plain.Open}, {view.High, plain.High}, {view.Low, plain.Low}, {view.Close, plain.Close}, {view.PrevClose, plain.PrevClose}, {view.Volume, plain.Volume}, {view.Amount, plain.Amount}, {view.Turnover, plain.Turnover}, {view.FloatMV, plain.FloatMV}, {view.TotalMV, plain.TotalMV}, {view.IsZT, plain.IsZT}, {view.IsDT, plain.IsDT}, {view.rawClose, plain.rawClose}} {
		if &pair[0][0] != &pair[1][40] {
			t.Fatal("unchanged window copied a slice")
		}
	}
	before := p5SeriesJSON(t, plain)
	for _, expr := range []string{"close > ma(close, 20)", "-close < 0", "pct_20d > 0", "cross(close, ma(close, 5))", "pvol_vol_ratio1 >= 0", "turnover > 0"} {
		prog, err := Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		fast := plain.PointInTimeQFQ(79, prog.RequiredBars())
		slow := legacyP5PointInTimeQFQ(plain, 79, prog.RequiredBars())
		got, ev := prog.evalEvidenceOnWindow(fast)
		want, expected := prog.evalEvidenceOnWindow(slow)
		if got != want || !reflect.DeepEqual(ev, expected) {
			t.Fatalf("evaluation parity: %s", expr)
		}
	}
	if !bytes.Equal(before, p5SeriesJSON(t, plain)) {
		t.Fatal("evidence evaluation mutated shared input")
	}
}

func TestRunStudyParallelLegacyJSONParity(t *testing.T) {
	panel := p5StudyPanel(18, 100, true)
	// Include a true archive gap as well as corporate actions and suspensions.
	s := panel.ByCode["sh600005"]
	s.MarketGap[50] = true
	s.Close[50] = math.NaN()
	prog, err := Compile("close > ma(close, 10)")
	if err != nil {
		t.Fatal(err)
	}
	opts := StudyOptions{StartDate: panel.Coverage.TargetDates[20], EndDate: panel.Coverage.TargetDates[99], Horizons: []int{1, 3, 5}, CooldownDays: 4, MaxHits: 10000, MatchStock: func(code string) bool { return code < "sh600009" }}
	expected, err := legacyP5RunStudy(panel, []*Program{prog}, opts)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	// Establish that excluded stocks really affect the full-market excess return.
	scoped := &Panel{ByCode: map[string]*Series{}, Coverage: panel.Coverage}
	for code, s := range panel.ByCode {
		if opts.MatchStock(code) {
			scoped.ByCode[code] = s
		}
	}
	scopedResult, err := legacyP5RunStudy(scoped, []*Program{prog}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(expected.Horizons, scopedResult.Horizons) {
		t.Fatal("fixture must distinguish full-market and scope baselines")
	}
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	for _, cpus := range []int{1, 2, 4, 8} {
		runtime.GOMAXPROCS(cpus)
		for repeat := 0; repeat < 5; repeat++ {
			got, err := RunStudy(panel, []*Program{prog}, opts)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(actual, want) {
				t.Fatalf("serial/parallel JSON differs at cpus=%d repeat=%d", cpus, repeat)
			}
		}
	}
}
