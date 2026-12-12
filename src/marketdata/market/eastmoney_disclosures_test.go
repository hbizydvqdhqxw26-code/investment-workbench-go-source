package market

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type disclosureTransport func(*http.Request) (*http.Response, error)

func (roundTrip disclosureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return roundTrip(req)
}

func TestResearchWindowInclusiveShanghaiDays(t *testing.T) {
	now := time.Date(2026, 11, 14, 16, 1, 0, 0, time.UTC)
	got, err := NewResearchWindow(now, "", 7)
	if err != nil || got != (ResearchWindow{StartDate: "2026-11-09", EndDate: "2026-11-15"}) {
		t.Fatalf("window = %+v, %v", got, err)
	}
	if _, err := NewResearchWindow(now, "2026-11-16", 7); err == nil {
		t.Fatal("accepted an end date after Shanghai today")
	}
}

func TestEastmoneyDisclosureRequestsAndEmpty(t *testing.T) {
	client := &http.Client{Transport: disclosureTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Host {
		case "np-anotice-stock.eastmoney.com":
			q := req.URL.Query()
			if req.Method != http.MethodGet || q.Get("stock_list") != "600519,000001" || q.Get("page_index") != "2" || q.Get("page_size") != "2" || q.Get("ann_type") != "SHA,CYB,SZA,BJA,INV" {
				t.Fatalf("unexpected notice request: %s %s", req.Method, req.URL)
			}
			body = `{"success":1,"data":{"page_index":2,"total_hits":3,"list":[{"title":"第三条"}]}}`
		case "reportapi.eastmoney.com":
			data, _ := io.ReadAll(req.Body)
			for _, want := range []string{`"code":"600519"`, `"beginTime":"2026-11-09"`, `"endTime":"2026-11-15"`, `"pageNo":1`} {
				if !strings.Contains(string(data), want) || req.Method != http.MethodPost {
					t.Fatalf("unexpected report request: %s %s", req.Method, data)
				}
			}
			body = `{"hits":0,"data":[],"pageNo":1}`
		default:
			t.Fatalf("invalid endpoint %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	page, err := ReadStockNotices(t.Context(), client, []string{"600519.SH", "SZ000001"}, 2, 2)
	if err != nil || len(page.Rows) != 1 || page.Total != 3 || page.FetchedAt.IsZero() || page.Endpoint != eastmoneyNoticesURL {
		t.Fatalf("notices: %+v, %v", page, err)
	}
	page, err = ReadStockResearchReports(t.Context(), client, "600519.SH", ResearchWindow{"2026-11-09", "2026-11-15"}, 1, 2)
	if err != nil || page.Rows == nil || len(page.Rows) != 0 || page.Total != 0 || page.FetchedAt.IsZero() {
		t.Fatalf("reports: %+v, %v", page, err)
	}
}

func TestEastmoneyDisclosureFailureCannotBecomeEmpty(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusTooManyRequests, `{"success":1,"data":{"page_index":1,"total_hits":0,"list":[]}}`, "HTTP 429"},
		{http.StatusOK, `<html>gateway</html>`, "解析响应"},
		{http.StatusOK, `{"success":0,"data":{"page_index":1,"total_hits":0,"list":[]}}`, "未确认"},
		{http.StatusOK, `{"success":1,"data":{"page_index":1,"total_hits":0,"list":null}}`, "缺失"},
		{http.StatusOK, `{"success":1,"data":{"page_index":1,"total_hits":5,"list":[]}}`, "不一致"},
	} {
		t.Run(fmt.Sprintf("%d_%s", tc.status, tc.want), func(t *testing.T) {
			client := &http.Client{Transport: disclosureTransport(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			page, err := ReadStockNotices(t.Context(), client, []string{"600519"}, 1, 2)
			if err == nil || !strings.Contains(err.Error(), tc.want) || page.Rows != nil {
				t.Fatalf("invalid upstream returned %+v, %v", page, err)
			}
		})
	}
}

func TestDisclosureCodeKeepsStockIdentity(t *testing.T) {
	for input, want := range map[string]string{"600519": "sh600519", "600519.SH": "sh600519", "000001.SZ": "sz000001", "920982.BJ": "bj920982"} {
		got, err := DisclosureCode(input)
		if err != nil || got != want {
			t.Fatalf("%s: %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"SH000001", "sz600519", "00700.HK", "sh600519,sz000001"} {
		if _, err := DisclosureCode(input); err == nil {
			t.Fatalf("accepted ambiguous or unsupported identity %q", input)
		}
	}
}

func TestResearchDiscardsSourceRowsOutsideRequestedDates(t *testing.T) {
	client := &http.Client{Transport: disclosureTransport(func(req *http.Request) (*http.Response, error) {
		body := `{"hits":4,"pageNo":1,"data":[{"publishDate":"2026-11-08 00:00:00.000"},{"publishDate":"2026-11-09 00:00:00.000"},{"publishDate":"2026-11-15 00:00:00.000"},{"publishDate":"无法确认"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	page, err := ReadStockResearchReports(t.Context(), client, "sh600519", ResearchWindow{"2026-11-09", "2026-11-15"}, 1, 10)
	if err != nil || len(page.Rows) != 2 || page.OutsideWindow != 2 || page.Total != 4 {
		t.Fatalf("range mismatches: %+v, %v", page, err)
	}
}

func TestDisclosureDetailLinks(t *testing.T) {
	if got := DisclosureDetailURL("sh600519", "AN202611021831320924", false); got != "https://data.eastmoney.com/notices/detail/600519/AN202611021831320924.html" {
		t.Fatalf("notice link = %q", got)
	}
	if got := DisclosureDetailURL("sh600519", "AP202611131831700667", true); got != "https://data.eastmoney.com/report/zw_stock.jshtml?infocode=AP202611131831700667" {
		t.Fatalf("research link = %q", got)
	}
	if got := DisclosureDetailURL("sh600519", "AN123/not-a-link", false); got != "" {
		t.Fatalf("unsafe source ID became a link: %q", got)
	}
}
