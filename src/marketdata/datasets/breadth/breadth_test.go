package breadth

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func breadthDay(date, source string, n int) market.BreadthHistoryDay {
	return market.BreadthHistoryDay{
		Date: date, Up: n - 1, Flat: 1, Sample: n,
		Phase: closePhase, Status: contract.StatusOK, Source: source,
	}
}

func TestBreadthBinValidation(t *testing.T) {
	day := breadthDay("2026-11-20", SourceTDX, 1100)
	req := resolve.Request{Key: resolve.Key{Date: day.Date}}
	for _, tc := range []struct {
		name  string
		bins  []int
		valid bool
	}{
		{"legacy absent", nil, true},
		{"conserved", []int{0, 0, 0, 0, 1099, 1, 0, 0, 0, 0, 0}, true},
		{"short", []int{1099, 1}, false},
		{"long", make([]int, 12), false},
		{"wrong direction", []int{0, 0, 0, 0, 0, 1, 1099, 0, 0, 0, 0}, false},
		{"wrong total", []int{0, 0, 0, 0, 1099, 2, 0, 0, 0, 0, 0}, false},
		{"negative", []int{-1, 0, 0, 0, 1100, 1, 0, 0, 0, 0, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			day.BinCounts = tc.bins
			got := validate(req, day)
			if got.Usable != tc.valid || got.Complete != tc.valid {
				t.Fatalf("verdict=%+v valid=%v", got, tc.valid)
			}
		})
	}
}

func TestBreadthCachedOldBasisRecomputesBinsFromRawWithoutNetwork(t *testing.T) {
	const date = "2026-11-20"
	ctx := t.Context()
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	var rows []market.TDXDailyRow
	for i := 0; i < 1100; i++ {
		close := []float64{11, 10.8, 10.6, 10.3, 10.1, 10, 9.9, 9.7, 9.4, 9.2, 9}[i%11]
		rows = append(rows, market.TDXDailyRow{Date: date, Market: "sh", Code: strconv.Itoa(600000 + i), Close: close, PrevClose: 10, Volume: 100})
	}
	// Seed the real raw-cache contract; Cached must execute the production source/parser/projection.
	if _, err := sources.Cache().Get(ctx, "tdx.day", date, "rows", true, func(context.Context) ([]byte, error) { return json.Marshal(rows) }, nil); err != nil {
		t.Fatal(err)
	}
	previous := sources.TDXFetch
	network := 0
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		network++
		return nil, fmt.Errorf("unexpected network")
	}
	t.Cleanup(func() { sources.TDXFetch = previous })
	key := resolve.Key{Dataset: DatasetID, Date: date}
	legacy, err := json.Marshal(breadthDay(date, SourceTDX, 1100))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, resolve.Record{Key: key, Payload: legacy, Basis: strings.TrimSuffix(Basis, "+bins-v1"), Status: contract.StatusOK, Finalized: true}); err != nil {
		t.Fatal(err)
	}
	r := NewResolver(testkit.ResolveClock(testkit.At("2026-11-23 18:00"), testkit.Calendar{}), 0)
	got, ok := r.Cached(ctx, key)
	want := []int{100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100}
	if !ok || got.Basis != Basis || got.Status != contract.StatusOK || !slices.Equal(got.Value.BinCounts, want) || got.Value.Up != 500 || got.Value.Flat != 100 || got.Value.Down != 500 || got.Value.Sample != 1100 || network != 0 {
		t.Fatalf("cached=%+v hit=%v network=%d", got, ok, network)
	}
	record, found, err := store.Get(ctx, key)
	var saved market.BreadthHistoryDay
	if err != nil || !found || record.Basis != Basis || !record.Finalized {
		t.Fatalf("stored=%+v found=%v err=%v", record, found, err)
	}
	if err := json.Unmarshal(record.Payload, &saved); err != nil || !slices.Equal(saved.BinCounts, want) {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
}

func TestBreadthGapGoesToBackfill(t *testing.T) {
	now := testkit.At("2026-11-20 16:00")
	finish := make(chan struct{})
	source := &testkit.Provider[market.BreadthHistoryDay]{ID: SourceTDX, Reply: func(req resolve.Request) (market.BreadthHistoryDay, resolve.Meta, error) {
		<-finish
		return breadthDay(req.Key.Date, SourceTDX, 1100), resolve.Meta{}, nil
	}}
	r := resolve.New(Spec(), testkit.ResolveClock(now, testkit.Calendar{}), nil, 0, &localSource{Provider: source})
	t.Cleanup(Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	ctx := context.Background()
	answer := make(chan market.BreadthHistory, 1)
	go func() { answer <- History(ctx, "2026-11-19", 1) }()
	select {
	case day := <-answer:
		close(finish)
		if len(day.Days) != 0 || !strings.Contains(day.Error, "0/1") {
			t.Fatalf("history should return before provider completes, got %+v", day)
		}
	case <-time.After(2 * time.Second):
		close(finish)
		t.Fatal("history blocked on online gap")
	}
	r.Backfill.Wait()
	got := History(ctx, "2026-11-19", 1)
	if len(got.Days) != 1 || got.Error != "" || source.Calls() != 1 {
		t.Fatalf("after backfill = %+v, provider calls=%d", got, source.Calls())
	}
}

func TestTDXBreadthExcludesZeroVolume(t *testing.T) {
	f, err := os.Open("testdata/tdx-and-relay-20261120.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	const date = "2026-11-20"
	reader := csv.NewReader(f)
	if _, err = reader.Read(); err != nil {
		t.Fatal(err)
	}
	parsePrice := func(value string) float64 {
		t.Helper()
		x, err := strconv.ParseFloat(value, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	var rows []market.TDXDailyRow
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		volume, err := strconv.ParseUint(row[3], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, market.TDXDailyRow{
			Date: date, Market: row[0][:2], Code: row[0][2:],
			Close: parsePrice(row[1]), PrevClose: parsePrice(row[2]), Volume: volume,
			AmountYuan: parsePrice(row[4]),
		})
	}

	// Use the actual provider projection with the active archive rows and real
	// zero-volume quotes from the relay-only set. The latter have stale prices
	// that would be counted as unchanged if the traded predicate regressed.
	provider := tdxProvider{fetch: func(context.Context, string) ([]market.TDXDailyRow, error) { return rows, nil }}
	got, _, err := provider.Fetch(context.Background(), resolve.Request{Key: resolve.Key{Date: date}})
	wantAmount := 2581567474.27 + 10455465952.33
	wantMedian := math.Round(((12.22/12.04-1)+(227.78/234.58-1))*5000) / 100
	if err != nil || got.Sample != 2 || got.Up != 1 || got.Down != 1 || got.Flat != 0 ||
		got.AmountYuan == nil || math.Abs(*got.AmountYuan-wantAmount) > 0.01 ||
		got.MedianPct == nil || math.Abs(*got.MedianPct-wantMedian) > 1e-10 {
		t.Fatalf("TDX projection = %+v, err=%v", got, err)
	}
}

// localSource 模拟经 sources 缓存的来源：在线取过的日子才有本地原始数据；离线读取（历史）其余返回 ErrNotCached。
type localSource struct {
	*testkit.Provider[market.BreadthHistoryDay]
	mu   sync.Mutex
	seen map[string]bool
}

func (s *localSource) Fetch(ctx context.Context, req resolve.Request) (market.BreadthHistoryDay, resolve.Meta, error) {
	s.mu.Lock()
	local := s.seen[req.Key.Date]
	s.mu.Unlock()
	if resolve.Offline(ctx) {
		if !local {
			return market.BreadthHistoryDay{}, resolve.Meta{}, resolve.ErrNotCached
		}
		return s.Reply(req)
	}
	v, m, err := s.Provider.Fetch(ctx, req)
	if err == nil {
		s.mu.Lock()
		if s.seen == nil {
			s.seen = map[string]bool{}
		}
		s.seen[req.Key.Date] = true
		s.mu.Unlock()
	}
	return v, m, err
}

func tdxSource() *localSource {
	return &localSource{Provider: &testkit.Provider[market.BreadthHistoryDay]{ID: SourceTDX,
		Reply: func(req resolve.Request) (market.BreadthHistoryDay, resolve.Meta, error) {
			return breadthDay(req.Key.Date, SourceTDX, 1100), resolve.Meta{}, nil
		}}}
}

// 没有任何环境变量：历史从本地原始数据现算；本地没有的日子补数后即可得。
func TestBreadthHistoryWithoutAnyEnv(t *testing.T) {
	now := testkit.At("2026-11-20 14:00")
	r := resolve.New(Spec(), testkit.ResolveClock(now, testkit.Calendar{}), nil, 0, tdxSource())
	t.Cleanup(Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	ctx := context.Background()
	History(ctx, "", 3)
	r.Backfill.Wait()
	got := History(ctx, "", 3)
	if got.Error != "" || len(got.Days) != 3 || got.Days[0].Date != "2026-11-17" || got.Days[2].Date != "2026-11-19" {
		t.Fatalf("history = %+v", got)
	}
}

// 盘后包发布（定稿时刻）之前不请求当天的包；之后补数取到。
func TestSameDayTDXPrefetchWaitsUntilAfterPublication(t *testing.T) {
	const date = "2026-11-20"
	now := testkit.At(date + " 16:40")
	source := tdxSource()
	r := resolve.New(Spec(), testkit.ResolveClock(now, testkit.Calendar{}), nil, 0, source)
	t.Cleanup(Use(r))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	ctx := context.Background()
	Prefetch(ctx, date)
	r.Backfill.Wait()
	if source.Calls() != 0 {
		t.Fatal("广度定稿时间之前请求了当天盘后包")
	}
	now.Set(date + " 16:41")
	Prefetch(ctx, date)
	r.Backfill.Wait()
	if got := History(ctx, date, 1); len(got.Days) != 1 || source.Calls() != 1 {
		t.Fatalf("当日盘后包未取到：%+v calls=%d", got, source.Calls())
	}
}

// 只读打开的库（guanlan-data / MCP）存不下补来的数据：不排补数。
func TestReadOnlyBreadthHistoryDoesNotBackfill(t *testing.T) {
	now := testkit.At("2026-11-20 16:00")
	source := tdxSource()
	r := resolve.New(Spec(), testkit.ResolveClock(now, testkit.Calendar{}), nil, 0, source)
	t.Cleanup(Use(r))
	t.Cleanup(sources.Use(resolve.ReadOnly(resolve.NewMemStore())))
	got := History(context.Background(), "2026-11-19", 1)
	r.Backfill.Wait()
	if len(got.Days) != 0 || !strings.Contains(got.Error, "0/1") || strings.Contains(got.Error, "后台补数") || source.Calls() != 0 {
		t.Fatalf("read-only history = %+v, provider calls=%d", got, source.Calls())
	}
}
