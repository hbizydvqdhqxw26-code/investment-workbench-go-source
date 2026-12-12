package securitycatalog_test

import (
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
)

func TestLookupNameResolvesStockAndIndexWithoutCollision(t *testing.T) {
	conn := testsupport.TempDB(t)
	if err := conn.AutoMigrate(
		&securitycatalog.AllStockInfo{},
		&securitycatalog.StockBasic{},
		&securitycatalog.IndexBasic{},
		&securitycatalog.FundBasic{},
		&securitycatalog.StockInfoHK{},
		&securitycatalog.StockInfoUS{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := conn.Create(&securitycatalog.AllStockInfo{SECUCODE: "600410.SH", SECURITYCODE: "600410", SECURITYNAMEABBR: "华胜天成"}).Error; err != nil {
		t.Fatalf("insert all_stock_info: %v", err)
	}
	if err := conn.Create(&securitycatalog.StockBasic{TsCode: "000001.SZ", Symbol: "000001", Name: "平安银行"}).Error; err != nil {
		t.Fatalf("insert stock_basic: %v", err)
	}
	if err := conn.Create(&securitycatalog.IndexBasic{TsCode: "000001.SH", Symbol: "000001", Name: "上证指数", Market: "SSE"}).Error; err != nil {
		t.Fatalf("insert index_basic: %v", err)
	}
	securitycatalog.ResetStockIndustryIndex()
	t.Cleanup(securitycatalog.ResetStockIndustryIndex)

	if got := securitycatalog.LookupName(conn, "sh600410"); got != "华胜天成" {
		t.Fatalf("sh600410 = %q, want 华胜天成", got)
	}
	if got := securitycatalog.LookupName(conn, "600410.SH"); got != "华胜天成" {
		t.Fatalf("600410.SH = %q, want 华胜天成", got)
	}
	if got := securitycatalog.LookupName(conn, "sz000001"); got != "平安银行" {
		t.Fatalf("sz000001 = %q, want 平安银行", got)
	}
	if got := securitycatalog.LookupName(conn, "sh000001"); got != "上证指数" {
		t.Fatalf("sh000001 = %q, want 上证指数", got)
	}
	if got := securitycatalog.LookupName(nil, "sh000001"); got != "上证指数" {
		t.Fatalf("nil-db known index sh000001 = %q, want 上证指数", got)
	}
	if got := securitycatalog.LookupName(conn, "sh699999"); got != "" {
		t.Fatalf("unknown code = %q, want empty", got)
	}
}
