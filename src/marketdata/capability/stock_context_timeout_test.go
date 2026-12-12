package capability

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// freezeTradingDay 把生产时钟冻结在一个固定交易日的收盘后，返回该日。
// 这组用例用 SystemClock 的「今天」拼报价与行情日期，测试日历把周末当休市：
// 不冻结时周六周日跑，实时异动不会发起，用例只在工作日能过。
func freezeTradingDay(t *testing.T) string {
	t.Helper()
	t.Cleanup(resolve.FreezeSystemNow(time.Date(2026, 12, 4, 15, 30, 0, 0, market.TradingLocation)))
	return resolve.SystemClock().Today()
}

func TestStockContextStartsLiveBeforePoolAndAnchorsBeforeSlowPeers(t *testing.T) {
	day := freezeTradingDay(t)
	oldPool, oldLHB, oldAnchors, oldBars := poolSnapshotFn, lhbLiveRank, sectorAnchorsFn, forwardDailyBars
	oldCalendar := market.TradingDayLookup
	t.Cleanup(func() {
		poolSnapshotFn, lhbLiveRank, sectorAnchorsFn, forwardDailyBars = oldPool, oldLHB, oldAnchors, oldBars
		market.TradingDayLookup = oldCalendar
		market.ClearCalendarFailure()
	})
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	transport := market.MarketSourceClient().GetClient().Transport
	t.Cleanup(func() { market.MarketSourceClient().SetTransport(transport) })
	parts := make([]string, 80)
	parts[1], parts[2], parts[3], parts[4], parts[5], parts[6] = "sample", "002197", "11", "10", "10", "100"
	parts[30], parts[33], parts[34], parts[37], parts[78] = strings.ReplaceAll(day, "-", "")+"150000", "11", "10", "11", "CNY"
	market.MarketSourceClient().SetTransport(fundamentalTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`v_sz002197="` + strings.Join(parts, "~") + `";`))}, nil
	}))
	poolStarted, lhbStarted, pathStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
	liveStarted, anchorsStarted := make(chan struct{}), make(chan struct{})
	poolRelease, peersRelease := make(chan struct{}), make(chan struct{})
	var poolOnce, peersOnce sync.Once
	releasePool := func() { poolOnce.Do(func() { close(poolRelease) }) }
	releasePeers := func() { peersOnce.Do(func() { close(peersRelease) }) }
	poolSnapshotFn = func(context.Context, string) market.PoolSnapshot {
		close(poolStarted)
		<-poolRelease
		return market.PoolSnapshot{Date: day, Status: contract.StatusOK, ZT: []market.PoolStock{{Code: "sz002197", Industry: "银行"}},
			ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{}}
	}
	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) {
		close(lhbStarted)
		<-peersRelease
		return []models.LongTigerRankData{}, nil
	}
	forwardDailyBars = func(context.Context, string, string, int) resolve.Envelope[kline.Series] {
		close(pathStarted)
		<-peersRelease
		return qfqFixture(day)
	}
	sectorAnchorsFn = func(_ context.Context, _ string, names ...string) ([]DesktopSectorAnchor, error) {
		if !strings.Contains(strings.Join(names, ","), "银行") {
			t.Error("pool name lost")
		}
		close(anchorsStarted)
		return []DesktopSectorAnchor{{Code: "bank", Name: "银行", Time: day + " 10:00:00"}}, nil
	}
	clock := testkit.ResolveClock(testkit.At(day+" 15:00"), testkit.Calendar{})
	t.Cleanup(anomaly.Use(anomaly.NewResolver(clock, func(context.Context, string, string) ([]byte, error) {
		close(liveStarted)
		return []byte(`{"data":{"allstock":[]}}`), nil
	})))
	db := eventDB(t, false)
	result := make(chan Packet, 1)
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go func() {
		defer close(done)
		result <- (AnomalySource{HistoryDB: db}).StockQuote(ctx, StockQuoteInput{Code: "sz002197", View: "context"})
	}()
	t.Cleanup(func() { releasePool(); releasePeers(); <-done })
	await := func(ch <-chan struct{}, label string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("%s did not overlap blocked peers", label)
		}
	}
	await(poolStarted, "pool")
	await(lhbStarted, "lhb")
	await(pathStarted, "path")
	await(liveStarted, "live anomalies")
	releasePool()
	await(anchorsStarted, "anchors")
	releasePeers()
	p := <-result
	if p.Data == nil {
		t.Fatalf("context lost: %+v", p)
	}
	state := p.Data.CurrentState.(map[string]any)
	for _, key := range []string{"pool", "lhb", "path", "anomalies"} {
		if state[key] == nil {
			t.Errorf("lost %s", key)
		}
	}
}

func TestStockContextSlowSourceRetainsCompletedFacts(t *testing.T) {
	for _, scenario := range []string{"lhb", "anchors", "live", "pool", "path", "enrichment", "lhb-default"} {
		t.Run(scenario, func(t *testing.T) {
			slow := strings.TrimSuffix(scenario, "-default")
			// 慢来源阻塞到测试放行，不靠睡眠时长判定。预算只决定其他假来源有多久完成：并行负载下没来得及走到慢来源、
			// 或快事实被截止时间切掉，都说明这次没测到场景本身，加倍预算重跑；占住整个上下文、藏起 partial 直接判失败。
			budget := time.Second
			if scenario == "lhb-default" {
				budget = market.DefaultJSONAttemptTimeout
			}
			for attempt := 1; ; attempt++ {
				reason := stockContextSlowSourceAttempt(t, scenario, slow, budget)
				if reason == "" {
					return
				}
				if attempt == 3 {
					t.Fatalf("%s (budget %s)", reason, budget)
				}
				t.Logf("attempt %d inconclusive under load: %s; retrying", attempt, reason)
				if scenario != "lhb-default" {
					budget *= 2
				}
			}
		})
	}
}

// stockContextSlowSourceAttempt 跑一次场景；返回非空说明这次没测到（负载下的时序），由调用方加预算重跑。
func stockContextSlowSourceAttempt(t *testing.T, scenario, slow string, budget time.Duration) string {
	t.Helper()
	day := freezeTradingDay(t)
	oldPool, oldLHB, oldAnchors, oldBars := poolSnapshotFn, lhbLiveRank, sectorAnchorsFn, forwardDailyBars
	oldCalendar := market.TradingDayLookup
	t.Cleanup(func() {
		poolSnapshotFn, lhbLiveRank, sectorAnchorsFn, forwardDailyBars = oldPool, oldLHB, oldAnchors, oldBars
		market.TradingDayLookup = oldCalendar
		market.ClearCalendarFailure()
	})
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	t.Cleanup(market.ConfigureStockIndustryLookup(func() map[string]string { return map[string]string{"sz002197": "银行"} }))
	transport := market.MarketSourceClient().GetClient().Transport
	t.Cleanup(func() { market.MarketSourceClient().SetTransport(transport) })
	parts := make([]string, 80)
	parts[1], parts[2], parts[3], parts[4], parts[5], parts[6] = "sample", "002197", "11", "10", "10", "100"
	parts[30], parts[33], parts[34], parts[37], parts[78] = strings.ReplaceAll(day, "-", "")+"150000", "11", "10", "11", "CNY"
	market.MarketSourceClient().SetTransport(fundamentalTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`v_sz002197="` + strings.Join(parts, "~") + `";`))}, nil
	}))
	release, started, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var startOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	pause := func() { startOnce.Do(func() { close(started) }); <-release; close(finished) }
	poolSnapshotFn = func(context.Context, string) market.PoolSnapshot {
		if slow == "pool" {
			pause()
		}
		return market.PoolSnapshot{Date: day, Status: contract.StatusOK, ZT: []market.PoolStock{{Code: "sz002197", Industry: "银行"}},
			ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{}}
	}
	lhbLiveRank = func(context.Context, string) ([]models.LongTigerRankData, error) {
		if slow == "lhb" {
			pause()
		}
		return []models.LongTigerRankData{}, nil
	}
	sectorAnchorsFn = func(context.Context, string, ...string) ([]DesktopSectorAnchor, error) {
		if slow == "anchors" {
			pause()
		}
		if slow == "enrichment" {
			return []DesktopSectorAnchor{{Code: "bank", Name: "银行", Time: day + " 10:00:00", ArticleID: 123}}, nil
		}
		return []DesktopSectorAnchor{{Code: "bank", Name: "银行", Time: day + " 10:00:00"}}, nil
	}
	forwardDailyBars = func(context.Context, string, string, int) resolve.Envelope[kline.Series] {
		if slow == "path" {
			pause()
		}
		return qfqFixture(day)
	}
	if slow == "enrichment" {
		t.Cleanup(market.UseSourceGetter(func(ctx context.Context, _, _ string) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}))
		startOnce.Do(func() { close(started) })
		close(finished)
	}
	clock := testkit.ResolveClock(testkit.At(day+" 15:00"), testkit.Calendar{})
	t.Cleanup(anomaly.Use(anomaly.NewResolver(clock, func(context.Context, string, string) ([]byte, error) {
		if slow == "live" {
			pause()
		}
		return []byte(`{"data":{"allstock":[]}}`), nil
	})))
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	if scenario == "lhb-default" {
		cancel()
		ctx, cancel = context.WithCancel(t.Context())
	}
	defer cancel()
	source := AnomalySource{HistoryDB: eventDB(t, false)}
	done := make(chan Packet, 1)
	start := time.Now()
	go func() { done <- source.StockQuote(ctx, StockQuoteInput{Code: "sz002197", View: "context"}) }()
	// 慢来源在放行前不会结束：StockQuote 能返回，就说明它没有等慢来源；等不回来才判为占住了整个上下文。
	var p Packet
	select {
	case p = <-done:
	case <-time.After(budget + 10*time.Second):
		unblock()
		t.Fatalf("slow source %s held the whole context", slow)
	}
	elapsed := time.Since(start)
	unblock()
	// Let legacy hooks finish before restoring package-global test wiring.
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		return "slow source " + slow + " was never reached before the deadline"
	}
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("slow source never finished after release")
	}
	t.Logf("source=%s budget=%s elapsed=%s status=%s", slow, budget, elapsed, p.Status)
	if p.Status != contract.StatusPartial || p.Data == nil {
		t.Fatalf("slow source hid partial: packet=%+v", p)
	}
	if !strings.Contains(fmt.Sprint(p.Data.Gaps), "超时") && !strings.Contains(fmt.Sprint(p.Data.Gaps), "deadline") {
		t.Fatalf("timeout absent from gaps: %v", p.Data.Gaps)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}
	state := p.Data.CurrentState.(map[string]any)
	for _, key := range []string{"quote", "pool", "path"} {
		if key != slow && state[key] == nil {
			return fmt.Sprintf("completed %s lost: %+v", key, state)
		}
	}
	if slow != "lhb" && state["lhb"] == nil {
		return "completed LHB lost"
	}
	if slow == "live" || slow == "enrichment" {
		a := state["anomalies"].(map[string]any)
		if len(a["sector_anchors"].([]DesktopSectorAnchor)) != 1 {
			return "completed anchor lost"
		}
	}
	return ""
}

func qfqFixture(day string) resolve.Envelope[kline.Series] {
	return resolve.Envelope[kline.Series]{Status: contract.StatusOK, Provider: "fixture", Value: kline.Series{Adjustment: "qfq",
		Bars: []kline.Bar{{Day: day, Close: "11", High: "11", Low: "10", Amount: "110000"}}}}
}
