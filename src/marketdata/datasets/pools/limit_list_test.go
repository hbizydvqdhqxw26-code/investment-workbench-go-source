package pools

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func pkgRow(date, symbol, name string, prev, open, high, low, close float64) market.TDXDailyRow {
	return market.TDXDailyRow{Date: date, Market: symbol[:2], Code: symbol[2:], Name: name,
		PrevClose: prev, Open: open, High: high, Low: low, Close: close, Volume: 1000}
}

func codes(l []ListStock) string {
	out := ""
	for _, s := range l {
		b := "?"
		if s.Boards != nil {
			b = fmt.Sprint(*s.Boards)
		}
		if out != "" {
			out += " "
		}
		out += s.Code[2:] + ":" + b
	}
	return out
}

func TestLimitListsClassifiesOneDay(t *testing.T) {
	d := "2026-12-04"
	day := PackageDay{Date: d, Rows: []market.TDXDailyRow{
		pkgRow(d, "sh600001", "甲", 10, 10.2, 11, 10.1, 11),                                                        // 涨停
		pkgRow(d, "sh600002", "乙", 10, 11, 11, 11, 11),                                                            // 一字涨停
		pkgRow(d, "sz000003", "丙", 10, 10.2, 11, 10.1, 10.9),                                                      // 炸板
		pkgRow(d, "sz300004", "丁", 10, 10, 10, 8, 8),                                                              // 创业板跌停 20%
		pkgRow(d, "sh600005", "ST戊", 10, 10, 10.5, 10, 10.5),                                                      // ST 5% 涨停：不进池
		pkgRow(d, "sh600006", "*ST己", 10, 10, 10, 9.5, 9.5),                                                       // ST 跌停：不进池
		pkgRow(d, "sz000007", "庚退", 10, 10, 11, 10, 11),                                                           // 退市整理期：不进池
		pkgRow(d, "bj920008", "辛", 10, 10, 13, 10, 13),                                                            // 北交所：不进池
		pkgRow(d, "sz300009", "C壬", 10, 10, 12.5, 10, 12.5),                                                       // 新股无涨跌幅限制：不进池
		pkgRow(d, "sh600010", "癸", 10, 10, 11.0049, 10, 11.0049),                                                  // 浮点误差内仍按分算
		pkgRow(d, "sh600011", "子", 10, 10, 11.01, 10, 11.01),                                                      // 越过涨停价 = 当天无限制，不进池
		pkgRow(d, "sh600012", "丑", 0, 10, 11, 10, 11),                                                             // 前收缺失：判不了
		{Date: d, Market: "sh", Code: "600013", Name: "寅", PrevClose: 10, Open: 11, High: 11, Low: 11, Close: 11}, // 成交量 0 = 停牌
		pkgRow(d, "sh000001", "上证指数", 3000, 3000, 3300, 3000, 3300),
	}}
	got := LimitLists([]PackageDay{day})[0]
	if codes(got.ZT) != "600001:? 600002:? 600010:?" || codes(got.ZB) != "000003:?" || codes(got.DT) != "300004:?" {
		t.Fatalf("zt=%s zb=%s dt=%s", codes(got.ZT), codes(got.ZB), codes(got.DT))
	}
	if !got.ZT[1].OneWord || got.ZT[0].OneWord || got.ZT[0].LimitPrice != 11 || got.DT[0].LimitPrice != 8 {
		t.Fatalf("one-word / limit price: %+v", got.ZT)
	}
	if fmt.Sprint(got.Unknown) != "[sh600012]" {
		t.Fatal(got.Unknown)
	}
}

// 连板链：停牌跳过不算中断；第一天的涨停沿链为未知直到链断；断后重新从 1 数。
func TestLimitListsBoardChain(t *testing.T) {
	zt := func(d, symbol string) market.TDXDailyRow { return pkgRow(d, symbol, "甲", 10, 10, 11, 10, 11) }
	flat := func(d, symbol string) market.TDXDailyRow { return pkgRow(d, symbol, "甲", 10, 10, 10, 10, 10) }
	days := []PackageDay{
		{"2026-12-01", []market.TDXDailyRow{zt("2026-12-01", "sh600001"), flat("2026-12-01", "sh600002"), zt("2026-12-01", "sh600003")}},
		{"2026-12-02", []market.TDXDailyRow{zt("2026-12-02", "sh600001"), zt("2026-12-02", "sh600002"), flat("2026-12-02", "sh600003")}},
		// 600002 停牌（不在包里）、600001 成交量 0
		{"2026-12-03", []market.TDXDailyRow{{Date: "2026-12-03", Market: "sh", Code: "600001", Name: "甲", PrevClose: 11, Close: 11}, zt("2026-12-03", "sh600003")}},
		{"2026-12-04", []market.TDXDailyRow{zt("2026-12-04", "sh600001"), zt("2026-12-04", "sh600002"), zt("2026-12-04", "sh600003"), zt("2026-12-04", "sh600004")}},
	}
	got := LimitLists(days)
	want := []string{"600001:? 600003:?", "600001:? 600002:1", "600003:1", "600001:? 600002:2 600003:2 600004:?"}
	for i, w := range want {
		if c := codes(got[i].ZT); c != w {
			t.Fatalf("%s: got %s want %s", days[i].Date, c, w)
		}
	}
}

// ST 期间按 5%（切换日后 10%）判涨停并接链；摘帽当天按 10% 进池。
func TestLimitListsSTChainAndSwitch(t *testing.T) {
	days := []PackageDay{
		{"2026-07-02", []market.TDXDailyRow{pkgRow("2026-07-02", "sh600001", "ST甲", 10, 10, 10, 10, 10)}},
		{"2026-07-03", []market.TDXDailyRow{pkgRow("2026-07-03", "sh600001", "ST甲", 10, 10, 10.5, 10, 10.5)}},
		{"2026-07-06", []market.TDXDailyRow{pkgRow("2026-07-06", "sh600001", "ST甲", 10.5, 10.5, 11.55, 10.5, 11.55)}},
		{"2026-07-07", []market.TDXDailyRow{pkgRow("2026-07-07", "sh600001", "甲", 11.55, 11.6, 12.71, 11.6, 12.71)}},
	}
	got := LimitLists(days)
	for i := 0; i < 3; i++ {
		if len(got[i].ZT) != 0 {
			t.Fatal("ST stays out of the pools", got[i])
		}
	}
	if codes(got[3].ZT) != "600001:3" {
		t.Fatalf("chain counts the ST limit-ups at 5%% and, from the switch day, 10%%: %s", codes(got[3].ZT))
	}
}

// 2023-04-10 前主板新股首日（上限 44%）：越过 10% 涨停价，判"等于"自然不进任何池，链从 0 起。
func TestLimitListsOldMainBoardIPOFirstDay(t *testing.T) {
	days := []PackageDay{
		{"2022-03-01", []market.TDXDailyRow{pkgRow("2022-03-01", "sh603001", "N甲", 10, 12, 14.4, 12, 14.4)}},
		{"2022-03-02", []market.TDXDailyRow{pkgRow("2022-03-02", "sh603001", "甲", 14.4, 15.84, 15.84, 15.84, 15.84)}},
	}
	got := LimitLists(days)
	if len(got[0].ZT)+len(got[0].ZB)+len(got[0].DT) != 0 || codes(got[1].ZT) != "603001:1" || !got[1].ZT[0].OneWord {
		t.Fatalf("%+v %+v", got[0], got[1])
	}
}

// 对账：只对最后 days 天出结果；中间缺一份盘后包时不跨缺口续链；成员与连板数差异逐项列出。
func TestReconcileListsReportsDiffsAndRestartsChainAtGap(t *testing.T) {
	dates := []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"}
	tdx := func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		if day == "2026-12-02" {
			return nil, errors.New("下载失败")
		}
		return []market.TDXDailyRow{
			pkgRow(day, "sh600001", "甲", 10, 10, 11, 10, 11),   // 天天涨停
			pkgRow(day, "sz000002", "乙", 10, 10, 11, 10, 10.5), // 天天炸板
		}, nil
	}
	board := func(n int) *int { return &n }
	ths := func(_ context.Context, day string) (market.PoolSnapshot, error) {
		snap := market.PoolSnapshot{ZT: []market.PoolStock{{Code: "600001", BoardCount: board(2)}}}
		if day == "2026-12-04" {
			snap.ZB = []market.PoolStock{{Code: "000002"}, {Code: "600009"}}
		}
		return snap, nil
	}
	got, err := reconcileLists(t.Context(), dates, 3, tdx, ths)
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	if got[0].Error == "" || got[0].Date != "2026-12-02" {
		t.Fatal("missing package is reported per day", got[0])
	}
	// 12-03 是缺口后的第一天：连板数未知，不算差异；炸板只在计算名单里。
	if fmt.Sprint(got[1].BoardUnknown) != "[sh600001]" || len(got[1].BoardDiff) != 0 || fmt.Sprint(got[1].OnlyComputed) != "map[zb:[sz000002]]" || got[1].Matches() {
		t.Fatalf("%+v", got[1])
	}
	// 12-04：缺口后链从 12-03 起仍未知；同花顺多一只炸板。
	if fmt.Sprint(got[2].OnlyTHS) != "map[zb:[sh600009]]" || got[2].Computed["zb"] != 1 || got[2].THS["zb"] != 2 {
		t.Fatalf("%+v", got[2])
	}
}

func TestCompareListMatchesAndBoardDiff(t *testing.T) {
	two, three := 2, 3
	c := ListDay{Date: "2026-12-04", ZT: []ListStock{{Code: "sh600001", Boards: &two}, {Code: "sz000002", Boards: &two}}}
	ths := market.PoolSnapshot{ZT: []market.PoolStock{{Code: "600001", BoardCount: &two}, {Code: "000002", BoardCount: &three}}}
	d := compareList(c, ths)
	if d.Matches() || len(d.BoardDiff) != 1 || d.BoardDiff[0].Code != "sz000002" || *d.BoardDiff[0].THS != 3 {
		t.Fatalf("%+v", d)
	}
	ths.ZT[1].BoardCount = &two
	if d = compareList(c, ths); !d.Matches() {
		t.Fatalf("%+v", d)
	}
}
