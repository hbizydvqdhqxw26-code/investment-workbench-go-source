package db

import (
	"go-stock/backend/models"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestClearExpiredStockTransactionCacheUsesShanghaiDateFromEST(t *testing.T) {
	dsn := sqliteDSN(filepath.Join(t.TempDir(), "transactions.db"))
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	detail, meta := &models.StockTransactionCache{}, &models.StockTransactionCacheMeta{}
	if err := dao.AutoMigrate(detail, meta); err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2026-11-23", "2026-11-24", "2026-11-25"} {
		if err := dao.Create(&models.StockTransactionCache{StockCode: "sh600000", TradeDate: date}).Error; err != nil {
			t.Fatal(err)
		}
		if err := dao.Create(&models.StockTransactionCacheMeta{StockCode: "sh600000", TradeDate: date}).Error; err != nil {
			t.Fatal(err)
		}
	}
	est := time.FixedZone("EST", -5*60*60)
	now := time.Date(2026, 11, 24, 21, 0, 0, 0, est)
	if err := clearExpiredTransactionsAt(dao, now); err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-11-24", "2026-11-25"}
	for _, table := range []any{detail, meta} {
		var got []string
		if err := dao.Model(table).Order("trade_date").Pluck("trade_date", &got).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%T retained %v, want %v", table, got, want)
		}
	}
}
