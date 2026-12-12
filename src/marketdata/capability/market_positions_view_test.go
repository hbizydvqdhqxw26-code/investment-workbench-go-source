package capability

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"sync/atomic"
	"testing"
	"time"
)

type prevHistoryCountStore struct {
	resolve.Store
	reads atomic.Int32
}

func (s *prevHistoryCountStore) Many(ctx context.Context, dataset, subject, params string, dates []string) (map[string]resolve.Record, error) {
	s.reads.Add(1)
	return s.Store.Many(ctx, dataset, subject, params, dates)
}

// positions 视图与桌面指标带同源：同一时刻给出同样的指标，且 250 日历史只读一遍。
func TestMarketPositionsViewMatchesDesktopPacketAndReadsHistoryOnce(t *testing.T) {
	usePrevMetricCalendar(t)
	dao := testsupport.TempDB(t)
	if err := dao.AutoMigrate(&models.IntradayMarketSample{}); err != nil {
		t.Fatal(err)
	}
	clock := testkit.ResolveClock(testkit.At("2026-12-02 16:00"), testkit.Calendar{})
	store := &prevHistoryCountStore{Store: resolve.NewMemStore()}
	useWaited(t, index.Use, resolve.New(index.Spec(), clock, store, 0))
	useWaited(t, breadth.Use, resolve.New(breadth.Spec(), clock, resolve.NewMemStore(), 0))
	useWaited(t, pools.Use, resolve.New(pools.Spec(), clock, resolve.NewMemStore(), 0))
	useWaited(t, quotes.Use, resolve.New(quotes.Spec(), clock, resolve.NewMemStore(), 0))
	down := func(context.Context, string, int) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("offline fixture")
	}
	t.Cleanup(minute.Use(minute.NewResolver(clock, resolve.NewMemStore(), down, down)))
	base := GetPrevMetricsPacket(clock.Now(), dao)
	reads := store.reads.Swap(0)
	if reads == 0 {
		t.Fatal("fixture did not reach the real index history reads")
	}
	oldNow := positionsNow
	t.Cleanup(func() { positionsNow = oldNow })
	positionsNow = func(context.Context) time.Time { return clock.Now() }
	view := marketPositionsPacket(t.Context(), "", "")
	if got := store.reads.Load(); got != reads {
		t.Fatalf("positions view builds history more than once: base=%d view=%d", reads, got)
	}
	state, _ := view.Data.CurrentState.(map[string]any)
	got, _ := json.Marshal([]any{state["trade_date"], state["prev_date"], state["phase"], state["metrics"], view.Units})
	want, _ := json.Marshal([]any{base.TradeDate, base.PrevDate, base.Phase, base.Metrics, base.Units})
	if string(got) != string(want) {
		t.Fatalf("positions view diverged from desktop packet: got %s want %s", got, want)
	}
}

// useWaited 装上测试解析器；收尾时先等它的后台补数跑完再换回，免得残留协程读到下一个测试替换的全局量。
func useWaited[T any](t *testing.T, use func(*resolve.Resolver[T]) func(), r *resolve.Resolver[T]) {
	t.Helper()
	t.Cleanup(use(r))
	t.Cleanup(r.Backfill.Wait)
}
