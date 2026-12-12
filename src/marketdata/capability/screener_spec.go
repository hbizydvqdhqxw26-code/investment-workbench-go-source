package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

type ScreenerDraftInput struct {
	Spec     *screener.ScreenSpec `json:"spec,omitempty" jsonschema:"Structured ScreenSpec from the desktop screener"`
	SpecJSON string               `json:"spec_json,omitempty" jsonschema:"ScreenSpec as JSON text"`
}

// ScreenerDraft checks a ScreenSpec without reading market data or saving a board.
func ScreenerDraft(_ context.Context, in ScreenerDraftInput) (Packet, error) {
	p := Packet{
		Layer: "frozen", Projection: "screener_draft", Provider: text("screener-draft"),
		Params: map[string]any{}, Status: contract.StatusUnavailable, Errors: map[string]string{},
	}
	spec, present, err := readScreenSpec(in.Spec, in.SpecJSON)
	switch {
	case err != nil:
		p.Errors["spec"] = err.Error()
	case !present:
		p.Errors["spec"] = "须提供 spec 或 spec_json"
	default:
		customs, _ := loadCustomIndicatorsReadOnly("")
		draft := screener.ValidateDraftWithCustom(spec, customs)
		p.Status = contract.StatusOK
		if !draft.Valid {
			p.Errors["draft"] = strings.Join(draft.Errors, "；")
		}
		p.Data = &Result{
			CurrentState: map[string]any{
				"valid": draft.Valid, "normalized": draft.Normalized, "summary": draft.Summary,
				"errors": draft.Errors, "warnings": draft.Warnings, "history_blockers": draft.HistoryBlockers,
				"history_compatible": draft.HistoryCompatible,
			},
			Process: map[string]any{
				"compiled_blocks": draft.CompiledBlocks, "compiled_exprs": draft.CompiledExprs,
				"required_bars": draft.RequiredBars, "required_datasets": draft.RequiredDatasets,
			},
			Evidence: map[string]any{"source": "backend/screener"},
			Gaps:     []string{},
		}
	}
	return p, nil
}

// A structured argument takes precedence if both input forms are provided.
func readScreenSpec(spec *screener.ScreenSpec, raw string) (screener.ScreenSpec, bool, error) {
	if spec != nil {
		return *spec, true, nil
	}
	raw = strings.TrimPrefix(raw, "\uFEFF")
	if strings.TrimSpace(raw) == "" {
		return screener.ScreenSpec{}, false, nil
	}
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return screener.ScreenSpec{}, false, fmt.Errorf("解析 spec_json：%w", err)
	}
	if spec == nil {
		return screener.ScreenSpec{}, false, fmt.Errorf("spec_json 须为选股规范对象")
	}
	return *spec, true, nil
}

func mergeScreenSpec(spec screener.ScreenSpec, board string, excludeST bool, codes, boards []string) screener.ScreenSpec {
	if len(codes) > 0 {
		spec.Scope.Codes = append([]string(nil), spec.Scope.Codes...)
		for _, code := range codes {
			spec.Scope.Codes = append(spec.Scope.Codes, strings.Split(code, ",")...)
		}
		if kind := strings.TrimSpace(strings.ToLower(spec.Scope.Kind)); kind == "" || kind == "all" {
			spec.Scope.Kind = "codes"
		}
	} else if (spec.Scope.Kind == "" || strings.EqualFold(strings.TrimSpace(spec.Scope.Kind), "all")) &&
		board != "" && len(spec.Scope.Codes) == 0 {
		spec.Scope.Kind = "market"
		spec.Scope.Value = board
	}
	spec.ExcludeST = spec.ExcludeST || excludeST
	if len(boards) > 0 {
		spec.Exclude.ExcludeBoards = append(append([]string(nil), spec.Exclude.ExcludeBoards...), boards...)
	}
	return spec
}

// Extra scan expressions are a conjunction with the supplied specification.
func appendScreenExpressions(spec screener.ScreenSpec, rules []screener.ScreenRule) screener.ScreenSpec {
	if len(rules) == 0 {
		return spec
	}
	if spec.Where == nil {
		spec.Rules = append(append([]screener.ScreenRule(nil), spec.Rules...), rules...)
		return spec
	}
	root := screener.ScreenRuleNode{Kind: screener.RuleNodeAll, Enabled: true}
	if spec.Where.Enabled && strings.EqualFold(strings.TrimSpace(spec.Where.Kind), screener.RuleNodeAll) {
		root = *spec.Where
		root.Children = append([]screener.ScreenRuleNode(nil), root.Children...)
	} else {
		root.Children = []screener.ScreenRuleNode{*spec.Where}
	}
	for _, rule := range rules {
		root.Children = append(root.Children, screener.ScreenRuleNode{
			Kind: screener.RuleNodeLeaf, Enabled: true, Rule: &rule,
		})
	}
	spec.Where = &root
	return spec
}
