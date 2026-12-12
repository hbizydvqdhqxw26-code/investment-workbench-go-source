package index

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestFuyaoIndexFirstThenTDXThenTencent(t *testing.T) {
	ctx := context.Background()
	clock := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	for _, scenario := range []struct {
		name      string
		failFuyao bool
		failTDX   bool
		provider  string
		status    string
	}{
		{"试用扶摇", false, false, "fuyao-index", contract.StatusOK},
		{"扶摇故障转通达信", true, false, SourceTDX, contract.StatusOK},
		{"两源故障转腾讯", true, true, SourceTencent, contract.StatusPartial},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fuyaoCalls := 0
			p := &fuyaoProvider{
				clock: clock, key: func() string { return "test-key" },
				fetch: func(_ context.Context, key, subject string, from, to time.Time) ([]market.FuyaoIndexBar, error) {
					fuyaoCalls++
					if scenario.failFuyao {
						return nil, errors.New("扶摇不可达")
					}
					if key != "test-key" || subject != ShanghaiSymbol || to.Format(time.DateOnly) != replayDate {
						t.Errorf("扶摇区间 %q %s %s", subject, from, to)
					}
					amount := 702573850000.0
					return []market.FuyaoIndexBar{
						{Date: "2026-11-19", Close: 3577.62, AmountYuan: &amount},
						{Date: replayDate, Close: 3533.79, AmountYuan: &amount},
					}, nil
				},
			}
			tdx := tdxProvider{clock: clock, fetch: func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
				if scenario.failTDX {
					return nil, errors.New("通达信不可达")
				}
				return []market.TDXDailyRow{{Market: "sh", Code: "000001", Date: day, Close: 3533.7929, PrevClose: 3577.6174, AmountYuan: 702573853115.80}}, nil
			}}
			tencent := tencentProvider{clock: clock, fetch: func(_ context.Context, _ string, _, _ time.Time) ([]market.TencentDailyBar, error) {
				return []market.TencentDailyBar{{Date: "2026-11-19", Close: 3577.62}, {Date: replayDate, Close: 3533.79}}, nil
			}}
			r := resolve.New(Spec(), clock, nil, 0, tencent, tdx, p)
			r.Breaker = resolve.NewBreaker()
			got := r.Resolve(ctx, recordKey(ShanghaiSymbol, replayDate))
			if got.Provider != scenario.provider || got.Status != scenario.status || got.Value.PrevClose <= 0 {
				t.Fatalf("结果：%+v", got)
			}
			var tried []string
			for _, attempt := range got.Tried {
				tried = append(tried, attempt.Provider)
			}
			want := []string{"fuyao-index", SourceTDX, SourceTencent}
			if len(tried) == 0 || !slices.Equal(tried, want[:len(tried)]) {
				t.Fatalf("取数顺序：%v", tried)
			}
			if !scenario.failFuyao {
				old, _, err := p.Fetch(ctx, resolve.Request{Key: recordKey(ShanghaiSymbol, "2026-11-19"), Age: 2, Settlement: resolve.Settled})
				// 同一截止日只下载一次由原始数据缓存保证（TestFuyaoRawResponseIsCachedAndServedOffline），这里只核对取值。
				if err != nil || old.Close != 3577.62 {
					t.Fatalf("同一收盘日区间里的前一日：行=%+v，错误=%v", old, err)
				}
			}
		})
	}
}

func TestNoFuyaoKeyIsUnsupportedNotError(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-23 10:00"), testkit.Calendar{})
	p := &fuyaoProvider{
		clock: clock, key: func() string { return "" },
		fetch: func(context.Context, string, string, time.Time, time.Time) ([]market.FuyaoIndexBar, error) {
			t.Fatal("没有 Key 的扶摇 Provider 不应发送请求")
			return nil, nil
		},
	}
	req := resolve.Request{Key: recordKey(ShanghaiSymbol, replayDate), Age: 1, Settlement: resolve.Settled}
	if _, ok := p.Supports(req); ok {
		t.Fatal("无 Key 时扶摇应不在候选列表")
	}
	r := resolve.New(Spec(), clock, nil, 0, p, tdxProvider{clock: clock, fetch: func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		return []market.TDXDailyRow{{Market: "sh", Code: "000001", Date: day, Close: 3533.7929, PrevClose: 3577.6174, AmountYuan: 702573853115.80}}, nil
	}})
	r.Breaker = resolve.NewBreaker()
	got := r.Resolve(context.Background(), req.Key)
	if got.Provider != SourceTDX || got.Status != contract.StatusOK || len(got.Tried) != 1 {
		t.Fatalf("无 Key 的正常回退：%+v", got)
	}
}

// 区间与日 K 共用 market.FuyaoDailyRange：周日请求时起点仍在扶摇允许的窗口内（曾按「最近收盘日往回五年」请求，周末越界返回 1003）。
func TestFuyaoIndexRangeIsSharedWithDayK(t *testing.T) {
	clock := testkit.ResolveClock(testkit.At("2026-11-22 10:00"), testkit.Calendar{}) // 周日
	var from, to time.Time
	p := &fuyaoProvider{
		clock: clock, key: func() string { return "k" },
		fetch: func(_ context.Context, _, _ string, f, l time.Time) ([]market.FuyaoIndexBar, error) {
			from, to = f, l
			amount := 1.0
			return []market.FuyaoIndexBar{{Date: "2026-11-19", Close: 1, AmountYuan: &amount}, {Date: "2026-11-20", Close: 1, AmountYuan: &amount}}, nil
		},
	}
	if _, _, err := p.Fetch(context.Background(), resolve.Request{Key: recordKey(ShanghaiSymbol, "2026-11-20"), Settlement: resolve.Settled, Age: 1}); err != nil {
		t.Fatal(err)
	}
	last, _ := clock.ParseDay("2026-11-20")
	today, _ := clock.ParseDay("2026-11-22")
	want, _ := market.FuyaoDailyRange(market.FuyaoIndexDay, DefaultHistoryDepth+2, last, today)
	if !from.Equal(want) || !to.Equal(last) {
		t.Fatalf("请求区间 %s ~ %s，应与日 K 换算一致 %s ~ %s", from.Format(time.DateOnly), to.Format(time.DateOnly), want.Format(time.DateOnly), last.Format(time.DateOnly))
	}
	if from.Before(today.AddDate(-5, 0, 0)) {
		t.Fatalf("起点 %s 越过扶摇指数的五年窗口", from.Format(time.DateOnly))
	}
}
