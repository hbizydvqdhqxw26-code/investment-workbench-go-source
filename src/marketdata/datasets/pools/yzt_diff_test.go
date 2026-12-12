package pools

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 同花顺拼出的昨涨停与东财昨涨停名单的差异，原因由当日 / 前一日盘后包直接给出，不交给人判断。
func TestYZTDiffReasonsComeFromTradingStatus(t *testing.T) {
	ours := []market.PoolStock{{Code: "600001"}, {Code: "000002"}, {Code: "300009"}}
	theirs := []market.PoolStock{
		{Code: "600001"},
		{Code: "600003", Name: "今天停牌"},
		{Code: "000004", Name: "今天复牌"},
		{Code: "830005", Name: "北交所"},
		{Code: "600006", Name: "说不清"},
	}
	today := map[string]bool{"sh600001": true, "sz000002": true, "sz300009": true, "sz000004": true, "sh600006": true}
	prev := map[string]bool{"sh600001": true, "sz000002": true, "sz300009": true, "sh600003": true, "sh600006": true}
	got := map[string]YZTDiffReason{}
	for _, d := range diffYZT(ours, theirs, today, prev) {
		got[d.Code+"|"+d.OnlyIn] = d.Reason
	}
	want := map[string]YZTDiffReason{
		"000002|" + SourceTHS:       YZTUnexplained,
		"300009|" + SourceTHS:       YZTUnexplained,
		"600003|" + SourceEastmoney: YZTSuspendedToday,
		"000004|" + SourceEastmoney: YZTResumedToday,
		"830005|" + SourceEastmoney: YZTBeijing,
		"600006|" + SourceEastmoney: YZTUnexplained,
	}
	if len(got) != len(want) {
		t.Fatalf("diff = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s reason = %q, want %q (all %v)", k, got[k], v, got)
		}
	}
}
