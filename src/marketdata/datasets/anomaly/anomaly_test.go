package anomaly

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"gorm.io/gorm"
)

// cannedJSON 是一份最小 push2ex getAllStockChanges 返回：封涨停板 + 火箭发射两条。
func cannedJSON() string {
	return `{"data":{"tc":2,"allstock":[
		{"tm":145039,"c":"600691","m":1,"n":"潞化科技","t":4,"i":"2.44,22890,0,0.0991"},
		{"tm":142100,"c":"000001","m":0,"n":"平安银行","t":8201,"i":"0.031234,12.30"}
	]}}`
}

func fakeGetter(body string, err error) func(ctx context.Context, endpoint, referer string) ([]byte, error) {
	return func(context.Context, string, string) ([]byte, error) {
		if err != nil {
			return nil, err
		}
		return []byte(body), nil
	}
}

func TestParseItemFields(t *testing.T) {
	cases := []struct {
		name        string
		data        string
		changeType  int
		expectPrice float64
		expectRate  float64
		expectVol   int64
	}{
		{"火箭发射-涨跌幅,现价", "0.052345,15.68", 8201, 15.68, 5.2345, 0},
		{"加速下跌-涨跌幅,现价", "-0.031234,10.25", 8204, 10.25, -3.1234, 0},
		{"有大买盘-量,现价,涨跌幅,额", "100000,25.30,0.05,2530000.00", 64, 25.30, 5, 100000},
		{"60日大幅上涨-阶段幅,现价,当日涨跌幅", "0.067901,27.49000,0.060571", 8215, 27.49, 6.0571, 0},
		{"60日大幅下跌-阶段幅,现价,当日涨跌幅", "-0.052067,6.20000,-0.050536", 8216, 6.20, -5.0536, 0},
		{"向上缺口-幅度,现价,当日涨跌幅", "0.041200,18.20000,0.041200", 8211, 18.20, 4.12, 0},
		{"向下缺口-幅度,现价,当日涨跌幅", "-0.099817,19.66000,-0.099817", 8212, 19.66, -9.9817, 0},
		{"大笔买入-量,现价,涨跌幅,额", "15204345,7.57,-0.028947,11500000.00", 8193, 7.57, -2.8947, 15204345},
		{"封涨停板-现价,封单量,?,涨跌幅", "12.50,5000000,0,0.10", 4, 12.50, 10.0, 5000000},
		{"打开涨停板-现价,涨跌幅", "11.80,0.095", 16, 11.80, 9.5, 0},
		{"60日新高-现价,现价,涨跌幅", "35.20,35.20,0.08", 8213, 35.20, 8.0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := &Change{}
			parseItemFields(tc.data, item, tc.changeType)
			if math.Abs(item.Price-tc.expectPrice) > 0.001 || math.Abs(item.ChangeRate-tc.expectRate) > 0.001 || item.Volume != tc.expectVol {
				t.Fatalf("got price=%.4f rate=%.4f vol=%d", item.Price, item.ChangeRate, item.Volume)
			}
		})
	}
}

func TestFormatClockAndTypeName(t *testing.T) {
	if formatClock(145039) != "14:50:39" || formatClock(93015) != "09:30:15" || formatClock(150000) != "15:00:00" {
		t.Fatalf("formatClock wrong")
	}

	for code, want := range map[int]string{
		8201: "火箭发射", 8202: "快速反弹", 8193: "大笔买入", 4: "封涨停板", 8: "封跌停板",
		16: "打开涨停板", 32: "打开跌停板", 64: "有大买盘", 128: "有大卖盘", 99999: "类型99999",
	} {
		if got := changeTypeName(code); got != want {
			t.Errorf("changeTypeName(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestProviderSupportsOnlyLatestDay(t *testing.T) {
	p := eastmoneyProvider{}
	if _, ok := p.Supports(resolve.Request{Key: resolve.Key{Date: "2026-11-20"}, Today: "2026-11-20"}); !ok {
		t.Fatalf("latest day should be supported")
	}
	if _, ok := p.Supports(resolve.Request{Key: resolve.Key{Date: "2026-11-20"}, Today: "2026-11-21"}); ok {
		t.Fatalf("historical day must not be supported (push2ex is a live stream)")
	}
}

func newTestClock(at string) (*testkit.Clock, resolve.Clock) {
	clk := testkit.At(at)
	return clk, testkit.ResolveClock(clk, testkit.Calendar{})
}

func TestChangesRequestsAndParsesPage(t *testing.T) {
	_, clock := newTestClock("2026-11-20 10:30")
	get := func(_ context.Context, endpoint, referer string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		if u.Host != "push2ex.eastmoney.com" || u.Path != "/getAllStockChanges" ||
			referer != stockChangesReferer || q.Get("type") != "4,8201" ||
			q.Get("pageindex") != "2" || q.Get("pagesize") != "50" {
			return nil, fmt.Errorf("unexpected request: %s, referer=%s", endpoint, referer)
		}
		return []byte("callback(" + strings.ReplaceAll(cannedJSON(), "\n", "") + ")"), nil
	}
	env := ChangesWith(t.Context(), clock, get, []int{4, 8201}, 2, 50)
	if env.Status != contract.StatusOK || env.Layer != resolve.LayerLive || len(env.Value.Rows) != 2 {
		t.Fatalf("unexpected observation: %+v", env)
	}
	row := env.Value.Rows[0]
	if row.TypeName != "封涨停板" || row.Price != 2.44 || row.Volume != 22890 ||
		row.Code != "sh600691" || env.Value.Rows[1].Code != "sz000001" ||
		env.Key.Date != "2026-11-20" || env.AsOf != "2026-11-20 14:50:39" {
		t.Fatalf("unexpected parsed observation: %+v", env)
	}
}

func TestChangesDoesNotFetchAcrossCalendarDays(t *testing.T) {
	for _, at := range []string{"2026-11-21 00:05", "2026-11-21 09:00", "2026-11-23 08:30"} {
		t.Run(at, func(t *testing.T) {
			_, clock := newTestClock(at)
			var calls atomic.Int32
			get := func(_ context.Context, _, _ string) ([]byte, error) {
				calls.Add(1)
				return []byte(cannedJSON()), nil
			}
			env := ChangesWith(t.Context(), clock, get, nil, 0, 50)
			if env.Status != contract.StatusUnavailable || env.Key.Date != "2026-11-20" || calls.Load() != 0 {
				t.Fatalf("cross-day fetch: %+v, calls=%d", env, calls.Load())
			}
		})
	}
}

func TestChangesUpstreamFailureFallsBackToStale(t *testing.T) {

	clk, clock := newTestClock("2026-11-20 10:30")
	var failing atomic.Bool
	get := func(_ context.Context, _, _ string) ([]byte, error) {
		if failing.Load() {
			return nil, errors.New("上游 503")
		}
		return []byte(cannedJSON()), nil
	}
	r := resolve.New(Spec(), clock, nil, 0, eastmoneyProvider{get: get, clock: clock})
	r.Breaker = resolve.NewBreaker()

	first := r.Resolve(context.Background(), resolve.Key{Params: paramsKey([]int{4}, 0, 50)})
	if first.Status != contract.StatusOK || len(first.Value.Rows) == 0 {
		t.Fatalf("first resolve status=%s rows=%d", first.Status, len(first.Value.Rows))
	}

	// 收盘后上游抖动：同一解析器、同一 key，换成失败，应回退当日最近一次成功快照（stale，非空）。
	clk.Set("2026-11-20 16:15")
	failing.Store(true)
	second := r.Resolve(context.Background(), resolve.Key{Params: paramsKey([]int{4}, 0, 50)})
	if second.Status != contract.StatusStale || len(second.Value.Rows) == 0 {
		t.Fatalf("fallback status=%s rows=%d issues=%v", second.Status, len(second.Value.Rows), second.Issues)
	}
}

func TestChangesUpstreamFailureWithoutMemoIsUnavailable(t *testing.T) {

	_, clock := newTestClock("2026-11-20 10:30")
	r := NewResolver(clock, fakeGetter("", errors.New("上游 503")))
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	env := Changes(context.Background(), []int{4}, 0, 50)
	if env.Status != contract.StatusUnavailable {
		t.Fatalf("status=%s, want unavailable; issues=%v", env.Status, env.Issues)
	}
	if env.HasValue() {
		t.Fatalf("failed fetch must not look like a value")
	}
}

func TestStripJSONP(t *testing.T) {
	if got := stripJSONP("callback({\"a\":1})"); got != "{\"a\":1}" {
		t.Fatalf("stripJSONP = %q", got)
	}
	if got := stripJSONP("{\"a\":1}"); got != "{\"a\":1}" {
		t.Fatalf("plain json = %q", got)
	}
}

func TestParamsKeyRoundTrip(t *testing.T) {
	types, page, size := parseParams(paramsKey([]int{4, 8201, 8204}, 2, 50))
	if len(types) != 3 || types[0] != 4 || types[1] != 8201 || types[2] != 8204 || page != 2 || size != 50 {
		t.Fatalf("round trip: %v %d %d", types, page, size)
	}
}

func TestChangesPersistsIntradayDraftAndRecoversAcrossRestart(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	clk, clock := newTestClock("2026-11-20 10:30")
	r1 := NewResolver(clock, fakeGetter(cannedJSON(), nil))
	r1.Breaker = resolve.NewBreaker()
	key := resolve.Key{Params: paramsKey([]int{4}, 0, 50)}
	first := r1.Resolve(context.Background(), key)
	if first.Status != contract.StatusOK || len(first.Value.Rows) != 2 {
		t.Fatalf("first resolve status=%s rows=%d", first.Status, len(first.Value.Rows))
	}

	// 等待异步盘中草稿落入 Store。
	draftKey := resolve.Key{Dataset: DatasetID, Date: "2026-11-20", Params: key.Params}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if rec, ok, err := store.GetDraft(t.Context(), draftKey); err != nil {
			t.Fatal(err)
		} else if ok {
			if rec.Finalized || !rec.IntradayDraft {
				t.Fatalf("invalid draft: %+v", rec)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("盘中草稿未在预期时间内写入 Store")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if rec, found, err := store.Get(t.Context(), draftKey); err != nil || found {
		t.Fatalf("unexpected archive during live session: %+v, found=%t, err=%v", rec, found, err)
	}

	// 模拟进程重启（新建空 memo 的解析器）且上游故障：应从 Store 读出当日盘中草稿并标 stale。
	clk.Set("2026-11-20 10:35")
	r2 := NewResolver(clock, fakeGetter("", errors.New("上游 503")))
	r2.Breaker = resolve.NewBreaker()
	recovered := r2.Resolve(context.Background(), key)
	if recovered.Status != contract.StatusStale || recovered.Layer != resolve.LayerStale || len(recovered.Value.Rows) != 2 || recovered.AsOf != first.AsOf || recovered.Key != first.Key {
		t.Fatalf("restart recovery got status=%s layer=%s rows=%d issues=%v",
			recovered.Status, recovered.Layer, len(recovered.Value.Rows), recovered.Issues)
	}
}

func TestAfterCloseObservationNeverBecomesFinalized(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := testsupport.TempDB(t)
		store := resolve.NewGormStore(func() *gorm.DB { return conn })
		_, clock := newTestClock("2026-11-20 16:15")
		r := resolve.New(Spec(), clock, store, 0, eastmoneyProvider{get: fakeGetter(cannedJSON(), nil), clock: clock})
		r.Breaker = resolve.NewBreaker()
		env := r.Resolve(t.Context(), resolve.Key{Date: "2026-11-20", Params: paramsKey(nil, 0, 50)})
		synctest.Wait()
		if env.Status != contract.StatusOK {
			t.Fatalf("closing observation = %+v", env)
		}
		if rec, found, err := store.Get(t.Context(), env.Key); err != nil || found {
			t.Fatalf("unexpected settled record: %+v, found=%t, err=%v", rec, found, err)
		}
		if rec, found, err := store.GetDraft(t.Context(), env.Key); err != nil || found {
			t.Fatalf("unexpected after-close draft: %+v, found=%t, err=%v", rec, found, err)
		}
	})
}

func TestChangesRecoversPreviousSessionDraftAfterMidnight(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	clk, clock := newTestClock("2026-11-20 14:55")
	r1 := NewResolver(clock, fakeGetter(cannedJSON(), nil))
	r1.Breaker = resolve.NewBreaker()
	key := resolve.Key{Params: paramsKey([]int{4}, 0, 50)}
	first := r1.Resolve(context.Background(), key)
	if first.Status != contract.StatusOK || len(first.Value.Rows) != 2 {
		t.Fatalf("intraday resolve = %+v", first)
	}

	draftKey := resolve.Key{Dataset: DatasetID, Date: "2026-11-20", Params: key.Params}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok, err := store.GetDraft(t.Context(), draftKey); err != nil {
			t.Fatal(err)
		} else if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("intraday draft was not persisted in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Cross midnight into Saturday 01:30 and Monday pre-open 01:30:
	// calendar Today != LatestSession ("2026-11-20"), eastmoneyProvider rejects non-today,
	// yet DraftOnly must still recover the saved 2026-11-20 closing draft from Store.
	for _, afterMidnight := range []string{"2026-11-21 01:30", "2026-11-23 01:30"} {
		clk.Set(afterMidnight)
		r2 := NewResolver(clock, fakeGetter("", errors.New("must not dial after midnight")))
		r2.Breaker = resolve.NewBreaker()
		got := r2.Resolve(resolve.WithFresh(context.Background()), key)
		if got.Status != contract.StatusStale || got.Layer != resolve.LayerStale ||
			got.Key.Date != "2026-11-20" || len(got.Value.Rows) != 2 || got.AsOf != first.AsOf {
			t.Fatalf("at %s: want stale draft for 2026-11-20, got status=%s layer=%s date=%s rows=%d asOf=%q issues=%v",
				afterMidnight, got.Status, got.Layer, got.Key.Date, len(got.Value.Rows), got.AsOf, got.Issues)
		}
	}
}
