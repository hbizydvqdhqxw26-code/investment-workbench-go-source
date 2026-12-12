package quotes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// usePackage 让通达信盘后包返回请求那天的一只个股（成交 1,000,000 股）与顶栏五个指数，股本档案给这只股票 1 亿流通 / 2 亿总股本。
// 返回盘后包下载次数。
func usePackage(t *testing.T) *int {
	t.Helper()
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	calls := 0
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		calls++
		rows := []market.TDXDailyRow{{Date: day, Market: "sh", Code: "600000", Name: "浦发银行", Close: 10.1, Open: 10, PrevClose: 10, High: 10.2, Low: 9.9,
			AmountYuan: 1.01e7, Volume: 1_000_000}}
		for _, code := range market.TrendIndexCodes() {
			rows = append(rows, market.TDXDailyRow{Date: day, Market: code[:2], Code: code[2:], Close: 3600, PrevClose: 3590, AmountYuan: 5e11})
		}
		return rows, nil
	}
	t.Cleanup(sources.UseShareCapitalOn(func(context.Context, string) (map[string]market.ShareCapital, error) {
		return map[string]market.ShareCapital{"sh600000": {Float: 1e8, Total: 2e8}}, nil
	}))
	return &calls
}

type countingFake struct {
	calls int
	reply func(context.Context) (market.MarketQuotes, error)
}

func (c *countingFake) fetch(ctx context.Context) (market.MarketQuotes, error) {
	c.calls++
	return c.reply(ctx)
}

// 完整库周末冷启动两次：第一次在线取到周五收盘并存下；换一个进程（新解析器、同一个库）再开，行情请求为 0。
func TestWeekendColdStartTwiceMakesNoQuoteRequests(t *testing.T) {
	const friday = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	tdxCalls := usePackage(t)
	tencent, eastmoney := &countingFake{reply: ok(friday)}, &countingFake{reply: ok(friday)}
	setup(t, "2026-11-21 10:00", fake{tencent: tencent.fetch, eastmoney: eastmoney.fetch}, store)
	if q, st := Get(context.Background()); q.AsOf != friday+" 15:00:00" || st.Error != "" || tencent.calls != 1 || eastmoney.calls != 0 || *tdxCalls != 0 {
		t.Fatalf("first open: asOf=%s err=%q calls=%d/%d/%d", q.AsOf, st.Error, tencent.calls, eastmoney.calls, *tdxCalls)
	}
	tencent.calls, eastmoney.calls = 0, 0
	setup(t, "2026-11-22 09:00", fake{tencent: tencent.fetch, eastmoney: eastmoney.fetch}, store)
	q, st := Get(context.Background())
	if q.AsOf[:10] != friday || st.Error != "" || tencent.calls+eastmoney.calls != 0 {
		t.Fatalf("second cold start must not request quotes: asOf=%s err=%q calls=%d/%d", q.AsOf, st.Error, tencent.calls, eastmoney.calls)
	}
}

func TestCompleteLiveClosePersistsOnlyFrom1531(t *testing.T) {
	const day = "2026-11-20"
	ctx := context.Background()
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	tdxCalls := usePackage(t)
	tencent := &countingFake{reply: func(ctx context.Context) (market.MarketQuotes, error) {
		_, err := market.RecordedFetch(ctx, "quotes.tencent", "sh600000", func(context.Context) ([]byte, error) {
			return []byte("close"), nil
		})
		return quotesOn(day), err
	}}
	eastmoney := &countingFake{reply: ok(day)}
	live := fake{tencent: tencent.fetch, eastmoney: eastmoney.fetch}
	resultKey := resolve.Key{Dataset: DatasetID, Date: day}
	rawResponseKey := resolve.Key{Dataset: "raw.quotes.tencent", Date: day, Params: rawKey("sh600000")}

	setup(t, day+" 15:30", live, store)
	if env := defaultResolver().Resolve(ctx, resolve.Key{Date: day}); env.Status != contract.StatusOK {
		t.Fatalf("before cutoff: status=%s issues=%v", env.Status, env.Issues)
	}
	if _, found, _ := store.Get(ctx, resultKey); found {
		t.Fatal("live result was written before 15:31")
	}
	if _, found, _ := store.Get(ctx, rawResponseKey); found {
		t.Fatal("live raw quote was written before 15:31")
	}

	setup(t, day+" 15:31", live, store)
	if env := defaultResolver().Resolve(ctx, resolve.Key{Date: day}); env.Status != contract.StatusOK || env.Provider != SourceTencent {
		t.Fatalf("at cutoff: status=%s provider=%s issues=%v", env.Status, env.Provider, env.Issues)
	}
	if rec, found, _ := store.Get(ctx, resultKey); !found || !rec.Finalized {
		t.Fatal("complete live close was not saved at 15:31")
	}
	if rec, found, _ := store.Get(ctx, rawResponseKey); !found || !rec.Finalized {
		t.Fatal("raw input for complete live close was not saved at 15:31")
	}

	setup(t, "2026-11-21 10:00", live, store)
	q, st := Get(ctx)
	if q.AsOf != day+" 15:00:00" || st.Stale || st.Error != "" || tencent.calls != 2 || eastmoney.calls != 0 || *tdxCalls != 0 {
		t.Fatalf("cold weekend read: asOf=%s state=%+v requests=%d/%d/%d", q.AsOf, st, tencent.calls, eastmoney.calls, *tdxCalls)
	}
}

func TestTodayCloseFallsBackToTDXAfterPackageCutoff(t *testing.T) {
	const day = "2026-11-20"
	ctx := context.Background()
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	tdxCalls := usePackage(t)
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("unreachable")
	}
	tencent := &countingFake{reply: ok("2026-11-19")}
	eastmoney := &countingFake{reply: down}
	live := fake{tencent: tencent.fetch, eastmoney: eastmoney.fetch}
	key := resolve.Key{Date: day}

	setup(t, day+" 16:40", live, store)
	if env := defaultResolver().Resolve(ctx, key); env.Status != contract.StatusUnavailable || *tdxCalls != 0 {
		t.Fatalf("before package cutoff: status=%s TDX calls=%d attempts=%+v", env.Status, *tdxCalls, env.Tried)
	}

	setup(t, day+" 16:41", live, store)
	env := defaultResolver().Resolve(ctx, key)
	if env.Status != contract.StatusOK || env.Provider != SourceTDX || env.AsOf != day+" 15:00:00" || *tdxCalls == 0 {
		t.Fatalf("at package cutoff: status=%s provider=%s asOf=%s TDX calls=%d attempts=%+v", env.Status, env.Provider, env.AsOf, *tdxCalls, env.Tried)
	}

	atCutoff := *tdxCalls
	tencent.calls, eastmoney.calls = 0, 0
	setup(t, "2026-11-21 10:00", live, store)
	q, st := Get(ctx)
	if q.AsOf != env.AsOf || q.Provider != env.Value.Provider || st.Stale || st.Error != "" || tencent.calls != 0 || eastmoney.calls != 0 || *tdxCalls != atCutoff {
		t.Fatalf("cold weekend read of TDX close: asOf=%s provider=%s state=%+v requests=%d/%d/%d", q.AsOf, q.Provider, st, tencent.calls, eastmoney.calls, *tdxCalls-atCutoff)
	}
}

// 缺三个交易日、其中一天只存了盘中半截：后台按日期补齐（最近一日用实时行情的收盘，更早的用盘后包 + 股本档案），
// 覆盖统计随之更新；断网重启后仍能读到补回的数据。
func TestMissingDaysAreBackfilledByDateAndReadOffline(t *testing.T) {
	days := []string{"2026-11-18", "2026-11-19", "2026-11-20"}
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	usePackage(t)
	half := quotesOn(days[1])
	half.AsOf = days[1] + " 10:30:00"
	payload, _ := json.Marshal(half)
	_ = store.Put(context.Background(), resolve.Record{Key: resolve.Key{Dataset: DatasetID, Date: days[1]}, Payload: payload,
		Status: string(contract.StatusPartial), Basis: Basis})

	setup(t, "2026-11-21 10:00", fake{tencent: ok(days[2]), eastmoney: ok(days[2])}, store)
	if have, missing := Coverage(context.Background(), days); have != 0 || missing != 3 {
		t.Fatalf("before: have=%d missing=%d", have, missing)
	}
	Prefetch(context.Background(), days)
	defaultResolver().Backfill.Wait()
	if have, missing := Coverage(context.Background(), days); have != 3 || missing != 0 {
		t.Fatalf("after backfill: have=%d missing=%d", have, missing)
	}
	rec, _, _ := store.Get(context.Background(), resolve.Key{Dataset: DatasetID, Date: days[1]})
	if !rec.Finalized || rec.Provider != SourceTDX {
		t.Fatalf("half-day record must be replaced by the daily package: %+v", rec)
	}

	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("offline")
	}
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) { return nil, errors.New("offline") }
	setup(t, "2026-11-22 10:00", fake{tencent: down, eastmoney: down}, store)
	for _, d := range days {
		env := defaultResolver().Resolve(context.Background(), resolve.Key{Date: d})
		if env.Status != contract.StatusOK || len(env.Value.Rows) != 1 || env.Value.AsOf[:10] != d {
			t.Fatalf("offline read %s: status=%s rows=%d asOf=%s", d, env.Status, len(env.Value.Rows), env.Value.AsOf)
		}
	}
}

// 实时行情断开时，前一交易日由盘后包 + 股本档案补上：换手率、流通市值、总市值都有（选股器能拿来筛选），算完整。
func TestPreviousDayFromPackageHasTurnoverAndMarketValue(t *testing.T) {
	const friday = "2026-11-20"
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	usePackage(t)
	down := func(context.Context) (market.MarketQuotes, error) {
		return market.MarketQuotes{}, errors.New("refused")
	}
	setup(t, "2026-11-21 10:00", fake{tencent: down, eastmoney: down}, resolve.NewMemStore())
	env := defaultResolver().Resolve(context.Background(), resolve.Key{Date: friday})
	if env.Provider != SourceTDX || env.Status != contract.StatusOK || env.FetchedAt == "" || len(env.Value.Rows) != 1 || len(env.Value.Indices) != 5 {
		t.Fatalf("package fallback: provider=%s status=%s rows=%d indices=%d issues=%v tried=%+v", env.Provider, env.Status, len(env.Value.Rows), len(env.Value.Indices), env.Issues, env.Tried)
	}
	r := env.Value.Rows[0]
	if r.Turnover == nil || *r.Turnover != 1 || r.FloatMV == nil || *r.FloatMV != 1.01e9 || r.TotalMV == nil || *r.TotalMV != 2.02e9 || *r.Volume != 10000 {
		t.Fatalf("row=%+v turnover=%v floatMV=%v totalMV=%v", r, r.Turnover, r.FloatMV, r.TotalMV)
	}
}

func TestW1BasisReplaysActualTencentRaw(t *testing.T) {
	// Actual GB18030 packets retained in raw.quotes on 2026-11-30.
	// Embedded here so the test never opens the production database.
	const raw = `v_sh603580="1~艾艾精工~603580~59.67~58.36~60.14~26959~12827~14132~59.67~31~59.66~211~59.65~72~59.64~21~59.62~7~59.68~38~59.69~1~59.70~79~59.71~4~59.72~89~~20261130153058~1.31~2.24~60.63~57.67~59.67/26959/160136361~26959~16014~2.06~206.69~~60.63~57.67~5.07~77.97~77.97~17.35~64.20~52.52~0.72~131~59.40~814.24~177.86~~~0.58~16013.6361~4.1769~7~   A~GP-A~268.38~1.12~0.14~8.39~3.89~88.55~13.40~-2.26~3.49~-28.48~130673200~130673200~23.69~277.95~130673200~~~274.86~-0.03~~CNY~0~___D__F__N~59.60~36~";`
	const indices = `v_sh000001="1~上证指数~000001~3674.49~3606.49~3600.54~643970960~0~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261130153000~68.00~1.89~3674.49~3592.51~3674.49/643970960/1094820262234~643970960~109482026~1.32~16.78~~3674.49~3592.51~2.27~578157.74~644783.59~0.00~-1~-1~1.25~0~3631.59~~~~~~109482026.2234~0.0000~0~ ~ZS~-7.42~3.83~~~~4258.86~3455.04~2.00~1.00~-7.03~4865996034049~~57.53~-10.90~4865996034049~~~-5.51~0.15~~CNY~0~~0.00~0~";
v_sz399001="51~深证成指~399001~11153.74~10814.02~10853.29~768758791~0~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261130153003~339.72~3.14~11178.30~10708.01~11153.74/768758791/1228924112429~768758791~122892411~3.11~34.53~~11178.30~10708.01~4.35~315472.33~371221.64~0.00~-1~-1~1.26~0~10945.91~~~~~~122892411.2429~0.0000~0~ ~ZS~-17.53~6.69~~~~16374.02~9979.06~4.33~1.30~-20.06~2469678273125~~16.41~-21.30~2469678273125~~~-14.10~0.06~~CNY~0~~0.00~0~";
v_sz399006="51~创业板指~399006~2542.18~2443.96~2442.59~251285653~0~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261130153018~98.22~4.02~2556.16~2392.07~2542.18/251285653/648821980148~251285653~64882198~4.62~44.57~~2556.16~2392.07~6.71~119177.95~149699.64~0.00~-1~-1~1.36~0~2472.29~~~~~~64882198.0148~0.0000~0~ ~ZS~-20.64~11.49~~~~4380.41~2155.01~9.58~3.40~-25.76~543386988306~~1.44~-21.28~543386988306~~~-16.72~0.01~~CNY~0~~0.00~0~";
v_sh000688="1~科创50~000688~1422.00~1346.25~1353.14~16504493~0~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261130153000~75.75~5.63~1429.61~1332.43~1422.00/16504493/167405514630~16504493~16740551~2.46~105.87~~1429.61~1332.43~7.22~44501.45~52482.30~0.00~-1~-1~1.55~0~1383.55~~~~~~16740551.4630~0.0000~0~ ~ZS~5.79~15.81~~~~2255.25~1132.33~17.16~18.80~-14.45~67148942355~~78.32~0.54~67148942355~~~7.15~0.10~~CNY~0~~0.00~0~";
v_bj899050="62~北证50~899050~894.69~851.79~850.01~12271428~6135714~6135714~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~0.00~0~~20261130153032~42.90~5.04~904.00~837.02~894.69/12271428/23611353371~12271428~2361135.34~2.87~39.24~~904.00~837.02~7.86~1892.50~2821.75~0.00~-1~-1~1.78~0~874.10~~~~~~2361135.3371~0.0000~0~ ~ZS~-37.89~12.49~~~~1614.08~743.25~6.95~0.43~-15.90~9676026186~~-15.58~-37.32~9676026186~~~-35.53~-0.19~~CNY~0~~0.00~0";`
	const day = "2026-11-30"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	for key, packet := range map[string]string{"sh603580": raw, "sh000001,sz399001,sz399006,sh000688,bj899050": indices} {
		body, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(packet))
		if err != nil {
			t.Fatal(err)
		}
		if err := sources.Cache().Keep(t.Context(), "quotes."+market.QuoteProviderTencent, day, key, body); err != nil {
			t.Fatal(err)
		}
	}
	poison := 814.24 // Actual dynamic PE from the same packet, erroneously stored as static in v2.
	old, err := json.Marshal(market.MarketQuotes{AsOf: day + " 15:30:58", Universe: 1, Rows: []market.MarketSnapshotRow{{Code: "sh603580", PEStatic: &poison}}})
	if err != nil {
		t.Fatal(err)
	}
	key := resolve.Key{Dataset: DatasetID, Date: day}
	if err := store.Put(t.Context(), resolve.Record{Key: key, Payload: old, Basis: strings.TrimSuffix(Basis, "+code-v3") + "+code-v2", Finalized: true, Status: contract.StatusOK}); err != nil {
		t.Fatal(err)
	}
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	r := NewResolver(clock, store, func(context.Context) ([]market.UniverseSecurity, string, error) {
		return []market.UniverseSecurity{{Market: "sh", Code: "603580"}}, "", nil
	}, market.FetchMarketQuotes)
	r.Providers = r.Providers[:1] // Actual Tencent provider, offline raw cache only.
	env := r.Resolve(resolve.WithOffline(t.Context()), key)
	if env.Basis != Basis || len(env.Value.Rows) != 1 || env.Value.Rows[0].PEStatic == nil || *env.Value.Rows[0].PEStatic != 177.86 || env.Status != contract.StatusOK || len(env.Value.Indices) != 5 {
		t.Fatalf("old poisoned result reused: %+v", env)
	}
	saved, found, err := store.Get(t.Context(), key)
	var restored market.MarketQuotes
	if err != nil || !found || saved.Basis != Basis || !saved.Finalized || json.Unmarshal(saved.Payload, &restored) != nil || len(restored.Rows) != 1 || restored.Rows[0].PEStatic == nil || *restored.Rows[0].PEStatic != 177.86 {
		t.Fatalf("recomputed result did not replace old basis: %+v %+v %v", saved, restored, err)
	}
}
