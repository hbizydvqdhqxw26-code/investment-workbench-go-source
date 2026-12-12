package data

import (
	"crypto/tls"
	"net/http"
	"net/url"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

func TestFetchGovPageTLS12ClonesSharedTransport(t *testing.T) {
	oldProxy := egress.SharedProxy()
	t.Cleanup(func() { egress.SetSharedProxy(oldProxy) })
	testProxy := &url.URL{Scheme: "http", Host: "proxy.test:8080"}

	transport := egress.TLS12Transport()
	if transport == nil || transport == egress.Base() {
		t.Fatalf("TLS 1.2 client must own a separate *http.Transport, got %p", transport)
	}
	cfg := transport.TLSClientConfig
	if cfg == nil || cfg.MinVersion != tls.VersionTLS12 || cfg.MaxVersion != tls.VersionTLS12 {
		t.Fatalf("TLS config = %+v, want TLS 1.2 only", cfg)
	}
	if transport.ForceAttemptHTTP2 || transport.Protocols == nil || transport.Protocols.HTTP2() || !transport.Protocols.HTTP1() {
		t.Fatal("TLS 1.2 transport must use HTTP/1.1")
	}
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "agency.gov.test"}}
	if transport.Proxy == nil {
		t.Fatal("TLS 1.2 transport has no shared proxy selector")
	}
	for _, proxy := range []*url.URL{testProxy, nil} {
		egress.SetSharedProxy(proxy)
		got, err := transport.Proxy(req)
		if err != nil || got != proxy {
			t.Fatalf("TLS 1.2 proxy = %v, %v, want %v", got, err, proxy)
		}
	}
}
