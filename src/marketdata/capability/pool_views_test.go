package capability

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

func TestPoolSnapshotStructureAndByThemeViews(t *testing.T) {
	orig := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = orig })
	poolSnapshotFn = func(_ context.Context, _ string) market.PoolSnapshot {
		return market.PoolSnapshot{
			Date:     "2026-11-26",
			Provider: market.ProviderBoth,
			Status:   contract.StatusOK,
			ZT: []market.PoolStock{
				{Code: "sh603960", Name: "克来机电", BoardCount: intPtr(5), FirstSeal: "09:31:14", SealBreaks: intPtr(3), SealFund: floatPtr(68985100), Reason: "工业机器人+柔性产线", Industry: "专用设备", BoardType: "换手板"},
				{Code: "sh600814", Name: "杭州解百", BoardCount: intPtr(4), FirstSeal: "09:25:00", SealBreaks: intPtr(0), SealFund: floatPtr(85943000), Reason: "百货零售+首发经济", Industry: "商业百货", BoardType: "一字板", Amplitude: floatPtr(0)},
				{Code: "sz002144", Name: "宏达高科", BoardCount: intPtr(2), FirstSeal: "09:30:00", SealBreaks: intPtr(0), SealFund: floatPtr(457000000), Reason: "百货零售+汽车内饰", Industry: "纺织服装", BoardType: "换手板"},
			},
			ZB: []market.PoolStock{
				{Code: "sz002148", Name: "北纬科技", ChangePct: floatPtr(10.03), Reason: "算力"},
			},
			DT: []market.PoolStock{},
			YZT: []market.PoolStock{
				{Code: "sh603960", Name: "克来机电", PrevBoard: intPtr(4), ChangePct: floatPtr(10.0), Promoted: boolPtr(true)},
				{Code: "sz000001", Name: "大面股", PrevBoard: intPtr(2), ChangePct: floatPtr(-6.5), Promoted: boolPtr(false)},
				{Code: "sz000002", Name: "核按钮股", PrevBoard: intPtr(2), ChangePct: floatPtr(-10.0), Promoted: boolPtr(false)},
			},
			Counts: market.PoolCounts{ZT: 3, ZB: 1, DT: 0, YZT: 3, LianBan: 3, MaxBoard: 5, SealRate: 75, BreakRate: 25},
		}
	}

	p := PoolSnapshot(context.Background(), PoolInput{Date: "2026-11-26", View: "structure"})
	if p.Status != "ok" {
		t.Fatalf("expected ok, got %s errors=%v", p.Status, p.Errors)
	}
	cs := p.Data.CurrentState.(map[string]any)
	seal := cs["seal_structure"].(map[string]any)
	if seal["unopened"].(int) != 2 || seal["re_sealed"].(int) != 1 || seal["one_word_count"].(int) != 1 {
		t.Fatalf("unexpected seal_structure: %+v", seal)
	}
	yzt := cs["yzt_outcome"].(map[string]any)
	if yzt["limit_up"].(int) != 1 || yzt["limit_down"].(int) != 1 || yzt["big_loss"].(int) != 2 {
		t.Fatalf("unexpected yzt_outcome: %+v", yzt)
	}
	king := cs["seal_king"].(*poolBriefItem)
	if king == nil || king.Name != "宏达高科" {
		t.Fatalf("expected seal king 宏达高科, got %+v", king)
	}

	pt := PoolSnapshot(context.Background(), PoolInput{Date: "2026-11-26", View: "by_theme"})
	if pt.Status != "ok" {
		t.Fatalf("by_theme failed: %s %v", pt.Status, pt.Errors)
	}
	tcs := pt.Data.CurrentState.(map[string]any)
	themes := tcs["themes"].([]poolThemeBucket)
	if len(themes) != 2 || themes[0].Name != "百货零售" || themes[0].Count != 2 {
		t.Fatalf("unexpected themes grouping: %+v", themes)
	}
}

func TestLhbInputValidation(t *testing.T) {
	if p := Lhb(context.Background(), LhbInput{View: "bad"}); p.Status != "unavailable" || p.Errors["view"] == "" {
		t.Fatalf("expected invalid view error, got %+v", p)
	}
	if p := Lhb(context.Background(), LhbInput{View: "seats"}); p.Status != "unavailable" || p.Errors["code"] == "" {
		t.Fatalf("expected missing code error for seats, got %+v", p)
	}
	if p := Lhb(context.Background(), LhbInput{Date: "bad-date"}); p.Status != "unavailable" || p.Errors["date"] == "" {
		t.Fatalf("expected invalid date error, got %+v", p)
	}
}

func TestThemeSeriesViewUsesTargetDay(t *testing.T) {
	old := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = old })
	poolSnapshotFn = func(_ context.Context, day string) market.PoolSnapshot {
		if day != "2026-11-26" {
			t.Fatalf("target day = %q", day)
		}
		return market.PoolSnapshot{Date: day, Status: contract.StatusOK,
			ZT: []market.PoolStock{{Code: "sh600001", Reason: "机器人+算力", Industry: "设备", BoardCount: intPtr(2)}},
			ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{}}
	}
	p := PoolSnapshot(t.Context(), PoolInput{Date: "20261126", View: "theme_series", Days: 1})
	if p.Data == nil || p.Status != contract.StatusOK {
		t.Fatalf("theme_series: %+v", p)
	}
}

func TestThemeSeriesMatrixAlignsDatesAndRanksLatestActivity(t *testing.T) {
	old, latest := "2026-11-25", "2026-11-26"
	matrix := buildPoolThemeSeries([]market.PoolSnapshot{
		{Date: old, ZT: []market.PoolStock{
			{Name: "甲", Reason: "A+附加", Industry: "设备", BoardCount: intPtr(4)},
			{Name: "乙", Reason: "C", Industry: "金融"},
			{Name: "丙", Reason: "C", Industry: "金融"},
		}, ZB: []market.PoolStock{{}}, DT: []market.PoolStock{}},
		{Date: latest, ZT: []market.PoolStock{
			{Name: "丁", Reason: "A", Industry: "设备", BoardCount: intPtr(2)},
			{Name: "戊", Reason: "B", Industry: "能源", BoardCount: intPtr(3)},
			{Name: "己", Reason: "B", Industry: "能源", BoardCount: intPtr(5)},
		}, ZB: []market.PoolStock{}, DT: []market.PoolStock{{}}},
	})
	if !slices.Equal(matrix["dates"].([]string), []string{old, latest}) {
		t.Fatalf("dates = %v", matrix["dates"])
	}
	totals := matrix["daily_totals"].([]map[string]any)
	if len(totals) != 2 || totals[0]["zt"] != 3 || totals[0]["zb"] != 1 || totals[1]["dt"] != 1 || totals[1]["max_board"] != 5 {
		t.Fatalf("daily totals: %+v", totals)
	}
	themes := matrix["themes"].([]*rotationTheme)
	if len(themes) != 3 || themes[0].Name != "B" || themes[1].Name != "A" || themes[2].Name != "C" {
		t.Fatalf("theme order: %+v", themes)
	}
	if !slices.Equal(themes[0].Daily, []int{0, 2}) || !slices.Equal(themes[0].DailySharePct, []float64{0, 66.7}) ||
		!slices.Equal(themes[1].DailyMaxBoard, []int{4, 2}) || themes[1].PeakDate != latest || themes[2].PeakDate != old ||
		themes[0].LatestLeader == nil || themes[0].LatestLeader.Name != "己" || themes[2].LatestLeader != nil {
		t.Fatalf("aligned themes: %+v / %+v / %+v", themes[0], themes[1], themes[2])
	}
	industries := matrix["industries"].([]*rotationCounts)
	if len(industries) != 3 || industries[0].Name != "能源" || !slices.Equal(industries[0].Daily, []int{0, 2}) {
		t.Fatalf("industries: %+v", industries)
	}
}

func TestPoolTransitionsTrackStocksOutsideTodayPools(t *testing.T) {
	row := func(code string) market.PoolStock { return market.PoolStock{Code: code, Name: code} }
	zbToZT, zbToDT, zbOutside := row("sh600001"), row("sh600002"), row("sh600003")
	dtToDT, dtToZT, dtMissing := row("sh600004"), row("sh600005"), row("sh600006")
	oneWord := row("sh600007")
	oneWord.BoardType = "一字板"
	prev := market.PoolSnapshot{ZB: []market.PoolStock{zbToZT, zbToDT, zbOutside},
		DT: []market.PoolStock{dtToDT, dtToZT, dtMissing}, ZT: []market.PoolStock{oneWord}}
	today := market.PoolSnapshot{ZT: []market.PoolStock{zbToZT, dtToZT}, DT: []market.PoolStock{zbToDT, dtToDT}}
	out := summarizePoolTransitions(today, prev, "2026-11-25", map[string]float64{
		"600001": 10, "600002": -10, "600003": 2, "600004": -10, "600005": 10, "600007": -2,
	})
	if out.PrevZBTotal != 3 || out.PrevZBEvaluated != 3 || out.PrevZBToZT != 1 || out.PrevZBToDT != 1 ||
		!slices.Equal(out.PrevZBToZTNames, []string{zbToZT.Name}) || math.Abs(*out.PrevZBRedRate-200.0/3) > 1e-9 ||
		math.Abs(*out.PrevZBAvgChange-2.0/3) > 1e-9 {
		t.Fatalf("last broken boards: %+v", out)
	}
	if out.PrevDTTotal != 3 || out.PrevDTEvaluated != 2 || out.PrevDTToDT != 1 || out.PrevDTToZT != 1 ||
		!slices.Equal(out.PrevDTToDTNames, []string{dtToDT.Name}) || *out.PrevDTRedRate != 50 || *out.PrevDTAvgChange != 0 ||
		out.PrevOneWordEvaluated != 1 || *out.PrevOneWordRedRate != 0 || *out.PrevOneWordAvgChange != -2 {
		t.Fatalf("last limit-down and one-word boards: %+v", out)
	}
}

func TestPoolPathNew60DayHighSkipsSuspendedDays(t *testing.T) {
	prices, highs := make([]float64, 63), make([]float64, 63)
	for i := range prices {
		prices[i], highs[i] = 10, 10
	}
	prices[1], prices[24] = math.NaN(), 0
	prices[2] = 14
	highs[62] = 14
	if !pathIs60dHigh(prices, highs, 62) {
		t.Fatal("equal intraday high should reach the 60-day high")
	}
	highs[62] = 13
	if pathIs60dHigh(prices, highs, 62) || pathIs60dHigh(prices, highs, 55) {
		t.Fatal("sub-threshold and insufficient windows cannot confirm a high")
	}
}

func TestOfflineContextSkipsOnlineTDXSync(t *testing.T) {
	// Must return immediately without touching network when resolve.WithOffline is set.
	ensureLatestOnlineTDXDays(resolve.WithOffline(context.Background()), "2026-11-26", 60)
}

func TestBuildIntradayDaySliceFromPool(t *testing.T) {
	snap := market.PoolSnapshot{
		Date: "20261127",
		ZT: []market.PoolStock{
			{Code: "sh603960", Name: "克来机电", Price: floatPtr(22.51), ChangePct: floatPtr(10.02), Amount: floatPtr(5e8), BoardType: "换手板"},
			{Code: "sz002144", Name: "宏达高科", Price: floatPtr(10.99), ChangePct: floatPtr(10.01), Amount: floatPtr(1e8), BoardType: "一字板", Amplitude: floatPtr(0)},
		},
	}
	sl := buildIntradayDaySliceFromPool("2026-11-27", snap)
	if sl.Date != "2026-11-27" || len(sl.Rows) != 2 {
		t.Fatalf("unexpected intraday slice: %+v", sl)
	}
	if sl.Rows[1].High != sl.Rows[1].Low {
		t.Fatalf("expected one-word intraday bar to keep high==low, got %+v", sl.Rows[1])
	}
}

func TestIntradayPoolPreservesSourceMarketAndSkipsInvalidCode(t *testing.T) {
	snap := market.PoolSnapshot{ZT: []market.PoolStock{
		{Code: "sh000001", Price: floatPtr(10)},
		{Code: "900901", Price: floatPtr(10)},
		{Code: "920001", Price: floatPtr(10)},
		{Code: "830799", Price: floatPtr(10)},
		{Code: "invalid", Price: floatPtr(10)},
	}}
	slice := buildIntradayDaySliceFromPool("2026-11-27", snap)
	want := []string{"sh000001", "sh900901", "bj920001", "bj830799"}
	if len(slice.Rows) != len(want) {
		t.Fatalf("invalid input must not become a guessed security: %+v", slice.Rows)
	}
	for i, row := range slice.Rows {
		if got := row.Market + row.Code; got != want[i] {
			t.Errorf("row %d market/code = %q, want %q", i, got, want[i])
		}
	}
}

func TestPoolSnapshotStructureAndByThemeWhenTHSMissing(t *testing.T) {
	orig := poolSnapshotFn
	t.Cleanup(func() { poolSnapshotFn = orig })
	poolSnapshotFn = func(_ context.Context, _ string) market.PoolSnapshot {
		return market.PoolSnapshot{
			Date:     "2026-12-01",
			Provider: market.ProviderEastmoney,
			Status:   contract.StatusPartial,
			ZT: []market.PoolStock{
				{Code: "sz002197", Name: "证通电子", BoardCount: intPtr(5), SealBreaks: intPtr(0), FirstSeal: "09:30:00", Industry: "计算机设备"},
				{Code: "sz000158", Name: "常山北明", BoardCount: intPtr(1), SealBreaks: intPtr(1), FirstSeal: "10:15:00", Industry: ""},
			},
			ZB:     []market.PoolStock{},
			DT:     []market.PoolStock{},
			YZT:    []market.PoolStock{},
			Errors: map[string]string{"THS": "context deadline exceeded"},
		}
	}

	ps := PoolSnapshot(context.Background(), PoolInput{Date: "2026-12-01", View: "structure"})
	scs := ps.Data.CurrentState.(map[string]any)
	if scs["theme_unavailable"].(bool) != true || scs["theme_missing_count"].(int) != 2 {
		t.Fatalf("structure must mark theme_unavailable: %+v", scs)
	}
	if scs["top3_theme_share_pct"].(*float64) != nil {
		t.Fatalf("top3_theme_share_pct must be nil when THS missing, got %v", scs["top3_theme_share_pct"])
	}
	if len(scs["top_themes"].([]poolThemeBucket)) != 0 {
		t.Fatalf("top_themes must not contain fake 其他 bucket: %+v", scs["top_themes"])
	}

	pt := PoolSnapshot(context.Background(), PoolInput{Date: "2026-12-01", View: "by_theme"})
	tcs := pt.Data.CurrentState.(map[string]any)
	if tcs["theme_unavailable"].(bool) != true || len(tcs["themes"].([]poolThemeBucket)) != 0 || tcs["top3_theme_share_pct"].(*float64) != nil {
		t.Fatalf("by_theme must not fabricate 其他 100%%: %+v", tcs)
	}
}

func TestLhbUpstreamFailureReportsUnavailableNotEmpty(t *testing.T) {
	oldRank, oldSeat, oldSum := lhbLiveRank, lhbLiveSeats, lhbLiveSummary
	t.Cleanup(func() { lhbLiveRank, lhbLiveSeats, lhbLiveSummary = oldRank, oldSeat, oldSum })

	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) { return nil, errLHBFixture }
	lhbLiveSeats = func(context.Context, string, string) (*models.LhbSeatDetailData, error) { return nil, errLHBFixture }
	lhbLiveSummary = func(context.Context, string) (*models.LhbDailySummary, error) { return nil, errLHBFixture }

	if p := Lhb(context.Background(), LhbInput{View: "rank", Date: "2026-12-01"}); p.Status != "unavailable" || p.Errors["lhb"] == "" {
		t.Fatalf("rank upstream failure must report unavailable, got %+v", p)
	}
	if p := Lhb(context.Background(), LhbInput{View: "seats", Date: "2026-12-01", Code: "sz000001"}); p.Status != "unavailable" || p.Errors["lhb"] == "" {
		t.Fatalf("seat upstream failure must report unavailable, got %+v", p)
	}
	if p := Lhb(context.Background(), LhbInput{View: "summary", Date: "2026-12-01"}); p.Status != "unavailable" || p.Errors["lhb"] == "" {
		t.Fatalf("summary upstream failure must report unavailable, got %+v", p)
	}

	emptyRank := []models.LongTigerRankData{}
	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) { return emptyRank, nil }
	if p := Lhb(context.Background(), LhbInput{View: "rank", Date: "2026-12-01"}); p.Status != "empty" {
		t.Fatalf("non-nil empty rank must report empty, got %+v", p)
	}
}
