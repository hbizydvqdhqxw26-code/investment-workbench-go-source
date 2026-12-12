package capability

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func createPolicyNewsArchive(t *testing.T, path, seed string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE policy_news (id INTEGER PRIMARY KEY, title TEXT, url TEXT, date TEXT,
		source TEXT, created_at TEXT, deleted_at TEXT);` + seed)
	if err != nil {
		t.Fatal(err)
	}
}

func TestPolicyNewsArchivePagesByDateAndID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.db")
	createPolicyNewsArchive(t, path, `INSERT INTO policy_news VALUES
		(1,'policy 100%','https://example.org/1','2026-11-13','A','2026-11-14 12:10:11.7039606 -0500 EST',NULL),
		(2,'policy 100%','https://example.org/2','2026-11-13','A','2026-11-14T17:10:12Z',NULL),
		(3,'policy 100%','https://example.org/3','2026-11-13','A','2026-11-14T17:10:12Z','deleted'),
		(4,'policy 100','https://example.org/4','2026-11-13','A','2026-11-14T17:10:12Z',NULL),
		(5,'policy 100%','https://example.org/5','2026-11-12','AB','2026-11-14T17:10:12Z',NULL);`)
	coverage, err := readPolicyNewsCoverage(t.Context(), path)
	if err != nil || coverage.Rows == nil || *coverage.Rows != 4 ||
		len(coverage.Sources) != 2 || coverage.Sources[0] != (policyNewsSourceCoverage{Name: "A", Rows: 3}) ||
		coverage.Sources[1] != (policyNewsSourceCoverage{Name: "AB", Rows: 1}) ||
		coverage.StartDate == nil || *coverage.StartDate != "2026-11-12" ||
		coverage.EndDate == nil || *coverage.EndDate != "2026-11-13" {
		t.Fatalf("coverage = %+v, %v", coverage, err)
	}
	source := AnomalySource{HistoryDB: path}
	in := PolicyNewsArchiveInput{StartDate: "2026-11-12", EndDate: "2026-11-13", Source: "A", Keyword: "100%", Limit: 1}
	first, err := source.PolicyNewsArchive(t.Context(), in)
	if err != nil || first.Status != "ok" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	state := first.Data.CurrentState.(policyNewsPage)
	item := first.Data.Process.([]policyNewsItem)[0]
	if state.TotalMatches != 2 || state.Returned != 1 || item.ID != 2 || !state.HasMore || state.NextCursor == nil || state.BodyAvailable {
		t.Fatalf("page = %+v, item = %+v", state, item)
	}

	in.Cursor = *state.NextCursor
	second, err := source.PolicyNewsArchive(t.Context(), in)
	if err != nil || second.Status != "ok" {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	state = second.Data.CurrentState.(policyNewsPage)
	item = second.Data.Process.([]policyNewsItem)[0]
	if state.TotalMatches != 2 || item.ID != 1 || state.HasMore || state.NextCursor != nil ||
		item.Date != "2026-11-13" || item.FetchedAt == nil || *item.FetchedAt != "2026-11-15 01:10:11" {
		t.Fatalf("page = %+v, item = %+v", state, item)
	}
	for _, packet := range []Packet{first, second} {
		if _, err := packet.JSON(); err != nil {
			t.Fatal(err)
		}
	}
	in.Source = "AB"
	invalid, err := source.PolicyNewsArchive(t.Context(), in)
	if err != nil || invalid.Status != "unavailable" || invalid.Errors["cursor"] == "" || invalid.Data != nil {
		t.Fatalf("reused cursor = %+v, %v", invalid, err)
	}
}
