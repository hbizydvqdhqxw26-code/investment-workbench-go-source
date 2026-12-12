package quotes

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"gorm.io/gorm"
)

func TestMergeSnapshotRowMissingValuation(t *testing.T) {
	f64 := func(v float64) *float64 { return &v }
	src := market.MarketSnapshotRow{OpenPct: f64(2), Amplitude: f64(3), PE: f64(-2), PEStatic: f64(4), PB: f64(0.6), LimitDown: f64(9), ListDate: "1991-04-03", Suspended: true}
	var dst market.MarketSnapshotRow
	mergeSnapshotRowMissing(&dst, src)
	if !reflect.DeepEqual(dst, src) {
		t.Fatalf("missing metadata was not merged: %+v", dst)
	}
	if dst.PE == src.PE {
		t.Fatal("merged numeric value must be copied")
	}
	filled := market.MarketSnapshotRow{OpenPct: f64(0), Amplitude: f64(0), PE: f64(0), PEStatic: f64(0), PB: f64(0), LimitDown: f64(8), ListDate: "1990-01-01", Suspended: true}
	want := filled
	mergeSnapshotRowMissing(&filled, src)
	if !reflect.DeepEqual(filled, want) {
		t.Fatalf("existing metadata overwritten: %+v", filled)
	}
	for _, tc := range []struct {
		name     string
		dst, src market.MarketSnapshotRow
		want     bool
	}{
		{"zero volume", market.MarketSnapshotRow{Volume: f64(0)}, src, true},
		{"open", market.MarketSnapshotRow{Open: f64(10)}, src, false},
		{"volume", market.MarketSnapshotRow{Volume: f64(1)}, src, false},
		{"merged open", market.MarketSnapshotRow{}, market.MarketSnapshotRow{Open: f64(10), Suspended: true}, false},
		{"merged volume", market.MarketSnapshotRow{}, market.MarketSnapshotRow{Volume: f64(1), Suspended: true}, false},
		{"preserve true", market.MarketSnapshotRow{Suspended: true}, market.MarketSnapshotRow{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mergeSnapshotRowMissing(&tc.dst, tc.src)
			if tc.dst.Suspended != tc.want {
				t.Fatalf("suspended=%v want=%v", tc.dst.Suspended, tc.want)
			}
		})
	}
}

func TestFuyaoProviderEnrichesMissingSnapshotFields(t *testing.T) {
	const day, prior = "2026-11-27", "2026-11-26"
	const a, b, c, d = "sh600519", "sz000001", "sz000002", "sz000003"
	f64 := func(v float64) *float64 { return &v }
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	store := resolve.NewMemStore()
	for _, date := range []string{prior, day} {
		previous := makeSyntheticQuotes(date, 4, 4, 5, true, "")
		previous.Rows[0].Code, previous.Rows[1].Code, previous.Rows[2].Code = a, b, c
		previous.Rows[0].TotalMV, previous.Rows[0].Price = f64(15e6), f64(40)
		previous.Rows[0].PE, previous.Rows[0].PB = f64(-12), f64(3)
		previous.Rows[1].PE, previous.Rows[1].PB = f64(80), f64(8)
		previous.Rows[2].PE, previous.Rows[2].PB = f64(10), f64(2)
		previous.Rows[2].Volume, previous.Rows[2].TotalMV = f64(0), nil
		if date == day {
			previous.Rows[0].PE = f64(1000)
		}
		payload, err := json.Marshal(previous)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: DatasetID, Date: date}, Basis: Basis,
			Status: contract.StatusOK, Finalized: true, Provider: SourceTencent, Payload: payload, AsOf: previous.AsOf}); err != nil {
			t.Fatal(err)
		}
	}
	r := NewResolver(clock, store, nil, nil)
	p := r.Providers[len(r.Providers)-1].(fuyaoProvider)
	p.indices = nil // 本例只测股本补齐；指数取数由独立注入测试覆盖。
	bNative := market.MarketSnapshotRow{Code: b, Price: f64(10), Volume: f64(300), Turnover: f64(0),
		FloatMV: f64(40e6), TotalMV: f64(60e6), PE: f64(21), PB: f64(1.3)}
	p.fetch = func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{AsOf: day + " 10:30:00", Warning: market.FuyaoSnapshotCapitalWarning, Rows: []market.MarketSnapshotRow{
			{Code: a, Price: f64(20), Volume: f64(500), Amount: f64(1e6)},
			bNative,
			{Code: c, Price: f64(15), Volume: f64(300)},
			{Code: d, Price: f64(8), Volume: f64(0), Suspended: true},
		}}, nil
	}
	p.shares = func(_ context.Context, got string) (map[string]market.ShareCapital, error) {
		if got != day {
			t.Fatalf("share capital day = %q, want snapshot day %s", got, day)
		}
		return map[string]market.ShareCapital{
			a: {Float: 250_000, Total: 900_000}, b: {Float: 1e6, Total: 2e6}, c: {Float: 300_000, Total: 600_000},
		}, nil
	}
	q, meta, err := p.Fetch(t.Context(), resolve.Request{Key: resolve.Key{Date: prior}})
	if err != nil || meta.Provider != SourceFuyao || len(q.Rows) != 4 || q.Warning != "" {
		t.Fatalf("unexpected enriched snapshot: %+v %+v %v", q, meta, err)
	}
	assertValue := func(field string, actual *float64, want float64) {
		t.Helper()
		if actual == nil || !(math.Abs(*actual-want) <= 1e-9) {
			t.Errorf("%s = %v, want %g", field, actual, want)
		}
	}
	assertValue("turnover", q.Rows[0].Turnover, 20)
	assertValue("float MV", q.Rows[0].FloatMV, 5e6)
	assertValue("total MV", q.Rows[0].TotalMV, 18e6)
	if q.Rows[0].PE != nil || q.Rows[0].PB != nil {
		t.Fatal("prior market cap must not fabricate current valuation")
	}
	assertValue("amount", q.Rows[0].Amount, 1e6)
	if !reflect.DeepEqual(q.Rows[1], bNative) {
		t.Errorf("source fields overwritten: %+v", q.Rows[1])
	}
	if q.Rows[2].PE != nil || q.Rows[2].PB != nil {
		t.Fatal("prior price must not fabricate current valuation")
	}
	if q.Rows[3].Turnover != nil || q.Rows[3].PE != nil || q.Rows[3].PB != nil {
		t.Fatalf("unavailable capital or valuation was invented: %+v", q.Rows)
	}
}

func TestFuyaoProviderCompletesIndicesConcurrently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const day = "2026-12-02"
		clock := testkit.ResolveClock(testkit.At(day+" 09:25"), testkit.Calendar{})
		r := NewResolver(clock, resolve.NewMemStore(), nil, nil)
		p := r.Providers[len(r.Providers)-1].(fuyaoProvider)
		if p.indices == nil {
			t.Error("NewResolver did not inject the live index fetcher")
		}
		p.shares = nil
		base := makeSyntheticQuotes(day, 1, 1, 0, true, "")
		base.AsOf, base.Rows[0].AsOf = day+" 09:25:00", day+" 09:25:00"
		base.IndexError = "扶摇快照不含指数"
		stocksStarted, indicesStarted, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
		p.fetch = func(ctx context.Context) (market.MarketQuotes, error) {
			close(stocksStarted)
			select {
			case <-release:
				return base, nil
			case <-ctx.Done():
				return market.MarketQuotes{}, ctx.Err()
			}
		}
		var expected []market.MarketIndexQuote
		for _, code := range []string{"sh000001", "sz399001", "sz399006", "sh000688", "bj899050"} {
			price, pct := 3300.0, 1.0
			expected = append(expected, market.MarketIndexQuote{Code: code, Price: &price, ChangePct: &pct, AsOf: base.AsOf})
		}
		p.indices = func(ctx context.Context) ([]market.MarketIndexQuote, error) {
			close(indicesStarted)
			select {
			case <-release:
				return expected, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		req := resolve.Request{Key: resolve.Key{Dataset: DatasetID, Date: day}, Settlement: resolve.Live}
		var q market.MarketQuotes
		var meta resolve.Meta
		var err error
		done := make(chan struct{})
		go func() {
			q, meta, err = p.Fetch(t.Context(), req)
			close(done)
		}()
		synctest.Wait()
		for name, started := range map[string]<-chan struct{}{"stocks": stocksStarted, "indices": indicesStarted} {
			select {
			case <-started:
			default:
				t.Errorf("%s fetch did not start before either source completed", name)
			}
		}
		close(release)
		<-done
		if err != nil || meta.Provider != SourceFuyao || len(q.Indices) != 5 || q.IndexError != "" || !reflect.DeepEqual(q.Indices, expected) || !reflect.DeepEqual(q.Rows, base.Rows) {
			t.Fatalf("indices=%d indexError=%q meta=%+v err=%v", len(q.Indices), q.IndexError, meta, err)
		}
		if verdict := validate(req, q); !verdict.Usable || !verdict.Complete {
			t.Fatalf("completed snapshot rejected: %+v", verdict)
		}
	})
}

func TestFuyaoProviderIndexFailureKeepsStocks(t *testing.T) {
	const day = "2026-12-02"
	base := makeSyntheticQuotes(day, 1, 1, 0, true, "")
	base.IndexError = "扶摇快照不含指数"
	price := 3300.0
	partial := []market.MarketIndexQuote{{Code: "sh000001", Price: &price}}
	p := fuyaoProvider{
		clock: testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{}),
		fetch: func(context.Context) (market.MarketQuotes, error) { return base, nil },
		indices: func(context.Context) ([]market.MarketIndexQuote, error) {
			return partial, errors.New("index probe failed")
		},
	}
	req := resolve.Request{Key: resolve.Key{Dataset: DatasetID, Date: day}, Settlement: resolve.Live}
	q, _, err := p.Fetch(t.Context(), req)
	if err != nil || !reflect.DeepEqual(q.Rows, base.Rows) || !reflect.DeepEqual(q.Indices, partial) || !strings.Contains(q.IndexError, "index probe failed") {
		t.Fatalf("stock/partial index data lost or index error hidden: indices=%+v indexError=%q err=%v", q.Indices, q.IndexError, err)
	}
	if verdict := validate(req, q); !verdict.Usable || verdict.Complete {
		t.Fatalf("failed indices should leave a usable partial snapshot: %+v", verdict)
	}
}

func TestFuyaoProviderOfflineNeverFetchesIndices(t *testing.T) {
	p := fuyaoProvider{
		fetch: func(context.Context) (market.MarketQuotes, error) {
			t.Error("offline requested stocks")
			return market.MarketQuotes{}, nil
		},
		indices: func(context.Context) ([]market.MarketIndexQuote, error) {
			t.Error("offline requested indices")
			return nil, nil
		},
	}
	if _, _, err := p.Fetch(resolve.WithOffline(t.Context()), resolve.Request{}); !errors.Is(err, resolve.ErrNotCached) {
		t.Fatalf("offline err=%v", err)
	}
}

func TestFuyaoProviderKeepsSnapshotWhenCapitalIsUnavailable(t *testing.T) {
	const day = "2026-11-27"
	const code = "sh600519"
	volume, price := 150.0, 25.0
	p := fuyaoProvider{
		clock: testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{}),
		fetch: func(context.Context) (market.MarketQuotes, error) {
			return market.MarketQuotes{Warning: market.FuyaoSnapshotCapitalWarning, Rows: []market.MarketSnapshotRow{
				{Code: code, Price: &price, Volume: &volume},
			}}, nil
		},
		shares: func(_ context.Context, got string) (map[string]market.ShareCapital, error) {
			if got != day {
				t.Fatalf("missing snapshot timestamp should fall back to request day, got %q", got)
			}
			return nil, errors.New("capital archive offline")
		},
	}
	q, _, err := p.Fetch(t.Context(), resolve.Request{Key: resolve.Key{Date: day}})
	if err != nil || len(q.Rows) != 1 || q.Warning != market.FuyaoSnapshotCapitalWarning {
		t.Fatalf("unavailable capital should leave snapshot usable: %+v %v", q, err)
	}
	row := q.Rows[0]
	if row.Price != &price || row.Volume != &volume || row.Turnover != nil || row.FloatMV != nil || row.TotalMV != nil || row.PE != nil || row.PB != nil {
		t.Fatalf("snapshot was lost or values invented: %+v", row)
	}
}

func names(context.Context) ([]market.UniverseSecurity, string, error) {
	return []market.UniverseSecurity{{Code: "600000", Market: "sh"}}, "", nil
}

func quotesOn(day string) market.MarketQuotes {
	pct := 1.0
	return market.MarketQuotes{Rows: []market.MarketSnapshotRow{{Code: "sh600000", ChangePct: &pct, PE: &pct, AsOf: day + " 15:00:00"}}, AsOf: day + " 15:00:00", Universe: 1}
}

type fake struct {
	tencent, eastmoney func(context.Context) (market.MarketQuotes, error)
}

func (f fake) fetch(ctx context.Context, _ []market.UniverseSecurity, source string) (market.MarketQuotes, error) {
	if source == market.QuotesSourceEastmoney {
		return f.eastmoney(ctx)
	}
	return f.tencent(ctx)
}

func setup(t *testing.T, at string, f fake, store resolve.Store) {
	t.Helper()
	r := NewResolver(testkit.ResolveClock(testkit.At(at), testkit.Calendar{}), store, names, f.fetch)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
}

func ok(day string) func(context.Context) (market.MarketQuotes, error) {
	return func(context.Context) (market.MarketQuotes, error) { return quotesOn(day), nil }
}

func TestMainFlowUsesEastmoneyWithoutReplacingDefaultClose(t *testing.T) {
	const day = "2026-11-26"
	tencentCalls, eastmoneyCalls := 0, 0
	setup(t, day+" 17:30", fake{
		tencent: func(context.Context) (market.MarketQuotes, error) {
			tencentCalls++
			q := quotesOn(day)
			q.Provider = SourceTencent
			return q, nil
		},
		eastmoney: func(context.Context) (market.MarketQuotes, error) {
			eastmoneyCalls++
			q := quotesOn(day)
			mainNet, mainPct := -2e6, -3.25
			q.Provider = SourceEastmoney
			q.Rows[0].MainNet, q.Rows[0].MainNetPct = &mainNet, &mainPct
			return q, nil
		},
	}, resolve.NewMemStore())
	defaultClose, _ := Get(t.Context())
	flow, st := MainFlow(t.Context())
	defaultAfter, _ := Get(t.Context())
	if defaultClose.Provider != SourceTencent || defaultAfter.Provider != SourceTencent ||
		defaultAfter.Rows[0].MainNet != nil || tencentCalls != 1 || eastmoneyCalls != 1 ||
		st.Error != "" || flow.Provider != SourceEastmoney || *flow.Rows[0].MainNet != -2e6 || *flow.Rows[0].MainNetPct != -3.25 {
		t.Fatalf("default=%+v final=%+v flow=%+v state=%+v calls=%d/%d", defaultClose, defaultAfter, flow, st, tencentCalls, eastmoneyCalls)
	}
}

func TestScreenSnapshotRefreshesMissingLiveFieldsWithoutChangingSharedQuotes(t *testing.T) {
	const day = "2026-11-20"
	p := &testkit.Provider[market.MarketQuotes]{ID: SourceTencent}
	p.Reply = func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
		q := quotesOn(day)
		q.AsOf = day + " 10:30:00"
		if p.Calls() > 1 {
			turnover, floatMV, totalMV := 3.25, 400e8, 600e8
			q.Rows[0].Turnover, q.Rows[0].FloatMV, q.Rows[0].TotalMV = &turnover, &floatMV, &totalMV
		}
		return q, resolve.Meta{AsOf: q.AsOf, FetchedAt: q.AsOf}, nil
	}
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	r := resolve.New(Spec(), clock, nil, 0, p)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	q, st := Get(t.Context())
	if p.Calls() != 1 || len(q.Rows) != 1 || q.Rows[0].Turnover != nil || st.Error != "" {
		t.Fatalf("shared snapshot was unexpectedly refreshed or rejected: calls=%d state=%+v q=%+v", p.Calls(), st, q)
	}
	q, st = ScreenSnapshot(t.Context(), false, []string{"turnover", "float_mv", "total_mv"})
	if p.Calls() != 2 || len(q.Rows) != 1 ||
		q.Rows[0].Turnover == nil || q.Rows[0].FloatMV == nil || q.Rows[0].TotalMV == nil || st.Stale {
		t.Fatalf("screener missed recoverable fields: calls=%d state=%+v q=%+v", p.Calls(), st, q)
	}
}

func TestScreenSnapshotKeepsLatestPricesWithoutScreeningFields(t *testing.T) {
	const prior, day = "2026-11-19", "2026-11-20"
	p := &testkit.Provider[market.MarketQuotes]{ID: SourceTencent}
	p.Reply = func(req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
		q := quotesOn(req.Key.Date)
		price := 13.0
		q.Rows[0].Price = &price
		if req.Key.Date == prior {
			value := 1.0
			price = 12
			q.Rows[0].Open, q.Rows[0].High, q.Rows[0].Low, q.Rows[0].Volume = &price, &price, &price, &value
			q.Rows[0].Turnover, q.Rows[0].FloatMV, q.Rows[0].TotalMV = &value, &value, &value
		}
		return q, resolve.Meta{AsOf: q.AsOf, FetchedAt: q.AsOf}, nil
	}
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	r := resolve.New(Spec(), clock, resolve.NewMemStore(), 0, p)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	for _, date := range []string{prior, day} {
		want := contract.StatusOK
		if date == day {
			// 缺换手率/市值的盘后截面保留可用价量但不定稿（partial），仍不回退到前一日旧价
			want = contract.StatusPartial
		}
		if env := r.Resolve(t.Context(), resolve.Key{Date: date}); env.Status != want {
			t.Fatalf("could not seed %s: want %s got %+v", date, want, env)
		}
	}
	r.ResetMemo()
	q, st := ScreenSnapshot(t.Context(), false, nil)
	if q.AsOf != day+" 15:00:00" || st.Stale || len(q.Rows) != 1 || q.Rows[0].Price == nil || *q.Rows[0].Price != 13 {
		t.Fatalf("当日价格可用时应保留当日行情: %+v %+v", q, st)
	}
}

// 上游失败不应抹掉当日仍可用于当前策略的快照；草稿、覆盖和字段守卫仍须生效。
func TestScreenSnapshotStaleCurrentDayGuards(t *testing.T) {
	const day, prior = "2026-12-02", "2026-12-01"
	for _, tc := range []struct {
		name, now, snapshotTime, wantDate string
		universe, count, missingTurnover  int
		fields                            []string
	}{
		{"close_without_fields", "16:34", "15:00:00", day, 5585, 5585, 1, nil},
		{"intraday_draft_after_close", "16:34", "10:30:00", prior, 20, 20, 1, nil},
		{"insufficient_market_coverage", "16:34", "15:00:00", prior, 500, 100, 1, nil},
		{"required_turnover_absent", "16:34", "15:00:00", prior, 20, 20, 20, []string{"turnover"}},
		{"required_turnover_95_percent", "16:34", "15:00:00", day, 20, 20, 1, []string{"turnover"}},
		{"live_draft_remains_usable", "10:35", "10:30:00", day, 20, 20, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := resolve.NewMemStore()
			current := makeSyntheticQuotes(day, tc.universe, tc.count, 5, true, "")
			current.AsOf = day + " " + tc.snapshotTime
			current.Provider = SourceTencent
			for i := range current.Rows {
				current.Rows[i].AsOf = current.AsOf
				if i < tc.missingTurnover {
					current.Rows[i].Turnover = nil
				}
			}
			previous := makeSyntheticQuotes(prior, 20, 20, 5, true, "")
			previous.Provider = SourceTencent
			for _, q := range []market.MarketQuotes{previous, current} {
				date := market.SnapshotTradeDate(q.AsOf)
				status, finalized := contract.StatusOK, true
				if date == day {
					status, finalized = contract.StatusPartial, false
				}
				payload, err := json.Marshal(q)
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Put(t.Context(), resolve.Record{
					Key: resolve.Key{Dataset: DatasetID, Date: date}, Basis: Basis,
					Status: status, Finalized: finalized, Payload: payload,
					Provider: q.Provider, AsOf: q.AsOf, FetchedAt: date + " 16:00:00",
				}); err != nil {
					t.Fatal(err)
				}
			}
			clock := testkit.ResolveClock(testkit.At(day+" "+tc.now), testkit.Calendar{})
			p := &testkit.Provider[market.MarketQuotes]{ID: SourceTencent,
				Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
					return market.MarketQuotes{}, resolve.Meta{}, context.DeadlineExceeded
				},
			}
			r := resolve.New(Spec(), clock, store, 0, p)
			r.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(r))
			q, st := ScreenSnapshot(t.Context(), false, tc.fields)
			if market.SnapshotTradeDate(q.AsOf) != tc.wantDate || !st.Stale || st.Error == "" || p.Calls() != 1 {
				t.Fatalf("want date=%s, stale with failure reason and one attempt; got asOf=%s state=%+v calls=%d", tc.wantDate, q.AsOf, st, p.Calls())
			}
			if tc.wantDate == day && (q.Provider != SourceTencent || st.FetchedAt != day+" 16:00:00" || len(q.Rows) != tc.count) {
				t.Fatalf("current snapshot provenance or rows lost: provider=%s fetched=%s rows=%d", q.Provider, st.FetchedAt, len(q.Rows))
			}
		})
	}
}

func TestScreenSnapshotFieldRetryPreservesOtherSettledMemo(t *testing.T) {
	const day, prior = "2026-12-02", "2026-12-01"
	for _, outcome := range []string{"complete", "missing_fields", "failed"} {
		t.Run(outcome, func(t *testing.T) {
			liveCalls := 0
			p := &testkit.Provider[market.MarketQuotes]{ID: SourceTencent,
				Reply: func(req resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
					q := makeSyntheticQuotes(req.Key.Date, 5, 5, 5, true, "")
					if req.Key.Date == day {
						liveCalls++
						q.AsOf = day + " 10:30:00"
						if liveCalls == 2 {
							if outcome == "failed" {
								return market.MarketQuotes{}, resolve.Meta{}, context.DeadlineExceeded
							}
							q.AsOf = day + " 10:31:00"
						}
						for i := range q.Rows {
							q.Rows[i].AsOf = q.AsOf
							if liveCalls == 1 || outcome == "missing_fields" {
								q.Rows[i].Turnover = nil
							}
						}
					}
					return q, resolve.Meta{AsOf: q.AsOf, FetchedAt: q.AsOf}, nil
				},
			}
			clock := testkit.ResolveClock(testkit.At(day+" 10:31"), testkit.Calendar{})
			// 无 Store：历史数据只能来自同 resolver 的 settled 内存，清空它会导致额外上游调用。
			r := resolve.New(Spec(), clock, nil, 0, p)
			r.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(r))
			if env := r.Resolve(t.Context(), resolve.Key{Date: prior}); env.Status != contract.StatusOK {
				t.Fatalf("seed historical settled memo: %+v", env)
			}
			q, st := ScreenSnapshot(t.Context(), false, []string{"turnover"})
			wantAsOf := day + " 10:30:00"
			if outcome == "complete" {
				wantAsOf = day + " 10:31:00"
			}
			if q.AsOf != wantAsOf || st.Stale || liveCalls != 2 || len(q.Rows) != 5 || (q.Rows[0].Turnover != nil) != (outcome == "complete") {
				t.Fatalf("field retry replaced usable data incorrectly: asOf=%s state=%+v calls=%d", q.AsOf, st, liveCalls)
			}
			before := p.Calls()
			if env := r.Resolve(t.Context(), resolve.Key{Date: prior}); env.Status != contract.StatusOK || p.Calls() != before {
				t.Fatalf("field retry cleared unrelated settled memo: status=%s calls=%d->%d", env.Status, before, p.Calls())
			}
		})
	}
}

func TestTDXQuotesKeepPricesWhenAncillaryInputsFail(t *testing.T) {
	const day = "2026-11-20"
	p := tdxProvider{
		stocks: func(context.Context, string) ([]market.TDXDailyRow, error) {
			return []market.TDXDailyRow{{
				Date: day, Code: "600000", Market: "sh", Close: 13, PrevClose: 12,
				Volume: 100, AmountYuan: 1300,
			}}, nil
		},
		indices: func(context.Context, string) ([]market.TDXDailyRow, error) {
			return nil, errors.New("index package unavailable")
		},
		shares: func(context.Context, string) (map[string]market.ShareCapital, error) {
			return nil, errors.New("share capital unavailable")
		},
	}
	req := resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Settled}
	q, _, err := p.Fetch(t.Context(), req)
	if err != nil || len(q.Rows) != 1 || q.Rows[0].Price == nil || *q.Rows[0].Price != 13 ||
		q.Rows[0].Turnover != nil || q.IndexError == "" || q.Warning == "" {
		t.Fatalf("扩展数据源异常时应保留个股盘后价量: %+v %v", q, err)
	}
}

// 腾讯 / 新浪在前；腾讯直接断开、一直挂着、回了别的交易日时，都在同一轮预算内由东财接上。
func TestTencentFirstAndEastmoneyTakesOver(t *testing.T) {
	const day = "2026-11-20"
	for name, tencent := range map[string]func(context.Context) (market.MarketQuotes, error){
		"断开": func(context.Context) (market.MarketQuotes, error) {
			return market.MarketQuotes{}, errors.New("refused")
		},
		"挂着": func(ctx context.Context) (market.MarketQuotes, error) {
			<-ctx.Done()
			return market.MarketQuotes{}, ctx.Err()
		},
		"错日": ok("2026-11-19"),
	} {
		t.Run(name, func(t *testing.T) {
			setup(t, day+" 10:30", fake{tencent: tencent, eastmoney: ok(day)}, nil)
			start := time.Now()
			q, st := Get(context.Background())
			if q.AsOf[:10] != day || st.Error != "" || time.Since(start) > Spec().Budget {
				t.Fatalf("asOf=%s err=%q took=%s", q.AsOf, st.Error, time.Since(start))
			}
		})
	}
}

// 收盘定稿后：实际用到的原始返回存进输入列、结果存库；换一个进程断网重启，读存档并能看出是哪天。
func TestSettledQuotesArchiveRawAndReadOffline(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	recorded := 0
	tencent := func(ctx context.Context) (market.MarketQuotes, error) {
		if _, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
			recorded++
			return []byte(`v_sh600000="..."`), nil
		}); err != nil {
			return market.MarketQuotes{}, err
		}
		return quotesOn(day), nil
	}
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: ok(day)}, store)
	if q, st := Get(context.Background()); q.AsOf[:10] != day || st.Error != "" || recorded != 1 {
		t.Fatalf("settled online read: %+v %+v recorded=%d", q, st, recorded)
	}
	if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: "raw.quotes.tencent", Date: day, Params: rawKey("sh600000")}); !ok || !rec.Finalized {
		t.Fatalf("raw response not archived: %+v %v", rec, ok)
	}
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("offline")
	}
	setup(t, day+" 22:00", fake{tencent: down, eastmoney: down}, store)
	q, st := Get(context.Background())
	if ov := market.OverviewFrom(q, st); ov.Date != day || ov.Stale || len(q.Rows) != 1 {
		t.Fatalf("offline restart: date=%s stale=%v rows=%d err=%q", ov.Date, ov.Stale, len(q.Rows), st.Error)
	}
}

// 定稿日来源回了盘中半截、别的日子、缺行或活跃标的缺换手率/市值的快照：不算完整、不存库，它的原始返回也不写进输入列（下次 Refresh/重启可重取补齐）。
func TestSettledDayRejectsIntradayWrongDayAndPartialSnapshots(t *testing.T) {
	const day = "2026-11-20"
	price := 20.0
	vol := 1000.0
	turn := 6.0
	mv := 1e11
	for name, change := range map[string]func(*market.MarketQuotes){
		"盘中半截": func(q *market.MarketQuotes) { q.AsOf = day + " 14:30:00" },
		"错日":   func(q *market.MarketQuotes) { q.AsOf = "2026-11-19 15:00:00" },
		"缺行":   func(q *market.MarketQuotes) { q.Warning = "腾讯缺 120 只" },
		"缺换手率": func(q *market.MarketQuotes) {
			q.Rows[0].Price = &price
			q.Rows[0].Volume = &vol
			q.Rows[0].FloatMV = &mv
			q.Rows[0].TotalMV = &mv
			q.Rows[0].Turnover = nil
		},
		"缺流通市值": func(q *market.MarketQuotes) {
			q.Rows[0].Price = &price
			q.Rows[0].Volume = &vol
			q.Rows[0].Turnover = &turn
			q.Rows[0].TotalMV = &mv
			q.Rows[0].FloatMV = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))
			bad := func(ctx context.Context) (market.MarketQuotes, error) {
				if _, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
					return []byte(`v_sh600000="..."`), nil
				}); err != nil {
					return market.MarketQuotes{}, err
				}
				q := quotesOn(day)
				change(&q)
				return q, nil
			}
			down := func(context.Context) (market.MarketQuotes, error) {
				return market.MarketQuotes{}, errors.New("refused")
			}
			setup(t, day+" 20:00", fake{tencent: bad, eastmoney: down}, store)
			defaultResolver().Resolve(context.Background(), resolve.Key{Date: day})
			if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: DatasetID, Date: day}); ok && rec.Finalized {
				t.Fatalf("%s snapshot must not be finalized: %+v", name, rec)
			}
			if _, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: "raw.quotes.tencent", Date: day, Params: rawKey("sh600000")}); ok {
				t.Fatal("raw response of a non-close snapshot must not be kept")
			}
		})
	}
}

// 修复前存下的坏原始返回（没核对过）：用它算不出完整结果时跳过本地重新在线取，取到完整的就替换掉。
func TestBadStoredRawResponseIsRefetchedAndReplaced(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	_, _ = sources.Cache().Get(context.Background(), "quotes.tencent", day, "sh600000", true,
		func(context.Context) ([]byte, error) { return []byte("bad"), nil }, nil)
	online := 0
	tencent := func(ctx context.Context) (market.MarketQuotes, error) {
		body, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
			online++
			return []byte("good"), nil
		})
		if err != nil {
			return market.MarketQuotes{}, err
		}
		q := quotesOn(day)
		if string(body) == "bad" {
			q.AsOf = day + " 10:00:00"
		}
		return q, nil
	}
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("refused")
	}
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, store)
	if env := defaultResolver().Resolve(context.Background(), resolve.Key{Date: day}); env.Status != contract.StatusOK || online != 1 {
		t.Fatalf("bad cache must be refetched online: status=%s online=%d issues=%v", env.Status, online, env.Issues)
	}
	body, err := sources.Cache().Get(resolve.WithOffline(context.Background()), "quotes.tencent", day, "sh600000", true, nil, nil)
	if err != nil || string(body) != "good" {
		t.Fatalf("stored raw after refetch: %q %v", body, err)
	}
}

// 本地旧返回直接解析失败也要在线重取替换；离线重算（历史读取）时坏返回不触发联网。
func TestUnparsableStoredRawIsRefetchedButNeverOffline(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	_, _ = sources.Cache().Get(context.Background(), "quotes.tencent", day, "sh600000", true,
		func(context.Context) ([]byte, error) { return []byte("garbage"), nil }, nil)
	online := 0
	tencent := func(ctx context.Context) (market.MarketQuotes, error) {
		body, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
			online++
			return []byte("good"), nil
		})
		if err != nil {
			return market.MarketQuotes{}, err
		}
		if string(body) != "good" {
			return market.MarketQuotes{}, errors.New("解析失败")
		}
		return quotesOn(day), nil
	}
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("refused")
	}
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, store)
	r := defaultResolver()
	if _, ok := r.Cached(context.Background(), resolve.Key{Date: day}); ok || online != 0 {
		t.Fatalf("offline recompute must not go online: ok=%v online=%d", ok, online)
	}
	if env := r.Resolve(context.Background(), resolve.Key{Date: day}); env.Status != contract.StatusOK || online != 1 {
		t.Fatalf("unparsable cache must be refetched: status=%s online=%d", env.Status, online)
	}
	if body, err := sources.Cache().Get(resolve.WithOffline(context.Background()), "quotes.tencent", day, "sh600000", true, nil, nil); err != nil || string(body) != "good" {
		t.Fatalf("stored raw: %q %v", body, err)
	}
}

// rawKey 与 resolve.RawCache 的请求摘要一致（sha1 十六进制）。
func rawKey(k string) string {
	sum := sha1.Sum([]byte(k))
	return hex.EncodeToString(sum[:])
}

// 补到新字段不得丢掉旧档已有字段（SQLite 持久化验证）：
// 首轮量比=2.5、缺涨速；强刷补到涨速=1.8、但新响应缺量比 -> 合并后两项均保留，原始缓存不被退化覆盖，重启后读 SQLite 仍两项齐全。
func TestForceRefreshMergesDistinctMissingFieldsOnSQLiteAndPersists(t *testing.T) {
	const day = "2026-11-20"
	conn := testsupport.TempDB(t)
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	t.Cleanup(sources.Use(store))

	f64 := func(v float64) *float64 { return &v }
	stage := 1
	calls := 0
	tencent := func(ctx context.Context) (market.MarketQuotes, error) {
		rawBody := "raw_v1_with_volratio"
		if stage >= 2 {
			rawBody = "raw_v2_missing_volratio"
		}
		if _, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
			calls++
			return []byte(rawBody), nil
		}); err != nil {
			return market.MarketQuotes{}, err
		}
		row := market.MarketSnapshotRow{
			Code:  "sh600000",
			Name:  "浦发银行",
			Price: f64(10.0), Open: f64(9.9), High: f64(10.1), Low: f64(9.8), PE: f64(12),
			PreClose:  f64(9.8),
			ChangePct: f64(2.04),
			Volume:    f64(10000),
			Turnover:  f64(3.2),
			FloatMV:   f64(2e11),
			TotalMV:   f64(2.5e11),
			AsOf:      day + " 15:00:00",
		}
		if stage == 1 {
			row.VolumeRatio = f64(2.5)
			row.Speed = nil
		} else {
			row.VolumeRatio = nil
			row.Speed = f64(1.8)
		}
		return market.MarketQuotes{
			Rows:     []market.MarketSnapshotRow{row},
			AsOf:     day + " 15:00:00",
			Universe: 1,
		}, nil
	}
	down := func(context.Context) (market.MarketQuotes, error) { return market.MarketQuotes{}, errors.New("unused") }
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, store)

	// 第 1 轮：定稿（量比=2.5，缺涨速）
	q1, st1 := Get(context.Background())
	if st1.Error != "" || len(q1.Rows) != 1 || q1.Rows[0].VolumeRatio == nil || *q1.Rows[0].VolumeRatio != 2.5 || q1.Rows[0].Speed != nil {
		t.Fatalf("round 1 unexpected: q=%+v st=%+v", q1, st1)
	}

	// 第 2 轮：强制刷新（新响应补到涨速=1.8，但缺量比）-> 合并后两项都齐全
	stage = 2
	q2, st2 := Refresh(context.Background())
	if st2.Error != "" || len(q2.Rows) != 1 {
		t.Fatalf("round 2 unexpected: q=%+v st=%+v", q2, st2)
	}
	if q2.Rows[0].VolumeRatio == nil || *q2.Rows[0].VolumeRatio != 2.5 || q2.Rows[0].Speed == nil || *q2.Rows[0].Speed != 1.8 {
		t.Fatalf("round 2 must keep VolumeRatio=2.5 AND add Speed=1.8, got %+v", q2.Rows[0])
	}
	if calls != 2 {
		t.Fatalf("expected 2 provider fetches, got %d", calls)
	}

	// 校验原始缓存未被退化覆盖
	rawStored, err := sources.Cache().Get(resolve.WithOffline(context.Background()), "quotes.tencent", day, "sh600000", true, nil, nil)
	if err != nil || string(rawStored) != "raw_v1_with_volratio" {
		t.Fatalf("verified raw cache must not be overwritten by field-losing refresh: raw=%q err=%v", rawStored, err)
	}

	// 模拟重启（新建解析器读同一个 SQLite store，上游禁用）：读到合并后的完整定稿（量比=2.5 且 涨速=1.8）
	setup(t, day+" 21:00", fake{tencent: down, eastmoney: down}, store)
	q3, st3 := Get(context.Background())
	if st3.Error != "" || st3.Stale || len(q3.Rows) != 1 {
		t.Fatalf("restart read failed: q=%+v st=%+v", q3, st3)
	}
	if q3.Rows[0].VolumeRatio == nil || *q3.Rows[0].VolumeRatio != 2.5 || q3.Rows[0].Speed == nil || *q3.Rows[0].Speed != 1.8 {
		t.Fatalf("after SQLite restart both VolumeRatio=2.5 and Speed=1.8 must persist, got %+v", q3.Rows[0])
	}
}

// 离线约束优先于强刷：写入定稿后调用 quotes.Refresh(WithOffline(ctx))（包括同进程与重启后），绝不再触发上游请求；
// 盘中离线调用 Refresh 同样不触发上游请求。
func TestOfflineRefreshNeverCallsUpstream(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	calls := 0
	tencent := func(context.Context) (market.MarketQuotes, error) {
		calls++
		return quotesOn(day), nil
	}
	down := func(context.Context) (market.MarketQuotes, error) { return market.MarketQuotes{}, errors.New("unused") }
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, store)

	// 先写入定稿（上游调用 1 次）
	q1, st1 := Get(context.Background())
	if st1.Error != "" || len(q1.Rows) != 1 || calls != 1 {
		t.Fatalf("initial settled fetch failed: q=%+v st=%+v calls=%d", q1, st1, calls)
	}

	// 同进程离线强刷：不得再次调用上游
	q2, st2 := Refresh(resolve.WithOffline(context.Background()))
	if st2.Error != "" || len(q2.Rows) != 1 || calls != 1 {
		t.Fatalf("offline Refresh must not call upstream in same process: calls=%d st=%+v", calls, st2)
	}

	// 重启后离线强刷：直接命中 Store 定稿，上游调用仍为 1
	setup(t, day+" 21:00", fake{tencent: tencent, eastmoney: down}, store)
	q3, st3 := Refresh(resolve.WithOffline(context.Background()))
	if st3.Error != "" || len(q3.Rows) != 1 || calls != 1 {
		t.Fatalf("offline Refresh after restart must not call upstream: calls=%d st=%+v", calls, st3)
	}

	// 盘中空库离线强刷：同样不得调用上游
	liveCalls := 0
	liveFetch := func(context.Context) (market.MarketQuotes, error) {
		liveCalls++
		return quotesOn(day), nil
	}
	setup(t, day+" 10:30", fake{tencent: liveFetch, eastmoney: down}, resolve.NewMemStore())
	_, _ = Refresh(resolve.WithOffline(context.Background()))
	if liveCalls != 0 {
		t.Fatalf("offline live Refresh must never invoke upstream, got calls=%d", liveCalls)
	}
}

// 逐股时点校验（SQLite 持久化验证）：
// 1. 旧档确认收盘价=25、换手=7%，强刷整批标收盘但该股仍是 14:30 价格=19 -> 合并保留旧档收盘价 25，重启后仍读 25；
// 2. 空库首次整批标收盘但含 14:30 个股 -> 拒绝定稿，不把盘中价冻结进 Store。
func TestForceRefreshNeverOverwritesConfirmedCloseRowWithIntradayRow(t *testing.T) {
	const day = "2026-11-20"
	oldTDX := sources.TDXFetch
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		return nil, errors.New("tdx disabled in unit test")
	}
	t.Cleanup(func() { sources.TDXFetch = oldTDX })
	conn := testsupport.TempDB(t)
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	t.Cleanup(sources.Use(store))

	f64 := func(v float64) *float64 { return &v }
	stage := 1
	tencent := func(ctx context.Context) (market.MarketQuotes, error) {
		if stage == 1 {
			return market.MarketQuotes{
				AsOf:     day + " 15:00:00",
				Universe: 1,
				Rows: []market.MarketSnapshotRow{
					{
						Code: "sh600000", Name: "浦发银行",
						Open: f64(24.2), High: f64(25.2), Low: f64(24.0),
						Price: f64(25.0), PE: f64(12), PreClose: f64(24.0), ChangePct: f64(4.17),
						Volume: f64(10000), Turnover: f64(7.0), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
						AsOf: day + " 15:00:00",
					},
				},
			}, nil
		}
		// 第 2 轮：整批标 15:00:00，但该股仍是 14:30:00 价格 19、缺换手率
		return market.MarketQuotes{
			AsOf:     day + " 15:00:00",
			Universe: 1,
			Rows: []market.MarketSnapshotRow{
				{
					Code: "sh600000", Name: "浦发银行",
					Open: f64(24.0), High: f64(24.2), Low: f64(18.8),
					Price: f64(19.0), PE: f64(12), PreClose: f64(24.0), ChangePct: f64(-20.83),
					Volume: f64(8000), Turnover: nil, FloatMV: f64(2e11), TotalMV: f64(2.5e11),
					AsOf: day + " 14:30:00",
				},
			},
		}, nil
	}
	down := func(context.Context) (market.MarketQuotes, error) { return market.MarketQuotes{}, errors.New("unused") }
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, store)

	// 第 1 轮写入确认收盘价 25
	q1, st1 := Get(context.Background())
	if st1.Error != "" || len(q1.Rows) != 1 || q1.Rows[0].Price == nil || *q1.Rows[0].Price != 25.0 {
		t.Fatalf("round 1 close price mismatch: q=%+v st=%+v", q1, st1)
	}

	// 第 2 轮强刷返回盘中行 19：合并必须保留旧档收盘价 25、时点 15:00:00
	stage = 2
	q2, st2 := Refresh(context.Background())
	if st2.Error != "" || len(q2.Rows) != 1 || q2.Rows[0].Price == nil || *q2.Rows[0].Price != 25.0 || q2.Rows[0].AsOf != day+" 15:00:00" {
		t.Fatalf("intraday row MUST NOT overwrite confirmed close price 25: q=%+v st=%+v", q2, st2)
	}

	// 模拟重启读 SQLite：仍读到收盘价 25
	setup(t, day+" 21:00", fake{tencent: down, eastmoney: down}, store)
	q3, st3 := Get(context.Background())
	if st3.Error != "" || len(q3.Rows) != 1 || q3.Rows[0].Price == nil || *q3.Rows[0].Price != 25.0 {
		t.Fatalf("after SQLite restart close price must stay 25, got q=%+v st=%+v", q3, st3)
	}

	// 空库直接收到「整批标收盘但个股 14:30」：不得定稿
	emptyStore := resolve.NewMemStore()
	setup(t, day+" 20:00", fake{tencent: tencent, eastmoney: down}, emptyStore)
	defaultResolver().Resolve(context.Background(), resolve.Key{Date: day})
	if rec, ok, _ := emptyStore.Get(context.Background(), resolve.Key{Dataset: DatasetID, Date: day}); ok && rec.Finalized {
		t.Fatalf("batch containing 14:30 intraday row must not be finalized: %+v", rec)
	}
}

// 离线空库接入正式 universe.Get：无论盘中还是盘后定稿时段，离线强刷对证券名单与行情上游调用均为 0 次，直接返回缺数据。
func TestOfflineEmptyStoreNeverCallsUniverseOrQuotesUpstream(t *testing.T) {
	const day = "2026-11-20"
	for _, tc := range []struct {
		name string
		at   string
	}{
		{name: "盘中空库", at: day + " 10:30"},
		{name: "盘后空库", at: day + " 20:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))

			universeCalls := 0
			quotesCalls := 0
			clk := testkit.ResolveClock(testkit.At(tc.at), testkit.Calendar{})

			uRes := universe.NewResolver(clk, store, func(context.Context, string) ([]market.UniverseSecurity, error) {
				universeCalls++
				return []market.UniverseSecurity{{Code: "600000", Market: "sh"}}, nil
			})
			uRes.Breaker = resolve.NewBreaker()
			t.Cleanup(universe.Use(uRes))

			qRes := NewResolver(clk, store, universe.Get, func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error) {
				quotesCalls++
				return quotesOn(day), nil
			})
			qRes.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(qRes))

			q, st := Refresh(resolve.WithOffline(context.Background()))
			if universeCalls != 0 || quotesCalls != 0 {
				t.Fatalf("%s offline Refresh must not call upstream: universe=%d quotes=%d", tc.name, universeCalls, quotesCalls)
			}
			if len(q.Rows) != 0 || st.Error == "" {
				t.Fatalf("%s offline empty store must return missing-data error: rows=%d st=%+v", tc.name, len(q.Rows), st)
			}
		})
	}
}

// 逐股时点校验同时覆盖新数据写入与旧定稿读取（SQLite 持久化验证）：
// 1. 11 月 19 日的错日个股行混入 11 月 20 日收盘批：不得定稿，重启后也不按正常行情返回；
// 2. 上一版已写入的同 Basis 定稿记录里含 14:30 盘中行：离线读取不得按正常定稿放行，在线读取自动重取并覆盖修复 SQLite。
func TestSettledRejectsWrongDayRowAndLegacyBadFinalizedRecordOnSQLite(t *testing.T) {
	const day = "2026-11-20"
	f64 := func(v float64) *float64 { return &v }
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("offline")
	}

	t.Run("错日个股行不进入收盘定稿", func(t *testing.T) {
		conn := testsupport.TempDB(t)
		store := resolve.NewGormStore(func() *gorm.DB { return conn })
		t.Cleanup(sources.Use(store))

		wrongDayRow := func(context.Context) (market.MarketQuotes, error) {
			return market.MarketQuotes{
				AsOf:     day + " 15:00:00",
				Universe: 2,
				Rows: []market.MarketSnapshotRow{
					{
						Code: "sh600000", Name: "浦发银行",
						Price: f64(10.0), PE: f64(12), PreClose: f64(9.8), ChangePct: f64(2.04),
						Volume: f64(10000), Turnover: f64(3.2), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
						AsOf: day + " 15:00:00",
					},
					{
						Code: "sz000001", Name: "平安银行",
						Price: f64(12.0), PE: f64(12), PreClose: f64(11.8), ChangePct: f64(1.69),
						Volume: f64(8000), Turnover: f64(2.1), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
						AsOf: "2026-11-19 15:00:00", // 错日个股行！
					},
				},
			}, nil
		}
		setup(t, day+" 20:00", fake{tencent: wrongDayRow, eastmoney: down}, store)
		env := defaultResolver().Resolve(context.Background(), resolve.Key{Date: day})
		if env.Status == contract.StatusOK {
			t.Fatalf("batch with 2026-11-19 row must not be StatusOK: %+v", env)
		}
		if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: DatasetID, Date: day}); ok && rec.Finalized {
			t.Fatalf("batch with 2026-11-19 row must not be finalized in SQLite: %+v", rec)
		}

		// 重启且断网：不得按正常完好行情返回
		setup(t, day+" 21:00", fake{tencent: down, eastmoney: down}, store)
		_, st := Get(resolve.WithOffline(context.Background()))
		if !st.Stale || st.Error == "" {
			t.Fatalf("restarted offline read of unfinalized wrong-day batch must flag stale+error, got %+v", st)
		}
	})

	t.Run("同Basis旧定稿含14:30盘中行不被放行且在线自动修复", func(t *testing.T) {
		conn := testsupport.TempDB(t)
		store := resolve.NewGormStore(func() *gorm.DB { return conn })
		t.Cleanup(sources.Use(store))

		// 直接向 SQLite 写入上一版同 Basis 的坏定稿（含 14:30 盘中行）
		badLegacy := market.MarketQuotes{
			AsOf:     day + " 15:00:00",
			Universe: 1,
			Rows: []market.MarketSnapshotRow{
				{
					Code: "sh600000", Name: "浦发银行",
					Price: f64(19.0), PE: f64(12), PreClose: f64(20.0), ChangePct: f64(-5.0),
					Volume: f64(8000), Turnover: f64(5.0), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
					AsOf: day + " 14:30:00",
				},
			},
		}
		payload, err := json.Marshal(badLegacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Put(context.Background(), resolve.Record{
			Key:       resolve.Key{Dataset: DatasetID, Date: day},
			Payload:   payload,
			Status:    contract.StatusOK,
			Provider:  SourceTencent,
			Basis:     Basis, // 与当前版本完全相同的 Basis
			AsOf:      day + " 15:00:00",
			FetchedAt: day + " 16:00:00",
			Finalized: true,
		}); err != nil {
			t.Fatal(err)
		}

		// 1. 离线读取：不得当作正常定稿放行；r.Cached 亦须拒绝
		setup(t, day+" 20:00", fake{tencent: down, eastmoney: down}, store)
		if _, ok := defaultResolver().Cached(context.Background(), resolve.Key{Date: day}); ok {
			t.Fatalf("Cached must reject legacy same-Basis finalized record with 14:30 row")
		}
		_, stOff := Get(resolve.WithOffline(context.Background()))
		if !stOff.Stale || stOff.Error == "" {
			t.Fatalf("offline Get must reject legacy same-Basis finalized 14:30 row (not normal OK), got %+v", stOff)
		}

		// 2. 在线读取：自动穿透旧坏定稿、重取 15:00 收盘价 25 并覆盖修复 SQLite
		repairedCalls := 0
		goodClose := func(context.Context) (market.MarketQuotes, error) {
			repairedCalls++
			return market.MarketQuotes{
				AsOf:     day + " 15:00:00",
				Universe: 1,
				Rows: []market.MarketSnapshotRow{
					{
						Code: "sh600000", Name: "浦发银行",
						Open: f64(20.5), High: f64(25.5), Low: f64(20.2),
						Price: f64(25.0), PE: f64(12), PreClose: f64(20.0), ChangePct: f64(25.0),
						Volume: f64(12000), Turnover: f64(7.0), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
						AsOf: day + " 15:00:00",
					},
				},
			}, nil
		}
		setup(t, day+" 20:05", fake{tencent: goodClose, eastmoney: down}, store)
		qRep, stRep := Get(context.Background())
		if stRep.Error != "" || stRep.Stale || repairedCalls != 1 || len(qRep.Rows) != 1 || *qRep.Rows[0].Price != 25.0 {
			t.Fatalf("online Get must repair legacy bad finalized record: calls=%d q=%+v st=%+v", repairedCalls, qRep, stRep)
		}

		// 3. 修复后重启离线读取：SQLite 已被 25 覆盖，直接正常返回且不调上游
		setup(t, day+" 21:00", fake{tencent: down, eastmoney: down}, store)
		qAfter, stAfter := Get(resolve.WithOffline(context.Background()))
		if stAfter.Error != "" || stAfter.Stale || len(qAfter.Rows) != 1 || *qAfter.Rows[0].Price != 25.0 || qAfter.Rows[0].AsOf != day+" 15:00:00" {
			t.Fatalf("restarted read after repair must return clean 25: q=%+v st=%+v", qAfter, stAfter)
		}
	})
}

// 生产时钟（resolve.MarketCalendar）配合 resolve.WithOffline(ctx)：
// 从确定交易日第一步就走本地离线日历，绝不触发可联网的 market.TradingDayLookup，且名单与行情上游调用均为 0 次。
func TestOfflineWithProductionClockNeverCallsOnlineCalendar(t *testing.T) {
	const day = "2026-11-20"
	oldLookup := market.TradingDayLookup
	calendarCalls := 0
	market.TradingDayLookup = func(time.Time) (bool, string, error) {
		calendarCalls++
		return true, "", nil
	}
	t.Cleanup(func() { market.TradingDayLookup = oldLookup })

	for _, tc := range []struct {
		name string
		at   string
	}{
		{name: "盘中生产时钟", at: day + " 10:30"},
		{name: "盘后生产时钟", at: day + " 20:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calendarCalls = 0
			universeCalls := 0
			quotesCalls := 0
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))

			fixed := testkit.At(tc.at)
			prodClock := resolve.Clock{
				Now:      fixed.Now,
				Calendar: resolve.MarketCalendar{}, // 生产可联网日历
				Location: market.TradingLocation,
			}

			uRes := universe.NewResolver(prodClock, store, func(context.Context, string) ([]market.UniverseSecurity, error) {
				universeCalls++
				return []market.UniverseSecurity{{Code: "600000", Market: "sh"}}, nil
			})
			uRes.Breaker = resolve.NewBreaker()
			t.Cleanup(universe.Use(uRes))

			qRes := NewResolver(prodClock, store, universe.Get, func(context.Context, []market.UniverseSecurity, string) (market.MarketQuotes, error) {
				quotesCalls++
				return quotesOn(day), nil
			})
			qRes.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(qRes))

			ctx := resolve.WithOffline(context.Background())
			_, _ = Refresh(ctx)
			_, _ = Get(ctx)
			if calendarCalls != 0 || universeCalls != 0 || quotesCalls != 0 {
				t.Fatalf("%s offline calls must all be 0: calendar=%d universe=%d quotes=%d",
					tc.name, calendarCalls, universeCalls, quotesCalls)
			}
		})
	}
}

// 离线空库查询绝不能让在线行情源/名单源熔断：
// 连续 4 次离线查空库后（超过 3 次熔断阈值），不推进时钟立刻切回在线刷新，健康上游必须立刻响应且不被跳过。
func TestOfflineEmptyStoreNeverTripsOnlineCircuitBreaker(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	clk := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	breaker := resolve.NewBreaker()

	universeCalls := 0
	uRes := universe.NewResolver(clk, store, func(context.Context, string) ([]market.UniverseSecurity, error) {
		universeCalls++
		list := make([]market.UniverseSecurity, 0, 4500)
		for i := range 1500 {
			list = append(list,
				market.UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "sh"},
				market.UniverseSecurity{Code: fmt.Sprintf("00%04d", i), Market: "sz"},
				market.UniverseSecurity{Code: fmt.Sprintf("92%04d", i), Market: "bj"},
			)
		}
		return list, nil
	})
	uRes.Breaker = breaker
	t.Cleanup(universe.Use(uRes))

	quotesCalls := 0
	qRes := NewResolver(clk, store, universe.Get, func(_ context.Context, _ []market.UniverseSecurity, source string) (market.MarketQuotes, error) {
		if source != market.QuotesSourceTencent {
			return market.MarketQuotes{}, errors.New("unused backup")
		}
		quotesCalls++
		return quotesOn(day), nil
	})
	qRes.Breaker = breaker
	t.Cleanup(Use(qRes))

	// 连续 4 次离线查空库（超过 3 次熔断阈值）
	offCtx := resolve.WithOffline(context.Background())
	for i := 0; i < 4; i++ {
		_, _ = Refresh(offCtx)
	}
	if universeCalls != 0 || quotesCalls != 0 {
		t.Fatalf("offline reads must not call upstream: universe=%d quotes=%d", universeCalls, quotesCalls)
	}

	// 不推进时钟，立刻切回在线刷新：健康上游必须立刻被调用并返回正常数据
	q, st := Refresh(context.Background())
	if quotesCalls != 1 || universeCalls != 1 {
		t.Fatalf("healthy online providers were tripped by offline cache misses: universe=%d quotes=%d st=%+v",
			universeCalls, quotesCalls, st)
	}
	if st.Error != "" || st.Stale || len(q.Rows) != 1 {
		t.Fatalf("online refresh after offline misses failed: rows=%d st=%+v", len(q.Rows), st)
	}
}

// W1 升级回归：当前 code-v3 的完整定稿可用；旧代码口径、14:30 盘中行均拒绝。
// LatestDatedSnapshot 跳过坏日回退到更早完整日，SettledOn 不得复用旧 Basis。
func TestLatestDatedSnapshotCompatibleWithProdBasisAndSkipsInvalidFinalized(t *testing.T) {
	const legacyBasis = "全市场行情：沪深京 A 股 + 顶栏五个指数，同一轮同一来源；涨跌家数、中位数、分布、榜单由行情现算"
	const prodBasis = legacyBasis + "+code-v3"
	if Basis != prodBasis {
		t.Fatalf("quotes.Basis drifted from production stock.db basis: got %q", Basis)
	}

	conn := testsupport.TempDB(t)
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	t.Cleanup(sources.Use(store))

	f64 := func(v float64) *float64 { return &v }
	goodDay := "2026-11-20"
	badDay := "2026-11-23"

	goodPayload, _ := json.Marshal(market.MarketQuotes{
		AsOf:     goodDay + " 15:00:00",
		Provider: SourceTencent,
		Universe: 1,
		Rows: []market.MarketSnapshotRow{
			{
				Code: "sh600000", Name: "浦发银行",
				Price: f64(10.0), Open: f64(9.9), High: f64(10.1), Low: f64(9.8), PE: f64(12), PreClose: f64(9.8), ChangePct: f64(2.04),
				Volume: f64(10000), Turnover: f64(16.25), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
				AsOf: goodDay + " 15:00:00",
			},
		},
	})
	badPayload, _ := json.Marshal(market.MarketQuotes{
		AsOf:     badDay + " 15:00:00",
		Provider: SourceTencent,
		Universe: 1,
		Rows: []market.MarketSnapshotRow{
			{
				Code: "sh600000", Name: "浦发银行",
				Price: f64(11.0), PE: f64(12), PreClose: f64(10.0), ChangePct: f64(10.0),
				Volume: f64(10000), Turnover: f64(21.41), FloatMV: f64(2e11), TotalMV: f64(2.5e11),
				AsOf: badDay + " 14:30:00", // 盘中行，不应被放行
			},
		},
	})

	for _, rec := range []resolve.Record{
		{
			Key: resolve.Key{Dataset: DatasetID, Date: goodDay}, Payload: goodPayload,
			Status: contract.StatusOK, Provider: SourceTencent, Basis: prodBasis,
			AsOf: goodDay + " 15:00:00", FetchedAt: goodDay + " 16:00:00", Finalized: true,
		},
		{
			Key: resolve.Key{Dataset: DatasetID, Date: badDay}, Payload: badPayload,
			Status: contract.StatusOK, Provider: SourceTencent, Basis: prodBasis,
			AsOf: badDay + " 15:00:00", FetchedAt: badDay + " 16:00:00", Finalized: true,
		},
	} {
		if err := store.Put(context.Background(), rec); err != nil {
			t.Fatal(err)
		}
	}

	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("offline")
	}
	setup(t, "2026-11-24 10:30", fake{tencent: down, eastmoney: down}, store)

	// LatestDatedSnapshot 必须跳过含 14:30 行的 11-23，命中完整的 11-20 正式库定稿
	q, st, ok := LatestDatedSnapshot(resolve.WithOffline(context.Background()), []string{"turnover", "float_mv", "total_mv"})
	if !ok || !st.Stale || q.AsOf != goodDay+" 15:00:00" || len(q.Rows) != 1 || q.Rows[0].Turnover == nil || *q.Rows[0].Turnover != 16.25 {
		t.Fatalf("LatestDatedSnapshot must skip bad 11-23 and return clean 11-20, got ok=%v st=%+v q=%+v", ok, st, q)
	}

	// SettledOn 同样拒绝含 14:30 行的 11-23，接受完整的 11-20
	if _, _, okBad := SettledOn(resolve.WithOffline(context.Background()), badDay); okBad {
		t.Fatalf("SettledOn must reject bad finalized record %s", badDay)
	}
	qGood, _, okGood := SettledOn(resolve.WithOffline(context.Background()), goodDay)
	if !okGood || qGood.AsOf != goodDay+" 15:00:00" || *qGood.Rows[0].Turnover != 16.25 {
		t.Fatalf("SettledOn must return clean finalized %s, got ok=%v q=%+v", goodDay, okGood, qGood)
	}
}

func TestSettledQuotesRejectPreCodeUnificationBasis(t *testing.T) {
	const legacyBasis = "全市场行情：沪深京 A 股 + 顶栏五个指数，同一轮同一来源；涨跌家数、中位数、分布、榜单由行情现算"
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	payload, err := json.Marshal(quotesOn(day))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), resolve.Record{
		Key: resolve.Key{Dataset: DatasetID, Date: day}, Payload: payload,
		Status: contract.StatusOK, Provider: SourceTencent, Basis: legacyBasis,
		AsOf: day + " 15:00:00", FetchedAt: day + " 16:00:00", Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	setup(t, "2026-11-24 10:30", fake{}, store)
	if _, _, ok := SettledOn(resolve.WithOffline(t.Context()), day); ok {
		t.Fatal("pre-unification result must not be reused after stock filtering changed")
	}
}

func TestW3QuoteUnitsAndCoverage(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-30"}, Settlement: resolve.Settled}
	r := market.MarketSnapshotRow{Code: "sh688981", Price: f(135.68), Open: f(133.08), High: f(139.98), Low: f(131.63), Volume: f(894725.85), Amount: f(12111030000), Turnover: f(4.47), FloatMV: f(2714.41e8), TotalMV: f(11617.52e8), ChangePct: f(0.94), PE: f(136.09), AsOf: "2026-11-30 15:30:57"}
	q := market.MarketQuotes{Rows: []market.MarketSnapshotRow{r}, AsOf: r.AsOf, Provider: SourceTencent, Universe: 1}
	if !validate(req, q).Complete {
		t.Fatal("physical sample rejected")
	}
	q.Rows[0].Volume = f(*r.Volume * 100)
	v := validate(req, q)
	found := false
	for _, issue := range v.Issues {
		if issue.Code == "quotes_unit_mismatch" {
			found = true
		}
	}
	if v.Complete || !found {
		t.Fatal("100x STAR volume not caught")
	}
	q.Rows[0] = r
	q.Rows[0].Volume = f(0)
	vZeroVol := validate(req, q)
	if vZeroVol.Complete {
		t.Fatal("zero volume with positive amount must fail physical unit check")
	}
	q.Rows[0] = r
	q.Rows[0].PE = nil
	if validate(req, q).Complete {
		t.Fatal("zero PE coverage")
	}
	q.Rows[0] = r
	q.Rows[0].AsOf = ""
	if validate(req, q).Complete {
		t.Fatal("zero timestamp coverage")
	}
	q.Provider = SourceTDX
	q.Rows[0].PE = nil
	if !validate(req, q).Complete {
		t.Fatal("TDX valuation exemption lost")
	}
	for _, field := range []string{"pe_ttm", "pe_static", "pb", "dividend_yield", "list_date", "main_net", "unknown"} {
		if screeningFieldsPresent(make([]market.MarketSnapshotRow, 10), []string{field}) {
			t.Fatal(field)
		}
	}
	rows := make([]market.MarketSnapshotRow, 10)
	rows[0].PE = f(1)
	if screeningFieldsPresent(rows, []string{"pe_ttm"}) {
		t.Fatal("single row coverage")
	}
	for i := 0; i < 5; i++ {
		rows[i].PE = f(0)
	}
	if !screeningFieldsPresent(rows, []string{"pe_ttm"}) {
		t.Fatal("50 percent coverage")
	}
}
