package moneyflow

import (
	"fmt"
	"testing"
)

func TestFlowStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"bj430047", "bj430047"}, {"bj830799", "bj830799"}, {"bj872808", "bj872808"}, {"bj920001", "bj920001"},
		{"sh600519", "sh600519"}, {"sz000001", "sz000001"}, {"sh000001", ""}, {"sz399001", ""}, {"bj899050", ""},
		{"sh900901", ""}, {"sz200002", ""}, {"sh510300", ""}, {"sz159915", ""}, {"sh113050", ""}, {"sz123001", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			rows, _, err := flowRows([]byte(fmt.Sprintf(`[{"symbol":%q}]`, tc.raw)))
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
