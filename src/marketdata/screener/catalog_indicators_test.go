package screener

import (
	"math"
	"slices"
	"testing"
	"time"
)

// 观澜原式及通用超级图表目录字段。
var wave2bGuanlanFieldIDs = []string{
	"td_yellow", "td_yellow_out", "td_orange", "td_bottom_confirm", "td_weak_rec",
	"boxz_breakout", "boxz_resonance", "boxz_width_pct", "boxz_flat", "boxz_tight", "boxz_frozen_upper",
	"pvol_heap_wma5", "pvol_is_heap", "pvol_liang_wang", "pvol_fake_yin", "pvol_amo_new_high",
	"pvol_v5_up", "pvol_v5_dn", "pvol_v2_up", "pvol_v2_dn", "pvol_shrink", "pvol_vol_yin_y", "pvol_heap_wma5_up",
	"fish_xys1", "fish_xys2", "fish_cys13", "fish_level", "fish_big_fish", "fish_gold", "fish_xyshsl",
}

var wave2bAllFieldIDs = append(slices.Clone(wave2bGuanlanFieldIDs), "supertrend_dir")

var wave2bFieldChartOverlay = map[string]string{
	"td_yellow": "tdSignal", "td_yellow_out": "tdSignal", "td_orange": "tdSignal", "td_bottom_confirm": "tdSignal",
	"td_weak_rec":   "tdSignal",
	"boxz_breakout": "boxZ", "boxz_resonance": "boxZ", "boxz_width_pct": "boxZ",
	"boxz_flat": "boxZ", "boxz_tight": "boxZ", "boxz_frozen_upper": "boxZ",
	"supertrend_dir": "supertrend",
}

var wave2bFieldChartPane = map[string]string{
	"pvol_heap_wma5": "perfectVol", "pvol_is_heap": "perfectVol", "pvol_liang_wang": "perfectVol", "pvol_fake_yin": "perfectVol", "pvol_amo_new_high": "perfectVol",
	"pvol_v5_up": "perfectVol", "pvol_v5_dn": "perfectVol", "pvol_v2_up": "perfectVol", "pvol_v2_dn": "perfectVol",
	"pvol_shrink": "perfectVol", "pvol_vol_yin_y": "perfectVol", "pvol_heap_wma5_up": "perfectVol",
	"fish_xys1": "fish", "fish_xys2": "fish", "fish_cys13": "fish", "fish_level": "fish", "fish_big_fish": "fish", "fish_gold": "fish", "fish_xyshsl": "fish",
}

var wave2bBlockIDs = []string{
	"td_yellow_trend", "td_yellow_out_block", "td_bottom_signal", "boxz_breakout_block", "pvol_heap_surge",
	"pvol_liang_wang_block", "pvol_fake_yin_block", "fish_golden_cross", "fish_big_fish_block",
	"supertrend_bull", "vwap_above", "donchian_breakout", "bbi_bull_turn", "dmi_bull_strength", "cci_oversold_rebound",
}

// TestCatalogIndicatorsNewFieldsReadyWithGlossary 断言 Wave 2B 新增字段全部 ready、
// point_in_time、带非空术语摘要与正确的 ChartOverlay/ChartPane，且观澜 5 组原式全带防误读红线。
func TestCatalogIndicatorsNewFieldsReadyWithGlossary(t *testing.T) {
	byID := map[string]FieldDef{}
	for _, f := range Catalog() {
		byID[f.ID] = f
	}
	ready := map[string]FieldDef{}
	for _, f := range ReadyCatalog() {
		ready[f.ID] = f
	}

	for _, id := range wave2bAllFieldIDs {
		f, ok := byID[id]
		if !ok {
			t.Fatalf("field %s missing from Catalog()", id)
		}
		if _, ok := ready[id]; !ok {
			t.Fatalf("field %s missing from ReadyCatalog()", id)
		}
		if f.Status != FieldStatusReady {
			t.Fatalf("field %s status = %q, want ready", id, f.Status)
		}
		if f.HistoryMode != HistoryPointInTime {
			t.Fatalf("field %s historyMode = %q, want point_in_time", id, f.HistoryMode)
		}
		if f.Glossary == nil || f.Glossary.Summary == "" {
			t.Fatalf("field %s missing non-empty glossary summary", id)
		}
		if want, ok := wave2bFieldChartOverlay[id]; ok {
			if f.ChartOverlay != want {
				t.Fatalf("field %s chartOverlay = %q, want %q", id, f.ChartOverlay, want)
			}
			if f.ChartPane != "" {
				t.Fatalf("field %s unexpected chartPane %q", id, f.ChartPane)
			}
		} else if want, ok := wave2bFieldChartPane[id]; ok {
			if f.ChartPane != want {
				t.Fatalf("field %s chartPane = %q, want %q", id, f.ChartPane, want)
			}
			if f.ChartOverlay != "" {
				t.Fatalf("field %s unexpected chartOverlay %q", id, f.ChartOverlay)
			}
		}
	}
	for _, id := range wave2bGuanlanFieldIDs {
		f := byID[id]
		if f.Glossary.Caveat == "" {
			t.Fatalf("guanlan field %s missing non-empty glossary caveat", id)
		}
		if f.ExprIdent != id || f.Layer != "L2" || f.Cadence != CadenceDaily || f.Dataset != DatasetTDXDaily {
			t.Fatalf("guanlan field %s has incorrect expression or dataset metadata: %+v", id, f)
		}
	}
	gold, ok := TermGlossaryLookup("fish_gold")
	if !ok || gold.Origin != GlossaryOriginEnhanced || byID["fish_gold"].Kind != "bool" {
		t.Fatalf("effective golden-cross catalog or glossary is missing: %+v", gold)
	}
}

// TestCatalogIndicatorsGlossaryDeepCopy 断言 FieldByID 每次返回独立的术语词条深拷贝。
func TestCatalogIndicatorsGlossaryDeepCopy(t *testing.T) {
	a, ok := FieldByID("td_yellow")
	if !ok || a.Glossary == nil {
		t.Fatal("td_yellow missing or glossary absent")
	}
	a.Glossary.Summary = "MUTATED"
	c, _ := FieldByID("td_yellow")
	if c.Glossary == nil || c.Glossary.Summary == "MUTATED" {
		t.Fatal("FieldByID returned a shared glossary pointer")
	}
}

// TestPatternBlocksIndicatorsNewBlocksWithGlossary 断言指标积木全部存在于 Blocks()，
// 且带非空术语摘要与 ChartOverlay/ChartPane。
func TestPatternBlocksIndicatorsNewBlocksWithGlossary(t *testing.T) {
	byID := map[string]PatternBlock{}
	for _, b := range Blocks() {
		byID[b.ID] = b
	}
	for _, id := range wave2bBlockIDs {
		b, ok := byID[id]
		if !ok {
			t.Fatalf("block %s missing from Blocks()", id)
		}
		if b.Glossary == nil || b.Glossary.Summary == "" {
			t.Fatalf("block %s missing non-empty glossary summary", id)
		}
		if b.ChartOverlay == "" && b.ChartPane == "" {
			t.Fatalf("block %s missing chartOverlay/chartPane", id)
		}
	}
}

// TestPatternBlocksIndicatorsAllCompileAndRequireHistory 遍历全部积木（旧 + 新），
// 实测默认表达式零错误编译且 RequiredBars >= 1。
func TestPatternBlocksIndicatorsAllCompileAndRequireHistory(t *testing.T) {
	for _, b := range Blocks() {
		expr, summary, err := b.Compile(nil)
		if err != nil {
			t.Fatalf("block %s default compile failed: %v", b.ID, err)
		}
		if expr == "" || summary == "" {
			t.Fatalf("block %s empty expr/summary", b.ID)
		}
		prog, err := Compile(expr)
		if err != nil {
			t.Fatalf("block %s compiled invalid expr %q: %v", b.ID, expr, err)
		}
		if prog.RequiredBars() < 1 {
			t.Fatalf("block %s RequiredBars() < 1", b.ID)
		}
	}
}

// TestPatternBlocksIndicatorsDefaultExprsEvalWithoutPanic 用确定性 360 根序列实跑指标积木默认表达式，
// 确认求值无 panic、返回合法三态结果，且末根数据已充分预热可判定。
func TestPatternBlocksIndicatorsDefaultExprsEvalWithoutPanic(t *testing.T) {
	s := newWave2bIndicatorSeries(360)
	for _, id := range wave2bBlockIDs {
		b, ok := BlockByID(id)
		if !ok {
			t.Fatalf("block %s missing", id)
		}
		expr, _, err := b.Compile(nil)
		if err != nil {
			t.Fatalf("block %s compile: %v", id, err)
		}
		prog, err := Compile(expr)
		if err != nil {
			t.Fatalf("block %s Compile(%q): %v", id, expr, err)
		}
		matched, known := prog.EvalSeries(s)
		if len(matched) != s.Len() || len(known) != s.Len() {
			t.Fatalf("block %s EvalSeries returned wrong lengths", id)
		}
		outcome := prog.EvalAtDate(s, s.Dates[len(s.Dates)-1])
		if outcome != EvalHit && outcome != EvalMiss && outcome != EvalUnknown {
			t.Fatalf("block %s unexpected outcome %v", id, outcome)
		}
		if !known[len(known)-1] {
			t.Fatalf("block %s last bar not known (expr %q)", id, expr)
		}
	}
}

// newWave2bIndicatorSeries 构造一只确定性的 360 根日线样本（含原始量价与换手率），
// 覆盖 pvol/fish/scap 等源指标的完整预热窗口。
func newWave2bIndicatorSeries(n int) *Series {
	s := &Series{
		Code:         "sh600000",
		Name:         "测试样本",
		Dates:        make([]string, n),
		Open:         make([]float64, n),
		High:         make([]float64, n),
		Low:          make([]float64, n),
		Close:        make([]float64, n),
		PrevClose:    make([]float64, n),
		Volume:       make([]float64, n),
		Amount:       make([]float64, n),
		Turnover:     make([]float64, n),
		rawOpen:      make([]float64, n),
		rawHigh:      make([]float64, n),
		rawLow:       make([]float64, n),
		rawClose:     make([]float64, n),
		rawPrevClose: make([]float64, n),
		IsST:         make([]bool, n),
	}
	prev := 10.0
	for i := 0; i < n; i++ {
		s.Dates[i] = time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(time.DateOnly)
		o := prev * (1 + 0.004*math.Sin(float64(i)*0.7))
		c := o * (1 + 0.006*math.Sin(float64(i)*0.31) + 0.001)
		h := math.Max(o, c) * 1.008
		l := math.Min(o, c) * 0.992
		v := 100000.0 + float64(i%13)*1500.0
		s.Open[i], s.High[i], s.Low[i], s.Close[i] = o, h, l, c
		s.PrevClose[i] = prev
		s.Volume[i] = v
		s.Amount[i] = c * v * 100
		s.Turnover[i] = 1.5 + 1.0*math.Sin(float64(i)*0.13)
		s.rawOpen[i], s.rawHigh[i], s.rawLow[i], s.rawClose[i], s.rawPrevClose[i] = o, h, l, c, prev
		s.IsST[i] = false
		prev = c
	}
	return s
}

func TestIndicatorFieldRuleRejectsInvalidThreshold(t *testing.T) {
	cases := []struct {
		name string
		rule ScreenRule
	}{
		{"non_numeric_threshold", ScreenRule{ID: "r1", Field: "boxz_width_pct", Op: ">", Value: "abc", Enabled: true}},
		{"between_missing_upper", ScreenRule{ID: "r2", Field: "boxz_width_pct", Op: "between", Value: 5, Enabled: true}},
		{"invalid_bool_threshold", ScreenRule{ID: "r3", Field: "boxz_breakout", Op: "==", Value: "maybe", Enabled: true}},
		{"invalid_bool_number_2", ScreenRule{ID: "r3b", Field: "boxz_breakout", Op: "==", Value: float64(2), Enabled: true}},
		{"invalid_bool_number_neg", ScreenRule{ID: "r3c", Field: "boxz_breakout", Op: "==", Value: -1, Enabled: true}},
		{"custom_missing_threshold", ScreenRule{ID: "r4", Field: "custom.demo.out1", Op: ">=", Value: "", Enabled: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := ScreenSpec{
				Scope: ScreenScope{Kind: "codes", Codes: []string{"sh600000"}},
				Rules: []ScreenRule{tc.rule},
			}
			if _, matched, err := CompileIndicatorFieldRule(tc.rule); !matched || err == nil {
				t.Fatalf("CompileIndicatorFieldRule(%s) expected matched=true & error, got matched=%v err=%v", tc.name, matched, err)
			}
			if draft := ValidateDraft(spec); draft.Valid {
				t.Fatalf("ValidateDraft(%s) must reject invalid threshold", tc.name)
			}
			if _, _, err := CompileStudySpec(spec, nil); err == nil {
				t.Fatalf("CompileStudySpec(%s) must not silently drop invalid indicator rule", tc.name)
			}
		})
	}
}

func TestStudyHistoryCumulativeMatchesLiveWindow(t *testing.T) {
	s := newWave2bIndicatorSeries(310)
	panel := &Panel{
		ByCode:   map[string]*Series{s.Code: s},
		Coverage: PanelCoverage{TargetDates: append([]string(nil), s.Dates...)},
	}
	progCount, err := Compile("count(close > 0, 0) > 250")
	if err != nil {
		t.Fatal(err)
	}
	lastDate := s.Dates[len(s.Dates)-1]

	// 1. 单独运行 count(close>0, 0) > 250（maxReq=250）：扫描因果窗口(250)与历史回放均须一致判未命中
	if got := progCount.EvalAtDate(s.CausalWindow(lastDate, progCount.RequiredBars()), lastDate); got != EvalMiss {
		t.Fatalf("live CausalWindow(250) on 310 bars = %v, want EvalMiss", got)
	}
	resSingle, err := RunStudy(panel, []*Program{progCount}, StudyOptions{
		StartDate: lastDate,
		EndDate:   lastDate,
		Horizons:  []int{1},
	})
	if err != nil {
		t.Fatalf("RunStudy single failed: %v", err)
	}
	if resSingle.RawSignals != 0 {
		t.Fatalf("RunStudy single on 310 bars RawSignals = %d, want 0 (matching live 250-bar window)", resSingle.RawSignals)
	}

	// 2. 与 ma(close, 280) > 0 组合（maxReq=280）：扫描因果窗口(280)与历史回放均须一致命中
	progMA280, err := Compile("ma(close, 280) > 0")
	if err != nil {
		t.Fatal(err)
	}
	if got := progCount.EvalAtDate(s.CausalWindow(lastDate, progMA280.RequiredBars()), lastDate); got != EvalHit {
		t.Fatalf("live CausalWindow(280) on 310 bars = %v, want EvalHit", got)
	}
	resPair, err := RunStudy(panel, []*Program{progCount, progMA280}, StudyOptions{
		StartDate: lastDate,
		EndDate:   lastDate,
		Horizons:  []int{1},
	})
	if err != nil {
		t.Fatalf("RunStudy pair failed: %v", err)
	}
	if resPair.RawSignals != 1 {
		t.Fatalf("RunStudy pair on 310 bars RawSignals = %d, want 1 (matching live 280-bar window)", resPair.RawSignals)
	}
}
