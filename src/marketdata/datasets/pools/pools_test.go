package pools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tidwall/gjson"
	"net/url"
	"path/filepath"
	"reflect"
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

func TestSettledOnOnlyReturnsCompleteFrozenPoolsOffline(t *testing.T) {
	const day = "2026-11-20"
	oldLookup := market.TradingDayLookup
	calendarCalls := 0
	market.TradingDayLookup = func(time.Time) (bool, string, error) { calendarCalls++; return true, "", nil }
	t.Cleanup(func() { market.TradingDayLookup = oldLookup })
	for _, tc := range []struct {
		name            string
		seed, finalized bool
		status          string
		incomplete      bool
		want            bool
	}{
		{"frozen OK", true, true, contract.StatusOK, false, true},
		{"missing", false, false, contract.StatusOK, false, false},
		{"not finalized", true, false, contract.StatusOK, false, false},
		{"partial", true, true, contract.StatusPartial, false, false},
		{"unavailable", true, true, contract.StatusUnavailable, false, false},
		{"incomplete payload", true, true, contract.StatusOK, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))
			fixed := testkit.At("2026-11-23 20:00")
			clk := resolve.Clock{Now: fixed.Now, Calendar: resolve.MarketCalendar{}, Location: market.TradingLocation}
			onlineCalls := 0
			r := NewResolver(clk, func(context.Context, string, string) ([]byte, error) {
				onlineCalls++
				return nil, errors.New("unexpected online request")
			}, 0)
			t.Cleanup(Use(r))
			if tc.seed {
				snap := market.PoolSnapshot{Date: "20261120", ZT: []market.PoolStock{{Code: "600001"}}}
				if tc.incomplete {
					snap.Errors = map[string]string{"DT": "missing"}
				}
				payload, err := json.Marshal(snap)
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Put(t.Context(), resolve.Record{Key: resolve.Key{Dataset: DatasetID, Date: day}, Payload: payload, Status: tc.status, Basis: Basis, Provider: SourceTHS, Finalized: tc.finalized, AsOf: day + " 16:00:00", FetchedAt: day + " 16:01:00"}); err != nil {
					t.Fatal(err)
				}
			}
			for _, ctx := range []context.Context{t.Context(), resolve.WithOffline(t.Context())} {
				snap, ok := SettledOn(ctx, "  "+day+"  ")
				if ok != tc.want {
					t.Fatalf("ok=%v want=%v snapshot=%+v", ok, tc.want, snap)
				}
				if ok {
					if snap.Date != "20261120" || snap.RequestedDate != day || snap.Layer != "frozen" || snap.Status != contract.StatusOK || snap.Basis != Basis || snap.Provider != SourceTHS || len(snap.ZT) != 1 || snap.FetchedAt != day+" 16:01:00" {
						t.Fatalf("snapshot metadata lost: %+v", snap)
					}
				} else if !reflect.DeepEqual(snap, market.PoolSnapshot{}) {
					t.Fatalf("miss should return zero snapshot: %+v", snap)
				}
			}
			if onlineCalls != 0 || calendarCalls != 0 {
				t.Fatalf("offline calls: sources=%d calendar=%d", onlineCalls, calendarCalls)
			}
		})
	}
}

// fakeWeb 按「来源 + 交易日」脚本化上游响应，并记录调用。
type fakeWeb struct {
	mu            sync.Mutex
	calls         []string
	emDown        bool            // 东财全部失败
	emFail        map[string]bool // 东财某个池失败（ZT/ZB/DT/YZT）
	emQDate       string          // 东财 qdate 覆盖（默认=请求日）
	thsDown       bool
	quotesPartial bool // 全市场行情不完整（盘中名单不能算）
	ztRows        int  // 同花顺涨停池行数（测分页）
	noPriorHeight bool
}

var emKinds = map[string]string{"getTopicZTPool": "ZT", "getTopicZBPool": "ZB", "getTopicDTPool": "DT", "getYesterdayZTPool": "YZT"}

func (w *fakeWeb) get(_ context.Context, endpoint, _ string) ([]byte, error) {
	u, _ := url.Parse(endpoint)
	q := u.Query()
	date := q.Get("date")
	w.mu.Lock()
	w.calls = append(w.calls, u.Host+u.Path+"?"+date)
	w.mu.Unlock()
	switch {
	case u.Host == "push2ex.eastmoney.com":
		kind := emKinds[strings.TrimPrefix(u.Path, "/")]
		if w.emDown || w.emFail[kind] {
			return nil, errors.New("东财 connection reset")
		}
		qdate := date
		if w.emQDate != "" {
			qdate = w.emQDate
		}
		row := map[string]string{
			"ZT":  `{"c":"600001","n":"甲","lbc":2,"fbt":93000,"p":11000,"zdp":10}`,
			"ZB":  `{"c":"600002","n":"乙","zbc":1}`,
			"DT":  `{"c":"600003","n":"丙"}`,
			"YZT": `{"c":"600001","n":"甲","ylbc":1,"p":11000,"ztp":11000,"zdp":10}`,
		}[kind]
		return []byte(fmt.Sprintf(`{"rc":0,"data":{"tc":1,"qdate":%s,"pool":[%s]}}`, qdate, row)), nil
	case u.Host == "data.10jqka.com.cn":
		if w.thsDown {
			return nil, errors.New("同花顺超时")
		}
		ep := filepath.Base(u.Path)
		switch ep {
		case "continuous_limit_up":
			if w.noPriorHeight && date == "20261119" {
				return nil, errors.New("连板高度源超时")
			}
			return []byte(`{"status_code":0,"data":[{"height":3,"number":1,"code_list":[{"code":"600001"}]}]}`), nil
		case "limit_up_pool":
			n := w.ztRows
			if n == 0 {
				n = 1
			}
			page := q.Get("page")
			start := 0
			if page == "2" {
				start = market.THSPageSize
			}
			var rows []string
			highDays := "首板"
			if w.noPriorHeight && date == "20261119" {
				highDays = ""
			}
			for i := start; i < n && i < start+market.THSPageSize; i++ {
				rows = append(rows, fmt.Sprintf(`{"code":"6%05d","name":"股%d","latest":11,"change_rate":10,"high_days":"%s","reason_type":"设备","first_limit_up_time":"1763602200"}`, i+1, i, highDays))
			}
			return []byte(fmt.Sprintf(`{"status_code":0,"data":{"date":"%s","page":{"total":%d},"info":[%s]}}`, date, n, strings.Join(rows, ","))), nil
		case "open_limit_pool":
			if q.Get("field") != "199112,9002,48,1968584,19,3475914,9003,10,9004,330323,330324" || q.Get("filter") != "HS,GEM2STAR" {
				return nil, fmt.Errorf("invalid ZB fields: %s", endpoint)
			}
			return []byte(fmt.Sprintf(`{"status_code":0,"data":{"date":"%s","page":{"total":2},"info":[{"code":"600010","name":"炸1"},{"code":"600011","name":"炸2"}]}}`, date)), nil
		case "lower_limit_pool":
			if q.Get("field") != "199112,10,330333,330334,1968584,3475914,9004" || q.Get("filter") != "HS,GEM2STAR" {
				return nil, fmt.Errorf("invalid DT fields: %s", endpoint)
			}
			return []byte(fmt.Sprintf(`{"status_code":0,"data":{"date":"%s","page":{"total":0},"info":[]}}`, date)), nil
		}
	}
	return nil, fmt.Errorf("unexpected %s", endpoint)
}

func (w *fakeWeb) count(substr string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, c := range w.calls {
		if strings.Contains(c, substr) {
			n++
		}
	}
	return n
}

func (w *fakeWeb) fetchTDX(_ context.Context, date string) ([]market.TDXDailyRow, error) {
	return []market.TDXDailyRow{{Date: date, Market: "sh", Code: "600001", Name: "甲",
		Close: 11.32, PrevClose: 10.29, High: 11.32, Low: 10.28, Volume: 500, AmountYuan: 5400}}, nil
}

// liveQuotes 全市场行情数据集的替身（盘中昨涨停的今价从这里取）。
func (w *fakeWeb) liveQuotes(context.Context) ([]market.MarketSnapshotRow, bool, error) {
	w.mu.Lock()
	w.calls = append(w.calls, "quotes.market")
	w.mu.Unlock()
	v := func(x float64) *float64 { return &x }
	return []market.MarketSnapshotRow{{Code: "sh600001", Name: "甲", Price: v(10.32), PreClose: v(10.00), LimitUp: v(11.00),
		AsOf: "2026-11-20 10:30:00"}}, false, nil
}

// liveQuotesState 全市场行情数据集的替身（盘中名单从这里算）：甲涨停、乙炸板、丙跌停。
func (w *fakeWeb) liveQuotesState(context.Context) ([]market.MarketSnapshotRow, market.QuotesState, error) {
	w.mu.Lock()
	w.calls = append(w.calls, "quotes.full")
	w.mu.Unlock()
	v := func(x float64) *float64 { return &x }
	row := func(code, name string, open, high, low, price float64) market.MarketSnapshotRow {
		return market.MarketSnapshotRow{Code: code, Name: name, PreClose: v(10), Open: v(open), High: v(high), Low: v(low), Price: v(price),
			Volume: v(1000), AsOf: "2026-11-20 10:30:00"}
	}
	rows := []market.MarketSnapshotRow{row("sh600001", "甲", 10.2, 11, 10.1, 11), row("sh600002", "乙", 10, 11, 10, 10.5), row("sh600003", "丙", 9.5, 9.6, 9, 9)}
	return rows, market.QuotesState{Partial: w.quotesPartial, Error: "测试：行情缺一批"}, nil
}

type fixture struct {
	clock *testkit.Clock
	web   *fakeWeb
	store *resolve.MemStore
	r     *resolve.Resolver[market.PoolSnapshot]
}

func newFixture(t *testing.T, at string) *fixture {
	t.Helper()
	f := &fixture{clock: testkit.At(at), web: &fakeWeb{}, store: resolve.NewMemStore()}
	t.Cleanup(sources.Use(f.store)) // 在线原始返回的本地缓存
	clock := testkit.ResolveClock(f.clock, testkit.Calendar{})
	f.r = NewResolver(clock, f.web.get, 0)
	for i, provider := range f.r.Providers {
		if ths, ok := provider.(thsProvider); ok {
			ths.fetchTDX, ths.liveQuotes = f.web.fetchTDX, f.web.liveQuotes
			f.r.Providers[i] = ths
		}
		if q, ok := provider.(*quotesProvider); ok {
			q.fetchTDX, q.liveQuotes = f.web.fetchTDX, f.web.liveQuotesState
		}
	}
	f.r.Breaker = resolve.NewBreaker()
	restore := Use(f.r)
	t.Cleanup(func() {
		f.r.Backfill.Wait()
		restore()
	})
	return f
}

// 2026-11-20 周五。盘中名单由全市场行情算出，同花顺盘中三池只挂细节，东财不被请求。
func TestLiveComputesListsFromQuotesWithTHSDetails(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	snap := Snapshot(context.Background(), "")
	if snap.Status != contract.StatusOK || snap.Date != "20261120" || snap.Layer != "live" || snap.Provider != SourceQuotesLive || snap.Basis == "" {
		t.Fatalf("live snapshot: %+v", snap)
	}
	if snap.Counts.ZT != 1 || snap.ZT[0].Code != "600001" || snap.ZT[0].Reason != "设备" || snap.ZT[0].FirstSeal == "" ||
		snap.Counts.ZB != 1 || snap.ZB[0].Code != "600002" || snap.Counts.DT != 1 || snap.DT[0].Code != "600003" {
		t.Fatalf("computed lists with THS details: %+v", snap)
	}
	// 前 40 份盘后包里甲天天涨停，链触底为未知，连板数用同花顺的 3；昨涨停（甲）今日封住即晋级。
	if snap.ZT[0].BoardCount == nil || *snap.ZT[0].BoardCount != 3 || snap.Counts.YZT != 1 || snap.YZT[0].Promoted == nil || !*snap.YZT[0].Promoted ||
		snap.YZT[0].FirstSeal == "" {
		t.Fatalf("boards / yesterday (with yesterday's THS first seal): %+v %+v", snap.ZT[0], snap.YZT)
	}
	if f.web.count("push2ex.eastmoney.com/") != 0 {
		t.Fatal("行情完整时不应请求东财四池", f.web.calls)
	}
}

func TestSettledPoolsBuildYZTFromPrevTHSAndTDX(t *testing.T) {
	f := newFixture(t, "2026-11-20 17:00")
	snap := Snapshot(context.Background(), "20261120")
	if snap.Status != contract.StatusOK || snap.Provider != "ths-datacenter+tdx-daily-package" ||
		snap.Counts.ZT != 1 || snap.Counts.ZB != 2 || snap.Counts.DT != 0 || snap.Counts.YZT != 1 ||
		snap.YZT[0].Code != "600001" || snap.YZT[0].PrevBoard == nil || *snap.YZT[0].PrevBoard != 3 ||
		snap.YZT[0].Price == nil || *snap.YZT[0].Price != 11.32 ||
		snap.YZT[0].ChangePct == nil || *snap.YZT[0].ChangePct != 10.01 ||
		len(snap.Promotion) != 1 || snap.Promotion[0].Promoted != 1 {
		t.Fatalf("settled snapshot: provider=%s status=%s counts=%+v yzt=%+v issues=%v",
			snap.Provider, snap.Status, snap.Counts, snap.YZT, snap.Issues)
	}
	if f.web.count("push2ex") != 0 || f.web.count("/limit_up_pool?20261119") != 1 {
		t.Fatalf("expected THS previous trading day with no Eastmoney calls: %v", f.web.calls)
	}
}

func TestSettledYZTKeepsMembersWithoutPriorHeight(t *testing.T) {
	f := newFixture(t, "2026-11-20 17:00")
	f.web.noPriorHeight = true
	f.web.emDown = true
	snap := Snapshot(t.Context(), "20261120")
	if len(snap.YZT) != 1 || snap.Counts.YZT != 1 || snap.YZT[0].PrevBoard != nil ||
		snap.YZT[0].ChangePct == nil || snap.YZT[0].Promoted == nil || !*snap.YZT[0].Promoted || len(snap.Promotion) != 0 {
		t.Fatalf("高度未知只影响按连板分层的统计: %+v", snap)
	}
	for _, issue := range snap.Issues {
		if issue.Code == "yzt_prior_height" {
			return
		}
	}
	t.Fatalf("应标明按连板高度统计不全: %+v", snap.Issues)
}

func TestYZTAvailableBeyondEastmoneyWindow(t *testing.T) {
	f := newFixture(t, "2026-11-20 17:00")
	days, err := f.r.Clock.TradingDaysBack("2026-11-20", 201)
	if err != nil {
		t.Fatal(err)
	}
	snap := Snapshot(context.Background(), days[200])
	if snap.Status != contract.StatusOK || snap.Counts.YZT != 1 || len(snap.Promotion) != 1 ||
		f.web.count("push2ex") != 0 {
		t.Fatalf("200th trading day must have a complete derived YZT: %+v calls=%v", snap, f.web.calls)
	}
}

func TestSettledYZTFixtureFrom20261120(t *testing.T) {
	// Trimmed from the 11-19 THS lists and 11-20 TDX package. The same four
	// members matched the independent Eastmoney comparison.
	previous := []market.PoolStock{
		{Code: "000656", Name: "金科股份", BoardCount: ptrInt(1)},
		{Code: "002579", Name: "中京电子", BoardCount: ptrInt(1)},
		{Code: "002771", Name: "真视通", BoardCount: ptrInt(3)},
		{Code: "603324", Name: "盛剑科技", BoardCount: ptrInt(3)},
	}
	prices := map[string]yesterdayQuote{
		"sz000656": {name: "金科股份", price: 1.04, previous: 1.02},
		"sz002579": {name: "中京电子", price: 13.39, previous: 12.17},
		"sz002771": {name: "真视通", price: 15.82, previous: 14.38},
		"sh603324": {name: "盛剑科技", price: 27.71, previous: 25.19},
	}
	rows, provider, _, err := buildYesterdayPool("2026-11-20", previous, prices, previous[1:], true, SourceTHSTDX)
	if err != nil || provider != SourceTHSTDX || len(rows) != len(previous) {
		t.Fatalf("derived realized YZT: rows=%+v provider=%s err=%v", rows, provider, err)
	}
	for i, pct := range []float64{1.96, 10.02, 10.01, 10.00} {
		row := rows[i]
		promoted, known := market.PoolStockPromotion(row)
		if row.ChangePct == nil || *row.ChangePct != pct || !known || promoted != (i > 0) || row.LimitPrice == nil {
			t.Fatalf("fixture %s: row=%+v promotion=%v/%v", row.Code, row, promoted, known)
		}
	}
	// An explicit same-day THS membership is sufficient promotion evidence
	// even when the calculated limit rule cannot be reconciled with it.
	rows, _, _, err = buildYesterdayPool("2026-11-20", previous[:1], prices, previous[:1], true, SourceTHSTDX)
	promoted, known := market.PoolStockPromotion(rows[0])
	if err != nil || !known || !promoted || rows[0].LimitPrice != nil {
		t.Fatalf("verified membership must survive an unknown price limit: rows=%+v err=%v", rows, err)
	}
}

// 昨日涨停、今天没有成交（停牌：不在当日盘后包里，或成交量为 0）的股票不进昨涨停池、不算晋级率分母，
// 写进说明而不是把整天的昨涨停池判成缺数（第 2 步副本：晋级率有效样本只有 228/250 的原因）。
func TestSuspendedYesterdayLimitUpIsExcludedNotAnError(t *testing.T) {
	previous := []market.PoolStock{
		{Code: "002579", Name: "中京电子", BoardCount: ptrInt(1)},
		{Code: "600001", Name: "停牌甲", BoardCount: ptrInt(2)}, // 盘后包里没有它：今天没成交
		{Code: "600002", Name: "停牌乙", BoardCount: ptrInt(1)}, // 有行、成交量为 0
	}
	zero, traded := 0.0, 1200.0
	prices := map[string]yesterdayQuote{
		"sz002579": {name: "中京电子", price: 13.39, previous: 12.17, volume: &traded},
		"sh600002": {name: "停牌乙", price: 8.00, previous: 8.00, volume: &zero},
	}
	rows, _, suspended, err := buildYesterdayPool("2026-11-20", previous, prices, previous[:1], true, SourceTHSTDX)
	if err != nil || len(rows) != 1 || rows[0].Code != "002579" || strings.Join(suspended, ",") != "600001,600002" {
		t.Fatalf("suspended must be excluded, not fail the pool: rows=%+v suspended=%v err=%v", rows, suspended, err)
	}
}

func TestEastmoneyFullPoolsOnlyWhenTHSDown(t *testing.T) {
	f := newFixture(t, "2026-11-20 17:00")
	f.web.thsDown = true
	snap := Snapshot(context.Background(), "20261120")
	if snap.Provider != market.ProviderEastmoney || snap.Status != contract.StatusPartial || snap.Counts.YZT != 1 {
		t.Fatalf("Eastmoney fallback: provider=%s status=%s counts=%+v issues=%v",
			snap.Provider, snap.Status, snap.Counts, snap.Issues)
	}
	if len(f.web.calls) == 0 || !strings.HasPrefix(f.web.calls[0], "data.10jqka.com.cn/") ||
		f.web.count("push2ex.eastmoney.com/") != 4 || f.web.count("/getYesterdayZTPool?") != 1 {
		t.Fatalf("expected a failed THS attempt before Eastmoney's four requests: %v", f.web.calls)
	}
}

func TestOnePoolFailingKeepsOthersAndIsPartial(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.emFail = map[string]bool{"ZB": true}
	f.web.quotesPartial = true // 盘中名单算不了
	f.web.thsDown = true       // 备源也挂：只能拿到东财的三池
	snap := Snapshot(context.Background(), "")
	if snap.Status != contract.StatusPartial || snap.Counts.ZT != 1 || snap.Errors["ZB"] == "" || snap.Errors["THS"] == "" {
		t.Fatalf("partial: status=%s errors=%v", snap.Status, snap.Errors)
	}
}

// 全市场行情不完整时不拿残缺名单当四池，退到同花顺盘中三池。
func TestIncompleteQuotesFallBackToTHSLive(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.quotesPartial = true
	snap := Snapshot(context.Background(), "")
	if snap.Provider != SourceTHSLive || snap.Status != contract.StatusOK || snap.Counts.ZB != 2 || snap.Counts.MaxBoard != 3 ||
		snap.Counts.YZT != 1 || snap.YZT[0].ChangePct == nil || *snap.YZT[0].ChangePct != 3.2 ||
		f.web.count("quotes.market") != 1 {
		t.Fatalf("ths fallback: provider=%s status=%s counts=%+v", snap.Provider, snap.Status, snap.Counts)
	}
}

func TestEastmoneyOlderQDateIsRejectedPerPool(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.emQDate = "20261119" // 东财兜底回旧交易日
	f.web.thsDown = true
	f.web.quotesPartial = true
	snap := Snapshot(context.Background(), "")
	if snap.Status != contract.StatusUnavailable || !strings.Contains(snap.Errors["date"], "所有来源均不可用") {
		t.Fatalf("older qdate must not be accepted: %+v", snap)
	}
}

// thsDepth 是「声明深度」= 实测最后可用日（thsMeasuredLastAge）− 人为余量（thsDepthMargin），不是上游真实边界。
// 本测试只验证两件事：声明深度确实低于实测边界；解析器在声明深度内请求、超出声明深度不请求。
func TestTHSDeclaredDepthStaysBelowMeasuredEdge(t *testing.T) {
	if thsDepthMargin <= 0 || thsDepth != thsMeasuredLastAge-thsDepthMargin {
		t.Fatalf("declared depth must be measured edge minus a positive margin: depth=%d measured=%d margin=%d",
			thsDepth, thsMeasuredLastAge, thsDepthMargin)
	}
	f := newFixture(t, "2026-11-20 16:00")
	clock := f.r.Clock
	days, err := clock.TradingDaysBack("2026-11-20", thsDepth+2)
	if err != nil {
		t.Fatal(err)
	}
	within, beyond := days[thsDepth], days[thsDepth+1] // 下标即 trading_age（今天=0）
	if clock.TradingAge(within) != thsDepth || clock.TradingAge(beyond) != thsDepth+1 {
		t.Fatalf("ages: %d %d", clock.TradingAge(within), clock.TradingAge(beyond))
	}
	if snap := Snapshot(context.Background(), within); snap.Provider != SourceTHSTDX {
		t.Fatalf("age %d (declared depth) should use ths: %+v", thsDepth, snap.Provider)
	}
	// The first day outside the dataset can be a single previous-list input,
	// never a separately resolved snapshot.
	if snap := Snapshot(context.Background(), beyond); snap.Status != "unavailable" ||
		f.web.count("/open_limit_pool?"+compact(beyond)) != 0 {
		t.Fatalf("age %d is beyond the declared dataset depth and must not be resolved: status=%s",
			thsDepth+1, snap.Status)
	}
}

func TestHistoryBeyondEastmoneyWindowUsesTHSAndFinalizes(t *testing.T) {
	f := newFixture(t, "2026-11-20 16:00")
	day := "2026-10-09" // 距今 > 14 个交易日
	first := Snapshot(context.Background(), day)
	if first.Provider != SourceTHSTDX || first.Status != contract.StatusOK || f.web.count("push2ex") != 0 {
		t.Fatalf("history via ths: provider=%s status=%s issues=%v emCalls=%d", first.Provider, first.Status, first.Issues, f.web.count("push2ex"))
	}
	again := Snapshot(context.Background(), "20261009")
	if again.Layer != resolve.LayerFrozen {
		t.Fatalf("history should be frozen after first fetch: %+v", again.Layer)
	}
}

func TestNonTradingAndFutureRequests(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	if snap := Snapshot(context.Background(), "20261115"); snap.Status != contract.StatusEmpty || len(f.web.calls) != 0 {
		t.Fatalf("weekend: %+v calls=%v", snap, f.web.calls)
	}
	if snap := Snapshot(context.Background(), "20261127"); snap.Status != contract.StatusUnavailable || snap.Errors["date"] == "" || snap.Date != "" {
		t.Fatalf("future: %+v", snap)
	}
}

func TestLadderDaysReadsEachDay(t *testing.T) {
	newFixture(t, "2026-11-20 17:00")
	days, errs := LadderDays(context.Background(), 3)
	if len(errs) != 0 || len(days) != 3 || days[0].Date != "20261120" || days[2].Date != "20261118" || days[0].Total != 1 {
		t.Fatalf("ladder: %+v %v", days, errs)
	}
}

func TestLadderDaysRejectsCrossDayStaleFallback(t *testing.T) {
	// 先在周五 2026-11-20 收盘定稿，再切到周一 2026-11-23 盘中且所有在线源不可用：
	// resolve 会对周一返回周五定稿的 stale 回退，但 LadderDays 绝不能把周五连板天梯错标成周一。
	f := newFixture(t, "2026-11-20 17:00")
	if snap := Snapshot(context.Background(), "2026-11-20"); snap.Status != contract.StatusOK {
		t.Fatalf("seed friday: %+v", snap)
	}
	f.clock.Set("2026-11-23 10:30")
	f.web.emDown = true
	f.web.thsDown = true

	days, errs := LadderDays(context.Background(), 2)
	if errs["20261123"] == "" {
		t.Fatalf("expected error for missing monday 20261123, got errs=%v days=%+v", errs, days)
	}
	for _, d := range days {
		if d.Date == "20261123" {
			t.Fatalf("must not stamp friday ladder onto monday: %+v", days)
		}
	}
	if len(days) != 1 || days[0].Date != "20261120" {
		t.Fatalf("should only keep actual friday ladder: days=%+v errs=%v", days, errs)
	}
}

func TestHistoryReadsStoreAndBackfillsGaps(t *testing.T) {
	f := newFixture(t, "2026-11-23 10:00")
	got, reason := History(context.Background(), "2026-11-20", 5)
	if len(got) != 0 || !strings.Contains(reason, "0/5") {
		t.Fatalf("empty store: %v %q", got, reason)
	}
	f.r.Backfill.Wait()
	got, reason = History(context.Background(), "20261120", 5)
	if len(got) != 5 || reason != "" || got[0].Date != "2026-11-14" && got[0].Date != "2026-11-16" {
		t.Fatalf("after backfill: %d %q first=%+v", len(got), reason, got)
	}
	if got[len(got)-1].Date != "2026-11-20" || got[len(got)-1].Counts.ZT != 1 {
		t.Fatalf("ascending order: %+v", got)
	}
}

func TestTHSPagination(t *testing.T) {
	f := newFixture(t, "2026-11-20 16:00")
	f.web.ztRows = 150
	snap := Snapshot(context.Background(), "2026-10-09")
	if snap.Counts.ZT != 150 || f.web.count("limit_up_pool?20261009") != 2 {
		t.Fatalf("pagination: zt=%d pages=%d", snap.Counts.ZT, f.web.count("limit_up_pool?20261009"))
	}
}

func TestBoardsFromHighDays(t *testing.T) {
	for in, want := range map[string]int{"首板": 1, "3连板": 3, "4天4板": 4, "5天3板": 1, "": 0} {
		if _, _, got := boardsFromHighDays(in); got != want {
			t.Fatalf("%q → %d, want %d", in, got, want)
		}
	}
}

// 前一交易日的同花顺涨停名单是收盘日的原始返回：取过一次就读本地，拼昨涨停时不再请求。
func TestPreviousDayTHSListIsReadFromLocalCache(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "2026-11-20 17:00")
	Snapshot(ctx, "2026-11-19") // 在线取一次 11-19 的同花顺原始返回
	before := f.web.count("?20261119")
	snap := Snapshot(ctx, "2026-11-20")
	if snap.Provider != SourceTHSTDX || len(snap.YZT) == 0 || f.web.count("?20261119") != before {
		t.Fatalf("previous-day THS list must come from the local cache: yzt=%+v calls %d → %d", snap.YZT, before, f.web.count("?20261119"))
	}
}

// 像日线：原始返回留在本地，结果读时现算。换一个进程（或改了算法）、网络全断，历史照样从本地原始数据算出来。
func TestHistoryIsRecomputedFromCachedRawWithoutNetwork(t *testing.T) {
	f := newFixture(t, "2026-11-23 10:00")
	History(context.Background(), "2026-11-20", 5)
	f.r.Backfill.Wait()
	restarted := NewResolver(f.r.Clock, func(context.Context, string, string) ([]byte, error) {
		t.Fatal("history must not touch the network once raw responses are local")
		return nil, nil
	}, 0)
	for i, provider := range restarted.Providers {
		if ths, ok := provider.(thsProvider); ok {
			ths.fetchTDX, ths.liveQuotes = f.web.fetchTDX, f.web.liveQuotes
			restarted.Providers[i] = ths
		}
	}
	defer Use(restarted)()
	got, reason := History(context.Background(), "2026-11-20", 5)
	if len(got) != 5 || reason != "" || got[len(got)-1].Counts.ZT != 1 {
		t.Fatalf("recomputed history: %d %q %+v", len(got), reason, got)
	}
}

// 盘中东财四池成功但同花顺涨停原因超时：必须返回 partial、不得把缺失原因锁进 LiveTTL 缓存；
// 2 秒后前端自动重试或手动绕过 memo 刷新时，应穿透重取同花顺并恢复完整题材读数。
func TestLiveTHSFailureIsPartialAndRecoversOnRetry(t *testing.T) {
	f := newFixture(t, "2026-11-20 14:30")
	f.web.thsDown = true

	degraded := Snapshot(context.Background(), "")
	if degraded.Status != contract.StatusPartial || degraded.Errors["THS"] == "" {
		t.Fatalf("expected StatusPartial with THS error, got status=%s errors=%v", degraded.Status, degraded.Errors)
	}
	if degraded.Derived == nil || !degraded.Derived.ThemeUnavailable || len(degraded.Derived.Themes) != 0 || degraded.Derived.Top3ThemeSharePct != nil {
		t.Fatalf("THS missing must mark ThemeUnavailable with empty themes and nil top3 share: %+v", degraded.Derived)
	}

	// 同花顺恢复后，2 秒重试穿透 1 秒防重入冷却并恢复完整快照。
	f.web.thsDown = false
	f.clock.Advance(2 * time.Second)
	recovered := Snapshot(context.Background(), "")
	if recovered.Status != contract.StatusOK || recovered.Errors["THS"] != "" {
		t.Fatalf("2s retry after THS recovery must recover StatusOK, got status=%s layer=%s errors=%v",
			recovered.Status, recovered.Layer, recovered.Errors)
	}
	if recovered.Derived == nil || recovered.Derived.ThemeUnavailable || len(recovered.Derived.Themes) == 0 || recovered.Derived.Top3ThemeSharePct == nil {
		t.Fatalf("recovered snapshot must expose real themes: %+v", recovered.Derived)
	}
}

func TestW2THSStockFields(t *testing.T) {
	for _, direction := range []string{"up", "down"} {
		row := gjson.Parse(fmt.Sprintf(`{"code":"600001","latest":9.1,"change_rate":-10,"turnover_rate":3.2,"open_num":2,"first_limit_%s_time":1763602200,"last_limit_%s_time":1763602200}`, direction, direction))
		got := thsStock(row)
		if got.Price == nil || *got.Price != 9.1 || *got.ChangePct != -10 || *got.Turnover != 3.2 || *got.SealBreaks != 2 || got.FirstSeal == "" || got.LastSeal != got.FirstSeal {
			t.Fatalf("%+v", got)
		}
	}
}

// 连板数以盘后包接出的链为准（甲只在前一交易日涨停 → 今日 2 板，不用同花顺的 3）；
// 同花顺取不到时名单照常，只标细节缺失（partial）；落后的行情行不进名单并报出。
func TestLiveQuotesProviderChainAndMissingDetails(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.thsDown = true
	for _, provider := range f.r.Providers {
		if q, ok := provider.(*quotesProvider); ok {
			q.fetchTDX = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
				close := 10.29
				if date == "2026-11-19" {
					close = 11.32
				}
				return []market.TDXDailyRow{{Date: date, Market: "sh", Code: "600001", Name: "甲", Open: 10.29,
					Close: close, PrevClose: 10.29, High: close, Low: 10.29, Volume: 500}}, nil
			}
			inner := q.liveQuotes
			q.liveQuotes = func(ctx context.Context) ([]market.MarketSnapshotRow, market.QuotesState, error) {
				rows, st, err := inner(ctx)
				v := func(x float64) *float64 { return &x }
				rows = append(rows, market.MarketSnapshotRow{Code: "sz000004", Name: "丁", PreClose: v(10), Open: v(11), High: v(11),
					Low: v(11), Price: v(11), Volume: v(10), AsOf: "2026-11-20 09:45:00"})
				return rows, st, err
			}
		}
	}
	snap := Snapshot(context.Background(), "")
	if snap.Provider != SourceQuotesLive || snap.Status != contract.StatusPartial || snap.Errors["THS"] == "" {
		t.Fatalf("THS details missing keeps the computed lists, partial: %+v", snap)
	}
	// 同花顺挂了：封板时间等细节改从东财涨停池取（东财不给涨停原因，原因仍缺）。
	if snap.Counts.ZT != 1 || snap.ZT[0].BoardCount == nil || *snap.ZT[0].BoardCount != 2 || snap.ZT[0].Reason != "" ||
		snap.ZT[0].FirstSeal == "" || snap.Counts.YZT != 1 || snap.YZT[0].PrevBoard == nil || *snap.YZT[0].PrevBoard != 1 {
		t.Fatalf("chain from packages, details from eastmoney: zt=%+v yzt=%+v", snap.ZT, snap.YZT)
	}
	codes := map[string]bool{}
	for _, issue := range snap.Issues {
		codes[issue.Code] = true
	}
	if !codes["quotes_lagging"] || !codes["details_fallback"] || !codes["yzt_details_missing"] {
		t.Fatalf("lagging row, details fallback and missing yzt details must be reported: %v", snap.Issues)
	}
}

func TestLiveQuotesListsSurviveAllDetailSourcesDown(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.thsDown, f.web.emDown = true, true
	snap := Snapshot(context.Background(), "")
	if snap.Provider != SourceQuotesLive || snap.Status != contract.StatusPartial || snap.Counts.ZT != 1 || snap.ZT[0].FirstSeal != "" {
		t.Fatalf("lists stay computed, details missing: %+v", snap)
	}
	if msg := snap.Errors["THS"]; !strings.Contains(msg, SourceTHS) || !strings.Contains(msg, SourceEastmoney) {
		t.Fatalf("both detail sources must be named: %q", msg)
	}
}
