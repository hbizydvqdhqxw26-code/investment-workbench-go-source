package data

// stock_basic.json 缓存写路径（R-WB-146）：错误响应/网络失败绝不能覆盖已入库缓存。
// 事故现场：一次取数拿到 Tushare 的 40101「您上传Token！」响应体，直接落盘把
// 1,180,257 字节的正常缓存盖成 80 字节。

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

type stubTransport struct {
	body []byte
	err  error
}

func (s stubTransport) RoundTrip(*http.Request) (*http.Response, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(s.body))),
	}, nil
}

func newStubStockDataApi(t stubTransport) StockDataApi {
	return StockDataApi{
		client: resty.New().SetTransport(t),
		config: &SettingConfig{Settings: &Settings{}},
	}
}

// withSentinelCache 把缓存路径指到临时文件并写入哨兵内容，返回读文件的函数。
func withSentinelCache(t *testing.T, sentinel []byte) (func() []byte, func()) {
	t.Helper()
	old := stockBasicCacheFile
	path := filepath.Join(t.TempDir(), "stock_basic.json")
	stockBasicCacheFile = func() string { return path }
	if err := os.WriteFile(path, sentinel, 0o644); err != nil {
		t.Fatalf("写哨兵失败：%v", err)
	}
	read := func() []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读缓存失败：%v", err)
		}
		return b
	}
	return read, func() { stockBasicCacheFile = old }
}

// 错误响应（40101）走真实 GetStockBaseInfo：缓存逐字节不变，且不再走后面的入库循环。
func TestGetStockBaseInfoKeepsCacheOnErrorResponse(t *testing.T) {
	sentinel := []byte(`{"keep":"me","bytes":1180257}`)
	read, restore := withSentinelCache(t, sentinel)
	defer restore()

	api := newStubStockDataApi(stubTransport{
		body: []byte(`{"request_id":"","code":40101,"data":null,"msg":"您上传Token！","detail":""}`),
	})
	api.GetStockBaseInfo()

	if got := read(); string(got) != string(sentinel) {
		t.Fatalf("错误响应覆盖了缓存：%q", got)
	}
}

// 网络失败（resty 返回 nil resp）：不 panic、不动缓存。
func TestGetStockBaseInfoKeepsCacheOnNetworkError(t *testing.T) {
	sentinel := []byte(`{"keep":"me"}`)
	read, restore := withSentinelCache(t, sentinel)
	defer restore()

	api := newStubStockDataApi(stubTransport{err: errors.New("connection refused")})
	api.GetStockBaseInfo()

	if got := read(); string(got) != string(sentinel) {
		t.Fatalf("网络失败覆盖了缓存：%q", got)
	}
}

// 成功响应：原样写进缓存（原子替换）。
func TestStoreStockBasicCacheUpdatesOnSuccess(t *testing.T) {
	read, restore := withSentinelCache(t, []byte(`{"old":true}`))
	defer restore()

	body := []byte(`{"request_id":"r1","code":0,"data":{"fields":["ts_code"],"items":[["000001.SZ"]]},"msg":""}`)
	res := &TushareStockBasicResponse{}
	if err := json.Unmarshal(body, res); err != nil {
		t.Fatalf("解析测试响应失败：%v", err)
	}
	if !storeStockBasicCache(body, nil, res) {
		t.Fatal("有效响应应返回 true（继续更新库）")
	}
	if got := read(); string(got) != string(body) {
		t.Fatalf("缓存内容应与响应体逐字节一致：%q", got)
	}
}

// 空数据项也是「没有可用数据」：不覆盖。
func TestStoreStockBasicCacheKeepsCacheOnEmptyItems(t *testing.T) {
	sentinel := []byte(`{"old":true}`)
	read, restore := withSentinelCache(t, sentinel)
	defer restore()

	body := []byte(`{"code":0,"data":{"fields":[],"items":[]}}`)
	res := &TushareStockBasicResponse{}
	if err := json.Unmarshal(body, res); err != nil {
		t.Fatalf("解析测试响应失败：%v", err)
	}
	if storeStockBasicCache(body, nil, res) {
		t.Fatal("空 items 不应被当成有效数据")
	}
	if got := read(); string(got) != string(sentinel) {
		t.Fatalf("空响应覆盖了缓存：%q", got)
	}
}
