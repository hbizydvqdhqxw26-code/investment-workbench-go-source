package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"

	"gorm.io/gorm"
)

func TestDynamicBoardScheduler_AuctionSkipsWithoutFreezingManualQuery(t *testing.T) {
	const day = "2026-11-23"
	spec := ScreenSpec{ID: "dyn_auction", Name: "竞价隔离", Mode: "live", Scope: ScreenScope{Kind: "all"}}
	setupIsolatedBoardsFile(t, spec)
	for _, at := range []string{"09:15", "09:25", "09:29", "09:30"} {
		t.Run(at, func(t *testing.T) {
			clock := testkit.ResolveClock(testkit.At(day+" "+at), testkit.Calendar{})
			u := screenerUniverse{tradeDate: day, asOf: day + " " + at + ":00", rows: []ScreenerRow{{Code: "sh600001", Price: ptrF(10)}}}
			calls := 0
			report, err := runDynamicBoardTickWithDeps(resolve.WithOffline(t.Context()), clock, nil, nil, func(context.Context, bool) screenerUniverse { calls++; return u }, nil)
			if err != nil {
				t.Fatal(err)
			}
			if at != "09:30" {
				if !report.Skipped || calls != 0 || len(report.Boards) != 0 || len(report.Events) != 0 {
					t.Fatalf("auction must not load or advance: calls=%d report=%+v", calls, report)
				}
			} else if report.Skipped || calls != 1 || len(report.Boards) != 1 || !report.Boards[0].Applied {
				t.Fatalf("continuous trading must advance: calls=%d report=%+v", calls, report)
			}
			manual := evaluateScreenFull(resolve.WithOffline(t.Context()), clock, spec, u, nil, "", false, nil)
			if manual.result.MatchedCount != 1 {
				t.Fatalf("manual query remains available: %+v", manual.result)
			}
		})
	}
}

func constUniverse(u screenerUniverse) func(context.Context, bool) screenerUniverse {
	return func(context.Context, bool) screenerUniverse { return u }
}

func filterByBoardIDs(ids ...string) func(ScreenSpec) bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return func(s ScreenSpec) bool { return set[s.ID] }
}

func setupIsolatedBoardsFile(t *testing.T, boards ...ScreenSpec) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dynamic-boards.json")
	doc := dynamicBoardsDoc{
		Version: 1,
		Boards:  boards,
		States:  map[string]*DynamicBoardState{},
	}
	if doc.Boards == nil {
		doc.Boards = []ScreenSpec{}
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	ConfigureDynamicBoardsFile(path)
	t.Cleanup(func() { ConfigureDynamicBoardsFile("") })
	return path
}

func resetScreenerMemoryCacheForTest(t *testing.T) {
	t.Helper()
}

func TestDynamicBoardEvaluation_RejectsRegressedOrRepeatedSnapshots(t *testing.T) {
	const day = "2026-11-23"
	const nextDay = "2026-11-24"
	spec := ScreenSpec{ID: "dyn_order", Name: "时序守卫"}
	edit := spec
	edit.Rules = []ScreenRule{{Field: "price", Op: ">=", Value: 10, Enabled: true}}
	const code = "sh600519"
	eval := screenEvaluation{
		result:   ScreenerResult{DataStatus: contract.StatusOK, TargetDate: day, AsOf: day + " 10:30:00"},
		outcomes: map[string]screener.EvalOutcome{code: screener.EvalHit},
		hitRows:  map[string]ScreenerRow{code: {Code: code, Price: ptrF(20)}},
	}
	var state DynamicBoardState
	if evs, applied := applyBoardEvaluation(&state, spec, eval, day+" 10:31:00", false); !applied || len(evs) != 0 {
		t.Fatalf("first complete result must seed without events: applied=%v events=%+v", applied, evs)
	}
	before := cloneBoardState(&state)
	eval.outcomes[code] = screener.EvalMiss
	for _, tc := range []struct {
		name, date, asOf string
		spec             ScreenSpec
	}{
		{"older target", "2026-11-20", day + " 10:45:00", spec},
		{"older snapshot", day, day + " 10:29:59", spec},
		{"duplicate snapshot", day, "20261123103000", spec},
		{"new target with older snapshot", nextDay, day + " 10:29:59", spec},
		{"missing snapshot", day, "", spec},
		{"missing target", "", day + " 10:45:00", spec},
		{"older snapshot after rule edit", day, day + " 10:29:59", edit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eval.result.TargetDate, eval.result.AsOf = tc.date, tc.asOf
			evs, applied := applyBoardEvaluation(&state, tc.spec, eval, nextDay+" 10:31:00", false)
			if applied || len(evs) != 0 || !reflect.DeepEqual(state, before) {
				t.Fatalf("replayed snapshot changed the confirmed state: applied=%v events=%+v state=%+v", applied, evs, state)
			}
		})
	}

	eval.result.TargetDate, eval.result.AsOf = day, day+" 15:00:00"
	eval.outcomes[code] = screener.EvalHit
	if evs, applied := applyBoardEvaluation(&state, spec, eval, day+" 15:00:30", false); !applied || len(evs) != 0 {
		t.Fatalf("advance to closing snapshot: applied=%v events=%+v", applied, evs)
	}
	eval.result.AsOf = day
	eval.outcomes[code] = screener.EvalMiss
	eval.hasTargetTDX = true
	if evs, applied := applyBoardEvaluation(&state, spec, eval, day+" 16:00:00", true); !applied || len(evs) != 0 ||
		state.Members[code].Code != code || !isBoardSettledFor(&state, day, computeScreenSpecHash(spec)) {
		t.Fatalf("same closing snapshot may finish settlement without changing members: applied=%v events=%+v state=%+v", applied, evs, state)
	}
	eval.result.TargetDate, eval.result.AsOf = nextDay, nextDay+" 09:30:00"
	evs, applied := applyBoardEvaluation(&state, spec, eval, nextDay+" 09:31:00", false)
	if !applied || len(evs) != 1 || evs[0].Kind != DynamicBoardEventExit || len(state.Members) != 0 ||
		state.LastTargetDate != nextDay || state.LastAppliedAsOf != eval.result.AsOf {
		t.Fatalf("next trading day must advance and emit the confirmed exit: applied=%v events=%+v state=%+v", applied, evs, state)
	}
}

func TestDynamicBoardEvaluation_FreezesBaselineUntilComplete(t *testing.T) {
	const day = "2026-11-23"
	const a, b = "sh600519", "sz000001"
	spec := ScreenSpec{ID: "dyn_quality", Name: "缺数守卫"}
	edit := spec
	edit.Rules = []ScreenRule{{Field: "price", Op: ">=", Value: 10, Enabled: true}}
	base := screenEvaluation{
		result:       ScreenerResult{DataStatus: contract.StatusOK, TargetDate: day, AsOf: day + " 14:00:00"},
		outcomes:     map[string]screener.EvalOutcome{a: screener.EvalHit},
		hitRows:      map[string]ScreenerRow{a: {Code: a, Price: ptrF(9)}},
		hasTargetTDX: true,
	}
	changed := screenEvaluation{
		result:       ScreenerResult{DataStatus: contract.StatusOK, TargetDate: day, AsOf: day + " 15:00:00"},
		outcomes:     map[string]screener.EvalOutcome{a: screener.EvalMiss, b: screener.EvalHit},
		hitRows:      map[string]ScreenerRow{b: {Code: b, Price: ptrF(15)}},
		hasTargetTDX: true,
	}
	for _, status := range []string{contract.StatusPartial, contract.StatusStale, contract.StatusUnavailable} {
		t.Run(status, func(t *testing.T) {
			bad := changed
			bad.result.DataStatus, bad.result.AsOf = status, day+" 15:30:00"
			var state DynamicBoardState
			if evs, applied := applyBoardEvaluation(&state, spec, bad, day+" 16:01:00", true); applied || len(evs) != 0 ||
				len(state.Members) != 0 || state.BaselineSpecHash != "" || state.LastAppliedAsOf != "" || state.LastSettledDate != "" {
				t.Fatalf("incomplete first result must not establish a baseline: events=%+v state=%+v", evs, state)
			}
			if evs, applied := applyBoardEvaluation(&state, spec, base, day+" 16:02:00", false); !applied || len(evs) != 0 ||
				state.Members[a].Code != a || state.BaselineSpecHash != computeScreenSpecHash(spec) {
				t.Fatalf("first complete result must silently establish a baseline: events=%+v state=%+v", evs, state)
			}
			// Simulate a previous real event so the freeze and rebase both have history to preserve.
			state.RecentEvents = []DynamicBoardEvent{{ID: "previous", Code: a, Kind: DynamicBoardEventEnter}}
			before := cloneBoardState(&state)
			for _, cfg := range []ScreenSpec{spec, edit} {
				evs, applied := applyBoardEvaluation(&state, cfg, bad, day+" 16:03:00", true)
				if applied || len(evs) != 0 || !reflect.DeepEqual(state.Members, before.Members) ||
					!reflect.DeepEqual(state.RecentEvents, before.RecentEvents) || state.BaselineSpecHash != before.BaselineSpecHash ||
					state.LastAppliedAsOf != before.LastAppliedAsOf || state.LastSettledDate != "" || state.LastDataStatus != status {
					t.Fatalf("incomplete result must freeze prior baseline under %s: events=%+v state=%+v", computeScreenSpecHash(cfg), evs, state)
				}
			}
			evs, applied := applyBoardEvaluation(&state, edit, changed, day+" 16:04:00", true)
			if !applied || len(evs) != 0 || len(state.Members) != 1 || state.Members[b].Code != b ||
				state.BaselineSpecHash != computeScreenSpecHash(edit) || !reflect.DeepEqual(state.RecentEvents, before.RecentEvents) ||
				state.LastAppliedAsOf != changed.result.AsOf || state.LastSettledDate != day {
				t.Fatalf("complete result must rebuild silently and preserve history: events=%+v state=%+v", evs, state)
			}
			next := base
			next.result.TargetDate, next.result.AsOf = "2026-11-24", "2026-11-24 09:35:00"
			next.outcomes = map[string]screener.EvalOutcome{a: screener.EvalHit, b: screener.EvalMiss}
			next.hitRows = map[string]ScreenerRow{a: {Code: a, Price: ptrF(11)}}
			evs, applied = applyBoardEvaluation(&state, edit, next, "2026-11-24 09:36:00", false)
			if !applied || len(evs) != 2 || evs[0].Kind != DynamicBoardEventEnter || evs[0].Code != a ||
				evs[1].Kind != DynamicBoardEventExit || evs[1].Code != b {
				t.Fatalf("next complete result must emit both genuine changes after rebuild: applied=%v events=%+v", applied, evs)
			}
		})
	}
}

func TestDynamicBoardEvaluation_OnlyMinorPerStockPartialApplies(t *testing.T) {
	const prior, day = "2026-11-26", "2026-11-27"
	spec := ScreenSpec{ID: "dyn_warmup", Name: "历史预热", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "price", Field: "expr", Op: "eval", Value: "close > ref(close, 1)", Enabled: true},
			{ID: "turn", Field: "turnover", Op: ">=", Value: 1, Enabled: true},
		}}
	ctx := resolve.WithOffline(t.Context())
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	makeInput := func(asOf string, unknown ...int) (screenerUniverse, *screener.Panel) {
		panel := &screener.Panel{ByCode: map[string]*screener.Series{}, Coverage: screener.PanelCoverage{
			TargetDate: day, HistoricalEnd: prior, TargetDates: []string{prior, day},
		}}
		u := screenerUniverse{tradeDate: day, asOf: asOf}
		missingHistory := make(map[int]bool, len(unknown))
		for _, i := range unknown {
			missingHistory[i] = true
		}
		for i := range 100 {
			code := fmt.Sprintf("sh600%03d", i)
			u.rows = append(u.rows, ScreenerRow{Code: code, Price: ptrF(9), Turnover: ptrF(2), AsOf: asOf})
			if !missingHistory[i] {
				panel.ByCode[code] = &screener.Series{Code: code, Dates: []string{prior}, Close: []float64{10}}
			}
		}
		return u, panel
	}
	base, panel := makeInput(day+" 10:30:00", 98, 99)
	base.rows[0].Price, base.rows[2].Price = ptrF(11), ptrF(11)
	eval := evaluateScreenFull(ctx, clock, spec, base, nil, "", false, panel)
	if result := eval.result; !eval.minorPerStockPartial || result.DataStatus != contract.StatusPartial ||
		result.EvaluableCount != 98 || result.UnknownCount != 2 || result.MatchedCount != 2 {
		t.Fatalf("expected 98 evaluated and two warmups, got %+v", result)
	}
	var state DynamicBoardState
	const exiting, entering, unknownMember = "sh600000", "sh600001", "sh600002"
	if events, applied := applyBoardEvaluation(&state, spec, eval, day+" 10:30:01", false); !applied || len(events) != 0 ||
		len(state.Members) != 2 || state.Members[exiting].Code != exiting || state.Members[unknownMember].Code != unknownMember {
		t.Fatalf("minor partial should seed confirmed members silently: events=%+v state=%+v", events, state)
	}
	previousUnknown := state.Members[unknownMember]
	updated, panel := makeInput(day+" 10:31:00", 2, 99)
	updated.rows[1].Price = ptrF(11)
	eval = evaluateScreenFull(ctx, clock, spec, updated, nil, "", false, panel)
	if !eval.minorPerStockPartial || eval.outcomes[unknownMember] != screener.EvalUnknown {
		t.Fatalf("existing member should be unknown in an otherwise usable update: %+v", eval.result)
	}
	events, applied := applyBoardEvaluation(&state, spec, eval, day+" 10:31:01", false)
	if !applied || len(events) != 2 || events[0].Code != exiting || events[0].Kind != DynamicBoardEventExit ||
		events[1].Code != entering || events[1].Kind != DynamicBoardEventEnter || len(state.Members) != 2 ||
		state.Members[entering].Code != entering || !reflect.DeepEqual(state.Members[unknownMember], previousUnknown) {
		t.Fatalf("minor partial should apply only confirmed changes: events=%+v state=%+v", events, state)
	}

	for _, tc := range []struct {
		name            string
		unknown         []int
		missingTurnover bool
		missingArchive  bool
	}{
		{name: "snapshot gap", missingTurnover: true},
		{name: "archive gap", unknown: []int{99}, missingArchive: true},
		{name: "over five percent", unknown: []int{94, 95, 96, 97, 98, 99}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, panel := makeInput(day+" 10:32:00", tc.unknown...)
			u.rows[0].Price = ptrF(11)
			if tc.missingTurnover {
				u.rows[0].Turnover = nil
			}
			if tc.missingArchive {
				panel.Coverage.MissingDates = []string{prior}
			}
			bad := evaluateScreenFull(ctx, clock, spec, u, nil, "", false, panel)
			if bad.result.DataStatus != contract.StatusPartial || bad.minorPerStockPartial ||
				bad.snapshotIncomplete != tc.missingTurnover || bad.historyIncomplete != tc.missingArchive {
				t.Fatalf("expected blocked partial evaluation: %+v", bad.result)
			}
			before := cloneBoardState(&state)
			if events, applied := applyBoardEvaluation(&state, spec, bad, day+" 10:32:01", false); applied || len(events) != 0 ||
				state.LastAppliedAsOf != before.LastAppliedAsOf || !reflect.DeepEqual(state.Members, before.Members) ||
				!reflect.DeepEqual(state.RecentEvents, before.RecentEvents) {
				t.Fatalf("systemic partial must freeze baseline: events=%+v state=%+v", events, state)
			}
		})
	}
}

func TestDynamicBoardSummariesRecoverRequiredSnapshotFieldsAndReportUnavailablePool(t *testing.T) {
	const day = "2026-11-27"
	const asOf = day + " 10:30:00"
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	setupIsolatedBoardsFile(t,
		ScreenSpec{ID: "dyn_turnover", Name: "换手", Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{{ID: "turn", Field: "turnover", Op: ">=", Value: 2, Enabled: true}}},
		ScreenSpec{ID: "dyn_cap", Name: "总市值", Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{{ID: "cap", Field: "total_mv", Op: ">=", Value: 1e8, Enabled: true}}},
		ScreenSpec{ID: "dyn_limit", Name: "涨停池", Scope: ScreenScope{Kind: "pool", Value: "zt"}},
	)
	p := &testkit.Provider[market.MarketQuotes]{ID: quotes.SourceTencent}
	p.Reply = func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
		row := market.MarketSnapshotRow{Code: "sh600519", AsOf: asOf, Price: ptrF(11), PreClose: ptrF(10),
			ChangePct: ptrF(10), Turnover: ptrF(3), FloatMV: ptrF(2e8)}
		if p.Calls() > 1 {
			row.TotalMV = ptrF(3e8)
		}
		return market.MarketQuotes{Rows: []market.MarketSnapshotRow{row}, AsOf: asOf, Universe: 1}, resolve.Meta{AsOf: asOf}, nil
	}
	r := resolve.New(quotes.Spec(), clock, nil, 0, p)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(r))
	t.Cleanup(pools.Use(resolve.New(pools.Spec(), clock, nil, 0)))
	ctx := screener.WithScanClock(t.Context(), clock)
	summaries, err := EvaluateDynamicBoardSummaries(ctx)
	if err != nil || len(summaries) != 3 || p.Calls() != 2 {
		t.Fatalf("expected a shared field-aware refresh: calls=%d summaries=%+v err=%v", p.Calls(), summaries, err)
	}
	for _, summary := range summaries {
		if summary.ID == "dyn_limit" {
			if summary.DataStatus != contract.StatusUnavailable || summary.EvaluableCount != 0 ||
				summary.UnknownCount != 1 || summary.MatchedCount != 0 || summary.Error == "" {
				t.Errorf("pool outage must surface as unavailable: %+v", summary)
			}
		} else if summary.DataStatus != contract.StatusOK || summary.EvaluableCount != 1 ||
			summary.UnknownCount != 0 || summary.MatchedCount != 1 || summary.Error != "" {
			t.Errorf("recovered live fields should yield a confirmed hit: %+v", summary)
		}
	}
}

func TestDynamicBoardTickAggregatesEligibleSnapshotFields(t *testing.T) {
	const day = "2026-12-02"
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	makeBoard := func(id, field, mode string) ScreenSpec {
		return ScreenSpec{ID: id, Name: id, Mode: mode, Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{{ID: id + "_rule", Field: field, Op: ">=", Value: 1, Enabled: true}}}
	}
	setupIsolatedBoardsFile(t,
		makeBoard("pb1", "pb", "live"), makeBoard("pb2", "pb", "live"),
		makeBoard("flow", "main_net", "live"), makeBoard("closed", "turnover", "close"),
		makeBoard("filtered", "dividend_yield", "live"),
	)
	t.Cleanup(sources.Use(resolve.ReadOnly(resolve.NewMemStore())))
	p := &testkit.Provider[market.MarketQuotes]{ID: quotes.SourceTencent}
	p.Reply = func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
		row := market.MarketSnapshotRow{Code: "sh600000", Name: "样本", AsOf: day + " 10:30:00",
			Price: ptrF(10), ChangePct: ptrF(2), Turnover: ptrF(3), FloatMV: ptrF(50e8), TotalMV: ptrF(80e8)}
		if p.Calls() > 1 {
			row.PB, row.MainNet = ptrF(2), ptrF(1e8)
		}
		return market.MarketQuotes{Rows: []market.MarketSnapshotRow{row}, AsOf: row.AsOf, Universe: 1}, resolve.Meta{AsOf: row.AsOf}, nil
	}
	r := resolve.New(quotes.Spec(), clock, nil, 0, p)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(r))
	deps := screenerUniverseDeps{screenSnapshot: defaultScreenerUniverseDeps().screenSnapshot}
	loads := 0
	report, err := runDynamicBoardTickWithSnapshotFields(t.Context(), clock, nil,
		func(spec ScreenSpec) bool { return spec.ID != "filtered" },
		func(ctx context.Context, refresh bool, fields []string) screenerUniverse {
			loads++
			if refresh || len(fields) != 2 || !reflect.DeepEqual(map[string]bool{fields[0]: true, fields[1]: true}, map[string]bool{"pb": true, "main_net": true}) {
				t.Errorf("only eligible boards' distinct fields should reach the shared loader: refresh=%v fields=%v", refresh, fields)
			}
			return loadScreenerUniverseWithDepsAndFields(ctx, clock, refresh, deps, fields)
		}, nil)
	if err != nil || report.Skipped || len(report.Boards) != 3 || loads != 1 || p.Calls() != 2 {
		t.Fatalf("shared snapshot fields were not recovered: loads=%d providerCalls=%d report=%+v err=%v", loads, p.Calls(), report, err)
	}
	for _, board := range report.Boards {
		if !board.Applied || board.DataStatus != contract.StatusOK || board.ConfirmedCount != 1 {
			t.Errorf("eligible board must evaluate against recovered fields: %+v", board)
		}
	}
}

// Step 3 全链路场景测试：盘中静默建基线 -> 增量入池 -> 个股未知/整轮陈旧/池子失败保留上次确认成员 ->
// 午休暂停 -> 盘中确认未命中出池 -> 收盘等待 -> 盘后包到齐定稿重算一次 -> 同日后续跳过 -> 重启持久化恢复。
func TestDynamicBoardScheduler_FullDayLifecycleAndStateRetention(t *testing.T) {
	boardTrend := ScreenSpec{
		ID:    "dyn_breakout",
		Name:  "放量上攻",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{
			{ID: "r1", Field: "expr", Op: "eval", Value: "close > ref(close, 1) * 1.03", Enabled: true},
		},
	}
	boardZB := ScreenSpec{
		ID:    "dyn_zb",
		Name:  "炸板跟踪",
		Scope: ScreenScope{Kind: "pool", Value: "zb"},
		Mode:  "live",
	}
	boardsFile := setupIsolatedBoardsFile(t, boardTrend, boardZB)

	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	tdxByDay := map[string][]market.TDXDailyRow{
		"2026-11-20": {
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "茅台", Open: 19.0, High: 19.5, Low: 18.8, Close: 19.0, PrevClose: 18.9, Volume: 100000, AmountYuan: 1.9e6},
			{Date: "2026-11-20", Market: "sz", Code: "000001", Name: "平安", Open: 10.0, High: 10.2, Low: 9.9, Close: 10.0, PrevClose: 10.0, Volume: 100000, AmountYuan: 1.0e6},
			{Date: "2026-11-20", Market: "sz", Code: "300750", Name: "宁德", Open: 15.0, High: 15.2, Low: 14.9, Close: 15.0, PrevClose: 15.0, Volume: 100000, AmountYuan: 1.5e6},
		},
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return tdxByDay[day], nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-20", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		stacks := make([]byte, 1<<20)
		stacks = stacks[:runtime.Stack(stacks, true)]
		t.Fatalf("unexpected online TDXFetch for %s\n全部协程调用栈（找出是谁在取数）：\n%s", day, stacks)
		return nil, nil
	}

	ctx := resolve.WithOffline(context.Background())

	// 1. 09:35 盘中首次触发：茅台命中（入池），平安/宁德未命中；平安炸板（入 dyn_zb）
	clk0935 := testkit.ResolveClock(testkit.At("2026-11-23 09:35"), testkit.Calendar{})
	u0935 := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 09:35:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(19.2), Price: ptrF(20.0), PreClose: ptrF(19.0), Board: "主板", AsOf: "2026-11-23 09:35:00"},
			{Code: "sz000001", Name: "平安", Open: ptrF(10.0), Price: ptrF(10.1), PreClose: ptrF(10.0), Board: "主板", InZB: true, AsOf: "2026-11-23 09:35:00"},
			{Code: "sz300750", Name: "宁德", Open: ptrF(15.0), Price: ptrF(15.1), PreClose: ptrF(15.0), Board: "创业板", AsOf: "2026-11-23 09:35:00"},
		},
	}
	rep1, err := runDynamicBoardTickWithDeps(ctx, clk0935, nil, nil, constUniverse(u0935), nil)
	if err != nil || rep1.Skipped || len(rep1.Events) != 0 {
		t.Fatalf("09:35 tick failed: err=%v skipped=%v events=%+v", err, rep1.Skipped, rep1.Events)
	}
	stTrend, _ := GetDynamicBoardState(boardTrend.ID)
	if len(stTrend.Members) != 1 || stTrend.Members["sh600519"].Code != "sh600519" ||
		stTrend.BaselineSpecHash != computeScreenSpecHash(boardTrend) || stTrend.LastAppliedAsOf != u0935.asOf {
		t.Fatalf("09:35 expected {sh600519}, got %+v", stTrend.Members)
	}
	stZB, _ := GetDynamicBoardState(boardZB.ID)
	if len(stZB.Members) != 1 || stZB.Members["sz000001"].Code != "sz000001" {
		t.Fatalf("09:35 expected {sz000001} in ZB board, got %+v", stZB.Members)
	}

	// 2. 10:00 茅台继续命中（不重复发入池事件），平安新命中（发入池事件）
	clk1000 := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	u1000 := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:00:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(19.2), Price: ptrF(20.2), PreClose: ptrF(19.0), Board: "主板", AsOf: "2026-11-23 10:00:00"},
			{Code: "sz000001", Name: "平安", Open: ptrF(10.0), Price: ptrF(10.5), PreClose: ptrF(10.0), Board: "主板", InZB: true, AsOf: "2026-11-23 10:00:00"},
			{Code: "sz300750", Name: "宁德", Open: ptrF(15.0), Price: ptrF(15.1), PreClose: ptrF(15.0), Board: "创业板", AsOf: "2026-11-23 10:00:00"},
		},
	}
	rep2, err := runDynamicBoardTickWithDeps(ctx, clk1000, nil, nil, constUniverse(u1000), nil)
	if err != nil || len(rep2.Events) != 1 || rep2.Events[0].Code != "sz000001" || rep2.Events[0].Kind != DynamicBoardEventEnter {
		t.Fatalf("10:00 expected single enter event for sz000001, got err=%v events=%+v", err, rep2.Events)
	}
	stTrend, _ = GetDynamicBoardState(boardTrend.ID)
	if len(stTrend.Members) != 2 {
		t.Fatalf("10:00 expected 2 members, got %+v", stTrend.Members)
	}

	// 3. 10:30 异常保留：茅台退回昨日旧报价（个股 EvalUnknown）+ 炸板池取数失败（池不可用）
	clk1030 := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})
	u1030 := screenerUniverse{
		tradeDate:       "2026-11-23",
		asOf:            "2026-11-23 10:30:00",
		provider:        "部分残缺快照",
		poolUnavailable: map[string]bool{"zb": true},
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(19.0), Price: ptrF(19.0), PreClose: ptrF(18.9), Board: "主板", AsOf: "2026-11-20 15:00:00"},
			{Code: "sz000001", Name: "平安", Open: ptrF(10.0), Price: ptrF(10.5), PreClose: ptrF(10.0), Board: "主板", AsOf: "2026-11-23 10:30:00"},
			{Code: "sz300750", Name: "宁德", Open: ptrF(15.0), Price: ptrF(15.1), PreClose: ptrF(15.0), Board: "创业板", AsOf: "2026-11-23 10:30:00"},
		},
	}
	rep3, err := runDynamicBoardTickWithDeps(ctx, clk1030, nil, nil, constUniverse(u1030), nil)
	if err != nil || len(rep3.Events) != 0 {
		t.Fatalf("10:30 partial/pool-failure must NOT emit false exits, got err=%v events=%+v", err, rep3.Events)
	}
	stTrend, _ = GetDynamicBoardState(boardTrend.ID)
	stZB, _ = GetDynamicBoardState(boardZB.ID)
	if len(stTrend.Members) != 2 || len(stZB.Members) != 1 {
		t.Fatalf("10:30 must retain confirmed members: trend=%+v zb=%+v", stTrend.Members, stZB.Members)
	}

	// 4. 10:45 整轮回退旧归档（stale）：两个板块均完整保留成员且 Applied=false
	clk1045 := testkit.ResolveClock(testkit.At("2026-11-23 10:45"), testkit.Calendar{})
	uStale := screenerUniverse{
		tradeDate: "2026-11-20",
		asOf:      "2026-11-20 15:00:00",
		stale:     true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(19.0), PreClose: ptrF(18.9), Board: "主板", AsOf: "2026-11-20 15:00:00"},
		},
	}
	repStale, err := runDynamicBoardTickWithDeps(ctx, clk1045, nil, nil, constUniverse(uStale), nil)
	if err != nil || len(repStale.Events) != 0 || repStale.Boards[0].Applied {
		t.Fatalf("10:45 stale round must not apply transitions: err=%v rep=%+v", err, repStale)
	}
	stTrend, _ = GetDynamicBoardState(boardTrend.ID)
	if len(stTrend.Members) != 2 {
		t.Fatalf("10:45 stale round must retain 2 members, got %+v", stTrend.Members)
	}

	// 5. 12:00 午间休市：必须暂停调度，绝不调用行情加载器
	clkLunch := testkit.ResolveClock(testkit.At("2026-11-23 12:00"), testkit.Calendar{})
	repLunch, err := runDynamicBoardTickWithDeps(ctx, clkLunch, nil, nil, func(context.Context, bool) screenerUniverse {
		t.Fatalf("lunch phase must NOT load universe")
		return screenerUniverse{}
	}, nil)
	if err != nil || !repLunch.Skipped {
		t.Fatalf("12:00 lunch must be skipped, got err=%v rep=%+v", err, repLunch)
	}

	// 6. 14:00 下午连续竞价：茅台明确回落未命中（EvalMiss）-> 出池，平安仍留池
	clk1400 := testkit.ResolveClock(testkit.At("2026-11-23 14:00"), testkit.Calendar{})
	u1400 := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 14:00:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(19.2), Price: ptrF(19.1), PreClose: ptrF(19.0), Board: "主板", AsOf: "2026-11-23 14:00:00"},
			{Code: "sz000001", Name: "平安", Open: ptrF(10.0), Price: ptrF(10.6), PreClose: ptrF(10.0), Board: "主板", InZB: true, AsOf: "2026-11-23 14:00:00"},
			{Code: "sz300750", Name: "宁德", Open: ptrF(15.0), Price: ptrF(15.1), PreClose: ptrF(15.0), Board: "创业板", AsOf: "2026-11-23 14:00:00"},
		},
	}
	rep6, err := runDynamicBoardTickWithDeps(ctx, clk1400, nil, nil, constUniverse(u1400), nil)
	if err != nil || len(rep6.Events) != 1 || rep6.Events[0].Code != "sh600519" || rep6.Events[0].Kind != DynamicBoardEventExit {
		t.Fatalf("14:00 expected single exit for sh600519, got err=%v events=%+v", err, rep6.Events)
	}
	stTrend, _ = GetDynamicBoardState(boardTrend.ID)
	if len(stTrend.Members) != 1 || stTrend.Members["sz000001"].Code != "sz000001" {
		t.Fatalf("14:00 expected only {sz000001}, got %+v", stTrend.Members)
	}

	// 7. 15:10 收盘待定稿（盘后包未到）：跳过等待
	clk1510 := testkit.ResolveClock(testkit.At("2026-11-23 15:10"), testkit.Calendar{})
	repWait, err := runDynamicBoardTickWithDeps(ctx, clk1510, nil, nil, func(context.Context, bool) screenerUniverse {
		t.Fatalf("closing phase without TDX must NOT load universe")
		return screenerUniverse{}
	}, nil)
	if err != nil || !repWait.Skipped {
		t.Fatalf("15:10 without TDX should skip, got err=%v rep=%+v", err, repWait)
	}

	// 8. 15:40 盘后包到齐（平安回落至 10.1 未命中、宁德尾盘拉至 16.0 命中）：触发一次定稿重算
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		if day != "2026-11-23" {
			return tdxByDay[day], nil
		}
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19.2, High: 20.2, Low: 19.0, Close: 19.1, PrevClose: 19.0, Volume: 150000, AmountYuan: 2.9e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 10.0, High: 10.6, Low: 10.0, Close: 10.1, PrevClose: 10.0, Volume: 150000, AmountYuan: 1.5e6},
			{Date: day, Market: "sz", Code: "300750", Name: "宁德", Open: 15.0, High: 16.2, Low: 15.0, Close: 16.0, PrevClose: 15.0, Volume: 200000, AmountYuan: 3.1e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online fetch %s", day)
		return nil, nil
	}

	clk1540 := testkit.ResolveClock(testkit.At("2026-11-23 15:40"), testkit.Calendar{})
	uPost := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		provider:  "收盘定稿快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(19.1), PreClose: ptrF(19.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(10.1), PreClose: ptrF(10.0), Board: "主板", InZB: true, AsOf: "2026-11-23 15:00:00"},
			{Code: "sz300750", Name: "宁德", Price: ptrF(16.0), PreClose: ptrF(15.0), Board: "创业板", AsOf: "2026-11-23 15:00:00"},
		},
	}
	repSettle, err := runDynamicBoardTickWithDeps(ctx, clk1540, nil, nil, constUniverse(uPost), nil)
	if err != nil || repSettle.Skipped || !repSettle.Settled {
		t.Fatalf("15:40 settled run failed: err=%v rep=%+v", err, repSettle)
	}
	if len(repSettle.Events) != 2 {
		t.Fatalf("15:40 expected 2 settled events (sz000001 exit + sz300750 enter), got %+v", repSettle.Events)
	}
	for _, ev := range repSettle.Events {
		if !ev.Settled {
			t.Fatalf("expected Settled=true on post-close event: %+v", ev)
		}
	}

	// 9. 15:45 同日后续 tick：所有板块已完成定稿，直接跳过
	clk1545 := testkit.ResolveClock(testkit.At("2026-11-23 15:45"), testkit.Calendar{})
	repDone, err := runDynamicBoardTickWithDeps(ctx, clk1545, nil, nil, func(context.Context, bool) screenerUniverse {
		t.Fatalf("already settled day must NOT reload universe")
		return screenerUniverse{}
	}, nil)
	if err != nil || !repDone.Skipped {
		t.Fatalf("15:45 already settled must skip, got err=%v rep=%+v", err, repDone)
	}

	// 10. 模拟重启清空内存缓存，从单一原子文件恢复验证成员与事件记录完整
	ConfigureDynamicBoardsFile(boardsFile)
	reloaded, err := GetDynamicBoardState(boardTrend.ID)
	if err != nil {
		t.Fatalf("reload state failed: %v", err)
	}
	if len(reloaded.Members) != 1 || reloaded.Members["sz300750"].Code != "sz300750" || reloaded.LastSettledDate != "2026-11-23" ||
		reloaded.BaselineSpecHash != computeScreenSpecHash(boardTrend) || reloaded.LastAppliedAsOf != uPost.asOf {
		t.Fatalf("reloaded state mismatch: %+v", reloaded)
	}
	evs, err := ListDynamicBoardEvents(boardTrend.ID, 20)
	if err != nil || len(evs) != 4 {
		t.Fatalf("expected 4 lifecycle events (enter B, exit A, exit B, enter C), got err=%v len=%d evs=%+v", err, len(evs), evs)
	}
}

// 验证状态机消费未截断的逐股三态：即使 Spec.Limit=1 且 3 只命中导致 UI 列表截断，状态机仍入池全部 3 只，后续未命中才出池。
func TestDynamicBoardScheduler_UntruncatedOutcomesBeyondDisplayLimit(t *testing.T) {
	board := ScreenSpec{
		ID:    "dyn_limit1",
		Name:  "截断验证",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Limit: 1,
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 10, Enabled: true}},
	}
	setupIsolatedBoardsFile(t, board)
	ctx := resolve.WithOffline(context.Background())

	clk1 := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	u1 := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(15), PreClose: ptrF(14.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
			{Code: "sz300750", Name: "宁德", Price: ptrF(12), PreClose: ptrF(11.8), Board: "创业板", AsOf: "2026-11-23 10:00:00"},
		},
	}
	rep1, err := runDynamicBoardTickWithDeps(ctx, clk1, nil, nil, constUniverse(u1), nil)
	if err != nil || len(rep1.Events) != 0 || rep1.Boards[0].ConfirmedCount != 3 {
		t.Fatalf("state machine must ingest all 3 untruncated hits despite Limit=1: err=%v rep=%+v", err, rep1)
	}

	clk2 := testkit.ResolveClock(testkit.At("2026-11-23 10:05"), testkit.Calendar{})
	u2 := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:05:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:05:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(15), PreClose: ptrF(14.5), Board: "主板", AsOf: "2026-11-23 10:05:00"},
			{Code: "sz300750", Name: "宁德", Price: ptrF(9.5), PreClose: ptrF(11.8), Board: "创业板", AsOf: "2026-11-23 10:05:00"},
		},
	}
	rep2, err := runDynamicBoardTickWithDeps(ctx, clk2, nil, nil, constUniverse(u2), nil)
	if err != nil || len(rep2.Events) != 1 || rep2.Events[0].Code != "sz300750" || rep2.Events[0].Kind != DynamicBoardEventExit || rep2.Boards[0].ConfirmedCount != 2 {
		t.Fatalf("expected only sz300750 exit leaving 2 members, got err=%v rep=%+v", err, rep2)
	}
}

// 验证 close 模式板块盘中不调度、盘后定稿才触发，且改写条件后 SpecHash 变更会重置旧成员基线。
func TestDynamicBoardScheduler_CloseOnlyModeAndSpecReset(t *testing.T) {
	boardClose := ScreenSpec{
		ID:    "dyn_close_only",
		Name:  "盘后专用",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "close",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 18, Enabled: true}},
	}
	setupIsolatedBoardsFile(t, boardClose)

	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 21, Low: 19, Close: 20.0, PrevClose: 19.0, Volume: 100000, AmountYuan: 2e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}

	ctx := resolve.WithOffline(context.Background())

	clkLive := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	repLive, err := runDynamicBoardTickWithDeps(ctx, clkLive, nil, nil, func(context.Context, bool) screenerUniverse {
		t.Fatalf("close-only board must be skipped during intraday")
		return screenerUniverse{}
	}, nil)
	if err != nil || !repLive.Skipped {
		t.Fatalf("expected close-only board skipped intraday, got err=%v rep=%+v", err, repLive)
	}

	clkClosed := testkit.ResolveClock(testkit.At("2026-11-23 16:00"), testkit.Calendar{})
	repClosed, err := runDynamicBoardTickWithDeps(ctx, clkClosed, nil, nil, nil, nil)
	if err != nil || repClosed.Skipped || !repClosed.Settled || repClosed.Boards[0].ConfirmedCount != 1 {
		t.Fatalf("expected close-only board settled post-close, got err=%v rep=%+v", err, repClosed)
	}

	boardEdited := boardClose
	boardEdited.Mode = "live"
	boardEdited.Rules = []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 100, Enabled: true}}
	if _, err := SaveDynamicBoard(boardEdited); err != nil {
		t.Fatal(err)
	}
	u := screenerUniverse{
		tradeDate: "2026-11-24",
		asOf:      "2026-11-24 10:00:00",
		rows:      []ScreenerRow{{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(20), Board: "主板", AsOf: "2026-11-24 10:00:00"}},
	}
	clkNext := testkit.ResolveClock(testkit.At("2026-11-24 10:00"), testkit.Calendar{})
	repEdited, err := runDynamicBoardTickWithDeps(ctx, clkNext, nil, nil, constUniverse(u), nil)
	if err != nil || len(repEdited.Events) != 0 || repEdited.Boards[0].ConfirmedCount != 0 {
		t.Fatalf("spec edit must reset baseline without fake exit events, got err=%v rep=%+v", err, repEdited)
	}
}

// 复审回归 1（盘后过早标记完成）：
// 两只股票里一只缺换手率（首轮 partial）不得写入 LastSettledDate；同日换手率补齐后必须允许补算，
// 且同日修改规则（SpecHash 变化）也不得被跳过。
func TestDynamicBoardScheduler_PostClosePartialAllowsSameDayRetryAndRuleEdit(t *testing.T) {
	board := ScreenSpec{
		ID:    "dyn_turn5",
		Name:  "高换手",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "turnover", Op: ">=", Value: 5, Enabled: true}},
	}
	setupIsolatedBoardsFile(t, board)

	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 20.5, Low: 19, Close: 20.0, PrevClose: 19.0, Volume: 100000, AmountYuan: 2e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 24, High: 25.5, Low: 24, Close: 25.0, PrevClose: 24.0, Volume: 100000, AmountYuan: 2.5e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	ctx := resolve.WithOffline(context.Background())

	uPartial := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20.0), Turnover: ptrF(6.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(25.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
		},
	}
	rep1, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 15:40"), testkit.Calendar{}),
		nil, nil, constUniverse(uPartial), nil)
	if err != nil || rep1.Skipped || rep1.Boards[0].DataStatus != contract.StatusPartial || rep1.Boards[0].Settled ||
		rep1.Boards[0].Applied || rep1.Boards[0].ConfirmedCount != 0 || len(rep1.Events) != 0 {
		t.Fatalf("partial post-close must freeze baseline and settlement: err=%v rep=%+v", err, rep1)
	}
	st1, _ := GetDynamicBoardState(board.ID)
	if st1.LastSettledDate != "" || st1.BaselineSpecHash != "" || st1.LastAppliedAsOf != "" {
		t.Fatalf("first partial snapshot must leave baseline and settlement empty: %+v", st1)
	}

	uFull := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20.0), Turnover: ptrF(6.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(25.0), Turnover: ptrF(7.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
		},
	}
	gotForceRefresh := false
	rep2, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 15:45"), testkit.Calendar{}),
		nil, nil, func(_ context.Context, forceRefresh bool) screenerUniverse {
			gotForceRefresh = forceRefresh
			return uFull
		}, nil)
	if err != nil || rep2.Skipped || !rep2.Boards[0].Settled || rep2.Boards[0].ConfirmedCount != 2 || len(rep2.Events) != 0 {
		t.Fatalf("same-day backfill must run and settle cleanly: err=%v rep=%+v", err, rep2)
	}
	if !gotForceRefresh {
		t.Fatalf("post-close retry after partial must pass forceRefresh=true to universe loader")
	}

	rep3, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 15:50"), testkit.Calendar{}),
		nil, nil, func(context.Context, bool) screenerUniverse {
			t.Fatalf("already settled unchanged board must be skipped")
			return screenerUniverse{}
		}, nil)
	if err != nil || !rep3.Skipped {
		t.Fatalf("expected skip after full settlement, got err=%v rep=%+v", err, rep3)
	}

	boardEdited := board
	boardEdited.Rules = []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 24, Enabled: true}}
	if _, err := SaveDynamicBoard(boardEdited); err != nil {
		t.Fatal(err)
	}
	rep4, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 16:00"), testkit.Calendar{}),
		nil, nil, constUniverse(uFull), nil)
	if err != nil || rep4.Skipped || !rep4.Boards[0].Settled || rep4.Boards[0].ConfirmedCount != 1 || len(rep4.Events) != 0 {
		t.Fatalf("same-day rule edit must re-settle with new rule: err=%v rep=%+v", err, rep4)
	}
	st4, _ := GetDynamicBoardState(board.ID)
	if len(st4.Members) != 1 || st4.Members["sz000001"].Code != "sz000001" ||
		st4.SettledSpecHash != computeScreenSpecHash(boardEdited) || st4.BaselineSpecHash != st4.SettledSpecHash {
		t.Fatalf("edited rule state mismatch: %+v", st4)
	}
}

// 复审回归 2（写盘失败后内存不得推进）：
// 统一文档写入失败时，内存成员和定稿日期必须保持原样；恢复写入后重试，调度正常执行并落盘。
func TestDynamicBoardScheduler_WriteFailureDoesNotAdvanceMemoryState(t *testing.T) {
	board := ScreenSpec{
		ID:    "dyn_write_fail",
		Name:  "写盘原子性",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 18, Enabled: true}},
	}
	tmpDir := t.TempDir()
	goodFile := setupIsolatedBoardsFile(t, board)

	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 20.5, Low: 19, Close: 20.0, PrevClose: 19.0, Volume: 100000, AmountYuan: 2e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 24, High: 25.5, Low: 24, Close: 25.0, PrevClose: 24.0, Volume: 100000, AmountYuan: 2.5e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}

	// 先读进内存，再把落盘目标指向已存在目录导致原子重命名必然失败
	if _, err := ListDynamicBoards(); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(tmpDir, "unwritable-dir")
	if err := os.MkdirAll(badPath, 0o755); err != nil {
		t.Fatal(err)
	}
	dynamicBoardsMu.Lock()
	dynamicBoardsPath = badPath
	dynamicBoardsMu.Unlock()

	ctx := resolve.WithOffline(context.Background())
	_, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 15:40"), testkit.Calendar{}),
		nil, nil, nil, nil)
	if err == nil {
		t.Fatalf("expected disk write failure error when target path is a directory")
	}
	stAfterFail, _ := GetDynamicBoardState(board.ID)
	if len(stAfterFail.Members) != 0 || stAfterFail.LastSettledDate != "" || len(stAfterFail.RecentEvents) != 0 {
		t.Fatalf("disk write failure must NOT advance in-memory state: %+v", stAfterFail)
	}

	// 恢复可写路径后重试：不得因旧内存误判已完成跳过，必须正常提交 2 名成员并落盘
	dynamicBoardsMu.Lock()
	dynamicBoardsPath = goodFile
	dynamicBoardsMu.Unlock()
	repOK, err := runDynamicBoardTickWithDeps(ctx, testkit.ResolveClock(testkit.At("2026-11-23 15:45"), testkit.Calendar{}),
		nil, nil, nil, nil)
	if err != nil || repOK.Skipped || repOK.Boards[0].ConfirmedCount != 2 || !repOK.Boards[0].Settled {
		t.Fatalf("retry after write recovery must commit cleanly: err=%v rep=%+v", err, repOK)
	}
	ConfigureDynamicBoardsFile(goodFile) // 模拟重启确认落盘成功
	stReload, _ := GetDynamicBoardState(board.ID)
	if len(stReload.Members) != 2 || stReload.LastSettledDate != "2026-11-23" {
		t.Fatalf("reloaded state after write recovery mismatch: %+v", stReload)
	}
}

// 复审回归 3（删除或修改板块后，执行中的旧任务绝不把僵尸状态写回来，且规则复核与落盘与编辑严格互斥）：
func TestDynamicBoardScheduler_DeletedOrEditedBoardDuringFetchNotResurrected(t *testing.T) {
	setupIsolatedBoardsFile(t)
	t.Cleanup(func() { onBeforeDynamicBoardWrite = nil })

	saved, err := SaveDynamicBoard(ScreenSpec{
		ID:    "dyn_inflight_del",
		Name:  "并发删除测试",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := resolve.WithOffline(context.Background())
	clk := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})

	// 1. 取数期间删除该板块 -> 提交时丢弃，不得复活成员或发入池事件
	repDel, err := runDynamicBoardTickWithDeps(ctx, clk, nil, filterByBoardIDs(saved.ID), func(context.Context, bool) screenerUniverse {
		if delErr := DeleteDynamicBoard(saved.ID); delErr != nil {
			t.Fatalf("DeleteDynamicBoard during fetch failed: %v", delErr)
		}
		return screenerUniverse{
			tradeDate: "2026-11-23",
			asOf:      "2026-11-23 10:00:00",
			rows: []ScreenerRow{
				{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
			},
		}
	}, nil)
	if err != nil || !repDel.Skipped || len(repDel.Events) != 0 {
		t.Fatalf("deleted board during fetch must be dropped without events: err=%v rep=%+v", err, repDel)
	}
	stDel, _ := GetDynamicBoardState(saved.ID)
	if len(stDel.Members) != 0 || len(stDel.RecentEvents) != 0 {
		t.Fatalf("deleted board state must NOT be resurrected: %+v", stDel)
	}

	// 2. 取数期间改写规则 -> 提交时复核到新版指纹，旧轮次不写成员、不发事件
	saved2, err := SaveDynamicBoard(ScreenSpec{
		ID:    "dyn_inflight_edit",
		Name:  "并发改规则测试",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	repEdit, err := runDynamicBoardTickWithDeps(ctx, clk, nil, filterByBoardIDs(saved2.ID), func(context.Context, bool) screenerUniverse {
		updated := saved2
		updated.Rules = []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 100, Enabled: true}}
		if _, saveErr := SaveDynamicBoard(updated); saveErr != nil {
			t.Fatalf("SaveDynamicBoard during fetch failed: %v", saveErr)
		}
		return screenerUniverse{
			tradeDate: "2026-11-23",
			asOf:      "2026-11-23 10:00:00",
			rows: []ScreenerRow{
				{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
			},
		}
	}, nil)
	if err != nil || !repEdit.Skipped || len(repEdit.Events) != 0 {
		t.Fatalf("stale-spec eval during concurrent edit must be dropped: err=%v rep=%+v", err, repEdit)
	}
	stEdit, _ := GetDynamicBoardState(saved2.ID)
	if len(stEdit.Members) != 0 || len(stEdit.RecentEvents) != 0 {
		t.Fatalf("stale-spec eval must NOT write members after concurrent edit: %+v", stEdit)
	}

	// 3. 规则复核之后、单文件原子落盘之前并发 SaveDynamicBoard：被 dynamicBoardsMu 严格互斥拦住
	saved3, err := SaveDynamicBoard(ScreenSpec{
		ID:    "dyn_mutex_commit",
		Name:  "复核落盘互斥测试",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	editDone := make(chan error, 1)
	editInterleaved := false
	onBeforeDynamicBoardWrite = func() {
		updated := saved3
		updated.Rules = []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 100, Enabled: true}}
		go func() {
			_, saveErr := SaveDynamicBoard(updated)
			editDone <- saveErr
		}()
		select {
		case <-editDone:
			editInterleaved = true
		case <-time.After(40 * time.Millisecond):
		}
	}
	_, err = runDynamicBoardTickWithDeps(ctx, clk, nil, filterByBoardIDs(saved3.ID), constUniverse(screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
		},
	}), nil)
	onBeforeDynamicBoardWrite = nil
	if err != nil {
		t.Fatalf("tick with concurrent edit failed: %v", err)
	}
	if editInterleaved {
		t.Fatalf("SaveDynamicBoard MUST NOT interleave between rule verification and state disk write")
	}
	if saveErr := <-editDone; saveErr != nil {
		t.Fatalf("blocked SaveDynamicBoard failed after commit lock released: %v", saveErr)
	}
	st3, _ := GetDynamicBoardState(saved3.ID)
	wantHash := computeScreenSpecHash(ScreenSpec{
		ID: saved3.ID, Name: saved3.Name, Scope: saved3.Scope, Mode: saved3.Mode,
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 100, Enabled: true}},
	})
	if len(st3.Members) != 1 || st3.SpecHash != wantHash || st3.BaselineSpecHash != computeScreenSpecHash(saved3) {
		t.Fatalf("after concurrent save, preserve last confirmed members until the edited spec is evaluated: %+v", st3)
	}
}

// 复审回归 4（正式取数入口缺数到补齐全链路）：
func TestDynamicBoardScheduler_OfficialLoaderRecoversFromIncompleteCachedPostCloseSnapshot(t *testing.T) {
	resetScreenerMemoryCacheForTest(t)
	boards := []ScreenSpec{
		{
			ID: "dyn_turn_official", Name: "换手5%", Scope: ScreenScope{Kind: "all"}, Mode: "live",
			Rules: []ScreenRule{{ID: "r1", Field: "turnover", Op: ">=", Value: 5, Enabled: true}},
		},
		{
			ID: "dyn_zb_official", Name: "炸板池", Scope: ScreenScope{Kind: "pool", Value: "zb"}, Mode: "live",
		},
	}
	setupIsolatedBoardsFile(t, boards...)

	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 20.5, Low: 19, Close: 20.0, PrevClose: 19.0, Volume: 100000, AmountYuan: 2e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 24, High: 25.5, Low: 24, Close: 25.0, PrevClose: 24.0, Volume: 100000, AmountYuan: 2.5e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}

	stage := 1
	quoteFetchCalls := 0
	poolFetchCalls := 0
	makeRows := func() []MarketSnapshotRow {
		rows := []MarketSnapshotRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20.0), PreClose: ptrF(19.0), Volume: ptrF(1000), Turnover: ptrF(6.0), FloatMV: ptrF(2e11), TotalMV: ptrF(2e11), Board: "主板", AsOf: "2026-11-23 15:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(25.0), PreClose: ptrF(24.0), Volume: ptrF(1000), FloatMV: ptrF(1e11), TotalMV: ptrF(1e11), Board: "主板", AsOf: "2026-11-23 15:00:00"},
		}
		if stage >= 2 {
			rows[1].Turnover = ptrF(7.0)
		}
		return rows
	}
	deps := screenerUniverseDeps{
		screenSnapshot: func(context.Context, bool, []string) MarketSnapshotBundle {
			quoteFetchCalls++
			return MarketSnapshotBundle{Provider: "测试行情", AsOf: "2026-11-23 15:00:00", Rows: makeRows()}
		},
		loadPool: func(_ context.Context, _ string, _ bool, _ bool) PoolSnapshot {
			poolFetchCalls++
			if stage == 1 {
				return PoolSnapshot{Date: "20261123", Status: "partial", Errors: map[string]string{"ZB": "eastmoney timeout"}}
			}
			return PoolSnapshot{Date: "20261123", Status: "ok", ZB: []PoolStock{{Code: "sz000001", Name: "平安"}}}
		},
	}
	ctx := resolve.WithOffline(context.Background())

	clk1540 := testkit.ResolveClock(testkit.At("2026-11-23 15:40"), testkit.Calendar{})
	rep1, err := runDynamicBoardTickWithDeps(ctx, clk1540, nil, nil, func(c context.Context, forceRefresh bool) screenerUniverse {
		return loadScreenerUniverseWithDeps(c, clk1540, forceRefresh, deps)
	}, nil)
	if err != nil || rep1.Skipped || rep1.Boards[0].Settled || rep1.Boards[1].Settled {
		t.Fatalf("round 1 with missing turnover & ZB failure must NOT mark settled: err=%v rep=%+v", err, rep1)
	}

	stage = 2
	callsBefore1740 := quoteFetchCalls
	poolsBefore1740 := poolFetchCalls
	clk1740 := testkit.ResolveClock(testkit.At("2026-11-23 17:40"), testkit.Calendar{})

	uDirect := loadScreenerUniverseWithDeps(ctx, clk1740, false, deps)
	if quoteFetchCalls == callsBefore1740 || poolFetchCalls == poolsBefore1740 {
		t.Fatalf("official loader reused 2-hour-old incomplete post-close cache! quotes=%d->%d pools=%d->%d",
			callsBefore1740, quoteFetchCalls, poolsBefore1740, poolFetchCalls)
	}
	if !screenerUniverseComplete(&uDirect) {
		t.Fatalf("refetched universe should now be complete: stale=%v unavail=%v", uDirect.stale, uDirect.poolUnavailable)
	}

	rep2, err := runDynamicBoardTickWithDeps(ctx, clk1740, nil, nil, func(c context.Context, forceRefresh bool) screenerUniverse {
		return loadScreenerUniverseWithDeps(c, clk1740, forceRefresh, deps)
	}, nil)
	if err != nil || rep2.Skipped || !rep2.Boards[0].Settled || !rep2.Boards[1].Settled {
		t.Fatalf("round 2 after backfill must settle both boards: err=%v rep=%+v", err, rep2)
	}
	if rep2.Boards[0].ConfirmedCount != 2 || rep2.Boards[1].ConfirmedCount != 1 {
		t.Fatalf("round 2 expected turn=2 zb=1, got turn=%d zb=%d", rep2.Boards[0].ConfirmedCount, rep2.Boards[1].ConfirmedCount)
	}

	clk1800 := testkit.ResolveClock(testkit.At("2026-11-23 18:00"), testkit.Calendar{})
	u1800 := loadScreenerUniverseWithDeps(ctx, clk1800, false, deps)
	if !u1800.finalized || !screenerUniverseComplete(&u1800) {
		t.Fatalf("complete post-close universe should stay finalized and complete: finalized=%v stale=%v unavail=%v",
			u1800.finalized, u1800.stale, u1800.poolUnavailable)
	}
}

// 复审回归 5（P1 真实 quotes.Get / quotes.Refresh 覆盖任意字段补算：换手率、流通市值、量比）：
// 1. 缺流通市值（即使换手率齐全）与缺换手率均不被冻结，重建解析器或走真实 quotes.Refresh 后补齐定稿；
// 2. 即使首轮已定稿但规则依赖更细分字段（如 volume_ratio），真实 quotes.Refresh（WithForceRefresh）仍直连上游重取补齐并定稿。
func TestDynamicBoardScheduler_RealQuotesRefreshRecoversAnyMissingFieldAndSettles(t *testing.T) {
	cases := []struct {
		name         string
		rule         ScreenRule
		dropField    func(r *market.MarketSnapshotRow)
		restoreField func(r *market.MarketSnapshotRow)
		expectFrozen bool // 首轮 quotes.validate 是否冻结（float_mv/turnover 不冻结；volume_ratio 可冻结但 Refresh 仍必须强制重取）
	}{
		{
			name:         "缺换手率",
			rule:         ScreenRule{ID: "r1", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
			dropField:    func(r *market.MarketSnapshotRow) { r.Turnover = nil },
			restoreField: func(r *market.MarketSnapshotRow) { r.Turnover = ptrF(7.0) },
			expectFrozen: false,
		},
		{
			name:         "换手齐全但缺流通市值",
			rule:         ScreenRule{ID: "r1", Field: "float_mv", Op: ">=", Value: 500e8, Enabled: true},
			dropField:    func(r *market.MarketSnapshotRow) { r.FloatMV = nil },
			restoreField: func(r *market.MarketSnapshotRow) { r.FloatMV = ptrF(600e8) },
			expectFrozen: false,
		},
		{
			name:         "核心字段齐全但缺量比（验证Refresh强制穿透已定稿档）",
			rule:         ScreenRule{ID: "r1", Field: "volume_ratio", Op: ">=", Value: 2.0, Enabled: true},
			dropField:    func(r *market.MarketSnapshotRow) { r.VolumeRatio = nil },
			restoreField: func(r *market.MarketSnapshotRow) { r.VolumeRatio = ptrF(2.5) },
			expectFrozen: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetScreenerMemoryCacheForTest(t)
			board := ScreenSpec{
				ID: "dyn_quotes_" + tc.rule.Field, Name: tc.name, Scope: ScreenScope{Kind: "all"}, Mode: "live",
				Rules: []ScreenRule{tc.rule},
			}
			boardsFile := setupIsolatedBoardsFile(t, board)

			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))

			oldFetch := sources.TDXFetch
			t.Cleanup(func() { sources.TDXFetch = oldFetch })
			sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
				return []market.TDXDailyRow{
					{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 20.5, Low: 19, Close: 20.0, PrevClose: 19.0, Volume: 100000, AmountYuan: 2e6},
					{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 24, High: 25.5, Low: 24, Close: 25.0, PrevClose: 24.0, Volume: 100000, AmountYuan: 2.5e6},
				}, nil
			}
			if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
				t.Fatal(err)
			}

			stage := 1
			providerCalls := 0
			mockNames := func(context.Context) ([]market.UniverseSecurity, string, error) {
				return []market.UniverseSecurity{
					{Code: "600519", Market: "sh"},
					{Code: "000001", Market: "sz"},
				}, "", nil
			}
			mockFetch := func(ctx context.Context, _ []market.UniverseSecurity, source string) (market.MarketQuotes, error) {
				if source != market.QuotesSourceTencent {
					return market.MarketQuotes{}, errors.New("unused backup source")
				}
				providerCalls++
				rows := []market.MarketSnapshotRow{
					{Code: "sh600519", Name: "茅台", Open: ptrF(19.2), High: ptrF(20.5), Low: ptrF(19.0), Price: ptrF(20.0), PE: ptrF(22.0), PreClose: ptrF(19.0), ChangePct: ptrF(5.26), Volume: ptrF(1000), Turnover: ptrF(6.0), FloatMV: ptrF(800e8), TotalMV: ptrF(900e8), VolumeRatio: ptrF(2.2), Board: "主板", AsOf: "2026-11-23 15:00:00"},
					{Code: "sz000001", Name: "平安", Open: ptrF(24.2), High: ptrF(25.5), Low: ptrF(24.0), Price: ptrF(25.0), PE: ptrF(10.0), PreClose: ptrF(24.0), ChangePct: ptrF(4.17), Volume: ptrF(1000), Turnover: ptrF(6.5), FloatMV: ptrF(600e8), TotalMV: ptrF(700e8), VolumeRatio: ptrF(2.5), Board: "主板", AsOf: "2026-11-23 15:00:00"},
				}
				if stage == 1 {
					tc.dropField(&rows[1])
				} else {
					tc.restoreField(&rows[1])
				}
				return market.MarketQuotes{AsOf: "2026-11-23 15:00:00", Universe: 2, Rows: rows}, nil
			}

			clk1600 := testkit.ResolveClock(testkit.At("2026-11-23 16:00"), testkit.Calendar{})
			r1 := quotes.NewResolver(clk1600, store, mockNames, mockFetch)
			r1.Breaker = resolve.NewBreaker()
			t.Cleanup(quotes.Use(r1))

			deps := screenerUniverseDeps{
				screenSnapshot: defaultScreenerUniverseDeps().screenSnapshot,
				loadPool: func(_ context.Context, _ string, _ bool, _ bool) PoolSnapshot {
					return PoolSnapshot{Date: "20261123", Status: "ok"}
				},
			}
			ctx := context.Background()

			// 第 1 轮（16:00）：平安缺字段 -> 板块报 partial，不得标记定稿完成
			rep1, err := runDynamicBoardTickWithDeps(ctx, clk1600, nil, nil, func(c context.Context, forceRefresh bool) screenerUniverse {
				return loadScreenerUniverseWithDeps(c, clk1600, forceRefresh, deps)
			}, nil)
			if err != nil || rep1.Skipped || rep1.Boards[0].Settled || rep1.Boards[0].Applied || rep1.Boards[0].ConfirmedCount != 0 {
				t.Fatalf("%s round 1 must leave the baseline empty and unsettled: err=%v rep=%+v", tc.name, err, rep1)
			}
			rec1, ok1, _ := store.Get(context.Background(), resolve.Key{Dataset: quotes.DatasetID, Date: "2026-11-23"})
			if !tc.expectFrozen && ok1 && rec1.Finalized {
				t.Fatalf("%s round 1 must NOT finalize incomplete quotes in store: %+v", tc.name, rec1)
			}
			callsAfterRound1 := providerCalls

			// 模拟重启（重建 quotes 解析器 + 重载 dynamic-boards.json）并让模拟行情源补齐字段
			stage = 2
			ConfigureDynamicBoardsFile(boardsFile)
			resetScreenerMemoryCacheForTest(t)
			clk1610 := testkit.ResolveClock(testkit.At("2026-11-23 16:10"), testkit.Calendar{})
			r2 := quotes.NewResolver(clk1610, store, mockNames, mockFetch)
			r2.Breaker = resolve.NewBreaker()
			t.Cleanup(quotes.Use(r2))

			rep2, err := runDynamicBoardTickWithDeps(ctx, clk1610, nil, nil, func(c context.Context, forceRefresh bool) screenerUniverse {
				return loadScreenerUniverseWithDeps(c, clk1610, forceRefresh, deps)
			}, nil)
			if err != nil || rep2.Skipped || !rep2.Boards[0].Settled || rep2.Boards[0].ConfirmedCount != 2 {
				t.Fatalf("%s round 2 after restart must re-fetch via real quotes.Refresh and settle: err=%v rep=%+v", tc.name, err, rep2)
			}
			if providerCalls <= callsAfterRound1 {
				t.Fatalf("%s round 2 did not re-invoke provider: calls stayed %d", tc.name, providerCalls)
			}
			if rec2, ok2, _ := store.Get(context.Background(), resolve.Key{Dataset: quotes.DatasetID, Date: "2026-11-23"}); !ok2 || !rec2.Finalized {
				t.Fatalf("%s complete quotes snapshot must be finalized after backfill: ok=%v rec=%+v", tc.name, ok2, rec2)
			}

			// 再次重启（新建解析器读同一个 store）：不发网络请求也能读到补齐后写回 Store 的完整字段
			callsAfterRound2 := providerCalls
			r3 := quotes.NewResolver(clk1610, store, mockNames, mockFetch)
			r3.Breaker = resolve.NewBreaker()
			t.Cleanup(quotes.Use(r3))
			qAfterRestart, _ := quotes.Get(context.Background())
			if providerCalls != callsAfterRound2 {
				t.Fatalf("%s post-backfill restart should reuse finalized store record without refetch: %d->%d", tc.name, callsAfterRound2, providerCalls)
			}
			var pingan *market.MarketSnapshotRow
			for i := range qAfterRestart.Rows {
				if qAfterRestart.Rows[i].Code == "sz000001" {
					pingan = &qAfterRestart.Rows[i]
					break
				}
			}
			if pingan == nil || pingan.Turnover == nil || pingan.FloatMV == nil || pingan.VolumeRatio == nil {
				t.Fatalf("%s store must persist refreshed complete fields across restart, got %+v", tc.name, pingan)
			}
		})
	}
}

// 复审回归 6（P2 单文件原子提交：配置与状态同文件单次重命名提交，任意写盘失败或重启只见完整旧版或完整新版）：
func TestDynamicBoardStore_SingleFileAtomicCommitOnFailureAndRestart(t *testing.T) {
	board := ScreenSpec{
		ID:    "dyn_atomic_guard",
		Name:  "单文件原子性",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	}
	boardsFile := setupIsolatedBoardsFile(t, board)

	ctx := resolve.WithOffline(context.Background())
	clkBaseline := testkit.ResolveClock(testkit.At("2026-11-23 09:55"), testkit.Calendar{})
	repBaseline, err := runDynamicBoardTickWithDeps(ctx, clkBaseline, nil, nil, constUniverse(screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 09:55:00",
		rows:      []ScreenerRow{{Code: "sh600519", Name: "茅台", Price: ptrF(14), AsOf: "2026-11-23 09:55:00"}},
	}), nil)
	if err != nil || len(repBaseline.Boards) != 1 || !repBaseline.Boards[0].Applied || len(repBaseline.Events) != 0 ||
		repBaseline.Boards[0].ConfirmedCount != 0 {
		t.Fatalf("seed empty baseline: err=%v rep=%+v", err, repBaseline)
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	rep, err := runDynamicBoardTickWithDeps(ctx, clk, nil, nil, constUniverse(screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
		},
	}), nil)
	if err != nil || rep.Boards[0].ConfirmedCount != 1 || len(rep.Events) != 1 || rep.Events[0].Kind != DynamicBoardEventEnter {
		t.Fatalf("seed member failed: err=%v rep=%+v", err, rep)
	}

	// 1. 阻断统一文件提交（指向已存在目录导致 os.Rename 必然失败）：
	// 改规则和删除均必须返回错误，且重启重读原文件后必须完整保留「旧规则 + 1 名成员 + 1 条入池事件」（绝不丢状态！）
	blockedDir := filepath.Join(t.TempDir(), "blocked-target")
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dynamicBoardsMu.Lock()
	dynamicBoardsPath = blockedDir
	dynamicBoardsMu.Unlock()

	edited := board
	edited.Rules = []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 100, Enabled: true}}
	if _, err := SaveDynamicBoard(edited); err == nil {
		t.Fatalf("SaveDynamicBoard MUST fail when atomic file commit fails")
	}
	if err := DeleteDynamicBoard(board.ID); err == nil {
		t.Fatalf("DeleteDynamicBoard MUST fail when atomic file commit fails")
	}

	// 模拟重启从原文件恢复：必须读到完整的旧版本（板块仍在、旧规则仍在、1 名成员与 1 条事件完好无损）
	ConfigureDynamicBoardsFile(boardsFile)
	reloadedBoards, err := ListDynamicBoards()
	if err != nil || len(reloadedBoards) != 1 || reloadedBoards[0].ID != board.ID {
		t.Fatalf("failed commit must preserve complete old boards on restart: err=%v boards=%+v", err, reloadedBoards)
	}
	if v, ok := contract.Num(reloadedBoards[0].Rules[0].Value); !ok || v != 15 {
		t.Fatalf("failed edit must preserve old rule value=15, got %+v", reloadedBoards[0].Rules)
	}
	stOld, err := GetDynamicBoardState(board.ID)
	if err != nil || len(stOld.Members) != 1 || stOld.Members["sh600519"].Code != "sh600519" {
		t.Fatalf("failed delete/edit MUST preserve existing member after restart: err=%v st=%+v", err, stOld)
	}
	evsOld, err := ListDynamicBoardEvents(board.ID, 20)
	if err != nil || len(evsOld) != 1 || evsOld[0].Kind != DynamicBoardEventEnter {
		t.Fatalf("failed delete/edit MUST preserve existing enter event after restart: err=%v evs=%+v", err, evsOld)
	}

	// 2. 正常修改规则并重启：读到新规则及等待重建的上一份已确认基线
	if _, err := SaveDynamicBoard(edited); err != nil {
		t.Fatalf("SaveDynamicBoard failed: %v", err)
	}
	ConfigureDynamicBoardsFile(boardsFile)
	stNew, err := GetDynamicBoardState(board.ID)
	if err != nil || len(stNew.Members) != 1 || stNew.SpecHash != computeScreenSpecHash(edited) ||
		stNew.BaselineSpecHash != computeScreenSpecHash(board) {
		t.Fatalf("committed edit must preserve last confirmed members after restart: err=%v st=%+v", err, stNew)
	}

	// 3. 重新种入成员后正常删除并重启：读到完整新版本（配置消失 + 成员与事件全部清零）
	if _, err := SaveDynamicBoard(board); err != nil {
		t.Fatal(err)
	}
	if _, err := runDynamicBoardTickWithDeps(ctx, clk, nil, nil, constUniverse(screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:00:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:00:00"},
		},
	}), nil); err != nil {
		t.Fatal(err)
	}
	if err := DeleteDynamicBoard(board.ID); err != nil {
		t.Fatalf("DeleteDynamicBoard failed: %v", err)
	}
	ConfigureDynamicBoardsFile(boardsFile)
	afterDelBoards, _ := ListDynamicBoards()
	stDel, _ := GetDynamicBoardState(board.ID)
	evsDel, _ := ListDynamicBoardEvents(board.ID, 20)
	if len(afterDelBoards) != 0 || len(stDel.Members) != 0 || len(evsDel) != 0 {
		t.Fatalf("committed delete must remove config+members+events atomically: boards=%d members=%d evs=%d",
			len(afterDelBoards), len(stDel.Members), len(evsDel))
	}
}

// 复审回归 7（P2 旧版双文件一次性升级迁移 + 重启不重复导入）：
// 用旧版 dynamic-boards.json + dynamic-board-state.json 启动：
// 1. 首次启动迁移出原有的 1 名成员、1 条入池事件和定稿日期并写入单文件；
// 2. 再次重启成员/事件仍为 1，不重复导入；
// 3. 改规则或删除板块后即使旧文件仍在磁盘，再次重启也不会把旧成员/旧事件重新导回。
func TestDynamicBoardStore_OneTimeMigrationFromLegacyDualFiles(t *testing.T) {
	dir := t.TempDir()
	boardsFile := filepath.Join(dir, "dynamic-boards.json")
	legacyStateFile := filepath.Join(dir, "dynamic-board-state.json")

	board := normalizeScreenSpec(ScreenSpec{
		ID:    "dyn_legacy_upgrade",
		Name:  "旧版双文件板块",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	})
	specHash := computeScreenSpecHash(board)

	// 写入旧版配置（不含 states / legacyStateMigrated）与旧版独立状态文件
	oldBoardsJSON, err := json.MarshalIndent(map[string]any{
		"version": 1,
		"boards":  []ScreenSpec{board},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardsFile, oldBoardsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	oldStateJSON, err := json.MarshalIndent(legacyDynamicBoardStateDoc{
		Version: 1,
		Boards: map[string]*DynamicBoardState{
			board.ID: {
				BoardID:         board.ID,
				BoardName:       board.Name,
				SpecHash:        specHash,
				LastTargetDate:  "2026-11-23",
				LastDataStatus:  "ok",
				LastSettledDate: "2026-11-23",
				SettledSpecHash: specHash,
				Members: map[string]DynamicBoardMember{
					"sh600519": {Code: "sh600519", Name: "茅台", EnteredAt: "2026-11-23 15:00:00", EnterDate: "2026-11-23", EnterPrice: ptrF(20)},
				},
				RecentEvents: []DynamicBoardEvent{
					{ID: "ev_legacy_1", BoardID: board.ID, BoardName: board.Name, Code: "sh600519", Name: "茅台", Kind: DynamicBoardEventEnter, At: "2026-11-23 15:00:00", TradeDate: "2026-11-23"},
				},
			},
		},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyStateFile, oldStateJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	ConfigureDynamicBoardsFile(boardsFile)
	t.Cleanup(func() { ConfigureDynamicBoardsFile("") })

	// 1. 首次加载：自动一次性迁移原有成员、事件与定稿日期
	st1, err := GetDynamicBoardState(board.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.Members) != 1 || st1.Members["sh600519"].Code != "sh600519" || st1.LastSettledDate != "2026-11-23" {
		t.Fatalf("legacy state must be migrated on startup: %+v", st1)
	}
	evs1, err := ListDynamicBoardEvents(board.ID, 20)
	if err != nil || len(evs1) != 1 || evs1[0].ID != "ev_legacy_1" {
		t.Fatalf("legacy events must be migrated on startup: err=%v evs=%+v", err, evs1)
	}
	if _, err := os.Stat(legacyStateFile); err != nil {
		t.Fatalf("migration must not delete user's legacy file: %v", err)
	}

	// 2. 再次重启（重载文件）：成员和事件保持 1 条，绝不重复导入
	ConfigureDynamicBoardsFile(boardsFile)
	st2, err := GetDynamicBoardState(board.ID)
	if err != nil || len(st2.Members) != 1 || st2.LastSettledDate != "2026-11-23" {
		t.Fatalf("second restart must preserve migrated state cleanly: err=%v st=%+v", err, st2)
	}
	evs2, err := ListDynamicBoardEvents(board.ID, 20)
	if err != nil || len(evs2) != 1 {
		t.Fatalf("second restart must not duplicate migrated events: err=%v evs=%+v", err, evs2)
	}

	// 3. 旧版已定稿但没有基线指纹，同日首轮从盘后包静默重建并保留历史事件。
	const day = "2026-11-23"
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 19, High: 21, Low: 18, Close: 20, PrevClose: 19, Volume: 10000, AmountYuan: 2e5},
		}, nil
	}
	if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
		t.Fatal(err)
	}
	clock := testkit.ResolveClock(testkit.At(day+" 16:00"), testkit.Calendar{})
	report, err := runDynamicBoardTickWithDeps(resolve.WithOffline(t.Context()), clock, nil, nil, nil, nil)
	if err != nil || report.Skipped || len(report.Boards) != 1 || !report.Boards[0].Settled || len(report.Events) != 0 {
		t.Fatalf("legacy state must rebuild silently even if already settled: err=%v report=%+v", err, report)
	}
	stRebuilt, err := GetDynamicBoardState(board.ID)
	if err != nil || stRebuilt.BaselineSpecHash != specHash || stRebuilt.LastAppliedAsOf != day+" 15:00:00" ||
		len(stRebuilt.Members) != 1 || stRebuilt.Members["sz000001"].Code != "sz000001" ||
		!reflect.DeepEqual(stRebuilt.RecentEvents, evs2) {
		t.Fatalf("rebuilt legacy state must contain the settled baseline and original event: err=%v state=%+v", err, stRebuilt)
	}

	// 4. 删除板块后再次重启：即使旧版 dynamic-board-state.json 仍在磁盘，绝不重新导入已删板块状态
	if err := DeleteDynamicBoard(board.ID); err != nil {
		t.Fatal(err)
	}
	ConfigureDynamicBoardsFile(boardsFile)
	st3, _ := GetDynamicBoardState(board.ID)
	evs3, _ := ListDynamicBoardEvents(board.ID, 20)
	if len(st3.Members) != 0 || len(evs3) != 0 || st3.LastSettledDate != "" {
		t.Fatalf("deleted board must never re-import legacy state after restart: st=%+v evs=%+v", st3, evs3)
	}
}

// 复审回归 8（P2 旧版状态文件损坏时不得提前标记已迁移，恢复有效旧文件后重启可正常迁移且之后不再重复导入）：
func TestDynamicBoardStore_CorruptLegacyFileRetriesMigrationAfterRecovery(t *testing.T) {
	dir := t.TempDir()
	boardsFile := filepath.Join(dir, "dynamic-boards.json")
	legacyStateFile := filepath.Join(dir, "dynamic-board-state.json")

	board := normalizeScreenSpec(ScreenSpec{
		ID:    "dyn_legacy_corrupt_retry",
		Name:  "旧文件损坏重试",
		Scope: ScreenScope{Kind: "all"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
	})
	specHash := computeScreenSpecHash(board)

	oldBoardsJSON, err := json.MarshalIndent(map[string]any{
		"version": 1,
		"boards":  []ScreenSpec{board},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(boardsFile, oldBoardsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	// 先写入损坏的旧版状态文件
	if err := os.WriteFile(legacyStateFile, []byte("{corrupt json"), 0o644); err != nil {
		t.Fatal(err)
	}

	ConfigureDynamicBoardsFile(boardsFile)
	t.Cleanup(func() { ConfigureDynamicBoardsFile("") })

	// 1. 首次启动：读取不报错，返回 0 名成员，但绝不把 legacyStateMigrated 写成 true
	st0, err := GetDynamicBoardState(board.ID)
	if err != nil || len(st0.Members) != 0 {
		t.Fatalf("corrupt legacy file should gracefully yield 0 members: err=%v st=%+v", err, st0)
	}
	rawBoards, err := os.ReadFile(boardsFile)
	if err != nil {
		t.Fatal(err)
	}
	var diskDoc dynamicBoardsDoc
	if err := json.Unmarshal(rawBoards, &diskDoc); err != nil {
		t.Fatal(err)
	}
	if diskDoc.LegacyStateMigrated {
		t.Fatalf("corrupt legacy file must NOT mark legacyStateMigrated=true on disk")
	}

	// 2. 恢复有效旧文件后重启：正常导入 1 名成员与 1 条事件，并持久化 legacyStateMigrated=true
	validLegacyJSON, err := json.MarshalIndent(legacyDynamicBoardStateDoc{
		Version: 1,
		Boards: map[string]*DynamicBoardState{
			board.ID: {
				BoardID:         board.ID,
				BoardName:       board.Name,
				SpecHash:        specHash,
				LastTargetDate:  "2026-11-23",
				LastDataStatus:  "ok",
				LastSettledDate: "2026-11-23",
				SettledSpecHash: specHash,
				Members: map[string]DynamicBoardMember{
					"sh600519": {Code: "sh600519", Name: "茅台", EnteredAt: "2026-11-23 15:00:00", EnterDate: "2026-11-23", EnterPrice: ptrF(20)},
				},
				RecentEvents: []DynamicBoardEvent{
					{ID: "ev_recovered_1", BoardID: board.ID, BoardName: board.Name, Code: "sh600519", Name: "茅台", Kind: DynamicBoardEventEnter, At: "2026-11-23 15:00:00", TradeDate: "2026-11-23"},
				},
			},
		},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyStateFile, validLegacyJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	ConfigureDynamicBoardsFile(boardsFile)
	st1, err := GetDynamicBoardState(board.ID)
	if err != nil || len(st1.Members) != 1 || st1.LastSettledDate != "2026-11-23" {
		t.Fatalf("recovered legacy file must migrate 1 member after restart: err=%v st=%+v", err, st1)
	}
	evs1, err := ListDynamicBoardEvents(board.ID, 20)
	if err != nil || len(evs1) != 1 || evs1[0].ID != "ev_recovered_1" {
		t.Fatalf("recovered legacy file must migrate 1 event after restart: err=%v evs=%+v", err, evs1)
	}
	rawBoardsAfter, _ := os.ReadFile(boardsFile)
	var diskDocAfter dynamicBoardsDoc
	_ = json.Unmarshal(rawBoardsAfter, &diskDocAfter)
	if !diskDocAfter.LegacyStateMigrated {
		t.Fatalf("successful migration must persist legacyStateMigrated=true")
	}
}

// 复审回归 9（P1 端到端链路：行情解析 -> 选股取数 -> SQLite -> 清内存重读）：
// 4000 条模拟报价中混入 1 条 11 月 19 日错日个股行：
// 1. 行情解析器判 partial，选股器不得另存为定稿/complete；
// 2. 清内存重读必须重新向解析器/上游拉取，不得复用错日归档；
// 3. 上游修复为全 11 月 20 日盘后行后定稿入 resolve_records，再次清内存且断网可直接复用 SQLite 完整定稿。
func TestScreenerLoader_EndToEndQuotesPartialWrongDayNotArchivedOrReusedOnSQLite(t *testing.T) {
	const day = "2026-11-20"
	resetScreenerMemoryCacheForTest(t)

	conn := testsupport.TempDB(t)
	oldDao := db.Dao
	db.Dao = conn
	t.Cleanup(func() { db.Dao = oldDao })

	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	t.Cleanup(sources.Use(store))
	oldTDXFetch := sources.TDXFetch
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		return nil, errors.New("offline tdx backup in test")
	}
	t.Cleanup(func() { sources.TDXFetch = oldTDXFetch })

	stage := 1
	providerCalls := 0
	mockNames := func(context.Context) ([]market.UniverseSecurity, string, error) {
		list := make([]market.UniverseSecurity, 4000)
		for i := range list {
			list[i] = market.UniverseSecurity{Code: fmt.Sprintf("6%05d", i), Market: "sh"}
		}
		return list, "", nil
	}
	mockFetch := func(_ context.Context, list []market.UniverseSecurity, source string) (market.MarketQuotes, error) {
		if source != market.QuotesSourceTencent {
			return market.MarketQuotes{}, errors.New("unused backup")
		}
		if stage == 3 {
			return market.MarketQuotes{}, errors.New("offline after finalize")
		}
		providerCalls++
		rows := make([]market.MarketSnapshotRow, len(list))
		for i, s := range list {
			asOf := day + " 15:00:00"
			if stage == 1 && i == 1 {
				asOf = "2026-11-19 15:00:00" // 混入 1 条错日个股报价
			}
			rows[i] = market.MarketSnapshotRow{
				Code: s.Market + s.Code, Name: "股" + s.Code,
				Open: ptrF(19.6), High: ptrF(20.4), Low: ptrF(19.4),
				Price: ptrF(20.0), PE: ptrF(15.0), PreClose: ptrF(19.5), ChangePct: ptrF(2.56),
				Volume: ptrF(1000), Turnover: ptrF(5.0), FloatMV: ptrF(2e10), TotalMV: ptrF(2.5e10),
				Board: "主板", AsOf: asOf,
			}
		}
		return market.MarketQuotes{AsOf: day + " 15:00:00", Universe: len(list), Rows: rows}, nil
	}

	clk := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	r := quotes.NewResolver(clk, store, mockNames, mockFetch)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(r))

	deps := screenerUniverseDeps{
		screenSnapshot: defaultScreenerUniverseDeps().screenSnapshot,
		loadPool: func(_ context.Context, _ string, _ bool, _ bool) PoolSnapshot {
			return PoolSnapshot{Date: "20261120", Status: "ok"}
		},
	}

	// 1. 首轮含 1 条 11-19 错日行：解析器判 partial，选股器不得标记 finalized，也不得写入影子定稿表
	u1 := loadScreenerUniverseWithDeps(context.Background(), clk, false, deps)
	if u1.finalized {
		t.Fatalf("round 1 with wrong-day row must NOT be finalized")
	}
	if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: quotes.DatasetID, Date: day}); ok && rec.Finalized {
		t.Fatalf("resolve store must NOT finalize wrong-day quotes: %+v", rec)
	}
	if conn.Migrator().HasTable("market_daily_meta") {
		t.Fatalf("screener must NOT create shadow market_daily_meta table")
	}

	// 2. 清空内存缓存并让上游修复全部 4000 条为 11-20 15:00:00 -> 必须重新拉取并完成定稿
	stage = 2
	callsBefore := providerCalls
	resetScreenerMemoryCacheForTest(t)
	r.ResetMemo()
	u2 := loadScreenerUniverseWithDeps(context.Background(), clk, false, deps)
	if providerCalls <= callsBefore {
		t.Fatalf("after clearing memory cache, screener must refetch instead of reusing partial archive: calls=%d", providerCalls)
	}
	if !u2.finalized || len(u2.rows) != 4000 || u2.rows[1].AsOf != day+" 15:00:00" {
		t.Fatalf("round 2 must finalize clean 4000 rows: finalized=%v len=%d row1.AsOf=%s", u2.finalized, len(u2.rows), u2.rows[1].AsOf)
	}
	if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: quotes.DatasetID, Date: day}); !ok || !rec.Finalized {
		t.Fatalf("round 2 must persist finalized record in resolve store: ok=%v rec=%+v", ok, rec)
	}

	// 3. 再次清内存 + 模拟重启新建解析器 + 断网：直接从 SQLite resolve_records 复用干净定稿，0 次上游调用
	stage = 3
	callsBeforeRestart := providerCalls
	resetScreenerMemoryCacheForTest(t)
	rRestart := quotes.NewResolver(clk, store, mockNames, mockFetch)
	rRestart.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(rRestart))
	u3 := loadScreenerUniverseWithDeps(context.Background(), clk, false, deps)
	if providerCalls != callsBeforeRestart || !u3.finalized || len(u3.rows) != 4000 || u3.rows[1].AsOf != day+" 15:00:00" {
		t.Fatalf("restarted screener must reuse clean SQLite finalized quotes without upstream call: calls=%d->%d finalized=%v len=%d",
			callsBeforeRestart, providerCalls, u3.finalized, len(u3.rows))
	}
}

// 复审回归 10（RunStockScreener 离线 ctx 透传）：
// 空缓存下经 RunStockScreener 传入 resolve.WithOffline(ctx)，无论普通读取还是 ForceRefresh=true，
// ctx 都必须完整透传到 quotes.Get / quotes.Refresh / universe.Get，日历、证券名单与行情上游调用均为 0 次并返回空结果。
func TestRunStockScreener_OfflineContextNeverCallsUniverseOrQuotesUpstream(t *testing.T) {
	const day = "2026-11-20"
	resetScreenerMemoryCacheForTest(t)

	oldLookup := market.TradingDayLookup
	calendarCalls := 0
	market.TradingDayLookup = func(time.Time) (bool, string, error) {
		calendarCalls++
		return true, "", nil
	}
	t.Cleanup(func() { market.TradingDayLookup = oldLookup })

	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	fixed := testkit.At(day + " 10:30")
	prodClock := resolve.Clock{
		Now:      fixed.Now,
		Calendar: resolve.MarketCalendar{},
		Location: market.TradingLocation,
	}

	universeCalls := 0
	uRes := universe.NewResolver(prodClock, store, func(context.Context, string) ([]market.UniverseSecurity, error) {
		universeCalls++
		return []market.UniverseSecurity{{Code: "600519", Market: "sh"}}, nil
	})
	uRes.Breaker = resolve.NewBreaker()
	t.Cleanup(universe.Use(uRes))

	quotesCalls := 0
	qRes := quotes.NewResolver(prodClock, store, universe.Get, func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error) {
		quotesCalls++
		return market.MarketQuotes{
			AsOf:     day + " 10:30:00",
			Universe: 1,
			Rows: []market.MarketSnapshotRow{
				{Code: "sh600519", Name: "茅台", Price: ptrF(1500), ChangePct: ptrF(1.0), AsOf: day + " 10:30:00"},
			},
		}, nil
	})
	qRes.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(qRes))

	offCtx := resolve.WithOffline(context.Background())
	for _, tc := range []struct {
		name         string
		forceRefresh bool
	}{
		{name: "普通读取", forceRefresh: false},
		{name: "主动强刷", forceRefresh: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetScreenerMemoryCacheForTest(t)
			res := RunStockScreener(offCtx, ScreenSpec{
				ID:           "offline_probe",
				Name:         "离线空库测试",
				Scope:        ScreenScope{Kind: "all"},
				ForceRefresh: tc.forceRefresh,
				Rules:        []ScreenRule{{ID: "r1", Field: "price", Op: ">", Value: 0, Enabled: true}},
			})
			if calendarCalls != 0 || universeCalls != 0 || quotesCalls != 0 {
				t.Fatalf("%s offline RunStockScreener must not call upstream: calendar=%d universe=%d quotes=%d",
					tc.name, calendarCalls, universeCalls, quotesCalls)
			}
			if len(res.Rows) != 0 || res.MatchedCount != 0 {
				t.Fatalf("%s offline empty store must return empty rows, got rows=%d matched=%d",
					tc.name, len(res.Rows), res.MatchedCount)
			}
		})
	}
}

// 回归验证：动态板块采用 board 范围时，若板块成分拉取因分页失败而残缺，调度器必须把未列出标的按 EvalUnknown 处理：
// 1. 已有在池成员绝不因残缺名单被误踢出池；
// 2. 盘后定稿时段不得把残缺名单的结果标为当日已定稿；
// 3. 待板块成分恢复完整且确已移出该板块后，才触发正常出池。
func TestDynamicBoardScheduler_IncompleteBoardScopePreservesExistingMembers(t *testing.T) {
	resetScreenerMemoryCacheForTest(t)
	board := ScreenSpec{
		ID:    "dyn_board_scope_guard",
		Name:  "半导体残缺名单保护测试",
		Scope: ScreenScope{Kind: "board", Value: "BK9991"},
		Mode:  "live",
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 10, Enabled: true}},
	}
	setupIsolatedBoardsFile(t, board)

	oldBoardMembers := screenerBoardMembers
	t.Cleanup(func() {
		screenerBoardMembers = oldBoardMembers
		bkScopeCacheMu.Lock()
		delete(bkScopeCache, "BK9991")
		bkScopeCacheMu.Unlock()
	})

	clearBKScopeCache := func() {
		bkScopeCacheMu.Lock()
		delete(bkScopeCache, "BK9991")
		bkScopeCacheMu.Unlock()
	}

	rosterStage := 1
	screenerBoardMembers = func(code string) market.BKConstituentsFetch {
		switch rosterStage {
		case 1:
			// 完整名单：茅台 + 平安
			return market.BKConstituentsFetch{
				Code:  code,
				Total: 2,
				State: market.BKConstituentsOK,
				Rows: []market.BKConstituentStock{
					{Code: "sh600519", Name: "茅台"},
					{Code: "sz000001", Name: "平安"},
				},
			}
		case 2:
			// 分页失败导致名单残缺（仅取到 1/2，缺少平安）
			return market.BKConstituentsFetch{
				Code:        code,
				Total:       2,
				FailedPages: []int{2},
				State:       market.BKConstituentsPartial,
				Rows: []market.BKConstituentStock{
					{Code: "sh600519", Name: "茅台"},
				},
			}
		default:
			// 名单恢复完整，仅剩茅台（平安确已不在板块中）
			return market.BKConstituentsFetch{
				Code:  code,
				Total: 1,
				State: market.BKConstituentsOK,
				Rows: []market.BKConstituentStock{
					{Code: "sh600519", Name: "茅台"},
				},
			}
		}
	}

	u := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:30:00",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 10:30:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(15), PreClose: ptrF(14.5), Board: "主板", AsOf: "2026-11-23 10:30:00"},
		},
	}
	ctx := resolve.WithOffline(context.Background())
	clkLive := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})

	// 第 1 轮：完整名单，两股均入池
	clearBKScopeCache()
	rep1, err := runDynamicBoardTickWithDeps(ctx, clkLive, nil, filterByBoardIDs(board.ID), constUniverse(u), nil)
	if err != nil || len(rep1.Boards) != 1 || rep1.Boards[0].ConfirmedCount != 2 || rep1.Boards[0].DataStatus != contract.StatusOK {
		t.Fatalf("round 1 complete roster failed: err=%v rep=%+v", err, rep1)
	}

	// 第 2 轮：板块成分分页失败（仅返回茅台），平安绝不能被误踢出池，状态须为 partial
	rosterStage = 2
	clearBKScopeCache()
	rep2, err := runDynamicBoardTickWithDeps(ctx, clkLive, nil, filterByBoardIDs(board.ID), constUniverse(u), nil)
	if err != nil || len(rep2.Boards) != 1 {
		t.Fatalf("round 2 partial roster failed: err=%v rep=%+v", err, rep2)
	}
	if rep2.Boards[0].ConfirmedCount != 2 || rep2.Boards[0].ExitCount != 0 || rep2.Boards[0].DataStatus != contract.StatusPartial {
		t.Fatalf("incomplete board roster must preserve existing members and report partial, got %+v", rep2.Boards[0])
	}
	st2, _ := GetDynamicBoardState(board.ID)
	if _, ok := st2.Members["sz000001"]; !ok {
		t.Fatalf("sz000001 must NOT be evicted when board roster is incomplete: %+v", st2.Members)
	}

	// 第 2.5 轮（盘后定稿时段且盘后包到齐，但板块名单仍残缺）：同样保住成员，且不得标为已定稿
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	oldTDX := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldTDX })
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19.5, High: 20.5, Low: 19.5, Close: 20, PrevClose: 19.5, Volume: 10000, AmountYuan: 2e5},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 14.5, High: 15.5, Low: 14.5, Close: 15, PrevClose: 14.5, Volume: 10000, AmountYuan: 1.5e5},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	clkClosed := testkit.ResolveClock(testkit.At("2026-11-23 16:40"), testkit.Calendar{})
	uClosed := u
	uClosed.asOf = "2026-11-23 15:00:00"
	uClosed.rows = []ScreenerRow{
		{Code: "sh600519", Name: "茅台", Price: ptrF(20), PreClose: ptrF(19.5), Board: "主板", AsOf: "2026-11-23 15:00:00"},
		{Code: "sz000001", Name: "平安", Price: ptrF(15), PreClose: ptrF(14.5), Board: "主板", AsOf: "2026-11-23 15:00:00"},
	}
	clearBKScopeCache()
	repSettledPartial, err := runDynamicBoardTickWithDeps(ctx, clkClosed, nil, filterByBoardIDs(board.ID), constUniverse(uClosed), nil)
	if err != nil || len(repSettledPartial.Boards) != 1 || repSettledPartial.Boards[0].ConfirmedCount != 2 || repSettledPartial.Boards[0].ExitCount != 0 {
		t.Fatalf("settled tick with incomplete board roster must preserve members: err=%v rep=%+v", err, repSettledPartial)
	}
	stSettledPartial, _ := GetDynamicBoardState(board.ID)
	if stSettledPartial.LastSettledDate == "2026-11-23" {
		t.Fatalf("settled tick with incomplete board roster must NOT mark LastSettledDate finalized: %+v", stSettledPartial)
	}

	// 第 3 轮：板块名单恢复完整（确仅剩茅台），平安正常出池且完成定稿
	rosterStage = 3
	clearBKScopeCache()
	rep3, err := runDynamicBoardTickWithDeps(ctx, clkClosed, nil, filterByBoardIDs(board.ID), constUniverse(uClosed), nil)
	if err != nil || len(rep3.Boards) != 1 || rep3.Boards[0].ConfirmedCount != 1 || rep3.Boards[0].ExitCount != 1 || rep3.Boards[0].DataStatus != contract.StatusOK {
		t.Fatalf("round 3 recovered complete roster must exit sz000001 cleanly: err=%v rep=%+v", err, rep3)
	}
	st3, _ := GetDynamicBoardState(board.ID)
	if _, stillIn := st3.Members["sz000001"]; stillIn || st3.LastSettledDate != "2026-11-23" {
		t.Fatalf("expected sz000001 exited and settled on 2026-11-23, got %+v", st3)
	}
	if rep3.At != "2026-11-23 16:40:00" {
		t.Fatalf("scheduler tick timestamp must use standard YYYY-MM-DD HH:MM:SS format, got %q", rep3.At)
	}
	if m, ok := st3.Members["sh600519"]; !ok || len(m.EnteredAt) != 19 || m.EnteredAt[:10] != "2026-11-23" {
		t.Fatalf("member EnteredAt must use YYYY-MM-DD HH:MM:SS format, got %+v", m)
	}
}

func TestDynamicBoardTick_LiveUsesWithFreshToCatchRealTimeHit(t *testing.T) {
	const day = "2026-11-23"
	spec := ScreenSpec{
		ID:   "dyn_live_fresh",
		Name: "盘中实时突破",
		Mode: "live",
		Scope: ScreenScope{
			Kind: "all",
		},
		Rules: []ScreenRule{
			{ID: "price_break", Field: "price", Op: ">=", Value: 12.0, Enabled: true},
		},
	}
	setupIsolatedBoardsFile(t, spec)

	clk := testkit.At(day + " 09:35")
	resolveClock := testkit.ResolveClock(clk, testkit.Calendar{})
	stage := 1
	quoteSrc := &testkit.Provider[market.MarketQuotes]{
		ID: "mock-quotes",
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			if stage == 1 {
				return market.MarketQuotes{
					Provider: "mock-quotes",
					AsOf:     day + " 09:35:00",
					Universe: 1,
					Rows: []market.MarketSnapshotRow{
						{Code: "sh600519", Name: "贵州茅台", Price: ptrF(10.0), PreClose: ptrF(9.8), ChangePct: ptrF(2.04), Open: ptrF(9.9), High: ptrF(10.1), Low: ptrF(9.8), Volume: ptrF(1000), Amount: ptrF(1e6), Turnover: ptrF(1.0), FloatMV: ptrF(1e10), TotalMV: ptrF(1e10), AsOf: day + " 09:35:00"},
					},
				}, resolve.Meta{Provider: "mock-quotes", AsOf: day + " 09:35:00", FetchedAt: day + " 09:35:00"}, nil
			}
			// Simulate live partial (e.g. 5584/5585 quotes with one pre-IPO warning) after price breaks out to 12.5.
			return market.MarketQuotes{
				Provider: "mock-quotes",
				AsOf:     day + " 09:36:30",
				Universe: 2,
				Warning:  "1 只未取得有效报价：bj920113",
				Rows: []market.MarketSnapshotRow{
					{Code: "sh600519", Name: "贵州茅台", Price: ptrF(12.5), PreClose: ptrF(11.5), ChangePct: ptrF(8.70), Open: ptrF(11.6), High: ptrF(12.5), Low: ptrF(11.5), Volume: ptrF(2000), Amount: ptrF(2.5e6), Turnover: ptrF(2.0), FloatMV: ptrF(1e10), TotalMV: ptrF(1e10), AsOf: day + " 09:36:30"},
				},
			}, resolve.Meta{Provider: "mock-quotes", AsOf: day + " 09:36:30", FetchedAt: day + " 09:36:30"}, nil
		},
	}
	qr := resolve.New(quotes.Spec(), resolveClock, resolve.NewMemStore(), 0, quoteSrc)
	qr.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(qr))

	poolSpec := pools.Spec()
	poolSpec.Validate = func(resolve.Request, market.PoolSnapshot) resolve.Verdict {
		return resolve.Verdict{Usable: true, Complete: true}
	}
	poolSrc := &testkit.Provider[market.PoolSnapshot]{
		ID: "mock-pools",
		Reply: func(resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
			return market.PoolSnapshot{Date: "20261123"}, resolve.Meta{Provider: "mock-pools", FetchedAt: day + " 09:36:30"}, nil
		},
	}
	pr := resolve.New(poolSpec, resolveClock, resolve.NewMemStore(), 0, poolSrc)
	pr.Breaker = resolve.NewBreaker()
	t.Cleanup(pools.Use(pr))

	// Seed 09:35:00 OK memo (price=10.0, does NOT hit price >= 12).
	if q, _ := quotes.Get(t.Context()); q.AsOf != day+" 09:35:00" {
		t.Fatalf("seed quotes failed: %+v", q)
	}

	// 90 seconds later (> 25s LiveTTL): stock breaks out to 12.5.
	stage = 2
	clk.Advance(90 * time.Second)
	deps := defaultScreenerUniverseDeps()
	deps.prefetchPools = nil
	report, err := runDynamicBoardTickWithSnapshotFields(t.Context(), resolveClock, nil, filterByBoardIDs(spec.ID),
		func(c context.Context, forceRefresh bool, fields []string) screenerUniverse {
			return loadScreenerUniverseWithDepsAndFields(c, resolveClock, forceRefresh, deps, fields)
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Boards) != 1 || report.Boards[0].ConfirmedCount != 1 || !report.Boards[0].Applied {
		t.Fatalf("live tick must wait for WithFresh quotes and hit newly triggered sh600519, got report=%+v", report)
	}
	if len(report.Summaries) != 1 || report.Summaries[0].AsOf != day+" 09:36:30" {
		t.Fatalf("live tick summary must carry fresh 09:36:30 AsOf, got %+v", report.Summaries)
	}
	st, err := GetDynamicBoardState(spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := st.Members["sh600519"]
	if !ok || m.LastPrice == nil || *m.LastPrice != 12.5 {
		t.Fatalf("expected sh600519 member at fresh price 12.5, got %+v", st.Members)
	}
}
