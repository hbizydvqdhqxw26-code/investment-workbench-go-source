package data

import (
	"fmt"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func workbenchReadTestDB(t *testing.T, tables ...any) {
	t.Helper()
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(t.TempDir(), "reads.db")}))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	previous := db.Dao
	db.Dao = dao
	t.Cleanup(func() {
		db.Dao = previous
		sqlDB.Close()
	})
	if err := dao.AutoMigrate(tables...); err != nil {
		t.Fatal(err)
	}
}

func TestWorkbenchLocalReadEmptyAndErrors(t *testing.T) {
	workbenchReadTestDB(t, &StockBasic{}, &IndexBasic{}, &models.StockInfoHK{}, &models.StockInfoUS{}, &models.AllStockInfo{},
		&Settings{}, &AIConfig{}, &FollowedStock{}, &Group{}, &GroupStock{}, &models.Telegraph{}, &models.TelegraphTags{}, &models.Tags{},
		&marketmodels.BKFundFlow{}, &marketmodels.ConceptFundFlow{})

	stock := StockDataApi{}
	if rows, err := stock.GetStockList(""); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty search: %+v, %v", rows, err)
	}
	if err := db.Dao.Create(&StockBasic{TsCode: "600519.SH", Symbol: "600519"}).Error; err != nil {
		t.Fatal(err)
	}
	// No fund table: a successful equity match remains usable, but an
	// empty core search must not conceal the failed supplementary lookup.
	if rows, err := stock.GetStockList("600519"); len(rows) != 1 || err != nil {
		t.Fatalf("valid equity with unavailable ETF supplement: %+v, %v", rows, err)
	}
	if _, err := stock.GetStockList("missing"); err == nil || !strings.Contains(err.Error(), "基金基础库") {
		t.Fatalf("ETF supplement failure should not look like an empty search: %v", err)
	}
	if err := db.Dao.Migrator().DropTable(&models.StockInfoUS{}); err != nil {
		t.Fatal(err)
	}
	if rows, err := stock.GetStockList(""); len(rows) != 0 || err == nil || !strings.Contains(err.Error(), "美股基础库") {
		t.Fatalf("partial search: %+v, %v", rows, err)
	}

	group := NewStockGroupApi(db.Dao)
	if rows, err := group.GetGroupList(); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty groups: %+v, %v", rows, err)
	}
	if rows, err := stock.GetFollowList(0); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty followed: %+v, %v", rows, err)
	}
	if rows, err := group.GetAllGroupStocks(); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty memberships: %+v, %v", rows, err)
	}
	if err := db.Dao.Migrator().DropTable(&GroupStock{}, &Group{}, &FollowedStock{}); err != nil {
		t.Fatal(err)
	}
	if _, err := group.GetGroupList(); err == nil {
		t.Fatal("missing group table appeared empty")
	}
	if _, err := group.GetAllGroupStocks(); err == nil {
		t.Fatal("missing memberships appeared empty")
	}
	if _, err := stock.GetFollowList(1); err == nil {
		t.Fatal("missing group memberships appeared as an empty follow group")
	}
	if _, err := stock.GetFollowList(0); err == nil {
		t.Fatal("missing follows appeared empty")
	}

	news := NewMarketNewsApi()
	if rows, err := news.GetTelegraphList(newsSourceCls); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty news: %+v, %v", rows, err)
	}
	if err := db.Dao.Create(&models.Telegraph{Title: "stored", Source: newsSourceCls}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Dao.Migrator().DropTable(&models.TelegraphTags{}); err != nil {
		t.Fatal(err)
	}
	if _, err := news.GetTelegraphList(newsSourceCls); err == nil {
		t.Fatal("missing news labels appeared as successful complete rows")
	}

	industry := NewBKFundFlowApi()
	concept := NewConceptFundFlowApi()
	if rows, err := industry.GetBKFundFlowTopListByDate("2026-11-13", 20); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty industry ranking: %+v, %v", rows, err)
	}
	if rows, err := concept.GetConceptFundFlowListByDate("BK0001", "2026-11-13"); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("empty concept history: %+v, %v", rows, err)
	}
	for _, r := range []marketmodels.BKFundFlow{
		{Code: "BK0001", SnapTime: "2026-11-13 10:01:00", NetInflow: 100},
		{Code: "BK0001", SnapTime: "2026-11-13 10:02:00", NetInflow: 0},
	} {
		if err := db.Dao.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := industry.GetBKFundFlowTopListByDate("2026-11-13", 20); err != nil || len(rows) != 1 || rows[0].NetInflow != 0 {
		t.Fatalf("latest collection snapshot should keep zero: %+v, %v", rows, err)
	}
	if err := db.Dao.Migrator().DropTable(&marketmodels.BKFundFlow{}, &marketmodels.ConceptFundFlow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := industry.GetBKFundFlowTopListByDate("2026-11-13", 20); err == nil {
		t.Fatal("missing industry ranking table appeared empty")
	}
	if _, err := concept.GetConceptFundFlowListByDate("BK0001", "2026-11-13"); err == nil {
		t.Fatal("missing concept history table appeared empty")
	}
}

func TestFollowBeyondFormerLimitAndGroup(t *testing.T) {
	workbenchReadTestDB(t, &FollowedStock{}, &Group{}, &GroupStock{}, &StockInfo{})
	sqlDB, err := db.Dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)

	for i := range 63 {
		stock := FollowedStock{StockCode: fmt.Sprintf("sh600%03d", i), Sort: int64(i + 1)}
		if err := db.Dao.Create(&stock).Error; err != nil {
			t.Fatal(err)
		}
	}

	fields := make([]string, 32)
	for i := range fields {
		fields[i] = "10"
	}
	fields[0], fields[30], fields[31] = "Stock", "2026-11-13", "15:00:00"
	const code = "bj920001"
	payload := fmt.Sprintf("var hq_str_%s = %q;", code, strings.Join(fields, ","))
	api := StockDataApi{client: marketTestClient(200, "text/plain", payload)}
	if got := api.Follow(code); got != "关注成功" {
		t.Fatalf("64th follow: %s", got)
	}
	// Follow also populates the existing asynchronous quote cache.
	deadline := time.Now().Add(time.Second)
	for {
		var count int64
		if err := db.Dao.Model(&StockInfo{}).Where("code = ?", code).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("quote was not cached")
		}
		time.Sleep(time.Millisecond)
	}

	rows, err := api.GetFollowList(0)
	if err != nil || len(rows) != 64 {
		t.Fatalf("follow list: %d rows, %v", len(rows), err)
	}
	group := Group{Name: "Review"}
	if err := db.Dao.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	if !NewStockGroupApi(db.Dao).AddStockGroup(int(group.ID), code) {
		t.Fatal("adding the 64th follow to a group failed")
	}
	rows, err = api.GetFollowList(int(group.ID))
	if err != nil || len(rows) != 1 || rows[0].StockCode != code {
		t.Fatalf("group members: %+v, %v", rows, err)
	}
}
