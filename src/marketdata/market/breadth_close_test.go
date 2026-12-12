package market

import (
	"strings"
	"testing"
	"time"
)

func TestBreadthCloseQuality(t *testing.T) {
	now := time.Date(2026, 11, 13, 15, 31, 0, 0, TradingLocation)
	price, up, down, flat := 10.0, 1.0, -1.0, 0.0
	closeAt := time.Date(2026, 11, 13, 15, 0, 0, 0, TradingLocation)
	rows := []MarketSnapshotRow{
		{Price: &price, ChangePct: &up, ts: closeAt.Unix()},
		{Price: &price, ChangePct: &down, ts: closeAt.Add(-time.Hour).Unix()},
		{Price: &price, ChangePct: &flat, ts: closeAt.AddDate(0, 0, -1).Unix()},
	}
	partial, err := marketBreadthCloseForDay(now, now.Add(time.Second), rows, 4, "", "沿用代码表")
	if err != nil || partial.Status != "partial" || partial.Phase != "mixed" || partial.Sample != 2 || partial.Up != 1 || partial.Down != 1 || partial.Flat != 0 ||
		partial.Universe != 4 || partial.Quoted != 2 || !strings.Contains(partial.Note, "沿用代码表") {
		t.Fatalf("partial capture: %+v / %v", partial, err)
	}
	if partial.AsOf != "2026-11-13 15:00:00" || partial.FetchedAt != "2026-11-13 15:31:01" {
		t.Fatalf("partial times: %+v", partial)
	}

	rows[1].ts, rows[2].ts = closeAt.Unix(), closeAt.Unix()
	full, err := marketBreadthCloseForDay(now, now.Add(2*time.Second), rows, len(rows), "", "")
	if err != nil || full.Status != "ok" || full.Phase != "close" || full.Sample != 3 || full.Flat != 1 {
		t.Fatalf("full capture: %+v / %v", full, err)
	}
	if full.Source != closeBreadthProvider || full.FetchedAt != "2026-11-13 15:31:02" {
		t.Fatalf("full source / time: %+v", full)
	}

	for _, when := range []time.Time{now.AddDate(0, 0, -1), now.AddDate(0, 0, 1)} {
		if _, err := marketBreadthCloseForDay(when, now, rows, 3, "", ""); err == nil {
			t.Errorf("accepted different-day capture %s", when)
		}
	}
	if InBreadthCloseCaptureWindow(now.Add(-time.Second)) || !InBreadthCloseCaptureWindow(now.UTC()) ||
		InBreadthCloseCaptureWindow(now.AddDate(0, 0, 1)) {
		t.Fatal("close capture window must follow Shanghai weekday and session")
	}
}

// 公开证券名单种子是常规口径提示，不算缺项：≥90% 有效样本到达收盘时点即判为完整收盘。
func TestBreadthCloseAcceptsSeededUniverseNote(t *testing.T) {
	// 验证 >=90% 收盘样本 + SeededUniverseNote 判定为完整收盘（Status=ok, Phase=close）
	closeNow := time.Date(2026, 11, 20, 15, 31, 0, 0, TradingLocation)
	closeAt := time.Date(2026, 11, 20, 15, 0, 0, 0, TradingLocation)
	pVal, chg := 10.0, 1.0
	rows := make([]MarketSnapshotRow, 20)
	for i := range rows {
		ts := closeAt.Unix()
		if i == 0 {
			ts = closeAt.Add(-30 * time.Minute).Unix() // 1/20 = 5% 冷门股早于收盘，95% 已收盘
		}
		rows[i] = MarketSnapshotRow{Code: "sh600000", Price: &pVal, ChangePct: &chg, ts: ts}
	}
	bc, err := marketBreadthCloseForDay(closeNow, closeNow.Add(time.Second), rows, len(rows), "", SeededUniverseNote)
	if err != nil || bc.Status != "ok" || bc.Phase != "close" {
		t.Fatalf("expected ok/close with 95%% close ticks and SeededUniverseNote, got %+v err=%v", bc, err)
	}
}
