package capability

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestParseBoardFundObservationKeepsOnlySameDayValues(t *testing.T) {
	const day = "2026-11-17"
	zero, old := float64(0), float64(800)
	env := resolve.Envelope[board.FundSnapshot]{
		Key: resolve.Key{Date: day}, Status: contract.StatusPartial, FetchedAt: day + " 15:00:05",
		Value: board.FundSnapshot{Rows: []board.FundRow{
			{Code: "BK0001", Name: "当前", MainNet: &zero, AsOf: day + " 15:00:00"},
			{Code: "BK0002", Name: "源未收盘", MainNet: &old, AsOf: day + " 14:59:00"},
			{Code: "BK0003", Name: "主力净额缺失"},
			{Code: "BK0004", Name: "旧交易日", MainNet: &old, AsOf: "2026-11-16 15:00:00"},
			{Code: "BK0005", Name: "行情时点未知", MainNet: &old},
		}},
	}
	obs, err := ParseBoardFundObservation(env)
	if err != nil || !obs.PostClose || len(obs.Rows) != 1 || obs.Rows[0].Code != "BK0001" || obs.Rows[0].NetInflow != 0 {
		t.Fatalf("post-close observation keeps only the post-close real zero: %+v %v", obs, err)
	}
	intraday := env
	intraday.FetchedAt = day + " 10:30:00"
	if obs, _ := ParseBoardFundObservation(intraday); obs.PostClose || len(obs.Rows) != 3 {
		t.Fatalf("intraday keeps same-day and undated values: %+v", obs)
	}
	var reject *BoardFundObservationError
	for tag, bad := range map[string]resolve.Envelope[board.FundSnapshot]{
		"status":    {Key: env.Key, Status: contract.StatusStale, FetchedAt: env.FetchedAt, Value: env.Value},
		"trade_day": {Key: env.Key, Status: contract.StatusOK, FetchedAt: "2026-11-18 09:00:00", Value: env.Value},
		"no_valid_rows": {Key: env.Key, Status: contract.StatusOK, FetchedAt: env.FetchedAt,
			Value: board.FundSnapshot{Rows: []board.FundRow{{Code: "BK0003"}}}},
	} {
		if _, err := ParseBoardFundObservation(bad); !errors.As(err, &reject) || reject.Tag != tag {
			t.Errorf("%s: %v", tag, err)
		}
	}
	if obs, err := ParseBoardFundObservation(resolve.Envelope[board.FundSnapshot]{Status: contract.StatusEmpty}); err != nil || len(obs.Rows) != 0 {
		t.Fatalf("a real empty source is not an error: %+v %v", obs, err)
	}
}

func TestSaveFundFlowDailyOnlyMovesForward(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE fund_flow_daily (id INTEGER PRIMARY KEY, board_type TEXT, code TEXT, name TEXT, trade_date TEXT,
		net_inflow INTEGER, last_snap_time TEXT, complete INTEGER, updated_at TEXT, UNIQUE(board_type, code, trade_date))`); err != nil {
		t.Fatal(err)
	}
	row := FundFlowDailyRow{BoardType: "industry", Code: "BK0001", Name: "电子", TradeDate: "2026-11-17", NetInflow: 100, SnapTime: "2026-11-17 10:30:00"}
	save := func(r FundFlowDailyRow) int64 {
		t.Helper()
		n, err := SaveFundFlowDaily(t.Context(), db, []FundFlowDailyRow{r}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if save(row) != 1 || save(row) != 0 {
		t.Fatal("first write inserts, repeat is a no-op")
	}
	final := row
	final.NetInflow, final.SnapTime, final.Complete = 250, "2026-11-17 15:00:10", true
	if save(final) != 1 || save(row) != 0 {
		t.Fatal("later observation overwrites, earlier one does not")
	}
	var inflow int64
	var complete bool
	if err := db.QueryRow(`SELECT net_inflow, complete FROM fund_flow_daily`).Scan(&inflow, &complete); err != nil || inflow != 250 || !complete {
		t.Fatalf("stored %d %v %v", inflow, complete, err)
	}
}
