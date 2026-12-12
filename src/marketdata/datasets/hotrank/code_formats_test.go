package hotrank

import (
	"fmt"
	"testing"
)

func TestHotRankStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"}, {"920001", "bj920001"},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"status_code":0,"data":{"stock_list":[{"code":%q,"order":1}]}}`, tc.raw))
			rows, contiguous, err := parseTHSHotList(body)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(rows) != 0 || contiguous != 0 {
					t.Fatalf("non-stock retained: %+v, contiguous=%d", rows, contiguous)
				}
				return
			}
			if len(rows) != 1 || rows[0].Code != tc.want || contiguous != 1 {
				t.Fatalf("rows=%+v contiguous=%d, want %s", rows, contiguous, tc.want)
			}
		})
	}
}
