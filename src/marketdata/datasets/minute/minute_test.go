package minute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// fullDayRows 造一只证券单日完整 241 分钟常规交易序列（09:30..11:30 + 13:01..15:00，可选腾讯 13:00 零额占位）。
func fullDayRows(date string, price float64, withAmount, includeLunch bool, skipClock string, stopMinute int) []market.MinuteRow {
	var rows []market.MinuteRow
	add := func(mod int, amt float64) {
		clock := fmt.Sprintf("%02d:%02d", mod/60, mod%60)
		if clock == skipClock {
			return
		}
		v := 100.0
		row := market.MinuteRow{Date: date, Time: clock, Price: price, Volume: &v}
		if withAmount {
			a := amt
			row.Amount = &a
		}
		rows = append(rows, row)
	}
	for mod := 9*60 + 30; mod <= 11*60+30 && mod <= stopMinute; mod++ {
		add(mod, 1000)
	}
	if includeLunch && stopMinute >= 13*60 {
		add(13*60, 0)
	}
	for mod := 13*60 + 1; mod <= 15*60 && mod <= stopMinute; mod++ {
		add(mod, 1000)
	}
	return rows
}

// series 造一只证券 n 个交易日（截至 last）的完整分时：每天 241 常规分钟，每分钟额 1000。
func series(code, last string, n int, price float64) market.MinuteSeries {
	day, _ := time.Parse(time.DateOnly, last)
	var dates []string
	for len(dates) < n {
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			dates = append([]string{day.Format(time.DateOnly)}, dates...)
		}
		day = day.AddDate(0, 0, -1)
	}
	s := market.MinuteSeries{Code: code, PreClose: price - 1}
	for _, d := range dates {
		s.Rows = append(s.Rows, fullDayRows(d, price, true, false, "", 15*60)...)
	}
	return s
}

func tencentRawJSON(code, last string, n int, price float64) []byte {
	day, _ := time.Parse(time.DateOnly, last)
	var dates []string
	for len(dates) < n {
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			dates = append([]string{day.Format(time.DateOnly)}, dates...)
		}
		day = day.AddDate(0, 0, -1)
	}
	type dayBlock struct {
		Date string   `json:"date"`
		Data []string `json:"data"`
	}
	var blocks []dayBlock
	for _, d := range dates {
		var pts []string
		cumV, cumA := 0.0, 0.0
		for mod := 9*60 + 30; mod <= 11*60+30; mod++ {
			cumV += 10
			cumA += 1000
			pts = append(pts, fmt.Sprintf("%02d%02d %.2f %.0f %.2f", mod/60, mod%60, price, cumV, cumA))
		}
		// 腾讯午间复盘 13:00 零增量点
		pts = append(pts, fmt.Sprintf("1300 %.2f %.0f %.2f", price, cumV, cumA))
		for mod := 13*60 + 1; mod <= 15*60; mod++ {
			cumV += 10
			cumA += 1000
			pts = append(pts, fmt.Sprintf("%02d%02d %.2f %.0f %.2f", mod/60, mod%60, price, cumV, cumA))
		}
		blocks = append(blocks, dayBlock{Date: strings.ReplaceAll(d, "-", ""), Data: pts})
	}
	qt := make([]any, 31)
	qt[4] = fmt.Sprintf("%.2f", price-1)
	qt[30] = strings.ReplaceAll(last, "-", "") + "150000"
	payload := map[string]any{
		"code": 0,
		"data": map[string]any{
			code: map[string]any{
				"data": blocks,
				"qt":   map[string]any{code: qt},
			},
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

func eastmoneyRawJSON(last string, n int, price float64) []byte {
	day, _ := time.Parse(time.DateOnly, last)
	var dates []string
	for len(dates) < n {
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			dates = append([]string{day.Format(time.DateOnly)}, dates...)
		}
		day = day.AddDate(0, 0, -1)
	}
	var trends []string
	for _, d := range dates {
		for mod := 9*60 + 30; mod <= 11*60+30; mod++ {
			trends = append(trends, fmt.Sprintf("%s %02d:%02d,%.2f,10,1000", d, mod/60, mod%60, price))
		}
		for mod := 13*60 + 1; mod <= 15*60; mod++ {
			trends = append(trends, fmt.Sprintf("%s %02d:%02d,%.2f,10,1000", d, mod/60, mod%60, price))
		}
	}
	payload := map[string]any{
		"data": map[string]any{
			"preClose": price - 1,
			"trends":   trends,
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

type fakeSource struct {
	calls atomic.Int32
	reply func(ctx context.Context, code string) (market.MinuteSeries, error)
}

func (f *fakeSource) fetch(ctx context.Context, code string, _ int) (market.MinuteSeries, error) {
	f.calls.Add(1)
	return f.reply(ctx, code)
}

func ok(last string) func(context.Context, string) (market.MinuteSeries, error) {
	return func(_ context.Context, code string) (market.MinuteSeries, error) {
		return series(code, last, 3, 100), nil
	}
}

func setup(t *testing.T, at string, tencent, eastmoney *fakeSource, store resolve.Store) resolve.Clock {
	t.Helper()
	clock := testkit.ResolveClock(testkit.At(at), testkit.Calendar{})
	r := NewResolver(clock, store, tencent.fetch, eastmoney.fetch)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	return clock
}

// 腾讯在前；腾讯直接断开、一直挂着、回了别的交易日、只回一天时，都在同一轮预算内由东财接上。
func TestTencentFirstAndEastmoneyTakesOverInOneRound(t *testing.T) {
	const day = "2026-11-20"
	for name, reply := range map[string]func(context.Context, string) (market.MinuteSeries, error){
		"断开": func(context.Context, string) (market.MinuteSeries, error) {
			return market.MinuteSeries{}, errors.New("connection refused")
		},
		"挂着": func(ctx context.Context, _ string) (market.MinuteSeries, error) {
			<-ctx.Done()
			return market.MinuteSeries{}, ctx.Err()
		},
		"错日": ok("2026-11-19"),
		"一天": func(_ context.Context, code string) (market.MinuteSeries, error) {
			return series(code, day, 1, 100), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			tencent, eastmoney := &fakeSource{reply: reply}, &fakeSource{reply: ok(day)}
			setup(t, day+" 10:30", tencent, eastmoney, nil)
			start := time.Now()
			env := Get(context.Background(), "sh000001", day)
			if env.Provider != SourceEastmoney || len(env.Value.Days()) != 3 || time.Since(start) > providerTimeout+time.Second {
				t.Fatalf("provider=%s days=%v took=%s tried=%+v", env.Provider, env.Value.Days(), time.Since(start), env.Tried)
			}
		})
	}
	tencent, eastmoney := &fakeSource{reply: ok(day)}, &fakeSource{reply: ok(day)}
	setup(t, day+" 10:30", tencent, eastmoney, nil)
	if env := Get(context.Background(), "sh000001", day); env.Provider != SourceTencent || eastmoney.calls.Load() != 0 {
		t.Fatalf("腾讯正常时不该问东财：%s east=%d", env.Provider, eastmoney.calls.Load())
	}
}

// 两市成交额只读上证、深证综指两条分时；概览、大盘温度、MCP 用的是这一份。只缺前一日不算取数失败。
func TestTwoMarketAmountAndTrendShareOneSource(t *testing.T) {
	const day = "2026-11-20"
	tencent := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		if code == market.ShenzhenCompositeCode {
			return series(code, day, 1, 50), nil // 只有今天：前一日不齐
		}
		return series(code, day, 3, 100), nil
	}}
	eastmoney := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	setup(t, day+" 10:30", tencent, eastmoney, nil)
	amount, err := TwoMarketAmount(context.Background())
	wantTotal := float64(241 * 2000)
	if !errors.Is(err, market.ErrTrendPreviousIncomplete) || amount.TodayTotal != wantTotal || amount.TodaySZ != float64(241*1000) {
		t.Fatalf("amount=%+v err=%v", amount, err)
	}
	var ov market.MarketOverview
	FillOverviewAmount(context.Background(), &ov)
	if ov.AmountTotal == nil || *ov.AmountTotal != amount.TodayTotal || ov.AmountAsOf != day+" 15:00:00" || ov.AmountProvider != market.TrendProviderTencent {
		t.Fatalf("overview amount=%v asOf=%q provider=%q", ov.AmountTotal, ov.AmountAsOf, ov.AmountProvider)
	}
	trend := MarketTrend(context.Background())
	if trend.Amount.TodayTotal != amount.TodayTotal || len(trend.Indices) != len(market.TrendIndexCodes()) ||
		!strings.Contains(trend.Error, "前一交易日") || trend.RetryError != "" {
		t.Fatalf("trend amount=%v indices=%d error=%q retry=%q", trend.Amount.TodayTotal, len(trend.Indices), trend.Error, trend.RetryError)
	}
}

// 自选小分时读同一份分时：代码无效、超过单批上限、日期不是当前交易日都逐只写原因；同一轮内不重复取。
func TestSparksReadTheSameMinuteDataset(t *testing.T) {
	const day = "2026-11-20"
	tencent := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		if code == "sz300002" {
			return series(code, "2026-11-19", 3, 10), nil
		}
		return series(code, day, 3, 10), nil
	}}
	eastmoney := &fakeSource{reply: ok("2026-11-19")}
	setup(t, day+" 10:30", tencent, eastmoney, nil)
	codes := []string{"", "bad", " SZ300001 ", "sz300001", "sz300002"}
	for i := 3; i <= market.MinuteSparkLimit+1; i++ {
		codes = append(codes, fmt.Sprintf("sz30%04d", i))
	}
	res := Sparks(context.Background(), codes)
	if res.TradeDate != day || len(res.Items) != market.MinuteSparkLimit-1 || res.Errors["bad"] == "" ||
		res.Errors["sz300002"] == "" || res.Errors[fmt.Sprintf("sz30%04d", market.MinuteSparkLimit+1)] == "" {
		t.Fatalf("items=%d errors=%v", len(res.Items), res.Errors)
	}
	calls := tencent.calls.Load()
	Sparks(context.Background(), []string{"sz300001"})
	if tencent.calls.Load() != calls {
		t.Fatal("同一份分时在有效期内应复用")
	}
}

// 收盘定稿后存库：换一个进程（新解析器、同一个库）断网也能读到那天的分时。
func TestSettledMinutesAreReadFromStoreOffline(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	setup(t, day+" 20:00", &fakeSource{reply: ok(day)}, &fakeSource{reply: ok(day)}, store)
	if env := Get(context.Background(), "sh000001", day); env.Provider != SourceTencent || env.Status != contract.StatusOK {
		t.Fatalf("first read: %+v", env)
	}
	down := func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("offline")
	}
	setup(t, day+" 21:00", &fakeSource{reply: down}, &fakeSource{reply: down}, store)
	if env := Get(context.Background(), "sh000001", day); env.Layer != resolve.LayerFrozen || len(env.Value.Rows) == 0 {
		t.Fatalf("offline read after close: layer=%s rows=%d", env.Layer, len(env.Value.Rows))
	}
}

// 收盘定稿日：截至 14:55 的半截分时、以及虽有 15:00 尾点但中间缺分钟（10:15）的分时，都不能冻成定稿。
func TestSettledHalfDayAndMiddleGapAreNotFinalized(t *testing.T) {
	const day = "2026-11-20"
	for name, mutate := range map[string]func() market.MinuteSeries{
		"半截14:55": func() market.MinuteSeries {
			s := series("sh000001", "2026-11-19", 2, 100)
			s.Rows = append(s.Rows, fullDayRows(day, 100, true, false, "", 14*60+55)...)
			return s
		},
		"中段缺10:15": func() market.MinuteSeries {
			s := series("sh000001", "2026-11-19", 2, 100)
			s.Rows = append(s.Rows, fullDayRows(day, 100, true, false, "10:15", 15*60)...)
			return s
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))
			bad := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) { return mutate(), nil }}
			down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
				return market.MinuteSeries{}, errors.New("down")
			}}
			setup(t, day+" 15:20", bad, down, store)
			env := Get(context.Background(), "sh000001", day)
			if env.Status != contract.StatusPartial {
				t.Fatalf("应返回 partial 不得定稿：status=%s issues=%+v", env.Status, env.Issues)
			}
			rec, hit, _ := store.Get(context.Background(), resolve.Key{Dataset: DatasetID, Subject: "sh000001", Date: day})
			if hit && rec.Finalized {
				t.Fatalf("残缺分时被冻成了定稿：%s", name)
			}
		})
	}
}

// 按用途判断完整性：次新股只有 1 天、北交所没有成交额都能在收盘后完整定稿；两市成交额指数缺成交额不能定稿。
func TestPerPurposeCompletenessAndIPOSingleDayFinalizes(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		switch code {
		case "sz301660": // 上市首日次新股：仅 1 天
			return market.MinuteSeries{Code: code, PreClose: 25, Rows: fullDayRows(day, 30, true, false, "", 15*60)}, nil
		case "bj920000": // 北交所个股：无成交额
			return market.MinuteSeries{Code: code, PreClose: 10, Rows: fullDayRows(day, 10.5, false, true, "", 15*60)}, nil
		case market.ShanghaiCode: // 成交额指数缺成交额
			s := series(code, "2026-11-19", 2, 3500)
			s.Rows = append(s.Rows, fullDayRows(day, 3500, false, false, "", 15*60)...)
			return s, nil
		default:
			return series(code, day, 3, 100), nil
		}
	}}
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	setup(t, day+" 15:20", src, down, store)

	for _, code := range []string{"sz301660", "bj920000"} {
		env := Get(context.Background(), code, day)
		if env.Status != contract.StatusOK {
			t.Fatalf("%s 收盘后应完整定稿：status=%s issues=%+v", code, env.Status, env.Issues)
		}
	}
	if env := Get(context.Background(), market.ShanghaiCode, day); env.Status != contract.StatusPartial {
		t.Fatalf("上证缺成交额不能定稿：status=%s", env.Status)
	}
	// 换新解析器断网验证次新股与北交所个股都已冻入 Store
	setup(t, day+" 20:00", down, down, store)
	for _, code := range []string{"sz301660", "bj920000"} {
		if env := Get(context.Background(), code, day); env.Layer != resolve.LayerFrozen || len(env.Value.Rows) == 0 {
			t.Fatalf("%s 断网应读回定稿：layer=%s rows=%d", code, env.Layer, len(env.Value.Rows))
		}
	}
}

// 两天前的旧日归档：升级公式（Basis）后，即使 Age=2，Cached 与 Resolve 都能从本地 RawCache 零联网重算，
// 并保留当初取数的 fetched_at；东财缓存键不受易变参数影响。
func TestOldDayOfflineRecomputePreservesOriginalFetchedAt(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	var netCalls atomic.Int32
	restore := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		netCalls.Add(1)
		switch {
		case strings.Contains(endpoint, "day/query") && strings.Contains(endpoint, "sh000001"):
			return tencentRawJSON("sh000001", "2026-11-18", 3, 3500), nil
		case strings.Contains(endpoint, "trends2/get") && strings.Contains(endpoint, "0.399106"):
			return eastmoneyRawJSON("2026-11-18", 3, 2000), nil
		default:
			return nil, errors.New("unexpected endpoint: " + endpoint)
		}
	})
	t.Cleanup(restore)

	// 2026-11-18 15:20 首次联网定稿：sh000001 走腾讯，sz399106 走东财
	clk18 := testkit.ResolveClock(testkit.At("2026-11-18 15:20"), testkit.Calendar{})
	r1 := NewResolver(clk18, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r1.Breaker = resolve.NewBreaker()
	if env := r1.Resolve(context.Background(), resolve.Key{Subject: "sh000001", Date: "2026-11-18"}); env.Status != contract.StatusOK || env.Provider != SourceTencent {
		t.Fatalf("sh000001 首次定稿失败：%+v", env)
	}
	if env := r1.Resolve(context.Background(), resolve.Key{Subject: "sz399106", Date: "2026-11-18"}); env.Status != contract.StatusOK || env.Provider != SourceEastmoney {
		t.Fatalf("sz399106 首次定稿失败：%+v", env)
	}
	if netCalls.Load() == 0 {
		t.Fatal("首次定稿应触发联网")
	}

	// 两天后（2026-11-20 20:00，Age=2），升级公式版本并彻底断网
	netCalls.Store(0)
	restoreOffline := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		netCalls.Add(1)
		return nil, errors.New("must not hit network: " + endpoint)
	})
	t.Cleanup(restoreOffline)

	clk20 := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	r2 := NewResolver(clk20, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r2.Spec.Basis = Basis + "（v2）"
	r2.Breaker = resolve.NewBreaker()

	// Cached（离线路径）重算 sh000001
	envSH, hit := r2.Cached(context.Background(), resolve.Key{Subject: "sh000001", Date: "2026-11-18"})
	if !hit || envSH.Status != contract.StatusOK || envSH.Basis != r2.Spec.Basis || envSH.FetchedAt != "2026-11-18 15:20:00" {
		t.Fatalf("sh000001 旧日 Cached 重算异常：hit=%v status=%s basis=%q fetched=%q", hit, envSH.Status, envSH.Basis, envSH.FetchedAt)
	}
	// Resolve 路径重算 sz399106（东财原始缓存，Age=2 仍不联网）
	envSZ := r2.Resolve(context.Background(), resolve.Key{Subject: "sz399106", Date: "2026-11-18"})
	if envSZ.Status != contract.StatusOK || envSZ.Provider != SourceEastmoney || envSZ.Basis != r2.Spec.Basis || envSZ.FetchedAt != "2026-11-18 15:20:00" {
		t.Fatalf("sz399106 旧日 Resolve 重算异常：status=%s provider=%s basis=%q fetched=%q tried=%+v",
			envSZ.Status, envSZ.Provider, envSZ.Basis, envSZ.FetchedAt, envSZ.Tried)
	}
	if netCalls.Load() != 0 {
		t.Fatalf("旧日离线重算不得发起网络请求：netCalls=%d", netCalls.Load())
	}
}

// 坏原始缓存（14:55 写入）：在线（15:20）跳过坏缓存重取并替换，结果 fetched_at 必须是 15:20 而非坏缓存的 14:55；离线重算时不联网。
func TestCorruptRawCacheRefetchesOnlineAndSkipsOffline(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	// 先在 14:55 写入一条未核对的坏原始记录（Basis=""）
	rc := sources.Cache()
	rc.Now = testkit.At(day + " 14:55").Now
	_, _ = rc.Get(context.Background(), "minute.tencent", day, "sh000001", true, func(context.Context) ([]byte, error) {
		return []byte("{corrupt"), nil
	}, nil)

	var netCalls atomic.Int32
	restore := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		netCalls.Add(1)
		if strings.Contains(endpoint, "day/query") {
			return tencentRawJSON("sh000001", day, 3, 3500), nil
		}
		return nil, errors.New("down")
	})
	t.Cleanup(restore)

	clk := testkit.ResolveClock(testkit.At(day+" 15:20"), testkit.Calendar{})
	r := NewResolver(clk, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r.Breaker = resolve.NewBreaker()

	// 离线重算遇到坏缓存不联网
	if _, hit := r.Cached(context.Background(), resolve.Key{Subject: "sh000001", Date: day}); hit || netCalls.Load() != 0 {
		t.Fatalf("离线遇坏缓存不得联网：hit=%v calls=%d", hit, netCalls.Load())
	}
	// 15:20 在线解析跳过 14:55 坏缓存重取并替换：fetched_at 必须为 15:20:00
	env := r.Resolve(context.Background(), resolve.Key{Subject: "sh000001", Date: day})
	if env.Status != contract.StatusOK || netCalls.Load() != 1 || env.FetchedAt != day+" 15:20:00" {
		t.Fatalf("在线重取坏缓存应使用新取数时刻：status=%s calls=%d fetched=%q", env.Status, netCalls.Load(), env.FetchedAt)
	}
	// 换新公式离线重算：直接读刚替换好的原始缓存，零联网且保留 15:20:00
	netCalls.Store(0)
	r2 := NewResolver(clk, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r2.Spec.Basis = Basis + "（v2）"
	if env2, hit := r2.Cached(context.Background(), resolve.Key{Subject: "sh000001", Date: day}); !hit || env2.Status != contract.StatusOK || env2.FetchedAt != day+" 15:20:00" || netCalls.Load() != 0 {
		t.Fatalf("替换后的原始缓存应支持零联网重算并保留 15:20:00：hit=%v status=%s fetched=%q calls=%d", hit, env2.Status, env2.FetchedAt, netCalls.Load())
	}
}

// 再前一交易日（11-18）只到 14:55（缺 15:00 收盘点），即使 11-19/11-20 完整，也不能当收盘价算昨同期涨幅，也不得定稿。
func TestComparisonDayWithoutCloseMinuteIsRejected(t *testing.T) {
	const day = "2026-11-20"
	s := market.MinuteSeries{Code: "sh000001", PreClose: 3500}
	s.Rows = append(s.Rows, fullDayRows("2026-11-18", 3450, true, false, "", 14*60+55)...)
	s.Rows = append(s.Rows, fullDayRows("2026-11-19", 3500, true, false, "", 15*60)...)
	s.Rows = append(s.Rows, fullDayRows("2026-11-20", 3550, true, false, "", 15*60)...)

	it, err := market.IndexTrendFrom(s, market.TrendProviderTencent)
	if err != nil {
		t.Fatalf("IndexTrendFrom failed: %v", err)
	}
	if it.PrevChangePctAtNow != nil {
		t.Fatalf("11-18 只有 14:55 不能算出昨同期涨幅：%v", *it.PrevChangePctAtNow)
	}

	store := resolve.NewMemStore()
	src := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) { return s, nil }}
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	setup(t, day+" 15:20", src, down, store)
	env := Get(context.Background(), "sh000001", day)
	if env.Status != contract.StatusPartial {
		t.Fatalf("再前一日缺收盘点应判 partial 而非 ok：status=%s issues=%+v", env.Status, env.Issues)
	}
}

// 东财在线请求触发熔断后，只要 11-18 本地原始回包完整，升级公式走 Resolve 仍可零联网重算，不退回旧公式 stale。
func TestOpenBreakerStillRecomputesOldDayFromLocalRaw(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	restoreSeed := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "trends2/get") && strings.Contains(endpoint, "0.399106") {
			return eastmoneyRawJSON("2026-11-18", 3, 2000), nil
		}
		return nil, errors.New("down")
	})
	t.Cleanup(restoreSeed)

	clk18 := testkit.ResolveClock(testkit.At("2026-11-18 15:20"), testkit.Calendar{})
	r1 := NewResolver(clk18, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r1.Breaker = resolve.NewBreaker()
	if env := r1.Resolve(context.Background(), resolve.Key{Subject: "sz399106", Date: "2026-11-18"}); env.Status != contract.StatusOK || env.Provider != SourceEastmoney {
		t.Fatalf("首次定稿失败：%+v", env)
	}

	// 两天后（11-20），在线源全挂，先在 11-20 把东财在线熔断打成打开状态
	var netCalls atomic.Int32
	restoreDown := market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		netCalls.Add(1)
		return nil, errors.New("upstream timeout: " + endpoint)
	})
	t.Cleanup(restoreDown)

	clk20 := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	r2 := NewResolver(clk20, store, market.FetchTencentMinutes, market.FetchEastmoneyMinutes)
	r2.Spec.Basis = Basis + "（v2）"
	r2.Breaker = resolve.NewBreaker()
	for i := 0; i < 4; i++ {
		_ = r2.Resolve(context.Background(), resolve.Key{Subject: "sz399106", Date: "2026-11-20"})
	}
	if r2.Breaker.Allow(SourceEastmoney, clk20.Now()) {
		t.Fatal("预期东财在线熔断已打开")
	}

	// 熔断打开后查 11-18：必须从本地原始回包零联网重算出新公式版本，并保留原 11-18 15:20:00 取数时刻
	beforeCalls := netCalls.Load()
	env := r2.Resolve(context.Background(), resolve.Key{Subject: "sz399106", Date: "2026-11-18"})
	if env.Status != contract.StatusOK || env.Provider != SourceEastmoney || env.Basis != r2.Spec.Basis || env.FetchedAt != "2026-11-18 15:20:00" {
		t.Fatalf("东财熔断后旧日 Resolve 应走本地原包重算：status=%s provider=%s basis=%q fetched=%q tried=%+v",
			env.Status, env.Provider, env.Basis, env.FetchedAt, env.Tried)
	}
	if netCalls.Load() != beforeCalls {
		t.Fatalf("旧日重算不得发网络请求：before=%d after=%d", beforeCalls, netCalls.Load())
	}
}

func TestExpiredLiveCurvesRetainOriginalTimeDuringBackgroundRefresh(t *testing.T) {
	const day = "2026-11-20"
	fakeClock := testkit.At(day + " 10:30")
	clk := testkit.ResolveClock(fakeClock, testkit.Calendar{})
	fail := false
	src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		if fail {
			return market.MinuteSeries{}, errors.New("network down")
		}
		s := series(code, "2026-11-19", 2, 100)
		s.Rows = append(s.Rows, fullDayRows(day, 101, true, false, "", 10*60+30)...)
		return s, nil
	}}
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	r := NewResolver(clk, resolve.NewMemStore(), src.fetch, down.fetch)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))

	// 10:30 首次取数成功
	firstTrend := MarketTrend(context.Background())
	if firstTrend.Error != "" || firstTrend.Stale || firstTrend.FetchedAt != day+" 10:30:00" {
		t.Fatalf("首次大盘温度异常：%+v", firstTrend)
	}
	firstSparks := Sparks(context.Background(), []string{"sz300001"})
	if len(firstSparks.Items) != 1 || firstSparks.Stale || firstSparks.FetchedAt != day+" 10:30:00" {
		t.Fatalf("首次小分时异常：%+v", firstSparks)
	}

	// 10:32（超过 LiveTTL）全断网：立即返回 10:30 旧曲线，后台刷新失败不覆盖这份数据。
	fakeClock.Set(day + " 10:32")
	fail = true
	staleTrend := MarketTrend(context.Background())
	if staleTrend.Stale || staleTrend.RetryError != "" || len(staleTrend.Indices) != len(market.TrendIndexCodes()) ||
		staleTrend.Amount.LastTime != "10:30" || staleTrend.FetchedAt != day+" 10:30:00" || staleTrend.AsOf != day+" 10:30:00" {
		t.Fatalf("断网大盘温度应保留旧曲线与原时点：stale=%v retry=%q indices=%d last=%q asOf=%q fetched=%q",
			staleTrend.Stale, staleTrend.RetryError, len(staleTrend.Indices), staleTrend.Amount.LastTime, staleTrend.AsOf, staleTrend.FetchedAt)
	}
	staleSparks := Sparks(context.Background(), []string{"sz300001"})
	if staleSparks.Stale || staleSparks.RetryError != "" || len(staleSparks.Items) != 1 ||
		staleSparks.Items[0].Stale || staleSparks.Items[0].Date != day || staleSparks.FetchedAt != day+" 10:30:00" {
		t.Fatalf("断网小分时应保留旧曲线与原时点：stale=%v retry=%q items=%d fetched=%q",
			staleSparks.Stale, staleSparks.RetryError, len(staleSparks.Items), staleSparks.FetchedAt)
	}
}

func TestLiveTwoMarketAmountKeepsLastCommonMinute(t *testing.T) {
	const day = "2026-11-20"
	src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		end := 14*60 + 19
		if code == market.ShenzhenCompositeCode {
			end--
		}
		s := series(code, "2026-11-19", 2, 100)
		s.Rows = append(s.Rows, fullDayRows(day, 101, true, false, "", end)...)
		return s, nil
	}}
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	setup(t, day+" 14:20", src, down, nil)

	amount, err := TwoMarketAmount(t.Context())
	if err != nil || amount.LastTime != "14:18" || amount.TodayIncomplete != "" || amount.TodayTotal != 398000 {
		t.Fatalf("盘中尾点不同应保留两市最后共同分钟：last=%q total=%v err=%v", amount.LastTime, amount.TodayTotal, err)
	}
	var overview market.MarketOverview
	FillOverviewAmount(t.Context(), &overview)
	if overview.AmountTotal == nil || *overview.AmountTotal != amount.TodayTotal || overview.AmountAsOf != day+" 14:18:00" {
		t.Fatalf("概览应显示共同分钟的成交额及截止时点：%+v", overview)
	}
}

// 收盘后两市成交额缺段或未到尾点：概览不得当成正常总额发布（且写入 Error），大盘温度必须标出 Error 与 RetryError；
// 仅缺前一日时，概览仍正常发布当日总额，大盘温度只写 Error、不触发 RetryError。
func TestSettledTruncatedAmountRejectedByOverviewAndMarkedPartialInTrend(t *testing.T) {
	const day = "2026-11-20"
	clk := testkit.ResolveClock(testkit.At(day+" 15:20"), testkit.Calendar{})
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}

	t.Run("middle_gap", func(t *testing.T) {
		src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
			s := series(code, "2026-11-19", 2, 100)
			s.Rows = append(s.Rows, fullDayRows(day, 101, true, false, "10:15", 15*60)...)
			return s, nil
		}}
		r := NewResolver(clk, resolve.NewMemStore(), src.fetch, down.fetch)
		r.Breaker = resolve.NewBreaker()
		t.Cleanup(Use(r))

		var ov market.MarketOverview
		FillOverviewAmount(context.Background(), &ov)
		if ov.AmountTotal != nil || ov.AmountSH != nil || ov.AmountSZ != nil || ov.AmountAsOf != "" || ov.Error == "" {
			t.Fatalf("中间缺分钟时概览不得发布截断成交额：total=%v asOf=%q err=%q", ov.AmountTotal, ov.AmountAsOf, ov.Error)
		}
		tr := MarketTrend(context.Background())
		if tr.Amount.LastTime != "10:14" || tr.Error == "" || tr.RetryError == "" {
			t.Fatalf("中间缺分钟时大盘温度应截断并触发重试：last=%q err=%q retry=%q", tr.Amount.LastTime, tr.Error, tr.RetryError)
		}
	})

	for name, shEnd := range map[string]int{"both_stop_at_14_55": 14*60 + 55, "only_sh_reaches_close": 15 * 60} {
		t.Run(name, func(t *testing.T) {
			src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
				end := 14*60 + 55
				if code == market.ShanghaiCode {
					end = shEnd
				}
				s := series(code, "2026-11-19", 2, 100)
				s.Rows = append(s.Rows, fullDayRows(day, 101, true, false, "", end)...)
				return s, nil
			}}
			r := NewResolver(clk, resolve.NewMemStore(), src.fetch, down.fetch)
			r.Breaker = resolve.NewBreaker()
			t.Cleanup(Use(r))

			var ov market.MarketOverview
			FillOverviewAmount(context.Background(), &ov)
			if ov.AmountTotal != nil || ov.AmountSH != nil || ov.AmountSZ != nil || ov.AmountAsOf != "" || ov.Error == "" {
				t.Fatalf("收盘未到尾点时概览不得当成正常成交额发布：total=%v asOf=%q err=%q", ov.AmountTotal, ov.AmountAsOf, ov.Error)
			}
			tr := MarketTrend(context.Background())
			if tr.Amount.LastTime != "14:55" || tr.Error == "" || tr.RetryError == "" {
				t.Fatalf("收盘未到尾点时大盘温度必须标错并触发重试：last=%q err=%q retry=%q", tr.Amount.LastTime, tr.Error, tr.RetryError)
			}
		})
	}

	t.Run("prev_day_missing_only", func(t *testing.T) {
		src := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
			return market.MinuteSeries{Code: code, PreClose: 100, Rows: fullDayRows(day, 101, true, false, "", 15*60)}, nil
		}}
		r := NewResolver(clk, resolve.NewMemStore(), src.fetch, down.fetch)
		r.Breaker = resolve.NewBreaker()
		t.Cleanup(Use(r))

		var ov market.MarketOverview
		FillOverviewAmount(context.Background(), &ov)
		if ov.AmountTotal == nil || *ov.AmountTotal <= 0 || ov.AmountAsOf != day+" 15:00:00" || ov.Error != "" {
			t.Fatalf("仅缺前一日时概览应正常发布当日成交额：total=%v asOf=%q err=%q", ov.AmountTotal, ov.AmountAsOf, ov.Error)
		}
		tr := MarketTrend(context.Background())
		if tr.Error == "" || tr.RetryError != "" {
			t.Fatalf("仅缺前一日时大盘温度只报缺前日不触发重试：err=%q retry=%q", tr.Error, tr.RetryError)
		}
	})
}

// 旧候选 Basis 留下的定稿记录在口径收紧后不得直接复用。
func TestUpdatedBasisInvalidatesOldCandidateRecord(t *testing.T) {
	const day = "2026-11-20"
	clk := testkit.ResolveClock(testkit.At(day+" 15:20"), testkit.Calendar{})
	store := resolve.NewMemStore()
	bad := market.MinuteSeries{
		Code:     market.ShanghaiCode,
		PreClose: 3300,
		Rows: append(
			append(fullDayRows("2026-11-18", 3290, true, false, "", 14*60+55), fullDayRows("2026-11-19", 3300, true, false, "", 15*60)...),
			fullDayRows(day, 3310, true, false, "", 15*60)...,
		),
	}
	payload, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	const oldCandidateBasis = "近 3 个交易日的分钟价格、该分钟成交量（手）与成交额（元）；连续竞价段无缺段，收盘定稿到尾点，昨收为最新一日的昨收"
	if err := store.Put(context.Background(), resolve.Record{
		Key: resolve.Key{Dataset: DatasetID, Subject: market.ShanghaiCode, Date: day}, Payload: payload,
		Status: contract.StatusOK, Provider: SourceTencent, Basis: oldCandidateBasis,
		AsOf: day + " 15:00:00", FetchedAt: day + " 14:55:00", Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	good := &fakeSource{reply: func(_ context.Context, code string) (market.MinuteSeries, error) {
		calls.Add(1)
		return series(code, day, 3, 3300), nil
	}}
	down := &fakeSource{reply: func(context.Context, string) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("down")
	}}
	r := NewResolver(clk, store, good.fetch, down.fetch)
	env := r.Resolve(context.Background(), resolve.Key{Subject: market.ShanghaiCode, Date: day})
	if env.Status != contract.StatusOK || env.Basis != Basis || env.FetchedAt != day+" 15:20:00" || calls.Load() != 1 {
		t.Fatalf("旧候选 Basis 定稿记录应触发重算而不是直接复用：status=%s basis=%q fetched=%q calls=%d",
			env.Status, env.Basis, env.FetchedAt, calls.Load())
	}
}
