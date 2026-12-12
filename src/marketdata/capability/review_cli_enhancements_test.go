package capability

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestSummarizeIndexTrend(t *testing.T) {
	bars := make([]dailyBar, 65)
	for i := range bars {
		c := 100.0 + float64(i)
		h, l := c+2, c-2
		bars[i] = dailyBar{
			Date:  fmt.Sprintf("2026-01-%02d", (i%28)+1),
			Close: c,
			High:  &h,
			Low:   &l,
		}
	}
	// Make distinct increasing dates so intraday check works cleanly.
	for i := range bars {
		month := 1 + i/28
		day := 1 + i%28
		bars[i].Date = fmt.Sprintf("2026-%02d-%02d", month, day)
	}
	got := summarizeIndexTrend("sh000001", "上证指数", bars, nil, "tdx.daily", "")
	if got.BarsCount != 65 || got.Close == nil || *got.Close != 164 {
		t.Fatalf("unexpected close/bars: %+v", got)
	}
	if got.MA5 == nil || *got.MA5 != 162 {
		t.Fatalf("MA5 = %v, want 162", got.MA5)
	}
	if got.MA20 == nil || *got.MA20 != 154.5 || got.MA20Slope5d == nil || *got.MA20Slope5d != 5 {
		t.Fatalf("MA20/slope = %v / %v, want 154.5 / 5", got.MA20, got.MA20Slope5d)
	}
	if got.MA60 == nil || *got.MA60 != 134.5 {
		t.Fatalf("MA60 = %v, want 134.5", got.MA60)
	}
	if got.AboveMA20 == nil || !*got.AboveMA20 || got.AboveMA60 == nil || !*got.AboveMA60 {
		t.Fatalf("expected above MA20 and MA60: %+v", got)
	}
	if got.Pos20dPct == nil || got.Pos60dPct == nil || got.From60dHighPct == nil {
		t.Fatalf("expected 20d/60d range positions populated: %+v", got)
	}

	// Intraday live quote newer than last daily bar should append 1 bar and set IntradayAppended.
	livePrice, liveChg := 166.0, 1.22
	live := &market.MarketIndexQuote{Code: "sh000001", Name: "上证指数", Price: &livePrice, ChangePct: &liveChg, AsOf: "2026-04-10 14:30:00"}
	gotLive := summarizeIndexTrend("sh000001", "上证指数", bars, live, "tdx.daily", "")
	if !gotLive.IntradayAppended || gotLive.BarsCount != 66 || gotLive.AsOf != "2026-04-10" || *gotLive.ChangePct != 1.22 {
		t.Fatalf("intraday append mismatch: %+v", gotLive)
	}

	// Short history (<60 bars) leaves MA60 and Pos60dPct nil instead of fabricating.
	short := summarizeIndexTrend("bj899050", "北证50", bars[:15], nil, "tickflow", "")
	if short.MA20 != nil || short.MA60 != nil || short.Pos60dPct != nil || short.MA5 == nil {
		t.Fatalf("short history should leave >=20d windows nil: %+v", short)
	}
}

func TestBoardRankFilteredFullCatalogAndFallback(t *testing.T) {
	allRows := make([]market.BoardRankRow, 150)
	for i := range allRows {
		chg := 5.0 - float64(i)*0.05
		code := fmt.Sprintf("BK%04d", 1000+i)
		name := fmt.Sprintf("概念%03d", i)
		if i == 124 {
			code = "BK1184"
			name = "人形机器人"
		}
		if i == 5 {
			code = "BK0578"
			name = "稀土永磁"
		}
		allRows[i] = market.BoardRankRow{Code: code, Name: name, ChangePct: &chg, AsOf: "2026-12-01 15:00:00"}
	}
	fullResult := market.BoardRankResult{
		Type: "concept", Sort: "change", Limit: 150, Total: 150, Rows: allRows,
		AsOf: "2026-12-01 15:00:00", AsOfFromRows: true, Provider: "东财板块资金",
		Status: contract.StatusOK, Layer: resolve.LayerFrozen,
	}

	// Query matches rank #125 beyond the old 100-row cap.
	p := readBoardRankFiltered(BoardRankInput{Type: "concept", Query: "机器人"}, func(string, string, bool) (market.BoardRankResult, bool) {
		return fullResult, true
	})
	if p.Status != contract.StatusOK || p.Data == nil {
		t.Fatalf("expected ok filtered packet, got %+v", p)
	}
	cs := p.Data.CurrentState.(map[string]any)
	rows := cs["rows"].([]market.BoardRankRow)
	if len(rows) != 1 || rows[0].Code != "BK1184" || rows[0].Rank != 125 {
		t.Fatalf("expected BK1184 at rank 125, got %+v", rows)
	}
	ev := p.Data.Evidence.(map[string]any)
	if ev["scope"] != "full_catalog_filtered" || ev["full_catalog"] != true {
		t.Fatalf("unexpected evidence: %+v", ev)
	}

	// Exact BK codes lookup across both top-100 and >100 ranks.
	pCodes := readBoardRankFiltered(BoardRankInput{Type: "concept", Codes: []string{"bk1184,BK0578"}}, func(string, string, bool) (market.BoardRankResult, bool) {
		return fullResult, true
	})
	rowsCodes := pCodes.Data.CurrentState.(map[string]any)["rows"].([]market.BoardRankRow)
	if len(rowsCodes) != 2 || rowsCodes[0].Code != "BK0578" || rowsCodes[0].Rank != 6 || rowsCodes[1].Code != "BK1184" || rowsCodes[1].Rank != 125 {
		t.Fatalf("unexpected codes lookup rows: %+v", rowsCodes)
	}

	// Fallback when full catalog unavailable must report partial + honest gap.
	partialPage := fullResult
	partialPage.Rows = allRows[:100]
	pFall := readBoardRankFiltered(BoardRankInput{Type: "concept", Query: "机器人"}, func(string, string, bool) (market.BoardRankResult, bool) {
		return partialPage, false
	})
	if pFall.Status != contract.StatusPartial || len(pFall.Data.Gaps) == 0 {
		t.Fatalf("expected partial status with gap on fallback, got status=%s gaps=%v", pFall.Status, pFall.Data.Gaps)
	}
	if pFall.Data.Evidence.(map[string]any)["scope"] != "ranked_first_page_filtered" {
		t.Fatalf("unexpected fallback scope: %+v", pFall.Data.Evidence)
	}

	// Invalid BK code returns error cleanly.
	pBad := readBoardRankFiltered(BoardRankInput{Type: "concept", Codes: []string{"INVALID"}}, func(string, string, bool) (market.BoardRankResult, bool) {
		t.Fatal("should not fetch on invalid codes")
		return market.BoardRankResult{}, false
	})
	if pBad.Status != contract.StatusUnavailable || pBad.Errors["codes"] == "" {
		t.Fatalf("expected invalid codes error, got %+v", pBad)
	}
}

func TestStockQuoteContextAcceptsBareSixDigitWhileQuoteRejects(t *testing.T) {
	ctx := resolve.WithOffline(t.Context())
	// Default quote view must still reject bare 6-digit code to prevent sh000001/sz000001 ambiguity.
	qBare := StockQuote(ctx, StockQuoteInput{Code: "000831"})
	if qBare.Status != contract.StatusUnavailable || qBare.Errors["code"] == "" {
		t.Fatalf("quote view should reject bare 6-digit code: %+v", qBare)
	}
	// Context view accepts bare 6-digit A-share stock codes and normalizes them.
	cBare := (AnomalySource{}).StockQuote(ctx, StockQuoteInput{Code: "000831", View: "context"})
	if cBare.Errors["code"] != "" || cBare.Params["code"] != "sz000831" {
		t.Fatalf("context view should accept bare 000831 as sz000831, got params=%+v errors=%+v", cBare.Params, cBare.Errors)
	}
	cSH := (AnomalySource{}).StockQuote(ctx, StockQuoteInput{Code: "600410", View: "context"})
	if cSH.Errors["code"] != "" || cSH.Params["code"] != "sh600410" {
		t.Fatalf("context view should accept bare 600410 as sh600410, got params=%+v errors=%+v", cSH.Params, cSH.Errors)
	}
	// Context view still rejects index codes even if bare (399006 -> sz399006 KindIndex).
	cIdx := (AnomalySource{}).StockQuote(ctx, StockQuoteInput{Code: "399006", View: "context"})
	if cIdx.Status != contract.StatusUnavailable || cIdx.Errors["code"] == "" {
		t.Fatalf("context view should reject index code 399006: %+v", cIdx)
	}
}

func testF64(v float64) *float64 { return &v }
func testInt(v int) *int         { return &v }

func TestDailyVWAP(t *testing.T) {
	// Normal stock: sh600410 2026-12-01
	got := dailyVWAP(testF64(11845619059), testF64(4815794.93), testF64(23.68), testF64(25.29))
	want := 11845619059 / (4815794.93 * 100)
	if got == nil || math.Abs(*got-want) > 1e-12 {
		t.Fatalf("normal vwap = %v, want %.15g", got, want)
	}
	// One-word limit-up with tiny floating rounding slightly above high=low
	oneWord := dailyVWAP(testF64(625788283), testF64(272200.21), testF64(22.99), testF64(22.99))
	want = 625788283 / (272200.21 * 100)
	if oneWord == nil || math.Abs(*oneWord-want) > 1e-12 {
		t.Fatalf("one-word vwap = %v, want %.15g", oneWord, want)
	}
	// 100x unit mismatch must be rejected as nil instead of emitting bogus cost line
	badUnit := dailyVWAP(testF64(11845619059), testF64(481579493), testF64(23.68), testF64(25.29))
	if badUnit != nil {
		t.Fatalf("100x mismatched unit should return nil, got %v", *badUnit)
	}
	if dailyVWAP(nil, testF64(100), testF64(10), testF64(11)) != nil ||
		dailyVWAP(testF64(100000), testF64(0), testF64(10), testF64(11)) != nil {
		t.Fatal("missing or zero inputs should return nil")
	}
}

func TestComputeYztBreakdown(t *testing.T) {
	prevSnap := market.PoolSnapshot{
		Date: "20261130",
		ZT: []market.PoolStock{
			{Code: "000001", Name: "早封一字小票", FirstSeal: "09:25:00", FloatMV: testF64(30e8), BoardType: "一字板", SealBreaks: testInt(0), BoardCount: testInt(2), Amount: testF64(1e8)},
			{Code: "000002", Name: "早盘换手中票", FirstSeal: "10:15:00", FloatMV: testF64(100e8), BoardType: "换手板", SealBreaks: testInt(1), BoardCount: testInt(1), Amount: testF64(5e8)},
			{Code: "000003", Name: "午后换手大票", FirstSeal: "14:10:00", FloatMV: testF64(300e8), BoardType: "换手板", SealBreaks: testInt(0), BoardCount: testInt(3), Amount: testF64(10e8)},
		},
	}
	// Mirrors live THS/EM YZT rows: FloatMV and BoardType are absent on YZT and must join from prevSnap.ZT.
	curSnap := market.PoolSnapshot{
		Date: "20261201",
		ZT:   []market.PoolStock{{Code: "000001", Name: "早封一字小票"}},
		DT:   []market.PoolStock{{Code: "000003", Name: "午后换手大票"}},
		YZT: []market.PoolStock{
			{Code: "000001", Name: "早封一字小票", FirstSeal: "09:25:00", PrevBoard: testInt(2), ChangePct: testF64(10.0), Amount: testF64(5e8)},
			// Today's float_mv jumped to 250亿 and today's amplitude is 0% (one-word today),
			// but yesterday was 100亿 turnover board -> must still bucket by yesterday's attributes!
			{Code: "000002", Name: "早盘换手中票", FirstSeal: "10:15:00", FloatMV: testF64(250e8), Amplitude: testF64(0), PrevBoard: testInt(1), ChangePct: testF64(2.0), Amount: testF64(6e8)},
			{Code: "000003", Name: "午后换手大票", FirstSeal: "14:10:00", FloatMV: testF64(40e8), Amplitude: testF64(0), PrevBoard: testInt(3), ChangePct: testF64(-10.0), Amount: testF64(8e8)},
		},
	}
	bd := computeYztBreakdown(curSnap, prevSnap)
	if bd == nil || bd.Total != 3 || bd.PrevZTMatched != 3 {
		t.Fatalf("unexpected breakdown header: %+v", bd)
	}
	find := func(list []poolYztBreakdownBucket, key string) poolYztBreakdownBucket {
		for _, item := range list {
			if item.Bucket == key {
				return item
			}
		}
		t.Fatalf("missing bucket %q in %+v", key, list)
		return poolYztBreakdownBucket{}
	}
	early := find(bd.ByFirstSeal, "before_0935")
	if early.Total != 1 || early.Promoted != 1 || *early.PromoRatePct != 100 || *early.MedianAmtRatio1d != 5 {
		t.Fatalf("unexpected before_0935 bucket: %+v", early)
	}
	aft := find(bd.ByFirstSeal, "after_1300")
	if aft.Total != 1 || aft.LimitDown != 1 || *aft.AvgChangePct != -10 || *aft.MedianAmtRatio1d != 0.8 {
		t.Fatalf("unexpected after_1300 bucket: %+v", aft)
	}
	small := find(bd.ByFloatMV, "lt_50yi")
	large := find(bd.ByFloatMV, "ge_200yi")
	if small.Total != 1 || large.Total != 1 || large.LimitDown != 1 {
		t.Fatalf("float_mv join mismatch: small=%+v large=%+v", small, large)
	}
	oneWord := find(bd.ByBoardType, "one_word")
	turnover := find(bd.ByBoardType, "turnover")
	if oneWord.Total != 1 || oneWord.Promoted != 1 || turnover.Total != 2 || *turnover.RedRatePct != 50 {
		t.Fatalf("board_type join mismatch: oneWord=%+v turnover=%+v", oneWord, turnover)
	}
	b3 := find(bd.ByPrevBoard, "board_3_plus")
	if b3.Total != 1 || b3.LimitDown != 1 {
		t.Fatalf("prev_board mismatch: %+v", b3)
	}
}

func TestMarketStateEndDateValidationAndPositionsRefusal(t *testing.T) {
	ctx := resolve.WithOffline(t.Context())
	pos := marketPositionsPacket(ctx, "2020-01-02", "")
	if pos.Status != contract.StatusUnavailable || pos.Errors["end_date"] == "" {
		t.Fatalf("positions must reject historical end_date, got %+v", pos)
	}
	badHist := marketHistoryPacket(ctx, "2099-01-01", 10)
	if badHist.Status != contract.StatusUnavailable || badHist.Errors["end_date"] == "" {
		t.Fatalf("history must reject future end_date, got %+v", badHist)
	}
	badBg := (AnomalySource{}).marketBackgroundPacket(ctx, "not-a-date", 10)
	if badBg.Status != contract.StatusUnavailable || badBg.Errors["end_date"] == "" {
		t.Fatalf("background must reject invalid end_date, got %+v", badBg)
	}
}

func TestBuildPoolThemeSeriesKeepsLatestBreakoutTheme(t *testing.T) {
	day1ZT := make([]market.PoolStock, 0, 130)
	for i := 1; i <= 13; i++ {
		reason := fmt.Sprintf("旧题材%02d", i)
		for j := 0; j < 10; j++ {
			day1ZT = append(day1ZT, market.PoolStock{
				Code:       fmt.Sprintf("%06d", i*100+j),
				Name:       fmt.Sprintf("旧股%d_%d", i, j),
				Reason:     reason,
				BoardCount: testInt(1),
			})
		}
	}
	day2ZT := make([]market.PoolStock, 0, 6)
	for j := 0; j < 6; j++ {
		day2ZT = append(day2ZT, market.PoolStock{
			Code:       fmt.Sprintf("0008%02d", j),
			Name:       fmt.Sprintf("稀土股%d", j),
			Reason:     "稀土永磁+资产注入",
			BoardCount: testInt(1),
		})
	}
	res := buildPoolThemeSeries([]market.PoolSnapshot{
		{Date: "2026-11-30", ZT: day1ZT},
		{Date: "2026-12-01", ZT: day2ZT},
	})
	themes := res["themes"].([]*rotationTheme)
	found := false
	for _, th := range themes {
		if th.Name == "稀土永磁" && th.LatestCount == 6 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected latest breakout theme 稀土永磁 to be preserved beyond top-12 cumulative cap, got %d themes", len(themes))
	}
}

func TestLhbCrossViewAndSummarySeparation(t *testing.T) {
	oldHook := lhbLiveSummary
	t.Cleanup(func() { lhbLiveSummary = oldHook })
	lhbLiveSummary = func(context.Context, string) (*models.LhbDailySummary, error) {
		return &models.LhbDailySummary{
			Date:       "2026-12-01",
			StockCount: 3,
			HotMoneyActivities: []models.LhbHotMoneyActivity{
				{HotMoneyName: "江苏路", TotalBuy: 2e8},
			},
			DeptCrossActivities: []models.LhbDeptCrossActivity{
				{
					OperateDeptName: "开源证券西安西大街证券营业部",
					SeatType:        "量化",
					StockCount:      2,
					BuyStockCount:   1,
					SellStockCount:  1,
					IsTwoWay:        true,
					TotalBuy:        1.13e8,
					TotalSell:       0.81e8,
					Net:             0.32e8,
				},
				{
					OperateDeptName: "国泰海通成都天府大道营业部",
					SeatType:        "游资",
					StockCount:      2,
					BuyStockCount:   2,
					SellStockCount:  0,
					IsTwoWay:        false,
					TotalBuy:        1.69e8,
					Net:             1.69e8,
				},
			},
		}, nil
	}

	cross := Lhb(t.Context(), LhbInput{Date: "2026-12-01", View: "cross", Limit: 1})
	if cross.Status != contract.StatusOK || cross.Data == nil {
		t.Fatalf("unexpected cross packet: %+v", cross)
	}
	cs := cross.Data.CurrentState.(map[string]any)
	if cs["total_depts"] != 2 || cs["two_way_count"] != 1 || cs["returned"] != 1 || cs["truncated"] != true {
		t.Fatalf("unexpected cross summary fields: %+v", cs)
	}

	sum := Lhb(t.Context(), LhbInput{Date: "2026-12-01", View: "summary"})
	if sum.Status != contract.StatusOK || sum.Data == nil {
		t.Fatalf("unexpected summary packet: %+v", sum)
	}
	body := sum.Data.CurrentState.(*models.LhbDailySummary)
	if len(body.DeptCrossActivities) != 0 || len(body.HotMoneyActivities) != 1 {
		t.Fatalf("summary view should stay lean without DeptCrossActivities: %+v", body)
	}
}

func TestTelegraphLookupTimezoneAndAnchorEnrichment(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "stock.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`CREATE TABLE telegraph_list (
		id integer PRIMARY KEY AUTOINCREMENT,
		deleted_at datetime,
		time text,
		data_time datetime,
		title text,
		content text,
		is_red numeric,
		url text,
		source text,
		source_id text
	)`)
	if err != nil {
		t.Fatal(err)
	}
	// Row 1: 2026-11-30 20:30:00 -0500 EST == 2026-12-01 09:30:00 Asia/Shanghai (cross-midnight EST!)
	// Row 2: 2026-12-01 00:54:17 -0500 EST == 2026-12-01 13:54:17 Asia/Shanghai (CLS anchor 2549317)
	// Row 3: Newer row from another source with the exact same source_id 2549317 (must not shadow CLS anchor!)
	_, err = rawDB.Exec(`INSERT INTO telegraph_list (deleted_at, time, data_time, title, content, is_red, url, source, source_id) VALUES
		(NULL, '20:30:00', '2026-11-30 20:30:00 -0500 EST', '早盘开盘快讯', '早盘稀土永磁板块开盘活跃', 1, 'https://www.cls.cn/telegraph/2549001', '财联社电报', '2549001'),
		(NULL, '00:54:17', '2026-12-01 00:54:17 -0500 EST', '稀土永磁概念异动拉升 九菱科技涨超10%', '【稀土永磁概念异动拉升】午后稀土永磁异动拉升，中国稀土逼近涨停。', 1, 'https://www.cls.cn/telegraph/2549317', '财联社电报', '2549317'),
		(NULL, '01:00:00', '2026-12-01 01:00:00 -0500 EST', '新浪同编号快讯', '来自新浪财经的同编号记录', 0, 'https://finance.sina.com.cn/2549317', '新浪财经', '2549317')`)
	if err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	restoreSource := market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"errno":0,"data":{"roll_data":[{"id":2549999,"ctime":1796108700,"title":"在线兜底电报","content":"来自财联社缓存的正文","level":"B"}]}}`), nil
	}, nil)
	t.Cleanup(restoreSource)

	src := AnomalySource{HistoryDB: dbPath}
	// 1. Lookup by article IDs without source preserves composite (source, source_id) identity (CLS first) + online roll fallback
	pIDs, err := src.Telegraph(t.Context(), TelegraphInput{ArticleIDs: []string{"2549317,2549999"}})
	if err != nil || pIDs.Status != contract.StatusOK {
		t.Fatalf("article_ids lookup failed: %+v err=%v", pIDs, err)
	}
	rows := pIDs.Data.Process.([]telegraphItem)
	if len(rows) != 3 || rows[0].Source != "财联社电报" || rows[0].SourceID != "2549317" || *rows[0].Time != "2026-12-01 13:54:17" ||
		rows[1].Source != "新浪财经" || rows[1].SourceID != "2549317" || rows[2].SourceID != "2549999" {
		t.Fatalf("unexpected article_ids rows: %+v", rows)
	}

	// 1b. Lookup by article IDs scoped to 财联社电报 isolates from other sources
	pCLS, err := src.Telegraph(t.Context(), TelegraphInput{ArticleIDs: []string{"2549317"}, Source: "财联社电报"})
	if err != nil || pCLS.Status != contract.StatusOK {
		t.Fatalf("scoped CLS lookup failed: %+v err=%v", pCLS, err)
	}
	clsRows := pCLS.Data.Process.([]telegraphItem)
	if len(clsRows) != 1 || clsRows[0].Source != "财联社电报" {
		t.Fatalf("scoped CLS lookup leaked other source: %+v", clsRows)
	}

	// 2. Date + keyword query must match cross-midnight EST row as Shanghai 2026-12-01
	pDay, err := src.Telegraph(t.Context(), TelegraphInput{Date: "2026-12-01", Keyword: "稀土永磁"})
	if err != nil || pDay.Status != contract.StatusOK {
		t.Fatalf("date+keyword lookup failed: %+v err=%v", pDay, err)
	}
	dayRows := pDay.Data.Process.([]telegraphItem)
	if len(dayRows) != 2 || *dayRows[1].Time != "2026-12-01 09:30:00" {
		t.Fatalf("cross-midnight Shanghai date filter mismatch: %+v", dayRows)
	}

	// 3. Sector anchor enrichment strictly isolates to 财联社电报 (never shadowed by newer 新浪财经 row)
	anchors := []DesktopSectorAnchor{{Code: "cls80130", Name: "稀土永磁", ArticleID: 2549317, Time: "2026-12-01 13:54:17", Direction: "up"}}
	enrichSectorAnchors(t.Context(), dbPath, anchors)
	if anchors[0].Title != "稀土永磁概念异动拉升 九菱科技涨超10%" || !strings.Contains(anchors[0].Brief, "中国稀土") {
		t.Fatalf("anchor enrichment mismatch: %+v", anchors[0])
	}
}
