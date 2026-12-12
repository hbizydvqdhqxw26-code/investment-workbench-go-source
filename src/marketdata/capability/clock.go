package capability

import (
	"context"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type CurrentTimeInput struct {
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA time zone such as Asia/Shanghai (default) or America/New_York"`
}

type currentTimeState struct {
	Timezone       string                `json:"timezone"`
	Datetime       string                `json:"datetime"`
	UTC            string                `json:"utc"`
	Weekday        string                `json:"weekday"`
	IsDST          bool                  `json:"is_dst"`
	TradingContext market.TradingContext `json:"trading_context"`
}

// CurrentTime reads the system clock in the requested IANA time zone.
func CurrentTime(input CurrentTimeInput) (Packet, error) {
	return CurrentTimeContext(context.Background(), input)
}

// CurrentTimeContext respects the caller's online or offline calendar mode.
func CurrentTimeContext(ctx context.Context, input CurrentTimeInput) (Packet, error) {
	return currentTimeAt(ctx, input, time.Now())
}

func currentTimeAt(ctx context.Context, input CurrentTimeInput, instant time.Time) (Packet, error) {
	zone := strings.TrimSpace(input.Timezone)
	if zone == "" {
		zone = "Asia/Shanghai"
	}
	location, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return Packet{}, fmt.Errorf("未知 IANA 时区 %q", zone)
	}
	local := instant.In(location)
	observedAt := instant.In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)
	calendar := market.TradingContextAt
	if resolve.Offline(ctx) {
		calendar = market.LocalTradingContextAt
	}
	return Packet{
		Layer: "live", Provider: text("系统时钟"), Projection: "get_current_time",
		Params: map[string]any{"timezone": zone}, AsOf: &observedAt, FetchedAt: &observedAt,
		Status: "ok", Errors: map[string]string{},
		Note: text("外壳时点使用 Asia/Shanghai。所查时区的民用时间见 data.current_state。trading_context 使用上海交易日历。"),
		Data: &Result{CurrentState: currentTimeState{
			Timezone: zone, Datetime: local.Format(time.RFC3339), UTC: instant.UTC().Format(time.RFC3339),
			Weekday: local.Weekday().String(), IsDST: local.IsDST(), TradingContext: calendar(instant),
		}, Gaps: []string{}},
	}, nil
}
