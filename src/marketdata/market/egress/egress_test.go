package egress

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-resty/resty/v2"
)

const omRef = "https://quote.eastmoney.com/"

// marketHTTPClient 与 marketJSONGet 只在本包测试里用：经出口发一次 GET，非 2xx 报 HTTP 状态。
// 生产读取（配置错误前置拦截 + 重试）在 market.SourceJSONGet，由 market 包测试覆盖。
var marketHTTPClient = resty.NewWithClient(&http.Client{Transport: pacedSharedTransport})

func marketJSONGet(ctx context.Context, endpoint, referer string) ([]byte, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if err := ConfigError(u.Hostname()); err != nil {
		return nil, err
	}
	resp, err := marketHTTPClient.R().SetContext(ctx).SetHeader("Referer", referer).Get(endpoint)
	if err != nil {
		return nil, err
	}
	if !resp.IsSuccess() {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode())
	}
	return resp.Body(), nil
}

type marketTestTransport func(*http.Request) (*http.Response, error)

func (f marketTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Exercise the production configuration entry and transport. Any unexpected
// destination is counted and rejected before DNS or a real external dial.
type marketEgressFixture struct {
	transport        *http.Transport
	direct, physical atomic.Int32
	allowed          map[string]bool
	path             string
}

func newMarketEgressFixture(t *testing.T) *marketEgressFixture {
	t.Helper()
	preserveMarketEgress(t)
	oldClient, oldPhysical, oldShared := marketHTTPClient, physicalMarketHTTPClient, sharedProxyURL
	pace := marketHTTPClient.GetClient().Transport.(marketPacedTransport)
	tr := pace.next.(marketEgressTransport).next.(*http.Transport).Clone()
	f := &marketEgressFixture{transport: tr, allowed: map[string]bool{}, path: filepath.Join(t.TempDir(), "market-egress.json")}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !f.allowed[addr] {
			f.direct.Add(1)
			return nil, fmt.Errorf("unexpected direct dial: %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	// Only local fixture servers use this transport; production TLS is unchanged.
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	pace.next = marketEgressTransport{next: tr}
	pace.pace = newMarketPaceTable()
	marketHTTPClient = resty.NewWithClient(&http.Client{Transport: pace})
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(r *http.Request) (*http.Response, error) {
		f.physical.Add(1)
		return nil, errors.New("unexpected physical fallback")
	})})
	sharedProxyURL = nil
	t.Cleanup(func() {
		tr.CloseIdleConnections()
		marketHTTPClient, physicalMarketHTTPClient, sharedProxyURL = oldClient, oldPhysical, oldShared
	})
	return f
}

func (f *marketEgressFixture) configure(t *testing.T, raw string) {
	t.Helper()
	if err := os.WriteFile(f.path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	Configure(f.path)
}

func (f *marketEgressFixture) proxy(t *testing.T, rawURL string, allow bool) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"proxy_url": rawURL, "allow_physical_fallback": allow})
	if err != nil {
		t.Fatal(err)
	}
	f.configure(t, string(raw))
}

func (f *marketEgressFixture) noLeak(t *testing.T) {
	t.Helper()
	if f.direct.Load() != 0 || f.physical.Load() != 0 {
		t.Errorf("direct=%d physical=%d, want zero", f.direct.Load(), f.physical.Load())
	}
}

func TestMarketEgressProxyIndependent(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprintf("https_proxy=%t", secure), func(t *testing.T) {
			f := newMarketEgressFixture(t)
			var marketCalls, overseasCalls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				marketCalls.Add(1)
				if r.URL.Host != "push2.eastmoney.com" {
					t.Errorf("proxy target=%s", r.URL)
				}
				_, _ = io.WriteString(w, `{"via":"market"}`)
			})
			proxy := httptest.NewUnstartedServer(handler)
			if secure {
				proxy.StartTLS()
			} else {
				proxy.Start()
			}
			defer proxy.Close()
			overseas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				overseasCalls.Add(1)
				_, _ = io.WriteString(w, `{"via":"overseas"}`)
			}))
			defer overseas.Close()
			sharedProxyURL, _ = url.Parse(overseas.URL)
			f.allowed[proxy.Listener.Addr().String()] = true
			f.allowed[overseas.Listener.Addr().String()] = true
			f.proxy(t, proxy.URL, true) // proxy always forbids physical fallback, even with true
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			body, err := marketJSONGet(ctx, "http://push2.eastmoney.com/api/qt/clist/get", omRef)
			if err != nil || string(body) != `{"via":"market"}` {
				t.Errorf("body=%s err=%v", body, err)
			}
			u, _ := url.Parse("https://push2.eastmoney.com/api/qt/clist/get")
			if usesPhysicalMarketRoute(u) {
				t.Error("proxy permits physical fallback")
			}
			// 海外客户端克隆出口底层并自带代理（桌面 CreateProxiedHTTPClient 的做法），不受行情代理影响。
			overseasTransport := Base().Clone()
			overseasTransport.Proxy = http.ProxyURL(sharedProxyURL)
			resp, err := resty.NewWithClient(&http.Client{Transport: overseasTransport}).R().SetContext(ctx).Get("http://overseas.invalid/")
			if err != nil || string(resp.Body()) != `{"via":"overseas"}` {
				t.Errorf("shared client response=%v err=%v", resp, err)
			}
			if marketCalls.Load() != 1 || overseasCalls.Load() != 1 {
				t.Errorf("market=%d overseas=%d", marketCalls.Load(), overseasCalls.Load())
			}
			f.noLeak(t)
		})
	}
}

func TestMarketHTTPPacingSerializesSlowQuotesAndIsolatesFunds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const rtt = 2 * time.Second
		start := time.Now()
		type dispatch struct {
			host string
			at   time.Duration
		}
		sent := make(chan dispatch, 3)
		transport := marketHTTPClient.GetClient().Transport.(marketPacedTransport)
		transport.pace = newMarketPaceTable()
		transport.next = marketTestTransport(func(req *http.Request) (*http.Response, error) {
			host := req.URL.Hostname()
			sent <- dispatch{host, time.Since(start)}
			if host != "data.eastmoney.com" {
				time.Sleep(rtt)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		done := make(chan error, 3)
		send := func(host, path string) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+host+path, nil)
			if err == nil {
				_, err = transport.RoundTrip(req)
			}
			done <- err
		}
		go send("push2.eastmoney.com", "/api/qt/clist/get")
		first := <-sent
		go send("push2delay.eastmoney.com", "/api/qt/clist/get")
		go send("data.eastmoney.com", "/dataapi/bkzj/getbkzj")
		for range 3 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		finish := time.Since(start)
		times := map[string]time.Duration{}
		for range 2 {
			req := <-sent
			times[req.host] = req.at
		}
		interval := times["push2delay.eastmoney.com"] - first.at
		if interval != rtt || finish != 2*rtt {
			t.Errorf("quote interval=%v, completion=%v, want %v and %v for serialized requests", interval, finish, rtt, 2*rtt)
		}
		if fundsAt := times["data.eastmoney.com"]; fundsAt != first.at {
			t.Errorf("funds dispatch=%v after first quote dispatch=%v, want independent dispatch", fundsAt, first.at)
		}
	})
}

func TestMarketEgressClosedTunnel(t *testing.T) {
	for _, scheme := range []string{"socks5", "socks5h", "http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			f := newMarketEgressFixture(t)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().String()
			_ = ln.Close()
			f.allowed[addr] = true
			f.proxy(t, scheme+"://"+addr, true)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			_, err = marketJSONGet(ctx, "https://push2.eastmoney.com/api/qt/clist/get", omRef)
			var op *net.OpError
			if !errors.As(err, &op) {
				t.Errorf("want connection failure, got %v", err)
			}
			f.noLeak(t)
		})
	}
}

func TestMarketEgressPhysicalFallbackDisabled(t *testing.T) {
	f := newMarketEgressFixture(t)
	f.proxy(t, "", false)
	var ordinary int
	marketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(r *http.Request) (*http.Response, error) {
		ordinary++
		return &http.Response{StatusCode: 502, Request: r, Body: http.NoBody}, nil
	})})
	_, err := marketJSONGet(t.Context(), "https://push2.eastmoney.com/api/qt/clist/get", omRef)
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") || ordinary != 1 {
		t.Errorf("ordinary=%d error=%v", ordinary, err)
	}
	f.noLeak(t)
}

func TestMarketEgressInvalidConfigFailsClosed(t *testing.T) {
	for _, raw := range []string{
		`{`, `null`, `[]`, `{"proxy_url":null}`, `{"proxy_url":123}`, `{"proxy_url":"socks4://127.0.0.1:10808"}`,
		`{"proxy_url":"127.0.0.1:10808"}`, `{"proxy_url":"socks5://"}`,
		`{"proxy_url":"http://127.0.0.1:99999"}`, `{"proxy_url":"http://127.0.0.1:0"}`,
		`{"proxy_url":"http://127.0.0.1:"}`, `{"proxy_url":"http://localhost/path"}`,
		`{"proxy_url":"http://localhost?proxy=1"}`, `{"proxy_url":"http://localhost#fragment"}`,
		`{"proxy_url":"http://user:secret@%zz"}`, `{"allow_physical_fallback":"false"}`,
		`{"proxy_url":""} {}`, `{"proxy_urll":"http://localhost"}`,
	} {
		t.Run(raw, func(t *testing.T) {
			f := newMarketEgressFixture(t)
			f.configure(t, raw)
			// Even an injected successful transport must never be called.
			marketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(r *http.Request) (*http.Response, error) {
				f.direct.Add(1)
				return &http.Response{StatusCode: 200, Request: r, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})})
			_, err := marketJSONGet(t.Context(), "https://push2.eastmoney.com/api/qt/clist/get", omRef)
			if err == nil || !strings.Contains(err.Error(), "market-egress.json") {
				t.Errorf("want config error, got %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("credentials exposed: %v", err)
			}
			f.noLeak(t)
		})
	}
}

func TestMarketEgressConfigLifecycle(t *testing.T) {
	f := newMarketEgressFixture(t)
	u, _ := url.Parse("https://push2.eastmoney.com/api/qt/clist/get")
	f.proxy(t, "socks5h://127.0.0.1:10808", true)
	if usesPhysicalMarketRoute(u) {
		t.Fatal("proxy permits physical route")
	}
	f.configure(t, "{}")
	if usesPhysicalMarketRoute(u) {
		t.Fatal("existing file must default to no physical fallback")
	}
	f.proxy(t, "", true)
	if !usesPhysicalMarketRoute(u) {
		t.Fatal("explicit physical fallback was not enabled")
	}
	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	Configure(f.path)
	if usesPhysicalMarketRoute(u) || marketAllowPhysicalFallback {
		t.Fatal("missing file must default to no physical fallback")
	}
	// A present but unreadable file is a configuration failure, not an absence.
	if err := os.Mkdir(f.path, 0700); err != nil {
		t.Fatal(err)
	}
	Configure(f.path)
	_, err := marketJSONGet(t.Context(), u.String(), omRef)
	if err == nil || !strings.Contains(err.Error(), "market-egress.json") {
		t.Errorf("read failure=%v", err)
	}
	f.noLeak(t)
	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	// Empty and missing configurations opt into automatic TUN detection, but
	// reloading an invalid configuration still disables the physical route.
	marketTUNPresent = func() bool { return true }
	f.configure(t, "{}")
	if marketEgressErr != nil || !usesPhysicalMarketRoute(u) {
		t.Fatal("clean config should automatically detect TUN")
	}
	f.configure(t, "{")
	if usesPhysicalMarketRoute(u) {
		t.Fatal("invalid config must disable physical routing")
	}
}

// 只为外媒配专用代理时，其余国内源在 TUN 下照常走物理网卡；被代理的域名和全局代理不走。
func TestMarketEgressProxyScopedPhysicalRoute(t *testing.T) {
	f := newMarketEgressFixture(t)
	marketTUNPresent = func() bool { return true }
	f.configure(t, `{"proxy_url":"socks5h://127.0.0.1:10808","proxy_domains":["news-mediator.tradingview.com","news-headlines.tradingview.com"]}`)
	for host, want := range map[string]bool{"zhibo.sina.com.cn": true, "push2.eastmoney.com": true, "www.cls.cn": true,
		"news-mediator.tradingview.com": false, "news-headlines.tradingview.com": false} {
		u, _ := url.Parse("https://" + host + "/x")
		if usesPhysicalMarketRoute(u) != want {
			t.Errorf("%s physical=%v, want %v", host, !want, want)
		}
	}
	if !physicalRouteAllowed("") {
		t.Error("TDX connections must keep the physical route when only overseas hosts are proxied")
	}
	// 未配 proxy_domains 时专用代理管东财 push2，push2 不走物理网卡，其他国内源照常。
	f.proxy(t, "socks5h://127.0.0.1:10808", false)
	push2, _ := url.Parse("https://push2.eastmoney.com/x")
	sina, _ := url.Parse("https://zhibo.sina.com.cn/x")
	if usesPhysicalMarketRoute(push2) || !usesPhysicalMarketRoute(sina) {
		t.Error("default proxy scope must only cover push2")
	}
	shared, _ := url.Parse("http://127.0.0.1:7890")
	SetSharedProxy(shared)
	if usesPhysicalMarketRoute(sina) || physicalRouteAllowed("") {
		t.Error("a desktop global proxy takes every domestic host off the physical route")
	}
}

func TestMarketEgressSOCKSRedirectRemoteDNS(t *testing.T) {
	for _, scheme := range []string{"socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			f := newMarketEgressFixture(t)
			cert := httptest.NewTLSServer(http.NotFoundHandler())
			defer cert.Close()
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			f.allowed[ln.Addr().String()] = true
			f.proxy(t, scheme+"://"+ln.Addr().String(), true)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				// Read real SOCKS5 wire requests. Both destinations must arrive as
				// domain names, so local DNS resolution cannot satisfy this test.
				for _, host := range []string{"push2.eastmoney.com", "push2delay.eastmoney.com"} {
					conn, err := ln.Accept()
					if err != nil {
						done <- err
						return
					}
					err = serveMarketSOCKSRedirect(conn, cert.TLS, host, ctx)
					_ = conn.Close()
					if err != nil {
						done <- err
						return
					}
				}
				done <- nil
			}()
			u, _ := url.Parse("https://push2.eastmoney.com/api/qt/clist/get")
			configured, err := f.transport.Proxy(&http.Request{URL: u})
			if err != nil || configured == nil || configured.Scheme != "socks5" {
				t.Errorf("normalized proxy=%v err=%v", configured, err)
			}
			body, err := marketJSONGet(ctx, u.String(), omRef)
			if err != nil || string(body) != `{"redirected":true}` {
				t.Errorf("redirect body=%s error=%v", body, err)
			}
			_ = ln.Close()
			if err := <-done; err != nil {
				t.Errorf("SOCKS server: %v", err)
			}
			f.noLeak(t)
		})
	}
}

func serveMarketSOCKSRedirect(conn net.Conn, config *tls.Config, host string, ctx context.Context) error {
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	r := bufio.NewReader(conn)
	header := make([]byte, 2)
	if _, err := io.ReadFull(r, header); err != nil {
		return err
	}
	if header[0] != 5 {
		return fmt.Errorf("SOCKS version=%d", header[0])
	}
	if _, err := io.CopyN(io.Discard, r, int64(header[1])); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return err
	}
	header = make([]byte, 5)
	if _, err := io.ReadFull(r, header); err != nil {
		return err
	}
	if header[0] != 5 || header[1] != 1 || header[3] != 3 {
		return fmt.Errorf("expected SOCKS domain CONNECT, got %v", header)
	}
	dest := make([]byte, int(header[4])+2)
	if _, err := io.ReadFull(r, dest); err != nil {
		return err
	}
	if string(dest[:len(dest)-2]) != host || dest[len(dest)-2] != 1 || dest[len(dest)-1] != 187 {
		return fmt.Errorf("unexpected SOCKS target %v", dest)
	}
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return err
	}
	secure := tls.Server(conn, config)
	if err := secure.HandshakeContext(ctx); err != nil {
		return err
	}
	req, err := http.ReadRequest(bufio.NewReader(secure))
	if err != nil {
		return err
	}
	_ = req.Body.Close()
	if req.Host != host {
		return fmt.Errorf("HTTP host=%s, want %s", req.Host, host)
	}
	if host == "push2.eastmoney.com" {
		_, err = io.WriteString(secure, "HTTP/1.1 302 Found\r\nLocation: https://push2delay.eastmoney.com/api/qt/clist/get\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
	} else {
		body := `{"redirected":true}`
		_, err = fmt.Fprintf(secure, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
	}
	return err
}

// All public readers exercise the same routing boundary. Inject both wires so
// this test remains offline even on machines with an active global TUN.
func TestMarketHTTPPhysicalRoutePreferred(t *testing.T) {
	preserveMarketEgress(t)
	marketProxyURL, sharedProxyURL, marketEgressErr = nil, nil, nil
	previous, previousPhysical, previousPaced := marketHTTPClient, physicalMarketHTTPClient, pacedSharedTransport
	t.Cleanup(func() {
		marketHTTPClient, physicalMarketHTTPClient, pacedSharedTransport = previous, previousPhysical, previousPaced
	})
	for _, entry := range []string{"marketJSONGet", "Transport"} {
		for _, tc := range []struct {
			name                                  string
			tun, explicit, proxy, cancel, failure bool
			status                                int
			calls                                 string
		}{
			{name: "TUN success", tun: true, status: 200, calls: "physical"},
			{name: "TUN business error stays", tun: true, status: 429, calls: "physical"},
			{name: "TUN gateway stays", tun: true, status: 502, calls: "physical"},
			{name: "TUN dial failure", tun: true, failure: true, status: 200, calls: "physical,ordinary"},
			{name: "explicit physical", explicit: true, status: 200, calls: "physical"},
			{name: "no TUN", status: 200, calls: "ordinary"},
			{name: "global proxy", tun: true, proxy: true, status: 200, calls: "ordinary"},
			{name: "caller cancelled", tun: true, cancel: true, calls: "physical"},
		} {
			t.Run(entry+"/"+tc.name, func(t *testing.T) {
				marketAllowPhysicalFallback = tc.explicit
				marketTUNPresent = func() bool { return tc.tun }
				sharedProxyURL = nil
				if tc.proxy {
					sharedProxyURL, _ = url.Parse("http://127.0.0.1:8080")
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				var calls []string
				wire := func(name string) marketTestTransport {
					return func(req *http.Request) (*http.Response, error) {
						calls = append(calls, name)
						if name == "physical" && tc.cancel {
							cancel()
							return nil, ctx.Err()
						}
						if name == "physical" && tc.failure {
							return nil, &net.OpError{Op: "dial", Net: "tcp4", Err: errors.New("unreachable")}
						}
						return &http.Response{StatusCode: tc.status, Request: req, Body: io.NopCloser(strings.NewReader(`{"data":null}`))}, nil
					}
				}
				physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: wire("physical")})
				pacedSharedTransport = marketPacedTransport{next: marketEgressTransport{next: wire("ordinary")}}
				marketHTTPClient = resty.NewWithClient(&http.Client{Transport: pacedSharedTransport})
				const endpoint = "https://push2.eastmoney.com/api/qt/clist/get"
				var err error
				switch entry {
				case "marketJSONGet":
					_, err = marketJSONGet(ctx, endpoint, omRef)
				case "Transport":
					// 桌面与 market 的客户端都持有 Transport()；它在调用时才取当前出口。
					_, err = resty.NewWithClient(&http.Client{Transport: Transport()}).R().SetContext(ctx).Get(endpoint)
				}
				if got := strings.Join(calls, ","); got != tc.calls {
					t.Fatalf("calls=%s want=%s err=%v", got, tc.calls, err)
				}
				if tc.cancel && !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation=%v", err)
				}
				if !tc.cancel && tc.status == 200 && err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestMarketHTTPPhysicalRouteSharesDeadline(t *testing.T) {
	enablePhysicalFallbackForTest(t)
	previous, previousPhysical := marketHTTPClient, physicalMarketHTTPClient
	t.Cleanup(func() { marketHTTPClient, physicalMarketHTTPClient = previous, previousPhysical })
	var calls []string
	wire := func(name string) marketTestTransport {
		return func(r *http.Request) (*http.Response, error) {
			calls = append(calls, name)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
	}
	marketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketEgressTransport{next: wire("ordinary")}})
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: wire("physical")})
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := marketJSONGet(ctx, "https://push2.eastmoney.com/api/qt/clist/get", omRef)
	if !errors.Is(err, context.DeadlineExceeded) || strings.Join(calls, ",") != "physical,ordinary" || time.Since(start) > time.Second {
		t.Fatalf("err=%v calls=%v elapsed=%s", err, calls, time.Since(start))
	}
}

func TestMarketHTTPEastmoneyPhysicalFallbackRespectsSharedPace(t *testing.T) {
	enablePhysicalFallbackForTest(t)
	previous, previousPhysical := marketHTTPClient, physicalMarketHTTPClient
	t.Cleanup(func() { marketHTTPClient, physicalMarketHTTPClient = previous, previousPhysical })
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var dispatches []time.Duration
		ordinary := marketTestTransport(func(req *http.Request) (*http.Response, error) {
			dispatches = append(dispatches, time.Since(start))
			return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})
		physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketTestTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("dial failed") })})
		marketHTTPClient = resty.NewWithClient(&http.Client{Transport: marketPacedTransport{next: marketEgressTransport{next: ordinary}, pace: newMarketPaceTable()}})
		for _, host := range []string{"push2.eastmoney.com", "push2delay.eastmoney.com"} {
			if _, err := marketJSONGet(t.Context(), "https://"+host+"/quotes", omRef); err != nil {
				t.Fatal(err)
			}
		}
		if len(dispatches) != 2 || dispatches[0] != 0 || dispatches[1] != eastmoneyDispatchInterval {
			t.Fatalf("dispatches=%v", dispatches)
		}
	})
}
