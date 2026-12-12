package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/margin"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/northbound"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestScreenerM4Batch2All16FieldsAndStrictThreeValuedLogic(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	day := "2026-11-24"
	clk := testkit.ResolveClock(testkit.At("2026-11-24 15:35"), testkit.Calendar{})

	// 1. Seed all M4 resolvers with deterministic offline responses and call counters (verify lazy loading)
	var conceptsCalls, constituentsCalls, marginCalls, nbCalls, forecastCalls, unlockCalls, reduceCalls, buybackCalls, pledgeCalls, surveyCalls, hotCalls atomic.Int32

	cRes := concepts.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		conceptsCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":3,"data":[
			{"SECURITY_CODE":"600519","BOARD_NAME":"白酒","NEW_BOARD_CODE":"BK0896"},
			{"SECURITY_CODE":"600519","BOARD_NAME":"超级品牌","NEW_BOARD_CODE":"BK0811"},
			{"SECURITY_CODE":"300750","BOARD_NAME":"固态电池","NEW_BOARD_CODE":"BK0968"}
		]}}`), nil
	}, 0)
	defer concepts.Use(cRes)()

	constSnap := constituents.Snapshot{
		AsOf: day, Provider: constituents.SourceOfficial,
		CoveredIndexes: []string{"沪深300", "中证500", "中证1000", "科创50", "创业板指"},
		Rows: []constituents.Row{
			{Code: "sh600519", Indexes: []string{"沪深300"}},
			{Code: "sz300750", Indexes: []string{"沪深300", "创业板指"}},
		},
	}
	testkit.Put(t, store, resolve.Key{Dataset: constituents.DatasetID, Date: day}, constSnap, constituents.SourceOfficial, constituents.Basis)
	idxRes := constituents.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		constituentsCalls.Add(1)
		return nil, nil
	}, 0)
	defer constituents.Use(idxRes)()

	// Margin for evalDate=2026-11-24 strictly uses T-1 (2026-11-23, disclosed before open on 2026-11-24)
	mRes := margin.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		marginCalls.Add(1)
		if strings.Contains(endpoint, "2026-11-23") {
			return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
				{"SCODE":"600519","SECNAME":"贵州茅台","DATE":"2026-11-23 00:00:00","RZYE":20000000000,"RZJME":120000000},
				{"SCODE":"300750","SECNAME":"宁德时代","DATE":"2026-11-23 00:00:00","RZYE":15000000000,"RZJME":-50000000}
			]}}`), nil
		}
		return []byte(`{"success":false,"message":"返回数据为空"}`), nil
	}, 0)
	defer margin.Use(mRes)()

	nbRes := northbound.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		nbCalls.Add(1)
		if strings.Contains(endpoint, "RPT_MUTUAL_DEAL_HISTORY") {
			return []byte(`{"success":true,"result":{"pages":1,"count":5,"data":[
				{"TRADE_DATE":"2026-10-08 00:00:00"},{"TRADE_DATE":"2026-10-09 00:00:00"},
				{"TRADE_DATE":"2026-10-12 00:00:00"},{"TRADE_DATE":"2026-10-13 00:00:00"},
				{"TRADE_DATE":"2026-10-14 00:00:00"}
			]}}`), nil
		}
		if strings.Contains(endpoint, "pageSize=1") {
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-09-30 00:00:00","SECURITY_CODE":"600519"}]}}`), nil
		}
		// Seed 3 pages x 500 = 1500 SH/SZ rows so Complete=true matches Spec().Validate threshold!
		var items []string
		pageNum := 1
		if strings.Contains(endpoint, "pageNumber=2") {
			pageNum = 2
		} else if strings.Contains(endpoint, "pageNumber=3") {
			pageNum = 3
		}
		baseIdx := (pageNum - 1) * 500
		for i := 0; i < 500; i++ {
			idx := baseIdx + i
			code, ratio := fmt.Sprintf("%06d", 2000+idx), 1.0
			if idx == 0 {
				code, ratio = "600519", 6.8
			}
			items = append(items, fmt.Sprintf(`{"SECURITY_CODE":"%s","SECURITY_NAME":"股%d","TRADE_DATE":"2026-09-30 00:00:00","A_SHARES_RATIO":%.2f}`, code, idx, ratio))
		}
		return []byte(fmt.Sprintf(`{"success":true,"result":{"pages":3,"count":1500,"data":[%s]}}`, strings.Join(items, ","))), nil
	}, 0)
	defer northbound.Use(nbRes)()

	fRes := events.NewForecastResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		forecastCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
			{"SECURITY_CODE":"300750","SECURITY_NAME_ABBR":"宁德时代","NOTICE_DATE":"2026-11-20 00:00:00","REPORT_DATE":"2026-12-31 00:00:00","PREDICT_TYPE":"预增","INCREASE_JZ":85.5},
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","NOTICE_DATE":"2026-11-26 00:00:00","REPORT_DATE":"2026-12-31 00:00:00","PREDICT_TYPE":"预增","INCREASE_JZ":99.0}
		]}}`), nil
	}, 0)
	uRes := events.NewUnlockResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		unlockCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
			{"SECURITY_CODE":"300750","SECURITY_NAME_ABBR":"宁德时代","FREE_DATE":"2026-12-04 00:00:00","FREE_SHARES":1000,"FREE_RATIO":0.05}
		]}}`), nil
	}, 0)
	rRes := events.NewReduceResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		reduceCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
			{"SECURITY_CODE":"300750","SECURITY_NAME_ABBR":"宁德时代","NOTICE_DATE":"2026-11-18 00:00:00","DIRECTION":"减持","HOLDER_NAME":"甲","END_DATE":"2026-11-17","CHANGE_NUM":100}
		]}}`), nil
	}, 0)
	bRes := events.NewBuybackResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		buybackCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
			{"DIM_SCODE":"600519","SECURITYSHORTNAME":"贵州茅台","REPURPROGRESS":"004","UPDATEDATE":"2026-11-20 00:00:00","REPURSTARTDATE":"2026-10-01 00:00:00","REPURCODE":"RP1"}
		]}}`), nil
	}, 0)
	pRes := events.NewPledgeResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		pledgeCalls.Add(1)
		if strings.Contains(endpoint, "pageSize=1") {
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-11-20 00:00:00","SECURITY_CODE":"300750"}]}}`), nil
		}
		// Seed 2 pages x 500 = 1000 SH/SZ rows so Complete=true matches PledgeSpec().Validate threshold!
		pageNum := 1
		if strings.Contains(endpoint, "pageNumber=2") {
			pageNum = 2
		}
		baseIdx := (pageNum - 1) * 500
		var items []string
		for i := 0; i < 500; i++ {
			idx := baseIdx + i
			code, ratio := fmt.Sprintf("%06d", 2000+idx), 5.0
			if idx == 0 {
				code, ratio = "300750", 18.5
			}
			items = append(items, fmt.Sprintf(`{"SECURITY_CODE":"%s","SECURITY_NAME_ABBR":"股%d","TRADE_DATE":"2026-11-20 00:00:00","PLEDGE_RATIO":%.2f}`, code, idx, ratio))
		}
		return []byte(fmt.Sprintf(`{"success":true,"result":{"pages":2,"count":1000,"data":[%s]}}`, strings.Join(items, ","))), nil
	}, 0)
	sRes := events.NewSurveyResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		surveyCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","NOTICE_DATE":"2026-11-20 00:00:00","RECEIVE_START_DATE":"2026-11-19 00:00:00","RECEIVE_END_DATE":"2026-11-19","RECEIVE_WAY":"现场","RECEIVE_PLACE":"公司"},
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","NOTICE_DATE":"2026-11-10 00:00:00","RECEIVE_START_DATE":"2026-11-09 00:00:00","RECEIVE_END_DATE":"2026-11-09","RECEIVE_WAY":"电话","RECEIVE_PLACE":"线上"}
		]}}`), nil
	}, 0)
	defer events.UseResolvers(fRes, uRes, rRes, bRes, pRes, sRes)()

	// Contiguous 1..100 hotrank so MaxRank=100 confirms absence outside TOP 100
	var hotItems []string
	for i := 1; i <= 100; i++ {
		code, name := fmt.Sprintf("00%04d", 2000+i), fmt.Sprintf("热股%d", i)
		if i == 5 {
			code, name = "300750", "宁德时代"
		} else if i == 45 {
			code, name = "600519", "贵州茅台"
		}
		hotItems = append(hotItems, fmt.Sprintf(`{"code":"%s","name":"%s","order":%d,"rate":"%d"}`, code, name, i, 900000-i*1000))
	}
	hotPayload := []byte(`{"status_code":0,"data":{"stock_list":[` + strings.Join(hotItems, ",") + `]}}`)
	hRes := hotrank.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		hotCalls.Add(1)
		return hotPayload, nil
	}, 0)
	defer hotrank.Use(hRes)()

	// Seed 6 monthly historical valuation snapshots for 3Y rank
	anchors := valuation.MonthlyAnchorDatesWithClock(clk, day, 6)
	vRes := valuation.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":false,"message":"返回数据为空"}`), nil
	}, 0)
	defer valuation.Use(vRes)()
	for idx, d := range anchors {
		pe600519 := 15.0 + float64(idx)*5.0 // 15,20,25,30,35,40
		pb600519 := 5.0 + float64(idx)*1.0  // 5,6,7,8,9,10
		pe300750 := 20.0 + float64(idx)*4.0
		pb300750 := 3.0 + float64(idx)*0.5
		snap := valuation.DailySnapshot{
			Date: d, Provider: valuation.SourceEastmoney,
			Rows: []valuation.Row{
				{Code: "sh600519", Date: d, PETTM: &pe600519, PB: &pb600519},
				{Code: "sz300750", Date: d, PETTM: &pe300750, PB: &pb300750},
			},
		}
		testkit.Put(t, store, resolve.Key{Dataset: valuation.DatasetID, Date: d}, snap, valuation.SourceEastmoney, valuation.Basis)
	}

	// Build 3-stock universe: sh600519 (主板), sz300750 (创业板), bj920002 (北交所)
	f64 := func(v float64) *float64 { return &v }
	u := screenerUniverse{
		tradeDate: day, asOf: day + " 15:00:00", fetchedAt: day + " 15:00:05", provider: "test", finalized: true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Board: "主板", Price: f64(1460), ChangePct: f64(1.2), PE: f64(22), PB: f64(6.5), DividendYield: f64(3.56), AsOf: day + " 15:00:00"},
			{Code: "sz300750", Name: "宁德时代", Board: "创业板", Price: f64(250), ChangePct: f64(3.5), PE: f64(28), PB: f64(4.8), DividendYield: f64(1.20), AsOf: day + " 15:00:00"},
			{Code: "bj920002", Name: "万达轴承", Board: "北交所", Price: f64(46), ChangePct: f64(0.5), PE: f64(-10), PB: f64(3.7), DividendYield: f64(0.0), AsOf: day + " 15:00:00"},
		},
	}

	ctx := context.Background()

	// Case 1: Lazy loading check — dividend_yield only must NOT touch any Batch 2 resolvers
	resDiv := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "dividend_yield", Op: ">=", Value: 3.0, Enabled: true}},
	}, u, nil, false, nil)
	if resDiv.MatchedCount != 1 || resDiv.Rows[0].Code != "sh600519" {
		t.Fatalf("dividend_yield>=3 expected sh600519, got %+v", resDiv.Rows)
	}
	if conceptsCalls.Load()+marginCalls.Load()+nbCalls.Load()+forecastCalls.Load()+unlockCalls.Load()+reduceCalls.Load()+buybackCalls.Load()+pledgeCalls.Load()+surveyCalls.Load()+hotCalls.Load() != 0 {
		t.Fatalf("lazy-load violated: unused Batch 2 datasets were fetched for dividend_yield-only query")
	}

	// Case 2: Multi-label index_tags
	resIdx := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_idx", Field: "index_tags", Op: "==", Value: "创业板指", Enabled: true}},
	}, u, nil, false, nil)
	if resIdx.MatchedCount != 1 || resIdx.Rows[0].Code != "sz300750" {
		t.Fatalf("index_tags==创业板指 expected sz300750 (multi-tag), got %+v", resIdx.Rows)
	}

	// Case 3: Pledge ratio — sh600519 absent in complete SH/SZ table => 0% (HIT <=10%); sz300750=18.5% (MISS); bj920002 uncovered => UNKNOWN!
	resPledge := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_pl", Field: "pledge_ratio", Op: "<=", Value: 10.0, Enabled: true}},
	}, u, nil, false, nil)
	if resPledge.MatchedCount != 1 || resPledge.Rows[0].Code != "sh600519" || resPledge.UnknownCount != 1 {
		t.Fatalf("pledge<=10 expected 1 hit (sh600519) + 1 unknown (bj920002), got matched=%d unknown=%d rows=%+v",
			resPledge.MatchedCount, resPledge.UnknownCount, resPledge.Rows)
	}

	// Case 4: Northbound ratio — bj920002 uncovered => UNKNOWN; sz300750 absent => 0%; sh600519=6.8%
	resNB := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_nb", Field: "northbound_ratio", Op: ">=", Value: 5.0, Enabled: true}},
	}, u, nil, false, nil)
	if resNB.MatchedCount != 1 || resNB.Rows[0].Code != "sh600519" || resNB.UnknownCount != 1 {
		t.Fatalf("northbound>=5 expected 1 hit + 1 bj unknown, got matched=%d unknown=%d", resNB.MatchedCount, resNB.UnknownCount)
	}

	// Case 5: unlock_days >= 30 — both scalar rule AND expression formula must produce identical 2 hits + 0 unknown!
	resUnlock := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_ul", Field: "unlock_days", Op: ">=", Value: 30, Enabled: true}},
	}, u, nil, false, nil)
	if resUnlock.MatchedCount != 2 || resUnlock.UnknownCount != 0 {
		t.Fatalf("unlock_days>=30 expected 2 hits + 0 unknown, got matched=%d unknown=%d",
			resUnlock.MatchedCount, resUnlock.UnknownCount)
	}
	resUnlockExpr := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_ul_expr", Field: "expr", Op: "eval", Value: "unlock_days >= 30", Enabled: true}},
	}, u, nil, false, nil)
	if resUnlockExpr.MatchedCount != 2 || resUnlockExpr.UnknownCount != 0 {
		t.Fatalf("expr unlock_days>=30 expected 2 hits + 0 unknown (parity with scalar rule), got matched=%d unknown=%d",
			resUnlockExpr.MatchedCount, resUnlockExpr.UnknownCount)
	}

	// Case 6: hot_rank <= 20 — sz300750 (#5 HIT), sh600519 (#45 MISS), bj920002 (outside contiguous TOP100 -> MISS!)
	resHot := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_hot", Field: "hot_rank", Op: "<=", Value: 20, Enabled: true}},
	}, u, nil, false, nil)
	if resHot.MatchedCount != 1 || resHot.Rows[0].Code != "sz300750" || resHot.UnknownCount != 0 {
		t.Fatalf("hot_rank<=20 expected 1 hit + 0 unknown, got matched=%d unknown=%d", resHot.MatchedCount, resHot.UnknownCount)
	}

	// Case 7: Combo + nullable bool JSON serialization (known false serialized as false, not omitted!)
	resCombo := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_c", Field: "concept_tags", Op: "contains", Value: "白酒", Enabled: true},
			{ID: "r_m", Field: "margin_net_buy", Op: ">=", Value: 1e8, Enabled: true},
			{ID: "r_mb", Field: "margin_balance", Op: ">=", Value: 1e10, Enabled: true},
			{ID: "r_r", Field: "reduce_plan", Op: "==", Value: false, Enabled: true},
			{ID: "r_b", Field: "buyback_active", Op: "==", Value: true, Enabled: true},
			{ID: "r_s", Field: "inst_survey_30d", Op: ">=", Value: 2, Enabled: true},
			{ID: "r_pe3", Field: "pe_percentile_3y", Op: "<=", Value: 40.0, Enabled: true},
			{ID: "r_pb3", Field: "pb_percentile_3y", Op: "<=", Value: 40.0, Enabled: true},
			{ID: "r_expr", Field: "expr", Op: "eval", Value: "dividend_yield >= 3 and pe_percentile_3y <= 40", Enabled: true},
		},
	}, u, nil, false, nil)
	if resCombo.MatchedCount != 1 || resCombo.Rows[0].Code != "sh600519" {
		t.Fatalf("combo Batch 2 filter expected sh600519, got matched=%d unknown=%d rows=%+v",
			resCombo.MatchedCount, resCombo.UnknownCount, resCombo.Rows)
	}
	rawRowJSON, _ := json.Marshal(resCombo.Rows[0])
	if !strings.Contains(string(rawRowJSON), `"reduce_plan":false`) || !strings.Contains(string(rawRowJSON), `"buyback_active":true`) {
		t.Fatalf("expected nullable bool JSON to preserve explicit false and true, got %s", string(rawRowJSON))
	}

	// Case 8: Forecast type + YoY
	resForecast := evaluateScreenWithClock(ctx, clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_ft", Field: "earnings_forecast_type", Op: "in", Value: []string{"预增", "扭亏"}, Enabled: true},
			{ID: "r_fy", Field: "forecast_profit_yoy", Op: ">=", Value: 50, Enabled: true},
		},
	}, u, nil, false, nil)
	if resForecast.MatchedCount != 1 || resForecast.Rows[0].Code != "sz300750" {
		t.Fatalf("forecast expected only sz300750, got matched=%d rows=%+v", resForecast.MatchedCount, resForecast.Rows)
	}
}

func TestScreenerM4PostCloseDividendCopyPartialCoverageAndValuationSettlementGate(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	day := "2026-11-24"
	clk := testkit.ResolveClock(testkit.At("2026-11-24 16:00"), testkit.Calendar{})
	f64 := func(v float64) *float64 { return &v }

	// 1. Blocker #7 regression: when BOTH target-day TDX post-close panel AND same-day post-close quote exist,
	// desktop MUST copy DividendYield from quote snapshot!
	panel := &screener.Panel{
		Coverage: screener.PanelCoverage{
			TargetDate:   day,
			HasTargetTDX: true,
			TargetDates:  []string{day},
		},
		ByCode: map[string]*screener.Series{
			"sh600519": {
				Code: "sh600519", Name: "贵州茅台", Dates: []string{day},
				Open: []float64{1450}, High: []float64{1465}, Low: []float64{1445}, Close: []float64{1460}, PrevClose: []float64{1442},
				Volume: []float64{10000}, Amount: []float64{1.46e9}, IsST: []bool{false}, IsZT: []float64{0}, IsDT: []float64{0},
			},
		},
	}
	u := screenerUniverse{
		tradeDate: day, asOf: day + " 15:00:00", fetchedAt: day + " 15:05:00", provider: "tencent", finalized: true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Board: "主板", Price: f64(1460), PE: f64(22), PB: f64(6.5), DividendYield: f64(4.0), AsOf: day + " 15:00:00"},
		},
	}
	evalDiv := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		ID:    "b_div",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_div", Field: "dividend_yield", Op: ">=", Value: 3.5, Enabled: true}},
	}, u, nil, "", false, panel)
	if evalDiv.result.MatchedCount != 1 || evalDiv.result.Rows[0].DividendYield == nil || *evalDiv.result.Rows[0].DividendYield != 4.0 {
		t.Fatalf("Blocker #7 regression: post-close TDX+quote must copy DividendYield=4.0, got matched=%d rows=%+v",
			evalDiv.result.MatchedCount, evalDiv.result.Rows)
	}

	// 2. Blocker #4 regression: stock present in pledge table with nil PledgeRatio MUST stay EvalUnknown (never 0%!)
	pSnap := events.PledgeSnapshot{
		AsOf: day, StatDate: "2026-11-20", AvailableDate: "2026-11-23", Complete: true,
		Provider: events.SourceEastmoneyPledge, CoveredMarkets: []string{"sh", "sz"},
		Rows: []events.PledgeRow{{Code: "sh600519", StatDate: "2026-11-20", PledgeRatio: nil}},
	}
	for i := 0; i < 1005; i++ {
		pSnap.Rows = append(pSnap.Rows, events.PledgeRow{
			Code: fmt.Sprintf("sz00%04d", 1000+i), StatDate: "2026-11-20", PledgeRatio: f64(5.0),
		})
	}
	testkit.Put(t, store, resolve.Key{Dataset: events.DatasetPledge, Date: day}, pSnap, events.SourceEastmoneyPledge, events.PledgeSpec().Basis)
	defer events.UseResolvers(nil, nil, nil, nil, events.NewPledgeResolver(clk, nil, 0), nil)()
	evalNullPledge := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_pl", Field: "pledge_ratio", Op: "<=", Value: 10.0, Enabled: true}},
	}, u, nil, "", false, panel)
	if evalNullPledge.result.MatchedCount != 0 || evalNullPledge.result.UnknownCount != 1 {
		t.Fatalf("Blocker #4 regression: stock with nil PledgeRatio must stay EvalUnknown (not 0%%), got matched=%d unknown=%d",
			evalNullPledge.result.MatchedCount, evalNullPledge.result.UnknownCount)
	}

	// 3. Blocker #6 Part B regression: 6/36 valuation history months returns preview PEPercentile3Y,
	// AND sets snapshotIncomplete=true so dynamic board does NOT finalize LastSettledDate prematurely!
	anchors := valuation.MonthlyAnchorDatesWithClock(clk, day, 6)
	vRes := valuation.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":false,"message":"返回数据为空"}`), nil
	}, 0)
	defer valuation.Use(vRes)()
	for idx, d := range anchors {
		pe := 15.0 + float64(idx)*5.0
		pb := 5.0 + float64(idx)*1.0
		testkit.Put(t, store, resolve.Key{Dataset: valuation.DatasetID, Date: d}, valuation.DailySnapshot{
			Date: d, Provider: valuation.SourceEastmoney,
			Rows: []valuation.Row{{Code: "sh600519", Date: d, PETTM: &pe, PB: &pb}},
		}, valuation.SourceEastmoney, valuation.Basis)
	}
	valSpec := ScreenSpec{
		ID: "dyn_val_3y", Name: "低估分位",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_pe3", Field: "pe_percentile_3y", Op: "<=", Value: 50.0, Enabled: true}},
	}
	evalVal := evaluateScreenFull(resolve.WithOffline(context.Background()), clk, valSpec, u, nil, "", false, panel)
	if evalVal.result.MatchedCount != 1 {
		t.Fatalf("expected preview PEPercentile3Y hit on 6/36 months, got matched=%d", evalVal.result.MatchedCount)
	}
	if !evalVal.snapshotIncomplete {
		t.Fatalf("Blocker #6 regression: 6/36 valuation backfill must set snapshotIncomplete=true")
	}
	state := &DynamicBoardState{}
	boardEvs, applied := applyBoardEvaluation(state, valSpec, evalVal, day+" 16:00:00", true)
	if applied || len(boardEvs) != 0 || len(state.Members) != 0 || state.LastSettledDate != "" {
		t.Fatalf("B5 regression: dynamic board must NOT mutate members or emit Settled events while valuation history incomplete, got applied=%v evs=%d members=%d settled=%q",
			applied, len(boardEvs), len(state.Members), state.LastSettledDate)
	}

	// B3 regression: partial concepts snapshot (Complete=false) must NOT allow `not_contains` to falsely hit absent stock!
	cPartial := concepts.NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
			{"SECURITY_CODE":"300750","BOARD_NAME":"固态电池","NEW_BOARD_CODE":"BK0968"}
		]}}`), nil
	}, 0)
	defer concepts.Use(cPartial)()
	evalPartialConcept := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r_nc", Field: "concept_tags", Op: "not_contains", Value: "白酒", Enabled: true}},
	}, u, nil, "", false, panel)
	if evalPartialConcept.result.MatchedCount != 0 || evalPartialConcept.result.UnknownCount != 1 {
		t.Fatalf("B3 regression: partial concepts must return EvalUnknown on not_contains for absent stock, got matched=%d unknown=%d",
			evalPartialConcept.result.MatchedCount, evalPartialConcept.result.UnknownCount)
	}
	// Ensure missing-last sorting for nullable ReducePlan *bool
	tVal, fVal := true, false
	rowsToSort := []ScreenerRow{
		{Code: "sh600001", ReducePlan: nil},
		{Code: "sh600002", ReducePlan: &fVal},
		{Code: "sh600003", ReducePlan: &tVal},
	}
	sortScreenerRows(rowsToSort, "reduce_plan", true)
	if rowsToSort[2].Code != "sh600001" {
		t.Fatalf("expected nil ReducePlan to sort last in asc order, got order %s,%s,%s",
			rowsToSort[0].Code, rowsToSort[1].Code, rowsToSort[2].Code)
	}
	_ = market.AtLimitUp
}
