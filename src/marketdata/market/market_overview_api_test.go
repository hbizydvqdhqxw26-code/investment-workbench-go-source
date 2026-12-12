package market

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

func tencentIndexLine(code, name, price, preClose string) string {
	parts := make([]string, 80)
	parts[1], parts[2] = name, code[2:]
	parts[3], parts[4], parts[6] = price, preClose, "10000"
	parts[30], parts[37], parts[78], parts[79] = "20261116150000", "12345", "CNY", "ZS"
	return `v_` + code + `="` + strings.Join(parts, "~") + `";`
}

func sinaBJ50Line(payload string) string {
	if payload != "" {
		return `var hq_str_bj899050="` + payload + `";`
	}
	return `var hq_str_bj899050="";`
}

func bj50Payload() string {
	parts := make([]string, 33)
	for i := range parts {
		parts[i] = "0"
	}
	parts[0], parts[1], parts[2], parts[3] = "北证50", "835.000", "830.000", "836.568"
	parts[4], parts[5], parts[6], parts[7] = "840.000", "830.000", "836.568", "836.570"
	parts[8], parts[9], parts[30], parts[31] = "10000", "123456789", "2026-11-16", "15:00:00"
	return strings.Join(parts, ",")
}

func fakeIndexQuotes(t *testing.T, includeBJ bool) {
	t.Helper()
	oldClient := marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Host {
		case "qt.gtimg.cn":
			for _, def := range msIndexDefs[:4] {
				body += tencentIndexLine(def.code, msIndexNames[def.code], "3602.57", "3600.00")
			}
		case "hq.sinajs.cn":
			if includeBJ {
				body = sinaBJ50Line(bj50Payload())
			} else {
				body = sinaBJ50Line("")
			}
		default:
			return nil, fmt.Errorf("unexpected host %s", req.URL.Host)
		}
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	t.Cleanup(func() { marketSourceClient = oldClient })
}

func TestIndexQuotesFallBackToTencentAndSina(t *testing.T) {
	msTestRestore(t)
	msOnlineGet = func(context.Context, string) ([]byte, error) { return nil, fmt.Errorf("HTTP 502") }
	fakeIndexQuotes(t, true)
	rows, err := fetchSecurityIndexQuotesCtx(context.Background())
	if err != nil || len(rows) != len(msIndexDefs) {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		want := QuoteProviderTencent
		if row.Code == "bj899050" {
			want = QuoteProviderSina
		}
		if row.Provider != want || row.Price == nil || row.ChangePct == nil || row.ChangeAmt == nil || row.Amount == nil || row.AsOf == "" {
			t.Fatalf("row=%+v", row)
		}
	}
	if rows[4].Price == nil || *rows[4].Price != 836.568 || rows[4].Amount == nil || *rows[4].Amount != 123456789 {
		t.Fatalf("BJ50=%+v", rows[4])
	}
}

func TestIndexQuotesKeepOtherIndicesWhenBJ50IsMissing(t *testing.T) {
	msTestRestore(t)
	fakeIndexQuotes(t, false)
	rows, err := fetchSecurityIndexQuotesCtx(t.Context())
	if err == nil || !strings.Contains(err.Error(), "bj899050") || len(rows) != 4 ||
		rows[0].Code != "sh000001" || rows[0].Price == nil {
		t.Fatalf("缺少北证50时应该保留其余指数: rows=%+v err=%v", rows, err)
	}
}

func TestIndexQuotesUseTencentForBJ50(t *testing.T) {
	msTestRestore(t)
	oldClient := marketSourceClient
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "qt.gtimg.cn" {
			return nil, fmt.Errorf("unexpected host %s", req.URL.Host)
		}
		var body string
		for _, def := range msIndexDefs {
			body += tencentIndexLine(def.code, msIndexNames[def.code], "3602.57", "3600.00")
		}
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	t.Cleanup(func() { marketSourceClient = oldClient })
	rows, err := fetchSecurityIndexQuotesCtx(context.Background())
	if err != nil || len(rows) != 5 || rows[4].Provider != QuoteProviderTencent {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
}
