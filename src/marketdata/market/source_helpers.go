package market

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/tdx"

	"github.com/go-resty/resty/v2"
	"github.com/tidwall/gjson"
)

const marketRequestTimeout = 6 * time.Second

// DefaultJSONAttemptTimeout caps one upstream JSON HTTP attempt inside a longer dataset budget
// so a stalled TCP/TUN connection fails fast and retries within the provider timeout (8s).
const DefaultJSONAttemptTimeout = marketRequestTimeout + marketRequestTimeout/3
const omBatchMax = 400
const omRef = "https://quote.eastmoney.com/"
const omUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"

var Trends2HostIndex atomic.Int32

// marketSourceClient 供直连读取器使用：东财主机经行情出口（代理、物理网卡回退、限速）；
// 其余主机直连，但出口判定该走物理网卡的国内源（开着 TUN 时）也交给出口，否则 Fake-IP 下直连会进 TUN。
var marketSourceClient = resty.NewWithClient(&http.Client{Transport: eastmoneyTransport{eastmoney: egress.Transport(), physical: egress.PhysicalRouteFor, direct: &http.Transport{
	DialContext:           (&net.Dialer{Timeout: DefaultJSONAttemptTimeout, KeepAlive: DefaultJSONAttemptTimeout * 4}).DialContext,
	TLSHandshakeTimeout:   DefaultJSONAttemptTimeout,
	ResponseHeaderTimeout: DefaultJSONAttemptTimeout + DefaultJSONAttemptTimeout/2,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          20,
	MaxIdleConnsPerHost:   4,
	MaxConnsPerHost:       10,
	IdleConnTimeout:       60 * time.Second,
}}})

// egressJSONClient 是在线源 JSON 的默认通道：所有主机都经行情出口。
var egressJSONClient = resty.NewWithClient(&http.Client{Transport: egress.Transport()})

type eastmoneyTransport struct {
	eastmoney http.RoundTripper
	physical  func(*url.URL) bool
	direct    http.RoundTripper
}

func IsEastmoneyHost(host string) bool {
	host = strings.ToLower(host)
	return host == "eastmoney.com" || strings.HasSuffix(host, ".eastmoney.com")
}

func (tr eastmoneyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if useMarketEgress, _ := req.Context().Value(securityQuoteEgressKey{}).(bool); useMarketEgress || IsEastmoneyHost(req.URL.Hostname()) || (tr.physical != nil && tr.physical(req.URL)) {
		return tr.eastmoney.RoundTrip(req)
	}
	return tr.direct.RoundTrip(req)
}

// MarketSourceClient exposes the configured market channel to shared readers.
func MarketSourceClient() *resty.Client { return marketSourceClient }

// sourceJSONGet 默认经行情出口读取：被代理的域名配置有误时直接失败（不重试、不改走别的线路），
// 排队等限速时调用方放弃也不重试。
var sourceJSONGet = func(ctx context.Context, endpoint, referer string) ([]byte, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if err := egress.ConfigError(u.Hostname()); err != nil {
		return nil, err
	}
	return ReadMarketJSONWithRetry(ctx, egressJSONClient, u, referer, DefaultJSONAttemptTimeout, egress.ErrPaceWait)
}

// UseSourceGetter 替换在线源 JSON 出口并返回还原函数。
// 测试可同时替换本包两个客户端（直连读取器与默认 JSON 读取器）的 HTTP 传输。生产代码不调用。
func UseSourceGetter(get JSONGetter, transports ...http.RoundTripper) (restore func()) {
	old := sourceJSONGet
	sourceJSONGet = get
	if len(transports) == 0 {
		return func() { sourceJSONGet = old }
	}
	oldMarketTransport, oldEgressTransport := marketSourceClient.GetClient().Transport, egressJSONClient.GetClient().Transport
	marketSourceClient.SetTransport(transports[0])
	egressJSONClient.SetTransport(transports[0])
	return func() {
		sourceJSONGet = old
		marketSourceClient.SetTransport(oldMarketTransport)
		egressJSONClient.SetTransport(oldEgressTransport)
	}
}

// UseSourceTransport 只替换本包两个客户端（直连读取器与默认 JSON 读取器）的 HTTP 传输，保留真实的读取逻辑（重试、出口配置检查），
// 返回还原函数。整条 CLI 的录制回放测试用；生产代码不调用。
func UseSourceTransport(rt http.RoundTripper) (restore func()) {
	oldMarketTransport, oldEgressTransport := marketSourceClient.GetClient().Transport, egressJSONClient.GetClient().Transport
	marketSourceClient.SetTransport(rt)
	egressJSONClient.SetTransport(rt)
	return func() {
		marketSourceClient.SetTransport(oldMarketTransport)
		egressJSONClient.SetTransport(oldEgressTransport)
	}
}

func marketJSONGet(ctx context.Context, endpoint, referer string) ([]byte, error) {
	return sourceJSONGet(ctx, endpoint, referer)
}

// SourceJSONGet 供 resolve 体系的 Provider 与桌面读取器使用：与本包同一条行情出口。
func SourceJSONGet(ctx context.Context, endpoint, referer string) ([]byte, error) {
	return sourceJSONGet(ctx, endpoint, referer)
}

// SourceBytesGet 供 resolve 体系的 Provider 下载官方二进制文件（如中证 .xls / 国证 .xlsx 成分表），
// 复用共享连接池并由调用方 ctx 与单次子超时控制重试。
func SourceBytesGet(ctx context.Context, endpoint, referer string) ([]byte, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	return withAttemptRetry(ctx, DefaultJSONAttemptTimeout*2, nil, func(attemptCtx context.Context) ([]byte, error) {
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", omUA)
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		req.Header.Set("Accept", "*/*")
		// Use the configured transport and redirect policy. The attempt/dataset owns the deadline.
		client := *marketSourceClient.GetClient()
		client.Timeout = 0
		resp, err := client.Do(req)
		if err != nil {
			if urlErr, ok := err.(*url.Error); ok {
				err = urlErr.Err
			}
			return nil, fmt.Errorf("%s: %w", u.Host+u.EscapedPath(), err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("%s: HTTP %d", u.Host+u.EscapedPath(), resp.StatusCode)
		}
		const maxBytes = 16 << 20
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(body) == 0 {
			return nil, fmt.Errorf("%s: 响应为空", u.Host+u.EscapedPath())
		}
		if len(body) > maxBytes {
			return nil, fmt.Errorf("%s: 响应超过大小上限", u.Host+u.EscapedPath())
		}
		return body, nil
	})
}

func QuoteNumber(v gjson.Result) *float64 {
	f, ok := contract.Num(v.Value())
	if !ok {
		return nil
	}
	return &f
}

const (
	EastmoneyFieldPE       = "f9" // 成分股动态 PE 契约。
	EastmoneyFieldPETTM    = "f115"
	EastmoneyFieldPEStatic = "f114"
	EastmoneyFieldPB       = "f23"
	EastmoneyMetricFields  = EastmoneyFieldPE + "," + EastmoneyFieldPB
)

func EastmoneyMetricPair[T any](read func(field string) T) (pe, pb T) {
	return read(EastmoneyFieldPE), read(EastmoneyFieldPB)
}

// 在线证券名单的两个来源（datasets/universe 按来源调用 FetchUniverseFrom）。
const (
	UniverseSourceFuyao = "fuyao-snapshot" // 需要扶摇 Key
	UniverseSourceTDX   = "tdx-codelist"
)

var universeSources = map[string]func(context.Context) ([]UniverseSecurity, error){
	UniverseSourceFuyao: fetchFuyaoUniverse,
	UniverseSourceTDX:   fetchTDXUniverse,
}

// fetchFuyaoUniverse 扶摇 HTTPS 全市场名单（约 1 秒取全沪深京，规避代理环境下通达信 TCP 7709 超时）；需要扶摇 Key。
func fetchFuyaoUniverse(ctx context.Context) ([]UniverseSecurity, error) {
	snapshot, err := FetchFuyaoSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]UniverseSecurity, 0, len(snapshot.Rows))
	for _, r := range snapshot.Rows {
		if len(r.Code) == 8 {
			list = append(list, UniverseSecurity{Code: r.Code[2:], Name: r.Name, Market: r.Code[:2]})
		}
	}
	return list, nil
}

// fetchTDXUniverse 通达信代码表（TCP 7709，新开一条连接，用完断开）；缺任一市场就整份作废。
func fetchTDXUniverse(context.Context) ([]UniverseSecurity, error) {
	rows, err := tdx.FetchStockLists()
	if len(rows) == 0 {
		return nil, fmt.Errorf("通达信未返回股票列表（行情主站不可达）: %v", err)
	}
	if err != nil {
		return nil, fmt.Errorf("通达信代码表不全: %w", err)
	}
	list := make([]UniverseSecurity, 0, len(rows))
	for _, row := range rows {
		list = append(list, UniverseSecurity{Code: row.Code, Name: row.Name, Market: row.Market})
	}
	return list, nil
}

// FetchUniverseFrom 用 source 取在线证券名单并校验（沪深京齐全、不少于 4000 只）；ctx 到期就放弃等待。
func FetchUniverseFrom(ctx context.Context, source string) ([]UniverseSecurity, error) {
	fetch := universeSources[source]
	if fetch == nil {
		return nil, fmt.Errorf("未配置在线证券名单来源 %s", source)
	}
	type result struct {
		list []UniverseSecurity
		err  error
	}
	ch := make(chan result, 1)
	go func() { list, err := fetch(ctx); ch <- result{list, err} }()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		rows, err := buildMarketUniverse(r.list, source)
		if err != nil {
			return nil, err
		}
		list := make([]UniverseSecurity, 0, len(rows))
		for _, row := range rows {
			list = append(list, UniverseSecurity{Code: row.code, Name: row.name, Market: strings.ToUpper(row.market)})
		}
		return list, nil
	}
}

// ShareCapital 某交易日一只证券的流通股本与总股本（股）。
type ShareCapital struct {
	Float, Total float64
}
