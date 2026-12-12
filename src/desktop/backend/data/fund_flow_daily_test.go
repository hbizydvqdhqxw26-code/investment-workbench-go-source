package data

import (
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
)

func setupFundFlowTables(t *testing.T) {
	t.Helper()
	testsupport.TempDB(t)
	installFixedTradingCalendar(t)
	if err := db.Dao.AutoMigrate(&models.BKFundFlow{}, &models.ConceptFundFlow{}, &models.FundFlowDaily{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
}

func addBKSnap(t *testing.T, code string, inflow int64, snap string) {
	t.Helper()
	if err := db.Dao.Create(&models.BKFundFlow{Code: code, Name: code + "名", NetInflow: inflow, SnapTime: snap}).Error; err != nil {
		t.Fatalf("写快照失败：%v", err)
	}
}

func dailyRow(t *testing.T, boardType, code, date string) (models.FundFlowDaily, bool) {
	t.Helper()
	var rows []models.FundFlowDaily
	if err := db.Dao.Where("board_type = ? AND code = ? AND trade_date = ?", boardType, code, date).Find(&rows).Error; err != nil {
		t.Fatalf("读日度行失败：%v", err)
	}
	if len(rows) > 1 {
		t.Fatalf("%s %s %s 有 %d 行日度值，应唯一", boardType, code, date, len(rows))
	}
	if len(rows) == 0 {
		return models.FundFlowDaily{}, false
	}
	return rows[0], true
}

func TestRollupFundFlowDailyTakesLastSnapshotPerTradingDay(t *testing.T) {
	setupFundFlowTables(t)
	// 2026-11-12 周四、11-13 周五为交易日，11-14 周六不是。
	addBKSnap(t, "BK0001", 999, "2026-11-12 08:50:00") // 开盘前：上一交易日的累计值，不能算进 11-12
	addBKSnap(t, "BK0001", 100, "2026-11-12 10:00:00")
	addBKSnap(t, "BK0001", 300, "2026-11-12 15:00:30") // 收盘后最后一次 → 终值
	addBKSnap(t, "BK0001", 50, "2026-11-13 11:00:00")  // 当天只采到盘中
	addBKSnap(t, "BK0001", 777, "2026-11-14 10:00:00") // 周六启动时采到的旧值
	addBKSnap(t, "BK0002", -20, "2026-11-12 14:59:00")
	addBKSnap(t, "BK0003", 888, "2026-11-13 09:10:00") // 当天只有开盘前那一次：不知道当天的值

	n, err := RollupFundFlowDaily(FundFlowBoardIndustry)
	if err != nil {
		t.Fatalf("汇总失败：%v", err)
	}
	if n != 3 {
		t.Fatalf("应写入 3 行日度值，实际 %d", n)
	}

	got, ok := dailyRow(t, FundFlowBoardIndustry, "BK0001", "2026-11-12")
	if !ok || got.NetInflow != 300 || got.LastSnapTime != "2026-11-12 15:00:30" || !got.Complete || got.Name != "BK0001名" {
		t.Fatalf("BK0001 11-12 应取收盘后的 300 并标终值，实际 %+v（存在=%v）", got, ok)
	}
	got, ok = dailyRow(t, FundFlowBoardIndustry, "BK0001", "2026-11-13")
	if !ok || got.NetInflow != 50 || got.Complete {
		t.Fatalf("BK0001 11-13 只有盘中值 50，不应标终值，实际 %+v（存在=%v）", got, ok)
	}
	if _, ok := dailyRow(t, FundFlowBoardIndustry, "BK0003", "2026-11-13"); ok {
		t.Fatal("只有开盘前快照的那天不应生成日度值")
	}
	if _, ok := dailyRow(t, FundFlowBoardIndustry, "BK0001", "2026-11-14"); ok {
		t.Fatal("周六不是交易日，不应生成日度值")
	}
	got, ok = dailyRow(t, FundFlowBoardIndustry, "BK0002", "2026-11-12")
	if !ok || got.NetInflow != -20 || got.Complete {
		t.Fatalf("BK0002 11-12 应为 -20 且不是终值（14:59 采集），实际 %+v（存在=%v）", got, ok)
	}
}

func TestRollupFundFlowDailyIsIdempotentAndOnlyMovesForward(t *testing.T) {
	setupFundFlowTables(t)
	addBKSnap(t, "BK0001", 100, "2026-11-12 10:00:00")
	if _, err := RollupFundFlowDaily(FundFlowBoardIndustry); err != nil {
		t.Fatalf("首次汇总失败：%v", err)
	}
	if n, err := RollupFundFlowDaily(FundFlowBoardIndustry); err != nil || n != 0 {
		t.Fatalf("重复汇总不应改动任何行，实际 n=%d err=%v", n, err)
	}

	addBKSnap(t, "BK0001", 250, "2026-11-12 15:00:10")
	if _, err := RollupFundFlowDaily(FundFlowBoardIndustry); err != nil {
		t.Fatalf("再次汇总失败：%v", err)
	}
	got, _ := dailyRow(t, FundFlowBoardIndustry, "BK0001", "2026-11-12")
	if got.NetInflow != 250 || !got.Complete {
		t.Fatalf("更晚的快照应更新日度值，实际 %+v", got)
	}

	// 盘中快照已清理、只剩较早的快照时，日度值不能被旧值覆盖回去。
	if err := db.Dao.Exec("DELETE FROM bk_fund_flow WHERE snap_time = ?", "2026-11-12 15:00:10").Error; err != nil {
		t.Fatalf("删快照失败：%v", err)
	}
	if _, err := RollupFundFlowDaily(FundFlowBoardIndustry); err != nil {
		t.Fatalf("第三次汇总失败：%v", err)
	}
	got, _ = dailyRow(t, FundFlowBoardIndustry, "BK0001", "2026-11-12")
	if got.NetInflow != 250 || got.LastSnapTime != "2026-11-12 15:00:10" {
		t.Fatalf("日度值被更早的快照覆盖了：%+v", got)
	}
}

func TestCleanOldDataKeepsDailyValuesAfterDeletingSnapshots(t *testing.T) {
	setupFundFlowTables(t)
	old, _, err := SessionDate(time.Now().AddDate(0, 0, -10))
	if err != nil {
		t.Fatalf("定位历史交易日失败：%v", err)
	}
	oldDate := old.Format(time.DateOnly)
	addBKSnap(t, "BK0001", 100, oldDate+" 10:00:00")
	addBKSnap(t, "BK0001", 120, oldDate+" 15:00:05")
	if err := db.Dao.Create(&models.ConceptFundFlow{Code: "BK1001", Name: "概念", NetInflow: -5, SnapTime: oldDate + " 15:00:05"}).Error; err != nil {
		t.Fatalf("写概念快照失败：%v", err)
	}

	if deleted := NewBKFundFlowApi().CleanOldData(3); deleted != 2 {
		t.Fatalf("应删掉 2 条旧的板块盘中快照，实际 %d", deleted)
	}
	if deleted := NewConceptFundFlowApi().CleanOldData(3); deleted != 1 {
		t.Fatalf("应删掉 1 条旧的概念盘中快照，实际 %d", deleted)
	}
	if got, ok := dailyRow(t, FundFlowBoardIndustry, "BK0001", oldDate); !ok || got.NetInflow != 120 || !got.Complete {
		t.Fatalf("板块日度值应在清理后保留为 120，实际 %+v（存在=%v）", got, ok)
	}
	if got, ok := dailyRow(t, FundFlowBoardConcept, "BK1001", oldDate); !ok || got.NetInflow != -5 {
		t.Fatalf("概念日度值应在清理后保留为 -5，实际 %+v（存在=%v）", got, ok)
	}
}

func TestCleanOldDataSkipsDeletionWhenRollupFails(t *testing.T) {
	setupFundFlowTables(t)
	if err := db.Dao.Migrator().DropTable(&models.FundFlowDaily{}); err != nil {
		t.Fatalf("删日度表失败：%v", err)
	}
	old, _, err := SessionDate(time.Now().AddDate(0, 0, -10))
	if err != nil {
		t.Fatalf("定位历史交易日失败：%v", err)
	}
	addBKSnap(t, "BK0001", 100, old.Format(time.DateOnly)+" 10:00:00")

	if deleted := NewBKFundFlowApi().CleanOldData(3); deleted != 0 {
		t.Fatalf("汇总失败时不应删除任何快照，实际删了 %d", deleted)
	}
	var count int64
	db.Dao.Model(&models.BKFundFlow{}).Count(&count)
	if count != 1 {
		t.Fatalf("快照应原样保留，实际剩 %d 条", count)
	}
}

// 今天还没有采集时，分时与榜单回退到最近一个有采集的交易日；历史空日期仍按空表返回。
func TestFundFlowQueriesFallBackToLastCollectedDay(t *testing.T) {
	setupFundFlowTables(t)
	today := time.Now().In(TradingLocation).Format(time.DateOnly)
	last := time.Now().In(TradingLocation).AddDate(0, 0, -1).Format(time.DateOnly)
	addBKSnap(t, "BK0742", 100, last+" 09:35:00")
	addBKSnap(t, "BK0742", 200, last+" 15:00:00")
	// 今天只有盘后补采行（00:30）：不是分时数据，不能当成"今天已经有采集"
	addBKSnap(t, "BK0742", 50, today+" 00:30:00")
	if err := db.Dao.Create(&models.ConceptFundFlow{Code: "BK0742", Name: "创业板综", NetInflow: 300, SnapTime: last + " 10:00:00"}).Error; err != nil {
		t.Fatalf("写概念快照失败：%v", err)
	}

	points, err := NewBKFundFlowApi().GetBKFundFlowListByDate("BK0742", today)
	if err != nil || len(points) != 2 {
		t.Fatalf("板块分时未回退：points=%d err=%v", len(points), err)
	}
	if got := fundFlowSnapDay(points[0].SnapTime); got != last {
		t.Fatalf("板块分时回退到了 %s，应为 %s", got, last)
	}

	top, err := NewBKFundFlowApi().GetBKFundFlowTopListByDate(today, 20)
	if err != nil || len(top) != 1 || top[0].SnapTime != last+" 15:00:00" {
		t.Fatalf("板块榜单未回退到最近一份：rows=%d err=%v", len(top), err)
	}

	cpoints, err := NewConceptFundFlowApi().GetConceptFundFlowListByDate("BK0742", today)
	if err != nil || len(cpoints) != 1 || fundFlowSnapDay(cpoints[0].SnapTime) != last {
		t.Fatalf("概念分时未回退：points=%d err=%v", len(cpoints), err)
	}
	ctop, err := NewConceptFundFlowApi().GetConceptFundFlowTopListByDate(today, 20)
	if err != nil || len(ctop) != 1 || fundFlowSnapDay(ctop[0].SnapTime) != last {
		t.Fatalf("概念榜单未回退：rows=%d err=%v", len(ctop), err)
	}

	old, err := NewBKFundFlowApi().GetBKFundFlowListByDate("BK0742", "2020-01-02")
	if err != nil || len(old) != 0 {
		t.Fatalf("历史空日期不应回退：points=%d err=%v", len(old), err)
	}

	// 今天有盘中行之后就不再回退
	addBKSnap(t, "BK0742", 400, today+" 09:35:00")
	todayPoints, err := NewBKFundFlowApi().GetBKFundFlowListByDate("BK0742", today)
	if err != nil || len(todayPoints) != 1 || fundFlowSnapDay(todayPoints[0].SnapTime) != today {
		t.Fatalf("今天有盘中数据时不该回退：points=%d err=%v", len(todayPoints), err)
	}
}

// installFixedTradingCalendar 固定交易日判定：默认套件不查节假日接口。
// 样例日期 11-09/10/11 连续，前一日与近 3 个交易日与真实日历一致。
func installFixedTradingCalendar(t *testing.T) {
	t.Helper()
	prev := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday, "", nil
	}
	market.ClearCalendarFailure()
	t.Cleanup(func() { market.TradingDayLookup = prev })
}
