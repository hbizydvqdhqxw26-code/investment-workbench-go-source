package data

import (
	"context"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"go-stock/backend/db"
)

func TestBoardFundCollectorDoesNotRefetchObservation(t *testing.T) {
	setupFundFlowTables(t)
	const day = "2026-11-17"
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})

	var requests atomic.Int32
	t.Cleanup(egress.UseTransport(marketTestTransport(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		var code string
		switch r.URL.Query().Get("code") {
		case "m:90+t:2":
			code = "BK0001"
		case "m:90+t:3":
			code = "BK1001"
		default:
			return nil, fmt.Errorf("unexpected funds query %s", r.URL)
		}
		raw := fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f12":%q,"f13":90,"f14":"样板","f3":123,"f62":0,"f124":%q}]}}`, code, day+" 10:30:00")
		return &http.Response{
			StatusCode: http.StatusOK, Request: r,
			Header: http.Header{"Content-Type": {"application/json"}},
			Body:   io.NopCloser(strings.NewReader(raw)),
		}, nil
	})))

	resolver := board.New(clock, resolve.NewMemStore(), market.SourceJSONGet)
	for _, tc := range []struct {
		kind string
		code string
	}{
		{FundFlowBoardIndustry, "BK0001"},
		{FundFlowBoardConcept, "BK1001"},
	} {
		if codes := boardFundCodes(resolver.Funds, tc.kind); len(codes) != 1 || codes[0]["code"] != tc.code || codes[0]["name"] != "样板" {
			t.Fatalf("directory %s: %v", tc.code, codes)
		}
		for index := range 2 {
			if _, err := collectBoardFunds(resolver.Funds, tc.kind); err != nil {
				t.Fatalf("collect %s %d: %v", tc.code, index, err)
			}
		}
	}

	var industries []models.BKFundFlow
	var concepts []models.ConceptFundFlow
	if err := db.Dao.Find(&industries).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Dao.Find(&concepts).Error; err != nil {
		t.Fatal(err)
	}
	if len(industries) != 1 || industries[0].Code != "BK0001" || industries[0].NetInflow != 0 ||
		len(concepts) != 1 || concepts[0].Code != "BK1001" || concepts[0].NetInflow != 0 || requests.Load() != 2 {
		t.Fatalf("industries=%+v concepts=%+v requests=%d, want one observation and one true zero row for each board kind", industries, concepts, requests.Load())
	}
}

func TestBoardFundLegacyCollectionKeepsObservedTimeAndMissingValues(t *testing.T) {
	setupFundFlowTables(t)
	const day = "2026-11-17"
	const preClose = day + " 14:59:55"
	const fetch = day + " 15:00:05"
	addBKSnap(t, "BK0001", 800, preClose)

	zero, old := float64(0), float64(800)
	env := resolve.Envelope[board.FundSnapshot]{
		Key:       resolve.Key{Date: day},
		Status:    contract.StatusPartial,
		FetchedAt: fetch,
		Value: board.FundSnapshot{Total: 6, Rows: []board.FundRow{
			{Code: "BK0001", Name: "当前", MainNet: &zero, AsOf: day + " 15:00:00"},
			{Code: "BK0002", Name: "源未收盘", MainNet: &old, AsOf: preClose},
			{Code: "BK0003", Name: "主力净额缺失"},
			{Code: "BK0004", Name: "旧交易日", MainNet: &old, AsOf: "2026-11-16 15:00:00"},
			{Code: "BK0005", Name: "行情时点未知", MainNet: &old},
			{Code: "BK0006", Name: "仅有行情日期", MainNet: &old, AsOf: day},
		}},
	}
	n, err := saveBoardFundObservation(FundFlowBoardIndustry, env)
	if n != 1 || err == nil {
		t.Fatalf("save partial observation: n=%d err=%v", n, err)
	}
	if n, _ := saveBoardFundObservation(FundFlowBoardIndustry, env); n != 0 {
		t.Fatalf("duplicated observation wrote %d rows", n)
	}

	stale := env
	stale.Status = contract.StatusStale
	stale.FetchedAt = day + " 15:00:50"
	if n, err := saveBoardFundObservation(FundFlowBoardIndustry, stale); n != 0 || err == nil {
		t.Fatalf("save stale observation: n=%d err=%v", n, err)
	}

	var rows []models.BKFundFlow
	if err := db.Dao.Where("snap_time >= ?", fetch).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Code != "BK0001" || rows[0].NetInflow != 0 || rows[0].SnapTime != fetch {
		t.Fatalf("saved rows=%+v, want exact fetch time with only the real zero", rows)
	}
	points, err := NewBKFundFlowApi().GetBKFundFlowListByDate("BK0001", day)
	if err != nil || len(points) != 2 || points[0].NetInflow != 800 || points[1].NetInflow != 0 {
		t.Fatalf("history points=%+v err=%v", points, err)
	}
	if n, err := RollupFundFlowDaily(FundFlowBoardIndustry); n != 1 || err != nil {
		t.Fatalf("rollup n=%d err=%v", n, err)
	}
	if got, ok := dailyRow(t, FundFlowBoardIndustry, "BK0001", day); !ok || !got.Complete || got.LastSnapTime != fetch || got.NetInflow != 0 {
		t.Fatalf("rollup row=%+v ok=%v", got, ok)
	}
}

func TestBoardFundCollector60sCadenceWaitsForFreshAndDedupsSameFrame(t *testing.T) {
	setupFundFlowTables(t)
	const day = "2026-11-17"
	clock := testkit.At(day + " 10:30")
	rClock := testkit.ResolveClock(clock, testkit.Calendar{})

	var calls atomic.Int32
	values := []int64{100, 250, 400}
	get := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		idx := int(calls.Add(1)) - 1
		v := values[min(idx, len(values)-1)]
		asOf := clock.Now().Format(time.DateTime)
		return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f12":"BK0001","f13":90,"f14":"电子","f3":150,"f62":%d,"f124":%q}]}}`, v, asOf)), nil
	}
	ds := board.New(rClock, resolve.NewMemStore(), get)

	// 第 1 分钟：首采入库。
	if n, err := collectBoardFunds(ds.Funds, FundFlowBoardIndustry); err != nil || n != 1 {
		t.Fatalf("tick1: n=%d err=%v", n, err)
	}
	// 10 秒后（未过 20s TTL）：复用缓存、正常去重，不重复回源。
	clock.Advance(10 * time.Second)
	if n, err := collectBoardFunds(ds.Funds, FundFlowBoardIndustry); err != nil || n != 0 || calls.Load() != 1 {
		t.Fatalf("same-frame dedup: n=%d err=%v calls=%d", n, err, calls.Load())
	}
	// 第 2 分钟（已过 20s TTL）：必须等共享刷新拿到新帧，不能因 SWR 拿到旧帧跳过写入。
	clock.Advance(50 * time.Second)
	if n, err := collectBoardFunds(ds.Funds, FundFlowBoardIndustry); err != nil || n != 1 || calls.Load() != 2 {
		t.Fatalf("tick2: n=%d err=%v calls=%d", n, err, calls.Load())
	}
	// 第 3 分钟：继续落新帧。
	clock.Advance(60 * time.Second)
	if n, err := collectBoardFunds(ds.Funds, FundFlowBoardIndustry); err != nil || n != 1 || calls.Load() != 3 {
		t.Fatalf("tick3: n=%d err=%v calls=%d", n, err, calls.Load())
	}

	var snaps []models.BKFundFlow
	if err := db.Dao.Order("snap_time ASC").Find(&snaps).Error; err != nil {
		t.Fatal(err)
	}
	wantTimes := []string{day + " 10:30:00", day + " 10:31:00", day + " 10:32:00"}
	if len(snaps) != 3 {
		t.Fatalf("saved %d snaps (%+v), want 3", len(snaps), snaps)
	}
	for i := range 3 {
		if snaps[i].SnapTime != wantTimes[i] || snaps[i].NetInflow != values[i] {
			t.Fatalf("snap[%d]=%+v, want time=%s val=%d", i, snaps[i], wantTimes[i], values[i])
		}
	}
}

func TestFundFlowCloseRollupCollectsBothKindsAndIsolatesFailures(t *testing.T) {
	setupFundFlowTables(t)
	const day = "2026-11-17"
	addBKSnap(t, "BK0001", 111, day+" 14:58:44")
	addBKSnap(t, "BK0002", 222, day+" 14:58:44")
	if err := db.Dao.Create(&models.ConceptFundFlow{
		Code: "BK1001", Name: "算力", NetInflow: -50, SnapTime: day + " 14:58:44",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 验证收盘补跑门控：盘中与非交易日不补跑，交易日 15:00 后补跑。
	if ShouldCatchUpFundFlowDaily(testkit.ResolveClock(testkit.At(day+" 14:58"), testkit.Calendar{})) {
		t.Fatal("intraday 14:58 should not trigger close catch-up")
	}
	if ShouldCatchUpFundFlowDaily(testkit.ResolveClock(testkit.At("2026-11-21 15:10"), testkit.Calendar{})) {
		t.Fatal("weekend should not trigger close catch-up")
	}
	closeClock := testkit.ResolveClock(testkit.At(day+" 15:10"), testkit.Calendar{})
	if !ShouldCatchUpFundFlowDaily(closeClock) {
		t.Fatal("post-close 15:10 should trigger close catch-up")
	}

	// 场景 1：行业仅 BK0001 带收盘时点、BK0002 停在盘前时点；概念完整收盘。
	get := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "m%3A90%2Bt%3A2") || strings.Contains(endpoint, "m:90+t:2") {
			return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":2,"diff":[
				{"f12":"BK0001","f13":90,"f14":"电子","f3":120,"f62":900,"f124":%q},
				{"f12":"BK0002","f13":90,"f14":"未收盘","f3":10,"f62":333,"f124":%q}
			]}}`, day+" 15:00:05", day+" 14:59:50")), nil
		}
		return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[
			{"f12":"BK1001","f13":90,"f14":"算力","f3":-80,"f62":-300,"f124":%q}
		]}}`, day+" 15:00:05")), nil
	}
	ds := board.New(closeClock, resolve.NewMemStore(), get)
	var warns []string
	clog := &boardFundCollectLogger{
		states: map[string]*boardFundCollectState{},
		warnf:  func(f string, args ...any) { warns = append(warns, fmt.Sprintf(f, args...)) },
		infof:  func(string, ...any) {},
	}
	collectAndRollupFundFlowDaily(closeClock, ds.Funds, clog)

	// BK0001 应保留实际采集时刻 15:10:00 且 complete=true；BK0002 保持 14:58:44 且 complete=false。
	if got, ok := dailyRow(t, FundFlowBoardIndustry, "BK0001", day); !ok || !got.Complete || got.NetInflow != 900 || got.LastSnapTime != day+" 15:10:00" {
		t.Fatalf("BK0001 daily = %+v ok=%v", got, ok)
	}
	if got, ok := dailyRow(t, FundFlowBoardIndustry, "BK0002", day); !ok || got.Complete || got.NetInflow != 222 || got.LastSnapTime != day+" 14:58:44" {
		t.Fatalf("BK0002 daily = %+v ok=%v", got, ok)
	}
	if got, ok := dailyRow(t, FundFlowBoardConcept, "BK1001", day); !ok || !got.Complete || got.NetInflow != -300 || got.LastSnapTime != day+" 15:10:00" {
		t.Fatalf("BK1001 daily = %+v ok=%v", got, ok)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "status=") || !strings.Contains(warns[0], "saved=1") {
		t.Fatalf("expected 1 partial diagnostic warn for industry, got %v", warns)
	}

	// 场景 1.5：工作日法定休市日，15:10 定时补采与启动补跑必须跳过且零回源。
	holidayCalls := 0
	holidayClock := testkit.ResolveClock(testkit.At(day+" 15:10"), testkit.Calendar{Holidays: map[string]bool{day: true}})
	dsHoliday := board.New(holidayClock, resolve.NewMemStore(), func(context.Context, string, string) ([]byte, error) {
		holidayCalls++
		return nil, errors.New("should not call upstream on legal holiday")
	})
	collectAndRollupFundFlowDaily(holidayClock, dsHoliday.Funds, clog)
	if holidayCalls != 0 {
		t.Fatalf("legal holiday should not fetch upstream, got %d calls", holidayCalls)
	}

	// 场景 2：行业连续失败触发第 3 次熔断时，日志必须带 Status/Issues/Tried，且绝不连带熔断概念。
	setupFundFlowTables(t)
	postRestartClock := testkit.ResolveClock(testkit.At(day+" 15:20"), testkit.Calendar{})
	var conceptCalls atomic.Int32
	getFailIndustry := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "m%3A90%2Bt%3A2") || strings.Contains(endpoint, "m:90+t:2") {
			return nil, errors.New("upstream 502 bad gateway")
		}
		conceptCalls.Add(1)
		return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[
			{"f12":"BK1001","f13":90,"f14":"算力","f3":50,"f62":666,"f124":%q}
		]}}`, day+" 15:00:05")), nil
	}
	ds2 := board.New(postRestartClock, resolve.NewMemStore(), getFailIndustry)
	// 先预置 2 次行业失败，使 15:20 这次成为第 3 次失败并打开行业熔断器。
	resolve.DefaultBreaker.Record("eastmoney-getbkzj:industry", true, postRestartClock.Now())
	resolve.DefaultBreaker.Record("eastmoney-getbkzj:concept", true, postRestartClock.Now())
	t.Cleanup(func() {
		resolve.DefaultBreaker.Record("eastmoney-getbkzj:industry", true, postRestartClock.Now())
		resolve.DefaultBreaker.Record("eastmoney-getbkzj:concept", true, postRestartClock.Now())
	})
	resolve.DefaultBreaker.Record("eastmoney-getbkzj:industry", false, postRestartClock.Now())
	resolve.DefaultBreaker.Record("eastmoney-getbkzj:industry", false, postRestartClock.Now())

	warns = nil
	clog2 := &boardFundCollectLogger{
		states: map[string]*boardFundCollectState{},
		warnf:  func(f string, args ...any) { warns = append(warns, fmt.Sprintf(f, args...)) },
		infof:  func(string, ...any) {},
	}
	collectAndRollupFundFlowDaily(postRestartClock, ds2.Funds, clog2)
	if len(warns) != 1 || !strings.Contains(warns[0], "status=unavailable") || !strings.Contains(warns[0], "issues=[") || !strings.Contains(warns[0], "tried=[eastmoney-getbkzj:industry:error") {
		t.Fatalf("expected diagnostic warn with status/issues/tried, got %v", warns)
	}
	if resolve.DefaultBreaker.Allow("eastmoney-getbkzj:industry", postRestartClock.Now()) {
		t.Fatal("expected industry breaker to open on 3rd failure")
	}
	if conceptCalls.Load() != 1 {
		t.Fatalf("concept should still call upstream despite industry breaker open, calls=%d", conceptCalls.Load())
	}
	if got, ok := dailyRow(t, FundFlowBoardConcept, "BK1001", day); !ok || !got.Complete || got.NetInflow != 666 || got.LastSnapTime != day+" 15:20:00" {
		t.Fatalf("concept should still complete when industry trips breaker: %+v ok=%v", got, ok)
	}
}

func TestBoardFundCollectLoggerThrottlesAndLogsRecovery(t *testing.T) {
	setupFundFlowTables(t)
	var warns, infos []string
	clog := &boardFundCollectLogger{
		states: map[string]*boardFundCollectState{},
		warnf:  func(f string, args ...any) { warns = append(warns, fmt.Sprintf(f, args...)) },
		infof:  func(f string, args ...any) { infos = append(infos, fmt.Sprintf(f, args...)) },
	}
	// 正常去重不告警。
	clog.record(FundFlowBoardIndustry, 0, nil)
	if len(warns) != 0 || len(infos) != 0 {
		t.Fatalf("normal dedup logged: warns=%v infos=%v", warns, infos)
	}
	// 场景：来源报 total=2 但只返回 1 条（StatusPartial 且返回行全可写），仍须判部分缺失；
	// 且连续 5 轮 fetched_at 变化时，节流签名不含时间戳，仅第 1 次与第 5 次告警。
	val := float64(120)
	for i := range 5 {
		ts := fmt.Sprintf("2026-11-17 10:3%d:00", i)
		env := resolve.Envelope[board.FundSnapshot]{
			Key:       resolve.Key{Date: "2026-11-17"},
			Status:    contract.StatusPartial,
			FetchedAt: ts,
			Issues:    []contract.Issue{{Code: "funds_incomplete", Severity: contract.SeverityWarn}},
			Tried:     []resolve.Attempt{{Provider: "eastmoney-getbkzj:industry", Outcome: "partial"}},
			Value: board.FundSnapshot{
				Total: 2,
				Rows:  []board.FundRow{{Code: "BK0001", Name: "电子", MainNet: &val, AsOf: ts}},
			},
		}
		saved, err := saveBoardFundObservation(FundFlowBoardIndustry, env)
		if saved != 1 || err == nil {
			t.Fatalf("round %d: partial total=2/rows=1 should save 1 and return partial error, got saved=%d err=%v", i, saved, err)
		}
		clog.record(FundFlowBoardIndustry, saved, err)
	}
	if len(warns) != 2 {
		t.Fatalf("expected 2 throttled warns (1st & 5th) despite changing fetched_at, got %d: %v", len(warns), warns)
	}
	// 错误变化立刻告警。
	clog.record(FundFlowBoardIndustry, 0, errors.New("status=stale tried=[a:error]"))
	if len(warns) != 3 {
		t.Fatalf("expected immediate warn on error signature change, got %d", len(warns))
	}
	// 恢复后记一次 info，再连续正常不重复记。
	clog.record(FundFlowBoardIndustry, 496, nil)
	clog.record(FundFlowBoardIndustry, 0, nil)
	if len(infos) != 1 || !strings.Contains(infos[0], "已恢复") {
		t.Fatalf("expected 1 recovery info, got %v", infos)
	}
}
