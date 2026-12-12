package resolve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"gorm.io/gorm"
)

type sample struct {
	N        int  `json:"n"`
	Complete bool `json:"complete"`
	Empty    bool `json:"empty"`
}

func spec() resolve.DatasetSpec[sample] {
	return resolve.DatasetSpec[sample]{
		ID: "sample", Basis: "测试口径", FinalizeAfter: 10 * time.Minute,
		LiveTTL: func(resolve.Phase) time.Duration { return time.Minute },
		Budget:  400 * time.Millisecond, Lead: 60 * time.Millisecond,
		Validate: func(_ resolve.Request, v sample) resolve.Verdict {
			if v.N < 0 {
				return resolve.Verdict{Usable: false}
			}
			return resolve.Verdict{Usable: true, Complete: v.Complete, Empty: v.Empty}
		},
	}
}

func ok(n int) func(resolve.Request) (sample, resolve.Meta, error) {
	return func(resolve.Request) (sample, resolve.Meta, error) {
		return sample{N: n, Complete: true}, resolve.Meta{FetchedAt: "t"}, nil
	}
}

func fail(resolve.Request) (sample, resolve.Meta, error) {
	return sample{}, resolve.Meta{}, errors.New("boom")
}

type harness struct {
	clock *testkit.Clock
	store *resolve.MemStore
	r     *resolve.Resolver[sample]
}

func newHarness(at string, cal testkit.Calendar, providers ...resolve.Provider[sample]) harness {
	c := testkit.At(at)
	st := resolve.NewMemStore()
	r := resolve.New(spec(), testkit.ResolveClock(c, cal), st, 0, providers...)
	r.Breaker = resolve.NewBreaker()
	return harness{clock: c, store: st, r: r}
}

// 2026-11-20 是周五，2026-11-21/22 周末，2026-11-23 周一。
const friday = "2026-11-20"

func TestLiveDraftIsExcludedFromHistory(t *testing.T) {
	for _, name := range []string{"mem", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
					return sample{N: 1}, resolve.Meta{}, nil
				}}
				h := newHarness(friday+" 10:30", testkit.Calendar{}, p)
				if name == "sqlite" {
					conn := testsupport.TempDB(t)
					h.r.Store = resolve.NewGormStore(func() *gorm.DB { return conn })
				}
				ctx := t.Context()
				const previous = "2026-11-19"
				const older = "2026-11-18"
				key := resolve.Key{Date: friday, Subject: "index"}
				testkit.Put(t, h.r.Store, resolve.Key{Dataset: h.r.Spec.ID, Date: older, Subject: key.Subject}, sample{N: 9, Complete: true}, "src", h.r.Spec.Basis)
				partial := h.r.Resolve(ctx, resolve.Key{Date: previous, Subject: key.Subject})
				if partial.Status != contract.StatusPartial {
					t.Fatalf("expected a settled partial observation: %+v", partial)
				}
				live := h.r.Resolve(ctx, key)
				synctest.Wait()
				if rec, found, err := h.r.Store.Get(ctx, live.Key); err != nil || found {
					t.Fatalf("closing Get exposed an intraday draft: %+v, found=%t, err=%v", rec, found, err)
				}
				draft, found, err := h.r.Store.GetDraft(ctx, live.Key)
				if err != nil || !found || draft.Finalized || !draft.IntradayDraft {
					t.Fatalf("live draft = %+v, found=%t, err=%v", draft, found, err)
				}
				draft.Key = partial.Key
				if err := h.r.Store.Put(ctx, draft); err != nil {
					t.Fatal(err)
				}
				dates := []string{older, previous, friday}
				many, err := h.r.Store.Many(ctx, live.Key.Dataset, key.Subject, "", dates)
				if err != nil || len(many) != 2 || !many[older].Finalized || many[previous].Finalized || many[previous].Status != contract.StatusPartial {
					t.Fatalf("Many = %+v, err=%v", many, err)
				}
				stored, missing := h.r.StoredSubject(ctx, key.Subject, dates)
				if len(stored) != 2 || stored[older].Value.N != 9 || stored[older].Status != contract.StatusOK || stored[previous].Status != contract.StatusPartial || !reflect.DeepEqual(missing, []string{previous, friday}) {
					t.Fatalf("StoredSubject = %+v, missing=%v", stored, missing)
				}
				listed, err := h.r.Store.(resolve.StoredDateLister).ListDates(ctx, live.Key.Dataset, key.Subject, "", friday, 1)
				if err != nil || !reflect.DeepEqual(listed, []string{previous}) {
					t.Fatalf("ListDates = %v, err=%v", listed, err)
				}
			})
		})
	}
}

func TestLiveDraftFallbackAfterOfflineRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := testsupport.TempDB(t)
		newStore := func() resolve.Store { return resolve.NewGormStore(func() *gorm.DB { return conn }) }
		const previous = "2026-11-19"
		const asOf = friday + " 10:29:58"

		up := true
		p := &testkit.Provider[sample]{ID: "live"}
		p.Reply = func(req resolve.Request) (sample, resolve.Meta, error) {
			if !up {
				return fail(req)
			}
			return sample{N: p.Calls(), Complete: true}, resolve.Meta{AsOf: asOf, FetchedAt: friday + " 10:30:00"}, nil
		}
		h := newHarness(friday+" 10:30", testkit.Calendar{}, p)
		h.r.Store = newStore()
		key := resolve.Key{Subject: "index", Params: "full"}
		pastKey := resolve.Key{Dataset: h.r.Spec.ID, Subject: key.Subject, Params: key.Params, Date: previous}
		if err := h.r.Store.Put(t.Context(), resolve.Record{Key: pastKey, Basis: h.r.Spec.Basis,
			Payload: []byte(`{"n":8,"complete":true}`), Status: contract.StatusOK, Finalized: true,
			AsOf: previous + " 15:00:00", FetchedAt: previous + " 16:00:00"}); err != nil {
			t.Fatal(err)
		}

		ctx := t.Context()
		first := h.r.Resolve(ctx, key)
		synctest.Wait()
		h.clock.Advance(time.Second)
		memo := h.r.Resolve(resolve.WithForceRefresh(ctx), key)
		up = false
		failed := h.r.Resolve(resolve.WithForceRefresh(ctx), key)
		offline := resolve.WithOffline(ctx)
		callsWhileOnline := p.Calls()
		if env := h.r.Resolve(offline, key); env.Status != memo.Status || env.Layer != resolve.LayerMemo ||
			env.Value != memo.Value || env.FetchedAt != memo.FetchedAt || env.AsOf != memo.AsOf {
			t.Fatalf("fresh offline memo = %+v, original = %+v", env, memo)
		}
		h.clock.Advance(time.Minute)
		for _, env := range []resolve.Envelope[sample]{
			failed, h.r.Resolve(offline, key),
		} {
			if env.Status != contract.StatusStale || env.Layer != resolve.LayerStale || env.Value.N != 2 ||
				env.AsOf != memo.AsOf || env.FetchedAt != memo.FetchedAt {
				t.Fatalf("memo fallback = %+v", env)
			}
		}

		restarted := resolve.New(h.r.Spec, h.r.Clock, newStore(), 0, p)
		restarted.Breaker = resolve.NewBreaker()
		if env := restarted.Resolve(offline, key); env.Status != contract.StatusStale || env.Layer != resolve.LayerStale ||
			env.Value.N != 1 || env.Key != first.Key || env.AsOf != first.AsOf || env.FetchedAt != first.FetchedAt {
			t.Fatalf("draft fallback after restart = %+v, original = %+v", env, first)
		}
		h.clock.Set("2026-11-23 10:30")
		for _, date := range []string{"", "2026-11-23"} {
			if env := restarted.Resolve(offline, resolve.Key{Date: date, Subject: key.Subject, Params: key.Params}); env.Status != contract.StatusUnavailable || env.Key.Date != "2026-11-23" {
				t.Fatalf("Resolve crossed the requested date %q: %+v", date, env)
			}
		}
		if env, ok := restarted.LatestStored(offline, key); !ok || env.Key != pastKey || env.Value.N != 8 {
			t.Fatalf("explicit latest archive = %+v, found=%t", env, ok)
		}
		if p.Calls() != callsWhileOnline {
			t.Fatalf("offline queries called source: before=%d, after=%d", callsWhileOnline, p.Calls())
		}
	})
}

func TestSettledResultReplacesLiveDraft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := testsupport.TempDB(t)
		p := &testkit.Provider[sample]{ID: "src", Reply: func(req resolve.Request) (sample, resolve.Meta, error) {
			if req.Settlement == resolve.Settled {
				return ok(2)(req)
			}
			if req.Phase == resolve.PhaseClosing {
				return ok(3)(req)
			}
			return ok(1)(req)
		}}
		h := newHarness(friday+" 14:55", testkit.Calendar{}, p)
		h.r.Store = resolve.NewGormStore(func() *gorm.DB { return conn })
		ctx := t.Context()
		live := h.r.Resolve(ctx, resolve.Key{Date: friday})
		synctest.Wait()
		draft, ok, err := h.r.Store.GetDraft(ctx, live.Key)
		if err != nil || !ok || draft.Finalized || live.Value.N != 1 {
			t.Fatalf("before close: live=%+v, row=%+v, found=%t, err=%v", live, draft, ok, err)
		}
		h.clock.Set(friday + " 15:05")
		if closing := h.r.Resolve(ctx, live.Key); closing.Value.N != 3 || closing.Layer != resolve.LayerLive || p.Calls() != 2 {
			t.Fatalf("expected a new closing observation: %+v, calls=%d", closing, p.Calls())
		}
		synctest.Wait()
		if rec, ok, err := h.r.Store.GetDraft(ctx, live.Key); err != nil || !ok || rec.Finalized || string(rec.Payload) != `{"n":3,"complete":true,"empty":false}` {
			t.Fatalf("closing observation did not update its draft: %+v, found=%t, err=%v", rec, ok, err)
		}
		h.clock.Set(friday + " 15:10")
		final := h.r.Resolve(ctx, live.Key)
		if rec, ok, err := h.r.Store.Get(ctx, live.Key); err != nil || !ok || !rec.Finalized || final.Value.N != 2 {
			t.Fatalf("after close: final=%+v, row=%+v, found=%t, err=%v", final, rec, ok, err)
		}
		stored, missing := h.r.Stored(ctx, []string{friday})
		if len(missing) != 0 || stored[friday].Value.N != 2 || stored[friday].Layer != resolve.LayerFrozen {
			t.Fatalf("history after close = %+v, missing=%v", stored, missing)
		}
	})
}

type draftWriteStore struct {
	resolve.Store
	release <-chan struct{}
	writes  chan error
}

func (s draftWriteStore) Put(ctx context.Context, rec resolve.Record) error {
	<-s.release
	err := s.Store.Put(ctx, rec)
	s.writes <- err
	return err
}

func TestMarketQuoteDraftWritesAreThrottledAndAsync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		spec := quotes.Spec()
		if spec.DraftWriteInterval != time.Minute {
			t.Fatalf("quotes.market draft interval = %v, want 60s", spec.DraftWriteInterval)
		}
		clock := testkit.At(friday + " 10:30")
		conn := testsupport.TempDB(t)
		store := resolve.NewGormStore(func() *gorm.DB { return conn })
		release := make(chan struct{})
		defer func() {
			select {
			case <-release:
			default:
				close(release)
			}
		}()
		observed := draftWriteStore{Store: store, release: release, writes: make(chan error, 16)}
		p := &testkit.Provider[market.MarketQuotes]{ID: "quotes"}
		p.Reply = func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			price := float64(p.Calls())
			change := 0.0
			at := clock.Now().Format(time.DateTime)
			rows := make([]market.MarketSnapshotRow, 5500)
			for i := range rows {
				rows[i] = market.MarketSnapshotRow{Code: fmt.Sprintf("sz%06d", i+1), Price: &price, ChangePct: &change, AsOf: at}
			}
			return market.MarketQuotes{Rows: rows, Universe: len(rows), AsOf: at}, resolve.Meta{AsOf: at, FetchedAt: at}, nil
		}
		r := resolve.New(spec, testkit.ResolveClock(clock, testkit.Calendar{}), observed, 0, p)
		ctx := resolve.WithForceRefresh(t.Context())
		var last resolve.Envelope[market.MarketQuotes]
		for i := 0; i < 6; i++ {
			last = r.Resolve(ctx, resolve.Key{})
			if last.Status != contract.StatusOK || p.Calls() != i+1 {
				t.Fatalf("refresh %d was blocked or reused: status=%s, calls=%d", i, last.Status, p.Calls())
			}
			clock.Advance(10 * time.Second)
		}
		close(release)
		synctest.Wait()
		if len(observed.writes) != 1 {
			t.Fatalf("writes before throttle elapsed = %d, want 1", len(observed.writes))
		}
		if err := <-observed.writes; err != nil {
			t.Fatalf("initial SQLite draft write: %v", err)
		}
		last = r.Resolve(ctx, resolve.Key{})
		synctest.Wait()
		if len(observed.writes) != 1 {
			t.Fatalf("writes at throttle boundary = %d, want 1", len(observed.writes))
		}
		if err := <-observed.writes; err != nil {
			t.Fatalf("replacement SQLite draft write: %v", err)
		}
		rec, found, err := store.GetDraft(ctx, last.Key)
		if err != nil || !found || rec.Finalized || rec.FetchedAt != last.FetchedAt {
			t.Fatalf("latest draft = %+v, found=%t, err=%v", rec, found, err)
		}
		var persisted market.MarketQuotes
		if err := json.Unmarshal(rec.Payload, &persisted); err != nil || len(persisted.Rows) != 5500 ||
			persisted.Rows[0].Price == nil || *persisted.Rows[0].Price != 7 {
			t.Fatalf("replacement payload: rows=%d, err=%v", len(persisted.Rows), err)
		}
	})
}

func TestResolveCallerCancellationKeepsSharedSourceHealthy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &testkit.Provider[sample]{ID: "primary", Delay: 250 * time.Millisecond, Reply: ok(7)}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		h.r.Breaker.Threshold = 1

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := make(chan resolve.Envelope[sample], 1)
		second := make(chan resolve.Envelope[sample], 1)
		go func() { first <- h.r.Resolve(ctx, resolve.Key{Date: friday}) }()
		synctest.Wait()
		go func() { second <- h.r.Resolve(t.Context(), resolve.Key{Date: "20261120"}) }()
		synctest.Wait()

		cancel()
		synctest.Wait()
		select {
		case env := <-first:
			if env.Status != contract.StatusUnavailable || len(env.Issues) != 1 || env.Issues[0].Code != "request_cancelled" {
				t.Errorf("cancelled caller got %+v", env)
			}
		default:
			t.Error("cancelled caller still blocked")
		}
		if !h.r.Breaker.Allow(p.ID, h.clock.Now()) {
			t.Error("caller cancellation opened the source breaker")
		}
		if env := <-second; env.Status != contract.StatusOK || env.Value.N != 7 || p.Calls() != 1 {
			t.Fatalf("shared source result=%+v, calls=%d", env, p.Calls())
		}
	})
}

func TestCommitAfterCallerTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan resolve.CommitEvent, 4)
		t.Cleanup(resolve.SetOnCommit(func(ev resolve.CommitEvent) { events <- ev }))
		p := &testkit.Provider[sample]{ID: "primary", Delay: 300 * time.Millisecond, Reply: ok(7)}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		key := resolve.Key{Subject: "BK0475", Params: "test"}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if env := h.r.Resolve(ctx, key); env.Status != contract.StatusUnavailable || env.Issues[0].Code != "request_cancelled" {
			t.Fatalf("caller result = %+v", env)
		}
		time.Sleep(250 * time.Millisecond)
		synctest.Wait()
		select {
		case ev := <-events:
			if ev.Dataset != "sample" || ev.Subject != key.Subject || ev.Params != key.Params || ev.Date != friday ||
				ev.Layer != resolve.LayerLive || ev.Status != contract.StatusOK || ev.FetchedAt != "t" || ev.Version <= 0 {
				t.Fatalf("commit = %+v", ev)
			}
		default:
			t.Fatal("shared fetch did not commit")
		}
		start := time.Now()
		if env := h.r.Resolve(t.Context(), key); env.Value.N != 7 || p.Calls() != 1 || time.Since(start) >= 5*time.Millisecond {
			t.Fatalf("cached result = %+v, calls=%d", env, p.Calls())
		}
	})
}

func TestExpiredLiveMemoRefreshesInBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan resolve.CommitEvent, 4)
		t.Cleanup(resolve.SetOnCommit(func(ev resolve.CommitEvent) { events <- ev }))
		p := &testkit.Provider[sample]{ID: "primary", Delay: 300 * time.Millisecond}
		p.Reply = func(req resolve.Request) (sample, resolve.Meta, error) { return ok(p.Calls())(req) }
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		key := resolve.Key{Date: friday}
		h.r.Resolve(t.Context(), key)
		first := <-events
		h.clock.Advance(2 * time.Minute)
		start := time.Now()
		for range 8 {
			if env := h.r.Resolve(t.Context(), key); env.Value.N != 1 || env.Status != contract.StatusOK || env.Layer != resolve.LayerMemo {
				t.Fatalf("expired memo = %+v", env)
			}
		}
		if time.Since(start) >= 20*time.Millisecond {
			t.Fatal("expired memo waited for refresh")
		}
		updated := <-events
		if env := h.r.Resolve(t.Context(), key); env.Value.N != 2 || p.Calls() != 2 || updated.Version <= first.Version {
			t.Fatalf("refreshed memo = %+v, calls=%d, commits=%+v, %+v", env, p.Calls(), first, updated)
		}
	})
}

func TestWithFreshWaitsForSharedExpiredRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &testkit.Provider[sample]{ID: "primary", Delay: 300 * time.Millisecond}
		p.Reply = func(req resolve.Request) (sample, resolve.Meta, error) { return ok(p.Calls())(req) }
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		key := resolve.Key{Date: friday}

		first := h.r.Resolve(t.Context(), key)
		if first.Value.N != 1 || p.Calls() != 1 {
			t.Fatalf("initial resolve = %+v, calls=%d", first, p.Calls())
		}
		// 未过期 memo：即使带 WithFresh 也直接复用当前同阶段观测，不重复回源。
		if warm := h.r.Resolve(resolve.WithFresh(t.Context()), key); warm.Value.N != 1 || p.Calls() != 1 {
			t.Fatalf("warm fresh resolve = %+v, calls=%d", warm, p.Calls())
		}

		// 过期后：默认读者立即拿到旧值（SWR），带 WithFresh 的采集者等待同一轮 singleflight 刷新完成。
		h.clock.Advance(2 * time.Minute)
		readerStart := time.Now()
		stale := h.r.Resolve(t.Context(), key)
		if stale.Value.N != 1 || stale.Status != contract.StatusOK || time.Since(readerStart) >= 20*time.Millisecond {
			t.Fatalf("default reader = %+v elapsed=%v", stale, time.Since(readerStart))
		}
		freshStart := time.Now()
		fresh := h.r.Resolve(resolve.WithFresh(t.Context()), key)
		if fresh.Value.N != 2 || fresh.Status != contract.StatusOK || p.Calls() != 2 || time.Since(freshStart) < 250*time.Millisecond {
			t.Fatalf("fresh collector = %+v calls=%d elapsed=%v", fresh, p.Calls(), time.Since(freshStart))
		}
	})
}

type failingStore struct{ *resolve.MemStore }

func (failingStore) Put(context.Context, resolve.Record) error { return errors.New("write failure") }

type failFirstDraftStore struct {
	*resolve.MemStore
	calls int
}

func (s *failFirstDraftStore) Put(ctx context.Context, rec resolve.Record) error {
	s.calls++
	if s.calls == 1 {
		return errors.New("temporary write failure")
	}
	return s.MemStore.Put(ctx, rec)
}

func TestFailedDraftWriteCanRetryWithinInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(friday+" 10:30", testkit.Calendar{}, &testkit.Provider[sample]{ID: "src", Reply: ok(1)})
		h.r.Store = &failFirstDraftStore{MemStore: h.store}
		ctx := resolve.WithForceRefresh(t.Context())
		key := resolve.Key{Date: friday}
		h.r.Resolve(ctx, key)
		synctest.Wait()
		second := h.r.Resolve(ctx, key)
		synctest.Wait()
		if rec, found, err := h.store.GetDraft(ctx, second.Key); err != nil || !found || rec.Finalized {
			t.Fatalf("draft was not retried: %+v, found=%t, err=%v", rec, found, err)
		}
	})
}

func TestFailedStoreWriteDoesNotCommitOrFreeze(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan resolve.CommitEvent, 4)
		t.Cleanup(resolve.SetOnCommit(func(ev resolve.CommitEvent) { events <- ev }))
		p := &testkit.Provider[sample]{ID: "primary", Reply: ok(7)}
		h := newHarness("2026-11-20 15:30", testkit.Calendar{}, p)
		h.r.Store = failingStore{h.store}
		for range 2 {
			if env := h.r.Resolve(t.Context(), resolve.Key{}); env.Layer != resolve.LayerLive || env.Value.N != 7 {
				t.Fatalf("uncached result = %+v", env)
			}
		}
		synctest.Wait()
		if len(events) != 0 || p.Calls() != 2 {
			t.Fatalf("failed writes emitted %d commits, source calls=%d", len(events), p.Calls())
		}
	})
}

func TestLatestStoredDoesNotResolveOrReturnIncompleteRecords(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "primary", Reply: fail}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{Unknown: true}, p)
	payload, err := json.Marshal(sample{N: 7, Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	records := []resolve.Record{
		{Key: resolve.Key{Date: "2026-10-30"}, Basis: h.r.Spec.Basis, Status: contract.StatusOK, Finalized: true, Payload: payload, Provider: "archived", FetchedAt: "2026-10-30 17:00:00"},
		{Key: resolve.Key{Date: "2026-11-18"}, Basis: "older basis", Status: contract.StatusOK, Finalized: true, Payload: payload},
		{Key: resolve.Key{Date: "2026-11-19"}, Basis: h.r.Spec.Basis, Status: contract.StatusOK, Payload: payload},
		{Key: resolve.Key{Date: "2026-11-20"}, Basis: h.r.Spec.Basis, Status: contract.StatusEmpty, Finalized: true, Payload: payload},
		{Key: resolve.Key{Date: "2026-11-23"}, Basis: h.r.Spec.Basis, Status: contract.StatusOK, Finalized: true, Payload: payload},
	}
	for _, rec := range records {
		rec.Key.Dataset = h.r.Spec.ID
		if err := h.store.Put(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	h.r.Store = resolve.ReadOnly(h.store)
	got, ok := h.r.LatestStored(ctx, resolve.Key{Date: friday})
	if !ok || got.Key.Date != "2026-10-30" || got.Value.N != 7 || got.Provider != "archived" ||
		got.FetchedAt != "2026-10-30 17:00:00" || got.Layer != resolve.LayerFrozen || p.Calls() != 0 {
		t.Fatalf("archive=%+v found=%v provider calls=%d", got, ok, p.Calls())
	}
}

func TestLiveUsesPrimaryAndMemoizesWithinTTL(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "primary", Reply: ok(1)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
	env := h.r.Resolve(context.Background(), resolve.Key{})
	if env.Status != contract.StatusOK || env.Provider != "primary" || env.Layer != resolve.LayerLive || env.Key.Date != friday {
		t.Fatalf("live: %+v", env)
	}
	h.r.Resolve(context.Background(), resolve.Key{})
	if p.Calls() != 1 {
		t.Fatalf("memo not used: %d calls", p.Calls())
	}
}

func TestClosingDoesNotReuseContinuousMemo(t *testing.T) {
	primary := &testkit.Provider[sample]{ID: "primary"}
	primary.Reply = func(req resolve.Request) (sample, resolve.Meta, error) {
		if req.Settlement == resolve.Live {
			return ok(primary.Calls())(req)
		}
		return fail(req)
	}
	h := newHarness("2026-11-20 14:59", testkit.Calendar{}, primary)
	h.clock.Advance(55 * time.Second)
	key := resolve.Key{Date: friday}
	if env := h.r.Resolve(t.Context(), key); env.Status != contract.StatusOK || env.Value.N != 1 {
		t.Fatalf("pre-close observation = %+v", env)
	}

	h.clock.Advance(10 * time.Second)
	if env := h.r.Resolve(t.Context(), key); env.Status != contract.StatusOK || env.Value.N != 2 || primary.Calls() != 2 {
		t.Fatalf("closing observation = %+v, provider calls = %d, want a fresh observation", env, primary.Calls())
	}
}

func TestClosingDoesNotJoinContinuousFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &testkit.Provider[sample]{ID: "primary", Delay: time.Millisecond, Reply: ok(1)}
		h := newHarness("2026-11-20 14:59", testkit.Calendar{}, p)
		h.clock.Advance(55 * time.Second)
		key := resolve.Key{Date: friday}
		continuous := make(chan resolve.Envelope[sample], 1)
		closing := make(chan resolve.Envelope[sample], 1)
		go func() { continuous <- h.r.Resolve(t.Context(), key) }()
		synctest.Wait()

		h.clock.Advance(10 * time.Second)
		go func() { closing <- h.r.Resolve(t.Context(), key) }()
		synctest.Wait()

		if calls := p.Calls(); calls != 2 {
			t.Errorf("closing joined a pre-close flight, provider calls = %d, want 2", calls)
		}
		before, after := <-continuous, <-closing
		if before.Status != contract.StatusOK || after.Status != contract.StatusOK {
			t.Fatalf("pre-close observation=%+v closing observation=%+v", before, after)
		}
	})
}

func TestFetchCrossingFinalizationDoesNotStoreClosingObservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &testkit.Provider[sample]{ID: "primary", Delay: 2 * time.Millisecond}
		p.Reply = func(req resolve.Request) (sample, resolve.Meta, error) {
			if req.Settlement == resolve.Settled {
				return ok(2)(req)
			}
			return ok(1)(req)
		}
		h := newHarness("2026-11-20 15:09", testkit.Calendar{}, p)
		h.clock.Advance(55 * time.Second)
		key := resolve.Key{Date: friday}
		closing := make(chan resolve.Envelope[sample], 1)
		settled := make(chan resolve.Envelope[sample], 1)
		go func() { closing <- h.r.Resolve(t.Context(), key) }()
		synctest.Wait()

		h.clock.Advance(10 * time.Second)
		time.Sleep(time.Millisecond)
		go func() { settled <- h.r.Resolve(t.Context(), key) }()
		synctest.Wait()

		draft := <-closing
		if draft.Status != contract.StatusOK || draft.Value.N != 1 {
			t.Fatalf("request started before finalization = %+v", draft)
		}
		if rec, found, err := h.store.Get(t.Context(), draft.Key); err != nil || found {
			t.Fatalf("request started before finalization wrote to Store: %+v, found=%t, err=%v", rec, found, err)
		}
		final := <-settled
		if final.Status != contract.StatusOK || final.Value.N != 2 {
			t.Fatalf("request started after finalization = %+v", final)
		}
		fresh := newHarness("2026-11-20 15:10", testkit.Calendar{}, p)
		fresh.r.Store = h.store
		if out := fresh.r.Resolve(t.Context(), key); out.Layer != resolve.LayerFrozen || out.Value.N != 2 || p.Calls() != 2 {
			t.Fatalf("expected settled result from Store, got %+v, provider calls = %d", out, p.Calls())
		}
	})
}

func TestFailedPrimaryStartsBackupImmediately(t *testing.T) {
	primary := &testkit.Provider[sample]{ID: "primary", Priority: 0, Reply: fail}
	backup := &testkit.Provider[sample]{ID: "backup", Priority: 1, Reply: ok(2)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, backup, primary)
	start := time.Now()
	env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	if env.Provider != "backup" || env.Value.N != 2 {
		t.Fatalf("backup not used: %+v", env)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("waited for lead after a failure: %s", time.Since(start))
	}
	if len(env.Tried) != 2 || env.Tried[0].Outcome != "error" || env.Tried[1].Outcome != "ok" {
		t.Fatalf("tried: %+v", env.Tried)
	}
}

func TestSlowPrimaryHedgesButKeepsPriority(t *testing.T) {
	primary := &testkit.Provider[sample]{ID: "primary", Delay: 150 * time.Millisecond, Reply: ok(1)}
	backup := &testkit.Provider[sample]{ID: "backup", Priority: 1, Reply: ok(2)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, primary, backup)
	env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	if env.Provider != "primary" || backup.Calls() != 1 {
		t.Fatalf("hedge/priority: provider=%s backupCalls=%d", env.Provider, backup.Calls())
	}
}

func TestPrimaryOverBudgetFallsBackToArrivedBackup(t *testing.T) {
	primary := &testkit.Provider[sample]{ID: "primary", Delay: 2 * time.Second, Reply: ok(1)}
	backup := &testkit.Provider[sample]{ID: "backup", Priority: 1, Reply: ok(2)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, primary, backup)
	start := time.Now()
	env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	if env.Provider != "backup" {
		t.Fatalf("budget fallback: %+v", env)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("exceeded budget: %s", time.Since(start))
	}
}

func TestPartialWaitsForCompleteThenKeepsPartial(t *testing.T) {
	partial := &testkit.Provider[sample]{ID: "partial", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		return sample{N: 1}, resolve.Meta{}, nil
	}}
	complete := &testkit.Provider[sample]{ID: "complete", Priority: 1, Reply: ok(9)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, partial, complete)
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Provider != "complete" || env.Status != contract.StatusOK {
		t.Fatalf("complete not preferred: %+v", env)
	}
	broken := &testkit.Provider[sample]{ID: "complete", Priority: 1, Reply: fail}
	h = newHarness("2026-11-20 10:30", testkit.Calendar{}, partial, broken)
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Provider != "partial" || env.Status != contract.StatusPartial {
		t.Fatalf("partial not kept: %+v", env)
	}
}

func TestBreakerSkipsDeadSourceWithoutWaiting(t *testing.T) {
	dead := &testkit.Provider[sample]{ID: "dead", Reply: fail}
	alive := &testkit.Provider[sample]{ID: "alive", Priority: 1, Reply: ok(3)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{}, dead, alive)
	for i := 0; i < 3; i++ {
		h.r.ResetMemo()
		h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	}
	h.r.ResetMemo()
	env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	if dead.Calls() != 3 || env.Tried[0].Outcome != "skipped:breaker" || env.Provider != "alive" {
		t.Fatalf("breaker: calls=%d tried=%+v", dead.Calls(), env.Tried)
	}
	h.clock.Advance(3 * time.Minute)
	h.r.ResetMemo()
	h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	if dead.Calls() != 4 {
		t.Fatalf("breaker did not half-open after cooldown: %d", dead.Calls())
	}
}

func TestSettledIsFetchedOnceThenFrozen(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "src", Reply: ok(5)}
	h := newHarness("2026-11-23 10:30", testkit.Calendar{}, p)
	first := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	second := h.r.Resolve(context.Background(), resolve.Key{Date: "20261120"})
	if first.Layer != resolve.LayerLive || second.Layer != resolve.LayerFrozen || second.Value.N != 5 || p.Calls() != 1 {
		t.Fatalf("settled: first=%+v second=%+v calls=%d", first, second, p.Calls())
	}
}

func TestPartialSettledIsNotFinalizedAndIsUpgraded(t *testing.T) {
	n := 0
	p := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		n++
		return sample{N: n, Complete: n > 1}, resolve.Meta{}, nil
	}}
	h := newHarness("2026-11-23 10:30", testkit.Calendar{}, p)
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Status != contract.StatusPartial {
		t.Fatalf("first: %+v", env)
	}
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Status != contract.StatusOK || env.Value.N != 2 {
		t.Fatalf("not upgraded: %+v", env)
	}
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Layer != resolve.LayerFrozen || p.Calls() != 2 {
		t.Fatalf("not frozen after complete: %+v calls=%d", env, p.Calls())
	}
}

func TestFailedRefreshPreservesLiveMemoAndColdFailureIsUnavailable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := true
		p := &testkit.Provider[sample]{ID: "src", Reply: func(r resolve.Request) (sample, resolve.Meta, error) {
			if up {
				return ok(7)(r)
			}
			return fail(r)
		}}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		h.r.Resolve(context.Background(), resolve.Key{Date: friday})
		up = false
		h.clock.Advance(2 * time.Minute)
		env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
		if env.Status != contract.StatusOK || env.Value.N != 7 || env.Layer != resolve.LayerMemo {
			t.Fatalf("stale: %+v", env)
		}
		synctest.Wait()
		if env := h.r.Resolve(t.Context(), resolve.Key{}); env.Status != contract.StatusOK || env.Value.N != 7 {
			t.Fatalf("failed refresh replaced the good memo: %+v", env)
		}
		cold := newHarness("2026-11-20 10:30", testkit.Calendar{}, &testkit.Provider[sample]{ID: "src", Reply: fail})
		env = cold.r.Resolve(context.Background(), resolve.Key{Date: friday})
		if env.Status != contract.StatusUnavailable || len(env.Issues) == 0 {
			t.Fatalf("unavailable: %+v", env)
		}
	})
}

func TestNonSessionDaysAreEmptyWithoutNetwork(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "src", Reply: ok(1)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{Holidays: map[string]bool{"2026-11-19": true}}, p)
	for _, day := range []string{"2026-11-19", "2026-11-15"} {
		if env := h.r.Resolve(context.Background(), resolve.Key{Date: day}); env.Status != contract.StatusEmpty {
			t.Fatalf("%s: %+v", day, env)
		}
	}
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: "2026-11-27"}); env.Status != contract.StatusUnavailable {
		t.Fatalf("future: %+v", env)
	}
	h.clock.Set("2026-11-20 08:00")
	if env := h.r.Resolve(context.Background(), resolve.Key{Date: friday}); env.Status != contract.StatusEmpty {
		t.Fatalf("before open: %+v", env)
	}
	if p.Calls() != 0 {
		t.Fatalf("network used for non-session days: %d", p.Calls())
	}
}

func TestLatestDayAcrossWeekendAndPreOpen(t *testing.T) {
	cal := testkit.Calendar{}
	cases := map[string]string{
		"2026-11-21 12:00": "2026-11-20", // 周六 → 周五
		"2026-11-23 09:00": "2026-11-20", // 周一盘前 → 上周五
		"2026-11-23 09:20": "2026-11-23", // 周一集合竞价起算今天
		"2026-11-23 16:00": "2026-11-23",
	}
	for at, want := range cases {
		c := testkit.ResolveClock(testkit.At(at), cal)
		if got, err := c.LatestDay(); err != nil || got != want {
			t.Fatalf("%s: got %s err %v, want %s", at, got, err, want)
		}
	}
}

func TestFinalizeBoundary(t *testing.T) {
	cal := testkit.Calendar{}
	c := testkit.At("2026-11-20 15:05")
	clock := testkit.ResolveClock(c, cal)
	if s, _ := clock.SettlementOf(friday, 10*time.Minute); s != resolve.Live {
		t.Fatalf("15:05 should still be live, got %s", s)
	}
	c.Set("2026-11-20 15:11")
	if s, _ := clock.SettlementOf(friday, 10*time.Minute); s != resolve.Settled {
		t.Fatalf("15:11 should be settled, got %s", s)
	}
}

func TestTradingAge(t *testing.T) {
	cal := testkit.Calendar{}
	sat := testkit.ResolveClock(testkit.At("2026-11-21 12:00"), cal)
	if sat.TradingAge("2026-11-20") != 0 || sat.TradingAge("2026-11-19") != 1 {
		t.Fatalf("saturday ages: %d %d", sat.TradingAge("2026-11-20"), sat.TradingAge("2026-11-19"))
	}
	mon := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), cal)
	if mon.TradingAge("2026-11-23") != 0 || mon.TradingAge("2026-11-20") != 1 {
		t.Fatalf("monday ages: %d %d", mon.TradingAge("2026-11-23"), mon.TradingAge("2026-11-20"))
	}
}

func TestCalendarUnknownIsReported(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "src", Reply: ok(1)}
	h := newHarness("2026-11-20 10:30", testkit.Calendar{Unknown: true}, p)
	env := h.r.Resolve(context.Background(), resolve.Key{Date: friday})
	found := false
	for _, it := range env.Issues {
		found = found || it.Code == "calendar_unknown"
	}
	if !found || env.Status != contract.StatusOK {
		t.Fatalf("calendar unknown: %+v", env)
	}
}

func TestStoredAndBackfill(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "src", Reply: ok(4)}
	h := newHarness("2026-11-23 10:30", testkit.Calendar{}, p)
	days := []string{"2026-11-20", "2026-11-19", "2026-11-18"}
	got, missing := h.r.Stored(context.Background(), days)
	if len(got) != 0 || len(missing) != 3 || p.Calls() != 0 {
		t.Fatalf("stored must not hit network: got=%d missing=%v calls=%d", len(got), missing, p.Calls())
	}
	for _, d := range missing {
		h.r.Backfill.Enqueue(resolve.Key{Dataset: "sample", Date: d}, resolve.Key{Dataset: "sample", Date: d})
	}
	h.r.Backfill.Wait()
	got, missing = h.r.Stored(context.Background(), days)
	if len(got) != 3 || len(missing) != 0 || p.Calls() != 3 {
		t.Fatalf("backfill: got=%d missing=%v calls=%d", len(got), missing, p.Calls())
	}
}

func TestErrNotCachedDoesNotTripBreaker(t *testing.T) {
	miss := true
	p := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		if miss {
			return sample{}, resolve.Meta{}, resolve.ErrNotCached
		}
		return sample{N: 7, Complete: true}, resolve.Meta{FetchedAt: "t"}, nil
	}}
	h := newHarness("2026-11-20 15:30", testkit.Calendar{}, p)
	for i := 0; i < 5; i++ {
		env := h.r.Resolve(context.Background(), resolve.Key{Date: "2026-11-18"})
		if env.Status != contract.StatusUnavailable {
			t.Fatalf("attempt %d: want unavailable got %s", i, env.Status)
		}
	}
	miss = false
	env := h.r.Resolve(context.Background(), resolve.Key{Date: "2026-11-20"})
	if env.Status != contract.StatusOK || env.Value.N != 7 {
		t.Fatalf("ErrNotCached must not trip breaker: status=%s val=%+v tried=%+v", env.Status, env.Value, env.Tried)
	}
}

type offlineRawProvider struct {
	id         string
	onlineFail bool
	local      map[string]sample
	netCalls   int
}

func (p *offlineRawProvider) Name() string { return p.id }

func (p *offlineRawProvider) Supports(resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: time.Second, OfflineCache: true}, true
}

func (p *offlineRawProvider) Fetch(ctx context.Context, req resolve.Request) (sample, resolve.Meta, error) {
	if v, ok := p.local[req.Key.Date]; ok {
		return v, resolve.Meta{Provider: p.id, FetchedAt: "2026-11-18 15:20:00"}, nil
	}
	if resolve.Offline(ctx) {
		return sample{}, resolve.Meta{}, resolve.ErrNotCached
	}
	p.netCalls++
	if p.onlineFail {
		return sample{}, resolve.Meta{}, errors.New("upstream down")
	}
	return sample{N: 1, Complete: true}, resolve.Meta{Provider: p.id, FetchedAt: "2026-11-20 15:20:00"}, nil
}

func TestOpenBreakerStillRecomputesFromLocalRawCache(t *testing.T) {
	store := resolve.NewMemStore()
	p := &offlineRawProvider{
		id:         "em",
		onlineFail: true,
		local:      map[string]sample{"2026-11-18": {N: 42, Complete: true}},
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-20 15:30"), testkit.Calendar{})
	r := resolve.New(spec(), clk, store, 0, p)
	r.Breaker = resolve.NewBreaker()

	// 先在 11-20 连续在线失败，把 em 的在线熔断打成打开状态
	for i := 0; i < 4; i++ {
		_ = r.Resolve(context.Background(), resolve.Key{Date: "2026-11-20"})
	}
	if r.Breaker.Allow("em", clk.Now()) {
		t.Fatal("预期 em 在线熔断已打开")
	}

	// 11-18 存一条旧公式版本记录，再升级公式版本走 Resolve：
	// 本地原始返回完整时必须零联网重算，不能被在线熔断拦住。
	testkit.Put(t, store, resolve.Key{Dataset: "sample", Date: "2026-11-18"}, sample{N: 1, Complete: true}, "em", "旧公式")
	netBefore := p.netCalls
	env := r.Resolve(context.Background(), resolve.Key{Date: "2026-11-18"})
	if env.Status != contract.StatusOK || env.Value.N != 42 || env.Basis != r.Spec.Basis || env.FetchedAt != "2026-11-18 15:20:00" {
		t.Fatalf("在线熔断时本地原始返回重算失败：%+v", env)
	}
	if p.netCalls != netBefore {
		t.Fatalf("重算不应触发联网：before=%d after=%d", netBefore, p.netCalls)
	}
}

func TestHedgedPrefersBetterPartialCandidate(t *testing.T) {
	s := spec()
	s.Prefer = func(_ resolve.Request, candidate, current sample) bool {
		return candidate.N > current.N
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-20 15:30"), testkit.Calendar{})
	p1 := &testkit.Provider[sample]{
		ID: "p1", Priority: 1,
		Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			return sample{N: 10, Complete: false}, resolve.Meta{Provider: "p1"}, nil
		},
	}
	p2 := &testkit.Provider[sample]{
		ID: "p2", Priority: 2,
		Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			return sample{N: 25, Complete: false}, resolve.Meta{Provider: "p2"}, nil
		},
	}
	r := resolve.New(s, clk, nil, 0, p1, p2)
	r.Breaker = resolve.NewBreaker()
	env := r.Resolve(context.Background(), resolve.Key{Date: "2026-11-20"})
	if env.Status != contract.StatusPartial || env.Provider != "p2" || env.Value.N != 25 {
		t.Fatalf("expected better partial candidate p2(25), got %+v", env)
	}
}

type failFirstWriteStore struct {
	resolve.Store
	writeErr error
}

func (s *failFirstWriteStore) Put(ctx context.Context, rec resolve.Record) error {
	if s.writeErr != nil {
		err := s.writeErr
		s.writeErr = nil
		return err
	}
	return s.Store.Put(ctx, rec)
}

func TestSettledWriteFailureIsVisibleAndCanBeRetried(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "primary", Reply: ok(7)}
	h := newHarness("2026-11-20 18:00", testkit.Calendar{}, p)
	h.r.Store = &failFirstWriteStore{Store: h.store, writeErr: errors.New("database is locked")}
	ctx := t.Context()
	key := resolve.Key{Dataset: spec().ID, Date: friday}

	first := h.r.Resolve(ctx, key)
	if first.Status != contract.StatusOK || first.Value.N != 7 || len(first.Issues) != 1 || first.Issues[0].Code != "archive_write_failed" {
		t.Fatalf("usable value must carry the archive error: %+v", first)
	}
	if _, ok, err := h.store.Get(ctx, key); err != nil || ok {
		t.Fatalf("unexpected archive after failed write: ok=%v err=%v", ok, err)
	}

	second := h.r.Resolve(ctx, key)
	rec, ok, err := h.store.Get(ctx, key)
	if second.Status != contract.StatusOK || len(second.Issues) != 0 || p.Calls() != 2 || !ok || !rec.Finalized || err != nil {
		t.Fatalf("next resolve must retry and persist: env=%+v calls=%d ok=%v finalized=%v err=%v", second, p.Calls(), ok, rec.Finalized, err)
	}
}

func TestLatestStoredSkipsInvalidFinalizedRecordAndFallsBackToEarlierValidDay(t *testing.T) {
	h := newHarness("2026-11-24 10:30", testkit.Calendar{})
	ctx := context.Background()

	goodPayload, _ := json.Marshal(sample{N: 42, Complete: true})
	badPayload, _ := json.Marshal(sample{N: 99, Complete: false}) // 旧版同 Basis 写入但未通过当前 Validate.Complete

	if err := h.store.Put(ctx, resolve.Record{
		Key:       resolve.Key{Dataset: spec().ID, Date: "2026-11-20"},
		Payload:   goodPayload,
		Status:    contract.StatusOK,
		Provider:  "primary",
		Basis:     spec().Basis,
		AsOf:      "2026-11-20 15:00:00",
		FetchedAt: "2026-11-20 16:00:00",
		Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.store.Put(ctx, resolve.Record{
		Key:       resolve.Key{Dataset: spec().ID, Date: "2026-11-23"},
		Payload:   badPayload,
		Status:    contract.StatusOK,
		Provider:  "primary",
		Basis:     spec().Basis,
		AsOf:      "2026-11-23 15:00:00",
		FetchedAt: "2026-11-23 16:00:00",
		Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}

	got, ok := h.r.LatestStored(ctx, resolve.Key{Date: "2026-11-24"})
	if !ok || got.Key.Date != "2026-11-20" || got.Value.N != 42 {
		t.Fatalf("LatestStored must skip invalid finalized 11-23 and return valid 11-20, got ok=%v env=%+v", ok, got)
	}
}

func TestReadOnlyStoreSkipsWritesAndMemorizesSettled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan resolve.CommitEvent, 8)
		t.Cleanup(resolve.SetOnCommit(func(ev resolve.CommitEvent) { events <- ev }))

		// 1. Resolve complete with read-only store: zero write failure, zero commit event, in-process settled memo works.
		p := &testkit.Provider[sample]{ID: "primary", Reply: ok(9)}
		h := newHarness("2026-11-20 15:30", testkit.Calendar{}, p)
		h.r.Store = resolve.ReadOnly(h.store)

		first := h.r.Resolve(t.Context(), resolve.Key{Date: friday})
		second := h.r.Resolve(t.Context(), resolve.Key{Date: friday})
		for _, iss := range first.Issues {
			if iss.Code == "store_write_failed" || iss.Code == "archive_write_failed" {
				t.Fatalf("unexpected write failure on read-only store: %+v", first.Issues)
			}
		}
		if first.Status != contract.StatusOK || second.Layer != resolve.LayerFrozen || p.Calls() != 1 {
			t.Fatalf("read-only resolve: first=%+v second=%+v calls=%d", first, second, p.Calls())
		}

		// 2. Resolve partial with read-only store: zero write failure, zero commit event.
		pPart := &testkit.Provider[sample]{ID: "partial-src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			return sample{N: 3, Complete: false}, resolve.Meta{Provider: "partial-src"}, nil
		}}
		hPart := newHarness("2026-11-20 15:30", testkit.Calendar{}, pPart)
		hPart.r.Store = resolve.ReadOnly(hPart.store)
		partEnv := hPart.r.Resolve(t.Context(), resolve.Key{Date: friday})
		if partEnv.Status != contract.StatusPartial {
			t.Fatalf("expected partial, got %+v", partEnv)
		}
		for _, iss := range partEnv.Issues {
			if iss.Code == "store_write_failed" || iss.Code == "archive_write_failed" {
				t.Fatalf("unexpected write failure on read-only partial: %+v", partEnv.Issues)
			}
		}

		// 3. recomputeFromLocal with read-only store: zero write failure, zero commit event, in-process settled memo works.
		raw := &offlineRawProvider{
			id:         "raw",
			onlineFail: true,
			local:      map[string]sample{"2026-11-18": {N: 42, Complete: true}},
		}
		clk := testkit.ResolveClock(testkit.At("2026-11-20 15:30"), testkit.Calendar{})
		memStore := resolve.NewMemStore()
		rLocal := resolve.New(spec(), clk, resolve.ReadOnly(memStore), 0, raw)
		rLocal.Breaker = resolve.NewBreaker()
		rec1 := rLocal.Resolve(t.Context(), resolve.Key{Date: "2026-11-18"})
		rec2 := rLocal.Resolve(t.Context(), resolve.Key{Date: "2026-11-18"})
		if rec1.Status != contract.StatusOK || rec1.Layer != resolve.LayerFrozen || rec1.Value.N != 42 || rec2.Layer != resolve.LayerFrozen {
			t.Fatalf("read-only recompute: rec1=%+v rec2=%+v", rec1, rec2)
		}
		for _, iss := range rec1.Issues {
			if iss.Code == "store_write_failed" || iss.Code == "archive_write_failed" {
				t.Fatalf("unexpected write failure on read-only recompute: %+v", rec1.Issues)
			}
		}

		// 4. Cached with read-only store memorizes complete result in settled map.
		cachedCalls := 0
		pCached := &testkit.Provider[sample]{ID: "offline-src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			cachedCalls++
			return sample{N: 12, Complete: true}, resolve.Meta{Provider: "offline-src"}, nil
		}}
		rCached := resolve.New(spec(), clk, resolve.ReadOnly(resolve.NewMemStore()), 0, pCached)
		c1, ok1 := rCached.Cached(t.Context(), resolve.Key{Date: "2026-11-18"})
		c2, ok2 := rCached.Cached(t.Context(), resolve.Key{Date: "2026-11-18"})
		if !ok1 || !ok2 || c1.Value.N != 12 || c2.Value.N != 12 || cachedCalls != 1 {
			t.Fatalf("read-only cached: ok=(%v,%v) calls=%d c1=%+v", ok1, ok2, cachedCalls, c1)
		}

		synctest.Wait()
		if len(events) != 0 {
			t.Fatalf("read-only store must not emit commit events, got %d", len(events))
		}
	})
}

func TestSettledPartialCooldownDeduplicatesAndUpgrades(t *testing.T) {
	calls := 0
	p := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		calls++
		return sample{N: calls, Complete: calls >= 3}, resolve.Meta{Provider: "src"}, nil
	}}
	s := spec()
	s.SettledPartialTTL = 30 * time.Second
	clock := testkit.At("2026-11-20 15:30")
	store := resolve.NewMemStore()
	r := resolve.New(s, testkit.ResolveClock(clock, testkit.Calendar{}), store, 0, p)
	r.Breaker = resolve.NewBreaker()

	// 1. First settled read returns partial (N=1), not finalized.
	e1 := r.Resolve(context.Background(), resolve.Key{Date: friday})
	if e1.Status != contract.StatusPartial || e1.Value.N != 1 || calls != 1 {
		t.Fatalf("first: %+v calls=%d", e1, calls)
	}
	if rec, ok, _ := store.Get(context.Background(), resolve.Key{Dataset: "sample", Date: friday}); !ok || rec.Finalized {
		t.Fatalf("partial must not be finalized: ok=%v rec=%+v", ok, rec)
	}

	// 2. Within cooldown, normal Resolve reuses cached partial without hitting upstream.
	clock.Advance(10 * time.Second)
	e2 := r.Resolve(context.Background(), resolve.Key{Date: friday})
	if e2.Status != contract.StatusPartial || e2.Value.N != 1 || calls != 1 {
		t.Fatalf("within cooldown should reuse partial: %+v calls=%d", e2, calls)
	}

	// 3. Explicit WithFresh bypasses cooldown and retries upstream.
	e3 := r.Resolve(resolve.WithFresh(context.Background()), resolve.Key{Date: friday})
	if e3.Status != contract.StatusPartial || e3.Value.N != 2 || calls != 2 {
		t.Fatalf("WithFresh should bypass cooldown: %+v calls=%d", e3, calls)
	}

	// 4. After cooldown expires, normal Resolve retries upstream and upgrades to finalized OK.
	clock.Advance(31 * time.Second)
	e4 := r.Resolve(context.Background(), resolve.Key{Date: friday})
	if e4.Status != contract.StatusOK || e4.Value.N != 3 || calls != 3 {
		t.Fatalf("after cooldown should upgrade: %+v calls=%d", e4, calls)
	}
	e5 := r.Resolve(context.Background(), resolve.Key{Date: friday})
	if e5.Layer != resolve.LayerFrozen || e5.Value.N != 3 || calls != 3 {
		t.Fatalf("after upgrade should be frozen: %+v calls=%d", e5, calls)
	}

	// 5. Finalized store record written externally takes precedence even within cooldown.
	r.ResetMemo()
	calls = 0
	p2 := &testkit.Provider[sample]{ID: "src2", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		calls++
		return sample{N: 1, Complete: false}, resolve.Meta{Provider: "src2"}, nil
	}}
	store2 := resolve.NewMemStore()
	r2 := resolve.New(s, testkit.ResolveClock(clock, testkit.Calendar{}), store2, 0, p2)
	r2.Breaker = resolve.NewBreaker()
	if env := r2.Resolve(context.Background(), resolve.Key{Date: friday}); env.Status != contract.StatusPartial || calls != 1 {
		t.Fatalf("initial partial: %+v calls=%d", env, calls)
	}
	testkit.Put(t, store2, resolve.Key{Dataset: "sample", Date: friday}, sample{N: 99, Complete: true}, "ext", s.Basis)
	clock.Advance(5 * time.Second)
	if env := r2.Resolve(context.Background(), resolve.Key{Date: friday}); env.Status != contract.StatusOK || env.Layer != resolve.LayerFrozen || env.Value.N != 99 || calls != 1 {
		t.Fatalf("finalized store record must win during cooldown: %+v calls=%d", env, calls)
	}
}

func TestLatestSessionSnapshotIsProvisionalAfterMidnight(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "session-snapshot", Reply: func(req resolve.Request) (sample, resolve.Meta, error) {
		if req.Age != 1 || !req.LatestSession || req.Settlement != resolve.Live {
			t.Errorf("provider request: %+v", req)
		}
		return ok(42)(req)
	}, Accept: func(req resolve.Request) bool { return req.LatestSession }}
	h := newHarness("2026-11-23 00:01", testkit.Calendar{}, p)
	h.r.Spec.SessionSnapshot = true
	key := resolve.Key{Date: friday}
	for i := 0; i < 2; i++ {
		env := h.r.Resolve(t.Context(), key)
		if env.Status != contract.StatusOK || env.Value.N != 42 || env.Key.Date != friday || p.Calls() != 1 {
			t.Fatalf("pre-open preview=%+v calls=%d", env, p.Calls())
		}
	}
	if env := h.r.Resolve(resolve.WithOffline(t.Context()), key); env.Status != contract.StatusUnavailable {
		t.Fatalf("unproven preview exposed to offline read: %+v", env)
	}
	if _, found := h.r.Cached(t.Context(), key); found {
		t.Fatal("pre-open preview was finalized")
	}
	h.clock.Set("2026-11-23 09:15")
	if env := h.r.Resolve(t.Context(), key); env.Status != contract.StatusUnavailable || p.Calls() != 1 {
		t.Fatalf("older date reused preview: %+v calls=%d", env, p.Calls())
	}
}

func TestSettledPartialCrossDayFallsBackToStaleAndMemoLayer(t *testing.T) {
	fail := false
	p := &testkit.Provider[sample]{ID: "partial-src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		if fail {
			return sample{}, resolve.Meta{}, errors.New("upstream down")
		}
		return sample{N: 3, Complete: false}, resolve.Meta{Provider: "partial-src", AsOf: friday + " 15:00:00"}, nil
	}}
	h := newHarness("2026-11-20 15:30", testkit.Calendar{}, p)
	h.r.Spec.SettledPartialTTL = time.Minute

	first := h.r.Resolve(t.Context(), resolve.Key{Date: friday})
	if first.Status != contract.StatusPartial || first.Layer != resolve.LayerLive || first.Value.N != 3 {
		t.Fatalf("first partial=%+v", first)
	}
	second := h.r.Resolve(t.Context(), resolve.Key{Date: friday})
	if second.Status != contract.StatusPartial || second.Layer != resolve.LayerMemo || second.Value.N != 3 {
		t.Fatalf("second partial within retry window must report LayerMemo: %+v", second)
	}

	// Next day (Saturday) on a cold resolver with upstream failing: must degrade to Friday's stored post-close partial as stale.
	fail = true
	hSat := newHarness("2026-11-21 10:00", testkit.Calendar{}, p)
	hSat.r.Store = h.store
	sat := hSat.r.Resolve(t.Context(), resolve.Key{Date: friday})
	if sat.Status != contract.StatusStale || sat.Layer != resolve.LayerStale || sat.Value.N != 3 || sat.Key.Date != friday {
		t.Fatalf("cross-day query for stored post-close partial must degrade to stale, got %+v", sat)
	}
}

func TestLivePartialDoesNotLockMemoOrDowngradeHealthyDraft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan resolve.CommitEvent, 4)
		t.Cleanup(resolve.SetOnCommit(func(ev resolve.CommitEvent) { events <- ev }))

		complete := false
		var p *testkit.Provider[sample]
		p = &testkit.Provider[sample]{ID: "primary", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			return sample{N: p.Calls(), Complete: complete}, resolve.Meta{Provider: "primary", AsOf: friday + " 10:30:00", FetchedAt: "t"}, nil
		}}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		h.r.Spec.LiveTTL = func(resolve.Phase) time.Duration { return 5 * time.Minute }
		key := resolve.Key{Date: friday}

		// 1. Live partial: does NOT emit commit, absorbs 0ms burst via 1s cooldown, clears Tried on memo hit.
		first := h.r.Resolve(t.Context(), key)
		if first.Status != contract.StatusPartial || first.Layer != resolve.LayerLive || p.Calls() != 1 {
			t.Fatalf("first live partial = %+v calls=%d", first, p.Calls())
		}
		select {
		case ev := <-events:
			t.Fatalf("live partial must not emit commit event: %+v", ev)
		default:
		}
		burst := h.r.Resolve(t.Context(), key)
		if burst.Status != contract.StatusPartial || burst.Layer != resolve.LayerMemo || p.Calls() != 1 || len(burst.Tried) != 0 {
			t.Fatalf("same-instant burst should hit partial cooldown with cleared Tried: %+v calls=%d", burst, p.Calls())
		}
		synctest.Wait()

		// 2. Retry after 2s (< 5m LiveTTL, > 1s partial cooldown) penetrates and recovers StatusOK!
		complete = true
		h.clock.Advance(2 * time.Second)
		recovered := h.r.Resolve(t.Context(), key)
		if recovered.Status != contract.StatusOK || recovered.Layer != resolve.LayerLive || p.Calls() != 2 {
			t.Fatalf("2s retry must penetrate partial cooldown and recover OK: %+v calls=%d", recovered, p.Calls())
		}
		<-events
		synctest.Wait()

		// 3. Subsequent degraded partial on BypassMemo must NOT overwrite healthy memo or downgrade complete draft.
		complete = false
		degraded := h.r.Resolve(resolve.WithBypassMemo(t.Context()), key)
		if degraded.Status != contract.StatusPartial || p.Calls() != 3 {
			t.Fatalf("bypass memo should re-fetch: %+v calls=%d", degraded, p.Calls())
		}
		synctest.Wait()
		cached := h.r.Resolve(t.Context(), key)
		if cached.Status != contract.StatusOK || cached.Layer != resolve.LayerMemo || cached.Value.N != 2 || len(cached.Tried) != 0 {
			t.Fatalf("degraded live partial must not overwrite healthy memo: %+v", cached)
		}
		rec, found, err := h.store.GetDraft(t.Context(), recovered.Key)
		if err != nil || !found {
			t.Fatalf("draft lookup: found=%v err=%v", found, err)
		}
		var persisted sample
		if err := json.Unmarshal(rec.Payload, &persisted); err != nil || !persisted.Complete || persisted.N != 2 {
			t.Fatalf("degraded live partial must not overwrite complete draft: %+v err=%v", persisted, err)
		}
	})
}

func TestExpiredLiveMemoSWRPrefersNewerPartialOverOldOK(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		complete := true
		var p *testkit.Provider[sample]
		p = &testkit.Provider[sample]{ID: "primary", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			n := p.Calls()
			return sample{N: n, Complete: complete}, resolve.Meta{
				Provider:  "primary",
				AsOf:      fmt.Sprintf("%s 10:3%d:00", friday, n),
				FetchedAt: fmt.Sprintf("t%d", n),
			}, nil
		}}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		h.r.Spec.LiveTTL = func(resolve.Phase) time.Duration { return 25 * time.Second }
		key := resolve.Key{Date: friday}

		// 1. Initial complete observation enters memo.
		first := h.r.Resolve(t.Context(), key)
		if first.Status != contract.StatusOK || first.Value.N != 1 || p.Calls() != 1 {
			t.Fatalf("initial OK = %+v calls=%d", first, p.Calls())
		}
		synctest.Wait()

		// 2. After LiveTTL expires, background SWR refresh gets a newer partial (e.g. 5584/5585 quotes).
		complete = false
		h.clock.Advance(2 * time.Minute)
		swr1 := h.r.Resolve(t.Context(), key)
		if swr1.Status != contract.StatusOK || swr1.Value.N != 1 || swr1.Layer != resolve.LayerMemo {
			t.Fatalf("first expired SWR = %+v", swr1)
		}
		synctest.Wait()
		if p.Calls() != 2 {
			t.Fatalf("background refresh did not run: calls=%d", p.Calls())
		}

		// 3. Past the 1s partial cooldown, SWR MUST serve the newer partial (N=2), NOT rewind to expired N=1!
		h.clock.Advance(5 * time.Second)
		p.Delay = 200 * time.Millisecond
		start := time.Now()
		swr2 := h.r.Resolve(t.Context(), key)
		if time.Since(start) >= 20*time.Millisecond {
			t.Fatalf("SWR with newer partial waited for background refresh: elapsed=%v", time.Since(start))
		}
		if swr2.Status != contract.StatusPartial || swr2.Value.N != 2 || swr2.Layer != resolve.LayerMemo || len(swr2.Tried) != 0 {
			t.Fatalf("SWR rewound to old OK memo instead of newer partial: %+v", swr2)
		}
		time.Sleep(250 * time.Millisecond)
		synctest.Wait()
		if p.Calls() != 3 {
			t.Fatalf("second background refresh did not run: calls=%d", p.Calls())
		}

		// 4. Subsequent SWR advances monotonically to N=3 and recovers to OK (N=4) once upstream is complete again.
		h.clock.Advance(5 * time.Second)
		complete = true
		p.Delay = 0
		swr3 := h.r.Resolve(t.Context(), key)
		if swr3.Status != contract.StatusPartial || swr3.Value.N != 3 || swr3.Layer != resolve.LayerMemo {
			t.Fatalf("third SWR should advance to N=3: %+v", swr3)
		}
		synctest.Wait()
		recovered := h.r.Resolve(t.Context(), key)
		if recovered.Status != contract.StatusOK || recovered.Value.N != 4 || recovered.Layer != resolve.LayerMemo || p.Calls() != 4 {
			t.Fatalf("recovered memo = %+v calls=%d", recovered, p.Calls())
		}

		// 5. PhaseClosing must not reuse a PhaseContinuous memo or partial via SWR.
		h.clock.Set("2026-11-20 15:02")
		closing := h.r.Resolve(t.Context(), key)
		if closing.Layer != resolve.LayerLive || closing.Value.N != 5 || p.Calls() != 5 {
			t.Fatalf("PhaseClosing must fetch fresh closing observation instead of SWR: %+v calls=%d", closing, p.Calls())
		}
	})
}

func TestLiveStaleFallbackPrefersNewerPartialOverOldOK(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mode := "ok"
		var p *testkit.Provider[sample]
		p = &testkit.Provider[sample]{ID: "primary", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			switch mode {
			case "ok":
				return sample{N: p.Calls(), Complete: true}, resolve.Meta{Provider: "primary", AsOf: friday + " 10:30:00", FetchedAt: "t1"}, nil
			case "partial":
				return sample{N: p.Calls(), Complete: false}, resolve.Meta{Provider: "primary", AsOf: friday + " 10:32:00", FetchedAt: "t2"}, nil
			default:
				return sample{}, resolve.Meta{}, errors.New("upstream down")
			}
		}}
		h := newHarness("2026-11-20 10:30", testkit.Calendar{}, p)
		h.r.Spec.LiveTTL = func(resolve.Phase) time.Duration { return 25 * time.Second }
		key := resolve.Key{Date: friday}

		if env := h.r.Resolve(t.Context(), key); env.Status != contract.StatusOK || env.Value.N != 1 {
			t.Fatalf("seed OK = %+v", env)
		}
		h.clock.Advance(2 * time.Minute)
		mode = "partial"
		if env := h.r.Resolve(resolve.WithFresh(t.Context()), key); env.Status != contract.StatusPartial || env.Value.N != 2 {
			t.Fatalf("fresh partial = %+v", env)
		}
		h.clock.Advance(5 * time.Second)
		mode = "fail"
		stale := h.r.Resolve(resolve.WithFresh(t.Context()), key)
		if stale.Status != contract.StatusStale || stale.Layer != resolve.LayerStale || stale.Value.N != 2 || stale.AsOf != friday+" 10:32:00" {
			t.Fatalf("stale fallback must prefer newer partial N=2 over expired OK N=1: %+v", stale)
		}

		// Cold resolver with only partialMemo (no prior OK memo) should also degrade to StatusStale instead of Unavailable.
		coldMode := "partial"
		var cp *testkit.Provider[sample]
		cp = &testkit.Provider[sample]{ID: "primary", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
			if coldMode == "partial" {
				return sample{N: cp.Calls(), Complete: false}, resolve.Meta{Provider: "primary", AsOf: friday + " 10:30:00", FetchedAt: "t1"}, nil
			}
			return sample{}, resolve.Meta{}, errors.New("upstream down")
		}}
		cold := newHarness("2026-11-20 10:30", testkit.Calendar{}, cp)
		if env := cold.r.Resolve(t.Context(), key); env.Status != contract.StatusPartial || env.Value.N != 1 {
			t.Fatalf("cold partial = %+v", env)
		}
		cold.clock.Advance(5 * time.Second)
		coldMode = "fail"
		coldStale := cold.r.Resolve(resolve.WithFresh(t.Context()), key)
		if coldStale.Status != contract.StatusStale || coldStale.Layer != resolve.LayerStale || coldStale.Value.N != 1 {
			t.Fatalf("cold stale fallback must degrade to partialMemo N=1: %+v", coldStale)
		}
	})
}

func TestBypassMemoPreservesFrozenArchive(t *testing.T) {
	p := &testkit.Provider[sample]{ID: "primary", Reply: ok(9)}
	h := newHarness("2026-11-20 17:00", testkit.Calendar{}, p)
	key := resolve.Key{Date: friday}

	if env := h.r.Resolve(t.Context(), key); env.Status != contract.StatusOK || p.Calls() != 1 {
		t.Fatalf("seed settled: %+v calls=%d", env, p.Calls())
	}
	if env := h.r.Resolve(resolve.WithBypassMemo(t.Context()), key); env.Status != contract.StatusOK || env.Layer != resolve.LayerFrozen || p.Calls() != 1 {
		t.Fatalf("WithBypassMemo must still read settled LayerFrozen without re-fetching: %+v calls=%d", env, p.Calls())
	}
}

// 冻结生产时钟：冻结前已建好的时钟（各数据集的默认解析器在首次使用时建好）也读到冻结时刻，还原后回到真实时间。
func TestFreezeSystemNowReachesClocksBuiltEarlier(t *testing.T) {
	built, offline := resolve.SystemClock(), resolve.OfflineSystemClock()
	at := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)
	restore := resolve.FreezeSystemNow(at)
	if !built.Now().Equal(at) || !offline.Now().Equal(at) || !resolve.SystemClock().Now().Equal(at) {
		t.Fatalf("frozen clock not seen: %v %v", built.Now(), offline.Now())
	}
	restore()
	if built.Now().Equal(at) {
		t.Fatal("restore left the clock frozen")
	}
}
