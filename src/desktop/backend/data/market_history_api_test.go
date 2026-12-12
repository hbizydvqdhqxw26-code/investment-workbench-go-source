package data

import (
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestGetBreadthHistoryUsesSettledDaysAndClampsDays(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:45"), testkit.Calendar{})
	tradeDays, err := clock.TradingDaysBack("2026-11-20", 31)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]BreadthHistoryDay{}
	for _, date := range tradeDays {
		rows["|"+date] = BreadthHistoryDay{Date: date, Up: 931, Down: 4230, Flat: 39, Sample: 5200,
			Source: "tdx-daily-package", Status: "ok", Phase: "close", MedianPct: ptr(-1), AmountYuan: ptr(1e12)}
	}
	r := resolve.New(breadth.Spec(), clock, nil, 0, testkit.Fixed("tdx-daily-package", rows))
	t.Cleanup(breadth.Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	for arg, want := range map[int]int{0: 10, -7: 10, 1: 1, 80: 30} {
		got := GetBreadthHistory(arg)
		if len(got.Days) != want || got.Error != "" {
			t.Fatalf("GetBreadthHistory(%d) returned %d days (%q), want %d", arg, len(got.Days), got.Error, want)
		}
		if newest := got.Days[len(got.Days)-1].Date; newest != tradeDays[0] {
			t.Fatalf("latest day %s, want %s", newest, tradeDays[0])
		}
		got.Days[len(got.Days)-1].Date = "modified"
	}
}

func TestGetBreadthHistoryReportsMissingSettledDays(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})
	row := BreadthHistoryDay{Date: "2026-11-19", Up: 2120, Down: 3050, Flat: 30, Sample: 5200,
		Source: "tdx-daily-package", Status: "ok", Phase: "close", MedianPct: ptr(-1), AmountYuan: ptr(1e12)}
	r := resolve.New(breadth.Spec(), clock, nil, 0, testkit.Fixed("tdx-daily-package", map[string]BreadthHistoryDay{"|" + row.Date: row}))
	t.Cleanup(breadth.Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	t.Cleanup(r.Backfill.Wait)
	got := GetBreadthHistory(2)
	if len(got.Days) != 1 || got.Days[0].Date != row.Date || !strings.Contains(got.Error, "1/2") {
		t.Fatalf("history should report a missing day and retain the settled one: %+v", got)
	}
}
