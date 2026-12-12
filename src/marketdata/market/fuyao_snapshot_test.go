package market

import "testing"

func TestFuyaoSnapshotKeepsAmountSeparateFromMissingScreeningFields(t *testing.T) {
	q, err := parseFuyaoSnapshot([]byte(`{"code":0,"data":{"timestamp":1795140000000,"item":[
		{"thscode":"600519.SH","last_price":1500,"open_price":1495,"high_price":1508,"low_price":1492,"prev_price":1490,"volume":126000,"amount":189000123},
		{"ticker":"920001","last_price":12,"price_change_ratio_pct":1.3,"volume":50000,"turnover":600123},
		{"thscode":"000001.SH","last_price":3500}]}}`))
	if err != nil || len(q.Rows) != 2 || q.AsOf == "" || len(q.Indices) != 0 || q.IndexError == "" || q.Warning == "" {
		t.Fatalf("snapshot=%+v err=%v", q, err)
	}
	if row := q.Rows[0]; row.Open == nil || *row.Open != 1495 || row.High == nil || *row.High != 1508 || row.Low == nil || *row.Low != 1492 {
		t.Fatalf("snapshot lost live OHLC: %+v", row)
	}
	for i, want := range []struct {
		code           string
		volume, amount float64
	}{{"sh600519", 1260, 189000123}, {"bj920001", 500, 600123}} {
		row := q.Rows[i]
		if row.Code != want.code || row.Volume == nil || *row.Volume != want.volume ||
			row.Amount == nil || *row.Amount != want.amount || row.Turnover != nil ||
			row.FloatMV != nil || row.TotalMV != nil {
			t.Fatalf("row[%d]=%+v", i, row)
		}
	}
}

func TestFuyaoSnapshotPreservesExplicitStockMarket(t *testing.T) {
	q, err := parseFuyaoSnapshot([]byte(`{"code":0,"data":{"timestamp":1795140000000,"item":[
		{"thscode":"004001.SZ","last_price":10},
		{"thscode":"430047.BJ","last_price":10},
		{"thscode":"830799.BJ","last_price":10},
		{"thscode":"872808.BJ","last_price":10},
		{"thscode":"899050.BJ","last_price":10},
		{"thscode":"510300.SH","last_price":10},
		{"thscode":"900901.SH","last_price":10}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sz004001", "bj430047", "bj830799", "bj872808"}
	if len(q.Rows) != len(want) {
		t.Fatalf("rows=%+v, want %v", q.Rows, want)
	}
	for i, row := range q.Rows {
		if row.Code != want[i] {
			t.Errorf("row %d code=%s, want=%s", i, row.Code, want[i])
		}
	}
}

func TestFuyaoSnapshotAndRankHydrateStockNamesAndST(t *testing.T) {
	restore := ConfigureStockNameLookup(func() map[string]string {
		return map[string]string{
			"300086":   "康芝药业",
			"sh600519": "*ST示例",
		}
	})
	defer restore()

	q, err := parseFuyaoSnapshot([]byte(`{"code":0,"data":{"timestamp":1795140000000,"item":[
		{"thscode":"300086.SZ","last_price":4.85,"prev_price":4.04,"price_change_ratio_pct":20.05,"volume":600000,"amount":312300000},
		{"thscode":"600519.SH","last_price":10.5,"prev_price":10.0,"price_change_ratio_pct":5.0,"volume":100000,"amount":10500000}]}}`))
	if err != nil {
		t.Fatalf("parseFuyaoSnapshot: %v", err)
	}
	if q.Rows[0].Name != "康芝药业" || q.Rows[0].IsST {
		t.Fatalf("row[0]=%+v, want 康芝药业 non-ST", q.Rows[0])
	}
	if q.Rows[1].Name != "*ST示例" || !q.Rows[1].IsST {
		t.Fatalf("row[1]=%+v, want *ST示例 ST", q.Rows[1])
	}

	// Simulate an already-cached snapshot whose rows only carried codes as names.
	pct1, pct2 := 20.05, 5.0
	stale := MarketQuotes{Rows: []MarketSnapshotRow{
		{Code: "sz300086", Name: "sz300086", ChangePct: &pct1},
		{Code: "sh600519", Name: "sh600519", ChangePct: &pct2},
	}}
	rank := RankFrom(stale, QuotesState{}, MarketRankRequest{Field: "change_pct", Limit: 10, ExcludeST: true})
	if len(rank.Rows) != 1 || rank.Rows[0].Name != "康芝药业" {
		t.Fatalf("RankFrom ExcludeST hydrated rows=%+v", rank.Rows)
	}
	if stale.Rows[0].Name != "sz300086" {
		t.Fatalf("RankFrom mutated caller rows: %+v", stale.Rows[0])
	}
}
