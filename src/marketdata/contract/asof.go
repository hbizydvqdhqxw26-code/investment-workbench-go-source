package contract

import (
	"strings"
	"time"
)

// 合法输出形态（C01）：日线 YYYY-MM-DD；盘中 YYYY-MM-DD HH:MM:SS；未知用 ok=false 表示 null。
const (
	AsOfDateLayout     = "2006-01-02"
	AsOfDateTimeLayout = "2006-01-02 15:04:05"
)

var asOfLocation = time.FixedZone("CST", 8*60*60)

// asOfDateForms 只带日期的入站形态。20261109 是东财/新浪旧接口的写法。
var asOfDateForms = []string{"2006-01-02", "2006/01/02", "20060102"}

// asOfDateTimeForms 带日期与时刻的入站形态（含带时区的 ISO 写法和紧凑 14 位）。
var asOfDateTimeForms = []string{
	"2006-01-02 15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02T15:04:05Z07:00",
	"20060102150405",
}

// AsOfReason 时点认不出的原因（C01）：逐字写进 note，只有这四种。
type AsOfReason string

const (
	AsOfReasonUnknownFormat    AsOfReason = "格式不认识"
	AsOfReasonClockOnly        AsOfReason = "只有时刻，源没给日期"
	AsOfReasonMonthDayNoAnchor AsOfReason = "只有月日，没有锚点推年份"
	AsOfReasonMonthDayMismatch AsOfReason = "月日与锚点对不上"
)

// NormalizeAsOf 把一个入站时点归一成合法形态（C01）。第二个返回值 false 表示 null。
//
// raw 是源头给的时点原串；date 是同一响应里源给的交易日（任意可认形态）；
// ref 是本机取数时刻——只用来给「只有 MM-DD」的形态推年份，不用来补日期。
//
// 认不出的形态返回 null（由调用方把原串写进 note），不原样透传，也不拿 time.Now() 补日期。
func NormalizeAsOf(raw, date, ref string) (string, bool) {
	v, _, ok := NormalizeAsOfDetail(raw, date, ref)
	return v, ok
}

// NormalizeAsOfDetail 同 NormalizeAsOf，另把认不出的原因带出来，供调用方写 note。
// 空值（空串与 "-" / "--" / "—"）是「源没给时点」，返回 ok=false、原因为空，不写 note。
func NormalizeAsOfDetail(raw, date, ref string) (string, AsOfReason, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" || s == "—" {
		return "", "", false
	}
	// 先认「日期 + 时刻」，再认「只有日期」，最后才是缺年/缺日的两种短形态。
	if t, ok := parseAsOfLayouts(s, asOfDateTimeForms); ok {
		return t.Format(AsOfDateTimeLayout), "", true
	}
	if t, ok := parseAsOfLayouts(s, asOfDateForms); ok {
		return t.Format(AsOfDateLayout), "", true
	}
	if clock, err := time.Parse("15:04:05", s); err == nil {
		// 只有时刻：日期只能来自同一响应里源给的日期。来源没给就是未知，不拿本机日期补。
		d, okDate := parseAsOfLayouts(strings.TrimSpace(date), asOfDateForms)
		if !okDate {
			return "", AsOfReasonClockOnly, false
		}
		return time.Date(d.Year(), d.Month(), d.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, asOfLocation).
			Format(AsOfDateTimeLayout), "", true
	}
	if t, reason, ok := parseMonthDayClock(s, date, ref); ok {
		return t.Format(AsOfDateTimeLayout), "", true
	} else if reason != "" {
		return "", reason, false
	}
	return "", AsOfReasonUnknownFormat, false
}

// AsOfNote 拼出 C01 规定的 note 片段：`as_of 未识别：<原串>（<原因>）`。
// note 为空时就是这一句；已有说明时用「；」接在后面。原样保留调用方给的原串（去掉首尾空白）。
func AsOfNote(note, raw string, reason AsOfReason) string {
	if reason == "" {
		return note
	}
	piece := "as_of 未识别：" + strings.TrimSpace(raw) + "（" + string(reason) + "）"
	if strings.TrimSpace(note) == "" {
		return piece
	}
	return note + "；" + piece
}

// parseAsOfLayouts 按给定形态逐个试；time.Parse 会校验日期本身（2026-13-40 不算合法）。
func parseAsOfLayouts(s string, layouts []string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, asOfLocation); err == nil {
			return t.In(asOfLocation), true
		}
	}
	return time.Time{}, false
}

// parseMonthDayClock 认「MM-DD HH:MM:SS」：年份取参考时刻的年份；
// 结果晚于参考时刻一天以上说明跨年，年份减一（样例 asof.json 的跨年回退）。
// 参考时刻优先 ref（本机取数时刻），没有 ref 时才用同一响应里的 date 推年份。
//
// 回退之后还要过 31 天这一关：时点只会等于或早于锚点，早出 31 天以上说明源给的
// 月日与锚点对不上，推出来的年份是猜的，按未知处理（C01「月日与锚点对不上」）。
// 边界是严格大于：正好 31 天仍有效。date 只有日期时锚点取当天 00:00:00。
//
// 认不出时把原因带出来：这个形态只在 raw 已经是「月日+时刻」时才被调用，
// 认不出一定是锚点问题，所以原因只有「没有锚点推年份」与「月日与锚点对不上」两种；
// raw 不是这个形态时返回空原因，由调用方按「格式不认识」处理。
func parseMonthDayClock(s, date, ref string) (time.Time, AsOfReason, bool) {
	md, err := time.Parse("01-02 15:04:05", s)
	if err != nil {
		return time.Time{}, "", false
	}
	anchor, ok := parseAsOfLayouts(strings.TrimSpace(ref), asOfDateTimeForms)
	if !ok {
		anchor, ok = parseAsOfLayouts(strings.TrimSpace(ref), asOfDateForms)
	}
	if !ok {
		anchor, ok = parseAsOfLayouts(strings.TrimSpace(date), asOfDateForms)
	}
	if !ok {
		return time.Time{}, AsOfReasonMonthDayNoAnchor, false
	}
	t := time.Date(anchor.Year(), md.Month(), md.Day(), md.Hour(), md.Minute(), md.Second(), 0, asOfLocation)
	if t.After(anchor.Add(24 * time.Hour)) {
		t = t.AddDate(-1, 0, 0)
	}
	if anchor.Sub(t) > asOfMonthDayWindow {
		return time.Time{}, AsOfReasonMonthDayMismatch, false
	}
	return t, "", true
}

// asOfMonthDayWindow 月日推年份允许的最大回看：超过它就把结果判成未知。
const asOfMonthDayWindow = 31 * 24 * time.Hour
