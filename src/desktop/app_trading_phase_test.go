package main

import (
	"testing"
	"time"

	"go-stock/backend/data"
)

// TestAppTradingPhaseDelegatesToUniqueImplementation 绑定与 data.TradingPhaseAt 同值，且不受调用方时区影响。
// 用周末固定时刻：IsTradingDayInfo 对周末本地短路，默认套件不发起节假日请求，
// 结论也不受节假日缓存状态影响（周末任何钟点都 closed）。
// 盘前/连续竞价的阶段口径由 backend/data 的契约样例测试覆盖。
func TestAppTradingPhaseDelegatesToUniqueImplementation(t *testing.T) {
	previous := tradingPhaseNow
	t.Cleanup(func() { tradingPhaseNow = previous })

	app := &App{}
	shanghai := time.FixedZone("CST", 8*60*60)
	instant := time.Date(2026, 11, 14, 3, 0, 0, 0, shanghai) // 周六 03:00

	for _, loc := range []*time.Location{shanghai, time.UTC, time.FixedZone("TEST-05:00", -5*60*60)} {
		at := instant.In(loc)
		tradingPhaseNow = func() time.Time { return at }
		got := app.TradingPhase()
		want := string(data.TradingPhaseAt(at))
		if got != want {
			t.Fatalf("时刻 %s（%s）：App.TradingPhase()=%q，data.TradingPhaseAt=%q", at, loc, got, want)
		}
		if got != string(data.PhaseClosed) {
			t.Fatalf("时刻 %s（%s）：周六应 %q，实际 %q", at, loc, data.PhaseClosed, got)
		}
	}
}
