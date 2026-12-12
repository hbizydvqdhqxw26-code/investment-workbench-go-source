package raw

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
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

// useUnadjustedSources 用真实响应样例模拟两个在线源：TickFlow 走行情出口的 HTTP 传输，腾讯走在线源 JSON 出口。
// tickFlow 为 nil 时 TickFlow 返回 HTTP 500。
func useUnadjustedSources(t *testing.T, tickFlow map[string][]byte, tencent map[string][]byte) *[]string {
	t.Helper()
	var calls []string
	restore := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls = append(calls, endpoint)
		for code, body := range tencent {
			if strings.Contains(endpoint, "param="+code+"%2Cday%2C") {
				return body, nil
			}
		}
		return nil, io.ErrUnexpectedEOF
	}, roundTrip(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.String())
		if body, ok := tickFlow[req.URL.Query().Get("symbols")]; ok && req.URL.Query().Get("adjust") == "none" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}))
	t.Cleanup(restore)
	clk := testkit.ResolveClock(testkit.At("2026-12-04 10:00"), testkit.Calendar{})
	r := NewUnadjustedResolver(clk)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(UseUnadjusted(r))
	return &calls
}

func TestClosedUnadjustedReadsTickFlowRealResponse(t *testing.T) {
	useUnadjustedSources(t, map[string][]byte{
		"600519.SH": fixture(t, "tickflow_none_600519sh.json"),
		"000905.SH": fixture(t, "tickflow_none_000905sh.json"),
	}, nil)

	stock := ClosedUnadjusted(context.Background(), "sh600519", "2026-12-03", 6)
	if stock.Status != contract.StatusOK || stock.Provider != SourceTickFlow || stock.Value.Adjustment != "none" || len(stock.Value.Bars) != 6 {
		t.Fatalf("个股应取 TickFlow 完整 6 根不复权日线: %+v", stock)
	}
	last := stock.Value.Bars[5]
	if last.Day != "2026-12-03" || last.Close != "1485" || last.Volume != "29834" || last.VolumeUnit != "hands" ||
		last.Amount != "4403979322" || last.RawClose != last.Close {
		t.Fatalf("末根字段或单位不符: %+v", last)
	}
	for _, bar := range stock.Value.Bars {
		if bar.PreClose != "" {
			t.Fatalf("个股不应由上一根收盘推出昨收（除权日不成立）: %+v", bar)
		}
	}

	index := ClosedUnadjusted(context.Background(), "sh000905", "2026-12-03", 5)
	if index.Status != contract.StatusOK || len(index.Value.Bars) != 5 {
		t.Fatalf("指数多取一根后应裁回 5 根: %+v", index)
	}
	first := index.Value.Bars[0]
	if first.Day != "2026-11-27" || first.PreClose != "5863.336" || index.Value.Bars[4].PreClose != "6572.84" {
		t.Fatalf("指数昨收应取同源上一交易日收盘: %+v", index.Value.Bars)
	}
}

func TestTickFlowExplicitEmptyCompletesPinnedHistory(t *testing.T) {
	useUnadjustedSources(t, map[string][]byte{"600519.SH": []byte(`{"data":{}}`)}, nil)
	ctx := context.Background()
	const beforeListing = "2001-08-26"
	got := closedUnadjusted(ctx, "sh600519", beforeListing, 6, SourceTickFlow, false)
	if got.Status != contract.StatusEmpty || !got.Value.HistoryExhausted {
		t.Fatalf("expected confirmed pinned end of history, got %+v", got)
	}
	unpinned := ClosedUnadjusted(ctx, "sh600519", beforeListing, 6)
	if unpinned.Status == contract.StatusEmpty {
		t.Fatalf("an empty candidate must not end a search across sources: %+v", unpinned)
	}
}

func TestClosedUnadjustedFallsBackToTencentRealResponse(t *testing.T) {
	calls := useUnadjustedSources(t, nil, map[string][]byte{
		"sh600519": fixture(t, "tencent_day_sh600519.json"),
		"sh000905": fixture(t, "tencent_day_sh000905.json"),
	})

	stock := ClosedUnadjusted(context.Background(), "sh600519", "2026-12-03", 5)
	if stock.Status != contract.StatusPartial || stock.Provider != SourceTencent || len(stock.Value.Bars) != 5 {
		t.Fatalf("TickFlow 失败应退到腾讯并标缺成交额: %+v calls=%v", stock, *calls)
	}
	if !hasIssue(stock.Issues, "kline_missing_amount") {
		t.Fatalf("腾讯缺成交额应给出结构化问题: %+v", stock.Issues)
	}
	last := stock.Value.Bars[4]
	if last.Day != "2026-12-03" || last.Open != "1477.02" || last.Close != "1485" || last.Volume != "29834" || last.Amount != "" {
		t.Fatalf("腾讯末根应与 TickFlow 实际成交价一致且不编造成交额: %+v", last)
	}

	index := ClosedUnadjusted(context.Background(), "sh000905", "2026-12-03", 2)
	bars := index.Value.Bars
	if index.Provider != SourceTencent || len(bars) != 2 || bars[0].PreClose != "6496.36" || bars[0].Volume != "" {
		t.Fatalf("腾讯指数：昨收取上一交易日收盘、成交量单位未证实时留空: %+v", index)
	}
}

func TestClosedUnadjustedSkipsTencentForBeijing(t *testing.T) {
	calls := useUnadjustedSources(t, nil, nil)
	env := ClosedUnadjusted(context.Background(), "bj920000", "2026-12-03", 5)
	if env.HasValue() {
		t.Fatalf("TickFlow 失败时北交所没有备源: %+v", env)
	}
	for _, call := range *calls {
		if strings.Contains(call, "gtimg") {
			t.Fatalf("北交所不应请求腾讯: %v", *calls)
		}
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
