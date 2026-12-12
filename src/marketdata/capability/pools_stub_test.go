package capability

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/markettest"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// poolDays 测试用四池：交易日 YYYYMMDD → 由在线原始返回经真实抓取路径得到的快照；值为 nil = 这一天的记录读不出来。
// 生产路径走 datasets/pools 解析器（由它自己的测试覆盖）；这里只测能力层如何呈现四池。
type poolDays map[string]*market.PoolSnapshot

// writePoolDay 某日各池的在线原始返回：键 zt / zb / dt / yzt / ths，值为行 JSON（空串 = 空池，"corrupt" = 坏 JSON，
// "missing" = 请求失败）；没有给出的池按空池处理。fetched 取次日 15:30。
func writePoolDay(t *testing.T, days poolDays, day string, inputs map[string]string) {
	t.Helper()
	parsed, err := time.ParseInLocation("20060102", day, market.TradingLocation)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{"zt": "", "zb": "", "dt": "", "yzt": "", "ths": ""}
	for kind, row := range inputs {
		if row == "missing" {
			delete(rows, kind)
		} else {
			rows[kind] = row
		}
	}
	snap := markettest.PoolSnapshot(day, parsed.Add(39*time.Hour+30*time.Minute), rows)
	days[day] = &snap
}

// usePools 把能力层的四池来源换成测试数据；days 为 nil = 四池来源不可用（定稿库打不开、在线全失败）。
func usePools(t *testing.T, days poolDays) {
	t.Helper()
	oldSnap, oldStored := poolSnapshotFn, poolStoredFn
	t.Cleanup(func() { poolSnapshotFn, poolStoredFn = oldSnap, oldStored })
	read := func(day, requested string) market.PoolSnapshot {
		got, ok := days[day]
		if !ok || got == nil {
			return market.PoolSnapshot{RequestedDate: requested, Status: contract.StatusUnavailable,
				Errors: map[string]string{"date": "测试：" + day + " 没有可读的四池记录"}}
		}
		snap := *got
		if readable(snap) == 0 { // 各池都取不到：保留逐池原因
			snap.RequestedDate, snap.Status, snap.Date = requested, contract.StatusUnavailable, ""
			return snap
		}
		snap.RequestedDate, snap.Layer, snap.Status = requested, resolve.LayerFrozen, contract.StatusOK
		if len(snap.Errors) > 0 {
			snap.Status = contract.StatusPartial
		}
		return snap
	}
	latest := func() []string {
		dates := make([]string, 0, len(days))
		for d := range days {
			dates = append(dates, d)
		}
		sort.Sort(sort.Reverse(sort.StringSlice(dates)))
		return dates
	}
	poolSnapshotFn = func(_ context.Context, date string) market.PoolSnapshot {
		if days == nil {
			return market.PoolSnapshot{RequestedDate: date, Status: contract.StatusUnavailable,
				Errors: map[string]string{"date": "所有来源均不可用"}}
		}
		day := market.PoolDate(date)
		if day == "" {
			if dates := latest(); len(dates) > 0 {
				day = dates[0]
			}
		}
		return read(day, date)
	}
	poolStoredFn = func(_ context.Context, _ int) ([]string, map[string]market.PoolSnapshot, error) {
		if days == nil {
			return nil, nil, resolve.ErrNoStore
		}
		var dates []string
		got := map[string]market.PoolSnapshot{}
		for _, d := range latest() {
			iso := d[:4] + "-" + d[4:6] + "-" + d[6:]
			dates = append(dates, iso)
			if snap := read(d, d); snap.Status != contract.StatusUnavailable {
				got[iso] = snap // 定稿库里只会有可读的记录
			}
		}
		return dates, got, nil
	}
}

// readable 有几个核心池取到了（没有取数错误）。
func readable(snap market.PoolSnapshot) int {
	n := 0
	for _, kind := range []string{"ZT", "ZB", "DT", "YZT"} {
		if snap.Errors[kind] == "" {
			n++
		}
	}
	return n
}
