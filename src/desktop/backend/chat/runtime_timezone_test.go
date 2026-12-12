package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestSystemInstructionShanghaiAnchors(t *testing.T) {
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		if at.Location() != market.TradingLocation {
			t.Fatalf("unexpected calendar location %s", at.Location())
		}
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday, "", nil
	}
	at, err := time.Parse(time.RFC3339, "2026-11-25T20:35:00-05:00")
	if err != nil {
		t.Fatal(err)
	}
	prompt := systemInstruction("前端指令", at)
	for _, want := range []string{"当前北京时间 2026-11-26 09:35:00", "当前交易阶段 continuous", "当前基准交易日 2026-11-26", "上一交易日 2026-11-25", "前端指令"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q in %q", want, prompt)
		}
	}
}
