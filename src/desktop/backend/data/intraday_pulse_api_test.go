package data

import (
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"go-stock/backend/db"
	"go-stock/backend/testsupport"
)

func setupIntradaySampleTable(t *testing.T) {
	t.Helper()
	testsupport.TempDB(t)
	installFixedTradingCalendar(t)
	if err := db.Dao.AutoMigrate(&models.IntradayMarketSample{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
}

func addIntradaySample(t *testing.T, date string, minute int, up, zt int) {
	t.Helper()
	row := models.IntradayMarketSample{
		TradeDate: date,
		Minute:    minute,
		Up:        intPtr(up),
		ZT:        intPtr(zt),
		SampledAt: time.Date(2026, 11, 17, minute/60, minute%60, 20, 0, TradingLocation),
	}
	if err := db.Dao.Create(&row).Error; err != nil {
		t.Fatalf("写留存失败：%v", err)
	}
}

func TestGetIntradayPulseReadsLatestTwoDates(t *testing.T) {
	setupIntradaySampleTable(t)
	addIntradaySample(t, "2026-11-16", 575, 2100, 40)
	addIntradaySample(t, "2026-11-16", 580, 2200, 42)
	addIntradaySample(t, "2026-11-17", 575, 2680, 62)
	addIntradaySample(t, "2026-11-17", 605, 2750, 66)

	got := GetIntradayPulse()
	if got.Error != "" {
		t.Fatalf("读取失败：%s", got.Error)
	}
	if got.TradeDate != "2026-11-17" || got.PrevDate != "2026-11-16" {
		t.Fatalf("日期不对：today=%s prev=%s", got.TradeDate, got.PrevDate)
	}
	if len(got.Today) != 2 || len(got.Prev) != 2 {
		t.Fatalf("行数不对：today=%d prev=%d", len(got.Today), len(got.Prev))
	}
	if got.Today[0].Time != "09:35" || got.Today[1].Time != "10:05" {
		t.Fatalf("钟点不对：%q %q", got.Today[0].Time, got.Today[1].Time)
	}
	if got.Today[0].Up == nil || *got.Today[0].Up != 2680 || got.Today[0].ZT == nil || *got.Today[0].ZT != 62 {
		t.Fatalf("数值不对：%+v", got.Today[0])
	}
	if got.TodayNote != "" || got.PrevNote != "" {
		t.Fatalf("两条日期都有留存时不该有提示：today=%q prev=%q", got.TodayNote, got.PrevNote)
	}
	if got.Phase == "" || got.FetchedAt == "" {
		t.Fatalf("phase / fetched_at 为空：%+v", got)
	}
}

func TestGetIntradayPulseWithoutPreviousDay(t *testing.T) {
	setupIntradaySampleTable(t)
	addIntradaySample(t, "2026-11-17", 575, 2680, 62)

	got := GetIntradayPulse()
	if got.TradeDate != "2026-11-17" || got.PrevDate != "" {
		t.Fatalf("日期不对：%+v", got)
	}
	if !strings.Contains(got.PrevNote, "昨日同期画不出来") {
		t.Fatalf("应说明前一交易日没有留存，实际 %q", got.PrevNote)
	}
}

func TestGetIntradayPulseEmptyDB(t *testing.T) {
	setupIntradaySampleTable(t)
	got := GetIntradayPulse()
	if got.Error != "" {
		t.Fatalf("空库不该报错：%s", got.Error)
	}
	if got.TodayNote == "" || len(got.Today) != 0 || len(got.Prev) != 0 {
		t.Fatalf("空库应给空数组与说明：%+v", got)
	}
}
