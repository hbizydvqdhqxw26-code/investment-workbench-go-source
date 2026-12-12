package data

import (
	"reflect"
	"strings"
	"testing"

	"go-stock/backend/testsupport"

	"gorm.io/gorm"
)

func cleanupFixture(t *testing.T) *gorm.DB {
	t.Helper()
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&FollowedStock{}, &GroupStock{}); err != nil {
		t.Fatal(err)
	}
	return dao
}

func cleanupFixtureSQL(t *testing.T, dao *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := dao.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func cleanupFixtureRows(t *testing.T, dao *gorm.DB, table string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := dao.Table(table).Select("rowid, *").Order("rowid").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func verifyCleanupPlanAndExecution(t *testing.T, dao *gorm.DB, want WatchlistCleanupSummary) WatchlistCleanupReport {
	t.Helper()
	followed := cleanupFixtureRows(t, dao, "followed_stock")
	groups := cleanupFixtureRows(t, dao, "group_stock_info")
	plan, err := PlanWatchlistCleanup(dao)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != "dry_run" || plan.Executed || plan.Summary != want {
		t.Fatalf("plan metadata = %q, %t, %+v; want dry_run, false, %+v", plan.Mode, plan.Executed, plan.Summary, want)
	}
	if !reflect.DeepEqual(followed, cleanupFixtureRows(t, dao, "followed_stock")) ||
		!reflect.DeepEqual(groups, cleanupFixtureRows(t, dao, "group_stock_info")) {
		t.Fatal("dry run modified the database")
	}
	result, err := ExecuteWatchlistCleanup(dao)
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != "execute" || !result.Executed {
		t.Fatalf("execution metadata = %q, %t", result.Mode, result.Executed)
	}
	plan.Mode, plan.Executed = "execute", true
	if !reflect.DeepEqual(plan, result) {
		t.Fatalf("execution differs from plan:\nplan: %+v\nexecution: %+v", plan, result)
	}
	return result
}

func TestCleanupWatchlistCodesAndConflicts(t *testing.T) {
	dao := cleanupFixture(t)
	fixtures := []struct{ raw, target, action string }{
		{"600519", "sh600519", "merge_delete"},
		{"sh600519", "sh600519", "skipped"},
		{"SH600519", "sh600519", "merge_delete"},
		{"600938.SH", "sh600938", "rename"},
		{"hk700", "hk00700", "rename"},
		{"usAAPL", "gb_aapl", "rename"},
		{"AAPL.US", "gb_aapl", "merge_delete"},
		{"USB.US", "gb_usb", "rename"},
		{"NOT_A_CODE", "", "unrecognized"},
		{"900901", "sh900901", "rename"},
		{"510300", "sh510300", "rename"},
		{"501050", "sh501050", "rename"},
		{"113050", "sh113050", "rename"},
		{"159915", "sz159915", "rename"},
		{"920001", "bj920001", "rename"},
		{"112002.SZ", "sz112002", "rename"},
		{"sh000001", "sh000001", "skipped"},
		{"sh000300", "sh000300", "skipped"},
		{"sz399001", "sz399001", "skipped"},
		{"bj899050", "bj899050", "skipped"},
		{"sz112001", "sz112001", "skipped"},
		{"sh122001", "sh122001", "skipped"},
		{"sh155001", "sh155001", "skipped"},
		{"sz118001", "sz118001", "skipped"},
		{"bj900901", "bj900901", "skipped"},
		{"sz510300", "sz510300", "skipped"},
	}
	for i, row := range fixtures {
		cleanupFixtureSQL(t, dao, "INSERT INTO followed_stock (rowid, stock_code, name, cost_price, volume, is_del) VALUES (?, ?, ?, ?, ?, 0)",
			i+1, row.raw, row.raw, 200, 200)
	}
	cleanupFixtureSQL(t, dao, "UPDATE followed_stock SET cost_price = 100, volume = 100 WHERE rowid = 2")
	result := verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 26, FollowedRename: 11, FollowedMergeDelete: 3, FollowedSkipped: 11, FollowedUnrecognized: 1, FollowedConflicts: 2,
	})
	if len(result.FollowedActions) != len(fixtures) {
		t.Fatalf("actions = %d, want %d", len(result.FollowedActions), len(fixtures))
	}
	for i, want := range fixtures {
		action := result.FollowedActions[i]
		if action.Table != "followed_stock" || action.RowID != int64(i+1) || action.FromCode != want.raw || action.ToCode != want.target || action.Action != want.action {
			t.Errorf("action %d = %+v, want %+v", i+1, action, want)
		}
	}
	conflict := result.FollowedActions[0]
	if !conflict.Conflict || conflict.MergeRule != "keep_dst_conflict_recorded" ||
		conflict.Before.CostPrice == nil || *conflict.Before.CostPrice != 200 || conflict.Before.Volume == nil || *conflict.Before.Volume != 200 ||
		conflict.DestinationBefore == nil || conflict.DestinationBefore.CostPrice == nil || *conflict.DestinationBefore.CostPrice != 100 ||
		conflict.DestinationBefore.Volume == nil || *conflict.DestinationBefore.Volume != 100 ||
		conflict.After == nil || conflict.After.CostPrice == nil || *conflict.After.CostPrice != 100 || conflict.After.Volume == nil || *conflict.After.Volume != 100 {
		t.Fatalf("conflict should record both rows and preserve 100/100: %+v", conflict)
	}
	rows := cleanupFixtureRows(t, dao, "followed_stock")
	var got, want []string
	for _, row := range rows {
		got = append(got, row["stock_code"].(string))
	}
	for _, row := range fixtures {
		switch row.action {
		case "unrecognized":
			want = append(want, row.raw)
		case "rename", "skipped":
			want = append(want, row.target)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("followed codes = %v, want %v", got, want)
	}
	var kept FollowedStock
	if err := dao.Raw("SELECT * FROM followed_stock WHERE rowid = 2").Scan(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if kept.Name != "sh600519" || kept.CostPrice != 100 || kept.Volume != 100 {
		t.Fatalf("canonical values were overwritten: %+v", kept)
	}
	verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 23, FollowedSkipped: 22, FollowedUnrecognized: 1,
	})
	if !reflect.DeepEqual(rows, cleanupFixtureRows(t, dao, "followed_stock")) {
		t.Fatal("second run modified rows")
	}
}

func TestCleanupWatchlistFillsZerosAcrossAliases(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock
		(stock_code, name, cost_price, volume, alarm_price, alarm_change_percent, entry_price, take_profit_price, stop_loss_price, is_del) VALUES
		('600519', 'first', 0, 0, 7, -2, 0, 0, 0, 0),
		('600519.SH', 'second', 200, 200, 8, 3, 4, 5, 6, 0),
		('SH600519', 'third', 300, 300, 9, 4, 14, 15, 16, 0)`)
	result := verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 3, FollowedRename: 1, FollowedMergeDelete: 2, FollowedConflicts: 1,
	})
	first, second, third := result.FollowedActions[0], result.FollowedActions[1], result.FollowedActions[2]
	if first.Action != "rename" || second.Action != "merge_delete" || second.MergeRule != "fill_zero_only" ||
		second.Conflict || third.Action != "merge_delete" || !third.Conflict ||
		!reflect.DeepEqual(second.After, third.DestinationBefore) {
		t.Fatalf("alias chain = %+v", result.FollowedActions)
	}
	var rows []FollowedStock
	if err := dao.Raw("SELECT * FROM followed_stock").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].StockCode != "sh600519" || rows[0].Name != "first" ||
		rows[0].CostPrice != 200 || rows[0].Volume != 200 || rows[0].AlarmPrice != 7 ||
		rows[0].AlarmChangePercent != -2 || rows[0].EntryPrice != 4 ||
		rows[0].TakeProfitPrice != 5 || rows[0].StopLossPrice != 6 {
		t.Fatalf("merged row = %+v", rows)
	}
}

func TestCleanupWatchlistFillsNegativeAlarmChangePercent(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock
		(stock_code, name, cost_price, volume, alarm_change_percent, is_del) VALUES
		('sh600519', 'zero alarm', 100, 100, 0, 0),
		('600519', 'negative alias', 0, 0, -2, 0),
		('sh600036', 'null alarm', 50, 100, NULL, 0),
		('600036.SH', 'negative alias 2', 0, 0, -3.5, 0),
		('sh600938', 'positive keep', 20, 200, 4, 0),
		('600938', 'negative ignored', 0, 0, -1, 0)`)
	verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 6, FollowedMergeDelete: 3, FollowedSkipped: 3,
	})
	var rows []FollowedStock
	if err := dao.Raw("SELECT stock_code, alarm_change_percent FROM followed_stock ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 ||
		rows[0].StockCode != "sh600519" || rows[0].AlarmChangePercent != -2 ||
		rows[1].StockCode != "sh600036" || rows[1].AlarmChangePercent != -3.5 ||
		rows[2].StockCode != "sh600938" || rows[2].AlarmChangePercent != 4 {
		t.Fatalf("alarm_change_percent after merge = %+v", rows)
	}
}

func TestCleanupWatchlistPreservesNullIsDelAndActiveAlias(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock (stock_code, name, cost_price, volume, alarm_change_percent, is_del) VALUES
		('sh600519', 'null canonical', 0, 0, NULL, NULL),
		('600519', 'active alias', 100, 200, 0, 0),
		('SH600519', 'second active alias', 0, 0, -2, 0),
		('600938', 'null alias', 50, 50, NULL, NULL)`)
	verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 4, FollowedRename: 1, FollowedMergeDelete: 1, FollowedSkipped: 2,
	})
	var active []FollowedStock
	if err := dao.Raw("SELECT stock_code, cost_price, volume, alarm_change_percent FROM followed_stock WHERE is_del = 0").Scan(&active).Error; err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].StockCode != "sh600519" ||
		active[0].CostPrice != 100 || active[0].Volume != 200 || active[0].AlarmChangePercent != -2 {
		t.Fatalf("active followed rows = %+v", active)
	}
	var nullRows []struct {
		RowID     int64 `gorm:"column:rowid"`
		StockCode string
		CostPrice float64
		Volume    int64
	}
	if err := dao.Raw("SELECT rowid, stock_code, cost_price, volume FROM followed_stock WHERE is_del IS NULL ORDER BY rowid").Scan(&nullRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(nullRows) != 2 || nullRows[0].RowID != 1 || nullRows[0].StockCode != "sh600519" ||
		nullRows[1].RowID != 4 || nullRows[1].StockCode != "600938" || nullRows[1].CostPrice != 50 || nullRows[1].Volume != 50 {
		t.Fatalf("is_del NULL rows = %+v", nullRows)
	}
	verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 3, FollowedSkipped: 3,
	})
}

func TestCleanupWatchlistSoftDeletedFollowedRows(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock (stock_code, name, cost_price, volume, is_del) VALUES
		('600519', 'active', 0, 0, 0),
		('sh600519', 'deleted target', 999, 999, 1),
		('600519.SH', 'deleted alias', 888, 888, 1),
		('600938', 'deleted singleton', 10, 10, 1),
		('hk700', 'active alias', 20, 20, 0),
		('hk00700', 'deleted canonical', 999, 999, 1),
		('hk00700', 'active canonical', 30, 30, 0),
		('600036.SH', 'deleted alias 2', 777, 777, 1),
		('600036', 'active alias 2', 15, 15, 0)`)
	result := verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 9, FollowedRename: 3, FollowedMergeDelete: 4, FollowedSkipped: 2, FollowedConflicts: 1,
	})
	replace, replacedCanonical := result.FollowedActions[0], result.FollowedActions[1]
	drop, merge := result.FollowedActions[2], result.FollowedActions[4]
	replacedAlias, replaceAlias := result.FollowedActions[7], result.FollowedActions[8]
	if replace.Action != "replace_soft_deleted_target" || replace.DestinationBefore == nil || replace.DestinationBefore.RowID != 2 ||
		replace.After == nil || replace.After.RowID != 1 ||
		replacedCanonical.Action != "replaced_by_active_alias" || replacedCanonical.After != nil || replacedCanonical.ReplacedByRowID != 1 ||
		drop.Action != "drop_soft_deleted_duplicate" ||
		merge.Action != "merge_delete" || merge.DestinationBefore == nil || merge.DestinationBefore.RowID != 7 ||
		replacedAlias.Action != "replaced_by_active_alias" || replacedAlias.After != nil || replacedAlias.ReplacedByRowID != 9 ||
		replaceAlias.Action != "replace_soft_deleted_target" || replaceAlias.DestinationBefore == nil || replaceAlias.DestinationBefore.RowID != 8 ||
		replaceAlias.DestinationBefore.StockCode != "600036.SH" || replaceAlias.After == nil || replaceAlias.After.RowID != 9 {
		t.Fatalf("soft deletion actions = %+v", result.FollowedActions)
	}
	var rows []struct {
		RowID int64 `gorm:"column:rowid"`
		FollowedStock
	}
	if err := dao.Raw("SELECT rowid, * FROM followed_stock ORDER BY rowid").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || rows[0].RowID != 1 || rows[0].StockCode != "sh600519" || rows[0].Name != "active" ||
		rows[0].IsDel != 0 || rows[0].CostPrice != 0 || rows[0].Volume != 0 ||
		rows[1].RowID != 4 || rows[1].StockCode != "sh600938" || rows[1].IsDel != 1 ||
		rows[2].RowID != 6 || rows[2].IsDel != 1 || rows[3].RowID != 7 || rows[3].CostPrice != 30 ||
		rows[4].RowID != 9 || rows[4].StockCode != "sh600036" || rows[4].IsDel != 0 || rows[4].CostPrice != 15 {
		t.Fatalf("followed rows = %+v", rows)
	}
}

func TestCleanupWatchlistCrossExchangePairsAndZeroSecID(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock (stock_code, name, cost_price, volume, is_del) VALUES
		('sh123027', '14首创02', 101, 10, 0),
		('sz123027', '蓝晓转债', 125, 20, 0),
		('0.112002', '08中联债', 98, 5, 0),
		('0.920001', '北交secid', 10, 100, 0)`)
	cleanupFixtureSQL(t, dao, `INSERT INTO group_stock_info (id, group_id, stock_code, deleted_at) VALUES
		(1, 1, 'sh123027', NULL),
		(2, 1, 'sz123027', NULL),
		(3, 1, '0.112002', NULL)`)
	result := verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		FollowedTotal: 4, FollowedRename: 1, FollowedSkipped: 2, FollowedUnrecognized: 1,
		GroupTotal: 3, GroupSkipped: 2, GroupUnrecognized: 1,
	})
	if result.FollowedActions[0].Action != "skipped" || result.FollowedActions[1].Action != "skipped" ||
		result.FollowedActions[2].Action != "unrecognized" || result.FollowedActions[3].Action != "rename" ||
		result.FollowedActions[3].ToCode != "bj920001" ||
		result.GroupActions[0].Action != "skipped" || result.GroupActions[1].Action != "skipped" ||
		result.GroupActions[2].Action != "unrecognized" {
		t.Fatalf("unexpected cross-exchange/secid actions = %+v / %+v", result.FollowedActions, result.GroupActions)
	}
	var followed []FollowedStock
	if err := dao.Raw("SELECT stock_code, cost_price, volume FROM followed_stock ORDER BY rowid").Scan(&followed).Error; err != nil {
		t.Fatal(err)
	}
	if len(followed) != 4 ||
		followed[0].StockCode != "sh123027" || followed[0].CostPrice != 101 || followed[0].Volume != 10 ||
		followed[1].StockCode != "sz123027" || followed[1].CostPrice != 125 || followed[1].Volume != 20 ||
		followed[2].StockCode != "0.112002" || followed[2].CostPrice != 98 || followed[2].Volume != 5 ||
		followed[3].StockCode != "bj920001" || followed[3].CostPrice != 10 || followed[3].Volume != 100 {
		t.Fatalf("followed rows after cleanup = %+v", followed)
	}
	var groups []GroupStock
	if err := dao.Raw("SELECT id, group_id, stock_code FROM group_stock_info ORDER BY id").Scan(&groups).Error; err != nil {
		t.Fatal(err)
	}
	if len(groups) != 3 || groups[0].StockCode != "sh123027" || groups[1].StockCode != "sz123027" || groups[2].StockCode != "0.112002" {
		t.Fatalf("group rows after cleanup = %+v", groups)
	}
}

func TestCleanupWatchlistGroupScopeAndSoftDeletes(t *testing.T) {
	dao := cleanupFixture(t)
	cleanupFixtureSQL(t, dao, `INSERT INTO group_stock_info (id, group_id, stock_code, deleted_at) VALUES
		(1, 1, '600519', NULL),
		(2, 1, 'sh600519', NULL),
		(3, 2, '600519', NULL),
		(4, 2, '600519.SH', NULL),
		(5, 3, '600519', NULL),
		(6, 3, 'sh600519', '2026-11-01'),
		(7, 3, '600519.SH', '2026-11-01'),
		(8, 4, '600519', '2026-11-01'),
		(9, 4, '600519.SH', '2026-11-01'),
		(10, 4, '600519.SH', NULL),
		(11, 4, 'SH600519', NULL),
		(12, 4, 'NOT_A_CODE', NULL),
		(13, 4, 'sz112001', NULL)`)
	result := verifyCleanupPlanAndExecution(t, dao, WatchlistCleanupSummary{
		GroupTotal: 13, GroupRename: 4, GroupDeleteDuplicate: 5, GroupSkipped: 3, GroupUnrecognized: 1,
	})
	wantActions := []string{"delete_duplicate", "skipped", "rename", "delete_duplicate", "rename", "skipped",
		"drop_soft_deleted_duplicate", "rename", "drop_soft_deleted_duplicate", "rename", "delete_duplicate", "unrecognized", "skipped"}
	wantGroups := []int{1, 1, 2, 2, 3, 3, 3, 4, 4, 4, 4, 4, 4}
	if len(result.GroupActions) != len(wantActions) {
		t.Fatalf("group action count = %d, want %d", len(result.GroupActions), len(wantActions))
	}
	for i, action := range result.GroupActions {
		if action.Table != "group_stock_info" || action.ID != int64(i+1) || action.GroupID != wantGroups[i] || action.Action != wantActions[i] {
			t.Errorf("group action %d = %+v, want %q in group %d", i+1, action, wantActions[i], wantGroups[i])
		}
	}
	type groupState struct {
		ID        int64
		GroupID   int
		StockCode string
		Deleted   bool
	}
	var got []groupState
	if err := dao.Raw("SELECT id, group_id, stock_code, deleted_at IS NOT NULL AS deleted FROM group_stock_info ORDER BY id").Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := []groupState{
		{2, 1, "sh600519", false}, {3, 2, "sh600519", false}, {5, 3, "sh600519", false},
		{6, 3, "sh600519", true}, {8, 4, "sh600519", true}, {10, 4, "sh600519", false}, {12, 4, "NOT_A_CODE", false}, {13, 4, "sz112001", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("group rows = %+v, want %+v", got, want)
	}
}

func TestCleanupWatchlistRollsBackOnGroupDeleteFailure(t *testing.T) {
	for _, tc := range []struct{ name, raise, wantError string }{
		{"sql error", "RAISE(ABORT, 'injected')", "injected"},
		{"zero rows", "RAISE(IGNORE)", "affected 0 rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dao := cleanupFixture(t)
			cleanupFixtureSQL(t, dao, `INSERT INTO followed_stock (stock_code, cost_price, volume, is_del) VALUES
				('600519', 200, 200, 0), ('sh600519', 0, 0, 0), ('600938.SH', 1, 2, 0)`)
			cleanupFixtureSQL(t, dao, `INSERT INTO group_stock_info (stock_code, group_id) VALUES
				('600938.SH', 1), ('sh600519', 1), ('600519', 1)`)
			cleanupFixtureSQL(t, dao, "CREATE TRIGGER reject_group_delete BEFORE DELETE ON group_stock_info BEGIN SELECT "+tc.raise+"; END")
			followed := cleanupFixtureRows(t, dao, "followed_stock")
			groups := cleanupFixtureRows(t, dao, "group_stock_info")
			if report, err := ExecuteWatchlistCleanup(dao); err == nil || !strings.Contains(err.Error(), tc.wantError) || report.Executed || report.Mode == "execute" {
				t.Fatalf("expected uncommitted report and error containing %q, got %q/%t, %v", tc.wantError, report.Mode, report.Executed, err)
			}
			if !reflect.DeepEqual(followed, cleanupFixtureRows(t, dao, "followed_stock")) ||
				!reflect.DeepEqual(groups, cleanupFixtureRows(t, dao, "group_stock_info")) {
				t.Fatal("failed transaction left database changes")
			}
		})
	}
}

func TestCleanupWatchlistReturnsReadErrors(t *testing.T) {
	for _, table := range []string{"followed_stock", "group_stock_info"} {
		t.Run(table, func(t *testing.T) {
			dao := cleanupFixture(t)
			if err := dao.Migrator().DropTable(table); err != nil {
				t.Fatal(err)
			}
			if _, err := PlanWatchlistCleanup(dao); err == nil || !strings.Contains(err.Error(), table) {
				t.Fatalf("plan read error = %v", err)
			}
			if _, err := ExecuteWatchlistCleanup(dao); err == nil || !strings.Contains(err.Error(), table) {
				t.Fatalf("execute read error = %v", err)
			}
		})
	}
}
