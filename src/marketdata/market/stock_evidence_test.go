package market

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStockEvidencePDFAddress(t *testing.T) {
	cases := map[string]string{
		"cninfo:2026-08-28/1225516385.PDF": "https://static.cninfo.com.cn/finalpage/2026-08-28/1225516385.PDF",
		"eastmoney:AP20261101123456":       "https://pdf.dfcfw.com/pdf/H3_AP20261101123456_1.pdf",
		"eastmoney:AN202608271828538072":   "https://pdf.dfcfw.com/pdf/H2_AN202608271828538072_1.pdf",
	}
	for id, want := range cases {
		if got, err := stockEvidencePDFURL(id); err != nil || got != want {
			t.Fatalf("%s: url=%s err=%v", id, got, err)
		}
	}
	for _, id := range []string{"file:C:/test.pdf", "cninfo:../../doc.pdf", "cninfo:2026-02-30/123456.PDF",
		"cninfo:2026-08-28/123456.PDF?host=example.com", "eastmoney:AP20261101/other"} {
		if got, err := stockEvidencePDFURL(id); err == nil || got != "" {
			t.Fatalf("unexpected accepted id %s: %s", id, got)
		}
	}
}

type stockEvidenceRoundTrip func(*http.Request) (*http.Response, error)

func (f stockEvidenceRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCNINFOAnnouncementEvidence(t *testing.T) {
	client := &http.Client{Transport: stockEvidenceRoundTrip(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.String() {
		case cninfoStockDirectory:
			body = `{"stockList":[{"code":"601188","orgId":"9900011628"}]}`
		case cninfoDisclosureAPI:
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if req.PostForm.Get("stock") != "601188,9900011628" || req.PostForm.Get("seDate") != "2026-08-01~2026-09-01" {
				t.Fatalf("unexpected issuer or interval: %v", req.PostForm)
			}
			body = `{"totalAnnouncement":1,"hasMore":false,"announcements":[{"secCode":"601188","announcementId":"1225516385",
				"announcementTitle":"龙江交通<em>半年度</em>报告","announcementTime":1787846400000,"adjunctUrl":"finalpage/2026-08-28/1225516385.PDF"}]}`
		default:
			t.Fatalf("unexpected public endpoint: %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	page, err := ReadCNINFOStockNotices(context.Background(), client, "sh601188", "2026-08-01", "2026-09-01")
	if err != nil || page.Total != 1 || len(page.Documents) != 1 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	doc := page.Documents[0]
	if doc.Title != "龙江交通半年度报告" || doc.Date != "2026-08-28" || doc.DocumentID != "cninfo:2026-08-28/1225516385.PDF" {
		t.Fatalf("unexpected source metadata: %+v", doc)
	}
}
