package data

import (
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bensema/gotdx/types"
	"github.com/go-resty/resty/v2"
)

func TestTDXContractRoutesAndExtendedCategories(t *testing.T) {
	for _, tt := range []struct {
		raw, code string
		market    uint8
	}{
		{"600519", "600519", uint8(types.MarketSH)},
		{"000001", "000001", uint8(types.MarketSZ)},
		{"300750", "300750", uint8(types.MarketSZ)},
		{"920001", "920001", uint8(types.MarketBJ)},
		{"430047", "430047", uint8(types.MarketBJ)},
		{"830799", "830799", uint8(types.MarketBJ)},
		{"872808", "872808", uint8(types.MarketBJ)},
		{"sh000001", "000001", uint8(types.MarketSH)},
		{"sz399001", "399001", uint8(types.MarketSZ)},
		{"bj899050", "899050", uint8(types.MarketBJ)},
		{"900901", "900901", uint8(types.MarketSH)},
		{"510300", "510300", uint8(types.MarketSH)},
		{"110001", "110001", uint8(types.MarketSH)},
		{"hk700", "00700", uint8(types.MarketHK)},
		{"hk00700", "00700", uint8(types.MarketHK)},
		{"00700.HK", "00700", uint8(types.MarketHK)},
		{"usAAPL", "AAPL", uint8(types.MarketUSA)},
		{"AAPL.US", "AAPL", uint8(types.MarketUSA)},
		{"USB.US", "USB", uint8(types.MarketUSA)},
		{"gb_aapl", "AAPL", uint8(types.MarketUSA)},
		{"gb_BRK_B", "BRK_B", uint8(types.MarketUSA)},
		{"600519.SS", "600519", uint8(types.MarketSH)},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			market, code := tdxQuoteRoute(tt.raw)
			if market != tt.market || code != tt.code {
				t.Fatalf("route = (%d, %q), want (%d, %q)", market, code, tt.market, tt.code)
			}
		})
	}
	for _, tt := range []struct {
		raw, code string
		category  uint8
	}{
		{"hk700", "00700", 31}, {"00700.HK", "00700", 31},
		{"hk8063", "08063", 48}, {"08063.HK", "08063", 48},
		{"usAAPL", "AAPL", 74}, {"AAPL.US", "AAPL", 74}, {"USB.US", "USB", 74},
		{"gb_BRK_B", "BRK_B", 74}, {"930599.CSI", "930599", 62},
	} {
		category, code, ok := macExMarketFromStockCode(tt.raw)
		if !ok || category != tt.category || code != tt.code {
			t.Fatalf("extended %s = (%d, %q, %v)", tt.raw, category, code, ok)
		}
	}
	for _, raw := range []string{"sh000001", "600519.SS", "930599", "not-a-code", "hk12x"} {
		if _, _, ok := macExMarketFromStockCode(raw); ok {
			t.Fatalf("unexpected extended route for %s", raw)
		}
	}
	// CSI must reach ExKLine2/category 62, never the mainland MACSymbolBars protocol.
	if _, code := tdxQuoteRoute("930599.CSI"); code != "" {
		t.Fatalf("CSI leaked into main-market requests: %q", code)
	}
}

func TestEastmoneyContractConsumerRequests(t *testing.T) {
	for _, tt := range []struct{ raw, secid string }{
		{"930599.CSI", "90.930599"}, {"600519.SS", "1.600519"},
		{"100.KS11", "100.KS11"}, {"100.HSI", "100.HSI"}, {"177.000660", "177.000660"},
		{"sh000001", "1.000001"}, {"bj430047", "0.430047"},
		{"0.399001", "0.399001"}, {"128.00700", "128.00700"},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			requests := 0
			client := resty.New().SetTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				if got := req.URL.Query().Get("secid"); got != tt.secid {
					t.Errorf("%s secid = %q, want %q", req.URL.Path, got, tt.secid)
				}
				body := `{"data":{"code":"sample","klines":["2026-11-19,10,11,12,9,100,110000,3,2,1,1"],"trends":["2026-11-19 09:30,10,11,12,9,100,110000,11"]}}`
				return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
			}))
			api := &EastMoneyKLineApi{client: client}
			if !api.ValidateStockCode(tt.raw) {
				t.Fatal("valid source identifier rejected")
			}
			if rows := api.GetKLineData(tt.raw, "101", "none", 1); rows == nil || len(*rows) != 1 {
				t.Fatalf("history request failed: %v", rows)
			}
			if trend := api.GetGlobalIndexTrend(tt.raw); trend == nil || len(trend.Items) != 1 {
				t.Fatalf("trend request failed: %+v", trend)
			}
			if requests != 2 {
				t.Fatalf("requests = %d, want both history and trend", requests)
			}
		})
	}
}

func TestSinaAndTencentContractConsumerSymbols(t *testing.T) {
	for _, tt := range []struct{ raw, symbol string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"},
		{"920001", "bj920001"}, {"900901", "sh900901"}, {"510300", "sh510300"},
		{"600519.SS", "sh600519"}, {"sh000001", "sh000001"}, {"sz399001", "sz399001"},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			client := resty.New().SetTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
				var body string
				q := req.URL.Query()
				switch req.URL.Hostname() {
				case "quotes.sina.cn":
					if got := q.Get("symbol"); got != tt.symbol {
						t.Errorf("Sina symbol = %q", got)
					}
					body = `[{"day":"2026-11-19","open":"10","high":"12","low":"9","close":"11","volume":"100"}]`
				case "hq.sinajs.cn":
					want := tt.symbol
					if strings.HasPrefix(want, "bj") {
						want = "sb" + want[2:]
					}
					_, got, found := strings.Cut(req.URL.Path, "&list=")
					if !found || got != want {
						t.Errorf("Sina realtime = %q, want %q", got, want)
					}
					fields := make([]string, 32)
					fields[1], fields[2], fields[3], fields[4], fields[5], fields[8], fields[9] = "10", "10", "11", "12", "9", "100", "1100"
					fields[30], fields[31] = "2026-11-20", "15:00:00"
					body = `var hq_str_sample="` + strings.Join(fields, ",") + `";`
				default:
					if got := strings.Split(q.Get("param"), ",")[0]; got != tt.symbol {
						t.Errorf("Tencent symbol = %q", got)
					}
					body = fmt.Sprintf(`{"code":0,"data":{%q:{"day":[["2026-11-19","10","11","12","9","100"]]}}}`, tt.symbol)
				}
				return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
			}))
			sina := &SinaKLineApi{client: client}
			rows := sina.GetKLineData(tt.raw, "5", 1)
			if rows == nil || len(*rows) != 1 {
				t.Fatalf("Sina history = %v", rows)
			}
			now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
			if updated := sina.appendTodayKLine(*rows, tt.raw, "101", now); len(updated) != 2 || updated[1].Close != "11.00" {
				t.Fatalf("Sina realtime = %+v", updated)
			}
			tencent := &TencentKLineApi{client: client}
			if rows := tencent.GetKLineData(tt.raw, "101", 1); rows == nil || len(*rows) != 1 {
				t.Fatalf("Tencent history = %v", rows)
			}
		})
	}
	for _, raw := range []string{"usDJI", "usAAPL", "AAPL.US", "gb_BRK_B"} {
		t.Run(raw, func(t *testing.T) {
			want := "usAAPL"
			if raw == "usDJI" {
				want = "usDJI"
			}
			if raw == "gb_BRK_B" {
				want = "usBRK_B"
			}
			called := false
			client := resty.New().SetTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
				called = true
				if got := strings.Split(req.URL.Query().Get("param"), ",")[0]; got != want {
					t.Errorf("Tencent external symbol = %q, want %q", got, want)
				}
				body := fmt.Sprintf(`{"code":0,"data":{%q:{"day":[["2026-11-19","10","11","12","9","100"]]}}}`, want)
				return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
			}))
			rows := (&TencentKLineApi{client: client}).GetKLineData(raw, "101", 1)
			if !called || rows == nil || len(*rows) != 1 {
				t.Fatalf("external request = %v, %v", called, rows)
			}
		})
	}
}

func TestBeijingContractConsumersKeepActivityAndTurnover(t *testing.T) {
	for _, code := range []string{"bj430047", "bj830799", "bj872808", "bj920001"} {
		raw := kline.Bar{Day: "2026-11-19", Open: "10", High: "12", Low: "9", Close: "11",
			RawClose: "11", Volume: "100", VolumeUnit: "shares", TurnoverRate: "1.25"}
		series := kline.Series{Source: "sina", Adjustment: "none", Bars: []kline.Bar{raw}}
		view := sharedDailyView(resolve.Envelope[kline.Series]{Status: contract.StatusOK, Value: series}, code, "101")
		row := (*view.Data)[0]
		if row.VolumeUnit != "shares" || row.RawClose != "11" || row.TurnoverRate != "1.25" {
			t.Fatalf("%s activity lost: %+v", code, row)
		}
	}
}

func TestHoldingQuoteCodesUseContractMarkets(t *testing.T) {
	for _, tt := range []struct{ raw, market, want string }{
		{"920001", "A", "bj920001"}, {"430047", "A", "bj430047"},
		{"830799", "A", "bj830799"}, {"872808", "A", "bj872808"},
		{"900901", "A", "sh900901"}, {"510300", "A", "sh510300"},
		{"700", "HK", "hk00700"}, {"BRK_B", "US", "gb_brk_b"},
		{"sh60000", "A", ""}, {"730001", "A", ""},
	} {
		if got := stockQuoteCode(tt.raw, tt.market); got != tt.want {
			t.Errorf("holding %s/%s = %q, want %q", tt.market, tt.raw, got, tt.want)
		}
	}
}

func TestWatchMetricsContractInputsDeduplicateInOrder(t *testing.T) {
	// A cache hit at the production entry proves its batch key uses the same
	// normalized order and excludes invalid input, without calling online sources.
	withGlobalIndexTransport(t, marketTestTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("normalized batch unexpectedly missed its cache: %s", req.URL.Path)
		return nil, fmt.Errorf("unexpected online request")
	}))
	want := []OnlineMetrics{{Code: "430047"}, {Code: "920001"}, {Code: "900901"}, {Code: "510300"}}
	api := NewOnlineMetricsApi()
	api.resKey, api.resAt, api.res = "430047,920001,900901,510300", time.Now(), want
	got := api.GetWatchMetrics([]string{"430047.BJ", "bj430047", "920001", "900901.SH", "510300", "730001", "bad", ""})
	if len(got) != len(want) {
		t.Fatalf("batch length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Code != want[i].Code {
			t.Errorf("batch[%d] = %q, want %q", i, got[i].Code, want[i].Code)
		}
	}
}

func TestFundKLineSecid(t *testing.T) {
	for _, tt := range []struct{ raw, want string }{
		{"510300", "1.510300"},
		{"159915", "0.159915"},
		{"160105", "0.160105"},
		{"510300 ", "1.510300"},
		{"600519", ""},
		{"", ""},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			if got := fundKLineSecid(tt.raw); got != tt.want {
				t.Fatalf("fundKLineSecid(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestOnExchangeFundSinaCode(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want string
		ok   bool
	}{
		{"510300", "sh510300", true},
		{"159915", "sz159915", true},
		{"160105", "sz160105", true},
		{"501000", "sh501000", true},
		{"000001", "", false},
		{"110022", "", false},
	} {
		got, ok := onExchangeFundSinaCode(tt.raw)
		if ok != tt.ok || got != tt.want {
			t.Fatalf("onExchangeFundSinaCode(%q) = (%q, %v), want (%q, %v)", tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}
