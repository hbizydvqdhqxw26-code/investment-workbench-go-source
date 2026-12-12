package data

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
)

func TestScreenerM2ZeroVolumeSuspensionSession(t *testing.T) {
	const day = "2026-11-23"
	for _, tc := range []struct {
		name, quote, batch, now string
		explicit                bool
		want                    screener.EvalOutcome
	}{
		{"auction starts", day + " 09:15:00", "", "09:15", false, screener.EvalHit},
		{"auction ends", day + " 09:29:59", "", "09:29", false, screener.EvalHit},
		{"quote before open wins over clock", day + " 09:25:00", "", "09:35", false, screener.EvalHit},
		{"batch auction", "", day + " 09:25:00", "09:35", false, screener.EvalHit},
		{"clock auction", "", "", "09:25", false, screener.EvalHit},
		{"continuous starts", day + " 09:30:00", "", "09:30", false, screener.EvalMiss},
		{"clock continuous", "", "", "10:00", false, screener.EvalMiss},
		{"no time compatibility", day, "", "", false, screener.EvalMiss},
		{"explicit suspension during auction", day + " 09:20:00", "", "09:20", true, screener.EvalMiss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := resolve.Clock{}
			if tc.now != "" {
				clock = testkit.ResolveClock(testkit.At(day+" "+tc.now), testkit.Calendar{})
			}
			u := screenerUniverse{tradeDate: day, asOf: tc.batch, rows: []ScreenerRow{{Code: "sh600001", Volume: ptrF(0), Suspended: tc.explicit, AsOf: tc.quote}}}
			spec := ScreenSpec{Scope: ScreenScope{Kind: "all"}, Exclude: ScreenExclusions{ExcludeSuspended: true}}
			eval := evaluateScreenFull(resolve.WithOffline(t.Context()), clock, spec, u, nil, "", false, nil)
			if got := eval.outcomes["sh600001"]; got != tc.want {
				t.Fatalf("zero-volume prefilter = %v, want %v; result=%+v", got, tc.want, eval.result)
			}
		})
	}
}

func TestScreenerM2SuspendedPartialAndPoolFacts(t *testing.T) {
	const day = "2026-11-23"
	clock := testkit.ResolveClock(testkit.At(day+" 10:00"), testkit.Calendar{})
	ctx := resolve.WithOffline(t.Context())
	for _, field := range []string{"in_zt", "in_dt"} {
		t.Run(field, func(t *testing.T) {
			spec := ScreenSpec{Scope: ScreenScope{Kind: "all"}, Rules: []ScreenRule{{Field: field, Op: "==", Value: false, Enabled: true}}}
			u := screenerUniverse{tradeDate: day, asOf: day + " 10:00:00", rows: []ScreenerRow{{Code: "sh600001", Suspended: true}}}
			eval := evaluateScreenFull(ctx, clock, spec, u, nil, "", false, nil)
			if eval.outcomes["sh600001"] != screener.EvalHit || eval.result.UnknownCount != 0 {
				t.Fatalf("available pool proves suspended stock absent: %+v", eval.result)
			}
			u.poolUnavailable = map[string]bool{strings.TrimPrefix(field, "in_"): true}
			eval = evaluateScreenFull(ctx, clock, spec, u, nil, "", false, nil)
			if eval.outcomes["sh600001"] != screener.EvalUnknown {
				t.Fatalf("unavailable pool must remain unknown: %+v", eval.result)
			}
		})
	}
	for _, tc := range []struct {
		name                      string
		suspended                 bool
		missing                   int
		snapshotIncomplete, minor bool
	}{
		{"suspended exactly five percent", true, 1, false, true},
		{"suspended above five percent", true, 2, false, false},
		{"active missing turnover", false, 1, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := ScreenSpec{ID: "dyn_suspended", Scope: ScreenScope{Kind: "all"}, Rules: []ScreenRule{{Field: "turnover", Op: ">", Value: 1, Enabled: true}}}
			u := screenerUniverse{tradeDate: day, asOf: day + " 10:00:00"}
			for i := range 20 {
				row := ScreenerRow{Code: fmt.Sprintf("sh600%03d", i), Turnover: ptrF(2)}
				if i < tc.missing {
					row.Turnover, row.Suspended = nil, tc.suspended
				}
				u.rows = append(u.rows, row)
			}
			eval := evaluateScreenFull(ctx, clock, spec, u, nil, "", false, nil)
			if eval.result.DataStatus != contract.StatusPartial || eval.result.UnknownCount != tc.missing || eval.snapshotIncomplete != tc.snapshotIncomplete || eval.minorPerStockPartial != tc.minor {
				t.Fatalf("snapshotIncomplete=%v minor=%v result=%+v", eval.snapshotIncomplete, eval.minorPerStockPartial, eval.result)
			}
			var state DynamicBoardState
			if _, applied := applyBoardEvaluation(&state, spec, eval, day+" 10:00:01", false); applied != tc.minor {
				t.Fatalf("state application=%v, want %v", applied, tc.minor)
			}
		})
	}
	for _, tc := range []struct {
		name, field string
		snapshot    bool
		pools       map[string]bool
	}{
		{"missing snapshot", "turnover", false, nil},
		{"missing pool", "seal_fund", true, map[string]bool{"zt": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := resolvedCandidate{row: ScreenerRow{Code: "sh600001", Suspended: true}, snapshotKnown: tc.snapshot, dailyKnown: true}
			out, _, snapUnknown := evalScalarRule(&item, ScreenRule{Field: tc.field, Op: ">", Value: 1, Enabled: true}, tc.pools, auxDatasetStatus{})
			if out != screener.EvalUnknown || !snapUnknown {
				t.Fatalf("unavailable source must freeze: out=%v snapUnknown=%v", out, snapUnknown)
			}
		})
	}
}

func TestScreenerM2IPONameListingExclusion(t *testing.T) {
	const day = "2026-11-23"
	for _, tc := range []struct {
		name  string
		days  int
		known *int
		want  screener.EvalOutcome
	}{
		{"N新股", 1, nil, screener.EvalMiss},
		{"N新股", 30, nil, screener.EvalMiss},
		{"C新股", 11, nil, screener.EvalMiss},
		{"C新股", 10, nil, screener.EvalUnknown},
		{"C新股", 1, nil, screener.EvalUnknown},
		{"普通股", 30, nil, screener.EvalUnknown},
		{"NVIDIA", 30, nil, screener.EvalUnknown},
		{"N新股", 30, ptrI(40), screener.EvalHit},
		{"N新股", 0, nil, screener.EvalHit},
	} {
		t.Run(fmt.Sprintf("%s/%d/%v", tc.name, tc.days, tc.known), func(t *testing.T) {
			spec := ScreenSpec{Scope: ScreenScope{Kind: "all"}, Exclude: ScreenExclusions{ExcludeNewDays: tc.days}}
			u := screenerUniverse{tradeDate: day, rows: []ScreenerRow{{Code: "sz300001", Name: tc.name, ListDays: tc.known}}}
			eval := evaluateScreenFull(resolve.WithOffline(t.Context()), resolve.Clock{}, spec, u, nil, "", false, nil)
			if eval.outcomes["sz300001"] != tc.want {
				t.Fatalf("outcomes=%v want=%v result=%+v", eval.outcomes, tc.want, eval.result)
			}
			if eval.candidateRows["sz300001"].ListDays != tc.known {
				t.Fatal("name proof must not fabricate a listing age in the output")
			}
		})
	}
}

func TestScreenerM2CodesAndExclusions(t *testing.T) {
	const day = "2026-11-20"
	u := screenerUniverse{tradeDate: day, rows: []ScreenerRow{
		{Code: "sh600001", IsST: true, ListDays: ptrI(90)},
		{Code: "sh600002", Suspended: true, ListDays: ptrI(90)},
		{Code: "sh600003", ListDays: ptrI(29)},
		{Code: "sh600004"},
		{Code: "sz300001", ListDays: ptrI(90)},
		{Code: "sh600005", ListDays: ptrI(30), Price: ptrF(20)},
		{Code: "sh600006", ListDays: ptrI(90), AsOf: "2026-11-19 10:00:00"},
		{Code: "sz000001", ListDays: ptrI(90)},
	}}
	spec := ScreenSpec{
		Scope: ScreenScope{Kind: "codes", Codes: []string{
			"600001.SH", "sh600002", "600003", "sh600004", "300001.SZ", "sh600005", "sh600006", "SH600005", "bad",
		}},
		Exclude: ScreenExclusions{ExcludeST: true, ExcludeSuspended: true, ExcludeNewDays: 30, ExcludeBoards: []string{"创业板"}},
		Rules:   []ScreenRule{{ID: "price", Field: "price", Op: ">", Value: 10, Enabled: true}},
	}
	ctx := resolve.WithOffline(t.Context())
	allow, warning := buildScopeFilter(ctx, spec.Scope)
	if len(allow) != 7 || warning != "" || !slices.Contains(GetScreenerCatalog().Scopes, "codes") {
		t.Fatalf("invalid codes scope: allow=%v warning=%q", allow, warning)
	}
	eval := evaluateScreenFull(ctx, resolve.Clock{}, spec, u, allow, "", true, nil)
	res := eval.result
	want := map[string]screener.EvalOutcome{
		"sh600001": screener.EvalMiss, "sh600002": screener.EvalMiss, "sh600003": screener.EvalMiss,
		"sh600004": screener.EvalUnknown, "sz300001": screener.EvalMiss, "sh600005": screener.EvalHit,
		"sh600006": screener.EvalUnknown, "sz000001": screener.EvalMiss,
	}
	if !reflect.DeepEqual(eval.outcomes, want) || !eval.snapshotIncomplete || res.MatchedCount != 1 ||
		res.EvaluableCount != 1 || res.UnknownCount != 2 || res.DataStatus != contract.StatusPartial {
		t.Fatalf("outcomes=%v result=%+v snapshotIncomplete=%v", eval.outcomes, res, eval.snapshotIncomplete)
	}
	if len(res.RuleFunnel) != 6 {
		t.Fatalf("got %d funnel steps: %+v", len(res.RuleFunnel), res.RuleFunnel)
	}
	for i, step := range []struct {
		id, kind string
		counts   [6]int // before, pass, miss, unknown, after, standalone
	}{
		{"scope", "scope", [6]int{8, 7, 1, 0, 7, 7}},
		{"exclude_st", "exclude", [6]int{7, 6, 1, 0, 6, 7}},
		{"exclude_suspended", "exclude", [6]int{6, 4, 1, 1, 4, 6}},
		{"exclude_new_days", "exclude", [6]int{4, 2, 1, 1, 2, 5}},
		{"exclude_boards", "exclude", [6]int{2, 1, 1, 0, 1, 7}},
		{"price", "rule", [6]int{1, 1, 0, 0, 1, 1}},
	} {
		f := res.RuleFunnel[i]
		got := [6]int{f.BeforeCount, f.PassCount, f.MissCount, f.UnknownCount, f.AfterCount, f.StandaloneHit}
		if f.ID != step.id || f.Kind != step.kind || got != step.counts {
			t.Errorf("step %d: got %+v, expected %s/%s %v", i, f, step.id, step.kind, step.counts)
		}
	}

	chained := ScreenSpec{Scope: ScreenScope{Kind: "codes", Codes: []string{res.Rows[0].Code}}}
	if res := evaluateScreenFull(ctx, resolve.Clock{}, chained, u, nil, "", true, nil).result; res.MatchedCount != 1 {
		t.Fatalf("chained selection got %+v", res)
	}
	chained.Scope.Codes = nil
	empty, _ := buildScopeFilter(ctx, chained.Scope)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("codes filter must preserve the empty set: %v", empty)
	}
	res = evaluateScreenFull(ctx, resolve.Clock{}, chained, u, empty, "", true, nil).result
	if res.MatchedCount != 0 || res.UnknownCount != 0 || res.DataStatus != contract.StatusOK || res.RuleFunnel[0].MissCount != len(u.rows) {
		t.Fatalf("empty codes scope got %+v", res)
	}
}

func TestScreenerListingAgeProofKeepsListDateUnknown(t *testing.T) {
	const day = "2026-11-20"
	row := func(code, name string) market.TDXDailyRow {
		return market.TDXDailyRow{Market: "sh", Code: code, Name: name, Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 100}
	}
	old, recent := row("600001", "满六十天"), row("600002", "历史不足")
	panel := screener.BuildPanel([]screener.DaySlice{
		{Date: "2026-09-21", Rows: []market.TDXDailyRow{old}},
		{Date: "2026-10-20", Rows: []market.TDXDailyRow{old, recent}},
		{Date: day, Rows: []market.TDXDailyRow{old, recent}},
	}, screener.AdjustQFQ)
	panel.Coverage.TargetDate, panel.Coverage.HasTargetTDX = day, true
	spec := ScreenSpec{Exclude: ScreenExclusions{ExcludeNewDays: 60}}
	ev := evaluateScreenFull(resolve.WithOffline(t.Context()), resolve.Clock{}, spec, screenerUniverse{tradeDate: day}, nil, "", true, panel)
	if ev.outcomes["sh600001"] != screener.EvalHit || ev.outcomes["sh600002"] != screener.EvalUnknown ||
		ev.result.MatchedCount != 1 || ev.result.Rows[0].ListDate != "" || ev.result.Rows[0].ListDays != nil {
		t.Fatalf("listing age proof: outcomes=%v result=%+v", ev.outcomes, ev.result)
	}
	want := screener.ScreenerUnknownItem{
		Code: "sh600002", Name: recent.Name, Stage: "prefilter", Field: "list_days",
		FieldLabel: "排除上市不足 60 天", Reason: "缺少上市日期（无法确认是否满 60 天）",
	}
	if !reflect.DeepEqual(ev.result.UnknownItems, []screener.ScreenerUnknownItem{want}) ||
		!reflect.DeepEqual(ev.result.RuleFunnel[1].UnknownSamples, ev.result.UnknownItems) {
		t.Fatalf("listing age diagnostics: items=%+v funnel=%+v", ev.result.UnknownItems, ev.result.RuleFunnel)
	}
}

func TestScreenerUnknownSamplesBoundedAndSorted(t *testing.T) {
	const day = "2026-11-20"
	// Descending input order ensures the cap is applied to the sorted items.
	var rows []ScreenerRow
	for i := 54; i >= 0; i-- {
		rows = append(rows, ScreenerRow{Code: fmt.Sprintf("sh%06d", 600000+i), Name: "财务缺数样本"})
	}
	spec := ScreenSpec{Rules: []ScreenRule{{ID: "growth", Field: "revenue_yoy", Op: ">", Value: 0, Enabled: true}}}
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	ev := evaluateScreenFull(resolve.WithOffline(t.Context()), clock, spec,
		screenerUniverse{tradeDate: day, rows: rows}, nil, "", true, nil)
	items, rule := ev.result.UnknownItems, ev.result.RuleFunnel[1]
	if ev.result.UnknownCount != 55 || rule.UnknownCount != 55 || len(items) != 50 ||
		len(rule.UnknownSamples) != 20 || !reflect.DeepEqual(rule.UnknownSamples, items[:20]) {
		t.Fatalf("incorrect limits: count=%d items=%d funnel=%+v", ev.result.UnknownCount, len(items), rule)
	}
	for i, item := range items {
		want := screener.ScreenerUnknownItem{
			Code: fmt.Sprintf("sh%06d", 600000+i), Name: "财务缺数样本", Stage: "rule",
			Field: "revenue_yoy", FieldLabel: "营收同比增长", Reason: "缺少「营收同比增长」数据",
		}
		if item != want {
			t.Fatalf("item %d=%+v, want %+v", i, item, want)
		}
	}
}

func TestScreenerM2ListDateEnrichment(t *testing.T) {
	const day = "2026-11-20"
	conn := testsupport.TempDB(t)
	oldDao := db.Dao
	db.Dao = conn
	t.Cleanup(func() { db.Dao = oldDao })
	for _, stmt := range []string{
		"CREATE TABLE tushare_stock_basic (ts_code TEXT, industry TEXT)",
		"CREATE TABLE stock_basic (ts_code TEXT, industry TEXT, list_date TEXT)",
		"INSERT INTO tushare_stock_basic VALUES ('600001.SH', 'Primary')",
		"INSERT INTO stock_basic VALUES ('600001.SH', 'Secondary', '20261109'), ('600002.SH', '', '2026-10-21')",
	} {
		if err := conn.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := []ScreenerRow{
		{Code: "sh600001", AsOf: "2026-11-19 10:00:00"},
		{Code: "sh600002", Industry: "Snapshot"},
		{Code: "sh600003", ListDate: "20261020", ListDays: ptrI(20)},
	}
	enrichIndustryFromDB(rows, day)
	if rows[0].Industry != "Primary" || rows[0].ListDate != "2026-11-09" || !reflect.DeepEqual(rows[0].ListDays, ptrI(10)) ||
		rows[1].Industry != "Snapshot" || rows[1].ListDate != "2026-10-21" || !reflect.DeepEqual(rows[1].ListDays, ptrI(30)) ||
		rows[2].ListDate != "2026-10-20" || !reflect.DeepEqual(rows[2].ListDays, ptrI(20)) {
		t.Fatalf("wrong live metadata: %+v", rows)
	}

	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: date, Market: "sh", Code: "600001", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 100, AmountYuan: 1000},
			{Date: date, Market: "sh", Code: "600002", Open: 10, High: 10, Low: 10, Close: 10, PrevClose: 10, Volume: 100, AmountYuan: 1000},
		}, nil
	}
	if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
		t.Fatal(err)
	}
	clk := testkit.ResolveClock(testkit.At(day+" 17:00"), testkit.Calendar{})
	spec := ScreenSpec{Exclude: ScreenExclusions{ExcludeNewDays: 30, ExcludeSuspended: true}}
	res := evaluateScreenFull(resolve.WithOffline(t.Context()), clk, spec, screenerUniverse{}, nil, "", true, nil).result
	if res.MatchedCount != 1 || res.UnknownCount != 0 || res.DataStatus != contract.StatusOK ||
		res.Rows[0].Code != "sh600002" || res.Rows[0].ListDate != "2026-10-21" || !reflect.DeepEqual(res.Rows[0].ListDays, ptrI(30)) {
		t.Fatalf("wrong settled selection: %+v", res)
	}
}

func TestScreenerEnrichIndustryFallsBackToAllStockInfo(t *testing.T) {
	conn := testsupport.TempDB(t)
	oldDao := db.Dao
	db.Dao = conn
	securitycatalog.ResetStockIndustryIndex()
	t.Cleanup(func() {
		securitycatalog.ResetStockIndustryIndex()
		db.Dao = oldDao
	})
	for _, stmt := range []string{
		"CREATE TABLE all_stock_info (secucode TEXT, sec_uri_tycode TEXT, industry TEXT)",
		"INSERT INTO all_stock_info VALUES ('002771.SZ', '002771', '计算机软件'), ('301052.SZ', '301052', '平面媒体')",
	} {
		if err := conn.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := []ScreenerRow{
		{Code: "sz002771"},
		{Code: "sz301052"},
		{Code: "sh600001", Industry: "已有行业"},
	}
	enrichIndustryFromDB(rows, "2026-11-25")
	if rows[0].Industry != "计算机软件" || rows[1].Industry != "平面媒体" || rows[2].Industry != "已有行业" {
		t.Fatalf("expected all_stock_info industry fallback, got %+v", rows)
	}
}

func TestScreenerM2RuleGroupsKleeneAndFunnel(t *testing.T) {
	u := screenerUniverse{tradeDate: "2026-11-20", rows: []ScreenerRow{
		{Code: "sh600001", Price: ptrF(12), Amount: ptrF(10)},
		{Code: "sh600002", Price: ptrF(8), Amount: ptrF(0)},
		{Code: "sh600003", Price: ptrF(8), PE: ptrF(5)},
		{Code: "sh600004", Price: ptrF(8), PE: ptrF(20), Amount: ptrF(200)},
	}}
	spec := ScreenSpec{RuleGroups: []ScreenRuleGroup{
		{ID: "or", Logic: "OR", Enabled: true, Rules: []ScreenRule{
			{ID: "high-price", Field: "price", Op: ">", Value: 10, Enabled: true},
			{ID: "low-pe", Field: "pe_ttm", Op: "<", Value: 10, Enabled: true},
		}},
		{ID: "and", Logic: "and", Enabled: true, Rules: []ScreenRule{
			{ID: "amount", Field: "amount", Op: ">", Value: 5, Enabled: true},
			{ID: "price", Field: "price", Op: ">", Value: 0, Enabled: true},
			{ID: "disabled", Field: "price", Op: "<", Value: 0},
		}},
	}}
	ctx := resolve.WithOffline(t.Context())
	eval := evaluateScreenFull(ctx, resolve.Clock{}, spec, u, nil, "", true, nil)
	want := map[string]screener.EvalOutcome{"sh600001": screener.EvalHit, "sh600002": screener.EvalMiss,
		"sh600003": screener.EvalUnknown, "sh600004": screener.EvalMiss}
	if !reflect.DeepEqual(eval.outcomes, want) || eval.result.MatchedCount != 1 || eval.result.UnknownCount != 1 {
		t.Fatalf("wrong group outcomes: %v, result %+v", eval.outcomes, eval.result)
	}
	if other := evaluateScreenFull(ctx, resolve.Clock{}, spec, u, nil, "", false, nil); !reflect.DeepEqual(other.outcomes, want) || len(other.result.RuleFunnel) != 0 {
		t.Fatalf("scheduler and query disagree: %v %+v", other.outcomes, other.result)
	}
	f := eval.result.RuleFunnel
	if len(f) != 6 || f[3].Kind != "group" || f[3].GroupLogic != "or" || f[3].BeforeCount != 4 ||
		f[3].PassCount != 2 || f[3].MissCount != 1 || f[3].UnknownCount != 1 || f[3].AfterCount != 2 ||
		f[4].PassCount != 1 || f[4].UnknownCount != 1 || f[4].StandaloneHit != 2 || f[5].StandaloneHit != 4 {
		t.Fatalf("wrong OR / AND funnel: %+v", f)
	}
	spec.RuleGroups[1].Rules[0].Value = 100
	res := evaluateScreenFull(ctx, resolve.Clock{}, spec, u, nil, "", true, nil).result
	f = res.RuleFunnel
	if res.MatchedCount != 0 || len(f) != 6 || f[4].ID != "amount" || f[4].BeforeCount != 2 ||
		f[4].MissCount != 1 || f[4].UnknownCount != 1 || f[4].AfterCount != 0 || f[4].StandaloneHit != 1 ||
		f[5].BeforeCount != 0 || f[5].StandaloneHit != 4 {
		t.Fatalf("zero matches need an attributable step: %+v", res)
	}
}

func TestScreenerM2CompileGroupedFormulas(t *testing.T) {
	const day = "2026-11-20"
	spec := ScreenSpec{RuleGroups: []ScreenRuleGroup{
		{Logic: "or", Enabled: true, Rules: []ScreenRule{
			{ID: "same", Field: "expr", Value: "close < 0", Enabled: true},
			{ID: "same", Field: "expr", Value: "close > 10", Enabled: true},
		}},
		{Rules: []ScreenRule{{Field: "expr", Value: "ref(close, 99)", Enabled: true}}},
	}}
	u := screenerUniverse{tradeDate: day, rows: []ScreenerRow{{Code: "sh600001", Price: ptrF(12)}}}
	panel := &screener.Panel{Coverage: screener.PanelCoverage{TargetDate: day, TargetDates: []string{day}}}
	res := evaluateScreenFull(resolve.WithOffline(t.Context()), resolve.Clock{}, spec, u, nil, "", true, panel).result
	if res.MatchedCount != 1 || len(res.Rows[0].HitEvidence) != 1 || res.Rows[0].HitEvidence[0].Expr != "close > 10" {
		t.Fatalf("grouped formulas with the same ID must still be evaluated individually: %+v", res)
	}
	spec.SortExpr = "ref(close, 12)"
	plan, err := compileScreen(normalizeScreenSpec(spec))
	if err != nil || plan.maxBars != 13 || plan.criteriaMaxBars != 1 {
		t.Fatalf("expected plan.maxBars=13 and criteriaMaxBars=1 (ignoring disabled group), got %+v err=%v", plan, err)
	}
	if bars := maxExprDaysAcrossSpecs([]ScreenSpec{spec}); bars != 1 {
		t.Fatalf("scheduler panel window must follow criteria only (not sortExpr), got %d", bars)
	}
}

func TestScreenerM2SortExprAndUntruncatedGroups(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	const day = "2026-11-20"
	clk := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	panel := &screener.Panel{Coverage: screener.PanelCoverage{TargetDate: day, TargetDates: []string{day}}}
	var calls atomic.Int32
	t.Cleanup(financials.Use(financials.NewResolver(clk, func(_ context.Context, _, _ string) ([]byte, error) {
		calls.Add(1)
		return []byte(`{"result":{"pages":1,"data":[{"SECURITY_CODE":"600001","NOTICE_DATE":"2026-10-25","REPORTDATE":"2026-09-30","WEIGHTAVG_ROE":12},{"SECURITY_CODE":"600002","NOTICE_DATE":"2026-10-25","REPORTDATE":"2026-09-30","WEIGHTAVG_ROE":20}]}}`), nil
	}, 0)))
	u := screenerUniverse{tradeDate: day, rows: []ScreenerRow{
		{Code: "sh600001", Price: ptrF(2), ChangePct: ptrF(3), Amount: ptrF(10), Industry: "Bank"},
		{Code: "sh600002", Price: ptrF(3), ChangePct: ptrF(1), Amount: ptrF(25), Industry: "Bank"},
		{Code: "sz000001", Price: ptrF(4), ChangePct: ptrF(2), Amount: ptrF(30), Industry: "Retail"},
	}}
	spec := ScreenSpec{SortBy: "change_pct"}
	res := evaluateScreenFull(t.Context(), clk, spec, u, nil, "", true, panel).result
	if calls.Load() != 0 || res.Rows[0].Code != "sh600001" {
		t.Fatalf("plain sort triggered financials or sorted incorrectly: calls=%d rows=%+v", calls.Load(), res.Rows)
	}

	spec.SortExpr = "roe + close"
	res = evaluateScreenFull(t.Context(), clk, spec, u, nil, "", true, panel).result
	if calls.Load() == 0 || len(res.Rows) != 3 || res.Rows[0].Code != "sh600002" || res.Rows[1].Code != "sh600001" ||
		!reflect.DeepEqual(res.Rows[0].SortScore, ptrF(23)) || !reflect.DeepEqual(res.Rows[1].SortScore, ptrF(14)) ||
		res.Rows[2].SortScore != nil {
		t.Fatalf("financial sort failed: calls=%d rows=%+v", calls.Load(), res.Rows)
	}
	spec.SortDir = "asc"
	res = evaluateScreenFull(t.Context(), clk, spec, u, nil, "", true, panel).result
	if len(res.Rows) != 3 || res.Rows[0].Code != "sh600001" || res.Rows[2].SortScore != nil {
		t.Fatalf("ascending sort must still place missing scores last: %+v", res.Rows)
	}
	spec.GroupBy, spec.Limit = "industry", 1
	res = evaluateScreenFull(t.Context(), clk, spec, u, nil, "", true, panel).result
	if len(res.Rows) != 1 || !res.Truncated || res.MatchedCount != 3 || len(res.Groups) != 2 ||
		res.Groups[0].Key != "Bank" || res.Groups[0].Count != 2 || res.Groups[0].SharePct != 66.67 ||
		res.Groups[0].TotalAmount != 35 || res.Groups[0].LeaderCode != "sh600001" ||
		res.Groups[1].Key != "Retail" || res.Groups[1].Count != 1 {
		t.Fatalf("grouping must aggregate all matches: %+v", res)
	}
}

func TestScreenerM2SortFieldTypes(t *testing.T) {
	no, yes := false, true
	rows := []ScreenerRow{
		{Code: "sh600001", Name: "Beta", Industry: "Retail", FirstSeal: "09:50:00", LastSeal: "11:20:00", Again: &no, BoardCount: ptrI(3)},
		{Code: "sh600002", Name: "Alpha", Industry: "Bank", FirstSeal: "09:31:00", LastSeal: "13:00:00", Again: &yes, InLHB: true, BoardCount: ptrI(1)},
		{Code: "sh600003", Name: "Gamma"},
	}
	for _, tc := range []struct {
		field string
		asc   bool
		want  []string
	}{
		{"first_seal", true, []string{"sh600002", "sh600001", "sh600003"}},
		{"last_seal", false, []string{"sh600002", "sh600001", "sh600003"}},
		{"name", true, []string{"sh600002", "sh600001", "sh600003"}},
		{"industry", false, []string{"sh600001", "sh600002", "sh600003"}},
		{"code", false, []string{"sh600003", "sh600002", "sh600001"}},
		{"again", false, []string{"sh600002", "sh600001", "sh600003"}},
		{"in_lhb", true, []string{"sh600001", "sh600003", "sh600002"}},
		{"board_count", true, []string{"sh600002", "sh600001", "sh600003"}},
	} {
		t.Run(fmt.Sprintf("%s/%t", tc.field, tc.asc), func(t *testing.T) {
			got := slices.Clone(rows)
			sortScreenerRows(got, tc.field, tc.asc)
			for i := range got {
				if got[i].Code != tc.want[i] {
					t.Fatalf("row %d = %s, want %s", i, got[i].Code, tc.want[i])
				}
			}
		})
	}
}

func TestScreenerM2StudyCodesExclusionAndOR(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
		var rows []market.TDXDailyRow
		for _, stock := range []struct{ market, code, name string }{
			{"sh", "600001", "Included"}, {"sh", "600002", "*ST Test"},
			{"sh", "600003", "Out of scope"}, {"sz", "300001", "Wrong board"},
		} {
			rows = append(rows, market.TDXDailyRow{Date: date, Market: stock.market, Code: stock.code, Name: stock.name,
				Open: 11, High: 11, Low: 11, Close: 11, PrevClose: 11, Volume: 100, AmountYuan: 1100})
		}
		return rows, nil
	}
	for _, d := range []string{"2026-11-18", "2026-11-19", "2026-11-20"} {
		if _, err := sources.TDXDay(t.Context(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})
	spec := ScreenSpec{
		Scope:   ScreenScope{Kind: "codes", Codes: []string{"600001.SH", "600002.SH", "sz300001"}},
		Exclude: ScreenExclusions{ExcludeST: true, ExcludeBoards: []string{"创业板"}},
		RuleGroups: []ScreenRuleGroup{{Logic: "or", Enabled: true, Rules: []ScreenRule{
			{Field: "price", Op: "<", Value: 0, Enabled: true},
			{Field: "expr", Value: "close > 10", Enabled: true},
		}}},
	}
	res, err := studyStockScreenerWithClock(resolve.WithOffline(t.Context()), clk, ScreenerStudyRequest{
		Spec: spec, LookbackDays: 3, EndDate: "2026-11-19", Horizons: []int{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.RawSignals != 2 || len(res.Hits) != 1 || res.Hits[0].Code != "sh600001" {
		t.Fatalf("expected only the eligible stock to satisfy the OR group: %+v", res)
	}
}

func TestScreenerM2HashAndPersistentClone(t *testing.T) {
	spec := ScreenSpec{
		Scope:   ScreenScope{Kind: "codes", Codes: []string{"sh600002", "600001.SH"}},
		Exclude: ScreenExclusions{ExcludeST: true, ExcludeSuspended: true, ExcludeNewDays: 30, ExcludeBoards: []string{"科创板", "创业板"}},
		Rules:   []ScreenRule{{Field: "industry", Op: "in", Value: []string{"Bank"}, Enabled: true}},
		RuleGroups: []ScreenRuleGroup{
			{ID: "price", Logic: "or", Enabled: true, Rules: []ScreenRule{
				{Field: "price", Op: ">", Value: 10, Enabled: true},
				{Field: "price", Op: "<", Value: 5, Enabled: true},
			}},
			{ID: "pattern", Enabled: true, Rules: []ScreenRule{{
				Field: "block", Value: map[string]any{"id": "recent_zt", "params": map[string]any{"n": 5}}, Enabled: true,
			}}},
		},
	}
	base := computeScreenSpecHash(spec)
	equivalent := cloneScreenSpec(spec)
	equivalent.SortBy, equivalent.SortExpr, equivalent.SortDir, equivalent.GroupBy, equivalent.Limit =
		"amount", "roe", "asc", "industry", 1
	equivalent.Scope.Codes = []string{"SH600001", "600002", "600001", "bad"}
	equivalent.Exclude.ExcludeBoards = []string{" 创业板 ", "科创板"}
	slices.Reverse(equivalent.RuleGroups[0].Rules)
	slices.Reverse(equivalent.RuleGroups)
	equivalent.RuleGroups[0].Name = "Renamed"
	if hash := computeScreenSpecHash(equivalent); hash != base {
		t.Fatalf("order or display changed hash: %s != %s", hash, base)
	}
	if computeScreenSpecHash(ScreenSpec{ExcludeST: true}) != computeScreenSpecHash(ScreenSpec{Exclude: ScreenExclusions{ExcludeST: true}}) {
		t.Fatal("legacy and structured ST flags must share the same hash")
	}
	for name, change := range map[string]func(*ScreenSpec){
		"codes":        func(s *ScreenSpec) { s.Scope.Codes[0] = "sz000001" },
		"st":           func(s *ScreenSpec) { s.Exclude.ExcludeST = false },
		"suspended":    func(s *ScreenSpec) { s.Exclude.ExcludeSuspended = false },
		"new days":     func(s *ScreenSpec) { s.Exclude.ExcludeNewDays++ },
		"boards":       func(s *ScreenSpec) { s.Exclude.ExcludeBoards[0] = "主板" },
		"flat rule":    func(s *ScreenSpec) { s.Rules[0].Value.([]string)[0] = "Retail" },
		"group rule":   func(s *ScreenSpec) { s.RuleGroups[0].Rules[0].Value = 11 },
		"group switch": func(s *ScreenSpec) { s.RuleGroups[0].Enabled = false },
		"group logic":  func(s *ScreenSpec) { s.RuleGroups[0].Logic = "and" },
		"block params": func(s *ScreenSpec) {
			s.RuleGroups[1].Rules[0].Value.(map[string]any)["params"].(map[string]any)["n"] = 9
		},
	} {
		t.Run(name, func(t *testing.T) {
			mutated := cloneScreenSpecs([]ScreenSpec{spec})[0]
			change(&mutated)
			if computeScreenSpecHash(mutated) == base || computeScreenSpecHash(spec) != base {
				t.Fatal("filter change must alter only the copied spec's hash")
			}
		})
	}
}

func TestDynamicBoardStore_BuiltInReadOnly(t *testing.T) {
	builtIn := ScreenSpec{
		ID: "dyn_test_builtin", Name: "内置策略", BuiltIn: true,
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{Field: "price", Op: ">=", Value: 10, Enabled: true}},
	}
	path := setupIsolatedBoardsFile(t, builtIn)
	ctx := resolve.WithOffline(t.Context())
	const day = "2026-11-23"
	clk := testkit.ResolveClock(testkit.At(day+" 10:00"), testkit.Calendar{})
	rep, err := runDynamicBoardTickWithDeps(ctx, clk, nil, filterByBoardIDs(builtIn.ID), constUniverse(screenerUniverse{
		tradeDate: day, asOf: day + " 10:00:00",
		rows: []ScreenerRow{{Code: "sh600519", Name: "茅台", Price: ptrF(20), AsOf: day + " 10:00:00"}},
	}), nil)
	if err != nil || len(rep.Boards) != 1 || rep.Boards[0].ConfirmedCount != 1 {
		t.Fatalf("seed built-in member: err=%v rep=%+v", err, rep)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []bool{true, false} {
		edit := cloneScreenSpec(builtIn)
		edit.Name, edit.BuiltIn, edit.Rules[0].Value = "修改后的策略", flag, 999
		if _, err := SaveDynamicBoard(edit); err == nil || !strings.Contains(err.Error(), "内置动态板块不能修改") {
			t.Fatalf("built-in edit with supplied BuiltIn=%v: got %v", flag, err)
		}
	}
	if err := DeleteDynamicBoard(" " + builtIn.ID + " "); err == nil || !strings.Contains(err.Error(), "内置动态板块不能删除") {
		t.Fatalf("built-in delete: got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("rejected edit/delete must preserve the persisted board and members: err=%v", err)
	}
	state, err := GetDynamicBoardState(builtIn.ID)
	if err != nil || len(state.Members) != 1 || state.BaselineSpecHash != computeScreenSpecHash(builtIn) {
		t.Fatalf("rejected edit/delete must preserve the in-memory baseline: err=%v state=%+v", err, state)
	}
	custom := cloneScreenSpec(builtIn)
	custom.ID, custom.Name, custom.BuiltIn = "", "自建策略", false
	saved, err := SaveDynamicBoard(custom)
	if err != nil || saved.ID == "" || saved.ID == builtIn.ID || saved.BuiltIn {
		t.Fatalf("create custom board: err=%v saved=%+v", err, saved)
	}
	saved.Name, saved.Rules[0].Value = "自建策略改名", 25
	updated, err := SaveDynamicBoard(saved)
	if err != nil || updated.ID != saved.ID || updated.Name != saved.Name || computeScreenSpecHash(updated) != computeScreenSpecHash(saved) {
		t.Fatalf("update custom board: err=%v updated=%+v", err, updated)
	}
	ConfigureDynamicBoardsFile(path)
	boards, err := ListDynamicBoards()
	if err != nil || len(boards) < 2 || boards[0].ID != updated.ID || boards[0].Name != updated.Name ||
		computeScreenSpecHash(boards[0]) != computeScreenSpecHash(updated) {
		t.Fatalf("reload custom board: err=%v boards=%+v", err, boards)
	}
	if err := DeleteDynamicBoard(updated.ID); err != nil {
		t.Fatalf("delete custom board: %v", err)
	}
}

func TestScreenerM2DraftAndInvalidEvaluation(t *testing.T) {
	spec := ScreenSpec{
		Scope:    ScreenScope{Kind: "codes", Codes: []string{"600001.SH"}},
		SortExpr: "roe + close",
		RuleGroups: []ScreenRuleGroup{{Enabled: true, Rules: []ScreenRule{
			{Field: "block", Value: "recent_zt", Enabled: true},
		}}},
	}
	valid := ValidateScreenSpecDraft(spec)
	if !valid.Valid || !slices.Equal(valid.Normalized.Scope.Codes, []string{"sh600001"}) ||
		len(valid.CompiledBlocks) != 1 || !slices.Contains(valid.RequiredDatasets, screener.DatasetFinancials) {
		t.Fatalf("invalid draft receipt: %+v", valid)
	}

	for name, change := range map[string]func(*ScreenSpec){
		"sortExpr": func(s *ScreenSpec) { s.SortExpr = "roe +" },
		"groupBy":  func(s *ScreenSpec) { s.GroupBy = "unknown" },
		"公式": func(s *ScreenSpec) {
			s.RuleGroups[0].Rules[0] = ScreenRule{Field: "expr", Value: "oops()", Enabled: true}
		},
		"积木": func(s *ScreenSpec) { s.RuleGroups[0].Rules[0].Value = "unknown_block" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := cloneScreenSpec(spec)
			change(&invalid)
			if draft := ValidateScreenSpecDraft(invalid); draft.Valid || len(draft.Errors) == 0 {
				t.Fatalf("invalid draft passed validation: %+v", draft)
			}
			res := RunStockScreener(resolve.WithOffline(t.Context()), invalid)
			if res.DataStatus != contract.StatusUnavailable || !strings.Contains(res.Error, name) || res.Rows == nil {
				t.Fatalf("invalid request was not rejected: %+v", res)
			}
		})
	}
}

func TestScreenerM2ReviewRegressions(t *testing.T) {
	f64 := func(v float64) *float64 { return &v }
	// 1. 缺 ListDate（excludeNewDays -> Unknown）但明确未通过价格规则（price >= 50 -> Miss）：
	//    Kleene AND 定理 Unknown ∧ Miss = Miss，查询（withHistograms=true）与调度（withHistograms=false）必须一致判 Miss
	clk := testkit.ResolveClock(testkit.At("2026-11-23 15:10"), testkit.Calendar{})
	u := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		rows: []ScreenerRow{
			{Code: "sh600001", Name: "缺上市日但价低", Board: "主板", Price: f64(10), PreClose: f64(10), ChangePct: f64(0), AsOf: "2026-11-23 15:00:00"},
			{Code: "sh600002", Name: "缺上市日且价高", Board: "主板", Price: f64(80), PreClose: f64(80), ChangePct: f64(0), AsOf: "2026-11-23 15:00:00"},
		},
	}
	spec := ScreenSpec{
		Scope:   ScreenScope{Kind: "all"},
		Exclude: ScreenExclusions{ExcludeNewDays: 60},
		Rules:   []ScreenRule{{ID: "p50", Field: "price", Op: ">=", Value: 50, Enabled: true}},
	}
	for _, withHist := range []bool{true, false} {
		eval := evaluateScreenFull(context.Background(), clk, spec, u, nil, "", withHist, nil)
		if eval.outcomes["sh600001"] != screener.EvalMiss {
			t.Fatalf("withHist=%v: Unknown ∧ Miss must be EvalMiss, got %v", withHist, eval.outcomes["sh600001"])
		}
		if eval.outcomes["sh600002"] != screener.EvalUnknown {
			t.Fatalf("withHist=%v: Unknown ∧ Hit must be EvalUnknown, got %v", withHist, eval.outcomes["sh600002"])
		}
	}

	// 2. 纯日线策略仅追加快照排序公式 sortExpr="main_net_pct"：
	//    目标日已有 TDX 定稿、同日行情快照缺失时，不得将整轮标为 stale 或阻断动态板块更新定稿
	day := "2026-11-23"
	panel := &screener.Panel{
		Coverage: screener.PanelCoverage{TargetDate: day, HasTargetTDX: true, TargetDates: []string{day}},
		ByCode: map[string]*screener.Series{
			"sh600001": {
				Code: "sh600001", Name: "纯日线样本", Dates: []string{day},
				Open: []float64{20}, High: []float64{22}, Low: []float64{20}, Close: []float64{21}, PrevClose: []float64{20},
				Volume: []float64{1000}, Amount: []float64{2.1e7}, IsZT: []float64{0}, IsDT: []float64{0}, IsST: []bool{false},
			},
		},
	}
	staleUniverse := screenerUniverse{tradeDate: "2026-11-20", asOf: "2026-11-20 15:00:00", stale: true}
	sortOnlySpec := ScreenSpec{
		Scope:    ScreenScope{Kind: "all"},
		Rules:    []ScreenRule{{ID: "r_p", Field: "price", Op: ">=", Value: 20, Enabled: true}},
		SortExpr: "main_net_pct",
	}
	evalSort := evaluateScreenFull(context.Background(), clk, sortOnlySpec, staleUniverse, nil, "", false, panel)
	if evalSort.result.Stale || evalSort.result.DataStatus != contract.StatusOK || evalSort.result.MatchedCount != 1 {
		t.Fatalf("snapshot-only sortExpr must not make pure-daily board stale: stale=%v status=%s matched=%d",
			evalSort.result.Stale, evalSort.result.DataStatus, evalSort.result.MatchedCount)
	}

	// 3. 纯 price 入选 + sortExpr="ma(close,250)" 且面板带 CalendarError 时，不污染 Error 也不阻断成员定稿
	calErrPanel := &screener.Panel{
		Coverage: screener.PanelCoverage{TargetDate: day, HasTargetTDX: true, TargetDates: []string{day}, CalendarError: "mock 250d calendar gap"},
		ByCode:   panel.ByCode,
	}
	evalCalSort := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope:    ScreenScope{Kind: "all"},
		Rules:    []ScreenRule{{ID: "r_p", Field: "price", Op: ">=", Value: 20, Enabled: true}},
		SortExpr: "ma(close, 250)",
	}, staleUniverse, nil, "", false, calErrPanel)
	if evalCalSort.result.Error != "" || evalCalSort.result.DataStatus != contract.StatusOK || evalCalSort.result.MatchedCount != 1 {
		t.Fatalf("sortExpr calendar gap must not block pure-daily board: err=%q status=%s matched=%d",
			evalCalSort.result.Error, evalCalSort.result.DataStatus, evalCalSort.result.MatchedCount)
	}

	// 4. 昨收 10、收盘 11 的精确涨幅应为 10.0（满足 change_pct <= 10），且盘后零成交量股必须被 excludeSuspended 排除
	panelExact := &screener.Panel{
		Coverage: screener.PanelCoverage{TargetDate: day, HasTargetTDX: true, TargetDates: []string{day}},
		ByCode: map[string]*screener.Series{
			"sh600001": {
				Code: "sh600001", Name: "精确10pct", Dates: []string{day},
				Open: []float64{10}, High: []float64{11}, Low: []float64{10}, Close: []float64{11}, PrevClose: []float64{10},
				Volume: []float64{1000}, Amount: []float64{1.1e7}, IsZT: []float64{1}, IsDT: []float64{0}, IsST: []bool{false},
			},
			"sh600002": {
				Code: "sh600002", Name: "盘后零成交", Dates: []string{day},
				Open: []float64{10}, High: []float64{10}, Low: []float64{10}, Close: []float64{10}, PrevClose: []float64{10},
				Volume: []float64{0}, Amount: []float64{0}, IsZT: []float64{0}, IsDT: []float64{0}, IsST: []bool{false},
			},
		},
	}
	evalExact := evaluateScreenFull(context.Background(), clk, ScreenSpec{
		Scope:   ScreenScope{Kind: "all"},
		Exclude: ScreenExclusions{ExcludeSuspended: true},
		Rules:   []ScreenRule{{ID: "r_le10", Field: "change_pct", Op: "<=", Value: 10, Enabled: true}},
	}, screenerUniverse{tradeDate: day}, nil, "", true, panelExact)
	if evalExact.result.MatchedCount != 1 || evalExact.result.Rows[0].Code != "sh600001" || evalExact.outcomes["sh600002"] != screener.EvalMiss {
		t.Fatalf("exact 10%% / zero-volume suspension mismatch: matched=%d outcomes=%v", evalExact.result.MatchedCount, evalExact.outcomes)
	}
}

func TestDynamicBoardWhereFingerprintAndState(t *testing.T) {
	legacy := ScreenSpec{
		Rules: []ScreenRule{{Field: "price", Op: ">", Value: 10, Enabled: true}},
		RuleGroups: []ScreenRuleGroup{
			{Logic: "or", Enabled: true, Rules: []ScreenRule{{Field: "amount", Op: ">", Value: 100, Enabled: true}}},
		},
	}
	const legacyHash = "fec0e9a6c3a0a65e"
	if got := computeScreenSpecHash(legacy); got != legacyHash {
		t.Fatalf("existing persisted fingerprint changed: got %s, want %s", got, legacyHash)
	}

	leaf := func(id, field string, threshold float64) ScreenRuleNode {
		return ScreenRuleNode{ID: id, Kind: screener.RuleNodeLeaf, Enabled: true,
			Rule: &ScreenRule{Field: field, Op: ">", Value: threshold}}
	}
	spec := ScreenSpec{ID: "where-board", Name: "规则树板块", Where: &ScreenRuleNode{
		ID: "root", Kind: screener.RuleNodeAny, Enabled: true, Children: []ScreenRuleNode{
			{ID: "left", Kind: screener.RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{leaf("a", "price", 10), leaf("b", "amount", 1)}},
			{ID: "right", Kind: screener.RuleNodeAll, Enabled: true, Children: []ScreenRuleNode{leaf("c", "price", 5), leaf("d", "amount", 100)}},
			{ID: "off", Kind: screener.RuleNodeLeaf, Rule: &ScreenRule{
				Field: "block", Value: map[string]any{"id": "above_ma", "params": map[string]any{"n": 20}},
			}},
		},
	}}
	fingerprint := computeScreenSpecHash(spec)
	const day = "2026-11-20"
	u := screenerUniverse{tradeDate: day, rows: []ScreenerRow{
		{Code: "sh600001", Price: ptrF(12), Amount: ptrF(2)},
		{Code: "sh600002", Price: ptrF(8), Amount: ptrF(200)},
		{Code: "sh600003", Price: ptrF(8), Amount: ptrF(2)},
	}}
	offline := resolve.WithOffline(t.Context())
	scan := evaluateScreenFull(offline, resolve.Clock{}, spec, u, nil, "", true, nil)
	if scan.result.MatchedCount != 2 || scan.outcomes["sh600001"] != screener.EvalHit ||
		scan.outcomes["sh600002"] != screener.EvalHit || scan.outcomes["sh600003"] != screener.EvalMiss {
		t.Fatalf("desktop did not apply the nested rule tree: %+v", scan)
	}
	equivalent := cloneScreenSpec(spec)
	equivalent.Where.ID, equivalent.Where.Name = "renamed", "display"
	equivalent.Where.Children[2].Rule.Value.(map[string]any)["params"].(map[string]any)["n"] = 26
	slices.Reverse(equivalent.Where.Children[0].Children)
	slices.Reverse(equivalent.Where.Children)
	equivalent.Rules = legacy.Rules
	equivalent.SortBy, equivalent.Limit = "price", 1
	if computeScreenSpecHash(equivalent) != fingerprint || spec.Where.Children[2].Rule.Value.(map[string]any)["params"].(map[string]any)["n"] != 20 {
		t.Fatal("reordering, display and disabled edits must preserve identity and keep the source isolated")
	}
	edit := cloneScreenSpec(spec)
	edit.Where.Kind = screener.RuleNodeAll
	if computeScreenSpecHash(edit) == fingerprint {
		t.Fatal("switching OR to AND must invalidate the baseline")
	}

	path := setupIsolatedBoardsFile(t)
	saved, err := SaveDynamicBoard(spec)
	if err != nil {
		t.Fatal(err)
	}
	saved.Where.Children[0].Children[0].Rule.Value = 100
	ConfigureDynamicBoardsFile(path)
	boards, err := ListDynamicBoards()
	if err != nil || len(boards) != 1 || computeScreenSpecHash(boards[0]) != fingerprint {
		t.Fatalf("stored rules do not round trip independently: %+v / %v", boards, err)
	}

	scan.result.AsOf = day + " 14:00:00"
	scan.result.TargetDate = day
	scan.result.DataStatus = contract.StatusOK
	scan.result.Stale = false
	var state DynamicBoardState
	if events, applied := applyBoardEvaluation(&state, spec, scan, day+" 14:01:00", false); !applied || len(events) != 0 ||
		len(state.Members) != 2 || state.BaselineSpecHash != fingerprint {
		t.Fatalf("initial tree should establish a quiet baseline: %+v, %+v", state, events)
	}
	if _, applied := applyBoardEvaluation(&state, equivalent, scan, day+" 14:02:00", false); applied {
		t.Fatal("display-only changes should not permit reapplying the same snapshot")
	}
	after := evaluateScreenFull(offline, resolve.Clock{}, edit, u, nil, "", false, nil)
	after.result.AsOf = scan.result.AsOf
	after.result.TargetDate = day
	after.result.DataStatus = contract.StatusOK
	after.result.Stale = false
	if events, applied := applyBoardEvaluation(&state, edit, after, day+" 14:03:00", false); !applied || len(events) != 0 ||
		len(state.Members) != 0 || state.BaselineSpecHash != computeScreenSpecHash(edit) {
		t.Fatalf("nested logic edit must quietly rebuild at the same snapshot: %+v, %+v", state, events)
	}
}
