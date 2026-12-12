package valuation

import (
	"fmt"
	"testing"
)

func TestValuationStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"}, {"920001", "bj920001"},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":1,"data":[{"SECURITY_CODE":%q,"TRADE_DATE":"2026-11-19"}]}}`, tc.raw))
			parsed, err := parseValuationPage(body, "2026-11-19", 500)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(parsed.rows) != 0 {
					t.Fatalf("non-stock retained: %+v", parsed.rows)
				}
				return
			}
			if len(parsed.rows) != 1 || parsed.rows[0].Code != tc.want {
				t.Fatalf("rows=%+v, want %s", parsed.rows, tc.want)
			}
		})
	}
}
