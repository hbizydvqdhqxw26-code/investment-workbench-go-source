package market

import (
	"math"
	"strings"
	"testing"
)

// Cropped paid TickFlow 1m batch response recorded on 2026-11-23. The dates,
// closing prices and per-minute volume and amount values are real.
const tickFlowIndexMinuteFixture = `{"data":{
	"000001.SH":{
		"timestamp":[1795071600000,1795158000000,1795397400000,1795397460000],
		"close":[3577.617,3533.793,3503.5227000000004,3482.4739999999997],
		"volume":[5798322,7640181,6734931,17968644],
		"amount":[8573414071.0,11001566261.0,8350370854.5,24685316411.0]
	},
	"399106.SZ":{
		"timestamp":[1795071600000,1795158000000,1795397400000,1795397460000],
		"close":[1997.544,1924.897,1902.2332,1903.2459999999992],
		"volume":[5349270,6941071,6724378,23435274],
		"amount":[7075888472.0,8673601340.0,7735550104.652,28903652271.414997]
	}
}}`

var tickFlowMinuteTradingDays = []string{"2026-11-23", "2026-11-20", "2026-11-19"}

func TestTickFlowIndexMinuteUsesExchangeDatesAndNativeAmounts(t *testing.T) {
	raw := []byte(tickFlowIndexMinuteFixture)
	sh, err := parseTickFlowIndexMinutes(raw, ShanghaiCode, tickFlowMinuteTradingDays)
	if err != nil {
		t.Fatal(err)
	}
	sz, err := parseTickFlowIndexMinutes(raw, ShenzhenCompositeCode, tickFlowMinuteTradingDays)
	if err != nil {
		t.Fatal(err)
	}
	if sh.Code != ShanghaiCode || sh.PreClose != 3533.793 || sz.PreClose != 1924.897 {
		t.Fatalf("wrong index identity or previous close: SH=%+v SZ=%+v", sh, sz)
	}
	row := sh.Rows[2]
	if row.Date != "2026-11-23" || row.Time != "09:30" || row.Price != 3503.5227000000004 ||
		row.Volume == nil || *row.Volume != 6734931 || row.Amount == nil || *row.Amount != 8350370854.5 {
		t.Fatalf("wrong opening minute: %+v", row)
	}
	amount, err := TwoMarketAmountTrend(sh, sz, "TickFlow")
	if err != ErrTrendPreviousIncomplete { // The cropped sample omits almost all previous-day minutes.
		t.Fatalf("unexpected amount result: %+v %v", amount, err)
	}
	if amount.TodayDate != "2026-11-23" || amount.LastTime != "09:31" || len(amount.Today) != 2 ||
		math.Abs(amount.Today[0].Cum-16085920959.152) > .01 ||
		math.Abs(amount.TodayTotal-69674889641.567) > .01 {
		t.Fatalf("same-minute increment amounts were not accumulated: %+v", amount)
	}
}

func TestTickFlowIndexMinuteRejectsWrongIdentityAndDates(t *testing.T) {
	for _, tc := range []struct {
		name, code, body string
		days             []string
	}{
		{"wrong index", "sh000688", tickFlowIndexMinuteFixture, tickFlowMinuteTradingDays},
		{"earlier than requested", ShanghaiCode, tickFlowIndexMinuteFixture, []string{"2026-11-24", "2026-11-23", "2026-11-20"}},
		{"later than requested", ShanghaiCode, tickFlowIndexMinuteFixture, []string{"2026-11-20", "2026-11-19", "2026-11-18"}},
		{"unexpected trading date", ShanghaiCode, tickFlowIndexMinuteFixture, []string{"2026-11-23", "2026-11-19", "2026-11-18"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseTickFlowIndexMinutes([]byte(tc.body), tc.code, tc.days); err == nil {
				t.Fatal("accepted mismatched native TickFlow response")
			}
		})
	}
}

func TestTickFlowIndexMinuteKeepsGoodRowsAndIgnoresMisalignedOptionalColumn(t *testing.T) {
	raw := strings.Replace(tickFlowIndexMinuteFixture, "1795071600000", "1795071600001", 1)
	raw = strings.Replace(raw, "8573414071.0,11001566261.0,8350370854.5,24685316411.0",
		"8573414071.0,11001566261.0,8350370854.5", 1)
	sh, err := parseTickFlowIndexMinutes([]byte(raw), ShanghaiCode, tickFlowMinuteTradingDays)
	if err != nil || sh.PreClose != 3533.793 || len(sh.Rows) != 3 || sh.Rows[2].Time != "09:31" ||
		sh.Rows[2].Price <= 0 || sh.Rows[2].Volume == nil {
		t.Fatalf("坏历史点和可选字段不齐不应阻断当日行情：%+v err=%v", sh, err)
	}
	for _, row := range sh.Rows {
		if row.Amount != nil {
			t.Fatalf("长度不匹配的数组无法按行配对：%+v", row)
		}
	}
}

func TestTickFlowIndexMinuteKeepsMissingAmountAndCloseMissing(t *testing.T) {
	raw := strings.Replace(tickFlowIndexMinuteFixture, "8350370854.5,24685316411.0", "null,0", 1)
	raw = strings.Replace(raw, "1795158000000", "1795157940000", 1) // 14:59 is not a verified close.
	sh, err := parseTickFlowIndexMinutes([]byte(raw), ShanghaiCode, tickFlowMinuteTradingDays)
	if err != nil {
		t.Fatal(err)
	}
	if sh.PreClose != 0 || sh.Rows[2].Amount != nil || sh.Rows[3].Amount == nil || *sh.Rows[3].Amount != 0 {
		t.Fatalf("missing amount or previous close was fabricated: %+v", sh)
	}
	if ok, _ := MinuteDayComplete(sh.DayRows("2026-11-23"), false, true); ok {
		t.Fatal("missing opening amount qualified as complete")
	}
}
