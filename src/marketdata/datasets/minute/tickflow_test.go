package minute

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

type tickFlowTestTransport func(req *http.Request) (*http.Response, error)

func (f tickFlowTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTickFlowIndexMinuteUsesExistingResolverAndRawCache(t *testing.T) {
	const day = "2026-11-20"
	t.Setenv("TICKFLOW_API_KEY", "fixture-key")
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	rows := series(market.ShanghaiCode, day, days, 3500).Rows
	timestamps := make([]int64, 0, len(rows))
	closes, amounts := make([]float64, 0, len(rows)), make([]float64, 0, len(rows))
	for _, row := range rows {
		stamp, err := time.ParseInLocation("2006-01-02 15:04", row.Date+" "+row.Time, market.TradingLocation)
		if err != nil {
			t.Fatal(err)
		}
		timestamps = append(timestamps, stamp.UnixMilli())
		closes = append(closes, row.Price)
		amounts = append(amounts, *row.Amount)
	}
	raw, err := json.Marshal(map[string]any{"data": map[string]any{"000001.SH": map[string]any{
		"timestamp": timestamps, "close": closes, "amount": amounts,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var netCalls atomic.Int32
	t.Cleanup(market.UseSourceGetter(nil, tickFlowTestTransport(func(req *http.Request) (*http.Response, error) {
		netCalls.Add(1)
		q := req.URL.Query()
		if req.URL.Host != "api.tickflow.org" || req.URL.Path != "/v1/klines/batch" ||
			q.Get("symbols") != "000001.SH" || q.Get("period") != "1m" || q.Get("count") != "723" ||
			q.Get("end_time") != "1795158000000" || q.Get("adjust") != "none" ||
			req.Header.Get("X-API-Key") != "fixture-key" || q.Get("X-API-Key") != "" {
			t.Error("unexpected TickFlow credentialed index request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
	})))
	miss := func(context.Context, string, int) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("fixture source unavailable")
	}
	clock := testkit.ResolveClock(testkit.At(day+" 15:31"), testkit.Calendar{})
	resolver := NewResolver(clock, store, miss, miss, newTickFlowProvider(clock))
	resolver.Breaker = resolve.NewBreaker()
	key := resolve.Key{Subject: market.ShanghaiCode, Date: day}
	env := resolver.Resolve(t.Context(), key)
	if env.Status != contract.StatusOK || env.Provider != SourceTickFlow || env.AsOf != day+" 15:00:00" ||
		env.FetchedAt != day+" 15:31:00" || env.Value.PreClose != 3500 || netCalls.Load() != 1 {
		t.Fatalf("bad settled TickFlow result: status=%s provider=%s as_of=%s fetched_at=%s calls=%d",
			env.Status, env.Provider, env.AsOf, env.FetchedAt, netCalls.Load())
	}

	t.Setenv("TICKFLOW_API_KEY", "")
	later := testkit.ResolveClock(testkit.At("2026-11-24 15:31"), testkit.Calendar{})
	next := NewResolver(later, store, miss, miss, newTickFlowProvider(later))
	next.Spec.Basis += " v2"
	recomputed, ok := next.Cached(t.Context(), key)
	if !ok || recomputed.Status != contract.StatusOK || recomputed.Provider != SourceTickFlow ||
		recomputed.Basis != next.Spec.Basis || recomputed.FetchedAt != env.FetchedAt ||
		len(recomputed.Value.Rows) != len(env.Value.Rows) || netCalls.Load() != 1 {
		t.Fatalf("offline raw replay failed: hit=%v status=%s provider=%s basis=%s fetched_at=%s calls=%d",
			ok, recomputed.Status, recomputed.Provider, recomputed.Basis, recomputed.FetchedAt, netCalls.Load())
	}
}

func TestTickFlowIndexMinuteCapabilityRequiresExactIndexAndLiveKey(t *testing.T) {
	p := newTickFlowProvider(testkit.ResolveClock(testkit.At("2026-11-23 10:30"), testkit.Calendar{}))
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Live}
	t.Setenv("TICKFLOW_API_KEY", "fixture-key")
	for _, code := range append(market.TrendIndexCodes(), market.ShenzhenCompositeCode) {
		req.Key.Subject = code
		if cap, ok := p.Supports(req); !ok || cap.Priority != 2 || !cap.OfflineCache {
			t.Fatalf("%s not supported by TickFlow minute provider: cap=%+v", code, cap)
		}
	}
	for _, code := range []string{"sh600519", "sh510300", "sh399001", "BK0545"} {
		req.Key.Subject = code
		if _, ok := p.Supports(req); ok {
			t.Fatalf("%s not in the tested index set", code)
		}
	}
	req.Key.Subject = market.ShanghaiCode
	t.Setenv("TICKFLOW_API_KEY", "")
	if _, ok := p.Supports(req); ok {
		t.Fatal("provider accepts live calls without a Key")
	}
	req.Settlement = resolve.Settled
	if _, ok := p.Supports(req); !ok {
		t.Fatal("provider cannot replay previously saved settled raw data without a Key")
	}
}
