package main

import (
	"encoding/json"
	"testing"

	"go-stock/backend/data"
)

func TestWatchQuoteLeavesAbsentPricesUnknown(t *testing.T) {
	q, ok := watchQuoteFromStockInfo(data.StockInfo{
		Code: "sh600519", Price: "10", PreClose: "10", Open: "0", High: "-", Low: "-1",
		Volume: "100", Date: "2026-11-25", Time: "10:00:00",
	})
	if !ok || q.Open != 0 || q.High != 0 || q.Low != 0 || q.OpenPct != nil || q.Amplitude != nil {
		t.Fatalf("missing prices were filled: %+v", q)
	}
	if q.ChangeAmount == nil || *q.ChangeAmount != 0 || q.ChangePercent == nil || *q.ChangePercent != 0 {
		t.Fatalf("flat trade lost its zero: %+v", q)
	}
}

func TestWatchQuoteSuspendedChangesSerializeNull(t *testing.T) {
	q, ok := watchQuoteFromStockInfo(data.StockInfo{
		Code: "sh600519", Price: "10", PreClose: "10", Volume: "0", Date: "2026-11-25", Time: "10:00:00",
	})
	raw, err := json.Marshal(q)
	decoded := map[string]any{}
	if !ok || err != nil || json.Unmarshal(raw, &decoded) != nil {
		t.Fatalf("suspended quote = %s, ok=%v, err=%v", raw, ok, err)
	}
	for _, key := range []string{"changeAmount", "changePercent"} {
		if v, found := decoded[key]; !found || v != nil {
			t.Errorf("%s = %v, expected JSON null", key, v)
		}
	}
}

// WB-036：前端问「这个代码实际走哪个数据商」走这条绑定，返回必须与取数侧同一条规则。
func TestAppQuoteProvider(t *testing.T) {
	a := &App{}
	if got := a.QuoteProvider("sh600519"); got != data.QuoteProviderTencent {
		t.Errorf("sh600519 = %q，期望 %q", got, data.QuoteProviderTencent)
	}
	if got := a.QuoteProvider("bj430047"); got != data.QuoteProviderTencent {
		t.Errorf("bj430047 = %q，期望 %q", got, data.QuoteProviderTencent)
	}
	// 逐条与包内实现一致：绑定只是转手，不能自己再判一次前缀
	for _, code := range []string{"sh600519", "sz002352", "hk00700", "HK00700", "gb_aapl", "usTSLA", "bj430047", "920001"} {
		if got, want := a.QuoteProvider(code), data.QuoteProvider(code); got != want {
			t.Errorf("QuoteProvider(%q) 绑定 %q，包内 %q", code, got, want)
		}
	}
}
