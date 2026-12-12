package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestM3bMarketStateOfflineUsesLocalCalendarForMinuteFacts(t *testing.T) {
	const day = "2026-12-04"
	t.Cleanup(resolve.FreezeSystemNow(testkit.At(day + " 18:00").Now()))
	calendar := []byte(`{"version":1,"years":{"2025":{"entries":{}},"2026":{"entries":{}}}}`)
	t.Cleanup(market.UseTradingCalendarCache(func(string) [][]byte { return [][]byte{calendar} }, nil))
	lookup := market.TradingDayLookup
	market.ClearCalendarFailure()
	t.Cleanup(func() { market.TradingDayLookup = lookup; market.ClearCalendarFailure() })
	var online atomic.Int32
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		online.Add(1)
		return false, "", fmt.Errorf("online date lookup attempted for %s", at.Format(time.DateOnly))
	}

	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(resolve.ReadOnly(store)))
	var requests atomic.Int32
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		requests.Add(1)
		return nil, fmt.Errorf("offline fixture has no HTTP responses")
	}, speedQuoteTransport(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, fmt.Errorf("offline fixture has no HTTP responses")
	})))
	t.Cleanup(minute.Use(nil))
	clock := resolve.SystemClock()
	t.Cleanup(breadth.Use(resolve.New(breadth.Spec(), clock, store, 0)))
	t.Cleanup(index.Use(index.NewResolver(clock, store)))
	t.Cleanup(pools.Use(pools.NewResolver(clock, market.SourceJSONGet, 0)))
	t.Cleanup(quotes.Use(resolve.New(quotes.Spec(), clock, store, 0)))

	span := market.TradingSessionBounds()
	amount, volume := 1000.0, 100.0
	const previous, earlier = "2026-12-03", "2026-12-02"
	var rows []market.MinuteRow
	for _, date := range []string{earlier, previous, day} {
		for _, sp := range [][2]int{{span.Open, span.MorningClose}, {span.AfternoonOpen + 1, span.Close}} {
			for at := sp[0]; at <= sp[1]; at++ {
				rows = append(rows, market.MinuteRow{Date: date, Time: fmt.Sprintf("%02d:%02d", at/60, at%60),
					Price: 101, Amount: &amount, Volume: &volume})
			}
		}
	}
	for _, code := range []string{market.ShanghaiCode, market.ShenzhenCompositeCode} {
		body, err := json.Marshal(market.MinuteSeries{Code: code, PreClose: 100, Rows: rows})
		if err != nil {
			t.Fatal(err)
		}
		rec := resolve.Record{Key: resolve.Key{Dataset: minute.DatasetID, Subject: code, Date: day},
			Payload: body, Status: contract.StatusOK, Basis: minute.Basis, Provider: minute.SourceTencent, Finalized: true}
		if err := store.Put(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
	}
	price, prev, pct, shares, tradeAmount := 11.0, 10.0, 10.0, 100000.0, 105000.0
	quote := market.MarketQuotes{AsOf: day + " 15:00:00", Provider: quotes.SourceTDX, Universe: 1,
		Rows: []market.MarketSnapshotRow{{Code: "sh600000", AsOf: day + " 15:00:00",
			Price: &price, PreClose: &prev, ChangePct: &pct, Open: &prev, Low: &prev, High: &price,
			Volume: &volume, Amount: &tradeAmount, Turnover: &pct, FloatMV: &shares, TotalMV: &shares}},
	}
	payload, err := json.Marshal(quote)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: quotes.DatasetID, Date: day},
		Payload: payload, Basis: quotes.Basis, Status: contract.StatusOK, Finalized: true}); err != nil {
		t.Fatal(err)
	}

	ctx := resolve.WithOffline(t.Context())
	state, err := MarketState(ctx, MarketInput{View: "state"})
	if err != nil || state.Data == nil {
		t.Fatalf("state: %+v %v", state, err)
	}
	cur := state.Data.CurrentState.(marketCurrent)
	wantAmount := float64(len(rows)/3) * amount * 2
	if cur.AmountTotal == nil || *cur.AmountTotal != wantAmount {
		t.Errorf("state failed to use settled local turnover: got %v want %g; errors=%v", cur.AmountTotal, wantAmount, state.Errors)
	}
	positions, err := MarketState(ctx, MarketInput{View: "positions"})
	if err != nil || positions.Data == nil {
		t.Fatalf("positions: %+v %v", positions, err)
	}
	if positions.Status != contract.StatusPartial || !strings.Contains(strings.Join(positions.Data.Gaps, " "), "amount_total 0/250") {
		t.Errorf("missing 250-session inputs should make positions partial: status=%s gaps=%v", positions.Status, positions.Data.Gaps)
	}
	metrics := positions.Data.CurrentState.(map[string]any)["metrics"].([]PrevMetric)
	foundAmount := false
	for _, m := range metrics {
		if m.ID != "amount_total" {
			continue
		}
		foundAmount = true
		if m.Value == nil || *m.Value != wantAmount || m.PrevValue == nil || *m.PrevValue != wantAmount {
			t.Errorf("positions did not preserve both local amounts: %+v", m)
		}
	}
	if !foundAmount {
		t.Error("positions omitted amount_total")
	}
	background, err := MarketState(ctx, MarketInput{View: "background", Days: 1})
	if err != nil || background.Data == nil {
		t.Fatalf("background: %+v %v", background, err)
	}
	backgroundAmount, _ := background.Data.CurrentState.(map[string]any)["amount_sh_sz_yuan"].(*float64)
	if backgroundAmount == nil || *backgroundAmount != wantAmount {
		t.Errorf("background did not preserve the local two-market amount: %v errors=%v", backgroundAmount, background.Errors)
	}
	if requests.Load() != 0 {
		t.Errorf("offline history gaps triggered %d source requests", requests.Load())
	}
	dates, err := resolve.OfflineSystemClock().TradingDaysBack(day, index.DefaultHistoryDepth+1)
	if err != nil {
		t.Fatal(err)
	}
	breadthFacts := map[string]market.BreadthHistoryDay{}
	poolFacts := map[string]market.PoolSnapshot{}
	indexFacts := map[string]index.IndexDay{}
	boardCount := 1
	for _, date := range dates {
		breadthFacts["|"+date] = market.BreadthHistoryDay{
			Date: date, Status: contract.StatusOK, Phase: "close", Sample: 1000, Up: 600, Down: 350, Flat: 50, MedianPct: &pct,
		}
		poolFacts["|"+date] = market.PoolSnapshot{
			Date: strings.ReplaceAll(date, "-", ""), Counts: market.PoolCounts{ZT: 1, SealRate: 100, MaxBoard: 1},
			ZT: []market.PoolStock{{Code: "sh600000", BoardCount: &boardCount}},
			ZB: []market.PoolStock{}, DT: []market.PoolStock{}, YZT: []market.PoolStock{},
		}
		for _, code := range []string{index.ShanghaiSymbol, index.ShenzhenSymbol} {
			indexFacts[code+"|"+date] = index.IndexDay{
				Date: date, Symbol: code, Close: 101, PrevClose: 100, AmountYuan: 2e9,
			}
		}
	}
	br := onlineMarketFixture[market.BreadthHistoryDay]{testkit.Fixed("breadth-source-fixture", breadthFacts)}
	po := onlineMarketFixture[market.PoolSnapshot]{testkit.Fixed("pool-source-fixture", poolFacts)}
	idx := onlineMarketFixture[index.IndexDay]{testkit.Fixed("index-source-fixture", indexFacts)}
	t.Cleanup(sources.Use(store))
	t.Cleanup(breadth.Use(resolve.New(breadth.Spec(), clock, store, 0, br)))
	t.Cleanup(pools.Use(resolve.New(pools.Spec(), clock, store, 0, po)))
	t.Cleanup(index.Use(resolve.New(index.Spec(), clock, store, 0, idx)))
	detectOnline := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return market.LocalTradingDayAt(at).IsTrading, "", nil
	}
	first, err := MarketState(WithDailyPreparationOutput(t.Context(), nil, nil), MarketInput{View: "positions"})
	market.TradingDayLookup = detectOnline
	if err != nil || first.Status != contract.StatusOK || br.Calls() == 0 || po.Calls() == 0 || idx.Calls() == 0 {
		t.Fatalf("cold online positions did not synchronously fetch all histories: %+v %v; breadth=%d pools=%d index=%d",
			first, err, br.Calls(), po.Calls(), idx.Calls())
	}
	wireCalls := br.Calls() + po.Calls() + idx.Calls()
	complete, err := MarketState(ctx, MarketInput{View: "positions"})
	if err != nil || complete.Status != contract.StatusOK || len(complete.Data.Gaps) != 0 {
		t.Errorf("complete 250-session offline positions: %+v %v", complete, err)
	}
	if br.Calls()+po.Calls()+idx.Calls() != wireCalls {
		t.Error("offline positions fetched upstream again")
	}
	if online.Load() != 0 {
		t.Errorf("offline market state crossed the online calendar boundary %d times", online.Load())
	}
}

type onlineMarketFixture[T any] struct {
	*testkit.Provider[T]
}

func (p onlineMarketFixture[T]) Fetch(ctx context.Context, req resolve.Request) (T, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		var empty T
		return empty, resolve.Meta{}, resolve.ErrNotCached
	}
	return p.Provider.Fetch(ctx, req)
}
