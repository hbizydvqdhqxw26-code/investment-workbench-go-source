package market

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

type quoteTransport func(*http.Request) (*http.Response, error)

func (transport quoteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestSecurityQuoteBatchKeepsProviderEmptyAndErrors(t *testing.T) {
	const sinaQuote = `var hq_str_bj920982="锦波生物,141.000,141.020,135.300,141.000,135.300,135.300,135.310,1091931,149993601.860,2342,135.300,100,135.250,100,135.230,200,135.220,1010,135.200,1000,135.310,1000,135.320,1225,135.330,1924,135.350,4414,135.360,2026-11-13,15:30:01,00";`
	client := resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "qt.gtimg.cn":
			return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`v_pv_none_match="1";`))}, nil
		case "hq.sinajs.cn":
			if !strings.Contains(req.URL.Path, "list=sh600519,bj920982,bj929999,bj929998") {
				t.Fatalf("unexpected Sina request %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sinaQuote + `var hq_str_bj929999="";`))}, nil
		default:
			return nil, fmt.Errorf("unknown host")
		}
	})})
	batch := ReadSecurityQuotes(t.Context(), client, []string{"sh600519", "bj920982", "bj929999", "bj929998"})
	if len(batch.Rows) != 1 || batch.Rows[0].Code != "bj920982" || batch.Rows[0].Fields["当前价格"] != "135.300" ||
		batch.Rows[0].FetchedAt.IsZero() || batch.Empty["bj929999"].IsZero() || !batch.Empty["sh600519"].IsZero() ||
		batch.Errors["sh600519"] == nil || batch.Errors["bj929998"] == nil {
		t.Fatalf("unexpected batch: %+v", batch)
	}
}

func TestTencentSecurityQuotePreservesFieldOffsetsAndIdentity(t *testing.T) {
	parts := make([]string, 80)
	parts[1], parts[2] = "平安银行", "000001"
	parts[3], parts[4], parts[5] = "12.07", "11.79", "11.76"
	parts[6], parts[9], parts[10] = "2189430", "12.06", "1576"
	parts[30], parts[33], parts[34], parts[37] = "20261113161500", "12.10", "11.70", "262448"
	parts[49], parts[78] = "1.91", "CNY"
	parts[38], parts[39], parts[43] = "1.10", " 5.62 ", " 3.39 "
	parts[44], parts[45], parts[46] = "2371.37", "2371.40", " 0.61 "
	parts[47], parts[48], parts[53] = "12.97", " 10.61 ", " 5.83 "
	row, err := ParseTencentSecurityQuote(`v_sz000001="` + strings.Join(parts, "~") + `";`)
	if err != nil || row.Code != "sz000001" || row.Currency != "CNY" || row.Fields["日期"] != "2026-11-13" ||
		row.Fields["时间"] != "16:15:00" || row.Fields["今日最高价"] != "12.10" || row.Fields["成交的股票数"] != "218943000" ||
		row.Fields["成交金额"] != "2624480000" || row.Fields["买一申报"] != "1576" {
		t.Fatalf("offset mismatch: %+v, %v", row, err)
	}
	for field, want := range map[string]string{
		"市盈率TTM": "5.62", "振幅": "3.39", "市净率": "0.61", "跌停价": "10.61", "市盈率静": "5.83",
		"换手率": "1.10", "流通市值": "237137000000", "总市值": "237140000000", "涨停价": "12.97", "量比": "1.91",
	} {
		if row.Fields[field] != want {
			t.Errorf("%s = %q, want %q", field, row.Fields[field], want)
		}
	}
	snapshot := tencentMarketSnapshotRow(row)
	for field, want := range map[string]float64{"pe_ttm": 5.62, "amplitude": 3.3927056828, "pb": 0.61, "pe_static": 5.83} {
		if got := msFieldValue(&snapshot, field); got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("snapshot %s = %v, want %v", field, got, want)
		}
	}
	if snapshot.LimitDown == nil || *snapshot.LimitDown != 10.61 || snapshot.Suspended {
		t.Fatalf("snapshot metadata: %+v", snapshot)
	}
	parts[2] = "600519"
	if _, err := ParseTencentSecurityQuote(`v_sz000001="` + strings.Join(parts, "~") + `";`); err == nil {
		t.Fatal("accepted the wrong identity in the quote payload")
	}
	parts[2], parts[30] = "000001", "bad"
	row, err = ParseTencentSecurityQuote(`v_sz000001="` + strings.Join(parts, "~") + `";`)
	if err != nil || row.Fields["日期"] != "" || row.Fields["时间"] != "bad" {
		t.Fatalf("malformed timestamp was not retained as unknown: %+v, %v", row, err)
	}
}

func TestMarketSnapshotUsesTencentWithActualUnitsAndProvider(t *testing.T) {
	msTestRestore(t)
	msOnlineGet = func(context.Context, string) ([]byte, error) { return nil, fmt.Errorf("eastmoney unavailable") }
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		parts := make([]string, 80)
		parts[1], parts[2] = "平安银行", "000001"
		parts[3], parts[4], parts[6] = "12.07", "11.79", "2189430"
		parts[30], parts[37], parts[38], parts[44], parts[45], parts[49], parts[78] = "20261113161500", "262448", "1.10", "2371.37", "2371.40", "1.91", "CNY"
		body := `v_sz000001="` + strings.Join(parts, "~") + `";`
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	q, err := FetchMarketQuotes(context.Background(), []UniverseSecurity{{Code: "000001", Name: "平安银行", Market: "sz"}}, QuotesSourceTencent)
	if err != nil || q.Provider != "腾讯全市场行情" || q.Warning != "" || len(q.Rows) != 1 {
		t.Fatalf("tencent quotes mismatch: provider=%q error=%v warning=%q rows=%d", q.Provider, err, q.Warning, len(q.Rows))
	}
	row := q.Rows[0]
	if row.Price == nil || *row.Price != 12.07 || row.PreClose == nil || *row.PreClose != 11.79 ||
		row.Volume == nil || *row.Volume != 2189430 || row.Amount == nil || *row.Amount != 2624480000 ||
		row.Turnover == nil || *row.Turnover != 1.10 ||
		row.FloatMV == nil || *row.FloatMV != 237137000000 ||
		row.TotalMV == nil || *row.TotalMV != 237140000000 ||
		row.ChangePct == nil || row.AsOf != "2026-11-13 16:15:00" || row.MainNet != nil {
		t.Fatalf("fallback row mismatch: %+v", row)
	}
	rank := RankFrom(q, QuotesState{FetchedAt: "2026-11-13 16:15:05"}, MarketRankRequest{Field: "change_pct", Limit: 10})
	if rank.Stale || rank.Matched != 1 || len(rank.Rows) != 1 || rank.Provider != "腾讯全市场行情" {
		t.Fatalf("fresh fallback must not look stale: %+v", rank)
	}
}
