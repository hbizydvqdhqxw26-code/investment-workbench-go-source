package market

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestTencentExplicitEmptyWithinToleranceDoesNotWarn(t *testing.T) {
	msTestRestore(t)
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })

	uni := make([]UniverseSecurity, 0, 500)
	for i := 0; i < 499; i++ {
		uni = append(uni, UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Name: fmt.Sprintf("股%d", i), Market: "sh"})
	}
	uni = append(uni, UniverseSecurity{Code: "920319", Name: "天广实", Market: "bj"})

	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query().Get("q")
		var sb strings.Builder
		for _, code := range strings.Split(q, ",") {
			if code == "" {
				continue
			}
			if code == "bj920319" {
				sb.WriteString(`v_bj920319="";`)
				continue
			}
			parts := make([]string, 80)
			parts[1], parts[2] = "TestStock", code[2:]
			parts[3], parts[4], parts[6] = "10.50", "10.00", "1000"
			parts[30], parts[37], parts[38], parts[44], parts[45], parts[49], parts[78] =
				"20261125161500", "1050", "1.20", "100.0", "120.0", "1.10", "CNY"
			sb.WriteString(`v_` + code + `="` + strings.Join(parts, "~") + `";`)
		}
		return &http.Response{
			StatusCode: 200,
			Request:    req,
			Body:       io.NopCloser(strings.NewReader(sb.String())),
		}, nil
	})})

	q, err := FetchMarketQuotes(context.Background(), uni, QuotesSourceTencent)
	if err != nil {
		t.Fatalf("FetchMarketQuotes error: %v", err)
	}
	if q.Warning != "" {
		t.Fatalf("single explicit empty out of 500 must not warn, got %q", q.Warning)
	}
	if q.EmptyCount != 1 || len(q.Rows) != 499 || q.Universe != 500 {
		t.Fatalf("unexpected counts: rows=%d empty=%d uni=%d", len(q.Rows), q.EmptyCount, q.Universe)
	}
}

func TestTencentUnconfirmedMissingStillWarns(t *testing.T) {
	msTestRestore(t)
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })

	uni := make([]UniverseSecurity, 0, 500)
	for i := 0; i < 500; i++ {
		uni = append(uni, UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Name: fmt.Sprintf("股%d", i), Market: "sh"})
	}
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Host, "sinajs.cn") {
			return nil, fmt.Errorf("sina unreachable")
		}
		q := req.URL.Query().Get("q")
		var sb strings.Builder
		for _, code := range strings.Split(q, ",") {
			if code == "" || code == "sh600499" {
				continue // unconfirmed omission
			}
			parts := make([]string, 80)
			parts[1], parts[2] = "TestStock", code[2:]
			parts[3], parts[4], parts[6] = "10.50", "10.00", "1000"
			parts[30], parts[37], parts[78] = "20261125161500", "1050", "CNY"
			sb.WriteString(`v_` + code + `="` + strings.Join(parts, "~") + `";`)
		}
		return &http.Response{
			StatusCode: 200,
			Request:    req,
			Body:       io.NopCloser(strings.NewReader(sb.String())),
		}, nil
	})})

	q, err := FetchMarketQuotes(context.Background(), uni, QuotesSourceTencent)
	if err != nil {
		t.Fatalf("FetchMarketQuotes error: %v", err)
	}
	if q.Warning == "" {
		t.Fatalf("unconfirmed missing code must emit warning: %+v", q)
	}
}

func TestFetchMarketQuotesRunsIndicesInParallel(t *testing.T) {
	msTestRestore(t)
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })

	var indexStarted atomic.Bool
	stockGate := make(chan struct{})
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query().Get("q")
		isIndex := strings.Contains(q, "sh000001") && strings.Contains(q, "sz399001")
		if isIndex {
			indexStarted.Store(true)
			close(stockGate)
		} else {
			select {
			case <-stockGate:
			case <-time.After(2 * time.Second):
				return nil, fmt.Errorf("indices did not start concurrently with stock quotes")
			}
		}
		var sb strings.Builder
		for _, code := range strings.Split(q, ",") {
			if code == "" {
				continue
			}
			parts := make([]string, 80)
			parts[1], parts[2] = "标的", code[2:]
			parts[3], parts[4], parts[6] = "3300.00", "3250.00", "1000"
			parts[30], parts[37], parts[78] = "20261125150000", "1000", "CNY"
			sb.WriteString(`v_` + code + `="` + strings.Join(parts, "~") + `";`)
		}
		return &http.Response{
			StatusCode: 200,
			Request:    req,
			Body:       io.NopCloser(strings.NewReader(sb.String())),
		}, nil
	})})

	q, err := FetchMarketQuotes(context.Background(), []UniverseSecurity{{Code: "600519", Name: "贵州茅台", Market: "sh"}}, QuotesSourceTencent)
	if err != nil {
		t.Fatalf("FetchMarketQuotes failed: %v", err)
	}
	if !indexStarted.Load() || len(q.Indices) == 0 {
		t.Fatalf("expected concurrent indices, started=%v len=%d err=%q", indexStarted.Load(), len(q.Indices), q.IndexError)
	}
}

func TestRankFromCoverageGateAndIndustryHydration(t *testing.T) {
	restore := ConfigureStockIndustryLookup(func() map[string]string {
		return map[string]string{"sh600000": "银行", "sz000001": "银行"}
	})
	t.Cleanup(restore)

	pct := 3.5
	price := 10.0
	// 1. Under-covered full-market snapshot (60/100) must not emit full-market ranking.
	sparseRows := make([]MarketSnapshotRow, 60)
	for i := range sparseRows {
		sparseRows[i] = MarketSnapshotRow{Code: fmt.Sprintf("sh60%04d", i), Name: "股", Price: &price, ChangePct: &pct}
	}
	sparse := RankFrom(MarketQuotes{Rows: sparseRows, Universe: 100, AsOf: "2026-11-25 15:00:00"}, QuotesState{FetchedAt: "2026-11-25 15:01:00"}, MarketRankRequest{Field: "change_pct", Limit: 10})
	if len(sparse.Rows) != 0 || sparse.Matched != 0 || !strings.Contains(sparse.Error, "覆盖不足") {
		t.Fatalf("expected coverage gate to reject 60/100 snapshot, got rows=%d matched=%d err=%q", len(sparse.Rows), sparse.Matched, sparse.Error)
	}

	// 2. Industry hydration fills blanks on a copy without overwriting existing industry or mutating input.
	orig := MarketQuotes{
		Rows: []MarketSnapshotRow{
			{Code: "sh600000", Name: "浦发银行", Price: &price, ChangePct: &pct, Industry: ""},
			{Code: "sz000001", Name: "平安银行", Price: &price, ChangePct: &pct, Industry: "原行业"},
		},
		Universe: 2,
		AsOf:     "2026-11-25 15:00:00",
	}
	rank := RankFrom(orig, QuotesState{FetchedAt: "2026-11-25 15:01:00"}, MarketRankRequest{Field: "change_pct", Limit: 10})
	if len(rank.Rows) != 2 || rank.Rows[0].Industry != "银行" || rank.Rows[1].Industry != "原行业" {
		t.Fatalf("unexpected industry hydration in RankFrom: %+v", rank.Rows)
	}
	if orig.Rows[0].Industry != "" {
		t.Fatalf("RankFrom must not mutate cached MarketQuotes.Rows")
	}
	bundle := BundleFrom(orig, QuotesState{FetchedAt: "2026-11-25 15:01:00"})
	if bundle.Rows[0].Industry != "" || bundle.Rows[1].Industry != "原行业" || orig.Rows[0].Industry != "" {
		t.Fatalf("BundleFrom must preserve screener industry semantics: %+v", bundle.Rows)
	}
	// 3. Unverified universe snapshot (e.g. Fuyao when universe fetch failed) must not emit full-market ranking.
	unverified := RankFrom(MarketQuotes{Rows: sparseRows, Universe: 60, UniverseUnverified: true, AsOf: "2026-11-25 15:00:00"}, QuotesState{FetchedAt: "2026-11-25 15:01:00"}, MarketRankRequest{Field: "change_pct", Limit: 10})
	if len(unverified.Rows) != 0 || !strings.Contains(unverified.Error, "未核验") {
		t.Fatalf("unverified universe snapshot must be blocked from RankFrom, got rows=%d err=%q", len(unverified.Rows), unverified.Error)
	}
}

func TestJoinMarketProblemsAndQuotesProblemDedup(t *testing.T) {
	got := joinMarketProblems("context deadline exceeded", "context deadline exceeded", "超时；context deadline exceeded", "缺少指数")
	if got != "context deadline exceeded；超时；缺少指数" {
		t.Fatalf("unexpected dedup result: %q", got)
	}
	q := MarketQuotes{Warning: "行情覆盖 3200/5584 只", UniverseNote: "名单回退"}
	st := QuotesState{Error: "全市场行情未更新：行情覆盖 3200/5584 只"}
	if p := quotesProblem(q, st); p != "全市场行情未更新：行情覆盖 3200/5584 只；名单回退" {
		t.Fatalf("quotesProblem duplicated warning: %q", p)
	}
}

func TestFetchMarketQuotesHandlesExplicitEmptyIndexWithoutPanic(t *testing.T) {
	msTestRestore(t)
	oldClient := marketSourceClient
	t.Cleanup(func() { marketSourceClient = oldClient })

	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query().Get("q")
		if strings.Contains(req.URL.Host, "sinajs.cn") {
			return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`var hq_str_sh000001="";`))}, nil
		}
		var sb strings.Builder
		for _, code := range strings.Split(q, ",") {
			if code == "" {
				continue
			}
			if code == "sh000001" {
				sb.WriteString(`v_sh000001="";`)
				continue
			}
			parts := make([]string, 80)
			parts[1], parts[2] = "TestStock", code[2:]
			parts[3], parts[4], parts[6] = "10.50", "10.00", "1000"
			parts[30], parts[37], parts[78] = "20261125150000", "1050", "CNY"
			sb.WriteString(`v_` + code + `="` + strings.Join(parts, "~") + `";`)
		}
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(sb.String()))}, nil
	})})

	q, err := FetchMarketQuotes(context.Background(), []UniverseSecurity{{Code: "600519", Name: "贵州茅台", Market: "sh"}}, QuotesSourceTencent)
	if err != nil {
		t.Fatalf("FetchMarketQuotes must not fail or panic on explicit empty index: %v", err)
	}
	if len(q.Rows) != 1 || q.IndexError == "" {
		t.Fatalf("expected stock row preserved and IndexError set, got rows=%d indexErr=%q", len(q.Rows), q.IndexError)
	}
}
