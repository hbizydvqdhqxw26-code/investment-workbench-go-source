package screener

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// ScalarFacts is the observed value and coverage needed for a single field.
// Pointers distinguish a known false or zero from missing observations.
type ScalarFacts struct {
	Number           *float64
	Text             string
	Bool             *bool
	ConceptsLoaded   bool
	ConceptsComplete bool
	CoveredIndexes   []string
	AbsentBound      int
}

func EvalScalarRule(rule ScreenRule, facts ScalarFacts) (EvalOutcome, string) {
	def, ok := FieldByID(rule.Field)
	if !ok || def.Status != FieldStatusReady {
		return EvalUnknown, ""
	}
	actual := strings.TrimSpace(facts.Text)
	target, _ := rule.Value.(string)
	target = strings.TrimSpace(target)
	switch rule.Field {
	case "index_tags":
		return EvalIndexTagsRule(actual, facts.CoveredIndexes, rule)
	case "concept_tags":
		if !facts.ConceptsLoaded {
			return EvalUnknown, ""
		}
		if target == "" {
			return EvalHit, ""
		}
		has := strings.Contains(strings.ToLower(actual), strings.ToLower(target))
		switch rule.Op {
		case "not_contains":
			return evalOutcome(!has, has || facts.ConceptsComplete), ""
		case "==":
			if strings.EqualFold(actual, target) {
				return EvalHit, fmt.Sprintf("%s=%s", def.Label, actual)
			}
		default:
			if has {
				return EvalHit, fmt.Sprintf("%s含「%s」", def.Label, target)
			}
		}
		return evalOutcome(false, facts.ConceptsComplete), ""
	case "unlock_days", "hot_rank":
		if facts.Number == nil {
			reason := fmt.Sprintf("未来%d天无解禁", facts.AbsentBound)
			if rule.Field == "hot_rank" {
				reason = fmt.Sprintf("未进人气前%d", facts.AbsentBound)
			}
			return EvalAbsentBoundedInt(rule, facts.AbsentBound, reason)
		}
	}
	switch def.Kind {
	case "number":
		want, valid := contract.Num(rule.Value)
		if facts.Number == nil || !valid || math.IsNaN(*facts.Number) || math.IsInf(*facts.Number, 0) {
			return EvalUnknown, ""
		}
		value := *facts.Number
		if rule.Op == "between" {
			if upper, ok := contract.Num(rule.Value2); ok {
				if value < min(want, upper) || value > max(want, upper) {
					return EvalMiss, ""
				}
				return EvalHit, scalarNumericReason(def, value)
			}
		}
		if !scalarComparison(value, want, rule.Op) {
			return EvalMiss, ""
		}
		return EvalHit, scalarNumericReason(def, value)
	case "bool":
		if facts.Bool == nil {
			return EvalUnknown, ""
		}
		want := true
		switch v := rule.Value.(type) {
		case bool:
			want = v
		case string:
			v = strings.ToLower(strings.TrimSpace(v))
			want = v != "false" && v != "0" && v != "否"
		default:
			if n, ok := contract.Num(v); ok {
				want = n != 0
			}
		}
		if rule.Op == "!=" {
			want = !want
		}
		if *facts.Bool != want {
			return EvalMiss, ""
		}
		if want {
			return EvalHit, def.Label
		}
		return EvalHit, "非" + def.Label
	}
	if actual == "" {
		return EvalUnknown, ""
	}
	if def.Kind == "time" {
		if target == "" {
			return EvalUnknown, ""
		}
		pass := actual <= target
		switch rule.Op {
		case ">=":
			pass = actual >= target
		case "between":
			upper, _ := rule.Value2.(string)
			upper = strings.TrimSpace(upper)
			pass = actual >= target
			if upper != "" {
				pass = min(target, upper) <= actual && actual <= max(target, upper)
			}
		}
		if pass {
			return EvalHit, def.Label + " " + actual
		}
		return EvalMiss, ""
	}
	match := func(s string) bool { return strings.EqualFold(actual, strings.TrimSpace(s)) }
	contains := strings.Contains(strings.ToLower(actual), strings.ToLower(target))
	switch rule.Op {
	case "in":
		var pass bool
		switch values := rule.Value.(type) {
		case []string:
			pass = slices.ContainsFunc(values, match)
		case []any:
			pass = slices.ContainsFunc(values, func(value any) bool {
				s, ok := value.(string)
				return ok && match(s)
			})
		default:
			pass = slices.ContainsFunc(strings.Split(target, ","), match)
		}
		if pass {
			return EvalHit, fmt.Sprintf("%s=%s", def.Label, actual)
		}
	case "!=":
		return evalOutcome(!match(target), target != ""), ""
	case "contains", "not_contains":
		if target == "" {
			return EvalUnknown, ""
		}
		if rule.Op == "not_contains" {
			return evalOutcome(!contains, true), ""
		}
		if contains {
			return EvalHit, fmt.Sprintf("%s含「%s」", def.Label, target)
		}
	default:
		if match(target) {
			return EvalHit, fmt.Sprintf("%s=%s", def.Label, actual)
		}
	}
	return EvalMiss, ""
}

func scalarComparison(value, target float64, op string) bool {
	switch op {
	case ">":
		return value > target
	case "<":
		return value < target
	case "<=":
		return value <= target
	case "==":
		return math.Abs(value-target) < 1e-9
	case "!=":
		return math.Abs(value-target) >= 1e-9
	default:
		return value >= target
	}
}

func scalarNumericReason(def FieldDef, val float64) string {
	switch def.ScaleHint {
	case "yi":
		if math.Abs(val) >= 1e8 {
			return fmt.Sprintf("%s %.2f亿", def.Label, val/1e8)
		}
		if math.Abs(val) >= 1e4 {
			return fmt.Sprintf("%s %.0f万", def.Label, val/1e4)
		}
		return fmt.Sprintf("%s %.0f", def.Label, val)
	case "pct":
		sign := ""
		switch def.ID {
		case "turnover", "amplitude", "pos_60d", "chip_profit_ratio", "suc_rate", "pledge_ratio", "northbound_ratio", "dividend_yield", "pe_percentile_3y", "pb_percentile_3y":
		default:
			if val > 0 {
				sign = "+"
			}
		}
		return fmt.Sprintf("%s %s%.2f%%", def.Label, sign, val)
	default:
		if slices.Equal(def.Ops, intOps) {
			return fmt.Sprintf("%s %.0f%s", def.Label, val, def.Unit)
		}
		return fmt.Sprintf("%s %.2f", def.Label, val)
	}
}
