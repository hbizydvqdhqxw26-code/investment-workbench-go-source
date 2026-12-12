package egress

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-resty/resty/v2"
)

func preserveMarketEgress(t *testing.T) {
	t.Helper()
	p, s, domains, err, allow := marketProxyURL, sharedProxyURL, marketProxyDomains, marketEgressErr, marketAllowPhysicalFallback
	tun := marketTUNPresent
	marketTUNPresent = func() bool { return false }
	t.Cleanup(func() {
		marketProxyURL, sharedProxyURL, marketProxyDomains, marketEgressErr, marketAllowPhysicalFallback = p, s, domains, err, allow
		marketTUNPresent = tun
	})
}

func enablePhysicalFallbackForTest(t *testing.T) {
	t.Helper()
	preserveMarketEgress(t)
	marketProxyURL, sharedProxyURL, marketEgressErr = nil, nil, nil
	marketAllowPhysicalFallback = true
}

func TestSharedProxySelectsConfiguredDomains(t *testing.T) {
	preserveMarketEgress(t)
	sharedProxyURL = nil
	path := filepath.Join(t.TempDir(), "market-egress.json")
	Configure(path)
	if marketAllowPhysicalFallback || marketEgressErr != nil {
		t.Fatalf("missing config: physical=%t err=%v", marketAllowPhysicalFallback, marketEgressErr)
	}

	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		Configure(path)
	}
	write("\xef\xbb\xbf" + `{"proxy_url":"socks5h://localhost:10808","allow_physical_fallback":true}`)
	// 显式开启对专用代理管不到的国内源仍有效；被代理的域名另由 physicalRouteAllowed 拦下。
	if marketEgressErr != nil || marketProxyURL == nil || marketProxyURL.Scheme != "socks5" || !marketAllowPhysicalFallback {
		t.Fatalf("BOM config: proxy=%v physical=%t err=%v", marketProxyURL, marketAllowPhysicalFallback, marketEgressErr)
	}
	assertRoute := func(host string, want *url.URL, wantErr error) {
		t.Helper()
		req := &http.Request{URL: &url.URL{Scheme: "https", Host: host}}
		got, err := sharedTransport.Proxy(req)
		if got != want || !errors.Is(err, wantErr) {
			t.Fatalf("%s: proxy=%v err=%v, want %v / %v", host, got, err, want, wantErr)
		}
	}
	for _, host := range []string{"push2.eastmoney.com:443", "push2delay.EastMoney.Com", "push2his.eastmoney.com"} {
		assertRoute(host, marketProxyURL, nil)
	}
	for _, host := range []string{"data.eastmoney.com", "datacenter-web.eastmoney.com", "datacenter.eastmoney.com",
		"push2ex.eastmoney.com", "np-anotice-stock.eastmoney.com", "reportapi.eastmoney.com", "eastmoney.com",
		"api.push2.eastmoney.com", "push2.eastmoney.com.example", "qt.gtimg.cn", "vip.stock.finance.sina.com.cn",
		"www.10jqka.com.cn", "www.cls.cn", "fakeeastmoney.com"} {
		assertRoute(host, nil, nil)
	}
	write(`{"proxy_url":"http://localhost:10808","proxy_domains":[]}`)
	assertRoute("push2.eastmoney.com", nil, nil)
	write(`{"proxy_url":"http://localhost:10808","proxy_domains":["Special.Example","data.eastmoney.com"]}`)
	sharedProxyURL, _ = url.Parse("http://localhost:8080")
	assertRoute("api.special.example", marketProxyURL, nil)
	assertRoute("data.eastmoney.com", marketProxyURL, nil)
	assertRoute("push2.eastmoney.com", sharedProxyURL, nil)

	write(`{"proxy_url":"ftp://localhost:10808"}`)
	if marketEgressErr == nil {
		t.Fatal("invalid proxy accepted")
	}
	assertRoute("push2.eastmoney.com", nil, marketEgressErr)
	assertRoute("data.eastmoney.com", sharedProxyURL, nil)
	assertRoute("qt.gtimg.cn", sharedProxyURL, nil)

	oldClient := marketHTTPClient
	t.Cleanup(func() { marketHTTPClient = oldClient })
	calls := 0
	marketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})})
	if _, err := marketJSONGet(t.Context(), "https://push2.eastmoney.com/quotes", ""); !errors.Is(err, marketEgressErr) {
		t.Fatalf("Eastmoney JSON error = %v", err)
	}
	if body, err := marketJSONGet(t.Context(), "https://qt.gtimg.cn/", ""); err != nil || string(body) != "{}" || calls != 1 {
		t.Fatalf("Tencent JSON = %s, err=%v, calls=%d", body, err, calls)
	}
}

func TestPush2SerializesBodiesAndLetsBoardFundsThrough(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dispatched := make(chan string, 4)
		tr := marketPacedTransport{
			pace: newMarketPaceTable(),
			next: marketTestTransport(func(req *http.Request) (*http.Response, error) {
				dispatched <- req.URL.Hostname()
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}),
		}
		get := func(ctx context.Context, endpoint string) (*http.Response, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err != nil {
				return nil, err
			}
			return tr.RoundTrip(req)
		}
		first, err := get(t.Context(), "https://push2.eastmoney.com/quotes")
		if err != nil {
			t.Fatal(err)
		}
		defer first.Body.Close()
		if got := <-dispatched; got != "push2.eastmoney.com" {
			t.Fatal(got)
		}
		// The quote pacing interval has elapsed, but its response body is still in flight.
		time.Sleep(eastmoneyDispatchInterval)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cancelled := make(chan error, 1)
		waiting := make(chan error, 1)
		quote := func(ctx context.Context, result chan<- error) {
			resp, err := get(ctx, "https://push2delay.eastmoney.com/quotes")
			if resp != nil {
				_ = resp.Body.Close()
			}
			result <- err
		}
		go quote(ctx, cancelled)
		go quote(t.Context(), waiting)
		synctest.Wait()
		if len(dispatched) != 0 {
			t.Fatal("push2delay dispatched while the push2 body was open")
		}
		funds, err := get(t.Context(), "https://data.eastmoney.com/dataapi/bkzj/getbkzj")
		if err != nil {
			t.Fatal(err)
		}
		_ = funds.Body.Close()
		if got := <-dispatched; got != "data.eastmoney.com" {
			t.Fatal(got)
		}
		for _, hostAndPath := range []string{
			"qt.gtimg.cn",
			"hq.sinajs.cn",
			"quotes.sina.cn",
			"push2his.eastmoney.com",
			"datacenter-web.eastmoney.com",
			"data.eastmoney.com/dataapi/bkzj/unrelated",
		} {
			start := time.Now()
			for range 2 {
				resp, err := get(t.Context(), "https://"+hostAndPath)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				<-dispatched
			}
			if elapsed := time.Since(start); elapsed != 0 {
				t.Fatalf("table miss %s dispatched with delay %v", hostAndPath, elapsed)
			}
		}
		cancel()
		if err := <-cancelled; !errors.Is(err, context.Canceled) {
			t.Fatalf("queued quote error = %v", err)
		}
		if err := first.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-waiting; err != nil {
			t.Fatal(err)
		}
		if got := <-dispatched; got != "push2delay.eastmoney.com" || len(dispatched) != 0 {
			t.Fatalf("dispatched %s, %d unexpected dispatches", got, len(dispatched))
		}
	})
}

type poolTestBody struct {
	io.Reader
	close func()
}

func (b poolTestBody) Close() error {
	b.close()
	return nil
}

func TestPush2exPacesDispatchAndHoldsSlotThroughBodyAcrossRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var dispatches []time.Duration
		inFlight, peak := 0, 0
		wire := marketTestTransport(func(req *http.Request) (*http.Response, error) {
			dispatches = append(dispatches, time.Since(start))
			inFlight++
			peak = max(peak, inFlight)
			return &http.Response{StatusCode: http.StatusOK, Request: req, Body: poolTestBody{
				Reader: strings.NewReader("{}"),
				close:  func() { inFlight-- },
			}}, nil
		})
		pace := newMarketPaceTable()
		ordinary := &http.Client{Transport: marketPacedTransport{next: wire, pace: pace}}
		physical := &http.Client{Transport: marketPacedTransport{next: wire, pace: pace}}
		const endpoint = "https://push2ex.eastmoney.com/getTopicZTPool"
		first, err := ordinary.Get(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			resp, err := physical.Get(endpoint)
			if err == nil {
				err = resp.Body.Close()
			}
			done <- err
		}()
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if len(dispatches) != 1 || inFlight != 1 {
			t.Errorf("while first body is open: dispatches=%v in flight=%d", dispatches, inFlight)
		}
		if err := first.Body.Close(); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		last, err := ordinary.Get(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		if err := last.Body.Close(); err != nil {
			t.Fatal(err)
		}
		want := []time.Duration{0, 1500 * time.Millisecond, 2700 * time.Millisecond}
		if !reflect.DeepEqual(dispatches, want) || peak != 1 || inFlight != 0 {
			t.Fatalf("dispatches=%v want=%v, peak=%d in flight=%d", dispatches, want, peak, inFlight)
		}
		t.Logf("dispatches=%v, peak in flight=%d", dispatches, peak)
	})
}
