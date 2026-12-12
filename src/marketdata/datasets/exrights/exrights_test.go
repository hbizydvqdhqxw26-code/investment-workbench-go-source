package exrights

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	kline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

type fakeSources struct {
	tickFlow  map[string][]byte // symbols → 不复权日线
	fuyao     map[string][]byte // thscode → 除权事件
	eastmoney map[string][]byte // 6 位代码 → 配股清单；缺省时请求失败
	calls     []string
}

// useSources 用真实响应样例模拟三个在线源：TickFlow 与扶摇走行情出口的 HTTP 传输，东财走在线源 JSON 出口。
func useSources(t *testing.T, fuyaoKey string, src *fakeSources) {
	t.Helper()
	t.Setenv("FUYAO_API_KEY", fuyaoKey)
	t.Setenv("TICKFLOW_API_KEY", "")
	restore := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		src.calls = append(src.calls, endpoint)
		for code, body := range src.eastmoney {
			if strings.Contains(endpoint, "RPT_IPO_ALLOTMENT") && strings.Contains(endpoint, "%22"+code+"%22") {
				return body, nil
			}
		}
		return nil, io.ErrUnexpectedEOF
	}, roundTrip(func(req *http.Request) (*http.Response, error) {
		src.calls = append(src.calls, req.URL.String())
		q := req.URL.Query()
		body, ok := src.tickFlow[q.Get("symbols")]
		if strings.Contains(req.URL.Path, "adjustment-factors") {
			body, ok = src.fuyao[q.Get("thscode")]
			ok = ok && req.Header.Get("X-API-Key") == fuyaoKey
		} else {
			ok = ok && q.Get("adjust") == "none"
		}
		if !ok {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
	}))
	t.Cleanup(restore)
	clk := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	bars := kline.NewUnadjustedResolver(clk)
	bars.Breaker = resolve.NewBreaker()
	t.Cleanup(kline.UseUnadjusted(bars))
	// These cases isolate the original Fuyao/Eastmoney fallback.
	events := newResolver(clk, func() string { return market.ProviderAPIKey(market.ProviderKeyFuyao) },
		market.FetchFuyaoAdjustmentEvents, market.SourceJSONGet, nil)
	events.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(events))
}

// tickFlowFactor 从 TickFlow 同一窗口的 forward / none 两份真实返回取「首根前复权乘数 ÷ 末根前复权乘数」：
// 即窗口内除权事件的因子之积，与基准日无关。
func tickFlowFactor(t *testing.T, symbol, forwardName, noneName string) float64 {
	t.Helper()
	closes := func(name string) []float64 {
		var reply struct {
			Data map[string]struct {
				Close []float64 `json:"close"`
			} `json:"data"`
		}
		if err := json.Unmarshal(fixture(t, name), &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Data[symbol].Close
	}
	fwd, raw := closes(forwardName), closes(noneName)
	n := len(raw) - 1
	return fwd[0] / raw[0] / (fwd[n] / raw[n])
}

func TestClosedForwardMatchesTickFlowAcrossRightsIssues(t *testing.T) {
	for _, tc := range []struct {
		code, symbol, lastDay, file string
	}{
		{"sh600030", "600030.SH", "2022-01-28", "600030sh_20220128"}, // 2022-01-27 每 10 配 1.5，配股价 14.43，除权前停牌
		{"sh600036", "600036.SH", "2013-09-06", "600036sh_20130906"}, // 2013-09-05 每 10 配 1.74，9.29
		{"sh600036", "600036.SH", "2010-03-17", "600036sh_20100317"}, // 2010-03-15 每 10 配 1.3，8.85
	} {
		t.Run(tc.file, func(t *testing.T) {
			six := tc.code[2:]
			useSources(t, "test-fuyao-key", &fakeSources{
				tickFlow:  map[string][]byte{tc.symbol: fixture(t, "tickflow_none_"+tc.file+".json")},
				fuyao:     map[string][]byte{tc.symbol: fixture(t, "fuyao_adjustment_"+six+".json")},
				eastmoney: map[string][]byte{six: fixture(t, "eastmoney_allotment_"+six+".json")},
			})
			env := ClosedForward(context.Background(), tc.code, tc.lastDay, 4)
			if env.Status != contract.StatusOK || env.Value.Adjustment != "qfq" || len(env.Value.Bars) != 4 ||
				env.Provider != "tickflow+"+SourceFuyao+"+"+SourceEastmoney || env.AsOf != tc.lastDay {
				t.Fatalf("应给出完整前复权: %+v", env)
			}
			bars := env.Value.Bars
			last := bars[3]
			if last.Day != tc.lastDay || last.Close != last.RawClose {
				t.Fatalf("基准日是末根，末根前复权价等于实际成交价: %+v", last)
			}
			qfq, _ := strconv.ParseFloat(bars[0].Close, 64)
			raw, _ := strconv.ParseFloat(bars[0].RawClose, 64)
			want := tickFlowFactor(t, tc.symbol, "tickflow_forward_"+tc.file+".json", "tickflow_none_"+tc.file+".json")
			got := qfq / raw
			t.Logf("因子 %.6f，TickFlow %.6f", got, want)
			if math.Abs(got/want-1) > 1e-3 {
				t.Fatalf("配股前一根的因子 %.6f 与 TickFlow %.6f 相差超过 0.1%%", got, want)
			}
		})
	}
}

func TestClosedForwardWithoutRightsTermsCutsBeforeUnpricedEvent(t *testing.T) {
	src := &fakeSources{
		tickFlow: map[string][]byte{"600030.SH": fixture(t, "tickflow_none_600030sh_20220128.json")},
		fuyao:    map[string][]byte{"600030.SH": fixture(t, "fuyao_adjustment_600030.json")},
	}
	useSources(t, "test-fuyao-key", src)
	env := ClosedForward(context.Background(), "sh600030", "2022-01-28", 4)
	if env.Status != contract.StatusPartial || len(env.Value.Bars) != 2 || env.Value.Bars[0].Day != "2022-01-27" {
		t.Fatalf("配股条款取不到时只留除权日起的各根: %+v", env)
	}
	for _, code := range []string{"exrights_rights_unchecked", "exrights_unpriced_event"} {
		if !hasIssue(env.Issues, code) {
			t.Fatalf("缺少结构化缺口 %s: %+v", code, env.Issues)
		}
	}
}

func TestClosedForwardNeedsFuyaoKey(t *testing.T) {
	src := &fakeSources{tickFlow: map[string][]byte{"600030.SH": fixture(t, "tickflow_none_600030sh_20220128.json")}}
	useSources(t, "", src)
	env := ClosedForward(context.Background(), "sh600030", "2022-01-28", 4)
	if env.HasValue() || !hasIssue(env.Issues, "exrights_events_unavailable") {
		t.Fatalf("没有扶摇 Key 时不给前复权: %+v", env)
	}
	for _, call := range src.calls {
		if strings.Contains(call, "adjustment-factors") || strings.Contains(call, "RPT_IPO_ALLOTMENT") {
			t.Fatalf("没有 Key 时不应请求事件源: %v", src.calls)
		}
	}
	if index := ClosedForward(context.Background(), "sh000905", "2022-01-28", 4); index.HasValue() || !hasIssue(index.Issues, "exrights_stock_only") {
		t.Fatalf("指数不做前复权: %+v", index)
	}
}

func TestMergeKeepsRightsOnDividendDayAndTransfersInBonus(t *testing.T) {
	rows, err := market.ParseFuyaoAdjustmentEvents(fixture(t, "fuyao_adjustment_000001.json"), "000001.SZ", "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	rights, err := parseAllotments(fixture(t, "eastmoney_allotment_000001.json"), "sz000001", "2026-12-03")
	if err != nil || len(rights) != 3 {
		t.Fatalf("000001 应有 3 次配股: %v %+v", err, rights)
	}
	got := map[string]Event{}
	for _, event := range merge("sz000001", "2026-12-03", rows, rights, true).Events {
		got[event.ExDate] = event
	}
	// 1993-05-24：扶摇只有分红送转一行（送 0.35 + 转 0.5），同日的每 10 配 1、16 元没有占位，只能靠东财清单补上。
	if e := got["1993-05-24"]; e.Unpriced || math.Abs(e.BonusPerShare-0.85) > 1e-9 || e.RightsPerShare != 0.1 || e.RightsPrice != 16 {
		t.Fatalf("同日分红与配股应合并: %+v", e)
	}
	if _, ok := got["1991-05-02"]; !ok {
		t.Fatalf("1991 年夏令时时间戳应落在当天: %+v", got)
	}
	empty, err := parseAllotments(fixture(t, "eastmoney_allotment_600519.json"), "sh600519", "2026-12-03")
	if err != nil || len(empty) != 0 {
		t.Fatalf("东财「返回数据为空」即确实没有配股: %v %+v", err, empty)
	}
}

func hasIssue(issues []contract.Issue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}
