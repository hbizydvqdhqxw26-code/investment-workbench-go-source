package securitycatalog_test

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"

	"gorm.io/gorm"
)

func openCatalogTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn := testsupport.TempDB(t)
	if err := conn.AutoMigrate(&securitycatalog.StockBasic{}, &securitycatalog.AllStockInfo{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return conn
}

func TestStockIndustryMapPrecedenceAndCache(t *testing.T) {
	securitycatalog.ResetStockIndustryIndex()
	t.Cleanup(securitycatalog.ResetStockIndustryIndex)

	conn := openCatalogTestDB(t)
	if err := conn.Create([]securitycatalog.StockBasic{
		{TsCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Industry: "旧行业", BKName: "银行"},
		{TsCode: "300086.SZ", Symbol: "300086", Name: "康芝药业", Industry: "化学制药", BKName: ""},
		{TsCode: "920367.BJ", Symbol: "920367", Name: "新赣江", Industry: "", BKName: ""},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := conn.Create([]securitycatalog.AllStockInfo{
		{SECUCODE: "000001.SZ", SECURITYCODE: "000001", INDUSTRY: "兜底银行"},
		{SECUCODE: "920367.BJ", SECURITYCODE: "920367", INDUSTRY: "北交所医药"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	m := securitycatalog.StockIndustryMap(conn)
	if m["sz000001"] != "银行" || m["000001"] != "银行" {
		t.Fatalf("bk_name must take priority: got %q / %q", m["sz000001"], m["000001"])
	}
	sm := securitycatalog.StockScreenerIndustryMap(conn)
	if sm["sz000001"] != "旧行业" || sm["000001"] != "旧行业" {
		t.Fatalf("screener industry map must preserve industry column over bk_name: got %q / %q", sm["sz000001"], sm["000001"])
	}
	if m["sz300086"] != "化学制药" || m["300086"] != "化学制药" {
		t.Fatalf("industry fallback failed: got %q / %q", m["sz300086"], m["300086"])
	}
	if m["bj920367"] != "北交所医药" || m["920367"] != "北交所医药" {
		t.Fatalf("all_stock_info fallback failed: got %q / %q", m["bj920367"], m["920367"])
	}

	// Switching DB connection reloads without stale entries from the previous DB.
	conn2 := openCatalogTestDB(t)
	if err := conn2.Create(&securitycatalog.StockBasic{TsCode: "600519.SH", Symbol: "600519", BKName: "白酒"}).Error; err != nil {
		t.Fatal(err)
	}
	m2 := securitycatalog.StockIndustryMap(conn2)
	if m2["sh600519"] != "白酒" || m2["sz000001"] != "" {
		t.Fatalf("switching db must reload map: %+v", m2)
	}
}
