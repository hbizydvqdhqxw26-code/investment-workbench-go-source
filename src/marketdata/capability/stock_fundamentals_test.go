package capability

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fundamentalTestTransport func(*http.Request) (*http.Response, error)

func (f fundamentalTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func fundamentalJSON(v any) (*http.Response, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
}

func TestStockFundamentalsUsesFiledDateAndChecksMoreThanFirstNoticePage(t *testing.T) {
	notice := func(id, title, day string) map[string]any {
		return map[string]any{"title": title, "notice_date": day, "art_code": id,
			"codes": []map[string]string{{"stock_code": "601188"}}}
	}
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	client := &http.Client{Transport: fundamentalTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "www.cninfo.com.cn":
			if r.Method == http.MethodGet {
				return fundamentalJSON(map[string]any{"stockList": []map[string]string{{"code": "601188", "orgId": "test-issuer"}}})
			}
			return fundamentalJSON(map[string]any{"totalAnnouncement": 31, "hasMore": true, "announcements": []map[string]any{{
				"secCode": "601188", "announcementId": "1234567890", "announcementTitle": "龙江交通：2026年第三季度报告（更正版）",
				"announcementTime": time.Date(2026, 11, 16, 6, 0, 0, 0, time.UTC).UnixMilli(), "adjunctUrl": "finalpage/2026-11-16/1234567890.pdf",
			}}})
		case "datacenter.eastmoney.com":
			if got := r.URL.Query().Get("filter"); got != `(SECUCODE="601188.SH")` {
				return nil, fmt.Errorf("F10 changed requested security: %s", got)
			}
			row := map[string]any{"SECUCODE": "601188.SH"}
			switch r.URL.Query().Get("reportName") {
			case "RPT_F10_ORG_BASICINFO":
				row["SECURITY_NAME_ABBR"], row["MAIN_BUSINESS"] = "龙江交通", "高速公路收费管理"
			case "RPT_PCF10_FINANCEMAINFINADATA":
				row["REPORT_DATE"], row["TOTAL_OPERATEINCOME"], row["PARENT_NETPROFIT"] = "2026-09-30 00:00:00", 525985411.36, "172321499.42"
			default:
				return nil, fmt.Errorf("unexpected F10 report")
			}
			return fundamentalJSON(map[string]any{"success": true, "result": map[string]any{"count": 1, "data": []map[string]any{row}}})
		case "np-anotice-stock.eastmoney.com":
			rows, page := []map[string]any{}, 1
			if r.URL.Query().Get("page_index") == "2" {
				page = 2
				rows = append(rows, notice("AN20261030123456", "龙江交通：2026年第三季度报告", "2026-10-30"))
			} else {
				rows = append(rows, notice("AN1", "龙江交通：2026年第三季度报告（更正版）", "2026-11-16"))
				for i := 2; i <= 50; i++ {
					rows = append(rows, notice(fmt.Sprintf("AN%d", i), "临时股东大会的通知", "2026-11-03"))
				}
			}
			return fundamentalJSON(map[string]any{"success": 1, "data": map[string]any{"page_index": page, "total_hits": 51, "list": rows}})
		case "reportapi.eastmoney.com":
			var request struct{ PageNo int }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.PageNo != 1 {
				return nil, fmt.Errorf("unnecessary research page %d (%v)", request.PageNo, err)
			}
			rows := make([]map[string]any, 10)
			for i := range rows {
				rows[i] = map[string]any{"title": "公开研报", "stockCode": "601188", "publishDate": "2026-11-10",
					"infoCode": fmt.Sprintf("AP20261110%06d", i+1), "orgSName": fmt.Sprintf("测试机构%d", i%5+1), "predictThisYearEps": "0.40"}
			}
			return fundamentalJSON(map[string]any{"pageNo": 1, "hits": 22, "data": rows})
		default:
			return nil, fmt.Errorf("unexpected host: %s", r.URL.Host)
		}
	})}
	packet, err := stockFundamentals(t.Context(), client, now, StockFundamentalsInput{Code: "601188.SH"})
	if err != nil || packet.Status != "ok" || packet.Data == nil {
		t.Fatalf("packet = %+v, err = %v", packet, err)
	}
	got := packet.Data.CurrentState.(fundamentalState)
	if got.Company == nil || got.Company.MainBusiness != "高速公路收费管理" || got.Financial == nil ||
		got.Financial.PublishedDate == nil || *got.Financial.PublishedDate != "2026-10-30" ||
		got.Financial.FilingURL == nil || !strings.HasSuffix(*got.Financial.FilingURL, "AN20261030123456.html") || got.Financial.FilingSource != "东方财富公告" ||
		got.Financial.PeriodEnd != "2026-09-30" || got.Financial.Scope != "年初至报告期末累计" ||
		got.Financial.ParentProfit == nil || *got.Financial.ParentProfit != 172321499.42 ||
		len(got.NotableNotices) != 2 || got.NotableNotices[0].Source != "巨潮资讯" || len(got.BrokerResearch) != 5 {
		t.Fatalf("fundamentals: %+v", got)
	}
	if got.Financial.FilingDocumentID == nil || *got.Financial.FilingDocumentID != "eastmoney:AN20261030123456" ||
		got.NotableNotices[0].DocumentID == nil || *got.NotableNotices[0].DocumentID != "cninfo:2026-11-16/1234567890.pdf" ||
		got.BrokerResearch[0].DocumentID == nil || *got.BrokerResearch[0].DocumentID != "eastmoney:AP20261110000001" {
		t.Fatalf("document IDs are missing from state: %+v", got)
	}
	if scan := packet.Data.Evidence.(map[string]any)["research"].(fundamentalDocumentScan); scan.Complete || !scan.SummarySufficient || scan.Pages != 1 {
		t.Fatalf("research scan: %+v", scan)
	}
	if raw, err := packet.JSON(); err != nil {
		t.Fatalf("shared packet rejected: %v (%s)", err, raw)
	}
}

func TestStockFundamentalsHistoricalOmissionAndPartialSource(t *testing.T) {
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	client := &http.Client{Transport: fundamentalTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "www.cninfo.com.cn":
			if r.Method == http.MethodGet {
				return fundamentalJSON(map[string]any{"stockList": []map[string]string{{"code": "601188", "orgId": "test-issuer"}}})
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("seDate") != "2026-04-14~2026-10-10" {
				t.Errorf("historical date window not sent to CNINFO: %v (%v)", r.Form, err)
			}
			return fundamentalJSON(map[string]any{"totalAnnouncement": 1, "announcements": []map[string]any{{
				"secCode": "601188", "announcementId": "1234567891", "announcementTitle": "2026年半年度报告",
				"announcementTime": time.Date(2026, 8, 28, 6, 0, 0, 0, time.UTC).UnixMilli(), "adjunctUrl": "finalpage/2026-08-28/1234567891.pdf",
			}}})
		case "reportapi.eastmoney.com":
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			t.Errorf("historical request unexpectedly queried host %q", r.URL.Host)
			return nil, fmt.Errorf("unexpected host")
		}
	})}
	packet, err := stockFundamentals(t.Context(), client, now, StockFundamentalsInput{Code: "sh601188", AsOf: "2026-10-10"})
	if err != nil || packet.Status != "partial" || packet.Data == nil || packet.Errors["historical_f10"] == "" ||
		!strings.Contains(packet.Errors["research"], "429") {
		t.Fatalf("packet = %+v, err = %v", packet, err)
	}
	got := packet.Data.CurrentState.(fundamentalState)
	if got.Company != nil || got.Financial != nil || len(got.NotableNotices) != 1 || *got.NotableNotices[0].PublishedDate != "2026-08-28" ||
		got.NotableNotices[0].URL == nil || !strings.HasSuffix(*got.NotableNotices[0].URL, "/1234567891.pdf") {
		t.Fatalf("historical cutoff: %+v", got)
	}
}
