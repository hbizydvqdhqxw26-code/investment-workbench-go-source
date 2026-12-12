package egress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const physicalDNSAnswer = `{"Status":0,"Answer":[{"type":1,"TTL":120,"data":"223.5.5.5"}]}`

func TestPhysicalDNSParseAndPublicAddresses(t *testing.T) {
	for _, host := range []string{"198.18.0.1", "198.19.255.254", "127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.0.1", "0.0.0.0", "0.1.2.3", "169.254.1.1", "100.64.0.1", "192.0.2.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "255.255.255.255", "240.0.0.1", "::1", "2001:db8::1", "garbage"} {
		if ip := publicMarketIPv4(host); ip != nil {
			t.Errorf("accepted %s", host)
		}
		raw := fmt.Sprintf(`{"Status":0,"Answer":[{"type":1,"TTL":120,"data":%q}]}`, host)
		if _, _, err := parsePhysicalDNS([]byte(raw)); err == nil {
			t.Errorf("accepted DNS answer %s", host)
		}
	}
	for _, host := range []string{"223.5.5.5", "1.12.12.12", "198.17.255.1", "198.20.0.1"} {
		if publicMarketIPv4(host) == nil {
			t.Errorf("rejected public IPv4 %s", host)
		}
	}
	for _, tc := range []struct {
		ttl  int
		want time.Duration
	}{{0, time.Minute}, {30, time.Minute}, {120, 2 * time.Minute}, {3600, 5 * time.Minute}} {
		raw := fmt.Sprintf(`{"Status":0,"Answer":[{"type":5,"TTL":%d,"data":"cdn.example"},{"type":1,"TTL":7200,"data":"198.18.1.1"},{"type":1,"TTL":%d,"data":"223.5.5.5"},{"type":1,"TTL":%d,"data":"223.5.5.5"},{"type":28,"TTL":1,"data":"::1"}]}`, tc.ttl, tc.ttl, tc.ttl)
		ips, ttl, err := parsePhysicalDNS([]byte(raw))
		if err != nil || ttl != tc.want || !reflect.DeepEqual(ips, []string{"223.5.5.5"}) {
			t.Fatalf("ips=%v ttl=%v err=%v", ips, ttl, err)
		}
	}
	for _, raw := range []string{`{`, `{}`, `{"Status":3}`, `{"Status":0,"TC":true}`, `{"Status":0,"Answer":[]}`, physicalDNSAnswer + `{}`, strings.Repeat(" ", marketDNSMaxBody+1)} {
		if _, _, err := parsePhysicalDNS([]byte(raw)); err == nil {
			t.Error("accepted invalid/empty/oversize DNS response")
		}
	}
}

func TestPhysicalDNSCacheTTLBackupAndBounds(t *testing.T) {
	r := newPhysicalDNSResolver()
	now := time.Unix(1000, 0)
	r.now = func() time.Time { return now }
	var endpoints []string
	r.exchange = func(_ context.Context, _ marketDialFunc, e marketDoHEndpoint, host string) ([]byte, error) {
		endpoints = append(endpoints, e.ip)
		if e.ip == marketDoHEndpoints[0].ip {
			return nil, errors.New("primary DoH unavailable")
		}
		return []byte(physicalDNSAnswer), nil
	}
	ips, err := r.lookup(t.Context(), "PUSH2.EASTMONEY.COM.", nil)
	if err != nil || len(ips) != 1 || !reflect.DeepEqual(endpoints, []string{"223.5.5.5", "223.6.6.6"}) {
		t.Fatalf("ips=%v attempts=%v err=%v", ips, endpoints, err)
	}
	ips[0] = "198.18.1.1" // Callers must not mutate cached DNS results.
	now = now.Add(119 * time.Second)
	ips, err = r.lookup(t.Context(), "push2.eastmoney.com", nil)
	if err != nil || ips[0] != "223.5.5.5" || len(endpoints) != 2 {
		t.Fatalf("cache miss/mutation: ips=%v calls=%v err=%v", ips, endpoints, err)
	}
	now = now.Add(time.Second)
	if _, err = r.lookup(t.Context(), "push2.eastmoney.com", nil); err != nil || len(endpoints) != 4 {
		t.Fatalf("expiry: calls=%v err=%v", endpoints, err)
	}
	for i := 0; i < marketDNSMaxHosts+20; i++ {
		if _, err := r.lookup(t.Context(), fmt.Sprintf("h%d.eastmoney.com", i), nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.cache) > marketDNSMaxHosts {
		t.Fatalf("cache grew to %d", len(r.cache))
	}
	before := len(endpoints)
	for _, host := range []string{"", strings.Repeat("x", 254), "a..com", "-a.com", "a-.com", "bad/name", "a\r\nb.com", "198.18.0.1", "127.0.0.1", "::1"} {
		if _, err := r.lookup(t.Context(), host, nil); err == nil {
			t.Errorf("accepted %q", host)
		}
	}
	if _, err := r.lookup(t.Context(), "1.12.12.12", nil); err != nil {
		t.Fatal(err)
	}
	if len(endpoints) != before {
		t.Fatal("invalid host or literal IP used DoH")
	}
}

func TestPhysicalDNSConcurrentCacheAndFailureNotCached(t *testing.T) {
	r := newPhysicalDNSResolver()
	var calls atomic.Int32
	r.exchange = func(context.Context, marketDialFunc, marketDoHEndpoint, string) ([]byte, error) {
		calls.Add(1)
		return []byte(physicalDNSAnswer), nil
	}
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			for range 10 {
				ips, err := r.lookup(t.Context(), "push2.eastmoney.com", nil)
				if err != nil || len(ips) != 1 {
					t.Errorf("lookup=%v err=%v", ips, err)
				}
			}
		})
	}
	group.Wait()
	before := calls.Load()
	for range 10 {
		if _, err := r.lookup(t.Context(), "push2.eastmoney.com", nil); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != before {
		t.Fatal("warm concurrent cache called upstream")
	}
	r.exchange = func(context.Context, marketDialFunc, marketDoHEndpoint, string) ([]byte, error) {
		calls.Add(1)
		return []byte(`{"Status":0,"Answer":[{"type":1,"TTL":60,"data":"198.18.1.1"}]}`), nil
	}
	for range 2 {
		if _, err := r.lookup(t.Context(), "other.eastmoney.com", nil); err == nil {
			t.Fatal("accepted fake-IP-only response")
		}
	}
	if calls.Load() != before+4 {
		t.Fatal("failure was cached or backup skipped")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.lookup(ctx, "push2.eastmoney.com", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation=%v", err)
	}
}

func TestPhysicalDNSHTTPBounds(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://dns.alidns.com/resolve", nil)
	for _, tc := range []struct {
		name, wire string
		good       bool
	}{
		{"ok", "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}", true},
		{"chunked", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\n\r\n", true},
		{"status", "HTTP/1.1 503 Error\r\nContent-Length: 0\r\n\r\n", false},
		{"redirect", "HTTP/1.1 302 Found\r\nLocation: https://evil.example/\r\nContent-Length: 0\r\n\r\n", false},
		{"oversize length", fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", marketDNSMaxBody+1), false},
		{"oversize streaming", "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n" + strings.Repeat("x", marketDNSMaxBody+1), false},
		{"oversize headers", "HTTP/1.1 200 OK\r\nX-Big: " + strings.Repeat("x", marketDNSMaxBody*2) + "\r\n\r\n", false},
		{"truncated", "HTTP/1.1 200 OK\r\nContent-Length: 10\r\n\r\n{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := readPhysicalDNSResponse(strings.NewReader(tc.wire), req)
			if (err == nil) != tc.good || (tc.good && string(raw) != "{}") {
				t.Fatalf("raw len=%d err=%v", len(raw), err)
			}
		})
	}
}

func TestPhysicalDNSTLSVerifiesCertificateAndSNI(t *testing.T) {
	sni := make(chan string, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("untrusted server reached HTTP") }))
	server.TLS = &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) { sni <- hello.ServerName; return nil, nil }}
	server.StartTLS()
	defer server.Close()
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "223.5.5.5:443" || network != "tcp4" {
			t.Errorf("unexpected DoH dial %s/%s", network, addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := exchangePhysicalDNS(ctx, dial, marketDoHEndpoints[0], "push2.eastmoney.com")
	gotSNI := <-sni
	if err == nil || !strings.Contains(err.Error(), "certificate") || gotSNI != "dns.alidns.com" {
		t.Fatalf("SNI=%q err=%v", gotSNI, err)
	}
}

func TestPhysicalMarketDialUsesResolvedIPsAndOriginalHost(t *testing.T) {
	r := newPhysicalDNSResolver()
	r.exchange = func(context.Context, marketDialFunc, marketDoHEndpoint, string) ([]byte, error) {
		return []byte(`{"Status":0,"Answer":[{"type":1,"TTL":60,"data":"223.5.5.5"},{"type":1,"TTL":60,"data":"223.6.6.6"}]}`), nil
	}
	var targets []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host != "push2.eastmoney.com" {
			t.Errorf("Host=%s", req.Host)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		targets = append(targets, addr)
		if addr == "223.5.5.5:80" {
			return nil, errors.New("first A unreachable")
		}
		if addr != "223.6.6.6:80" {
			t.Fatalf("unexpected target %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	tr := sharedTransport.Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, _ string, addr string) (net.Conn, error) {
		return dialPhysicalMarket(ctx, addr, dial, r)
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: time.Second}
	resp, err := client.Get("http://push2.eastmoney.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !reflect.DeepEqual(targets, []string{"223.5.5.5:80", "223.6.6.6:80"}) {
		t.Fatalf("targets=%v", targets)
	}
}

func TestPhysicalDNSAttemptTimeoutFallsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newPhysicalDNSResolver()
		calls := 0
		r.exchange = func(ctx context.Context, _ marketDialFunc, e marketDoHEndpoint, _ string) ([]byte, error) {
			calls++
			if e.ip == marketDoHEndpoints[0].ip {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []byte(physicalDNSAnswer), nil
		}
		start := time.Now()
		if _, err := r.lookup(t.Context(), "push2.eastmoney.com", nil); err != nil || calls != 2 || time.Since(start) != marketDoHTimeout {
			t.Fatalf("calls=%d elapsed=%v err=%v", calls, time.Since(start), err)
		}
		calls = 0
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := r.lookup(ctx, "push2ex.eastmoney.com", nil); !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
			t.Fatalf("caller deadline: calls=%d err=%v", calls, err)
		}
	})
}

func TestPhysicalMarketDialPreservesTLSIdentity(t *testing.T) {
	var host string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Host != host || req.TLS.ServerName != host {
			t.Errorf("Host=%s SNI=%s want=%s", req.Host, req.TLS.ServerName, host)
		}
		_, _ = io.WriteString(w, "verified")
	}))
	defer server.Close()
	cert, err := x509.ParseCertificate(server.TLS.Certificates[0].Certificate[0])
	if err != nil || len(cert.DNSNames) == 0 {
		t.Fatalf("fixture certificate: %v", err)
	}
	host = cert.DNSNames[0]
	r := newPhysicalDNSResolver()
	r.exchange = func(_ context.Context, _ marketDialFunc, _ marketDoHEndpoint, name string) ([]byte, error) {
		if name != host {
			t.Errorf("DNS name=%s", name)
		}
		return []byte(physicalDNSAnswer), nil
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "223.5.5.5:443" {
			t.Errorf("target=%s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	tr := sharedTransport.Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	tr.TLSClientConfig.RootCAs.AddCert(cert)
	tr.DialContext = func(ctx context.Context, _ string, addr string) (net.Conn, error) {
		return dialPhysicalMarket(ctx, addr, dial, r)
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: time.Second}
	resp, err := client.Get("https://" + host + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if len(resp.TLS.VerifiedChains) == 0 || resp.TLS.ServerName != host {
		t.Fatal("target certificate identity was not verified")
	}
}
