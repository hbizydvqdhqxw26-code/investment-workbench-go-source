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
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	rawkline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestM3bMarketStateColdStart(t *testing.T) {
	const first, end = "2026-11-26", "2026-11-27"
	calendar, err := json.Marshal(map[string]any{"version": 1, "years": map[string]any{
		"2025": map[string]any{"entries": map[string]any{}, "loadedAt": time.Now()},
		"2026": map[string]any{"entries": map[string]any{}, "loadedAt": time.Now()},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(market.UseTradingCalendarCache(func(string) [][]byte { return [][]byte{calendar} }, nil))
	for _, tc := range []struct {
		name, missing string
		readOnly      bool
	}{
		{name: "complete"},
		{name: "missing day", missing: first},
		{name: "read only", readOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(resolve.FreezeSystemNow(testkit.At("2026-11-30 17:30").Now()))
			store := resolve.NewMemStore()
			for _, date := range []string{first, end} {
				body, err := json.Marshal(market.PoolSnapshot{Date: strings.ReplaceAll(date, "-", "")})
				if err != nil {
					t.Fatal(err)
				}
				rec := resolve.Record{Key: resolve.Key{Dataset: pools.DatasetID, Date: date},
					Payload: body, Basis: pools.Basis, Status: contract.StatusOK, Finalized: true}
				if err := store.Put(t.Context(), rec); err != nil {
					t.Fatal(err)
				}
			}
			var active resolve.Store = store
			if tc.readOnly {
				active = resolve.ReadOnly(store)
			}
			t.Cleanup(sources.Use(active))
			t.Cleanup(breadth.Use(breadth.NewResolver(resolve.SystemClock(), 0)))
			t.Cleanup(pools.Use(pools.NewResolver(resolve.SystemClock(), market.SourceJSONGet, 0)))
			previous := sources.TDXFetch
			t.Cleanup(func() { sources.TDXFetch = previous })
			var calls, unexpected, otherRequests atomic.Int32
			sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
				calls.Add(1)
				if day != first && day != end {
					unexpected.Add(1)
					return nil, fmt.Errorf("unexpected date: %s", day)
				}
				if day == tc.missing {
					return nil, fmt.Errorf("source has no package for %s", day)
				}
				rows := make([]market.TDXDailyRow, 0, 1004)
				for i := 0; i < 1000; i++ {
					rows = append(rows, market.TDXDailyRow{Date: day, Market: "sh", Code: fmt.Sprintf("%06d", 600000+i),
						Open: 10, High: 11, Low: 10, Close: 11, PrevClose: 10, AmountYuan: 1100, Volume: 100})
				}
				for _, idx := range styleIndices {
					rows = append(rows, market.TDXDailyRow{Date: day, Market: "sh", Code: idx.code[2:], Close: 110, PrevClose: 100})
				}
				return rows, nil
			}
			t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
				otherRequests.Add(1)
				return nil, fmt.Errorf("fixture has no response for %s", endpoint)
			}, speedQuoteTransport(func(req *http.Request) (*http.Response, error) {
				otherRequests.Add(1)
				return nil, fmt.Errorf("fixture has no response for %s", req.URL)
			})))
			check := func(ctx context.Context) {
				t.Helper()
				packet, err := MarketState(ctx, MarketInput{View: "history", EndDate: end, Days: 2})
				if err != nil || packet.Data == nil {
					t.Fatalf("history request: %+v, %v", packet, err)
				}
				want := contract.StatusOK
				if tc.missing != "" {
					want = contract.StatusPartial
				}
				if packet.Status != want {
					t.Fatalf("status=%s want=%s errors=%v gaps=%v", packet.Status, want, packet.Errors, packet.Data.Gaps)
				}
				rows := packet.Data.Process.([]marketHistoryRow)
				if len(rows) != 2 || rows[1].Up == nil || *rows[1].Up != 1000 || rows[1].TDX == nil || len(rows[1].StylePct) != len(styleIndices) {
					t.Fatalf("latest row not complete: %+v", rows)
				}
				if tc.missing != "" && !strings.Contains(packet.Errors["breadth_history"], tc.missing) {
					t.Fatalf("breadth error must identify %s: %v", tc.missing, packet.Errors)
				}
			}
			check(WithDailyPreparationOutput(t.Context(), nil, nil))
			if calls.Load() == 0 || unexpected.Load() != 0 {
				t.Fatalf("online package calls=%d unexpected=%d", calls.Load(), unexpected.Load())
			}
			if tc.readOnly {
				if _, found, err := store.Get(t.Context(), resolve.Key{Dataset: "tdx.day", Date: end, Params: "rows"}); err != nil || found {
					t.Fatalf("read-only query persisted raw data: found=%t err=%v", found, err)
				}
				return
			}
			total, otherTotal := calls.Load(), otherRequests.Load()
			// Recreate the resolvers to prove offline uses persisted source facts.
			t.Cleanup(breadth.Use(breadth.NewResolver(resolve.SystemClock(), 0)))
			t.Cleanup(pools.Use(pools.NewResolver(resolve.SystemClock(), market.SourceJSONGet, 0)))
			check(resolve.WithOffline(t.Context()))
			if calls.Load() != total || otherRequests.Load() != otherTotal {
				t.Fatalf("offline made requests: TDX %d -> %d, other %d -> %d", total, calls.Load(), otherTotal, otherRequests.Load())
			}
		})
	}
}

func TestMarketHistoryReadsCachedIndexFallback(t *testing.T) {
	const code, day = "sh000300", "2026-11-27"
	at := testkit.At(day + " 18:00").Now()
	calendar := []byte(fmt.Sprintf(`{"version":1,"years":{"2026":{"entries":{},"loadedAt":%q}}}`, time.Now().Format(time.RFC3339)))
	t.Cleanup(market.UseTradingCalendarCache(func(string) [][]byte { return [][]byte{calendar} }, nil))
	t.Cleanup(resolve.FreezeSystemNow(at))
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	provider := &testkit.Provider[kline.Series]{ID: "index-fixture", Reply: func(req resolve.Request) (kline.Series, resolve.Meta, error) {
		return kline.Series{Code: code, Adjustment: "none", Bars: []kline.Bar{
			{Day: day, Open: "100", High: "110", Low: "100", Close: "110", PreClose: "100", Volume: "1000", VolumeUnit: "hands", Amount: "10000000"},
		}}, resolve.Meta{AsOf: day}, nil
	}}
	t.Cleanup(kline.UseUnadjusted(resolve.New(rawkline.Spec(), resolve.SystemClock(), store, 0, provider)))
	if online := kline.ClosedUnadjusted(t.Context(), code, day, 1); online.Status != contract.StatusOK {
		t.Fatalf("online fallback: %+v", online)
	}
	rows := map[string]*marketHistoryRow{day: {Date: day, StylePct: map[string]float64{}}}
	_, gaps := addMarketHistoryStyle(resolve.WithOffline(t.Context()), rows, []string{day})
	if len(gaps) != len(styleIndices)-1 || rows[day].StylePct["hs300"] < 9.99 || provider.Calls() != 1 {
		t.Fatalf("offline style: rows=%+v gaps=%v source calls=%d", rows[day], gaps, provider.Calls())
	}
}
