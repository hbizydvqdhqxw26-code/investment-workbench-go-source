package data

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIndexAndBoardChartSourceIndicators(t *testing.T) {
	rows := make([]KLineData, 280)
	for i := range rows {
		p := 10 + float64(i%30)/10
		rows[i] = KLineData{Day: time.Date(2025, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Open: fmt.Sprint(p), High: fmt.Sprint(p + 1), Low: fmt.Sprint(p - 1), Close: fmt.Sprint(p), Volume: "1000", VolumeUnit: "hands", Amount: "1000000", AvgPrice: "10", TurnoverRate: "8"}
	}
	for _, code := range []string{"sh000001", "885921.TI", "90.BK0475", "BK0475"} {
		for _, period := range []string{"101", "102"} {
			t.Run(code+"/"+period, func(t *testing.T) {
				result := &KLineSourceResult{Data: &rows, Name: "test", Source: "eastmoney", Adjustment: "none"}
				PopulateKLineSourceIndicators(result, code, period, true)
				basis := "board"
				if code == "sh000001" {
					basis = "index"
				}
				if got := klineSourcePriceBasis(result, code, true); got != basis {
					t.Fatalf("basis %s want %s", got, basis)
				}
				inputs := klineSourceBarInputs(rows, "eastmoney", code, "none", true)
				if !math.IsNaN(inputs[279].Turnover) || !math.IsNaN(inputs[279].AvgPrice) {
					t.Fatal("fabricated stock cost/turnover")
				}
				if len(result.SourceIndicators) != 280 {
					t.Fatal("source rows not populated")
				}
				first := result.SourceIndicators[0].Overview
				last := result.SourceIndicators[279].Overview
				if first == nil || first.WindowBars != 1 || first.WindowComplete || last == nil || !last.WindowComplete {
					t.Fatalf("quote window summaries did not align with data rows: first=%+v last=%+v", first, last)
				}
				seenTD, seenFish := false, false
				for _, r := range result.SourceIndicators {
					seenTD = seenTD || r.IsYellow || r.IsOrange || r.YellowOut
					seenFish = seenFish || r.Xys1 != nil
					if r.BoxUpper != nil || r.VolRatio5 != nil || r.IsBreakout || r.Cys13 != nil || r.Xyshsl != nil || r.FishTierStatus != "not-applicable" || strings.Contains(r.VolText, "换手") {
						t.Fatalf("stock-only fields leaked: %+v", r)
					}
				}
				if !seenTD || !seenFish {
					t.Fatal("TD/momentum missing")
				}
				want := "ok"
				if period != "101" {
					want = "not-applicable"
				}
				if result.SourceIndicators[279].LiangWangStatus != want {
					t.Fatalf("king status: %s", result.SourceIndicators[279].LiangWangStatus)
				}
			})
		}
	}
}

func TestEastMoneyBoardFallbackPopulatesSourceIndicators(t *testing.T) {
	aiConfigTestDB(t)
	client := kLineHTTPClient()
	original := client.GetClient().Transport
	t.Cleanup(func() { client.SetTransport(original) })
	client.SetTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Hostname(), "eastmoney.com") || req.URL.Query().Get("secid") != "90.BK0475" {
			t.Errorf("unexpected board route %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`{"data":{"code":"BK0475","name":"bank","klines":["2026-11-30,10,11,12,9,1000,1000000,3,1,1,2"]}}`))}, nil
	}))
	for _, code := range []string{"90.BK0475", "BK0475"} {
		result := FetchKLineWithFallback(code, "", "101", 20, "")
		if result == nil || result.Source != "eastmoney" || len(result.SourceIndicators) != 1 || result.SourceIndicators[0].TDText == "—" || result.SourceIndicators[0].FishTierStatus != "not-applicable" {
			t.Fatalf("board source indicators not attached: %+v", result)
		}
	}
}
