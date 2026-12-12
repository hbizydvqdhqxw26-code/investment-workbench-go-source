package screener

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNormalizeSpecSyncsExcludeAndCodes(t *testing.T) {
	spec := NormalizeSpec(ScreenSpec{
		Scope:     ScreenScope{Codes: []string{"600519", "SH600519", "000001.SZ", "invalid"}},
		ExcludeST: true,
		Exclude:   ScreenExclusions{ExcludeBoards: []string{"北交所", "科创板", "北交所"}, ExcludeNewDays: -5},
		Rules:     []ScreenRule{{Field: "change_pct", Op: ">=", Value: 3, Enabled: true}},
		RuleGroups: []ScreenRuleGroup{
			{Logic: "OR", Enabled: true, Rules: []ScreenRule{{Field: "roe", Op: ">=", Value: 15, Enabled: true}}},
		},
	})
	if spec.Scope.Kind != "codes" {
		t.Fatalf("expected inferred scope kind=codes, got %q", spec.Scope.Kind)
	}
	if len(spec.Scope.Codes) != 2 || spec.Scope.Codes[0] != "sh600519" || spec.Scope.Codes[1] != "sz000001" {
		t.Fatalf("unexpected canonical codes: %+v", spec.Scope.Codes)
	}
	if !spec.Exclude.ExcludeST || !spec.ExcludeST {
		t.Fatalf("expected bidirectional excludeSt sync")
	}
	if spec.Exclude.ExcludeNewDays != 0 {
		t.Fatalf("negative excludeNewDays should clamp to 0, got %d", spec.Exclude.ExcludeNewDays)
	}
	if len(spec.Exclude.ExcludeBoards) != 2 || spec.Exclude.ExcludeBoards[0] != "北交所" || spec.Exclude.ExcludeBoards[1] != "科创板" {
		t.Fatalf("unexpected excludeBoards: %+v", spec.Exclude.ExcludeBoards)
	}
	if spec.RuleGroups[0].Logic != "or" || spec.RuleGroups[0].ID == "" || spec.RuleGroups[0].Rules[0].ID == "" {
		t.Fatalf("rule group normalization failed: %+v", spec.RuleGroups[0])
	}
}

func TestValidateDraftAndHistoryCompatibility(t *testing.T) {
	// 1. 合法可历史回放草案：codes + block + OR 组 + sortExpr + groupBy
	v := ValidateDraft(ScreenSpec{
		Name:    "量价金叉或低位连阳",
		Scope:   ScreenScope{Kind: "codes", Codes: []string{"600519", "000001"}},
		Exclude: ScreenExclusions{ExcludeST: true, ExcludeBoards: []string{"北交所"}},
		Rules: []ScreenRule{
			{ID: "b1", Field: "block", Op: "eval", Value: map[string]any{"id": "ma_golden_cross", "params": map[string]any{"fast": 5, "slow": 20}}, Enabled: true},
		},
		RuleGroups: []ScreenRuleGroup{
			{
				ID:      "g_or",
				Logic:   "or",
				Enabled: true,
				Rules: []ScreenRule{
					{ID: "r_pct", Field: "pct_5d", Op: ">=", Value: 5, Enabled: true},
					{ID: "r_up", Field: "consec_up", Op: ">=", Value: 3, Enabled: true},
				},
			},
		},
		SortExpr: "close / ma(close, 20)",
		GroupBy:  "industry",
	})
	if !v.Valid || len(v.Errors) > 0 {
		t.Fatalf("expected valid draft, got errors=%v", v.Errors)
	}
	if !v.HistoryCompatible {
		t.Fatalf("expected historyCompatible=true, blockers=%v", v.HistoryBlockers)
	}
	if len(v.CompiledBlocks) != 1 || v.CompiledBlocks[0].BlockID != "ma_golden_cross" {
		t.Fatalf("expected compiled block preview, got %+v", v.CompiledBlocks)
	}
	if v.RequiredBars < 30 {
		t.Fatalf("expected requiredBars >= 30 (from consec_up), got %d", v.RequiredBars)
	}

	// 2. snapshot_only 字段应标 historyCompatible=false，但仍 valid=true
	vSnap := ValidateDraft(ScreenSpec{
		Rules: []ScreenRule{
			{ID: "r_roe", Field: "roe", Op: ">=", Value: 15, Enabled: true},
		},
	})
	if !vSnap.Valid {
		t.Fatalf("roe draft should be valid, errors=%v", vSnap.Errors)
	}
	if vSnap.HistoryCompatible || len(vSnap.HistoryBlockers) == 0 {
		t.Fatalf("roe draft must be marked historyCompatible=false with blocker")
	}

	// 3. 未知字段 + 非法 sortExpr + 非法 groupBy -> valid=false
	vBad := ValidateDraft(ScreenSpec{
		Rules:    []ScreenRule{{ID: "r_bad", Field: "nonexistent_metric", Op: ">=", Value: 1, Enabled: true}},
		SortExpr: "unknown_ident + 1",
		GroupBy:  "bad_dim",
	})
	if vBad.Valid || len(vBad.Errors) < 3 {
		t.Fatalf("expected invalid draft with >=3 errors, got valid=%v errors=%v", vBad.Valid, vBad.Errors)
	}
}

func TestEvalValueAtDateAndUsedIdents(t *testing.T) {
	prog, err := Compile("close / ma(close, 3) + roe * 0")
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	idents := prog.UsedIdents()
	if len(idents) != 2 || idents[0] != "close" || idents[1] != "roe" {
		t.Fatalf("unexpected UsedIdents: %v", idents)
	}

	s := &Series{
		Code:  "sh600001",
		Dates: []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13"},
		Close: []float64{10, 12, 14, 16},
		Scalars: map[string]float64{
			"roe": 15,
		},
	}
	v, ok := prog.EvalValueAtDate(s, "2026-11-13")
	if !ok {
		t.Fatalf("expected valid numeric eval")
	}
	// ma(close, 3) on [12, 14, 16] = 14 -> 16/14
	want := 16.0 / 14.0
	if math.Abs(v-want) > 1e-9 {
		t.Fatalf("EvalValueAtDate = %v, want %v", v, want)
	}
	if _, okMissing := prog.EvalValueAtDate(s, "2026-11-20"); okMissing {
		t.Fatalf("missing target date must return ok=false")
	}
}

func TestCompileStudySpecSupportsCodesExcludeBoardsAndOrGroup(t *testing.T) {
	progs, matchFn, err := CompileStudySpec(ScreenSpec{
		Scope:   ScreenScope{Kind: "codes", Codes: []string{"600519", "688001", "000001"}},
		Exclude: ScreenExclusions{ExcludeBoards: []string{"科创板"}},
		Rules: []ScreenRule{
			{ID: "r1", Field: "turnover", Op: ">=", Value: 3, Enabled: true},
		},
		RuleGroups: []ScreenRuleGroup{
			{
				ID:      "g_or",
				Logic:   "or",
				Enabled: true,
				Rules: []ScreenRule{
					{ID: "o1", Field: "change_pct", Op: ">=", Value: 5, Enabled: true},
					{ID: "o2", Field: "consec_up", Op: ">=", Value: 3, Enabled: true},
				},
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("CompileStudySpec failed: %v", err)
	}
	if len(progs) != 2 {
		t.Fatalf("expected 2 compiled programs (1 AND + 1 OR group), got %d", len(progs))
	}
	if !strings.Contains(progs[1].Source, " or ") {
		t.Fatalf("expected OR group compiled expression, got %q", progs[1].Source)
	}
	if matchFn == nil {
		t.Fatalf("expected matchStock filter for codes + excludeBoards")
	}
	if !matchFn("sh600519") || !matchFn("sz000001") || matchFn("sh688001") || matchFn("sh600000") {
		t.Fatalf("unexpected matchStock behavior")
	}

	// ExcludeSuspended 必须由共享编译器统一下推为 volume > 0，桌面与 CLI/MCP 同口径
	suspProgs, _, err := CompileStudySpec(ScreenSpec{
		Exclude: ScreenExclusions{ExcludeSuspended: true},
		Rules:   []ScreenRule{{ID: "r1", Field: "price", Op: ">", Value: 0, Enabled: true}},
	}, nil)
	if err != nil {
		t.Fatalf("CompileStudySpec with excludeSuspended failed: %v", err)
	}
	foundVolGuard := false
	for _, p := range suspProgs {
		if strings.TrimSpace(p.Source) == "volume > 0" {
			foundVolGuard = true
		}
	}
	if !foundVolGuard {
		t.Fatalf("expected shared CompileStudySpec to push down 'volume > 0' for excludeSuspended, got %+v", suspProgs)
	}

	// ExcludeNewDays 必须显式报错，绝不静默丢弃
	if _, _, err := CompileStudySpec(ScreenSpec{
		Exclude: ScreenExclusions{ExcludeNewDays: 60},
		Rules:   []ScreenRule{{ID: "r1", Field: "change_pct", Op: ">=", Value: 3, Enabled: true}},
	}, nil); err == nil {
		t.Fatalf("expected error for excludeNewDays in study mode")
	}
}

func TestEvalRuleGroupsWithFunnelKleeneAndOr(t *testing.T) {
	// 5 只候选股：
	// 0: r1=Hit,     o1=Miss,    o2=Hit     -> AND(Hit) & OR(Hit)     = Hit
	// 1: r1=Hit,     o1=Miss,    o2=Unknown -> AND(Hit) & OR(Unknown) = Unknown
	// 2: r1=Hit,     o1=Unknown, o2=Hit     -> AND(Hit) & OR(Hit)     = Hit (OR 中 Hit 压倒 Unknown!)
	// 3: r1=Unknown, o1=Miss,    o2=Miss    -> AND(Unk) & OR(Miss)    = Miss (AND 中 Miss 压倒 Unknown!)
	// 4: r1=Miss,    o1=Hit,     o2=Miss    -> AND(Miss)& OR(Hit)     = Miss (验证 OR 组 StandaloneHit 计入被前序淘汰的 4 号)
	matrix := map[string][]EvalOutcome{
		"r1": {EvalHit, EvalHit, EvalHit, EvalUnknown, EvalMiss},
		"o1": {EvalMiss, EvalMiss, EvalUnknown, EvalMiss, EvalHit},
		"o2": {EvalHit, EvalUnknown, EvalHit, EvalMiss, EvalMiss},
	}
	groups := []ScreenRuleGroup{
		{ID: "default", Logic: "and", Enabled: true, Rules: []ScreenRule{{ID: "r1", Field: "change_pct", Op: ">=", Value: 3, Enabled: true}}},
		{
			ID:      "g_or",
			Name:    "量价或财务任一",
			Logic:   "or",
			Enabled: true,
			Rules: []ScreenRule{
				{ID: "o1", Field: "roe", Op: ">=", Value: 15, Enabled: true},
				{ID: "o2", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
			},
		},
	}

	res, funnel := EvalRuleGroupsWithFunnel(5, nil, groups, func(candIdx int, r ScreenRule) (EvalOutcome, string, *HitEvidence, bool) {
		out := matrix[r.ID][candIdx]
		if out == EvalHit {
			return out, r.ID + "-ok", nil, false
		}
		return out, "", nil, out == EvalUnknown
	}, true)

	want := []EvalOutcome{EvalHit, EvalUnknown, EvalHit, EvalMiss, EvalMiss}
	for i, w := range want {
		if res[i].Outcome != w {
			t.Fatalf("cand[%d] outcome = %v, want %v", i, res[i].Outcome, w)
		}
	}
	if len(funnel) != 4 { // r1, o1, o2, g_or
		t.Fatalf("expected 4 funnel stats, got %d: %+v", len(funnel), funnel)
	}
	// r1: before=5, pass=3, miss=1, unknown=1, after=3, standaloneHit=3
	if funnel[0].BeforeCount != 5 || funnel[0].PassCount != 3 || funnel[0].MissCount != 1 || funnel[0].UnknownCount != 1 || funnel[0].AfterCount != 3 || funnel[0].StandaloneHit != 3 {
		t.Fatalf("unexpected r1 funnel: %+v", funnel[0])
	}
	// g_or: before=3 (cand 0,1,2 alive), pass=2 (cand 0,2), unknown=1 (cand 1), after=2, standaloneHit=3 (cand 0,2,4)
	gStat := funnel[3]
	if gStat.Kind != "group" || gStat.BeforeCount != 3 || gStat.PassCount != 2 || gStat.UnknownCount != 1 || gStat.AfterCount != 2 || gStat.StandaloneHit != 3 {
		t.Fatalf("unexpected OR group funnel: %+v", gStat)
	}
}

func TestAggregateGroupsByIndustryAndReason(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	i := func(v int) *int { return &v }
	rows := []GroupRowInput{
		{Code: "sh600001", Name: "算力甲", ChangePct: f(10.0), Amount: f(5e8), InZT: true, Industry: "通信设备", Board: "主板", BoardCount: i(2), Reason: "算力+光模块"},
		{Code: "sh600002", Name: "算力乙", ChangePct: f(6.0), Amount: f(3e8), InZT: false, Industry: "通信设备", Board: "主板", BoardCount: i(0), Reason: "算力+AI"},
		{Code: "sz300001", Name: "银行甲", ChangePct: f(-1.0), Amount: f(2e8), InZT: false, Industry: "银行", Board: "创业板", BoardCount: nil, Reason: ""},
	}

	byInd := AggregateGroups(rows, "industry")
	if len(byInd) != 2 || byInd[0].Key != "通信设备" || byInd[0].Count != 2 || byInd[0].LimitUpCount != 1 || byInd[0].LeaderCode != "sh600001" {
		t.Fatalf("unexpected industry aggregation: %+v", byInd)
	}
	if byInd[0].AvgChangePct == nil || *byInd[0].AvgChangePct != 8.0 {
		t.Fatalf("expected avgChangePct=8.0, got %+v", byInd[0].AvgChangePct)
	}
	if len(byInd[0].SampleCodes) != 2 || byInd[0].SampleCodes[0] != "sh600001" {
		t.Fatalf("unexpected sampleCodes: %+v", byInd[0].SampleCodes)
	}

	byReason := AggregateGroups(rows, "reason")
	if len(byReason) != 2 || byReason[0].Key != "算力" || byReason[0].Count != 2 {
		t.Fatalf("expected reason grouped by primary tag '算力', got %+v", byReason)
	}
}

func TestWhereNestedKleeneAndFunnel(t *testing.T) {
	leaf := func(id string) ScreenRuleNode {
		return ScreenRuleNode{ID: id, Kind: RuleNodeLeaf, Enabled: true, Rule: &ScreenRule{ID: id}}
	}
	tree := &ScreenRuleNode{ID: "root", Kind: RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{
		{ID: "left", Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{leaf("a"), leaf("b")}},
		{ID: "right", Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{leaf("c"), leaf("d")}},
		{ID: "off", Kind: RuleNodeAll, Children: []ScreenRuleNode{leaf("never")}},
		{ID: "empty", Kind: RuleNodeAny, Enabled: true},
	}}
	hit, miss, unknown := EvalHit, EvalMiss, EvalUnknown
	matrix := map[string][]EvalOutcome{
		"a": {hit, hit, unknown, miss, hit, hit, miss},
		"b": {hit, unknown, miss, miss, hit, hit, hit},
		"c": {hit, miss, hit, hit, unknown, hit, hit},
		"d": {hit, hit, miss, hit, miss, hit, hit},
	}
	initial := []EvalOutcome{hit, hit, hit, hit, hit, miss, unknown}
	want := []EvalOutcome{hit, unknown, miss, hit, hit, miss, unknown}
	var calls []string
	eval := func(index int, rule *ScreenRule) (EvalOutcome, string, *HitEvidence, bool) {
		values, ok := matrix[rule.ID]
		if !ok {
			t.Fatalf("unexpected call to disabled rule %s", rule.ID)
		}
		if index == 0 {
			calls = append(calls, rule.ID)
		}
		return values[index], rule.ID, nil, values[index] == unknown
	}
	for _, collect := range []bool{false, true} {
		calls = nil
		results, stats := EvalRuleTreeWithFunnel(len(initial), initial, tree, eval, collect)
		for i, result := range results {
			if result.Outcome != want[i] || result.SnapUnknown != (want[i] == unknown) {
				t.Fatalf("funnel=%v candidate %d: got %+v, want %v", collect, i, result, want[i])
			}
		}
		if !collect {
			if !slices.Equal(calls, []string{"a", "b"}) || len(stats) != 0 {
				t.Fatalf("OR must short circuit after the first hit: %v %+v", calls, stats)
			}
			continue
		}
		if len(stats) != 7 {
			t.Fatalf("expected one row per evaluated node, got %+v", stats)
		}
		if root := stats[0]; root.ID != "root" || root.Depth != 0 || root.ParentID != "" ||
			root.NodeKind != RuleNodeAny || root.BeforeCount != 5 || root.PassCount != 3 || root.AfterCount != 3 ||
			root.MissCount != 1 || root.UnknownCount != 1 || root.StandaloneHit != 5 {
			t.Fatalf("OR should count candidates once across overlapping branches: %+v", root)
		}
		left, b, right, d := stats[1], stats[3], stats[4], stats[6]
		if left.ParentID != "root" || left.Depth != 1 || left.PassCount != 2 || right.BeforeCount != 5 || right.PassCount != 2 ||
			b.ParentID != "left" || b.Depth != 2 || b.NodeKind != RuleNodeLeaf || b.BeforeCount != 3 ||
			b.PassCount != 2 || b.UnknownCount != 1 || d.BeforeCount != 3 || d.PassCount != 2 {
			t.Fatalf("unexpected branch funnel: %+v", stats)
		}
	}

	tree = &tree.Children[0]
	calls = nil
	EvalRuleTreeWithFunnel(1, nil, tree, func(_ int, rule *ScreenRule) (EvalOutcome, string, *HitEvidence, bool) {
		calls = append(calls, rule.ID)
		return miss, "", nil, false
	}, false)
	if !slices.Equal(calls, []string{"a"}) {
		t.Fatalf("AND must short circuit on a miss: %v", calls)
	}
}

func TestEvalRuleTreeParallelMatchesSerial(t *testing.T) {
	const count = 319
	leaf := func(id string) ScreenRuleNode {
		return ScreenRuleNode{ID: id, Kind: RuleNodeLeaf, Enabled: true, Rule: &ScreenRule{ID: id, Field: "price"}}
	}
	root := &ScreenRuleNode{ID: "root", Kind: RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{
		{ID: "all", Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{leaf("first"), leaf("second")}},
		leaf("third"),
		{ID: "empty", Kind: RuleNodeAll, Enabled: true},
	}}
	initial := make([]EvalOutcome, count)
	for i := range initial {
		initial[i] = EvalHit
		if i%11 == 2 {
			initial[i] = EvalUnknown
		}
		if i%17 == 3 {
			initial[i] = EvalMiss
		}
	}
	identity := func(i int) (string, string) {
		return fmt.Sprintf("sh%06d", count-i), fmt.Sprintf("Candidate %d", i)
	}
	eval := func(i int, rule *ScreenRule) (EvalOutcome, string, *HitEvidence, bool) {
		if i%4 == 0 {
			return EvalUnknown, rule.ID, nil, i%8 == 0
		}
		if i%3 == 1 || (rule.ID == "second" && i%5 == 0) {
			return EvalMiss, "", nil, false
		}
		return EvalHit, rule.ID, &HitEvidence{Summary: rule.ID}, false
	}
	original := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(original) })
	for _, legacy := range []bool{false, true} {
		for _, collect := range []bool{false, true} {
			t.Run(fmt.Sprintf("legacy=%v/funnel=%v", legacy, collect), func(t *testing.T) {
				root.legacyRoot = legacy
				runtime.GOMAXPROCS(1)
				serialResults, serialStats := EvalRuleTreeWithFunnel(count, initial, root, eval, collect, identity)
				runtime.GOMAXPROCS(4)
				lastStarted := make(chan struct{})
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				defer cancel()
				parallelEval := func(i int, rule *ScreenRule) (EvalOutcome, string, *HitEvidence, bool) {
					if rule.ID == "first" {
						switch i {
						case 0:
							select {
							case <-lastStarted:
								if ctx.Err() != nil {
									t.Error("candidate chunks did not overlap")
								}
							case <-ctx.Done():
								t.Error("last candidate could not run while the first was waiting")
							}
						case count - 1:
							close(lastStarted)
						}
					}
					return eval(i, rule)
				}
				parallelResults, parallelStats := EvalRuleTreeWithFunnel(count, initial, root, parallelEval, collect, identity)
				want, err := json.Marshal([]any{serialResults, serialStats})
				if err != nil {
					t.Fatal(err)
				}
				got, err := json.Marshal([]any{parallelResults, parallelStats})
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("parallel results or stats differ from serial evaluation: parallel stats=%+v serial stats=%+v", parallelStats, serialStats)
				}
			})
		}
	}
}

func TestWhereDraftNestedRulesAndLimits(t *testing.T) {
	node := func(id, field, op string, value any) ScreenRuleNode {
		return ScreenRuleNode{ID: id, Kind: RuleNodeLeaf, Enabled: true, Rule: &ScreenRule{Field: field, Op: op, Value: value}}
	}
	custom := customTestSpec()
	custom.Outputs[0].Expression = "ma(close, 40)"
	customs := []CustomIndicatorSpec{custom}
	spec := ScreenSpec{
		Rules: []ScreenRule{{Field: "ignored_legacy", Enabled: true}},
		Where: &ScreenRuleNode{Kind: RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{
			{Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{
				node("ma", "block", "eval", "above_ma"), node("custom", "custom.test_custom.signal", ">", 0),
			}},
			{Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{
				node("ref", "expr", "eval", "ref(close, 23) > 0"), node("price", "price", ">", 10),
			}},
			{Kind: RuleNodeAll, Children: []ScreenRuleNode{node("disabled", "roe", ">", 10)}},
		}},
	}
	draft := ValidateDraftWithCustom(spec, customs)
	if !draft.Valid || !draft.HistoryCompatible || draft.RequiredBars != 40 || len(draft.CompiledBlocks) != 1 ||
		len(draft.CompiledExprs) != 3 || !strings.Contains(draft.Summary, " 且 ") || !strings.Contains(draft.Summary, ") 或 (") ||
		slices.Contains(draft.RequiredDatasets, DatasetFinancials) {
		t.Fatalf("nested draft did not discover active dependencies: %+v", draft)
	}
	if spec.Where.ID != "" || spec.Where.Children[0].Children[1].Rule.Field != "custom.test_custom.signal" ||
		draft.Normalized.Where.Children[0].Children[1].Rule.Field != "expr" {
		t.Fatal("normalization must preserve the caller's input and normalize nested custom references")
	}
	spec.Where.Children[2].Enabled = true
	draft = ValidateDraftWithCustom(spec, customs)
	if !draft.Valid || draft.HistoryCompatible || !slices.Contains(draft.RequiredDatasets, DatasetFinancials) {
		t.Fatalf("enabled snapshot condition must block study: %+v", draft)
	}
	if _, _, err := CompileStudySpecWithCustom(spec, nil, customs); err == nil {
		t.Fatal("history silently accepted a snapshot field in a nested branch")
	}

	rangeNode := node("numeric", "price", "between", 1)
	badThreshold := ScreenSpec{Where: &rangeNode}
	if bad := ValidateDraft(badThreshold); bad.Valid || !strings.Contains(strings.Join(bad.Errors, ""), "value2") {
		t.Fatalf("a malformed leaf cannot disappear from the historical tree: %+v", bad)
	}
	if _, _, err := CompileStudySpec(badThreshold, nil); err == nil {
		t.Fatal("direct historical compilation must reject malformed active leaves")
	}

	t.Run("depth", func(t *testing.T) {
		root := node("", "price", ">", 0)
		for level := 1; level < maxRuleTreeLevels; level++ {
			root = ScreenRuleNode{Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{root}}
		}
		if !ValidateDraft(ScreenSpec{Where: &root}).Valid {
			t.Fatal("the fifth level is permitted")
		}
		over := ScreenRuleNode{Kind: RuleNodeAll, Children: []ScreenRuleNode{root}}
		if result := ValidateDraft(ScreenSpec{Where: &over}); result.Valid || !strings.Contains(strings.Join(result.Errors, ""), "深度") {
			t.Fatalf("a disabled tree cannot bypass the depth cap: %+v", result.Errors)
		}
	})
	t.Run("node count", func(t *testing.T) {
		root := ScreenRuleNode{Kind: RuleNodeAny, Enabled: true}
		for range maxRuleTreeNodes - 1 {
			root.Children = append(root.Children, node("", "price", ">", 1))
		}
		if !ValidateDraft(ScreenSpec{Where: &root}).Valid {
			t.Fatal("exactly 50 tree nodes are permitted")
		}
		root.Children = append(root.Children, ScreenRuleNode{Kind: RuleNodeAll})
		if result := ValidateDraft(ScreenSpec{Where: &root}); result.Valid || !strings.Contains(strings.Join(result.Errors, ""), "节点总数") {
			t.Fatalf("a disabled node must still count towards the cap: %+v", result.Errors)
		}
		if _, _, err := CompileStudySpec(ScreenSpec{Where: &root}, nil); err == nil {
			t.Fatal("the study compiler must enforce the same cap")
		}
	})
}

func TestCompileStudyWhereNestedAlternatives(t *testing.T) {
	leaf := func(field, op string, value any) ScreenRuleNode {
		return ScreenRuleNode{Kind: RuleNodeLeaf, Enabled: true, Rule: &ScreenRule{Field: field, Op: op, Value: value}}
	}
	spec := ScreenSpec{Where: &ScreenRuleNode{Kind: RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{
		{Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{
			leaf("price", ">", 10), leaf("expr", "eval", "volume > 20"),
		}},
		{Kind: RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{
			leaf("board", "==", "创业板"), leaf("expr", "eval", "amount > 30"),
		}},
		{Kind: RuleNodeAll, Children: []ScreenRuleNode{leaf("roe", ">", 20)}},
	}}}
	programs, match, err := CompileStudySpec(spec, nil)
	if err != nil || match != nil || len(programs) != 1 {
		t.Fatalf("wanted one nested historical program, got %v, err=%v", len(programs), err)
	}
	for _, tc := range []struct {
		name, code            string
		close, volume, amount float64
		want                  EvalOutcome
	}{
		{"left", "sh600519", 12, 30, 10, EvalHit},
		{"right", "sz300001", 8, 10, 31, EvalHit},
		{"right overrides unknown left", "sz300001", 12, math.NaN(), 31, EvalHit},
		{"each branch fails one rule", "sh600519", 12, 10, 31, EvalMiss},
		{"unknown left and false right", "sh600519", 12, math.NaN(), 31, EvalUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const day = "2026-11-20"
			series := &Series{Code: tc.code, Dates: []string{day}, Close: []float64{tc.close}, Volume: []float64{tc.volume}, Amount: []float64{tc.amount}}
			if got := programs[0].EvalAtDate(series, day); got != tc.want {
				t.Fatalf("got %v, want %v: %s", got, tc.want, programs[0].Source)
			}
		})
	}
}

func TestEffectiveRuleTreeLiftsLegacyGroups(t *testing.T) {
	spec := ScreenSpec{
		Rules: []ScreenRule{{Field: "price", Op: ">", Value: 10, Enabled: true}, {Field: "price", Op: "<", Value: 1}},
		RuleGroups: []ScreenRuleGroup{
			{ID: "alternative", Name: "任一", Logic: "OR", Enabled: true, Rules: []ScreenRule{{Field: "amount", Op: ">", Value: 10, Enabled: true}}},
			{ID: "disabled", Rules: []ScreenRule{{Field: "invalid", Enabled: true}}},
		},
	}
	root := EffectiveRuleTree(spec)
	if root.Kind != RuleNodeAll || len(root.Children) != 3 || root.Children[0].Kind != RuleNodeAll ||
		root.Children[0].Children[1].Rule.Value != 1 || root.Children[0].Children[1].Enabled ||
		root.Children[1].Kind != RuleNodeAny || root.Children[1].Name != "任一" || root.Children[2].Enabled {
		t.Fatalf("legacy order, grouping or disabled rules were lost: %+v", root)
	}
	if rules := root.ActiveRules(); len(rules) != 2 || rules[0].ID != "r_1" || rules[1].ID != "alternative_r_1" {
		t.Fatalf("unexpected enabled legacy rules: %+v", rules)
	}

	// The recursive input cap must not invalidate an already saved legacy list.
	for range maxRuleTreeNodes {
		spec.Rules = append(spec.Rules, ScreenRule{Field: "price", Op: ">", Value: 1, Enabled: true})
	}
	if draft := ValidateDraft(spec); !draft.Valid {
		t.Fatalf("existing flat configurations retain their previous limits: %v", draft.Errors)
	}
}
