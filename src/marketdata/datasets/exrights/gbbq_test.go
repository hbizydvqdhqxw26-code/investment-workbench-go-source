package exrights

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	kline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

const sampleThrough = "2026-12-04"

func gbbqFixture(t *testing.T) gbbqFetch {
	t.Helper()
	data := fixture(t, "tdx-gbbq-category1.bin")
	return func(_ context.Context, code, through string) ([]sources.TDXExrights, error) {
		return sources.DecodeTDXExrights(data, code, through)
	}
}

func TestGbbqExrightsSamples(t *testing.T) {
	// Binary records from gbbq.zip (2026-12-04); XDXR from TCP 7709, category 1 only.
	for _, tc := range []struct {
		code  string
		count int
	}{{"sh600519", 30}, {"sz000001", 33}, {"sh600030", 28}, {"sh600036", 29}} {
		t.Run(tc.code, func(t *testing.T) {
			rows, err := gbbqFixture(t)(context.Background(), tc.code, sampleThrough)
			if err != nil || len(rows) != tc.count {
				t.Fatalf("got %d events, want %d: %v", len(rows), tc.count, err)
			}
			var tcp []struct {
				Date                                  string
				Fenhong, Peigujia, Songzhuangu, Peigu float64
			}
			if err := json.Unmarshal(fixture(t, "tdx-xdxr-"+tc.code+".json"), &tcp); err != nil || len(tcp) != tc.count {
				t.Fatalf("got %d XDXR events: %v", len(tcp), err)
			}
			xByDay := make(map[string][4]float64, len(tcp))
			for _, event := range tcp {
				xByDay[event.Date[:10]] = [4]float64{event.Fenhong, event.Peigujia, event.Songzhuangu, event.Peigu}
			}
			for _, row := range rows {
				want, ok := xByDay[row.Day]
				if !ok {
					t.Fatalf("XDXR missing %s", row.Day)
				}
				got := [4]float64{row.CashPerTen, row.RightsPrice, row.BonusPerTen, row.RightsPerTen}
				for i, v := range got {
					// XDXR's fixture stores the shortest JSON encoding of
					// float32, the same width as the four gbbq fields.
					if float32(v) != float32(want[i]) {
						t.Fatalf("%s: gbbq %v, XDXR %v", row.Day, got, want)
					}
				}
				delete(xByDay, row.Day)
			}
		})
	}
}

func useGBBQ(t *testing.T) {
	t.Helper()
	clock := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	events := newResolver(clock, func() string { return "" }, market.FetchFuyaoAdjustmentEvents, market.SourceJSONGet, gbbqFixture(t))
	events.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(events))
}

func TestForwardWithoutFuyaoKey(t *testing.T) {
	for _, tc := range []struct{ code, symbol, lastDay, file string }{
		{"sh600030", "600030.SH", "2022-01-28", "600030sh_20220128"},
		{"sh600036", "600036.SH", "2013-09-06", "600036sh_20130906"},
		{"sh600036", "600036.SH", "2010-03-17", "600036sh_20100317"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			src := &fakeSources{tickFlow: map[string][]byte{tc.symbol: fixture(t, "tickflow_none_"+tc.file+".json")}}
			useSources(t, "", src)
			useGBBQ(t)
			env := ClosedForward(context.Background(), tc.code, tc.lastDay, 4)
			if env.Status != contract.StatusOK || env.Provider != "tickflow+"+SourceGBBQ || len(env.Value.Bars) != 4 {
				t.Fatalf("免 Key 前复权: %+v", env)
			}
			qfq, _ := strconv.ParseFloat(env.Value.Bars[0].Close, 64)
			raw, _ := strconv.ParseFloat(env.Value.Bars[0].RawClose, 64)
			want := tickFlowFactor(t, tc.symbol, "tickflow_forward_"+tc.file+".json", "tickflow_none_"+tc.file+".json")
			if math.Abs(qfq/raw/want-1) > 1e-3 {
				t.Fatalf("got %.9f, TickFlow %.9f", qfq/raw, want)
			}
			for _, call := range src.calls {
				if strings.Contains(call, "RPT_IPO_ALLOTMENT") || strings.Contains(call, "adjustment-factors") {
					t.Fatalf("完整 gbbq 条款不需要回退: %v", src.calls)
				}
			}
		})
	}
}

func TestBackwardMatchesTickFlowMultipliers(t *testing.T) {
	for _, code := range []string{"sh600519", "sz000001", "sh600030", "sh600036"} {
		t.Run(code, func(t *testing.T) {
			useGBBQ(t)
			env := Through(context.Background(), code, sampleThrough)
			if !env.HasValue() || env.Provider != SourceGBBQ {
				t.Fatalf("事件流: %+v", env)
			}
			if code == "sz000001" {
				assertEarlyPingAnGBBQ(t, env.Value.Events)
			}
			var rows []struct {
				Day      string
				Close    float64
				Backward float64 `json:"backward_close"`
			}
			if err := json.Unmarshal(fixture(t, "tickflow-hfq-"+code+".json"), &rows); err != nil || len(rows) < 2 {
				t.Fatalf("TickFlow comparison sample: %v", err)
			}
			bars := make([]kline.Bar, len(rows))
			for i, row := range rows {
				bars[i] = kline.Bar{Day: row.Day, Close: strconv.FormatFloat(row.Close, 'f', -1, 64)}
			}
			hfq, issues := Backward(bars, env.Value.Events)
			if len(hfq) != len(bars) || hfq[0].Close != bars[0].Close {
				t.Fatalf("上市首根为基准: %d bars, issues=%+v", len(hfq), issues)
			}
			var prior, priorVendor float64 = 1, 1
			for i, row := range rows {
				price, err := strconv.ParseFloat(hfq[i].Close, 64)
				if err != nil || hfq[i].RawClose != bars[i].Close {
					t.Fatalf("%s: %+v: %v", row.Day, hfq[i], err)
				}
				mult, vendor := price/row.Close, row.Backward/row.Close
				got, want := mult/prior, vendor/priorVendor
				prior, priorVendor = mult, vendor
				switch code + "/" + row.Day {
				case "sh600519/2006-05-25", "sh600036/2006-02-27":
					if !hasIssue(issues, "exrights_share_reform_unverified") {
						t.Fatalf("股改口径差异需标明: %+v", issues)
					}
					continue
				case "sz000001/1991-08-17":
					// 通达信记录每 10 股送 10 股。
					want = 2
				case "sz000001/1992-03-23":
					// 深交所确认 2 送 1。行情源报告每股派 0.20 元，未取得发行人现金披露。
					want = 32.45 / ((32.45 - .2) / 1.5)
				}
				if math.Abs(got/want-1) > 1e-3 {
					t.Fatalf("%s 因子倒数 %.9f, 对照 %.9f", row.Day, got, want)
				}
			}
		})
	}
	bars := []kline.Bar{{Day: "2025-01-02", Close: "10"}, {Day: "2025-01-03", Close: "9"}}
	hfq, issues := Backward(bars, []Event{{ExDate: "2025-01-03", Unpriced: true}})
	if len(hfq) != 2 || hfq[0].Close != "10" || hfq[1].Close != "" || hfq[1].RawClose != "9" ||
		!hasIssue(issues, "exrights_unpriced_event") {
		t.Fatalf("后复权缺口需保留原价: %+v %+v", hfq, issues)
	}
}

func TestGBBQEarlyPingAnOpeningJump(t *testing.T) {
	useGBBQ(t)
	env := Through(context.Background(), "sz000001", sampleThrough)
	if env.Status != contract.StatusOK || env.Provider != SourceGBBQ {
		t.Fatalf("除权事件: %+v", env)
	}
	bars := []kline.Bar{
		{Day: "1991-08-10", Close: "29.24"},
		{Day: "1991-08-17", Open: "15", Close: "15.8"},
	}
	forward, issues := Forward(bars, env.Value.Events)
	if len(forward) != 2 || forward[0].Close != "14.62" || len(issues) > 0 {
		t.Fatalf("通达信除权参考价应为 14.62: %+v %+v", forward, issues)
	}
	reference, _ := strconv.ParseFloat(forward[0].Close, 64)
	open, _ := strconv.ParseFloat(bars[1].Open, 64)
	if math.Abs(open/reference-1-.026) > .0001 {
		t.Fatalf("除权日开盘跳空应约 +2.6%%: %.4f%%", 100*(open/reference-1))
	}
	backward, issues := Backward(bars, env.Value.Events)
	if len(backward) != 2 || backward[1].Open != "30" || backward[1].RawOpen != "15" || len(issues) > 0 {
		t.Fatalf("后复权开盘应为原价的两倍: %+v %+v", backward, issues)
	}
}

func TestEarlyPingAnDisclosedFactors(t *testing.T) {
	for _, tc := range []struct {
		previous kline.Bar
		event    Event
		close    string
		want     float64
	}{
		// 深圳发展银行发行保荐书：原普通股每 10 股配 3 股，每股 12 元。
		{kline.Bar{Day: "1991-08-10", Close: "29.24"}, Event{ExDate: "1991-08-17", RightsPerShare: .3, RightsPrice: 12}, "15.8", .863937704},
		// 深交所确认每 10 股送 5 股。每股派 0.20 元缺发行人现金披露。
		{kline.Bar{Day: "1992-03-20", Close: "32.45"}, Event{ExDate: "1992-03-23", BonusPerShare: .5}, "21.9", .666666667},
	} {
		t.Run(tc.event.ExDate, func(t *testing.T) {
			bars := []kline.Bar{tc.previous, {Day: tc.event.ExDate, Close: tc.close}}
			factors, gaps, issues := adjustmentFactors(bars, []Event{tc.event})
			if len(factors) != 2 || math.Abs(factors[1]-tc.want) > 1e-9 || len(gaps) > 0 || len(issues) > 0 {
				t.Fatalf("按已核实条款独立计算: factors=%v gaps=%v issues=%v", factors, gaps, issues)
			}
		})
	}
}

func assertEarlyPingAnGBBQ(t *testing.T, events []Event) {
	t.Helper()
	selected := make(map[string]Event)
	for _, event := range events {
		selected[event.ExDate] = event
	}
	rights := selected["1991-08-17"]
	if rights.RightsPerShare != 0 || rights.RightsPrice != 0 || rights.BonusPerShare != 1 || rights.CashPerShare != 0 {
		t.Fatalf("1991-08-17 应保留通达信原始行: %+v", rights)
	}
	split := selected["1992-03-23"]
	if split.BonusPerShare != .5 || split.CashPerShare != .2 {
		t.Fatalf("1992-03-23 应保留通达信原始行: %+v", split)
	}
}
