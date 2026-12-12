package capability

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestThemeSeriesConcurrentWindowPreservesDatesAndGaps(t *testing.T) {
	oldPool, oldCalendar := poolSnapshotFn, market.TradingDayLookup
	t.Cleanup(func() { poolSnapshotFn, market.TradingDayLookup = oldPool, oldCalendar; market.ClearCalendarFailure() })
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	started := make(chan string, 6)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	var active, peak atomic.Int32
	poolSnapshotFn = func(_ context.Context, day string) market.PoolSnapshot {
		if day != "2026-11-26" {
			n := active.Add(1)
			defer active.Add(-1)
			for p := peak.Load(); n > p; p = peak.Load() {
				if peak.CompareAndSwap(p, n) {
					break
				}
			}
			started <- day
			<-release
		}
		if day == "2026-11-21" {
			return market.PoolSnapshot{Date: day, Status: contract.StatusUnavailable}
		}
		snap := market.PoolSnapshot{Date: day, Status: contract.StatusOK, ZT: []market.PoolStock{}, ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{}}
		if day == "2026-11-23" {
			snap.Status = contract.StatusPartial
		}
		return snap
	}
	result := make(chan Packet, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- PoolSnapshot(t.Context(), PoolInput{Date: "2026-11-26", View: "theme_series", Days: 7})
	}()
	t.Cleanup(func() { unblock(); <-done })
	for range 4 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("historical days did not overlap")
		}
	}
	unblock()
	p := <-result
	if peak.Load() != 4 {
		t.Fatalf("peak concurrency=%d, want 4", peak.Load())
	}
	if p.Data == nil {
		t.Fatalf("missing series: %+v", p)
	}
	state := p.Data.CurrentState.(map[string]any)
	if !reflect.DeepEqual(state["dates"], []string{"2026-11-20", "2026-11-22", "2026-11-23", "2026-11-24", "2026-11-25", "2026-11-26"}) ||
		!reflect.DeepEqual(p.Data.Gaps, []string{"2026-11-21 涨停池不可用", "2026-11-23 四池覆盖不完整"}) || p.Status != contract.StatusPartial {
		t.Fatalf("unstable chronology: dates=%v gaps=%v status=%s", state["dates"], p.Data.Gaps, p.Status)
	}
}

func TestBoardResonanceSourcesOverlapAndKeepGapOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(52 * time.Hour) // Monday after the Shanghai opening (synctest starts on Saturday)
		day := resolve.SystemClock().Today()
		oldHook, oldCalendar := sectorAnchorsFn, market.TradingDayLookup
		t.Cleanup(func() {
			sectorAnchorsFn, market.TradingDayLookup = oldHook, oldCalendar
			market.ClearCalendarFailure()
		})
		market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
		live, anchors := make(chan struct{}), make(chan struct{})
		sectorAnchorsFn = func(ctx context.Context, _ string, _ ...string) ([]DesktopSectorAnchor, error) {
			close(anchors)
			select {
			case <-live:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		clock := testkit.ResolveClock(testkit.At(day+" 15:00"), testkit.Calendar{})
		t.Cleanup(anomaly.Use(anomaly.NewResolver(clock, func(ctx context.Context, _, _ string) ([]byte, error) {
			close(live)
			select {
			case <-anchors:
				return []byte(`{"data":{"tc":1,"allstock":[{"tm":100000,"c":"000001","m":0,"n":"sample","t":4,"i":"0.1,11,100"}]}}`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})))
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		p := (AnomalySource{}).Read(ctx, AnomalyInput{Date: day, View: "board_resonance"})
		if ctx.Err() != nil || p.Data == nil {
			t.Fatalf("sources serialized: %+v, %v", p, ctx.Err())
		}
		if !reflect.DeepEqual(p.Data.Gaps, []string{"最近 200 条个股异动中没有符合共振条件的行业", "没有可确认日期的同日财联社板块锚点"}) {
			t.Fatalf("gap order changed: %v", p.Data.Gaps)
		}
	})
}

func TestStockFundamentalsCompanyAndFinanceOverlap(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	client := &http.Client{Transport: fundamentalTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "datacenter.eastmoney.com":
			report := r.URL.Query().Get("reportName")
			started <- report
			<-release
			row := map[string]any{"SECUCODE": "601188.SH"}
			if report == "RPT_F10_ORG_BASICINFO" {
				row["ORG_NAME"] = "company"
			} else {
				row["REPORT_DATE"], row["PARENT_NETPROFIT"] = "2026-09-30", 123.0
			}
			return fundamentalJSON(map[string]any{"success": true, "result": map[string]any{"count": 1, "data": []map[string]any{row}}})
		case "www.cninfo.com.cn":
			if r.Method == http.MethodGet {
				return fundamentalJSON(map[string]any{"stockList": []map[string]string{{"code": "601188", "orgId": "fixture"}}})
			}
			return fundamentalJSON(map[string]any{"totalAnnouncement": 0, "announcements": []any{}})
		case "np-anotice-stock.eastmoney.com":
			return fundamentalJSON(map[string]any{"success": 1, "data": map[string]any{"page_index": 1, "total_hits": 0, "list": []any{}}})
		case "reportapi.eastmoney.com":
			return fundamentalJSON(map[string]any{"pageNo": 1, "hits": 0, "data": []any{}})
		default:
			return nil, fmt.Errorf("unexpected source %s", r.URL.Host)
		}
	})}
	result := make(chan Packet, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		p, err := stockFundamentals(t.Context(), client, time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC), StockFundamentalsInput{Code: "sh601188"})
		if err != nil {
			t.Error(err)
		}
		result <- p
	}()
	t.Cleanup(func() { unblock(); <-done })
	var reports []string
	for range 2 {
		select {
		case report := <-started:
			reports = append(reports, report)
		case <-time.After(time.Second):
			t.Fatal("F10 reads did not overlap")
		}
	}
	if !strings.Contains(strings.Join(reports, ","), "RPT_F10_ORG_BASICINFO") || !strings.Contains(strings.Join(reports, ","), "RPT_PCF10_FINANCEMAINFINADATA") {
		t.Fatalf("wrong reports: %v", reports)
	}
	unblock()
	p := <-result
	if p.Data == nil {
		t.Fatalf("missing fundamentals: %+v", p)
	}
	state := p.Data.CurrentState.(fundamentalState)
	if state.Company == nil || state.Company.CompanyName != "company" || state.Financial == nil || state.Financial.ParentProfit == nil || *state.Financial.ParentProfit != 123 {
		t.Fatalf("values changed: %+v", state)
	}
}
