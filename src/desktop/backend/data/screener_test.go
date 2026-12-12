package data

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"

	"gorm.io/gorm"
)

func ptrF(v float64) *float64 { return &v }
func ptrI(v int) *int         { return &v }

func TestScreenerSnapshotQuoteDerivation(t *testing.T) {
	rows, _ := buildScreenerRowsFromSnapshot([]MarketSnapshotRow{
		{Code: "600519.SH", Price: ptrF(10.5), PreClose: ptrF(10), ChangePct: ptrF(99), Amplitude: ptrF(2)},
		{Code: "000001.SZ", Price: ptrF(10), PreClose: ptrF(10), Open: ptrF(10), Amplitude: ptrF(2), Suspended: true},
	})
	if len(rows) != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	active, suspended := rows[0], rows[1]
	if active.Code != "sh600519" || active.ChangeAmount == nil || *active.ChangeAmount != .5 ||
		active.ChangePct == nil || *active.ChangePct != 5 || active.OpenPct != nil ||
		active.Amplitude == nil || *active.Amplitude != 2 {
		t.Fatalf("active row=%+v", active)
	}
	if suspended.ChangeAmount != nil || suspended.ChangePct != nil || suspended.OpenPct != nil || suspended.Amplitude != nil {
		t.Fatalf("suspended row=%+v", suspended)
	}
}

func TestScreenerPoolFallbackKeepsChangePctWhenQuoteMissing(t *testing.T) {
	u := &screenerUniverse{tradeDate: "2026-11-25"}
	byCode := map[string]int{}
	mergePoolIntoUniverse(u, byCode, PoolSnapshot{
		Date: "2026-11-25",
		ZT: []PoolStock{{
			Code: "600519", Name: "贵州茅台", Price: ptrF(110), ChangePct: ptrF(10.0),
		}},
		// Same stock appears in YZT without ChangePct: merging later pools must not wipe ZT's ChangePct.
		YZT: []PoolStock{{
			Code: "600519", Name: "贵州茅台", Price: ptrF(110),
		}},
	})
	if len(u.rows) != 1 {
		t.Fatalf("rows=%+v", u.rows)
	}
	r := u.rows[0]
	if r.ChangePct == nil || *r.ChangePct != 10.0 || r.OpenPct != nil || r.ChangeAmount != nil {
		t.Fatalf("pool-only row must keep ChangePct across multi-pool merge and leave missing quote fields nil: %+v", r)
	}
}

func TestRunStockScreenerUsesDatedQuotesInsteadOfLegacyRows(t *testing.T) {
	t.Setenv("FUYAO_API_KEY", "")
	const date = "2026-10-30"
	const asOf = date + " 15:00:00"
	const fetchedAt = date + " 17:05:00"
	const provider = "通达信盘后包 + 股本档案"
	conn := testsupport.TempDB(t)
	oldDB := db.Dao
	db.Dao = conn
	t.Cleanup(func() { db.Dao = oldDB })
	oldCalendar := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday, "test calendar", nil
	}
	market.ClearCalendarFailure()
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	for _, stmt := range []string{
		"CREATE TABLE market_daily_meta (trade_date TEXT PRIMARY KEY, provider TEXT, as_of TEXT, fetched_at TEXT, row_count INTEGER, turnover_count INTEGER, mv_count INTEGER, finalized BOOLEAN, quality TEXT, updated_at DATETIME)",
		"CREATE TABLE market_daily_bars (trade_date TEXT, code TEXT, name TEXT, turnover REAL, float_mv REAL, total_mv REAL, PRIMARY KEY(trade_date, code))",
		"INSERT INTO market_daily_meta VALUES ('2026-11-19','legacy','2026-11-19 15:00:00','2026-11-19 17:00:00',4000,4000,4000,1,'complete',NULL)",
		"INSERT INTO market_daily_bars VALUES ('2026-11-19','sz001330','旧冲突数据',0.1,10,20)",
	} {
		if err := conn.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	clock := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})
	src := &testkit.Provider[market.MarketQuotes]{
		ID: "simulated-offline",
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			return market.MarketQuotes{}, resolve.Meta{}, errors.New("current source offline")
		},
	}
	put := func(d, status string, finalized, screeningFields bool, name string) {
		t.Helper()
		q := market.MarketQuotes{AsOf: d + " 15:00:00", Provider: provider, Universe: 1, Rows: []market.MarketSnapshotRow{{
			Code: "sz001330", Name: name, ChangePct: ptrF(2.0),
		}}}
		if screeningFields {
			row := &q.Rows[0]
			row.Turnover, row.FloatMV, row.TotalMV = ptrF(4.25), ptrF(75e8), ptrF(120e8)
		}
		payload, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(t.Context(), resolve.Record{
			Key: resolve.Key{Dataset: quotes.DatasetID, Date: d}, Status: status, Finalized: finalized, Basis: quotes.Basis,
			Provider: quotes.SourceTDX, Payload: payload, AsOf: q.AsOf, FetchedAt: fetchedAt,
		}); err != nil {
			t.Fatal(err)
		}
	}
	put(date, contract.StatusOK, true, true, "原始在线日截面")
	put("2026-11-18", contract.StatusOK, true, false, "已定稿但没有筛选字段")
	put("2026-11-20", contract.StatusPartial, false, true, "较新但盘后不完整")
	t.Cleanup(sources.Use(resolve.ReadOnly(store)))
	quoteResolver := resolve.New(quotes.Spec(), clock, resolve.ReadOnly(store), 0, src)
	quoteResolver.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(quoteResolver))
	t.Cleanup(pools.Use(resolve.New(pools.Spec(), clock, nil, 0)))
	result := RunStockScreener(t.Context(), ScreenSpec{
		Name: "换手和市值筛选", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "turn", Field: "turnover", Op: ">=", Value: 4, Enabled: true},
			{ID: "float", Field: "float_mv", Op: "<=", Value: 80e8, Enabled: true},
			{ID: "total", Field: "total_mv", Op: ">=", Value: 100e8, Enabled: true},
		},
	})
	if !result.Stale || result.AsOf != asOf || result.FetchedAt != fetchedAt || result.Provider != "收盘定稿 · "+provider ||
		result.MatchedCount != 1 || len(result.Rows) != 1 || result.Rows[0].Name != "原始在线日截面" {
		t.Fatalf("screener read the wrong dataset or lost filtering fields: %+v", result)
	}
	if src.Calls() != 1 {
		t.Fatalf("only the first live attempt should reach the source, got %d", src.Calls())
	}
	var name string
	if err := conn.Raw("SELECT name FROM market_daily_bars WHERE code='sz001330'").Scan(&name).Error; err != nil || name != "旧冲突数据" {
		t.Fatalf("legacy table was altered: name=%q err=%v", name, err)
	}
}

func TestRunStockScreenerKeepsCurrentPartialCloseForL2(t *testing.T) {
	const day, prior = "2026-12-02", "2026-12-01"
	for _, upstreamFails := range []bool{true, false} {
		name := "fresh_partial_only_one_fetch"
		if upstreamFails {
			name = "timeout_keeps_today_stale"
		}
		t.Run(name, func(t *testing.T) {
			conn := testsupport.TempDB(t)
			store := resolve.NewGormStore(func() *gorm.DB { return conn })
			makeQuotes := func(date string) market.MarketQuotes {
				q := market.MarketQuotes{AsOf: date + " 15:00:00", Provider: quotes.SourceTencent, Universe: 5}
				for _, code := range []string{"sh600000", "sh600001", "sz000001", "sz000002", "bj920001"} {
					q.Rows = append(q.Rows, market.MarketSnapshotRow{
						Code: code, Name: code, AsOf: q.AsOf, Price: ptrF(10), PreClose: ptrF(9), ChangePct: ptrF(11.11),
						Open: ptrF(9), High: ptrF(10), Low: ptrF(9), Volume: ptrF(1000), PE: ptrF(12),
						Turnover: ptrF(3), FloatMV: ptrF(50e8), TotalMV: ptrF(80e8),
					})
				}
				if date == day {
					q.Rows[4].Turnover = nil
				}
				return q
			}
			for _, date := range []string{prior, day} {
				q := makeQuotes(date)
				payload, err := json.Marshal(q)
				if err != nil {
					t.Fatal(err)
				}
				status := contract.StatusOK
				if date == day {
					status = contract.StatusPartial
				}
				if err := store.Put(t.Context(), resolve.Record{
					Key: resolve.Key{Dataset: quotes.DatasetID, Date: date}, Basis: quotes.Basis,
					Status: status, Finalized: date == prior, Payload: payload, Provider: q.Provider,
					AsOf: q.AsOf, FetchedAt: date + " 16:00:00",
				}); err != nil {
					t.Fatal(err)
				}
			}
			// 使用真实 SQLite resolve_records；不写 TDX 包，不启动后台补数。
			t.Cleanup(sources.Use(resolve.ReadOnly(store)))
			clock := testkit.ResolveClock(testkit.At(day+" 16:34"), testkit.Calendar{})
			p := &testkit.Provider[market.MarketQuotes]{ID: quotes.SourceTencent,
				Reply: func(req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
					if upstreamFails {
						return market.MarketQuotes{}, resolve.Meta{}, context.DeadlineExceeded
					}
					q := makeQuotes(req.Key.Date)
					return q, resolve.Meta{AsOf: q.AsOf, FetchedAt: day + " 16:34:00"}, nil
				},
			}
			r := resolve.New(quotes.Spec(), clock, resolve.ReadOnly(store), 0, p)
			r.Breaker = resolve.NewBreaker()
			t.Cleanup(quotes.Use(r))
			t.Cleanup(pools.Use(resolve.New(pools.Spec(), clock, nil, 0)))
			spec := ScreenSpec{Name: "箱体突破或共振", Scope: ScreenScope{Kind: "all"},
				RuleGroups: []ScreenRuleGroup{{ID: "signals", Logic: "or", Enabled: true, Rules: []ScreenRule{
					{ID: "breakout", Field: "boxz_breakout", Op: "==", Value: true, Enabled: true},
					{ID: "resonance", Field: "boxz_resonance", Op: "==", Value: true, Enabled: true},
					{ID: "bottom", Field: "td_bottom_confirm", Op: "==", Value: true, Enabled: true},
				}}},
			}
			plan, err := compileScreen(spec)
			if err != nil || len(plan.appendSnapshotFields(nil)) != 0 {
				t.Fatalf("fixture must be a pure L2 strategy: plan=%+v err=%v", plan, err)
			}
			result := RunStockScreener(screener.WithScanClock(t.Context(), clock), spec)
			if result.QuoteDate != day || result.TargetDate != day || result.Stale != upstreamFails || result.AsOf != day+" 15:00:00" {
				t.Errorf("today's usable partial close must survive: %+v", result)
			}
			if p.Calls() != 1 {
				t.Errorf("pure L2 strategy must not trigger a second refresh for missing turnover: calls=%d", p.Calls())
			}
		})
	}
}

func TestScreenPlanAppendsAllRequiredSnapshotFields(t *testing.T) {
	for _, field := range []string{"turnover", "float_mv", "total_mv", "pe_ttm", "pe_static", "pb", "dividend_yield", "main_net", "list_date", "fish_xyshsl", "fish_level", "fish_big_fish"} {
		t.Run(field, func(t *testing.T) {
			want := field
			if strings.HasPrefix(field, "fish_") {
				want = "turnover"
			}
			plan := compiledScreen{fields: []string{field, field, "boxz_breakout", "price"}}
			if got := plan.appendSnapshotFields([]string{"float_mv"}); !slices.Equal(got, slices.Compact([]string{"float_mv", want})) {
				t.Fatalf("required field was lost or duplicated: field=%s got=%v", field, got)
			}
		})
	}
}

func TestRunStockScreenerKeepsPoolRowsWhenQuotesAreUnavailable(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-24 17:00"), testkit.Calendar{})
	ctx := screener.WithScanClock(t.Context(), clock)
	t.Cleanup(sources.Use(nil))
	t.Cleanup(quotes.Use(resolve.New(quotes.Spec(), clock, nil, 0)))
	spec := pools.Spec()
	spec.Validate = func(resolve.Request, market.PoolSnapshot) resolve.Verdict {
		return resolve.Verdict{Usable: true, Complete: true}
	}
	poolSrc := &testkit.Provider[market.PoolSnapshot]{
		ID: "四池测试源",
		Reply: func(req resolve.Request) (market.PoolSnapshot, resolve.Meta, error) {
			return market.PoolSnapshot{Date: req.Key.Date, ZT: []market.PoolStock{{
				Code: "sz001330", Name: "四池样本", Price: ptrF(12.3),
			}}}, resolve.Meta{FetchedAt: req.Key.Date + " 16:04:05"}, nil
		},
	}
	t.Cleanup(pools.Use(resolve.New(spec, clock, nil, 0, poolSrc)))
	result := RunStockScreener(ctx, ScreenSpec{Scope: ScreenScope{Kind: "pool", Value: "zt"}})
	if result.Error == "" || result.AsOf == "" || result.FetchedAt != result.AsOf+" 16:04:05" || result.Provider != poolSrc.ID ||
		len(result.Rows) != 1 || !result.Rows[0].InZT || result.Rows[0].Code != "sz001330" || result.Rows[0].TotalMV != nil {
		t.Fatalf("pool-only screening fallback lost provenance or supplied unavailable fields: %+v", result)
	}
}

func TestScreenerBoardScopeDoesNotCacheIncompleteRoster(t *testing.T) {
	const board = "BK9907"
	previous := screenerBoardMembers
	t.Cleanup(func() {
		screenerBoardMembers = previous
		bkScopeCacheMu.Lock()
		delete(bkScopeCache, board)
		bkScopeCacheMu.Unlock()
	})
	calls := 0
	screenerBoardMembers = func(string) BKConstituentsFetch {
		calls++
		rows := []market.BKConstituentStock{{Code: "600000"}}
		if calls == 1 {
			return BKConstituentsFetch{Total: 2, Rows: rows, FailedPages: []int{2}, State: market.BKConstituentsPartial}
		}
		return BKConstituentsFetch{Total: 2, Rows: append(rows, market.BKConstituentStock{Code: "000001"}), State: market.BKConstituentsOK}
	}
	scope := ScreenScope{Kind: "board", Value: board}
	first, warning := buildScopeFilter(t.Context(), scope)
	if len(first) != 1 || warning == "" {
		t.Fatalf("部分名单需要保留已取行并标明范围不足: %v %q", first, warning)
	}
	second, warning := buildScopeFilter(t.Context(), scope)
	if len(second) != 2 || warning != "" || calls != 2 {
		t.Fatalf("部分名单不应阻止下一次取全: %v %q calls=%d", second, warning, calls)
	}
	if third, warning := buildScopeFilter(t.Context(), scope); len(third) != 2 || warning != "" || calls != 2 {
		t.Fatalf("完整名单应复用缓存: %v %q calls=%d", third, warning, calls)
	}
}

func TestScreenerEngine_RulesToggleHitReasonsAndHistograms(t *testing.T) {
	u := screenerUniverse{
		asOf:     "2026-11-20",
		provider: "测试快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Price: ptrF(1680), ChangePct: ptrF(2.5), Turnover: ptrF(1.2), Amount: ptrF(50e8), FloatMV: ptrF(20000e8), Board: "主板"},
			{Code: "sz300750", Name: "宁德时代", Price: ptrF(240), ChangePct: ptrF(6.2), Turnover: ptrF(6.8), Amount: ptrF(80e8), FloatMV: ptrF(10000e8), Board: "创业板"},
			{Code: "sz002001", Name: "首板测试", Price: ptrF(15.5), ChangePct: ptrF(10.0), Turnover: ptrF(9.5), Amount: ptrF(6e8), FloatMV: ptrF(50e8), Board: "主板", InZT: true, BoardCount: ptrI(1), Reason: "算力+AI"},
			{Code: "sh600001", Name: "ST风险", Price: ptrF(3.2), ChangePct: ptrF(5.0), Turnover: ptrF(7.2), Amount: ptrF(4e8), FloatMV: ptrF(20e8), Board: "主板", IsST: true},
		},
	}

	spec := ScreenSpec{
		Name:      "活跃非ST",
		Scope:     ScreenScope{Kind: "all"},
		ExcludeST: true,
		Rules: []ScreenRule{
			{ID: "r1", Field: "change_pct", Op: ">=", Value: 3, Enabled: true},
			{ID: "r2", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
			{ID: "r3", Field: "float_mv", Op: "<=", Value: 100e8, Enabled: false}, // 暂时关闭，不应生效
		},
		SortBy:  "change_pct",
		SortDir: "desc",
	}

	res := evaluateScreenOnUniverse(spec, u, nil, true)
	if res.UniverseCount != 4 || res.ScopeCount != 3 || res.MatchedCount != 2 {
		t.Fatalf("unexpected counts: universe=%d scope=%d matched=%d", res.UniverseCount, res.ScopeCount, res.MatchedCount)
	}
	if res.Rows[0].Code != "sz002001" || res.Rows[1].Code != "sz300750" {
		t.Fatalf("unexpected sort order: %+v", res.Rows)
	}
	if len(res.Rows[0].HitReasons) != 2 {
		t.Fatalf("expected 2 hit reasons, got %+v", res.Rows[0].HitReasons)
	}
	if res.Summary.AvgChangePct == nil || *res.Summary.AvgChangePct != 8.1 {
		t.Fatalf("expected avgChangePct=8.1, got %v", res.Summary.AvgChangePct)
	}
	if res.Summary.LimitUpCount != 1 {
		t.Fatalf("expected limitUpCount=1, got %d", res.Summary.LimitUpCount)
	}
	if len(res.Histograms) == 0 {
		t.Fatalf("expected histograms populated")
	}

	// 开启第三条市值条件后只剩 sz002001
	spec.Rules[2].Enabled = true
	res2 := evaluateScreenOnUniverse(spec, u, nil, false)
	if res2.MatchedCount != 1 || res2.Rows[0].Code != "sz002001" {
		t.Fatalf("expected only sz002001 after enabling float_mv rule, got %+v", res2.Rows)
	}
}

func TestDynamicBoardsStore_PersistenceAndCRUD(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "dynamic-boards.json")
	ConfigureDynamicBoardsFile(tmp)
	t.Cleanup(func() { ConfigureDynamicBoardsFile("") })

	boards, err := ListDynamicBoards()
	if err != nil {
		t.Fatalf("list defaults: %v", err)
	}
	if len(boards) < 4 {
		t.Fatalf("expected built-in starter boards, got %d", len(boards))
	}

	saved, err := SaveDynamicBoard(ScreenSpec{
		Name:      "我的测试板块",
		Scope:     ScreenScope{Kind: "all"},
		ExcludeST: true,
		Rules: []ScreenRule{
			{ID: "r1", Field: "change_pct", Op: ">=", Value: 4, Enabled: true},
		},
	})
	if err != nil || saved.ID == "" {
		t.Fatalf("save dynamic board failed: %v %+v", err, saved)
	}

	boards2, err := ListDynamicBoards()
	if err != nil || boards2[0].ID != saved.ID {
		t.Fatalf("expected saved board at head, got %v %+v", err, boards2)
	}

	if err := DeleteDynamicBoard(saved.ID); err != nil {
		t.Fatalf("delete dynamic board: %v", err)
	}
	boards3, err := ListDynamicBoards()
	if err != nil || len(boards3) != len(boards) {
		t.Fatalf("expected count restored after delete, got %d vs %d", len(boards3), len(boards))
	}
}

func TestDynamicBoardsStore_SyncsFourBuiltInsOnce(t *testing.T) {
	// 1. Fresh file should include the 4 synced built-in dynamic boards at the top.
	tmpFresh := filepath.Join(t.TempDir(), "dynamic-boards.json")
	ConfigureDynamicBoardsFile(tmpFresh)
	t.Cleanup(func() { ConfigureDynamicBoardsFile("") })

	fresh, err := ListDynamicBoards()
	if err != nil {
		t.Fatalf("list fresh defaults: %v", err)
	}
	wantTop := []struct {
		id   string
		name string
	}{
		{"dyn_first_board", "首板涨停·非ST"},
		{"dyn_active_breakout", "放量突破多头"},
		{"dyn_yzt", "昨日涨停连板池"},
		{"dyn_value_growth", "高ROE绩优成长"},
	}
	if len(fresh) < len(wantTop) {
		t.Fatalf("expected at least %d built-in boards, got %d", len(wantTop), len(fresh))
	}
	for i, w := range wantTop {
		if fresh[i].ID != w.id || fresh[i].Name != w.name {
			t.Fatalf("top[%d] = (%s, %s), want (%s, %s)", i, fresh[i].ID, fresh[i].Name, w.id, w.name)
		}
	}

	// 2. Legacy dynamic-boards.json (no builtInSyncVersion) should receive missing synced boards once,
	// preserve existing user boards/customizations, and never reinsert a default after the one-time sync.
	tmpLegacy := filepath.Join(t.TempDir(), "dynamic-boards-legacy.json")
	legacyJSON := `{"version":1,"updatedAt":"2026-11-20 09:30:00","boards":[{"id":"dyn_first_board","name":"自定义首板","scope":{"kind":"all"},"excludeST":true,"rules":[{"id":"r1","field":"change_pct","op":">=","value":9.5,"enabled":true}]},{"id":"dyn_user_custom","name":"我的自建池","scope":{"kind":"all"},"excludeST":true,"rules":[{"id":"r1","field":"turnover","op":">=","value":5,"enabled":true}]}]}`
	if err := os.WriteFile(tmpLegacy, []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}
	ConfigureDynamicBoardsFile(tmpLegacy)

	migrated, err := ListDynamicBoards()
	if err != nil {
		t.Fatalf("list migrated boards: %v", err)
	}
	byID := make(map[string]ScreenSpec, len(migrated))
	for _, b := range migrated {
		byID[b.ID] = b
	}
	if got := byID["dyn_first_board"].Name; got != "自定义首板" {
		t.Fatalf("existing board must not be overwritten, got %q", got)
	}
	if _, ok := byID["dyn_user_custom"]; !ok {
		t.Fatalf("user custom board lost during built-in sync")
	}
	for _, need := range []string{"dyn_active_breakout", "dyn_yzt", "dyn_value_growth"} {
		if b, ok := byID[need]; !ok || !b.BuiltIn {
			t.Fatalf("expected synced built-in %s to be added during migration", need)
		}
	}

	if err := DeleteDynamicBoard("dyn_first_board"); err != nil {
		t.Fatalf("delete legacy user board with a default ID: %v", err)
	}
	ConfigureDynamicBoardsFile(tmpLegacy)
	afterDel, err := ListDynamicBoards()
	if err != nil {
		t.Fatalf("list after delete: %v", err)
	}
	for _, b := range afterDel {
		if b.ID == "dyn_first_board" {
			t.Fatalf("one-time sync must not reinsert dyn_first_board after the user board is deleted")
		}
	}
}

func TestScreenerEngine_ExprRulesWithLiveBarStitching(t *testing.T) {
	// 构造 35 天历史日线（通达信盘后包 Volume 单位：股，1,000,000 股 = 10,000 手）
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	days := make([]screener.DaySlice, 0, 35)
	prevA, prevB := 20.0, 20.0
	for i := 0; i < 35; i++ {
		d := base.AddDate(0, 0, i).Format("2006-01-02")
		var closeA float64
		if i < 29 {
			closeA = 20.0 - float64(i)*0.2
		} else {
			closeA = 20.0 - 28*0.2 + float64(i-28)*0.25
		}
		closeB := 20.0 - float64(i)*0.15
		days = append(days, screener.DaySlice{
			Date: d,
			Rows: []market.TDXDailyRow{
				{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: closeA * 0.99, High: closeA * 1.01, Low: closeA * 0.98, Close: closeA, PrevClose: prevA, Volume: 1000000, AmountYuan: closeA * 1e6},
				{Date: d, Market: "sz", Code: "000001", Name: "平安银行", Open: closeB * 1.01, High: closeB * 1.02, Low: closeB * 0.99, Close: closeB, PrevClose: prevB, Volume: 1000000, AmountYuan: closeB * 1e6},
			},
		})
		prevA, prevB = closeA, closeB
	}
	panel := screener.BuildPanel(days, screener.AdjustQFQ)

	// 盘中快照（成交量单位：手；30,000 手 = 历史日均 10,000 手的 3 倍；带真实 Open）
	liveDate := base.AddDate(0, 0, 35).Format("2006-01-02")
	u := screenerUniverse{
		tradeDate: liveDate,
		asOf:      liveDate + " 14:30:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Open: ptrF(prevA * 1.01), Price: ptrF(prevA * 1.08), PreClose: ptrF(prevA), High: ptrF(prevA * 1.09), Low: ptrF(prevA * 0.99), ChangePct: ptrF(8.0), Volume: ptrF(30000), Amount: ptrF(5e8), Board: "主板"},
			{Code: "sz000001", Name: "平安银行", Open: ptrF(prevB), Price: ptrF(prevB * 0.98), PreClose: ptrF(prevB), High: ptrF(prevB), Low: ptrF(prevB * 0.97), ChangePct: ptrF(-2.0), Volume: ptrF(9000), Amount: ptrF(2e8), Board: "主板"},
		},
	}

	spec := ScreenSpec{
		Name:      "盘中放量破5日高",
		Scope:     ScreenScope{Kind: "all"},
		ExcludeST: true,
		Rules: []ScreenRule{
			{ID: "r_l1", Field: "change_pct", Op: ">=", Value: 3, Enabled: true},
			{ID: "r_expr", Field: "expr", Op: "eval", Value: "close > open and close > ref(hhv(high, 5), 1) and volume >= ref(sma(volume, 5), 1) * 2", Enabled: true},
		},
	}
	res := evaluateScreenWithClock(context.Background(), resolve.Clock{}, spec, u, nil, false, panel)
	if res.Error != "" {
		t.Fatalf("unexpected error: %s", res.Error)
	}
	if res.MatchedCount != 1 || res.Rows[0].Code != "sh600519" || res.UnknownCount != 0 || res.DataStatus != "ok" {
		t.Fatalf("expected sh600519 matched with ok status, got matched=%d unknown=%d status=%q rows=%+v",
			res.MatchedCount, res.UnknownCount, res.DataStatus, res.Rows)
	}
	if res.ArchiveDays != 6 || res.ArchiveMissing != 0 {
		t.Fatalf("expected strategy-scoped archiveDays=6 missing=0, got days=%d missing=%d", res.ArchiveDays, res.ArchiveMissing)
	}
	if len(res.Rows[0].HitEvidence) != 1 || res.Rows[0].HitEvidence[0].Summary == "" || len(res.Rows[0].HitEvidence[0].KeyBars) == 0 {
		t.Fatalf("expected structured hit evidence with key bars, got %+v", res.Rows[0].HitEvidence)
	}
	if len(res.Rows[0].HitReasons) == 0 || strings.HasPrefix(res.Rows[0].HitReasons[0], "公式: ") {
		t.Fatalf("expected factual hit reasons (not raw formula echo), got %+v", res.Rows[0].HitReasons)
	}

	// 缺开盘价的快照：open == close 必须判数据不足（UnknownCount=1, DataStatus=unavailable），不得误报命中
	uMissingOpen := screenerUniverse{
		tradeDate: liveDate,
		asOf:      liveDate + " 14:30:00",
		provider:  "残缺快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Price: ptrF(prevA * 1.02), PreClose: ptrF(prevA), ChangePct: ptrF(2.0), Board: "主板"},
		},
	}
	specOpenEq := ScreenSpec{
		Name:  "防造值检验",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "open == close", Enabled: true}},
	}
	resMissing := evaluateScreenWithClock(context.Background(), resolve.Clock{}, specOpenEq, uMissingOpen, nil, false, panel)
	if resMissing.MatchedCount != 0 || resMissing.UnknownCount != 1 || resMissing.DataStatus != "unavailable" {
		t.Fatalf("missing open must yield unknown=1 unavailable, got matched=%d unknown=%d status=%q",
			resMissing.MatchedCount, resMissing.UnknownCount, resMissing.DataStatus)
	}

	// 语法错误应直接返回明确错误信息
	badSpec := ScreenSpec{
		Name:  "错误公式",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "bad", Field: "expr", Op: "eval", Value: "eval(close)", Enabled: true}},
	}
	badRes := evaluateScreenWithClock(context.Background(), resolve.Clock{}, badSpec, u, nil, false, panel)
	if badRes.Error == "" || !strings.Contains(badRes.Error, "公式语法错误") || badRes.DataStatus != "unavailable" {
		t.Fatalf("expected syntax error + unavailable, got err=%q status=%q", badRes.Error, badRes.DataStatus)
	}

	// Catalog 包含 L2 expr 字段
	cat := GetScreenerCatalog()
	hasExpr := false
	for _, f := range cat.Fields {
		if f.ID == "expr" && f.Layer == "L2" {
			hasExpr = true
		}
	}
	if !hasExpr {
		t.Fatalf("expected expr L2 field in catalog")
	}
}

// 复审回归：端到端盘中拼接（不传预构面板，走真实 LoadPanel）+ 在线失败回退旧归档时分开维护 TargetDate 与 QuoteDate，绝不报 ok。
func TestScreenerEngine_IntradayLiveAndStaleFallback(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	tdxByDay := map[string][]market.TDXDailyRow{
		"2026-11-19": {{Date: "2026-11-19", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 9.9, High: 10.1, Low: 9.8, Close: 10.0, PrevClose: 9.9, Volume: 100000, AmountYuan: 1e6}},
		"2026-11-20": {{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10.5, High: 11.1, Low: 10.4, Close: 11.0, PrevClose: 10.0, Volume: 120000, AmountYuan: 1.3e6}},
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return tdxByDay[day], nil
	}
	for _, d := range []string{"2026-11-19", "2026-11-20"} {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("must stay offline in request path for %s", day)
		return nil, nil
	}

	clkIntraday := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})
	spec := ScreenSpec{
		Name:  "站上3日均线",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close > ma(close, 3)", Enabled: true}},
	}

	// 1. 盘中有效快照（2026-11-23）：历史 [10, 11] + 盘中 12 -> [10, 11, 12]，命中且标记待定稿
	uLive := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:30:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Open: ptrF(11.2), Price: ptrF(12.0), PreClose: ptrF(11.0), High: ptrF(12.2), Low: ptrF(11.1), ChangePct: ptrF(9.09), Volume: ptrF(1500), Amount: ptrF(1.8e6), Board: "主板"},
		},
	}
	// 用 WithOffline(ctx) 防止测试期间异步后台补数起 goroutine 访问网络
	resLive := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkIntraday, spec, uLive, nil, false, nil)
	if resLive.MatchedCount != 1 || resLive.DataStatus != "ok" || resLive.TargetDate != "2026-11-23" || resLive.QuoteDate != "2026-11-23" || !resLive.PendingSettlement || resLive.Stale || resLive.ArchiveDays != 2 || resLive.ArchiveMissing != 0 {
		t.Fatalf("intraday live screening failed: matched=%d target=%s quote=%s pending=%v stale=%v days=%d missing=%d status=%s err=%q",
			resLive.MatchedCount, resLive.TargetDate, resLive.QuoteDate, resLive.PendingSettlement, resLive.Stale, resLive.ArchiveDays, resLive.ArchiveMissing, resLive.DataStatus, resLive.Error)
	}

	// 2. 在线失败回退旧归档（行情日 2026-11-20 != 目标日 2026-11-23）：绝不能报 ok，必须标 stale 并分开展示 TargetDate/QuoteDate
	uStale := screenerUniverse{
		tradeDate: "2026-11-20",
		asOf:      "2026-11-20 15:00:00",
		provider:  "本地旧归档",
		stale:     true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "贵州茅台", Open: ptrF(10.5), Price: ptrF(11.0), PreClose: ptrF(10.0), High: ptrF(11.1), Low: ptrF(10.4), ChangePct: ptrF(10.0), Volume: ptrF(1200), Amount: ptrF(1.3e6), Board: "主板"},
		},
	}
	specL1 := ScreenSpec{
		Name:  "涨幅大于5",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "change_pct", Op: ">=", Value: 5, Enabled: true}},
	}
	resStale := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkIntraday, specL1, uStale, nil, false, nil)
	if !resStale.Stale || resStale.DataStatus != "stale" || resStale.TargetDate != "2026-11-23" || resStale.QuoteDate != "2026-11-20" {
		t.Fatalf("stale fallback must separate dates and report stale (never ok): stale=%v status=%q target=%s quote=%s",
			resStale.Stale, resStale.DataStatus, resStale.TargetDate, resStale.QuoteDate)
	}
	if resStale.MatchedCount != 1 {
		t.Fatalf("query page should still be able to display stale archive rows, got matched=%d", resStale.MatchedCount)
	}

	// 3. 即使 u.stale=false，只要快照日期落后于目标日，日期校验也必须拦住并标 stale
	uStale.stale = false
	resMismatch := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkIntraday, specL1, uStale, nil, false, nil)
	if !resMismatch.Stale || resMismatch.DataStatus != "stale" {
		t.Fatalf("mismatched quote date must be caught as stale, got stale=%v status=%q", resMismatch.Stale, resMismatch.DataStatus)
	}
}

// 复审反例 1（P1）：同一批快照里一只股票是今日报价、另一只是上个交易日报价，
// buildScreenerRowsFromSnapshot 必须保留逐股 AsOf，旧报价不得触发今日公式命中，整轮不得报 ok。
func TestScreenerEngine_PerStockStaleQuoteNotTreatedAsToday(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "今日正常股", Open: 18.8, High: 19.2, Low: 18.6, Close: 19.0, PrevClose: 18.8, Volume: 100000, AmountYuan: 1.9e6},
			{Date: day, Market: "sz", Code: "000001", Name: "昨日旧报价股", Open: 17, High: 18.2, Low: 16.8, Close: 18.0, PrevClose: 17.5, Volume: 100000, AmountYuan: 1.8e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-20", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online TDXFetch for %s", day)
		return nil, nil
	}

	// 经真实转换入口 buildScreenerRowsFromSnapshot 验证逐股 AsOf 不丢失
	snapRows := []MarketSnapshotRow{
		{Code: "sh600519", Name: "今日正常股", Open: ptrF(19.2), Price: ptrF(20), PreClose: ptrF(19.0), High: ptrF(20.2), Low: ptrF(19.1), Volume: ptrF(1500), Amount: ptrF(3e6), Board: "主板", AsOf: "2026-11-23 10:30:00"},
		{Code: "sz000001", Name: "昨日旧报价股", Open: ptrF(17), Price: ptrF(18), PreClose: ptrF(17.5), High: ptrF(18.2), Low: ptrF(16.8), Volume: ptrF(1000), Amount: ptrF(1.8e6), Board: "主板", AsOf: "2026-11-20 15:00:00"},
	}
	rows, _ := buildScreenerRowsFromSnapshot(snapRows)
	if rows[0].AsOf != "2026-11-23 10:30:00" || rows[1].AsOf != "2026-11-20 15:00:00" {
		t.Fatalf("buildScreenerRowsFromSnapshot dropped per-stock AsOf: %+v", rows)
	}

	u := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:30:00",
		provider:  "混合时点快照",
		rows:      rows,
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})
	spec := ScreenSpec{
		Name:  "突破15元",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close > 15", Enabled: true}},
	}
	res := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, spec, u, nil, false, nil)
	if res.MatchedCount != 1 || res.Rows[0].Code != "sh600519" {
		t.Fatalf("stale per-stock quote must NOT hit close > 15: matched=%d rows=%+v", res.MatchedCount, res.Rows)
	}
	if res.UnknownCount != 1 || res.EvaluableCount != 1 || res.DataStatus != "partial" {
		t.Fatalf("stale stock must be Unknown and yield partial status: unknown=%d eval=%d status=%q",
			res.UnknownCount, res.EvaluableCount, res.DataStatus)
	}

	// 同批次中的昨日旧报价在 L1 布尔日行情规则（如 in_zt == false）上同样必须判 Unknown，不得误报命中
	specInZT := ScreenSpec{
		Name:  "今日非涨停",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "in_zt", Op: "==", Value: false, Enabled: true}},
	}
	resInZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specInZT, u, nil, false, nil)
	if resInZT.MatchedCount != 1 || resInZT.Rows[0].Code != "sh600519" || resInZT.UnknownCount != 1 || resInZT.DataStatus != "partial" {
		t.Fatalf("stale stock must be Unknown for L1 in_zt rule: matched=%d unk=%d status=%q rows=%+v",
			resInZT.MatchedCount, resInZT.UnknownCount, resInZT.DataStatus, resInZT.Rows)
	}
}

// 复审反例 2（P1）：今日盘后包已到（收盘 20），快照退回上一交易日（u.stale=true），
// 纯日线公式 close > 18 必须直接使用目标日盘后包命中并报 ok；依赖快照的条件则按字段判未知/未命中。
func TestScreenerEngine_SettledTDXOverridesStaleSnapshotForDailyExpr(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	tdx := map[string][]market.TDXDailyRow{
		"2026-11-20": {
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "茅台", Open: 15, High: 16, Low: 14.5, Close: 15.5, PrevClose: 15, Volume: 100000, AmountYuan: 1.5e6},
			{Date: "2026-11-20", Market: "sz", Code: "000001", Name: "平安", Open: 14, High: 15, Low: 13.5, Close: 14.5, PrevClose: 14, Volume: 100000, AmountYuan: 1.4e6},
		},
		"2026-11-23": {
			{Date: "2026-11-23", Market: "sh", Code: "600519", Name: "茅台", Open: 18, High: 20.5, Low: 17.8, Close: 20.0, PrevClose: 15.5, Volume: 200000, AmountYuan: 4.0e6},
			{Date: "2026-11-23", Market: "sz", Code: "000001", Name: "平安", Open: 14.5, High: 15.2, Low: 14.2, Close: 15.0, PrevClose: 14.5, Volume: 100000, AmountYuan: 1.5e6},
		},
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return tdx[day], nil
	}
	for _, d := range []string{"2026-11-20", "2026-11-23"} {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online TDXFetch for %s", day)
		return nil, nil
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-23 17:00"), testkit.Calendar{})
	uStale := screenerUniverse{
		tradeDate: "2026-11-20",
		asOf:      "2026-11-20 15:00:00",
		provider:  "回退旧归档",
		stale:     true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(15.5), Turnover: ptrF(8.0), Board: "主板", AsOf: "2026-11-20 15:00:00"},
			{Code: "sz000001", Name: "平安", Price: ptrF(14.5), Turnover: ptrF(8.0), Board: "主板", AsOf: "2026-11-20 15:00:00"},
		},
	}

	// 1. 纯日线公式 close > 18：直接用 2026-11-23 定稿收盘价 20 命中，状态 ok、不标 stale
	specDaily := ScreenSpec{
		Name:  "纯日线收盘大于18",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close > 18", Enabled: true}},
	}
	resDaily := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specDaily, uStale, nil, false, nil)
	if resDaily.MatchedCount != 1 || resDaily.Rows[0].Code != "sh600519" || resDaily.Rows[0].Price == nil || *resDaily.Rows[0].Price != 20.0 {
		t.Fatalf("settled TDX daily expr should hit sh600519 at 20.0: matched=%d rows=%+v", resDaily.MatchedCount, resDaily.Rows)
	}
	if resDaily.DataStatus != "ok" || resDaily.Stale || resDaily.TargetDate != "2026-11-23" || resDaily.PendingSettlement {
		t.Fatalf("pure daily expr with settled TDX must be ok & not stale: status=%q stale=%v target=%s pending=%v",
			resDaily.DataStatus, resDaily.Stale, resDaily.TargetDate, resDaily.PendingSettlement)
	}

	// 2. 叠加依赖快照的条件（turnover >= 5）：平安因 close=15 明确未命中（EvalMiss），茅台因旧快照换手无效判未知（EvalUnknown），整轮标 stale
	specMixed := ScreenSpec{
		Name:  "日线+换手",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "expr", Op: "eval", Value: "close > 18", Enabled: true},
			{ID: "r2", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
		},
	}
	resMixed := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specMixed, uStale, nil, false, nil)
	if resMixed.MatchedCount != 0 || resMixed.EvaluableCount != 1 || resMixed.UnknownCount != 1 || !resMixed.Stale || resMixed.DataStatus != "stale" {
		t.Fatalf("snapshot-dependent rule on stale snapshot mismatch: matched=%d eval=%d unk=%d stale=%v status=%q",
			resMixed.MatchedCount, resMixed.EvaluableCount, resMixed.UnknownCount, resMixed.Stale, resMixed.DataStatus)
	}
}

// 复审反例 3（P1）：同一策略单跑与放入共享更长面板（其他动态板块要求 65 根）必须得出完全一致的结果。
func TestScreenerEngine_SharedPanelDoesNotAlterStrategyWindow(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	clk := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})
	desc65, err := clk.TradingDaysBack("2026-11-20", 65)
	if err != nil || len(desc65) != 65 {
		t.Fatalf("need 65 trading days: %d %v", len(desc65), err)
	}
	// 转为升序：仅在第 0 天（距目标日 64 根之前，落在 60 根窗口之外）出现 close=200
	asc65 := make([]string, 65)
	for i, d := range desc65 {
		asc65[64-i] = d
	}
	tdx := make(map[string][]market.TDXDailyRow, 65)
	for i, d := range asc65 {
		c := 10.0
		if i == 0 {
			c = 200.0
		}
		tdx[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "茅台", Open: c, High: c, Low: c, Close: c, PrevClose: c, Volume: 100000, AmountYuan: c * 1e5},
		}
	}
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return tdx[day], nil
	}
	for _, d := range asc65 {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online fetch %s", day)
		return nil, nil
	}

	u := screenerUniverse{
		tradeDate: "2026-11-20",
		asOf:      "2026-11-20 15:00:00",
		provider:  "测试",
		rows:      []ScreenerRow{{Code: "sh600519", Name: "茅台", Open: ptrF(10), Price: ptrF(10), PreClose: ptrF(10), Board: "主板", AsOf: "2026-11-20 15:00:00"}},
	}
	specValueWhen := ScreenSpec{
		Name:  "valuewhen窗口一致",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "valuewhen(close > 100, close) > 0", Enabled: true}},
	}

	// 单跑（加载自身 60 根）
	resSolo := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specValueWhen, u, nil, false, nil)
	// 共享更长面板（假设另一个动态板块需要 65 根）
	shared65 := screener.LoadPanel(resolve.WithOffline(context.Background()), clk, "2026-11-20", 65, screener.AdjustQFQ)
	resShared := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specValueWhen, u, nil, false, shared65)

	if resSolo.MatchedCount != resShared.MatchedCount || resSolo.UnknownCount != resShared.UnknownCount || resSolo.DataStatus != resShared.DataStatus {
		t.Fatalf("shared panel changed strategy outcome: solo=(matched=%d unk=%d status=%q) vs shared=(matched=%d unk=%d status=%q)",
			resSolo.MatchedCount, resSolo.UnknownCount, resSolo.DataStatus,
			resShared.MatchedCount, resShared.UnknownCount, resShared.DataStatus)
	}
	if resSolo.MatchedCount != 0 || resSolo.UnknownCount != 1 {
		t.Fatalf("event outside 60-bar window should remain unknown in both runs, got matched=%d unk=%d", resSolo.MatchedCount, resSolo.UnknownCount)
	}

	// 共享面板远期存在缺失日（位于 3 日策略窗口之外）时，3 日策略的覆盖统计与状态也不受影响
	slicesGap := make([]screener.DaySlice, 0, 64)
	for i := 1; i < len(asc65); i++ {
		slicesGap = append(slicesGap, screener.DaySlice{Date: asc65[i], Rows: tdx[asc65[i]]})
	}
	sharedWithFarGap := screener.BuildPanelWithCalendar(asc65, slicesGap, screener.AdjustQFQ)
	sharedWithFarGap.Coverage.TargetDate = "2026-11-20"
	sharedWithFarGap.Coverage.HistoricalEnd = "2026-11-20"
	sharedWithFarGap.Coverage.HasTargetTDX = true
	specShort := ScreenSpec{
		Name:  "3日均线",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close >= ma(close, 3)", Enabled: true}},
	}
	resShortSolo := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specShort, u, nil, false, nil)
	resShortShared := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specShort, u, nil, false, sharedWithFarGap)
	if resShortShared.MatchedCount != 1 || resShortShared.ArchiveDays != 3 || resShortShared.ArchiveMissing != 0 || resShortShared.DataStatus != "ok" {
		t.Fatalf("far gap outside 3-bar window must not pollute short strategy: matched=%d days=%d missing=%d status=%q",
			resShortShared.MatchedCount, resShortShared.ArchiveDays, resShortShared.ArchiveMissing, resShortShared.DataStatus)
	}
	if resShortSolo.MatchedCount != resShortShared.MatchedCount || resShortSolo.ArchiveDays != resShortShared.ArchiveDays || resShortSolo.DataStatus != resShortShared.DataStatus {
		t.Fatalf("short strategy solo vs shared mismatch: solo=%+v shared=%+v", resShortSolo, resShortShared)
	}

	// 纯 L1 策略传入其他板块的共享面板时，结果必须与单跑完全一致（不被共享面板改写）
	uStaleL1 := screenerUniverse{
		tradeDate: "2026-11-19",
		asOf:      "2026-11-19 15:00:00",
		provider:  "旧归档",
		stale:     true,
		rows:      []ScreenerRow{{Code: "sh600519", Name: "茅台", Price: ptrF(10), ChangePct: ptrF(6.0), Board: "主板", AsOf: "2026-11-19 15:00:00"}},
	}
	specPureL1 := ScreenSpec{
		Name:  "纯L1涨幅",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "change_pct", Op: ">=", Value: 5, Enabled: true}},
	}
	resL1Solo := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specPureL1, uStaleL1, nil, false, nil)
	resL1Shared := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, specPureL1, uStaleL1, nil, false, shared65)
	if resL1Solo.MatchedCount != resL1Shared.MatchedCount || resL1Solo.Stale != resL1Shared.Stale || resL1Solo.DataStatus != resL1Shared.DataStatus {
		t.Fatalf("pure L1 strategy changed with shared panel: solo=(matched=%d stale=%v status=%q) shared=(matched=%d stale=%v status=%q)",
			resL1Solo.MatchedCount, resL1Solo.Stale, resL1Solo.DataStatus,
			resL1Shared.MatchedCount, resL1Shared.Stale, resL1Shared.DataStatus)
	}
}

// 复审反例 4（P2）：拆成两条规则后，三态结果必须与规则先后顺序无关（未知 + 明确未命中 一律判未命中）。
func TestScreenerEngine_MultiRuleOrderIndependentThreeValuedLogic(t *testing.T) {
	days := []screener.DaySlice{
		{Date: "2026-11-20", Rows: []market.TDXDailyRow{
			{Date: "2026-11-20", Market: "sh", Code: "600519", Name: "茅台", Open: 10, High: 10.5, Low: 9.8, Close: 10.0, PrevClose: 10.0, Volume: 100000, AmountYuan: 1e6},
		}},
	}
	panel := screener.BuildPanel(days, screener.AdjustQFQ)
	liveDate := "2026-11-23"
	u := screenerUniverse{
		tradeDate: liveDate,
		asOf:      liveDate + " 10:30:00",
		provider:  "测试",
		rows: []ScreenerRow{
			// 缺 Open 与 Turnover，但 Price=10 明确不满足 close > 100
			{Code: "sh600519", Name: "茅台", Price: ptrF(10.0), PreClose: ptrF(10.0), ChangePct: ptrF(0.0), Board: "主板", AsOf: liveDate + " 10:30:00"},
		},
	}

	rUnkExpr := ScreenRule{ID: "unk", Field: "expr", Op: "eval", Value: "close > open", Enabled: true}
	rMissExpr := ScreenRule{ID: "miss", Field: "expr", Op: "eval", Value: "close > 100", Enabled: true}
	rUnkL1 := ScreenRule{ID: "unk_l1", Field: "turnover", Op: ">=", Value: 5, Enabled: true}
	rMissL1 := ScreenRule{ID: "miss_l1", Field: "change_pct", Op: ">=", Value: 50, Enabled: true}

	cases := []struct {
		name  string
		rules []ScreenRule
	}{
		{"未知expr在前 + 未命中expr在后", []ScreenRule{rUnkExpr, rMissExpr}},
		{"未命中expr在前 + 未知expr在后", []ScreenRule{rMissExpr, rUnkExpr}},
		{"未知L1在前 + 未命中expr在后", []ScreenRule{rUnkL1, rMissExpr}},
		{"未知expr在前 + 未命中L1在后", []ScreenRule{rUnkExpr, rMissL1}},
		{"未知L1在前 + 未命中L1在后", []ScreenRule{rUnkL1, rMissL1}},
		{"未命中L1在前 + 未知L1在后", []ScreenRule{rMissL1, rUnkL1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := ScreenSpec{Name: tc.name, Scope: ScreenScope{Kind: "all"}, Rules: tc.rules}
			res := evaluateScreenWithClock(context.Background(), resolve.Clock{}, spec, u, nil, false, panel)
			if res.MatchedCount != 0 || res.EvaluableCount != 1 || res.UnknownCount != 0 {
				t.Fatalf("%s expected definitive Miss (matched=0 eval=1 unk=0), got matched=%d eval=%d unk=%d",
					tc.name, res.MatchedCount, res.EvaluableCount, res.UnknownCount)
			}
		})
	}
}

// 复审回归（盘后定稿三项）：
// 1. 同日盘中曾涨停报 22，盘后定稿收 20、确认未封板：公式、L1 规则、涨停状态与结果列表价格必须全部使用定稿 20/未涨停。
func TestScreenerEngine_PostCloseSettledOverridesSameDayIntradaySnapshot(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 20.5, High: 22.0, Low: 19.8, Close: 20.0, PrevClose: 20.0, Volume: 200000, AmountYuan: 4.1e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online fetch %s", day)
		return nil, nil
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-23 17:00"), testkit.Calendar{})
	// 同日盘中快照（曾涨停报 22、InZT=true、盘中半日换手 3.5）
	uIntraday := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:30:00",
		provider:  "盘中快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(20.5), Price: ptrF(22.0), PreClose: ptrF(20.0), High: ptrF(22.0), Low: ptrF(20.5), ChangePct: ptrF(10.0), Turnover: ptrF(3.5), Board: "主板", InZT: true, AsOf: "2026-11-23 10:30:00"},
		},
	}

	// 公式 in_zt 与 L1 in_zt 均必须确认未涨停（EvalMiss）
	resExprZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "公式涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "in_zt == 1", Enabled: true}},
	}, uIntraday, nil, false, nil)
	if resExprZT.MatchedCount != 0 || resExprZT.EvaluableCount != 1 || resExprZT.UnknownCount != 0 || resExprZT.DataStatus != "ok" {
		t.Fatalf("expr in_zt must miss settled non-ZT bar: matched=%d eval=%d unk=%d status=%q",
			resExprZT.MatchedCount, resExprZT.EvaluableCount, resExprZT.UnknownCount, resExprZT.DataStatus)
	}

	resL1ZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "L1涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "in_zt", Op: "==", Value: true, Enabled: true}},
	}, uIntraday, nil, false, nil)
	if resL1ZT.MatchedCount != 0 || resL1ZT.EvaluableCount != 1 || resL1ZT.UnknownCount != 0 || resL1ZT.DataStatus != "ok" {
		t.Fatalf("L1 in_zt must miss settled non-ZT bar: matched=%d eval=%d unk=%d status=%q",
			resL1ZT.MatchedCount, resL1ZT.EvaluableCount, resL1ZT.UnknownCount, resL1ZT.DataStatus)
	}

	// 公式 close == 20 命中，且结果列表价格必须是 20、InZT 必须是 false（绝不显示 22）
	resClose20 := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "收盘20", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close == 20", Enabled: true}},
	}, uIntraday, nil, false, nil)
	if resClose20.MatchedCount != 1 || resClose20.Rows[0].Price == nil || *resClose20.Rows[0].Price != 20.0 || resClose20.Rows[0].InZT {
		t.Fatalf("result row must reflect settled close=20 and InZT=false, got matched=%d rows=%+v", resClose20.MatchedCount, resClose20.Rows)
	}

	// 盘中 10:30 快照的换手率不能冒充收盘换手参与盘后定稿评估（应判未知并标 stale）
	resTurnStale := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "收盘20且换手", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "expr", Op: "eval", Value: "close == 20", Enabled: true},
			{ID: "r2", Field: "turnover", Op: ">=", Value: 3, Enabled: true},
		},
	}, uIntraday, nil, false, nil)
	if resTurnStale.MatchedCount != 0 || resTurnStale.UnknownCount != 1 || resTurnStale.DataStatus != "stale" {
		t.Fatalf("pre-close intraday turnover must not pass post-close screening: matched=%d unk=%d status=%q",
			resTurnStale.MatchedCount, resTurnStale.UnknownCount, resTurnStale.DataStatus)
	}

	// 换成收盘后快照（15:00，即便快照 Price/InZT 有偏差），量价与涨停仍以盘后包为准，同时补充有效换手率
	uPostClose := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		provider:  "收盘快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(22.0), PreClose: ptrF(20.0), Turnover: ptrF(5.2), Board: "主板", InZT: true, AsOf: "2026-11-23 15:00:00"},
		},
	}
	resPostMixed := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "收盘20且换手且非涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "expr", Op: "eval", Value: "close == 20 and in_zt == 0", Enabled: true},
			{ID: "r2", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
		},
	}, uPostClose, nil, false, nil)
	if resPostMixed.MatchedCount != 1 || resPostMixed.DataStatus != "ok" || *resPostMixed.Rows[0].Price != 20.0 || resPostMixed.Rows[0].InZT {
		t.Fatalf("settled TDX + post-close turnover should hit with Price=20 InZT=false ok: matched=%d status=%q rows=%+v",
			resPostMixed.MatchedCount, resPostMixed.DataStatus, resPostMixed.Rows)
	}
}

// 复审回归（盘后定稿三项）：
// 2. 今日盘后包有两只股票满足条件，旧/部分快照只剩一只：盘后包必须提供完整候选集，另一只不得消失。
func TestScreenerEngine_PostCloseSettledUsesFullTDXUniverseNotPartialSnapshot(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19, High: 20.5, Low: 18.8, Close: 20.0, PrevClose: 19.0, Volume: 200000, AmountYuan: 4e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 24, High: 25.5, Low: 23.8, Close: 25.0, PrevClose: 24.0, Volume: 300000, AmountYuan: 7.5e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online fetch %s", day)
		return nil, nil
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-23 17:00"), testkit.Calendar{})
	// 旧快照只包含 sh600519 一只股票
	uPartialOld := screenerUniverse{
		tradeDate: "2026-11-20",
		asOf:      "2026-11-20 15:00:00",
		provider:  "残缺旧归档",
		stale:     true,
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(19.0), Board: "主板", AsOf: "2026-11-20 15:00:00"},
		},
	}

	// 公式与纯 L1 都必须评估盘后包里的两只股票并全部命中
	resExpr := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "收盘大于18", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close > 18", Enabled: true}},
	}, uPartialOld, nil, false, nil)
	if resExpr.UniverseCount != 2 || resExpr.MatchedCount != 2 || resExpr.UnknownCount != 0 || resExpr.DataStatus != "ok" {
		t.Fatalf("settled TDX must evaluate full universe (2 stocks), got uni=%d matched=%d unk=%d status=%q",
			resExpr.UniverseCount, resExpr.MatchedCount, resExpr.UnknownCount, resExpr.DataStatus)
	}

	resL1 := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "L1现价大于18", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">", Value: 18, Enabled: true}},
	}, uPartialOld, nil, false, nil)
	if resL1.UniverseCount != 2 || resL1.MatchedCount != 2 || resL1.UnknownCount != 0 || resL1.DataStatus != "ok" {
		t.Fatalf("settled pure-L1 must also evaluate full TDX universe (2 stocks), got uni=%d matched=%d unk=%d status=%q",
			resL1.UniverseCount, resL1.MatchedCount, resL1.UnknownCount, resL1.DataStatus)
	}

	// 同日收盘快照缺 sz000001 且策略依赖换手率时，sz000001 必须保留为 Unknown（partial），不得悄悄丢弃后报 ok
	uPartialFresh := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 15:00:00",
		provider:  "部分收盘快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Price: ptrF(20.0), Turnover: ptrF(5.0), Board: "主板", AsOf: "2026-11-23 15:00:00"},
		},
	}
	resPartialSnap := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "收盘大于18且换手", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "expr", Op: "eval", Value: "close > 18", Enabled: true},
			{ID: "r2", Field: "turnover", Op: ">=", Value: 3, Enabled: true},
		},
	}, uPartialFresh, nil, false, nil)
	if resPartialSnap.UniverseCount != 2 || resPartialSnap.MatchedCount != 1 || resPartialSnap.UnknownCount != 1 || resPartialSnap.DataStatus != "partial" {
		t.Fatalf("missing snapshot row in post-close partial snapshot must yield unknown=1 partial: uni=%d matched=%d unk=%d status=%q",
			resPartialSnap.UniverseCount, resPartialSnap.MatchedCount, resPartialSnap.UnknownCount, resPartialSnap.DataStatus)
	}
}

// 复审回归（盘后定稿三项）：
// 3. 缺昨收时，L1 的 in_zt == false 与公式 in_zt == 0 必须保持完全一致的三态（均返回未知，不得把未知当未涨停）。
func TestScreenerEngine_MissingPrevCloseThreeValuedLimitParity(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			// PrevClose = 0（缺昨收）
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19.5, High: 20.5, Low: 19.0, Close: 20.0, PrevClose: 0, Volume: 200000, AmountYuan: 4e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		t.Fatalf("unexpected online fetch %s", day)
		return nil, nil
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-23 17:00"), testkit.Calendar{})
	uEmpty := screenerUniverse{tradeDate: "2026-11-23", asOf: "2026-11-23 15:00:00", provider: "测试"}

	resExprZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "公式非涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "in_zt == 0", Enabled: true}},
	}, uEmpty, nil, false, nil)
	resL1ZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "L1非涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "in_zt", Op: "==", Value: false, Enabled: true}},
	}, uEmpty, nil, false, nil)

	if resExprZT.MatchedCount != 0 || resExprZT.EvaluableCount != 0 || resExprZT.UnknownCount != 1 || resExprZT.DataStatus != "unavailable" {
		t.Fatalf("expr in_zt==0 without prev_close must be Unknown/unavailable, got matched=%d eval=%d unk=%d status=%q",
			resExprZT.MatchedCount, resExprZT.EvaluableCount, resExprZT.UnknownCount, resExprZT.DataStatus)
	}
	if resL1ZT.MatchedCount != 0 || resL1ZT.EvaluableCount != 0 || resL1ZT.UnknownCount != 1 || resL1ZT.DataStatus != "unavailable" {
		t.Fatalf("L1 in_zt==false without prev_close must match expr (Unknown/unavailable), got matched=%d eval=%d unk=%d status=%q",
			resL1ZT.MatchedCount, resL1ZT.EvaluableCount, resL1ZT.UnknownCount, resL1ZT.DataStatus)
	}

	// 盘中快照同样缺昨收时，L1 与公式也保持一致的 Unknown
	uIntradayNoPC := screenerUniverse{
		tradeDate: "2026-11-24",
		asOf:      "2026-11-24 10:30:00",
		provider:  "盘中缺昨收快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(20.0), Price: ptrF(20.5), Board: "主板", InZT: false, AsOf: "2026-11-24 10:30:00"},
		},
	}
	clkIntraday := testkit.ResolveClock(testkit.At("2026-11-24 10:30"), testkit.Calendar{})
	resLiveL1 := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkIntraday, ScreenSpec{
		Name: "盘中L1非涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "in_zt", Op: "==", Value: false, Enabled: true}},
	}, uIntradayNoPC, nil, false, nil)
	resLiveExpr := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkIntraday, ScreenSpec{
		Name: "盘中公式非涨停", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "in_zt == 0", Enabled: true}},
	}, uIntradayNoPC, nil, false, nil)
	if resLiveL1.UnknownCount != 1 || resLiveExpr.UnknownCount != 1 || resLiveL1.MatchedCount != 0 || resLiveExpr.MatchedCount != 0 {
		t.Fatalf("intraday missing pre_close must yield Unknown in both L1 and expr: L1=(m=%d u=%d) expr=(m=%d u=%d)",
			resLiveL1.MatchedCount, resLiveL1.UnknownCount, resLiveExpr.MatchedCount, resLiveExpr.UnknownCount)
	}
}

// 复审边界回归：四池取数失败不得当成空池（in_zb==false 不得命中，Scope: pool=zb / pool=zt 缺数不得报 0 只 ok）。
func TestScreenerEngine_PoolFailureNotTreatedAsEmptyPool(t *testing.T) {
	u := screenerUniverse{
		tradeDate: "2026-11-23",
		asOf:      "2026-11-23 10:30:00",
		provider:  "测试实时快照",
		rows: []ScreenerRow{
			{Code: "sh600519", Name: "茅台", Open: ptrF(19.5), Price: ptrF(20.0), PreClose: ptrF(19.0), Board: "主板", AsOf: "2026-11-23 10:30:00"},
			{Code: "sz000001", Name: "平安", Open: ptrF(11.0), Price: ptrF(11.2), PreClose: ptrF(11.0), Board: "主板", AsOf: "2026-11-23 10:30:00"},
		},
	}
	byCode := map[string]int{"sh600519": 0, "sz000001": 1}
	// 模拟炸板池请求失败（其他池正常）
	mergePoolIntoUniverse(&u, byCode, PoolSnapshot{
		Date:   "20261123",
		Status: "partial",
		Errors: map[string]string{"ZB": "eastmoney timeout"},
	})

	clk := testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{})

	// 1. L1 in_zb == false 不得误命中
	resL1ZB := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "L1非炸板", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "in_zb", Op: "==", Value: false, Enabled: true}},
	}, u, nil, false, nil)
	if resL1ZB.MatchedCount != 0 || resL1ZB.UnknownCount != 2 || resL1ZB.DataStatus != "unavailable" {
		t.Fatalf("failed ZB pool must make L1 in_zb==false Unknown/unavailable, got matched=%d unk=%d status=%q",
			resL1ZB.MatchedCount, resL1ZB.UnknownCount, resL1ZB.DataStatus)
	}

	// 2. 公式 in_zb == 0 不得误命中
	resExprZB := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "公式非炸板", Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "in_zb == 0", Enabled: true}},
	}, u, nil, false, nil)
	if resExprZB.MatchedCount != 0 || resExprZB.UnknownCount != 2 || resExprZB.DataStatus != "unavailable" {
		t.Fatalf("failed ZB pool must make expr in_zb==0 Unknown/unavailable, got matched=%d unk=%d status=%q",
			resExprZB.MatchedCount, resExprZB.UnknownCount, resExprZB.DataStatus)
	}

	// 3. Scope 设为炸板池时，不得报「0 只、ok」，必须报 Unknown/unavailable
	resScopeZB := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "炸板池范围", Scope: ScreenScope{Kind: "pool", Value: "zb"},
	}, u, nil, false, nil)
	if resScopeZB.MatchedCount != 0 || resScopeZB.UnknownCount != 2 || resScopeZB.DataStatus != "unavailable" {
		t.Fatalf("failed ZB pool scope must report Unknown/unavailable (never 0 ok), got matched=%d unk=%d status=%q",
			resScopeZB.MatchedCount, resScopeZB.UnknownCount, resScopeZB.DataStatus)
	}

	// 4. 涨停池失败时，盘中 Scope: pool=zt 同样不得被范围过滤吞掉报 ok
	uZTDown := u
	uZTDown.poolUnavailable = nil
	mergePoolIntoUniverse(&uZTDown, byCode, PoolSnapshot{
		Date:   "20261123",
		Status: "partial",
		Errors: map[string]string{"ZT": "ths timeout"},
	})
	resScopeZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name: "涨停池范围", Scope: ScreenScope{Kind: "pool", Value: "zt"},
	}, uZTDown, nil, false, nil)
	if resScopeZT.MatchedCount != 0 || resScopeZT.UnknownCount != 2 || resScopeZT.DataStatus != "unavailable" {
		t.Fatalf("failed ZT pool scope must report Unknown/unavailable, got matched=%d unk=%d status=%q",
			resScopeZT.MatchedCount, resScopeZT.UnknownCount, resScopeZT.DataStatus)
	}

	// 5. 盘后包缺昨收（IsZT=NaN）时，Scope: pool=zt 不得吞掉该股，必须计入 UnknownCount
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()
	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()
	sources.TDXFetch = func(ctx context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "茅台", Open: 19.5, High: 20.5, Low: 19.0, Close: 20.0, PrevClose: 0, Volume: 200000, AmountYuan: 4e6},
			{Date: day, Market: "sz", Code: "000001", Name: "平安", Open: 10.0, High: 11.0, Low: 10.0, Close: 11.0, PrevClose: 10.0, Volume: 200000, AmountYuan: 2.2e6},
		}, nil
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-23", true); err != nil {
		t.Fatal(err)
	}
	clkClosed := testkit.ResolveClock(testkit.At("2026-11-23 17:00"), testkit.Calendar{})
	resPostZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clkClosed, ScreenSpec{
		Name: "盘后涨停池范围", Scope: ScreenScope{Kind: "pool", Value: "zt"},
	}, screenerUniverse{tradeDate: "2026-11-23", asOf: "2026-11-23 15:00:00"}, nil, false, nil)
	if resPostZT.MatchedCount != 1 || resPostZT.Rows[0].Code != "sz000001" || resPostZT.UnknownCount != 1 || resPostZT.DataStatus != "partial" {
		t.Fatalf("missing prev_close stock must not be swallowed by pool=zt scope: matched=%d unk=%d status=%q rows=%+v",
			resPostZT.MatchedCount, resPostZT.UnknownCount, resPostZT.DataStatus, resPostZT.Rows)
	}
}

func TestScreenerEngine_HitEvidenceAndStudy(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()

	dates := []string{
		"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06",
		"2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13",
		"2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20",
	}
	rowsByDate := map[string][]market.TDXDailyRow{}
	prevA, prevB := 10.0, 20.0
	for i, d := range dates {
		// sh600519: 2026-11-11 涨停，其余缓涨
		cA := math.Round(prevA*1.004*100) / 100
		if i == 7 {
			cA = math.Round(prevA*1.10*100) / 100 // 精确 +10% 涨停
		}
		// sz000001: 2026-11-18..20 走自定义底确认（11-19 最低、11-20 收破 11-19 高点）
		oB, hB, lB, cB := prevB, prevB*1.01, prevB*0.99, prevB*0.995
		switch i {
		case 12: // 11-18
			oB, hB, lB, cB = 19.2, 19.4, 18.8, 19.0
		case 13: // 11-19 底分型最低点
			oB, hB, lB, cB = 18.9, 19.1, 18.2, 18.6
		case 14: // 11-20 确认阳线：低点高于 11-19，收盘突破 11-19 高点
			oB, hB, lB, cB = 18.7, 19.8, 18.5, 19.6
		}
		rowsByDate[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: prevA, High: cA, Low: prevA, Close: cA, PrevClose: prevA, Volume: 100000, AmountYuan: cA * 100000},
			{Date: d, Market: "sz", Code: "000001", Name: "平安银行", Open: oB, High: hB, Low: lB, Close: cB, PrevClose: prevB, Volume: 200000, AmountYuan: cB * 200000},
		}
		prevA, prevB = cA, cB
	}
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return rowsByDate[day], nil
	}
	for _, d := range dates {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})

	// 场景1：近10个交易日有涨停 -> 返回具体涨停日 2026-11-11 的 KeyBar，而非回显公式原文
	resZT := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name:  "近10日涨停",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "exist(in_zt, 10)", Enabled: true}},
	}, screenerUniverse{tradeDate: "2026-11-20", asOf: "2026-11-20 15:00:00"}, nil, false, nil)
	if resZT.MatchedCount != 1 || resZT.Rows[0].Code != "sh600519" {
		t.Fatalf("expected sh600519 hit for exist(in_zt, 10), got matched=%d rows=%+v", resZT.MatchedCount, resZT.Rows)
	}
	if len(resZT.Rows[0].HitEvidence) != 1 || resZT.Rows[0].HitEvidence[0].TriggerDate != "2026-11-11" {
		t.Fatalf("expected TriggerDate=2026-11-11, got %+v", resZT.Rows[0].HitEvidence)
	}

	// 场景2：自定义底确认 -> KeyBars 包含 2026-11-19 低点与 2026-11-20 确认
	resBot := evaluateScreenWithClock(resolve.WithOffline(context.Background()), clk, ScreenSpec{
		Name:  "自定义底确认",
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "ref(low, 1) < ref(low, 2) and ref(low, 1) < low and close > ref(high, 1)", Enabled: true}},
	}, screenerUniverse{tradeDate: "2026-11-20", asOf: "2026-11-20 15:00:00"}, nil, false, nil)
	if resBot.MatchedCount != 1 || resBot.Rows[0].Code != "sz000001" {
		t.Fatalf("expected sz000001 hit for bottom confirmation, got matched=%d rows=%+v", resBot.MatchedCount, resBot.Rows)
	}
	if len(resBot.Rows[0].HitEvidence) != 1 || len(resBot.Rows[0].HitEvidence[0].KeyBars) < 2 {
		t.Fatalf("expected >=2 key bars for bottom confirmation, got %+v", resBot.Rows[0].HitEvidence)
	}

	// 同引擎历史命中验证
	study, err := studyStockScreenerWithClock(resolve.WithOffline(context.Background()), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Name:  "近10日涨停",
			Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "exist(in_zt, 10)", Enabled: true}},
		},
		LookbackDays: 15,
		EndDate:      "2026-11-20",
		CooldownDays: 10,
		Horizons:     []int{1, 3, 5},
	})
	if err != nil || study == nil || study.RawSignals == 0 || study.DedupSignals != 1 || len(study.Horizons) != 3 {
		t.Fatalf("unexpected study result: err=%v study=%+v", err, study)
	}
}

// 复审回归：验证历史命中验证的三项核心一致性：
// 1. P1：绝不静默丢弃普通 L1 选股条件（如 price < 0 必命中 0；快照专属字段 turnover 必显式报错）；
// 2. P1：信号截止日（EndDate=2026-11-16）与收益行情范围分离，本地已有 11-17..11-20 时仍能计算 T+1 可交易与 1/3 日收益，且不产生 11-16 之后的信号；
// 3. P2：选定「创业板」范围回放时，MarketMeanPct 仍保持全市场等权基准而非创业板自身收益。
func TestScreenerStudy_RulesEndDateAndMarketBenchmark(t *testing.T) {
	store := resolve.NewMemStore()
	restore := sources.Use(store)
	defer restore()

	oldFetch := sources.TDXFetch
	defer func() { sources.TDXFetch = oldFetch }()

	dates := []string{
		"2026-11-11", "2026-11-12", "2026-11-13", "2026-11-16",
		"2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20",
	}
	rowsByDate := map[string][]market.TDXDailyRow{}
	prevA, prevB := 10.0, 10.0
	for i, d := range dates {
		// 2026-11-16 (i==3) 两只股票都满足 close >= 15；
		// 2026-11-17 (T+1, i==4) 均以 10.0 开盘（前收仍为 15.0，未涨停开盘）；
		// 2026-11-18 (T+2, i==5) 主板收 11.0 (+10%)，创业板收 9.0 (-10%) -> 全市场 1 日基准 0.00%
		// 2026-11-20 (T+4, i==7) 主板收 12.0 (+20%)，创业板收 8.0 (-20%) -> 全市场 3 日基准 0.00%
		oA, cA := 10.0, 10.0
		oB, cB := 10.0, 10.0
		switch i {
		case 3: // 2026-11-16 信号日
			oA, cA = 15.0, 15.0
			oB, cB = 15.0, 15.0
		case 4: // 2026-11-17 T+1 买入日
			oA, cA = 10.0, 10.0
			oB, cB = 10.0, 10.0
		case 5: // 2026-11-18 1日收益
			oA, cA = 10.0, 11.0
			oB, cB = 10.0, 9.0
		case 6:
			oA, cA = 11.0, 11.0
			oB, cB = 9.0, 9.0
		case 7: // 2026-11-20 3日收益
			oA, cA = 11.0, 12.0
			oB, cB = 9.0, 8.0
		}
		rowsByDate[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: oA, High: math.Max(oA, cA), Low: math.Min(oA, cA), Close: cA, PrevClose: prevA, Volume: 100000, AmountYuan: cA * 100000},
			{Date: d, Market: "sz", Code: "300001", Name: "特锐德", Open: oB, High: math.Max(oB, cB), Low: math.Min(oB, cB), Close: cB, PrevClose: prevB, Volume: 100000, AmountYuan: cB * 100000},
		}
		prevA, prevB = cA, cB
	}
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return rowsByDate[day], nil
	}
	for _, d := range dates {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}

	clk := testkit.ResolveClock(testkit.At("2026-11-20 17:00"), testkit.Calendar{})

	// 1a. 同一策略加上「价格 < 0」普通条件：历史验证必须命中 0（绝不静默丢弃 price 规则）
	resZero, err := studyStockScreenerWithClock(resolve.WithOffline(context.Background()), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Name:  "公式加价格过滤",
			Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{
				{ID: "r1", Field: "expr", Op: "eval", Value: "close >= 15", Enabled: true},
				{ID: "r2", Field: "price", Op: "<", Value: 0, Enabled: true},
			},
		},
		LookbackDays: 8,
		EndDate:      "2026-11-16",
		Horizons:     []int{1, 3},
	})
	if err != nil {
		t.Fatalf("unexpected error for price<0 study: %v", err)
	}
	if resZero.RawSignals != 0 || len(resZero.Hits) != 0 {
		t.Fatalf("price < 0 rule was dropped! expected 0 hits, got raw=%d hits=%+v", resZero.RawSignals, resZero.Hits)
	}

	// 1b. 含仅快照字段（如换手率 turnover）的策略：必须显式报错，绝不静默忽略
	if _, err := studyStockScreenerWithClock(resolve.WithOffline(context.Background()), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Name:  "含换手率条件",
			Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{
				{ID: "r1", Field: "expr", Op: "eval", Value: "close >= 15", Enabled: true},
				{ID: "r2", Field: "turnover", Op: ">=", Value: 5, Enabled: true},
			},
		},
		LookbackDays: 8,
		EndDate:      "2026-11-16",
		Horizons:     []int{1, 3},
	}); err == nil {
		t.Fatalf("expected explicit error for unsupported snapshot rule turnover, got nil")
	}

	t.Run("无历史成员档案的范围不做猜测", func(t *testing.T) {
		for _, scope := range []ScreenScope{{Kind: "board", Value: "BK0475"}, {Kind: "group", Value: "0"}} {
			_, err := studyStockScreenerWithClock(t.Context(), clk, ScreenerStudyRequest{
				Spec:        ScreenSpec{Scope: scope},
				Expressions: []string{"close > 0"},
				EndDate:     "2026-11-16",
			})
			if err == nil || !strings.Contains(err.Error(), "历史档案") {
				t.Fatalf("scope %v must report missing point-in-time membership, got %v", scope, err)
			}
		}
	})

	// 2. EndDate=2026-11-16 必须自动多加载 11-17..11-20 后续行情计算可交易性与 1/3 日收益，且不产生 11-16 之后信号
	resAll, err := studyStockScreenerWithClock(resolve.WithOffline(context.Background()), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Name:  "全市场11-16截止",
			Scope: ScreenScope{Kind: "all"},
			Rules: []ScreenRule{{ID: "r1", Field: "price", Op: ">=", Value: 15, Enabled: true}},
		},
		LookbackDays: 8,
		EndDate:      "2026-11-16",
		Horizons:     []int{1, 3},
	})
	if err != nil {
		t.Fatalf("study all failed: %v", err)
	}
	if resAll.EndDate != "2026-11-16" || resAll.TradableSignals != 2 || resAll.UntradableCount != 0 {
		t.Fatalf("EndDate must not truncate post-EndDate bars: end=%s tradable=%d untradable=%d hits=%+v",
			resAll.EndDate, resAll.TradableSignals, resAll.UntradableCount, resAll.Hits)
	}
	if resAll.Horizons[0].Samples != 2 || resAll.Horizons[0].MarketMeanPct != 0.0 || resAll.Horizons[1].Samples != 2 || resAll.Horizons[1].MarketMeanPct != 0.0 {
		t.Fatalf("expected 1d & 3d samples=2 and full-market mean=0.00%%, got %+v", resAll.Horizons)
	}

	// 3. 选「创业板」范围回放同一天：MarketMeanPct 仍必须是全市场基准 0.00%（不得变成创业板的 -10% / -20%）
	resCYB, err := studyStockScreenerWithClock(resolve.WithOffline(context.Background()), clk, ScreenerStudyRequest{
		Spec: ScreenSpec{
			Name:  "创业板11-16截止",
			Scope: ScreenScope{Kind: "market", Value: "创业板"},
			Rules: []ScreenRule{{ID: "r1", Field: "expr", Op: "eval", Value: "close >= 15", Enabled: true}},
		},
		LookbackDays: 8,
		EndDate:      "2026-11-16",
		Horizons:     []int{1, 3},
	})
	if err != nil {
		t.Fatalf("study cyb failed: %v", err)
	}
	if resCYB.UniverseCount != 1 || resCYB.TradableSignals != 1 {
		t.Fatalf("expected cyb universe=1 tradable=1, got universe=%d tradable=%d", resCYB.UniverseCount, resCYB.TradableSignals)
	}
	if resCYB.Horizons[0].MarketMeanPct != 0.0 || resCYB.Horizons[0].MeanPct != -10.0 || resCYB.Horizons[0].ExcessMeanPct != -10.0 {
		t.Fatalf("cyb 1d benchmark corrupted: got %+v", resCYB.Horizons[0])
	}
	if resCYB.Horizons[1].MarketMeanPct != 0.0 || resCYB.Horizons[1].MeanPct != -20.0 || resCYB.Horizons[1].ExcessMeanPct != -20.0 {
		t.Fatalf("cyb 3d benchmark corrupted: got %+v", resCYB.Horizons[1])
	}
}
