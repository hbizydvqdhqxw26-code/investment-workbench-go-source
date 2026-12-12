package resolve

import (
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// Calendar 回答「某个上海本地日期是不是 A 股交易日」。known=false 表示日历不可用。
type Calendar interface {
	IsTradingDay(day time.Time) (trading, known bool)
}

// Phase 是解析器关心的交易阶段（决定缓存时长与是否可定稿）。
type Phase string

const (
	PhaseNonTrading Phase = "non_trading" // 非交易日
	PhaseBeforeOpen Phase = "before_open" // 交易日集合竞价开始之前（避免与 market.PhasePreOpen 集合竞价阶段重名冲突）
	PhaseAuction    Phase = "auction"     // 开盘集合竞价
	PhaseContinuous Phase = "continuous"  // 连续竞价（上午收盘含边界，与 market.TradingPhaseAt 对齐）
	PhaseLunch      Phase = "lunch"       // 午间休市
	PhaseClosing    Phase = "closing"     // 收盘后、尚未到数据集定稿时刻
	PhaseClosed     Phase = "closed"      // 已过定稿时刻
)

// 交易时段边界只在 market/trading_calendar.go 定义一次，这里只读不写。
var session = market.TradingSessionBounds()

const (
	maxLookbackDays     = 400  // TradingAge 向前回溯自然日上限（足够覆盖 250 个交易日）
	maxCalendarScanDays = 2500 // TradingDaysBack 长窗口回溯自然日上限（约 7 年，覆盖 MA500 与盘后包全深度）
)

// DateLayout 解析器内部统一使用的日期格式。
const DateLayout = time.DateOnly

// Clock 是全仓唯一的「现在几点、今天算哪天、这天定稿没有」。业务代码不得直接调用 time.Now()。
type Clock struct {
	Now      func() time.Time
	Calendar Calendar
	Location *time.Location
}

func (c Clock) now() time.Time { return c.Now().In(c.Location) }

func (c Clock) dayStart(t time.Time) time.Time {
	t = t.In(c.Location)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, c.Location)
}

// ParseDay 接受 YYYY-MM-DD 或 YYYYMMDD。
func (c Clock) ParseDay(day string) (time.Time, error) {
	for _, layout := range []string{DateLayout, "20060102"} {
		if t, err := time.ParseInLocation(layout, day, c.Location); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("日期格式无效：%q", day)
}

// Today 上海本地日期（YYYY-MM-DD）。
func (c Clock) Today() string { return c.now().Format(DateLayout) }

// IsTradingDay 日历不可用时按交易日处理并返回 known=false，由调用方写 Issue。
func (c Clock) IsTradingDay(day string) (trading, known bool) {
	t, err := c.ParseDay(day)
	if err != nil {
		return false, true
	}
	return c.Calendar.IsTradingDay(t)
}

// PrevTradingDay 严格早于 day 的最近交易日。
func (c Clock) PrevTradingDay(day string) (string, error) {
	t, err := c.ParseDay(day)
	if err != nil {
		return "", err
	}
	for i := 1; i <= 30; i++ {
		cand := t.AddDate(0, 0, -i)
		trading, known := c.Calendar.IsTradingDay(cand)
		if !known {
			return "", fmt.Errorf("交易日历不可用")
		}
		if trading {
			return cand.Format(DateLayout), nil
		}
	}
	return "", fmt.Errorf("向前 30 个自然日没有交易日")
}

// AddTradingDays 返回严格晚于 day 的第 steps（>=1）个交易日；日历不可用时返回错误。
func (c Clock) AddTradingDays(day string, steps int) (string, error) {
	if steps <= 0 {
		steps = 1
	}
	t, err := c.ParseDay(day)
	if err != nil {
		return "", err
	}
	limit := steps*5 + 30
	found := 0
	for i := 1; i <= limit; i++ {
		cand := t.AddDate(0, 0, i)
		trading, known := c.Calendar.IsTradingDay(cand)
		if !known {
			return "", fmt.Errorf("交易日历不可用")
		}
		if trading {
			found++
			if found == steps {
				return cand.Format(DateLayout), nil
			}
		}
	}
	return "", fmt.Errorf("向后 %d 个自然日内不足 %d 个交易日", limit, steps)
}

// TradingDaysBack 以 end（含，若 end 是交易日）为终点向前取 n 个交易日，最新在前。
func (c Clock) TradingDaysBack(end string, n int) ([]string, error) {
	t, err := c.ParseDay(end)
	if err != nil {
		return nil, err
	}
	limit := maxLookbackDays
	if need := n*2 + 60; need > limit {
		if need > maxCalendarScanDays {
			limit = maxCalendarScanDays
		} else {
			limit = need
		}
	}
	out := make([]string, 0, n)
	for i := 0; len(out) < n && i <= limit; i++ {
		cand := t.AddDate(0, 0, -i)
		trading, known := c.Calendar.IsTradingDay(cand)
		if !known {
			return out, fmt.Errorf("交易日历不可用")
		}
		if trading {
			out = append(out, cand.Format(DateLayout))
		}
	}
	return out, nil
}

// TradingAge day 距今天隔了几个交易日（今天=0，上一交易日=1）；超出回溯上限返回 maxLookbackDays。
func (c Clock) TradingAge(day string) int {
	t, err := c.ParseDay(day)
	if err != nil {
		return maxLookbackDays
	}
	// 年龄 = (day, today] 区间内的交易日数：今天=0；周六问周五也是 0。
	today := c.dayStart(c.now())
	age := 0
	for i, cur := 0, today; cur.After(t); i, cur = i+1, cur.AddDate(0, 0, -1) {
		if i > maxLookbackDays {
			return maxLookbackDays
		}
		if trading, _ := c.Calendar.IsTradingDay(cur); trading {
			age++
		}
	}
	return age
}

// PhaseAt 当前阶段；finalizeAfter 是数据集收盘后到可定稿的等待时长。
func (c Clock) PhaseAt(finalizeAfter time.Duration) Phase {
	now := c.now()
	if trading, _ := c.Calendar.IsTradingDay(now); !trading {
		return PhaseNonTrading
	}
	minute := now.Hour()*60 + now.Minute()
	switch {
	case minute < session.AuctionStart:
		return PhaseBeforeOpen
	case minute < session.Open:
		return PhaseAuction
	case minute <= session.MorningClose:
		return PhaseContinuous
	case minute < session.AfternoonOpen:
		return PhaseLunch
	case minute < session.Close:
		return PhaseContinuous
	}
	closeAt := c.dayStart(now).Add(time.Duration(session.Close) * time.Minute)
	if now.Before(closeAt.Add(finalizeAfter)) {
		return PhaseClosing
	}
	return PhaseClosed
}

// LatestDay 「最新」对应的交易日：交易日集合竞价开始起算今天，之前或非交易日取上一交易日。
func (c Clock) LatestDay() (string, error) {
	now := c.now()
	today := now.Format(DateLayout)
	trading, known := c.Calendar.IsTradingDay(now)
	if !known {
		return "", fmt.Errorf("交易日历不可用")
	}
	if trading && now.Hour()*60+now.Minute() >= session.AuctionStart {
		return today, nil
	}
	if trading {
		return c.PrevTradingDay(today)
	}
	days, err := c.TradingDaysBack(today, 1)
	if err != nil || len(days) == 0 {
		return "", fmt.Errorf("找不到最近交易日：%v", err)
	}
	return days[0], nil
}

// Settlement 某一天的数据此刻处于什么状态。
type Settlement string

const (
	Live       Settlement = "live"        // 今天、尚未定稿：在线取，按阶段缓存
	Settled    Settlement = "settled"     // 已收盘：结果不再变（原始数据读本地缓存，没有就在线取）
	NoSession  Settlement = "no_session"  // 不是交易日：确实没有
	FutureDay  Settlement = "future"      // 未来：请求无效
	BeforeOpen Settlement = "before_open" // 今天但还没开盘：确实还没有
)

// SettlementOf 判定 day 在此刻的定稿状态。
func (c Clock) SettlementOf(day string, finalizeAfter time.Duration) (Settlement, bool) {
	t, err := c.ParseDay(day)
	if err != nil {
		return FutureDay, true
	}
	now := c.now()
	today := c.dayStart(now)
	trading, known := c.Calendar.IsTradingDay(t)
	switch {
	case t.After(today):
		return FutureDay, known
	case !trading:
		return NoSession, known
	case t.Before(today):
		return Settled, known
	}
	switch c.PhaseAt(finalizeAfter) {
	case PhaseBeforeOpen:
		return BeforeOpen, known
	case PhaseClosed:
		return Settled, known
	}
	return Live, known
}

// SessionDay 盘中类数据（分时、全市场行情）应展示的交易日：盘中与收盘后是今天，开盘前 / 非交易日是前一交易日。
func (c Clock) SessionDay(finalizeAfter time.Duration) string {
	day, err := c.LatestDay()
	if err != nil {
		return ""
	}
	if state, _ := c.SettlementOf(day, finalizeAfter); state == BeforeOpen || state == NoSession {
		if prev, err := c.PrevTradingDay(day); err == nil {
			return prev
		}
	}
	return day
}
