package main

import (
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAiAssistantSessionStorageAcrossReopen(t *testing.T) {
	old := db.Dao
	t.Cleanup(func() { db.Dao = old })
	path := filepath.Join(t.TempDir(), "sessions.sqlite")
	open := func() func() {
		conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := conn.DB()
		if err != nil {
			t.Fatal(err)
		}
		db.Dao = conn
		return func() { _ = sqlDB.Close() }
	}

	closeFirst := open()
	defer closeFirst()
	if err := db.Dao.AutoMigrate(&models.AiAssistantSession{}, &db.ChatMemory{}); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	if err := app.SaveAiAssistantSession("one", []models.AiAssistantMessage{{Role: "user", Content: "持久化消息"}}); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"one", "other"} {
		row := db.ChatMemory{SessionID: id, Role: "user", Content: id}
		if err := db.Dao.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	closeFirst()

	closeSecond := open()
	defer closeSecond()
	result, err := app.GetAiAssistantSession("one")
	if err != nil || result == nil || len(result.Messages) != 1 || result.Messages[0].Content != "持久化消息" {
		t.Fatalf("reopened session = %+v, err = %v", result, err)
	}
	if err := app.RenameAiAssistantSession("one", "我的历史"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAiAssistantSessionPinned("one", true); err != nil {
		t.Fatal(err)
	}
	list := app.ListAiAssistantSessions("我的历史", 10)
	if len(list) != 1 || list[0].SessionId != "one" || list[0].Title != "我的历史" || !list[0].Pinned {
		t.Fatalf("list = %+v", list)
	}
	if err := app.DeleteAiAssistantSession("one"); err != nil {
		t.Fatal(err)
	}
	if got := app.ListAiAssistantSessions("", 10); len(got) != 0 {
		t.Fatalf("deleted session still present: %+v", got)
	}

	var memories []db.ChatMemory
	if err := db.Dao.Find(&memories).Error; err != nil || len(memories) != 1 || memories[0].SessionID != "other" {
		t.Fatalf("remaining historical chat memory: %+v, err = %v", memories, err)
	}
}

func TestRetiredTablesStayHistorical(t *testing.T) {
	old := db.Dao
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(t.TempDir(), "retired.sqlite")}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	db.Dao = conn
	t.Cleanup(func() {
		db.Dao = old
		_ = sqlDB.Close()
	})

	db.AutoMigrate()
	AutoMigrate()
	for _, name := range []string{"chat_memory", "ai_response_result", "prompt_templates", "report_versions"} {
		if conn.Migrator().HasTable(name) {
			t.Fatalf("startup recreated %s", name)
		}
	}
	app := &App{}
	if err := app.SaveAiAssistantSession("current", []models.AiAssistantMessage{{Role: "user", Content: "one"}}); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteAiAssistantSession("current"); err != nil {
		t.Fatal(err)
	}
	if got := app.ListAiAssistantSessions("", 10); len(got) != 0 {
		t.Fatalf("deleted session still present: %+v", got)
	}

	if err := conn.Exec("CREATE TABLE prompt_templates (id INTEGER PRIMARY KEY, body TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := conn.Exec("INSERT INTO prompt_templates (body) VALUES (?)", "historical").Error; err != nil {
		t.Fatal(err)
	}
	db.AutoMigrate()
	AutoMigrate()
	var stored string
	if err := conn.Raw("SELECT body FROM prompt_templates").Row().Scan(&stored); err != nil || stored != "historical" {
		t.Fatalf("legacy record = %q, err = %v", stored, err)
	}
}
