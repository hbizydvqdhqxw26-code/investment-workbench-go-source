package main

import (
	"context"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"

	"github.com/robfig/cron/v3"
)

func TestDailyCleanupRunsInShanghaiFromEST(t *testing.T) {
	est := time.FixedZone("EST", -5*60*60)
	now := time.Date(2026, 11, 24, 13, 15, 0, 0, est)
	c := cron.New(cron.WithSeconds(), cron.WithLocation(est))
	for _, tc := range []struct {
		expr         string
		hour, minute int
	}{
		{historicalDataCleanupCron, 2, 30},
		{stockTransactionCleanupCron, 3, 0},
	} {
		id, err := c.AddFunc(tc.expr, func() {})
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 11, 25, tc.hour, tc.minute, 0, 0, market.TradingLocation)
		if got := c.Entry(id).Schedule.Next(now); !got.Equal(want) {
			t.Errorf("%s next = %s, want %s", tc.expr, got, want)
		}
	}
}

func newCronTestApp(t *testing.T) *App {
	t.Helper()
	c := cron.New(cron.WithSeconds())
	c.Start()
	t.Cleanup(func() { c.Stop() })
	return &App{
		ctx:        context.Background(),
		cron:       c,
		cronEntrys: make(map[string]cron.EntryID),
	}
}

// waitEntryNext 等 run 循环回填某条 entry 的下次执行时刻。
func waitEntryNext(t *testing.T, c *cron.Cron, id cron.EntryID) time.Time {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if next := c.Entry(id).Next; !next.IsZero() {
			return next
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待 entry %d 的下次执行时刻超时", id)
	return time.Time{}
}

// TestRemoveCronTaskEntryMissingKeyDoesNotPanic 换 key 格式后，运行中实例里的旧 key 必然找不到：
// 移除路径必须只记日志并返回 false，不能 panic。
func TestRemoveCronTaskEntryMissingKeyDoesNotPanic(t *testing.T) {
	a := newCronTestApp(t)
	if removed := a.removeCronTaskEntry("db:stock_analysis:999"); removed {
		t.Fatal("不存在的 key 不该报告移除成功")
	}
	if removed := a.removeCronTaskEntry("MonitorStockPrices"); removed {
		t.Fatal("旧格式 key 不该报告移除成功")
	}
	if len(a.cron.Entries()) != 0 {
		t.Fatalf("移除不存在的 key 不该改动 cron 实例，实际有 %d 条", len(a.cron.Entries()))
	}

	// 存在时正常移除，且不留下登记。
	key := cronBuiltinKey(cronBuiltinMonitor, "MonitorStockPrices")
	id, err := a.cron.AddFunc("@every 60s", func() {})
	if err != nil {
		t.Fatalf("注册测试任务失败：%v", err)
	}
	a.setCronEntry(key, id)
	if removed := a.removeCronTaskEntry(key); !removed {
		t.Fatal("存在的 key 应移除成功")
	}
	if _, ok := a.getCronEntry(key); ok {
		t.Fatal("移除后登记表里仍有该 key")
	}
	if len(a.cron.Entries()) != 0 {
		t.Fatalf("移除后 cron 实例应为空，实际有 %d 条", len(a.cron.Entries()))
	}
}

// TestRefreshIntervalTasksReregisterTogether 改「刷新间隔」后，按该设置起周期的四条任务
// 一起换周期，且不残留旧 entry。
func TestRefreshIntervalTasksReregisterTogether(t *testing.T) {
	a := newCronTestApp(t)
	keys := []string{
		cronBuiltinKey(cronBuiltinMonitor, "MonitorStockPrices"),
		cronBuiltinKey(cronBuiltinNews, "GetNewTelegraph"),
		cronBuiltinKey(cronBuiltinNews, "newSinaNews"),
		cronBuiltinKey(cronBuiltinNews, "tradingViewNews"),
	}

	a.registerRefreshIntervalTasks(30)
	before := make(map[string]time.Time, len(keys))
	for _, key := range keys {
		id, ok := a.getCronEntry(key)
		if !ok {
			t.Fatalf("注册后找不到 key：%s", key)
		}
		before[key] = waitEntryNext(t, a.cron, id)
	}
	if got := len(a.cron.Entries()); got != len(keys) {
		t.Fatalf("首次注册后 cron 应有 %d 条，实际 %d 条", len(keys), got)
	}

	a.registerRefreshIntervalTasks(120)
	for _, key := range keys {
		id, ok := a.getCronEntry(key)
		if !ok {
			t.Fatalf("重注册后找不到 key：%s", key)
		}
		next := waitEntryNext(t, a.cron, id)
		if !next.After(before[key]) {
			t.Fatalf("间隔从 30 改成 120 后，%s 的下次执行应更晚，实际前 %s、后 %s",
				key, before[key].Format(time.RFC3339), next.Format(time.RFC3339))
		}
	}
	if got := len(a.cron.Entries()); got != len(keys) {
		t.Fatalf("重注册后 cron 应仍只有 %d 条（旧 entry 必须移除），实际 %d 条", len(keys), got)
	}

	// 间隔写 0 或负数时按 1 秒起，不产生非法表达式。
	// 先停调度器：1 秒周期会在测试期间真的触发任务闭包。
	a.cron.Stop()
	a.registerRefreshIntervalTasks(0)
	for _, key := range keys {
		if _, ok := a.getCronEntry(key); !ok {
			t.Fatalf("间隔为 0 时重注册失败，key 丢失：%s", key)
		}
	}
}
