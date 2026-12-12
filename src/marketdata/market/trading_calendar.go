package market

// trading_calendar.go — A 股交易日与交易时段的唯一出处（R-WB-226）。
//
// 全仓只在这里回答两个问题：
//  1. 某个时刻所在的上海本地日期是不是 A 股交易日 —— TradingDayAt / IsTradingDay
//  2. 某个时刻处在哪个交易阶段 —— TradingPhaseAt / InTradingWindow
//
// 时区在这里强制 Asia/Shanghai：调用方传 time.Now() 即可，不再自己转、不再自己判。
// 节假日数据沿用 holiday_cache.go 的年表（24h 缓存）+ 单日接口降级，不另建缓存。

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// 时段边界（上海本地时间，按分钟判定，两端都含；秒不参与判定）。
//
//	盘前活动窗 09:15–09:29：集合竞价申报与撮合，盘口已经在变，但还没有连续竞价成交
//	连续竞价   09:30–11:30、13:00–15:00
//
// 之所以保留 09:15 这个起点：全仓拿「是否在交易时段」决定的是「要不要取数、要不要盯盘、
// 要不要发预警」（见 app.go 的 Monitor* 与定时任务），集合竞价期间这些数据就在变，
// 09:30 起算会漏掉 15 分钟的盘口变化。09:30 起算是另一个问题（能否按连续竞价成交），
// 单独叫 PhaseContinuous，不与活动窗混用。
const (
	MinutePreOpenStart      = 9*60 + 15  // 09:15
	minuteContinuousAMStart = 9*60 + 30  // 09:30
	minuteMorningClose      = 11*60 + 30 // 11:30
	minuteAfternoonOpen     = 13 * 60    // 13:00
	MinuteAfternoonClose    = 15 * 60    // 15:00
)

// MinuteContinuousOpen 上午连续竞价开始的分钟数，给需要按钟点切分数据的调用方（如资金快照的日度汇总）。
// 判定「此刻处在哪个阶段」仍请调用 TradingPhaseAt / InTradingWindow。
const MinuteContinuousOpen = minuteContinuousAMStart

// ContinuousElapsed 把一天里的分钟数换算成「连续竞价已经走了多少分钟」：开盘前为 0，
// 午休停在上午收盘那一刻，下午接着累计，收盘后封顶。inSession 表示这一刻落在
// 上午开盘到下午收盘之间（含午休）。「昨日同一时刻」按它对齐：午休里看到的是上午收盘那一刻，
// 跨午休的两个时刻也不会因为钟点差了 90 分钟就被当成隔得很远。只看钟点，不看节假日。
func ContinuousElapsed(minuteOfDay int) (elapsed int, inSession bool) {
	morning := minuteMorningClose - minuteContinuousAMStart
	afternoon := MinuteAfternoonClose - minuteAfternoonOpen
	inSession = minuteOfDay >= minuteContinuousAMStart && minuteOfDay <= MinuteAfternoonClose
	switch {
	case minuteOfDay <= minuteContinuousAMStart:
		return 0, inSession
	case minuteOfDay <= minuteMorningClose:
		return minuteOfDay - minuteContinuousAMStart, inSession
	case minuteOfDay <= minuteAfternoonOpen:
		return morning, inSession
	case minuteOfDay <= MinuteAfternoonClose:
		return morning + minuteOfDay - minuteAfternoonOpen, inSession
	}
	return morning + afternoon, inSession
}

// TradingPhase 某时刻所处的交易阶段。
type TradingPhase string

const (
	// PhaseClosed 不在任何交易活动窗内：非交易日、09:15 前、午休、15:00 后。
	PhaseClosed TradingPhase = "closed"
	// PhasePreOpen 盘前活动窗（集合竞价）：盘口在动，连续竞价未开始。
	PhasePreOpen TradingPhase = "pre_open"
	// PhaseContinuous 连续竞价时段。
	PhaseContinuous TradingPhase = "continuous"
)

// TradingSessionSpans 连续竞价两段的起止（上海本地钟点换算成当天秒数）：
// 上午段后接午间休市，再接下午段。需要按秒算时长、交集或扣午休的调用方用它，
// 不要另写钟点字面量。
func TradingSessionSpans() [][2]int {
	return [][2]int{
		{minuteContinuousAMStart * 60, minuteMorningClose * 60},
		{minuteAfternoonOpen * 60, MinuteAfternoonClose * 60},
	}
}

// TradingDayVerdict 把「是不是交易日」与「这个结论可不可靠」分开返回。
// 日历取不到时 IsTrading 为 true、Known 为 false：宁可多取一次数，
// 也不把「查不到节假日」说成「今天休市」。
type TradingDayVerdict struct {
	IsTrading bool
	Known     bool
	Reason    string
}

// Standard offset for source formats that label dates at UTC+08:00 midnight
// even when the exchange's local timezone observed daylight saving time.
var standardTradingLocation = time.FixedZone("CST", 8*60*60)

// TradingLocation A 股判定使用的时区。
var TradingLocation = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil && loc != nil {
		return loc
	}
	return standardTradingLocation
}()

// TradingDayLookup 交易日判定来源。生产走 holiday_cache.go 的年表 + 单日降级；
// 测试替换成固定日程，默认套件不发起真实请求。
var TradingDayLookup = func(t time.Time) (bool, string, error) {
	trading, reason, _, err := IsTradingDayInfo(t)
	return trading, reason, err
}

// tradingCalendarFailureTTL 日历取数失败后的记忆时长：期间直接按交易日处理，不再打网络。
//
// 日历不可用时，一次判定要依次试年表与单日接口两个请求（都失败才报错），
// 而 SharedHTTPClient 的超时是 300 秒；这条判定又在每票内层循环里
// （GetStockInfos、各 Monitor* 的 for _, stockInfo := range）。没有失败记忆时，
// 行情一多就是成百上千次请求 —— 失败本身还会持续，等于把一次故障放大成请求风暴。
const tradingCalendarFailureTTL = 60 * time.Second

// tradingCalendarUnavailablePrefix 日历不可用时的理由前缀；契约样例按这个前缀断言。
const tradingCalendarUnavailablePrefix = "节假日日历不可用，按交易日处理："

var (
	calendarFailureMu  sync.Mutex
	calendarFailureEnd time.Time
	calendarFailureErr string
)

// cachedCalendarFailure 失败记忆是否仍然有效（按调用时刻判断，不看被判定的日期）。
func cachedCalendarFailure(now time.Time) (string, bool) {
	calendarFailureMu.Lock()
	defer calendarFailureMu.Unlock()
	if calendarFailureErr == "" || now.After(calendarFailureEnd) {
		return "", false
	}
	return calendarFailureErr, true
}

func rememberCalendarFailure(err error) {
	calendarFailureMu.Lock()
	defer calendarFailureMu.Unlock()
	calendarFailureErr = err.Error()
	calendarFailureEnd = time.Now().Add(tradingCalendarFailureTTL)
}

func ClearCalendarFailure() {
	calendarFailureMu.Lock()
	defer calendarFailureMu.Unlock()
	calendarFailureErr = ""
	calendarFailureEnd = time.Time{}
}

// SessionBounds 交易时段边界（上海本地、自零点起的分钟数）。
// 供 resolve 等按阶段决策的模块读取，不得在别处另写时段字面量（见 TestTradingWindowLiteralRatchet）。
type SessionBounds struct {
	AuctionStart, Open, MorningClose, AfternoonOpen, Close int
}

// TradingSessionBounds 返回唯一实现里的时段边界。
func TradingSessionBounds() SessionBounds {
	return SessionBounds{
		AuctionStart: MinutePreOpenStart, Open: minuteContinuousAMStart, MorningClose: minuteMorningClose,
		AfternoonOpen: minuteAfternoonOpen, Close: MinuteAfternoonClose,
	}
}

// TradingDayAt 判断 t 所在的上海本地日期是不是 A 股交易日——全仓唯一入口。
func TradingDayAt(t time.Time) TradingDayVerdict {
	local := t.In(TradingLocation)
	if historical, ok := historicalWeekendSession(local); ok {
		// The online calendar leaves unresolved dates eligible for a source lookup.
		historical.IsTrading = true
		return historical
	}
	if msg, ok := cachedCalendarFailure(time.Now()); ok {
		return TradingDayVerdict{
			IsTrading: true,
			Known:     false,
			Reason:    tradingCalendarUnavailablePrefix + msg,
		}
	}
	trading, reason, err := TradingDayLookup(local)
	if err != nil {
		rememberCalendarFailure(err)
		return TradingDayVerdict{
			IsTrading: true,
			Known:     false,
			Reason:    tradingCalendarUnavailablePrefix + err.Error(),
		}
	}
	ClearCalendarFailure()
	return TradingDayVerdict{IsTrading: trading, Known: true, Reason: reason}
}

// IsTradingDay 只要交易日结论（日历不可用时按交易日处理，理由见 TradingDayAt）。
func IsTradingDay(t time.Time) bool {
	return TradingDayAt(t).IsTrading
}

// TradingPhaseAt 返回 t 此刻所处的交易阶段——全仓唯一入口。
// 非交易日一律 PhaseClosed；交易日按上海本地钟点落在哪个窗。
func TradingPhaseAt(t time.Time) TradingPhase {
	if !IsTradingDay(t) {
		return PhaseClosed
	}
	return tradingPhaseByClock(t.In(TradingLocation))
}

// tradingPhaseByClock 只看钟点的阶段判定（不看节假日）。
func tradingPhaseByClock(t time.Time) TradingPhase {
	minutes := t.Hour()*60 + t.Minute()
	switch {
	case minutes >= minuteContinuousAMStart && minutes <= minuteMorningClose:
		return PhaseContinuous
	case minutes >= minuteAfternoonOpen && minutes <= MinuteAfternoonClose:
		return PhaseContinuous
	case minutes >= MinutePreOpenStart && minutes < minuteContinuousAMStart:
		return PhasePreOpen
	}
	return PhaseClosed
}

// InTradingWindow 判断 t 是否处在交易活动窗内（盘前活动窗或连续竞价）。
// 这就是「要不要开始盯盘/取数」的答案；问「能否按连续竞价成交」用 TradingPhaseAt == PhaseContinuous。
func InTradingWindow(t time.Time) bool {
	return TradingPhaseAt(t) != PhaseClosed
}

// prevTradingDayLookback 向前回溯的自然日上限。A 股最长休市是春节，含周末约 10 天；
// 取 30 天留足余量，同时保证日历异常时不会无限回溯。
const prevTradingDayLookback = 30

// PrevTradingDay 返回严格早于 at 所在上海本地日期的最近一个交易日（上海时区零点）。
//
// 交易日以 holiday_cache.go 的年表为准，周末与法定节假日都跳过，不是 AddDate(0,0,-1)。
// 日历不可用时返回错误与 known=false：不拿「昨天」猜，调用方按未知处理。
//
// 盘前 09:10 与盘后 15:05 传入同一个交易日，结论相同：前一交易日是上一个开市日；
// 「当前基准日 vs 前一交易日」由 SessionDate 与本函数组合表达。
func PrevTradingDay(at time.Time) (time.Time, TradingDayVerdict, error) {
	return tradingDayBack(at, 1, TradingDayAt)
}

// SessionDate 返回 at 时刻的「当前基准交易日」：at 当日是交易日就是当日，
// 否则是 at 之前（含）最近的交易日。盘前 09:10 的基准日仍是当天，
// 当天数据尚未产生由调用方按空值处理，不能把基准日退到上一个交易日。
func SessionDate(at time.Time) (time.Time, TradingDayVerdict, error) {
	return tradingDayBack(at, 0, TradingDayAt)
}

func tradingDayBack(at time.Time, start int, lookup func(time.Time) TradingDayVerdict) (time.Time, TradingDayVerdict, error) {
	local := at.In(TradingLocation)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, TradingLocation)
	for i := start; i <= prevTradingDayLookback; i++ {
		cand := day.AddDate(0, 0, -i)
		verdict := lookup(cand)
		if !verdict.Known {
			return time.Time{}, verdict, fmt.Errorf("%s", verdict.Reason)
		}
		if verdict.IsTrading {
			return cand, verdict, nil
		}
	}
	return time.Time{}, TradingDayVerdict{}, fmt.Errorf("向前回溯 %d 个自然日没有找到交易日", prevTradingDayLookback)
}

// TradingContext reports the Shanghai market anchors for a single instant.
type TradingContext struct {
	ShanghaiDate   string        `json:"shanghai_date"`
	IsTradingDay   *bool         `json:"is_trading_day"`
	TradingPhase   *TradingPhase `json:"trading_phase"`
	SessionDate    *string       `json:"session_date"`
	PrevTradingDay *string       `json:"prev_trading_day"`
	CalendarKnown  bool          `json:"calendar_known"`
}

func TradingContextAt(at time.Time) TradingContext {
	return tradingContextAt(at, TradingDayAt)
}

func LocalTradingContextAt(at time.Time) TradingContext {
	return tradingContextAt(at, LocalTradingDayAt)
}

func tradingContextAt(at time.Time, lookup func(time.Time) TradingDayVerdict) TradingContext {
	result := TradingContext{ShanghaiDate: at.In(TradingLocation).Format(time.DateOnly)}
	if day := lookup(at); day.Known {
		result.IsTradingDay = &day.IsTrading
		phase := PhaseClosed
		if day.IsTrading {
			phase = tradingPhaseByClock(at.In(TradingLocation))
		}
		result.TradingPhase = &phase
	}
	session, _, err := tradingDayBack(at, 0, lookup)
	if err != nil {
		return result
	}
	date := session.Format(time.DateOnly)
	result.SessionDate = &date
	prev, _, err := tradingDayBack(session, 1, lookup)
	if err == nil {
		date := prev.Format(time.DateOnly)
		result.PrevTradingDay = &date
		result.CalendarKnown = result.IsTradingDay != nil
	}
	return result
}

// SnapshotTradeDate 从行情 asOf 字符串提取 YYYY-MM-DD 交易日；无法解析时返回空串。
func SnapshotTradeDate(asOf string) string {
	s := strings.TrimSpace(asOf)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return ""
}

// SnapshotIsPostClose 判断某条快照的 asOf 是否已落在收盘定稿时刻之后。
func SnapshotIsPostClose(asOf string) bool {
	s := strings.TrimSpace(asOf)
	parsed, err := time.ParseInLocation(time.DateTime, s, TradingLocation)
	if err != nil {
		// 仅日期格式（如历史日K）视为已收盘定稿
		if _, err2 := time.ParseInLocation(time.DateOnly, s, TradingLocation); err2 == nil {
			return true
		}
		return false
	}
	return parsed.Hour()*60+parsed.Minute() >= MinuteAfternoonClose
}
