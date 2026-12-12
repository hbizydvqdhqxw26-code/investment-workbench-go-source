package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"testing"
)

func TestNormalizeStockCode(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"600938.SH", "sh600938"},
		{"600938", "sh600938"},
		{"sh600938", "sh600938"},
		{"SH600938", "sh600938"},
		{"000756.SZ", "sz000756"},
		{"sz000756", "sz000756"},
		{"usAAPL", "gb_aapl"},
		{"gb_AAPL", "gb_aapl"},
		{"hk00700", "hk00700"},
		{"00700.HK", "hk00700"},
		{"hk700", "hk00700"},
		{"AAPL.US", "gb_aapl"},
		{"gb_BRK_B", "gb_brk_b"},
		{"430047", "bj430047"},
		{"830799", "bj830799"},
		{"872808", "bj872808"},
		{"920001", "bj920001"},
		{"900901", "sh900901"},
		{"510300", "sh510300"},
		{"110001", "sh110001"},
		{"sh000001", "sh000001"},
		{"sz399001", "sz399001"},
		{"bj899050", "bj899050"},
		{"", ""},
	}
	for _, c := range cases {
		got := contract.NormalizeQuoteInput(c.in)
		if got != c.want {
			t.Errorf("contract.NormalizeQuoteInput(%q) = %q, want %q", c.in, got, c.want)
		} else {
			t.Logf("✓ contract.NormalizeQuoteInput(%q) = %q", c.in, got)
		}
	}
}
