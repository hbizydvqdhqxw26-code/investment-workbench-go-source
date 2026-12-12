package capability

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSaveTelegraphsAdvancesBodyStatusWithoutRegressing(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE telegraph_list (id INTEGER PRIMARY KEY, time TEXT, data_time TEXT, title TEXT, content TEXT,
		is_red INTEGER, url TEXT, source TEXT, source_id TEXT, deleted_at TEXT, body_status TEXT, UNIQUE(source, source_id))`); err != nil {
		t.Fatal(err)
	}
	save := func(content, status string) (string, string) {
		t.Helper()
		row := DesktopTelegraphRow{SourceID: "tag:1", Source: TelegraphSourceTradingView, Time: "2026-12-07 09:30:00",
			Title: "标题", Content: content, BodyStatus: status}
		if err := (AnomalySource{ArchiveDB: db}).saveTelegraphs(t.Context(), []DesktopTelegraphRow{row}); err != nil {
			t.Fatal(err)
		}
		var gotContent, gotStatus string
		if err := db.QueryRow(`SELECT content, body_status FROM telegraph_list WHERE source_id = 'tag:1'`).Scan(&gotContent, &gotStatus); err != nil {
			t.Fatal(err)
		}
		return gotContent, gotStatus
	}
	for _, step := range []struct{ content, status, wantContent, wantStatus string }{
		{"", TelegraphBodyPending, "", TelegraphBodyPending},
		{"", TelegraphBodyUnavailable, "", TelegraphBodyUnavailable},
		{"摘要", TelegraphBodyComplete, "摘要", TelegraphBodyComplete},
		{"", TelegraphBodyPending, "摘要", TelegraphBodyComplete}, // 已补全的不因下一轮未取正文而回退
	} {
		if content, status := save(step.content, step.status); content != step.wantContent || status != step.wantStatus {
			t.Fatalf("save(%q,%q) = %q,%q; want %q,%q", step.content, step.status, content, status, step.wantContent, step.wantStatus)
		}
	}
}
