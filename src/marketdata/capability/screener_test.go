package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/moneyflow"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestScreenerScanDerivesQuoteFields(t *testing.T) {
	const code, day = "sh600519", "2026-11-25"
	f64 := func(v float64) *float64 { return &v }
	quotes := map[string]market.MarketSnapshotRow{code: {
		Code: code, Price: f64(10.5), PreClose: f64(10), Open: f64(10), High: f64(11), Low: f64(9),
		Volume: f64(10), LimitUp: f64(11), ChangePct: f64(99), Amplitude: f64(99),
	}}
	got := buildScanCandidates(&screener.Panel{}, quotes, screenerScanData{}, []string{code}, day, 1, nil, screener.ScreenSpec{}, nil)[0].hit
	for _, metric := range []struct {
		name string
		got  *float64
		want float64
	}{
		{"change", got.ChangeAmount, .5}, {"change_pct", got.ChangePct, 5}, {"open_pct", got.OpenPct, 0},
		{"amplitude", got.Amplitude, 20}, {"limit_dist", got.LimitUpDistPct, 4.76},
	} {
		if metric.got == nil || *metric.got != metric.want {
			t.Errorf("%s was not derived: %v", metric.name, metric.got)
		}
	}
}

func TestScreenerScanKeepsPoolChangePctWhenQuoteMissing(t *testing.T) {
	const code, day = "sh600519", "2026-11-25"
	f64 := func(v float64) *float64 { return &v }
	data := screenerScanData{
		pools: map[string]map[string]market.PoolStock{
			"zt": {code: {Code: "600519", Name: "贵州茅台", Price: f64(110), ChangePct: f64(10.0)}},
		},
	}
	cand := buildScanCandidates(&screener.Panel{}, map[string]market.MarketSnapshotRow{}, data, []string{code}, day, 1, nil, screener.ScreenSpec{}, nil)[0]
	if got := cand.number("change_pct"); got == nil || *got != 10.0 {
		t.Fatalf("pool-only candidate must preserve change_pct=10.0, got=%v", got)
	}
	if cand.hit.ChangePct == nil || *cand.hit.ChangePct != 10.0 {
		t.Fatalf("pool-only hit must emit ChangePct=10.0 in result payload, got=%v", cand.hit.ChangePct)
	}
	if cand.number("open_pct") != nil || cand.number("change_amount") != nil {
		t.Fatalf("missing quote-derived fields must stay nil: numbers=%+v", cand.numbers)
	}
}

func seedCapabilityTDXStore(t *testing.T, extraCodes ...string) (resolve.Clock, []string) {
	t.Helper()
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))

	// 连续 20 个工作日（2026-10-26 .. 2026-11-20）
	dates := []string{
		"2026-10-26", "2026-10-27", "2026-10-28", "2026-10-29", "2026-10-30",
		"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06",
		"2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13",
		"2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20",
	}
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })

	prevC := 10.0
	rowsByDate := map[string][]market.TDXDailyRow{}
	for i, d := range dates {
		c := prevC * 1.005
		if i == 13 { // 2026-11-12 涨停
			c = math.Round(prevC*1.10*100) / 100
		}
		rowsByDate[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "贵州茅台", Open: prevC, High: c, Low: prevC, Close: c, PrevClose: prevC, Volume: 100000, AmountYuan: c * 100000},
		}
		for j, code := range extraCodes {
			factor := float64(j + 2)
			rowsByDate[d] = append(rowsByDate[d], market.TDXDailyRow{
				Date: d, Market: code[:2], Code: code[2:], Name: "样本 " + code,
				Open: prevC / factor, High: c / factor, Low: prevC / factor, Close: c / factor,
				PrevClose: prevC / factor, Volume: 100000, AmountYuan: c * 100000 / factor,
			})
		}
		prevC = c
	}
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		rows, ok := rowsByDate[day]
		if !ok {
			return nil, fmt.Errorf("missing day %s", day)
		}
		return rows, nil
	}
	for _, d := range dates {
		if _, err := sources.TDXDay(context.Background(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	return clk, dates
}

func TestCapabilityScreenerScanAndStudyPackets(t *testing.T) {
	clk, _ := seedCapabilityTDXStore(t)

	// 1. stock_screener 包契约与结构化触发证据
	scanPkt, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Expressions: []string{"exist(in_zt, 10)"},
		Date:        "2026-11-20",
		Offline:     true,
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	rawScan, err := scanPkt.JSON()
	if err != nil {
		t.Fatalf("ScreenerScan packet failed schema validation: %v", err)
	}
	if scanPkt.Status != contract.StatusOK {
		t.Fatalf("expected status=ok, got %s raw=%s", scanPkt.Status, string(rawScan))
	}
	var scanState struct {
		Data struct {
			CurrentState struct {
				MatchedCount int `json:"matched_count"`
				Hits         []struct {
					Code        string `json:"code"`
					TriggerDate string `json:"trigger_date"`
				} `json:"hits"`
			} `json:"current_state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawScan, &scanState); err != nil {
		t.Fatal(err)
	}
	if scanState.Data.CurrentState.MatchedCount != 1 || scanState.Data.CurrentState.Hits[0].Code != "sh600519" || scanState.Data.CurrentState.Hits[0].TriggerDate != "2026-11-12" {
		t.Fatalf("unexpected scan state: %+v", scanState)
	}

	// 2. screener_study 包契约与历史验证统计
	studyPkt, err := screenerStudyWithClock(context.Background(), clk, ScreenerStudyInput{
		Expressions:  []string{"exist(in_zt, 10)"},
		LookbackDays: 20,
		EndDate:      "2026-11-20",
		CooldownDays: 10,
		Horizons:     []int{1, 3, 5},
	})
	if err != nil {
		t.Fatalf("ScreenerStudy failed: %v", err)
	}
	rawStudy, err := studyPkt.JSON()
	if err != nil {
		t.Fatalf("ScreenerStudy packet failed schema validation: %v", err)
	}
	if studyPkt.Status != contract.StatusOK {
		t.Fatalf("expected study status=ok, got %s raw=%s", studyPkt.Status, string(rawStudy))
	}

	t.Run("末日保留信号并等待入场行情", func(t *testing.T) {
		packet, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{
			Expressions: []string{"exist(in_zt, 10)"},
			StartDate:   "2026-11-20",
			EndDate:     "2026-11-20",
			Horizons:    []int{1},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := packet.JSON(); err != nil {
			t.Fatal(err)
		}
		state, ok := packet.Data.CurrentState.(map[string]any)
		if !ok {
			t.Fatalf("missing study state: %+v", packet)
		}
		if packet.Status != contract.StatusPartial || state["pending_count"] != 1 || state["untradable_count"] != 0 {
			t.Fatalf("expected one pending signal at the archive boundary, got %+v", packet)
		}
	})

	t.Run("显式信号范围覆盖短回看窗口", func(t *testing.T) {
		packet, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{
			Expressions:  []string{"close > 0"},
			StartDate:    "2026-10-26",
			EndDate:      "2026-11-20",
			LookbackDays: 2,
			Horizons:     []int{1},
		})
		if err != nil {
			t.Fatal(err)
		}
		state, ok := packet.Data.CurrentState.(map[string]any)
		if !ok {
			t.Fatalf("missing study state: %+v", packet)
		}
		if state["trading_days"] != 20 || state["start_date"] != "2026-10-26" {
			t.Fatalf("explicit dates must determine the signal window: %+v", packet)
		}
	})

	// 3. dynamic_boards 只读包契约
	boardsFile := filepath.Join(t.TempDir(), "dynamic-boards.json")
	doc := map[string]any{
		"version":             1,
		"legacyStateMigrated": true,
		"boards": []map[string]any{
			{"id": "dyn_zt10", "name": "近10日涨停", "mode": "live"},
		},
		"states": map[string]any{
			"dyn_zt10": map[string]any{
				"boardId":         "dyn_zt10",
				"boardName":       "近10日涨停",
				"lastTargetDate":  "2026-11-20",
				"lastEvalAt":      "2026-11-20 15:05:00",
				"lastDataStatus":  "ok",
				"lastSettledDate": "2026-11-20",
				"members": map[string]any{
					"sh600519": map[string]any{"code": "sh600519", "name": "贵州茅台"},
				},
				"recentEvents": []map[string]any{
					{"id": "ev1", "boardId": "dyn_zt10", "code": "sh600519", "kind": "enter", "at": "2026-11-20 15:05:00"},
				},
			},
		},
	}
	rawDoc, _ := json.Marshal(doc)
	if err := os.WriteFile(boardsFile, rawDoc, 0o644); err != nil {
		t.Fatal(err)
	}
	boardsPkt, err := DynamicBoards(context.Background(), DynamicBoardsInput{BoardsFile: boardsFile})
	if err != nil {
		t.Fatalf("DynamicBoards failed: %v", err)
	}
	if _, err := boardsPkt.JSON(); err != nil {
		t.Fatalf("DynamicBoards packet failed schema validation: %v", err)
	}
	if boardsPkt.Status != contract.StatusOK {
		t.Fatalf("expected dynamic_boards status=ok, got %s", boardsPkt.Status)
	}
}

func TestCapabilityScreenerStudy_EndDatePreservesPostBars(t *testing.T) {
	clk, _ := seedCapabilityTDXStore(t)
	// 本地归档覆盖至 2026-11-20，设定信号截止日 2026-11-12（涨停当日），仍应加载 11-13..11-20 算出可交易性与 1/3/5 日收益
	studyPkt, err := screenerStudyWithClock(context.Background(), clk, ScreenerStudyInput{
		Expressions:  []string{"in_zt == 1"},
		LookbackDays: 20,
		EndDate:      "2026-11-12",
		CooldownDays: 10,
		Horizons:     []int{1, 3, 5},
	})
	if err != nil {
		t.Fatalf("ScreenerStudy failed: %v", err)
	}
	raw, err := studyPkt.JSON()
	if err != nil {
		t.Fatalf("schema check failed: %v", err)
	}
	var parsed struct {
		Data struct {
			CurrentState struct {
				EndDate         string `json:"end_date"`
				TradableSignals int    `json:"tradable_signals"`
				Horizons        []struct {
					Horizon int `json:"horizon"`
					Samples int `json:"samples"`
				} `json:"horizons"`
			} `json:"current_state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	cs := parsed.Data.CurrentState
	if cs.EndDate != "2026-11-12" || cs.TradableSignals != 1 || len(cs.Horizons) != 3 || cs.Horizons[0].Samples != 1 || cs.Horizons[2].Samples != 1 {
		t.Fatalf("expected EndDate=2026-11-12 with 1 tradable hit and 1d/5d samples=1, got %+v", cs)
	}
}

func TestCapabilityScreenerHistoricalDateNeverLeaksTodaySnapshot(t *testing.T) {
	_, _ = seedCapabilityTDXStore(t)
	store := sources.Cache().Store

	// 模拟今天是 2026-11-24（盘后），在线 quotes.Get 返回 2026-11-24 换手率=21.41%
	clkToday := testkit.ResolveClock(testkit.At("2026-11-24 15:30"), testkit.Calendar{})
	f64 := func(v float64) *float64 { return &v }
	liveCalls := 0
	qRes := quotes.NewResolver(
		clkToday,
		store,
		func(context.Context) ([]market.UniverseSecurity, string, error) {
			return []market.UniverseSecurity{{Code: "600519", Market: "sh", Name: "贵州茅台"}}, "", nil
		},
		func(_ context.Context, _ []market.UniverseSecurity, _ string) (market.MarketQuotes, error) {
			liveCalls++
			return market.MarketQuotes{
				AsOf:     "2026-11-24 15:00:00",
				Provider: quotes.SourceTencent,
				Universe: 1,
				Rows: []market.MarketSnapshotRow{
					{
						Code: "sh600519", Name: "贵州茅台",
						Price: f64(1500), PreClose: f64(1480), ChangePct: f64(1.35),
						Volume: f64(10000), Turnover: f64(21.41), FloatMV: f64(1e12), TotalMV: f64(1e12),
						AsOf: "2026-11-24 15:00:00",
					},
				},
			}, nil
		},
	)
	qRes.Breaker = resolve.NewBreaker()
	t.Cleanup(quotes.Use(qRes))

	// 1. 库里尚无 2026-11-20 的定稿快照时，在线查 2026-11-20 的 turnover > 20：
	// 绝不能调用今日 quotes.Get，更不能拿 11-24 的 21.41% 冒充 11-20 命中；必须返回符合 C06 的 unavailable（data=null）。
	pktNoHist, err := screenerScanWithClock(context.Background(), clkToday, ScreenerScanInput{
		Expressions: []string{"turnover > 20"},
		Date:        "2026-11-20",
		Offline:     false,
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	if liveCalls != 0 {
		t.Fatalf("historical date query must not call today's quotes.Get, got liveCalls=%d", liveCalls)
	}
	if pktNoHist.Status != contract.StatusUnavailable || pktNoHist.Data != nil || pktNoHist.Errors["coverage"] == "" {
		t.Fatalf("expected C06 unavailable with nil data and coverage error, got status=%s data=%v errors=%+v",
			pktNoHist.Status, pktNoHist.Data, pktNoHist.Errors)
	}
	if _, err := pktNoHist.JSON(); err != nil {
		t.Fatalf("unavailable packet must pass C06 schema validation: %v", err)
	}

	// 2. 向库写入 2026-11-20 的真实收盘定稿（turnover=16.25%），再在线查 2026-11-20：
	// 必须读到 11-20 的 16.25%（不串用 11-24 的 21.41%），turnover > 20 返回 empty(0 命中)，turnover > 15 命中且 as_of=2026-11-20 15:00:00。
	histPayload, _ := json.Marshal(market.MarketQuotes{
		AsOf:     "2026-11-20 15:00:00",
		Provider: quotes.SourceTencent,
		Universe: 1,
		Rows: []market.MarketSnapshotRow{
			{
				Code: "sh600519", Name: "贵州茅台",
				Price: f64(1500), Open: f64(1490), High: f64(1510), Low: f64(1485), PE: f64(25), PreClose: f64(1480), ChangePct: f64(1.35),
				Volume: f64(10000), Turnover: f64(16.25), FloatMV: f64(1e12), TotalMV: f64(1e12),
				AsOf: "2026-11-20 15:00:00",
			},
		},
	})
	if err := store.Put(context.Background(), resolve.Record{
		Key:       resolve.Key{Dataset: quotes.DatasetID, Date: "2026-11-20"},
		Payload:   histPayload,
		Status:    contract.StatusOK,
		Provider:  quotes.SourceTencent,
		Basis:     quotes.Basis,
		AsOf:      "2026-11-20 15:00:00",
		FetchedAt: "2026-11-20 16:00:00",
		Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}

	pktOver20, err := screenerScanWithClock(context.Background(), clkToday, ScreenerScanInput{
		Expressions: []string{"turnover > 20"},
		Date:        "2026-11-20",
		Offline:     false,
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	if _, err := pktOver20.JSON(); err != nil {
		t.Fatalf("packet schema check failed: %v", err)
	}
	if liveCalls != 0 {
		t.Fatalf("historical date with frozen snapshot must not call live quotes.Get, got liveCalls=%d", liveCalls)
	}
	if pktOver20.Status != contract.StatusEmpty || pktOver20.Layer != "frozen" || pktOver20.AsOf == nil || *pktOver20.AsOf != "2026-11-20 15:00:00" {
		t.Fatalf("expected frozen empty on 11-20 (16.25%% <= 20%%), got status=%s layer=%s as_of=%v",
			pktOver20.Status, pktOver20.Layer, pktOver20.AsOf)
	}

	pktOver15, err := screenerScanWithClock(context.Background(), clkToday, ScreenerScanInput{
		Expressions: []string{"turnover > 15"},
		Date:        "2026-11-20",
		Offline:     false,
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	raw15, err := pktOver15.JSON()
	if err != nil {
		t.Fatalf("packet schema check failed: %v", err)
	}
	if pktOver15.Status != contract.StatusOK || pktOver15.Layer != "frozen" || pktOver15.AsOf == nil || *pktOver15.AsOf != "2026-11-20 15:00:00" {
		t.Fatalf("expected frozen ok on 11-20 (16.25%% > 15%%), got status=%s layer=%s as_of=%v raw=%s",
			pktOver15.Status, pktOver15.Layer, pktOver15.AsOf, string(raw15))
	}
}

func TestCapabilityScreenerUnavailableCompliesWithC06(t *testing.T) {
	clk, _ := seedCapabilityTDXStore(t)
	// 本地仅 20 根日线，查询 30 日均线金叉 + 放量 -> 全市场 evaluable == 0，必须返回符合 C06 契约的 unavailable(data=null)
	pkt, err := screenerScanWithClock(context.Background(), clk, ScreenerScanInput{
		Expressions: []string{"cross(ma(close, 5), ma(close, 30)) and volume >= ma(volume, 30) * 1.5"},
		Date:        "2026-11-20",
		Offline:     true,
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("ScreenerScan failed: %v", err)
	}
	if pkt.Status != contract.StatusUnavailable || pkt.Data != nil {
		t.Fatalf("expected status=unavailable with data=null, got status=%s data=%+v", pkt.Status, pkt.Data)
	}
	if pkt.Errors["coverage"] == "" {
		t.Fatalf("expected diagnostic coverage error when evaluable=0, got errors=%+v", pkt.Errors)
	}
	raw, err := pkt.JSON()
	if err != nil {
		t.Fatalf("unavailable packet must pass C06 schema validation: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["data"] != nil {
		t.Fatalf("serialized C06 unavailable packet must have data=null, got %s", string(raw))
	}
}

func TestScreenerDraftStructured(t *testing.T) {
	spec := structuredScreenSpec()
	spec.SortExpr, spec.GroupBy = "close", "board"
	for _, tc := range []struct {
		name   string
		input  ScreenerDraftInput
		status string
		valid  bool
	}{
		{"valid", ScreenerDraftInput{Spec: &spec}, contract.StatusOK, true},
		{"invalid", ScreenerDraftInput{SpecJSON: `{"sortExpr":"bad_ident","groupBy":"wrong"}`}, contract.StatusOK, false},
		{"malformed", ScreenerDraftInput{SpecJSON: "{"}, contract.StatusUnavailable, false},
		{"null", ScreenerDraftInput{SpecJSON: "null"}, contract.StatusUnavailable, false},
		{"missing", ScreenerDraftInput{}, contract.StatusUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			packet, err := ScreenerDraft(t.Context(), tc.input)
			if err != nil || packet.Status != tc.status {
				t.Fatalf("draft = %+v, %v", packet, err)
			}
			if _, err := packet.JSON(); err != nil {
				t.Fatal(err)
			}
			if tc.status == contract.StatusUnavailable {
				if packet.Data != nil || packet.Errors["spec"] == "" {
					t.Fatalf("missing input diagnostic: %+v", packet)
				}
				return
			}
			state := packet.Data.CurrentState.(map[string]any)
			if state["valid"] != tc.valid || state["normalized"] == nil {
				t.Fatalf("draft state = %+v", state)
			}
			if tc.valid {
				blocks := packet.Data.Process.(map[string]any)["compiled_blocks"].([]screener.CompiledBlockPreview)
				if len(blocks) != 1 || blocks[0].BlockID != "consec_up_days" {
					t.Fatalf("block preview = %+v", blocks)
				}
			} else if packet.Errors["draft"] == "" || len(state["errors"].([]string)) != 2 {
				t.Fatalf("invalid draft lacks full diagnostics: %+v", packet)
			}
		})
	}
}

func structuredScreenSpec() screener.ScreenSpec {
	return screener.ScreenSpec{
		Scope:   screener.ScreenScope{Kind: "codes", Codes: []string{"600519.SH"}},
		Exclude: screener.ScreenExclusions{ExcludeBoards: []string{"创业板"}},
		RuleGroups: []screener.ScreenRuleGroup{
			{ID: "alternatives", Logic: "or", Enabled: true, Rules: []screener.ScreenRule{
				{ID: "streak", Field: "block", Value: "consec_up_days", Enabled: true},
				{ID: "low_price", Field: "price", Op: "<", Value: 0, Enabled: true},
			}},
		},
	}
}

func TestScreenerScanStructuredFunnelAndGroups(t *testing.T) {
	clk, dates := seedCapabilityTDXStore(t, "sz000001", "sz300001", "sz000002")
	useScreenerQuoteArchive(t, clk)
	day := dates[len(dates)-1]
	f64 := func(v float64) *float64 { return &v }
	archiveScreenerQuotes(t, day, []market.MarketSnapshotRow{
		{Code: "sh600519", Name: "贵州茅台", Industry: "食品", ListDate: "2001-08-27", Volume: f64(100)},
		{Code: "sz000001", Name: "平安银行", Industry: "银行", ListDate: "1991-04-03", Volume: f64(100)},
		{Code: "sz000002", Name: "上市日期缺失", Industry: "地产", Volume: f64(100)},
		{Code: "sz300001", Name: "创业板样本", ListDate: "2009-10-30", Volume: f64(100)},
	})
	calls := 0
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		calls++
		return nil, fmt.Errorf("unexpected online lookup")
	}))
	spec := structuredScreenSpec()
	spec.Rules = []screener.ScreenRule{{ID: "trend", Field: "pct_5d", Op: ">", Value: 0, Enabled: true}}
	spec.Exclude.ExcludeST = true
	spec.Exclude.ExcludeSuspended = true
	packet, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{
		Spec: &spec, Codes: []string{"000001.SZ,sz300001", "000002", "SH600519"},
		SortExpr: "close", SortDir: "asc", GroupBy: "industry",
		ExcludeNewDays: 60, Date: day, Offline: true, Limit: 1,
	})
	if err != nil || packet.Status != contract.StatusPartial || packet.Data == nil {
		t.Fatalf("scan = %+v, %v", packet, err)
	}
	if _, err := packet.JSON(); err != nil {
		t.Fatal(err)
	}
	state := packet.Data.CurrentState.(map[string]any)
	hits := state["hits"].([]screenerScanHit)
	if state["matched_count"] != 2 || state["unknown_count"] != 1 || len(hits) != 1 ||
		hits[0].Code != "sz000001" || hits[0].Industry != "银行" || hits[0].SortScore == nil || len(hits[0].Evidence) != 1 {
		t.Fatalf("unexpected results: %+v", state)
	}
	funnel := state["rule_funnel"].([]screener.RuleFunnelStat)
	counts := map[string]screener.RuleFunnelStat{}
	for _, step := range funnel {
		counts[step.ID] = step
	}
	if counts["scope_codes"].PassCount != 4 || counts["exclude_list_days"].UnknownCount != 1 ||
		counts["exclude_board"].MissCount != 1 || counts["trend"].PassCount != 2 ||
		counts["alternatives"].PassCount != 2 || counts["low_price"].PassCount != 0 {
		t.Fatalf("unexpected funnel: %+v", funnel)
	}
	wantUnknown := screener.ScreenerUnknownItem{
		Code: "sz000002", Name: "上市日期缺失", Stage: "prefilter", Field: "list_days",
		FieldLabel: "排除上市不足 60 天", Reason: "缺少上市日期（无法确认是否满 60 天）",
	}
	if items := state["unknown_items"].([]screener.ScreenerUnknownItem); !reflect.DeepEqual(items, []screener.ScreenerUnknownItem{wantUnknown}) ||
		!reflect.DeepEqual(counts["exclude_list_days"].UnknownSamples, items) {
		t.Fatalf("unknown details = %+v", items)
	}
	if got := state["groups"].([]screener.ScreenerGroupAggregate); len(got) != 2 || got[0].Count+got[1].Count != 2 {
		t.Fatalf("group aggregates must cover untruncated matches: %+v", got)
	}
	if calls != 0 {
		t.Fatalf("offline scan called a live provider %d times", calls)
	}
	for _, kind := range []string{"board", "group"} {
		spec.Scope = screener.ScreenScope{Kind: kind, Value: "id"}
		unsupported, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &spec, Offline: true})
		if err != nil || unsupported.Status != contract.StatusUnavailable || unsupported.Errors["scope"] == "" {
			t.Fatalf("scope %s requires an explicit list: %+v, %v", kind, unsupported, err)
		}
	}
}

func TestScreenerScanListingAgeFromHistoryAndReadOnlyDB(t *testing.T) {
	clk, dates := seedCapabilityTDXStore(t, "sz000002")
	day := dates[len(dates)-1]
	in := ScreenerScanInput{
		Spec: &screener.ScreenSpec{}, Codes: []string{"sz000002"}, Date: day, Offline: true,
		Expressions: []string{"close > 0"}, ExcludeNewDays: 20,
	}
	scan := func(wantMatch, wantUnknown int) {
		t.Helper()
		packet, err := screenerScanWithClock(t.Context(), clk, in)
		if err != nil || packet.Data == nil {
			t.Fatalf("scan: %+v, %v", packet, err)
		}
		state := packet.Data.CurrentState.(map[string]any)
		if state["matched_count"] != wantMatch || state["unknown_count"] != wantUnknown {
			t.Fatalf("unexpected listing-age decision: %+v", state)
		}
	}
	scan(1, 0) // 20 bars span 25 calendar days.
	in.ExcludeNewDays = 60
	scan(0, 1)

	path := filepath.Join(t.TempDir(), "stock.db")
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: path}))
	if err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("CREATE TABLE tushare_stock_basic (ts_code TEXT, list_date TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := dao.Exec("INSERT INTO tushare_stock_basic VALUES (?, ?)", "000002.SZ", "19910129").Error; err != nil {
		t.Fatal(err)
	}
	raw, err := dao.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	in.HistoryDB = path
	scan(1, 0)
}

func TestScreenerScanAuxiliaryPointInTime(t *testing.T) {
	clk, _ := seedCapabilityTDXStore(t, "sz000001", "bj920001")
	store := sources.Cache().Store
	var networkCalls int
	noNetwork := func(context.Context, string, string) ([]byte, error) {
		networkCalls++
		return nil, fmt.Errorf("unexpected online lookup")
	}
	fin := financials.NewResolver(clk, noNetwork, 0)
	t.Cleanup(financials.Use(fin))
	t.Cleanup(moneyflow.Use(moneyflow.NewResolver(clk, noNetwork, 0)))
	t.Cleanup(market.UseSourceGetter(noNetwork))

	roe := 20.0
	fillerROE := 10.0
	finRows := make([]financials.Row, 3000)
	for i := range finRows {
		finRows[i] = financials.Row{Code: fmt.Sprintf("sh68%04d", i), NoticeDate: "2026-10-30", ROE: &fillerROE}
	}
	copy(finRows, []financials.Row{
		{Code: "sh600519", NoticeDate: "2026-11-20", ROE: &roe},
		{Code: "bj920001", ROE: &roe},                                   // Snapshot is newer and this row has no disclosure date.
		{Code: "sz000001", NoticeDate: "2026-11-17", ROE: new(float64)}, // The future snapshot revised a previously disclosed value.
	})
	historicalRows := make([]financials.Row, len(finRows))
	for i := range historicalRows {
		historicalRows[i] = financials.Row{Code: fmt.Sprintf("sh68%04d", i), NoticeDate: "2026-10-30", ROE: &fillerROE}
	}
	historicalRows[0] = financials.Row{Code: "sz000001", NoticeDate: "2026-11-17", ROE: &roe}
	testkit.Put(t, store, resolve.Key{Dataset: financials.DatasetID, Date: "2026-11-18"}, financials.MarketSnapshot{
		AsOf: "2026-11-18", Rows: historicalRows,
	}, financials.SourceEastmoney, financials.Basis)
	raw, err := json.Marshal(financials.MarketSnapshot{AsOf: "2026-11-20", Rows: finRows})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), resolve.Record{
		Key: resolve.Key{Dataset: financials.DatasetID, Date: "2026-11-20"}, Payload: raw,
		Status: contract.StatusOK, Basis: financials.Basis, Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	netAmt := 1000.0
	moneyRows := make([]moneyflow.Row, 500)
	for i := range moneyRows {
		moneyRows[i] = moneyflow.Row{Code: fmt.Sprintf("sh68%04d", i), NetAmount: &netAmt, NetPct: &fillerROE}
	}
	moneyRows[0] = moneyflow.Row{Code: "sz000001", NetAmount: &netAmt, NetPct: &roe}
	raw, err = json.Marshal(moneyflow.MarketFlow{Date: "2026-11-20", Rows: moneyRows})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), resolve.Record{
		Key: resolve.Key{Dataset: moneyflow.DatasetID, Date: "2026-11-20"}, Payload: raw,
		Status: contract.StatusOK, Basis: moneyflow.Basis, Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}

	spec := screener.ScreenSpec{Rules: []screener.ScreenRule{{Field: "expr", Value: "roe >= 20", Enabled: true}}}
	packet, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{
		Spec: &spec, Date: "2026-11-18", Offline: true, SortExpr: "sina_net_pct",
	})
	if err != nil || packet.Status != contract.StatusPartial {
		t.Fatalf("historical scan = %+v, %v", packet, err)
	}
	state := packet.Data.CurrentState.(map[string]any)
	hits := state["hits"].([]screenerScanHit)
	if state["unknown_count"] != 2 || len(hits) != 1 || hits[0].Code != "sz000001" || hits[0].SortScore != nil {
		t.Fatalf("only disclosed same-period values may participate: %+v", state)
	}
	if networkCalls != 0 {
		t.Fatalf("offline datasets made %d network calls", networkCalls)
	}

	t.Cleanup(lhb.Use(lhb.NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "eastmoney") {
			return nil, fmt.Errorf("primary unavailable")
		}
		return []byte(`[{"metadata":{"pagecount":1},"data":[{"dqrq":"2026-11-20","zqdm":"000001","zqjc":"平安银行","cjje":"0.44","plyy":"日价格涨幅偏离值"}]}]`), nil
	}, 0)))
	spec.Rules = []screener.ScreenRule{{Field: "in_lhb", Op: "==", Value: true, Enabled: true}}
	for _, offline := range []bool{false, true} {
		packet, err = screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &spec, Date: "2026-11-20", Offline: offline})
		if err != nil || packet.Status != contract.StatusPartial {
			t.Fatalf("partial LHB scan (offline=%v) = %+v, %v", offline, packet, err)
		}
		state = packet.Data.CurrentState.(map[string]any)
		hits = state["hits"].([]screenerScanHit)
		if state["unknown_count"] != 2 || len(hits) != 1 || hits[0].Code != "sz000001" {
			t.Fatalf("uncovered LHB exchanges must stay unknown: %+v", state)
		}
	}
}

func TestScreenerStudyStructuredAndCapital(t *testing.T) {
	clk, dates := seedCapabilityTDXStore(t, "sz300001", "sz000001")
	spec := structuredScreenSpec()
	spec.Scope.Codes = append(spec.Scope.Codes, "sz300001")
	capitalCalls := 0
	t.Cleanup(sources.UseShareCapitalSeries(func(ctx context.Context, requested []string) (map[string]map[string]market.ShareCapital, error) {
		capitalCalls++
		if !resolve.Offline(ctx) || len(requested) != len(dates) {
			t.Errorf("unexpected share capital request: offline=%v dates=%v", resolve.Offline(ctx), requested)
		}
		caps := map[string]market.ShareCapital{}
		for _, day := range requested {
			caps[day] = market.ShareCapital{Float: 1e6, Total: 2e6}
		}
		return map[string]map[string]market.ShareCapital{"sh600519": caps}, nil
	}))
	in := ScreenerStudyInput{
		Spec: &spec, Expressions: []string{"turnover > 0 and float_mv > 0"},
		StartDate: "2026-11-12", EndDate: "2026-11-12", Horizons: []int{1},
	}
	packet, err := screenerStudyWithClock(t.Context(), clk, in)
	if err != nil || packet.Status != contract.StatusOK || capitalCalls != 1 {
		t.Fatalf("structured study = %+v, err=%v, capital calls=%d", packet, err, capitalCalls)
	}
	raw, err := packet.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Data struct {
			Evidence struct {
				Hits []screener.StudyHit `json:"hits"`
			} `json:"evidence"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if hits := parsed.Data.Evidence.Hits; len(hits) != 1 || hits[0].Code != "sh600519" {
		t.Fatalf("study did not apply the code and board filters: %s", raw)
	}
	in.Expressions = []string{"pe_ttm > 0"}
	packet, err = screenerStudyWithClock(t.Context(), clk, in)
	if err != nil || packet.Status != contract.StatusUnavailable || packet.Errors["spec"] == "" || capitalCalls != 1 {
		t.Fatalf("snapshot-only validation should stop before loading capital: %+v, %v", packet, err)
	}

	// The standalone CLI has no desktop GBBQ hook. It can use dated,
	// settled quotes, including when the latest snapshot postdates the signal.
	t.Cleanup(sources.UseShareCapitalSeries(nil))
	useScreenerQuoteArchive(t, clk)
	price, pe, volume, turnover, floatMV, totalMV := 12.0, 15.0, 1000.0, 10.0, 12e6, 24e6
	row := market.MarketSnapshotRow{
		Code: "sh600519", Price: &price, Open: &price, High: &price, Low: &price, PE: &pe, Volume: &volume, Turnover: &turnover, FloatMV: &floatMV, TotalMV: &totalMV,
	}
	row12 := row
	row12.AsOf = "2026-11-12 15:00:00"
	row20 := row
	row20.AsOf = "2026-11-20 15:00:00"
	archiveScreenerQuotes(t, "2026-11-12", []market.MarketSnapshotRow{row12})
	archiveScreenerQuotes(t, "2026-11-20", []market.MarketSnapshotRow{row20})
	in.Expressions = []string{"turnover > 0 and total_mv > 0"}
	packet, err = screenerStudyWithClock(t.Context(), clk, in)
	if err != nil || packet.Status != contract.StatusOK || packet.Data.CurrentState.(map[string]any)["raw_signals"] != 1 {
		t.Fatalf("standalone study with a same-day capital archive = %+v, %v", packet, err)
	}
	in.StartDate, in.EndDate = "2026-11-11", "2026-11-11"
	packet, err = screenerStudyWithClock(t.Context(), clk, in)
	if err != nil || packet.Status != contract.StatusUnavailable || packet.Data != nil || packet.Errors["share_capital"] == "" {
		t.Fatalf("missing share capital must return unavailable (not empty zero signals): %+v, %v", packet, err)
	}

	// 部分日期缺股本（2026-11-11 缺、2026-11-12 有）必须返回 partial 并附 share_capital 诊断
	in.StartDate, in.EndDate = "2026-11-11", "2026-11-12"
	packet, err = screenerStudyWithClock(t.Context(), clk, in)
	if err != nil || packet.Status != contract.StatusPartial || packet.Errors["share_capital"] == "" || packet.Data == nil {
		t.Fatalf("partial share capital coverage must return partial: %+v, %v", packet, err)
	}
}

func useScreenerQuoteArchive(t *testing.T, clk resolve.Clock) {
	t.Helper()
	r := quotes.NewResolver(clk, sources.Cache().Store, func(ctx context.Context) ([]market.UniverseSecurity, string, error) {
		if !resolve.Offline(ctx) {
			t.Error("quote archive lookup must stay offline")
		}
		return nil, "", resolve.ErrNotCached
	}, nil)
	t.Cleanup(quotes.Use(r))
}

func archiveScreenerQuotes(t *testing.T, day string, rows []market.MarketSnapshotRow) {
	t.Helper()
	asOf := postCloseAsOf(day)
	for i := range rows {
		if rows[i].ChangePct == nil {
			value := 0.5
			rows[i].ChangePct = &value
		}
	}
	raw, err := json.Marshal(market.MarketQuotes{AsOf: asOf, Rows: rows, Provider: quotes.SourceTencent, Universe: len(rows)})
	if err != nil {
		t.Fatal(err)
	}
	if err := sources.Cache().Store.Put(t.Context(), resolve.Record{
		Key: resolve.Key{Dataset: quotes.DatasetID, Date: day}, Payload: raw, Status: contract.StatusOK,
		Provider: quotes.SourceTencent, Basis: quotes.Basis, AsOf: asOf, Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestScreenerScanSettledPoolScopes(t *testing.T) {
	clk, _ := seedCapabilityTDXStore(t, "sz000001")
	day := "2026-11-20"
	t.Cleanup(pools.Use(pools.NewResolver(clk, func(context.Context, string, string) ([]byte, error) {
		t.Error("offline scan must not call a pool provider")
		return nil, fmt.Errorf("offline")
	}, 0)))
	poolRows := []market.PoolStock{{Code: "sz000001", Name: "平安银行"}}
	raw, err := json.Marshal(market.PoolSnapshot{
		Date: "20261120", ZT: poolRows, DT: poolRows, ZB: poolRows, YZT: poolRows,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sources.Cache().Store.Put(t.Context(), resolve.Record{
		Key: resolve.Key{Dataset: screener.DatasetPools, Date: day}, Payload: raw,
		Status: contract.StatusOK, Basis: pools.Basis, Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	// zb/yzt 由同日定稿四池判定
	for _, kind := range []string{"zb", "yzt"} {
		spec := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "pool", Value: kind}}
		packet, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &spec, Date: day, Offline: true})
		if err != nil || packet.Status != contract.StatusOK {
			t.Fatalf("pool %s: %+v, %v", kind, packet, err)
		}
		state := packet.Data.CurrentState.(map[string]any)
		hits := state["hits"].([]screenerScanHit)
		funnel := state["rule_funnel"].([]screener.RuleFunnelStat)
		if len(hits) != 1 || hits[0].Code != "sz000001" || funnel[0].MissCount != 1 {
			t.Fatalf("pool %s did not restrict membership: %+v", kind, state)
		}
	}

	// zt/dt 优先由目标日 TDX 盘后包涨跌停事实确立：2026-11-12 缺少同日四池归档时，sh600519 与 sz000001 两只涨停股均须命中
	ztSpec := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "pool", Value: "zt"}}
	ztPacket, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &ztSpec, Date: "2026-11-12", Offline: true})
	if err != nil || ztPacket.Status != contract.StatusOK || ztPacket.Data == nil {
		t.Fatalf("settled TDX pool=zt without pool archive must succeed: %+v, %v", ztPacket, err)
	}
	ztHits := ztPacket.Data.CurrentState.(map[string]any)["hits"].([]screenerScanHit)
	if len(ztHits) != 2 {
		t.Fatalf("settled TDX pool=zt hits = %+v", ztHits)
	}
}

func TestScreenerScanExactThresholdRoundingAndBOM(t *testing.T) {
	// 1. UTF-8 BOM 兼容
	bomPacket, err := ScreenerDraft(t.Context(), ScreenerDraftInput{SpecJSON: "\uFEFF{\"name\":\"BOM测试\"}"})
	if err != nil || bomPacket.Status != contract.StatusOK {
		t.Fatalf("BOM spec_json should parse cleanly: %+v, %v", bomPacket, err)
	}

	// 2. 昨收 20.01、收盘 21.01 实际涨幅 4.9975% < 5%，不得因先舍入为 5.00% 而误命中 change_pct >= 5
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	day := "2026-11-20"
	sources.TDXFetch = func(_ context.Context, d string) ([]market.TDXDailyRow, error) {
		if d != day {
			return nil, fmt.Errorf("missing day %s", d)
		}
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "边界股", Open: 20.01, High: 21.01, Low: 20.01, Close: 21.01, PrevClose: 20.01, Volume: 100000, AmountYuan: 21010000},
		}, nil
	}
	if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
		t.Fatal(err)
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-20 20:00"), testkit.Calendar{})
	spec := screener.ScreenSpec{
		Rules: []screener.ScreenRule{{ID: "r5", Field: "change_pct", Op: ">=", Value: 5, Enabled: true}},
	}
	packet, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &spec, Date: day, Offline: true})
	if err != nil || packet.Status != contract.StatusEmpty {
		t.Fatalf("4.9975%% must NOT match change_pct >= 5 due to premature rounding: %+v, %v", packet, err)
	}

	// 3. 微涨 400.00 -> 400.01 (+0.0025%) 在分组聚合中必须计入上涨 UpCount=1 而非舍入成 0.00 平盘
	sources.TDXFetch = func(_ context.Context, d string) ([]market.TDXDailyRow, error) {
		if d != day {
			return nil, fmt.Errorf("missing day %s", d)
		}
		return []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600519", Name: "高价微涨", Open: 400.00, High: 400.01, Low: 400.00, Close: 400.01, PrevClose: 400.00, Volume: 1000, AmountYuan: 40001000},
			{Date: day, Market: "sz", Code: "000001", Name: "有股本他股", Open: 10.00, High: 10.00, Low: 10.00, Close: 10.00, PrevClose: 10.00, Volume: 1000, AmountYuan: 1000000},
		}, nil
	}
	store2 := resolve.NewMemStore()
	t.Cleanup(sources.Use(store2))
	if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
		t.Fatal(err)
	}
	grpSpec := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}}, GroupBy: "board"}
	grpPkt, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &grpSpec, Date: day, Offline: true})
	if err != nil || grpPkt.Status != contract.StatusOK {
		t.Fatalf("micro-gain group scan failed: %+v, %v", grpPkt, err)
	}
	groups := grpPkt.Data.CurrentState.(map[string]any)["groups"].([]screener.ScreenerGroupAggregate)
	if len(groups) != 1 || groups[0].UpCount != 1 || groups[0].FlatCount != 0 {
		t.Fatalf("400.00->400.01 must count as UpCount=1 in group aggregate, got %+v", groups)
	}

	// 4. 短历史(<20日)+本股缺股本(同面板他股有股本)+混合长窗口 OR 公式：唯一缺口是股本，必须报 unavailable + share_capital 而非 empty
	t.Cleanup(sources.UseShareCapitalSeries(func(_ context.Context, dates []string) (map[string]map[string]market.ShareCapital, error) {
		return map[string]map[string]market.ShareCapital{
			"sz000001": {day: {Float: 1e7, Total: 2e7}},
		}, nil
	}))
	studySpec := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{
			{ID: "t1", Field: "expr", Op: "eval", Value: "turnover > 2", Enabled: true},
			{ID: "t2", Field: "expr", Op: "eval", Value: "close > 20 or ma(close, 20) > 10", Enabled: true},
		},
	}
	studyPkt, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{Spec: &studySpec, StartDate: day, EndDate: day})
	if err != nil || studyPkt.Status != contract.StatusUnavailable || studyPkt.Errors["share_capital"] == "" {
		t.Fatalf("short-history missing share capital must return unavailable (not empty): %+v, %v", studyPkt, err)
	}
}

func TestScreenerCapabilityCustomAndIndicatorFields(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })

	// 准备 25 个工作日确定性日线，足以预热 boxz_width_pct(16) 与 custom.demo_cap.out1
	days := make([]string, 0, 25)
	rowsByDay := make(map[string][]market.TDXDailyRow, 25)
	prev := 10.0
	for cur := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC); len(days) < 25; cur = cur.AddDate(0, 0, 1) {
		if cur.Weekday() == time.Saturday || cur.Weekday() == time.Sunday {
			continue
		}
		d := cur.Format("2006-01-02")
		days = append(days, d)
		c := prev + 0.2
		rowsByDay[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "能力测试股", Open: prev, High: c + 0.1, Low: prev - 0.1, Close: c, PrevClose: prev, Volume: 100000, AmountYuan: c * 1e7},
		}
		prev = c
	}
	sources.TDXFetch = func(_ context.Context, d string) ([]market.TDXDailyRow, error) {
		if rows, ok := rowsByDay[d]; ok {
			return rows, nil
		}
		return nil, fmt.Errorf("missing %s", d)
	}
	for _, d := range days {
		if _, err := sources.TDXDay(t.Context(), d, true); err != nil {
			t.Fatal(err)
		}
	}

	// 写入临时 custom-indicators.json 并指向 capability 只读读取器
	customFile := filepath.Join(t.TempDir(), "custom-indicators.json")
	doc := map[string]any{
		"version": 1,
		"indicators": []screener.CustomIndicatorSpec{
			{
				ID:   "demo_cap",
				Name: "能力测试指标",
				Abbr: "DCAP",
				Kind: "pane",
				Outputs: []screener.CustomIndicatorOutput{
					{Key: "out1", Label: "收盘线", Expression: "close", Type: "line", Color: "accent"},
				},
				Glossary: screener.TermGlossary{Origin: screener.GlossaryOriginCustom, Summary: "返回收盘价用于测试"},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(customFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	oldOverride := customIndicatorsPathOverride
	customIndicatorsPathOverride = customFile
	t.Cleanup(func() { customIndicatorsPathOverride = oldOverride })

	lastDay := days[len(days)-1]
	clk := testkit.ResolveClock(testkit.At(lastDay+" 20:00"), testkit.Calendar{})
	spec := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{
			{ID: "r_custom", Field: "custom.demo_cap.out1", Op: ">", Value: 0, Enabled: true},
			{ID: "r_boxz", Field: "boxz_width_pct", Op: ">=", Value: 0, Enabled: true},
		},
	}

	// 1. Draft 校验必须识别 custom.demo_cap.out1 与 boxz_width_pct 且 HistoryCompatible=true
	draftPkt, err := ScreenerDraft(t.Context(), ScreenerDraftInput{Spec: &spec})
	if err != nil || draftPkt.Status != contract.StatusOK {
		t.Fatalf("ScreenerDraft failed: %+v, %v", draftPkt, err)
	}
	draftState := draftPkt.Data.CurrentState.(map[string]any)
	if draftState["valid"] != true || draftState["history_compatible"] != true {
		t.Fatalf("ScreenerDraft expected valid & history_compatible: %+v", draftState)
	}

	// 2. MCP/CLI Scan 必须真实求值并命中（绝非 Unknown）
	scanPkt, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &spec, Date: lastDay, Offline: true})
	if err != nil || (scanPkt.Status != contract.StatusOK && scanPkt.Status != contract.StatusPartial) {
		t.Fatalf("ScreenerScan custom+boxz failed: %+v, %v", scanPkt, err)
	}
	scanState := scanPkt.Data.CurrentState.(map[string]any)
	if scanState["matched_count"] != 1 || scanState["unknown_count"] != 0 {
		t.Fatalf("ScreenerScan custom+boxz expected matched=1 unknown=0, got %+v", scanState)
	}

	// 3. MCP/CLI Study 必须真实求值并命中
	studyPkt, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{Spec: &spec, StartDate: lastDay, EndDate: lastDay})
	if err != nil || (studyPkt.Status != contract.StatusOK && studyPkt.Status != contract.StatusPartial) {
		t.Fatalf("ScreenerStudy custom+boxz failed: %+v, %v", studyPkt, err)
	}
	studyState := studyPkt.Data.CurrentState.(map[string]any)
	if studyState["raw_signals"] != 1 {
		t.Fatalf("ScreenerStudy custom+boxz expected raw_signals=1, got %+v", studyState)
	}
}

func TestScreenerCapabilityShareCapitalAndRecursionParity(t *testing.T) {
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })

	// 准备 310 个工作日日线与完整逐日股本，通过两个公开入口核验同日一致性
	days := make([]string, 0, 310)
	rowsByDay := make(map[string][]market.TDXDailyRow, 310)
	capByDay := make(map[string]market.ShareCapital, 310)
	prev := 10.0
	for cur := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC); len(days) < 310; cur = cur.AddDate(0, 0, 1) {
		if cur.Weekday() == time.Saturday || cur.Weekday() == time.Sunday {
			continue
		}
		d := cur.Format("2006-01-02")
		days = append(days, d)
		c := prev + 0.05 + 0.02*math.Sin(float64(len(days))*0.3)
		rowsByDay[d] = []market.TDXDailyRow{
			{Date: d, Market: "sh", Code: "600519", Name: "股本一致测试", Open: prev, High: c + 0.1, Low: prev - 0.1, Close: c, PrevClose: prev, Volume: 200000, AmountYuan: c * 2e7},
		}
		capByDay[d] = market.ShareCapital{Float: 1e7, Total: 2e7}
		prev = c
	}
	sources.TDXFetch = func(_ context.Context, d string) ([]market.TDXDailyRow, error) {
		if rows, ok := rowsByDay[d]; ok {
			return rows, nil
		}
		return nil, fmt.Errorf("missing %s", d)
	}
	for _, d := range days {
		if _, err := sources.TDXDay(t.Context(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(sources.UseShareCapitalSeries(func(_ context.Context, reqDates []string) (map[string]map[string]market.ShareCapital, error) {
		m := make(map[string]market.ShareCapital, len(reqDates))
		for _, d := range reqDates {
			if sc, ok := capByDay[d]; ok {
				m[d] = sc
			}
		}
		return map[string]map[string]market.ShareCapital{"sh600519": m}, nil
	}))

	lastDay := days[len(days)-1]
	clk := testkit.ResolveClock(testkit.At(lastDay+" 20:00"), testkit.Calendar{})

	// 1. 需连续 52 日历史换手的 fish_level >= 0：扫描必须给面板挂载逐日股本并可判定（绝非 Unknown），且与回放同日一致
	fishSpec := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{{ID: "r_fish", Field: "fish_level", Op: ">=", Value: 0, Enabled: true}},
	}
	fishScan, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &fishSpec, Date: lastDay, Offline: true})
	if err != nil || fishScan.Data == nil {
		t.Fatalf("fish_level scan failed: %+v, %v", fishScan, err)
	}
	fishScanState := fishScan.Data.CurrentState.(map[string]any)
	if fishScanState["unknown_count"] != 0 || fishScanState["evaluable_count"] != 1 {
		t.Fatalf("fish_level scan must attach daily ShareCapital and evaluate without Unknown: %+v", fishScanState)
	}
	fishStudy, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{Spec: &fishSpec, StartDate: lastDay, EndDate: lastDay})
	if err != nil || fishStudy.Data == nil {
		t.Fatalf("fish_level study failed: %+v, %v", fishStudy, err)
	}
	fishStudyState := fishStudy.Data.CurrentState.(map[string]any)
	if fishStudyState["unknown_pairs"] != 0 || fishScanState["matched_count"] != fishStudyState["raw_signals"] {
		t.Fatalf("fish_level scan vs study mismatch: scan=%+v study=%+v", fishScanState, fishStudyState)
	}

	// 2. 310 日归档下单独运行 count(close>0, 0) > 250：扫描与默认回放均须判未命中（0 vs 0），且加 sortExpr=ma(close, 280) 不改变命中结果
	countSpec := screener.ScreenSpec{
		Scope: screener.ScreenScope{Kind: "codes", Codes: []string{"sh600519"}},
		Rules: []screener.ScreenRule{{ID: "r_cnt", Field: "expr", Op: "eval", Value: "count(close > 0, 0) > 250", Enabled: true}},
	}
	countScan, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &countSpec, Date: lastDay, Offline: true})
	if err != nil || countScan.Data == nil {
		t.Fatalf("count scan failed: %+v, %v", countScan, err)
	}
	countStudy, err := screenerStudyWithClock(t.Context(), clk, ScreenerStudyInput{Spec: &countSpec, StartDate: lastDay, EndDate: lastDay})
	if err != nil || countStudy.Data == nil {
		t.Fatalf("count study failed: %+v, %v", countStudy, err)
	}
	countScanWithSort, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Spec: &countSpec, SortExpr: "ma(close, 280)", Date: lastDay, Offline: true})
	if err != nil || countScanWithSort.Data == nil {
		t.Fatalf("count scan with sortExpr failed: %+v, %v", countScanWithSort, err)
	}
	s1 := countScan.Data.CurrentState.(map[string]any)["matched_count"]
	s2 := countStudy.Data.CurrentState.(map[string]any)["raw_signals"]
	s3 := countScanWithSort.Data.CurrentState.(map[string]any)["matched_count"]
	if s1 != 0 || s2 != 0 || s3 != 0 {
		t.Fatalf("count(close>0,0)>250 parity mismatch on 310-day archive: scan=%v study=%v scanWithSort=%v (want all 0)", s1, s2, s3)
	}
}

func TestScreenerScanWhereDeterministic(t *testing.T) {
	clk, dates := seedCapabilityTDXStore(t, "sz000001", "sz300001")
	day := dates[len(dates)-1]
	calls := 0
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		calls++
		return nil, fmt.Errorf("unexpected online lookup")
	}))
	leaf := func(id, field, op string, value any) screener.ScreenRuleNode {
		return screener.ScreenRuleNode{ID: id, Kind: screener.RuleNodeLeaf, Enabled: true,
			Rule: &screener.ScreenRule{Field: field, Op: op, Value: value}}
	}
	spec := screener.ScreenSpec{
		Rules: []screener.ScreenRule{{Field: "price", Op: "<", Value: 0, Enabled: true}},
		Where: &screener.ScreenRuleNode{ID: "root", Kind: screener.RuleNodeAny, Enabled: true, Children: []screener.ScreenRuleNode{
			{ID: "high", Kind: screener.RuleNodeAll, Enabled: true, Children: []screener.ScreenRuleNode{
				leaf("a", "price", ">=", 10), leaf("b", "expr", "eval", "volume > 0"),
			}},
			{ID: "medium", Kind: screener.RuleNodeAll, Enabled: true, Children: []screener.ScreenRuleNode{
				leaf("c", "price", "<=", 8), leaf("d", "expr", "eval", "close > 5"),
			}},
			{ID: "off", Kind: screener.RuleNodeAll, Children: []screener.ScreenRuleNode{
				leaf("never", "roe", ">", 0),
			}},
		}},
	}
	scan := func(input ScreenerScanInput) (state map[string]any) {
		t.Helper()
		input.Date, input.Offline = day, true
		pkt, err := screenerScanWithClock(t.Context(), clk, input)
		if err != nil || pkt.Status != contract.StatusOK || pkt.Data == nil {
			t.Fatalf("nested scan failed: %+v / %v", pkt, err)
		}
		if _, err := pkt.JSON(); err != nil {
			t.Fatal(err)
		}
		return pkt.Data.CurrentState.(map[string]any)
	}
	first := scan(ScreenerScanInput{Spec: &spec, Codes: []string{"600519", "000001", "300001"}})
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	second := scan(ScreenerScanInput{SpecJSON: string(raw), Codes: []string{"300001", "600519", "000001", "600519"}})
	for _, key := range []string{"hits", "rule_funnel", "matched_count", "unknown_count"} {
		if !reflect.DeepEqual(first[key], second[key]) {
			t.Fatalf("scan depends on input encoding/order for %s: %v vs %v", key, first[key], second[key])
		}
	}
	rows := first["hits"].([]screenerScanHit)
	if first["matched_count"] != 2 || first["unknown_count"] != 0 || len(rows) != 2 ||
		rows[0].Code != "sh600519" || rows[1].Code != "sz000001" ||
		len(rows[0].Evidence) != 1 || rows[0].Evidence[0].RuleID != "b" ||
		len(rows[1].Evidence) != 1 || rows[1].Evidence[0].RuleID != "d" {
		t.Fatalf("wrong hits or evidence: %+v", rows)
	}
	stats := map[string]screener.RuleFunnelStat{}
	for _, stat := range first["rule_funnel"].([]screener.RuleFunnelStat) {
		stats[stat.ID] = stat
	}
	if stats["root"].PassCount != 2 || stats["root"].AfterCount != 2 || stats["root"].BeforeCount != 3 ||
		stats["d"].ParentID != "medium" || stats["d"].Depth != 2 || stats["d"].NodeKind != screener.RuleNodeLeaf || stats["never"].ID != "" {
		t.Fatalf("unexpected tree funnel: %+v", stats)
	}
	combined := scan(ScreenerScanInput{Spec: &spec, Expressions: []string{"close > 8"}})
	if combined["matched_count"] != 1 || combined["hits"].([]screenerScanHit)[0].Code != "sh600519" || spec.Where.ID != "root" || calls != 0 {
		t.Fatalf("additional formulas must intersect Where without online reads or mutation: %+v, calls=%d", combined, calls)
	}
}

func TestScreenerParallelScanCollectsBeijingUnknownFields(t *testing.T) {
	const day, count = "2026-11-20", 319
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	candidates := make([]screenerCandidate, count)
	for i := range candidates {
		code := fmt.Sprintf("bj%06d", 920001+i)
		candidates[i] = screenerCandidate{
			hit: screenerScanHit{Code: code, SignalDate: day}, present: true,
			series: screener.NewSeriesFromBars(code, []screener.BarInput{{Date: day, Close: 10, Turnover: math.NaN()}}),
		}
	}
	draft := screener.ScreenSpecDraftValidation{Normalized: screener.ScreenSpec{Rules: []screener.ScreenRule{
		{ID: "expr", Enabled: true, Field: "expr", Op: "eval", Value: "turnover > 2"},
		{ID: "scalar", Enabled: true, Field: "roe", Op: ">", Value: 0},
	}}}
	_, _, _, _, unknown, fields, _ := evaluateScreenerScan(candidates, draft, "", screenerScanData{}, nil, 1)
	if unknown != count || !reflect.DeepEqual(fields, map[string]bool{"turnover": true, "roe": true}) {
		t.Fatalf("unknown=%d, Beijing fields=%v", unknown, fields)
	}
}

func TestScreenerChipProfitScanNeedsShareCapital(t *testing.T) {
	for _, spec := range []screener.ScreenSpec{
		{Rules: []screener.ScreenRule{{Field: "chip_profit_ratio", Op: ">=", Value: 20, Enabled: true}}},
		{SortBy: "chip_profit_ratio"},
		{SortExpr: "chip_profit_ratio"},
	} {
		draft := screener.ValidateDraftWithCustom(spec, nil)
		_, bars, _, shareCapital := screenerScanDatasets(draft, nil)
		if !draft.Valid || bars <= 1 || !shareCapital {
			t.Errorf("chip profit plan: valid=%v bars=%d shareCapital=%v spec=%+v", draft.Valid, bars, shareCapital, spec)
		}
	}
}

func TestScreenerSealBreaksUsesOnlyLimitUpPool(t *testing.T) {
	const code = "sh600519"
	failed, sealed := 8, 2
	data := screenerScanData{pools: map[string]map[string]market.PoolStock{"zb": {code: {SealBreaks: &failed}}}}
	candidate := screenerCandidate{hit: screenerScanHit{Code: code}, numbers: map[string]float64{}, strings: map[string]string{}}
	candidate.applyAux(data, "2026-11-23")
	if _, ok := candidate.numbers["seal_breaks"]; ok {
		t.Fatal("failed limit-up row supplied final seal breaks")
	}
	data.pools["zt"] = map[string]market.PoolStock{code: {SealBreaks: &sealed}}
	candidate.applyAux(data, "2026-11-23")
	if got := candidate.numbers["seal_breaks"]; got != 2 {
		t.Fatalf("limit-up seal breaks=%v", got)
	}
}

func TestDynamicBoardsReportsCorruptState(t *testing.T) {
	const goodState = `{"members":{"sh600519":{"code":"sh600519","name":"Sample"}},"recentEvents":[{"id":"entry","boardId":"good","kind":"enter","at":"2026-11-20 15:05:00"}]}`
	const badState = `{"members":[]}`
	for _, tc := range []struct {
		name      string
		goodState string
		badState  string
		boardID   string
		status    string
		good      bool
		broken    []string
	}{
		{name: "normal", goodState: goodState, badState: goodState, status: contract.StatusOK, good: true},
		{name: "one corrupt", goodState: goodState, badState: badState, status: contract.StatusPartial, good: true, broken: []string{"bad"}},
		{name: "filter to corrupt board", goodState: goodState, badState: badState, boardID: "bad", status: contract.StatusUnavailable, broken: []string{"bad"}},
		{name: "all corrupt", goodState: badState, badState: badState, status: contract.StatusUnavailable, broken: []string{"good", "bad"}},
		{name: "filter to intact board", goodState: goodState, badState: badState, boardID: "good", status: contract.StatusOK, good: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dynamic-boards.json")
			raw := fmt.Sprintf(`{"version":1,"boards":[{"id":"good"},{"id":"bad"}],"states":{"good":%s,"bad":%s}}`, tc.goodState, tc.badState)
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := DynamicBoards(context.Background(), DynamicBoardsInput{BoardsFile: path, BoardID: tc.boardID})
			if err != nil {
				t.Fatal(err)
			}
			if p.Status != tc.status {
				t.Fatalf("status = %s, errors = %v; want %s", p.Status, p.Errors, tc.status)
			}
			if len(p.Errors) != len(tc.broken) || len(p.Issues) != len(tc.broken) {
				t.Fatalf("errors = %v, issues = %v; want diagnostics for %v", p.Errors, p.Issues, tc.broken)
			}
			for i, id := range tc.broken {
				issue := p.Issues[i]
				if p.Errors["board_state:"+id] == "" || issue.Severity != contract.SeverityError ||
					!strings.Contains(issue.Detail, " "+id+" ") {
					t.Fatalf("missing evidence for board %s: errors = %v, issues = %v", id, p.Errors, p.Issues)
				}
			}
			payload, err := p.JSON()
			if err != nil {
				t.Fatal(err)
			}
			if !tc.good {
				if p.Data != nil {
					t.Fatalf("unavailable packet exposed a data payload: %s", payload)
				}
				return
			}
			if p.Data == nil || len(p.Data.Gaps) != len(tc.broken) {
				t.Fatalf("want data with a gap for each of %v: %s", tc.broken, payload)
			}
			for i, issue := range p.Issues {
				if p.Data.Gaps[i] != issue.Detail {
					t.Fatalf("gap does not match issue %v: %s", issue, payload)
				}
			}
			var wire struct {
				Data struct {
					CurrentState struct {
						Boards []struct {
							Spec  screener.ScreenSpec
							State struct {
								MemberCount int `json:"member_count"`
								Members     map[string]screener.DynamicBoardMember
							}
						}
					} `json:"current_state"`
					Process struct {
						Events []screener.DynamicBoardEvent `json:"recent_events"`
					}
				}
			}
			if err := json.Unmarshal(payload, &wire); err != nil {
				t.Fatal(err)
			}
			items := wire.Data.CurrentState.Boards
			wantCount := 1
			if tc.name == "normal" {
				wantCount = 2
			}
			if len(items) != wantCount || items[0].Spec.ID != "good" ||
				items[0].State.MemberCount != 1 || items[0].State.Members["sh600519"].Code != "sh600519" ||
				len(wire.Data.Process.Events) != wantCount || wire.Data.Process.Events[0].ID != "entry" {
				t.Fatalf("intact board lost its state or event: %s", payload)
			}
		})
	}
}
