package data

import (
	"path/filepath"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestBuiltinIndicatorSemanticsFingerprintAndQuietRebuild(t *testing.T) {
	ConfigureCustomIndicatorsFile(filepath.Join(t.TempDir(), "custom-indicators.json"))
	t.Cleanup(func() { ConfigureCustomIndicatorsFile("") })
	for _, def := range []screener.CustomIndicatorSpec{
		{ID: "source_test", Name: "source", Abbr: "S", Kind: "pane", Outputs: []screener.CustomIndicatorOutput{{Key: "signal", Label: "signal", Type: "line", Expression: "pvol_heap_wma5"}}, Glossary: screener.TermGlossary{Summary: "raw source signal"}},
		{ID: "price_test", Name: "price", Abbr: "P", Kind: "pane", Outputs: []screener.CustomIndicatorOutput{{Key: "signal", Label: "signal", Type: "line", Expression: "close"}}, Glossary: screener.TermGlossary{Summary: "price signal"}},
	} {
		if _, err := SaveCustomIndicator(def); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		rule   ScreenRule
		source bool
	}{
		{"td field", ScreenRule{Field: "td_bottom_confirm", Value: true}, true},
		{"box field", ScreenRule{Field: "boxz_frozen_upper", Op: ">", Value: 10}, true},
		{"volume block", ScreenRule{Field: "block", Value: "pvol_liang_wang_block"}, true},
		{"fish expression", ScreenRule{Field: "expr", Value: "FISH_GOLD > 0 and close > 10"}, true},
		{"ordinary field", ScreenRule{Field: "price", Op: ">", Value: 10}, false},
		{"ordinary block", ScreenRule{Field: "block", Value: "ma_bull_align"}, false},
		{"ordinary expression", ScreenRule{Field: "expr", Value: "close > ma(close, 5)"}, false},
		{"custom source expression", ScreenRule{Field: "expr", Value: "custom.source_test.signal > 2"}, true},
		{"custom source field", ScreenRule{Field: "custom.source_test.signal", Op: ">", Value: 2}, true},
		{"custom price expression", ScreenRule{Field: "expr", Value: "custom.price_test.signal > 2"}, false},
	} {
		for _, shape := range []string{"rules", "groups", "where"} {
			t.Run(tc.name+"/"+shape, func(t *testing.T) {
				rule := tc.rule
				rule.Enabled = true
				spec := ScreenSpec{ID: "semantics", Name: "semantics"}
				switch shape {
				case "rules":
					spec.Rules = []ScreenRule{rule}
				case "groups":
					spec.RuleGroups = []ScreenRuleGroup{{Enabled: true, Rules: []ScreenRule{rule}}}
				case "where":
					spec.Where = &ScreenRuleNode{Kind: screener.RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{{Kind: screener.RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{{Kind: screener.RuleNodeLeaf, Enabled: true, Rule: &rule}}}}}
				}
				old := computeScreenSpecHashWithSemantics(spec, "source_v1")
				current := computeScreenSpecHash(spec)
				if (old != current) != tc.source {
					t.Fatalf("old=%s current=%s source=%v", old, current, tc.source)
				}
				if computeScreenSpecHashWithSemantics(spec, screener.BuiltinIndicatorSemanticsVersion) != current {
					t.Fatal("production version not used")
				}
				state := DynamicBoardState{BaselineSpecHash: old, LastAppliedAsOf: "2026-11-30 14:00:00", LastTargetDate: "2026-11-30", Members: map[string]DynamicBoardMember{"sh600001": {Code: "sh600001"}}}
				eval := screenEvaluation{result: ScreenerResult{AsOf: "2026-11-30 14:00:00", TargetDate: "2026-11-30", DataStatus: contract.StatusOK}, outcomes: map[string]screener.EvalOutcome{"sh600001": screener.EvalMiss, "sh600002": screener.EvalHit}, hitRows: map[string]ScreenerRow{"sh600002": {Code: "sh600002"}}}
				events, applied := applyBoardEvaluation(&state, spec, eval, "2026-11-30 14:01:00", false)
				if applied != tc.source || len(events) != 0 || len(state.RecentEvents) != 0 {
					t.Fatalf("rebuild fabricated events: applied=%v events=%+v", applied, events)
				}
				if tc.source && (state.BaselineSpecHash != current || len(state.Members) != 1 || state.Members["sh600002"].Code != "sh600002") {
					t.Fatalf("not rebuilt: %+v", state)
				}
			})
		}
	}
	// Disabled and shadowed legacy rules do not participate in the effective strategy.
	spec := ScreenSpec{Rules: []ScreenRule{{Field: "expr", Value: "pvol_heap_wma5 > 2", Enabled: true}}, Where: &ScreenRuleNode{Kind: screener.RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{{Kind: screener.RuleNodeLeaf, Enabled: false, Rule: &ScreenRule{Field: "fish_gold", Value: true}}}}}
	if computeScreenSpecHashWithSemantics(spec, "source_v1") != computeScreenSpecHash(spec) {
		t.Fatal("inactive source rules changed fingerprint")
	}
}
