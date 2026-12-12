package egress

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestDomesticMarketRouteBoundary(t *testing.T) {
	preserveMarketEgress(t)
	marketProxyURL, sharedProxyURL, marketEgressErr = nil, nil, nil
	marketTUNPresent = func() bool { return true }
	for _, host := range []string{"eastmoney.com", "PUSH2.EASTMONEY.COM", "data.eastmoney.com.", "data.10jqka.com.cn", "www.cls.cn", "qt.gtimg.cn", "vip.stock.finance.sina.com.cn", "hq.sinajs.cn", "quotes.sina.cn", "www.sse.com.cn", "www.szse.cn", "www.bse.cn", "www.cninfo.com.cn", "www.cffex.com.cn", "api.tickflow.org", "open.aicubes.cn"} {
		u, _ := url.Parse("https://" + host + ":443/quotes")
		if !usesPhysicalMarketRoute(u) {
			t.Errorf("domestic route rejected %s", host)
		}
	}
	old := physicalMarketHTTPClient
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("overseas/invalid target leaked to physical NIC")
		return nil, nil
	})})
	var calls int
	tr := marketEgressTransport{next: marketTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Request: req, Body: http.NoBody}, nil
	})}
	for _, endpoint := range []string{"https://api.openai.com/", "https://api.anthropic.com/", "https://github.com/", "https://raw.githubusercontent.com/", "https://eastmoney.com.evil.example/", "https://fakeeastmoney.com/", "https://eastmoney.com@evil.example/", "https://evil.cn/", "https://198.18.1.1/", "https://127.0.0.1/", "https://push2.eastmoney.com:8443/", "ftp://push2.eastmoney.com/"} {
		req, _ := http.NewRequest(http.MethodGet, endpoint, nil)
		if usesPhysicalMarketRoute(req.URL) {
			t.Errorf("unexpected route %s", endpoint)
		}
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if calls != 12 {
		t.Fatalf("ordinary calls=%d", calls)
	}
}

func TestMarketRouteProxiedHostsAndErrorsNeverBypass(t *testing.T) {
	preserveMarketEgress(t)
	marketTUNPresent = func() bool { return true }
	marketAllowPhysicalFallback = true
	marketProxyDomains = nil
	proxy, _ := url.Parse("socks5://localhost:45678")
	for _, tc := range []struct {
		name              string
		dedicated, global *url.URL
		err               error
	}{{"dedicated", proxy, nil, nil}, {"global", nil, proxy, nil}, {"invalid", nil, nil, errors.New("invalid config")}} {
		marketProxyURL, sharedProxyURL, marketEgressErr = tc.dedicated, tc.global, tc.err
		for _, host := range []string{"push2.eastmoney.com", "qt.gtimg.cn"} {
			u, _ := url.Parse("https://" + host)
			// 专用代理只管它的域名（未配时为 push2）；其余国内源不因它失去物理网卡。
			want := tc.dedicated != nil && host == "qt.gtimg.cn"
			if usesPhysicalMarketRoute(u) != want {
				t.Errorf("%s %s physical=%v, want %v", tc.name, host, !want, want)
			}
		}
	}
}

func TestMarketRouteRedirectRechecksDestination(t *testing.T) {
	enablePhysicalFallbackForTest(t)
	old := physicalMarketHTTPClient
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	physicalCalls, ordinaryCalls := 0, 0
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(req *http.Request) (*http.Response, error) {
		physicalCalls++
		if req.URL.Hostname() != "push2.eastmoney.com" {
			t.Fatal("redirect escaped allowlist")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://github.com/"}}, Request: req, Body: http.NoBody}, nil
	})})
	client := &http.Client{Transport: marketEgressTransport{next: marketTestTransport(func(req *http.Request) (*http.Response, error) {
		ordinaryCalls++
		return &http.Response{StatusCode: 200, Request: req, Body: http.NoBody}, nil
	})}}
	resp, err := client.Get("https://push2.eastmoney.com/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if physicalCalls != 1 || ordinaryCalls != 1 {
		t.Fatalf("physical=%d ordinary=%d", physicalCalls, ordinaryCalls)
	}
}

func TestMarketRouteKeepsBodyContextAndDoesNotReplayPost(t *testing.T) {
	enablePhysicalFallbackForTest(t)
	old := physicalMarketHTTPClient
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	var physicalContext context.Context
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(req *http.Request) (*http.Response, error) {
		physicalContext = req.Context()
		if req.Method == http.MethodPost {
			return nil, errors.New("wire failed after possible send")
		}
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader("body"))}, nil
	})})
	tr := marketEgressTransport{next: marketTestTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected ordinary request"); return nil, nil })}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://www.cls.cn/", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if physicalContext.Err() != nil {
		t.Fatal("cancelled before body read")
	}
	if b, err := io.ReadAll(resp.Body); err != nil || string(b) != "body" {
		t.Fatalf("body=%s err=%v", b, err)
	}
	_ = resp.Body.Close()
	if physicalContext.Err() != context.Canceled {
		t.Fatal("body close did not release timer")
	}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, "https://www.cls.cn/", strings.NewReader("query"))
	if _, err := tr.RoundTrip(req); err == nil {
		t.Fatal("POST wire failure lost")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	cancel()
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, "https://www.cls.cn/", nil)
	if _, err := tr.RoundTrip(req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestMarketRouteBodyRetainsCallerBudget(t *testing.T) {
	enablePhysicalFallbackForTest(t)
	old := physicalMarketHTTPClient
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	synctest.Test(t, func(t *testing.T) {
		var bodyContext context.Context
		physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(req *http.Request) (*http.Response, error) {
			bodyContext = req.Context()
			return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader("large download"))}, nil
		})})
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://www.sse.com.cn/quotes.zip", nil)
		resp, err := (marketEgressTransport{}).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * marketDialTimeout)
		if bodyContext.Err() != nil {
			t.Fatal("header-attempt timeout truncated the response body")
		}
		_ = resp.Body.Close()
		if bodyContext.Err() != context.Canceled {
			t.Fatal("response body leaked its context")
		}
	})
}

// 自带客户端的读取器按 PhysicalRouteFor 决定是否交给出口：没有物理网卡客户端（非 Windows）时一律否。
func TestPhysicalRouteForMatchesEgressDecision(t *testing.T) {
	preserveMarketEgress(t)
	marketProxyURL, sharedProxyURL, marketEgressErr, marketProxyDomains = nil, nil, nil, []string{"news-mediator.tradingview.com"}
	marketTUNPresent = func() bool { return true }
	old := physicalMarketHTTPClient
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	sina, _ := url.Parse("https://zhibo.sina.com.cn/api/zhibo/feed")
	overseas, _ := url.Parse("https://news-mediator.tradingview.com/x")
	physicalMarketHTTPClient = nil
	if PhysicalRouteFor(sina) {
		t.Fatal("no physical client, no physical route")
	}
	physicalMarketHTTPClient = resty.New()
	if !PhysicalRouteFor(sina) || PhysicalRouteFor(overseas) {
		t.Fatal("domestic hosts take the physical route under TUN; overseas hosts never do")
	}
}
