package screener

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestStudyHistoryAttachesCapitalOffline(t *testing.T) {
	restore := sources.Use(resolve.NewMemStore())
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{{Date: day, Market: "sh", Code: "600001", Name: "测试", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 10000, AmountYuan: 100000}}, nil
	}
	for _, day := range []string{"2026-11-18", "2026-11-19", "2026-11-20"} {
		if _, err := sources.TDXDay(context.Background(), day, true); err != nil {
			t.Fatal(err)
		}
	}
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected network fetch %s", day)
		return nil, nil
	}
	clock := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})
	program, err := Compile("turnover >= 5 and float_mv == 1000000")
	if err != nil {
		t.Fatal(err)
	}
	opts := StudyOptions{StartDate: "2026-11-18", EndDate: "2026-11-19", CooldownDays: 1, Horizons: []int{1}, ShareCapital: map[string]map[string]market.ShareCapital{
		"sh600001": {"2026-11-18": {Float: 100000, Total: 200000}, "2026-11-20": {Float: 1, Total: 1}},
	}}
	result, err := StudyHistory(context.Background(), clock, []*Program{program}, opts, 5)
	if err != nil {
		t.Fatal(err)
	}
	if result.RawSignals != 1 || result.Hits[0].SignalDate != "2026-11-18" {
		t.Fatalf("point-in-time attachment: %+v", result)
	}
	opts.ShareCapital = nil
	if _, err := StudyHistory(context.Background(), clock, []*Program{program}, opts, 5); err == nil || !strings.Contains(err.Error(), "gbbq") {
		t.Fatalf("missing historical capital: %v", err)
	}
}

func makeStudyDates(n int) []string {
	out := make([]string, n)
	// 生成连续人工交易日（2026-01-01 起按单调日期编号）
	y, m, d := 2026, 1, 2
	daysInMonth := []int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	for i := 0; i < n; i++ {
		out[i] = fmt.Sprintf("%04d-%02d-%02d", y, m, d)
		d++
		if d > daysInMonth[m] {
			d = 1
			m++
			if m > 12 {
				m = 1
				y++
			}
		}
	}
	return out
}

func TestRunStudyHistoricalCapitalAndSnapshotRejection(t *testing.T) {
	panel, capital := capitalFixture(AdjustNone)
	s := panel.ByCode["sh600001"]
	s.Scalars = map[string]float64{"turnover": 99, "float_mv": 1, "pe_ttm": 10, "main_net": 10}
	p, err := Compile("turnover >= 5 and float_mv <= 5000000000")
	if err != nil {
		t.Fatal(err)
	}
	opts := StudyOptions{CooldownDays: 1, Horizons: []int{1}}
	if _, err := RunStudy(panel, []*Program{p}, opts); err == nil || !strings.Contains(err.Error(), "gbbq") {
		t.Fatalf("missing-capital error: %v", err)
	}
	AttachShareCapital(panel, capital)
	result, err := RunStudy(panel, []*Program{p}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.RawSignals != 2 || result.DedupSignals != 2 {
		t.Fatalf("expected two historical signals, got %+v", result)
	}
	for _, hit := range result.Hits {
		if hit.SignalDate == s.Dates[2] {
			t.Fatal("today's scalar filled historical capital gap")
		}
	}
	for _, expression := range []string{"pe_ttm > 0", "main_net > 0", "turnover >= 5 and pb > 0", "chip_profit_ratio > 0"} {
		p, err := Compile(expression)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RunStudy(panel, []*Program{p}, opts); err == nil || !strings.Contains(err.Error(), "快照") {
			t.Fatalf("accepted snapshot %s: %v", expression, err)
		}
	}
}

func TestRunStudyCapitalWindowAndFutureInvariance(t *testing.T) {
	s := derivedFixture(30)
	s.FloatMV, s.TotalMV = make([]float64, 30), make([]float64, 30)
	for i := range s.Turnover {
		s.Turnover[i], s.FloatMV[i], s.TotalMV[i] = 2, 1000000, 2000000
	}
	s.Turnover[10], s.Turnover[11] = 8, 9
	panel := &Panel{ByCode: map[string]*Series{s.Code: s}}
	p, err := Compile("ref(turnover, 1) >= 8 and turnover >= 9")
	if err != nil {
		t.Fatal(err)
	}
	opts := StudyOptions{StartDate: s.Dates[0], EndDate: s.Dates[15], CooldownDays: 1, Horizons: []int{1}}
	result, err := RunStudy(panel, []*Program{p}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.RawSignals != 1 || result.Hits[0].SignalDate != s.Dates[11] {
		t.Fatalf("capital window lost date alignment: %+v", result)
	}
	for i := 16; i < s.Len(); i++ {
		s.Turnover[i], s.FloatMV[i], s.TotalMV[i], s.PrevClose[i] = 100, 1, 1, 1
	}
	s.Scalars = map[string]float64{"turnover": 100}
	after, err := RunStudy(panel, []*Program{p}, opts)
	if err != nil || after.RawSignals != result.RawSignals || after.Hits[0].SignalDate != result.Hits[0].SignalDate {
		t.Fatalf("future facts leaked: %+v %v", after, err)
	}
}

// 场景 1/2/3 结构化命中依据验证：
// 1. exist(in_zt, 10) -> 精确指出哪天涨停、距今几日、涨幅与 TriggerDate；
// 2. 自定义底确认 -> 精确指出底点日与确认日的价格对比；
// 3. MA5/MA20 金叉 + 放量 1.5 倍 + MACD -> 1.5 倍入选并给出精确 MA/倍量/DIF/DEA，改成 1.4 倍排除。
func TestEvalEvidence_ThreeCoreScenarios(t *testing.T) {
	dates := makeStudyDates(90)

	t.Run("场景1_近10日有涨停", func(t *testing.T) {
		var slices []DaySlice
		prevC := 10.0
		for i, d := range dates[:20] {
			c := prevC * 1.005
			if i == 13 { // 距离末日(19)为 6 根
				c = math.Round(prevC*1.10*100) / 100
			}
			slices = append(slices, DaySlice{
				Date: d,
				Rows: []market.TDXDailyRow{
					{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: prevC, High: c, Low: prevC, Close: c, PrevClose: prevC, Volume: 100000, AmountYuan: c * 100000},
				},
			})
			prevC = c
		}
		panel := BuildPanel(slices, AdjustQFQ)
		prog, err := Compile("exist(in_zt, 10)")
		if err != nil {
			t.Fatal(err)
		}
		out, ev := prog.EvalEvidenceAtDate(panel.ByCode["sh600519"], dates[19])
		if out != EvalHit || ev == nil {
			t.Fatalf("expected hit with evidence, got out=%v ev=%+v", out, ev)
		}
		if ev.TriggerDate != dates[13] || ev.TriggerBar != 6 {
			t.Fatalf("expected triggerDate=%s bar=6, got date=%s bar=%d", dates[13], ev.TriggerDate, ev.TriggerBar)
		}
		if !strings.Contains(ev.Summary, dates[13]) || !strings.Contains(ev.Summary, "涨停") {
			t.Fatalf("summary must contain ZT date and 涨停: %q", ev.Summary)
		}
	})

	t.Run("场景2_自定义底确认", func(t *testing.T) {
		// 17 日低 12.40，18 日低 12.00 高 12.50，19 日低 12.20 收 12.80 (> 18日高 12.50)
		var slices []DaySlice
		for i, d := range dates[:20] {
			o, h, l, c, pc := 13.0, 13.2, 12.8, 13.0, 13.0
			switch i {
			case 17:
				o, h, l, c, pc = 12.8, 12.9, 12.40, 12.5, 13.0
			case 18:
				o, h, l, c, pc = 12.4, 12.50, 12.00, 12.2, 12.5
			case 19:
				o, h, l, c, pc = 12.3, 12.90, 12.20, 12.80, 12.2
			}
			slices = append(slices, DaySlice{
				Date: d,
				Rows: []market.TDXDailyRow{
					{Date: d, Market: "sz", Code: "000001", Name: "平安银行", Open: o, High: h, Low: l, Close: c, PrevClose: pc, Volume: 200000, AmountYuan: c * 200000},
				},
			})
		}
		panel := BuildPanel(slices, AdjustQFQ)
		prog, err := Compile("ref(low, 1) < ref(low, 2) and ref(low, 1) < low and close > ref(high, 1)")
		if err != nil {
			t.Fatal(err)
		}
		out, ev := prog.EvalEvidenceAtDate(panel.ByCode["sz000001"], dates[19])
		if out != EvalHit || ev == nil {
			t.Fatalf("expected bottom confirmation hit, got out=%v ev=%+v", out, ev)
		}
		if !strings.Contains(ev.Summary, "12.00") || !strings.Contains(ev.Summary, "12.80") || !strings.Contains(ev.Summary, "12.50") {
			t.Fatalf("bottom confirmation evidence missing key prices: %q", ev.Summary)
		}
		foundBottomBar := false
		for _, kb := range ev.KeyBars {
			if kb.Date == dates[18] {
				foundBottomBar = true
			}
		}
		if !foundBottomBar {
			t.Fatalf("expected keyBars to include bottom bar %s, got %+v", dates[18], ev.KeyBars)
		}
	})

	t.Run("场景3_均线金叉_放量倍数边界_MACD", func(t *testing.T) {
		// 构造前 75 天先缓跌后企稳，最后一天大阳放量实现 MA5 上穿 MA20 且 DIF > DEA，且当日量恰好为 20 日均量的 ~1.48 倍（满足 >=1.4，不满足 >=1.5）
		// 再测把当日量提高到 1.6 倍：满足 >=1.5。
		buildVolSeries := func(lastVol float64) *Series {
			var slices []DaySlice
			closes := make([]float64, 90)
			for i := 0; i < 60; i++ {
				closes[i] = 20.0 - float64(i)*0.08 // 下跌至 15.28
			}
			for i := 60; i < 89; i++ {
				closes[i] = 15.20 + float64(i-60)*0.02 // 缓慢抬升，MA5 仍略低于 MA20
			}
			// 压低 85..88 使 88 日 MA5 明确低于 MA20，89 日大涨使 MA5 上穿 MA20 且 DIF > DEA
			closes[85] = 15.30
			closes[86] = 15.25
			closes[87] = 15.20
			closes[88] = 15.15
			closes[89] = 17.50
			for i, d := range dates {
				pc := closes[i]
				if i > 0 {
					pc = closes[i-1]
				}
				v := 100000.0 // 1000 手
				if i == 89 {
					v = lastVol
				}
				slices = append(slices, DaySlice{
					Date: d,
					Rows: []market.TDXDailyRow{
						{Date: d, Market: "sh", Code: "600036", Name: "招商银行", Open: pc, High: closes[i], Low: math.Min(pc, closes[i]), Close: closes[i], PrevClose: pc, Volume: uint64(v), AmountYuan: closes[i] * v},
					},
				})
			}
			return BuildPanel(slices, AdjustQFQ).ByCode["sh600036"]
		}

		// 若昨日均量=1000手，今日 1450 手 -> 20日均量=(19*1000+1450)/20=1022.5手 -> 倍数 1.418x (<1.5, >=1.4)
		// 今日 1600 手 -> 20日均量=(19*1000+1600)/20=1030手 -> 倍数 1.553x (>=1.5)
		prog15, err := Compile("cross(ma(close, 5), ma(close, 20)) and volume >= ma(volume, 20) * 1.5 and macd_dif() > macd_dea()")
		if err != nil {
			t.Fatal(err)
		}
		prog14, err := Compile("cross(ma(close, 5), ma(close, 20)) and volume >= ma(volume, 20) * 1.4 and macd_dif() > macd_dea()")
		if err != nil {
			t.Fatal(err)
		}

		s145 := buildVolSeries(145000) // 1450 手 -> 1.42x
		if out := prog15.EvalAtDate(s145, dates[89]); out != EvalMiss {
			t.Fatalf("1.42x volume must NOT pass 1.5x threshold, got %v", out)
		}
		if out := prog14.EvalAtDate(s145, dates[89]); out != EvalHit {
			t.Fatalf("1.42x volume must pass 1.4x threshold, got %v", out)
		}

		s160 := buildVolSeries(160000) // 1600 手 -> 1.55x
		out, ev := prog15.EvalEvidenceAtDate(s160, dates[89])
		if out != EvalHit || ev == nil {
			t.Fatalf("1.55x volume must hit 1.5x rule with evidence, got out=%v ev=%+v", out, ev)
		}
		if !strings.Contains(ev.Summary, "上穿") || !strings.Contains(ev.Summary, "1.55倍") || !strings.Contains(ev.Summary, "DIF") {
			t.Fatalf("evidence must include crossover, exact volume ratio 1.55x, and MACD DIF/DEA: %q", ev.Summary)
		}
	})
}

// 回放日定点前复权不变性验证：
// 股票在第 10 日实盘收 25 元（命中 close >= 20）；第 15 日发生 10 送 10 除权（股价腰斩至 12.5 元）。
// 若用全局前复权，第 10 日会被压成 12.5 元而漏选；
// 使用定点前复权（锚定回放日），第 10 日仍按 25 元命中，且持有期跨过第 15 日除权时收益按全收益准确还原（不误算为 -50%）。
func TestRunStudy_PointInTimeQFQAndDividendAdjustedReturn(t *testing.T) {
	dates := makeStudyDates(30)
	var slices []DaySlice
	for i, d := range dates {
		var o, h, l, c, pc float64
		switch {
		case i < 10:
			o, h, l, c, pc = 18.0, 18.5, 17.8, 18.0, 18.0
		case i == 10:
			// 信号日：突破至 25 元（命中 close >= 20）
			o, h, l, c, pc = 20.0, 25.0, 20.0, 25.0, 18.0
		case i > 10 && i < 15:
			// 除权前稳步在 25 元（T+1 开盘 25 元买入）
			o, h, l, c, pc = 25.0, 25.5, 24.8, 25.0, 25.0
		case i == 15:
			// 第 15 日 10 送 10 除权：PrevClose=12.5（相对前收 25 腰斩），当日再涨 10% 至 13.75
			o, h, l, c, pc = 12.5, 13.75, 12.5, 13.75, 12.5
		default:
			// 除权后维持 13.75（相对买入价 25 实际盈利 +10%）
			o, h, l, c, pc = 13.75, 13.8, 13.7, 13.75, 13.75
		}
		slices = append(slices, DaySlice{
			Date: d,
			Rows: []market.TDXDailyRow{
				{Date: d, Market: "sh", Code: "600519", Name: "除权样本", Open: o, High: h, Low: l, Close: c, PrevClose: pc, Volume: 100000, AmountYuan: c * 100000},
			},
		})
	}

	rawPanel := BuildPanel(slices, AdjustNone)
	prog, err := Compile("close >= 20 and ref(close, 1) < 20")
	if err != nil {
		t.Fatal(err)
	}

	res, err := RunStudy(rawPanel, []*Program{prog}, StudyOptions{
		CooldownDays: 10,
		Horizons:     []int{1, 5},
	})
	if err != nil {
		t.Fatalf("RunStudy failed: %v", err)
	}
	if res.RawSignals != 1 || res.DedupSignals != 1 || res.TradableSignals != 1 {
		t.Fatalf("post-signal split MUST NOT erase historical hit on day 10: raw=%d dedup=%d tradable=%d",
			res.RawSignals, res.DedupSignals, res.TradableSignals)
	}
	if len(res.Hits) != 1 || res.Hits[0].SignalDate != dates[10] || res.Hits[0].SignalClose != 25.0 {
		t.Fatalf("unexpected hit: %+v", res.Hits)
	}
	// T+1 = day 11 (open=25); +5d = day 16 (raw close=13.75, hfqFactor=2.0 -> adjExit=27.5 -> +10.00%)
	ret5, ok := res.Hits[0].Returns[5]
	if !ok || math.Abs(ret5-10.0) > 0.05 {
		t.Fatalf("expected dividend-adjusted 5d return +10.00%%, got %.2f%% (ok=%v)", ret5, ok)
	}
}

// 冷却去重与 T+1 可交易性过滤验证：
// 1. 同股在冷却期内连续命中只记 1 次去重信号；
// 2. T+1 一字涨停开盘与 T+1 缺行各自归为不可买和待验证，均保留命中。
func TestRunStudy_CooldownDedupAndTradabilityFilter(t *testing.T) {
	dates := makeStudyDates(25)
	var slices []DaySlice
	for i, d := range dates {
		rows := []market.TDXDailyRow{}
		// 股票 A（sh600001）：第 5、6、7 日连续满足 close >= 15，冷却 5 日 -> 只取第 5 日，第 10 日再次满足可入第 2 条
		cA := 10.0
		if i == 5 || i == 6 || i == 7 || i == 10 {
			cA = 16.0
		}
		pcA := 10.0
		if i > 0 && (i-1 == 5 || i-1 == 6 || i-1 == 7 || i-1 == 10) {
			pcA = 16.0
		}
		rows = append(rows, market.TDXDailyRow{
			Date: d, Market: "sh", Code: "600001", Name: "冷却样本",
			Open: cA, High: cA, Low: cA, Close: cA, PrevClose: pcA, Volume: 100000, AmountYuan: cA * 100000,
		})

		// 股票 B（sh600002）：第 5 日满足 close >= 15，但第 6 日（T+1）一字涨停开盘 -> 不可买入
		if i == 6 {
			rows = append(rows, market.TDXDailyRow{
				Date: d, Market: "sh", Code: "600002", Name: "一字板样本",
				Open: 17.60, High: 17.60, Low: 17.60, Close: 17.60, PrevClose: 16.0, Volume: 10000, AmountYuan: 176000,
			})
		} else {
			cB := 10.0
			if i == 5 {
				cB = 16.0
			}
			rows = append(rows, market.TDXDailyRow{
				Date: d, Market: "sh", Code: "600002", Name: "一字板样本",
				Open: cB, High: cB, Low: cB, Close: cB, PrevClose: 10.0, Volume: 100000, AmountYuan: cB * 100000,
			})
		}

		// 股票 C（sh600003）：第 5 日满足 close >= 15，但第 6 日（T+1）缺行 -> 待验证
		if i != 6 {
			cC := 10.0
			if i == 5 {
				cC = 16.0
			}
			rows = append(rows, market.TDXDailyRow{
				Date: d, Market: "sh", Code: "600003", Name: "缺行样本",
				Open: cC, High: cC, Low: cC, Close: cC, PrevClose: 10.0, Volume: 100000, AmountYuan: cC * 100000,
			})
		}

		slices = append(slices, DaySlice{Date: d, Rows: rows})
	}

	rawPanel := BuildPanel(slices, AdjustNone)
	prog, err := Compile("close >= 15")
	if err != nil {
		t.Fatal(err)
	}
	res, err := RunStudy(rawPanel, []*Program{prog}, StudyOptions{
		CooldownDays: 5,
		Horizons:     []int{1, 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A 留下两条可入场信号，B 一条不可入场，C 一条待验证。
	if res.DedupSignals != 4 || res.TradableSignals != 2 || res.UntradableCount != 1 || res.PendingCount != 1 {
		t.Fatalf("expected dedup=4, tradable=2, untradable=1, pending=1, got %+v", res)
	}
	for _, h := range res.Hits {
		if h.Code == "sh600002" && (h.Tradable || !strings.Contains(h.UntradableReason, "涨停")) {
			t.Fatalf("one-word limit-up on T+1 must be marked untradable: %+v", h)
		}
		if h.Code == "sh600003" && (h.Tradable || !h.EntryPending || h.UntradableReason != "") {
			t.Fatalf("missing T+1 quote must remain pending: %+v", h)
		}
	}
}

// 板块过滤绝不污染全市场等权基准：
// 同日主板（+10%）与创业板（-10%）各 1 只，全市场 1 日等权基准必为 0.00%；
// 仅回放创业板时，MarketMeanPct 仍必为全市场 0.00%（不得变成 -10.00%），ExcessMeanPct 必为 -10.00%。
func TestRunStudy_BoardFilterPreservesFullMarketBenchmark(t *testing.T) {
	dates := makeStudyDates(6)
	var slices []DaySlice
	for i, d := range dates {
		openA, closeA := 10.0, 10.0
		openB, closeB := 10.0, 10.0
		switch i {
		case 2:
			closeA, closeB = 15.0, 15.0
		case 3:
			openA, closeA = 10.0, 10.0
			openB, closeB = 10.0, 10.0
		case 4:
			openA, closeA = 10.0, 11.0
			openB, closeB = 10.0, 9.0
		}
		slices = append(slices, DaySlice{
			Date: d,
			Rows: []market.TDXDailyRow{
				{Date: d, Market: "sh", Code: "600519", Name: "主板样本", Open: openA, High: math.Max(openA, closeA), Low: math.Min(openA, closeA), Close: closeA, PrevClose: 10.0, Volume: 100000, AmountYuan: closeA * 100000},
				{Date: d, Market: "sz", Code: "300001", Name: "创业板样本", Open: openB, High: math.Max(openB, closeB), Low: math.Min(openB, closeB), Close: closeB, PrevClose: 10.0, Volume: 100000, AmountYuan: closeB * 100000},
			},
		})
	}
	rawPanel := BuildPanel(slices, AdjustNone)
	prog, err := Compile("close >= 15")
	if err != nil {
		t.Fatal(err)
	}
	resAll, err := RunStudy(rawPanel, []*Program{prog}, StudyOptions{
		StartDate:    dates[2],
		EndDate:      dates[2],
		CooldownDays: 10,
		Horizons:     []int{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	resCYB, err := RunStudy(rawPanel, []*Program{prog}, StudyOptions{
		StartDate:    dates[2],
		EndDate:      dates[2],
		CooldownDays: 10,
		Horizons:     []int{1},
		MatchStock: func(code string) bool {
			return code == "sz300001"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resAll.Horizons[0].MarketMeanPct != 0.0 || resCYB.Horizons[0].MarketMeanPct != 0.0 {
		t.Fatalf("board filter corrupted full-market benchmark: all=%.2f%% cyb=%.2f%%", resAll.Horizons[0].MarketMeanPct, resCYB.Horizons[0].MarketMeanPct)
	}
	if resCYB.UniverseCount != 1 || resCYB.TradableSignals != 1 || resCYB.Horizons[0].MeanPct != -10.0 || resCYB.Horizons[0].ExcessMeanPct != -10.0 {
		t.Fatalf("unexpected cyb study stats: universe=%d tradable=%d stat=%+v", resCYB.UniverseCount, resCYB.TradableSignals, resCYB.Horizons[0])
	}
}

func TestRunStudy_EntryUsesEntryDaySTEvenAfterRename(t *testing.T) {
	const signal, entry, exit = "2026-06-15", "2026-06-16", "2026-06-17"
	slices := []DaySlice{
		{Date: signal, Rows: []market.TDXDailyRow{
			{Date: signal, Market: "sh", Code: "600001", Name: "ST Sample", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 100000},
		}},
		{Date: entry, Rows: []market.TDXDailyRow{
			{Date: entry, Market: "sh", Code: "600001", Name: "ST Sample", Open: 10.5, High: 10.5, Low: 10.1, Close: 10.1, PrevClose: 10, Volume: 100000},
		}},
		{Date: exit, Rows: []market.TDXDailyRow{
			{Date: exit, Market: "sh", Code: "600001", Name: "Sample", Open: 10.1, High: 11, Low: 10.1, Close: 11, PrevClose: 10.1, Volume: 100000},
		}},
	}
	prog, err := Compile("close >= 10")
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunStudy(BuildPanel(slices, AdjustNone), []*Program{prog}, StudyOptions{StartDate: signal, EndDate: signal, Horizons: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if result.RawSignals != 1 || result.UntradableCount != 1 || result.TradableSignals != 0 || result.Horizons[0].Samples != 0 {
		t.Fatalf("entry-day ST opening limit must exclude the trade and its return: %+v", result)
	}
}

func TestRunStudyDoesNotConfuseCalendarLengthWithStockWarmup(t *testing.T) {
	dates := makeStudyDates(90)
	var archived []DaySlice
	for _, date := range dates[30:] {
		closePrice := 10 + float64(len(archived))*0.1
		archived = append(archived, DaySlice{Date: date, Rows: []market.TDXDailyRow{{
			Date: date, Market: "sh", Code: "600519", Name: "样本",
			Open: closePrice, High: closePrice, Low: closePrice, Close: closePrice,
			PrevClose: closePrice - 0.1, Volume: 100000,
		}}})
	}
	panel := BuildPanelWithCalendar(dates, archived, AdjustNone)
	signalDate := dates[88]
	prog, err := Compile("macd_dea() > 0")
	if err != nil {
		t.Fatal(err)
	}
	stock := panel.ByCode["sh600519"]
	if hit, _ := prog.EvalEvidenceAtDate(stock.PointInTimeQFQ(stock.Len()-2, prog.RequiredBars()), signalDate); hit != EvalHit {
		t.Fatalf("current-day formula must hit on the 59 available bars, got %v", hit)
	}

	study, err := RunStudy(panel, []*Program{prog}, StudyOptions{StartDate: signalDate, EndDate: signalDate, Horizons: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if study.RawSignals != 1 || len(study.Hits) != 1 || study.Hits[0].SignalDate != signalDate {
		t.Fatalf("extra calendar dates before the first quote must not suppress a valid hit: %+v", study)
	}
	if !strings.Contains(study.WarmupWarning, "59") || !strings.Contains(study.WarmupWarning, "87") {
		t.Fatalf("explain the shorter archive warmup using actual available dates: %q", study.WarmupWarning)
	}
}

func TestRunStudyUsesTheEntryDaysListingMarker(t *testing.T) {
	const signal, entry, exit = "2026-11-10", "2026-11-11", "2026-11-12"
	panel := BuildPanel([]DaySlice{
		{Date: signal, Rows: []market.TDXDailyRow{
			{Date: signal, Market: "sh", Code: "688827", Name: "N样本", Open: 13, High: 13, Low: 13, Close: 13, PrevClose: 10, Volume: 100000},
		}},
		{Date: entry, Rows: []market.TDXDailyRow{
			{Date: entry, Market: "sh", Code: "688827", Name: "C样本", Open: 16, High: 17, Low: 16, Close: 17, PrevClose: 13, Volume: 100000},
		}},
		{Date: exit, Rows: []market.TDXDailyRow{
			{Date: exit, Market: "sh", Code: "688827", Name: "C样本", Open: 17, High: 18, Low: 17, Close: 18, PrevClose: 17, Volume: 100000},
		}},
	}, AdjustNone)
	stock := panel.ByCode["sh688827"]
	for i, flag := range stock.IsZT {
		if flag != 0 {
			t.Fatalf("new listing day %s must not count as a limit-up, flag = %v", stock.Dates[i], flag)
		}
	}
	prog, err := Compile("close > 10")
	if err != nil {
		t.Fatal(err)
	}
	result, err := RunStudy(panel, []*Program{prog}, StudyOptions{StartDate: signal, EndDate: signal, Horizons: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if result.TradableSignals != 1 || result.UntradableCount != 0 || result.Horizons[0].Samples != 1 {
		t.Fatalf("do not exclude entry at a valid opening price on an unrestricted session: %+v", result)
	}
}
