package capability

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/constituents"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/events"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/hotrank"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/margin"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/northbound"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/valuation"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

// Original serial loader at 2428918e; comparisons run entirely on local records.
func legacyP5LoadScreenerScanData(ctx context.Context, day, sessionDay string, needs map[string]bool) screenerScanData {
	var data screenerScanData
	if day == "" {
		return data
	}
	local := resolve.WithOffline(ctx)
	if needs[screener.DatasetLHB] {
		var found bool
		data.lhb, found = lhb.SettledOn(local, day)
		if !found && !resolve.Offline(ctx) {
			if snap, env := lhb.Daily(ctx, day); usableScreenerStatus(env.Status) && snap.Date == day {
				data.lhb, found = snap, true
			}
		}
		if data.lhb.Date == day && (found || len(data.lhb.Rows) > 0) {
			data.providers = append(data.providers, data.lhb.Provider)
			data.lhbRows = screenerRowsByCode(data.lhb.Rows, func(r lhb.Row) string {
				if r.TradeDate != "" && snapshotTradeDateOf(r.TradeDate) != day {
					return ""
				}
				return r.Code
			})
		} else {
			data.lhb = lhb.DailySnapshot{}
		}
	}
	if needs[screener.DatasetMoneyFlowSina] {
		snap, found := moneyflow.SettledOn(local, day)
		if !found && !resolve.Offline(ctx) && day == sessionDay {
			if live, env := moneyflow.AsOf(ctx, day); usableScreenerStatus(env.Status) && live.Date == day {
				snap, found = live, true
			}
		}
		if snap.Date == day && (found || len(snap.Rows) > 0) {
			data.providers = append(data.providers, snap.Provider)
			data.flows = screenerRowsByCode(snap.Rows, func(r moneyflow.Row) string { return r.Code })
		}
	}
	if needs[screener.DatasetPools] {
		if resolve.Offline(ctx) {
			snap, _ := pools.SettledOn(local, day)
			data.loadPools(snap, day)
		} else {
			data.loadPools(pools.Snapshot(ctx, day), day)
		}
	}
	if needs[screener.DatasetConcepts] {
		snap, ok := concepts.LatestStored(local, day)
		complete := ok && snap.Complete
		if !resolve.Offline(ctx) {
			if live, env := concepts.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.AsOf <= day {
				snap, ok = live, true
				complete = env.Status == contract.StatusOK && live.Complete
			}
		}
		if ok && len(snap.Rows) > 0 && snap.AsOf <= day {
			data.conceptsLoaded = true
			data.conceptsComplete = complete
			data.providers = append(data.providers, snap.Provider)
			data.concepts = make(map[string]string, len(snap.Rows))
			for _, row := range snap.Rows {
				if code, ok := contract.NormalizeCode(row.Code); ok && len(row.Concepts) > 0 {
					data.concepts[code] = strings.Join(row.Concepts, ",")
				}
			}
		}
	}
	if needs[screener.DatasetConstituents] {
		snap, ok := constituents.LatestStored(local, day)
		if !resolve.Offline(ctx) {
			if live, env := constituents.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.AsOf <= day {
				snap, ok = live, true
			}
		}
		if ok && len(snap.Rows) > 0 && snap.AsOf <= day {
			data.constituentsLoaded = true
			data.constituentsCovered = append([]string(nil), snap.CoveredIndexes...)
			data.providers = append(data.providers, snap.Provider)
			data.constituents = make(map[string]string, len(snap.Rows))
			for _, row := range snap.Rows {
				if code, ok := contract.NormalizeCode(row.Code); ok && len(row.Indexes) > 0 {
					data.constituents[code] = strings.Join(row.Indexes, ",")
				}
			}
		}
	}
	if needs[screener.DatasetMargin] {
		if snap, ok := margin.LatestForEval(ctx, day); ok && len(snap.Rows) > 0 {
			data.marginLoaded = true
			data.providers = append(data.providers, snap.Provider)
			data.margin = screenerRowsByCode(snap.Rows, func(r margin.Row) string { return r.Code })
		}
	}
	if needs[screener.DatasetNorthbound] {
		snap, ok := northbound.LatestStored(local, day)
		if !resolve.Offline(ctx) {
			if live, env := northbound.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 &&
				live.AvailableDate != "" && live.AvailableDate <= day {
				snap, ok = live, true
			}
		}
		if ok && len(snap.Rows) > 0 && snap.AvailableDate != "" && snap.AvailableDate <= day {
			data.northboundLoaded = true
			data.northboundSnap = snap
			data.providers = append(data.providers, snap.Provider)
			data.northbound = screenerRowsByCode(snap.Rows, func(r northbound.Row) string { return r.Code })
		}
	}
	if needs[screener.DatasetEventsForecast] {
		if snap, ok := events.ForecastAsOf(ctx, day); ok {
			data.forecastLoaded = true
			data.providers = append(data.providers, snap.Provider)
			data.forecast = screenerRowsByCode(snap.Rows, func(r events.ForecastRow) string {
				if r.NoticeDate != "" && r.NoticeDate > day {
					return ""
				}
				return r.Code
			})
		}
	}
	if needs[screener.DatasetEventsUnlock] {
		if snap, ok := events.UnlockAsOf(ctx, day); ok {
			data.unlockLoaded = true
			data.unlockComplete = snap.Complete
			data.unlockWindowDays = snap.WindowDays
			if data.unlockWindowDays <= 0 {
				data.unlockWindowDays = events.UnlockWindowDays
			}
			data.providers = append(data.providers, snap.Provider)
			data.unlock = make(map[string]int, len(snap.Rows))
			for _, r := range snap.Rows {
				if code, ok := contract.NormalizeCode(r.Code); ok {
					data.unlock[code] = r.UnlockDays
				}
			}
		}
	}
	if needs[screener.DatasetEventsReduce] {
		if snap, ok := events.ReduceAsOf(ctx, day); ok {
			data.reduceLoaded = true
			data.reduceComplete = snap.Complete
			data.providers = append(data.providers, snap.Provider)
			data.reduce = make(map[string]bool, len(snap.Rows))
			for _, r := range snap.Rows {
				if r.LatestNoticeDate != "" && r.LatestNoticeDate > day {
					continue
				}
				if code, ok := contract.NormalizeCode(r.Code); ok {
					data.reduce[code] = true
				}
			}
		}
	}
	if needs[screener.DatasetEventsBuyback] {
		if snap, ok := events.BuybackAsOf(ctx, day); ok {
			data.buybackLoaded = true
			data.buybackComplete = snap.Complete
			data.providers = append(data.providers, snap.Provider)
			data.buyback = make(map[string]bool, len(snap.Rows))
			for _, r := range snap.Rows {
				if code, ok := contract.NormalizeCode(r.Code); ok {
					data.buyback[code] = true
				}
			}
		}
	}
	if needs[screener.DatasetEventsPledge] {
		if snap, ok := events.PledgeAsOf(ctx, day); ok && snap.AvailableDate != "" && snap.AvailableDate <= day {
			data.pledgeLoaded = true
			data.pledgeSnap = snap
			data.providers = append(data.providers, snap.Provider)
			data.pledge = screenerRowsByCode(snap.Rows, func(r events.PledgeRow) string { return r.Code })
		}
	}
	if needs[screener.DatasetEventsSurvey] {
		if snap, ok := events.SurveyAsOf(ctx, day); ok {
			data.surveyLoaded = true
			data.surveyComplete = snap.Complete
			data.providers = append(data.providers, snap.Provider)
			data.survey = make(map[string]int, len(snap.Rows))
			for _, r := range snap.Rows {
				if code, ok := contract.NormalizeCode(r.Code); ok {
					data.survey[code] = r.SurveyCount30D
				}
			}
		}
	}
	if needs[screener.DatasetHotRank] {
		snap, ok := hotrank.SettledOn(local, day)
		if !ok && !resolve.Offline(ctx) {
			if live, env := hotrank.AsOf(ctx, day); usableScreenerStatus(env.Status) && len(live.Rows) > 0 && live.Date == day {
				snap, ok = live, true
			}
		}
		if ok && len(snap.Rows) > 0 && snap.Date == day {
			data.hotrankLoaded = true
			// 严格采用连续名次前缀 1..K，绝不将残缺榜单扩充为 MaxRank=100
			data.hotrankMaxRank = snap.MaxRank
			data.providers = append(data.providers, snap.Provider)
			data.hotrank = make(map[string]int, len(snap.Rows))
			for _, r := range snap.Rows {
				if code, ok := contract.NormalizeCode(r.Code); ok && r.Rank > 0 {
					data.hotrank[code] = r.Rank
				}
			}
		}
	}
	if needs[screener.DatasetValuation] {
		hist := valuation.LoadHistory3Y(ctx, day)
		data.valuationHist = hist
		if len(hist.ByCode) > 0 {
			data.valuationLoaded = true
			data.providers = append(data.providers, valuation.SourceEastmoney)
			if ds, ok := valuation.ForEval(ctx, day); ok {
				data.valuationDay = screenerRowsByCode(ds.Rows, func(r valuation.Row) string { return r.Code })
			}
		}
	}
	return data
}

// This barrier instruments storage access, never replaces resolver/loader logic.
// A serial implementation cannot reach every dataset before release.
type p5BarrierStore struct {
	*resolve.MemStore
	gate    chan struct{}
	entered chan string
	mu      sync.Mutex
	seen    map[string]bool
}

func (s *p5BarrierStore) enter(ctx context.Context, dataset string) {
	if s.gate == nil {
		return
	}
	s.mu.Lock()
	first := !s.seen[dataset]
	s.seen[dataset] = true
	s.mu.Unlock()
	if first {
		s.entered <- dataset
	}
	select {
	case <-s.gate:
	case <-ctx.Done():
	}
}
func (s *p5BarrierStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	s.enter(ctx, key.Dataset)
	return s.MemStore.Get(ctx, key)
}
func (s *p5BarrierStore) Many(ctx context.Context, dataset, subject, params string, dates []string) (map[string]resolve.Record, error) {
	s.enter(ctx, dataset)
	return s.MemStore.Many(ctx, dataset, subject, params, dates)
}

func TestScreenerAuxiliaryConcurrentLocalParity(t *testing.T) {
	const day = "2026-11-20"
	store := &p5BarrierStore{MemStore: resolve.NewMemStore()}
	t.Cleanup(sources.Use(store))
	clk := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	var network atomic.Int64
	get := func(context.Context, string, string) ([]byte, error) {
		network.Add(1)
		return nil, fmt.Errorf("offline test forbids network")
	}
	t.Cleanup(concepts.Use(concepts.NewResolver(clk, get, 0)))
	t.Cleanup(constituents.Use(constituents.NewResolver(clk, get, 0)))
	t.Cleanup(northbound.Use(northbound.NewResolver(clk, get, 0)))
	t.Cleanup(lhb.Use(lhb.NewResolver(clk, get, 0)))
	t.Cleanup(moneyflow.Use(moneyflow.NewResolver(clk, get, 0)))
	t.Cleanup(pools.Use(pools.NewResolver(clk, get, 0)))
	t.Cleanup(margin.Use(margin.NewResolver(clk, get, 0)))
	t.Cleanup(hotrank.Use(hotrank.NewResolver(clk, get, 0)))
	t.Cleanup(valuation.Use(valuation.NewResolver(clk, get, 0)))
	t.Cleanup(events.UseResolvers(events.NewForecastResolver(clk, get, 0), events.NewUnlockResolver(clk, get, 0), events.NewReduceResolver(clk, get, 0), events.NewBuybackResolver(clk, get, 0), events.NewPledgeResolver(clk, get, 0), events.NewSurveyResolver(clk, get, 0)))
	c := concepts.Snapshot{AsOf: day, Complete: true, Provider: "concept-provider", Rows: make([]concepts.Row, 3000)}
	for i := range c.Rows {
		c.Rows[i] = concepts.Row{Code: fmt.Sprintf("sh%06d", 600000+i), Concepts: []string{"sample"}}
	}
	testkit.Put(t, store, resolve.Key{Dataset: concepts.DatasetID, Date: day}, c, c.Provider, concepts.Basis)
	k := constituents.Snapshot{AsOf: day, Provider: "index-provider", CoveredIndexes: []string{"沪深300", "中证500", "中证1000", "科创50", "创业板指"}, Rows: []constituents.Row{{Code: "sh600001", Indexes: []string{"沪深300"}}}}
	testkit.Put(t, store, resolve.Key{Dataset: constituents.DatasetID, Date: day}, k, k.Provider, constituents.Basis)
	n := northbound.Snapshot{AsOf: day, HoldDate: "2026-11-13", AvailableDate: day, Provider: "north-provider", Complete: true, Rows: make([]northbound.Row, 1500)}
	for i := range n.Rows {
		n.Rows[i] = northbound.Row{Code: fmt.Sprintf("sh%06d", 600000+i)}
	}
	testkit.Put(t, store, resolve.Key{Dataset: northbound.DatasetID, Date: day}, n, n.Provider, northbound.Basis)
	localNeeds := map[string]bool{screener.DatasetConcepts: true, screener.DatasetConstituents: true, screener.DatasetNorthbound: true}
	expected := legacyP5LoadScreenerScanData(resolve.WithOffline(t.Context()), day, day, localNeeds)
	// ForceRefresh defeats generic resolver caching: only loader-level local reuse
	// can keep these three provider getters completely untouched.
	for i := 0; i < 3; i++ {
		got := loadScreenerScanData(resolve.WithForceRefresh(t.Context()), day, day, localNeeds)
		if !reflect.DeepEqual(got, expected) || !got.conceptsComplete || !got.northboundLoaded {
			t.Fatalf("local same-day data changed: %+v", got.providers)
		}
	}
	if network.Load() != 0 {
		t.Fatalf("complete local records made %d network calls", network.Load())
	}
	all := map[string]bool{}
	for _, id := range []string{screener.DatasetLHB, screener.DatasetMoneyFlowSina, screener.DatasetPools, screener.DatasetConcepts, screener.DatasetConstituents, screener.DatasetMargin, screener.DatasetNorthbound, screener.DatasetEventsForecast, screener.DatasetEventsUnlock, screener.DatasetEventsReduce, screener.DatasetEventsBuyback, screener.DatasetEventsPledge, screener.DatasetEventsSurvey, screener.DatasetHotRank, screener.DatasetValuation} {
		all[id] = true
	}
	expected = legacyP5LoadScreenerScanData(resolve.WithOffline(t.Context()), day, day, all)
	ctx, cancel := context.WithTimeout(resolve.WithOffline(t.Context()), 5*time.Second)
	defer cancel()
	store.gate = make(chan struct{})
	store.entered = make(chan string, 32)
	store.seen = map[string]bool{}
	done := make(chan screenerScanData, 1)
	go func() { done <- loadScreenerScanData(ctx, day, day, all) }()
	arrived := map[string]bool{}
	for len(arrived) < len(all) {
		select {
		case id := <-store.entered:
			arrived[id] = true
		case <-ctx.Done():
			close(store.gate)
			<-done
			t.Fatalf("only %d/%d sources overlapped: %v", len(arrived), len(all), arrived)
		}
	}
	close(store.gate)
	got := <-done
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("concurrent output differs from serial: providers %v / %v", got.providers, expected.providers)
	}
	if network.Load() != 0 {
		t.Fatalf("offline parallel loader called network %d times", network.Load())
	}
	// Same-day partial constituents / northbound must still attempt online refresh when online.
	partialStore := resolve.NewMemStore()
	t.Cleanup(sources.Use(partialStore))
	var partialNet atomic.Int64
	partialGet := func(context.Context, string, string) ([]byte, error) {
		partialNet.Add(1)
		return nil, fmt.Errorf("simulated upstream failure")
	}
	t.Cleanup(constituents.Use(constituents.NewResolver(clk, partialGet, 0)))
	t.Cleanup(northbound.Use(northbound.NewResolver(clk, partialGet, 0)))
	partialConst := constituents.Snapshot{AsOf: day, Provider: "index-provider", CoveredIndexes: []string{"沪深300"}, Rows: []constituents.Row{{Code: "sh600001", Indexes: []string{"沪深300"}}}}
	testkit.Put(t, partialStore, resolve.Key{Dataset: constituents.DatasetID, Date: day}, partialConst, partialConst.Provider, constituents.Basis)
	partialNorth := northbound.Snapshot{AsOf: day, HoldDate: "2026-11-13", AvailableDate: day, Provider: "north-provider", Complete: false, Rows: []northbound.Row{{Code: "sh600001"}}}
	testkit.Put(t, partialStore, resolve.Key{Dataset: northbound.DatasetID, Date: day}, partialNorth, partialNorth.Provider, northbound.Basis)
	gotPartial := loadScreenerScanData(t.Context(), day, day, map[string]bool{screener.DatasetConstituents: true, screener.DatasetNorthbound: true})
	if partialNet.Load() < 2 || !gotPartial.constituentsLoaded || !gotPartial.northboundLoaded {
		t.Fatalf("partial same-day records must attempt online refresh while keeping local fallback: net=%d const=%v north=%v",
			partialNet.Load(), gotPartial.constituentsLoaded, gotPartial.northboundLoaded)
	}
}
