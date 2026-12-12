package data

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"go-stock/backend/apppath"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestNewSharedRequestUsesSharedEastmoneyLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dispatches []time.Duration
		start := time.Now()
		defer egress.UseTransport(egress.Paced(marketTestTransport(func(req *http.Request) (*http.Response, error) {
			dispatches = append(dispatches, time.Since(start))
			return &http.Response{StatusCode: 200, Request: req, Body: http.NoBody}, nil
		})))()
		ctx := context.Background()
		for _, host := range []string{"push2.eastmoney.com", "qt.gtimg.cn", "push2delay.eastmoney.com"} {
			if _, err := NewSharedRequest(5 * time.Second).SetContext(ctx).Get("https://" + host); err != nil {
				t.Fatal(err)
			}
			if host == "qt.gtimg.cn" && time.Since(start) != 0 {
				t.Fatal("non-Eastmoney request waited for the Eastmoney limiter")
			}
		}
		if want := []time.Duration{0, 0, 1200 * time.Millisecond}; !reflect.DeepEqual(dispatches, want) {
			t.Fatalf("dispatch times = %v, want %v", dispatches, want)
		}
	})
}

func TestTickFlowPaidAndFreeHaveIndependentBurstAndRefill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		dispatches := make(map[string][]time.Duration)
		client := newMarketProviderProbeClient(egress.Paced(marketTestTransport(func(req *http.Request) (*http.Response, error) {
			host := req.URL.Hostname()
			dispatches[host] = append(dispatches[host], time.Since(start))
			return &http.Response{StatusCode: http.StatusOK, Request: req, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})))
		// Keep bodies open so the burst also verifies that neither slot has an in-flight gate.
		for _, endpoint := range []string{
			"https://api.tickflow.org/v1/klines/batch", "https://api.tickflow.org/v1/klines/batch",
			"https://free-api.tickflow.org/v1/klines/batch", "https://free-api.tickflow.org/v1/klines/batch", "https://free-api.tickflow.org/v1/klines/batch",
			"https://free-api.tickflow.org/v1/klines/batch", "https://api.tickflow.org/v1/klines/batch",
		} {
			resp, err := client.Get(endpoint)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
		}
		want := map[string][]time.Duration{
			"api.tickflow.org":      {0, 0, 2100 * time.Millisecond},
			"free-api.tickflow.org": {0, 0, 0, 1050 * time.Millisecond},
		}
		if !reflect.DeepEqual(dispatches, want) {
			t.Fatalf("dispatches=%v want=%v", dispatches, want)
		}
		t.Logf("dispatches=%v", dispatches)
	})
}

func TestConcurrentFundAndStockRequestsKeepTimeoutsAndHeadersLocal(t *testing.T) {
	header := SharedHTTPClient.Header.Clone()
	timeout := SharedHTTPClient.GetClient().Timeout
	var requests sync.WaitGroup
	start := make(chan struct{})
	var arrived atomic.Int32
	const callsPerAPI = 8
	t.Cleanup(egress.UseTransport(marketTestTransport(func(req *http.Request) (*http.Response, error) {
		wantReferer := "http://fund.eastmoney.com/"
		wantTimeout := 3 * time.Second
		body := "<html><div class=merchandiseDetail><span class=fundDetail-tit>Fund</span></div>" +
			strings.Repeat(" ", 600) + "</html>"
		if req.URL.Hostname() == "datacenter.eastmoney.com" {
			wantReferer = "https://emweb.securities.eastmoney.com/"
			wantTimeout = 9 * time.Second
			body = "{}"
		}
		deadline, hasDeadline := req.Context().Deadline()
		if left := time.Until(deadline); !hasDeadline || left > wantTimeout || left <= wantTimeout/2 {
			t.Errorf("%s deadline = %v (remaining %v), want about %v", req.URL.Hostname(), deadline, left, wantTimeout)
		}
		if got := req.Header.Get("Referer"); got != wantReferer {
			t.Errorf("%s Referer = %q, want %q", req.URL.Hostname(), got, wantReferer)
		}
		arrived.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})))
	fund := FundApi{config: &SettingConfig{Settings: &Settings{CrawlTimeOut: 3}}}
	stock := StockDataApi{client: SharedHTTPClient, config: &SettingConfig{Settings: &Settings{CrawlTimeOut: 9}}}
	for i := 0; i < callsPerAPI; i++ {
		requests.Go(func() {
			<-start
			_, _ = fund.crawlFundBasicViaHTML("510300")
		})
		requests.Go(func() {
			<-start
			_ = stock.GetStockFinancialInfo("600000.SH")
		})
	}
	close(start)
	requests.Wait()
	if got := arrived.Load(); got != 2*callsPerAPI {
		t.Errorf("shared transport received %d requests, want %d", got, 2*callsPerAPI)
	}
	if got := SharedHTTPClient.GetClient().Timeout; got != timeout {
		t.Errorf("shared timeout changed from %v to %v", timeout, got)
	}
	if !reflect.DeepEqual(SharedHTTPClient.Header, header) {
		t.Error("shared headers were modified")
	}
}

func TestPolicyPageClientInitializesConcurrently(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<title>policy</title>")
	}))
	defer srv.Close()
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			doc, err := market.FetchGovPageTLS12(t.Context(), srv.URL)
			if err != nil {
				t.Error(err)
			} else if got := doc.Find("title").Text(); got != "policy" {
				t.Errorf("policy page title = %q", got)
			}
		})
	}
	group.Wait()
}

type marketTestTransport func(*http.Request) (*http.Response, error)

func (f marketTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 桌面三类行情客户端与海外客户端经真实出口（market-egress.json → 代理选择）发请求。
// 线路细节（物理网卡回退、限速、SOCKS）由 market/egress 包测试覆盖；这里锁住桌面客户端接在出口上。
func TestMarketEgressSharedClients(t *testing.T) {
	path := filepath.Join(t.TempDir(), "market-egress.json")
	oldShared := egress.SharedProxy()
	t.Cleanup(func() {
		egress.SetSharedProxy(oldShared)
		egress.Configure(apppath.File("market-egress.json"))
	})
	configure := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		egress.Configure(path)
	}
	var marketCalls, otherCalls atomic.Int32
	marketProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		marketCalls.Add(1)
		if r.URL.Host != "push2his.eastmoney.com" {
			t.Errorf("unexpected market proxy target %v", r.URL)
		}
		_, _ = io.WriteString(w, "market proxy")
	}))
	defer marketProxy.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherCalls.Add(1)
		if r.URL.IsAbs() {
			_, _ = io.WriteString(w, "global proxy")
			return
		}
		_, _ = io.WriteString(w, "direct")
	}))
	defer other.Close()
	configure(`{"proxy_url":"` + marketProxy.URL + `"}`)
	otherURL, _ := url.Parse(other.URL)
	// 全局代理同时关掉物理网卡回退，红测试也不会碰真实东财主机。
	egress.SetSharedProxy(otherURL)
	const endpoint = "http://push2his.eastmoney.com/api/qt/stock/kline/get"
	const budget = 3 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	requests := []struct {
		name string
		new  func() *resty.Request
	}{
		{"K-line", kLineHTTPClient().R},
		{"NewSharedRequest", func() *resty.Request { return NewSharedRequest(budget) }},
		{"SharedHTTPClient", SharedHTTPClient.R},
	}
	for _, entry := range requests {
		resp, err := entry.new().SetContext(ctx).Get(endpoint)
		if err != nil || string(resp.Body()) != "market proxy" {
			t.Errorf("%s: response=%v error=%v", entry.name, resp, err)
		}
	}
	if marketCalls.Load() != 3 || otherCalls.Load() != 0 {
		t.Errorf("market proxy calls=%d, global proxy calls=%d", marketCalls.Load(), otherCalls.Load())
	}

	configure("{")
	for _, entry := range requests {
		resp, err := entry.new().SetContext(ctx).Get(endpoint)
		if err == nil || !strings.Contains(err.Error(), "market-egress.json") {
			t.Errorf("%s: expected configuration error, response=%v error=%v", entry.name, resp, err)
		}
	}
	if marketCalls.Load() != 3 || otherCalls.Load() != 0 {
		t.Errorf("invalid config dispatched traffic: market=%d other=%d", marketCalls.Load(), otherCalls.Load())
	}
	for _, entry := range requests {
		resp, err := entry.new().SetContext(ctx).Get("http://data.eastmoney.com/")
		if err != nil || string(resp.Body()) != "global proxy" {
			t.Errorf("%s: data.eastmoney.com should use the ordinary route: response=%v error=%v", entry.name, resp, err)
		}
	}
	if marketCalls.Load() != 3 || otherCalls.Load() != 3 {
		t.Errorf("data.eastmoney.com used unexpected route: market=%d other=%d", marketCalls.Load(), otherCalls.Load())
	}
	for _, overseas := range []struct {
		client    *resty.Client
		url, want string
	}{
		{CreateProxiedHTTPClient(budget, ""), other.URL, "direct"},
		{CreateProxiedHTTPClient(budget, other.URL), "http://overseas.invalid/", "global proxy"},
		{CreateHTTPClientWithTimeout(budget), "http://overseas.invalid/", "global proxy"},
	} {
		resp, err := overseas.client.R().SetContext(ctx).Get(overseas.url)
		if err != nil || string(resp.Body()) != overseas.want {
			t.Errorf("overseas client want %q: response=%v error=%v", overseas.want, resp, err)
		}
	}
}

func marketTestClient(status int, mime, body string) *resty.Client {
	return resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Request: r, Header: http.Header{"Content-Type": {mime}},
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
}
