package screener

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"math"
	"testing"
)

func TestVWAPExpressionsAndUnknownBars(t *testing.T) {
	s := &Series{
		Close: []float64{11, 11, 11, 11, 11, 11, 11},
		Low:   []float64{9, 9, 9, 9, 9, 9, 9}, High: []float64{12, 12, 12, 12, 12, 12, 12},
		Volume: []float64{10, 20, 0, 10, 10, 10, 10},
		Amount: []float64{10000, 20000, 10000, 1e6, math.NaN(), math.Inf(1), -1},
	}
	for _, expr := range []string{"vwap", "VWAP", "VwAp"} {
		values, err := EvalExpr(expr, s)
		if err != nil {
			t.Fatal(err)
		}
		for i, got := range values {
			if i < 2 && got != 10 || i >= 2 && !math.IsNaN(got) {
				t.Fatalf("%s[%d]=%g; invalid inputs must remain unknown", expr, i, got)
			}
		}
	}
	for _, expr := range []string{"C > VWAP", "C > REF(VWAP, 1)"} {
		p, err := Compile(expr)
		if err != nil || p.UsesSnapshot() {
			t.Fatalf("daily expression %s: %v", expr, err)
		}
		values, err := EvalExpr(expr, s)
		if err != nil || values[1] != 1 || !math.IsNaN(values[4]) {
			t.Fatalf("%s = %v, %v", expr, values, err)
		}
	}
	gap := &Series{Close: []float64{11, 11, 11}, Low: []float64{9, 9, 9}, High: []float64{12, 12, 12},
		Volume: []float64{10, 10, 10}, Amount: []float64{10000, 10000, 10000}, MarketGap: []bool{false, true, false}}
	v, err := EvalExpr("C > REF(VWAP, 1)", gap)
	if err != nil || !math.IsNaN(v[2]) {
		t.Fatalf("missing previous market day became a value: %v, %v", v, err)
	}
	field, ok := FieldByID("vwap")
	if !ok || field.ExprIdent != "vwap" || field.HistoryMode != HistoryPointInTime || field.Status != FieldStatusReady {
		t.Fatalf("VWAP missing from catalog: %+v", field)
	}
}

func TestVWAPKeepsTransactionPriceOnAdjustedPanel(t *testing.T) {
	panel := BuildPanel([]DaySlice{
		{Date: "2026-11-18", Rows: []market.TDXDailyRow{{Market: "sh", Code: "600001", Close: 10, PrevClose: 10, High: 11, Low: 9, Volume: 10000, AmountYuan: 100000}}},
		{Date: "2026-11-19", Rows: []market.TDXDailyRow{{Market: "sh", Code: "600001", Close: 5, PrevClose: 5, High: 6, Low: 4, Volume: 10000, AmountYuan: 50000}}},
	}, AdjustQFQ)
	s := panel.ByCode["sh600001"]
	if s.Close[0] != 5 {
		t.Fatal("fixture did not adjust old display price")
	}
	v, err := EvalExpr("REF(VWAP, 1)", s)
	if err != nil || v[1] != 10 {
		t.Fatalf("raw daily VWAP rejected against adjusted OHLC: %v, %v", v, err)
	}
}
