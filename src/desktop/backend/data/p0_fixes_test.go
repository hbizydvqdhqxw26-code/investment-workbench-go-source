package data

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestDesktopStockQuotePreservesSinaFallbackProvider(t *testing.T) {
	row := market.SecurityQuote{
		Code:     "sh600000",
		Provider: market.QuoteProviderSina,
		Fields: map[string]string{
			"股票代码":  "sh600000",
			"当前价格":  "10.00",
			"昨日收盘价": "9.90",
			"买一申报":  "10000",
		},
	}
	info, err := desktopStockQuote(row, nil)
	if err != nil {
		t.Fatalf("desktopStockQuote failed: %v", err)
	}
	if info.Provider != market.QuoteProviderSina {
		t.Fatalf("expected Provider=%q, got %q", market.QuoteProviderSina, info.Provider)
	}
	hands := market.SecurityLevelVolumeHands(10000, info.Provider)
	if hands != 100 {
		t.Fatalf("expected Sina 10000 shares -> 100 hands, got %v", hands)
	}
}
