package market

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestBKConstituentSupplementSkipsOptionalAndSuspended(t *testing.T) {
	var calls atomic.Int32
	old := marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`v_pv_none_match="1";`))}, nil
	})})
	t.Cleanup(func() { marketSourceClient = old })
	for _, suspended := range []bool{false, true} {
		out := BKConstituentsFetch{Code: "BK1239", State: BKConstituentsOK, Total: 1, Errors: map[string]string{}}
		row := bkConstituentsRow{F12: "000521", F13: 0, F14: "sample", F18: 10, F124: "2026-11-16 15:00:00", F2: 11, F3: 10, F5: 100, F6: 110000}
		if suspended {
			row.F2, row.F3, row.F5, row.F6 = nil, nil, nil, nil
		}
		out.addQuote(row)
		supplementBKConstituentQuotes(t.Context(), &out)
		if calls.Load() != 0 {
			t.Fatalf("suspended=%v issued %d HTTP calls", suspended, calls.Load())
		}
		if out.Errors["quote_fallback"] != "" {
			t.Fatalf("unrequested fallback failure: %+v", out)
		}
	}
}

func TestBKConstituentInvalidPreCloseIsUnknown(t *testing.T) {
	for _, raw := range []any{nil, "-", 0, -1} {
		out := BKConstituentsFetch{}
		out.addQuote(bkConstituentsRow{F12: "000521", F18: raw})
		if !containsMarketField(out.UnknownFields["000521"], "pre_close") {
			t.Errorf("invalid previous close %v must remain unknown: %v", raw, out.UnknownFields)
		}
	}
}

func TestBKConstituentSupplementPreservesIdentityAndEastmoneyFields(t *testing.T) {
	oldClient := marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		parts := make([]string, 80)
		parts[1], parts[2] = "长虹美菱", "000521"
		parts[3], parts[4], parts[6] = "4.31", "3.92", "13191"
		parts[30], parts[37], parts[49], parts[78] = "20261116150000", "13191", "1.20", "CNY"
		parts[38], parts[44], parts[45], parts[46] = "2.65", "48.55", "59.87", "1.81"
		body := `v_sz000521="` + strings.Join(parts, "~") + `";`
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	t.Cleanup(func() { marketSourceClient = oldClient })

	out := BKConstituentsFetch{Code: "BK1239", Provider: "东财名单", State: BKConstituentsPartial, Total: 1,
		Errors: map[string]string{"clist": "primary unavailable", "quotes": "initial quote unavailable", "as_of": "unknown"}}
	out.addQuote(bkConstituentsRow{F12: "000521", F13: 0, F14: "长虹美菱", F62: 5876.96, F21: 4993000000})
	supplementBKConstituentQuotes(t.Context(), &out)
	if len(out.Rows) != 1 {
		t.Fatalf("rows=%d", len(out.Rows))
	}
	row := out.Rows[0]
	if row.Code != "000521" || row.Price != 4.31 || row.Volume != 13191 || row.DealAmount != 131910000 ||
		row.VolumeRatio != 1.2 || row.MainNetInflow != 5876.96 || row.LimitPrice != 4.31 || !row.LimitUp {
		t.Fatalf("row=%+v", row)
	}
	if row.ChangePercent < 9.948 || row.ChangePercent > 9.95 || row.Change < 0.389 || row.Change > 0.391 {
		t.Fatalf("change=%+v", row)
	}
	if row.TurnoverRate != 2.65 || row.FlowMarketCap != 4993000000 || row.TotalMarketCap != 5987000000 || row.PBRatio != 1.81 {
		t.Fatalf("valuation or turnover=%+v", row)
	}
	unknown := out.UnknownFields["000521"]
	for _, field := range []string{"price", "pre_close", "change_pct", "change", "volume", "amount", "volume_ratio", "as_of", "turnover_rate", "float_mv", "total_mv", "pb"} {
		if containsMarketField(unknown, field) {
			t.Errorf("%s remains unknown: %v", field, unknown)
		}
	}
	if !containsMarketField(unknown, "pe") || !containsMarketField(unknown, "main_net_pct") || !strings.Contains(out.Provider, QuoteProviderTencent) ||
		out.Errors["quote_fallback"] != "" || out.AsOf != "2026-11-16 15:00:00" {
		t.Fatalf("out=%+v", out)
	}
	if out.State != BKConstituentsOK || len(out.Errors) != 0 {
		t.Fatalf("名单完整且行情补回后不得沿用旧失败状态: %+v", out)
	}
}

func TestBKConstituentSupplementFailureStaysPartial(t *testing.T) {
	oldClient := marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`v_pv_none_match="1";`))}, nil
	})})
	t.Cleanup(func() { marketSourceClient = oldClient })
	out := BKConstituentsFetch{Code: "BK1239", Provider: "东财名单", State: BKConstituentsOK, Errors: map[string]string{}}
	out.addQuote(bkConstituentsRow{F12: "000521", F13: 0, F14: "长虹美菱", F62: 5876.96})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	supplementBKConstituentQuotes(ctx, &out)
	if out.State != BKConstituentsPartial || out.Errors["quote_fallback"] == "" || out.Rows[0].MainNetInflow != 5876.96 {
		t.Fatalf("out=%+v", out)
	}
}
