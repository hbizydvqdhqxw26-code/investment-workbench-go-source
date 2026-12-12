//go:build live

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

type coldMatrixCase struct {
	command, tool, input, next string
}

func coldMatrixCases() []coldMatrixCase {
	const spec = `{"scope":{"kind":"codes","codes":["600519.SH"]},"rules":[{"id":"positive","field":"expr","op":"eval","value":"close>0"}]}`
	return []coldMatrixCase{
		{`market anomaly --code sh600519 --date @D`, "anomaly_process", `{"code":"sh600519","date":"@D"}`, "M4"},
		{`board members --code bk0475`, "board_members", `{"code":"bk0475"}`, "M3"},
		{`board rank --type industry --limit 5`, "board_rank", `{"type":"industry","limit":5}`, "M3"},
		{`stock bars --code sh600519 --from @D --to @D`, "daily_bars", `{"code":"sh600519","start_date":"@D","end_date":"@D"}`, "M3a"},
		{"data coverage", "data_coverage", "{}", "M4"},
		{"board dynamic", "dynamic_boards", "{}", "M4"},
		{`history fund-flow --kind industry --code BK0475 --from @D --to @D`, "fund_flow_history", `{"kind":"industry","code":"BK0475","start_date":"@D","end_date":"@D"}`, "M4"},
		{`history futures --contract IF2612 --from @D --to @D`, "futures_history", `{"contract":"IF2612","start_date":"@D","end_date":"@D"}`, "M4"},
		{"data time", "get_current_time", "{}", "—"},
		{`history bars --code sh600519 --period 1d --from @D --to @D`, "historical_bars", `{"code":"sh600519","period":"1d","start_date":"@D","end_date":"@D"}`, "M4"},
		{"history snapshot", "historical_snapshot", "{}", "M4"},
		{`lhb summary --date @D`, "lhb", `{"view":"summary","date":"@D"}`, "M3"},
		{`market rank --limit 5`, "market_rank", `{"limit":5}`, "M3"},
		{`market state --view history --days 3`, "market_state", `{"view":"history","days":3}`, "M3"},
		{`market sparks --code sh600519`, "minute_sparks", `{"codes":["sh600519"]}`, "M3"},
		{`news policy --from @D --to @D`, "policy_news_archive", `{"start_date":"@D","end_date":"@D"}`, "M4"},
		{`pool snapshot --date @D --view summary`, "pool_snapshot", `{"date":"@D","view":"summary"}`, "M3"},
		{`review market --date @D`, "review_market", `{"date":"@D"}`, "M3a"},
		{"screen catalog", "screener_catalog", "{}", "—"},
		{"screen draft --spec-json " + spec, "screener_draft", `{"spec":` + spec + "}", "—"},
		{"screen indicators", "screener_indicators", "{}", "—"},
		{`screen study --expr close>0 --lookback-days 3 --to @D`, "screener_study", `{"expressions":["close>0"],"lookback_days":3,"end_date":"@D"}`, "M3a"},
		{`stock search --query 600519`, "security_search", `{"query":"600519"}`, "M3a"},
		{`stock evidence --code sh600519 --query 分红`, "stock_evidence_search", `{"code":"sh600519","query":"分红"}`, "M3"},
		{`stock fundamentals --code sh600519`, "stock_fundamentals", `{"code":"sh600519"}`, "M3"},
		{`stock notices --code sh600519 --limit 5`, "stock_notices", `{"code":"sh600519","limit":5}`, "M3"},
		{`stock quote --code sh600519`, "stock_quote", `{"code":"sh600519"}`, "M3"},
		{`stock reports --code sh600519 --limit 5 --days 30`, "stock_research_reports", `{"code":"sh600519","limit":5,"days":30}`, "M3"},
		{`screen scan --expr close>0 --code sh600519 --date @D --limit 5`, "stock_screener", `{"expressions":["close>0"],"codes":["sh600519"],"date":"@D","limit":5}`, "M3a"},
		{"news telegraph --article-id 2549317", "telegraph", `{"article_ids":["2549317"]}`, "M4"},
		{"data doctor", "", "", "—"},
		{"data plan -- stock bars --code sh600519 --from @D --to @D", "", "", "按需准备"},
		{"data prepare -- stock bars --code sh600519 --from @D --to @D", "", "", "仅在线"},
		{"probe breadth --date @D", "", "", "仅在线"},
		{"probe index --date @D --symbol sh000001", "", "", "仅在线"},
		{"probe pools --date @D", "", "", "仅在线"},
		{"review cost-matrix --code sh600519 --anchors @D --date @D", "", "", "M3a"},
		{"review catalysts --code sh600519 --date @D", "", "", "M4"},
		{"lhb cross --date @D --limit 5", "", "", "M3"},
		{"lhb rank --date @D --limit 5", "", "", "M3"},
		{"lhb seats --date @D --code sh600519", "", "", "M3"},
	}
}

func TestColdStartMatrix(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FUYAO_API_KEY", "")
	t.Setenv("TICKFLOW_API_KEY", "")
	clock := resolve.SystemClock()
	date, err := clock.LatestDay()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "guanlan-data")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-o", exe, ".")
	build.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build matrix executable: %v\n%s", err, out)
	}
	command := func(ctx context.Context, data string, offline bool, args ...string) *exec.Cmd {
		flags := []string{"--data-dir", data}
		if offline {
			flags = append(flags, "--offline")
		}
		cmd := exec.CommandContext(ctx, exe, append(flags, args...)...)
		cmd.Dir = root
		config := filepath.Join(root, "config-"+filepath.Base(data))
		cmd.Env = append(os.Environ(), "APPDATA="+config, "LOCALAPPDATA="+config, "HOME="+config,
			"XDG_CONFIG_HOME="+config, "XDG_DATA_HOME="+config, "WB_SNAPSHOT_CONFIG=", "GUANLAN_MCP_CONFIG_DIR=")
		return cmd
	}
	t.Logf("M3A_MATRIX_DATE %s", date)
	t.Log("M3A_MATRIX | 入口 | 在线首跑 | 离线再跑 | MCP 默认只读首跑 | 缺口 | 归属 |")
	t.Log("M3A_MATRIX | --- | --- | --- | --- | --- | --- |")
	open := func(ctx context.Context, dir string, offline, write bool) (*mcp.ClientSession, error) {
		peer := mcp.NewClient(&mcp.Implementation{Name: "cold-start-matrix", Version: "1"}, nil)
		args := []string{"mcp"}
		if write {
			args = append(args, "--store-write")
		}
		return peer.Connect(ctx, &mcp.CommandTransport{Command: command(ctx, dir, offline, args...)}, nil)
	}
	t.Run("M4a_archive_and_experience", func(t *testing.T) {
		runM4aColdMatrix(t, root, date, command, open)
	})
	cases := coldMatrixCases()
	ss, err := open(t.Context(), filepath.Join(root, "tool-list"), true, false)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ss.ListTools(t.Context(), nil)
	_ = ss.Close()
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	for _, tc := range cases {
		if tc.tool != "" {
			expected = append(expected, tc.tool)
		}
	}
	var actual []string
	for _, tool := range list.Tools {
		actual = append(actual, tool.Name)
	}
	slices.Sort(actual)
	slices.Sort(expected)
	if len(actual) != 30 || !slices.Equal(expected, actual) {
		t.Fatalf("MCP matrix coverage differs from the tool list: expected %v, actual %v", expected, actual)
	}
	for i, tc := range cases {
		args := strings.Fields(strings.ReplaceAll(tc.command, "@D", date))
		dir := filepath.Join(root, fmt.Sprintf("cli-%d", i))
		cli := func(offline bool) (string, string) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var stderr bytes.Buffer
			cmd := command(ctx, dir, offline, args...)
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			return coldMatrixStatus(out, stderr.String(), err)
		}
		cliName := "CLI " + strings.Join(args[:2], " ")
		t.Run(cliName, func(t *testing.T) {
			coldMatrixRow(t, cliName, tc.next, cli, nil)
		})
		if tc.tool == "" {
			continue
		}
		dir = filepath.Join(root, fmt.Sprintf("mcp-%d", i))
		call := func(dataDir string, offline, write bool) (string, string) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			session, err := open(ctx, dataDir, offline, write)
			if err != nil {
				return "error", "MCP 握手失败"
			}
			defer session.Close()
			input := json.RawMessage(strings.ReplaceAll(tc.input, "@D", date))
			r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: input})
			if err != nil || r == nil || len(r.Content) != 1 {
				return "error", "MCP 调用未返回单个 C06 内容块"
			}
			content, ok := r.Content[0].(*mcp.TextContent)
			if !ok {
				return "error", "MCP 内容不是文本包"
			}
			return coldMatrixStatus([]byte(content.Text), "", nil)
		}
		mcpName := "MCP " + tc.tool
		t.Run(mcpName, func(t *testing.T) {
			coldMatrixRow(t, mcpName, tc.next,
				func(offline bool) (string, string) { return call(dir, offline, !offline) },
				func() (string, string) { return call(dir+"-read-only", false, false) },
			)
		})
	}
	t.Run("M3d_strict_offline", func(t *testing.T) {
		runM3dColdMatrix(t, root, date, command, open)
	})
	t.Run("M3c_native_intraday", func(t *testing.T) {
		day, err := clock.PrevTradingDay(clock.Today())
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("M3C_MATRIX_DATE %s", day)
		runCLI := func(t *testing.T, dir, period string, offline, noStore bool) []byte {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var args []string
			if noStore {
				args = append(args, "--no-store")
			}
			args = append(args, "history", "bars", "--code", "sz002261", "--period", period, "--from", day, "--to", day, "--time", "10:30")
			cmd := command(ctx, dir, offline, args...)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			raw, err := cmd.Output()
			if checkErr := contract.ValidatePacket(raw); checkErr != nil {
				t.Fatalf("CLI did not return a C06 packet: %v; %v; %s", err, checkErr, stderr.String())
			}
			return raw
		}
		runMCP := func(t *testing.T, dir, period string, offline, write bool) ([]byte, bool) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			session, err := open(ctx, dir, offline, write)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			input, err := json.Marshal(map[string]string{"code": "sz002261", "period": period, "start_date": day, "end_date": day, "time": "10:30"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "historical_bars", Arguments: json.RawMessage(input)})
			if err != nil || result == nil || len(result.Content) != 1 {
				t.Fatalf("MCP historical_bars did not return one C06 packet: %v", err)
			}
			content, ok := result.Content[0].(*mcp.TextContent)
			if !ok {
				t.Fatal("MCP historical_bars content is not text")
			}
			return []byte(content.Text), result.IsError
		}
		t.Run("CLI_minute", func(t *testing.T) {
			dir := filepath.Join(root, "m3c-cli")
			online := runCLI(t, dir, "minute", false, false)
			offline := runCLI(t, dir, "minute", true, false)
			ephemeral := filepath.Join(root, "m3c-cli-no-store")
			readOnly := runCLI(t, ephemeral, "minute", false, true)
			checkM3cColdMinutes(t, day, online, offline, readOnly)
			if _, err := os.Stat(filepath.Join(ephemeral, "market.db")); !os.IsNotExist(err) {
				t.Fatalf("CLI --no-store left a market.db or inspection failed: %v", err)
			}
		})
		t.Run("MCP_minute", func(t *testing.T) {
			dir := filepath.Join(root, "m3c-mcp")
			online, onlineErr := runMCP(t, dir, "minute", false, true)
			offline, offlineErr := runMCP(t, dir, "minute", true, false)
			ephemeral := filepath.Join(root, "m3c-mcp-read-only")
			readOnly, readOnlyErr := runMCP(t, ephemeral, "minute", false, false)
			if onlineErr || offlineErr || readOnlyErr {
				t.Errorf("MCP minute isError: online=%v offline=%v read-only=%v", onlineErr, offlineErr, readOnlyErr)
			}
			checkM3cColdMinutes(t, day, online, offline, readOnly)
			if _, err := os.Stat(filepath.Join(ephemeral, "market.db")); !os.IsNotExist(err) {
				t.Fatalf("default read-only MCP left a market.db or inspection failed: %v", err)
			}
		})
		t.Run("no_Key_1m", func(t *testing.T) {
			cli := runCLI(t, filepath.Join(root, "m3c-cli-no-key"), "1m", false, false)
			mcpRaw, isError := runMCP(t, filepath.Join(root, "m3c-mcp-no-key"), "1m", false, false)
			for _, raw := range [][]byte{cli, mcpRaw} {
				status, detail := coldMatrixStatus(raw, "", nil)
				if status != contract.StatusUnavailable || !strings.Contains(detail, "TickFlow Key") || gjson.GetBytes(raw, "data").Type != gjson.Null {
					t.Fatalf("missing Key leaked a fallback or lost the reason: status=%s detail=%s", status, detail)
				}
			}
			if !isError {
				t.Fatal("MCP did not flag unavailable as isError")
			}
			t.Log("CLI / MCP unavailable, 缺 TickFlow Key, no fallback rows")
		})
	})
}

func checkM3cColdMinutes(t *testing.T, day string, online, offline, readOnly []byte) {
	t.Helper()
	for i, raw := range [][]byte{online, offline, readOnly} {
		status, detail := coldMatrixStatus(raw, "", nil)
		state := gjson.GetBytes(raw, "data.current_state")
		rows := state.Get("rows").Array()
		if status != contract.StatusOK || state.Get("date").String() != day || len(rows) != 60 ||
			rows[0].Get("0").String() != "09:31:00" || rows[len(rows)-1].Get("0").String() != "10:30:00" ||
			gjson.GetBytes(raw, "as_of").String() != day+" 10:30:00" {
			t.Fatalf("minute mode %d: status=%s detail=%s rows=%d as_of=%s", i, status, detail, len(rows), gjson.GetBytes(raw, "as_of"))
		}
		for _, row := range rows {
			if row.Get("0").String() > "10:30:00" {
				t.Fatalf("cutoff leaked native row: %s", row)
			}
		}
		if i == 1 && state.Raw != gjson.GetBytes(online, "data.current_state").Raw {
			t.Fatal("offline replay differs from the stored online facts")
		}
	}
	t.Log("online / offline / read-only ok, 60 native rows, last=10:30:00")
}

func coldMatrixRow(t *testing.T, name, next string, query func(bool) (string, string), readOnly func() (string, string)) {
	t.Helper()
	online, onlineGap := query(false)
	offline, offlineGap := query(true)
	remarks := []string{}
	if onlineGap != "" {
		remarks = append(remarks, "在线 "+onlineGap)
	}
	if offlineGap != "" && offlineGap != onlineGap {
		remarks = append(remarks, "离线 "+offlineGap)
	}
	note := strings.NewReplacer("|", "／", "\r", " ", "\n", " ").Replace(strings.Join(remarks, "；"))
	if note == "" {
		note, next = "—", "—"
	}
	baseline := "—"
	readOnlyStatus := ""
	if readOnly != nil {
		readOnlyStatus, _ = readOnly()
		baseline = readOnlyStatus + "，不落盘"
	}
	t.Logf("M3A_MATRIX | %s | %s | %s | %s | %s | %s |", name, online, offline, baseline, note, next)
	switch name {
	case "CLI stock search", "MCP security_search", "CLI data time", "MCP get_current_time":
		if online != "ok" || offline != "ok" || strings.Contains(note, "交易日历不可用") {
			t.Errorf("%s requires a complete cold online result and offline reopen: %s / %s (%s)", name, online, offline, note)
		}
	case "CLI market state", "MCP market_state", "CLI market rank", "MCP market_rank", "CLI pool snapshot", "MCP pool_snapshot":
		if online != "ok" || offline != "ok" || (readOnly != nil && readOnlyStatus != "ok") {
			t.Errorf("%s requires complete cold results: online=%s offline=%s read-only=%s (%s)", name, online, offline, baseline, note)
		}
	}
}

func coldMatrixStatus(raw []byte, stderr string, runErr error) (string, string) {
	if err := contract.ValidatePacket(raw); err == nil {
		packet := gjson.ParseBytes(raw)
		status := packet.Get("status").String()
		var gaps []string
		if packet.Get("projection").String() == "get_current_time" &&
			!packet.Get("data.current_state.trading_context.calendar_known").Bool() {
			gaps = append(gaps, "交易日历不可用")
		}
		packet.Get("errors").ForEach(func(k, v gjson.Result) bool {
			gaps = append(gaps, k.String()+" "+v.String())
			return len(gaps) < 2
		})
		for _, item := range packet.Get("data.gaps").Array() {
			if len(gaps) >= 2 {
				break
			}
			gaps = append(gaps, item.String())
		}
		if keys := packet.Get("data.current_state.need_online").Array(); len(keys) > 0 {
			gaps = append(gaps, fmt.Sprintf("%d 项需在线准备", len(keys)))
		}
		if len(gaps) == 0 && status == "unavailable" {
			gaps = append(gaps, packet.Get("note").String())
		}
		note := []rune(strings.Join(gaps, "；"))
		if len(note) > 140 {
			note = append(note[:140], '…')
		}
		return status, string(note)
	}
	if result := gjson.ParseBytes(raw); result.IsArray() {
		if len(result.Array()) == 0 {
			return "empty", "探针没有适用来源"
		}
		for _, probe := range result.Array() {
			if probe.Get("status").String() == "ok" {
				return "ok", ""
			}
		}
		return "unavailable", "适用来源未返回完整结果"
	}
	if strings.Contains(stderr, "requires online access") {
		return "unsupported", "命令需要联网"
	}
	if runErr != nil {
		return "error", fmt.Sprintf("进程未返回 C06（%v）", runErr)
	}
	return "error", "正文不是 C06"
}
