package data

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
)

// 真实库探针：默认跳过，只有显式给出 GO_STOCK_TEST_DB 时才跑。
// 用来确认两个只读接口在真实存量数据上能出数（形状、日期、板块数、5 分钟格）。
//
//	GO_STOCK_TEST_DB=<stock.db 的副本> go test ./backend/data -run TestRealDB -v
func TestRealDBIntradayPulseAndBoardFlowLines(t *testing.T) {
	testsupport.RequireEnvDB(t, "GO_STOCK_TEST_DB")

	pulse := GetIntradayPulse()
	if pulse.Error != "" {
		t.Fatalf("GetIntradayPulse 失败：%s", pulse.Error)
	}
	if pulse.TradeDate == "" || len(pulse.Today) == 0 {
		t.Fatalf("没有盘中留存可读：%+v", pulse)
	}
	t.Logf("pulse: today=%s(%d 行) prev=%s(%d 行) phase=%s",
		pulse.TradeDate, len(pulse.Today), pulse.PrevDate, len(pulse.Prev), pulse.Phase)

	for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
		lines := capability.ReadBoardFlowLines(db.Dao, kind, 8)
		if lines.Error != "" {
			t.Fatalf("%s 线族失败：%s", kind, lines.Error)
		}
		if len(lines.Times) != 48 {
			t.Fatalf("%s 时间格应为 48 个，实际 %d", kind, len(lines.Times))
		}
		if len(lines.Inflow) == 0 && len(lines.Outflow) == 0 {
			t.Fatalf("%s 没有可画的板块：%s", kind, lines.Note)
		}
		if lines.Total == 0 {
			t.Fatalf("%s 板块总数为 0", kind)
		}
		for _, side := range [][]capability.BoardFlowLine{lines.Inflow, lines.Outflow} {
			for _, line := range side {
				if len(line.Values) != len(lines.Times) {
					t.Fatalf("%s %s 的 values 长度 %d 与 times %d 不一致", kind, line.Code, len(line.Values), len(lines.Times))
				}
			}
		}
		first := lines.Inflow
		if len(first) == 0 {
			first = lines.Outflow
		}
		filled := 0
		for _, v := range first[0].Values {
			if v != nil {
				filled++
			}
		}
		t.Logf("%s: date=%s total=%d inflow=%d outflow=%d 首位=%s(%s) last=%.2f streak=%d 有值格=%d/48",
			kind, lines.Date, lines.Total, len(lines.Inflow), len(lines.Outflow),
			first[0].Name, first[0].Code, first[0].Last, first[0].Streak, filled)
	}
}
