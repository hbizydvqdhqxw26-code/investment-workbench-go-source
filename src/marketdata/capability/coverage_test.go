package capability

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestCoverageVerifiesArchiveFilesAndCountsObservedEvents(t *testing.T) {
	root := poolDays{}
	writePoolDay(t, root, "20261111", map[string]string{
		"zt":  `{"c":"000530","lbc":2}`,
		"yzt": `{"c":"000530.SZ","ylbc":1,"p":1000,"ztp":1000,"zdp":0}`,
		"dt":  "missing", "zb": "corrupt",
	})
	writePoolDay(t, root, "20261110", nil)
	root["20261112"] = nil // 这一天的记录读不出来
	usePools(t, root)
	history := eventDB(t, true)
	db, err := sql.Open("sqlite", history)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO stock_change_history(id,change_date,change_time,stock_code,change_type)
		VALUES (14,'2026-11-11','10:00:01','SZ000530',4),
		       (15,'2026-11-11','10:00:02','000530.SZ',16),
		       (16,'2026-11-11','invalid','000530',16),
		       (17,'2026-11-12','09:30:00','000530',8)`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("fixture database: %v / %v", err, closeErr)
	}
	before, err := os.ReadFile(history)
	if err != nil {
		t.Fatal(err)
	}

	p, err := (AnomalySource{HistoryDB: history}).Coverage(t.Context())
	if err != nil || p.Status != "partial" {
		t.Fatalf("coverage = %+v, %v", p, err)
	}
	state := p.Data.CurrentState.(coverageState)
	if state.MarketState["mode"] != "latest_only" || state.MarketState["availability"] != "not_checked" {
		t.Fatalf("market coverage claimed without fetching: %+v", state.MarketState)
	}
	// 定稿库里只有可读记录：坏掉的那天不入库、不出现在覆盖里（由补数重新取）。
	if len(state.Pools.Dates) != 2 || state.Pools.Status != "partial" {
		t.Fatalf("store coverage = %+v", state.Pools)
	}
	partial, empty := state.Pools.Dates[0], state.Pools.Dates[1]
	if partial.Date != "2026-11-11" || partial.Status != "partial" || *partial.ObservedSecurities != 1 ||
		partial.Pools["zt"].Status != "ok" || *partial.Pools["zt"].Rows != 1 ||
		partial.Pools["dt"].Status != "unavailable" || partial.Pools["dt"].Rows != nil ||
		partial.Pools["zb"].Status != "unavailable" || partial.Errors["ZB"] == "" {
		t.Fatalf("partial archive = %+v", partial)
	}
	if empty.Status != "empty" || *empty.ObservedSecurities != 0 || empty.Pools["zt"].Status != "empty" || *empty.Pools["zt"].Rows != 0 {
		t.Fatalf("valid empty archive = %+v", empty)
	}
	events := state.Anomalies
	if events.Status != "partial" || *events.Records != 15 || *events.InvalidRecords != 1 || len(events.Dates) != 2 ||
		events.Dates[0] != (anomalyDayCoverage{Date: "2026-11-11", Records: 14, Securities: 2}) ||
		events.Dates[1] != (anomalyDayCoverage{Date: "2026-11-10", Records: 1, Securities: 1}) {
		t.Fatalf("event coverage = %+v", events)
	}
	after, err := os.ReadFile(history)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("coverage changed event database: %v", err)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestCoverageDistinguishesEmptyMissingAndUnconfiguredSources(t *testing.T) {
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "absent.json"))
	history := eventDB(t, false)
	createFundFlowArchive(t, history, "")
	createPolicyNewsArchive(t, history, "")
	usePools(t, poolDays{})
	source := AnomalySource{HistoryDB: history}
	missingTable, err := source.Coverage(t.Context())
	if err != nil || missingTable.Status != "partial" || missingTable.Errors["futures_history"] == "" ||
		missingTable.Data.CurrentState.(coverageState).Futures.Status != "unreadable" {
		t.Fatalf("missing futures table = %+v, %v", missingTable, err)
	}
	db, err := sql.Open("sqlite", history)
	if err != nil {
		t.Fatal(err)
	}
	_, createErr := db.Exec("CREATE TABLE futures_position_daily (variety TEXT, contract TEXT, trade_date TEXT)")
	closeErr := db.Close()
	if createErr != nil || closeErr != nil {
		t.Fatalf("empty futures table fixture: %v / %v", createErr, closeErr)
	}
	p, err := source.Coverage(t.Context())
	if err != nil || p.Status != "empty" {
		t.Fatalf("empty sources = %+v, %v", p, err)
	}
	state := p.Data.CurrentState.(coverageState)
	if state.FundFlow.Status != "empty" || state.Futures.Status != "empty" || state.Futures.Contracts == nil ||
		state.Anomalies.Status != "empty" || state.Anomalies.Dates == nil || *state.Anomalies.Records != 0 ||
		state.Pools.Status != "empty" || state.Pools.Dates == nil {
		t.Fatalf("successful zero counts = %+v", state)
	}

	for _, period := range []string{"1d", "5m"} {
		var entry map[string]string
		if err := json.Unmarshal(state.Bars[period], &entry); err != nil || entry["status"] != "unconfigured" {
			t.Fatalf("missing configuration for %s = %s, %v", period, state.Bars[period], err)
		}
	}

	usePools(t, nil)
	p, err = (AnomalySource{}).Coverage(t.Context())
	if err != nil || p.Status != "partial" {
		t.Fatalf("unconfigured sources = %+v, %v", p, err)
	}
	state = p.Data.CurrentState.(coverageState)
	if state.Anomalies.Status != "unconfigured" || state.Anomalies.Records != nil ||
		state.Pools.Status != "unavailable" || state.Pools.Dates != nil {
		t.Fatalf("unconfigured source marked empty: %+v", state)
	}

	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.db")
	p, err = (AnomalySource{HistoryDB: missing}).Coverage(t.Context())
	if err != nil || p.Status != "partial" {
		t.Fatalf("missing sources = %+v, %v", p, err)
	}
	state = p.Data.CurrentState.(coverageState)
	if state.Anomalies.Status != "unavailable" || state.Anomalies.Records != nil || p.Errors["anomaly_process"] == "" ||
		state.Pools.Status != "unavailable" || state.Pools.Dates != nil || p.Errors["pool_snapshot"] == "" {
		t.Fatalf("missing source marked empty: %+v", state)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("coverage created a database: %v", err)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
}

func TestCoverageIgnoresWeekendFundFlowAndReportsDailyArchives(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "absent.json"))
	calendarPath := filepath.Join(root, "trading-calendar.json")
	if err := os.WriteFile(calendarPath, []byte(`{"version":1,"years":{"2019":{"entries":{}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	market.ImportArchivedTradingCalendar(calendarPath)
	path := eventDB(t, false)
	createFundFlowArchive(t, path, `INSERT INTO fund_flow_daily VALUES
		('industry','BK0475','银行','2019-11-15',0,'2019-11-15 15:03:12',1),
		('industry','BK0475','银行','2019-11-16',10,'2019-11-16 15:03:12',1)`)
	createPolicyNewsArchive(t, path, "")
	usePools(t, poolDays{})
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE futures_position_daily (variety TEXT, contract TEXT, trade_date TEXT);
		CREATE TABLE tdx_daily_bars (trade_date TEXT);
		INSERT INTO tdx_daily_bars VALUES ('2019-11-14'),('2019-11-15');
		CREATE TABLE tdx_index_daily (trade_date TEXT);
		INSERT INTO tdx_index_daily VALUES ('2019-11-15')`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("coverage fixture: %v / %v", err, closeErr)
	}
	p, err := (AnomalySource{HistoryDB: path}).Coverage(t.Context())
	if err != nil || p.Status != "ok" || p.Errors["fund_flow_history"] != "" {
		t.Fatalf("coverage = %+v, %v", p, err)
	}
	state := p.Data.CurrentState.(coverageState)
	if len(state.FundFlow.IgnoredNonTradingDates) != 1 || state.FundFlow.IgnoredNonTradingDates[0] != "2019-11-16" ||
		len(state.FundFlow.Kinds) != 1 || state.FundFlow.Kinds[0].Rows != 1 || state.FundFlow.Kinds[0].EndDate != "2019-11-15" {
		t.Fatalf("fund flow coverage = %+v", state.FundFlow)
	}
	if len(state.TDXDaily) != 1 || state.TDXDaily[0].Samples != 2 || state.TDXDaily[0].StartDate != "2019-11-14" ||
		len(state.IndexDaily) != 1 || state.IndexDaily[0].Samples != 1 || state.DailyQuery["tool"] != "daily_bars" {
		t.Fatalf("daily archive coverage = %+v / %+v", state.TDXDaily, state.IndexDaily)
	}
}
