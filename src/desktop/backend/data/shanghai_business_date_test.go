package data

import (
	"go-stock/backend/db"
	"go-stock/backend/models"
	"slices"
	"testing"
	"time"
)

func TestStockChangePartitionAndCleanupDatesFromEST(t *testing.T) {
	est := time.FixedZone("EST", -5*60*60)
	now := time.Date(2026, 11, 24, 21, 0, 0, 0, est)
	for _, tc := range []struct {
		daysAgo int
		want    string
	}{
		{0, "2026-11-25"},
		{1, "2026-11-24"},
		{30, "2026-10-26"},
	} {
		if got := stockChangePartitionDate(now, tc.daysAgo); got != tc.want {
			t.Errorf("%d days before %s: got %s, want %s", tc.daysAgo, now, got, tc.want)
		}
	}
}

func TestTradingRecordDateFilterUsesShanghaiAcrossStoredOffsets(t *testing.T) {
	workbenchReadTestDB(t, &TradingRecord{})
	withTradingLedgerQuotes(t, &tradingLedgerQuotes{})
	est := time.FixedZone("EST", -5*60*60)
	for _, tc := range []struct {
		name string
		at   time.Time
	}{
		{"before", time.Date(2026, 11, 24, 10, 59, 0, 0, est)},
		{"included", time.Date(2026, 11, 24, 21, 0, 0, 0, est)},
		{"after", time.Date(2026, 11, 25, 16, 0, 0, 0, time.UTC)},
	} {
		row := TradingRecord{StockCode: "600000", StockName: tc.name, Direction: "买入", Price: 10, Volume: 100, TradingTime: tc.at}
		if err := db.Dao.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	page, err := (StockDataApi{}).GetTradingRecordList(TradingRecordListQuery{
		StartDate: "2026-11-25", EndDate: "2026-11-25", Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.List) != 1 || page.List[0].StockName != "included" {
		t.Fatalf("Shanghai 2026-11-25 rows: %+v", page)
	}
}

func TestTelegraphCleanupComparesSourceAndIngestTimesAcrossOffsets(t *testing.T) {
	workbenchReadTestDB(t, &models.Telegraph{}, &models.TelegraphTags{})
	est := time.FixedZone("EST", -5*60*60)
	now := time.Date(2026, 11, 24, 21, 0, 0, 0, est)
	before := time.Date(2026, 11, 24, 9, 59, 0, 0, TradingLocation)
	after := time.Date(2026, 11, 23, 21, 1, 0, 0, est)
	rows := []models.Telegraph{
		{Title: "older source", DataTime: &before},
		{Title: "newer source", DataTime: &after},
		{Title: "older ingest"},
		{Title: "newer ingest"},
	}
	rows[0].CreatedAt, rows[1].CreatedAt = after, before
	rows[2].CreatedAt, rows[3].CreatedAt = before, after
	if err := db.Dao.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if deleted, _ := cleanOldTelegraphAt(1, now); deleted != 2 {
		t.Fatalf("deleted %d telegraphs, want 2", deleted)
	}
	var got []string
	if err := db.Dao.Model(&models.Telegraph{}).Order("title").Pluck("title", &got).Error; err != nil {
		t.Fatal(err)
	}
	if want := []string{"newer ingest", "newer source"}; !slices.Equal(got, want) {
		t.Fatalf("retained %v, want %v", got, want)
	}
}
