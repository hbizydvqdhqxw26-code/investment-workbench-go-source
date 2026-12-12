package concepts

import (
	"fmt"
	"testing"
)

func TestConceptStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"}, {"920001", "bj920001"},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":1,"data":[{"SECURITY_CODE":%q,"NEW_BOARD_CODE":"BK0001","BOARD_NAME":"测试概念"}]}}`, tc.raw))
			parsed, err := parseConceptPage(body, 5000)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(parsed.pairs) != 0 {
					t.Fatalf("non-stock retained: %+v", parsed.pairs)
				}
				return
			}
			if len(parsed.pairs) != 1 || parsed.pairs[0].code != tc.want {
				t.Fatalf("pairs=%+v, want %s", parsed.pairs, tc.want)
			}
		})
	}
}
