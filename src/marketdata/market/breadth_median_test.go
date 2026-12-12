package market

import "testing"

func TestMarketBreadthMedianRoundsDeclines(t *testing.T) {
	price, decline, missingPrice := 10.0, -2.346, 0.0
	extremeChange := 10.0
	rows := []MarketSnapshotRow{
		{Price: &price, ChangePct: &decline},
		{Price: &missingPrice, ChangePct: &extremeChange},
		{Price: &price},
	}
	if got := msMedianChange(rows); got == nil || *got != -2.35 {
		t.Fatalf("median = %v, want -2.35", got)
	}
}

// 2026-11-20 实网对账：香港广度比通达信盘后包多 341 只「平盘」，全是当日零成交（早间报价、停牌）。
// 没有成交的股票不是平盘，不进涨 / 跌 / 平家数与中位数；成交量未知（nil）的行照常计入。
func TestZeroVolumeRowsAreNotFlat(t *testing.T) {
	price, up, flat, zero, traded := 10.0, 1.5, 0.0, 0.0, 1200.0
	rows := []MarketSnapshotRow{
		{Price: &price, ChangePct: &up, Volume: &traded},
		{Price: &price, ChangePct: &flat, Volume: &traded}, // 真平盘
		{Price: &price, ChangePct: &flat, Volume: &zero},   // 零成交：不是平盘
		{Price: &price, ChangePct: &flat, Volume: &zero},
		{Price: &price, ChangePct: &flat}, // 成交量未知：照常计入
	}
	var ov MarketOverview
	fillMarketBreadth(&ov, rows)
	if ov.Up != 1 || ov.Flat != 2 || ov.Sample != 3 || ov.Suspended != 2 {
		t.Fatalf("breadth = up %d flat %d sample %d suspended %d, want 1/2/3/2", ov.Up, ov.Flat, ov.Sample, ov.Suspended)
	}
	if got := msMedianChange(rows); got == nil || *got != 0 {
		t.Fatalf("median = %v, want 0 (zero-volume rows excluded)", got)
	}
	rows = rows[:4] // 去掉成交量未知的一行：剩 1 涨 1 平，中位数 = 0.75 → 两位小数
	if got := msMedianChange(rows); got == nil || *got != 0.75 {
		t.Fatalf("median = %v, want 0.75", got)
	}
}
