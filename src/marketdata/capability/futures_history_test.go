package capability

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFuturesPositionComparisonKeepsNetAndShortMeasuresSeparate(t *testing.T) {
	priorNet, latestNet := int64(-19_080), int64(-18_908)
	priorShort, latestShort := int64(2_209), int64(-1_454)
	source := "eastmoney"
	previous := futuresHistoryRow{TradeDate: "2026-11-12", Source: &source, NetPosition: &priorNet, ShortChange: &priorShort}
	current := futuresHistoryRow{TradeDate: "2026-11-13", Source: &source, NetPosition: &latestNet, ShortChange: &latestShort}
	trading := func(time.Time) market.TradingDayVerdict {
		return market.TradingDayVerdict{Known: true, IsTrading: true}
	}
	unknown := func(time.Time) market.TradingDayVerdict { return market.TradingDayVerdict{} }
	got := compareFuturesPositions(previous, current, unknown)
	if got == nil || *got.NetPositionChange != 172 || *got.CurrentShortChange != -1454 || *got.PreviousShortChange != 2209 ||
		math.Abs(*got.ShortReductionToPriorAdd-65.82) > 0.01 {
		t.Fatalf("comparison mixed net and short position changes: %+v", got)
	}
	previous.TradeDate = "2026-11-11"
	if got := compareFuturesPositions(previous, current, trading); got != nil {
		t.Fatalf("derived a comparison across a missing trade day: %+v", got)
	}
	if got := compareFuturesPositions(previous, current, unknown); got != nil {
		t.Fatalf("derived a comparison across a day with unavailable calendar coverage: %+v", got)
	}
}

func TestFuturesHistoryContractDatesAndUnknowns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE futures_position_daily (variety TEXT, contract TEXT, trade_date TEXT, source TEXT,
		settle_price REAL, long_position INTEGER, long_change INTEGER, short_position INTEGER, short_change INTEGER,
		net_position INTEGER, index_close REAL, index_change REAL, basis REAL, main_observed BOOLEAN,
		first_seen_at DATETIME, updated_at DATETIME)`)
	if err != nil {
		t.Fatal(err)
	}
	source := AnomalySource{HistoryDB: path}
	in := FuturesHistoryInput{Contract: "if2612", StartDate: "2026-11-10", EndDate: "2026-11-13"}
	calendar := func(day time.Time) market.TradingDayVerdict {
		return market.TradingDayVerdict{Known: day.Day() != 12, IsTrading: true}
	}
	read := func(in FuturesHistoryInput) Packet {
		t.Helper()
		packet, err := source.readFuturesHistoryAt(t.Context(), in, calendar, time.Time{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := packet.JSON(); err != nil {
			t.Fatal(err)
		}
		return packet
	}
	if got := read(in); got.Status != "empty" || !strings.Contains(strings.Join(got.Data.Gaps, ""), "归档表为空") {
		t.Fatalf("empty archive: %+v", got)
	}
	_, err = db.Exec(`INSERT INTO futures_position_daily VALUES
		('IF','IF2612','2026-11-10','eastmoney',3967.6,NULL,0,20,1,0,4016.2897,-27.6357,48.6897,1,
		 '2026-11-14 10:31:05.7518762 -0500 EST m=+120.583106401','2026-11-14T22:33:59Z'),
		('IF','IF2612','2026-11-13','eastmoney',4000,10,NULL,20,-1,-10,4000,1,0,0,NULL,'no offset'),
		('IF','IF2609','2026-11-11','eastmoney',4100,40,1,20,-1,20,4100,1,0,1,NULL,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	packet := read(in)
	if packet.Status != "partial" || packet.Layer != "frozen" || *packet.AsOf != "2026-11-13" ||
		*packet.FetchedAt != "2026-11-15 06:33:59" || packet.Errors["updated_at.2026-11-13"] == "" {
		t.Fatalf("query envelope: %+v", packet)
	}
	state := packet.Data.CurrentState.(futuresHistoryState)
	rows := packet.Data.Process.([]futuresHistoryRow)
	if state.Rows != 2 || strings.Join(state.MissingDates, ",") != "2026-11-11" ||
		strings.Join(state.CalendarUnknownDates, ",") != "2026-11-12" {
		t.Fatalf("contract must remain independent: %+v", state)
	}
	if rows[0].LongPosition != nil || rows[0].LongChange == nil || *rows[0].LongChange != 0 ||
		rows[0].Basis == nil || *rows[0].Basis != 48.6897 || *rows[0].FirstSeenAt != "2026-11-14 23:31:05" ||
		rows[1].UpdatedAt != nil || rows[1].MainObserved == nil || *rows[1].MainObserved {
		t.Fatalf("unexpected raw values/instants: %+v", rows)
	}
	paged := in
	paged.PageDays = 2
	latest := read(paged).Params["window"].(*queryWindow)
	if latest.Requested.StartDate != "2026-11-10" || latest.Page.StartDate != "2026-11-12" ||
		latest.Actual.StartDate != "2026-11-13" || latest.Rows != 1 || latest.Complete || latest.ContinueWith["before"] != "2026-11-12" {
		t.Fatalf("latest page: %+v", latest)
	}
	paged.Before = latest.ContinueWith["before"].(string)
	earlier := read(paged).Params["window"].(*queryWindow)
	if earlier.Page.EndDate != "2026-11-11" || earlier.Actual.StartDate != "2026-11-10" ||
		earlier.Rows != 1 || earlier.Complete || earlier.ContinueWith != nil || strings.Join(earlier.MissingDates, ",") != "2026-11-11" {
		t.Fatalf("earlier page: %+v", earlier)
	}
	cov, err := readFuturesCoverage(t.Context(), path)
	if err != nil || cov.Status != "ok" || len(cov.Contracts) != 2 || cov.Contracts[1].Example.Contract != "IF2612" {
		t.Fatalf("coverage: %+v, %v", cov, err)
	}
	in.Contract = "IH2612"
	if got := read(in); got.Status != "empty" || !strings.Contains(strings.Join(got.Data.Gaps, ""), "匹配记录") {
		t.Fatalf("unknown contract must be only archive empty: %+v", got)
	}
	in.Contract = "IF"
	if got := read(in); got.Status != "unavailable" || got.Errors["contract"] == "" {
		t.Fatalf("variety must not create a continuous contract: %+v", got)
	}
	source.HistoryDB = filepath.Join(t.TempDir(), "missing.db")
	in.Contract = "IF2612"
	if got := read(in); got.Status != "unavailable" || got.Data != nil || got.Errors["futures_position_daily"] == "" {
		t.Fatalf("read error must not be empty: %+v", got)
	}
}

func TestNormalizeArchiveTimestampRequiresOffset(t *testing.T) {
	for raw, want := range map[string]string{
		"2026-11-14 10:31:05.7518762 -0500 EST m=+120.583106401": "2026-11-14 23:31:05",
		"2026-11-14T22:33:59Z":          "2026-11-15 06:33:59",
		"2026-11-14 14:33:59+08:00":     "2026-11-14 14:33:59",
		"2026-11-14 10:31:05":           "",
		"2026-13-14 10:31:05 -0500 EST": "",
	} {
		got, ok := normalizeArchiveTimestamp(raw, market.TradingLocation)
		if got != want || ok != (want != "") {
			t.Errorf("%q: got %q, %t; want %q", raw, got, ok, want)
		}
	}
}

func TestFuturesHistoryJoinsTheCorrectSpotIndexOnTheSameDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE futures_position_daily (variety TEXT, contract TEXT, trade_date TEXT, source TEXT,
		settle_price REAL, long_position INTEGER, long_change INTEGER, short_position INTEGER, short_change INTEGER,
		net_position INTEGER, index_close REAL, index_change REAL, basis REAL, main_observed BOOLEAN,
		first_seen_at DATETIME, updated_at DATETIME);
		INSERT INTO futures_position_daily VALUES
		('IF','IF2612','2026-11-23','eastmoney',3920.4,134055,-4279,151455,-2509,-17400,3958.2938,3.7288,37.8938,1,NULL,NULL),
		('IH','IH2612','2026-11-23','eastmoney',2731.8,58038,-2868,65447,-4152,-7409,3958.2938,3.7288,1226.4938,1,NULL,NULL),
		('IC','IC2612','2026-11-23','eastmoney',6073.2,144571,1946,153590,2231,-9019,3958.2938,3.7288,-2114.9062,1,NULL,NULL),
		('IM','IM2612','2026-11-23','eastmoney',5761,253874,7336,281507,8501,-27633,3958.2938,3.7288,-1802.7062,1,NULL,NULL),
		('IC','IC2612','2026-11-20','eastmoney',5934.8,142675,8423,151359,6757,-8684,3954.565,-30.2749,-1980.235,1,NULL,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	dao, err := gorm.Open(sqlite.New(sqlite.Config{Conn: db, DriverName: "sqlite"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cache := resolve.RawCache{Store: resolve.NewGormStore(func() *gorm.DB { return dao })}
	raw, err := json.Marshal([]market.TDXDailyRow{
		{Market: "sh", Code: "000300", Date: "2026-11-23", Close: 3958.2938, PrevClose: 3954.565},
		{Market: "sh", Code: "000016", Date: "2026-11-23", Close: 2762.0966, PrevClose: 2785.9206},
		{Market: "sh", Code: "000905", Date: "2026-11-23", Close: 6128.9923, PrevClose: 6006.0797},
		{Market: "sh", Code: "000852", Date: "2026-11-23", Close: 5812.3197, PrevClose: 5648.6274},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Keep(t.Context(), "tdx.day", "2026-11-23", "rows", raw); err != nil {
		t.Fatal(err)
	}
	source := AnomalySource{HistoryDB: path}
	for _, want := range []struct {
		contract, index      string
		close, basis, change float64
		net                  int64
	}{
		{"IF2612", "sh000300", 3958.2938, 37.8938, 3.7288, -17400},
		{"IH2612", "sh000016", 2762.0966, 30.2966, -23.8240, -7409},
		{"IC2612", "sh000905", 6128.9923, 55.7923, 122.9126, -9019},
		{"IM2612", "sh000852", 5812.3197, 51.3197, 163.6923, -27633},
	} {
		p, err := source.FuturesHistory(t.Context(), FuturesHistoryInput{Contract: want.contract, StartDate: "2026-11-23", EndDate: "2026-11-23"})
		if err != nil || p.Status != "ok" {
			t.Fatalf("%s: %+v, %v", want.contract, p, err)
		}
		state := p.Data.CurrentState.(futuresHistoryState)
		row := p.Data.Process.([]futuresHistoryRow)[0]
		if state.IndexCode != want.index || row.IndexSource == nil || *row.IndexSource != "tdx.daily" ||
			row.IndexClose == nil || *row.IndexClose != want.close || row.IndexChange == nil || *row.IndexChange != want.change ||
			row.Basis == nil || *row.Basis != want.basis || row.NetPosition == nil || *row.NetPosition != want.net {
			t.Fatalf("%s: wrong spot, basis or positions: %+v %+v", want.contract, state, row)
		}
	}
	p, err := source.FuturesHistory(t.Context(), FuturesHistoryInput{Contract: "IC2612", StartDate: "2026-11-20", EndDate: "2026-11-20"})
	if err != nil || p.Status != "partial" || p.Errors["spot_index"] == "" {
		t.Fatalf("unverified spot: %+v, %v", p, err)
	}
	row := p.Data.Process.([]futuresHistoryRow)[0]
	if row.IndexClose != nil || row.IndexChange != nil || row.Basis != nil || row.NetPosition == nil || *row.NetPosition != -8684 {
		t.Fatalf("wrong fallback: %+v", row)
	}
}

func TestFuturesHistoryFillsOnlyTodayAfterCloseWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE futures_position_daily (variety, contract, trade_date, source,
		settle_price, long_position, long_change, short_position, short_change, net_position,
		index_close, index_change, basis, main_observed, first_seen_at, updated_at)`); err != nil {
		t.Fatal(err)
	}
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	at := time.Date(2026, 11, 26, 17, 30, 0, 0, market.TradingLocation)
	in := FuturesHistoryInput{Contract: "IF2612", StartDate: "2026-11-26", EndDate: "2026-11-26"}
	source := AnomalySource{HistoryDB: path}
	calls := 0
	fetch := func(_ context.Context, contract string) ([]market.FuturesNetPosition, error) {
		calls++
		if contract != in.Contract {
			t.Fatalf("requested %s", contract)
		}
		settle, spot := 3967.0, 4000.0
		return []market.FuturesNetPosition{
			{TradeDate: "2026-11-25", SettlePrice: &settle, IndexClose: &spot},
			{TradeDate: "2026-11-26", SettlePrice: &settle, IndexClose: &spot},
		}, nil
	}
	early, err := source.readFuturesHistoryAt(t.Context(), in, market.TradingDayAt, at.Add(-5*time.Hour), fetch)
	if err != nil || early.Layer != "frozen" || calls != 0 {
		t.Fatalf("online data before close: %+v, %v", early, err)
	}
	packet, err := source.readFuturesHistoryAt(t.Context(), in, market.TradingDayAt, at, fetch)
	if err != nil || packet.Layer != "live" || packet.Status != "ok" || calls != 1 {
		t.Fatalf("post-close packet: %+v, %v", packet, err)
	}
	rows := packet.Data.Process.([]futuresHistoryRow)
	if len(rows) != 1 || rows[0].TradeDate != "2026-11-26" || rows[0].Basis == nil || *rows[0].Basis != 33 ||
		packet.Data.Evidence.(map[string]any)["online_fill"] == nil {
		t.Fatalf("post-close evidence: %+v", packet.Data)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM futures_position_daily").Scan(&count); err != nil || count != 0 {
		t.Fatalf("read-only online fill inserted %d rows: %v", count, err)
	}
}
