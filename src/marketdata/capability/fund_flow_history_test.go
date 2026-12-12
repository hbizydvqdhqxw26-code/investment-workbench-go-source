package capability

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func createFundFlowArchive(t *testing.T, path, seed string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE fund_flow_daily (board_type TEXT, code TEXT, name TEXT, trade_date TEXT,
		net_inflow INTEGER, last_snap_time TEXT, complete BOOLEAN);` + seed)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFundFlowHistoryKeepsRecordedZeroAndReportsGaps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	createFundFlowArchive(t, path, `INSERT INTO fund_flow_daily VALUES
		('industry','BK0475','银行','2026-11-10',0,'2026-11-10 15:01:02',1),
		('industry','BK0475','银行','2026-11-12',-25,'2026-11-12 14:00:00',0),
		('concept','BK0475','其他类型','2026-11-11',77,'2026-11-11 15:00:00',1);`)
	calendar := func(day time.Time) market.TradingDayVerdict {
		return market.TradingDayVerdict{Known: day.Day() != 13, IsTrading: true}
	}
	in := FundFlowHistoryInput{Kind: "industry", Code: "bk0475", StartDate: "2026-11-10", EndDate: "2026-11-13"}
	source := AnomalySource{HistoryDB: path}
	packet, err := source.readFundFlowHistory(t.Context(), in, false, calendar)
	if err != nil || packet.Status != "partial" || packet.AsOf == nil || *packet.AsOf != "2026-11-12" || packet.FetchedAt == nil || *packet.FetchedAt != "2026-11-12 14:00:00" {
		t.Fatalf("packet = %+v, %v", packet, err)
	}
	state := packet.Data.CurrentState.(fundFlowHistoryState)
	if state.Rows != 2 || state.CompleteDays != 1 || state.PartialDays != 1 ||
		!reflect.DeepEqual(state.MissingDates, []string{"2026-11-11"}) || !reflect.DeepEqual(state.CalendarUnknownDates, []string{"2026-11-13"}) {
		t.Fatalf("coverage = %+v", state)
	}
	rows := packet.Data.Process.([]FundFlowHistoryDay)
	if rows[0].NetInflow != 0 || !rows[0].Complete || rows[1].NetInflow != -25 || rows[1].Complete {
		t.Fatalf("rows = %+v", rows)
	}
	if _, err := packet.JSON(); err != nil {
		t.Fatal(err)
	}
	in.Kind = ""
	packet, err = source.readFundFlowHistory(t.Context(), in, true, calendar)
	if err != nil || packet.Status != "unavailable" || packet.Errors["kind"] == "" {
		t.Fatalf("ambiguous board = %+v, %v", packet, err)
	}
}

func TestFundFlowHistorySeparatesNoRecordFromUnavailableDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	in := FundFlowHistoryInput{Kind: "concept", Code: "BK0475", StartDate: "2026-11-13", EndDate: "2026-11-13"}
	source := AnomalySource{HistoryDB: path}
	calendar := func(time.Time) market.TradingDayVerdict {
		return market.TradingDayVerdict{Known: true, IsTrading: true}
	}
	read := func() Packet {
		p, err := source.readFundFlowHistory(t.Context(), in, false, calendar)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.JSON(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := read(); p.Status != "unavailable" || p.Data != nil {
		t.Fatalf("absent file = %+v", p)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("read created the archive: %v", err)
	}
	createFundFlowArchive(t, path, "")
	if p := read(); p.Status != "empty" || p.FetchedAt != nil || p.Data.CurrentState.(fundFlowHistoryState).MissingDates[0] != in.EndDate {
		t.Fatalf("empty archive = %+v", p)
	}
}

func TestFundFlowHistoryExcludesKnownNonTradingDays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	createFundFlowArchive(t, path, `INSERT INTO fund_flow_daily VALUES
		('concept','BK1112','破净股','2026-11-13',100,'2026-11-13 23:50:24',1),
		('concept','BK1112','破净股','2026-11-14',100,'2026-11-14 23:29:08',1),
		('concept','BK1112','破净股','2026-11-15',100,'2026-11-15 23:54:45',1);`)
	calendar := func(day time.Time) market.TradingDayVerdict {
		weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
		return market.TradingDayVerdict{Known: true, IsTrading: !weekend}
	}
	packet, err := (AnomalySource{HistoryDB: path}).readFundFlowHistory(t.Context(), FundFlowHistoryInput{
		Kind: "concept", Code: "BK1112", StartDate: "2026-11-13", EndDate: "2026-11-15",
	}, false, calendar)
	if err != nil || packet.Status != "partial" || packet.Errors["invalid_dates"] == "" {
		t.Fatalf("weekend archive must be partial: %+v, %v", packet, err)
	}
	state := packet.Data.CurrentState.(fundFlowHistoryState)
	if state.Rows != 1 || state.CompleteDays != 1 || !reflect.DeepEqual(state.InvalidDates, []string{"2026-11-14", "2026-11-15"}) {
		t.Fatalf("invalid days leaked into state: %+v", state)
	}
	rows := packet.Data.Process.([]FundFlowHistoryDay)
	if len(rows) != 1 || rows[0].Date != "2026-11-13" {
		t.Fatalf("weekend rows leaked into process: %+v", rows)
	}
}
