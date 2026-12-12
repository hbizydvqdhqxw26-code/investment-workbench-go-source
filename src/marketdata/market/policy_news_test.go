package market

import (
	"bytes"
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func htmlResp(status int, ct, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{ct}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func TestTLS12TransportClonesSharedTransportAndInheritsProxy(t *testing.T) {
	oldProxy := egress.SharedProxy()
	t.Cleanup(func() { egress.SetSharedProxy(oldProxy) })
	testProxy := &url.URL{Scheme: "http", Host: "proxy.test:8080"}

	tr := egress.TLS12Transport()
	if tr == nil || tr == egress.Base() {
		t.Fatalf("TLS 1.2 transport must be separate from Base()")
	}
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.MinVersion != tls.VersionTLS12 || tr.TLSClientConfig.MaxVersion != tls.VersionTLS12 {
		t.Fatalf("TLS config = %+v, want TLS 1.2 only", tr.TLSClientConfig)
	}
	if tr.ForceAttemptHTTP2 || tr.Protocols == nil || tr.Protocols.HTTP2() || !tr.Protocols.HTTP1() {
		t.Fatal("TLS 1.2 transport must use HTTP/1.1")
	}
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "agency.gov.test"}}
	for _, proxy := range []*url.URL{testProxy, nil} {
		egress.SetSharedProxy(proxy)
		got, err := tr.Proxy(req)
		if err != nil || got != proxy {
			t.Fatalf("TLS 1.2 proxy = %v, %v, want %v", got, err, proxy)
		}
	}
}

func TestExtractPolicyListItemsAndDates(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, TradingLocation)
	raw := `<html><body><ul>
		<li><a href="/xw/202612/t20261206_1.htm">关于促进产业高质量发展的若干政策意见 2026-12-06</a></li>
		<li><a href="https://www.gov.cn/yaowen/202612/content_1.htm">国务院转载新闻应当被外链域名过滤掉</a><span>2026-12-07</span></li>
		<li><a href="/xw/t20261205_2.htm">某法规将于2027年1月1日起施行的解读说明</a><span>2026-12-05</span></li>
		<li><a href="/xw/nav.htm">更多</a><span>2026-12-07</span></li>
	</ul><div><div><div><section><p><a href="/202612/t20261204_3.shtml">无相邻日期时从链接路径提取发布日期的通知</a></p></section></div></div></div></body></html>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://www.mof.gov.cn/zhengwuxinxi/")
	items := ExtractPolicyListItems(doc, base, now)
	if len(items) != 3 {
		t.Fatalf("expected 3 same-host policy items, got %d: %+v", len(items), items)
	}
	if items[0].Title != "关于促进产业高质量发展的若干政策意见" || items[0].Date != "2026-12-06" {
		t.Fatalf("trailing date not stripped: %+v", items[0])
	}
	if items[1].Date != "2026-12-05" {
		t.Fatalf("future effective date in title must be skipped in favor of 2026-12-05: %+v", items[1])
	}
	if items[2].Date != "2026-12-04" {
		t.Fatalf("URL date fallback failed: %+v", items[2])
	}
	deduped := DedupeAndSortPolicyNews(append(items, PolicyNewsItem{
		Title: "《关于促进产业高质量发展的若干政策意见》",
		Url:   "https://www.mof.gov.cn/other.htm",
		Date:  "2026-12-07",
	}), 10)
	if len(deduped) != 3 {
		t.Fatalf("normalized duplicate title should be removed: %+v", deduped)
	}
}

func TestPolicyAPIFetchersOffline(t *testing.T) {
	restore := UseSourceTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		switch {
		case strings.Contains(u, "nfra.gov.cn"):
			return htmlResp(200, "application/json", `{"rptCode":200,"data":[{"itemId":915,"docInfoVOList":[
				{"docId":101,"docTitle":"国家金融监督管理总局发布银行业监管新规","publishDate":"2026-12-06 18:00:00","isTitleLink":"0"},
				{"docId":102,"docTitle":"外链转载新闻应当跳过","publishDate":"2026-12-06 18:00:00","isTitleLink":"1","titleLink":"https://www.gov.cn/1"}
			]}]}`), nil
		case strings.Contains(u, "csrc.gov.cn"):
			return htmlResp(200, "application/json", `{"data":{"results":[
				{"title":"中国证监会发布上市公司信息披露新指引","url":"//www.csrc.gov.cn/csrc/c100028/c12345/content.shtml","publishedTime":1796529600000},
				{"title":"附件表格跳过","url":"//www.csrc.gov.cn/a.xlsx","publishedTime":1796529600000}
			]}}`), nil
		case strings.Contains(u, "ndcpa.gov.cn"):
			return htmlResp(200, "text/html; charset=utf-8", `<script>var d={"aT":"国家疾控局印发传染病防控工作方案的通知","aPd":"2026-12-05 14:30","aU":"{\"common\":\"/jbkzzx/c100014/a.html\"}"}</script>`), nil
		case strings.Contains(u, "nea.gov.cn"):
			return htmlResp(200, "application/json", `{"datasource":[
				{"title":"<b>国家能源局关于加快新型电力系统建设的指导意见</b>","publishUrl":"../20261204/abc/c.html","publishTime":"2026-12-04 15:00:00"},
				{"title":"外站链接应当过滤掉的新闻标题测试","publishUrl":"https://other.example.com/a.html","publishTime":"2026-12-04 15:00:00"}
			]}`), nil
		case strings.Contains(u, "content_5748953.htm"):
			return htmlResp(200, "text/html; charset=utf-8", `<html><body>
				<a href="https://www.mof.gov.cn/">财政部</a>
				<a href="https://www.nea.gov.cn/">国家能源局</a>
				<a href="https://beian.miit.gov.cn/">京ICP备05070218号</a>
			</body></html>`), nil
		default:
			return htmlResp(404, "text/plain", "not found"), nil
		}
	}))
	t.Cleanup(restore)
	govDeptCacheMutex.Lock()
	govDeptCache = nil
	govDeptCacheAt = time.Time{}
	govDeptCacheMutex.Unlock()

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, TradingLocation)
	depts := FetchGovDepartments(t.Context(), now)
	if len(depts) != 2 || depts[0].Name != "财政部" || depts[1].Name != "国家能源局" {
		t.Fatalf("FetchGovDepartments = %+v", depts)
	}
	if items := FetchNfraPolicyNews(t.Context(), 10); len(items) != 1 || items[0].Source != "国家金融监督管理总局" {
		t.Fatalf("FetchNfraPolicyNews = %+v", items)
	}
	if items := FetchCsrcPolicyNews(t.Context(), 10); len(items) != 1 || !strings.HasPrefix(items[0].Url, "https://") {
		t.Fatalf("FetchCsrcPolicyNews = %+v", items)
	}
	if items := FetchNdcpaPolicyNews(t.Context(), 10); len(items) != 1 || items[0].Date != "2026-12-05" {
		t.Fatalf("FetchNdcpaPolicyNews = %+v", items)
	}
	if items := FetchNeaPolicyNews(t.Context(), 10); len(items) != 1 || strings.Contains(items[0].Title, "<b>") || items[0].Url != "https://www.nea.gov.cn/20261204/abc/c.html" {
		t.Fatalf("FetchNeaPolicyNews = %+v", items)
	}
}
