package northbound

import (
	"fmt"
	"testing"
)

func TestNorthboundStockClassificationKeepsMainlandCoverage(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", ""}, {"830799", ""}, {"872808", ""}, {"920001", ""},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":1,"data":[{"SECURITY_CODE":%q,"TRADE_DATE":"2026-11-19","A_SHARES_RATIO":1.25}]}}`, tc.raw))
			parsed, err := parseNorthboundPage(body, "2026-11-19", 500)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(parsed.rows) != 0 {
					t.Fatalf("uncovered security retained: %+v", parsed.rows)
				}
				return
			}
			if len(parsed.rows) != 1 || parsed.rows[0].Code != tc.want || parsed.rows[0].NorthboundRatio == nil || *parsed.rows[0].NorthboundRatio != 1.25 {
				t.Fatalf("rows=%+v, want %s", parsed.rows, tc.want)
			}
		})
	}
}
