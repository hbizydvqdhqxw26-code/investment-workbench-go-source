package capability

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestStockQuotePacketSeparatesClockCurrencyEmptyAndError(t *testing.T) {
	base := Packet{Layer: "live", Projection: "stock_quote", Params: map[string]any{}, Errors: map[string]string{}}
	at := time.Date(2026, 11, 15, 14, 0, 0, 0, market.TradingLocation)
	code := "sh000001"
	packet := stockQuotePacket(base, code, market.SecurityQuoteBatch{Rows: []market.SecurityQuote{{
		Code: code, Provider: market.QuoteProviderTencent, Currency: "CNY", Index: true, FetchedAt: at,
		Fields: map[string]string{"股票名称": "上证指数", "当前价格": "3634.35", "时间": "16:14:27", "日期": "2026-11-13", "买一报价": "0", "买一申报": "0"},
	}}})
	raw, err := packet.JSON()
	if err != nil || packet.Status != "ok" || *packet.AsOf != "2026-11-13 16:14:27" || *packet.FetchedAt != "2026-11-15 14:00:00" ||
		packet.Units["price"] != "点" || !bytes.Contains(raw, []byte(`"bids":[]`)) {
		t.Fatalf("index packet = %s, %v", raw, err)
	}
	empty := stockQuotePacket(base, code, market.SecurityQuoteBatch{Empty: map[string]time.Time{code: at}})
	if empty.Status != "empty" || empty.AsOf != nil || empty.FetchedAt == nil || empty.Data == nil {
		t.Fatalf("empty result = %+v", empty)
	}
	bad := stockQuotePacket(base, code, market.SecurityQuoteBatch{Errors: map[string]error{code: errors.New("HTTP 429")}})
	if bad.Status != "unavailable" || bad.Data != nil || bad.AsOf != nil || bad.FetchedAt != nil {
		t.Fatalf("failed quote = %+v", bad)
	}
}

func TestStockQuoteRequiresMainlandExchange(t *testing.T) {
	for _, code := range []string{"000001", "hk00700", "gb_aapl", "00700.HK", "AAPL.US"} {
		p := StockQuote(t.Context(), StockQuoteInput{Code: code})
		if p.Status != "unavailable" || p.Errors["code"] == "" || p.Data != nil {
			t.Fatalf("unqualified or overseas code %q reached quote retrieval: %+v", code, p)
		}
	}
}

func TestStockQuotePacketReportsActualFallbackProvider(t *testing.T) {
	base := Packet{Layer: "live", Projection: "stock_quote", Params: map[string]any{}, Errors: map[string]string{}}
	at := time.Date(2026, 11, 25, 14, 0, 0, 0, market.TradingLocation)
	code := "sh600519"
	p := stockQuotePacket(base, code, market.SecurityQuoteBatch{Rows: []market.SecurityQuote{{
		Code: code, Provider: market.QuoteProviderSina, Currency: "CNY", FetchedAt: at,
		Fields: map[string]string{"股票名称": "贵州茅台", "当前价格": "1500.00", "昨日收盘价": "1490.00", "时间": "14:00:00", "日期": "2026-11-25"},
	}}})
	if p.Status != "ok" || p.Provider == nil || *p.Provider != market.QuoteProviderSina {
		t.Fatalf("expected actual fallback provider %s, got %+v", market.QuoteProviderSina, p)
	}
	ev, _ := p.Data.Evidence.(map[string]any)
	if ev["endpoint"] != market.SecurityQuoteEndpoint(market.QuoteProviderSina) {
		t.Fatalf("expected sina endpoint, got %v", ev["endpoint"])
	}
	empty := stockQuotePacket(base, code, market.SecurityQuoteBatch{
		Empty:          map[string]time.Time{code: at},
		EmptyProviders: map[string]string{code: market.QuoteProviderSina},
	})
	if empty.Status != "empty" || empty.Provider == nil || *empty.Provider != market.QuoteProviderSina {
		t.Fatalf("expected empty fallback provider %s, got %+v", market.QuoteProviderSina, empty)
	}
}
