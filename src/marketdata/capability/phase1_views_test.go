package capability

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestBoardResonanceUsesDesktopWindowAndDirections(t *testing.T) {
	rows := aggregateBoardChanges([]DesktopStockChange{
		{Time: "10:05:00", Code: "000001", Industry: " 银行 ", ChangeType: 16, ChangePct: 2},
		{Time: "10:04:12", Code: "000002", Industry: "银行", ChangeType: 8, ChangePct: -9},
		{Time: "10:02:32", Code: "000002", Industry: "银行", ChangeType: 8204, ChangePct: -8},
		{Time: "10:00:00", Code: "000003", Industry: "银行", ChangeType: 4, ChangePct: 5},
		{Time: "09:59:59", Code: "000004", Industry: "银行", ChangeType: 4, ChangePct: 6},
		{Time: "10:03:00", Code: "000005", Industry: "电力", ChangeType: 4, ChangePct: 7},
	}, "2026-11-26")
	if len(rows) != 1 || rows[0].Total != 3 || rows[0].Bullish != 2 || rows[0].Bearish != 2 || rows[0].Net != 0 ||
		rows[0].LatestTime != "10:05:00" || len(rows[0].TopStocks) != 3 || rows[0].TopStocks[0].Code != "000002" {
		t.Fatalf("board windows: %+v", rows)
	}
}

func TestBoardResonanceHistoricalAnchorsAndUnavailableSources(t *testing.T) {
	old := sectorAnchorsFn
	t.Cleanup(func() { sectorAnchorsFn = old })
	sectorAnchorsFn = func(_ context.Context, day string, _ ...string) ([]DesktopSectorAnchor, error) {
		if day != "2024-11-26" {
			t.Fatalf("anchor day = %q", day)
		}
		return []DesktopSectorAnchor{{Time: "2024-11-25 10:00:00"}, {Time: "2024-11-26 11:01:02", Name: "银行"}}, nil
	}
	p := (AnomalySource{}).Read(t.Context(), AnomalyInput{Date: "20241126", View: "board_resonance", Limit: 99})
	if p.Status != contract.StatusPartial || p.Params["limit"] != 50 {
		t.Fatalf("resonance packet: %+v", p)
	}
	s := p.Data.CurrentState.(map[string]any)
	if len(s["sector_anchors"].([]DesktopSectorAnchor)) != 1 || len(s["board_resonance"].([]boardResonanceRow)) != 0 {
		t.Fatalf("historical rows: %+v", s)
	}
	sectorAnchorsFn = func(context.Context, string, ...string) ([]DesktopSectorAnchor, error) { return nil, errors.New("503") }
	p = (AnomalySource{}).Read(t.Context(), AnomalyInput{Date: "2024-11-26", View: "board_resonance"})
	if p.Status != contract.StatusUnavailable || len(p.Errors) == 0 {
		t.Fatalf("all sources unavailable: %+v", p)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestBoardViewsDispatchDesktopHooks(t *testing.T) {
	useBoardContextSample(t)
	boardCtxAnchors = func(string) ([]board.SectorAnchor, error) { return nil, fmt.Errorf("财联社超时") }
	contextP := BoardMembers(context.Background(), BoardMembersInput{Code: " bk0475 ", View: "context"})
	if contextP.Status != contract.StatusPartial || contextP.Data.CurrentState.(map[string]any)["code"] != "BK0475" {
		t.Fatalf("board context: %+v", contextP)
	}
	// 资金线只读本机库：没给库路径就是 unavailable 并说明原因（读库本身由 data 侧的采集→读取测试覆盖）。
	flowP := BoardRank(context.Background(), BoardRankInput{Type: "concept", View: "flow_lines", Limit: 3})
	if flowP.Status != contract.StatusUnavailable || !strings.Contains(flowP.Errors["flow_lines"], "本机资金快照库") {
		t.Fatalf("flow lines without history db: %+v", flowP)
	}
}

func TestMarketHistoryStyleCompoundsAndOmitsMissingDays(t *testing.T) {
	useClosedDailyBars(t, func(code, _ string, _ int) kline.Series {
		rows := []kline.Bar{{Day: "20261125", PreClose: "100", Close: "110"}, {Day: "2026-11-26", PreClose: "110", Close: "121"}}
		switch code {
		case "sh000852":
			rows[0].Close, rows[1].PreClose, rows[1].Close = "100", "100", "101"
		case "sh000905":
			rows = rows[:1]
		}
		return kline.Series{Source: "fixture", Adjustment: "none", Bars: rows}
	})
	dates := []string{"2026-11-25", "2026-11-26"}
	rows := map[string]*marketHistoryRow{}
	for _, d := range dates {
		rows[d] = &marketHistoryRow{Date: d, StylePct: map[string]float64{}}
	}
	summary, gaps := addMarketHistoryStyle(t.Context(), rows, dates)
	if len(gaps) != 1 || math.Abs(summary["hs300"]-21) > 1e-9 || math.Abs(summary["large_vs_small_spread_pct"]-20) > 1e-9 {
		t.Fatalf("style summary: %v, gaps=%v", summary, gaps)
	}
	if v, ok := rows[dates[0]].StylePct["zz1000"]; !ok || v != 0 {
		t.Fatalf("explicit zero lost: %+v", rows[dates[0]])
	}
	if _, ok := rows[dates[1]].StylePct["zz500"]; ok {
		t.Fatalf("missing session became known: %+v", rows[dates[1]])
	}
}

func TestMarketRankMainFlowFallback(t *testing.T) {
	q := market.MarketQuotes{AsOf: "2026-11-26 15:00:00", Provider: "tdx-daily-package", Universe: 2,
		Rows: []market.MarketSnapshotRow{{Code: "sh600001", Board: "主板", ChangePct: floatPtr(1)}, {Code: "sz300001", Board: "创业板", ChangePct: floatPtr(-1)}}}
	req := market.MarketRankRequest{Field: "main_net_pct", Limit: 1, Boards: []string{"主板"}}
	fallback := func(context.Context) (market.MarketQuotes, market.QuotesState) {
		got := q
		got.Provider = "eastmoney"
		got.Rows = append([]market.MarketSnapshotRow{}, q.Rows...)
		got.Rows[0].MainNetPct, got.Rows[1].MainNetPct = floatPtr(0), floatPtr(8)
		return got, market.QuotesState{FetchedAt: "2026-11-26 17:00:00"}
	}
	rank := rankMarketQuotes(t.Context(), req, q, market.QuotesState{}, fallback)
	if rank.Provider != "eastmoney" || rank.Matched != 1 || rank.Rows[0].Code != "sh600001" || *rank.Rows[0].MainNetPct != 0 {
		t.Fatalf("fallback rank = %+v", rank)
	}
	packet, err := readMarketRank(t.Context(), MarketRankInput{Field: "main_net"}, func(req market.MarketRankRequest) market.MarketRankResult {
		return rankMarketQuotes(t.Context(), req, q, market.QuotesState{}, func(context.Context) (market.MarketQuotes, market.QuotesState) {
			return market.MarketQuotes{}, market.QuotesState{Error: "上游 503"}
		})
	})
	if err != nil || packet.Status != contract.StatusPartial || len(packet.Data.Gaps) != 1 ||
		!strings.Contains(packet.Data.Gaps[0], "tdx-daily-package") || !strings.Contains(packet.Data.Gaps[0], "503") {
		t.Fatalf("fallback failure = %+v, %v", packet, err)
	}
	offline := rankMarketQuotes(resolve.WithOffline(t.Context()), req, q, market.QuotesState{}, func(context.Context) (market.MarketQuotes, market.QuotesState) {
		t.Fatal("offline contacted Eastmoney")
		return market.MarketQuotes{}, market.QuotesState{}
	})
	if !strings.Contains(offline.Error, "离线") {
		t.Fatalf("offline gap = %+v", offline)
	}
}

func TestStockContextLHBAndDailyPath(t *testing.T) {
	oldRank, oldSeat := lhbLiveRank, lhbLiveSeats
	t.Cleanup(func() { lhbLiveRank, lhbLiveSeats = oldRank, oldSeat })
	day, code := "2026-11-26", "sh600001"
	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) {
		return []models.LongTigerRankData{
			{TRADEDATE: day, SECUCODE: "600001.SH", BILLBOARDDEALAMT: 20, BILLBOARDNETAMT: 8},
			{TRADEDATE: day, SECUCODE: "600001.SH", BILLBOARDDEALAMT: 10, BILLBOARDNETAMT: 2},
		}, nil
	}
	lhbLiveSeats = func(context.Context, string, string) (*models.LhbSeatDetailData, error) {
		row := models.LhbSeatItem{OperateDeptName: "机构席位", SeatType: "机构", Buy: 10, Sell: 2}
		return &models.LhbSeatDetailData{TradeDate: day, BuySeats: []models.LhbSeatItem{row}, SellSeats: []models.LhbSeatItem{row}}, nil
	}
	state, gap := stockContextLHB(t.Context(), day, code)
	if gap != "" || state["on_lhb"] != true || state["net_buy"] != float64(8) ||
		state["seats"].(map[string]contextSeatTotals)["institution"].Net != 8 {
		t.Fatalf("lhb context: %v, %s", state, gap)
	}
	absent, gap := stockContextLHB(t.Context(), day, "sh600002")
	if gap != "" || absent["on_lhb"] != false {
		t.Fatalf("confirmed absent: %v, %s", absent, gap)
	}
	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) { return nil, errLHBFixture }
	unknown, gap := stockContextLHB(t.Context(), day, code)
	if unknown != nil || gap == "" {
		t.Fatalf("unknown membership: %v, %s", unknown, gap)
	}
	bars := make([]contextDailyBar, 61)
	for i := range bars {
		bars[i] = contextDailyBar{day: "2026-11-25", close: 10, high: 10, low: 8, amount: 100}
	}
	bars[60] = contextDailyBar{day: day, close: 12, high: 13, low: 11, amount: 250}
	path := summarizeStockPath(bars, day)
	if path["is_60d_high"] != true || path["vol_ratio_20d"] != 2.5 ||
		math.Abs(path["ret_60d"].(float64)-20) > 1e-9 || math.Abs(path["pre20d_drawdown"].(float64)+20) > 1e-9 {
		t.Fatalf("stock path: %v", path)
	}
}

func TestStockContextAnomaliesRetainsSourceGaps(t *testing.T) {
	old := sectorAnchorsFn
	t.Cleanup(func() { sectorAnchorsFn = old })
	sectorAnchorsFn = func(context.Context, string, ...string) ([]DesktopSectorAnchor, error) { return nil, errors.New("503") }
	day := "2026-11-26"
	state, gaps := stockContextAnomalies(t.Context(), day, "sh600001", []string{"银行"}, []anomalyEvent{{Type: 4}}, nil, nil)
	if len(gaps) != 1 || !strings.Contains(gaps[0], "503") || len(state.(map[string]any)["history"].([]map[string]any)) != 1 {
		t.Fatalf("anomaly state = %v, gaps = %v", state, gaps)
	}
}
