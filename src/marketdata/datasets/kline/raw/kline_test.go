package raw

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func sampleBars(withAmount bool, days ...string) []Bar {
	bars := make([]Bar, 0, len(days))
	for _, d := range days {
		b := Bar{
			Day: d, Open: "10", High: "11", Low: "9", Close: "10.5",
			Volume: "1000", VolumeUnit: "hands",
		}
		if withAmount {
			b.Amount = "1050000"
		}
		bars = append(bars, b)
	}
	return bars
}

func TestProviderCapabilitiesBySymbolAdjustAndBefore(t *testing.T) {
	req := func(q Query) resolve.Request {
		return resolve.Request{Key: resolve.Key{Dataset: DatasetID, Subject: q.Code, Date: "2026-11-20", Params: q.EncodeParams()}}
	}
	fuyaoOn := SupportsFuyao(func() bool { return true })
	fuyaoOff := SupportsFuyao(func() bool { return false })
	tdxIdx := SupportsTDXIndex(func(c string) bool { return c == "sh000001" })

	code, kind, ok := contract.ClassifyCode(" 881121.ti ")
	board := Query{Code: code, Adjust: "none", Count: 100}
	if !ok || code != "881121.TI" || kind != contract.KindBoard || !fuyaoOn(board, req(board)) ||
		SupportsTencent(board, req(board)) || SupportsTickFlow(board, req(board)) || SupportsTDXStock(board, req(board)) ||
		SupportsTDXIndex(nil)(board, req(board)) {
		t.Fatalf("THS board crossed another identity or provider: code=%s kind=%s query=%+v", code, kind, board)
	}
	board.Adjust = "qfq"
	if fuyaoOn(board, req(board)) {
		t.Fatal("THS board day K must be unadjusted")
	}

	// 北交所不能走腾讯（实测腾讯仅返回 1 根），但可以走 TickFlow / 扶摇 / 通达信不复权
	bjQ := Query{Code: "bj920000", Adjust: "qfq", Count: 100}
	if SupportsTencent(bjQ, req(bjQ)) {
		t.Fatal("腾讯不应支持北交所历史日 K")
	}
	for _, oldBJ := range []string{"430047", "830799", "872808", "bj430047"} {
		gotCode, gotKind, gotOK := contract.ClassifyCode(oldBJ)
		if !gotOK || gotKind != contract.KindStock || !strings.HasPrefix(gotCode, "bj") {
			t.Fatalf("北交所老号段 %q 应识别为 contract.KindStock，实际 code=%q kind=%q ok=%v", oldBJ, gotCode, gotKind, gotOK)
		}
	}
	if idxCode, idxKind, idxOK := contract.ClassifyCode("bj899050"); !idxOK || idxCode != "bj899050" || idxKind != contract.KindIndex {
		t.Fatalf("北证 50 指数应保持 contract.KindIndex，实际 code=%q kind=%q ok=%v", idxCode, idxKind, idxOK)
	}
	if !SupportsTickFlow(bjQ, req(bjQ)) {
		t.Fatal("TickFlow 应支持北交所前复权日 K")
	}
	if !fuyaoOn(bjQ, req(bjQ)) || fuyaoOff(bjQ, req(bjQ)) {
		t.Fatal("扶摇能力应受 Key 开关控制")
	}

	// 扶摇 ETF 仅支持 qfq，不接受 none / hfq
	etfQFQ := Query{Code: "sh510300", Adjust: "qfq", Count: 100}
	etfNone := Query{Code: "sh510300", Adjust: "none", Count: 100}
	if !fuyaoOn(etfQFQ, req(etfQFQ)) || fuyaoOn(etfNone, req(etfNone)) {
		t.Fatal("扶摇 ETF 应仅支持前复权日线")
	}

	// 通达信个股/指数仅支持不复权（且个股不支持 before 游标）
	if !SupportsTDXStock(Query{Code: "sh600519", Adjust: "none", Count: 100}, resolve.Request{}) {
		t.Fatal("通达信个股应支持不复权最新窗")
	}
	if SupportsTDXStock(Query{Code: "sh600519", Adjust: "qfq", Count: 100}, resolve.Request{}) ||
		SupportsTDXStock(Query{Code: "sh600519", Adjust: "none", Count: 100, Before: "2026-10-01"}, resolve.Request{}) {
		t.Fatal("通达信个股不应支持复权或翻页")
	}
	if !tdxIdx(Query{Code: "sh000001", Adjust: "none", Count: 100}, resolve.Request{}) ||
		tdxIdx(Query{Code: "sh000001", Adjust: "qfq", Count: 100}, resolve.Request{}) ||
		tdxIdx(Query{Code: "sz399006", Adjust: "none", Count: 100}, resolve.Request{}) {
		t.Fatal("通达信指数能力判断错误")
	}

	// OnlySource 锁定续页来源
	p := NewProvider(ProviderSpec{Name: SourceTencent, Priority: 3, Timeout: time.Second, Supports: SupportsTencent})
	pinned := Query{Code: "sh600519", Adjust: "qfq", Count: 100, OnlySource: SourceTickFlow}
	if _, ok := p.Supports(req(pinned)); ok {
		t.Fatal("OnlySource 锁定时不匹配来源不应入选")
	}
}

func TestHistoryExhaustedDistinguishesIPOFromShortPage(t *testing.T) {
	clk := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})

	// 次新股（上游明确见底 HistoryExhausted=true）：根数少于请求仍为 ok，无 short_history 告警
	ipo := NewProvider(ProviderSpec{
		Name: SourceTickFlow, Priority: 1, Timeout: time.Second, Supports: SupportsTickFlow,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			return Series{
				Code: "sz301660", Source: SourceTickFlow, Adjustment: "qfq",
				Bars: sampleBars(true, "2026-11-19", "2026-11-20"), HistoryExhausted: true,
			}, nil
		},
	})
	rIPO := NewResolver(clk, ipo)
	envIPO := ResolveDay(context.Background(), rIPO, Query{Code: "sz301660", Adjust: "qfq", Count: 1000, ClosedDay: "2026-11-20"}, "2026-11-20")
	if envIPO.Status != contract.StatusOK || len(envIPO.Issues) != 0 {
		t.Fatalf("明确见底次新股应为 ok 且无告警：status=%s issues=%+v", envIPO.Status, envIPO.Issues)
	}

	// 老股短页（未见底 HistoryExhausted=false）：必须标 partial 并给出 kline_short_history
	short := NewProvider(ProviderSpec{
		Name: SourceTickFlow, Priority: 1, Timeout: time.Second, Supports: SupportsTickFlow,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			return Series{
				Code: "sh600519", Source: SourceTickFlow, Adjustment: "qfq",
				Bars: sampleBars(true, "2026-11-19", "2026-11-20"), HistoryExhausted: false,
			}, nil
		},
	})
	rShort := NewResolver(clk, short)
	envShort := ResolveDay(context.Background(), rShort, Query{Code: "sh600519", Adjust: "qfq", Count: 1000, ClosedDay: "2026-11-20"}, "2026-11-20")
	if envShort.Status != contract.StatusPartial || len(envShort.Issues) == 0 || envShort.Issues[0].Code != "kline_short_history" {
		t.Fatalf("未见底短页必须标 partial + kline_short_history：status=%s issues=%+v", envShort.Status, envShort.Issues)
	}
}

func TestResolveDayPrefersBetterPartialAndCompleteOverPartial(t *testing.T) {
	clk := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})

	stale := NewProvider(ProviderSpec{
		Name: SourceFuyao, Priority: 1, Timeout: time.Second,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			return Series{Code: "sz300750", Source: SourceFuyao, Adjustment: "qfq", Bars: sampleBars(true, "2026-11-18")}, nil
		},
	})
	newer := NewProvider(ProviderSpec{
		Name: SourceTencent, Priority: 2, Timeout: time.Second,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			return Series{Code: "sz300750", Source: SourceTencent, Adjustment: "qfq", Bars: sampleBars(false, "2026-11-19")}, nil
		},
	})
	r := NewResolver(clk, stale, newer)
	env := ResolveDay(context.Background(), r, Query{Code: "sz300750", Adjust: "qfq", Count: 2, ClosedDay: "2026-11-20"}, "2026-11-20")
	if env.Status != contract.StatusPartial || env.Provider != SourceTencent {
		t.Fatalf("两个 partial 候选应优先更新日期的 tencent，实际 provider=%s status=%s", env.Provider, env.Status)
	}
	hasMissingAmt := false
	for _, iss := range env.Issues {
		if iss.Code == "kline_missing_amount" {
			hasMissingAmt = true
		}
	}
	if !hasMissingAmt {
		t.Fatalf("腾讯缺成交额应产出结构化 kline_missing_amount：%+v", env.Issues)
	}
}

func TestHedgedFailoverAndBreakerSkipsDeadPrimary(t *testing.T) {
	clk := testkit.ResolveClock(testkit.At("2026-11-22 14:00"), testkit.Calendar{}) // 周日也能正常走最近交易日
	var p1Calls atomic.Int32
	dead := NewProvider(ProviderSpec{
		Name: SourceTickFlow, Priority: 1, Timeout: time.Second, Supports: SupportsTickFlow,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			p1Calls.Add(1)
			return Series{}, errors.New("upstream 502")
		},
	})
	backup := NewProvider(ProviderSpec{
		Name: SourceTencent, Priority: 2, Timeout: time.Second, Supports: SupportsTencent,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			return Series{
				Code: "sh600519", Source: SourceTencent, Adjustment: "qfq",
				Bars: sampleBars(false, "2026-11-19", "2026-11-20"),
			}, nil
		},
	})
	r := NewResolver(clk, dead, backup)

	// 连续失败打开主源熔断，第 5 次应零调用直接跳过主源
	for i := 0; i < 4; i++ {
		q := Query{Code: "sh600519", Adjust: "qfq", Count: 2 + i, ClosedDay: "2026-11-20"}
		env := ResolveDay(context.Background(), r, q, "2026-11-22")
		if env.Provider != SourceTencent {
			t.Fatalf("round %d 应切备源 tencent，实际 %+v", i, env)
		}
	}
	before := p1Calls.Load()
	env := ResolveDay(context.Background(), r, Query{Code: "sh600519", Adjust: "qfq", Count: 10, ClosedDay: "2026-11-20"}, "2026-11-22")
	if env.Provider != SourceTencent || p1Calls.Load() != before {
		t.Fatalf("熔断打开后应直接跳过主源：calls before=%d after=%d provider=%s", before, p1Calls.Load(), env.Provider)
	}
}

func TestResolveDayPreOpenWithUnknownCalendarStillQueriesProviders(t *testing.T) {
	// 北京时间 2026-11-23（周一）08:30 开盘前，且交易日历不可用：必须能回退到历史工作日并调用行情源，不得直接短路成 empty。
	clk := testkit.ResolveClock(testkit.At("2026-11-23 08:30"), testkit.Calendar{Unknown: true})
	var calls atomic.Int32
	src := NewProvider(ProviderSpec{
		Name: SourceTickFlow, Priority: 1, Timeout: time.Second, Supports: SupportsTickFlow,
		Fetch: func(context.Context, Query, resolve.Request) (Series, error) {
			calls.Add(1)
			return Series{
				Code: "sh600519", Source: SourceTickFlow, Adjustment: "qfq",
				Bars: sampleBars(true, "2026-11-19", "2026-11-20"),
			}, nil
		},
	})
	r := NewResolver(clk, src)
	env := ResolveDay(context.Background(), r, Query{Code: "sh600519", Adjust: "qfq", Count: 2}, "2026-11-23")
	if calls.Load() != 1 || !env.HasValue() || len(env.Value.Bars) != 2 || env.Value.Bars[1].Day != "2026-11-20" {
		t.Fatalf("盘前且日历不可用时仍应调用历史源返回 11-20：calls=%d status=%s bars=%+v issues=%+v",
			calls.Load(), env.Status, env.Value.Bars, env.Issues)
	}
}

func TestConfirmedEmptyBeforePageDoesNotTripBreaker(t *testing.T) {
	clk := testkit.ResolveClock(testkit.At("2026-11-20 16:00"), testkit.Calendar{})
	var spdbCalls atomic.Int32
	src := NewProvider(ProviderSpec{
		Name: SourceTencent, Priority: 1, Timeout: time.Second, Supports: SupportsTencent,
		Fetch: func(_ context.Context, q Query, _ resolve.Request) (Series, error) {
			if q.Code == "sh600519" && q.Before != "" {
				return Series{Code: q.Code, Source: SourceTencent, Adjustment: q.Adjust, HistoryExhausted: true}, nil
			}
			spdbCalls.Add(1)
			return Series{
				Code: q.Code, Source: SourceTencent, Adjustment: q.Adjust,
				Bars: sampleBars(true, "2026-11-19", "2026-11-20"),
			}, nil
		},
	})
	r := NewResolver(clk, src)
	for i := 0; i < 4; i++ {
		env := ResolveDay(context.Background(), r, Query{
			Code: "sh600519", Adjust: "qfq", Count: 200, Before: "2001-08-27", OnlySource: SourceTencent,
		}, "2026-11-20")
		if env.Status != contract.StatusEmpty {
			t.Fatalf("round %d 正常历史空页应为 empty：status=%s tried=%+v", i, env.Status, env.Tried)
		}
	}
	env := ResolveDay(context.Background(), r, Query{
		Code: "sh600000", Adjust: "qfq", Count: 2, ClosedDay: "2026-11-20",
	}, "2026-11-20")
	if spdbCalls.Load() != 1 || env.Status != contract.StatusOK || env.Provider != SourceTencent {
		t.Fatalf("正常空页不应触发熔断拖累其他股票：spdbCalls=%d status=%s tried=%+v", spdbCalls.Load(), env.Status, env.Tried)
	}
}

// NewResolver 构造不落 resolve_records 单条整窗定稿的日 K 解析器（保留逐根历史存储 + 统一熔断/对冲/时钟）。
func NewResolver(clock resolve.Clock, providers ...resolve.Provider[Series]) *resolve.Resolver[Series] {
	r := resolve.New(Spec(), clock, nil, 0, providers...)
	r.Breaker = resolve.NewBreaker()
	return r
}
