package market

import (
	"testing"
	"time"
)

func TestTencentDailyRawChecksBranchAndDates(t *testing.T) {
	const row = `["2025-11-05","10","11","12","9","0"]`
	raw := []byte(`{"code":0,"data":{"sh600519":{"day":[` + row + `],"qfqday":[["2025-11-05","100","110","120","90","0"]]}}}`)
	bars, err := parseTencentDailyRaw(raw, "sh600519", "2025-11-05", "2025-11-06")
	if err != nil || len(bars) != 1 || bars[0].Close != 11 || bars[0].Volume == nil || *bars[0].Volume != 0 {
		t.Fatalf("wrong raw branch or zero volume: %+v %v", bars, err)
	}
	for _, body := range []string{
		`{"code":0,"data":{"sh600519":{"qfqday":[` + row + `]}}}`,
		`{"code":0,"data":{"sh600519":{"day":[` + row + `,` + row + `]}}}`,
		`{"code":0,"data":{"sh600519":{"day":[["2025-11-07","10","11","12","9","0"]]}}}`,
	} {
		if _, err := parseTencentDailyRaw([]byte(body), "sh600519", "2025-11-05", "2025-11-06"); err == nil {
			t.Fatalf("unexpected acceptance: %s", body)
		}
	}
}

func TestTencentDailyRawRejectsBeijingBeforeRequest(t *testing.T) {
	start, _ := time.Parse(time.DateOnly, "2025-11-05")
	if _, err := TencentDailyRaw(t.Context(), "bj920489", start, start); err == nil {
		t.Fatal("Beijing interval unavailability must remain explicit")
	}
}

func TestTencentDailyVolumeHands(t *testing.T) {
	for _, sample := range []struct {
		code, raw string
		want      float64
	}{
		{"sh688981", "60681953.000", 606819.53},
		{"sh689009", "5329091.000", 53290.91},
		{"sh600519", "41780.000", 41780},
		{"sz300750", "302995.000", 302995},
	} {
		if got := tencentDailyVolumeHands(sample.code, sample.raw); got == nil || *got != sample.want {
			t.Errorf("%s volume: got %v, want %f hands", sample.code, got, sample.want)
		}
	}
	if got := tencentDailyVolumeHands("sh000001", "472293657.000"); got != nil {
		t.Errorf("unknown index volume unit must stay unknown: %v", *got)
	}
}
