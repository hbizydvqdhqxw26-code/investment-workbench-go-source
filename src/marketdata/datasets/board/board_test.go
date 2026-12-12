package board_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

const (
	tradeDay        = "2026-11-20"
	closingQuote    = tradeDay + " 15:00:00"
	preClosingQuote = tradeDay + " 14:59:55"
	clistPath       = "/api/qt/clist/get"
	ulistPath       = "/api/qt/ulist.np/get"
	fundsPath       = "/dataapi/bkzj/getbkzj"
)

type boardRequestLog struct {
	mu    sync.Mutex
	paths map[string]int
}

func (l *boardRequestLog) wrap(reply func(context.Context, string) ([]byte, error)) func(context.Context, string, string) ([]byte, error) {
	return func(ctx context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		l.mu.Lock()
		if l.paths == nil {
			l.paths = make(map[string]int)
		}
		l.paths[u.Path]++
		l.mu.Unlock()
		return reply(ctx, u.Path)
	}
}

func (l *boardRequestLog) count(path string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.paths[path]
}

func withFreshBreaker(t *testing.T) {
	t.Helper()
	previous := resolve.DefaultBreaker
	resolve.DefaultBreaker = resolve.NewBreaker()
	t.Cleanup(func() { resolve.DefaultBreaker = previous })
}

func quoteJSON(asOf string) []byte {
	return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f2":1234.56,"f3":0,"f12":"BK1000","f14":"板块一","f62":0,"f66":0,"f72":0,"f78":0,"f84":0,"f104":1,"f105":1,"f124":%q,"f128":"领涨股","f136":3.05,"f140":"600001","f184":0}]}}`, asOf))
}

func fundsJSON(asOf string, net int) []byte {
	return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f3":0,"f12":"BK1000","f13":90,"f14":"板块一","f62":%d,"f124":%q}]}}`, net, asOf))
}

func fullFundsJSON(asOf string, net int) []byte {
	return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f2":123456,"f152":2,"f3":0,"f12":"BK1000","f14":"板块一","f62":%d,"f66":0,"f72":0,"f78":0,"f84":0,"f104":1,"f105":1,"f124":%q,"f128":"领涨股","f136":305,"f140":"600001","f184":0}]}}`, net, asOf))
}

func TestRankWaitsForGetbkzjWithoutCallingPush2(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withFreshBreaker(t)
		clock := testkit.ResolveClock(testkit.At(tradeDay+" 10:30"), testkit.Calendar{})
		requests := &boardRequestLog{}
		get := requests.wrap(func(ctx context.Context, path string) ([]byte, error) {
			switch path {
			case fundsPath:
				// Expected to finish after the old 6 second capability budget.
				timer := time.NewTimer(7200 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-timer.C:
					return fullFundsJSON(tradeDay+" 10:29:00", 0), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			default:
				return nil, fmt.Errorf("unexpected path %s", path)
			}
		})
		ds := board.New(clock, resolve.NewMemStore(), get)
		rank := ds.Rank(t.Context(), "industry", "main", false, 20)
		if rank.Status != contract.StatusOK || rank.Provider != "东财板块资金(getbkzj)" || len(rank.Value.Rows) != 1 ||
			rank.AsOf != tradeDay+" 10:29:00" || rank.Value.AsOf != rank.AsOf || !rank.Value.AsOfFromRows {
			t.Fatalf("getbkzj rank = %+v", rank)
		}
		row := rank.Value.Rows[0]
		if row.Price == nil || *row.Price != 1234.56 || row.LeaderPct == nil || *row.LeaderPct != 3.05 ||
			row.MainPct == nil || *row.MainPct != 0 || row.UpCount == nil || *row.UpCount != 1 {
			t.Errorf("rank did not preserve funds fields: %+v", row)
		}
		if funds, clist := requests.count(fundsPath), requests.count(clistPath); funds != 1 || clist != 0 {
			t.Errorf("a healthy getbkzj called getbkzj %d times and clist %d times", funds, clist)
		}
	})
}

func TestIntradaySameKeySharesFundsObservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withFreshBreaker(t)
		c := testkit.At(tradeDay + " 10:30")
		requests := &boardRequestLog{}
		unblock := make(chan struct{})
		get := requests.wrap(func(ctx context.Context, path string) ([]byte, error) {
			switch path {
			case fundsPath:
				select {
				case <-unblock:
					return fundsJSON("", 0), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			case clistPath:
				return nil, errors.New("HTTP 502")
			default:
				return nil, fmt.Errorf("unexpected path %s", path)
			}
		})
		ds := board.New(testkit.ResolveClock(c, testkit.Calendar{}), resolve.NewMemStore(), get)

		catalog := make(chan resolve.Envelope[board.FundSnapshot], 1)
		collector := make(chan resolve.Envelope[board.FundSnapshot], 1)
		rank := make(chan resolve.Envelope[market.BoardRankResult], 1)
		go func() { catalog <- ds.Funds(t.Context(), "industry") }()
		synctest.Wait()
		go func() { collector <- ds.Funds(t.Context(), "industry") }()
		go func() { rank <- ds.Rank(t.Context(), "industry", "main", false, 20) }()
		synctest.Wait()
		close(unblock)

		first, second, degraded := <-catalog, <-collector, <-rank
		if first.Status != contract.StatusOK || first.Key != second.Key || first.FetchedAt != second.FetchedAt || len(first.Value.Rows) != 1 || len(second.Value.Rows) != 1 {
			t.Fatalf("catalog=%+v collector=%+v", first, second)
		}
		if degraded.Status != contract.StatusPartial || len(degraded.Value.Rows) != 1 || degraded.Value.Rows[0].MainNet == nil || *degraded.Value.Rows[0].MainNet != 0 {
			t.Fatalf("fallback did not reuse the true zero from the shared observation: %+v", degraded)
		}
		if count := requests.count(fundsPath); count != 1 {
			t.Fatalf("getbkzj requested %d times, want 1", count)
		}
		if count := requests.count(ulistPath); count != 0 {
			t.Fatalf("ulist requested %d times, want 0", count)
		}
	})
}

func TestQuote502TriggersPush2BreakerWithoutUList(t *testing.T) {
	withFreshBreaker(t)
	c := testkit.At(tradeDay + " 10:30")
	clock := testkit.ResolveClock(c, testkit.Calendar{})
	store := resolve.NewMemStore()
	requests := &boardRequestLog{}
	get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
		switch path {
		case clistPath:
			return nil, errors.New("HTTP 502")
		case fundsPath:
			return []byte(`{"rc":0,"data":{"total":2,"diff":[{"f3":0,"f12":"BK1000","f13":90,"f14":"真零","f62":0,"f124":"2026-11-20 10:28:00"},{"f3":"-","f12":"BK1001","f13":90,"f14":"仅名单","f62":"-"}]}}`), nil
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
	})

	var result resolve.Envelope[market.BoardRankResult]
	for range resolve.DefaultBreaker.Threshold {
		result = board.New(clock, store, get).Rank(t.Context(), "concept", "main", false, 20)
		if result.Status != contract.StatusPartial || len(result.Value.Rows) != 2 {
			t.Fatalf("502 did not yield a fallback list: %+v", result)
		}
		found502 := false
		for _, attempt := range result.Tried {
			if attempt.Provider == "eastmoney-push2" && attempt.Outcome == "error" && strings.Contains(attempt.Detail, "502") {
				found502 = true
			}
		}
		if !found502 {
			t.Fatalf("missing structured push2 HTTP failure: %+v", result.Tried)
		}
	}
	result = board.New(clock, store, get).Rank(t.Context(), "industry", "main", false, 20)
	skipped := false
	for _, attempt := range result.Tried {
		if attempt.Provider == "eastmoney-push2" && attempt.Outcome == "skipped:breaker" {
			skipped = true
		}
	}
	if !skipped || result.Status != contract.StatusPartial || len(result.Value.Rows) != 2 {
		t.Fatalf("push2 breaker did not apply across datasets: %+v", result)
	}
	if result.AsOf != "" || result.Value.AsOf != "" || result.Value.AsOfFromRows {
		t.Fatalf("fallback inherited a row's time: %+v", result)
	}
	for _, row := range result.Value.Rows {
		if row.MainPct != nil || row.Leader != "" || row.LeaderCode != "" || row.LeaderPct != nil {
			t.Fatalf("fallback filled missing quote fields: %+v", row)
		}
		switch row.Code {
		case "BK1000":
			if row.MainNet == nil || *row.MainNet != 0 || row.ChangePct == nil || *row.ChangePct != 0 {
				t.Fatalf("numeric zeros were lost: %+v", row)
			}
		case "BK1001":
			if row.MainNet != nil || row.ChangePct != nil || row.AsOf != "" {
				t.Fatalf("missing values or timestamp were populated: %+v", row)
			}
		default:
			t.Fatalf("unexpected fallback row: %+v", row)
		}
	}
	if count := requests.count(clistPath); count != resolve.DefaultBreaker.Threshold {
		t.Fatalf("clist requested %d times, want %d", count, resolve.DefaultBreaker.Threshold)
	}
	if count := requests.count(ulistPath); count != 0 {
		t.Fatalf("failed clist unexpectedly caused %d ulist requests", count)
	}
}

func TestRankOutageKeepsLiveSWRValueOrReturnsUnavailableOrPartial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withFreshBreaker(t)
		c := testkit.At(tradeDay + " 10:30")
		clock := testkit.ResolveClock(c, testkit.Calendar{})
		store := resolve.NewMemStore()
		quotesUp, includeCatalog := true, false
		requests := &boardRequestLog{}
		get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
			switch {
			case quotesUp && path == clistPath:
				return quoteJSON(tradeDay + " 10:30:00"), nil
			case includeCatalog && path == fundsPath:
				return []byte(`{"rc":0,"data":{"total":1,"diff":[{"f12":"BK1000","f13":90,"f14":"仅名单"}]}}`), nil
			}
			return nil, errors.New("HTTP 502")
		})
		ds := board.New(clock, store, get)
		live := ds.Rank(t.Context(), "industry", "main", false, 20)
		if live.Status != contract.StatusOK || len(live.Value.Rows) != 1 || live.Value.Rows[0].Leader != "领涨股" ||
			live.Value.Rows[0].MainPct == nil || *live.Value.Rows[0].MainPct != 0 || live.AsOf != tradeDay+" 10:30:00" {
			t.Fatalf("full clist result = %+v", live)
		}
		if next := ds.Rank(t.Context(), " INDUSTRY ", "MAIN", false, 100); next.Status != contract.StatusOK ||
			next.Key != live.Key || next.Value.Limit != 100 {
			t.Fatalf("rank projections did not share the same live page: first=%+v second=%+v", live, next)
		}
		if clist, funds := requests.count(clistPath), requests.count(fundsPath); clist != 1 || funds != 1 {
			t.Fatalf("an unavailable getbkzj and healthy clist called clist %d times and getbkzj %d times", clist, funds)
		}

		quotesUp = false
		c.Advance(5 * time.Minute)
		stale := ds.Rank(t.Context(), "industry", "main", false, 20)
		if stale.Status != contract.StatusOK || stale.Layer != resolve.LayerMemo || stale.AsOf != live.AsOf ||
			len(stale.Value.Rows) != 1 {
			t.Fatalf("complete outage with a previous observation = %+v", stale)
		}
		synctest.Wait()
		cold := board.New(clock, store, get)
		unavailable := cold.Rank(t.Context(), "concept", "main", false, 20)
		if unavailable.Status != contract.StatusUnavailable || len(unavailable.Value.Rows) != 0 ||
			len(unavailable.Issues) == 0 || len(unavailable.Tried) == 0 {
			t.Fatalf("complete outage without a previous observation = %+v", unavailable)
		}

		includeCatalog = true
		c.Advance(resolve.DefaultBreaker.Cooldown)
		partial := cold.Rank(t.Context(), "concept", "main", false, 20)
		if partial.Status != contract.StatusPartial || len(partial.Value.Rows) != 1 || partial.Value.Rows[0].Name != "仅名单" ||
			partial.Value.Rows[0].MainNet != nil || partial.AsOf != "" || len(partial.Issues) == 0 {
			t.Fatalf("outage with only a catalog = %+v", partial)
		}
	})
}

func TestRankSortsFullGetbkzjCatalogAndDetectsShortCatalog(t *testing.T) {
	for _, short := range []bool{false, true} {
		t.Run(fmt.Sprintf("short=%t", short), func(t *testing.T) {
			withFreshBreaker(t)
			clock := testkit.ResolveClock(testkit.At(tradeDay+" 10:30"), testkit.Calendar{})
			requests := &boardRequestLog{}
			const pageSize = market.BoardRankPageSize
			rows := make([]string, 0, pageSize)
			for i := range pageSize {
				rows = append(rows, fmt.Sprintf(`{"f2":123456,"f152":2,"f3":%d,"f12":"BK%04d","f14":"板块","f62":%d,"f66":0,"f72":0,"f78":0,"f84":0,"f104":1,"f105":1,"f124":%q,"f128":"领涨股","f136":305,"f140":"600001","f184":0}`,
					-i, 1000+i, i, tradeDay+" 10:30:00"))
			}
			total := len(rows)
			if short {
				total++
			}
			get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
				if path == fundsPath {
					return []byte(fmt.Sprintf(`{"data":{"total":%d,"diff":[%s]}}`, total, strings.Join(rows, ","))), nil
				}
				return nil, fmt.Errorf("%s: HTTP 502", path)
			})
			ds := board.New(clock, resolve.NewMemStore(), get)
			for _, order := range []string{"change", "main"} {
				rank := ds.Rank(t.Context(), "industry", order, false, 1)
				wantState, wantCode := contract.StatusOK, "BK1000"
				if short {
					wantState = contract.StatusPartial
				}
				if order == "main" {
					wantCode = "BK1099"
				}
				if rank.Status != wantState || rank.Value.Total != total || len(rank.Value.Rows) != 1 || rank.Value.Rows[0].Code != wantCode {
					t.Fatalf("%s ranking = %+v", order, rank)
				}
			}
			wantBackup := 0
			if short {
				wantBackup = 2
			}
			if funds, backup := requests.count(fundsPath), requests.count(clistPath); funds != 1 || backup != wantBackup {
				t.Fatalf("getbkzj calls=%d; clist calls=%d, want %d", funds, backup, wantBackup)
			}
		})
	}
}

func TestPostCloseDoesNotWritePreCloseObservationAndReadsFrozenStore(t *testing.T) {
	withFreshBreaker(t)
	c := testkit.At(tradeDay + " 14:59")
	c.Advance(55 * time.Second)
	clock := testkit.ResolveClock(c, testkit.Calendar{})
	store := resolve.NewMemStore()
	requests := &boardRequestLog{}
	get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
		asOf, net := preClosingQuote, 1
		if !c.Now().Before(testkit.At(tradeDay + " 15:00").Now()) {
			asOf, net = closingQuote, 2
		}
		switch path {
		case fundsPath:
			return fullFundsJSON(asOf, net), nil
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
	})
	ds := board.New(clock, store, get)
	preClose := ds.Funds(t.Context(), "industry")
	if preClose.Status != contract.StatusOK || preClose.FetchedAt != preClosingQuote ||
		len(preClose.Value.Rows) != 1 || preClose.Value.Rows[0].MainNet == nil || *preClose.Value.Rows[0].MainNet != 1 {
		t.Fatalf("14:59:55 observation = %+v", preClose)
	}
	c.Advance(10 * time.Second)
	closing := ds.Funds(t.Context(), "industry")
	if closing.Status != contract.StatusOK || len(closing.Value.Rows) != 1 ||
		closing.Value.Rows[0].MainNet == nil || *closing.Value.Rows[0].MainNet != 2 || closing.FetchedAt != tradeDay+" 15:00:05" {
		t.Fatalf("15:00:05 reused the pre-close observation: %+v", closing)
	}
	if rec, found, err := store.Get(t.Context(), closing.Key); err != nil || found {
		t.Fatalf("15:00:05 produced a Store entry before finalization: %+v, found=%t, err=%v", rec, found, err)
	}

	c.Set(tradeDay + " 15:10")
	finalFunds := ds.Funds(t.Context(), "industry")
	finalRank := ds.Rank(t.Context(), "industry", "main", false, 20)
	if finalFunds.Status != contract.StatusOK || finalRank.Status != contract.StatusOK || finalFunds.AsOf != closingQuote || finalRank.AsOf != closingQuote {
		t.Fatalf("funds at freeze=%+v rank at freeze=%+v", finalFunds, finalRank)
	}
	rec, found, err := store.Get(t.Context(), finalFunds.Key)
	if err != nil || !found || !rec.Finalized || rec.AsOf != closingQuote {
		t.Fatalf("day not finalized for %s: %+v, found=%t, err=%v", finalFunds.Key, rec, found, err)
	}
	if finalRank.Key.Dataset != "board.rank" || finalRank.Key.Params != "main:desc" {
		t.Fatalf("derived rank should preserve board.rank key metadata, got %+v", finalRank.Key)
	}
	if _, rankStored, err := store.Get(t.Context(), finalRank.Key); err != nil || rankStored {
		t.Fatalf("healthy getbkzj rank should derive from board.funds without writing board.rank record: stored=%t err=%v", rankStored, err)
	}
	clist, funds := requests.count(clistPath), requests.count(fundsPath)
	if clist != 0 || finalRank.Provider != "东财板块资金(getbkzj)" {
		t.Fatalf("closing rank used a backup provider: %+v, clist calls=%d", finalRank, clist)
	}
	ds = board.New(clock, store, get)
	if env := ds.Funds(t.Context(), "industry"); env.Layer != resolve.LayerFrozen || env.Status != contract.StatusOK {
		t.Fatalf("fresh resolver did not read frozen funds: %+v", env)
	}
	if env := ds.Rank(t.Context(), "industry", "main", false, 20); env.Layer != resolve.LayerFrozen || env.Status != contract.StatusOK {
		t.Fatalf("fresh resolver did not read frozen rank: %+v", env)
	}
	if requests.count(clistPath) != clist || requests.count(fundsPath) != funds || requests.count(ulistPath) != 0 {
		t.Fatalf("frozen Store reads reached upstream, clist=%d funds=%d ulist=%d", requests.count(clistPath), requests.count(fundsPath), requests.count(ulistPath))
	}
}

func TestIncompleteOrWrongDayPayloadNeverFinalizes(t *testing.T) {
	tests := []struct {
		name  string
		funds []byte
		quote []byte
	}{
		{"missing total", []byte(strings.Replace(string(fundsJSON(closingQuote, 0)), `"total":1,`, "", 1)), []byte(strings.Replace(string(quoteJSON(closingQuote)), `"total":1,`, "", 1))},
		{"previous trading day", fundsJSON("2026-11-19 15:00:00", 0), quoteJSON("2026-11-19 15:00:00")},
		{"before the same day's close", fundsJSON(preClosingQuote, 0), quoteJSON(preClosingQuote)},
		{"only a capture time", fundsJSON("", 0), quoteJSON("")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withFreshBreaker(t)
			c := testkit.At(tradeDay + " 15:10")
			store := resolve.NewMemStore()
			requests := &boardRequestLog{}
			get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
				switch path {
				case clistPath:
					return tt.quote, nil
				case fundsPath:
					return tt.funds, nil
				default:
					return nil, fmt.Errorf("unexpected path %s", path)
				}
			})
			ds := board.New(testkit.ResolveClock(c, testkit.Calendar{}), store, get)
			funds := ds.Funds(t.Context(), "concept")
			rank := ds.Rank(t.Context(), "concept", "main", false, 20)
			for _, key := range []resolve.Key{funds.Key, rank.Key} {
				rec, found, err := store.Get(t.Context(), key)
				if err != nil || (found && rec.Finalized) {
					t.Fatalf("invalid data finalized for %s: %+v, found=%t, err=%v", key, rec, found, err)
				}
			}
		})
	}
}

func TestWeekendRankOnlyFinalizesVerifiedLatestSession(t *testing.T) {
	withFreshBreaker(t)
	clock := testkit.ResolveClock(testkit.At("2026-11-21 12:00"), testkit.Calendar{})
	store := resolve.NewMemStore()
	requests := &boardRequestLog{}
	get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
		if path != clistPath {
			return nil, fmt.Errorf("unexpected path %s", path)
		}
		return quoteJSON(closingQuote), nil
	})
	ds := board.New(clock, store, get)
	env := ds.Rank(t.Context(), "industry", "change", false, 20)
	if env.Status != contract.StatusOK || env.Key.Date != tradeDay || env.AsOf != closingQuote {
		t.Fatalf("weekend ranking = %+v", env)
	}
	if env := board.New(clock, store, get).Rank(t.Context(), "industry", "change", false, 10); env.Layer != resolve.LayerFrozen {
		t.Fatalf("weekend finalized page was not shared across limits: %+v", env)
	}
	if got := requests.count(clistPath); got != 1 {
		t.Fatalf("weekend latest session requested %d times, want 1", got)
	}
}

func TestHealthyRankDerivesAllSortsFromSingleFundsWithoutBoardRankStoreKeys(t *testing.T) {
	withFreshBreaker(t)
	clock := testkit.ResolveClock(testkit.At(tradeDay+" 15:10"), testkit.Calendar{})
	store := resolve.NewMemStore()
	requests := &boardRequestLog{}
	get := requests.wrap(func(_ context.Context, path string) ([]byte, error) {
		if path == fundsPath {
			return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":2,"diff":[{"f2":123456,"f152":2,"f3":500,"f12":"BK1000","f14":"涨最猛","f62":100,"f66":0,"f72":0,"f78":0,"f84":0,"f104":1,"f105":1,"f124":%q,"f128":"甲","f136":305,"f140":"600001","f184":10},{"f2":123456,"f152":2,"f3":100,"f12":"BK1001","f14":"钱最多","f62":900,"f66":0,"f72":0,"f78":0,"f84":0,"f104":1,"f105":1,"f124":%q,"f128":"乙","f136":105,"f140":"600002","f184":20}]}}`, closingQuote, closingQuote)), nil
		}
		return nil, fmt.Errorf("unexpected path %s", path)
	})
	ds := board.New(clock, store, get)
	for _, tc := range []struct {
		sort string
		asc  bool
		want string
	}{
		{"change", false, "BK1000"},
		{"change", true, "BK1001"},
		{"main", false, "BK1001"},
		{"main", true, "BK1000"},
	} {
		env := ds.Rank(t.Context(), "industry", tc.sort, tc.asc, 1)
		if env.Status != contract.StatusOK || len(env.Value.Rows) != 1 || env.Value.Rows[0].Code != tc.want {
			t.Fatalf("%s/%v = %+v", tc.sort, tc.asc, env)
		}
		if _, found, _ := store.Get(t.Context(), resolve.Key{Dataset: "board.rank", Subject: "industry", Date: tradeDay, Params: tc.sort + ":" + map[bool]string{true: "asc", false: "desc"}[tc.asc]}); found {
			t.Fatalf("healthy getbkzj must not write redundant board.rank store key for %s/%v", tc.sort, tc.asc)
		}
	}
	if requests.count(fundsPath) != 1 || requests.count(clistPath) != 0 {
		t.Fatalf("expected 1 getbkzj call and 0 clist calls, got funds=%d clist=%d", requests.count(fundsPath), requests.count(clistPath))
	}
}
