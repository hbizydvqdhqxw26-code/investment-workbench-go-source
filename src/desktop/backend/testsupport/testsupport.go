// Package testsupport 收拢测试进程共用的三样东西：临时库、真实环境库、联网开关。
//
// 为什么要有这个包：默认测试套件（不带 -tags live）不许碰真实库、真实网络和机器路径，
// 但几十个测试文件各自写一份 `db.Init("../../data/stock.db")` 或包级 init() 指向安装版库，
// 结果红绿取决于当天那台机器上有没有那个库、网络通不通。这里给唯一实现，测试只调用它：
//
//	testsupport.TempDB(t)                 // 需要一个干净的库（表由调用方自己建）
//	testsupport.RequireEnvDB(t, "…")      // 需要现成真实数据，缺环境变量就跳过
//	testsupport.RequireNetwork(t)         // 需要联网，未显式开启就跳过
//
// 相应规则由根包的测试卫生守卫（TestTestHygiene*，见 wb_test_hygiene_guard_test.go）静态检查兜住。
package testsupport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-stock/backend/db"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// NetworkEnv 是默认套件里显式打开联网用例的开关（取值 "1"）。
const NetworkEnv = "GO_STOCK_TEST_NETWORK"

// TempDB 把包级单例 db.Dao 换成一个新建的空 SQLite 库，测试结束关闭连接并换回原来的 Dao。
//
// 只做「换成干净的库」这一件事：各业务表由调用方按需 AutoMigrate（data 包的表在
// 根包 main.AutoMigrate 里建，测试里调不到，只能自己建用到的那些）。
// 不复用 db.Init：它会顺带跑一批自动迁移并起后台清理协程，测试里不需要，
// 而且它把路径写进包级状态、没法干净还原。
func TempDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	previous := db.Dao
	db.Dao = conn
	t.Cleanup(func() {
		if sqlDB, err := conn.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = previous
	})
	return conn
}

// RequireEnvDB 读环境变量 envName 指向的现成库并初始化，没设置就跳过并写明缺什么。
//
// 需要真实存量数据（安装版库里的配置、流水）的用例用它，库路径由跑测试的人给，
// 测试文件里不写任何机器路径。
func RequireEnvDB(t *testing.T, envName string) string {
	t.Helper()
	path := strings.TrimSpace(os.Getenv(envName))
	if path == "" {
		t.Skipf("未设置 %s（指向现成应用库，如安装版数据目录下的 stock.db），本用例需要真实存量数据，跳过", envName)
	}
	db.Init(path)
	return path
}

// NetworkEnabled 报告默认套件是否允许联网：只有 GO_STOCK_TEST_NETWORK=1 才算打开。
func NetworkEnabled() bool {
	return strings.TrimSpace(os.Getenv(NetworkEnv)) == "1"
}

// RequireNetwork 在未显式打开联网开关时跳过，消息里写清怎么打开。
func RequireNetwork(t *testing.T) {
	t.Helper()
	if !NetworkEnabled() {
		t.Skipf("默认套件不联网：设置 %s=1 重跑本用例", NetworkEnv)
	}
}

// RequireNetworkDB 是联网用例的成套前置：先过联网开关，再准备一个可用的库。
// 设了 GO_STOCK_TEST_DB 就打开那个现成库（复现真实设置库里的代理/超时配置），
// 否则用空临时库跑默认配置。默认套件里它整体跳过，不碰网络也不碰库。
func RequireNetworkDB(t *testing.T) {
	t.Helper()
	RequireNetwork(t)
	if path := strings.TrimSpace(os.Getenv("GO_STOCK_TEST_DB")); path != "" {
		db.Init(path)
		return
	}
	TempDB(t)
}
