package market

import (
	"strings"
	"testing"
)

func TestFuturesDailyOnlyUsesRequestedSeriesAndActualOHLC(t *testing.T) {
	raw := []byte(`/* source prefix */
var _RB0=([{"d":"2026-11-18","o":"2980","h":"3005","l":"2940","c":"2977","s":"2965"},{"d":"2026-11-17","o":2970,"h":2990,"l":2910,"c":2980}]);`)
	bars, err := decodeFuturesDaily("RB0", raw)
	if err != nil || len(bars) != 2 || bars[0].Date != "2026-11-17" ||
		bars[1] != (FuturesDailyBar{Date: "2026-11-18", Open: 2980, High: 3005, Low: 2940, Close: 2977}) {
		t.Fatalf("bars = %+v, %v", bars, err)
	}
	if _, err := decodeFuturesDaily("IF0", raw); err == nil {
		t.Fatal("other contract accepted")
	}
	invalid := []byte(strings.Replace(string(raw), `"l":"2940"`, `"l":"0"`, 1))
	if _, err := decodeFuturesDaily("RB0", invalid); err == nil {
		t.Fatal("invalid bar accepted")
	}
	if bars, err := decodeFuturesDaily("RB0", []byte("var _RB0=(null);")); err != nil || bars == nil || len(bars) != 0 {
		t.Fatalf("empty response = %+v, %v", bars, err)
	}
}
