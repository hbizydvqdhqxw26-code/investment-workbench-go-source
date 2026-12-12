package universe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func list(n int) []market.UniverseSecurity {
	out := make([]market.UniverseSecurity, 0, n)
	for i := 0; i < n; i++ {
		m, prefix := []string{"sh", "sz", "bj"}[i%3], []string{"60", "00", "92"}[i%3]
		out = append(out, market.UniverseSecurity{Code: fmt.Sprintf("%s%04d", prefix, i/3), Name: "x", Market: m})
	}
	return out
}

func TestUniverseValidateRejectsKnownNonStocks(t *testing.T) {
	for _, tc := range []struct {
		name             string
		rows             []market.UniverseSecurity
		usable, complete bool
	}{
		{"empty", nil, false, false},
		{"below minimum", list(3999), true, false},
		{"minimum", list(4000), true, true},
		{"legacy synthetic", list(4500), true, true},
		{"SZ ETF", append(list(4500), market.UniverseSecurity{Code: "158000", Market: "SZ"}), true, false},
		{"SH ETF", append(list(4500), market.UniverseSecurity{Code: "510300", Market: "SH"}), true, false},
		{"SH 56 ETF", append(list(4500), market.UniverseSecurity{Code: "560001", Market: "SH"}), true, false},
		{"index", append(list(4500), market.UniverseSecurity{Code: "000001", Market: "SH"}), true, false},
		{"board", append(list(4500), market.UniverseSecurity{Code: "885001.TI"}), true, false},
		{"ignored ETF", append(list(4500), market.UniverseSecurity{Code: "158000", Market: "SZ", Ignore: true}), true, true},
		{"unknown market segment", append(list(4500), market.UniverseSecurity{Code: "560001", Market: "SZ"}), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Spec().Validate(resolve.Request{}, tc.rows)
			if got.Usable != tc.usable || got.Complete != tc.complete {
				t.Fatalf("verdict=%+v, want usable=%t complete=%t", got, tc.usable, tc.complete)
			}
		})
	}
}

func TestUniverseRepairsContaminatedFinalizedRecord(t *testing.T) {
	const day = "2026-11-25"
	ctx := context.Background()
	store := resolve.NewMemStore()
	clean := list(5585)
	dirty := append([]market.UniverseSecurity(nil), clean...)
	for range 11734 {
		dirty = append(dirty, market.UniverseSecurity{Code: "158000", Market: "SZ"})
	}
	payload, err := json.Marshal(dirty)
	if err != nil {
		t.Fatal(err)
	}
	key := resolve.Key{Dataset: DatasetID, Date: day}
	if err := store.Put(ctx, resolve.Record{Key: key, Payload: payload, Status: contract.StatusOK, Provider: market.UniverseSourceTDX, Basis: Basis, Finalized: true}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	clk := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	r := NewResolver(clk, store, func(ctx context.Context, _ string) ([]market.UniverseSecurity, error) {
		calls++
		if !resolve.ForceRefresh(ctx) {
			t.Error("contaminated finalized record must force refresh")
		}
		return clean, nil
	})
	r.Breaker = resolve.NewBreaker()
	got := r.Resolve(ctx, key)
	if got.Status != contract.StatusOK || len(got.Value) != 5585 || calls != 1 {
		t.Fatalf("expected one repair from 17319 to 5585 stocks: status=%s rows=%d calls=%d", got.Status, len(got.Value), calls)
	}
	if again := r.Resolve(ctx, key); again.Status != contract.StatusOK || len(again.Value) != 5585 || calls != 1 {
		t.Fatalf("repeated request must reuse clean result: status=%s rows=%d calls=%d", again.Status, len(again.Value), calls)
	}
}

func TestUniverseValidateCountsUniqueActiveStocksAcrossExchanges(t *testing.T) {
	ignored := list(4000)
	for i := range ignored {
		ignored[i].Ignore = true
	}
	withoutBeijing := slices.DeleteFunc(list(6000), func(row market.UniverseSecurity) bool { return row.Market == "bj" })
	for name, rows := range map[string][]market.UniverseSecurity{
		"duplicates":  slices.Repeat(list(1), 4000),
		"missing BJ":  withoutBeijing,
		"all ignored": ignored,
	} {
		t.Run(name, func(t *testing.T) {
			if got := Spec().Validate(resolve.Request{}, rows); got.Complete {
				t.Fatalf("4000 rows are not a complete universe: %+v", got)
			}
		})
	}
}

func TestUniversePartialUsesLatestCompleteArchiveOrReportsGap(t *testing.T) {
	const day, recent, older = "2026-11-25", "2026-11-24", "2026-11-23"
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprintf("archive=%t", archive), func(t *testing.T) {
			store := resolve.NewMemStore()
			save := func(date string, n int) {
				t.Helper()
				payload, err := json.Marshal(list(n))
				if err != nil {
					t.Fatal(err)
				}
				key := resolve.Key{Dataset: DatasetID, Date: date}
				if err := store.Put(t.Context(), resolve.Record{Key: key, Payload: payload, Status: contract.StatusOK, Basis: Basis, Finalized: true}); err != nil {
					t.Fatal(err)
				}
			}
			save(recent, 3900)
			want := 100
			if archive {
				save(older, 4100)
				want = 4100
			}
			clk := testkit.ResolveClock(testkit.At(day+" 10:30"), testkit.Calendar{})
			r := NewResolver(clk, store, func(context.Context, string) ([]market.UniverseSecurity, error) { return list(100), nil })
			r.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(r))
			got, note, err := Get(t.Context())
			if err != nil || len(got) != want || !strings.Contains(note, "名单不完整") || (archive && !strings.Contains(note, older)) {
				t.Fatalf("got %d rows, note=%q err=%v; want %d rows and gap note", len(got), note, err, want)
			}
		})
	}
}

// 在线取到就用今天的名单；收盘定稿后存库。第二天断网时用最近一份存档，并写明是哪天的。
func TestUniverseFallsBackToTheLatestArchivedDay(t *testing.T) {
	store := resolve.NewMemStore()
	friday := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	t.Cleanup(Use(NewResolver(friday, store, func(context.Context, string) ([]market.UniverseSecurity, error) { return list(4500), nil })))
	got, note, err := Get(context.Background())
	if err != nil || len(got) != 4500 || note != "" {
		t.Fatalf("online: %d %q %v", len(got), note, err)
	}
	monday := testkit.ResolveClock(testkit.At("2026-11-23 09:40"), testkit.Calendar{})
	r := NewResolver(monday, store, func(context.Context, string) ([]market.UniverseSecurity, error) { return nil, errors.New("offline") })
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	got, note, err = Get(context.Background())
	if err != nil || len(got) != 4500 || !strings.Contains(note, "2026-11-20") {
		t.Fatalf("offline: %d %q %v", len(got), note, err)
	}
}

// 没有任何存档、在线也取不到：返回错误，不拿空名单冒充。
func TestUniverseWithoutArchiveOrNetworkIsAnError(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-23 09:40"), testkit.Calendar{})
	r := NewResolver(clock, resolve.NewMemStore(), func(context.Context, string) ([]market.UniverseSecurity, error) { return nil, errors.New("offline") })
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	if got, _, err := Get(context.Background()); err == nil || len(got) != 0 {
		t.Fatalf("got %d err %v", len(got), err)
	}
}

// 在线代码表超时且耗尽调用方 ctx 时，仍能读出本地 SQLite 最近一份存档，不因已取消的 ctx 连存档都读失败。
func TestUniverseFallsBackToArchiveEvenWhenCallerContextExpires(t *testing.T) {
	store := resolve.NewMemStore()
	friday := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	t.Cleanup(Use(NewResolver(friday, store, func(context.Context, string) ([]market.UniverseSecurity, error) { return list(4500), nil })))
	if got, _, err := Get(context.Background()); err != nil || len(got) != 4500 {
		t.Fatalf("seed archive failed: %d %v", len(got), err)
	}
	monday := testkit.ResolveClock(testkit.At("2026-11-23 09:40"), testkit.Calendar{})
	r := NewResolver(monday, store, func(ctx context.Context, _ string) ([]market.UniverseSecurity, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))

	shortCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	got, note, err := Get(shortCtx)
	if err != nil || len(got) != 4500 || !strings.Contains(note, "2026-11-20") {
		t.Fatalf("expected archive fallback under expired ctx, got len=%d note=%q err=%v", len(got), note, err)
	}
}
