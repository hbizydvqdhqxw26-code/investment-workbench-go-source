package data

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"

	"github.com/go-resty/resty/v2"
)

// 桌面自有的 HTTP 客户端。行情出口（代理选择、物理网卡回退、限速）在 market/egress；
// 这里只放桌面设置驱动的部分：全局代理、爬虫超时、海外与 AI 探测客户端。

const sharedHTTPDefaultTimeout = 300 * time.Second

var (
	sharedHTTPClient = &http.Client{Transport: egress.Transport(), Timeout: sharedHTTPDefaultTimeout}
	SharedHTTPClient = resty.NewWithClient(sharedHTTPClient).SetRetryCount(0)
	aiProbeTransport = newAIProbeTransport()
)

// AI 配置探测复用出口底层连接参数，但只走桌面全局代理，不受行情专用代理影响。
func newAIProbeTransport() *http.Transport {
	tr := egress.Base().Clone()
	tr.ResponseHeaderTimeout = 120 * time.Second
	tr.Proxy = func(*http.Request) (*url.URL, error) { return egress.SharedProxy(), nil }
	return tr
}

func UpdateHTTPClientTimeout(timeout time.Duration) {
	sharedHTTPClient.Timeout = timeout
	SharedHTTPClient.SetTimeout(timeout)
}

// NewSharedRequest 返回一个独立超时、复用共享连接池（sharedTransport）的并发安全请求，
// 避免多协程并发调用 SharedHTTPClient.SetTimeout / SetBaseURL 导致数据竞态。
func NewSharedRequest(timeout time.Duration) *resty.Request {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return resty.NewWithClient(&http.Client{
		Transport: egress.Transport(),
		Timeout:   timeout,
	}).SetRetryCount(0).R()
}

func parseProxyURL(proxyURL string) *url.URL {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil
	}
	return u
}

// GlobalProxyURL 返回全局「国外站点」代理地址；未启用或为空时返回空串（表示直连）。
// 仅海外场景（AI 请求、图床、GitHub 下载、海外新闻源等）应使用该值构建代理客户端。
func GlobalProxyURL() string {
	cfg := GetSettingConfig()
	if cfg == nil || cfg.Settings == nil || !cfg.HttpProxyEnabled {
		return ""
	}
	return strings.TrimSpace(cfg.HttpProxy)
}

func ConfigureFromSettings(config *SettingConfig) {
	if config == nil {
		return
	}

	// 全局 HttpProxy 作用范围（HttpProxyMode）：
	//   - overseas（默认）：海外场景通过 GlobalProxyURL() 显式配置代理。
	//   - global：HttpProxy 也作为国内未配置专用代理时的候选线路。
	var shared *url.URL
	if proxyURL := GlobalProxyURL(); proxyURL != "" && config.HttpProxyMode == "global" {
		shared = parseProxyURL(proxyURL)
	}
	egress.SetSharedProxy(shared)

	if config.CrawlTimeOut > 0 {
		UpdateHTTPClientTimeout(time.Duration(config.CrawlTimeOut) * time.Second)
	} else {
		UpdateHTTPClientTimeout(sharedHTTPDefaultTimeout)
	}
}

// CreateHTTPClientWithTimeout 为 AI 配置探测复用独立于行情出口的连接池。
func CreateHTTPClientWithTimeout(timeout time.Duration) *resty.Client {
	httpClient := &http.Client{
		Transport: aiProbeTransport,
		Timeout:   timeout,
	}

	return resty.NewWithClient(httpClient).
		SetTimeout(timeout).
		SetRetryCount(0)
}

// CreateProxiedHTTPClient 创建带可选代理的独立 HTTP 客户端。
// transport 克隆自共享 sharedTransport（保留连接池等参数），代理只作用于本 client，
// 不会修改全局共享客户端。proxyURL 为空时不启用代理。
func CreateProxiedHTTPClient(timeout time.Duration, proxyURL string) *resty.Client {
	tr := egress.Base().Clone()
	tr.Proxy = nil
	if proxyURL != "" {
		if pu := parseProxyURL(proxyURL); pu != nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	httpClient := &http.Client{Transport: tr, Timeout: timeout}
	return resty.NewWithClient(httpClient).
		SetTimeout(timeout).
		SetRetryCount(0)
}
