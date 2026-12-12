package screener

import (
	"math"
	"strings"
	"testing"
)

func TestFocusedSourceSignalBlocks(t *testing.T) {
	for _, tc := range []struct {
		id, name, defaultExpr, lookbackExpr string
	}{
		{"td_bottom_signal", "顶底·底确认转折", "td_bottom_confirm > 0", "count(td_bottom_confirm > 0, 20) >= 1"},
		{"td_yellow_out_block", "顶底·黄转出警示", "td_yellow_out > 0", "count(td_yellow_out > 0, 20) >= 1"},
		{"pvol_liang_wang_block", "完美量能·250 日量王", "pvol_liang_wang > 0", "count(pvol_liang_wang > 0, 20) >= 1"},
		{"pvol_fake_yin_block", "完美量能·假阴真阳", "pvol_fake_yin > 0", "count(pvol_fake_yin > 0, 20) >= 1"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			block, ok := BlockByID(tc.id)
			if !ok || block.Name != tc.name || block.DefaultExpr != tc.defaultExpr {
				t.Fatalf("unexpected block metadata: %+v", block)
			}
			rule := ScreenRule{Field: "block", Value: tc.id, Value2: map[string]float64{"n": 20}}
			if expr, _, err := CompileBlockRule(rule); err != nil || expr != tc.lookbackExpr {
				t.Fatalf("20-day rule = %q, %v, want %q", expr, err, tc.lookbackExpr)
			}
			compileChartFormula(t, tc.lookbackExpr)
			for _, n := range []float64{0, 21} {
				rule.Value2 = map[string]float64{"n": n}
				if _, _, err := CompileBlockRule(rule); err == nil {
					t.Errorf("lookback %v must be rejected", n)
				}
			}
		})
	}
	for _, tc := range []struct {
		n    float64
		want string
	}{
		{1, "(td_bottom_confirm > 0 or td_weak_rec > 0)"},
		{5, "count((td_bottom_confirm > 0 or td_weak_rec > 0), 5) >= 1"},
	} {
		rule := ScreenRule{Field: "block", Value: "td_bottom_signal", Value2: map[string]float64{"n": tc.n, "include_weak_rec": 1}}
		if expr, _, err := CompileBlockRule(rule); err != nil || expr != tc.want {
			t.Fatalf("bottom rule with weak recovery = %q, %v, want %q", expr, err, tc.want)
		}
		compileChartFormula(t, tc.want)
	}
	if field, ok := FieldByID("td_orange"); !ok || field.Label != "底·蓝K(空头锁存)" {
		t.Fatalf("unexpected bear latch field: %+v", field)
	}
}

func TestSourceBlockOptionalFilters(t *testing.T) {
	check := func(t *testing.T, s *Series, id string, params map[string]float64, expr string, hits, misses []int) {
		t.Helper()
		rule := ScreenRule{Field: "block", Value: id, Value2: params}
		got, summary, err := CompileBlockRule(rule)
		if err != nil || got != expr || summary == "" {
			t.Fatalf("%s: expression %q, summary %q, error %v, want %q", id, got, summary, err, expr)
		}
		if id == "pvol_liang_wang_block" && params["exclude_prev_oneword"] == 1 && !strings.Contains(summary, "排除前日一字板") {
			t.Fatalf("%s summary omitted the filter: %q", id, summary)
		}
		prog := compileChartFormula(t, got)
		s = s.sliceBars(0, s.Len()) // Each fixture variant needs a fresh indicator cache.
		for _, i := range hits {
			if out := prog.EvalAtDate(s, s.Dates[i]); out != EvalHit {
				t.Errorf("%s bar %d = %v, want hit", id, i, out)
			}
		}
		for _, i := range misses {
			if out := prog.EvalAtDate(s, s.Dates[i]); out != EvalMiss {
				t.Errorf("%s bar %d = %v, want miss", id, i, out)
			}
		}
	}
	t.Run("量王", func(t *testing.T) {
		const id = "pvol_liang_wang_block"
		s := newWave2bIndicatorSeries(9)
		for i := range s.Volume {
			s.Volume[i], s.Amount[i] = 100, 100_000
		}
		s.High[4] = s.Low[4]
		s.Volume[5], s.Amount[5] = 500, 500_000
		s.Volume[7], s.Amount[7] = 900, 1_100_000
		check(t, s, id, map[string]float64{"n": 2}, "count(pvol_liang_wang > 0, 2) >= 1", []int{6, 8}, nil)
		check(t, s, id, map[string]float64{"n": 2, "exclude_prev_oneword": 1}, "count((pvol_liang_wang > 0 and ref(high, 1) > ref(low, 1)), 2) >= 1", []int{8}, []int{6})
	})
	t.Run("假阴真阳", func(t *testing.T) {
		const id = "pvol_fake_yin_block"
		s := &Series{
			Dates: makeStudyDates(6),
			Open:  []float64{100, 104, 109, 106, 109, 108},
			Close: []float64{100, 101, 104, 105, 108, 108},
		}
		check(t, s, id, nil, "pvol_fake_yin > 0", []int{1, 2, 3, 4}, []int{5})
		check(t, s, id, map[string]float64{"min_pct": 2}, "(pvol_fake_yin > 0 and pct >= 2)", []int{2, 4}, []int{1, 3})
		check(t, s, id, map[string]float64{"max_drop_pct": 2}, "(pvol_fake_yin > 0 and open > 0 and (open - close) / open * 100 <= 2)", []int{3, 4}, []int{1, 2})
		check(t, s, id, map[string]float64{"n": 2, "min_pct": 2, "max_drop_pct": 2},
			"count((pvol_fake_yin > 0 and pct >= 2 and open > 0 and (open - close) / open * 100 <= 2), 2) >= 1", []int{4, 5}, []int{2, 3})
	})
	t.Run("箱体突破", func(t *testing.T) {
		const id = "boxz_breakout_block"
		s := newWave2bIndicatorSeries(26)
		for i := range s.Close {
			s.Open[i], s.High[i], s.Low[i], s.Close[i], s.Volume[i] = 100, 101, 99, 100, 100
		}
		s.Open[21], s.High[21], s.Close[21], s.Volume[21] = 108, 109, 107, 400
		check(t, s, id, nil, "count(boxz_breakout > 0, 5) >= 1", []int{25}, nil)
		check(t, s, id, map[string]float64{"resonance": 1}, "count(boxz_resonance > 0, 5) >= 1", []int{25}, nil)
		check(t, s, id, map[string]float64{"require_yang": 1}, "count((boxz_breakout > 0 and close > open), 5) >= 1", nil, []int{25})
		params := map[string]float64{"resonance": 1, "require_yang": 1, "min_break_pct": 5}
		const expr = "count((boxz_resonance > 0 and close > open and close >= boxz_upper * 1.05), 5) >= 1"
		s.Open[21] = 100
		check(t, s, id, params, expr, []int{25}, nil)
		s.High[21], s.Close[21] = 103, 102
		check(t, s, id, params, expr, nil, []int{25})
	})
	t.Run("黄转出", func(t *testing.T) {
		const id = "td_yellow_out_block"
		s := newWave2bIndicatorSeries(26)
		for i := range s.Close {
			s.Open[i], s.Close[i] = 100, 100
		}
		s.Close[20] = 110
		const expr = "count((td_yellow_out > 0 and close < ma(close, 5)), 2) >= 1"
		params := map[string]float64{"n": 2, "require_below_ma5": 1}
		check(t, s, id, nil, "td_yellow_out > 0", []int{25}, nil)
		check(t, s, id, params, expr, nil, []int{25})
		s.Close[21] = 95
		check(t, s, id, params, expr, []int{21, 22}, nil)
	})
}

func TestPVOLHeapSurgeExcludesThresholdEquality(t *testing.T) {
	block, ok := BlockByID("pvol_heap_surge")
	if !ok {
		t.Fatal("missing pvol_heap_surge")
	}
	if block.DefaultExpr != "pvol_heap_wma5 > 2 and pvol_heap_wma5_up > 0" {
		t.Fatalf("unexpected expression %q", block.DefaultExpr)
	}
	prog := compileChartFormula(t, block.DefaultExpr)
	s := newWave2bIndicatorSeries(251)
	for i := range s.Amount {
		s.Amount[i] = 1220
	}
	last := s.Len() - 1
	for _, tc := range []struct {
		amount, ratio float64
		want          EvalOutcome
	}{{4970, 2.0, EvalMiss}, {4995, (1220*10.0 + 4995*5.0)/15 / ((1220*249.0 + 4995)/250), EvalHit}} {
		s.Amount[last] = tc.amount
		out := computeSourceIndicators(s)
		if ratio, up := out["pvol_heap_wma5"][last], out["pvol_heap_wma5_up"][last]; math.Abs(ratio-tc.ratio) > 1e-12 || up != 1 {
			t.Fatalf("fixture: heap ratio %v, up %v, want %v and 1", ratio, up, tc.ratio)
		}
		if got := prog.EvalAtDate(s.sliceBars(0, s.Len()), s.Dates[last]); got != tc.want {
			t.Errorf("heap ratio %v: got %v, want %v", tc.ratio, got, tc.want)
		}
	}
}

func TestFilteredFishGoldenCrossBlock(t *testing.T) {
	block, ok := BlockByID("fish_golden_cross")
	if !ok || block.DefaultExpr != "fish_gold > 0" || len(block.Params) != 3 {
		t.Fatalf("unexpected default block: %+v", block)
	}
	expr, summary, err := block.Compile(map[string]float64{"n": 5, "max_xys1": -0.5, "min_spread": 0.06})
	if err != nil || expr != "count(fish_gold > 0, 5) >= 1 and fish_xys1 <= -0.5 and (fish_xys1 - fish_xys2) >= 0.06" ||
		!strings.Contains(summary, "近 5 日") || !strings.Contains(summary, "当日开口差≥0.06") {
		t.Fatalf("fish block: %s, %s, %v", expr, summary, err)
	}
	if p := compileChartFormula(t, expr); p.RequiredBars() < cumulativeHistoryBars || p.UsesShareCapital() {
		t.Fatalf("fish block requirements: %d bars, share capital=%v", p.RequiredBars(), p.UsesShareCapital())
	}
}

func TestFieldCatalogIntegrity(t *testing.T) {
	all := Catalog()
	if len(all) < 70 {
		t.Fatalf("expected >= 70 fields across 6 domains, got %d", len(all))
	}
	ready := ReadyCatalog()
	if len(ready) < 50 {
		t.Fatalf("expected >= 50 ready Batch 1 fields, got %d", len(ready))
	}

	validDomains := map[string]bool{
		DomainQuoteValuation:   true,
		DomainFinancials:       true,
		DomainCapitalChips:     true,
		DomainTechnicalPattern: true,
		DomainSentimentPool:    true,
		DomainBasicEvents:      true,
	}
	validCadences := map[string]bool{
		CadenceRealtime: true, CadenceDaily: true, CadenceQuarterly: true, CadenceEvent: true,
	}
	validHist := map[string]bool{
		HistoryPointInTime: true, HistorySnapshotOnly: true,
	}
	validStatus := map[string]bool{
		FieldStatusReady: true, FieldStatusPlanned: true,
	}

	seen := map[string]bool{}
	domainCount := map[string]int{}
	for _, f := range all {
		if f.ID == "" || f.Label == "" {
			t.Fatalf("field missing id or label: %+v", f)
		}
		if seen[f.ID] {
			t.Fatalf("duplicate field id: %s", f.ID)
		}
		seen[f.ID] = true
		if !validDomains[f.Domain] {
			t.Fatalf("field %s invalid domain %q", f.ID, f.Domain)
		}
		domainCount[f.Domain]++
		if !validCadences[f.Cadence] {
			t.Fatalf("field %s invalid cadence %q", f.ID, f.Cadence)
		}
		if !validHist[f.HistoryMode] {
			t.Fatalf("field %s invalid historyMode %q", f.ID, f.HistoryMode)
		}
		if !validStatus[f.Status] {
			t.Fatalf("field %s invalid status %q", f.ID, f.Status)
		}
		if f.Dataset == "" {
			t.Fatalf("field %s missing dataset", f.ID)
		}
		if len(f.Ops) == 0 {
			t.Fatalf("field %s missing ops", f.ID)
		}
		if f.ExprIdent != "" && !allowedIdents[f.ExprIdent] {
			t.Fatalf("field %s declares ExprIdent %q which is missing from allowedIdents", f.ID, f.ExprIdent)
		}
		got, ok := FieldByID(f.ID)
		if !ok || got.ID != f.ID {
			t.Fatalf("FieldByID(%s) failed", f.ID)
		}
	}
	for d := range validDomains {
		if domainCount[d] == 0 {
			t.Fatalf("domain %s has 0 registered fields", d)
		}
	}
}

func TestPatternBlocksCompileAndParse(t *testing.T) {
	blocks := Blocks()
	if len(blocks) < 25 {
		t.Fatalf("expected >= 25 pattern blocks, got %d", len(blocks))
	}
	seen := map[string]bool{}
	for _, b := range blocks {
		if b.ID == "" || b.Name == "" || b.Category == "" {
			t.Fatalf("invalid block metadata: %+v", b)
		}
		if seen[b.ID] {
			t.Fatalf("duplicate block id: %s", b.ID)
		}
		seen[b.ID] = true
		if b.DefaultExpr == "" {
			t.Fatalf("block %s missing DefaultExpr", b.ID)
		}
		expr, summary, err := b.Compile(nil)
		if err != nil {
			t.Fatalf("block %s default compile failed: %v", b.ID, err)
		}
		if expr == "" || summary == "" {
			t.Fatalf("block %s empty expr or summary", b.ID)
		}
		prog, err := Compile(expr)
		if err != nil {
			t.Fatalf("block %s compiled invalid expr %q: %v", b.ID, expr, err)
		}
		if prog.UsesSnapshot() && b.HistoryMode == HistoryPointInTime {
			t.Fatalf("block %s claims point_in_time but expr %q uses snapshot", b.ID, expr)
		}
		got, ok := BlockByID(b.ID)
		if !ok || got.ID != b.ID {
			t.Fatalf("BlockByID(%s) failed", b.ID)
		}
	}

	// 验证自定义参数编译与越界拒绝
	maBlock, _ := BlockByID("ma_golden_cross")
	expr, summary, err := maBlock.Compile(map[string]float64{"fast": 10, "slow": 60})
	if err != nil || expr != "cross(ma(close, 10), ma(close, 60))" || summary != "MA10金叉MA60" {
		t.Fatalf("unexpected custom compile: expr=%q summary=%q err=%v", expr, summary, err)
	}
	if _, _, err := maBlock.Compile(map[string]float64{"fast": 30, "slow": 20}); err == nil {
		t.Fatalf("expected fast >= slow error")
	}
	if _, _, err := maBlock.Compile(map[string]float64{"fast": 999, "slow": 20}); err == nil {
		t.Fatalf("expected out-of-range param error")
	}
}

func TestConsecUpThresholdThroughEvalAtDate(t *testing.T) {
	// 连续 4 天收盘高于前收：通过公开 EvalAtDate 校验 consec_up >= 3 不会被 RequiredBars 截断为 2
	s := &Series{
		Code:      "sh600519",
		Dates:     []string{"2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20"},
		Open:      []float64{10.0, 10.0, 10.5, 11.0, 11.5},
		High:      []float64{10.2, 10.6, 11.1, 11.6, 12.1},
		Low:       []float64{9.9, 10.0, 10.4, 10.9, 11.4},
		Close:     []float64{10.0, 10.5, 11.0, 11.5, 12.0},
		PrevClose: []float64{10.2, 10.0, 10.5, 11.0, 11.5},
		Volume:    []float64{100, 100, 100, 100, 100},
		Amount:    []float64{1e5, 1e5, 1e5, 1e5, 1e5},
	}
	prog, err := Compile("consec_up >= 3")
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	if prog.RequiredBars() < 3 {
		t.Fatalf("consec_up RequiredBars()=%d, too small for >=3", prog.RequiredBars())
	}
	if out := prog.EvalAtDate(s, "2026-11-20"); out != EvalHit {
		t.Fatalf("expected EvalHit for 4-day up streak against consec_up >= 3, got %v", out)
	}
}

func TestM4AllFieldsReadyAndEvalHelpers(t *testing.T) {
	all := Catalog()
	ready := ReadyCatalog()
	if len(all) != len(ready) || len(ready) != 122 {
		t.Fatalf("expected all 122 fields ready, got total=%d ready=%d", len(all), len(ready))
	}

	// EvalIndexTagsRule: multi-label membership + per-index partial coverage Kleene semantics
	allCovered := []string{"沪深300", "中证500", "中证1000", "科创50", "创业板指"}
	partialCovered := []string{"沪深300"}
	if out, _ := EvalIndexTagsRule("沪深300,创业板指", allCovered, ScreenRule{Field: "index_tags", Op: "==", Value: "创业板指"}); out != EvalHit {
		t.Fatalf("expected EvalHit for multi-label ==, got %v", out)
	}
	if out, _ := EvalIndexTagsRule("沪深300,创业板指", allCovered, ScreenRule{Field: "index_tags", Op: "!=", Value: "科创50"}); out != EvalHit {
		t.Fatalf("expected EvalHit for multi-label !=, got %v", out)
	}
	if out, _ := EvalIndexTagsRule("", nil, ScreenRule{Field: "index_tags", Op: "==", Value: "沪深300"}); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown when constituents unloaded, got %v", out)
	}
	// Partial coverage (only 沪深300 loaded): querying uncovered 创业板指 on absent stock MUST be EvalUnknown!
	if out, _ := EvalIndexTagsRule("沪深300", partialCovered, ScreenRule{Field: "index_tags", Op: "!=", Value: "创业板指"}); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown for != uncovered index, got %v", out)
	}
	if out, _ := EvalIndexTagsRule("沪深300", partialCovered, ScreenRule{Field: "index_tags", Op: "==", Value: "创业板指"}); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown for == uncovered index, got %v", out)
	}
	if out, _ := EvalIndexTagsRule("沪深300", partialCovered, ScreenRule{Field: "index_tags", Op: "in", Value: []string{"中证500", "创业板指"}}); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown for in with uncovered indexes, got %v", out)
	}
	// Known positive hit still succeeds immediately even when other indexes weren't covered
	if out, _ := EvalIndexTagsRule("沪深300", partialCovered, ScreenRule{Field: "index_tags", Op: "in", Value: []string{"沪深300", "创业板指"}}); out != EvalHit {
		t.Fatalf("expected EvalHit for positive hit in partial coverage, got %v", out)
	}

	// EvalAbsentBoundedInt: 180d unlock window & TOP 100 hot rank + zero bound safety
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "unlock_days", Op: ">=", Value: 30}, 180, "ok"); out != EvalHit {
		t.Fatalf("expected EvalHit for absent unlock >= 30 within 180d, got %v", out)
	}
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "unlock_days", Op: ">=", Value: 250}, 180, "ok"); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown beyond 180d window, got %v", out)
	}
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "hot_rank", Op: "<=", Value: 50}, 100, "ok"); out != EvalMiss {
		t.Fatalf("expected EvalMiss for unranked stock against hot_rank <= 50, got %v", out)
	}
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "hot_rank", Op: "<=", Value: 50}, 15, "ok"); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown when contiguous hot_rank bound=15 < 50, got %v", out)
	}
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "hot_rank", Op: "<=", Value: 10}, 0, "ok"); out != EvalUnknown {
		t.Fatalf("expected EvalUnknown when bound==0, got %v", out)
	}
	if out, _ := EvalAbsentBoundedInt(ScreenRule{Field: "hot_rank", Op: "between", Value: 1, Value2: 100}, 100, "ok"); out != EvalMiss {
		t.Fatalf("expected EvalMiss for unranked stock against between 1..100, got %v", out)
	}

	// Expression bounded-absent parity (unlock_days >= 30, 30 <= unlock_days, hot_rank <= 20, general arithmetic stays unknown)
	sBound := &Series{
		Code:         "sh600519",
		Dates:        []string{"2026-11-24"},
		Open:         []float64{10},
		High:         []float64{11},
		Low:          []float64{9},
		Close:        []float64{10.5},
		PrevClose:    []float64{10},
		Volume:       []float64{100},
		Amount:       []float64{1e5},
		Scalars:      map[string]float64{},
		ScalarBounds: map[string]int{"unlock_days": 180, "hot_rank": 100},
	}
	for _, tc := range []struct {
		expr string
		want EvalOutcome
	}{
		{"unlock_days >= 30", EvalHit},
		{"30 <= unlock_days", EvalHit},
		{"unlock_days <= 30", EvalMiss},
		{"unlock_days >= 250", EvalUnknown},
		{"hot_rank <= 20", EvalMiss},
		{"hot_rank > 50", EvalHit},
		{"unlock_days + 10 >= 40", EvalUnknown},
	} {
		prog, err := Compile(tc.expr)
		if err != nil {
			t.Fatalf("compile %q: %v", tc.expr, err)
		}
		if got := prog.EvalAtDate(sBound, "2026-11-24"); got != tc.want {
			t.Fatalf("expr %q with ScalarBounds: got %v, want %v", tc.expr, got, tc.want)
		}
	}
}
