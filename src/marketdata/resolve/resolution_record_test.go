package resolve

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// 兜底链上探到却缺的键：结果完整时只留在 Inputs，不进 NeedOnline；结果不完整时照实列出。
func TestResolutionReportNeedOnlineFollowsResult(t *testing.T) {
	probe := Key{Dataset: "raw.tdx.day", Date: "2026-11-02"}
	used := Key{Dataset: "kline", Subject: "sh600519", Date: "2026-11-06"}
	for _, tc := range []struct {
		status string
		want   int
	}{{contract.StatusOK, 0}, {contract.StatusPartial, 1}, {"", 1}} {
		ctx, record := WithResolutionRecord(context.Background())
		RecordInput(ctx, probe, InputMissing)
		RecordInput(ctx, used, InputFinalized)
		if tc.status != "" {
			RecordResult(ctx, tc.status)
		}
		report := record.Report()
		if len(report.Inputs) != 2 || len(report.NeedOnline) != tc.want || report.ResultStatus != tc.status {
			t.Fatalf("status %q: %+v", tc.status, report)
		}
	}
}
