package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestM3dStrictOfflineZeroOutbound(t *testing.T) {
	const code = "sh600519"
	t.Cleanup(resolve.FreezeSystemNow(testkit.At("2026-12-06 20:00").Now()))
	_, _, store := offlineReviewDB(t)
	t.Cleanup(sources.Use(store))
	var requests atomic.Int32
	blocked := fundamentalTestTransport(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, fmt.Errorf("blocked upstream: %s", req.URL.Host)
	})
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, url, _ string) ([]byte, error) {
		requests.Add(1)
		return nil, fmt.Errorf("blocked upstream: %s", url)
	}, blocked))
	disclosure := StockDisclosuresInput{Code: code, Limit: 5}
	cases := []struct {
		name string
		run  func(context.Context) (Packet, error)
	}{
		{"notices", func(ctx context.Context) (Packet, error) { return StockNotices(ctx, disclosure), nil }},
		{"reports", func(ctx context.Context) (Packet, error) {
			return StockResearchReports(ctx, StockResearchReportsInput{StockDisclosuresInput: disclosure, Days: 30}), nil
		}},
		{"fundamentals", func(ctx context.Context) (Packet, error) {
			return StockFundamentals(ctx, StockFundamentalsInput{Code: code})
		}},
		{"evidence", func(ctx context.Context) (Packet, error) {
			return StockEvidence(ctx, StockEvidenceInput{Code: code, Query: "分红"})
		}},
		{"document", func(ctx context.Context) (Packet, error) {
			return StockEvidence(ctx, StockEvidenceInput{DocumentID: "cninfo:2026-12-04/1234567890.pdf", Page: 1})
		}},
		{"quote", func(ctx context.Context) (Packet, error) { return StockQuote(ctx, StockQuoteInput{Code: code}), nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := requests.Load()
			p, err := tc.run(resolve.WithOffline(t.Context()))
			if err != nil || p.Status != contract.StatusUnavailable || p.Layer != resolve.LayerFrozen || p.Data != nil ||
				p.Errors["cache"] == "" || requests.Load() != before {
				t.Fatalf("cold offline status=%s layer=%s errors=%v outbound=%d err=%v", p.Status, p.Layer, p.Errors, requests.Load()-before, err)
			}
			if _, err := p.JSON(); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range cases {
		if tc.name == "document" {
			// Real extraction and replay run against a public CNINFO PDF in the live matrix.
			continue
		}
		t.Run("warm_"+tc.name, func(t *testing.T) {
			restore := market.UseSourceTransport(fundamentalTestTransport(m3dStockHTTPFixture))
			online, err := tc.run(t.Context())
			restore()
			if err != nil || online.Data == nil || online.Status == contract.StatusUnavailable {
				t.Fatalf("online fixture did not land: status=%s errors=%v err=%v", online.Status, online.Errors, err)
			}
			before := requests.Load()
			cached, err := tc.run(resolve.WithOffline(t.Context()))
			if err != nil || requests.Load() != before || cached.Layer != resolve.LayerFrozen {
				t.Fatalf("cached response was not local: status=%s outbound=%d err=%v", cached.Status, requests.Load()-before, err)
			}
			online.Layer = resolve.LayerFrozen
			if !reflect.DeepEqual(stockPacketValue(t, online), stockPacketValue(t, cached)) {
				t.Fatalf("cached response changed: status=%s vs %s errors=%v", cached.Status, online.Status, cached.Errors)
			}
			if tc.name == "evidence" {
				warm, err := tc.run(t.Context())
				if err != nil || requests.Load() != before || warm.Status != contract.StatusPartial ||
					!reflect.DeepEqual(stockPacketValue(t, online), stockPacketValue(t, warm)) {
					t.Fatalf("wide evidence did not retain cached partial facts: status=%s outbound=%d err=%v", warm.Status, requests.Load()-before, err)
				}
			}
		})
	}
}

func stockPacketValue(t *testing.T, packet Packet) map[string]any {
	t.Helper()
	raw, err := packet.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func m3dStockHTTPFixture(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "qt.gtimg.cn":
		cols := make([]string, 90)
		for i, value := range map[int]string{0: "1", 1: "sample", 2: "600519", 3: "12.30", 4: "12.34", 5: "12.28", 6: "1200",
			30: "20261204161453", 33: "12.40", 34: "12.16", 36: "1200", 37: "147", 86: "CNY"} {
			cols[i] = value
		}
		raw := `v_sh600519="` + strings.Join(cols, "~") + `";`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}, nil
	case "np-anotice-stock.eastmoney.com":
		return fundamentalJSON(map[string]any{"success": 1, "data": map[string]any{
			"page_index": 1, "total_hits": 1, "list": []any{map[string]any{"title": "分红公告", "art_code": "AN20261204000001", "notice_date": "2026-12-04",
				"codes": []any{map[string]any{"stock_code": "600519"}}}},
		}})
	case "reportapi.eastmoney.com":
		var body struct{ PageSize int }
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		rows := make([]map[string]any, body.PageSize)
		for i := range rows {
			rows[i] = map[string]any{"title": "分红研究", "stockCode": "600519", "publishDate": "2026-12-04",
				"orgSName": fmt.Sprintf("研究机构%d", i), "infoCode": fmt.Sprintf("AP20261204%06d", i)}
		}
		return fundamentalJSON(map[string]any{"pageNo": 1, "hits": len(rows) + 1, "data": rows})
	case "datacenter.eastmoney.com":
		row := map[string]any{"SECUCODE": "600519.SH", "SECURITY_NAME_ABBR": "样本", "MAIN_BUSINESS": "样本业务",
			"REPORT_DATE": "2026-09-30", "PARENT_NETPROFIT": 1000}
		return fundamentalJSON(map[string]any{"success": true, "result": map[string]any{"count": 1, "data": []any{row}}})
	case "www.cninfo.com.cn":
		if req.Method == http.MethodGet {
			return fundamentalJSON(map[string]any{"stockList": []any{map[string]string{"code": "600519", "orgId": "test-company"}}})
		}
		return fundamentalJSON(map[string]any{"totalAnnouncement": 0, "hasMore": false, "announcements": []any{}})
	default:
		return nil, fmt.Errorf("unexpected fixture host %s", req.URL.Host)
	}
}
