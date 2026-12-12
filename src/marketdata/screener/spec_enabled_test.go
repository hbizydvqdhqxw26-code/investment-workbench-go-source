package screener

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScreenRuleDefaultsEnabledOnlyWhenOmitted(t *testing.T) {
	var spec ScreenSpec
	if err := json.Unmarshal([]byte(`{"rules":[{"field":"change_pct","op":">","value":2},
		{"field":"change_pct","op":"<","value":9,"enabled":false}],
		"ruleGroups":[{"enabled":true,"rules":[{"field":"change_pct","op":">","value":0}]}]}`), &spec); err != nil {
		t.Fatal(err)
	}
	if !spec.Rules[0].Enabled || spec.Rules[1].Enabled || !spec.RuleGroups[0].Rules[0].Enabled {
		t.Fatalf("rule defaults = %+v / %+v", spec.Rules, spec.RuleGroups)
	}
	if _, err := Compile("change_pct > 2"); err == nil || !strings.Contains(err.Error(), "spec.rules[].field") {
		t.Fatalf("directory field expression guidance = %v", err)
	}
	if _, err := Compile("close > ma(close, 20)"); err != nil {
		t.Fatal(err)
	}
}
