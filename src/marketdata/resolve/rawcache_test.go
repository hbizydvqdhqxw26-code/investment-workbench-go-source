package resolve_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// 像日线：收盘日的原始返回取到一次就留在本地，之后只读本地；离线读取未命中时不发网络请求。
func TestRawCacheKeepsSettledResponsesAndServesOffline(t *testing.T) {
	ctx := context.Background()
	c := resolve.RawCache{Store: resolve.NewMemStore()}
	calls := 0
	fetch := func(context.Context) ([]byte, error) { calls++; return []byte(`{"ok":true}`), nil }
	if _, err := c.Get(resolve.WithOffline(ctx), "src", friday, "u1", true, fetch, nil); !errors.Is(err, resolve.ErrNotCached) || calls != 0 {
		t.Fatalf("offline miss must not fetch: %v calls=%d", err, calls)
	}
	for range 3 {
		body, err := c.Get(ctx, "src", friday, "u1", true, fetch, nil)
		if err != nil || string(body) != `{"ok":true}` {
			t.Fatalf("cached body: %s %v", body, err)
		}
	}
	if calls != 1 {
		t.Fatalf("settled response fetched %d times, want 1", calls)
	}
	if body, err := c.Get(resolve.WithOffline(ctx), "src", friday, "u1", true, fetch, nil); err != nil || string(body) != `{"ok":true}` {
		t.Fatalf("offline hit: %s %v", body, err)
	}
	// 今天（未收盘）与不成功的返回都不缓存。
	_, _ = c.Get(ctx, "src", friday, "live", false, fetch, nil)
	_, _ = c.Get(ctx, "src", friday, "live", false, fetch, nil)
	_, _ = c.Get(ctx, "src", friday, "bad", true, fetch, func([]byte) bool { return false })
	_, _ = c.Get(ctx, "src", friday, "bad", true, fetch, func([]byte) bool { return false })
	if calls != 5 {
		t.Fatalf("live / failed responses must not be cached: calls=%d", calls)
	}
}

// 结果读时现算：Cached 只用本地（离线来源 + 本进程记住的结果）得到收盘日结果，取不全就返回 false，不发网络请求。
func TestCachedDerivesFromLocalOnlyAndRemembers(t *testing.T) {
	clk := testkit.At("2026-11-23 10:30")
	online := 0
	p := &testkit.Provider[sample]{ID: "src", Reply: func(req resolve.Request) (sample, resolve.Meta, error) {
		return sample{N: 7, Complete: true}, resolve.Meta{}, nil
	}}
	offlineAware := offlineProvider{inner: p, onlineCalls: &online}
	r := resolve.New(spec(), testkit.ResolveClock(clk, testkit.Calendar{}), nil, 0, offlineAware)
	ctx := context.Background()
	if _, ok := r.Cached(ctx, resolve.Key{Date: friday}); ok {
		t.Fatal("nothing local yet: Cached must miss")
	}
	if env := r.Resolve(ctx, resolve.Key{Date: friday}); env.Value.N != 7 || online != 1 {
		t.Fatalf("online resolve: %+v online=%d", env, online)
	}
	env, ok := r.Cached(ctx, resolve.Key{Date: friday})
	if !ok || env.Value.N != 7 || online != 1 {
		t.Fatalf("settled result must be remembered without another fetch: %+v ok=%v online=%d", env, ok, online)
	}
}

// offlineProvider 模拟用 RawCache 的来源：离线模式下只有在线取过的日子才有本地数据。
type offlineProvider struct {
	inner       *testkit.Provider[sample]
	onlineCalls *int
}

func (p offlineProvider) Name() string { return p.inner.Name() }
func (p offlineProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return p.inner.Supports(req)
}
func (p offlineProvider) Fetch(ctx context.Context, req resolve.Request) (sample, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		return sample{}, resolve.Meta{}, resolve.ErrNotCached
	}
	*p.onlineCalls++
	return p.inner.Fetch(ctx, req)
}

// 像 Excel：输入列（原始返回）存着，公式列（结果）入库就算好存下，记着是哪版公式（Spec.Basis）算的。
// 同一版公式：直接读存好的值；公式改了：用本地输入重新算一遍并覆盖（往下拖公式），不发网络请求。
func TestStoredResultsFollowFormulaVersion(t *testing.T) {
	clk := testkit.At("2026-11-23 10:30")
	store := resolve.NewMemStore()
	n, computed := 7, 0
	local := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		computed++
		return sample{N: n, Complete: true}, resolve.Meta{}, nil
	}}
	v1 := spec()
	r := resolve.New(v1, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local)
	ctx := context.Background()
	if env, ok := r.Cached(ctx, resolve.Key{Date: friday}); !ok || env.Value.N != 7 || computed != 1 {
		t.Fatalf("first read computes from local inputs and stores: %+v computed=%d", env, computed)
	}
	again := resolve.New(v1, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local) // 新进程、同一版公式
	if env, ok := again.Cached(ctx, resolve.Key{Date: friday}); !ok || env.Value.N != 7 || computed != 1 {
		t.Fatalf("same formula must read the stored value: %+v computed=%d", env, computed)
	}
	v2 := spec()
	v2.Basis = "新公式"
	n = 9
	changed := resolve.New(v2, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local)
	if env, ok := changed.Cached(ctx, resolve.Key{Date: friday}); !ok || env.Value.N != 9 || computed != 2 {
		t.Fatalf("changed formula must recompute from local inputs: %+v computed=%d", env, computed)
	}
	rec, _, _ := store.Get(ctx, resolve.Key{Dataset: "sample", Date: friday})
	if rec.Basis != "新公式" || string(rec.Payload) != `{"n":9,"complete":true,"empty":false}` {
		t.Fatalf("stored value must follow the new formula: %+v", rec)
	}
}

// 批量读已存结果（指数日线、分位历史走这里）同样按公式版本：旧版本的结果当缺口，调用方补数时用本地输入重算。
func TestStoredSubjectTreatsOldFormulaAsMissing(t *testing.T) {
	clk := testkit.At("2026-11-23 10:30")
	store := resolve.NewMemStore()
	local := &testkit.Provider[sample]{ID: "src", Reply: func(resolve.Request) (sample, resolve.Meta, error) {
		return sample{N: 7, Complete: true}, resolve.Meta{}, nil
	}}
	ctx := context.Background()
	v1 := spec()
	if _, ok := resolve.New(v1, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local).Cached(ctx, resolve.Key{Date: friday}); !ok {
		t.Fatal("seed failed")
	}
	got, missing := resolve.New(v1, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local).Stored(ctx, []string{friday})
	if len(got) != 1 || len(missing) != 0 {
		t.Fatalf("same formula: got %d missing %v", len(got), missing)
	}
	v2 := spec()
	v2.Basis = "新公式"
	got, missing = resolve.New(v2, testkit.ResolveClock(clk, testkit.Calendar{}), store, 0, local).Stored(ctx, []string{friday})
	if len(got) != 0 || len(missing) != 1 || missing[0] != friday {
		t.Fatalf("old formula must be a gap: got %d missing %v", len(got), missing)
	}
}

// Keep 用新取到的在线返回替换本地那份（数据集核对结果完整后才调用；本地那份是坏的时由它换掉）。
func TestRawCacheKeepReplacesStoredResponse(t *testing.T) {
	ctx := context.Background()
	c := resolve.RawCache{Store: resolve.NewMemStore()}
	bad := func(context.Context) ([]byte, error) { return []byte(`bad`), nil }
	if _, err := c.Get(ctx, "src", friday, "u1", true, bad, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Keep(ctx, "src", friday, "u1", []byte(`good`)); err != nil {
		t.Fatal(err)
	}
	body, err := c.Get(resolve.WithOffline(ctx), "src", friday, "u1", true, bad, nil)
	if err != nil || string(body) != `good` {
		t.Fatalf("after Keep: %s %v", body, err)
	}
}
