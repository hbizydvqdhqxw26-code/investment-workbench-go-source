// Package egress 是行情在线源的唯一出口：按 market-egress.json 选代理、国内源在 TUN 下优先物理网卡、
// 东财与 TickFlow 按主机限速。market 默认经此出口取数，桌面与 CLI 只需在启动时调用 Configure。
package egress

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"

	"github.com/go-resty/resty/v2"
	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
)

// Transport 返回出口通道：所有经它的请求都走同一套代理选择、物理网卡回退与限速表。
func Transport() http.RoundTripper { return transportEntry{} }

type transportEntry struct{}

func (transportEntry) RoundTrip(req *http.Request) (*http.Response, error) {
	return pacedSharedTransport.RoundTrip(req)
}

// Base 返回出口底层的 *http.Transport（只按域名选代理，不含限速与物理网卡回退），供需要独立代理的客户端克隆。
func Base() *http.Transport {
	httpConfigMutex.RLock()
	defer httpConfigMutex.RUnlock()
	return sharedTransport
}

// SetSharedProxy 设置桌面“全局”代理；nil 表示直连。专用行情代理（market-egress.json）优先于它。
func SetSharedProxy(u *url.URL) {
	httpConfigMutex.Lock()
	defer httpConfigMutex.Unlock()
	sharedProxyURL = u
}

// SharedProxy 返回当前桌面全局代理（未设置为 nil）。
func SharedProxy() *url.URL {
	httpConfigMutex.RLock()
	defer httpConfigMutex.RUnlock()
	return sharedProxyURL
}

// ConfigError 返回 host 所在代理范围的配置错误；不在范围内或配置正常时为 nil。
func ConfigError(host string) error {
	httpConfigMutex.RLock()
	defer httpConfigMutex.RUnlock()
	if matchesProxyDomain(host, marketProxyDomains) {
		return marketEgressErr
	}
	return nil
}

// ProxyState reports effective rules without exposing the proxy address.
func ProxyState() (domains []string, configError error) {
	httpConfigMutex.RLock()
	defer httpConfigMutex.RUnlock()
	if marketProxyURL == nil && marketEgressErr == nil {
		return []string{}, nil
	}
	domains = marketProxyDomains
	if domains == nil {
		domains = defaultProxyDomains
	}
	report := make([]string, 0, len(domains))
	for _, domain := range domains {
		if domain = strings.ToLower(strings.TrimSpace(domain)); domain != "" {
			report = append(report, domain)
		}
	}
	return report, marketEgressErr
}

// UseTransport 把出口整体换成 rt 并返回还原函数。测试用来拦截桌面与 market 的请求；生产代码不调用。
func UseTransport(rt http.RoundTripper) (restore func()) {
	old := pacedSharedTransport
	pacedSharedTransport = rt
	return func() { pacedSharedTransport = old }
}

// Paced 用生产限速表包住 next。测试用来在假线路上验证限速；生产代码不调用。
func Paced(next http.RoundTripper) http.RoundTripper {
	return marketPacedTransport{next: next, pace: newMarketPaceTable()}
}

var defaultProxyDomains = []string{"push2.eastmoney.com", "push2delay.eastmoney.com", "push2his.eastmoney.com"}

func isEastmoneyPushHost(host string) bool {
	return slices.Contains(defaultProxyDomains, strings.ToLower(host))
}

func usesPhysicalMarketRoute(u *url.URL) bool {
	if u == nil || !isDomesticMarketHost(u.Hostname()) {
		return false
	}
	if !((u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")) ||
		(u.Scheme == "http" && (u.Port() == "" || u.Port() == "80"))) {
		return false
	}
	return physicalRouteAllowed(u.Hostname())
}

// PhysicalRouteFor 报告出口此刻会不会让 u 走物理网卡（本机有物理网卡客户端、国内源、未被代理、TUN 或显式开启）。
// 自带客户端的读取器据此把这类请求交给出口，免得在 Fake-IP TUN 下直连进 TUN。
func PhysicalRouteFor(u *url.URL) bool {
	return physicalMarketHTTPClient != nil && usesPhysicalMarketRoute(u)
}

// physicalRouteAllowed：配置正常、没有桌面全局代理，host 不归专用代理管，且检测到 TUN 或显式开启。
// 专用代理只管 proxy_domains（未配时为东财 push2）：为外媒配了代理，其余国内源照常走物理网卡。
// host 为空表示非 HTTP 的行情连接（通达信），不在任何代理域名里。
func physicalRouteAllowed(host string) bool {
	httpConfigMutex.RLock()
	proxied := marketProxyURL != nil && matchesProxyDomain(host, marketProxyDomains)
	allowed := marketEgressErr == nil && sharedProxyURL == nil && !proxied
	explicit := marketAllowPhysicalFallback
	httpConfigMutex.RUnlock()
	return allowed && (explicit || marketTUNPresent())
}

// Only reviewed domestic data/news domains belong here, never broad .cn/.com
// suffixes or overseas AI/API hosts. Match on a DNS label boundary.
func isDomesticMarketHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return matchesProxyDomain(host, []string{
		"eastmoney.com", "10jqka.com.cn", "cls.cn", "gtimg.cn",
		"sina.com.cn", "sinajs.cn", "sina.cn", "sse.com.cn", "szse.cn",
		"bse.cn", "cninfo.com.cn", "cffex.com.cn", "tickflow.org", "aicubes.cn",
		"finance.qq.com", "wallstreetcn.com", "awtmt.com",
		"xueqiu.com", "iwencai.com", "tdx.com.cn", "dfcfw.com", "1234567.com.cn",
		"csindex.com.cn", "cnindex.com.cn", "jiuyangongshe.com", "tushare.pro",
	})
}

// Inside the shared pacing gate, outside the ordinary wire transport. Replacing
// a client's transport in tests still replaces the entire network path.
type marketEgressTransport struct {
	next http.RoundTripper
}

func (t marketEgressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	httpConfigMutex.RLock()
	var configErr error
	if matchesProxyDomain(req.URL.Hostname(), marketProxyDomains) {
		configErr = marketEgressErr
	}
	httpConfigMutex.RUnlock()
	if configErr != nil {
		return nil, configErr
	}
	if physicalMarketHTTPClient == nil || !usesPhysicalMarketRoute(req.URL) {
		return t.next.RoundTrip(req)
	}
	// Reserve part of the caller's deadline for ordinary routing. The physical
	// budget covers DNS, TCP, TLS and headers. Once headers arrive, the body
	// retains the caller's full budget (e.g. exchange ZIP downloads).
	budget := marketDialTimeout
	if deadline, ok := req.Context().Deadline(); ok {
		if remaining := time.Until(deadline) * 2 / 3; remaining < budget {
			budget = remaining
		}
	}
	ctx, cancel := context.WithCancel(req.Context())
	timer := time.AfterFunc(budget, cancel)
	resp, err := physicalMarketHTTPClient.GetClient().Transport.RoundTrip(req.Clone(ctx))
	if !timer.Stop() {
		cancel()
	}
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		resp.Body = &marketRouteBody{ReadCloser: resp.Body, cancel: cancel}
		return resp, nil
	}
	cancel()
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if req.Context().Err() != nil {
		return nil, req.Context().Err()
	}
	// Never replay a potentially mutating/body-bearing request after a wire
	// failure. All shared public market JSON reads are bodyless GETs.
	if (req.Method != http.MethodGet && req.Method != http.MethodHead) || (req.Body != nil && req.Body != http.NoBody) {
		return nil, err
	}
	ordinary, ordinaryErr := t.next.RoundTrip(req)
	if ordinaryErr != nil {
		return ordinary, fmt.Errorf("物理网卡 %v；普通线路 %w", err, ordinaryErr)
	}
	return ordinary, nil
}

type marketRouteBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *marketRouteBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// Configure 读取 market-egress.json；桌面与 CLI 启动时、发出行情请求前各调用一次。
// 配置错误只拦截被代理的域名。
func Configure(path string) {
	httpConfigMutex.Lock()
	defer httpConfigMutex.Unlock()
	marketProxyURL, marketEgressErr = nil, nil
	marketProxyDomains = nil
	marketAllowPhysicalFallback = false
	if path == "" {
		return
	}
	defer func() {
		if marketEgressErr != nil {
			logger.SugaredLogger.Errorf("%v", marketEgressErr)
		}
	}()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if _, statErr := os.Lstat(path); os.IsNotExist(statErr) {
			return
		}
	}
	if err != nil {
		marketEgressErr = fmt.Errorf("market-egress.json 读取失败: %w", err)
		return
	}
	var config *struct {
		ProxyURL              json.RawMessage `json:"proxy_url"`
		ProxyDomains          []string        `json:"proxy_domains"`
		AllowPhysicalFallback bool            `json:"allow_physical_fallback"`
	}
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		marketEgressErr = fmt.Errorf("market-egress.json 配置错误: %w", err)
		return
	}
	if config == nil || decoder.Decode(new(any)) != io.EOF {
		marketEgressErr = fmt.Errorf("market-egress.json 必须是单个 JSON 对象")
		return
	}
	marketProxyDomains = config.ProxyDomains
	var proxy string
	if len(config.ProxyURL) != 0 {
		if bytes.Equal(bytes.TrimSpace(config.ProxyURL), []byte("null")) || json.Unmarshal(config.ProxyURL, &proxy) != nil {
			marketEgressErr = fmt.Errorf("market-egress.json proxy_url 必须是字符串")
			return
		}
	}
	if strings.TrimSpace(proxy) != "" {
		marketProxyURL, marketEgressErr = parseMarketProxyURL(strings.TrimSpace(proxy))
		if marketEgressErr != nil {
			return
		}
	}
	marketAllowPhysicalFallback = config.AllowPhysicalFallback
}

// UseConfig applies the standalone profile's routes and restores the caller's configuration.
func UseConfig(path string) func() {
	httpConfigMutex.Lock()
	shared, proxy, domains, configErr, physical := sharedProxyURL, marketProxyURL, marketProxyDomains, marketEgressErr, marketAllowPhysicalFallback
	sharedProxyURL = nil
	httpConfigMutex.Unlock()
	Configure(path)
	return func() {
		httpConfigMutex.Lock()
		defer httpConfigMutex.Unlock()
		sharedProxyURL, marketProxyURL, marketProxyDomains, marketEgressErr, marketAllowPhysicalFallback = shared, proxy, domains, configErr, physical
	}
}

func matchesProxyDomain(host string, domains []string) bool {
	if domains == nil {
		return isEastmoneyPushHost(host)
	}
	host = strings.ToLower(host)
	for _, domain := range domains {
		domain = strings.ToLower(strings.TrimSpace(domain))
		if domain != "" && (host == domain || strings.HasSuffix(host, "."+domain)) {
			return true
		}
	}
	return false
}

func parseMarketProxyURL(raw string) (*url.URL, error) {
	// Do not include raw URLs or url.Parse errors: they can contain passwords.
	invalid := fmt.Errorf("market-egress.json proxy_url 非法：需使用 socks5、socks5h、http 或 https 代理地址")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, invalid
	}
	switch u.Scheme {
	case "socks5h":
		// Go's SOCKS5 transport sends domain names to the proxy (remote DNS).
		u.Scheme = "socks5"
	case "socks5", "http", "https":
	default:
		return nil, invalid
	}
	if strings.ContainsAny(u.Hostname(), " /\\\t\r\n") || (strings.Contains(u.Hostname(), ":") && net.ParseIP(u.Hostname()) == nil) {
		return nil, invalid
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, invalid
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, invalid
	}
	return u, nil
}

const marketDialTimeout = 5 * time.Second
const marketDoHTimeout = 3 * time.Second
const marketKeepAlive = 30 * time.Second

const eastmoneyDispatchInterval = time.Second + time.Second/5

type marketPaceKey struct {
	host string
	path string
}

type marketPace struct {
	limiter *rate.Limiter
	gate    *semaphore.Weighted
}

type marketPaceTable map[marketPaceKey]*marketPace

func newMarketPaceTable() marketPaceTable {
	quotes := &marketPace{
		limiter: rate.NewLimiter(rate.Every(eastmoneyDispatchInterval), 1),
		gate:    semaphore.NewWeighted(1),
	}
	return marketPaceTable{
		{host: "push2.eastmoney.com"}:      quotes,
		{host: "push2delay.eastmoney.com"}: quotes,
		{host: "data.eastmoney.com", path: "/dataapi/bkzj/getbkzj"}: {
			limiter: rate.NewLimiter(rate.Every(eastmoneyDispatchInterval), 1),
		},
		{host: "push2ex.eastmoney.com"}: {
			limiter: rate.NewLimiter(rate.Every(eastmoneyDispatchInterval), 1),
			gate:    semaphore.NewWeighted(1),
		},
		{host: "api.tickflow.org"}: {
			limiter: rate.NewLimiter(rate.Every(2100*time.Millisecond), 2),
		},
		{host: "free-api.tickflow.org"}: {
			limiter: rate.NewLimiter(rate.Every(1050*time.Millisecond), 3),
		},
	}
}

// ErrPaceWait 标记“排队等限速时调用方放弃”，重试逻辑据此不再重试。
var ErrPaceWait = errors.New("market pace wait")

type marketPacedTransport struct {
	next http.RoundTripper
	pace marketPaceTable
}

func (t marketPacedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.ToLower(req.URL.Hostname())
	pace := t.pace[marketPaceKey{host: host, path: req.URL.Path}]
	if pace == nil {
		pace = t.pace[marketPaceKey{host: host}]
	}
	if pace == nil {
		return t.next.RoundTrip(req)
	}

	// Acquire the in-flight slot before consuming a token so queued requests
	// preserve the dispatch interval after a response body finishes.
	ctx := req.Context()
	gate := pace.gate
	if gate != nil {
		if err := gate.Acquire(ctx, 1); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrPaceWait, err)
		}
	}
	keepSlot := false
	defer func() {
		if gate != nil && !keepSlot {
			gate.Release(1)
		}
	}()
	if err := pace.limiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPaceWait, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp, err := t.next.RoundTrip(req)
	if gate != nil && err == nil && resp != nil && resp.Body != nil && resp.Body != http.NoBody {
		// RoundTrip returns at the headers. Hold the slot through the body read.
		resp.Body = &pacedResponseBody{ReadCloser: resp.Body, gate: gate}
		keepSlot = true
	}
	return resp, err
}

type pacedResponseBody struct {
	io.ReadCloser
	gate *semaphore.Weighted
	once sync.Once
}

func (b *pacedResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.release()
	}
	return n, err
}

func (b *pacedResponseBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}

func (b *pacedResponseBody) release() {
	b.once.Do(func() { b.gate.Release(1) })
}

// 代理策略：
//   - 专用代理及配置错误只作用于匹配的域名；其余域名沿用桌面 global 模式的全局代理。
//   - 不归专用代理管、也没有全局代理的国内数据源，在 TUN 环境（或显式开启）优先使用物理网卡。
var (
	httpConfigMutex             sync.RWMutex
	sharedProxyURL              *url.URL
	marketProxyURL              *url.URL
	marketProxyDomains          []string
	marketEgressErr             error
	marketAllowPhysicalFallback bool
	marketTUNPresent            = detectWindowsTUNPresent

	sharedTransport                            = newSharedTransport()
	pacedSharedTransport     http.RoundTripper = marketPacedTransport{next: marketEgressTransport{next: sharedTransport}, pace: newMarketPaceTable()}
	physicalMarketHTTPClient                   = newPhysicalMarketClient(sharedTransport)
)

func newSharedTransport() *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   marketDialTimeout,
			KeepAlive: marketKeepAlive,
		}).DialContext,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   4,
		MaxConnsPerHost:       10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   marketDialTimeout,
		ResponseHeaderTimeout: 12 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
		Proxy: func(req *http.Request) (*url.URL, error) {
			httpConfigMutex.RLock()
			defer httpConfigMutex.RUnlock()
			if matchesProxyDomain(req.URL.Hostname(), marketProxyDomains) {
				if marketEgressErr != nil {
					return nil, marketEgressErr
				}
				if marketProxyURL != nil {
					return marketProxyURL, nil
				}
			}
			return sharedProxyURL, nil
		},
	}
}

func newPhysicalMarketClient(shared *http.Transport) *resty.Client {
	if tr := newPhysicalMarketTransport(shared); tr != nil {
		return resty.NewWithClient(&http.Client{Transport: tr}).SetRedirectPolicy(resty.NoRedirectPolicy())
	}
	return nil
}
