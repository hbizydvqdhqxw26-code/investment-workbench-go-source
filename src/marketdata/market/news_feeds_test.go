package market

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestParseSinaNewsFeedJSONP(t *testing.T) {
	raw := `try{callback({"result":{"status":{"code":0},"data":{"feed":{"list":[` +
		`{"id":4201,"rich_text":"【央行开展逆回购】央行今日开展1000亿元逆回购。","docurl":"https://finance.sina.com.cn/7x24/4201","create_time":"2026-12-07 09:20:00","tag":[{"name":"焦点"},{"name":"央行"}]},` +
		`{"id":4202,"rich_text":"","create_time":"2026-12-07 09:21:00"}]}}}});}catch(e){};`
	items, err := ParseSinaNewsFeed([]byte(raw))
	if err != nil || len(items) != 1 {
		t.Fatalf("items %+v err %v", items, err)
	}
	got := items[0]
	if got.SourceID != "4201" || got.Title != "央行开展逆回购" || !got.IsRed || strings.Join(got.Tags, ",") != "焦点,央行" ||
		got.At.Format(time.DateTime) != "2026-12-07 09:20:00" || got.At.Location() != TradingLocation {
		t.Fatalf("parsed %+v", got)
	}
	if _, err := ParseSinaNewsFeed([]byte(`callback({"result":{"status":{"code":1}}});`)); err == nil {
		t.Fatal("an error status must not read as no news")
	}
}

func TestTradingViewHeadlinesAndSummaryThroughEgress(t *testing.T) {
	var feed strings.Builder
	feed.WriteString(`{"items":[{"id":"tag:1","title":"","published":1796444400}`)
	for i := range 12 {
		feed.WriteString(`,{"id":"tag:` + string(rune('a'+i)) + `","title":"标题","published":1796444400}`)
	}
	feed.WriteString(`]}`)
	var origins []string
	restore := UseSourceTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		origins = append(origins, req.Header.Get("Origin"))
		body := feed.String()
		if req.URL.Host == "news-headlines.tradingview.com" {
			body = `{"shortDescription":"摘要：` + req.URL.Query().Get("id") + `"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(body)), Header: http.Header{}}, nil
	}))
	defer restore()
	heads, err := FetchTradingViewHeadlines(t.Context(), nil)
	if err != nil || len(heads) != 10 || heads[0].ID != "tag:a" || heads[0].URL != "https://cn.tradingview.com/news/tag:a" ||
		heads[0].Published.Format(time.DateTime) != "2026-12-05 12:20:00" {
		t.Fatalf("headlines (first 11 rows, untitled skipped): %+v %v", heads, err)
	}
	summary, err := FetchTradingViewSummary(t.Context(), nil, "tag:a")
	if err != nil || summary != "摘要：tag:a" || origins[1] != "https://cn.tradingview.com" {
		t.Fatalf("summary %q %v origins %v", summary, err, origins)
	}
}
