package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestScreenerScanM4AuxiliaryFieldsAndHistoricalIsolation(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	day := "2026-11-24"
	clk := testkit.ResolveClock(testkit.At("2026-11-25 10:00"), testkit.Calendar{})

	// Seed TDX daily bars + quotes (with dividend_yield) + constituents + unlock + hotrank + pledge
	oldTDX := sources.TDXFetch
	sources.TDXFetch = func(ctx context.Context, d string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: 1450, High: 1465, Low: 1445, Close: 1460, PrevClose: 1442, Volume: 10000, AmountYuan: 1.46e9},
			{Date: d, Market: "sz", Code: "300750", Name: "宁德时代", Open: 245, High: 252, Low: 244, Close: 250, PrevClose: 242, Volume: 20000, AmountYuan: 5e9},
			{Date: d, Market: "bj", Code: "920002", Name: "万达轴承", Open: 45, High: 47, Low: 45, Close: 46, PrevClose: 45.8, Volume: 5000, AmountYuan: 2.3e7},
		}, nil
	}
	defer func() { sources.TDXFetch = oldTDX }()
	if _, err := sources.TDXDay(context.Background(), day, true); err != nil {
		t.Fatal(err)
	}
	if _, err := sources.TDXDay(context.Background(), "2026-11-20", true); err != nil {
		t.Fatal(err)
	}

	f64 := func(v float64) *float64 { return &v }
	qSnap := market.MarketQuotes{
		AsOf: day + " 15:00:00", Provider: quotes.SourceTencent, Universe: 3,
		Rows: []market.MarketSnapshotRow{
			{Code: "sh600519", Name: "贵州茅台", Price: f64(1460), Open: f64(1450), High: f64(1470), Low: f64(1445), PreClose: f64(1442), ChangePct: f64(1.25), PE: f64(25), Volume: f64(10000), Amount: f64(1.46e9), Turnover: f64(0.8), FloatMV: f64(1.8e12), TotalMV: f64(1.8e12), DividendYield: f64(3.56), AsOf: day + " 15:00:00"},
			{Code: "sz300750", Name: "宁德时代", Price: f64(250), Open: f64(245), High: f64(252), Low: f64(244), PreClose: f64(242), ChangePct: f64(3.31), PE: f64(20), Volume: f64(20000), Amount: f64(5e8), Turnover: f64(1.2), FloatMV: f64(1.0e12), TotalMV: f64(1.1e12), DividendYield: f64(1.20), AsOf: day + " 15:00:00"},
			{Code: "bj920002", Name: "万达轴承", Price: f64(46), Open: f64(45.5), High: f64(47), Low: f64(45), PreClose: f64(45.8), ChangePct: f64(0.44), PE: f64(18), Volume: f64(5000), Amount: f64(2.3e7), Turnover: f64(2.5), FloatMV: f64(2e9), TotalMV: f64(3e9), DividendYield: f64(0.0), AsOf: day + " 15:00:00"},
		},
	}
	qPayload, _ := json.Marshal(qSnap)
	if err := store.Put(context.Background(), resolve.Record{
		Key: resolve.Key{Dataset: quotes.DatasetID, Date: day}, Payload: qPayload,
		Status: contract.StatusOK, Provider: quotes.SourceTencent, Basis: quotes.Basis,
		AsOf: day + " 15:00:00", FetchedAt: day + " 16:00:00", Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	defer quotes.Use(quotes.NewResolver(clk, store,
		func(context.Context) ([]market.UniverseSecurity, string, error) { return nil, "test", nil },
		func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error) {
			return qSnap, nil
		}))()

	constSnap := constituents.Snapshot{
		AsOf: day, Provider: constituents.SourceOfficial,
		CoveredIndexes: []string{"沪深300", "中证500", "中证1000", "科创50", "创业板指"},
		Rows: []constituents.Row{
			{Code: "sh600519", Indexes: []string{"沪深300"}},
			{Code: "sz300750", Indexes: []string{"沪深300", "创业板指"}},
		},
	}
	testkit.Put(t, store, resolve.Key{Dataset: constituents.DatasetID, Date: day}, constSnap, constituents.SourceOfficial, constituents.Basis)
	defer constituents.Use(constituents.NewResolver(clk, nil, 0))()

	conceptSnap := concepts.Snapshot{
		AsOf: day, Complete: true, Provider: concepts.SourceEastmoney,
		Rows: make([]concepts.Row, 0, 3001),
	}
	conceptSnap.Rows = append(conceptSnap.Rows, concepts.Row{Code: "sh600519", Concepts: []string{"白酒"}})
	for i := 1; i <= 3000; i++ {
		conceptSnap.Rows = append(conceptSnap.Rows, concepts.Row{Code: fmt.Sprintf("sz00%04d", 1000+i), Concepts: []string{"测试"}})
	}
	testkit.Put(t, store, resolve.Key{Dataset: concepts.DatasetID, Date: day}, conceptSnap, concepts.SourceEastmoney, concepts.Basis)
	defer concepts.Use(concepts.NewResolver(clk, nil, 0))()

	unlockSnap := events.UnlockSnapshot{
		AsOf: day, WindowDays: 180, Complete: true, Provider: events.SourceEastmoneyUnlock,
		Rows: []events.UnlockRow{{Code: "sz300750", UnlockDate: "2026-12-04", UnlockDays: 10}},
	}
	testkit.Put(t, store, resolve.Key{Dataset: events.DatasetUnlock, Date: day}, unlockSnap, events.SourceEastmoneyUnlock, events.UnlockSpec().Basis)

	pledgeRows := make([]events.PledgeRow, 0, 1005)
	pledgeRows = append(pledgeRows, events.PledgeRow{Code: "sz300750", StatDate: "2026-11-20", PledgeRatio: f64(18.5)})
	for i := 1; i <= 1004; i++ {
		pledgeRows = append(pledgeRows, events.PledgeRow{
			Code: fmt.Sprintf("sz00%04d", 1000+i), StatDate: "2026-11-20", PledgeRatio: f64(5.0),
		})
	}
	pledgeSnap := events.PledgeSnapshot{
		AsOf: day, StatDate: "2026-11-20", AvailableDate: "2026-11-23", Complete: true,
		Provider: events.SourceEastmoneyPledge, CoveredMarkets: []string{"sh", "sz"},
		Rows: pledgeRows,
	}
	testkit.Put(t, store, resolve.Key{Dataset: events.DatasetPledge, Date: day}, pledgeSnap, events.SourceEastmoneyPledge, events.PledgeSpec().Basis)
	defer events.UseResolvers(nil, events.NewUnlockResolver(clk, nil, 0), nil, nil, events.NewPledgeResolver(clk, nil, 0), nil)()

	hotRows := make([]hotrank.Row, 0, 100)
	for i := 1; i <= 100; i++ {
		code := fmt.Sprintf("sz00%04d", 2000+i)
		if i == 5 {
			code = "sz300750"
		}
		hotRows = append(hotRows, hotrank.Row{Code: code, Rank: i})
	}
	hotSnap := hotrank.Snapshot{
		Date: day, MaxRank: 100, Provider: hotrank.SourceTHS,
		Rows: hotRows,
	}
	testkit.Put(t, store, resolve.Key{Dataset: hotrank.DatasetID, Date: day}, hotSnap, hotrank.SourceTHS, hotrank.Basis)
	defer hotrank.Use(hotrank.NewResolver(clk, nil, 0))()

	// 1. Multi-tag index_tags + dividend_yield + unlock_days>=30 + pledge_ratio<=10 => only sh600519 hits
	spec := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "all"},
		Rules: []screener.ScreenRule{
			{ID: "r1", Field: "index_tags", Op: "==", Value: "沪深300", Enabled: true},
			{ID: "r2", Field: "dividend_yield", Op: ">=", Value: 3.0, Enabled: true},
			{ID: "r3", Field: "unlock_days", Op: ">=", Value: 30, Enabled: true},
			{ID: "r4", Field: "pledge_ratio", Op: "<=", Value: 10.0, Enabled: true},
		},
	}
	pkt, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Spec: &spec, Date: day, Offline: true,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	if pkt.Status != contract.StatusOK {
		t.Fatalf("expected StatusOK, got %s pkt=%+v", pkt.Status, pkt)
	}
	raw, _ := json.Marshal(pkt.Data)
	var data struct {
		CurrentState struct {
			MatchedCount int               `json:"matched_count"`
			Hits         []screenerScanHit `json:"hits"`
		} `json:"current_state"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.CurrentState.MatchedCount != 1 || len(data.CurrentState.Hits) != 1 || data.CurrentState.Hits[0].Code != "sh600519" {
		t.Fatalf("expected sh600519 hit in MCP/CLI ScreenerScan, got %+v raw=%s", data, string(raw))
	}

	// 2. Verify hot_rank<=10 hits sz300750 and does NOT count unranked stocks as unknown (contiguous MaxRank=100)
	specHot := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "all"},
		Rules: []screener.ScreenRule{{ID: "r_hot", Field: "hot_rank", Op: "<=", Value: 10, Enabled: true}},
	}
	pktHot, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Spec: &specHot, Date: day, Offline: true,
	})
	if err != nil {
		t.Fatalf("ScreenerScan hot_rank failed: %v", err)
	}
	rawHot, _ := json.Marshal(pktHot.Data)
	var hotData struct {
		CurrentState struct {
			MatchedCount int               `json:"matched_count"`
			UnknownCount int               `json:"unknown_count"`
			Hits         []screenerScanHit `json:"hits"`
		} `json:"current_state"`
	}
	_ = json.Unmarshal(rawHot, &hotData)
	if hotData.CurrentState.MatchedCount != 1 || hotData.CurrentState.UnknownCount != 0 || len(hotData.CurrentState.Hits) != 1 || hotData.CurrentState.Hits[0].Code != "sz300750" {
		t.Fatalf("expected 1 hit (sz300750) + 0 unknown, got %+v raw=%s", hotData, string(rawHot))
	}

	// 3. Blocker #3 regression: historical scan on 2026-11-20 MUST NOT borrow 2026-11-24 constituents/concepts!
	specHist := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{
			{ID: "r_idx", Field: "index_tags", Op: "==", Value: "沪深300", Enabled: true},
			{ID: "r_c", Field: "concept_tags", Op: "contains", Value: "白酒", Enabled: true},
		},
	}
	pktHist, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Spec: &specHist, Date: "2026-11-20", Offline: true,
	})
	if err != nil {
		t.Fatalf("historical scan failed: %v", err)
	}
	rawHist, _ := json.Marshal(pktHist.Data)
	var histData struct {
		CurrentState struct {
			MatchedCount int `json:"matched_count"`
			UnknownCount int `json:"unknown_count"`
		} `json:"current_state"`
	}
	_ = json.Unmarshal(rawHist, &histData)
	if histData.CurrentState.MatchedCount != 0 || histData.CurrentState.UnknownCount != 1 {
		t.Fatalf("Blocker #3 regression: 2026-11-20 scan must NOT borrow 2026-11-24 constituents/concepts, got %+v", histData)
	}

	// 4. Non-blocking #3 regression: SH/SZ-only scope with unknown from ANOTHER rule (forecast unloaded)
	// must NOT emit misleading BJ pledge coverage error!
	specNoBJ := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{
			{ID: "r_pl", Field: "pledge_ratio", Op: "<=", Value: 10.0, Enabled: true},
			{ID: "r_fc", Field: "earnings_forecast_type", Op: "==", Value: "预增", Enabled: true},
		},
	}
	pktNoBJ, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Spec: &specNoBJ, Date: day, Offline: true,
	})
	if err != nil {
		t.Fatalf("no-BJ diagnostic scan failed: %v", err)
	}
	if pktNoBJ.Errors["pledge"] != "" {
		t.Fatalf("Non-blocking #3 regression: SH-only scope must NOT report BJ pledge coverage error, got %q", pktNoBJ.Errors["pledge"])
	}

	// 5. N3 regression: even in Scope="all", when BJ is excluded by ExcludeBoards and SH has nil PledgeRatio (unknown),
	// CLI diagnostic must NOT blame BJ pledge coverage!
	pledgeNullSH := pledgeSnap
	pledgeNullSH.Rows = append([]events.PledgeRow{{Code: "sh600519", StatDate: "2026-11-20", PledgeRatio: nil}}, pledgeSnap.Rows...)
	testkit.Put(t, store, resolve.Key{Dataset: events.DatasetPledge, Date: day}, pledgeNullSH, events.SourceEastmoneyPledge, events.PledgeSpec().Basis)
	specExclBJ := screener.ScreenSpec{
		Scope:   screener.ScreenScope{Kind: "all"},
		Exclude: screener.ScreenExclusions{ExcludeBoards: []string{"北交所"}},
		Rules:   []screener.ScreenRule{{ID: "r_pl", Field: "pledge_ratio", Op: "<=", Value: 10.0, Enabled: true}},
	}
	pktExclBJ, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Spec: &specExclBJ, Date: day, Offline: true,
	})
	if err != nil {
		t.Fatalf("excluded-BJ scan failed: %v", err)
	}
	if pktExclBJ.Errors["pledge"] != "" {
		t.Fatalf("N3 regression: when BJ is excluded and SH nil ratio causes unknown, must NOT emit BJ pledge diagnostic, got %q", pktExclBJ.Errors["pledge"])
	}
}
