//go:build !windows

package egress

import "net/http"

// TDXArchiveClient 返回下载通达信官方档案的客户端。测试替换了 http.DefaultClient.Transport 时用默认客户端。
func TDXArchiveClient() *http.Client {
	return http.DefaultClient
}
