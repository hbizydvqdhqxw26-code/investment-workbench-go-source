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
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	marketDNSMaxBody    = 64 * 1024
	marketDNSMaxHosts   = 256
	marketDNSMaxAnswers = 32
	marketDNSMinTTL     = time.Minute
	marketDNSMaxTTL     = 5 * marketDNSMinTTL
)

type marketDialFunc func(context.Context, string, string) (net.Conn, error)
type marketDoHEndpoint struct{ ip, host, path string }

var marketDoHEndpoints = []marketDoHEndpoint{
	{"223.5.5.5", "dns.alidns.com", "/resolve"},
	{"223.6.6.6", "dns.alidns.com", "/resolve"},
}

type physicalDNSEntry struct {
	ips   []string
	until time.Time
}

type physicalDNSResolver struct {
	mu       sync.Mutex
	cache    map[string]physicalDNSEntry
	now      func() time.Time
	exchange func(context.Context, marketDialFunc, marketDoHEndpoint, string) ([]byte, error)
}

func newPhysicalDNSResolver() *physicalDNSResolver {
	return &physicalDNSResolver{cache: make(map[string]physicalDNSEntry), now: time.Now, exchange: exchangePhysicalDNS}
}

func isMarketFakeIP(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func publicMarketIPv4(host string) net.IP {
	ip := net.ParseIP(host).To4()
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || isMarketFakeIP(ip) ||
		ip[0] == 0 || ip[0] >= 240 ||
		(ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127) ||
		(ip[0] == 192 && ip[1] == 0 && (ip[2] == 0 || ip[2] == 2)) ||
		(ip[0] == 198 && ip[1] == 51 && ip[2] == 100) ||
		(ip[0] == 203 && ip[1] == 0 && ip[2] == 113) {
		return nil
	}
	return ip
}

func (r *physicalDNSResolver) lookup(ctx context.Context, host string, dial marketDialFunc) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ip := publicMarketIPv4(host); ip != nil {
		return []string{ip.String()}, nil
	}
	if net.ParseIP(host) != nil {
		return nil, fmt.Errorf("物理出口拒绝非公网 IPv4")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if len(host) == 0 || len(host) > 253 {
		return nil, fmt.Errorf("DoH 域名长度非法")
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return nil, fmt.Errorf("DoH 域名标签非法")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return nil, fmt.Errorf("DoH 域名字符非法")
			}
		}
	}
	r.mu.Lock()
	entry, ok := r.cache[host]
	r.mu.Unlock()
	if ok && r.now().Before(entry.until) {
		return slices.Clone(entry.ips), nil
	}
	var failures []error
	for _, endpoint := range marketDoHEndpoints {
		attempt, cancel := context.WithTimeout(ctx, marketDoHTimeout)
		raw, err := r.exchange(attempt, dial, endpoint, host)
		cancel()
		var ips []string
		var ttl time.Duration
		if err == nil {
			ips, ttl, err = parsePhysicalDNS(raw)
		}
		if err == nil {
			r.mu.Lock()
			// Expiry cleanup plus a hard cap bounds memory even for arbitrary callers.
			now := r.now()
			for key, value := range r.cache {
				if !now.Before(value.until) {
					delete(r.cache, key)
				}
			}
			if len(r.cache) >= marketDNSMaxHosts {
				for key := range r.cache {
					delete(r.cache, key)
					break
				}
			}
			r.cache[host] = physicalDNSEntry{ips: slices.Clone(ips), until: now.Add(ttl)}
			r.mu.Unlock()
			return ips, nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", endpoint.ip, err))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, fmt.Errorf("物理网卡 DoH 解析失败: %w", errors.Join(failures...))
}

func parsePhysicalDNS(raw []byte) ([]string, time.Duration, error) {
	if len(raw) > marketDNSMaxBody {
		return nil, 0, fmt.Errorf("DoH 响应超过 64KB")
	}
	var answer struct {
		Status *int
		TC     bool
		Answer []struct {
			Type int
			TTL  uint32
			Data string
		}
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, 0, fmt.Errorf("DoH JSON: %w", err)
	}
	if answer.Status == nil || *answer.Status != 0 || answer.TC {
		return nil, 0, fmt.Errorf("DoH 响应状态错误或已截断")
	}
	ips := make([]string, 0)
	ttl := marketDNSMaxTTL
	for _, record := range answer.Answer {
		if record.Type == 5 {
			if recordTTL := time.Duration(record.TTL) * time.Second; recordTTL < ttl {
				ttl = recordTTL
			}
		}
		if record.Type != 1 {
			continue
		}
		if ip := publicMarketIPv4(record.Data); ip != nil {
			if recordTTL := time.Duration(record.TTL) * time.Second; recordTTL < ttl {
				ttl = recordTTL
			}
			if !slices.Contains(ips, ip.String()) && len(ips) < marketDNSMaxAnswers {
				ips = append(ips, ip.String())
			}
		}
	}
	if len(ips) == 0 {
		return nil, 0, fmt.Errorf("DoH 未返回可用公网 A 记录")
	}
	return ips, max(marketDNSMinTTL, ttl), nil
}

func exchangePhysicalDNS(ctx context.Context, dial marketDialFunc, endpoint marketDoHEndpoint, host string) ([]byte, error) {
	conn, err := dial(ctx, "tcp4", net.JoinHostPort(endpoint.ip, "443"))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	secure := tls.Client(conn, &tls.Config{ServerName: endpoint.host, MinVersion: tls.VersionTLS12})
	if err := secure.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "https", Host: endpoint.host, Path: endpoint.path, RawQuery: url.Values{"name": {host}, "type": {"A"}}.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	req.Header.Set("Accept", "application/dns-json")
	if err := req.Write(secure); err != nil {
		return nil, err
	}
	return readPhysicalDNSResponse(secure, req)
}

func readPhysicalDNSResponse(reader io.Reader, req *http.Request) ([]byte, error) {
	// Bound headers and chunk framing too, not just the decoded body.
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(reader, marketDNSMaxBody+16*1024)), req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > marketDNSMaxBody {
		return nil, fmt.Errorf("DoH HTTP %d 或响应过大", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, marketDNSMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > marketDNSMaxBody {
		return nil, fmt.Errorf("DoH 响应超过 64KB")
	}
	return raw, nil
}

func dialPhysicalMarket(ctx context.Context, addr string, dial marketDialFunc, dns *physicalDNSResolver) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := dns.lookup(ctx, host, dial)
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, ip := range ips {
		conn, err := dial(ctx, "tcp4", net.JoinHostPort(ip, port))
		if err == nil {
			return conn, nil
		}
		failures = append(failures, err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.Join(failures...)
}
