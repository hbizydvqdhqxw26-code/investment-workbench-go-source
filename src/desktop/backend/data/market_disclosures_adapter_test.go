package data

import (
	"encoding/json"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestDesktopDisclosureRowsPreserveFailureAndEmpty(t *testing.T) {
	mixed := market.DisclosurePage{
		Rows:          []map[string]any{{"title": "有效研报"}},
		OutsideWindow: 1,
	}
	if rows := desktopDisclosureRows(mixed, nil); rows != nil {
		t.Fatalf("desktop cannot represent a partial page as complete: %+v", rows)
	}
	empty := market.DisclosurePage{Rows: []map[string]any{}}
	result, err := json.Marshal(desktopDisclosureRows(empty, nil))
	if err != nil || string(result) != "[]" {
		t.Fatalf("confirmed empty page = %s, %v", result, err)
	}
}
