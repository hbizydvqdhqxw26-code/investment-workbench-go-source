package data

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"
	"gorm.io/gorm"
	"testing"
	"time"
)

type maintenanceCalendar struct{}

type maintenanceUnknownCalendar struct{ maintenanceCalendar }

func (c maintenanceUnknownCalendar) IsTradingDay(day time.Time) (bool, bool) {
	if day.Year() == 2099 {
		return false, false
	}
	return c.maintenanceCalendar.IsTradingDay(day)
}

func TestStorageMaintenanceNonTradingAndUnknown(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&marketmodels.FundFlowDaily{}, &models.StockChangeHistory{}); err != nil {
		t.Fatal(err)
	}
	clock := maintenanceClock()
	clock.Calendar = maintenanceUnknownCalendar{}
	for _, day := range []string{"2026-11-14", "2026-11-15", "2026-11-22", "2026-11-30", "2099-01-01"} {
		if err := dao.Exec("INSERT INTO fund_flow_daily(board_type,code,trade_date) VALUES ('industry','BK1',?)", day).Error; err != nil {
			t.Fatal(err)
		}
		if err := dao.Create(&models.StockChangeHistory{ChangeDate: day, StockCode: "600000"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := resolve.NewGormStore(func() *gorm.DB { return dao })
	for _, dataset := range []string{"raw.state_engine.report", "raw.tdx.day"} {
		if err := store.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: dataset, Date: "2026-11-30"}, Payload: []byte(`{}`), Finalized: true}); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := MaintainStorage(dao, clock)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int64{"fund_flow_daily.non_trading": 3, "stock_change_history.non_trading": 3, "raw.state_engine.report": 1} {
		if removed[key] != want {
			t.Fatalf("removed[%s]=%d want=%d", key, removed[key], want)
		}
	}
	for table, column := range map[string]string{"fund_flow_daily": "trade_date", "stock_change_history": "change_date"} {
		var days []string
		if err := dao.Table(table).Order(column).Pluck(column, &days).Error; err != nil {
			t.Fatal(err)
		}
		if len(days) != 2 || days[0] != "2026-11-30" || days[1] != "2099-01-01" {
			t.Fatalf("trading/unknown rows lost in %s: %v", table, days)
		}
	}
	var orphan, raw int64
	if err := dao.Table("resolve_records").Where("dataset = ?", "raw.state_engine.report").Count(&orphan).Error; err != nil {
		t.Fatal(err)
	}
	if err := dao.Table("resolve_records").Where("dataset = ?", "raw.tdx.day").Count(&raw).Error; err != nil {
		t.Fatal(err)
	}
	if orphan != 0 || raw != 1 {
		t.Fatalf("orphan=%d raw=%d", orphan, raw)
	}
}

func TestStorageHistoryFiltersClosedDatesBeforePaging(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&models.StockChangeHistory{}); err != nil {
		t.Fatal(err)
	}
	unknown, err := time.ParseInLocation(time.DateOnly, "2099-01-01", market.TradingLocation)
	if err != nil || market.LocalTradingDayAt(unknown).Known {
		t.Fatalf("expected uncached weekday: %v", err)
	}
	for _, day := range []string{"2026-11-14", "2026-11-15", "2026-11-30", "2099-01-01"} {
		if err := dao.Create(&models.StockChangeHistory{ChangeDate: day, StockCode: "600000", ChangeTime: "09:30:00"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for page, want := range map[int]string{1: "2099-01-01", 2: "2026-11-30"} {
		got, err := (&StockChangeHistoryService{}).GetHistoryList(models.StockChangeHistoryQuery{Page: page, PageSize: 1})
		if err != nil {
			t.Fatal(err)
		}
		if got.Total != 2 || got.TotalPages != 2 || len(got.List) != 1 || got.List[0].ChangeDate != want {
			t.Fatalf("page %d = %+v", page, got)
		}
	}
}

func (maintenanceCalendar) IsTradingDay(day time.Time) (bool, bool) {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, true
}
func maintenanceClock() resolve.Clock {
	return resolve.Clock{Now: func() time.Time { return time.Date(2026, 12, 1, 18, 0, 0, 0, TradingLocation) }, Calendar: maintenanceCalendar{}, Location: TradingLocation}
}

func TestFundFlowRetentionWaitsForContinuousSnapshot(t *testing.T) {
	for _, entry := range []string{"MaintainStorage", "cleanFundFlowSnapshots"} {
		t.Run(entry, func(t *testing.T) {
			dao := testsupport.TempDB(t)
			if err := dao.AutoMigrate(&marketmodels.BKFundFlow{}, &marketmodels.ConceptFundFlow{}, &marketmodels.FundFlowDaily{}); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 2, 9, 20, 0, 0, TradingLocation)
			clock := resolve.Clock{Now: func() time.Time { return now }, Calendar: maintenanceCalendar{}, Location: TradingLocation}
			tables := []string{"bk_fund_flow", "concept_fund_flow"}
			insert := func(table, snap string) {
				t.Helper()
				if err := dao.Exec("INSERT INTO "+table+"(code,name,net_inflow,snap_time) VALUES ('BK1','board',123,?)", snap).Error; err != nil {
					t.Fatal(err)
				}
			}
			checkCount := func(table, day string, want int64) {
				t.Helper()
				var got int64
				if err := dao.Table(table).Where("snap_time LIKE ?", day+" %").Count(&got).Error; err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Fatalf("%s %s count=%d want=%d at %s", table, day, got, want, now.Format(time.DateTime))
				}
			}
			run := func() {
				t.Helper()
				if entry == "MaintainStorage" {
					if _, err := MaintainStorage(dao, clock); err != nil {
						t.Fatal(err)
					}
				} else {
					for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
						cleanFundFlowSnapshotsWithClock(kind, 1, clock)
					}
				}
			}
			for _, table := range tables {
				for _, snap := range []string{"2026-11-30 15:00:00", "2026-12-01 15:00:00", "2026-12-02 09:19:20"} {
					insert(table, snap)
				}
			}
			run()
			for _, table := range tables {
				checkCount(table, "2026-11-30", 0)
				checkCount(table, "2026-12-01", 1)
				checkCount(table, "2026-12-02", 1)
			}
			// 开盘时钟已过也不能触发删除；必须等该表自己的连续竞价数据到达。
			now = time.Date(2026, 12, 2, 9, 31, 0, 0, TradingLocation)
			run()
			for _, table := range tables {
				checkCount(table, "2026-12-01", 1)
			}
			insert(tables[0], "2026-12-02 09:30:05")
			run()
			checkCount(tables[0], "2026-12-01", 0)
			checkCount(tables[0], "2026-12-02", 2)
			checkCount(tables[1], "2026-12-01", 1)
			insert(tables[1], "2026-12-02 09:30:05")
			run()
			checkCount(tables[1], "2026-12-01", 0)
			checkCount(tables[1], "2026-12-02", 2)
		})
	}
}

func TestStorageRetentionRollsUpAndKeepsBoundaries(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&marketmodels.BKFundFlow{}, &marketmodels.ConceptFundFlow{}, &marketmodels.FundFlowDaily{}, &models.StockChangeHistory{}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"bk_fund_flow", "concept_fund_flow"} {
		for _, day := range []string{"2026-11-30", "2026-12-01"} {
			if err := dao.Exec("INSERT INTO "+table+"(code,name,net_inflow,snap_time) VALUES ('BK1','board',123,?)", day+" 15:00:00").Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	clock := maintenanceClock()
	days, err := clock.TradingDaysBack(clock.Today(), 16)
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{days[14], days[15]} {
		if err := dao.Create(&models.StockChangeHistory{ChangeDate: day, StockCode: "600000"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := resolve.NewGormStore(func() *gorm.DB { return dao })
	for _, dataset := range []string{"minute.day", "quotes.market", "raw.tdx.gbbq", "raw.tdx.day"} {
		for _, day := range []string{"2026-11-01", "2026-11-02", "2026-12-01"} {
			if err := s.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: dataset, Date: day}, Payload: []byte(`{}`), Finalized: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := MaintainStorage(dao, clock); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"bk_fund_flow", "concept_fund_flow"} {
		var count int64
		dao.Table(table).Count(&count)
		if count != 1 {
			t.Fatalf("%s count=%d", table, count)
		}
	}
	var daily int64
	dao.Model(&marketmodels.FundFlowDaily{}).Count(&daily)
	if daily != 4 {
		t.Fatalf("daily=%d", daily)
	}
	var changes []models.StockChangeHistory
	dao.Find(&changes)
	if len(changes) != 1 || changes[0].ChangeDate != days[14] {
		t.Fatalf("15-session boundary: %+v", changes)
	}
	for dataset, want := range map[string]int64{"minute.day": 2, "quotes.market": 2, "raw.tdx.gbbq": 1, "raw.tdx.day": 3} {
		var n int64
		dao.Table("resolve_records").Where("dataset=?", dataset).Count(&n)
		if n != want {
			t.Fatalf("%s count=%d want=%d", dataset, n, want)
		}
	}
}

func TestWatchlistMigrationPreservesPriorityAndUnique(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&FollowedStock{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []FollowedStock{
		{StockCode: "sh600000", Name: "deleted", IsDel: 1, Volume: 200, CostPrice: 10, Sort: 99, AlarmChangePercent: -5},
		{StockCode: "sh600000", Name: "active", Sort: 2},
		{StockCode: "sh600001", Name: "holding", Volume: 100, CostPrice: 20, Sort: 1},
		{StockCode: "sh600001", Name: "empty", Sort: 99},
		{StockCode: "sh600002", Name: "low", Sort: 1},
		{StockCode: "sh600002", Name: "high", Sort: 2},
	} {
		if err := dao.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.MigrateWatchlistUnique(dao); err != nil {
		t.Fatal(err)
	}
	var rows []FollowedStock
	if err := dao.Order("stock_code").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Name != "active" || rows[0].Volume != 200 || rows[0].CostPrice != 10 || rows[0].AlarmChangePercent != -5 || rows[1].Name != "holding" || rows[2].Name != "high" {
		t.Fatalf("merge priority/holdings lost: %+v", rows)
	}
	if err := db.MigrateWatchlistUnique(dao); err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("INSERT INTO followed_stock(stock_code,is_del) VALUES ('sh600000',0)").Error; err == nil {
		t.Fatal("migration did not create UNIQUE")
	}
}

func TestStorageRetentionRollupFailureRollsBack(t *testing.T) {
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&marketmodels.BKFundFlow{}, &marketmodels.FundFlowDaily{}); err != nil {
		t.Fatal(err)
	}
	dao.Exec("INSERT INTO bk_fund_flow(code,snap_time) VALUES ('BK1','2026-11-30 15:00:00')")
	dao.Exec("CREATE TRIGGER reject_rollup BEFORE INSERT ON fund_flow_daily BEGIN SELECT RAISE(ABORT,'rollup unavailable'); END")
	if _, err := MaintainStorage(dao, maintenanceClock()); err == nil {
		t.Fatal("expected explicit rollup failure")
	}
	var count int64
	dao.Table("bk_fund_flow").Count(&count)
	if count != 1 {
		t.Fatal("deleted unaggregated snapshots")
	}
}
