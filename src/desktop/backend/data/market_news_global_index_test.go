package data

// WB-GLOBAL-INDEX-PANIC-GO-20261110-01 判据 A / B：
// 全球指数取数失败（网络失败、非 JSON、缺 data）时不得 panic，返回空 map，
// 可读文本走「暂无全球指数数据。」；超时按本次请求设置，不改共享客户端字段。
// 三种失败都用假 Transport 注入，不依赖真实网络。

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

type globalIndexTransport struct {
	err  error
	body string
}

func (t globalIndexTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.err != nil {
		return nil, t.err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(t.body)),
		Request:    req,
	}, nil
}

func withGlobalIndexTransport(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	prev := SharedHTTPClient
	SharedHTTPClient = resty.NewWithClient(&http.Client{Transport: rt})
	t.Cleanup(func() { SharedHTTPClient = prev })
}

func TestGlobalStockIndexesFailurePathsReturnEmpty(t *testing.T) {
	cases := []struct {
		name string
		rt   http.RoundTripper
	}{
		{"网络失败", globalIndexTransport{err: errors.New("dial tcp 198.18.0.153:80: i/o timeout")}},
		{"非 JSON", globalIndexTransport{body: "<html>502 Bad Gateway</html>"}},
		{"缺 data 字段", globalIndexTransport{body: `{"code":0,"msg":"ok"}`}},
		{"data 不是对象", globalIndexTransport{body: `{"code":0,"data":[]}`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withGlobalIndexTransport(t, c.rt)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("取数失败不应 panic：%v", r)
					}
				}()
				got := NewMarketNewsApi().GlobalStockIndexes(3)
				if got == nil {
					t.Fatal("失败应返回空 map，不是 nil")
				}
				if len(got) != 0 {
					t.Fatalf("失败应返回空 map，实际 %d 个键：%v", len(got), got)
				}
				if text := NewMarketNewsApi().GlobalStockIndexesReadable(3); text != "暂无全球指数数据。" {
					t.Fatalf("可读文本应是「暂无全球指数数据。」，实际：%q", text)
				}
			}()
		})
	}
}

func TestGlobalStockIndexesParsesSuccessResponse(t *testing.T) {
	body := `{"code":0,"data":{"asia":[{"name":"上证指数","location":"中国","zxj":"3200.00","zdf":"0.50","state":"open"}]}}`
	withGlobalIndexTransport(t, globalIndexTransport{body: body})

	got := NewMarketNewsApi().GlobalStockIndexes(3)
	list, ok := got["asia"].([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("成功响应应解析出 asia 一条，实际：%v", got)
	}
	text := NewMarketNewsApi().GlobalStockIndexesReadable(3)
	if !strings.Contains(text, "上证指数") || !strings.Contains(text, "开盘") {
		t.Fatalf("可读文本应含指数名与状态，实际：%q", text)
	}
}

// 判据 D 的相关一半：这条调用不再改写共享客户端的超时字段。
func TestGlobalStockIndexesDoesNotMutateSharedClientTimeout(t *testing.T) {
	withGlobalIndexTransport(t, globalIndexTransport{body: `{"data":{}}`})
	before := SharedHTTPClient.GetClient().Timeout
	NewMarketNewsApi().GlobalStockIndexes(2)
	after := SharedHTTPClient.GetClient().Timeout
	if before != after {
		t.Fatalf("共享客户端超时被改写：前 %v，后 %v", before, after)
	}
}
