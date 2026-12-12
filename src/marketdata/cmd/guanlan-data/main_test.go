package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const startupDiagnostic = "guanlan-data test startup diagnostic"

func TestMarketEgressCLIStartup(t *testing.T) {
	if command := os.Getenv("GUANLAN_EGRESS_TEST_COMMAND"); command != "" {
		// Exercise startup without querying a market provider.
		_ = run(t.Context(), []string{command, "--help"}, &bytes.Buffer{}, &bytes.Buffer{})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := market.SourceJSONGet(ctx, "https://push2.eastmoney.com/", "")
		if err == nil || !strings.Contains(err.Error(), "market-egress.json") {
			t.Fatalf("%s did not block push2 after invalid config: %v", command, err)
		}
		canceled, stop := context.WithCancel(t.Context())
		stop()
		_, err = market.SourceJSONGet(canceled, "https://data.eastmoney.com/dataapi/bkzj/getbkzj", "")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s did not let getbkzj reach the transport: %v", command, err)
		}
		if body, err := market.SourceJSONGet(t.Context(), os.Getenv("GUANLAN_EGRESS_TEST_TARGET"), ""); err != nil || string(body) != "{}" {
			t.Fatalf("%s blocked an unrelated domain: %s, %v", command, body, err)
		}
		return
	}
	var calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte("{}"))
	}))
	defer target.Close()
	root, dir := t.TempDir(), useProductConfigDir(t)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "market-egress.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GUANLAN_EGRESS_TEST_TARGET", target.URL)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	commands := []string{"board-members", "pool-snapshot", "board-rank", "stock-quote", "mcp", "pools-probe", "index-probe", "breadth-probe"}
	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			t.Setenv("GUANLAN_EGRESS_TEST_COMMAND", command)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestMarketEgressCLIStartup$")
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("startup: %v\n%s", err, out)
			}
		})
	}
	if calls.Load() != int32(len(commands)) {
		t.Errorf("malformed config allowed %d/%d unrelated requests", calls.Load(), len(commands))
	}
}

type offlineQuoteTransport struct{}

func (offlineQuoteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusServiceUnavailable,
		Header:     make(http.Header),
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

func TestChildGuanlanData(t *testing.T) {
	if os.Getenv("GUANLAN_DATA_TEST_CHILD") != "1" {
		return
	}
	if os.Getenv("GUANLAN_DATA_TEST_OFFLINE_SOURCES") == "1" {
		// Log before main so the test also catches diagnostics emitted during startup.
		logger.SugaredLogger.Warn(startupDiagnostic)
		// JSON 与直连文本报价都返回固定故障，避免在线行情和缓存破坏逐字段对账。
		transport := offlineQuoteTransport{}
		restoreSource := market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
			return nil, errors.New("测试：在线源离线")
		}, transport)
		t.Cleanup(restoreSource)
		// StockQuote 使用默认 HTTP 客户端；只在这个测试子进程替换。
		oldTransport := http.DefaultClient.Transport
		http.DefaultClient.Transport = transport
		t.Cleanup(func() { http.DefaultClient.Transport = oldTransport })
		// CLI 每次是新进程、熔断从空状态开始；MCP 服务是同一个长驻子进程，离线失败会累积到打开熔断。
		// 两边要从同一状态比，就让离线子进程的熔断永不打开。
		breaker := resolve.NewBreaker()
		breaker.Threshold = math.MaxInt
		resolve.DefaultBreaker = breaker
	}
	if os.Getenv("GUANLAN_DATA_TEST_FIXED_CALENDAR") == "1" {
		market.TradingDayLookup = func(day time.Time) (bool, string, error) {
			weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
			return !weekend, "", nil
		}
		market.ClearCalendarFailure()
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{os.Args[0]}, os.Args[i+1:]...)
			main()
			os.Exit(0)
		}
	}
	os.Exit(2)
}

func TestMCPAndCLIUseTheSamePackets(t *testing.T) {
	t.Setenv("GUANLAN_DATA_TEST_FIXED_CALENDAR", "1")
	t.Setenv("GUANLAN_DATA_TEST_OFFLINE_SOURCES", "1")
	emptyDir := t.TempDir()
	t.Setenv("GO_STOCK_ROOT_DIR", emptyDir)
	t.Setenv(contract.ContractsDirEnv, "")
	t.Setenv("GUANLAN_DATA_TEST_CHILD", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := func(args ...string) *exec.Cmd {
		command := exec.CommandContext(t.Context(), executable, append([]string{"-test.run=^TestChildGuanlanData$", "--"}, args...)...)
		command.Dir = emptyDir
		return command
	}
	poolClock := resolve.SystemClock()
	poolClock.Calendar = testkit.Calendar{}
	poolDay, err := poolClock.PrevTradingDay(poolClock.Today())
	if err != nil {
		t.Fatal(err)
	}
	poolDayCompact := strings.ReplaceAll(poolDay, "-", "")
	var mcpStderr bytes.Buffer
	mcpCmd := child("--no-store", "mcp")
	mcpCmd.Stderr = &mcpStderr
	client := mcp.NewClient(&mcp.Implementation{Name: "acceptance", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: mcpCmd}, nil)
	if err != nil {
		t.Fatalf("MCP handshake: %v, %s", err, mcpStderr.String())
	}
	defer session.Close()
	list, err := session.ListTools(t.Context(), nil)
	if err != nil || len(list.Tools) != 30 {
		t.Fatalf("tools = %+v, %v", list, err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "data_coverage" && (!strings.Contains(tool.Description, "historical_bars") || !strings.Contains(tool.Description, "historical_snapshot") || !strings.Contains(tool.Description, "fund_flow_history") || !strings.Contains(tool.Description, "futures_history")) {
			t.Fatal("MCP coverage tool does not advertise historical entry points")
		}
	}
	screenSpec := map[string]any{
		"scope":    map[string]any{"kind": "codes", "codes": []string{"600519.SH"}},
		"rules":    []map[string]any{{"id": "positive", "field": "expr", "op": "eval", "value": "close > 0"}},
		"sortExpr": "close",
	}
	screenJSON, err := json.Marshal(screenSpec)
	if err != nil {
		t.Fatal(err)
	}
	screenFile := filepath.Join(emptyDir, "screen-spec.json")
	if err := os.WriteFile(screenFile, screenJSON, 0o600); err != nil {
		t.Fatal(err)
	}

	nestedSpec := map[string]any{"scope": screenSpec["scope"], "where": map[string]any{
		"kind": "any", "enabled": true, "children": []map[string]any{
			{"kind": "all", "enabled": true, "children": []map[string]any{
				{"kind": "rule", "enabled": true, "rule": map[string]any{"field": "price", "op": ">", "value": 0}},
				{"kind": "rule", "enabled": true, "rule": map[string]any{"field": "expr", "value": "volume > 0"}},
			}},
		},
	}}
	nestedJSON, err := json.Marshal(nestedSpec)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		tool  string
		args  []string
		input map[string]any
	}{
		{"anomaly_process", []string{"anomaly-process", "--code", "000530", "--date", "2026-11-11"}, map[string]any{"code": "000530", "date": "2026-11-11"}},
		{"telegraph", []string{"telegraph", "--article-id", "2549317"}, map[string]any{"article_ids": []string{"2549317"}}},
		{"market_state", []string{"market-state"}, map[string]any{}},
		{"market_state", []string{"market-state", "--view", "state"}, map[string]any{"view": "state"}},
		{"market_state", []string{"market-state", "--view", "process"}, map[string]any{"view": "process"}},
		{"market_state", []string{"market-state", "--view", "history", "--days", "1"}, map[string]any{"view": "history", "days": 1}},
		{"pool_snapshot", []string{"pool-snapshot", "--date", poolDay}, map[string]any{"date": poolDay}},
		{"pool_snapshot", []string{"pool-snapshot", "--date", poolDayCompact, "--view", "theme_series", "--days", "1"}, map[string]any{"date": poolDayCompact, "view": "theme_series", "days": 1}},
		{"anomaly_process", []string{"anomaly-process", "--date", "invalid", "--view", "board_resonance", "--limit", "3"}, map[string]any{"date": "invalid", "view": "board_resonance", "limit": 3}},
		{"board_rank", []string{"board-rank", "--view", "flow_lines", "--limit", "1"}, map[string]any{"view": "flow_lines", "limit": 1}},
		{"board_members", []string{"board-members", "--view", "context", "--code", "invalid"}, map[string]any{"view": "context", "code": "invalid"}},
		{"stock_quote", []string{"stock-quote", "--view", "context", "--code", "sh000001"}, map[string]any{"view": "context", "code": "sh000001"}},
		{"pool_snapshot", []string{"pool-snapshot", "--date", poolDay, "--view", "summary"}, map[string]any{"date": poolDay, "view": "summary"}},
		{"pool_snapshot", []string{"pool-snapshot", "--date", poolDay, "--pool", "ZT", "--code", "000530.SZ"}, map[string]any{"date": poolDay, "pool": "ZT", "code": "000530.SZ"}},
		{"data_coverage", []string{"data-coverage"}, map[string]any{}},
		{"daily_bars", []string{"daily-bars", "--code", "sh000001", "--start-date", "2026-11-11", "--end-date", "2026-11-11"}, map[string]any{"code": "sh000001", "start_date": "2026-11-11", "end_date": "2026-11-11"}},
		{"stock_fundamentals", []string{"stock-fundamentals", "--code", "sh000001"}, map[string]any{"code": "sh000001"}},
		{"stock_evidence_search", []string{"stock-evidence-search", "--document-id", "invalid", "--page", "2"}, map[string]any{"document_id": "invalid", "page": 2}},
		{"board_rank", []string{"board-rank", "--type", "concept", "--sort", "main", "--asc", "--limit", "1"}, map[string]any{"type": "concept", "sort": "main", "asc": true, "limit": 1}},
		{"board_members", []string{"board-members", "--code", "bk0475"}, map[string]any{"code": "bk0475"}},
		{"board_members", []string{"board-members", "--code", "BK0475", "--view", "summary"}, map[string]any{"code": "BK0475", "view": "summary"}},
		{"policy_news_archive", []string{"policy-news-archive", "--start-date", "2026-11-11", "--end-date", "2026-11-11", "--source", "测试来源"}, map[string]any{"start_date": "2026-11-11", "end_date": "2026-11-11", "source": "测试来源"}},
		{"fund_flow_history", []string{"fund-flow-history", "--kind", "industry", "--code", "BK0475", "--start-date", "2026-11-11", "--end-date", "2026-11-11"}, map[string]any{"kind": "industry", "code": "BK0475", "start_date": "2026-11-11", "end_date": "2026-11-11"}},
		{"futures_history", []string{"futures-history", "--contract", "IF2612", "--start-date", "2026-11-11", "--end-date", "2026-11-11"}, map[string]any{"contract": "IF2612", "start_date": "2026-11-11", "end_date": "2026-11-11"}},
		{"security_search", []string{"security-search", "--query", "不存在的公共证券"}, map[string]any{"query": "不存在的公共证券"}},
		{"stock_quote", []string{"stock-quote", "--code", "000001"}, map[string]any{"code": "000001"}},
		{"market_rank", []string{"market-rank", "--field", "speed", "--asc", "--limit", "101", "--board", "主板", "--board", "北交所", "--exclude-st"}, map[string]any{"field": "speed", "asc": true, "limit": 101, "boards": []string{"主板", "北交所"}, "exclude_st": true}},
		{"minute_sparks", []string{"minute-sparks", "--code", "sh600519", "--code", "000001"}, map[string]any{"codes": []string{"sh600519", "000001"}}},
		{"stock_notices", []string{"stock-notices", "--code", "sh000001"}, map[string]any{"code": "sh000001"}},
		{"stock_research_reports", []string{"stock-research-reports", "--code", "600519.SH", "--days", "366"}, map[string]any{"code": "600519.SH", "days": 366}},
		{"historical_bars", []string{"historical-bars", "--code", "sh600519", "--period", "1d", "--start-date", "2026-11-04", "--end-date", "2026-11-04"}, map[string]any{"code": "sh600519", "period": "1d", "start_date": "2026-11-04", "end_date": "2026-11-04"}},
		{"screener_catalog", []string{"screener-catalog", "--ready-only"}, map[string]any{"ready_only": true}},
		{"screener_indicators", []string{"screener-indicators", "--indicator-id", "perfectVol"}, map[string]any{"indicator_id": "perfectVol"}},
		{"screener_draft", []string{"screener-draft", "--spec-json", string(nestedJSON)}, map[string]any{"spec": nestedSpec}},
		{"screener_draft", []string{"screener-draft", "--spec-json", string(screenJSON)}, map[string]any{"spec": screenSpec}},
		{"screener_draft", []string{"screener-draft", "--spec-file", screenFile}, map[string]any{"spec_json": string(screenJSON)}},
		{"stock_screener", []string{"stock-screener", "--spec-json", string(screenJSON), "--group-by", "board", "--date", "2026-11-11", "--offline"}, map[string]any{"spec": screenSpec, "group_by": "board", "date": "2026-11-11", "offline": true}},
		{"screener_study", []string{"screener-study", "--spec-file", screenFile, "--code", "000530,000001", "--code", "sh600519", "--exclude-board", "科创板", "--end-date", "2026-11-11"}, map[string]any{"spec": screenSpec, "codes": []string{"000530", "000001", "sh600519"}, "exclude_boards": []string{"科创板"}, "end_date": "2026-11-11"}},
		{"stock_screener", []string{"stock-screener", "--expr", "exist(in_zt, 10)", "--date", "2026-11-11", "--offline", "--limit", "10"}, map[string]any{"expressions": []string{"exist(in_zt, 10)"}, "date": "2026-11-11", "offline": true, "limit": 10}},
		{"screener_study", []string{"screener-study", "--expr", "exist(in_zt, 10)", "--lookback-days", "10", "--end-date", "2026-11-11", "--horizons", "1,3"}, map[string]any{"expressions": []string{"exist(in_zt, 10)"}, "lookback_days": 10, "end_date": "2026-11-11", "horizons": []int{1, 3}}},
		{"dynamic_boards", []string{"dynamic-boards", "--board-id", "dyn_zt10", "--events-limit", "10"}, map[string]any{"board_id": "dyn_zt10", "events_limit": 10}},
	} {
		var cliStderr bytes.Buffer
		command := child(append([]string{"--no-store"}, tc.args...)...)
		command.Stderr = &cliStderr
		cli, err := command.Output()
		if err != nil {
			t.Fatalf("%s CLI: %v", tc.tool, err)
		}
		if err := contract.ValidatePacket(cli); err != nil {
			t.Fatalf("%s stdout is not one C06 packet: %v", tc.tool, err)
		}
		if !strings.Contains(cliStderr.String(), startupDiagnostic) {
			t.Fatalf("%s CLI did not send the startup diagnostic to stderr", tc.tool)
		}
		tool, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.input})
		if err != nil {
			t.Fatalf("%s tool: %v", tc.tool, err)
		}
		var want any
		if err := json.Unmarshal(cli, &want); err != nil {
			t.Fatal(err)
		}
		// 标准 isError 语义：恰好在 C06 status=unavailable 时为 true，正文仍是同一份包。
		if status, _ := want.(map[string]any)["status"].(string); tool.IsError != (status == "unavailable") {
			detail, _ := json.Marshal(tool.Content)
			t.Fatalf("%s tool isError=%v for status %s: %s", tc.tool, tool.IsError, status, detail)
		}
		if tc.tool == "market_state" && tc.input["view"] != "process" && tc.input["view"] != "history" {
			// 顶栏指数与全部 A 股同属全市场行情数据集；离线夹具没有证券名单，整份行情未取，原因写在 overview 里。
			if got := gjson.GetBytes(cli, "errors.overview").String(); !strings.Contains(got, "全市场行情未更新") {
				t.Fatalf("offline market state must explain why the full-market quotes are unavailable: %s", cli)
			}
		}
		if tc.tool == "screener_draft" && !gjson.GetBytes(cli, "data.current_state.valid").Bool() {
			t.Fatalf("draft must pass static validation: %s", cli)
		}
		// CLI 不打开任何本地库：只有本机档案才有的数据（电报、政策新闻、资金流、期指持仓、本地日线）给出不可用，而不是空成功。
		switch tc.tool {
		case "telegraph", "policy_news_archive", "fund_flow_history", "futures_history", "daily_bars":
			if want.(map[string]any)["status"] != "unavailable" {
				t.Fatalf("%s without a local archive must be unavailable: %s", tc.tool, cli)
			}
		}
		if len(tool.Content) != 1 {
			t.Fatalf("%s returned %d text blocks", tc.tool, len(tool.Content))
		}
		text, ok := tool.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("%s returned unexpected content: %+v", tc.tool, tool.Content)
		}
		if tc.tool == "board_rank" {
			var mcpText any
			if err := json.Unmarshal([]byte(text.Text), &mcpText); err != nil || !reflect.DeepEqual(mcpText, tool.StructuredContent) {
				t.Fatalf("%s MCP text and JSON differ: %v / %+v", tc.tool, err, tool.Content)
			}
			// CLI and MCP measure separate provider calls. Compare diagnostic identities and outcomes.
			for _, packet := range []any{want, tool.StructuredContent} {
				attempts, _ := packet.(map[string]any)["tried"].([]any)
				for _, attempt := range attempts {
					delete(attempt.(map[string]any), "ms")
				}
			}
		} else if text.Text != string(bytes.TrimSpace(cli)) {
			t.Fatalf("%s text and JSON differ:\n%s\n%s", tc.tool, tool.Content[0].(*mcp.TextContent).Text, cli)
		}
		if !reflect.DeepEqual(want, tool.StructuredContent) {
			t.Fatalf("%s CLI and MCP packet differ: %s / %+v", tc.tool, cli, tool.StructuredContent)
		}
	}
	// 非法枚举由 SDK 按 InputSchema 前置拦截：isError=true 的诊断文本，不进入能力层，也不是 C06 包。
	if rejected, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "historical_bars", Arguments: map[string]any{"code": "sh600519", "period": "invalid"}}); err != nil || !rejected.IsError || rejected.StructuredContent != nil {
		t.Fatalf("invalid enum must be rejected by the SDK before the handler: %+v, %v", rejected, err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close MCP session: %v", err)
	}
	if !strings.Contains(mcpStderr.String(), startupDiagnostic) {
		t.Fatal("MCP did not send the startup diagnostic to stderr")
	}
}

// TestCLIIgnoresDesktopArchive：CLI 是独立产品，观澜数据目录里放着一份带有效定稿的 stock.db 也不读，
// --db / --history-db 已不是参数。
func TestCLIIgnoresDesktopArchive(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GO_STOCK_ROOT_DIR", root)
	clock := resolve.SystemClock()
	clock.Calendar = testkit.Calendar{}
	day, err := clock.PrevTradingDay(clock.Today())
	if err != nil {
		t.Fatal(err)
	}
	oldCalendar := market.TradingDayLookup
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return at.Format(resolve.DateLayout) == day, "", nil
	}
	market.ClearCalendarFailure()
	t.Cleanup(func() {
		market.TradingDayLookup = oldCalendar
		market.ClearCalendarFailure()
	})
	var calls atomic.Int32
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		calls.Add(1)
		return nil, errors.New("fixture: unexpected online request")
	}, offlineQuoteTransport{}))

	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	historyDB := filepath.Join(root, "data", "stock.db") // 观澜桌面库的默认位置
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: historyDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rawConn, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	asOf := day + " 15:00:00"
	store := resolve.NewGormStore(func() *gorm.DB { return conn })
	fixture := board.New(testkit.ResolveClock(testkit.At(day+" 15:10"), testkit.Calendar{}), store,
		func(_ context.Context, endpoint, _ string) ([]byte, error) {
			if !strings.Contains(endpoint, "/api/qt/clist/get?") {
				return nil, fmt.Errorf("unexpected fixture endpoint: %s", endpoint)
			}
			return []byte(fmt.Sprintf(`{"rc":0,"data":{"total":1,"diff":[{"f3":0,"f12":"BK0012","f14":"样例板块","f62":0,"f124":%q,"f128":"样例领涨","f136":0,"f140":"600001","f184":0}]}}`, asOf)), nil
		})
	if env := fixture.Rank(t.Context(), "concept", "main", true, 1); env.Status != contract.StatusOK {
		t.Fatalf("cannot seed a validated rank fixture: %+v", env)
	}
	if err := rawConn.Close(); err != nil {
		t.Fatal(err)
	}

	for _, flag := range []string{"--db", "--history-db"} {
		var out, stderr bytes.Buffer
		err := run(t.Context(), []string{"board-rank", flag, historyDB, "--type", "concept"}, &out, &stderr)
		if err == nil || !strings.Contains(err.Error(), "unknown flag") || out.Len() != 0 {
			t.Fatalf("%s must be rejected as an unknown flag: err=%v out=%s", flag, err, &out)
		}
	}
	var out, stderr bytes.Buffer
	if err := run(t.Context(), []string{"board-rank", "--type", "concept", "--sort", "main", "--asc", "--limit", "1"}, &out, &stderr); err != nil {
		t.Fatalf("board-rank: %v, %s", err, &stderr)
	}
	packet := gjson.ParseBytes(out.Bytes())
	if packet.Get("layer").String() == resolve.LayerFrozen || packet.Get("data.current_state.rows.0.code").String() == "BK0012" || calls.Load() == 0 {
		t.Fatalf("CLI read the desktop archive instead of going online: %s (online calls=%d)", &out, calls.Load())
	}
}

func TestCurrentTimeCLIAndMCP(t *testing.T) {
	t.Setenv("GUANLAN_DATA_TEST_CHILD", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := func(args ...string) *exec.Cmd {
		return exec.CommandContext(t.Context(), executable, append([]string{"-test.run=^TestChildGuanlanData$", "--"}, args...)...)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "acceptance", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: child("mcp")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, zone := range []string{"Asia/Shanghai", "America/New_York"} {
		args := []string{"current-time"}
		input := map[string]any{}
		if zone != "Asia/Shanghai" {
			args = append(args, "--timezone", zone)
			input["timezone"] = zone
		}
		cli, err := child(args...).Output()
		if err != nil {
			t.Fatal(err)
		}
		checkClockPacket(t, cli, zone)
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_current_time", Arguments: input})
		if err != nil || result.IsError || len(result.Content) != 1 {
			t.Fatalf("get_current_time tool = %+v, %v", result, err)
		}
		block, ok := result.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatal("get_current_time did not return text")
		}
		checkClockPacket(t, []byte(block.Text), zone)
		var clock any
		if err := json.Unmarshal([]byte(block.Text), &clock); err != nil || !reflect.DeepEqual(clock, result.StructuredContent) {
			t.Fatal("MCP text and structured clock packet differ")
		}
	}
	badZone := "America/Not_A_Zone"
	cli, err := child("current-time", "--timezone", badZone).CombinedOutput()
	if err == nil || !strings.Contains(string(cli), badZone) {
		t.Fatalf("CLI accepted invalid zone: %s, %v", cli, err)
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_current_time", Arguments: map[string]any{"timezone": badZone}})
	if err != nil || !result.IsError || len(result.Content) != 1 {
		t.Fatalf("MCP did not report invalid zone: %+v, %v", result, err)
	}
	if block, ok := result.Content[0].(*mcp.TextContent); !ok || !strings.Contains(block.Text, badZone) {
		t.Fatal("MCP error does not identify the invalid zone")
	}
}

func checkClockPacket(t *testing.T, raw []byte, zone string) {
	t.Helper()
	if err := contract.ValidatePacket(raw); err != nil {
		t.Fatal(err)
	}
	var packet struct {
		Projection string `json:"projection"`
		Status     string `json:"status"`
		Data       struct {
			CurrentState struct {
				Timezone string `json:"timezone"`
				Datetime string `json:"datetime"`
				UTC      string `json:"utc"`
			} `json:"current_state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &packet); err != nil {
		t.Fatal(err)
	}
	clock := packet.Data.CurrentState
	if packet.Projection != "get_current_time" || packet.Status != "ok" || clock.Timezone != zone {
		t.Fatalf("unexpected clock packet: %s", raw)
	}
	local, localErr := time.Parse(time.RFC3339, clock.Datetime)
	utc, utcErr := time.Parse(time.RFC3339, clock.UTC)
	if localErr != nil || utcErr != nil || !local.Equal(utc) || !strings.HasSuffix(clock.UTC, "Z") {
		t.Fatalf("clock times do not represent the same instant: %+v", clock)
	}
}

func TestResearchStateEngineCannotRunThroughNormalCLI(t *testing.T) {
	var out, diagnostics bytes.Buffer
	err := run(t.Context(), []string{"state-engine", "--view", "bad", "--offline"}, &out, &diagnostics)
	if err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("research command must be rejected before resolving data: err=%v out=%s", err, &out)
	}
	if out.Len() != 0 {
		t.Fatalf("retired command emitted a model packet: %s", &out)
	}
}
