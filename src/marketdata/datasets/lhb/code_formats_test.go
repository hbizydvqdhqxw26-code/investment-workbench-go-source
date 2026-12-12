package lhb

import (
	"fmt"
	"testing"
)

func TestLHBStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"}, {"920001", "bj920001"},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"data":[{"SECURITY_CODE":%q,"TRADE_DATE":"2026-11-19"}]}}`, tc.raw))
			rows, _, err := eastmoneyRows(body, "2026-11-19")
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(rows) != 0 {
					t.Fatalf("non-stock retained: %+v", rows)
				}
				return
			}
			if len(rows) != 1 || rows[0].Code != tc.want {
				t.Fatalf("rows=%+v, want %s", rows, tc.want)
			}
		})
	}
}
