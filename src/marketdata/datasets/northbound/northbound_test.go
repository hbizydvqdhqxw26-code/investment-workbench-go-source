package northbound

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func buildNorthboundRowsJSON(holdDate string, count int) []byte {
	var items []string
	items = append(items, fmt.Sprintf(`{"SECURITY_CODE":"000001","SECURITY_NAME":"平安银行","TRADE_DATE":"%s 00:00:00","A_SHARES_RATIO":6.23,"FREE_SHARES_RATIO":9.99}`, holdDate))
	items = append(items, fmt.Sprintf(`{"SECURITY_CODE":"600519","SECURITY_NAME":"贵州茅台","TRADE_DATE":"%s 00:00:00","A_SHARES_RATIO":null,"FREE_SHARES_RATIO":8.88}`, holdDate))
	for i := 2; i < count; i++ {
		items = append(items, fmt.Sprintf(`{"SECURITY_CODE":"%06d","SECURITY_NAME":"股%d","TRADE_DATE":"%s 00:00:00","A_SHARES_RATIO":1.5}`, 2000+i, i, holdDate))
	}
	pages := (count + 499) / 500
	return []byte(fmt.Sprintf(`{"success":true,"result":{"pages":%d,"count":%d,"data":[%s]}}`, pages, count, strings.Join(items, ",")))
}

func TestNorthboundRealHKEXCalendarDisclosureThresholdAndPagination(t *testing.T) {
	defer sources.Use(resolve.NewMemStore())()

	// B1 regression: 2026-03-31 Q1 has HK Easter holidays (04-03, 04-06) + Ching Ming (04-07).
	// Real 5th Northbound trading day from RPT_MUTUAL_DEAL_HISTORY is 2026-04-10 (A-share 5th day would have been 2026-04-08!).
	clk := testkit.ResolveClock(testkit.At("2026-05-01 15:30"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "RPT_MUTUAL_DEAL_HISTORY") {
			if strings.Contains(endpoint, "2026-03-31") {
				return []byte(`{"success":true,"result":{"pages":1,"count":5,"data":[
					{"TRADE_DATE":"2026-04-01 00:00:00","MUTUAL_TYPE":"001"},
					{"TRADE_DATE":"2026-04-02 00:00:00","MUTUAL_TYPE":"001"},
					{"TRADE_DATE":"2026-04-08 00:00:00","MUTUAL_TYPE":"001"},
					{"TRADE_DATE":"2026-04-09 00:00:00","MUTUAL_TYPE":"001"},
					{"TRADE_DATE":"2026-04-10 00:00:00","MUTUAL_TYPE":"001"}
				]}}`), nil
			}
			// 2025-12-31 -> 5th Northbound trading day = 2026-01-09
			return []byte(`{"success":true,"result":{"pages":1,"count":5,"data":[
				{"TRADE_DATE":"2026-01-05 00:00:00","MUTUAL_TYPE":"001"},
				{"TRADE_DATE":"2026-01-06 00:00:00","MUTUAL_TYPE":"001"},
				{"TRADE_DATE":"2026-01-07 00:00:00","MUTUAL_TYPE":"001"},
				{"TRADE_DATE":"2026-01-08 00:00:00","MUTUAL_TYPE":"001"},
				{"TRADE_DATE":"2026-01-09 00:00:00","MUTUAL_TYPE":"001"}
			]}}`), nil
		}
		if strings.Contains(endpoint, "pageSize=1") {
			if strings.Contains(endpoint, "2026-03-31") {
				return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2025-12-31 00:00:00","SECURITY_CODE":"000001"}]}}`), nil
			}
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-03-31 00:00:00","SECURITY_CODE":"000001"}]}}`), nil
		}
		if strings.Contains(endpoint, "2025-12-31") {
			return buildNorthboundRowsJSON("2025-12-31", 10), nil
		}
		return buildNorthboundRowsJSON("2026-03-31", 10), nil
	}, 0)
	defer Use(r)()

	// On 2026-04-08 AND 2026-04-09, Q1 2026-03-31 is NOT disclosed yet -> MUST step back to 2025-12-31!
	for _, earlyDay := range []string{"2026-04-08", "2026-04-09"} {
		snap, _ := AsOf(context.Background(), earlyDay)
		if snap.HoldDate != "2025-12-31" || snap.AvailableDate != "2026-01-09" {
			t.Fatalf("B1 regression: %s must NOT leak Q1 2026-03-31 before 2026-04-10, got hold=%s avail=%s",
				earlyDay, snap.HoldDate, snap.AvailableDate)
		}
		// B3 regression: 10 rows (< 1500) must have Complete=false!
		if snap.Complete {
			t.Fatalf("B3 regression: 10 rows (<1500) must NOT set Complete=true")
		}
		// Missing A_SHARES_RATIO stays nil (no FREE_SHARES_RATIO fallback)
		for _, row := range snap.Rows {
			if row.Code == "sh600519" && row.NorthboundRatio != nil {
				t.Fatalf("expected nil NorthboundRatio when A_SHARES_RATIO is null, got %v", *row.NorthboundRatio)
			}
		}
	}

	// On 2026-04-10 (exact 5th Northbound trading day), Q1 2026-03-31 IS disclosed!
	snapOnDay, _ := AsOf(context.Background(), "2026-04-10")
	if snapOnDay.HoldDate != "2026-03-31" || snapOnDay.AvailableDate != "2026-04-10" {
		t.Fatalf("expected 2026-03-31 available on 2026-04-10, got hold=%s avail=%s", snapOnDay.HoldDate, snapOnDay.AvailableDate)
	}

	// B4 regression: missing result.pages or result.count metadata must fail!
	rBadMeta := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "RPT_MUTUAL_DEAL_HISTORY") {
			return []byte(`{"success":true,"result":{"pages":1,"count":5,"data":[
				{"TRADE_DATE":"2026-04-01 00:00:00"},{"TRADE_DATE":"2026-04-02 00:00:00"},
				{"TRADE_DATE":"2026-04-08 00:00:00"},{"TRADE_DATE":"2026-04-09 00:00:00"},
				{"TRADE_DATE":"2026-04-10 00:00:00"}
			]}}`), nil
		}
		if strings.Contains(endpoint, "pageSize=1") {
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-03-31 00:00:00","SECURITY_CODE":"000001"}]}}`), nil
		}
		return []byte(`{"success":true,"result":{"data":[{"SECURITY_CODE":"000001","TRADE_DATE":"2026-03-31 00:00:00","A_SHARES_RATIO":5.0}]}}`), nil
	}, 0)
	defer Use(rBadMeta)()
	_, envBad := AsOf(context.Background(), "2026-04-15")
	if envBad.Status == contract.StatusOK || envBad.Status == contract.StatusPartial {
		t.Fatalf("B4 regression: missing pages/count metadata must fail, got status=%s", envBad.Status)
	}
}
