package egress

import (
	"crypto/tls"
	"net/http"
	"sync"
)

var (
	tls12Transport *http.Transport
	tls12Once      sync.Once
)

// TLS12Transport 返回兼容仅支持 TLS 1.2 的站点（如国家航天局 cnsa.gov.cn）的共享连接池：
// 克隆自 Base()，强制 TLS 1.2 与 HTTP/1.1，自动跟随全局与专用代理更新。
func TLS12Transport() *http.Transport {
	tls12Once.Do(func() {
		tr := Base().Clone()
		tr.MaxIdleConns = 4
		tr.ResponseHeaderTimeout = marketDialTimeout * 10
		tr.ForceAttemptHTTP2 = false
		tr.Protocols = new(http.Protocols)
		tr.Protocols.SetHTTP1(true)
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}
		tls12Transport = tr
	})
	return tls12Transport
}
