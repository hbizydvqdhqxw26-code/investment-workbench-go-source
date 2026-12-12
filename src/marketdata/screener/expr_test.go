package screener

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func fptr(v float64) *float64 { return &v }

func TestExpandedIdentifiersAndWarmup(t *testing.T) {
	s := derivedFixture(70)
	for name, bars := range map[string]int{
		"amplitude": 1, "pct_5d": 6, "pct_10d": 11, "pct_20d": 21, "pct_60d": 61,
		"drawdown_20d": 20, "drawdown_60d": 60, "consec_up": 30, "zt_count_10d": 10,
		"zt_count_20d": 20, "vol_ratio_5d": 5, "vol_ratio_20d": 20, "bias_20": 20, "atr14_pct": 15,
	} {
		p, err := Compile(name + " >= 0")
		if err != nil {
			t.Fatal(err)
		}
		if p.RequiredBars() != bars || p.UsesSnapshot() {
			t.Fatalf("%s: warmup=%d snapshot=%v", name, p.RequiredBars(), p.UsesSnapshot())
		}
		ref, err := Compile("ref(" + name + ", 2)")
		if err != nil || ref.RequiredBars() != bars+2 {
			t.Fatalf("%s nested warmup: %v", name, err)
		}
		values := evalIdent(name, s)
		if math.IsNaN(values[65]) || math.IsNaN(values[69]) {
			t.Fatalf("%s only populated last bar", name)
		}
	}
	p, err := Compile("pct_20d >= 10 and drawdown_20d >= -5")
	if err != nil {
		t.Fatal(err)
	}
	if p.EvalAtDate(s, s.Dates[60]) != EvalHit {
		t.Fatal("derived expression did not hit")
	}
	for _, name := range []string{"pe_ttm", "pe_static", "pb", "roe", "revenue_yoy", "profit_yoy", "gross_margin", "lhb_net_buy", "in_lhb", "seal_amount_ratio", "seal_mv_ratio", "sina_net_amount", "sina_net_pct", "chip_profit_ratio", "main_net", "volume_ratio", "speed", "board_count"} {
		p, err := Compile("ref(" + name + ", 1) > 0")
		if err != nil {
			t.Fatal(err)
		}
		if !p.UsesPureSnapshot() || !p.UsesSnapshot() || p.UsesShareCapital() != (name == "chip_profit_ratio") {
			t.Fatalf("bad snapshot classification: %s", name)
		}
		s.Scalars = map[string]float64{name: 2}
		values := evalIdent(name, s)
		if !math.IsNaN(values[68]) || values[69] != 2 {
			t.Fatalf("%s not snapshot-only", name)
		}
	}
}

func TestHistoricalCapitalIdentifiers(t *testing.T) {
	panel, capital := capitalFixture(AdjustQFQ)
	AttachShareCapital(panel, capital)
	s := panel.ByCode["sh600001"]
	p, err := Compile("turnover >= 5 and float_mv <= 5000000000")
	if err != nil {
		t.Fatal(err)
	}
	if !p.UsesSnapshot() || !p.UsesShareCapital() || p.UsesPureSnapshot() {
		t.Fatal("capital classification")
	}
	m, k := p.EvalSeries(s)
	if !m[0] || !m[1] || !k[0] || k[2] {
		t.Fatalf("historical capital evaluation: %v %v", m, k)
	}
	for _, name := range []string{"turnover", "float_mv", "total_mv"} {
		s.Scalars = map[string]float64{name: 42}
		values := evalIdent(name, s)
		if values[2] != 42 {
			t.Fatalf("%s missing last fallback", name)
		}
		values[0] = 0
		if evalIdent(name, s)[0] == 0 {
			t.Fatal("evalIdent aliases history")
		}
	}
	s.Turnover = nil
	s.Scalars = map[string]float64{"turnover": 12}
	values := evalIdent("turnover", s)
	if !math.IsNaN(values[0]) || values[2] != 12 {
		t.Fatal("legacy snapshot behavior changed")
	}
	var nilProgram *Program
	if nilProgram.UsesPureSnapshot() || nilProgram.UsesShareCapital() {
		t.Fatal("nil program")
	}
}

func makeTrendSeries(closes []float64) *Series {
	n := len(closes)
	s := &Series{
		Code:      "sh600001",
		Dates:     make([]string, n),
		Open:      make([]float64, n),
		High:      make([]float64, n),
		Low:       make([]float64, n),
		Close:     make([]float64, n),
		PrevClose: make([]float64, n),
		Volume:    make([]float64, n),
		Amount:    make([]float64, n),
		IsST:      make([]bool, n),
		IsZT:      make([]float64, n),
		IsDT:      make([]float64, n),
	}
	base := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	for i, c := range closes {
		s.Dates[i] = base.AddDate(0, 0, i).Format("2006-01-02")
		s.Open[i] = c * 0.99
		s.High[i] = c * 1.02
		s.Low[i] = c * 0.98
		s.Close[i] = c
		if i > 0 {
			s.PrevClose[i] = closes[i-1]
		} else {
			s.PrevClose[i] = c
		}
		s.Volume[i] = 10000 // 手
		s.Amount[i] = c * 1000000
	}
	return s
}

func TestIndicatorsMatchFrontendFormulas(t *testing.T) {
	closes := make([]float64, 40)
	for i := 0; i < 30; i++ {
		closes[i] = 20.0 - float64(i)*0.2
	}
	for i := 30; i < 40; i++ {
		closes[i] = closes[29] + float64(i-29)*0.6
	}
	s := makeTrendSeries(closes)

	// 1. MACD 口径对齐：前 25 根为 NaN，第 26 根（index 25）起有效，DEA 从首个有效 DIF 起算
	dif, dea, hist := calcMACD(s.Close, 12, 26, 9)
	for i := 0; i < 25; i++ {
		if !math.IsNaN(dif[i]) || !math.IsNaN(dea[i]) || !math.IsNaN(hist[i]) {
			t.Fatalf("MACD bar %d should be NaN, got dif=%v dea=%v", i, dif[i], dea[i])
		}
	}
	if math.IsNaN(dif[25]) || math.Abs(dif[25]-dea[25]) > 1e-12 || math.Abs(hist[25]) > 1e-12 {
		t.Fatalf("MACD first valid bar mismatch: dif=%v dea=%v hist=%v", dif[25], dea[25], hist[25])
	}

	// 2. MACD 金叉表达式定位到反转区间内的金叉日
	prog, err := Compile("cross_up(macd_dif(12, 26), macd_dea(12, 26, 9))")
	if err != nil {
		t.Fatalf("Compile MACD cross_up: %v", err)
	}
	mask, known := prog.EvalSeries(s)
	hits := 0
	for i := 0; i < len(mask); i++ {
		if mask[i] {
			hits++
			if !known[i] || !(dif[i-1] <= dea[i-1] && dif[i] > dea[i]) {
				t.Fatalf("false cross_up at %d", i)
			}
		}
	}
	if hits != 1 {
		t.Fatalf("expected exactly 1 MACD golden cross, got %d", hits)
	}

	// 3. KDJ 口径对齐：前 8 根为 NaN，第 9 根（index 8）起有效
	k, d, j := calcKDJ(s.High, s.Low, s.Close, 9, 3, 3)
	for i := 0; i < 8; i++ {
		if !math.IsNaN(k[i]) || !math.IsNaN(d[i]) || !math.IsNaN(j[i]) {
			t.Fatalf("KDJ bar %d should be NaN", i)
		}
	}
	if math.IsNaN(k[8]) || math.Abs(j[8]-(3*k[8]-2*d[8])) > 1e-9 {
		t.Fatalf("KDJ J != 3K-2D at bar 8")
	}

	// 4. BOLL 口径对齐：中轨 == SMA20，上下轨 == 中轨 ± 2*总体标准差
	pUp, err := Compile("boll_up(20, 2) - boll_mid(20) == 2 * std(close, 20)")
	if err != nil {
		t.Fatal(err)
	}
	if got := pUp.EvalAtDate(s, s.Dates[39]); got != EvalHit {
		t.Fatalf("BOLL upper formula mismatch: got %v", got)
	}
}

func TestComplexPatternExpression(t *testing.T) {
	n := 70
	closes := make([]float64, n)
	for i := 0; i < 59; i++ {
		closes[i] = 10.0 + float64(i)*0.1
	}
	for i := 59; i <= 68; i++ {
		closes[i] = 15.9
	}
	closes[69] = 17.0

	s := makeTrendSeries(closes)
	for i := 0; i < 59; i++ {
		s.Volume[i] = 20000
	}
	for i := 59; i <= 68; i++ {
		s.Open[i] = 15.85
		s.High[i] = 16.05
		s.Low[i] = 15.75
		s.Close[i] = 15.9
		s.Volume[i] = 10000
	}
	s.Open[69] = 16.0
	s.High[69] = 17.2
	s.Low[69] = 15.95
	s.Close[69] = 17.0
	s.Volume[69] = 25000
	s.Scalars = map[string]float64{"turnover": 8.5}

	expr := `ref(close, 10) / ref(close, 50) >= 1.15
		and (ref(hhv(high, 10), 1) - ref(llv(low, 10), 1)) / ref(llv(low, 10), 1) <= 0.10
		and ref(sma(volume, 10), 1) <= ref(sma(volume, 40), 11) * 0.8
		and close > ref(hhv(high, 10), 1)
		and volume >= ref(sma(volume, 10), 1) * 2
		and close > open
		and turnover >= 5 and in_zt == 0`

	prog, err := Compile(expr)
	if err != nil {
		t.Fatalf("Compile pattern: %v", err)
	}
	if got := prog.EvalAtDate(s, s.Dates[69]); got != EvalHit {
		t.Fatalf("expected pattern EvalHit on last bar, got %v", got)
	}
}

func TestCompileRejectsUnsafeAndInvalid(t *testing.T) {
	bad := []string{
		"",
		"eval(close)",
		"unknown_field > 1",
		"sma(close, 0)",
		"sma(close, close)",
		"cross_up(close)",
		"close > 1 & open > 1",
		"valuewhen(close > 1)",
	}
	for _, src := range bad {
		if _, err := Compile(src); err == nil {
			t.Fatalf("expected compile error for %q", src)
		}
	}
}

// P1 #1 回归：通达信盘后包成交量为股，盘中快照成交量为手；拼接后同口径比较不得差 100 倍。
func TestVolumeUnitSharesToHandsParity(t *testing.T) {
	days := []DaySlice{
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			// 茅台真实盘后包样本：6,722,940 股 = 67,229.4 手
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 1450, High: 1490, Low: 1445, Close: 1485.75, PrevClose: 1460, Volume: 6722940, AmountYuan: 9796311852},
		}},
	}
	panel := BuildPanel(days, AdjustQFQ)
	base := panel.ByCode["sh600519"]
	if math.Abs(base.Volume[0]-67229.4) > 1e-6 {
		t.Fatalf("expected TDX volume converted to 67229.4 hands, got %v", base.Volume[0])
	}

	// 盘中等量（67,229.4 手）：volume / ref(volume, 1) 必须等于 1.0，不得被误判缩量
	sameVol := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-23", Name: "贵州茅台",
		Open: fptr(1486), High: fptr(1500), Low: fptr(1480), Close: fptr(1495), PrevClose: fptr(1485.75),
		Volume: fptr(67229.4), Amount: fptr(1e10),
	})
	pSame, _ := Compile("volume / ref(volume, 1) >= 0.99 and volume / ref(volume, 1) <= 1.01")
	if got := pSame.EvalAtDate(sameVol, "2026-11-23"); got != EvalHit {
		t.Fatalf("equal volume ratio should be ~1.0, got %v", got)
	}
	pDouble, _ := Compile("volume >= ref(volume, 1) * 2")
	if got := pDouble.EvalAtDate(sameVol, "2026-11-23"); got != EvalMiss {
		t.Fatalf("equal volume should miss 2x breakout, got %v", got)
	}

	// 盘中真实放量 2 倍（135,000 手）必须命中
	doubleVol := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-23", Name: "贵州茅台",
		Open: fptr(1486), High: fptr(1520), Low: fptr(1485), Close: fptr(1515), PrevClose: fptr(1485.75),
		Volume: fptr(135000), Amount: fptr(2e10),
	})
	if got := pDouble.EvalAtDate(doubleVol, "2026-11-23"); got != EvalHit {
		t.Fatalf("2x volume should hit, got %v", got)
	}
}

// P1 #2 回归：快照缺字段绝不造值（open=close / volume=0），且同日已有完整盘后 OHLC 时不得被残缺快照覆盖。
func TestMissingSnapshotFieldsNeverFabricatedAndPostCloseWins(t *testing.T) {
	days := []DaySlice{
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10.0, High: 11.2, Low: 9.8, Close: 10.8, PrevClose: 10.0, Volume: 500000, AmountYuan: 5.4e6},
		}},
	}
	panel := BuildPanel(days, AdjustQFQ)
	base := panel.ByCode["sh600519"]

	// 1. 盘中新日缺少 Open 和 Volume：open == close 与 volume == 0 都必须是 EvalUnknown（绝不能造值误命中）
	incomplete := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-23", Name: "贵州茅台",
		Close: fptr(11.0), PrevClose: fptr(10.8),
		// Open, High, Low, Volume 均为 nil
	})
	pOpenEqClose, _ := Compile("open == close")
	if got := pOpenEqClose.EvalAtDate(incomplete, "2026-11-23"); got != EvalUnknown {
		t.Fatalf("missing open must yield EvalUnknown for open==close, got %v", got)
	}
	pVolZero, _ := Compile("volume == 0")
	if got := pVolZero.EvalAtDate(incomplete, "2026-11-23"); got != EvalUnknown {
		t.Fatalf("missing volume must yield EvalUnknown for volume==0, got %v", got)
	}
	pCloseGtPrev, _ := Compile("close > ref(close, 1)")
	if got := pCloseGtPrev.EvalAtDate(incomplete, "2026-11-23"); got != EvalHit {
		t.Fatalf("valid close comparison should still EvalHit, got %v", got)
	}

	// 2. 同日已有盘后 OHLC（2026-11-20），残缺快照不能覆盖盘后的 Open/High/Low/Volume
	sameDayMerged := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-20", Name: "贵州茅台",
		Close:   fptr(10.8), // Open/High/Low/Volume 缺失
		Scalars: map[string]float64{"turnover": 3.5},
	})
	if sameDayMerged.Open[0] != 10.0 || sameDayMerged.High[0] != 11.2 || sameDayMerged.Low[0] != 9.8 || sameDayMerged.Volume[0] != 5000 {
		t.Fatalf("post-close OHLCV was overwritten by incomplete snapshot: O=%v H=%v L=%v V=%v",
			sameDayMerged.Open[0], sameDayMerged.High[0], sameDayMerged.Low[0], sameDayMerged.Volume[0])
	}
	pSameDay, _ := Compile("close > open and high == 11.2 and turnover == 3.5")
	if got := pSameDay.EvalAtDate(sameDayMerged, "2026-11-20"); got != EvalHit {
		t.Fatalf("post-close OHLCV + live scalar should hit, got %v", got)
	}

	// 3. 同日盘中曾涨停（InZT=true, Close=11.0），盘后定稿确认未封板（Close=10.8, PrevClose=10.0 -> IsZT=0）：
	// 同日快照绝不能把盘后已确认未涨停覆盖为涨停。
	inZTTrue := true
	sameDayIntradayZT := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-20", Name: "贵州茅台",
		Close: fptr(11.0), PrevClose: fptr(10.0), InZT: &inZTTrue,
	})
	if sameDayIntradayZT.Close[0] != 10.8 || sameDayIntradayZT.IsZT[0] != 0 {
		t.Fatalf("same-day intraday snapshot must not overwrite settled close/IsZT: close=%v isZT=%v",
			sameDayIntradayZT.Close[0], sameDayIntradayZT.IsZT[0])
	}
	pInZT, _ := Compile("in_zt == 1")
	if got := pInZT.EvalAtDate(sameDayIntradayZT, "2026-11-20"); got != EvalMiss {
		t.Fatalf("settled non-ZT bar must miss in_zt==1 even if intraday snapshot had InZT=true, got %v", got)
	}
}

// P1 #3 回归：缺交易日不压缩序列（11-19 缺失时 11-20 的 ref(close,1) 不得读到 11-18），
// 当日停牌/无现价时旧 K 线不得冒充当日结果。
func TestMissingDayNotCompressedAndStaleBarNeverImpersonatesToday(t *testing.T) {
	cal := []string{"2026-11-18", "2026-11-19", "2026-11-20"}
	days := []DaySlice{
		{Date: "2026-11-18", Rows: []market.TDXDailyRow{
			{Date: "2026-11-18", Market: "sz", Code: "000001", Name: "平安银行", Open: 10.0, High: 10.5, Low: 9.8, Close: 10.2, PrevClose: 10.0, Volume: 500000, AmountYuan: 5e6},
		}},
		// 2026-11-19 整日缺失
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sz", Code: "000001", Name: "平安银行", Open: 10.3, High: 10.8, Low: 10.2, Close: 10.7, PrevClose: 10.4, Volume: 600000, AmountYuan: 6e6},
		}},
	}
	panel := BuildPanelWithCalendar(cal, days, AdjustQFQ)
	s := panel.ByCode["sz000001"]
	if s.Len() != 3 || s.Dates[1] != "2026-11-19" || !math.IsNaN(s.Close[1]) {
		t.Fatalf("missing trading day must keep NaN slot, got dates=%v closes=%v", s.Dates, s.Close)
	}

	// 11-20 单日条件可用
	pToday, _ := Compile("close > open")
	if got := pToday.EvalAtDate(s, "2026-11-20"); got != EvalHit {
		t.Fatalf("same-day close>open should hit on 11-20, got %v", got)
	}
	// 跨越 11-19 缺口的 ref/sma/ema 必须是 EvalUnknown，绝不能读到 11-18
	for _, expr := range []string{"ref(close, 1) > 0", "sma(close, 2) > 0", "ema(close, 2) > 0"} {
		p, _ := Compile(expr)
		if got := p.EvalAtDate(s, "2026-11-20"); got != EvalUnknown {
			t.Fatalf("%q across missing 11-19 must be EvalUnknown, got %v", expr, got)
		}
	}

	// 当日（2026-11-23）停牌/无现价时，不能用 11-20 的旧 K 线冒充 11-23 报命中
	noLivePrice := WithLiveBar(s, "sz000001", LiveBar{Date: "2026-11-23", Name: "平安银行"})
	if got := pToday.EvalAtDate(noLivePrice, "2026-11-23"); got != EvalUnknown {
		t.Fatalf("suspended/no-price day must yield EvalUnknown, got %v", got)
	}
	// 直接对未拼接的旧序列问 2026-11-23 也必须是 EvalUnknown
	if got := pToday.EvalAtDate(s, "2026-11-23"); got != EvalUnknown {
		t.Fatalf("stale series must yield EvalUnknown for future date, got %v", got)
	}
}

func TestBuildPanelChainAdjustAndLiveBar(t *testing.T) {
	days := []DaySlice{
		{Date: "2026-11-18", Rows: []market.TDXDailyRow{
			{Date: "2026-11-18", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 19.8, High: 20.2, Low: 19.6, Close: 20.0, PrevClose: 19.8, Volume: 100000, AmountYuan: 2e7},
		}},
		{Date: "2026-11-19", Rows: []market.TDXDailyRow{
			{Date: "2026-11-19", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 20.0, High: 20.4, Low: 19.9, Close: 20.0, PrevClose: 20.0, Volume: 100000, AmountYuan: 2e7},
		}},
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10.0, High: 10.6, Low: 9.9, Close: 10.5, PrevClose: 10.0, Volume: 200000, AmountYuan: 2.1e7},
		}},
	}
	panel := BuildPanel(days, AdjustQFQ)
	s := panel.ByCode["sh600519"]
	if math.Abs(s.Close[0]-10.0) > 1e-6 || math.Abs(s.Close[1]-10.0) > 1e-6 || math.Abs(s.Close[2]-10.5) > 1e-6 {
		t.Fatalf("QFQ adjustment wrong: closes=%v", s.Close)
	}
	live := WithLiveBar(s, "sh600519", LiveBar{
		Date: "2026-11-23", Name: "贵州茅台",
		Open: fptr(10.6), High: fptr(11.0), Low: fptr(10.5), Close: fptr(10.9), PrevClose: fptr(10.5),
		Volume: fptr(3000), Amount: fptr(3.2e7),
	})
	if s.Len() != 3 || live.Len() != 4 || live.Close[3] != 10.9 {
		t.Fatalf("WithLiveBar failed: baseLen=%d liveLen=%d", s.Len(), live.Len())
	}
}

// P1 #4 回归：离线测试不依赖外部日历，生产离线模式绝不触发在线日历请求，日历错误不静默吞掉，且支持 MA500 长回溯。
func TestLoadPanelOfflineCalendarSafetyAndLongLookback(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sz", Code: "000001", Name: "平安银行", Open: 10, High: 10.5, Low: 9.8, Close: 10.2, PrevClose: 10.0, Volume: 500000, AmountYuan: 5e7},
		}, nil
	}
	for _, d := range []string{"2026-11-18", "2026-11-20"} {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("LoadPanel must not call online fetch for %s", day)
		return nil, nil
	}

	// 1. 固定离线日历：目标日 2026-11-20 盘后包存在，11-19 缺失
	clk := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})
	panel := LoadPanel(context.Background(), clk, "2026-11-20", 3, AdjustQFQ)
	if !panel.Coverage.HasTargetTDX || panel.Coverage.PendingSettlement {
		t.Fatalf("expected settled target TDX, got %+v", panel.Coverage)
	}
	if panel.Coverage.HaveDays != 2 || len(panel.Coverage.MissingDates) != 1 || panel.Coverage.MissingDates[0] != "2026-11-19" {
		b, _ := json.Marshal(panel.Coverage)
		t.Fatalf("unexpected coverage: %s", b)
	}
	if panel.ByCode["sz000001"].Len() != 3 || !math.IsNaN(panel.ByCode["sz000001"].Close[1]) {
		t.Fatalf("expected 3 slots with NaN gap on 2026-11-19")
	}

	// 2. MA500 长窗口回溯：TradingDaysBack 必须能拿满 500 个交易日（不再卡在 287）
	days500, err := clk.TradingDaysBack("2026-11-20", 500)
	if err != nil || len(days500) != 500 {
		t.Fatalf("expected 500 trading days for MA500, got len=%d err=%v", len(days500), err)
	}

	// 3. 生产离线上下文 + SystemClock：绝不触发在线 TradingDayLookup；日历不可用时显式记录 CalendarError
	oldLookup := market.TradingDayLookup
	defer func() { market.TradingDayLookup = oldLookup }()
	market.TradingDayLookup = func(time.Time) (bool, string, error) {
		t.Fatalf("offline LoadPanel must never call online TradingDayLookup")
		return false, "", nil
	}
	// 选一个不可能被缓存的远古年份，确认 OfflineMarketCalendar 零联网且显式报错
	pErr := LoadPanel(resolve.WithOffline(context.Background()), resolve.SystemClock(), "1995-05-10", 5, AdjustQFQ)
	if pErr.Coverage.CalendarError == "" {
		t.Fatalf("expected explicit CalendarError when offline calendar misses")
	}
}

// 示例验证：近 10 个交易日有涨停（逐日涨停事实，区分主板10% / 创业板20% / ST 5%）+ 自定义右侧确认底分型（valuewhen + 动态 ref）。
func TestHistoricalLimitUpAndBottomConfirmationExamples(t *testing.T) {
	// 1. 逐日涨停：sh600001（主板10%）第 5 天涨停；sz300001（创业板20%）同日涨 10% 不算涨停；sh600002（ST 5%，2026-07-06 前）涨 5% 算涨停
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	days := make([]DaySlice, 0, 12)
	for i := 0; i < 12; i++ {
		d := base.AddDate(0, 0, i).Format("2006-01-02")
		mainClose, gemClose, stClose := 10.0, 10.0, 10.0
		if i == 5 {
			mainClose = 11.0 // 主板 +10% 涨停
			gemClose = 11.0  // 创业板 +10% 未涨停
			stClose = 10.5   // 主板 ST +5% 涨停（2026-07-06 前）
		}
		days = append(days, DaySlice{
			Date: d,
			Rows: []market.TDXDailyRow{
				{Date: d, Market: "sh", Code: "600001", Name: "主板测试", Open: 10, High: mainClose, Low: 10, Close: mainClose, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
				{Date: d, Market: "sz", Code: "300001", Name: "创业测试", Open: 10, High: gemClose, Low: 10, Close: gemClose, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
				{Date: d, Market: "sh", Code: "600002", Name: "*ST测试", Open: 10, High: stClose, Low: 10, Close: stClose, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
			},
		})
	}
	panel := BuildPanel(days, AdjustNone)
	lastDay := days[11].Date

	pZT10, err := Compile("exist(in_zt, 10)")
	if err != nil {
		t.Fatal(err)
	}
	if got := pZT10.EvalAtDate(panel.ByCode["sh600001"], lastDay); got != EvalHit {
		t.Fatalf("main board limit-up 6 days ago should hit exist(in_zt, 10), got %v", got)
	}
	if got := pZT10.EvalAtDate(panel.ByCode["sz300001"], lastDay); got != EvalMiss {
		t.Fatalf("ChiNext +10%% is not limit-up, should miss exist(in_zt, 10), got %v", got)
	}
	if got := pZT10.EvalAtDate(panel.ByCode["sh600002"], lastDay); got != EvalHit {
		t.Fatalf("ST +5%% before 2026-07-06 should hit exist(in_zt, 10), got %v", got)
	}

	// 2. 自定义「右侧底确认」：底分型（ref(low,1)<ref(low,2) and ref(low,1)<low and close>ref(high,1)），
	//    用 valuewhen 引用该次确认底部的低点价格，验证当前收盘站上该底 +5% 且未跌破该底；并用动态 ref(low, barslast(...)+1) 互验。
	s := makeTrendSeries([]float64{12.0, 11.0, 10.0, 10.8, 10.6, 10.7, 10.9})
	// index 2 为底（low=9.5, high=10.2），index 3 右侧确认（low=10.1 > 9.5, close=10.8 > 10.2）
	s.Low[1], s.High[1] = 10.8, 11.2
	s.Low[2], s.High[2] = 9.5, 10.2
	s.Low[3], s.High[3], s.Close[3] = 10.1, 10.9, 10.8
	s.Low[4], s.Low[5], s.Low[6] = 10.3, 10.4, 10.6
	s.Close[6] = 10.5 // 10.5 > 9.5 * 1.05 (9.975)

	bottomExpr := `close > valuewhen(ref(low, 1) < ref(low, 2) and ref(low, 1) < low and close > ref(high, 1), ref(low, 1)) * 1.05
		and ref(low, barslast(ref(low, 1) < ref(low, 2) and ref(low, 1) < low and close > ref(high, 1)) + 1) == 9.5`
	pBot, err := Compile(bottomExpr)
	if err != nil {
		t.Fatalf("Compile bottom confirm: %v", err)
	}
	if got := pBot.EvalAtDate(s, s.Dates[6]); got != EvalHit {
		t.Fatalf("custom bottom confirmation should hit, got %v", got)
	}
}

// 复审回归 1（盘中 / 待定稿 / 盘后包到齐 / 开盘前自动切换）：
// 昨天之前的历史齐全（[10, 11]），今天盘中/待定稿有有效快照（12），但今天盘后包未到。
// 绝不能把今天插成缺失日再往前复权导致历史全变 NaN；拼接后应为 [10, 11, 12]，close > ma(close, 3) 命中。
func TestIntradayAndPostCloseSessionModes(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	tdxData := map[string][]market.TDXDailyRow{
		"2026-11-19": {{Date: "2026-11-19", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 9.9, High: 10.1, Low: 9.8, Close: 10.0, PrevClose: 9.9, Volume: 100000, AmountYuan: 1e6}},
		"2026-11-20": {{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10.5, High: 11.1, Low: 10.4, Close: 11.0, PrevClose: 10.0, Volume: 120000, AmountYuan: 1.3e6}},
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return tdxData[day], nil
	}
	for _, d := range []string{"2026-11-19", "2026-11-20"} {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	// 之后断网，确认 LoadPanel 严格离线
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online TDXFetch for %s", day)
		return nil, nil
	}

	prog, err := Compile("close > ma(close, 3)")
	if err != nil {
		t.Fatal(err)
	}

	// 1. 盘中（周一 2026-11-23 10:30）：历史只截到 2026-11-20（[10, 11]），不把今天塞进 BackfillDates
	clkLive := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})
	pLive := LoadPanel(context.Background(), clkLive, "", 3, AdjustQFQ)
	if pLive.Coverage.TargetDate != "2026-11-23" || pLive.Coverage.HistoricalEnd != "2026-11-20" || !pLive.Coverage.PendingSettlement || pLive.Coverage.HasTargetTDX {
		t.Fatalf("unexpected intraday coverage: %+v", pLive.Coverage)
	}
	if len(pLive.Coverage.MissingDates) != 0 || len(pLive.Coverage.BackfillDates) != 0 {
		t.Fatalf("intraday should not mark today missing/backfill: missing=%v backfill=%v", pLive.Coverage.MissingDates, pLive.Coverage.BackfillDates)
	}
	base := pLive.ByCode["sh600519"]
	if base == nil || base.Len() != 2 || base.Close[0] != 10.0 || base.Close[1] != 11.0 {
		t.Fatalf("historical QFQ bars wiped out in intraday mode: %+v", base)
	}
	stitched := WithLiveBar(base, "sh600519", LiveBar{
		Date: "2026-11-23", Name: "贵州茅台",
		Open: fptr(11.2), High: fptr(12.2), Low: fptr(11.1), Close: fptr(12.0), PrevClose: fptr(11.0),
		Volume: fptr(1500), Amount: fptr(1.8e6),
	})
	if stitched.Len() != 3 || stitched.Close[0] != 10.0 || stitched.Close[1] != 11.0 || stitched.Close[2] != 12.0 {
		t.Fatalf("expected [10, 11, 12], got %v", stitched.Close)
	}
	if got := prog.EvalAtDate(stitched, "2026-11-23"); got != EvalHit {
		t.Fatalf("expected EvalHit for close > ma(close, 3) on [10,11,12], got %v", got)
	}

	// 2. 已收盘但未过定稿时刻（15:30）：仍走待定稿，不发 404 补数
	clkClosing := testkit.ResolveClock(testkit.At("2026-11-23 15:30"), testkit.Calendar{})
	pClosing := LoadPanel(context.Background(), clkClosing, "", 3, AdjustQFQ)
	if !pClosing.Coverage.PendingSettlement || len(pClosing.Coverage.BackfillDates) != 0 {
		t.Fatalf("closing before 16:41 should stay pending without backfill: %+v", pClosing.Coverage)
	}

	// 3. 已过定稿时刻（16:50）但今日盘后包尚未到齐：仍保留 [10, 11] 可拼快照，同时把今天放入 BackfillDates
	clkAfter := testkit.ResolveClock(testkit.At("2026-11-23 16:50"), testkit.Calendar{})
	pAfter := LoadPanel(context.Background(), clkAfter, "", 3, AdjustQFQ)
	if !pAfter.Coverage.PendingSettlement || len(pAfter.Coverage.BackfillDates) != 1 || pAfter.Coverage.BackfillDates[0] != "2026-11-23" {
		t.Fatalf("post-close pending package should enqueue today for backfill: %+v", pAfter.Coverage)
	}

	// 4. 今日盘后包到达并入缓存后：自动切换为已定稿盘后数据
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{{Date: "2026-11-23", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 11.2, High: 12.6, Low: 11.1, Close: 12.5, PrevClose: 11.0, Volume: 200000, AmountYuan: 2.4e6}}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	pSettled := LoadPanel(context.Background(), clkAfter, "", 3, AdjustQFQ)
	if !pSettled.Coverage.HasTargetTDX || pSettled.Coverage.PendingSettlement || pSettled.Coverage.HistoricalEnd != "2026-11-23" {
		t.Fatalf("should switch to settled TDX data once arrived: %+v", pSettled.Coverage)
	}
	if got := pSettled.ByCode["sh600519"].Close[2]; got != 12.5 {
		t.Fatalf("expected settled TDX close 12.5, got %v", got)
	}

	// 5. 开盘前（周一 08:30）与周末（周日 10:00）：自动回退到上一交易日 2026-11-20
	for _, at := range []string{"2026-11-23 08:30", "2026-11-22 10:00"} {
		clkPre := testkit.ResolveClock(testkit.At(at), testkit.Calendar{})
		pPre := LoadPanel(context.Background(), clkPre, "", 2, AdjustQFQ)
		if pPre.Coverage.TargetDate != "2026-11-20" || !pPre.Coverage.HasTargetTDX || pPre.Coverage.PendingSettlement {
			t.Fatalf("at %s expected settled prev day 2026-11-20, got %+v", at, pPre.Coverage)
		}
	}
}

// 复审回归 2（个股缺行不跳过 + 三值逻辑 EXIST / EVERY / AND / OR）：
// 全市场日包存在，但某只股票缺 11-19 一行时：
//   - REF(close, 1) 必须读到 11-19 的 NaN 槽（EvalUnknown），绝不能跳过 11-19 读 11-18；
//   - 该股 11-18 已确认涨停时，11-20 查 exist(in_zt, 3) 必须返回 EvalHit，不因 11-19 缺行而丢掉已知命中；
//   - 未确认涨停且 11-19 缺行的股票，查 exist(in_zt, 3) 必须返回 EvalUnknown。
func TestPerStockMissingRowAndThreeValuedExistEvery(t *testing.T) {
	cal := []string{"2026-11-18", "2026-11-19", "2026-11-20"}
	days := []DaySlice{
		{Date: "2026-11-18", Rows: []market.TDXDailyRow{
			{Date: "2026-11-18", Market: "sh", Code: "600001", Name: "完整股", Open: 10, High: 10.2, Low: 9.9, Close: 10.1, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
			{Date: "2026-11-18", Market: "sz", Code: "000001", Name: "已涨停缺行股", Open: 10, High: 11.0, Low: 10.0, Close: 11.0, PrevClose: 10.0, Volume: 200000, AmountYuan: 2e6},
			{Date: "2026-11-18", Market: "sz", Code: "000002", Name: "未涨停缺行股", Open: 10, High: 10.2, Low: 9.9, Close: 10.1, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
		}},
		// 11-19 全市场包存在，但只包含 sh600001，缺少 sz000001 与 sz000002
		{Date: "2026-11-19", Rows: []market.TDXDailyRow{
			{Date: "2026-11-19", Market: "sh", Code: "600001", Name: "完整股", Open: 10.1, High: 10.3, Low: 10.0, Close: 10.2, PrevClose: 10.1, Volume: 100000, AmountYuan: 1e6},
		}},
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sh", Code: "600001", Name: "完整股", Open: 10.2, High: 10.4, Low: 10.1, Close: 10.3, PrevClose: 10.2, Volume: 100000, AmountYuan: 1e6},
			{Date: "2026-11-20", Market: "sz", Code: "000001", Name: "已涨停缺行股", Open: 11.0, High: 11.2, Low: 10.8, Close: 11.1, PrevClose: 11.0, Volume: 150000, AmountYuan: 1.6e6},
			{Date: "2026-11-20", Market: "sz", Code: "000002", Name: "未涨停缺行股", Open: 10.1, High: 10.3, Low: 10.0, Close: 10.2, PrevClose: 10.1, Volume: 100000, AmountYuan: 1e6},
		}},
	}
	panel := BuildPanelWithCalendar(cal, days, AdjustQFQ)

	// 1. 个股缺行：sz000001 在 11-19 必须保留 NaN 槽，REF(close, 1) 不得跳过 11-19 读到 11-18
	s1 := panel.ByCode["sz000001"]
	if s1.Len() != 3 || s1.Dates[1] != "2026-11-19" || !math.IsNaN(s1.Close[1]) {
		t.Fatalf("per-stock missing row must keep NaN slot: dates=%v closes=%v", s1.Dates, s1.Close)
	}
	pRef1, _ := Compile("ref(close, 1) > 0")
	if got := pRef1.EvalAtDate(s1, "2026-11-20"); got != EvalUnknown {
		t.Fatalf("REF across per-stock missing row must be EvalUnknown, got %v", got)
	}
	if got := pRef1.EvalAtDate(panel.ByCode["sh600001"], "2026-11-20"); got != EvalHit {
		t.Fatalf("complete stock REF should still EvalHit, got %v", got)
	}

	// 2. EXIST 三值语义：sz000001 在 11-18 已确认涨停，即使 11-19 缺行，exist(in_zt, 3) 仍必须 EvalHit
	pExist, _ := Compile("exist(in_zt, 3)")
	if got := pExist.EvalAtDate(s1, "2026-11-20"); got != EvalHit {
		t.Fatalf("confirmed limit-up in window must EvalHit despite another missing day, got %v", got)
	}
	// sz000002 在 11-18 和 11-20 未涨停且 11-19 缺行 -> EvalUnknown（不能排除 11-19 涨停）
	if got := pExist.EvalAtDate(panel.ByCode["sz000002"], "2026-11-20"); got != EvalUnknown {
		t.Fatalf("no hit + missing day must be EvalUnknown, got %v", got)
	}
	// sh600001 三天均确认未涨停 -> EvalMiss
	if got := pExist.EvalAtDate(panel.ByCode["sh600001"], "2026-11-20"); got != EvalMiss {
		t.Fatalf("all 3 days confirmed non-limit-up must be EvalMiss, got %v", got)
	}

	// 3. EVERY / AND / OR 三值短路：11-20 已确认未涨停 -> every(in_zt, 3) 确定 EvalMiss；假 and 未知 -> EvalMiss；真 or 未知 -> EvalHit
	pEvery, _ := Compile("every(in_zt, 3)")
	if got := pEvery.EvalAtDate(s1, "2026-11-20"); got != EvalMiss {
		t.Fatalf("every with confirmed false bar must be EvalMiss despite missing day, got %v", got)
	}
	pAnd, _ := Compile("close < 0 and ref(close, 1) > 0")
	if got := pAnd.EvalAtDate(s1, "2026-11-20"); got != EvalMiss {
		t.Fatalf("false AND unknown must be EvalMiss, got %v", got)
	}
	pOr, _ := Compile("close > 0 or ref(close, 1) > 0")
	if got := pOr.EvalAtDate(s1, "2026-11-20"); got != EvalHit {
		t.Fatalf("true OR unknown must be EvalHit, got %v", got)
	}
}

// 复审边界回归：盘后包按交易所与代码联合校验，排除上证指数 sh000001 等指数行，保留平安银行 sz000001。
func TestBuildPanelExcludesIndexCodesLikeSH000001(t *testing.T) {
	days := []DaySlice{
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sh", Code: "000001", Name: "上证指数", Open: 3300, High: 3350, Low: 3280, Close: 3320, PrevClose: 3300, Volume: 5e9, AmountYuan: 5e11},
			{Date: "2026-11-20", Market: "sz", Code: "000001", Name: "平安银行", Open: 11.2, High: 11.5, Low: 11.1, Close: 11.4, PrevClose: 11.2, Volume: 1e7, AmountYuan: 1.14e8},
			{Date: "2026-11-20", Market: "sz", Code: "399001", Name: "深证成指", Open: 10500, High: 10600, Low: 10400, Close: 10550, PrevClose: 10500, Volume: 4e9, AmountYuan: 4e11},
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 1500, High: 1520, Low: 1490, Close: 1510, PrevClose: 1500, Volume: 2e6, AmountYuan: 3e9},
		}},
	}
	panel := BuildPanel(days, AdjustQFQ)
	if _, hasSHIndex := panel.ByCode["sh000001"]; hasSHIndex {
		t.Fatalf("sh000001 (上证指数) must be excluded from A-share stock panel")
	}
	if _, hasSZIndex := panel.ByCode["sz399001"]; hasSZIndex {
		t.Fatalf("sz399001 (深证成指) must be excluded from A-share stock panel")
	}
	if _, ok := panel.ByCode["sz000001"]; !ok {
		t.Fatalf("sz000001 (平安银行) must remain in panel")
	}
	if _, ok := panel.ByCode["sh600519"]; !ok {
		t.Fatalf("sh600519 (贵州茅台) must remain in panel")
	}
}
