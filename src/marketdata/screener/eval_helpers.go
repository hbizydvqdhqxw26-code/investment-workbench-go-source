package screener

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// EvalIndexTagsRule evaluates multi-label enum membership for index_tags (e.g. "沪深300,创业板指")
// consistently across both desktop (backend/data) and MCP/CLI (backend/capability).
// coveredIndexes lists the benchmark labels whose official constituent lists were completely loaded.
// Positive hits on a tag already present in tagsCSV succeed immediately; negative inferences
// ("not a member") are only produced when the queried index label is in coveredIndexes, otherwise EvalUnknown.
func EvalIndexTagsRule(tagsCSV string, coveredIndexes []string, rule ScreenRule) (EvalOutcome, string) {
	var tags []string
	for _, part := range strings.Split(tagsCSV, ",") {
		if s := strings.TrimSpace(part); s != "" {
			tags = append(tags, s)
		}
	}
	if len(coveredIndexes) == 0 && len(tags) == 0 {
		return EvalUnknown, ""
	}
	hasTag := func(want string) bool {
		want = strings.TrimSpace(want)
		if want == "" {
			return false
		}
		return slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, want) })
	}
	isCovered := func(want string) bool {
		want = strings.TrimSpace(want)
		if want == "" {
			return false
		}
		return slices.ContainsFunc(coveredIndexes, func(c string) bool { return strings.EqualFold(c, want) })
	}

	switch rule.Op {
	case "in":
		wants := ruleValStrings(rule.Value)
		if len(wants) == 0 {
			return EvalHit, ""
		}
		allCovered := true
		for _, w := range wants {
			if hasTag(w) {
				return EvalHit, fmt.Sprintf("指数成分=%s", w)
			}
			if !isCovered(w) {
				allCovered = false
			}
		}
		if !allCovered {
			return EvalUnknown, ""
		}
		return EvalMiss, ""
	case "!=":
		target := strings.TrimSpace(fmt.Sprintf("%v", rule.Value))
		if target == "" || target == "<nil>" {
			return EvalHit, ""
		}
		if hasTag(target) {
			return EvalMiss, ""
		}
		if !isCovered(target) {
			return EvalUnknown, ""
		}
		return EvalHit, ""
	default: // "==" or contains
		target := strings.TrimSpace(fmt.Sprintf("%v", rule.Value))
		if target == "" || target == "<nil>" {
			return EvalHit, ""
		}
		if hasTag(target) {
			return EvalHit, fmt.Sprintf("指数成分=%s", target)
		}
		if !isCovered(target) {
			return EvalUnknown, ""
		}
		return EvalMiss, ""
	}
}

// EvalAbsentBoundedInt evaluates a numeric comparison when the dataset is loaded and confirms
// the stock has no record within [0, bound] (e.g. unlock_days has no unlock in next 180 days,
// or hot_rank is outside contiguous TOP K). Values beyond bound (or bound <= 0) remain EvalUnknown.
func EvalAbsentBoundedInt(rule ScreenRule, bound int, hitReason string) (EvalOutcome, string) {
	if bound <= 0 {
		return EvalUnknown, ""
	}
	v1, ok1 := contract.Num(rule.Value)
	if !ok1 {
		return EvalHit, ""
	}
	limit := float64(bound)
	switch rule.Op {
	case ">":
		if v1 <= limit {
			return EvalHit, hitReason
		}
		return EvalUnknown, ""
	case ">=":
		if v1 <= limit+1 {
			return EvalHit, hitReason
		}
		return EvalUnknown, ""
	case "<":
		if v1 <= limit+1 {
			return EvalMiss, ""
		}
		return EvalUnknown, ""
	case "<=", "==":
		if v1 <= limit {
			return EvalMiss, ""
		}
		return EvalUnknown, ""
	case "!=":
		if v1 <= limit {
			return EvalHit, ""
		}
		return EvalUnknown, ""
	case "between":
		v2, ok2 := contract.Num(rule.Value2)
		if !ok2 {
			if v1 <= limit+1 {
				return EvalHit, hitReason
			}
			return EvalUnknown, ""
		}
		hi := max(v1, v2)
		if hi <= limit {
			return EvalMiss, ""
		}
		return EvalUnknown, ""
	default:
		if v1 <= limit+1 {
			return EvalHit, hitReason
		}
		return EvalUnknown, ""
	}
}

func isCmpTok(op tokKind) bool {
	return op == tokGT || op == tokGE || op == tokLT || op == tokLE || op == tokEQ || op == tokNE
}

// evalBoundedAbsentCmp reuses EvalAbsentBoundedInt for simple expression comparisons
// like `unlock_days >= 30`, `30 <= unlock_days`, or `hot_rank <= 20` when the field is
// confirmed absent within [0, bound]. General arithmetic stays NaN (EvalUnknown).
func evalBoundedAbsentCmp(x binaryNode, lv, rv float64, bounds map[string]int) (float64, bool) {
	opToStr := func(op tokKind, flipped bool) string {
		if flipped {
			switch op {
			case tokGT:
				return "<"
			case tokGE:
				return "<="
			case tokLT:
				return ">"
			case tokLE:
				return ">="
			}
		}
		switch op {
		case tokGT:
			return ">"
		case tokGE:
			return ">="
		case tokLT:
			return "<"
		case tokLE:
			return "<="
		case tokEQ:
			return "=="
		case tokNE:
			return "!="
		default:
			return ""
		}
	}

	var opStr string
	var bound int
	var cmpVal float64
	if id, ok := x.left.(identNode); ok && math.IsNaN(lv) && !math.IsNaN(rv) && !math.IsInf(rv, 0) {
		if b := bounds[id.name]; b > 0 {
			opStr = opToStr(x.op, false)
			bound = b
			cmpVal = rv
		}
	} else if id, ok := x.right.(identNode); ok && math.IsNaN(rv) && !math.IsNaN(lv) && !math.IsInf(lv, 0) {
		if b := bounds[id.name]; b > 0 {
			opStr = opToStr(x.op, true)
			bound = b
			cmpVal = lv
		}
	}
	if opStr == "" || bound <= 0 {
		return math.NaN(), false
	}
	out, _ := EvalAbsentBoundedInt(ScreenRule{Op: opStr, Value: cmpVal}, bound, "")
	switch out {
	case EvalHit:
		return 1, true
	case EvalMiss:
		return 0, true
	default:
		return math.NaN(), false
	}
}
