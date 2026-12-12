package market

import "testing"

func TestTencentDailyRawExDividendMetadata(t *testing.T) {
	// Reproduces the reported Tencent fqkline day row with its seventh fh_sh object.
	raw := []byte(`{"code":0,"data":{"sz300308":{"day":[["2026-06-05","320.1",326.8,"332.4",318.5,"179234.01",{"fh_sh":"1.00"}],["2026-06-08",326.8,"329",330,323,168000]]}}}`)
	bars, err := parseTencentDailyRaw(raw, "sz300308", "2026-06-05", "2026-06-08")
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 {
		t.Fatalf("bars = %+v", bars)
	}
	bar := bars[0]
	if bar.Date != "2026-06-05" || bar.Open != 320.1 || bar.Close != 326.8 || bar.High != 332.4 || bar.Low != 318.5 || bar.Volume == nil || *bar.Volume != 179234.01 {
		t.Fatalf("ex-dividend bar = %+v", bar)
	}
}
