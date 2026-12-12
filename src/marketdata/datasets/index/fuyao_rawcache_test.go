package index

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 扶摇区间日线的原始返回也是输入列：同一指数、同一截止日只下载一次，离线时从本地原始返回解析，
// 本地没有就交给下一个来源；缓存里不留 Key。
func TestFuyaoRawResponseIsCachedAndServedOffline(t *testing.T) {
	store := &recordingStore{MemStore: resolve.NewMemStore()}
	t.Cleanup(sources.Use(store))
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, market.TradingLocation)
	body := fmt.Sprintf(`{"code":0,"data":{"thscode":"000001.SH","interval":"1d","adjust":null,"item":[`+
		`{"date_ms":%d,"open_price":3400,"high_price":3420,"low_price":3390,"close_price":3410,"volume":1,"turnover":636909060000}]}}`, day.UnixMilli())
	calls := 0
	fetch := cachedFuyao(func(_ context.Context, key, _ string, _, _ time.Time) ([]byte, error) {
		calls++
		if key != "secret-key" {
			t.Fatalf("key = %q", key)
		}
		return []byte(body), nil
	})
	first := day.AddDate(-1, 0, 0)
	for i := 0; i < 2; i++ {
		bars, err := fetch(t.Context(), "secret-key", ShanghaiSymbol, first, day)
		if err != nil || len(bars) != 1 || *bars[0].AmountYuan != 636909060000 {
			t.Fatalf("round %d: bars %+v err %v", i, bars, err)
		}
	}
	if calls != 1 {
		t.Fatalf("same subject and end day should download once, got %d", calls)
	}
	offline := resolve.WithOffline(t.Context())
	if bars, err := fetch(offline, "secret-key", ShanghaiSymbol, first, day); err != nil || len(bars) != 1 || calls != 1 {
		t.Fatalf("offline should parse the cached response: bars %+v err %v calls %d", bars, err, calls)
	}
	if _, err := fetch(offline, "secret-key", ShenzhenSymbol, first, day); !errors.Is(err, resolve.ErrNotCached) || calls != 1 {
		t.Fatalf("offline miss should hand over without network: err %v calls %d", err, calls)
	}
	if len(store.puts) != 1 || store.puts[0].Key.Dataset != "raw."+SourceFuyao || store.puts[0].Key.Date != "2026-11-19" {
		t.Fatalf("raw records %+v", store.puts)
	}
	if strings.Contains(fmt.Sprintf("%+v", store.puts[0]), "secret-key") {
		t.Fatal("raw cache must not keep the API key")
	}
}

type recordingStore struct {
	*resolve.MemStore
	puts []resolve.Record
}

func (s *recordingStore) Put(ctx context.Context, rec resolve.Record) error {
	s.puts = append(s.puts, rec)
	return s.MemStore.Put(ctx, rec)
}

// 截止日的收盘还没发布时（返回里没有截止日），这份返回不缓存，下次重新取。
func TestFuyaoResponseWithoutEndDayIsNotCached(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, market.TradingLocation)
	prev := day.AddDate(0, 0, -1)
	body := fmt.Sprintf(`{"code":0,"data":{"thscode":"000001.SH","interval":"1d","adjust":null,"item":[`+
		`{"date_ms":%d,"open_price":3400,"high_price":3420,"low_price":3390,"close_price":3410,"volume":1,"turnover":636909060000}]}}`, prev.UnixMilli())
	calls := 0
	fetch := cachedFuyao(func(context.Context, string, string, time.Time, time.Time) ([]byte, error) {
		calls++
		return []byte(body), nil
	})
	for i := 0; i < 2; i++ {
		if _, err := fetch(t.Context(), "k", ShanghaiSymbol, day.AddDate(-1, 0, 0), day); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("an incomplete response must not be cached, downloads = %d", calls)
	}
}
