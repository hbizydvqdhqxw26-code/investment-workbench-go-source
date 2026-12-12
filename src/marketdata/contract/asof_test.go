package contract

import "testing"

// 月日推年份的边界（C01）：回退后比锚点早 31 天以上按未知处理，正好 31 天仍有效。
// date 只有日期时锚点取当天 00:00:00；ref 是完整时刻就按那个时刻算。
func TestNormalizeAsOfMonthDayWindow(t *testing.T) {
	cases := []struct {
		name      string
		raw, date string
		ref       string
		want      string
		ok        bool
	}{
		{"date 锚点，早约 363 天 → 未知", "01-02 09:00:00", "2026-12-31", "", "", false},
		{"date 锚点，正好 31 天 → 有效", "11-30 00:00:00", "2026-12-31", "", "2026-11-30 00:00:00", true},
		{"date 锚点，31 天零 1 秒 → 未知", "11-29 23:59:59", "2026-12-31", "", "", false},
		{"date 锚点，早 30 天 9 小时 → 有效", "11-30 15:00:00", "2026-12-31", "", "2026-11-30 15:00:00", true},
		{"ref 锚点，回退后早 364 天 → 未知", "12-31 15:00:00", "2027-01-02", "2026-12-30 09:00:00", "", false},
		{"ref 优先，回退后只早 2 天 → 有效", "12-31 15:00:00", "", "2027-01-02 09:00:00", "2026-12-31 15:00:00", true},
	}
	for _, c := range cases {
		got, ok := NormalizeAsOf(c.raw, c.date, c.ref)
		if got != c.want || ok != c.ok {
			t.Errorf("%s：NormalizeAsOf(%q, %q, %q) = (%q, %v)，期望 (%q, %v)",
				c.name, c.raw, c.date, c.ref, got, ok, c.want, c.ok)
		}
	}
}

// 四条原因逐字对（C01），空值与占位符是「源没给」不产生原因。
func TestNormalizeAsOfDetailReasons(t *testing.T) {
	cases := []struct {
		name      string
		raw, date string
		ref       string
		want      AsOfReason
	}{
		{"只有时刻、源没给日期", "16:14:36", "", "", AsOfReasonClockOnly},
		{"只有月日、ref 与 date 都推不出年份", "12-31 15:00:00", "", "", AsOfReasonMonthDayNoAnchor},
		{"月日与锚点对不上（早 363 天）", "01-02 09:00:00", "2026-12-31", "", AsOfReasonMonthDayMismatch},
		{"月日与锚点对不上（31 天零 1 秒）", "11-29 23:59:59", "2026-12-31", "", AsOfReasonMonthDayMismatch},
		{"格式不认识", "收盘", "", "", AsOfReasonUnknownFormat},
		{"空串是源没给，不是认不出", "", "", "", ""},
		{"占位符是源没给，不是认不出", "--", "", "", ""},
	}
	for _, c := range cases {
		got, reason, ok := NormalizeAsOfDetail(c.raw, c.date, c.ref)
		if ok || got != "" || reason != c.want {
			t.Errorf("%s：NormalizeAsOfDetail(%q, %q, %q) = (%q, %q, %v)，期望 (\"\", %q, false)",
				c.name, c.raw, c.date, c.ref, got, reason, ok, c.want)
		}
	}
	// 认得出时不给原因。
	if v, reason, ok := NormalizeAsOfDetail("2026-11-10 15:00:00", "", ""); !ok || reason != "" || v != "2026-11-10 15:00:00" {
		t.Errorf("合法时点 = (%q, %q, %v)", v, reason, ok)
	}
}

// note 片段逐字对：空 note 就是一句，已有说明用「；」接。
func TestAsOfNote(t *testing.T) {
	if got, want := AsOfNote("", " 收盘 ", AsOfReasonUnknownFormat), "as_of 未识别：收盘（格式不认识）"; got != want {
		t.Errorf("空 note = %q，期望 %q", got, want)
	}
	if got, want := AsOfNote("源没给出行情时间", "16:14:36", AsOfReasonClockOnly),
		"源没给出行情时间；as_of 未识别：16:14:36（只有时刻，源没给日期）"; got != want {
		t.Errorf("已有 note = %q，期望 %q", got, want)
	}
	if got := AsOfNote("原 note", "", ""); got != "原 note" {
		t.Errorf("没有原因时 note 不该变：%q", got)
	}
}
