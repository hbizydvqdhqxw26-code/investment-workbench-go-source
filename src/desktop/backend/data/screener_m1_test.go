package data

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestScreenerM1CatalogHasSixDomainsAndBlocks(t *testing.T) {
	cat := GetScreenerCatalog()
	if len(cat.Fields) < 70 {
		t.Fatalf("expected >= 70 catalog fields, got %d", len(cat.Fields))
	}
	if cat.ReadyCount < 50 {
		t.Fatalf("expected >= 50 ready Batch 1 fields, got %d", cat.ReadyCount)
	}
	if len(cat.Blocks) < 25 {
		t.Fatalf("expected >= 25 pattern blocks, got %d", len(cat.Blocks))
	}
	domains := map[string]int{}
	for _, f := range cat.Fields {
		domains[f.Domain]++
	}
	for _, d := range []string{
		screener.DomainQuoteValuation,
		screener.DomainFinancials,
		screener.DomainCapitalChips,
		screener.DomainTechnicalPattern,
		screener.DomainSentimentPool,
		screener.DomainBasicEvents,
	} {
		if domains[d] == 0 {
			t.Fatalf("catalog missing domain %s", d)
		}
	}
}

func TestScreenerM1LazyAuxiliaryDatasetLoadingAndEvaluation(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	clk := testkit.ResolveClock(testkit.At("2026-11-23 19:00"), testkit.Calendar{})

	var finCalls, lhbCalls, mfCalls atomic.Int32
	t.Cleanup(financials.Use(financials.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		finCalls.Add(1)
		return []byte(`{"result":{"pages":1,"data":[{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","REPORTDATE":"2026-09-30 00:00:00","NOTICE_DATE":"2026-10-25 00:00:00","QDATE":"2026Q3","PUBLISHNAME":"白酒","BASIC_EPS":50.2,"DEDUCT_BASIC_EPS":50.1,"BPS":180.0,"WEIGHTAVG_ROE":24.5,"TOTAL_OPERATE_INCOME":120000000000,"YSTZ":15.2,"YSHZ":4.1,"PARENT_NETPROFIT":60000000000,"SJLTZ":16.8,"SJLHZ":5.0,"XSMLL":91.5,"MGJYXJJE":45.0}]}}`), nil
	}, 0)))
	t.Cleanup(lhb.Use(lhb.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		lhbCalls.Add(1)
		return []byte(`{"result":{"pages":1,"data":[{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","TRADE_DATE":"2026-11-23 00:00:00","EXPLANATION":"日涨幅偏离值达到7%","BILLBOARD_NET_AMT":85000000,"BILLBOARD_BUY_AMT":120000000,"BILLBOARD_SELL_AMT":35000000,"BILLBOARD_DEAL_AMT":155000000,"DEAL_AMOUNT_RATIO":18.5,"DEAL_NET_RATIO":10.2}]}}`), nil
	}, 0)))
	t.Cleanup(moneyflow.Use(moneyflow.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		mfCalls.Add(1)
		return []byte(`[{"symbol":"sh600519","name":"贵州茅台","amount":"5000000000","netamount":"420000000","ratioamount":"0.084","r0_net":"380000000","r0_ratio":"0.076","r3_net":"-40000000","r3_ratio":"-0.008"}]`), nil
	}, 0)))

	f := func(v float64) *float64 { return &v }
	iv := func(v int) *int { return &v }
	bv := func(v bool) *bool { return &v }

	u := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		provider:  "test",
		rows: []ScreenerRow{
			{
				Code: "sh600519", Name: "贵州茅台", Board: "主板",
				Price: f(1500), PreClose: f(1450), ChangePct: f(3.45), Amount: f(5e9),
				PE: f(22.5), PB: f(8.1), Amplitude: f(4.2), AsOf: "2026-11-23 15:00:00",
			},
			{
				Code: "sz000001", Name: "平安银行", Board: "主板",
				Price: f(12.1), PreClose: f(11.0), ChangePct: f(10.0), Amount: f(1e9), FloatMV: f(2e10),
				PE: f(5.6), PB: f(0.6), InZT: true, BoardCount: iv(1), Days: iv(3), Boards: iv(2),
				SealFund: f(2e8), FirstSeal: "09:32:00", BoardType: "自然板", Promoted: bv(true),
				AsOf: "2026-11-23 15:00:00",
			},
		},
	}
	computePoolRatios(&u.rows[1])

	// 1. 纯行情/估值/四池条件：绝对不触发财务、龙虎榜、新浪资金流拉取
	resBasic := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "pe_ttm", Op: "<=", Value: 10, Enabled: true},
			{ID: "r2", Field: "first_seal", Op: "<=", Value: "09:35:00", Enabled: true},
			{ID: "r3", Field: "seal_amount_ratio", Op: ">=", Value: 15, Enabled: true},
			{ID: "r4", Field: "promoted", Op: "==", Value: true, Enabled: true},
		},
	}, u, nil, "", false, nil).result
	if resBasic.MatchedCount != 1 || resBasic.Rows[0].Code != "sz000001" {
		t.Fatalf("expected sz000001 match on valuation+pool fields, got matched=%d rows=%+v", resBasic.MatchedCount, resBasic.Rows)
	}
	if finCalls.Load() != 0 || lhbCalls.Load() != 0 || mfCalls.Load() != 0 {
		t.Fatalf("lazy loading violated: fin=%d lhb=%d mf=%d", finCalls.Load(), lhbCalls.Load(), mfCalls.Load())
	}

	// 2. 财务条件：仅触发 financials，不触发 lhb / moneyflow
	resFin := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_roe", Field: "roe", Op: ">=", Value: 20, Enabled: true},
			{ID: "r_gm", Field: "gross_margin", Op: ">=", Value: 80, Enabled: true},
		},
	}, u, nil, "", false, nil).result
	if resFin.MatchedCount != 1 || resFin.Rows[0].Code != "sh600519" {
		t.Fatalf("expected sh600519 match on ROE+gross_margin, got %+v", resFin)
	}
	if finCalls.Load() == 0 || lhbCalls.Load() != 0 || mfCalls.Load() != 0 {
		t.Fatalf("expected only financials called: fin=%d lhb=%d mf=%d", finCalls.Load(), lhbCalls.Load(), mfCalls.Load())
	}

	// 3. 龙虎榜条件：触发 lhb
	resLHB := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_lhb", Field: "in_lhb", Op: "==", Value: true, Enabled: true},
			{ID: "r_net", Field: "lhb_net_buy", Op: ">=", Value: 5e7, Enabled: true},
		},
	}, u, nil, "", false, nil).result
	if resLHB.MatchedCount != 1 || resLHB.Rows[0].Code != "sz000001" {
		t.Fatalf("expected sz000001 match on LHB, got %+v", resLHB)
	}
	if lhbCalls.Load() == 0 || mfCalls.Load() != 0 {
		t.Fatalf("expected lhb loaded without moneyflow: lhb=%d mf=%d", lhbCalls.Load(), mfCalls.Load())
	}

	// 4. 新浪资金流条件：触发 moneyflow
	resMF := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_mf", Field: "sina_net_pct", Op: ">=", Value: 5, Enabled: true},
		},
	}, u, nil, "", false, nil).result
	if resMF.MatchedCount != 1 || resMF.Rows[0].Code != "sh600519" {
		t.Fatalf("expected sh600519 match on sina_net_pct, got %+v", resMF)
	}
	if mfCalls.Load() == 0 {
		t.Fatalf("expected moneyflow called")
	}

	// 5. Batch 2 planned 字段严格归入 unknown，绝不伪造命中
	resPlanned := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_plan", Field: "hot_rank", Op: "<=", Value: 50, Enabled: true},
		},
	}, u, nil, "", false, nil).result
	if resPlanned.MatchedCount != 0 || resPlanned.UnknownCount != 2 || resPlanned.DataStatus != contract.StatusUnavailable {
		t.Fatalf("expected planned field to yield all unknown, got matched=%d unknown=%d status=%s", resPlanned.MatchedCount, resPlanned.UnknownCount, resPlanned.DataStatus)
	}
}

func TestScreenerM1PatternBlockAndDerivedRulesEndToEnd(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	dates := []string{
		"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06",
		"2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13",
		"2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20",
	}
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })

	rowsByDate := map[string][]market.TDXDailyRow{}
	prevC := 10.0
	for i, d := range dates {
		c := prevC * 1.02
		if i == 10 { // 2026-11-16 涨停
			c = math.Round(prevC*1.10*100) / 100
		}
		rowsByDate[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: prevC, High: c, Low: prevC, Close: c, PrevClose: prevC, Volume: 100000, AmountYuan: c * 100000},
		}
		prevC = c
	}
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		rows, ok := rowsByDate[day]
		if !ok {
			return nil, fmt.Errorf("missing %s", day)
		}
		return rows, nil
	}
	for _, d := range dates {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	// 1. 实时/盘后筛选：形态积木 (field="block") + 多周期派生标量 (pct_5d, zt_count_10d)
	res := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "blk1", Field: "block", Op: "eval", Value: map[string]any{"id": "recent_zt", "params": map[string]any{"n": 10, "min_count": 1}}, Enabled: true},
			{ID: "d1", Field: "pct_5d", Op: ">=", Value: 5.0, Enabled: true},
			{ID: "d2", Field: "zt_count_10d", Op: ">=", Value: 1, Enabled: true},
		},
	}, screenerUniverse{}, nil, "", false, nil).result
	if res.MatchedCount != 1 || res.Rows[0].Code != "sh600519" {
		t.Fatalf("expected sh600519 match on block+derived rules, got matched=%d err=%q status=%s", res.MatchedCount, res.Error, res.DataStatus)
	}
	if res.Rows[0].Pct5D == nil || *res.Rows[0].Pct5D < 5 {
		t.Fatalf("expected populated Pct5D >= 5, got %v", res.Rows[0].Pct5D)
	}

	// 2. 历史验证：同一个 block 规则 + 派生标量 + 历史股本换手率
	t.Cleanup(sources.UseShareCapitalSeries(func(_ context.Context, reqDates []string) (map[string]map[string]market.ShareCapital, error) {
		m := map[string]market.ShareCapital{}
		for _, d := range reqDates {
			// Volume=100,000 shares (1,000 hands); Float=1,000,000 shares => turnover=10%
			m[d] = market.ShareCapital{Float: 1_000_000, Total: 2_000_000}
		}
		return map[string]map[string]market.ShareCapital{"sh600519": m}, nil
	}))
	studyRes, err := studyStockScreenerWithClock(context.Background(), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{
				{ID: "blk1", Field: "block", Op: "eval", Value: "recent_zt", Value2: map[string]float64{"n": 5, "min_count": 1}, Enabled: true},
				{ID: "tv1", Field: "turnover", Op: ">=", Value: 5.0, Enabled: true},
			},
		},
		LookbackDays: 15,
		Horizons:     []int{1, 3},
	})
	if err != nil {
		t.Fatalf("StudyStockScreener with block + historical turnover failed: %v", err)
	}
	if studyRes.RawSignals == 0 {
		t.Fatalf("expected >= 1 historical signals from block+turnover study, got %+v", studyRes)
	}
}

func TestScreenerSourceCatalogRulesEndToEnd(t *testing.T) {
	const day, code = "2026-11-20", "sh600519"
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	dates, err := clock.TradingDaysBack(day, 251)
	if err != nil || len(dates) != 251 {
		t.Fatalf("need 251 fixture dates: got %d, %v", len(dates), err)
	}
	rows := make(map[string]market.TDXDailyRow, len(dates))
	caps := make(map[string]market.ShareCapital, len(dates))
	for _, date := range dates {
		row := market.TDXDailyRow{
			Date: date, Market: "sh", Code: "600519", Name: "测试样本",
			Open: 100, High: 101, Low: 99, Close: 100, PrevClose: 100, Volume: 10_000, AmountYuan: 1_000_000,
		}
		switch date {
		case dates[1]: // Confirmed box breakout above 101 with volume 3x the prior mean.
			row.High, row.Close, row.Volume, row.AmountYuan = 105, 104, 30_000, 3_120_000
		case day: // Close above the anchor with five times yesterday's volume and a lower close.
			row.Open, row.High, row.Low, row.Close, row.PrevClose = 101, 103, 101, 102, 104
			row.Volume, row.AmountYuan = 150_000, 15_300_000
		}
		rows[date] = row
		caps[date] = market.ShareCapital{Float: float64(row.Volume) * 25, Total: 10_000_000}
	}
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
		row, ok := rows[date]
		if !ok {
			return nil, fmt.Errorf("unexpected fixture date %s", date)
		}
		return []market.TDXDailyRow{row}, nil
	}
	for _, date := range dates {
		if _, err := sources.TDXDay(t.Context(), date, true); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(sources.UseShareCapitalSeries(func(context.Context, []string) (map[string]map[string]market.ShareCapital, error) {
		return map[string]map[string]market.ShareCapital{code: caps}, nil
	}))
	ctx := screener.WithScanClock(resolve.WithOffline(t.Context()), clock)
	for _, tc := range []struct {
		field, op string
		value     any
		expr      string
	}{
		{"td_weak_rec", "==", false, "td_weak_rec == 0"},
		{"boxz_flat", "==", true, "boxz_flat > 0"},
		{"boxz_tight", "==", true, "boxz_tight > 0"},
		{"boxz_frozen_upper", "==", 101.0, "boxz_frozen_upper == 101"},
		{"pvol_v5_up", "==", false, "pvol_v5_up == 0"},
		{"pvol_v5_dn", "==", true, "pvol_v5_dn > 0"},
		{"pvol_v2_up", "==", false, "pvol_v2_up == 0"},
		{"pvol_v2_dn", "!=", true, "pvol_v2_dn == 0"},
		{"pvol_shrink", "==", false, "pvol_shrink == 0"},
		{"pvol_vol_yin_y", "==", true, "pvol_vol_yin_y > 0"},
		{"pvol_heap_wma5_up", "==", true, "pvol_heap_wma5_up > 0"},
		{"fish_xyshsl", ">=", 3.8, "fish_xyshsl >= 3.8"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			for _, rule := range []ScreenRule{
				{ID: tc.field, Field: tc.field, Op: tc.op, Value: tc.value, Enabled: true},
				{ID: tc.field, Field: "expr", Op: "eval", Value: tc.expr, Enabled: true},
			} {
				result := RunStockScreener(ctx, ScreenSpec{
					Scope: ScreenScope{Kind: "codes", Codes: []string{code}},
					Rules: []ScreenRule{rule},
				})
				if result.MatchedCount != 1 || result.EvaluableCount != 1 || result.UnknownCount != 0 ||
					len(result.Rows) != 1 || result.Rows[0].Code != code || result.TargetDate != day {
					t.Errorf("rule %s %v: matched=%d evaluable=%d unknown=%d date=%s error=%q",
						rule.Field, rule.Value, result.MatchedCount, result.EvaluableCount, result.UnknownCount, result.TargetDate, result.Error)
				}
			}
		})
	}
}

func TestScreenerM1AntiLeakageAndPartialLHBGuards(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	clk := testkit.ResolveClock(testkit.At("2026-11-23 19:00"), testkit.Calendar{})

	// 1. 龙虎榜仅深交所备源成功时：深市 sz000488 命中，沪市 sh600519 与北交所 bj920001 必须为 unknown（绝不误判为未上榜）
	t.Cleanup(lhb.Use(lhb.NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if endpoint != "" && len(endpoint) > 0 && (endpoint[8] == 'd') { // datacenter-web.eastmoney.com
			return nil, fmt.Errorf("eastmoney down")
		}
		return []byte(`[{"metadata":{"pagecount":1},"data":[{"dqrq":"2026-11-23","zqdm":"000488","zqjc":"ST晨鸣","cjje":"0.44","plyy":"日价格跌幅偏离值"}]}]`), nil
	}, 0)))

	// 2. 行情回退到 2026-11-18 时，用该日的已定稿财务版本；
	//    晚于评估日的快照与披露都不可用于筛选。
	var futureFinancialCalls atomic.Int32
	t.Cleanup(financials.Use(financials.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		futureFinancialCalls.Add(1)
		return []byte(`{"result":{"pages":1,"data":[
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","REPORTDATE":"2026-09-30 00:00:00","NOTICE_DATE":"2026-11-20 00:00:00","QDATE":"2026Q3","WEIGHTAVG_ROE":25.0},
			{"SECURITY_CODE":"000488","SECURITY_NAME_ABBR":"晨鸣纸业","REPORTDATE":"2026-09-30 00:00:00","NOTICE_DATE":"2026-10-25 00:00:00","QDATE":"2026Q3","WEIGHTAVG_ROE":22.0},
			{"SECURITY_CODE":"600000","SECURITY_NAME_ABBR":"浦发银行","REPORTDATE":"2026-09-30 00:00:00","NOTICE_DATE":"","QDATE":"2026Q3","WEIGHTAVG_ROE":24.0}
		]}}`), nil
	}, 0)))
	oldROE, lateROE := 22.0, 25.0
	archived := make([]financials.Row, 3000)
	archived[0] = financials.Row{Code: "sz000488", ReportDate: "2026-09-30", NoticeDate: "2026-10-25", ROE: &oldROE}
	archived[1] = financials.Row{Code: "sh600519", ReportDate: "2026-09-30", NoticeDate: "2026-11-20", ROE: &lateROE}
	baseROE := 10.0
	for i := 2; i < len(archived); i++ {
		archived[i] = financials.Row{
			Code:       fmt.Sprintf("sz00%04d", 2000+i),
			ReportDate: "2026-09-30",
			NoticeDate: "2026-10-25",
			ROE:        &baseROE,
		}
	}
	testkit.Put(t, store, resolve.Key{Dataset: financials.DatasetID, Date: "2026-11-18"}, financials.MarketSnapshot{
		AsOf: "2026-11-18", Rows: archived,
	}, financials.SourceEastmoney, financials.Basis)
	t.Cleanup(moneyflow.Use(moneyflow.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		return []byte(`[{"symbol":"sh600519","name":"贵州茅台","amount":"5000000000","netamount":"420000000","ratioamount":"0.084","r0_net":"380000000","r0_ratio":"0.076","r3_net":"-40000000","r3_ratio":"-0.008"}]`), nil
	}, 0)))

	f := func(v float64) *float64 { return &v }
	uToday := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		rows: []ScreenerRow{
			{Code: "sz000488", Name: "晨鸣纸业", Board: "主板", Price: f(2.0), PreClose: f(2.0), ChangePct: f(0), AsOf: "2026-11-23 15:00:00"},
			{Code: "sh600519", Name: "贵州茅台", Board: "主板", Price: f(1500), PreClose: f(1500), ChangePct: f(0), AsOf: "2026-11-23 15:00:00"},
			{Code: "bj920001", Name: "北交样本", Board: "北交所", Price: f(10), PreClose: f(10), ChangePct: f(0), AsOf: "2026-11-23 15:00:00"},
		},
	}
	resLHB := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "lhb1", Field: "in_lhb", Op: "==", Value: false, Enabled: true}},
	}, uToday, nil, "", false, nil).result
	if resLHB.MatchedCount != 0 || resLHB.UnknownCount != 2 {
		t.Fatalf("SZSE-only LHB must keep sh/bj as unknown (not in_lhb=false): matched=%d unknown=%d", resLHB.MatchedCount, resLHB.UnknownCount)
	}

	uStale := screenerUniverse{
		tradeDate: "2026-11-18",
		asOf:      "2026-11-18 15:00:00",
		stale:     true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Board: "主板", Price: f(1500), PreClose: f(1500), ChangePct: f(0), AsOf: "2026-11-18 15:00:00"},
			{Code: "sz000488", Name: "晨鸣纸业", Board: "主板", Price: f(2.0), PreClose: f(2.0), ChangePct: f(0), AsOf: "2026-11-18 15:00:00"},
			{Code: "sh600000", Name: "浦发银行", Board: "主板", Price: f(9.0), PreClose: f(9.0), ChangePct: f(0), AsOf: "2026-11-18 15:00:00"},
		},
	}
	// sh600519 尚未披露，sh600000 只有之后的快照，只有 sz000488 已知并命中。
	resFinStale := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "fin1", Field: "roe", Op: ">=", Value: 20, Enabled: true}},
	}, uStale, nil, "", false, nil).result
	if resFinStale.MatchedCount != 1 || resFinStale.Rows[0].Code != "sz000488" || resFinStale.UnknownCount != 2 {
		t.Fatalf("future/undated NoticeDate leaked into stale evalDate: matched=%d unknown=%d rows=%+v", resFinStale.MatchedCount, resFinStale.UnknownCount, resFinStale.Rows)
	}
	if futureFinancialCalls.Load() != 0 {
		t.Fatalf("historical evaluation fetched the current financial snapshot")
	}

	// 旧日 2026-11-18：2026-11-23 的资金流日期不匹配 -> 全部 unknown，绝不混用未来资金流
	resMFStale := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "mf1", Field: "sina_net_pct", Op: ">=", Value: 5, Enabled: true}},
	}, uStale, nil, "", false, nil).result
	if resMFStale.MatchedCount != 0 || resMFStale.UnknownCount != 3 {
		t.Fatalf("future moneyflow leaked into stale evalDate: matched=%d unknown=%d", resMFStale.MatchedCount, resMFStale.UnknownCount)
	}
}

func TestScreenerChipProfitPlanAndSealBreaksPool(t *testing.T) {
	plan, err := compileScreen(ScreenSpec{Rules: []ScreenRule{{Field: "chip_profit_ratio", Op: ">=", Value: 20, Enabled: true}}})
	if err != nil || !plan.usesShareCap {
		t.Errorf("chip profit plan misses history share capital: %+v, %v", plan, err)
	}
	breaks := 2
	const day = "2026-11-23"
	u := screenerUniverse{tradeDate: day, asOf: day + " 15:00:00", poolUnavailable: map[string]bool{"zb": true},
		rows: []ScreenerRow{{Code: "sh600519", SealBreaks: &breaks, InZT: true, AsOf: day + " 15:00:00"}}}
	candidates := resolveEvalCandidates(nil, false, day, day, day, false, u, nil)
	if len(candidates) != 1 {
		t.Fatalf("candidates=%+v", candidates)
	}
	item := &candidates[0]
	hit, _, _ := evalScalarRule(item, ScreenRule{Field: "seal_breaks", Op: ">=", Value: 2}, map[string]bool{"zb": true}, auxDatasetStatus{})
	if hit != screener.EvalHit {
		t.Errorf("known ZT seal breaks depends on unavailable ZB: %v", hit)
	}
}

func TestScreenerFinancialFailureIncludesUpstreamReason(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	clk := testkit.ResolveClock(testkit.At("2026-11-24 00:05"), testkit.Calendar{})
	r := financials.NewResolver(clk, func(context.Context, string, string) ([]byte, error) {
		return nil, fmt.Errorf("东财第 2 页连接失败")
	}, 0)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(financials.Use(r))
	u := screenerUniverse{tradeDate: "2026-11-23", asOf: "2026-11-23 15:00:00",
		rows: []ScreenerRow{{Code: "sh600519", AsOf: "2026-11-23 15:00:00"}}}
	spec := ScreenSpec{Scope: ScreenScope{Kind: "all"}, Rules: []ScreenRule{{Field: "roe", Op: ">=", Value: 1, Enabled: true}}}
	res := evaluateScreenFull(t.Context(), clk, spec, u, nil, "", false, nil).result
	if res.UnknownCount != 1 || res.MatchedCount != 0 || !strings.Contains(res.Error, "东财第 2 页连接失败") {
		t.Fatalf("financial failure lost: %+v", res)
	}
}

func TestScreenerMainFlowCoverageDoesNotUseSinaNet(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	clk := testkit.ResolveClock(testkit.At("2026-11-23 19:00"), testkit.Calendar{})
	t.Cleanup(moneyflow.Use(moneyflow.NewResolver(clk, func(context.Context, string, string) ([]byte, error) {
		return []byte("[{symbol:\"sh600519\",netamount:\"25\",ratioamount:\"0.04\",r0_net:\"50\",r0_ratio:\"0.07\"}]"), nil
	}, 0)))
	u := screenerUniverse{tradeDate: "2026-11-23", asOf: "2026-11-23 15:00:00",
		rows: []ScreenerRow{{Code: "sh600519", AsOf: "2026-11-23 15:00:00"}}}
	spec := ScreenSpec{Scope: ScreenScope{Kind: "all"}, Rules: []ScreenRule{
		{ID: "sina", Field: "sina_net_amount", Op: ">=", Value: 20, Enabled: true},
		{ID: "main", Field: "main_net", Op: ">=", Value: 20, Enabled: true},
	}}
	res := evaluateScreenFull(t.Context(), clk, spec, u, nil, "", true, nil).result
	if res.UnknownCount != 1 || res.MatchedCount != 0 || !strings.Contains(res.Error, screener.MainFlowCoverageNote) {
		t.Fatalf("main flow masked by Sina coverage: %+v", res)
	}
}
