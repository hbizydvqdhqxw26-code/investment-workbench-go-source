package sources

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 换库后，旧库排下的盘后包补数不能再取数、写进新库（测试之间互相串扰的根因：
// 后台补数队列是进程级的，上一个测试排的日期会在下一个测试里用它替换的 TDXFetch 取数）。
func TestTDXBackfillQueuedBeforeStoreSwitchDoesNotFetchAfter(t *testing.T) {
	oldFetch := TDXFetch
	defer func() { TDXFetch = oldFetch }()

	restore := Use(resolve.NewMemStore())
	var before, after atomic.Int32
	switched := atomic.Bool{}
	TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		if switched.Load() {
			after.Add(1)
		} else {
			before.Add(1)
		}
		return nil, nil
	}
	// 两个早已收盘的交易日：第一个立刻补，第二个要等第一个补完、再过 tdxBackfillPace 才补。
	// 等第一个的时限放宽到 30 秒：多包并发跑测试时机器负载高，2 秒不一定轮得到它（2026-11-30 实测偶发）。
	BackfillTDXDays([]string{"2026-11-19", "2026-11-20"})
	deadline := time.Now().Add(30 * time.Second)
	for before.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if before.Load() == 0 {
		t.Fatal("第一个日期没有在换库前补数，测试前提不成立")
	}

	restore()
	defer Use(resolve.NewMemStore())()
	switched.Store(true)
	time.Sleep(tdxBackfillPace + 500*time.Millisecond)
	if n := after.Load(); n != 0 {
		t.Fatalf("换库后旧队列仍取数 %d 次", n)
	}
}

// New fetches retain source-market Beijing stocks, including pre-920 codes;
// only the designated overview indices may bypass stock classification.
func TestReadTDXDayPreservesBeijingStocksAndFiltersNonStocks(t *testing.T) {
	oldFetch := TDXFetch
	t.Cleanup(func() { TDXFetch = oldFetch })
	TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{
			{Market: "bj", Code: "430047"}, {Market: "bj", Code: "830799"},
			{Market: "bj", Code: "872808"}, {Market: "bj", Code: "920001"},
			{Market: "sh", Code: "600519"}, {Market: "sz", Code: "000001"},
			{Market: "sh", Code: "000001"}, {Market: "sz", Code: "399001"},
			{Market: "sz", Code: "399006"}, {Market: "sz", Code: "399106"},
			{Market: "bj", Code: "899050"}, {Market: "sh", Code: "000300"},
			{Market: "sh", Code: "900901"}, {Market: "sz", Code: "200002"},
			{Market: "sh", Code: "510300"}, {Market: "sz", Code: "159915"},
			{Market: "sh", Code: "113050"}, {Market: "sz", Code: "123001"},
			{Market: "sh", Code: "501050"}, {Market: "sz", Code: "184801"},
			{Market: "sz", Code: "004001"}, {Market: "sh", Code: "notcode"},
		}, nil
	}
	rows, err := ReadTDXDay(context.Background(), resolve.RawCache{Store: resolve.NewMemStore()}, "2026-11-19", true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"bj430047": true, "bj830799": true, "bj872808": true, "bj920001": true,
		"sh600519": true, "sz000001": true,
		"sh000001": true, "sz399106": true, "sz004001": true,
	}
	for _, row := range rows {
		code := row.Market + row.Code
		if !want[code] {
			t.Errorf("unexpected or duplicate row %s", code)
		}
		delete(want, code)
	}
	for code := range want {
		t.Errorf("missing row %s", code)
	}
}
