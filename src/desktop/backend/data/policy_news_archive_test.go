package data

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
)

func TestPolicyArchiveDueUsesMarker(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	prev := policyArchiveMarkerPath
	policyArchiveMarkerPath = func() string { return marker }
	t.Cleanup(func() { policyArchiveMarkerPath = prev })

	now := time.Date(2026, 11, 14, 12, 0, 0, 0, TradingLocation)
	if !PolicyArchiveDue(now) {
		t.Fatal("从未归档过应补一轮")
	}
	writePolicyArchiveMarker(time.Date(2026, 11, 14, 8, 25, 0, 0, TradingLocation))
	if PolicyArchiveDue(now) {
		t.Fatal("08:20 那轮已完成，12:00 启动不应再补")
	}
	if !PolicyArchiveDue(time.Date(2026, 11, 14, 19, 0, 0, 0, TradingLocation)) {
		t.Fatal("错过 18:20 那轮，19:00 启动应补一轮")
	}
}

func TestPolicyArchiveCronMatchesSlots(t *testing.T) {
	fields := strings.Fields(strings.TrimPrefix(PolicyArchiveCron, "CRON_TZ=Asia/Shanghai "))
	if len(fields) != 6 || fields[0] != "0" {
		t.Fatalf("cron 形状不对：%q", PolicyArchiveCron)
	}
	var hours []string
	for _, slot := range capability.PolicyArchiveSlots {
		if fmt.Sprint(slot%60) != fields[1] {
			t.Fatalf("归档时刻 %d 的分钟与 cron 的 %s 不一致", slot, fields[1])
		}
		hours = append(hours, fmt.Sprint(slot/60))
	}
	if strings.Join(hours, ",") != fields[2] {
		t.Fatalf("归档时刻的小时 %v 与 cron 的 %s 不一致", hours, fields[2])
	}
}
