package quotes

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/universe"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func makeSyntheticQuotes(day string, universe, count, indexCount int, rich bool, warning string) market.MarketQuotes {
	price, pct, vol, pe, turn, fmv, tmv, vr := 10.0, 2.5, 1000.0, 15.0, 3.2, 50e8, 80e8, 1.4
	rows := make([]market.MarketSnapshotRow, 0, count)
	for i := 0; i < count; i++ {
		r := market.MarketSnapshotRow{
			Code:      fmt.Sprintf("sh60%04d", i),
			Name:      fmt.Sprintf("股%d", i),
			Price:     &price,
			ChangePct: &pct,
			AsOf:      day + " 15:00:00",
		}
		if rich {
			r.Open, r.High, r.Low, r.Volume, r.PE = &price, &price, &price, &vol, &pe
			r.Turnover, r.FloatMV, r.TotalMV, r.VolumeRatio = &turn, &fmv, &tmv, &vr
		}
		rows = append(rows, r)
	}
	indices := make([]market.MarketIndexQuote, 0, indexCount)
	for i := 0; i < indexCount; i++ {
		p := 3300.0
		indices = append(indices, market.MarketIndexQuote{Code: fmt.Sprintf("sh00000%d", i+1), Price: &p})
	}
	return market.MarketQuotes{
		Rows:     rows,
		Indices:  indices,
		Universe: universe,
		AsOf:     day + " 15:00:00",
		Warning:  warning,
	}
}

func TestFuyaoProviderKeepsPartialUniverseUnverified(t *testing.T) {
	const day = "2026-11-25"
	clock := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
	r := universe.NewResolver(clock, resolve.NewMemStore(), func(context.Context, string) ([]market.UniverseSecurity, error) {
		return []market.UniverseSecurity{{Code: "600000", Market: "sh"}}, nil
	})
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(universe.Use(r))
	p := fuyaoProvider{
		clock: clock,
		names: universe.Get,
		fetch: func(context.Context) (market.MarketQuotes, error) {
			return makeSyntheticQuotes(day, 5000, 2, 5, true, "上游提示"), nil
		},
	}
	req := resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Live}
	q, _, err := p.Fetch(t.Context(), req)
	if err != nil || !q.UniverseUnverified || !strings.Contains(q.UniverseNote, "缺少深市、北交所") ||
		!strings.Contains(q.Warning, q.UniverseNote) || !strings.Contains(q.Warning, "上游提示") ||
		len(q.Rows) != 2 || q.Universe != 5000 || validate(req, q).Complete {
		t.Fatalf("partial universe was promoted or lost rows: %+v, err=%v", q, err)
	}
}

func TestQuotesFuyaoCoverageExcludesNonStocksFromDirtyUniverse(t *testing.T) {
	const day = "2026-11-25"
	uni := make([]market.UniverseSecurity, 100)
	for i := range uni {
		uni[i] = market.UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "SH"}
	}
	uni = append(uni,
		market.UniverseSecurity{Code: "158000", Market: "SZ"},
		market.UniverseSecurity{Code: "510300", Market: "SH"},
		market.UniverseSecurity{Code: "560001", Market: "SZ"},
		market.UniverseSecurity{Code: "000001", Market: "SH"},
		market.UniverseSecurity{Code: "600000", Market: "sh"},
		market.UniverseSecurity{Code: "920001", Market: "BJ", Ignore: true},
	)
	q := makeSyntheticQuotes(day, len(uni), 100, 5, true, "")
	for _, code := range []string{"sz158000", "sh510300", "sz560001", "sh000001", "bj920001"} {
		r := q.Rows[0]
		r.Code = code
		q.Rows = append(q.Rows, r)
	}
	reconcileFuyaoAgainstUniverse(&q, uni, "旧库名单")
	if q.Universe != 100 || len(q.Rows) != 100 || q.UniverseUnverified || q.Warning != "" || q.UniverseNote != "旧库名单" {
		t.Fatalf("dirty universe reconciliation: universe=%d rows=%d unverified=%t warning=%q note=%q", q.Universe, len(q.Rows), q.UniverseUnverified, q.Warning, q.UniverseNote)
	}
	if ok, priced := market.HasSufficientRankCoverage(q); !ok || priced != 100 {
		t.Fatalf("100/100 stock coverage must pass: ok=%t priced=%d", ok, priced)
	}
	if v := Spec().Validate(resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Settled}, q); !v.Usable || !v.Complete {
		t.Fatalf("complete stock snapshot must finalize despite dirty source universe: %+v", v)
	}
}

func TestQuotesPreferPartialPicksQualifiedCoverageThenIndicesAndRichness(t *testing.T) {
	const day = "2026-11-25"
	clk := testkit.ResolveClock(testkit.At(day+" 16:00"), testkit.Calendar{})

	// 1. Qualified coverage (98/100) beats severely incomplete snapshot (60/100) even when both are partial.
	pSparse := &testkit.Provider[market.MarketQuotes]{
		ID: SourceTencent, Priority: 1,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 100, 60, 0, true, "批次超时")
			return q, resolve.Meta{Provider: SourceTencent, AsOf: q.AsOf}, nil
		},
	}
	pFullPartial := &testkit.Provider[market.MarketQuotes]{
		ID: SourceFuyao, Priority: 2,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 100, 98, 5, false, "少量缺失")
			return q, resolve.Meta{Provider: SourceFuyao, AsOf: q.AsOf}, nil
		},
	}
	r := resolve.New(Spec(), clk, nil, 0, pSparse, pFullPartial)
	r.Breaker = resolve.NewBreaker()
	env := r.Resolve(context.Background(), resolve.Key{Date: day})
	if env.Status != contract.StatusPartial || env.Provider != SourceFuyao || len(env.Value.Rows) != 98 {
		t.Fatalf("expected qualified 98/100 partial to beat 60/100 sparse partial, got provider=%s rows=%d status=%s", env.Provider, len(env.Value.Rows), env.Status)
	}

	// 2. When coverage & indices tie, richer ranking columns beat sparse snapshot.
	pSparseCols := &testkit.Provider[market.MarketQuotes]{
		ID: SourceFuyao, Priority: 1,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 100, 98, 5, false, "缺字段")
			return q, resolve.Meta{Provider: SourceFuyao, AsOf: q.AsOf}, nil
		},
	}
	pRichCols := &testkit.Provider[market.MarketQuotes]{
		ID: SourceTencent, Priority: 2,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 100, 98, 5, true, "缺1只")
			return q, resolve.Meta{Provider: SourceTencent, AsOf: q.AsOf}, nil
		},
	}
	r2 := resolve.New(Spec(), clk, nil, 0, pSparseCols, pRichCols)
	r2.Breaker = resolve.NewBreaker()
	env2 := r2.Resolve(context.Background(), resolve.Key{Date: day})
	if env2.Provider != SourceTencent {
		t.Fatalf("expected richer columns provider %s to win tie-break, got %s", SourceTencent, env2.Provider)
	}
}

func TestQuotesSettledPartialCooldownPreventsPollingStorm(t *testing.T) {
	const day = "2026-11-25"
	clock := testkit.At(day + " 16:00")
	calls := 0
	p := &testkit.Provider[market.MarketQuotes]{
		ID: SourceTencent, Priority: 1,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			calls++
			q := makeSyntheticQuotes(day, 100, 98, 5, true, "")
			if calls == 1 {
				q.IndexError = "指数暂不可用"
			}
			return q, resolve.Meta{Provider: SourceTencent, AsOf: q.AsOf}, nil
		},
	}
	store := resolve.NewMemStore()
	r := resolve.New(Spec(), testkit.ResolveClock(clock, testkit.Calendar{}), store, 0, p)
	r.Breaker = resolve.NewBreaker()

	// 1. Initial settled partial.
	e1 := r.Resolve(context.Background(), resolve.Key{Date: day})
	if e1.Status != contract.StatusPartial || calls != 1 {
		t.Fatalf("first call expected partial(1), got %s calls=%d", e1.Status, calls)
	}
	// 2. Repeated poll 10s later reuses partial without hitting upstream.
	clock.Advance(10 * time.Second)
	e2 := r.Resolve(context.Background(), resolve.Key{Date: day})
	if e2.Status != contract.StatusPartial || calls != 1 {
		t.Fatalf("within 25s cooldown must not re-fetch, got %s calls=%d", e2.Status, calls)
	}
	// 3. After 26s cooldown expires, upgrades and finalizes.
	clock.Advance(26 * time.Second)
	e3 := r.Resolve(context.Background(), resolve.Key{Date: day})
	if e3.Status != contract.StatusOK || calls != 2 {
		t.Fatalf("after cooldown expected upgrade to OK(2), got %s calls=%d", e3.Status, calls)
	}
}

func TestPreferPartialRejectsTruncatedSelfReportedUniverse(t *testing.T) {
	const day = "2026-11-25"
	clk := testkit.ResolveClock(testkit.At(day+" 16:00"), testkit.Calendar{})

	// Tencent returns 95/100 (partial); Fuyao returns self-reported 60/60 (partial).
	// Common denominator (100) ensures 95/100 beats 60/60!
	pTencent := &testkit.Provider[market.MarketQuotes]{
		ID: SourceTencent, Priority: 1,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 100, 95, 5, true, "缺5只")
			return q, resolve.Meta{Provider: SourceTencent, AsOf: q.AsOf}, nil
		},
	}
	pTruncFuyao := &testkit.Provider[market.MarketQuotes]{
		ID: SourceFuyao, Priority: 2,
		Reply: func(resolve.Request) (market.MarketQuotes, resolve.Meta, error) {
			q := makeSyntheticQuotes(day, 60, 60, 5, false, "扶摇截断")
			return q, resolve.Meta{Provider: SourceFuyao, AsOf: q.AsOf}, nil
		},
	}
	r := resolve.New(Spec(), clk, nil, 0, pTencent, pTruncFuyao)
	r.Breaker = resolve.NewBreaker()
	env := r.Resolve(context.Background(), resolve.Key{Date: day})
	if env.Provider != SourceTencent || len(env.Value.Rows) != 95 {
		t.Fatalf("expected 95/100 Tencent to beat 60/60 self-reported Fuyao, got provider=%s rows=%d", env.Provider, len(env.Value.Rows))
	}

	// Reconciling Fuyao against a 100-stock universe sets Universe=100 and Warning so RankFrom rejects 60/100.
	uni := make([]market.UniverseSecurity, 100)
	for i := range uni {
		uni[i] = market.UniverseSecurity{Code: fmt.Sprintf("60%04d", i), Market: "sh"}
	}
	fq := makeSyntheticQuotes(day, 60, 60, 0, false, "")
	reconcileFuyaoAgainstUniverse(&fq, uni, "")
	if fq.Universe != 100 || fq.Warning == "" {
		t.Fatalf("expected reconciled Universe=100 and warning, got uni=%d warn=%q", fq.Universe, fq.Warning)
	}
	if ok, _ := market.HasSufficientRankCoverage(fq); ok {
		t.Fatalf("reconciled 60/100 Fuyao must fail rank coverage gate")
	}

	// Non-universe rows are excluded from intersection, and existing Warning does not swallow coverage warning.
	fqWithExtra := makeSyntheticQuotes(day, 100, 60, 0, false, "源已降级")
	price, pct := 10.0, 1.0
	for i := 0; i < 40; i++ {
		fqWithExtra.Rows = append(fqWithExtra.Rows, market.MarketSnapshotRow{Code: fmt.Sprintf("sz30%04d", i), Price: &price, ChangePct: &pct, AsOf: day + " 15:00:00"})
	}
	reconcileFuyaoAgainstUniverse(&fqWithExtra, uni, "")
	if len(fqWithExtra.Rows) != 60 || fqWithExtra.Universe != 100 || fqWithExtra.Warning != "源已降级；扶摇快照覆盖 60/100 只" {
		t.Fatalf("intersection reconciliation failed: rows=%d uni=%d warn=%q", len(fqWithExtra.Rows), fqWithExtra.Universe, fqWithExtra.Warning)
	}
	// Unverified universe must fail both validate.Complete and HasSufficientRankCoverage.
	unv := makeSyntheticQuotes(day, 60, 60, 5, false, "")
	unv.UniverseUnverified = true
	v := validate(resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Settled}, unv)
	if v.Complete {
		t.Fatalf("unverified universe must not be Complete: %+v", v)
	}
	if ok, _ := market.HasSufficientRankCoverage(unv); ok {
		t.Fatalf("unverified universe must fail HasSufficientRankCoverage")
	}
}
