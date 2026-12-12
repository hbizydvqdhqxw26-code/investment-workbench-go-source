package screener

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func capitalFixture(adjust AdjustMode) (*Panel, map[string]map[string]market.ShareCapital) {
	dates := makeStudyDates(3)
	var days []DaySlice
	for i, date := range dates {
		c, pc := 20.0, 20.0
		if i > 0 {
			c, pc = 10, 10
		}
		days = append(days, DaySlice{Date: date, Rows: []market.TDXDailyRow{{
			Date: date, Market: "sh", Code: "600001", Name: "测试", Open: c, High: c, Low: c, Close: c,
			PrevClose: pc, Volume: 10000, AmountYuan: c * 10000,
		}}})
	}
	capital := map[string]map[string]market.ShareCapital{"sh600001": {
		dates[0]: {Float: 100000, Total: 200000}, dates[1]: {Float: 200000, Total: 400000},
	}}
	return BuildPanel(days, adjust), capital
}

func TestAttachShareCapitalRawPricesAndPIT(t *testing.T) {
	for _, adjust := range []AdjustMode{AdjustNone, AdjustQFQ, AdjustHFQ} {
		t.Run(string(adjust), func(t *testing.T) {
			panel, capital := capitalFixture(adjust)
			AttachShareCapital(panel, capital)
			s := panel.ByCode["sh600001"]
			for i, want := range []float64{10, 5} {
				if s.Turnover[i] != want || s.FloatMV[i] != 2000000 || s.TotalMV[i] != 4000000 {
					t.Fatalf("bar %d: turnover=%v float=%v total=%v", i, s.Turnover, s.FloatMV, s.TotalMV)
				}
			}
			if !math.IsNaN(s.Turnover[2]) || !math.IsNaN(s.FloatMV[2]) || !math.IsNaN(s.TotalMV[2]) {
				t.Fatal("capital forward-filled")
			}
			if s.rawClose[0] != 20 {
				t.Fatal("raw close rescaled")
			}
			if adjust == AdjustNone {
				s.Scalars = map[string]float64{"turnover": 99, "float_mv": 999}
				pit := s.PointInTimeQFQ(1, 2)
				if pit.Close[0] != 10 || pit.Turnover[0] != 10 || pit.FloatMV[0] != 2000000 || pit.TotalMV[0] != 4000000 || pit.Scalars != nil {
					t.Fatalf("bad PIT clone: %+v", pit)
				}
				pit.Turnover[0], pit.FloatMV[0], pit.TotalMV[0], pit.rawClose[0] = 0, 0, 0, 0
				if s.Turnover[0] != 10 || s.FloatMV[0] != 2000000 || s.TotalMV[0] != 4000000 || s.rawClose[0] != 20 {
					t.Fatal("PIT aliases source capital")
				}
			}
		})
	}
	panel, _ := capitalFixture(AdjustNone)
	AttachShareCapital(panel, nil)
	if panel.ByCode["sh600001"].Turnover != nil {
		t.Fatal("missing capital should remain nil")
	}
	AttachShareCapital(nil, nil)
}

func TestShareCapitalMissingInvalidAndLiveAlignment(t *testing.T) {
	panel, capital := capitalFixture(AdjustQFQ)
	s := panel.ByCode["sh600001"]
	AttachShareCapital(panel, capital)
	live := WithLiveBar(s, s.Code, LiveBar{Date: "2026-01-05", Close: fptr(5), PrevClose: fptr(5), Scalars: map[string]float64{"turnover": 7, "float_mv": 123}})
	if len(live.Turnover) != 4 || live.Turnover[3] != 7 || live.FloatMV[3] != 123 || !math.IsNaN(live.TotalMV[3]) {
		t.Fatal("live capital not aligned")
	}
	if live.rawClose[0] != 20 || live.rawClose[3] != 5 || live.FloatMV[0] != 2000000 || live.Close[0] != 5 {
		t.Fatal("live adjustment changed raw capital")
	}
	if len(s.Turnover) != 3 || s.Close[0] != 10 {
		t.Fatal("live mutated base")
	}
	same := WithLiveBar(s, s.Code, LiveBar{Date: s.Dates[2], Scalars: map[string]float64{"turnover": 6}})
	if same.Turnover[2] != 6 || !math.IsNaN(s.Turnover[2]) {
		t.Fatal("same-day fallback alias")
	}
	appendMissingBar(live, "2026-01-06", true, false)
	if len(live.rawClose) != 5 || len(live.Turnover) != 5 || !math.IsNaN(live.FloatMV[4]) || !math.IsNaN(live.Turnover[4]) {
		t.Fatal("missing bar not aligned")
	}
	capital[s.Code][s.Dates[0]] = market.ShareCapital{Float: math.Inf(1), Total: -1}
	s.Volume[1] = math.NaN()
	AttachShareCapital(panel, capital)
	if !math.IsNaN(s.Turnover[0]) || !math.IsNaN(s.FloatMV[0]) || !math.IsNaN(s.TotalMV[0]) || !math.IsNaN(s.Turnover[1]) {
		t.Fatal("invalid capital/volume became data")
	}
	if s.FloatMV[1] != 2000000 {
		t.Fatal("volume gap erased known market cap")
	}
}

func TestSeriesPoolLimitFillPreservesSharedPanel(t *testing.T) {
	s := &Series{
		Dates: []string{"2026-11-20"}, Close: []float64{10}, IsZT: []float64{math.NaN()}, IsDT: []float64{math.NaN()},
	}
	filled := s.WithPoolLimitFlag(0, true, 1).WithPoolLimitFlag(0, false, 0)
	if !math.IsNaN(s.IsZT[0]) || !math.IsNaN(s.IsDT[0]) || filled.IsZT[0] != 1 || filled.IsDT[0] != 0 {
		t.Fatalf("pool fallback should fill both flags only in the local series: %+v", filled)
	}
	if got := filled.WithPoolLimitFlag(0, true, 0); got != filled || got.IsZT[0] != 1 {
		t.Fatal("a known limit flag must take precedence over the pool")
	}
}

func TestPanelSuspensionVersusMissingDay(t *testing.T) {
	const stock, other = "600001", "600002"
	dates := makeStudyDates(21)
	const gap = 14
	for _, marketGap := range []bool{false, true} {
		name := "suspension"
		if marketGap {
			name = "market gap"
		}
		t.Run(name, func(t *testing.T) {
			var days []DaySlice
			for i, day := range dates {
				close, prev := float64(10+i), float64(9+i)
				if i < gap {
					close, prev = 2*close, 2*prev
				}
				if i == gap+1 {
					prev = float64(10 + gap - 1)
				}
				code := stock
				if i == gap {
					if marketGap {
						continue
					}
					code = other
				}
				days = append(days, DaySlice{Date: day, Rows: []market.TDXDailyRow{{
					Market: "sh", Code: code, Open: close, High: close, Low: close, Close: close, PrevClose: prev,
				}}})
			}
			qfq := BuildPanelWithCalendar(dates, days, AdjustQFQ).ByCode["sh"+stock]
			hfq := BuildPanelWithCalendar(dates, days, AdjustHFQ).ByCode["sh"+stock]
			raw := BuildPanelWithCalendar(dates, days, AdjustNone).ByCode["sh"+stock]
			pit := raw.PointInTimeQFQ(raw.Len()-1, 20)
			if qfq.MarketGap[gap] != marketGap || qfq.Suspended[gap] == marketGap || !math.IsNaN(qfq.Close[gap]) {
				t.Fatalf("incorrect gap flags or close: market=%v suspended=%v close=%v", qfq.MarketGap[gap], qfq.Suspended[gap], qfq.Close[gap])
			}
			block, _, err := CompileBlockRule(ScreenRule{Field: "block", Value: "ma_bull_align"})
			if err != nil {
				t.Fatal(err)
			}
			want := EvalHit
			if marketGap {
				want = EvalUnknown
				if !math.IsNaN(qfq.Close[gap-1]) || !math.IsNaN(hfq.Close[gap+1]) {
					t.Fatal("market gap must break both adjustment chains")
				}
			} else if qfq.Close[gap-1] != 23 || hfq.Close[gap+1] != 50 || pit.Close[gap-1] != 23 {
				t.Fatalf("adjustment failed across suspension: qfq=%v hfq=%v pit=%v", qfq.Close, hfq.Close, pit.Close)
			}
			for _, expr := range []string{"ma(close, 20) > 0", "sma(close, 20) > 0", "ema(close, 20) > 0",
				"hhv(close, 20) == close", "llv(close, 20) < close", "std(close, 20) > 0", block} {
				prog := compileChartFormula(t, expr)
				for _, s := range []*Series{qfq.CausalWindow(dates[20], 20), pit} {
					if got := prog.EvalAtDate(s, dates[20]); got != want {
						t.Errorf("%s = %v, want %v", expr, got, want)
					}
				}
			}
			ma := compileChartFormula(t, "ma(close, 20)")
			if marketGap && ma.UnknownReason(qfq, dates[20]) != "缺少 "+dates[gap]+" 的日线数据" {
				t.Fatalf("incorrect gap diagnosis: %s", ma.UnknownReason(qfq, dates[20]))
			}
			if got, known := ma.EvalValueAtDate(qfq, dates[20]); !marketGap && (!known || got != 19.8) {
				t.Fatalf("20 traded-day mean = %v/%v, want 19.8/true", got, known)
			}
		})
	}
}

func TestLoadPanelReadsEarlierCachedBarForSuspension(t *testing.T) {
	const target = "2026-11-20"
	clock := testkit.ResolveClock(testkit.At(target+" 20:00"), testkit.Calendar{})
	dates, err := clock.TradingDaysBack(target, 21)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		code := "600001"
		if day == dates[3] {
			code = "600002"
		}
		return []market.TDXDailyRow{{Market: "sh", Code: code, Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10}}, nil
	}
	for _, day := range dates {
		if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
			t.Fatal(err)
		}
	}
	panel := LoadPanel(resolve.WithOffline(t.Context()), clock, target, 20, AdjustQFQ)
	stock := panel.ByCode["sh600001"]
	if stock.Len() != 21 || stock.Dates[0] != dates[20] || !slices.Contains(stock.Suspended, true) || len(panel.Coverage.TargetDates) != 20 {
		t.Fatalf("usable bars=%d, requested coverage=%+v", stock.Len(), panel.Coverage)
	}
	if got := compileChartFormula(t, "ma(close, 20) == 10").EvalAtDate(stock, target); got != EvalHit {
		t.Fatalf("20 traded days = %v", got)
	}
}

func TestLoadPanelOrdersMultipleSuspensionBackfillDays(t *testing.T) {
	const target, wantDays = "2026-11-20", 250
	clock := testkit.ResolveClock(testkit.At(target+" 20:00"), testkit.Calendar{})
	dates, err := clock.TradingDaysBack(target, wantDays+2)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(dates)
	var olderReads []string
	store := &panelReadCountingStore{MemStore: resolve.NewMemStore(), onRead: func(date string) {
		if date < dates[2] {
			olderReads = append(olderReads, date)
		}
	}}
	cache := resolve.RawCache{Store: store}
	t.Cleanup(sources.Use(cache.Store))
	days := make([]DaySlice, 0, len(dates))
	for i, day := range dates {
		price, prev, amount := 10.0, 10.0, 10000.0
		if i == 0 {
			price, prev, amount = 20, 20, 10000000
		}
		if i == len(dates)-1 {
			amount = 45000
		}
		row := market.TDXDailyRow{Market: "sh", Code: "600001", Open: price, High: price, Low: price, Close: price, PrevClose: prev, Volume: 1000, AmountYuan: amount}
		other := row
		other.Code = "600002"
		rows := []market.TDXDailyRow{other}
		if i != 8 && i != 15 {
			rows = append(rows, row)
		}
		storePanelTestDay(t, cache, day, rows)
		days = append(days, DaySlice{Date: day, Rows: rows})
	}
	got := LoadPanel(resolve.WithOffline(t.Context()), clock, target, wantDays, AdjustQFQ)
	want := BuildPanelWithCalendar(dates, days, AdjustQFQ)
	samePrice := func(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }
	for code, series := range got.ByCode {
		if !slices.Equal(series.Dates, dates) {
			t.Fatalf("%s date axis is not the full ascending axis: first dates %v", code, series.Dates[:3])
		}
		if !slices.EqualFunc(series.Close, want.ByCode[code].Close, samePrice) ||
			!slices.EqualFunc(series.PrevClose, want.ByCode[code].PrevClose, samePrice) {
			t.Fatalf("%s QFQ differs from an ascending build", code)
		}
	}
	for _, expression := range []string{"ma(close, 250) == 10", "pvol_is_heap == 0"} {
		program := compileChartFormula(t, expression)
		if expected := program.EvalAtDate(want.ByCode["sh600001"], target); expected != EvalHit {
			t.Fatalf("%s: ascending fixture result %v, want hit", expression, expected)
		}
		if result := program.EvalAtDate(got.ByCode["sh600001"], target); result != EvalHit {
			t.Fatalf("%s: suspension extension result %v, want hit", expression, result)
		}
	}
	if !slices.Equal(olderReads, dates[:2]) {
		t.Fatalf("older days were loaded in order %v, want %v", olderReads, dates[:2])
	}
}

type panelReadCountingStore struct {
	*resolve.MemStore
	reads  atomic.Int64
	onRead func(string)
}

func (s *panelReadCountingStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	s.reads.Add(1)
	if s.onRead != nil {
		s.onRead(key.Date)
	}
	return s.MemStore.Get(ctx, key)
}

func storePanelTestDay(t *testing.T, cache resolve.RawCache, day string, rows []market.TDXDailyRow) {
	t.Helper()
	body, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Keep(t.Context(), "tdx.day", day, "rows", body); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPanelCacheIsolatesStoresAndConcurrentUpdates(t *testing.T) {
	const target, previous, code = "2026-11-20", "2026-11-19", "sh600001"
	clock := testkit.ResolveClock(testkit.At(target+" 20:00"), testkit.Calendar{})
	ctx := resolve.WithOffline(t.Context())
	store := &panelReadCountingStore{MemStore: resolve.NewMemStore()}
	t.Cleanup(sources.Use(store))
	row := market.TDXDailyRow{Market: "sh", Code: "600001", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 1000}
	storePanelTestDay(t, sources.Cache(), target, []market.TDXDailyRow{row})
	storePanelTestDay(t, sources.Cache(), previous, []market.TDXDailyRow{row})
	first := LoadPanel(ctx, clock, target, 2, AdjustNone)
	reads := store.reads.Load()
	base := first.ByCode[code]
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			p := LoadPanel(ctx, clock, target, 2, AdjustNone)
			s := p.ByCode[code]
			if s == base || &s.Close[0] != &base.Close[0] || !slices.Equal(s.Dates, base.Dates) ||
				p.Coverage.TargetDate != first.Coverage.TargetDate || p.Coverage.HaveDays != first.Coverage.HaveDays {
				t.Error("cache should share only immutable bars and preserve coverage")
			}
			p.Coverage.TargetDates[0] = "caller-owned"
			capital := float64(i+1) * 10000
			AttachShareCapital(p, map[string]map[string]market.ShareCapital{code: {target: {Float: capital, Total: capital * 2}}})
			if err := p.SetCustomIndicators(nil); err != nil {
				t.Error(err)
			}
			if s.FloatMV[1] != row.Close*capital || s.custom.Load() == nil {
				t.Error("caller-local state was lost")
			}
		})
	}
	wg.Wait()
	if store.reads.Load() != reads {
		t.Errorf("cache hit loaded %d payloads", store.reads.Load()-reads)
	}
	if base.Turnover != nil || base.FloatMV != nil || base.TotalMV != nil || base.custom.Load() != nil || first.Coverage.TargetDates[0] != previous {
		t.Fatal("concurrent callers changed the original panel")
	}
	other := resolve.NewMemStore()
	t.Cleanup(sources.Use(other))
	row.Close = 99
	storePanelTestDay(t, sources.Cache(), target, []market.TDXDailyRow{row})
	storePanelTestDay(t, sources.Cache(), previous, []market.TDXDailyRow{row})
	if got := LoadPanel(ctx, clock, target, 2, AdjustNone).ByCode[code].Close[1]; got != 99 {
		t.Fatalf("second store close = %v, want 99", got)
	}
}

func TestLoadPanelCacheRefreshesWhenPackagesArrive(t *testing.T) {
	const target, code = "2026-11-20", "sh600001"
	clock := testkit.ResolveClock(testkit.At(target+" 20:00"), testkit.Calendar{})
	dates, err := clock.TradingDaysBack(target, 5)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(dates)
	cache := resolve.RawCache{Store: resolve.NewMemStore()}
	t.Cleanup(sources.Use(cache.Store))
	ctx := resolve.WithOffline(t.Context())
	row := market.TDXDailyRow{Market: "sh", Code: "600001", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10}
	other := row
	other.Code = "600002"
	for _, day := range []string{dates[1], dates[3]} {
		storePanelTestDay(t, cache, day, []market.TDXDailyRow{row, other})
	}
	load := func() *Panel { return LoadPanel(ctx, clock, target, 4, AdjustQFQ) }
	p := load()
	if p.Coverage.HasTargetTDX || !slices.Equal(p.Coverage.MissingDates, dates[2:3]) {
		t.Fatalf("pending coverage = %+v", p.Coverage)
	}

	storePanelTestDay(t, cache, target, []market.TDXDailyRow{row, other})
	p = load()
	if !p.Coverage.HasTargetTDX || !slices.Equal(p.Coverage.MissingDates, dates[2:3]) {
		t.Fatalf("settled coverage = %+v", p.Coverage)
	}
	storePanelTestDay(t, cache, dates[2], []market.TDXDailyRow{other})
	p = load()
	if len(p.Coverage.MissingDates) != 0 || !slices.Equal(p.ByCode[code].Dates, dates[1:]) || !p.ByCode[code].Suspended[1] {
		t.Fatalf("backfilled history = %+v, stock dates %v", p.Coverage, p.ByCode[code].Dates)
	}
	// The new package is outside Coverage.TargetDates, but inside the suspension extension.
	storePanelTestDay(t, cache, dates[0], []market.TDXDailyRow{row, other})
	if p = load(); !slices.Equal(p.ByCode[code].Dates, dates) || !slices.Equal(p.Coverage.TargetDates, dates[1:]) {
		t.Fatalf("backfilled extension = %+v, stock dates %v", p.Coverage, p.ByCode[code].Dates)
	}
}

func TestPanelTDXCapturedSuspensionDoesNotPoisonIndicators(t *testing.T) {
	// Actual TDX observations retained in output/diagnosis-screener-unknown-20261201/raw-probe-input.json.
	// sh603580 suspended on 2026-11-23, resumed on 2026-11-24.
	const raw = `[{"Date":"2026-10-08","Market":"sh","Code":"603580","Name":"艾艾精工","Open":72.98,"High":74.6,"Low":71.29,"Close":72.67,"PrevClose":72.95,"AmountYuan":283414597,"Volume":3915700},{"Date":"2026-10-09","Market":"sh","Code":"603580","Name":"艾艾精工","Open":73.28,"High":73.28,"Low":67,"Close":69.8,"PrevClose":72.67,"AmountYuan":348803933,"Volume":5021411},{"Date":"2026-10-12","Market":"sh","Code":"603580","Name":"艾艾精工","Open":69.16,"High":69.7,"Low":67.15,"Close":67.45,"PrevClose":69.8,"AmountYuan":243342848,"Volume":3576500},{"Date":"2026-10-13","Market":"sh","Code":"603580","Name":"艾艾精工","Open":67,"High":70,"Low":66.06,"Close":68.93,"PrevClose":67.45,"AmountYuan":329348926,"Volume":4845300},{"Date":"2026-10-14","Market":"sh","Code":"603580","Name":"艾艾精工","Open":67.03,"High":72.32,"Low":67.03,"Close":70.99,"PrevClose":68.93,"AmountYuan":470434415,"Volume":6717600},{"Date":"2026-10-15","Market":"sh","Code":"603580","Name":"艾艾精工","Open":68.2,"High":72.25,"Low":67.51,"Close":69.02,"PrevClose":70.99,"AmountYuan":321950387,"Volume":4624800},{"Date":"2026-10-16","Market":"sh","Code":"603580","Name":"艾艾精工","Open":69.92,"High":70.8,"Low":68.16,"Close":68.8,"PrevClose":69.02,"AmountYuan":355417993,"Volume":5129500},{"Date":"2026-10-19","Market":"sh","Code":"603580","Name":"艾艾精工","Open":66.95,"High":70.35,"Low":66.1,"Close":67.51,"PrevClose":68.8,"AmountYuan":294478207,"Volume":4335600},{"Date":"2026-10-20","Market":"sh","Code":"603580","Name":"艾艾精工","Open":67.64,"High":70.53,"Low":67.17,"Close":69.32,"PrevClose":67.51,"AmountYuan":285079560,"Volume":4133861},{"Date":"2026-10-21","Market":"sh","Code":"603580","Name":"艾艾精工","Open":70.1,"High":70.48,"Low":68.08,"Close":69.35,"PrevClose":69.32,"AmountYuan":230113358,"Volume":3319600},{"Date":"2026-10-22","Market":"sh","Code":"603580","Name":"艾艾精工","Open":70.3,"High":70.3,"Low":64.2,"Close":65.99,"PrevClose":69.35,"AmountYuan":297899068,"Volume":4492044},{"Date":"2026-10-23","Market":"sh","Code":"603580","Name":"艾艾精工","Open":65.51,"High":66.18,"Low":62.1,"Close":65.03,"PrevClose":65.99,"AmountYuan":208956646,"Volume":3265591},{"Date":"2026-10-26","Market":"sh","Code":"603580","Name":"艾艾精工","Open":64.5,"High":66,"Low":63.5,"Close":65.34,"PrevClose":65.03,"AmountYuan":145315036,"Volume":2250600},{"Date":"2026-10-27","Market":"sh","Code":"603580","Name":"艾艾精工","Open":65.66,"High":66.45,"Low":62.1,"Close":62.67,"PrevClose":65.34,"AmountYuan":196480131,"Volume":3066000},{"Date":"2026-10-28","Market":"sh","Code":"603580","Name":"艾艾精工","Open":62.69,"High":64.58,"Low":61.5,"Close":63.57,"PrevClose":62.67,"AmountYuan":162613460,"Volume":2570600},{"Date":"2026-10-29","Market":"sh","Code":"603580","Name":"艾艾精工","Open":63.19,"High":63.19,"Low":59.9,"Close":60.04,"PrevClose":63.57,"AmountYuan":186484720,"Volume":3049700},{"Date":"2026-10-30","Market":"sh","Code":"603580","Name":"艾艾精工","Open":59.2,"High":60.89,"Low":57.5,"Close":57.99,"PrevClose":60.04,"AmountYuan":142813878,"Volume":2423400},{"Date":"2026-11-02","Market":"sh","Code":"603580","Name":"艾艾精工","Open":57.66,"High":58.35,"Low":55.2,"Close":57.66,"PrevClose":57.99,"AmountYuan":180514890,"Volume":3187300},{"Date":"2026-11-03","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56.52,"High":57.6,"Low":54.34,"Close":55.14,"PrevClose":57.66,"AmountYuan":118472865,"Volume":2121600},{"Date":"2026-11-04","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56,"High":56.85,"Low":52.51,"Close":56.77,"PrevClose":55.14,"AmountYuan":175102306,"Volume":3197146},{"Date":"2026-11-05","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56.01,"High":59.8,"Low":55.05,"Close":59.57,"PrevClose":56.77,"AmountYuan":183273009,"Volume":3136080},{"Date":"2026-11-06","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56.8,"High":58.21,"Low":55.55,"Close":56.95,"PrevClose":59.57,"AmountYuan":107982394,"Volume":1901300},{"Date":"2026-11-09","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58,"High":58.54,"Low":56.8,"Close":57.74,"PrevClose":56.95,"AmountYuan":102298878,"Volume":1772700},{"Date":"2026-11-10","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58.12,"High":58.68,"Low":57.1,"Close":58.09,"PrevClose":57.74,"AmountYuan":79937410,"Volume":1381900},{"Date":"2026-11-11","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58.1,"High":59.3,"Low":57.22,"Close":59.1,"PrevClose":58.09,"AmountYuan":103157145,"Volume":1766800},{"Date":"2026-11-12","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58.8,"High":60.8,"Low":58.33,"Close":58.35,"PrevClose":59.1,"AmountYuan":115263225,"Volume":1935799},{"Date":"2026-11-13","Market":"sh","Code":"603580","Name":"艾艾精工","Open":57.99,"High":59.07,"Low":56.4,"Close":57.2,"PrevClose":58.35,"AmountYuan":100560385,"Volume":1747060},{"Date":"2026-11-16","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56,"High":62.92,"Low":56,"Close":61.05,"PrevClose":57.2,"AmountYuan":294925317,"Volume":4905400},{"Date":"2026-11-17","Market":"sh","Code":"603580","Name":"艾艾精工","Open":60.19,"High":66.85,"Low":59.88,"Close":65.53,"PrevClose":61.05,"AmountYuan":408599649,"Volume":6331984},{"Date":"2026-11-18","Market":"sh","Code":"603580","Name":"艾艾精工","Open":64.93,"High":65.05,"Low":58.98,"Close":58.99,"PrevClose":65.53,"AmountYuan":328580529,"Volume":5478768},{"Date":"2026-11-19","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58,"High":59.45,"Low":56.4,"Close":56.69,"PrevClose":58.99,"AmountYuan":182551050,"Volume":3177105},{"Date":"2026-11-20","Market":"sh","Code":"603580","Name":"艾艾精工","Open":56.69,"High":59.78,"Low":55.71,"Close":59.01,"PrevClose":56.69,"AmountYuan":197994134,"Volume":3423565},{"Date":"2026-11-23","Market":"sh","Code":"603580","Name":"艾艾精工","Open":0,"High":0,"Low":0,"Close":59.01,"PrevClose":59.01,"AmountYuan":0,"Volume":0},{"Date":"2026-11-24","Market":"sh","Code":"603580","Name":"艾艾精工","Open":58.89,"High":64.91,"Low":58.89,"Close":63.83,"PrevClose":59.01,"AmountYuan":342423859,"Volume":5425460},{"Date":"2026-11-25","Market":"sh","Code":"603580","Name":"艾艾精工","Open":60.51,"High":60.95,"Low":57.45,"Close":57.45,"PrevClose":63.83,"AmountYuan":244460429,"Volume":4154700},{"Date":"2026-11-26","Market":"sh","Code":"603580","Name":"艾艾精工","Open":57,"High":57,"Low":54.05,"Close":55.12,"PrevClose":57.45,"AmountYuan":169514013,"Volume":3069976},{"Date":"2026-11-27","Market":"sh","Code":"603580","Name":"艾艾精工","Open":54.81,"High":58.8,"Low":54.5,"Close":58.36,"PrevClose":55.12,"AmountYuan":145747551,"Volume":2557600},{"Date":"2026-11-30","Market":"sh","Code":"603580","Name":"艾艾精工","Open":60.14,"High":60.63,"Low":57.67,"Close":59.67,"PrevClose":58.36,"AmountYuan":160136361,"Volume":2695860},{"Date":"2026-12-01","Market":"sh","Code":"603580","Name":"艾艾精工","Open":59.85,"High":59.98,"Low":58.32,"Close":58.77,"PrevClose":59.67,"AmountYuan":103859794,"Volume":1755800}]`
	var rows []market.TDXDailyRow
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		t.Fatal(err)
	}
	var days, traded []DaySlice
	var calendar []string
	gap := -1
	for i, row := range rows {
		days = append(days, DaySlice{Date: row.Date, Rows: []market.TDXDailyRow{row}})
		calendar = append(calendar, row.Date)
		if row.Date == "2026-11-23" {
			gap = i
		} else {
			traded = append(traded, days[i])
		}
	}
	if gap < 21 || rows[gap+1].Date != "2026-11-24" {
		t.Fatal("fixture lacks warmup or resumption")
	}
	for _, adjust := range []AdjustMode{AdjustNone, AdjustQFQ, AdjustHFQ} {
		actual := BuildPanelWithCalendar(calendar, days, adjust).ByCode["sh603580"]
		reference := BuildPanel(traded, adjust).ByCode["sh603580"]
		if !actual.Suspended[gap] || actual.MarketGap[gap] || !math.IsNaN(actual.Open[gap]) || !math.IsNaN(actual.Close[gap]) || !math.IsNaN(actual.Volume[gap]) {
			t.Fatalf("suspension slot: %+v", actual)
		}
		for _, expr := range []string{"boxz_upper", "boxz_lower", "boxz_breakout", "kdj_k()", "kdj_d()", "kdj_j()"} {
			t.Run(string(adjust)+"/"+expr, func(t *testing.T) {
				program, err := Compile(expr)
				if err != nil {
					t.Fatal(err)
				}
				for i := gap + 1; i < len(calendar); i++ {
					got, known := program.EvalValueAtDate(actual, calendar[i])
					want, wantKnown := program.EvalValueAtDate(reference, calendar[i])
					if !known || !wantKnown || math.IsNaN(got) || math.Abs(got-want) > 1e-9 {
						t.Fatalf("%s %s %s: got %v known=%v want %v known=%v", adjust, expr, calendar[i], got, known, want, wantKnown)
					}
				}
			})
		}
	}
	// A real market-package gap must still be unknown, not silently compressed.
	missing := append([]DaySlice(nil), days[:gap]...)
	missing = append(missing, days[gap+1:]...)
	broken := BuildPanelWithCalendar(calendar, missing, AdjustNone).ByCode["sh603580"]
	if !broken.MarketGap[gap] || broken.Suspended[gap] {
		t.Fatal("market gap became suspension")
	}
	program, err := Compile("boxz_upper")
	if err != nil {
		t.Fatal(err)
	}
	if _, known := program.EvalValueAtDate(broken, calendar[gap+1]); known {
		t.Fatal("real market gap was hidden")
	}
}
