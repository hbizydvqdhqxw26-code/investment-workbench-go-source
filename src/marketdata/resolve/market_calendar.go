package resolve

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// MarketCalendar 用全仓唯一的交易日历（market.TradingDayAt：本地节假日年表）。
type MarketCalendar struct{}

func (MarketCalendar) IsTradingDay(day time.Time) (bool, bool) {
	v := market.TradingDayAt(day)
	return v.IsTrading, v.Known
}

// OfflineMarketCalendar 只查本地缓存与周末规则的交易日历，绝不发起同步网络请求。
type OfflineMarketCalendar struct{}

func (OfflineMarketCalendar) IsTradingDay(day time.Time) (bool, bool) {
	v := market.LocalTradingDayAt(day)
	return v.IsTrading, v.Known
}

// systemNowOverride 只给整条 CLI 的录制回放测试用：冻结后 SystemClock 与 OfflineSystemClock（含已建好的解析器）都读它。
var systemNowOverride atomic.Pointer[time.Time]

func systemNow() time.Time {
	if at := systemNowOverride.Load(); at != nil {
		return *at
	}
	return time.Now()
}

// FreezeSystemNow 把生产时钟冻结在 at，返回还原函数。测试用来让整条 CLI 在录制时刻重放；生产代码不调用。
// 只覆盖经 SystemClock / OfflineSystemClock 取的「此刻」，各处直接读 time.Now 的地方不受影响。
func FreezeSystemNow(at time.Time) (restore func()) {
	old := systemNowOverride.Swap(&at)
	return func() { systemNowOverride.Store(old) }
}

// SystemClock 生产环境时钟：真实时间 + 交易日历 + 上海时区。
func SystemClock() Clock {
	return Clock{Now: systemNow, Calendar: MarketCalendar{}, Location: market.TradingLocation}
}

// OfflineSystemClock 离线生产时钟：与 SystemClock 同钟点，但交易日历绝不联网。
func OfflineSystemClock() Clock {
	return Clock{Now: systemNow, Calendar: OfflineMarketCalendar{}, Location: market.TradingLocation}
}

// ForContext 按 ctx 的离线约束返回对应的时钟：
// 若 Offline(ctx) 为真且当前使用的是可联网的 MarketCalendar，则自动切换为只读本地的 OfflineMarketCalendar，
// 从「确定交易日」这一步就守住离线约束；测试注入的自定义 Calendar 保持不变。
func (c Clock) ForContext(ctx context.Context) Clock {
	if prior, ok := c.Calendar.(recordedCalendar); ok {
		c.Calendar = prior.Calendar
	}
	if _, ok := c.Calendar.(MarketCalendar); ok && Offline(ctx) {
		c.Calendar = OfflineMarketCalendar{}
	}
	if _, ok := ctx.Value(resolutionRecordKey{}).(*ResolutionRecord); ok {
		c.Calendar = recordedCalendar{Calendar: c.Calendar, ctx: ctx}
	}
	return c
}

type recordedCalendar struct {
	Calendar
	ctx context.Context
}

func (c recordedCalendar) IsTradingDay(day time.Time) (bool, bool) {
	trading, known := c.Calendar.IsTradingDay(day)
	if !known {
		RecordInput(c.ctx, Key{Dataset: "trading_calendar", Date: day.Format(DateLayout)}, InputMissing)
	}
	return trading, known
}
