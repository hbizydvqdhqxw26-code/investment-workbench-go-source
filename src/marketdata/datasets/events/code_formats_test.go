package events

import (
	"context"
	"fmt"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestForecastStockCodeBoundaries(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"430047", "bj430047"}, {"830799", "bj830799"}, {"872808", "bj872808"}, {"920001", "bj920001"},
		{"600519", "sh600519"}, {"000001", "sz000001"}, {"004001", ""}, {"900901", ""}, {"200002", ""},
		{"510300", ""}, {"159915", ""}, {"113050", ""}, {"123001", ""}, {"399001", ""}, {"bj899050", ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			p := forecastProvider{get: func(context.Context, string, string) ([]byte, error) {
				return []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":1,"data":[{"SECURITY_CODE":%q,"NOTICE_DATE":"2026-11-19","REPORT_DATE":"2026-12-31","PREDICT_TYPE":"预增","INCREASE_JZ":10}]}}`, tc.raw)), nil
			}}
			snap, _, _, err := p.fetchOnce(t.Context(), resolve.RawCache{}, resolve.Request{Key: resolve.Key{Date: "2026-11-19"}}, true)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(snap.Rows) != 0 {
					t.Fatalf("non-stock retained: %+v", snap.Rows)
				}
				return
			}
			if len(snap.Rows) != 1 || snap.Rows[0].Code != tc.want {
				t.Fatalf("rows=%+v, want %s", snap.Rows, tc.want)
			}
		})
	}
}
