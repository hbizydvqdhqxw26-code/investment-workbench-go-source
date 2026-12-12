package data_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"go-stock/backend/data"
)

const (
	oracleDay    = "2025-11-10"
	oracleFuture = "2025-11-11"
	oracleStock  = "sh600519"
)

type publicEntryResult struct {
	Day       string
	Matched   int
	Unknown   int
	Evaluable int
	Codes     []string
}

func TestScreenerPublicEntryOracle(t *testing.T) {
	t.Run("ExplicitCodeWithoutFacts", func(t *testing.T) {
		ctx, _, _ := publicScreenerFixture(t)
		spec := oracleSpec("price", ">=", 1.0)
		spec.Scope.Codes = []string{oracleStock, "sz300750"}
		checkPublicEntries(t, ctx, spec, publicEntryResult{Day: oracleDay, Matched: 1, Unknown: 1, Evaluable: 1, Codes: []string{oracleStock}})
	})
	t.Run("MissingIndustryNegative", func(t *testing.T) {
		ctx, _, _ := publicScreenerFixture(t)
		checkPublicEntries(t, ctx, oracleSpec("industry", "not_contains", "银行"), publicEntryResult{Day: oracleDay, Unknown: 1})
	})
	t.Run("SettledLimitDistance", func(t *testing.T) {
		ctx, _, _ := publicScreenerFixture(t)
		spec := oracleSpec("limit_up_dist_pct", ">=", 9.999)
		spec.Rules = append(spec.Rules, screener.ScreenRule{ID: "upper", Field: "limit_up_dist_pct", Op: "<=", Value: 10.001, Enabled: true})
		checkPublicEntries(t, ctx, spec, publicEntryResult{Day: oracleDay, Matched: 1, Evaluable: 1, Codes: []string{oracleStock}})
	})
	t.Run("UnknownScalarRejected", func(t *testing.T) {
		ctx, _, _ := publicScreenerFixture(t)
		const field = "__acceptance_missing_field__"
		spec := oracleSpec(field, "==", 1.0)
		desktop := data.RunStockScreener(ctx, spec)
		packet, err := capability.ScreenerScan(ctx, capability.ScreenerScanInput{Spec: &spec, Date: oracleDay, Offline: true})
		if err != nil {
			t.Fatal(err)
		}
		if desktop.DataStatus != contract.StatusUnavailable || !strings.Contains(desktop.Error, field) || desktop.MatchedCount != 0 || desktop.UnknownCount != 0 {
			t.Errorf("desktop: status=%s error=%q matched=%d unknown=%d; want structured draft rejection", desktop.DataStatus, desktop.Error, desktop.MatchedCount, desktop.UnknownCount)
		}
		if packet.Status != contract.StatusUnavailable || packet.Data != nil || !strings.Contains(packet.Errors["spec"], field) {
			t.Errorf("capability: status=%s data=%v errors=%v; want structured draft rejection", packet.Status, packet.Data, packet.Errors)
		}
	})
	t.Run("FutureFinancialRecordDoesNotEraseKnownResult", func(t *testing.T) {
		ctx, store, clock := publicScreenerFixture(t)
		spec := oracleSpec("roe", ">=", 10.0)
		initial := financials.Row{Code: oracleStock, ReportDate: "2025-09-30", NoticeDate: "2025-11-07", ROE: oracleNumber(18)}
		revised := financials.Row{Code: oracleStock, ReportDate: initial.ReportDate, NoticeDate: oracleFuture, ROE: oracleNumber(4)}
		dayHit := publicEntryResult{Day: oracleDay, Matched: 1, Evaluable: 1, Codes: []string{oracleStock}}
		futureMiss := publicEntryResult{Day: oracleFuture, Evaluable: 1}
		checkDuckDBFinancialOracle(t, initial, revised, dayHit, futureMiss)
		putOracleFinancials(t, store, oracleDay, initial)
		t.Log("D before appending F")
		checkPublicEntries(t, ctx, spec, dayHit)
		// Repeat the same evaluation after adding the future slice to detect lookahead bias.
		putOracleFinancials(t, store, oracleFuture, revised)
		t.Log("D after appending F")
		checkPublicEntries(t, ctx, spec, dayHit)
		clock.Set(oracleFuture + " 17:00")
		t.Log("F after appending F (control)")
		checkPublicEntries(t, ctx, spec, futureMiss)
	})

	t.Run("StaleFinancialSnapshotBeyondLookbackIsUnknown", func(t *testing.T) {
		ctx, store, _ := publicScreenerFixture(t)
		// 2025-10-22 is 13 trading days before 2025-11-10 (> 10 trading-day freshness window).
		staleDay := "2025-10-22"
		putOracleFinancials(t, store, staleDay, financials.Row{
			Code: oracleStock, ReportDate: "2025-09-30", NoticeDate: staleDay, ROE: oracleNumber(18),
		})
		checkPublicEntries(t, ctx, oracleSpec("roe", ">=", 10), publicEntryResult{Day: oracleDay, Unknown: 1})
	})

	t.Run("PoolMemberWithoutQuoteOrTDXBarHits", func(t *testing.T) {
		ctx := resolve.WithOffline(context.Background())
		store := resolve.NewMemStore()
		t.Cleanup(sources.Use(store))
		path := filepath.Join(t.TempDir(), "calendar.json")
		novDays := make(map[string]bool)
		for day := 1; day <= 30; day++ {
			d := time.Date(2025, time.November, day, 0, 0, 0, 0, market.TradingLocation)
			novDays[d.Format(time.DateOnly)] = d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
		}
		calendar, err := json.Marshal(map[string]any{
			"version": 1,
			"months":  map[string]any{"2025-11": map[string]any{"source": "oracle", "loadedAt": "2025-11-10T00:00:00Z", "days": novDays}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, calendar, 0600); err != nil {
			t.Fatal(err)
		}
		market.ConfigureTradingCalendarCache(path)
		t.Cleanup(func() { market.ConfigureTradingCalendarCache("") })

		clock := testkit.At(oracleDay + " 17:00")
		liveClock := resolve.Clock{Now: clock.Now, Calendar: resolve.OfflineMarketCalendar{}, Location: market.TradingLocation}
		ctx = screener.WithScanClock(ctx, liveClock)
		failFetch := func(context.Context, string, string) ([]byte, error) {
			t.Error("offline fixture attempted network fetch")
			return nil, fmt.Errorf("unexpected fetch")
		}
		t.Cleanup(quotes.Use(resolve.New(quotes.Spec(), liveClock, store, 0)))
		t.Cleanup(pools.Use(pools.NewResolver(liveClock, failFetch, 0)))
		t.Cleanup(financials.Use(financials.NewResolver(liveClock, failFetch, 0)))
		oldTDX := sources.TDXFetch
		t.Cleanup(func() { sources.TDXFetch = oldTDX })
		// Seed prior trading day TDX archive (2025-11-07) so historical panel loads,
		// while oracleDay (2025-11-10) has NO settled TDX bar (HasTargetTDX == false).
		sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
			return []market.TDXDailyRow{{Date: day, Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10, High: 10.5, Low: 9.9, Close: 10, PrevClose: 10, Volume: 20000, AmountYuan: 200000}}, nil
		}
		if _, err := sources.TDXDay(context.Background(), "2025-11-07", true); err != nil {
			t.Fatal(err)
		}
		sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
			return nil, fmt.Errorf("no settled tdx for oracleDay")
		}
		// Seed only same-day validated ZT pool snapshot; no quotes and no TDX bar for oracleDay.
		one := 1
		testkit.Put(t, store, resolve.Key{Dataset: pools.DatasetID, Date: oracleDay}, market.PoolSnapshot{
			Date:      strings.ReplaceAll(oracleDay, "-", ""),
			FetchedAt: oracleDay + " 17:00:00",
			Provider:  "eastmoney-push2ex",
			Status:    string(contract.StatusOK),
			ZT: []market.PoolStock{{
				Code:       oracleStock,
				Name:       "贵州茅台",
				BoardCount: &one,
			}},
		}, "eastmoney-push2ex", pools.Basis)

		// 1) Pool scope with validated pool evidence hits even when quotes and TDX are absent.
		poolSpec := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "pool", Value: "zt"}}
		checkPublicEntries(t, ctx, poolSpec, publicEntryResult{Day: oracleDay, Matched: 1, Evaluable: 1, Codes: []string{oracleStock}})

		// 2) Explicit code with zero facts remains Unknown while pool-evidenced stock hits.
		mixedSpec := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "pool", Value: "zt", Codes: []string{oracleStock, "sz000001"}}}
		checkPublicEntries(t, ctx, mixedSpec, publicEntryResult{Day: oracleDay, Matched: 1, Unknown: 1, Evaluable: 1, Codes: []string{oracleStock}})
	})
}

func oracleSpec(field, op string, value any) screener.ScreenSpec {
	return screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{oracleStock}},
		Rules: []screener.ScreenRule{{ID: "oracle", Field: field, Op: op, Value: value, Enabled: true}},
	}
}

func checkPublicEntries(t *testing.T, ctx context.Context, spec screener.ScreenSpec, want publicEntryResult) {
	t.Helper()
	desktop := data.RunStockScreener(ctx, spec)
	packet, err := capability.ScreenerScan(ctx, capability.ScreenerScanInput{Spec: &spec, Date: want.Day, Offline: true})
	if err != nil || packet.Data == nil {
		t.Fatalf("capability missing scan receipt: err=%v status=%s errors=%v", err, packet.Status, packet.Errors)
	}
	state, ok := packet.Data.CurrentState.(map[string]any)
	if !ok {
		t.Fatalf("capability current_state: %T", packet.Data.CurrentState)
	}
	raw, err := json.Marshal(state["hits"])
	if err != nil {
		t.Fatal(err)
	}
	var hits []struct{ Code string }
	if err := json.Unmarshal(raw, &hits); err != nil {
		t.Fatal(err)
	}
	assert := func(entry string, got publicEntryResult, diagnostic any) {
		t.Helper()
		if got.Day != want.Day || got.Matched != want.Matched || got.Unknown != want.Unknown || got.Evaluable != want.Evaluable || !slices.Equal(got.Codes, want.Codes) {
			t.Errorf("%s: got %+v, want %+v (diagnostic: %v)", entry, got, want, diagnostic)
		}
	}
	desktopResult := publicEntryResult{Day: desktop.TargetDate, Matched: desktop.MatchedCount, Unknown: desktop.UnknownCount, Evaluable: desktop.EvaluableCount}
	for _, row := range desktop.Rows {
		desktopResult.Codes = append(desktopResult.Codes, row.Code)
	}
	assert("desktop", desktopResult, desktop.Error)
	scanResult := publicEntryResult{
		Day: state["target_date"].(string), Matched: state["matched_count"].(int),
		Unknown: state["unknown_count"].(int), Evaluable: state["evaluable_count"].(int),
	}
	for _, hit := range hits {
		scanResult.Codes = append(scanResult.Codes, hit.Code)
	}
	assert("capability", scanResult, packet.Errors)
}

func publicScreenerFixture(t *testing.T) (context.Context, *resolve.MemStore, *testkit.Clock) {
	t.Helper()
	ctx := resolve.WithOffline(context.Background())
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	path := filepath.Join(t.TempDir(), "calendar.json")
	octDays := make(map[string]bool)
	for day := 1; day <= 31; day++ {
		d := time.Date(2025, time.October, day, 0, 0, 0, 0, market.TradingLocation)
		octDays[d.Format(time.DateOnly)] = d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
	}
	novDays := make(map[string]bool)
	for day := 1; day <= 30; day++ {
		d := time.Date(2025, time.November, day, 0, 0, 0, 0, market.TradingLocation)
		novDays[d.Format(time.DateOnly)] = d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
	}
	calendar, err := json.Marshal(map[string]any{
		"version": 1,
		"months": map[string]any{
			"2025-10": map[string]any{"source": "oracle", "loadedAt": "2025-11-10T00:00:00Z", "days": octDays},
			"2025-11": map[string]any{"source": "oracle", "loadedAt": "2025-11-10T00:00:00Z", "days": novDays},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, calendar, 0600); err != nil {
		t.Fatal(err)
	}
	market.ConfigureTradingCalendarCache(path)
	t.Cleanup(func() { market.ConfigureTradingCalendarCache("") })

	clock := testkit.At(oracleDay + " 17:00")
	quoteClock := resolve.Clock{Now: clock.Now, Calendar: resolve.OfflineMarketCalendar{}, Location: market.TradingLocation}
	ctx = screener.WithScanClock(ctx, quoteClock)
	financialClock := testkit.ResolveClock(testkit.At(oracleFuture+" 17:00"), testkit.Calendar{})
	failFetch := func(context.Context, string, string) ([]byte, error) {
		t.Error("offline fixture attempted network fetch")
		return nil, fmt.Errorf("unexpected fetch")
	}
	t.Cleanup(quotes.Use(quotes.NewResolver(quoteClock, store, nil, nil)))
	t.Cleanup(pools.Use(pools.NewResolver(quoteClock, failFetch, 0)))
	t.Cleanup(financials.Use(financials.NewResolver(financialClock, failFetch, 0)))
	oldTDX := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldTDX })
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{{Date: day, Market: "sh", Code: "600519", Name: "贵州茅台", Open: 10, High: 10.5, Low: 9.9, Close: 10, PrevClose: 10, Volume: 20000, AmountYuan: 200000}}, nil
	}
	for _, day := range []string{oracleDay, oracleFuture} {
		if _, err := sources.TDXDay(context.Background(), day, true); err != nil {
			t.Fatal(err)
		}
		asOf := day + " 15:30:00"
		row := market.MarketSnapshotRow{Code: oracleStock, Name: "贵州茅台", AsOf: asOf,
			Open: oracleNumber(10.0), High: oracleNumber(10.6), Low: oracleNumber(9.9),
			Price: oracleNumber(10.5), PE: oracleNumber(20), LimitUp: oracleNumber(11), PreClose: oracleNumber(10), ChangePct: oracleNumber(5),
			Volume: oracleNumber(200), Turnover: oracleNumber(1), FloatMV: oracleNumber(2e9), TotalMV: oracleNumber(3e9)}
		testkit.Put(t, store, resolve.Key{Dataset: quotes.DatasetID, Date: day}, market.MarketQuotes{
			AsOf: asOf, Provider: quotes.SourceTencent, Universe: 1, Rows: []market.MarketSnapshotRow{row},
		}, quotes.SourceTencent, quotes.Basis)
	}
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		t.Error("offline fixture attempted TDX fetch")
		return nil, fmt.Errorf("unexpected TDX fetch")
	}
	return ctx, store, clock
}

func oracleNumber(n float64) *float64 { return &n }

func putOracleFinancials(t *testing.T, store resolve.Store, day string, row financials.Row) {
	t.Helper()
	rows := make([]financials.Row, 1, 3000)
	rows[0] = row
	for i := 1; i < 3000; i++ {
		rows = append(rows, financials.Row{Code: fmt.Sprintf("sz%06d", i), ReportDate: "2025-09-30", NoticeDate: day, ROE: oracleNumber(8)})
	}
	testkit.Put(t, store, resolve.Key{Dataset: financials.DatasetID, Date: day}, financials.MarketSnapshot{
		AsOf: day, Provider: financials.SourceEastmoney, Rows: rows,
	}, financials.SourceEastmoney, financials.Basis)
}

func checkDuckDBFinancialOracle(t *testing.T, initial, revised financials.Row, day, future publicEntryResult) {
	t.Helper()
	// Normal Go CI uses the fixed SQL results below. Setting this to a Python
	// with DuckDB installed re-derives them without importing the Go evaluator.
	python := os.Getenv("SCREENER_DUCKDB_PYTHON")
	if python == "" {
		return
	}
	const script = `
import duckdb, sys
con = duckdb.connect()
print(duckdb.__version__)
con.execute('CREATE TABLE reports (snapshot_date DATE, report_date DATE, notice_date DATE, roe DOUBLE)')
query = '''SELECT CAST(roe >= 10 AS INTEGER) FROM reports
WHERE snapshot_date <= CAST(? AS DATE) AND report_date <= CAST(? AS DATE) AND notice_date <= CAST(? AS DATE)
ORDER BY report_date DESC, notice_date DESC, snapshot_date DESC LIMIT 1'''
args = sys.argv[1:]
con.execute('INSERT INTO reports VALUES (?, ?, ?, ?)', args[:4])
print(con.execute(query, [args[0]] * 3).fetchone()[0])
con.execute('INSERT INTO reports VALUES (?, ?, ?, ?)', args[4:])
for evaluation_day in (args[0], args[4]):
    print(con.execute(query, [evaluation_day] * 3).fetchone()[0])
`
	cmd := exec.Command(python, "-c", script, day.Day, initial.ReportDate, initial.NoticeDate, fmt.Sprint(*initial.ROE),
		future.Day, revised.ReportDate, revised.NoticeDate, fmt.Sprint(*revised.ROE))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("DuckDB: %v\n%s", err, output)
	}
	fields := strings.Fields(string(output))
	want := []string{fmt.Sprint(day.Matched), fmt.Sprint(day.Matched), fmt.Sprint(future.Matched)}
	if len(fields) != 4 || !slices.Equal(fields[1:], want) {
		t.Fatalf("DuckDB: got %q, want version and %v", output, want)
	}
	t.Logf("DuckDB %s: D before F=%s, D after F=%s, F=%s", fields[0], fields[1], fields[2], fields[3])
}
