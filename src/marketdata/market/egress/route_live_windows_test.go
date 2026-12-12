//go:build live

package egress

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

// Opt-in real NIC + TLS + DoH verification, without opening the desktop or
// mutating its database, settings, route table, proxy, or snapshot link.
func TestPhysicalMarketEgressLive(t *testing.T) {
	ip, index, err := physicalMarketIPv4()
	if err != nil {
		t.Fatal(err)
	}
	tun := detectWindowsTUNPresent()
	t.Logf("physical IPv4=%s index=%d TUN=%t", ip, index, tun)
	dns := newPhysicalDNSResolver()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	ips, err := dns.lookup(ctx, "push2.eastmoney.com", physicalMarketDialer(ip, index).DialContext)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("physical DoH A=%v", ips)
	tr := newPhysicalMarketTransport(sharedTransport)
	defer tr.CloseIdleConnections()
	for _, tc := range []struct {
		host string
		path string
	}{
		{"push2.eastmoney.com", "/api/qt/clist/get?pn=1&pz=2&po=1&np=1&fltt=2&invt=2&fid=f3&fs=m:90+t:3&fields=f12,f14,f3"},
		{"push2ex.eastmoney.com", "/getAllStockChanges?type=8201&pageindex=0&pagesize=2&ut=7eea3edcaed734bea9cbfc24409ed989&dpt=wzchanges"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			start := time.Now()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+tc.host+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Referer", "https://quote.eastmoney.com/")
			req.Header.Set("User-Agent", "Mozilla/5.0")
			resp, err := tr.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 || resp.TLS.ServerName != tc.host {
				t.Fatal("target TLS identity was not verified")
			}
			t.Logf("physical HTTP=%d SNI=%s elapsed=%s", resp.StatusCode, resp.TLS.ServerName, time.Since(start))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("HTTP %d", resp.StatusCode)
			}
		})
	}
	if !tun {
		t.Log("TUN not present: physical path verified, automatic TUN selection not exercised")
		return
	}
	preserveMarketEgress(t)
	marketTUNPresent = func() bool { return tun }
	marketProxyURL, sharedProxyURL, marketEgressErr = nil, nil, nil
	marketAllowPhysicalFallback = false
	old := physicalMarketHTTPClient
	physicalMarketHTTPClient = resty.NewWithClient(&http.Client{Transport: tr})
	t.Cleanup(func() { physicalMarketHTTPClient = old })
	route := marketEgressTransport{next: marketTestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("automatic TUN request fell back to system route")
		return nil, nil
	})}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://push2.eastmoney.com/api/qt/clist/get?pn=1&pz=2&po=1&np=1&fltt=2&invt=2&fid=f3&fs=m:90+t:3&fields=f12,f14,f3", nil)
	req.Header.Set("Referer", "https://quote.eastmoney.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := route.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	t.Logf("automatic TUN selection HTTP=%d", resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("automatic TUN HTTP %d", resp.StatusCode)
	}
}
