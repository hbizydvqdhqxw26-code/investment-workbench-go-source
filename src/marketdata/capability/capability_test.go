package capability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/markettest"
)

const testDay = "2026-11-11"
const testCode = "000530"

func TestAnomalyCoverageIgnoresClosedDaysKeepsUnknown(t *testing.T) {
	path := eventDB(t, false)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, day := range []string{"2026-11-14", "2026-11-15", "2026-11-30", "2099-01-01"} {
		if _, err := db.Exec("INSERT INTO stock_change_history(change_date,change_time,stock_code,change_type) VALUES (?,'09:30:00','600000',4)", day); err != nil {
			t.Fatal(err)
		}
	}
	got, err := queryAnomalyCoverage(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "ok" || got.Records == nil || *got.Records != 2 || got.InvalidRecords == nil || *got.InvalidRecords != 0 || len(got.Dates) != 2 || got.Dates[0].Date != "2099-01-01" || got.Dates[1].Date != "2026-11-30" {
		t.Fatalf("coverage=%+v", got)
	}
}

func eventDB(t *testing.T, populated bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source #1.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE stock_change_history (
		id INTEGER PRIMARY KEY, change_date TEXT, change_time TEXT, stock_code TEXT, stock_name TEXT,
		change_type INTEGER, type_name TEXT, volume INTEGER, price REAL, change_rate REAL, amount REAL,
		industry TEXT, concept TEXT
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if !populated {
		return path
	}
	for i := 10; i >= 0; i-- {
		kind := 4
		if i%2 == 1 {
			kind = 16
		}
		_, err = db.Exec(`INSERT INTO stock_change_history(id,change_date,change_time,stock_code,change_type,volume)
			VALUES (?,?,?,?,?,0)`, i+1, testDay, fmt.Sprintf("09:%02d:15", 30+i), testCode, kind)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO stock_change_history(id,change_date,change_time,stock_code,change_type)
		VALUES (12,'2026-11-10','09:30:15','000530',16),(13,'2026-11-11','10:00:00','000531',16)`)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func poolFixture(t *testing.T, day, fetched, zt, zb string) poolDays {
	t.Helper()
	at, err := time.Parse(time.RFC3339, fetched)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for kind, content := range map[string]string{"zt": zt, "zb": zb} {
		if content != "missing" {
			rows[kind] = content
		}
	}
	snap := markettest.PoolSnapshot(day, at, rows)
	return poolDays{day: &snap}
}

func TestAnomalyObservationsAndPoolEvidence(t *testing.T) {
	history := eventDB(t, true)
	row := `{"c":"000530","zbc":100,"fbt":93015,"lbt":100000}`
	for _, tc := range []struct {
		name, day, at, zt, zb, wantStatus, wantBasis, wantClose string
	}{
		{"confirmed", "20261111", "2026-11-11T15:30:01+08:00", row, "", "ok", "pool_snapshot", sealed},
		{"opened at close", "20261111", "2026-11-11T15:30:01+08:00", "", row, "ok", "pool_snapshot", opened},
		{"cross-day", "20261110", "2026-11-10T15:30:01+08:00", row, "", "partial", "last_event", unknown},
		{"intraday", "20261111", "2026-11-11T14:30:01+08:00", row, "", "partial", "last_event", unknown},
		{"incomplete", "20261111", "2026-11-11T15:30:01+08:00", row, "missing", "partial", "last_event", unknown},
		{"contradictory", "20261111", "2026-11-11T15:30:01+08:00", row, row, "partial", "last_event", unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usePools(t, poolFixture(t, tc.day, tc.at, tc.zt, tc.zb))
			source := AnomalySource{HistoryDB: history}
			p := source.Read(t.Context(), AnomalyInput{Code: testCode})
			if _, err := p.JSON(); err != nil {
				t.Fatal(err)
			}
			state := p.Data.CurrentState.(anomalyState)
			process := p.Data.Process.(anomalyProcess)
			if p.Status != tc.wantStatus || state.CloseState != tc.wantClose || *state.Basis != tc.wantBasis {
				t.Fatalf("status = %s, state = %+v, errors = %v", p.Status, state, p.Errors)
			}
			if *process.Date != testDay || *process.Seals != 6 || *process.Opens != 5 || len(process.Events) != 11 {
				t.Fatalf("process changed by archive evidence: %+v", process)
			}
			for i, e := range process.Events {
				if e.EvidenceID != fmt.Sprintf("stock_change_history:%d", i+1) || !e.IsChange {
					t.Fatalf("unexpected event %d: %+v", i, e)
				}
			}
			if e := process.Events[0]; e.Price != nil || e.Volume == nil || *e.Volume != 0 {
				t.Fatalf("missing price or real zero lost: %+v", e)
			}
		})
	}
}

func TestAnomalyEmptyAndFailure(t *testing.T) {
	history := eventDB(t, false)
	usePools(t, poolFixture(t, "20261111", "2026-11-11T15:30:01+08:00", "", ""))
	p := (AnomalySource{HistoryDB: history}).Read(t.Context(), AnomalyInput{Code: testCode, Date: testDay})
	if p.Status != "empty" || p.Data == nil || len(p.Errors) != 0 {
		t.Fatalf("empty = %+v", p)
	}
	usePools(t, nil)
	p = (AnomalySource{HistoryDB: history}).Read(t.Context(), AnomalyInput{Code: testCode, Date: testDay})
	if p.Status != "partial" || p.Errors["pools"] == "" {
		t.Fatalf("missing archive = %+v", p)
	}
	p = (AnomalySource{HistoryDB: history}).Read(t.Context(), AnomalyInput{Code: testCode})
	if p.Status != "empty" || p.AsOf != nil {
		t.Fatalf("undated empty = %+v", p)
	}
	path := filepath.Join(t.TempDir(), "absent.db")
	p = (AnomalySource{HistoryDB: path}).Read(t.Context(), AnomalyInput{Code: testCode, Date: testDay})
	if p.Status != "unavailable" || p.Data != nil || p.Errors["history"] == "" {
		t.Fatalf("failure = %+v", p)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only path created: %v", err)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
	usePools(t, poolFixture(t, "20261111", "2026-11-11T15:30:01+08:00", `{"c":"000530"}`, ""))
	p = (AnomalySource{HistoryDB: path}).Read(t.Context(), AnomalyInput{Code: testCode, Date: testDay})
	if p.Status != "partial" || p.Data.CurrentState.(anomalyState).CloseState != sealed {
		t.Fatalf("valid archive lost on history failure: %+v", p)
	}
	process := p.Data.Process.(anomalyProcess)
	if len(process.Events) != 0 || process.Seals != nil || process.Opens != nil {
		t.Fatalf("pool fabricated events: %+v", process)
	}
}

func TestMarketStateRetainsSourceCoverage(t *testing.T) {
	zero := float64(0)
	overview := market.MarketOverview{
		Provider: "Eastmoney", AsOf: "2026-11-11 15:01:00", FetchedAt: "2026-11-11 15:02:00",
		Indices:        []market.MarketIndexQuote{{Code: "sh000001", AsOf: "2026-11-11 15:00:00", Amount: &zero}},
		IndexFetchedAt: "2026-11-11 15:03:00", AmountSH: &zero, Quoted: 2, Universe: 3, Sample: 1, Up: 1, Unknown: 1,
	}
	trend := market.MarketTrend{
		Provider: "Tencent", AsOf: "2026-11-12 15:00:00", FetchedAt: "2026-11-12 15:01:00",
		Amount: market.AmountTrend{TodayDate: "2026-11-12", LastTime: "15:00", Today: []market.AmountPoint{{Time: "15:00"}}},
	}
	p := marketStatePacket(overview, trend, "")
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
	if p.Status != "partial" || p.AsOf != nil || p.FetchedAt != nil {
		t.Fatalf("market clocks or coverage: %+v", p)
	}
	current := p.Data.CurrentState.(marketCurrent)
	// 两市成交额沪、深、合计都来自同一份分时累计（上证 + 深证综指），不取报价里的单边金额。
	if current.AmountSH == nil || *current.AmountSH != 0 || current.AmountSZ == nil || current.AmountTotal == nil || current.Overview.Unknown != 1 {
		t.Fatalf("market state: %+v", current)
	}
	amount := p.Data.Process.(marketProcess).Amount
	if amount.PrevTotal != nil || amount.DiffPct != nil || amount.TodayTotal != 0 {
		t.Fatalf("market process: %+v", amount)
	}
	p = marketStatePacket(market.MarketOverview{Error: "upstream unavailable"}, market.MarketTrend{Error: "upstream unavailable"}, "")
	if p.Status != "unavailable" || p.Data != nil || len(p.Errors) != 2 {
		t.Fatalf("unavailable market: %+v", p)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestMarketStateWaitIsCancelable(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	out := make(chan error, 1)
	go func() {
		_, err := readMarketState(ctx, MarketInput{}, func() market.MarketOverview {
			close(started)
			<-release
			return market.MarketOverview{}
		}, func() market.MarketTrend {
			<-release
			return market.MarketTrend{}
		})
		out <- err
	}()
	<-started
	cancel()
	select {
	case err := <-out:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled call waited for upstream")
	}
}

func TestMarketStateViewsSkipUnrequestedSources(t *testing.T) {
	sh, sz, total := 123.0, 456.0, 579.0
	overview := market.MarketOverview{
		Provider: "Eastmoney", AsOf: testDay, Quoted: 5, Sample: 5,
		Indices: make([]market.MarketIndexQuote, 5), AmountSH: &sh, AmountSZ: &sz, AmountTotal: &total,
		AmountAsOf: testDay + " 14:59:00", AmountProvider: "Eastmoney",
	}
	trend := market.MarketTrend{
		Provider: "Tencent", AsOf: testDay, Indices: make([]market.IndexTrend, 5),
		Amount: market.AmountTrend{
			TodayDate: testDay, LastTime: "15:00", Provider: "Tencent",
			TodaySH: 124, TodaySZ: 457, TodayTotal: 581, Today: []market.AmountPoint{{Time: "15:00", Cum: 581}},
		},
	}
	for i := range overview.Indices {
		overview.Indices[i].AsOf = testDay
		trend.Indices[i].Date = testDay
	}
	for _, tc := range []struct {
		view           string
		state, process bool
	}{
		{"state", true, false},
		{"process", false, true},
		{"full", true, true},
		{"", true, true},
	} {
		t.Run(tc.view, func(t *testing.T) {
			overviewCalled, trendCalled := false, false
			packet, err := readMarketState(t.Context(), MarketInput{View: tc.view}, func() market.MarketOverview {
				overviewCalled = true
				return overview
			}, func() market.MarketTrend {
				trendCalled = true
				return trend
			})
			if err != nil || packet.Status != "ok" || packet.Data == nil {
				t.Fatalf("market view = %+v, %v", packet, err)
			}
			if overviewCalled != tc.state || trendCalled != tc.process {
				t.Fatalf("unexpected upstream calls overview=%t trend=%t", overviewCalled, trendCalled)
			}
			if (packet.Data.CurrentState != nil) != tc.state || (packet.Data.Process != nil) != tc.process ||
				len(packet.Errors) != 0 || len(packet.Data.Gaps) != 0 {
				t.Fatalf("unrequested section was returned or treated as missing: %+v", packet.Data)
			}
			if tc.state {
				current := packet.Data.CurrentState.(marketCurrent)
				wantSH, wantSZ, wantTotal := sh, sz, total
				wantAsOf, wantProvider := overview.AmountAsOf, overview.AmountProvider
				if tc.process {
					wantSH, wantSZ, wantTotal = trend.Amount.TodaySH, trend.Amount.TodaySZ, trend.Amount.TodayTotal
					wantAsOf, wantProvider = testDay+" 15:00:00", trend.Amount.Provider
				}
				if current.AmountSH == nil || *current.AmountSH != wantSH ||
					current.AmountSZ == nil || *current.AmountSZ != wantSZ ||
					current.AmountTotal == nil || *current.AmountTotal != wantTotal ||
					current.AmountAsOf == nil || *current.AmountAsOf != wantAsOf ||
					current.AmountProvider == nil || *current.AmountProvider != wantProvider {
					t.Fatalf("current amount = %+v, want %.2f + %.2f = %.2f from %s at %s", current, wantSH, wantSZ, wantTotal, wantProvider, wantAsOf)
				}
			}
			evidence := packet.Data.Evidence.(map[string]any)
			for _, part := range []struct {
				key       string
				requested bool
			}{{"overview", tc.state}, {"index_quotes", tc.state}, {"trend", tc.process}} {
				status := evidence[part.key].(map[string]any)["status"]
				if (status == "ok") != part.requested || (status == "not_requested") == part.requested {
					t.Fatalf("unexpected %s evidence status: %v", part.key, status)
				}
			}
			if _, err := packet.JSON(); err != nil {
				t.Fatal(err)
			}
		})
	}
	packet, err := readMarketState(t.Context(), MarketInput{View: "archive"}, nil, nil)
	if err != nil || packet.Status != "unavailable" || packet.Errors["view"] == "" {
		t.Fatalf("invalid view = %+v, %v", packet, err)
	}
}

func TestMarketStateKeepsAmountWhenQuotesAreUnavailable(t *testing.T) {
	sh, sz, total := 123.0, 456.0, 579.0
	packet := marketStatePacket(market.MarketOverview{
		AmountSH: &sh, AmountSZ: &sz, AmountTotal: &total,
		AmountAsOf: testDay + " 15:00:00", AmountProvider: "Tencent",
	}, market.MarketTrend{}, "state")
	if packet.Status != "partial" || packet.Data == nil {
		t.Fatalf("state with available amount = %+v", packet)
	}
}

func TestMarketStateKeepsValidAmountWhenAnotherIndexIsUnavailable(t *testing.T) {
	trend := market.MarketTrend{
		RetryError: "科创50 分时来源暂不可用",
		Amount: market.AmountTrend{
			TodayDate: testDay, LastTime: "10:14", Provider: "TickFlow",
			TodaySH: 100, TodaySZ: 200, TodayTotal: 300,
			Today: []market.AmountPoint{{Time: "10:14", Cum: 300}},
		},
	}
	packet := marketStatePacket(market.MarketOverview{}, trend, "full")
	current := packet.Data.CurrentState.(marketCurrent)
	if current.AmountTotal == nil || *current.AmountTotal != 300 || current.AmountAsOf == nil || *current.AmountAsOf != testDay+" 10:14:00" {
		t.Fatalf("unrelated index failure hid the valid amount: %+v", packet)
	}
}

func TestMarketStateDoesNotPublishTruncatedAmountInFullView(t *testing.T) {
	overview := market.MarketOverview{
		Provider: "Tencent", AsOf: testDay + " 15:00:00", FetchedAt: testDay + " 15:20:00",
		Indices: make([]market.MarketIndexQuote, 5), Quoted: 5, Sample: 5,
		Error: "两市成交额 两市 " + testDay + " 成交额分钟不齐，累计截至 10:14",
	}
	for i := range overview.Indices {
		overview.Indices[i].AsOf = testDay + " 15:00:00"
	}
	trend := market.MarketTrend{
		Provider: "Tencent", AsOf: testDay + " 10:14:00", FetchedAt: testDay + " 15:20:00",
		Indices:    make([]market.IndexTrend, 5),
		Error:      "两市成交额 两市 " + testDay + " 成交额分钟不齐，累计截至 10:14",
		RetryError: "两市成交额 两市 " + testDay + " 成交额分钟不齐，累计截至 10:14",
		Amount: market.AmountTrend{
			TodayDate: testDay, LastTime: "10:14", Provider: "Tencent",
			TodaySH: 40000, TodaySZ: 50000, TodayTotal: 90000,
			TodayIncomplete: "两市 " + testDay + " 成交额分钟不齐，累计截至 10:14",
			Today:           []market.AmountPoint{{Time: "10:14", Cum: 90000}},
		},
	}
	packet := marketStatePacket(overview, trend, "full")
	if packet.Status != "partial" || packet.Errors["overview"] == "" || packet.Errors["trend"] == "" {
		t.Fatalf("full view with truncated amount should be partial with errors: %+v", packet)
	}
	current := packet.Data.CurrentState.(marketCurrent)
	if current.AmountTotal != nil || current.AmountSH != nil || current.AmountSZ != nil {
		t.Fatalf("full view must not copy truncated trend amount into current_state: %+v", current)
	}
}
