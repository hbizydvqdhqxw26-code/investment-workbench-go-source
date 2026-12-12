package data

import (
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
	"strings"
	"testing"
)

func TestFollowedStockRejectsDuplicateSQL(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&FollowedStock{}, &Group{}, &GroupStock{}); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateWatchlistUnique(dao); err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("INSERT INTO followed_stock(stock_code,is_del) VALUES ('sh600000',0)").Error; err != nil {
		t.Fatal(err)
	}
	err := dao.Exec("INSERT INTO followed_stock(stock_code,is_del) VALUES ('sh600000',1)").Error
	if err == nil || !strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
		t.Fatalf("direct duplicate SQL must fail with UNIQUE, got %v", err)
	}
	t.Logf("duplicate SQL rejected: %v", err)
	if err := dao.Exec("UPDATE followed_stock SET is_del=1 WHERE stock_code='sh600000'").Error; err != nil {
		t.Fatal(err)
	}
	result := BatchAddToWatchlistGroupWithDB(dao, BatchWatchlistRequest{Items: []BatchWatchlistItem{{Code: "sh600000", Name: "浦发银行"}}})
	if !result.Ok || len(result.NewlyFollowed) != 1 {
		t.Fatalf("re-add: %+v", result)
	}
	var count int64
	if err := dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code='sh600000' AND is_del=0").Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("re-add must restore one row, count=%d err=%v", count, err)
	}
}

func TestFollowedStockMergeRejectsConflictingHoldings(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&FollowedStock{}, &Group{}, &GroupStock{}); err != nil {
		t.Fatal(err)
	}
	// Row 1 (higher sort): volume=100, cost_price=0; Row 2: volume=200, cost_price=20.
	// Must NOT splice into (volume=100, cost_price=20) or delete Row 2.
	if err := dao.Exec("INSERT INTO followed_stock(stock_code,is_del,sort,volume,cost_price) VALUES ('sh600519',0,10,100,0)").Error; err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("INSERT INTO followed_stock(stock_code,is_del,sort,volume,cost_price) VALUES ('sh600519',0,5,200,20)").Error; err != nil {
		t.Fatal(err)
	}
	err := db.MigrateWatchlistUnique(dao)
	if err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected holding conflict error, got %v", err)
	}
	var count int64
	if err := dao.Raw("SELECT COUNT(*) FROM followed_stock WHERE stock_code='sh600519'").Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("transaction must roll back and keep both rows, count=%d err=%v", count, err)
	}

	// Non-conflicting pair: one row has (0,0), the other has (200,20) -> atomic copy succeeds.
	dao2 := testsupport.TempDB(t)
	if err := dao2.AutoMigrate(&FollowedStock{}, &Group{}, &GroupStock{}); err != nil {
		t.Fatal(err)
	}
	if err := dao2.Exec("INSERT INTO followed_stock(stock_code,is_del,sort,volume,cost_price) VALUES ('sh600519',0,10,0,0)").Error; err != nil {
		t.Fatal(err)
	}
	if err := dao2.Exec("INSERT INTO followed_stock(stock_code,is_del,sort,volume,cost_price) VALUES ('sh600519',1,5,200,20)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateWatchlistUnique(dao2); err != nil {
		t.Fatalf("expected clean atomic holding copy, got %v", err)
	}
	var got struct {
		Volume    int64
		CostPrice float64
	}
	if err := dao2.Raw("SELECT volume, cost_price FROM followed_stock WHERE stock_code='sh600519'").Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Volume != 200 || got.CostPrice != 20 {
		t.Fatalf("expected atomic holding (200,20), got (%d,%v)", got.Volume, got.CostPrice)
	}
}
