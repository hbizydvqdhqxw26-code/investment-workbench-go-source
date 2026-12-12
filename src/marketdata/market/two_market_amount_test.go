package market

import "testing"

// 两市成交额只有一个口径、一份数：上证 + 深证综指的当日分时累计（大盘温度用的那份）。
// 概览、MCP 都从这里取，不再用顶栏报价里的深证成指凑。
func TestTwoMarketAmountsComeFromTheMinuteTotals(t *testing.T) {
	a := AmountTrend{Today: []AmountPoint{{Time: "15:00", Cum: 3}}, TodaySH: 1, TodaySZ: 2, TodayTotal: 3, TodayDate: "2026-11-20", LastTime: "15:00", Provider: "腾讯"}
	sh, sz, total, asOf := TwoMarketAmounts(a)
	if sh == nil || sz == nil || total == nil || *sh != 1 || *sz != 2 || *total != 3 || asOf != "2026-11-20 15:00:00" {
		t.Fatalf("got %v %v %v %q", sh, sz, total, asOf)
	}
	if sh, sz, total, asOf := TwoMarketAmounts(AmountTrend{}); sh != nil || sz != nil || total != nil || asOf != "" {
		t.Fatal("没有当日分时就不给数，不拿别的口径凑")
	}
}
