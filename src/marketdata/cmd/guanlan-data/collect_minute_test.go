package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/bensema/gotdx/proto"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestMinuteCollectSchedule(t *testing.T) {
	weekdayCalendar(t)
	for _, c := range []struct{ now, watermark, want string }{
		{"2026-12-07 14:00", "2026-12-04", "2026-12-07 15:10"}, // 上一交易日已齐，等今天收盘定稿
		{"2026-12-07 14:00", "2026-12-03", "2026-12-07 14:10"}, // 还有欠账：隔 10 分钟接着补
		{"2026-12-07 15:20", "2026-12-04", "2026-12-07 15:30"}, // 今天已定稿未取
		{"2026-12-07 15:20", "2026-12-07", "2026-12-08 15:10"},
		{"2026-12-05 10:00", "2026-12-04", "2026-12-07 15:10"}, // 周末
	} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.now, market.TradingLocation)
		if got := nextMinuteCollect(at, c.watermark, true).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s watermark %s: next %s, want %s", c.now, c.watermark, got, c.want)
		}
	}
}

// 60 个交易日每次补 10 天，六次补齐才推进水位；超出留存期的原始分时跑完即删，特征照样算「已齐」不再重取。
func TestMinuteCollectBackfillsAndPrunesRaw(t *testing.T) {
	weekdayCalendar(t)
	const at = "2026-12-07 15:20"
	now, _ := time.ParseInLocation("2006-01-02 15:04", at, market.TradingLocation)
	flat := proto.GetHistoryMinuteTimeDataReply{Count: 240}
	for range 240 {
		flat.List = append(flat.List, proto.HistoryMinuteTimeData{Price: 10, Avg: 10, Vol: 1})
	}
	fetched := map[string]int{}
	fetch := func(_ context.Context, codes []string, day string) ([]byte, error) {
		fetched[day]++
		out := map[string]proto.GetHistoryMinuteTimeDataReply{}
		for _, code := range codes {
			out[code] = flat
		}
		return json.Marshal(out)
	}
	universe := func(context.Context, string) ([]string, error) { return []string{"sh600000", "sz000001"}, nil }
	clk := testkit.ResolveClock(testkit.At(at), testkit.Calendar{})
	defer minute.UseFeatures(minute.NewFeaturesResolver(clk, resolve.NewMemStore(), universe, fetch))()

	for run := 1; run <= 6; run++ {
		out, err := collectMinute(t.Context(), nil, now, "")
		if err != nil {
			t.Fatal(err)
		}
		detail := out.Detail.(map[string]any)
		if len(detail["computed"].([]string)) != 10 || out.Rows != 20 {
			t.Fatalf("run %d: %+v", run, out)
		}
		if detail["raw_kept_from"] != "2026-11-24" {
			t.Fatalf("raw retention: %v", detail["raw_kept_from"])
		}
		if wantPruned := int64(10); run > 1 && detail["raw_pruned"] != wantPruned {
			t.Fatalf("run %d pruned %v", run, detail["raw_pruned"])
		}
		if run < 6 && (out.Watermark != "" || len(out.Gaps) != 1) {
			t.Fatalf("run %d: %+v", run, out)
		}
		if run == 6 && (out.Watermark != "2026-12-07" || len(out.Gaps) != 0) {
			t.Fatalf("run 6: %+v", out)
		}
	}
	out, err := collectMinute(t.Context(), nil, now, "")
	if err != nil || out.Watermark != "2026-12-07" || len(out.Detail.(map[string]any)["computed"].([]string)) != 0 {
		t.Fatalf("caught up: %+v %v", out, err)
	}
	if len(fetched) != 60 {
		t.Fatalf("fetched %d days", len(fetched))
	}
	for day, n := range fetched {
		if n != 1 {
			t.Fatalf("%s fetched %d times", day, n)
		}
	}
}
