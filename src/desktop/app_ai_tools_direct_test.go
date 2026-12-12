package main

import (
	"path/filepath"
	"strings"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDailyReviewHistoryKeepsDraftAndMetadata(t *testing.T) {
	old := db.Dao
	conn, err := gorm.Open(sqlite.New(sqlite.Config{
		DriverName: "sqlite",
		DSN:        filepath.Join(t.TempDir(), "reports.sqlite"),
	}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	db.Dao = conn
	t.Cleanup(func() { db.Dao = old; _ = sqlDB.Close() })
	if err := conn.AutoMigrate(&models.DailyReview{}); err != nil {
		t.Fatal(err)
	}

	draft := strings.Repeat("review ", 30)
	asOf := "2026-11-11 15:00:00"
	record := models.DailyReview{
		ReviewDate: "2026-11-11", Status: "failed", Draft: draft, Version: 2,
		InputAsOf: &asOf, InputDigest: "abc123def456",
	}
	if err := conn.Create(&record).Error; err != nil {
		t.Fatal(err)
	}

	a := &App{}
	got := a.GetDailyReviewByDate(record.ReviewDate)
	if got == nil || got.Draft != draft || got.DraftChars != len(draft) || got.Status != record.Status ||
		got.Version != record.Version || got.InputDigest != record.InputDigest || got.InputAsOf == nil || *got.InputAsOf != asOf {
		t.Fatalf("unexpected history record: %+v", got)
	}
	if got := a.GetDailyReviewByDate("2026-11-09"); got != nil {
		t.Fatalf("missing report returned: %+v", got)
	}
	page := a.GetDailyReviewList(1, 10)
	if page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("unexpected history page: %+v", page)
	}
	row := page.List[0]
	if row.Content != "" || row.Draft != "" || row.DraftChars != len(draft) {
		t.Fatalf("unexpected history summary: %+v", row)
	}
}
