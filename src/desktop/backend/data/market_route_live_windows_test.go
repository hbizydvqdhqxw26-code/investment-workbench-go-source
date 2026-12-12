//go:build live

package data

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMarketRoutesLive(t *testing.T) {
	t.Run("board", func(t *testing.T) {
		board := NewBoardRankApi().GetBoardRank("industry", "change", false, 20)
		if board.Error != "" || len(board.Rows) == 0 {
			t.Fatalf("板块：%+v", board)
		}
		t.Logf("板块：源报 %d，获取 %d，行情 %s", board.Total, len(board.Rows), board.AsOf)
	})
	t.Run("constituents", func(t *testing.T) {
		constituents := board.Constituents(t.Context(), "BK0475")
		if constituents.State != BKConstituentsOK || len(constituents.Rows) == 0 {
			t.Fatalf("成分股：state=%s rows=%d/%d errors=%v", constituents.State, len(constituents.Rows), constituents.Total, constituents.Errors)
		}
		t.Logf("成分股：获取 %d/%d", len(constituents.Rows), constituents.Total)
	})
	t.Run("trade dates", func(t *testing.T) {
		clock := resolve.SystemClock()
		latest, err := clock.LatestDay()
		if err != nil {
			t.Fatalf("最近交易日：%v", err)
		}
		dates, err := clock.TradingDaysBack(latest, 5)
		if err != nil || len(dates) != 5 {
			t.Fatalf("交易日：dates=%v err=%v", dates, err)
		}
		t.Logf("交易日：%v", dates)
	})
	t.Run("pools", func(t *testing.T) {
		pool := GetPoolSnapshot("")
		if pool.Errors["ZT"] != "" || pool.Date == "" || pool.ZT == nil {
			t.Fatalf("涨停池：date=%s errors=%v", pool.Date, pool.Errors)
		}
		t.Logf("涨停池：交易日=%s 涨停=%d 错误=%v", pool.Date, len(pool.ZT), pool.Errors)
	})
	t.Run("ladder", func(t *testing.T) {
		start := time.Now()
		ladder := capability.GetLadderHistory(5)
		t.Logf("连板天梯：耗时=%s 交易日=%d 错误=%v", time.Since(start), len(ladder.Days), ladder.Errors)
		if len(ladder.Days) != 5 || len(ladder.Errors) != 0 {
			t.Fail()
		}
	})
	t.Run("trend", func(t *testing.T) {
		start := time.Now()
		trend := GetMarketTrend()
		t.Logf("大盘温度：耗时=%s 行情=%s 供应商=%s 指数分时=%d 今日量能点=%d 昨日量能点=%d 错误=%s",
			time.Since(start), trend.AsOf, trend.Provider, len(trend.Indices), len(trend.Amount.Today), len(trend.Amount.Prev), trend.Error)
		for _, index := range trend.Indices {
			t.Logf("%s %s %s %d点，昨日=%s", index.Code, index.Provider, index.Date, len(index.Points), index.PrevDate)
		}
		t.Logf("两市量能 %s，%s %.2f元，%s %.2f元", trend.Amount.Provider, trend.Amount.TodayDate, trend.Amount.TodayTotal, trend.Amount.PrevDate, trend.Amount.PrevTotal)
		if trend.Error != "" || len(trend.Indices) != 5 || len(trend.Amount.Today) == 0 || len(trend.Amount.Prev) == 0 {
			t.Fail()
		}
	})
	t.Run("sina money flow", func(t *testing.T) {
		start := time.Now()
		api := NewMarketNewsApi()
		industry, industryErr := api.FetchIndustryMoneyRankSina("0", "avg_changeratio")
		stock, stockErr := api.FetchMoneyRankSina("r3_net")
		t.Logf("新浪资金流向：耗时=%s 行业=%d 个股=%d 错误=%v / %v", time.Since(start), len(industry), len(stock), industryErr, stockErr)
		if industryErr != nil || stockErr != nil || len(industry) == 0 || len(stock) == 0 {
			t.Fail()
		}
	})
	t.Run("overview", func(t *testing.T) {
		if path := os.Getenv("GO_STOCK_LIVE_READONLY_DB"); path != "" {
			dsn := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path), RawQuery: "mode=ro"}
			handle, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn.String()}))
			if err != nil {
				t.Fatal(err)
			}
			old := db.Dao
			db.Dao = handle
			t.Cleanup(func() {
				db.Dao = old
				sqlDB, _ := handle.DB()
				_ = sqlDB.Close()
			})
		}
		start := time.Now()
		ov := GetMarketOverview()
		t.Logf("涨跌分布：耗时=%s 行情=%s 指数=%d 全市场=%d/%d", time.Since(start), ov.AsOf, len(ov.Indices), ov.Quoted, ov.Universe)
		t.Logf("涨跌分布来源：error=%q index_error=%q", ov.Error, ov.IndexErr)
		if ov.Stale || ov.IndexErr != "" || ov.Quoted == 0 || len(ov.Indices) == 0 {
			t.Fail()
		}
	})
}
