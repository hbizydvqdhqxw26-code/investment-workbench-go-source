package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"go-stock/backend/apppath"
)

func TestReadPolicyNewsArchiveBinding(t *testing.T) {
	t.Setenv("GO_STOCK_ROOT_DIR", t.TempDir())
	path := apppath.File("stock.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.Exec(`CREATE TABLE policy_news (id INTEGER PRIMARY KEY, title TEXT, url TEXT, date TEXT,
 source TEXT, created_at TEXT, deleted_at TEXT);
 INSERT INTO policy_news VALUES
 (1,'政策 100%','https://example.org/1','2026-11-13','来源甲','2026-11-14T17:10:11Z',NULL),
 (2,'政策 100%','https://example.org/2','2026-11-13','来源甲','2026-11-14T17:10:12Z',NULL),
 (3,'政策 100','https://example.org/3','2026-11-13','来源甲','2026-11-14T17:10:12Z',NULL),
 (4,'政策 100%','https://example.org/4','2026-11-14','来源甲','2026-11-14T17:10:12Z',NULL),
 (5,'政策 100%','https://example.org/5','2026-11-13','来源乙','2026-11-14T17:10:12Z',NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app := &App{ctx: ctx}
	source := capability.AnomalySource{HistoryDB: path}
	type response struct {
		Status string
		Errors map[string]string
		Data   *struct {
			Page struct {
				Total  int    `json:"total_matches"`
				Cursor string `json:"next_cursor"`
			} `json:"current_state"`
			Process []struct{ ID int }
		}
	}
	read := func(in capability.PolicyNewsArchiveInput) response {
		t.Helper()
		raw, err := app.ReadPolicyNewsArchive(in)
		if err != nil {
			t.Fatal(err)
		}
		want, err := source.PolicyNewsArchive(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := want.JSON()
		if err != nil || raw != string(expected) {
			t.Fatalf("desktop and capability packets differ: %v", err)
		}
		var result response
		if err := json.Unmarshal([]byte(raw), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	in := capability.PolicyNewsArchiveInput{StartDate: "2026-11-13", EndDate: "2026-11-13", Source: "来源甲", Keyword: "100%", Limit: 1}
	first := read(in)
	if first.Status != "ok" || first.Data == nil || first.Data.Page.Total != 2 ||
		first.Data.Page.Cursor == "" || len(first.Data.Process) != 1 || first.Data.Process[0].ID != 2 {
		t.Fatalf("unexpected first page: %+v", first)
	}
	in.Cursor = first.Data.Page.Cursor
	second := read(in)
	if second.Status != "ok" || second.Data == nil || second.Data.Page.Cursor != "" ||
		len(second.Data.Process) != 1 || second.Data.Process[0].ID != 1 {
		t.Fatalf("unexpected second page: %+v", second)
	}
	in.Source = "来源乙"
	rejected := read(in)
	if rejected.Status != "unavailable" || rejected.Errors["cursor"] == "" || rejected.Data != nil {
		t.Fatalf("changed filter accepted stale cursor: %+v", rejected)
	}
	in.Cursor, in.Keyword = "", "没有匹配"
	empty := read(in)
	if empty.Status != "empty" || empty.Data == nil || empty.Data.Page.Total != 0 {
		t.Fatalf("valid no-match query lost empty state: %+v", empty)
	}
	in.StartDate = "2026-02-30"
	invalid := read(in)
	if invalid.Status != "unavailable" || invalid.Errors["date_range"] == "" {
		t.Fatalf("invalid date accepted: %+v", invalid)
	}
	in.StartDate = "2026-11-13"
	if _, err := conn.Exec("DROP TABLE policy_news"); err != nil {
		t.Fatal(err)
	}
	raw, err := app.ReadPolicyNewsArchive(in)
	var unavailable response
	if err != nil || json.Unmarshal([]byte(raw), &unavailable) != nil ||
		unavailable.Status != "unavailable" || unavailable.Errors["policy_news"] == "" {
		t.Fatalf("missing archive lost error packet: %s (%v)", raw, err)
	}
	cancel()
	raw, err = app.ReadPolicyNewsArchive(in)
	if raw != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("binding ignored cancellation: %s (%v)", raw, err)
	}
}
