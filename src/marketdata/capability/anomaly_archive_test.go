package capability

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// anomalyArchiveDB 建与独立 archive.db 相同的 stock_change_history（桌面 stock.db 的唯一键列相同）。
func anomalyArchiveDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE stock_change_history (id INTEGER PRIMARY KEY, change_date TEXT, change_time TEXT,
		stock_code TEXT COLLATE NOCASE, stock_name TEXT, market INTEGER, change_type INTEGER, type_name TEXT, volume INTEGER,
		price REAL, change_rate REAL, amount REAL, industry TEXT, concept TEXT, created_at TEXT,
		UNIQUE(change_date, change_time, stock_code, change_type, volume, price, change_rate, amount))`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSaveStockChangesDedupsAndOnlyFillsMissingLabels(t *testing.T) {
	db := anomalyArchiveDB(t)
	at := time.Date(2026, 11, 20, 14, 51, 0, 0, time.UTC)
	row := anomaly.Change{Time: "14:50:39", Code: "sh600691", Name: "潞化科技", ChangeType: 4, Price: 2.44, Volume: 22890}
	if n, err := SaveStockChanges(t.Context(), db, "2026-11-20", []anomaly.Change{row}, at); err != nil || n != 1 {
		t.Fatalf("insert: %d %v", n, err)
	}
	if n, _ := SaveStockChanges(t.Context(), db, "2026-11-20", []anomaly.Change{row}, at); n != 0 {
		t.Fatalf("same event must not be stored twice: %d", n)
	}
	labelled := row
	labelled.Industry, labelled.Concept = "化工", "煤化工"
	if n, _ := SaveStockChanges(t.Context(), db, "2026-11-20", []anomaly.Change{labelled}, at.Add(time.Minute)); n != 1 {
		t.Fatalf("missing labels must be filled: %d", n)
	}
	other := labelled
	other.Industry = "其他"
	if n, _ := SaveStockChanges(t.Context(), db, "2026-11-20", []anomaly.Change{other}, at); n != 0 {
		t.Fatalf("existing labels must not be overwritten: %d", n)
	}
	if n, _ := SaveStockChanges(t.Context(), db, "2026-11-23", []anomaly.Change{row}, at); n != 1 {
		t.Fatalf("another trading day is another event: %d", n)
	}
	var code, industry, created string
	if err := db.QueryRow(`SELECT stock_code, industry, created_at FROM stock_change_history WHERE change_date = '2026-11-20'`).
		Scan(&code, &industry, &created); err != nil || code != "600691" || industry != "化工" || created != at.Format(time.RFC3339) {
		t.Fatalf("stored row: %s %s %s %v", code, industry, created, err)
	}
}

func TestCollectStockChangesStoresOnlyLiveResults(t *testing.T) {
	db := anomalyArchiveDB(t)
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	clock := testkit.ResolveClock(testkit.At("2026-11-20 14:51"), testkit.Calendar{})
	failing := false
	r := anomaly.NewResolver(clock, func(context.Context, string, string) ([]byte, error) {
		if failing {
			return nil, errors.New("upstream down")
		}
		return []byte(`{"data":{"tc":2,"allstock":[{"tm":145039,"c":"600691","m":1,"n":"潞化科技","t":4,"i":"2.44,22890,0,0.0991"},` +
			`{"tm":93512,"c":"000001","m":0,"n":"平安银行","t":8201,"i":"0.031234,12.30"}]}}`), nil
	})
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(anomaly.Use(r))
	got, err := CollectStockChanges(t.Context(), db, time.Time{})
	if err != nil || got.Date != "2026-11-20" || got.Fetched != 2 || got.Saved != 2 || got.Earliest != "09:35:12" || got.Latest != "14:50:39" {
		t.Fatalf("live collect: %+v %v", got, err)
	}
	failing = true
	if got, err := CollectStockChanges(t.Context(), db, time.Time{}); err == nil || got.Saved != 0 {
		t.Fatalf("a stale fallback must not be stored again: %+v %v", got, err)
	}
}
