package market

// 大盘温度取数的总预算（WB-MARKET-OVERVIEW-BUDGET-GO）：
// 冷缓存、外网源挂起时一次 GetMarketOverview 必须在预算内返回；超预算按本轮刷新失败处理，
// 上一轮快照原样保留（Stale + qErr），没有上一轮就报错不伪造。用例用可注入的慢源把 40s/批
// 的挂起做成确定条件，改前实现（无预算）在同一份用例上会跑完全部重试。

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

// msTestRestore 收尾时把可注入出口与共享快照恢复原样，不影响同包其它用例。
func msTestRestore(t *testing.T) {
	t.Helper()
	oldGet, oldClient := msOnlineGet, marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("offline test fallback")
	})})
	t.Cleanup(func() {
		msOnlineGet, marketSourceClient = oldGet, oldClient
	})
}

func msTestUniverse(n int) []msUniverseRow {
	out := make([]msUniverseRow, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, msUniverseRow{code: fmt.Sprintf("60%04d", i), name: fmt.Sprintf("测试%d", i), market: "sh"})
	}
	return out
}

func msTestFloat(v float64) *float64 { return &v }

func TestFetchUniverseFromReturnsOnlyDeduplicatedStocks(t *testing.T) {
	want := make([]UniverseSecurity, 0, 4001)
	for i := range 2000 {
		want = append(want,
			UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Name: "沪股", Market: "SH"},
			UniverseSecurity{Code: fmt.Sprintf("00%04d", i), Name: "深股", Market: "SZ"},
		)
	}
	want = append(want, UniverseSecurity{Code: "920001", Name: "京股", Market: "BJ"})
	raw := append([]UniverseSecurity(nil), want...)
	raw = append(raw,
		UniverseSecurity{Code: "158000", Market: "SZ"},
		UniverseSecurity{Code: "510300", Market: "SH"},
		UniverseSecurity{Code: "560001", Market: "SZ"}, // 错市场的基金也不能进入 A 股名单。
		UniverseSecurity{Code: "000001", Market: "SH", Ignore: true},
		UniverseSecurity{Code: "600000", Name: "重复", Market: "sh"},
		UniverseSecurity{Code: "830001", Market: "BJ", Ignore: true},
	)
	old := universeSources
	t.Cleanup(func() { universeSources = old })
	fetch := func(context.Context) ([]UniverseSecurity, error) { return raw, nil }
	universeSources = map[string]func(context.Context) ([]UniverseSecurity, error){UniverseSourceFuyao: fetch, UniverseSourceTDX: fetch}
	for _, source := range []string{UniverseSourceTDX, UniverseSourceFuyao} {
		t.Run(source, func(t *testing.T) {
			if source != UniverseSourceTDX {
				got, err := FetchUniverseFrom(context.Background(), source)
				if len(got) != 0 || err == nil || !strings.Contains(err.Error(), "含非股票标的") {
					t.Fatalf("unmarked ETFs must invalidate the stock universe: rows=%d err=%v", len(got), err)
				}
				raw[len(want)].Ignore = true
				raw[len(want)+1].Ignore = true
			}
			got, err := FetchUniverseFrom(context.Background(), source)
			if err != nil || len(got) != len(want) {
				t.Fatalf("filtered universe: got %d rows, want %d; err=%v", len(got), len(want), err)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("row %d: got %+v, want %+v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestMarketUniverseFromTDXRequiresAllExchanges(t *testing.T) {
	list := make([]UniverseSecurity, 0, 4002)
	for i := range 2000 {
		list = append(list,
			UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "SH"},
			UniverseSecurity{Code: fmt.Sprintf("00%04d", i), Market: "SZ"},
		)
	}
	for _, row := range []UniverseSecurity{
		{Code: "920001", Market: "SH"},               // wrong market
		{Code: "830001", Market: "BJ", Ignore: true}, // inactive listing; the segment itself remains valid
	} {
		list = append(list, row)
	}
	if rows, err := buildMarketUniverse(list, "通达信"); len(rows) != 0 || err == nil || !strings.Contains(err.Error(), "缺少北交所") {
		t.Fatalf("沪深 4000 只不构成三市名单：rows=%d error=%v", len(rows), err)
	}

	list = append(list,
		UniverseSecurity{Code: "920001", Market: "BJ"},
		UniverseSecurity{Code: "920001", Market: "BJ"},
	)
	if rows, err := buildMarketUniverse(list, "通达信"); len(rows) != 4001 || err != nil {
		t.Fatalf("沪深京名单应通过且排除错误市场、Ignore名单和重复：rows=%d error=%v", len(rows), err)
	}
}

func TestMarketUniverseKeepsSourceMarketAndOldBeijingStocks(t *testing.T) {
	var builder marketUniverseBuilder
	for _, row := range []UniverseSecurity{
		{Code: "600519", Market: "SH"},
		{Code: "300750", Market: "SZ"},
		{Code: "430047", Market: "BJ"},
		{Code: "830799", Market: "BJ"},
		{Code: "920001", Market: "BJ"},
		{Code: "899050", Market: "BJ"},
		{Code: "900901", Market: "SH"},
		{Code: "200002", Market: "SZ"},
		{Code: "510300", Market: "SH"},
		{Code: "600519", Market: "XX"},
	} {
		builder.add(row.Code, row.Code, row.Market)
	}
	if len(builder.rows) != 5 {
		t.Fatalf("A-share universe must include active old Beijing segments and exclude other instruments: %+v", builder.rows)
	}
	for i, want := range []string{"sh600519", "sz300750", "bj430047", "bj830799", "bj920001"} {
		if got := builder.rows[i].market + builder.rows[i].code; got != want {
			t.Errorf("source market lost: got %q, want %q", got, want)
		}
	}
}

func TestMarketSnapshotRejectsRowsWithoutPricedSample(t *testing.T) {
	msTestRestore(t)
	msOnlineGet = func(context.Context, string) ([]byte, error) {
		return []byte(`{"data":{"diff":[{"f12":"600000","f14":"空行情","f2":null,"f3":null,"f18":10}]}}`), nil
	}
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("offline fallback")
	})})
	list := []UniverseSecurity{{Code: "600000", Name: "空行情", Market: "sh"}}
	for _, source := range []string{QuotesSourceTencent, QuotesSourceEastmoney} {
		if q, err := FetchMarketQuotes(context.Background(), list, source); err == nil || len(q.Rows) != 0 {
			t.Fatalf("%s 无有效涨跌样本不得算一份行情：rows=%d error=%v", source, len(q.Rows), err)
		}
	}
}

func TestMarketSnapshotKeepsPricesFromSuccessfulBatches(t *testing.T) {
	msTestRestore(t)
	list := make([]UniverseSecurity, omBatchMax+1)
	for i := range list {
		list[i] = UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "sh"}
	}
	msOnlineGet = func(_ context.Context, url string) ([]byte, error) {
		switch {
		case strings.Contains(url, "1."+list[omBatchMax].Code):
			return nil, fmt.Errorf("最后一批超时")
		case strings.Contains(url, "1.600000"):
			return []byte(`{"data":{"diff":[{"f12":"600000","f2":13,"f3":1.5,"f18":12.8,"f124":1795132800}]}}`), nil
		default:
			return nil, fmt.Errorf("指数源不可用")
		}
	}
	q, err := FetchMarketQuotes(t.Context(), list, QuotesSourceEastmoney)
	if err != nil || len(q.Rows) != 1 || q.Rows[0].Code != "sh600000" ||
		q.Rows[0].Price == nil || *q.Rows[0].Price != 13 || !strings.Contains(q.Warning, "最后一批超时") {
		t.Fatalf("有一批失败时应该保留有效批次: %+v err=%v", q, err)
	}
}

func TestMarketRankDoesNotFillRowsWithMissingSortField(t *testing.T) {
	q := MarketQuotes{Universe: 1, Rows: []MarketSnapshotRow{{Code: "sh600000", Name: "空行情", PreClose: msTestFloat(10)}}}
	got := RankFrom(q, QuotesState{}, MarketRankRequest{Field: "change_pct", Limit: 100})
	if got.Matched != 0 || len(got.Rows) != 0 {
		t.Fatalf("排序字段未知不得按代码补位：matched=%d rows=%d", got.Matched, len(got.Rows))
	}
}

func TestQuoteChunkValuationAndSuspension(t *testing.T) {
	msTestRestore(t)
	for _, tc := range []struct {
		name, at, pe, dynamic, listDate string
		wantPE                          *float64
		wantDate                        string
		suspended                       bool
	}{
		{"before auction", "09:00:00", "12.5", "8.5", `19910403`, msTestFloat(12.5), "1991-04-03", false},
		{"auction", "09:29:59", "null", "8.5", `"19910403"`, nil, "1991-04-03", false},
		{"open", "09:30:00", `"-"`, "8.5", `0`, nil, "", true},
		{"lunch", "12:00:00", "0", "8.5", `20260230`, msTestFloat(0), "", true},
		{"after close", "15:30:00", "-2.5", "8.5", `null`, msTestFloat(-2.5), "", true},
		{"unknown PE", "10:00:00", "null", `"-"`, `"bad"`, nil, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, err := time.ParseInLocation(time.DateTime, "2026-11-20 "+tc.at, TradingLocation)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			msOnlineGet = func(_ context.Context, endpoint string) ([]byte, error) {
				calls++
				u, err := url.Parse(endpoint)
				if err != nil {
					t.Fatal(err)
				}
				fields := "," + u.Query().Get("fields") + ","
				for _, field := range []string{"f7", "f9", "f23", "f26", "f114", "f115"} {
					if !strings.Contains(fields, ","+field+",") {
						t.Errorf("missing request field %s", field)
					}
				}
				return []byte(fmt.Sprintf(`{"data":{"diff":[{"f12":"000001","f14":"平安银行","f2":10,"f18":10,"f17":0,"f15":"-","f16":null,"f5":0,"f7":3.2,"f9":%s,"f23":0.6,"f26":%s,"f115":%s,"f114":5.60,"f124":%d}]}}`, tc.dynamic, tc.listDate, tc.pe, at.Unix())), nil
			}
			rows, err := fetchQuoteChunk(t.Context(), map[string]msUniverseRow{"000001": {code: "000001", market: "sz"}}, []string{"000001"})
			if err != nil {
				t.Fatal(err)
			}
			r := rows["000001"]
			if calls != 1 || r.PB == nil || *r.PB != 0.6 || r.ListDate != tc.wantDate || r.Suspended != tc.suspended {
				t.Fatalf("calls=%d row=%+v", calls, r)
			}
			if tc.suspended {
				if r.ChangePct != nil || r.OpenPct != nil || r.Amplitude != nil {
					t.Fatalf("suspended row retained calculated fields: %+v", r)
				}
			} else if r.Amplitude == nil || *r.Amplitude != 3.2 || r.OpenPct != nil || r.ChangePct == nil || *r.ChangePct != 0 {
				t.Fatalf("auction row lost source amplitude or flat price: %+v", r)
			}
			if (r.PE == nil) != (tc.wantPE == nil) || (r.PE != nil && *r.PE != *tc.wantPE) {
				t.Fatalf("PE=%v want=%v", r.PE, tc.wantPE)
			}
			if r.PEStatic == nil || *r.PEStatic != 5.60 || r.LimitDown != nil {
				t.Fatal("static PE must come from f114 and absent limit down must stay unknown")
			}
		})
	}
}

func TestMarketSnapshotRowRecomputesAmplitudeWithoutOpen(t *testing.T) {
	row := tencentMarketSnapshotRow(SecurityQuote{Fields: map[string]string{
		"股票代码": "1.600519", "当前价格": "10", "昨日收盘价": "10",
		"今日最高价": "11", "今日最低价": "9", "振幅": "99", "成交的股票数": "100",
	}})
	if row.Code != "sh600519" || row.OpenPct != nil || row.Amplitude == nil || *row.Amplitude != 20 ||
		row.ChangePct == nil || *row.ChangePct != 0 {
		t.Fatalf("derived quote = %+v", row)
	}
}

func TestSnapshotSuspensionRequiresSourceTimeAndNoTrading(t *testing.T) {
	for _, tc := range []struct {
		name, asOf                        string
		open, high, low, preClose, volume *float64
		want                              bool
	}{
		{"missing time", "", nil, nil, nil, msTestFloat(10), nil, false},
		{"invalid time", "bad", nil, nil, nil, msTestFloat(10), nil, false},
		{"date only", "2026-11-20", nil, nil, nil, msTestFloat(10), nil, false},
		{"missing close", "2026-11-20 10:00:00", nil, nil, nil, nil, nil, false},
		{"traded open", "2026-11-20 10:00:00", msTestFloat(10), nil, nil, msTestFloat(10), nil, false},
		{"traded high", "2026-11-20 10:00:00", nil, msTestFloat(10), nil, msTestFloat(10), nil, false},
		{"traded low", "2026-11-20 10:00:00", nil, nil, msTestFloat(10), msTestFloat(10), nil, false},
		{"traded volume", "2026-11-20 10:00:00", nil, nil, nil, msTestFloat(10), msTestFloat(1), false},
		{"no volume", "2026-11-20 10:00:00", nil, nil, nil, msTestFloat(10), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SnapshotRowSuspended(tc.open, tc.high, tc.low, tc.preClose, tc.volume, tc.asOf); got != tc.want {
				t.Fatalf("suspended=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestTencentSnapshotAmplitudeFallbackAndSuspension(t *testing.T) {
	fields := map[string]string{"昨日收盘价": "10", "今日最高价": "11", "今日最低价": "9", "日期": "2026-11-20", "时间": "10:00:00", "跌停价": "0"}
	row := tencentMarketSnapshotRow(SecurityQuote{Code: "sz000001", Fields: fields})
	if row.Amplitude == nil || math.Abs(*row.Amplitude-20) > 1e-9 || row.LimitDown != nil {
		t.Fatalf("fallback: %+v", row)
	}
	fields["振幅"], fields["今日最高价"] = "0", "0"
	row = tencentMarketSnapshotRow(SecurityQuote{Code: "sz000001", Fields: fields})
	if row.Amplitude == nil || *row.Amplitude != 0 {
		t.Fatal("must preserve reported zero amplitude when the high is unavailable")
	}
	delete(fields, "振幅")
	fields["今日最高价"], fields["今日最低价"] = "0", "0"
	row = tencentMarketSnapshotRow(SecurityQuote{Code: "sz000001", Fields: fields})
	if row.Amplitude != nil || !row.Suspended {
		t.Fatalf("suspended: %+v", row)
	}
	fields["时间"] = "09:25:00"
	row = tencentMarketSnapshotRow(SecurityQuote{Code: "sz000001", Fields: fields})
	if row.Suspended {
		t.Fatal("auction is not suspension")
	}
}

func TestMarketRankValuationFields(t *testing.T) {
	for _, field := range []string{"amplitude", "pe_ttm", "pe_static", "pb"} {
		t.Run(field, func(t *testing.T) {
			if !IsMarketRankField(field) {
				t.Fatal("field rejected")
			}
			q := MarketQuotes{Rows: []MarketSnapshotRow{
				{Code: "missing"},
				{Code: "low", Amplitude: msTestFloat(0), PE: msTestFloat(0), PEStatic: msTestFloat(0), PB: msTestFloat(0)},
				{Code: "high", Amplitude: msTestFloat(2), PE: msTestFloat(2), PEStatic: msTestFloat(2), PB: msTestFloat(2)},
			}}
			r := RankFrom(q, QuotesState{}, MarketRankRequest{Field: field, Limit: 10})
			if r.Matched != 2 || len(r.Rows) != 2 || r.Rows[0].Code != "high" || r.Rows[1].Code != "low" {
				t.Fatalf("rank: %+v", r)
			}
		})
	}
}
