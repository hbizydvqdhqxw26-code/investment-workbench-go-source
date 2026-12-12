package market

import (
	"os"
	"path/filepath"

	"context"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestMarketTransportKeepsNonEastmoneyDirectAndRoutesDefaultDisclosures(t *testing.T) {
	eastmoney, direct := errors.New("shared transport"), errors.New("direct transport")
	transport := func(err error) http.RoundTripper {
		return quoteTransport(func(*http.Request) (*http.Response, error) { return nil, err })
	}
	if tr, ok := marketSourceClient.GetClient().Transport.(eastmoneyTransport); !ok || tr.eastmoney != egress.Transport() || tr.physical == nil {
		t.Fatalf("market source client = %T, want Eastmoney hosts on the market egress", marketSourceClient.GetClient().Transport)
	}
	if egressJSONClient.GetClient().Transport != egress.Transport() {
		t.Fatal("default JSON reader must use the market egress for every host")
	}
	// 直连腿换成假线路，东财腿与默认读取器保持生产接法（经 egress.Transport()），只把出口本身换掉。
	// 物理网卡判定换成桩：开着 TUN 时被判走物理网卡的国内源交给出口，其余仍直连。
	physical := func(u *url.URL) bool { return u.Hostname() == "zhibo.sina.com.cn" }
	t.Cleanup(UseSourceGetter(sourceJSONGet, eastmoneyTransport{eastmoney: egress.Transport(), physical: physical, direct: transport(direct)}))
	t.Cleanup(egress.UseTransport(transport(eastmoney)))

	ctx := t.Context()
	if _, err := MarketSourceClient().R().SetContext(ctx).Get("https://qt.gtimg.cn/"); !errors.Is(err, direct) {
		t.Fatalf("Tencent route: %v", err)
	}
	if _, err := SourceBytesGet(ctx, "https://zhibo.sina.com.cn/api/zhibo/feed", ""); !errors.Is(err, eastmoney) {
		t.Fatalf("Sina under TUN must use the market egress: %v", err)
	}
	if _, err := MarketSourceClient().R().SetContext(ctx).Get("https://push2.eastmoney.com/"); !errors.Is(err, eastmoney) {
		t.Fatalf("Eastmoney route: %v", err)
	}
	if _, err := ReadStockNotices(ctx, nil, []string{"600000"}, 1, 10); !errors.Is(err, eastmoney) {
		t.Fatalf("default notices route: %v", err)
	}
	if _, err := ReadStockResearchReports(ctx, nil, "600000", ResearchWindow{}, 1, 10); !errors.Is(err, eastmoney) {
		t.Fatalf("default research route: %v", err)
	}
}

// 默认读取器在被代理域名配置有误时直接失败，不发任何请求；不在代理范围的主机照常取数。
func TestSourceJSONGetFailsClosedOnEgressConfigError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "market-egress.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	egress.Configure(path)
	t.Cleanup(func() { egress.Configure(filepath.Join(dir, "absent.json")) })
	var hosts []string
	t.Cleanup(egress.UseTransport(quoteTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Hostname())
		return &http.Response{StatusCode: 200, Request: req, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"rc":0}`))}, nil
	})))
	if _, err := SourceJSONGet(t.Context(), "https://push2.eastmoney.com/api/qt/clist/get", omRef); err == nil || !strings.Contains(err.Error(), "market-egress.json") {
		t.Fatalf("proxied host error = %v, want configuration error", err)
	}
	if body, err := SourceJSONGet(t.Context(), "https://data.eastmoney.com/dataapi/bkzj/getbkzj", omRef); err != nil || string(body) != `{"rc":0}` {
		t.Fatalf("unproxied host = %q, %v", body, err)
	}
	if strings.Join(hosts, ",") != "data.eastmoney.com" {
		t.Fatalf("dispatched hosts = %v", hosts)
	}
}

func marketTestClient(status int, mime, body string) *resty.Client {
	return resty.NewWithClient(&http.Client{Transport: quoteTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Request: r, Header: http.Header{"Content-Type": {mime}},
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
}

func TestMarketHTTPResponseClassification(t *testing.T) {
	u, _ := url.Parse("https://push2.eastmoney.com/api/qt/clist/get")
	for _, tc := range []struct {
		name, mime, body, wantErr string
		status                    int
		routeRetry                bool
	}{
		{"gateway", "text/html", "<html/>", "HTTP 502", 502, true},
		{"html page", "text/html", "<html/>", "返回 HTML", 200, false},
		{"mislabelled JSON", "text/html", `{"data":{"total":0}}`, "", 200, false},
		{"malformed JSON", "application/json", `{"data":`, "不是有效 JSON", 200, false},
		{"rate limit", "application/json", "{}", "HTTP 429", 429, false},
		{"valid error envelope", "application/json", `{"rc":1,"data":null}`, "", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, routeRetry, err := ReadMarketJSON(context.Background(), marketTestClient(tc.status, tc.mime, tc.body), u, omRef)
			if routeRetry != tc.routeRetry {
				t.Fatalf("routeRetry=%t, want %t", routeRetry, tc.routeRetry)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error=%v, want %q", err, tc.wantErr)
				}
			} else if err != nil || string(body) != tc.body {
				t.Fatalf("body=%q error=%v", body, err)
			}
		})
	}
}

func TestSourceBytesGetFollowsOfficialDownloadRedirect(t *testing.T) {
	tr := quoteTransport(func(req *http.Request) (*http.Response, error) {
		h := make(http.Header)
		status, body := http.StatusOK, "spreadsheet bytes"
		if req.URL.Path == "/sample-detail/download-history" {
			status, body = http.StatusFound, ""
			h.Set("Location", "/official.xlsx")
		} else if req.URL.Path != "/official.xlsx" {
			t.Fatalf("unexpected file request: %s", req.URL)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	t.Cleanup(UseSourceGetter(sourceJSONGet, tr))
	body, err := SourceBytesGet(t.Context(), "https://www.cnindex.com.cn/sample-detail/download-history?indexcode=399006", "https://www.cnindex.com.cn/")
	if err != nil || string(body) != "spreadsheet bytes" {
		t.Fatalf("official file: %q, %v", body, err)
	}
}

func TestReadMarketJSONWithRetryRecoversFromStalledAttemptAndEOF(t *testing.T) {
	u, _ := url.Parse("https://data.10jqka.com.cn/dataapi/limit_up/limit_up_pool?date=20261201")
	t.Run("stalled first attempt times out at sub-deadline and retries", func(t *testing.T) {
		calls := 0
		client := resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`{"status_code":0}`))}, nil
		})})
		outerCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		body, err := ReadMarketJSONWithRetry(outerCtx, client, u, thsReferer, 80*time.Millisecond, nil)
		if err != nil || string(body) != `{"status_code":0}` || calls != 2 {
			t.Fatalf("stalled retry: calls=%d body=%q err=%v", calls, body, err)
		}
	})

	t.Run("EOF retries once and succeeds", func(t *testing.T) {
		calls := 0
		client := resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return nil, io.EOF
			}
			return &http.Response{StatusCode: 200, Request: req, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
		})})
		body, err := ReadMarketJSONWithRetry(t.Context(), client, u, thsReferer, time.Second, nil)
		if err != nil || string(body) != `{"ok":true}` || calls != 2 {
			t.Fatalf("EOF retry: calls=%d body=%q err=%v", calls, body, err)
		}
	})

	t.Run("HTTP 502 and skipErr do not retry", func(t *testing.T) {
		skipErr := errors.New("pace wait")
		for _, tc := range []struct {
			name   string
			status int
			err    error
		}{
			{"http 502", http.StatusBadGateway, nil},
			{"http 429", http.StatusTooManyRequests, nil},
			{"pace wait", 0, skipErr},
		} {
			t.Run(tc.name, func(t *testing.T) {
				calls := 0
				client := resty.NewWithClient(&http.Client{Transport: quoteTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					if tc.err != nil {
						return nil, tc.err
					}
					return &http.Response{StatusCode: tc.status, Request: req, Body: io.NopCloser(strings.NewReader("err"))}, nil
				})})
				if _, err := ReadMarketJSONWithRetry(t.Context(), client, u, thsReferer, time.Second, skipErr); err == nil || calls != 1 {
					t.Fatalf("expected single call error, calls=%d err=%v", calls, err)
				}
			})
		}
	})
}
