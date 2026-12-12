//go:build live

package data

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestLiveTHSBoardDailyKeepsNativeIdentity(t *testing.T) {
	if market.ProviderAPIKey(market.ProviderKeyFuyao) == "" {
		t.Skip("未配置扶摇 Key")
	}
	for _, tc := range []struct{ code, close string }{
		{"881117.TI", "6880.958"},
		{"881121.TI", "11495.128"},
		{"886042.TI", "1795.25"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			result, handled := SharedDailyKLine(context.Background(), tc.code, "101", 2, "none", "2026-11-20", "fuyao")
			if !handled || result == nil || result.Source != "fuyao" || result.Adjustment != "none" ||
				result.Data == nil || len(*result.Data) != 2 {
				t.Fatalf("unexpected board bars: %+v (handled=%v)", result, handled)
			}
			last := (*result.Data)[len(*result.Data)-1]
			if last.Day != "2026-11-20" || last.Close != tc.close {
				t.Fatalf("board history changed: %+v", last)
			}
			t.Logf("%s via %s: %d bars, %s close=%s", tc.code, result.Source, len(*result.Data), last.Day, last.Close)
		})
	}
}
