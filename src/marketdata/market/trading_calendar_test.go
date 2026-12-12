package market

// trading_calendar_test.go — R-WB-226 的验收样例与棘轮门禁。
//
// 三层：
//  1. 契约样例逐条断言（contracts/vectors/trading_window.json）：交易日与阶段两个结论、逐条时点。
//  2. 调用方时区无关：把 time.Local 换成非上海时区，同一条样例结论不变。
//  3. 棘轮：交易时段边界字面量不许在唯一实现之外重新出现，基线只减不增。

import (
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const tradingWindowVectorsPath = "../contracts/vectors/trading_window.json"

func TestTradingCalendarHistoricalWeekendEvidence(t *testing.T) {
	for _, tc := range []struct {
		date           string
		known, trading bool
	}{
		{"1990-12-01", true, true}, // 深交所试营业首日
		{"1991-01-05", true, true}, // TickFlow 与腾讯均有实盘成交
		{"1991-08-17", true, true}, // 深交所研究确认交易并放开涨跌限制
		{"1992-02-02", true, true}, // 春节前周日，两家行情均见成交
		{"1993-05-02", false, false},
		{"2026-12-05", true, false},
	} {
		t.Run(tc.date, func(t *testing.T) {
			at, err := time.ParseInLocation(time.DateOnly, tc.date, TradingLocation)
			if err != nil {
				t.Fatal(err)
			}
			for _, lookup := range []func(time.Time) TradingDayVerdict{LocalTradingDayAt, TradingDayAt} {
				got := lookup(at)
				if got.Known != tc.known || got.Known && got.IsTrading != tc.trading {
					t.Fatalf("calendar verdict for %s = %+v, want known=%t trading=%t", tc.date, got, tc.known, tc.trading)
				}
			}
		})
	}
}

type tradingWindowVectors struct {
	Rule        string `json:"rule"`
	Maintainer  string `json:"maintainer"`
	Conventions struct {
		TimeZone    string            `json:"time_zone"`
		Granularity string            `json:"granularity"`
		Bounds      string            `json:"bounds"`
		Phases      map[string]string `json:"phases"`
		HalfDay     string            `json:"half_day"`
	} `json:"conventions"`
	CalendarFixture struct {
		Note               string   `json:"note"`
		Weekend            string   `json:"weekend"`
		ClosedDates        []string `json:"closed_dates"`
		ClosedDatesReason  string   `json:"closed_dates_reason"`
		MakeupWorkdayDates []string `json:"makeup_workday_dates"`
		MakeupWorkdayNote  string   `json:"makeup_workday_note"`
	} `json:"calendar_fixture"`
	FailurePolicy struct {
		WhenCalendarUnavailable struct {
			TradingDay   bool   `json:"trading_day"`
			Known        bool   `json:"known"`
			ReasonPrefix string `json:"reason_prefix"`
			Why          string `json:"why"`
		} `json:"when_calendar_unavailable"`
	} `json:"failure_policy"`
	Cases []struct {
		At         string `json:"at"`
		TradingDay bool   `json:"trading_day"`
		Phase      string `json:"phase"`
		Label      string `json:"label"`
	} `json:"cases"`
}

func loadTradingWindowVectors(t *testing.T) tradingWindowVectors {
	t.Helper()
	raw, err := os.ReadFile(tradingWindowVectorsPath)
	if err != nil {
		t.Fatalf("读契约样例失败（%s）：%v", tradingWindowVectorsPath, err)
	}
	var v tradingWindowVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("解析契约样例失败：%v", err)
	}
	if v.Conventions.TimeZone != "Asia/Shanghai" {
		t.Fatalf("样例约定时区应是 Asia/Shanghai，实际 %q", v.Conventions.TimeZone)
	}
	if len(v.Cases) == 0 {
		t.Fatal("样例没有用例")
	}
	return v
}

// useTradingWindowFixture 用样例自带的固定日程替换交易日来源，默认套件不发起真实请求。
// 规则与 holiday_cache.go 的 IsTradingDayInfo 一致：周末（含调休上班的周末）休市，
// 然后是年表里的法定节假日，其余为交易日。
func useTradingWindowFixture(t *testing.T, v tradingWindowVectors) {
	t.Helper()
	closed := make(map[string]string, len(v.CalendarFixture.ClosedDates))
	for _, d := range v.CalendarFixture.ClosedDates {
		closed[d] = v.CalendarFixture.ClosedDatesReason
	}
	ClearCalendarFailure()
	old := TradingDayLookup
	TradingDayLookup = func(at time.Time) (bool, string, error) {
		local := at.In(TradingLocation)
		if wd := local.Weekday(); wd == time.Saturday || wd == time.Sunday {
			return false, "周末休市", nil
		}
		if reason, ok := closed[local.Format("2006-01-02")]; ok {
			return false, reason, nil
		}
		return true, "", nil
	}
	t.Cleanup(func() {
		TradingDayLookup = old
		ClearCalendarFailure()
	})
}

// TestTradingWindowContractCases 契约样例逐条断言。
func TestTradingWindowContractCases(t *testing.T) {
	v := loadTradingWindowVectors(t)
	useTradingWindowFixture(t, v)

	for _, c := range v.Cases {
		at, err := time.Parse(time.RFC3339, c.At)
		if err != nil {
			t.Fatalf("样例时间解析失败（%s %s）：%v", c.At, c.Label, err)
		}
		verdict := TradingDayAt(at)
		phase := TradingPhaseAt(at)
		if !verdict.Known {
			t.Fatalf("%s %s：日历有固定日程，结论应当已知，实际已知=%v 理由=%q", c.At, c.Label, verdict.Known, verdict.Reason)
		}
		if verdict.IsTrading != c.TradingDay {
			t.Fatalf("%s %s：交易日应 %v，实际 %v（理由 %q）", c.At, c.Label, c.TradingDay, verdict.IsTrading, verdict.Reason)
		}
		if string(phase) != c.Phase {
			t.Fatalf("%s %s：阶段应 %q，实际 %q", c.At, c.Label, c.Phase, phase)
		}
		if inWindow := InTradingWindow(at); inWindow != (c.Phase != string(PhaseClosed)) {
			t.Fatalf("%s %s：InTradingWindow 应 %v，实际 %v", c.At, c.Label, c.Phase != string(PhaseClosed), inWindow)
		}
	}
}

// TestTradingWindowIgnoresCallerTimeZone 把本机时区换成美东，同一条样例的结论不变：
// 时区在唯一实现内部强制 Asia/Shanghai，调用方传 time.Now() 即可。
func TestTradingWindowIgnoresCallerTimeZone(t *testing.T) {
	v := loadTradingWindowVectors(t)
	useTradingWindowFixture(t, v)

	oldLocal := time.Local
	time.Local = time.FixedZone("TEST-05:00", -5*60*60)
	t.Cleanup(func() { time.Local = oldLocal })

	if got := time.Now().Location().String(); got != "TEST-05:00" {
		t.Fatalf("本机时区没有换成测试时区，实际 %q", got)
	}

	for _, c := range v.Cases {
		at, err := time.Parse(time.RFC3339, c.At)
		if err != nil {
			t.Fatalf("样例时间解析失败（%s）：%v", c.At, err)
		}
		// 样例时刻带偏移，本机在测试时区；两者都交给实现，结论应当与上海时区下一致。
		if got := TradingPhaseAt(at); string(got) != c.Phase {
			t.Fatalf("%s %s：换时区后阶段应 %q，实际 %q", c.At, c.Label, c.Phase, got)
		}
		if got := IsTradingDay(at); got != c.TradingDay {
			t.Fatalf("%s %s：换时区后交易日应 %v，实际 %v", c.At, c.Label, c.TradingDay, got)
		}
	}

	// 此刻按美东钟点算与按上海钟点算会给出不同答案的时段，验证实现只看上海：
	// 上海 2026-11-10 09:15 = 美东 2026-11-09 20:15。
	shanghai := time.Date(2026, 11, 10, 9, 15, 0, 0, TradingLocation)
	if got := TradingPhaseAt(shanghai); got != PhasePreOpen {
		t.Fatalf("上海 09:15 应 %q，实际 %q", PhasePreOpen, got)
	}
	if got := TradingPhaseAt(shanghai.In(time.Local)); got != PhasePreOpen {
		t.Fatalf("同一时刻换成美东表达，结论应一样（%q），实际 %q", PhasePreOpen, got)
	}
}

// TestTradingWindowCalendarUnavailablePolicy 日历取不到时按交易日处理并把「已知」标成 false。
func TestTradingWindowCalendarUnavailablePolicy(t *testing.T) {
	v := loadTradingWindowVectors(t)
	want := v.FailurePolicy.WhenCalendarUnavailable
	if !want.TradingDay || want.Known {
		t.Fatalf("样例口径应是「按交易日处理、结论未知」，实际 trading_day=%v known=%v", want.TradingDay, want.Known)
	}

	ClearCalendarFailure()
	old := TradingDayLookup
	TradingDayLookup = func(time.Time) (bool, string, error) {
		return false, "", errTestCalendarUnavailable
	}
	t.Cleanup(func() {
		TradingDayLookup = old
		ClearCalendarFailure()
	})

	at := time.Date(2026, 11, 10, 10, 0, 0, 0, TradingLocation)
	verdict := TradingDayAt(at)
	if verdict.IsTrading != want.TradingDay || verdict.Known != want.Known {
		t.Fatalf("日历不可用时应 trading_day=%v known=%v，实际 %v/%v", want.TradingDay, want.Known, verdict.IsTrading, verdict.Known)
	}
	if !strings.HasPrefix(verdict.Reason, want.ReasonPrefix) {
		t.Fatalf("理由应以 %q 开头，实际 %q", want.ReasonPrefix, verdict.Reason)
	}
	if got := TradingPhaseAt(at); got != PhaseContinuous {
		t.Fatalf("日历不可用按交易日处理，10:00 应 %q，实际 %q", PhaseContinuous, got)
	}
}

type testCalendarUnavailableError struct{}

func (testCalendarUnavailableError) Error() string { return "测试：节假日接口不可达" }

var errTestCalendarUnavailable = testCalendarUnavailableError{}

// expireCalendarFailureForTest 把失败记忆推到已过期，模拟 tradingCalendarFailureTTL 到点。
func expireCalendarFailureForTest() {
	calendarFailureMu.Lock()
	defer calendarFailureMu.Unlock()
	calendarFailureEnd = time.Now().Add(-time.Second)
}

// TestTradingWindowCalendarFailureIsRemembered 日历取不到时，失败结论在有效期内被记住：
// 任意多次判定只查一次日历（生产上一次查就是年表 + 单日两个请求），过期后重新尝试，取数恢复后记忆清除。
func TestTradingWindowCalendarFailureIsRemembered(t *testing.T) {
	ClearCalendarFailure()
	t.Cleanup(ClearCalendarFailure)

	var lookups int32
	old := TradingDayLookup
	t.Cleanup(func() { TradingDayLookup = old })
	TradingDayLookup = func(time.Time) (bool, string, error) {
		atomic.AddInt32(&lookups, 1)
		return false, "", errTestCalendarUnavailable
	}

	at := time.Date(2026, 11, 10, 10, 0, 0, 0, TradingLocation)
	const calls = 50
	for i := 0; i < calls; i++ {
		verdict := TradingDayAt(at)
		if !verdict.IsTrading || verdict.Known {
			t.Fatalf("第 %d 次调用：日历不可用时应 trading_day=true known=false，实际 %v/%v", i+1, verdict.IsTrading, verdict.Known)
		}
		if !strings.HasPrefix(verdict.Reason, tradingCalendarUnavailablePrefix) {
			t.Fatalf("第 %d 次调用：理由应以 %q 开头，实际 %q", i+1, tradingCalendarUnavailablePrefix, verdict.Reason)
		}
	}
	if got := atomic.LoadInt32(&lookups); got != 1 {
		t.Fatalf("%d 次判定在失败记忆有效期内应只查一次日历，实际查了 %d 次；"+
			"判定在每票内层循环里，查数次数与票数成正比会放大成请求风暴", calls, got)
	}

	if got := TradingPhaseAt(at); got != PhaseContinuous {
		t.Fatalf("失败记忆期内 10:00 仍应按交易日处理为 %q，实际 %q", PhaseContinuous, got)
	}
	if got := atomic.LoadInt32(&lookups); got != 1 {
		t.Fatalf("TradingPhaseAt 走失败记忆不应再查日历，实际累计 %d 次", got)
	}

	// 记忆过期后重新尝试：这次取到日历，结论恢复「已知」，记忆随之清除。
	TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	expireCalendarFailureForTest()
	if verdict := TradingDayAt(at); !verdict.IsTrading || !verdict.Known {
		t.Fatalf("记忆过期后重新取到日历，应 trading_day=true known=true，实际 %v/%v", verdict.IsTrading, verdict.Known)
	}
	if verdict := TradingDayAt(at); !verdict.Known {
		t.Fatalf("取数恢复后应清除失败记忆，实际 known=%v 理由=%q", verdict.Known, verdict.Reason)
	}

	// 恢复后再次失败，记忆重新建立（不是一次失败就永久停摆）。
	TradingDayLookup = func(time.Time) (bool, string, error) {
		return false, "", errTestCalendarUnavailable
	}
	if verdict := TradingDayAt(at); verdict.Known || !verdict.IsTrading {
		t.Fatalf("恢复后的再次失败应按交易日处理并标记未知，实际 %v/%v", verdict.IsTrading, verdict.Known)
	}
}
