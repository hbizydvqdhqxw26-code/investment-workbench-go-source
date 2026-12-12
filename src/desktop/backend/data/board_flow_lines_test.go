package data

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
)

func TestGetBoardFlowLinesBucketsRanksAndStreaks(t *testing.T) {
	setupFundFlowTables(t)
	// 2026-11-17 周二为交易日；开盘前那一次是上一交易日的值，不能算进当天。
	addBKSnap(t, "BK0001", 9999, "2026-11-17 08:50:00")
	addBKSnap(t, "BK0001", 100, "2026-11-17 09:30:20")
	addBKSnap(t, "BK0001", 200, "2026-11-17 09:35:00")
	addBKSnap(t, "BK0001", 300, "2026-11-17 09:35:30")
	addBKSnap(t, "BK0001", 400, "2026-11-17 11:30:00")
	addBKSnap(t, "BK0001", 450, "2026-11-17 15:00:30") // 收盘后的终值
	addBKSnap(t, "BK0002", -50, "2026-11-17 10:00:00")
	addBKSnap(t, "BK0002", -80, "2026-11-17 15:00:30")
	// 次日开盘前采到的是 11-17 的收盘值：不能把 11-18 当成最新一天。
	addBKSnap(t, "BK0001", 450, "2026-11-18 08:50:00")
	addBKSnap(t, "BK0002", -80, "2026-11-18 08:50:00")
	if err := db.Dao.Create(&[]models.FundFlowDaily{
		{BoardType: FundFlowBoardIndustry, Code: "BK0001", Name: "BK0001名", TradeDate: "2026-11-16", NetInflow: 10},
		{BoardType: FundFlowBoardIndustry, Code: "BK0001", Name: "BK0001名", TradeDate: "2026-11-17", NetInflow: 80},
		{BoardType: FundFlowBoardIndustry, Code: "BK0002", Name: "BK0002名", TradeDate: "2026-11-17", NetInflow: -80},
	}).Error; err != nil {
		t.Fatalf("写日度值失败：%v", err)
	}

	got := capability.ReadBoardFlowLines(db.Dao, "industry", 8)
	if got.Error != "" {
		t.Fatalf("读取失败：%s", got.Error)
	}
	if got.Kind != FundFlowBoardIndustry || got.Date != "2026-11-17" {
		t.Fatalf("日期不对：%+v", got)
	}
	if got.FetchedAt != "2026-11-17 15:00:30" {
		t.Fatalf("fetched_at 应是当天最后一个竞价窗快照，实际 %s", got.FetchedAt)
	}
	if len(got.Times) != 48 || got.Times[0] != "09:35" || got.Times[47] != "15:00" {
		t.Fatalf("时间格不对：%v", got.Times)
	}
	if got.Total != 2 {
		t.Fatalf("应统计到 2 个板块，实际 %d", got.Total)
	}
	if len(got.Inflow) != 1 || len(got.Outflow) != 1 {
		t.Fatalf("流入流出各应 1 条：in=%d out=%d", len(got.Inflow), len(got.Outflow))
	}
	line := got.Inflow[0]
	if line.Code != "BK0001" || line.Last != 450 {
		t.Fatalf("流入线不对：%+v", line)
	}
	if line.Values[0] == nil || *line.Values[0] != 200 {
		t.Fatalf("09:35 应是该格最后一条快照 200，实际 %v", line.Values[0])
	}
	if line.Values[1] == nil || *line.Values[1] != 300 {
		t.Fatalf("09:40 应是 300，实际 %v", line.Values[1])
	}
	if line.Values[5] != nil {
		t.Fatalf("10:05 这一格没有快照，应为 null，实际 %v", *line.Values[5])
	}
	if line.Values[23] == nil || *line.Values[23] != 400 {
		t.Fatalf("11:30 应是 400，实际 %v", line.Values[23])
	}
	if line.Values[47] == nil || *line.Values[47] != 450 {
		t.Fatalf("15:00 应是收盘后的终值 450，实际 %v", line.Values[47])
	}
	if line.Streak != 2 {
		t.Fatalf("BK0001 连续流入应为 2 天，实际 %d", line.Streak)
	}
	if out := got.Outflow[0]; out.Code != "BK0002" || out.Last != -80 || out.Values[47] == nil || *out.Values[47] != -80 {
		t.Fatalf("流出线不对：%+v", out)
	}
	if out := got.Outflow[0]; out.Streak != -1 {
		t.Fatalf("BK0002 只有今天一天流出，应为 -1，实际 %d", out.Streak)
	}
}

func TestGetBoardFlowLinesEmpty(t *testing.T) {
	setupFundFlowTables(t)
	got := capability.ReadBoardFlowLines(db.Dao, "concept", 8)
	if got.Error != "" {
		t.Fatalf("空库不该报错：%s", got.Error)
	}
	if got.Note == "" || len(got.Inflow) != 0 || len(got.Outflow) != 0 {
		t.Fatalf("空库应给空数组与说明：%+v", got)
	}
}

func TestGetBoardFlowLinesUnknownKindFallsBackToIndustry(t *testing.T) {
	setupFundFlowTables(t)
	got := capability.ReadBoardFlowLines(db.Dao, "nope", 0)
	if got.Error != "" {
		t.Fatalf("未知 kind 不该报错：%s", got.Error)
	}
	if got.Kind != FundFlowBoardIndustry {
		t.Fatalf("未知 kind 应退回 industry，实际 %s", got.Kind)
	}
}
