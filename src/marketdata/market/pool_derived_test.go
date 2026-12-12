package market

import (
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

func ptrInt(v int) *int           { return &v }
func ptrFloat(v float64) *float64 { return &v }
func ptrBool(v bool) *bool        { return &v }

func TestPrimaryThemeTokenUnifiedSplittersAndMissingIsolation(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"+算力", ""},
		{"算力+光模块", "算力"},
		{"算力＋液冷", "算力"},
		{"机器人、减速器", "机器人"},
		{"低空经济|无人机", "低空经济"},
		{"核聚变；超导", "核聚变"},
		{"芯片;光刻机", "芯片"},
	}
	for _, tc := range cases {
		if got := PrimaryThemeToken(tc.in); got != tc.want {
			t.Errorf("PrimaryThemeToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDerivePoolSnapshotYztOutcomeRespectsBoardLimitPct(t *testing.T) {
	snap := PoolSnapshot{
		Date:   "20261201",
		Status: contract.StatusOK,
		ZT: []PoolStock{
			{Code: "000001", Name: "主板连板", BoardCount: ptrInt(2), SealBreaks: ptrInt(0), FirstSeal: "09:31:00", Reason: "算力+AI", Industry: "计算机"},
		},
		ZB: []PoolStock{},
		DT: []PoolStock{
			{Code: "000003", Name: "主板跌停"},
		},
		YZT: []PoolStock{
			// 真正晋级连板（在当日 ZT 中）
			{Code: "000001", Name: "主板连板", PrevBoard: ptrInt(1), Price: ptrFloat(11.00), LimitPrice: ptrFloat(11.00), ChangePct: ptrFloat(10.00)},
			// 20cm 创业板涨 10.5% 但未触 20% 涨停价：绝不能被误算成连板（修复 24 vs 21 口径分裂）
			{Code: "300001", Name: "创业板大涨", PrevBoard: ptrInt(1), Price: ptrFloat(22.10), LimitPrice: ptrFloat(24.00), ChangePct: ptrFloat(10.50)},
			// 30cm 北交所涨 12.0% 但未触 30% 涨停价：归红盘不归连板
			{Code: "920001", Name: "北交大涨", PrevBoard: ptrInt(1), Price: ptrFloat(11.20), LimitPrice: ptrFloat(13.00), ChangePct: ptrFloat(12.00)},
			// 20cm 创业板跌 10.5%：归绿盘+大面（drop5），绝不能误判为跌停
			{Code: "300002", Name: "创业板大跌", PrevBoard: ptrInt(1), Price: ptrFloat(17.90), LimitPrice: ptrFloat(24.00), ChangePct: ptrFloat(-10.50)},
			// 主板跌停（在跌停池中）
			{Code: "000003", Name: "主板跌停", PrevBoard: ptrInt(2), Price: ptrFloat(9.00), LimitPrice: ptrFloat(11.00), ChangePct: ptrFloat(-10.00)},
		},
	}
	FinishPoolSnapshot(&snap, map[string]bool{"ZT": true, "ZB": true, "DT": true, "YZT": true})

	if snap.Derived == nil || snap.Derived.YztOutcome == nil {
		t.Fatalf("expected derived yzt_outcome, got %+v", snap.Derived)
	}
	y := snap.Derived.YztOutcome
	if y.Total != 5 || y.LimitUp != 1 || y.Red != 2 || y.Green != 1 || y.LimitDown != 1 || y.BigLoss != 2 {
		t.Fatalf("yzt_outcome = %+v, want total=5 limit_up=1 red=2 green=1 limit_down=1 big_loss=2", y)
	}
	if y.Drop5 == nil || *y.Drop5 != 2 || y.LimitOrDrop98 == nil || *y.LimitOrDrop98 != 2 {
		t.Fatalf("drop5/limit_or_drop98 = %v/%v, want 2/2", y.Drop5, y.LimitOrDrop98)
	}
	if snap.Counts.YztPromoted != 1 || snap.Counts.YztBroken != 4 {
		t.Fatalf("counts yzt promoted/broken = %d/%d, want 1/4", snap.Counts.YztPromoted, snap.Counts.YztBroken)
	}
}

func TestDerivePoolSnapshotIsolatesMissingThemeAndIndustry(t *testing.T) {
	snap := PoolSnapshot{
		Date:   "20261201",
		Status: contract.StatusPartial,
		ZT: []PoolStock{
			{Code: "002197", Name: "证通电子", BoardCount: ptrInt(5), SealBreaks: ptrInt(0), FirstSeal: "09:30:00", Industry: ""},
			{Code: "000158", Name: "常山北明", BoardCount: ptrInt(1), SealBreaks: ptrInt(1), FirstSeal: "10:15:00", Industry: "软件开发"},
		},
		ZB:     []PoolStock{},
		DT:     []PoolStock{},
		YZT:    []PoolStock{},
		Errors: map[string]string{"THS": "data.10jqka.com.cn/dataapi/limit_up/limit_up_pool: context deadline exceeded"},
	}
	FinishPoolSnapshot(&snap, map[string]bool{"ZT": true, "ZB": true, "DT": true, "YZT": true})

	d := snap.Derived
	if d == nil {
		t.Fatal("expected Derived")
	}
	if len(d.Themes) != 0 || d.Top3ThemeSharePct != nil || d.ThemeMissingCount != 2 || !d.ThemeUnavailable {
		t.Fatalf("THS missing must never emit fake 其他/100%%: themes=%+v share=%v missing=%d unavailable=%v",
			d.Themes, d.Top3ThemeSharePct, d.ThemeMissingCount, d.ThemeUnavailable)
	}
	if len(d.Industries) != 1 || d.Industries[0].Name != "软件开发" || d.IndustryMissingCount != 1 {
		t.Fatalf("missing industry must be isolated from real groups: industries=%+v missing=%d", d.Industries, d.IndustryMissingCount)
	}
}

func TestDerivePoolSnapshotSealStructureDistinguishesUnknownAndBroken(t *testing.T) {
	snap := PoolSnapshot{
		Date: "20261201",
		ZT: []PoolStock{
			{Code: "000001", Name: "未知开板甲", BoardCount: ptrInt(1), SealBreaks: nil, FirstSeal: ""},
			{Code: "000002", Name: "未知开板乙", BoardCount: ptrInt(1), SealBreaks: nil, FirstSeal: ""},
		},
		Errors: map[string]string{"ZB": "炸板池超时"},
	}
	FinishPoolSnapshot(&snap, map[string]bool{"ZT": true, "ZB": false, "DT": false, "YZT": false})

	d := snap.Derived
	if d == nil || d.SealStructure == nil {
		t.Fatalf("expected seal structure, got %+v", d)
	}
	ss := d.SealStructure
	if ss.Unknown != 2 || ss.Known != 0 || ss.Unopened != 0 || ss.ReSealed != 0 || ss.Broken != nil {
		t.Fatalf("unknown SealBreaks / missing ZB must not become 0: %+v", ss)
	}
	if d.FirstSealBuckets != nil {
		t.Fatalf("all-empty FirstSeal must yield nil FirstSealBuckets, got %+v", d.FirstSealBuckets)
	}
}

func TestSummarizeLadderDaysComputesHeightDeltaAndPhase(t *testing.T) {
	days := []LadderDay{
		{Date: "20261201", Total: 65, Steps: []LadderStep{{Boards: 1, Count: 44}, {Boards: 2, Count: 6}, {Boards: 5, Count: 1}}},
		{Date: "20261130", Total: 80, Steps: []LadderStep{{Boards: 1, Count: 60}, {Boards: 3, Count: 4}}},
		{Date: "20261129", Total: 50, Steps: []LadderStep{{Boards: 1, Count: 40}, {Boards: 4, Count: 2}}},
	}
	sum := SummarizeLadderDays(days)
	if sum == nil {
		t.Fatal("expected LadderSummary")
	}
	if sum.LatestDate != "20261201" || sum.PeriodMaxBoard != 5 || sum.PhaseLabel != "高度拓展" {
		t.Fatalf("unexpected summary header: %+v", sum)
	}
	if sum.LatestMaxBoard == nil || *sum.LatestMaxBoard != 5 || sum.PrevMaxBoard == nil || *sum.PrevMaxBoard != 3 || sum.HeightDelta == nil || *sum.HeightDelta != 2 {
		t.Fatalf("unexpected height delta: %+v", sum)
	}
	if !slices.Equal(sum.HeightSeries, []int{4, 3, 5}) || !slices.Equal(sum.ZtSeries, []int{50, 80, 65}) || !slices.Equal(sum.LianBanSeries, []int{2, 4, 7}) {
		t.Fatalf("unexpected series: height=%v zt=%v lb=%v", sum.HeightSeries, sum.ZtSeries, sum.LianBanSeries)
	}

	// Verify pool promotion helper preserves explicit Promoted flag over price check.
	promoted, known := PoolStockPromotion(PoolStock{Promoted: ptrBool(true), Price: ptrFloat(9.0), LimitPrice: ptrFloat(10.0)})
	if !known || !promoted {
		t.Fatalf("explicit Promoted=true must win: %v/%v", promoted, known)
	}
}

func TestEnsurePoolSnapshotDerivedHydratesOldArchiveAndIndustryRefresh(t *testing.T) {
	// 1. 旧归档记录：无 Derived、无 first_board/yzt_promoted/yzt_broken、YZT.Promoted 为 nil。
	origYZT := []PoolStock{
		{Code: "000001", Name: "连板甲", Price: ptrFloat(11.0), LimitPrice: ptrFloat(11.0), ChangePct: ptrFloat(10.0)},
		{Code: "300001", Name: "创大涨", Price: ptrFloat(22.1), LimitPrice: ptrFloat(24.0), ChangePct: ptrFloat(10.5)},
	}
	oldSnap := PoolSnapshot{
		Date:   "20261125",
		Status: contract.StatusOK,
		ZT: []PoolStock{
			{Code: "000001", Name: "连板甲", BoardCount: ptrInt(2), SealBreaks: ptrInt(0), Reason: "算力+AI", Industry: "计算机"},
			{Code: "000002", Name: "首板乙", BoardCount: ptrInt(1), SealBreaks: ptrInt(0), Reason: "算力", Industry: ""},
		},
		ZB:  []PoolStock{},
		DT:  []PoolStock{},
		YZT: origYZT,
	}
	EnsurePoolSnapshotDerived(&oldSnap, false)
	if oldSnap.Counts.FirstBoard != 1 || oldSnap.Counts.LianBan != 1 || oldSnap.Counts.YztPromoted != 1 || oldSnap.Counts.YztBroken != 1 {
		t.Fatalf("old archive counts must be hydrated: %+v", oldSnap.Counts)
	}
	if oldSnap.Derived == nil || oldSnap.Derived.YztOutcome == nil || oldSnap.Derived.YztOutcome.LimitUp != 1 {
		t.Fatalf("old archive derived must be hydrated: %+v", oldSnap.Derived)
	}
	if origYZT[0].Promoted != nil {
		t.Fatal("EnsurePoolSnapshotDerived must not mutate shared cached YZT slice")
	}

	// 2. 已有 Derived 但随后行业表补齐了空行业：必须刷新 Industries 与 MissingCount，且不修改旧 Derived 指针。
	prevDerived := oldSnap.Derived
	oldSnap.ZT = append([]PoolStock(nil), oldSnap.ZT...)
	oldSnap.ZT[1].Industry = "通信设备"
	EnsurePoolSnapshotDerived(&oldSnap, true)
	if oldSnap.Derived == prevDerived {
		t.Fatal("industry refresh must clone PoolDerived instead of mutating shared pointer")
	}
	if oldSnap.Derived.IndustryMissingCount != 0 || len(oldSnap.Derived.Industries) != 2 {
		t.Fatalf("refreshed industries = %+v missing=%d, want 2/0", oldSnap.Derived.Industries, oldSnap.Derived.IndustryMissingCount)
	}
	if prevDerived.IndustryMissingCount != 1 {
		t.Fatalf("shared previous derived was mutated: %+v", prevDerived)
	}
}

func TestPoolStockSealRatiosAndBrief(t *testing.T) {
	stock := PoolStock{
		Code:       "000158",
		Name:       "常山北明",
		BoardCount: ptrInt(4),
		SealFund:   ptrFloat(2.22e9),
		FloatMV:    ptrFloat(2.94e10),
		Amount:     ptrFloat(2.72e8),
		Reason:     "华为昇腾+算力",
	}
	b := stockBrief(stock)
	if b.SealFundWan == nil || *b.SealFundWan != 222000 {
		t.Fatalf("SealFundWan = %v, want 222000", b.SealFundWan)
	}
	if b.AmountYi == nil || *b.AmountYi != 2.72 {
		t.Fatalf("AmountYi = %v, want 2.72", b.AmountYi)
	}
	if b.SealMVRatioPct == nil || *b.SealMVRatioPct != 7.55 {
		t.Fatalf("SealMVRatioPct = %v, want 7.55", b.SealMVRatioPct)
	}
	if b.SealAmountRatio == nil || *b.SealAmountRatio != 8.16 {
		t.Fatalf("SealAmountRatio = %v, want 8.16", b.SealAmountRatio)
	}

	// Missing or zero denominator keeps ratios nil.
	missing := stockBrief(PoolStock{Code: "000001", Name: "缺口", SealFund: ptrFloat(1e8), FloatMV: ptrFloat(0)})
	if missing.SealMVRatioPct != nil || missing.SealAmountRatio != nil || missing.AmountYi != nil {
		t.Fatalf("zero/missing denominators must remain nil: %+v", missing)
	}
}
