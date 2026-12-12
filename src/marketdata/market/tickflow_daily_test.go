package market

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseTickFlowDailyDistinguishesExplicitEmptyFromMissingData(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"data":{}}`, true},
		{`{"data":null}`, false},
		{`{}`, false},
		{`{"data":{"000001.SZ":{"timestamp":[]}}}`, false},
	} {
		_, err := parseTickFlowDaily([]byte(tc.body), "600519.SH", "2001-08-26", 5000)
		if err == nil || errors.Is(err, ErrTickFlowNoDailyRows) != tc.want {
			t.Errorf("%s: unexpected error %v", tc.body, err)
		}
	}
}

func TestParseTickFlowDailyKeepsVerifiedHistoricalWeekendSessions(t *testing.T) {
	// TickFlow 000001.SZ klines/batch, adjust=none. Tencent confirms the
	// traded weekend bars. The August placeholders have no trades. The two
	// May weekend rows duplicate the price and volume of the following weekdays.
	body := `{"data":{"000001.SZ":{"timestamp":[663004800000,681148800000,681753600000,682358400000,696960000000,701280000000,736185600000,736272000000,736358400000,736444800000],` +
		`"open":[65.74,29.24,29.24,15,32,21.5,58.8,58,58.8,58],"high":[65.74,29.24,29.24,15.8,32.7,22.05,58.8,58.15,58.8,58.15],` +
		`"low":[65.74,29.24,29.24,14.75,31.9,21.5,58,57.75,58,57.75],"close":[65.74,29.24,29.24,15.8,32.32,21.9,58.05,58,58.05,58],` +
		`"volume":[131,0,0,328,1735,4865,2795,3410,2795,3410],"amount":[864000,0,0,499000,5607520,10646000,16224975,19778000,16324999,19768000]}}}`
	bars, err := parseTickFlowDaily([]byte(body), "000001.SZ", "1993-05-04", 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, bar := range bars {
		got = append(got, bar.Date)
	}
	want := []string{"1991-01-05", "1991-08-17", "1992-02-02", "1992-03-23", "1993-05-03", "1993-05-04"}
	if !slices.Equal(got, want) {
		t.Fatalf("daily bar dates = %v, want %v", got, want)
	}
	if bars[1].Close != 15.8 || bars[1].VolumeHands == nil || *bars[1].VolumeHands != 328 {
		t.Fatalf("historical traded bar must keep provider prices and volume: %+v", bars[1])
	}
}

func TestParseTickFlowDailyKeepsRawPricesAndRejectsBadRows(t *testing.T) {
	// 2026-12-02 / 2026-12-03 上海零点毫秒。
	body := `{"data":{"600519.SH":{"timestamp":[1796140800000,1796227200000],"open":[1470.58,1477.02],"high":[1494.74,1485.0],` +
		`"low":[1462.0,1466.0],"close":[1481.78,1485.0],"volume":[39828,0],"amount":[5897556354.0,4403979322.0]}}}`
	bars, err := parseTickFlowDaily([]byte(body), "600519.SH", "2026-12-03", 2)
	if err != nil || len(bars) != 2 || bars[1].Date != "2026-12-03" || bars[1].Close != 1485 {
		t.Fatalf("应按上海日期解析两根: %+v %v", bars, err)
	}
	if bars[1].VolumeHands != nil || bars[1].AmountYuan == nil || *bars[1].AmountYuan != 4403979322 {
		t.Fatalf("量为零而额为正不是确认的无成交，只保留成交额: %+v", bars[1])
	}
	for name, bad := range map[string]struct{ body, last string }{
		"晚于截止日":  {body, "2026-12-02"},
		"另一代码":   {strings.Replace(body, "600519.SH", "600000.SH", 1), "2026-12-03"},
		"价格越界":   {strings.Replace(body, `"low":[1462.0`, `"low":[1480.0`, 1), "2026-12-03"},
		"列不齐":    {strings.Replace(body, `"close":[1481.78,1485.0]`, `"close":[1485.0]`, 1), "2026-12-03"},
		"现代周末休市": {strings.Replace(body, "1796227200000", "1796400000000", 1), "2026-12-05"},
	} {
		if bars, err := parseTickFlowDaily([]byte(bad.body), "600519.SH", bad.last, 2); err == nil {
			t.Fatalf("%s 应拒绝整份响应: %+v", name, bars)
		}
	}
}
