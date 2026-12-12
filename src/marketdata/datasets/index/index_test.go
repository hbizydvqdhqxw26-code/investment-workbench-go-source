package index

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

const replayDate = "2026-11-20"

func sampleDay(symbol, date string, close, prevClose, amount float64) IndexDay {
	return IndexDay{Date: date, Symbol: symbol, Close: close, PrevClose: prevClose, AmountYuan: amount}
}

func testResolver(t *testing.T) (*resolve.Resolver[IndexDay], *resolve.MemStore) {
	t.Helper()
	store := resolve.NewMemStore()
	clock := testkit.ResolveClock(testkit.At("2026-11-23 16:00"), testkit.Calendar{})
	r := resolve.New(Spec(), clock, store, 0)
	t.Cleanup(Use(r))
	return r, store
}

func importDay(t *testing.T, r *resolve.Resolver[IndexDay], day IndexDay) {
	t.Helper()
	testkit.Put(t, r.Store, resolve.Key{Dataset: DatasetID, Date: day.Date, Subject: day.Symbol}, day, SourceTDX, Basis)
}

func TestIndexSubjectsDoNotOverwrite(t *testing.T) {
	r, store := testResolver(t)
	a := sampleDay(ShanghaiSymbol, replayDate, 3533.7929, 3577.6174, 702573853115.80)
	b := sampleDay(ShenzhenSymbol, replayDate, 1924.8968, 1997.5440, 719626567680)
	for _, row := range []IndexDay{a, b} {
		importDay(t, r, row)
	}
	for _, want := range []IndexDay{a, b} {
		key := resolve.Key{Dataset: DatasetID, Subject: want.Symbol, Date: want.Date}
		rec, found, err := store.Get(context.Background(), key)
		if err != nil || !found || !rec.Finalized {
			t.Fatalf("%s store = %+v, exists=%v, error=%v", want.Symbol, rec, found, err)
		}
		env := r.Resolve(context.Background(), key)
		if env.Status != contract.StatusOK || env.Layer != resolve.LayerFrozen || env.Value != want {
			t.Fatalf("%s resolve = %+v", want.Symbol, env)
		}
	}
}

func TestTwoMarketAmountNeedsBothLegs(t *testing.T) {
	r, _ := testResolver(t)
	older := "2026-11-19"
	importDay(t, r, sampleDay(ShanghaiSymbol, replayDate, 101, 100, 7))
	importDay(t, r, sampleDay(ShanghaiSymbol, older, 100, 99, 5))
	importDay(t, r, sampleDay(ShenzhenSymbol, older, 201, 200, 6))
	t.Cleanup(r.Backfill.Wait)

	values, note := TwoMarketAmount(context.Background(), replayDate, 2)
	if len(values) != 1 || values[0] != (market.DatedValue{Date: older, Value: 11}) || note == "" {
		t.Fatalf("one missing market: %v, %q", values, note)
	}
	importDay(t, r, sampleDay(ShenzhenSymbol, replayDate, 202, 201, 8))
	values, note = TwoMarketAmount(context.Background(), replayDate, 2)
	if len(values) != 2 || values[1] != (market.DatedValue{Date: replayDate, Value: 15}) || note != "" {
		t.Fatalf("both markets covered: %v, %q", values, note)
	}
}

func TestPctHistoryUsesPrevClose(t *testing.T) {
	r, _ := testResolver(t)
	// 不从前一条定稿记录猜昨收，缺档也不改变已有交易日的涨跌幅。
	importDay(t, r, sampleDay(ShanghaiSymbol, "2026-11-19", 99, 98, 5))
	importDay(t, r, sampleDay(ShanghaiSymbol, replayDate, 102, 100, 7))
	values, note := PctHistory(context.Background(), ShanghaiSymbol, replayDate, 2)
	if len(values) != 2 || values[1].Date != replayDate || math.Abs(values[1].Value-2) > 1e-12 || note != "" {
		t.Fatalf("percentage history = %v, %q", values, note)
	}
}

func TestTDXLatestSettledSessionUsesPackageReadiness(t *testing.T) {
	for _, tc := range []struct {
		now  string
		want bool
	}{
		{"2026-11-20 16:40", false},
		{"2026-11-20 16:41", true},
		{"2026-11-21 10:00", true},
	} {
		t.Run(tc.now, func(t *testing.T) {
			clock := testkit.ResolveClock(testkit.At(tc.now), testkit.Calendar{})
			requests := 0
			provider := tdxProvider{clock: clock, fetch: func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
				requests++
				return []market.TDXDailyRow{
					{Market: "sh", Code: "000001", Date: date, Close: 3533.79, PrevClose: 3577.62, AmountYuan: 702573850000},
				}, nil
			}}
			r := resolve.New(Spec(), clock, nil, 0, provider)
			r.Breaker = resolve.NewBreaker()
			got := r.Resolve(context.Background(), recordKey(ShanghaiSymbol, replayDate))
			if tc.want && (requests != 1 || got.Provider != SourceTDX || got.Status != contract.StatusOK) {
				t.Fatalf("发布后的最近收盘日应能取到盘后包：请求 %d 次，结果 %+v", requests, got)
			}
			if !tc.want && requests != 0 {
				t.Fatalf("发布前不应请求盘后包：请求 %d 次", requests)
			}
		})
	}
}

func TestTencentWithoutAmountStaysPartialThenUpgradedByTDX(t *testing.T) {
	ctx := context.Background()
	now := testkit.At("2026-11-20 16:00")
	clock := testkit.ResolveClock(now, testkit.Calendar{})
	store := resolve.NewMemStore()
	tdxCalls, tencentCalls := 0, 0
	r := resolve.New(Spec(), clock, store, 0,
		tdxProvider{clock: clock, fetch: func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
			tdxCalls++
			return []market.TDXDailyRow{
				{Market: "sh", Code: "000001", Date: date, Open: 3527.3036, High: 3538.2674, Low: 3500.8324, Close: 3533.7929, PrevClose: 3577.6174, AmountYuan: 702573853115.80},
			}, nil
		}},
		tencentProvider{clock: clock, fetch: func(_ context.Context, symbol string, from, to time.Time) ([]market.TencentDailyBar, error) {
			tencentCalls++
			if !supportedSymbol(symbol) || from.Format(time.DateOnly) != "2026-11-19" || to.Format(time.DateOnly) != replayDate {
				t.Errorf("腾讯窗口：%s %s %s", symbol, from, to)
			}
			return []market.TencentDailyBar{
				{Date: "2026-11-19", Close: 3577.62},
				{Date: replayDate, Open: 3527.30, Close: 3533.79, High: 3538.27, Low: 3500.83},
			}, nil
		}},
	)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	t.Cleanup(r.Backfill.Wait)
	key := resolve.Key{Dataset: DatasetID, Subject: ShanghaiSymbol, Date: replayDate}
	partial := r.Resolve(ctx, key)
	if partial.Status != contract.StatusPartial || partial.Provider != SourceTencent ||
		partial.Value.PrevClose != 3577.62 || partial.Value.AmountYuan != 0 {
		t.Fatalf("腾讯 partial = %+v", partial)
	}
	rec, found, err := store.Get(ctx, key)
	if err != nil || !found || rec.Finalized || tdxCalls != 0 || tencentCalls != 1 {
		t.Fatalf("未定稿 = %+v, exists=%v, err=%v; calls=%d/%d", rec, found, err, tdxCalls, tencentCalls)
	}
	now.Set("2026-11-23 10:00")
	// 已收盘那天的收盘价和昨收不会再变：涨跌幅直接用；缺的只是成交额，由成交额历史发现并补。
	values, _ := PctHistory(ctx, ShanghaiSymbol, replayDate, 1)
	if len(values) != 1 || math.Abs(values[0].Value-(3533.79/3577.62-1)*100) > 1e-9 {
		t.Fatalf("有收盘价和昨收就能算涨跌幅：%v", values)
	}
	if amounts, note := TwoMarketAmount(ctx, replayDate, 1); len(amounts) != 0 || note == "" {
		t.Fatalf("缺成交额的一天不能进两市成交额：%v, %q", amounts, note)
	}
	r.Backfill.Wait()
	rec, found, err = store.Get(ctx, key)
	// 两市成交额要沪深两边，深证同一天也会入队补数，所以两源各被问到不止一次。
	if err != nil || !found || !rec.Finalized || rec.Status != contract.StatusOK || rec.Provider != SourceTDX || tdxCalls < 1 {
		t.Fatalf("补齐定稿 = %+v, exists=%v, err=%v; calls=%d/%d", rec, found, err, tdxCalls, tencentCalls)
	}
}

func TestReadOnlyHistoryDoesNotStartBackfill(t *testing.T) {
	ctx := context.Background()
	clock := testkit.ResolveClock(testkit.At("2026-11-23 16:00"), testkit.Calendar{})
	source := &testkit.Provider[IndexDay]{
		ID: SourceTDX,
		Reply: func(req resolve.Request) (IndexDay, resolve.Meta, error) {
			return sampleDay(req.Key.Subject, req.Key.Date, 100, 99, 55), resolve.Meta{}, nil
		},
	}
	r := resolve.New(Spec(), clock, resolve.NewMemStore(), 0, source)
	t.Cleanup(setResolver(r, false))
	t.Cleanup(r.Backfill.Wait)
	values, note := TwoMarketAmount(ctx, replayDate, 2)
	r.Backfill.Wait()
	if len(values) != 0 || note != "两市成交额历史 0/2 个交易日" || source.Calls() != 0 {
		t.Fatalf("只读历史：%v，%q，来源请求 %d", values, note, source.Calls())
	}
}

// 每个公式只检查自己用到的格子：涨跌幅只要收盘价和昨收，成交额才要成交额。
// 腾讯给收盘价和昨收、不给成交额，这一天照样进涨跌幅历史，只是不进两市成交额。
func TestEachFormulaChecksOnlyItsOwnInputs(t *testing.T) {
	_, store := testResolver(t)
	for _, symbol := range []string{ShanghaiSymbol, ShenzhenSymbol} {
		testkit.Put(t, store, recordKey(symbol, replayDate), sampleDay(symbol, replayDate, 3533.79, 3577.62, 0), SourceTencent, Basis)
	}
	pct, _ := PctHistory(context.Background(), ShanghaiSymbol, replayDate, 1)
	if len(pct) != 1 || pct[0].Date != replayDate {
		t.Fatalf("缺成交额不该挡住涨跌幅：%+v", pct)
	}
	amount, _ := TwoMarketAmount(context.Background(), replayDate, 1)
	if len(amount) != 0 {
		t.Fatalf("没有成交额的一天不能进两市成交额：%+v", amount)
	}
}
