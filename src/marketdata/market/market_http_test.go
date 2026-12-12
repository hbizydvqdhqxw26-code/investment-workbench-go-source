package market

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

type marketTestTransport func(*http.Request) (*http.Response, error)

func (f marketTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestEastmoneyClistRequiresReportedTotal(t *testing.T) {
	for _, body := range []string{`{}`, `{"data":null}`, `{"data":{"total":"0"}}`, `{"rc":1,"data":{"total":0}}`} {
		var resp bkConstituentsResponse
		if err := decodeEastmoneyClist([]byte(body), &resp); err == nil {
			t.Errorf("无效响应被当成零行：%s", body)
		}
	}
	var resp bkConstituentsResponse
	if err := decodeEastmoneyClist([]byte(`{"rc":0,"data":{"total":0,"diff":[]}}`), &resp); err != nil {
		t.Errorf("来源确认零行未被接受：%v", err)
	}
}

func TestEastmoneyBoardQuoteBatchUsesMarketAndRejectsDuplicates(t *testing.T) {
	previous := msOnlineGet
	t.Cleanup(func() { msOnlineGet = previous })
	msOnlineGet = func(_ context.Context, endpoint string) ([]byte, error) {
		if !strings.Contains(endpoint, "secids=1.000001,0.000001") {
			t.Fatalf("请求证券身份不全：%s", endpoint)
		}
		return []byte(`{"data":{"diff":[{"f12":"000001","f13":1},{"f12":"000001","f13":1},{"f12":"000001","f13":2}]}}`), nil
	}
	sh, sz := 1, 0
	members := []eastmoneyBoardMember{{Code: "000001", Market: &sh}, {Code: "000001", Market: &sz}}
	rows, err := eastmoneyBoardQuoteBatch(context.Background(), members, "f12,f13")
	if len(rows) != 1 || err == nil || !strings.Contains(err.Error(), "缺 1/2") {
		t.Fatalf("重复/错市场报价被接受：rows=%s err=%v", rows, err)
	}
}

func TestMarketTrendAmountNeverAssumesMissingMarketZero(t *testing.T) {
	sh := map[string][]mtMinuteAmount{
		"2026-11-11": {{time: "09:30", amt: 10}, {time: "09:31", amt: 30}},
		"2026-11-10": {{time: "09:30", amt: 20}},
	}
	sz := map[string][]mtMinuteAmount{
		"2026-11-11": {{time: "09:30", amt: 0}},
	}
	out, err := mtMergeAmounts(sh, sz)
	if err == nil || out.TodayTotal != 10 || out.LastTime != "09:30" ||
		out.TodaySZ != 0 || out.PrevDate != "" || len(out.Prev) != 0 {
		t.Fatalf("只应保留沪深同分钟实际累计：%+v err=%v", out, err)
	}
}

func TestTencentTrendAmountsResetEachDayAndRetainZero(t *testing.T) {
	stock := gjson.Parse(`{"data":[{"date":"20261111","data":["0930 3680 1 100.25","0931 3681 2 300.50","0932 3681 2 300.50"]},{"date":"20261110","data":["1500 3663.72 3 1000.00"]}],"qt":{"sh000001":[null,null,null,null,"3680.64",null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,null,"20261112093000"]}}`)
	s, err := parseTencentMinutes(stock, "sh000001", 2)
	if err != nil || len(s.Rows) != 4 {
		t.Fatalf("rows=%v err=%v", s.Rows, err)
	}
	for i, want := range []float64{1000, 100.25, 200.25, 0} {
		if s.Rows[i].Amount == nil || *s.Rows[i].Amount != want {
			t.Errorf("第%d行成交额=%v，期望%v", i, s.Rows[i].Amount, want)
		}
	}
	if s.PreClose != 3663.72 {
		t.Fatalf("分钟仍为昨日，不能采用不同日qt昨收：pre=%v", s.PreClose)
	}
}

// 累计成交额缺失或倒退：那一分钟留空，不补 0；两市累计在那一分钟停下并报不齐，不拿半截当整条曲线。
func TestTencentTrendRejectsMissingOrDecreasingCumulativeAmount(t *testing.T) {
	for _, second := range []string{"0931 3681 2", "0931 3681 2 99.99"} {
		body := gjson.Parse(`{"data":[{"date":"20261111","data":["0930 3680 1 100.00","` + second + `"]}]}`)
		s, err := parseTencentMinutes(body, "sh000001", 1)
		if err != nil || len(s.Rows) != 2 || s.Rows[1].Amount != nil {
			t.Fatalf("rows=%+v err=%v", s.Rows, err)
		}
		if out, err := TwoMarketAmountTrend(s, s, TrendProviderTencent); err == nil || len(out.Today) != 1 {
			t.Fatalf("部分金额不能当整条曲线：today=%v err=%v", out.Today, err)
		}
	}
}

func makeRegularDayRows(day string, includeLunch, includePostClose, withAmount bool, skipClock string) []MinuteRow {
	var rows []MinuteRow
	add := func(mod int, amt float64) {
		clock := fmtClock(mod)
		if clock == skipClock {
			return
		}
		v := 10.0
		row := MinuteRow{Date: day, Time: clock, Price: 100, Volume: &v}
		if withAmount {
			a := amt
			row.Amount = &a
		}
		rows = append(rows, row)
	}
	for mod := minuteContinuousAMStart; mod <= minuteMorningClose; mod++ {
		add(mod, 100)
	}
	if includeLunch {
		add(minuteAfternoonOpen, 0)
	}
	for mod := minuteAfternoonOpen + 1; mod <= MinuteAfternoonClose; mod++ {
		add(mod, 100)
	}
	if includePostClose {
		for mod := MinuteAfternoonClose + 6; mod <= MinuteAfternoonClose+30; mod++ {
			add(mod, 0)
		}
	}
	return rows
}

func fmtClock(mod int) string {
	return string([]byte{
		byte('0' + mod/60/10), byte('0' + mod/60%10), ':',
		byte('0' + mod%60/10), byte('0' + mod%60%10),
	})
}

func TestMinuteDayCompleteChecksContinuityPostCloseAndAmount(t *testing.T) {
	const day = "2026-11-20"
	// 东财 241 分钟、腾讯 242 分钟、上交所盘后固定价格 267 分钟均完整
	for name, rows := range map[string][]MinuteRow{
		"eastmoney-241":  makeRegularDayRows(day, false, false, true, ""),
		"tencent-242":    makeRegularDayRows(day, true, false, true, ""),
		"sh-postclose":   makeRegularDayRows(day, true, true, true, ""),
	} {
		if ok, reason := MinuteDayComplete(rows, true, true); !ok {
			t.Fatalf("%s 应判完整：%s", name, reason)
		}
	}
	// 北交所无成交额：个股小分时完整，两市成交额指数不完整
	bj := makeRegularDayRows(day, true, false, false, "")
	if ok, reason := MinuteDayComplete(bj, true, false); !ok {
		t.Fatalf("北交所个股应允许无成交额：%s", reason)
	}
	if ok, _ := MinuteDayComplete(bj, true, true); ok {
		t.Fatal("要求成交额时不能接受全空成交额")
	}
	// 有尾点但中间缺分钟：不完整
	gap := makeRegularDayRows(day, true, false, true, "10:15")
	if ok, reason := MinuteDayComplete(gap, true, true); ok || !strings.Contains(reason, "10:15") {
		t.Fatalf("缺 10:15 应判不完整：ok=%v reason=%q", ok, reason)
	}
	// 盘中截到 14:55：盘中允许，收盘定稿拒绝
	full := makeRegularDayRows(day, false, false, true, "")
	half := full[:len(full)-5]
	if ok, reason := MinuteDayComplete(half, false, true); !ok {
		t.Fatalf("盘中截至 14:55 无缺段应允许：%s", reason)
	}
	if ok, _ := MinuteDayComplete(half, true, true); ok {
		t.Fatal("收盘定稿不能接受截至 14:55 的半截分时")
	}
}

func TestCrossSourceTwoMarketAmountAlignsLunchAndRejectsMissingTradingMinute(t *testing.T) {
	shTC := MinuteSeries{Code: ShanghaiCode, PreClose: 3500, Rows: append(
		makeRegularDayRows("2026-11-19", true, false, true, ""),
		makeRegularDayRows("2026-11-20", true, false, true, "")...,
	)}
	szEM := MinuteSeries{Code: ShenzhenCompositeCode, PreClose: 2000, Rows: append(
		makeRegularDayRows("2026-11-19", false, false, true, ""),
		makeRegularDayRows("2026-11-20", false, false, true, "")...,
	)}
	out, err := TwoMarketAmountTrend(shTC, szEM, TrendProviderTencent+"、"+TrendProviderEastmoney)
	if err != nil || len(out.Today) != 241 || out.TodayTotal != 241*200 || out.PrevTotal != 241*200 {
		t.Fatalf("腾讯 242 + 东财 241 应按 241 个常规交易分钟对齐：err=%v pts=%d total=%.0f prev=%.0f",
			err, len(out.Today), out.TodayTotal, out.PrevTotal)
	}
	shPostClose := shTC
	shPostClose.Rows = append(makeRegularDayRows("2026-11-19", true, true, true, ""),
		makeRegularDayRows("2026-11-20", true, true, true, "")...)
	if out, err := TwoMarketAmountTrend(shPostClose, szEM, TrendProviderTencent+"、"+TrendProviderEastmoney); err != nil ||
		out.LastTime != "15:00" || out.TodayTotal != 241*200 || out.PrevTotal != 241*200 {
		t.Fatalf("仅沪市有盘后点时保留常规时段共同累计：%+v err=%v", out, err)
	}
	// 真正缺一个常规交易分钟（10:15）：必须在缺口前停下并报错，不能跳过少算
	szGap := MinuteSeries{Code: ShenzhenCompositeCode, PreClose: 2000, Rows: makeRegularDayRows("2026-11-20", false, false, true, "10:15")}
	shOne := MinuteSeries{Code: ShanghaiCode, PreClose: 3500, Rows: makeRegularDayRows("2026-11-20", true, false, true, "")}
	bad, err := TwoMarketAmountTrend(shOne, szGap, TrendProviderTencent+"、"+TrendProviderEastmoney)
	if err == nil || bad.LastTime != "10:14" {
		t.Fatalf("缺常规分钟 10:15 必须截断报错：err=%v last=%s pts=%d", err, bad.LastTime, len(bad.Today))
	}
	// 沪深两边同时缺 10:15（昨日全天完整）：同样必须在 10:14 截断并报错，绝不能漏算一分钟继续累计到 15:00
	shBothGap := MinuteSeries{Code: ShanghaiCode, PreClose: 3500, Rows: append(
		makeRegularDayRows("2026-11-19", true, false, true, ""),
		makeRegularDayRows("2026-11-20", true, false, true, "10:15")...,
	)}
	szBothGap := MinuteSeries{Code: ShenzhenCompositeCode, PreClose: 2000, Rows: append(
		makeRegularDayRows("2026-11-19", false, false, true, ""),
		makeRegularDayRows("2026-11-20", false, false, true, "10:15")...,
	)}
	bothBad, err := TwoMarketAmountTrend(shBothGap, szBothGap, TrendProviderTencent)
	if err == nil || bothBad.LastTime != "10:14" || len(bothBad.Today) != 45 {
		t.Fatalf("沪深同时缺 10:15 必须在 10:14 截断报错：err=%v last=%s pts=%d total=%.0f",
			err, bothBad.LastTime, len(bothBad.Today), bothBad.TodayTotal)
	}
}

func TestEastmoneyTrendsHostBudgetSplitAndNoVolatileTimestamp(t *testing.T) {
	Trends2HostIndex.Store(0)
	var seen []string
	restore := UseSourceGetter(func(ctx context.Context, endpoint, _ string) ([]byte, error) {
		seen = append(seen, endpoint)
		if strings.Contains(endpoint, "_=") {
			t.Errorf("东财 trends2 URL 不应再带易变毫秒参数：%s", endpoint)
		}
		if strings.Contains(endpoint, "push2his") {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []byte(`{"data":{"preClose":100,"trends":["2026-11-20 09:30,101,10,1000"]}}`), nil
	})
	t.Cleanup(restore)
	ctx, cancel := context.WithTimeout(context.Background(), 200*1e6) // 200ms
	defer cancel()
	s, err := FetchEastmoneyMinutes(ctx, ShanghaiCode, 1)
	if err != nil || len(s.Rows) != 1 || len(seen) != 2 {
		t.Fatalf("首域挂住时应在单源预算内切到备域：err=%v rows=%d seen=%v", err, len(s.Rows), seen)
	}
}
