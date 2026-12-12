package capability

// 板块上下文看板的离线验收：不联网，取数深口全部换成样例。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
)

func TestParseBoardQuote(t *testing.T) {
	raw := json.RawMessage(`{"f2":1234.5,"f3":2.31,"f6":8.5e10,"f12":"BK0477","f13":90,"f14":"酿酒行业","f62":3.2e8,"f104":18,"f105":3,"f124":1763011800,"f128":"贵州茅台","f136":4.2,"f140":"600519","f184":3.7}`)
	q, err := market.ParseBoardQuote(raw)
	if err != nil {
		t.Fatal(err)
	}
	if q.Row.Code != "BK0477" || q.Row.Name != "酿酒行业" || q.Amount == nil || *q.Amount != 8.5e10 {
		t.Fatalf("行情没有照抄：%+v", q)
	}
	if q.Row.UpCount == nil || *q.Row.UpCount != 18 || q.AsOf == "" {
		t.Fatalf("涨跌家数或时点缺失：%+v", q)
	}
	if _, err := market.ParseBoardQuote(json.RawMessage(`{"f2":"-","f12":"","f14":""}`)); err == nil {
		t.Fatal("没有代码和名称的行应报错")
	}
	q, _ = market.ParseBoardQuote(json.RawMessage(`{"f2":"-","f3":"-","f6":"-","f12":"BK1","f14":"x"}`))
	if q.Row.ChangePct != nil || q.Amount != nil {
		t.Fatal("「-」是未知，应为 null")
	}
}

func boardDaily(dates []string, amount float64) []market.BoardDailyBar {
	rows := make([]market.BoardDailyBar, 0, len(dates))
	for _, d := range dates {
		rows = append(rows, market.BoardDailyBar{Date: d, ChangePct: "1.5", Amount: fmt.Sprintf("%.0f", amount)})
	}
	return rows
}

func tradingDates(t *testing.T, end string, n int) []string {
	t.Helper()
	at := shTime(t, end+" 00:00")
	var out []string
	for len(out) < n {
		if wd := at.Weekday(); wd != time.Saturday && wd != time.Sunday {
			out = append([]string{at.Format(time.DateOnly)}, out...)
		}
		at = at.AddDate(0, 0, -1)
	}
	return out
}

func boardSampleInputs(t *testing.T) BoardContextInputs {
	dates := tradingDates(t, "2026-11-13", 21)
	daily := boardDaily(dates, 1e10)
	daily[len(daily)-1].Amount = "6000000000" // 今天盘中累计
	return BoardContextInputs{
		Code:      "BK0477",
		Now:       shTime(t, "2026-11-13 10:40"),
		TradeDate: "2026-11-13",
		Phase:     market.PhaseContinuous,
		Quote: &market.BoardQuote{
			Row:    market.BoardRankRow{Code: "BK0477", Name: "酿酒行业", ChangePct: floatPtr(2.3), MainNet: floatPtr(3e8)},
			Amount: floatPtr(6e9), AsOf: "2026-11-13 10:39:58", Provider: "东财",
		},
		Trend: &boardIntradayTrend{PreClose: 1000, Date: "2026-11-13", Items: []boardIntradayPoint{
			{Time: "2026-11-13 09:31", Price: 1010}, {Time: "2026-11-13 09:32", Price: 0}, {Time: "2026-11-13 09:33", Price: 990},
		}},
		Daily:           daily,
		FundFlowHistory: &Packet{Data: &Result{Process: []FundFlowHistoryDay{{Date: dates[19], NetInflow: -120000000}}}},
		Kind:            FundFlowBoardIndustry,
		Members: &market.BKConstituentsFetch{
			Code: "BK0477", Total: 4, State: market.BKConstituentsOK,
			Rows: []market.BKConstituentStock{
				{Code: "600519", Name: "贵州茅台", Price: 1500, Change: 30, ChangePercent: 2.04, MainNetInflow: 2e8},
				{Code: "000858", Name: "五粮液", Price: 132, Change: 12, ChangePercent: 10.0},
				{Code: "600809", Name: "山西汾酒", Price: 0, Change: 0, ChangePercent: 0},
				{Code: "000568", Name: "泸州老窖", Price: 120, Change: -1.2, ChangePercent: -0.99},
			},
			UnknownFields: map[string][]string{"000858": {"main_net"}},
		},
		Pool: &market.PoolSnapshot{
			Date: "20261113",
			ZT:   []market.PoolStock{{Code: "000858", Name: "五粮液", Reason: "白酒提价", BoardCount: intPtr(2)}},
			ZB:   []market.PoolStock{{Code: "000568", Name: "泸州老窖"}},
		},
		Anchors: []board.SectorAnchor{
			{SymbolName: "白酒概念", CTime: "2026-11-13 10:05:00", Float: "up"},
			{SymbolName: "酿酒", CTime: "2026-11-13 09:50:00", Float: "down"},
			{SymbolName: "酿酒", CTime: "2026-11-12 14:00:00", Float: "up"},
			{SymbolName: "半导体", CTime: "2026-11-13 10:10:00", Float: "up"},
		},
		Errors: map[string]string{},
	}
}

func TestBuildBoardContext(t *testing.T) {
	ctx := BuildBoardContext(boardSampleInputs(t))
	if ctx.Name != "酿酒行业" || ctx.AsOf != "2026-11-13 10:39:58" {
		t.Fatalf("名称与时点应来自行情：%q %q", ctx.Name, ctx.AsOf)
	}
	if len(ctx.Trend) != 3 || ctx.Trend[0].Time != "09:31" || ctx.Trend[1].Pct != nil {
		t.Fatalf("分时换算不对：%+v", ctx.Trend)
	}
	approx(t, "trend[0]", ctx.Trend[0].Pct, 1)
	approx(t, "trend[2]", ctx.Trend[2].Pct, -1)

	if len(ctx.Days) != BoardContextDays || ctx.Days[len(ctx.Days)-1].Date != "2026-11-13" {
		t.Fatalf("近 15 日应以今天结尾：%d %+v", len(ctx.Days), ctx.Days[len(ctx.Days)-1])
	}
	approx(t, "amount_avg20", ctx.AmountAvg20, 1e10) // 今天的 60 亿不进均值
	approx(t, "amount_ratio", ctx.AmountRatio, 0.6)
	if ctx.AmountNote == "" {
		t.Fatal("盘中的倍数要提示是半天累计")
	}
	netDays := 0
	for _, d := range ctx.Days {
		if d.MainNet != nil {
			netDays++
		}
	}
	if netDays != 1 {
		t.Fatalf("只有资金日度表里有的那天才有主力净额，实际 %d 天", netDays)
	}

	if ctx.Members[0].Code != "sz000858" || !ctx.Members[0].LimitUp || ctx.Members[0].Reason != "白酒提价" || ctx.Members[0].MainNet != nil {
		t.Fatalf("成分股按涨幅降序，涨停标记与原因来自涨停池，未知字段为 null：%+v", ctx.Members[0])
	}
	approx(t, "pre_close", ctx.Members[1].PreClose, 1470)
	last := ctx.Members[len(ctx.Members)-1]
	if last.Code != "sh600809" || last.Price != nil || last.ChangePct != nil {
		t.Fatalf("现价 0 是停牌/未开盘，涨幅不能写 -100%% 或 0：%+v", last)
	}
	want := BoardMemberSummary{Count: 4, Up: 2, Down: 1, Flat: 0, Follow: 1, LimitUp: 1, Broken: 1}
	if ctx.Summary != want {
		t.Fatalf("同组统计：%+v，应为 %+v", ctx.Summary, want)
	}

	var kinds []string
	for _, e := range ctx.Events {
		kinds = append(kinds, e.Kind+"@"+e.Time)
	}
	if strings.Join(kinds, ",") != "anchor@09:50,limit_up@" {
		t.Fatalf("事件：只收当天、名称对得上的异动，加涨停的成分股：%v", kinds)
	}
	if !strings.Contains(ctx.Events[1].Text, "2 连板") {
		t.Fatalf("涨停事件写连板数与原因：%+v", ctx.Events[1])
	}
}

func TestBuildBoardContextMissingSources(t *testing.T) {
	in := boardSampleInputs(t)
	in.Quote, in.Trend, in.Daily = nil, nil, nil
	in.Pool.Date = "20261112"
	in.Members = nil
	in.Errors["quote"] = "超时"
	ctx := BuildBoardContext(in)
	if ctx.Quote != nil || ctx.AmountRatio != nil || ctx.AmountAvg20 != nil {
		t.Fatal("行情或日 K 没取到，头部与倍数都应为 null")
	}
	if ctx.Trend == nil || ctx.Days == nil || ctx.Members == nil || ctx.Events == nil {
		t.Fatal("取不到时给空数组，不给 null（前端按「无数据」处理）")
	}
	if ctx.Errors["quote"] == "" || ctx.Errors["members"] == "" {
		t.Fatalf("失败要点名：%v", ctx.Errors)
	}

	in = boardSampleInputs(t)
	in.Pool.Date = "20261112"
	ctx = BuildBoardContext(in)
	if ctx.Summary.LimitUp != 0 || ctx.Errors["pool"] == "" {
		t.Fatalf("涨停池不是今天的，不标涨停并写明原因：%+v %v", ctx.Summary, ctx.Errors)
	}

	in = boardSampleInputs(t)
	in.Daily = in.Daily[len(in.Daily)-5:]
	ctx = BuildBoardContext(in)
	if ctx.AmountAvg20 != nil {
		t.Fatal("前 20 日样本不足一半时不给均值")
	}
}

func TestSameBoardName(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"半导体", "半导体概念", true},
		{"酿酒行业", "酿酒", true},
		{"白酒", "酿酒行业", false},
		{"AI", "A", false},
		{"银行", "浦发银行", false},
		{"半导体", "半导体设备", false},
		{"白酒", "白酒Ⅱ", true},
		{"半导体概念", "半导体", true},
	}
	for _, c := range cases {
		if got := board.SameName(c.a, c.b); got != c.want {
			t.Fatalf("%s / %s：%v", c.a, c.b, got)
		}
	}
}

func TestBoardFlowPointsAndDailyNet(t *testing.T) {
	conn := testsupport.TempDB(t)
	if err := conn.AutoMigrate(&models.BKFundFlow{}, &models.ConceptFundFlow{}, &models.FundFlowDaily{}); err != nil {
		t.Fatal(err)
	}
	conn.Create(&[]models.ConceptFundFlow{
		{Code: "BK1000", Name: "x", NetInflow: 5, SnapTime: "2026-11-13 08:55:00"}, // 开盘前：上一日累计
		{Code: "BK1000", Name: "x", NetInflow: 10, SnapTime: "2026-11-13 10:01:00"},
		{Code: "BK1000", Name: "x", NetInflow: 20, SnapTime: "2026-11-13 10:02:00"},
		{Code: "BK1000", Name: "x", NetInflow: 99, SnapTime: "2026-11-12 10:02:00"},
	})
	pts, kind, err := BoardFlowPoints(conn, "BK1000", "2026-11-13")
	if err != nil || kind != FundFlowBoardConcept || len(pts) != 2 || pts[0].Time != "10:01" || pts[1].MainNet != 20 {
		t.Fatalf("行业表没有就找概念表，只收今天开盘后的快照：%v %q %+v", err, kind, pts)
	}
	pts, kind, _ = BoardFlowPoints(conn, "BK2000", "2026-11-13")
	if len(pts) != 0 || kind != "" {
		t.Fatal("两张表都没有就是空，kind 留空")
	}
}

func TestGetBoardContextWiring(t *testing.T) {
	usePrevMetricCalendar(t)
	sample := boardSampleInputs(t)
	saved := []any{boardCtxQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow}
	t.Cleanup(func() {
		boardCtxQuote = saved[0].(func(string) (market.BoardQuote, error))
		boardCtxTrend = saved[1].(func(string) (*boardIntradayTrend, error))
		boardCtxDaily = saved[2].(func(string, int) ([]market.BoardDailyBar, error))
		boardCtxMembers = saved[3].(func(string) market.BKConstituentsFetch)
		boardCtxPool = saved[4].(func() market.PoolSnapshot)
		boardCtxAnchors = saved[5].(func(string) ([]board.SectorAnchor, error))
		boardCtxNow = saved[6].(func() time.Time)
	})
	var gotCode string
	boardCtxQuote = func(code string) (market.BoardQuote, error) { gotCode = code; return *sample.Quote, nil }
	boardCtxTrend = func(string) (*boardIntradayTrend, error) { return nil, nil }
	boardCtxDaily = func(string, int) ([]market.BoardDailyBar, error) { return sample.Daily, nil }
	boardCtxMembers = func(string) market.BKConstituentsFetch { return *sample.Members }
	boardCtxPool = func() market.PoolSnapshot { return *sample.Pool }
	boardCtxAnchors = func(string) ([]board.SectorAnchor, error) { return nil, fmt.Errorf("财联社超时") }
	boardCtxNow = func() time.Time { return sample.Now }

	ctx := GetBoardContextWithOptions(context.Background(), " bk0477 ", "", "", true)
	if gotCode != "BK0477" || ctx.TradeDate != "2026-11-13" || ctx.Phase != string(market.PhaseContinuous) {
		t.Fatalf("代码规整与基准日：%q %q %q", gotCode, ctx.TradeDate, ctx.Phase)
	}
	if ctx.Errors["trend"] == "" || ctx.Errors["anchors"] != "财联社超时" || ctx.Summary.Count != 4 {
		t.Fatalf("一路失败不拖住其它路：%v %+v", ctx.Errors, ctx.Summary)
	}
	if bad := GetBoardContextWithOptions(context.Background(), "600519", "", "", true); bad.Errors["code"] == "" {
		t.Fatal("不是 BK 代码应直接报错，不去取数")
	}
}

func TestBuildBoardContextLocalFallbackWhenDailyMissing(t *testing.T) {
	in := boardSampleInputs(t)
	in.Quote = nil
	in.Daily = nil
	in.FundFlowHistory = &Packet{
		Data: &Result{
			Process: []FundFlowHistoryDay{
				{Date: "2026-11-12", Name: "稀土永磁", NetInflow: -50000000},
				{Date: "2026-11-13", Name: "稀土永磁", NetInflow: 2123000000},
			},
		},
	}
	ctx := BuildBoardContext(in)
	if ctx.Name != "稀土永磁" {
		t.Fatalf("Name should fall back to FundFlowHistoryDay.Name, got %q", ctx.Name)
	}
	if len(ctx.Days) != 2 || ctx.Days[0].Date != "2026-11-12" || ctx.Days[1].Date != "2026-11-13" {
		t.Fatalf("Days should fall back to FundFlowHistory, got %+v", ctx.Days)
	}
	if ctx.Days[1].MainNet == nil || *ctx.Days[1].MainNet != 2123000000 || ctx.Days[1].ChangePct != nil || ctx.Days[1].Amount != nil {
		t.Fatalf("fallback day must keep missing change/amount nil: %+v", ctx.Days[1])
	}
}

func TestGetBoardContextFallsBackToCachedQuote(t *testing.T) {
	usePrevMetricCalendar(t)
	sample := boardSampleInputs(t)
	savedQuote, savedCached, savedTrend, savedDaily, savedMembers, savedPool, savedAnchors, savedNow :=
		boardCtxQuote, boardCtxCachedQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow
	t.Cleanup(func() {
		boardCtxQuote, boardCtxCachedQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow =
			savedQuote, savedCached, savedTrend, savedDaily, savedMembers, savedPool, savedAnchors, savedNow
	})
	boardCtxQuote = func(string) (market.BoardQuote, error) { return market.BoardQuote{}, fmt.Errorf("proxy refused") }
	boardCtxCachedQuote = func(code string) (market.BoardQuote, string, bool) {
		return market.BoardQuote{
			Row:      market.BoardRankRow{Code: code, Name: "稀土永磁", ChangePct: floatPtr(6.6), MainNet: floatPtr(21.23e8)},
			AsOf:     "2026-11-13 15:00:00",
			Provider: "东财板块资金 (本地缓存兜底)",
		}, FundFlowBoardConcept, true
	}
	boardCtxTrend = func(string) (*boardIntradayTrend, error) { return nil, nil }
	boardCtxDaily = func(string, int) ([]market.BoardDailyBar, error) { return nil, fmt.Errorf("proxy refused") }
	boardCtxMembers = func(string) market.BKConstituentsFetch { return *sample.Members }
	boardCtxPool = func() market.PoolSnapshot { return *sample.Pool }
	boardCtxAnchors = func(string) ([]board.SectorAnchor, error) { return nil, nil }
	boardCtxNow = func() time.Time { return sample.Now }

	ctx := GetBoardContextWithOptions(context.Background(), "BK0578", "", "", true)
	if ctx.Name != "稀土永磁" || ctx.Quote == nil || ctx.Quote.ChangePct == nil || *ctx.Quote.ChangePct != 6.6 || ctx.Kind != FundFlowBoardConcept {
		t.Fatalf("expected cached quote fallback, got name=%q kind=%q quote=%+v", ctx.Name, ctx.Kind, ctx.Quote)
	}
	if !strings.Contains(ctx.Errors["quote"], "已回退本地板块资金缓存") {
		t.Fatalf("fallback must remain transparent in errors: %v", ctx.Errors)
	}
}

func TestBoardContextOptionsSkipsTrendAndUsesArchive(t *testing.T) {
	usePrevMetricCalendar(t)
	sample := boardSampleInputs(t)
	oldQ, oldT, oldD, oldM, oldP, oldA, oldN := boardCtxQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow
	t.Cleanup(func() {
		boardCtxQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow = oldQ, oldT, oldD, oldM, oldP, oldA, oldN
	})
	calls := 0
	boardCtxQuote = func(string) (market.BoardQuote, error) { return *sample.Quote, nil }
	boardCtxTrend = func(string) (*boardIntradayTrend, error) { calls++; return nil, nil }
	boardCtxDaily = func(string, int) ([]market.BoardDailyBar, error) { return sample.Daily, nil }
	boardCtxMembers = func(string) market.BKConstituentsFetch { return *sample.Members }
	boardCtxPool = func() market.PoolSnapshot { return *sample.Pool }
	boardCtxAnchors = func(string) ([]board.SectorAnchor, error) { return nil, nil }
	boardCtxNow = func() time.Time { return sample.Now }
	path := filepath.Join(t.TempDir(), "custom.db")
	archive, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = archive.Exec(`CREATE TABLE fund_flow_daily (board_type TEXT, code TEXT, name TEXT, trade_date TEXT, net_inflow INTEGER, last_snap_time TEXT, complete BOOLEAN);
 INSERT INTO fund_flow_daily VALUES ('industry','BK0477','sample','2026-11-13',123456,'2026-11-13 15:01:00',1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	result := GetBoardContextWithOptions(t.Context(), "BK0477", "", path, false)
	if calls != 0 || result.Errors["trend"] != "" || len(result.Trend) != 0 {
		t.Fatalf("unrequested trend: calls=%d result=%+v", calls, result)
	}
	if result.FundFlowHistory == nil || result.FundFlowHistory.Data == nil || result.Kind != "industry" {
		t.Fatalf("custom archive not used: %+v", result)
	}
	raw, err := result.FundFlowHistory.JSON()
	if err != nil || !strings.Contains(string(raw), "123456") {
		t.Fatalf("archive value lost: %s %v", raw, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cancelled := GetBoardContextWithOptions(ctx, "BK0477", "", path, false)
	if !strings.Contains(cancelled.Errors["day_net"], "canceled") {
		t.Fatalf("caller cancellation lost: %+v", cancelled.Errors)
	}
	GetBoardContextWithOptions(t.Context(), "BK0477", "", path, true)
	if calls != 1 {
		t.Fatalf("desktop must retain trend: %d", calls)
	}
}
