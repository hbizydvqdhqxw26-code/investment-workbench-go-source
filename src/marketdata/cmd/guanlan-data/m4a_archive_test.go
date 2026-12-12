package main

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/tidwall/gjson"
)

func m4aLegacyArchive(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA wal_autocheckpoint=0;
		CREATE TABLE futures_position_daily (id INTEGER PRIMARY KEY, variety TEXT, contract TEXT, trade_date TEXT, source TEXT, settle_price REAL, long_position INTEGER, long_change INTEGER, short_position INTEGER, short_change INTEGER, net_position INTEGER, index_close REAL, index_change REAL, basis REAL, main_observed INTEGER, first_seen_at TEXT, updated_at TEXT);
		CREATE TABLE fund_flow_daily (board_type TEXT, code TEXT, name TEXT, trade_date TEXT, net_inflow INTEGER, last_snap_time TEXT, complete INTEGER, updated_at TEXT);
		CREATE TABLE policy_news (id INTEGER PRIMARY KEY, title TEXT, url TEXT, date TEXT, source TEXT, deleted_at TEXT);
		CREATE TABLE telegraph_list (id INTEGER PRIMARY KEY, time TEXT, data_time TEXT, title TEXT, content TEXT, is_red INTEGER, url TEXT, source TEXT, source_id TEXT, deleted_at TEXT);
		CREATE TABLE stock_change_history (id INTEGER PRIMARY KEY, change_date TEXT, change_time TEXT, stock_code TEXT, stock_name TEXT, change_type INTEGER, type_name TEXT, volume INTEGER, price REAL, change_rate REAL, amount REAL, industry TEXT, concept TEXT);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		INSERT INTO futures_position_daily VALUES (1,'IF','IF2612','2026-12-04','eastmoney',4099.5,800,8,600,-6,200,4100,2,.5,1,'2026-12-04T17:00:00+08:00','2026-12-04T17:00:00+08:00');
		INSERT INTO fund_flow_daily VALUES ('industry','BK0475','样本板块','2026-12-04',123456,'2026-12-04 15:01:00',1,'2026-12-04 15:02:00');
		INSERT INTO policy_news VALUES (1,'样本政策','https://example.invalid/policy','2026-12-04','样本部委',NULL);
		INSERT INTO telegraph_list VALUES (1,'2026-12-04 10:00:00','2026-12-04 10:00:00+08:00','贵州茅台样本','贵州茅台 600519 发布采购公告','0','https://example.invalid/article','财联社电报','42',NULL);
		INSERT INTO stock_change_history VALUES (3,'2026-12-04','09:45:00','600519','贵州茅台',4,'封涨停板',100,100,10,10000,'食品饮料','白酒');
	`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

type m4aNoOutbound struct{ calls atomic.Int64 }

func (transport *m4aNoOutbound) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls.Add(1)
	return nil, errors.New("M4a 离线验收拦截出站")
}

func TestM4aArchiveImportAndOffline(t *testing.T) {
	useProductConfigDir(t)
	root := t.TempDir()
	source := filepath.Join(root, "stock.db")
	m4aLegacyArchive(t, source)
	authorBoards := filepath.Join(root, "author-boards.json")
	if err := os.WriteFile(authorBoards, []byte(`{"version":1,"boards":[{"id":"m4a","name":"测试板块"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	mainBefore, walBefore, shmBefore := snapshot(source), snapshot(source+"-wal"), snapshot(source+"-shm")
	data := filepath.Join(root, "profile")
	query := func(args ...string) gjson.Result {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"--data-dir", data}, args...), &stdout, &stderr)
		if err != nil && stdout.Len() == 0 {
			t.Fatalf("%q: %v, stderr=%s", args, err, stderr.String())
		}
		return gjson.ParseBytes(stdout.Bytes())
	}
	args := []string{"data", "import", "--from-stock-db", source, "--boards-file", authorBoards}
	dry := query(append(append([]string(nil), args...), "--dry-run")...)
	if dry.Get("status").String() != "ok" || dry.Get("data.current_state.tables.futures_position_daily.rows_seen").Int() != 1 {
		t.Fatalf("dry run omitted committed WAL row: %s", dry.Raw)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatalf("dry run created the destination: %v", err)
	}
	for iteration := range 2 {
		result := query(args...)
		if result.Get("status").String() != "ok" {
			t.Fatalf("import %d: %s", iteration, result.Raw)
		}
		for _, table := range []string{"futures_position_daily", "fund_flow_daily", "policy_news", "telegraph_list", "stock_change_history"} {
			base := "data.current_state.tables." + table
			if result.Get(base+".rows_seen").Int() != 1 || result.Get(base+".rows_written").Int() != int64(1-iteration) {
				t.Fatalf("idempotency %s, run %d: %s", table, iteration, result.Raw)
			}
		}
	}
	if !bytes.Equal(mainBefore, snapshot(source)) || !bytes.Equal(walBefore, snapshot(source+"-wal")) || !bytes.Equal(shmBefore, snapshot(source+"-shm")) {
		t.Fatal("import touched the author's main database, WAL or SHM")
	}

	trap := new(m4aNoOutbound)
	t.Cleanup(egress.UseTransport(trap))
	t.Cleanup(market.UseSourceTransport(trap))
	old := http.DefaultTransport
	http.DefaultTransport = trap
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, entry := range []struct {
		args []string
		path string
		want string
	}{
		{[]string{"history", "futures", "--contract", "IF2612", "--from", "2026-12-04", "--to", "2026-12-04"}, "data.process.0.net_position", "200"},
		{[]string{"history", "fund-flow", "--kind", "industry", "--code", "BK0475", "--from", "2026-12-04", "--to", "2026-12-04"}, "data.process.0.net_inflow", "123456"},
		{[]string{"news", "policy", "--from", "2026-12-04", "--to", "2026-12-04"}, "data.process.0.title", "样本政策"},
		{[]string{"news", "telegraph", "--article-id", "42"}, "data.process.0.source_id", "42"},
		{[]string{"market", "anomaly", "--code", "sh600519", "--date", "2026-12-04"}, "data.process.events.0.type_name", "封涨停板"},
		{[]string{"board", "dynamic"}, "data.current_state.boards.0.spec.id", "m4a"},
		{[]string{"review", "catalysts", "--code", "sh600519", "--date", "2026-12-04", "--days", "1"}, "data.current_state.rows.#(source_id==\"42\").title", "贵州茅台样本"},
		{[]string{"data", "coverage"}, "data.current_state.policy_news_archive.policy_news_rows", "1"},
	} {
		result := query(append([]string{"--offline"}, entry.args...)...)
		if value := result.Get(entry.path).String(); value != entry.want {
			t.Errorf("%q: %s=%q, want %q, packet %s", entry.args, entry.path, value, entry.want, result.Raw)
		}
	}
	if result := query("--offline", "news", "telegraph", "--article-id", "m4a-missing"); result.Get("status").String() != "empty" {
		t.Fatalf("missing offline article must remain empty: %s", result.Raw)
	}
	if n := trap.calls.Load(); n != 0 {
		t.Fatalf("offline attempted %d outbound HTTP requests", n)
	}
}
