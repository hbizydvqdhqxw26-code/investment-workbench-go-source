package main

// WB-AI-CTX-GO-20261108-01：AI 连接的上下文窗口要有端到端的配置入口。
//
// 覆盖两件事：
//  1. SaveAiConfig 的写入语义——按传值写、0=自动、没传不清零；以及真的落到库里，
//     换一个连接（相当于进程重启后重新读库）仍是该值；

import (
	"os"
	"path/filepath"
	"testing"

	"go-stock/backend/data"
	"go-stock/backend/db"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// ctxWindowTestDB 把 db.Dao 指到这个用例自己的库上（用完恢复），避免碰真实 stock.db。
func ctxWindowTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ai-ctx-test.db")
	previous := db.Dao
	open := func() (*gorm.DB, func()) {
		conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}),
			&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		if err != nil {
			t.Fatalf("打开测试库失败：%v", err)
		}
		if err := conn.AutoMigrate(&data.Settings{}, &data.AIConfig{}); err != nil {
			t.Fatalf("建表失败：%v", err)
		}
		db.Dao = conn
		sqlDB, err := conn.DB()
		if err != nil {
			t.Fatalf("取底层连接失败：%v", err)
		}
		return conn, func() { _ = sqlDB.Close() }
	}
	_, closeFirst := open()
	t.Cleanup(func() {
		closeFirst()
		db.Dao = previous
	})
	return path
}

func intPtr(v int) *int { return &v }

// TestSaveAiConfigContextWindowRoundTrip 走真实读写：存值→读回，0=自动，没传保持原值。
func TestSaveAiConfigContextWindowRoundTrip(t *testing.T) {
	ctxWindowTestDB(t)

	view, err := data.SaveAiConfig(data.AiConfigInput{
		Name:          "本机验证",
		BaseUrl:       "https://api.example.com/v1",
		ApiKey:        "sk-test",
		ModelName:     "deepseek-flash",
		ContextWindow: intPtr(0),
	})
	if err != nil {
		t.Fatalf("新建失败：%v", err)
	}
	if view.ContextWindow != 0 {
		t.Fatalf("新建传 0 应存 0（自动），实际 %d", view.ContextWindow)
	}

	// 设一个具体值
	view, err = data.SaveAiConfig(data.AiConfigInput{
		ID:            view.ID,
		Name:          "本机验证",
		BaseUrl:       "https://api.example.com/v1",
		ModelName:     "deepseek-flash",
		ContextWindow: intPtr(128000),
	})
	if err != nil {
		t.Fatalf("设值失败：%v", err)
	}
	if view.ContextWindow != 128000 {
		t.Fatalf("传 128000 应存 128000，实际 %d", view.ContextWindow)
	}

	// 只改别的字段（ContextWindow 不传）：不能把用户设的窗口冲掉
	view, err = data.SaveAiConfig(data.AiConfigInput{
		ID:        view.ID,
		Name:      "本机验证（改名）",
		BaseUrl:   "https://api.example.com/v1",
		ModelName: "deepseek-flash",
	})
	if err != nil {
		t.Fatalf("改名失败：%v", err)
	}
	if view.ContextWindow != 128000 {
		t.Fatalf("没传 contextWindow 时不应清零，实际 %d", view.ContextWindow)
	}

	// 显式传 0：恢复自动（不能像 MaxTokens 那样「>0 才覆盖」，否则回不去）
	view, err = data.SaveAiConfig(data.AiConfigInput{
		ID:            view.ID,
		Name:          "本机验证（改名）",
		BaseUrl:       "https://api.example.com/v1",
		ModelName:     "deepseek-flash",
		ContextWindow: intPtr(0),
	})
	if err != nil {
		t.Fatalf("恢复自动失败：%v", err)
	}
	if view.ContextWindow != 0 {
		t.Fatalf("传 0 应回到自动，实际 %d", view.ContextWindow)
	}
}

// TestContextWindowSurvivesNewConnection 落库后换一个连接重读（等价于进程重启后读库）。
func TestContextWindowSurvivesNewConnection(t *testing.T) {
	path := ctxWindowTestDB(t)

	view, err := data.SaveAiConfig(data.AiConfigInput{
		BaseUrl:       "https://api.example.com/v1",
		ApiKey:        "sk-test",
		ModelName:     "deepseek-flash",
		ContextWindow: intPtr(200000),
	})
	if err != nil {
		t.Fatalf("保存失败：%v", err)
	}

	// 关掉当前连接，重新打开同一个库文件——新进程读到的只能是盘上的值
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("重开库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := conn.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	db.Dao = conn

	var row data.AIConfig
	if err := db.Dao.First(&row, view.ID).Error; err != nil {
		t.Fatalf("重读失败：%v", err)
	}
	if row.ContextWindow != 200000 {
		t.Fatalf("重连后 context_window = %d，期望 200000", row.ContextWindow)
	}

	views := data.GetAiConfigViews()
	if len(views) != 1 || views[0].ContextWindow != 200000 {
		t.Fatalf("列表视图没带上已存值：%+v", views)
	}
}

// TestContextWindowRestartProbe 是「设置→重启进程→读出仍是该值」的实测夹具：
// 同一个库文件、两次独立的 go test 进程——第一次写，第二次只读。
//
// 默认跳过（不设 WB_CTX_DB 就什么都不做），要复现：
//
//	WB_CTX_DB=/tmp/ctx.db WB_CTX_MODE=write go test . -run '^TestContextWindowRestartProbe$' -v
//	WB_CTX_DB=/tmp/ctx.db WB_CTX_MODE=read  go test . -run '^TestContextWindowRestartProbe$' -v
func TestContextWindowRestartProbe(t *testing.T) {
	path := os.Getenv("WB_CTX_DB")
	if path == "" {
		t.Skip("未设 WB_CTX_DB：这是重启持久化的实测夹具，正常运行跳过")
	}
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("打开库失败：%v", err)
	}
	if err := conn.AutoMigrate(&data.Settings{}, &data.AIConfig{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	db.Dao = conn
	defer func() {
		if sqlDB, err := conn.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()

	switch os.Getenv("WB_CTX_MODE") {
	case "write":
		view, err := data.SaveAiConfig(data.AiConfigInput{
			Name:          "重启验证",
			BaseUrl:       "https://api.example.com/v1",
			ApiKey:        "sk-test",
			ModelName:     "deepseek-flash",
			ContextWindow: intPtr(128000),
		})
		if err != nil {
			t.Fatalf("写入失败：%v", err)
		}
		t.Logf("PROCESS-A 写入：id=%d contextWindow=%d", view.ID, view.ContextWindow)
	case "read":
		views := data.GetAiConfigViews()
		if len(views) == 0 {
			t.Fatal("新进程读到 0 条连接：值没落库")
		}
		filled := views[0]
		t.Logf("PROCESS-B 读出：id=%d model=%s contextWindow=%d",
			filled.ID, filled.ModelName, filled.ContextWindow)
		if filled.ContextWindow != 128000 {
			t.Fatalf("重启后 contextWindow = %d，期望 128000", filled.ContextWindow)
		}
	default:
		t.Fatal("WB_CTX_MODE 只能是 write 或 read")
	}
}

// TestEffectiveTokenLimitsFollowModel 有效值与运行时同一个 resolver：内置表命中/未命中。
