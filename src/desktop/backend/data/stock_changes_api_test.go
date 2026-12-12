package data

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"
)

const stockChangesPage = `{"data":{"tc":1,"allstock":[{"tm":145039,"c":"600691","m":1,"n":"潞化科技","t":4,"i":"2.44,22890,0,0.0991"}]}}`

func TestStockChangesArchivesOnlyLiveObservations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const day = "2026-11-20"
		conn := testsupport.TempDB(t)
		if err := conn.AutoMigrate(&models.StockChangeHistory{}, &models.AllStockInfo{}); err != nil {
			t.Fatal(err)
		}
		legacy := []StockChangeItem{{
			Time: "14:50:39", Code: "600691", Name: "潞化科技", ChangeType: 4, TypeName: "封涨停板",
			Price: 2.44, ChangeRate: 9.91, Volume: 22890,
		}}
		if err := saveStockChanges(day, legacy); err != nil {
			t.Fatalf("seed event: %v", err)
		}
		if err := conn.Create(&models.AllStockInfo{
			SECURITYCODE: "600691", INDUSTRY: "化工", CONCEPT: "煤化工,国企改革",
		}).Error; err != nil {
			t.Fatal(err)
		}

		store := resolve.NewMemStore()
		t.Cleanup(sources.Use(store))
		clk := testkit.At(day + " 14:51")
		clock := testkit.ResolveClock(clk, testkit.Calendar{})
		failing := false
		r := anomaly.NewResolver(clock, func(context.Context, string, string) ([]byte, error) {
			if failing {
				return nil, errors.New("upstream down")
			}
			return []byte(stockChangesPage), nil
		})
		r.Breaker = resolve.NewBreaker()
		t.Cleanup(anomaly.Use(r))
		api := NewStockChangesApi()

		res := api.GetStockChanges([]int{4}, 0, 50)
		if res.Status != contract.StatusOK || res.Stale || res.TradeDate != day ||
			res.AsOf != day+" 14:50:39" || len(res.Data) != 1 ||
			res.Data[0].Concept != "煤化工,国企改革" || res.Data[0].Industry != "化工" {
			t.Fatalf("fresh response: %+v", res)
		}
		var rows []models.StockChangeHistory
		if err := conn.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].ChangeDate != day ||
			rows[0].StockCode != "600691" || rows[0].Concept != res.Data[0].Concept || rows[0].Industry != res.Data[0].Industry {
			t.Fatalf("stored history: %+v, err=%v", rows, err)
		}
		if err := saveStockChanges(day, legacy); err != nil {
			t.Fatal(err)
		}
		if err := conn.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].Industry != "化工" || rows[0].CreatedAt.IsZero() {
			t.Fatalf("empty replay must not overwrite enrichment: %+v, %v", rows, err)
		}
		if err := conn.Unscoped().Delete(&rows[0]).Error; err != nil {
			t.Fatal(err)
		}

		if memo := api.GetStockChanges([]int{4}, 0, 50); memo.Status != contract.StatusOK || memo.Stale {
			t.Fatalf("memo response: %+v", memo)
		}
		if readable := api.GetStockChangesReadable([]int{4}, 0, 50); !strings.Contains(readable, "潞化科技") {
			t.Fatalf("formatted memo: %s", readable)
		}
		synctest.Wait()
		clk.Advance(time.Minute)
		failing = true
		if stale := api.GetStockChanges([]int{4}, 0, 50); stale.Status != contract.StatusStale ||
			!stale.Stale || stale.TradeDate != day || stale.AsOf != res.AsOf || len(stale.Data) != 1 {
			t.Fatalf("stale response: %+v", stale)
		}
		if cold := api.GetStockChanges([]int{8}, 0, 50); cold.Status != contract.StatusUnavailable || cold.Stale || cold.TradeDate != day {
			t.Fatalf("unavailable response: %+v", cold)
		}

		failing = false
		restore := sources.Use(resolve.ReadOnly(store))
		if readOnly := api.GetStockChanges([]int{4}, 1, 50); readOnly.Status != contract.StatusOK || len(readOnly.Data) != 1 {
			t.Fatalf("read-only response: %+v", readOnly)
		}
		restore()
		synctest.Wait()
		var count int64
		if err := conn.Model(&models.StockChangeHistory{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("memo, stale and read-only queries archived %d rows, err=%v", count, err)
		}

		db.Dao = nil
		defer func() { db.Dao = conn }()
		if noDB := api.GetStockChanges([]int{4}, 2, 50); noDB.Status != contract.StatusOK || len(noDB.Data) != 1 {
			t.Fatalf("response without DB: %+v", noDB)
		}
		synctest.Wait()
	})
}
