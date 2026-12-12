package data

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestKLineHTTPDeadlineIsLocalToTheRequest(t *testing.T) {
	config := &SettingConfig{Settings: &Settings{CrawlTimeOut: 4}}
	sharedBefore := SharedHTTPClient.GetClient().Timeout
	for _, client := range []interface{ GetClient() *http.Client }{
		NewSinaKLineApi(config).client, NewEastMoneyKLineApi(config).client, NewTencentKLineApi(config).client,
	} {
		underlying := client.GetClient()
		if underlying == SharedHTTPClient.GetClient() || underlying.Timeout != 0 || underlying.Transport != egress.Transport() {
			t.Fatal("K-line HTTP should share the transport with an independent client timeout")
		}
	}
	if SharedHTTPClient.GetClient().Timeout != sharedBefore {
		t.Fatal("creating a K-line API changed the shared HTTP timeout")
	}
	legacy, cancel := kLineRequestContext(context.Background(), config)
	defer cancel()
	if deadline, ok := legacy.Deadline(); !ok || time.Until(deadline) > 4*time.Second || time.Until(deadline) < 3*time.Second {
		t.Fatal("legacy Crawltimeout was not applied to the request")
	}
	minute, cancelMinute := context.WithTimeout(context.Background(), time.Second)
	defer cancelMinute()
	kept, stop := kLineRequestContext(minute, config)
	defer stop()
	if kept != minute || kLineSourceConfig(minute) != nil {
		t.Fatal("bounded request should retain its deadline and skip configuration lookup")
	}
}

func TestMinuteSDKNeverWaitsForBusyOrUsesCanceledLock(t *testing.T) {
	var lock sync.Mutex
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	lock.Lock()
	if lockTDXKLineRequest(ctx, &lock) {
		t.Fatal("a minute SDK call should skip a busy connection")
	}
	lock.Unlock()
	cancel()
	if lockTDXKLineRequest(ctx, &lock) {
		t.Fatal("a canceled minute SDK call should not use a free connection")
	}
	if !lock.TryLock() {
		t.Fatal("canceled call left the lock held")
	}
	lock.Unlock()
}

func TestMinuteSourceBudgetContinuesToNextSource(t *testing.T) {
	rows := []KLineData{{Day: "2026-11-13 09:35"}}
	next := &KLineSourceResult{Data: &rows, Source: "tencent", Adjustment: "none"}
	first := withinKLineBudget(context.Background(), 5*time.Millisecond, func(ctx context.Context) *KLineSourceResult {
		<-ctx.Done()
		return &KLineSourceResult{Data: &rows, Source: "eastmoney"}
	})
	if got := fetchKLineSources([]func() *KLineSourceResult{first, func() *KLineSourceResult { return next }}); got != next {
		t.Fatalf("series after a timed-out source: %+v", got)
	}
}

func TestMinuteSDKTimeoutKeepsItsSlotUntilCallEnds(t *testing.T) {
	slots := make(chan struct{}, 1)
	finish := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	defer close(finish)
	if got := guardedMinuteSDK(ctx, slots, func() *KLineSourceResult {
		<-finish
		return &KLineSourceResult{Source: "tdx-mac"}
	}); got != nil {
		t.Fatal("late SDK result escaped its request")
	}
	if len(slots) != 1 {
		t.Fatal("a pending SDK call lost its slot before actually finishing")
	}
	if got := guardedMinuteSDK(context.Background(), slots, func() *KLineSourceResult {
		return &KLineSourceResult{Source: "unexpected extra SDK call"}
	}); got != nil {
		t.Fatalf("started another SDK call without a free slot: %+v", got)
	}
}

func TestVolumeRatioOnlyUsesFiveCompletedDailyBars(t *testing.T) {
	rows := func(last string) []KLineData {
		out := make([]KLineData, 6)
		for i := range out {
			out[i] = KLineData{Day: "2026-11-06", Volume: "100"}
		}
		out[5].Day = last
		return out
	}
	completed := rows("2026-11-12")
	fillVolumeRatio(&completed, "101", time.Date(2026, 11, 13, 10, 0, 0, 0, TradingLocation))
	if completed[5].VolumeRatio != "1.00" {
		t.Fatalf("completed daily ratio=%q", completed[5].VolumeRatio)
	}
	intraday := rows("2026-11-13")
	fillVolumeRatio(&intraday, "101", time.Date(2026, 11, 13, 10, 0, 0, 0, TradingLocation))
	if intraday[5].VolumeRatio != "" {
		t.Fatalf("unfinished daily bar must not get a full-day ratio: %q", intraday[5].VolumeRatio)
	}
	minutes := rows("2026-11-13 10:00")
	fillVolumeRatio(&minutes, "5", time.Date(2026, 11, 13, 15, 0, 0, 0, TradingLocation))
	if minutes[5].VolumeRatio != "" {
		t.Fatalf("minute bars must not use five-bar ratio: %q", minutes[5].VolumeRatio)
	}
}
