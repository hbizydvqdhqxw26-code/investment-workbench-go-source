package main

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
)

// 对账汇总：一致的天只计数；成员差异、连板差异、取不到、连板未知分别计数，非一致的天原样列出。
func TestListReconcileReportCounts(t *testing.T) {
	diffs := []pools.ListDiff{
		{Date: "2026-12-01"},
		{Date: "2026-12-02", OnlyTHS: map[string][]string{"zb": {"sh600009"}}},
		{Date: "2026-12-03", BoardDiff: []pools.BoardDiff{{Code: "sh600001", Computed: 2}}},
		{Date: "2026-12-04", Error: "盘后包不可用"},
		{Date: "2026-12-05", BoardUnknown: []string{"sh600002"}},
	}
	r := listReconcileReport("2026-12-05", diffs)
	if r["days"] != 5 || r["matched_days"] != 2 || r["member_diff_days"] != 1 || r["board_diff_days"] != 1 ||
		r["error_days"] != 1 || r["board_unknown"] != 1 || len(r["days_not_matched"].([]pools.ListDiff)) != 4 {
		t.Fatal(r)
	}
}
