//go:build live

package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/cloudwego/eino/adk"
	_ "modernc.org/sqlite"
)

// Set WB_RECEIPT_LIVE_DB and WB_RECEIPT_LIVE_CONFIG_ID to run against an existing profile.
func liveModelRunner(t *testing.T) func([]Turn) ([]Event, string) {
	path := os.Getenv("WB_RECEIPT_LIVE_DB")
	if path == "" {
		t.Skip("set WB_RECEIPT_LIVE_DB to opt in to the live market/model test")
	}
	id, err := strconv.Atoi(os.Getenv("WB_RECEIPT_LIVE_CONFIG_ID"))
	if err != nil || id <= 0 {
		t.Fatal("set WB_RECEIPT_LIVE_CONFIG_ID to the selected connection ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	t.Cleanup(cancel)
	path, err = filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	file := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}
	db, err := sql.Open("sqlite", file.String()+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cfg Config
	var seconds int
	var proxyEnabled bool
	var headers string
	err = db.QueryRowContext(ctx, `SELECT base_url,api_key,model_name,max_tokens,temperature,time_out,
  COALESCE(http_proxy,''),COALESCE(http_proxy_enabled,0),COALESCE(thinking,0),COALESCE(extra_headers,'')
  FROM ai_config WHERE id=?`, id).Scan(&cfg.BaseURL, &cfg.APIKey, &cfg.Model, &cfg.MaxTokens, &cfg.Temperature,
		&seconds, &cfg.Proxy, &proxyEnabled, &cfg.Thinking, &headers)
	if err != nil {
		t.Fatal(err)
	}
	cfg.BaseURL = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"), "/chat/completions")
	cfg.Timeout = time.Duration(seconds) * time.Second
	if !proxyEnabled {
		cfg.Proxy = ""
	}
	var headerValues map[string]string
	if headers != "" {
		if strings.Contains(headers, "{{") || json.Unmarshal([]byte(headers), &headerValues) != nil {
			t.Fatal("live receipt test requires literal JSON connection headers")
		}
		cfg.Headers = func() map[string]string { return headerValues }
	}
	sanitize := func(s string) string {
		if cfg.APIKey != "" {
			s = strings.ReplaceAll(s, cfg.APIKey, "[已隐藏]")
		}
		for _, value := range headerValues {
			if value != "" {
				s = strings.ReplaceAll(s, value, "[已隐藏]")
			}
		}
		return s
	}
	t.Logf("model=%s", sanitize(cfg.Model))
	return func(history []Turn) ([]Event, string) {
		t.Helper()
		var mu sync.Mutex
		var events []Event
		var answer strings.Builder
		stop, _ := adk.WithCancel()
		if err := Run(ctx, cfg, capability.AnomalySource{HistoryDB: path}, "", history, stop, func(event Event) {
			mu.Lock()
			defer mu.Unlock()
			switch event.Type {
			case "tool":
				events = append(events, event)
			case "delta":
				answer.WriteString(event.Text)
			}
		}); err != nil {
			t.Fatal(sanitize(err.Error()))
		}
		t.Logf("answer=%s", sanitize(answer.String()))
		for _, event := range events {
			t.Logf("tool=%s status=%s as_of=%s", event.Name, event.Status, event.AsOf)
		}
		return events, answer.String()
	}
}

func TestToolReceiptLive(t *testing.T) {
	run := liveModelRunner(t)
	history := []Turn{{Role: "user", Content: "调用 board_members，code=BK0475，view=summary。依据这次工具结果简短报告银行实际取得成员分母和上涨、下跌、平盘各几家，注明行情时点。"}}
	events, answer := run(history)
	var receipt ToolResult
	var expected struct {
		AsOf string `json:"as_of"`
		Data struct {
			CurrentState struct {
				Code    string `json:"code"`
				Summary struct {
					Fetched int `json:"fetched"`
					Up      int `json:"up"`
					Down    int `json:"down"`
					Flat    int `json:"flat"`
				} `json:"summary"`
			} `json:"current_state"`
		} `json:"data"`
	}
	for _, event := range events {
		if event.Name != "board_members" || event.ResultRef == "" {
			continue
		}
		var args capability.BoardMembersInput
		if json.Unmarshal([]byte(event.Args), &args) != nil || args.View != "summary" {
			continue
		}
		if err := json.Unmarshal([]byte(event.Result), &expected); err != nil {
			t.Fatal(err)
		}
		if expected.AsOf == "" || expected.Data.CurrentState.Code != "BK0475" || expected.Data.CurrentState.Summary.Fetched <= 0 {
			t.Fatal("board_members did not return usable BK0475 evidence")
		}
		receipt = ToolResult{Name: event.Name, Args: event.Args, Result: event.Result, ResultRef: event.ResultRef}
		break
	}
	if receipt.ResultRef == "" {
		t.Fatal("missing fresh board_members summary receipt")
	}
	history = append(history, Turn{Role: "assistant", Content: answer, ToolResults: []ToolResult{receipt}})
	saved, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	var restored []Turn
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	restored = append(restored, Turn{Role: "user", Content: "务必调用 read_tool_result 回读本会话上一轮 board_members 原始包，直接从原包确认所有字段，不重新查询行情。最后只输出一行，格式为 as_of=<完整原始时点>, fetched=<取得成员数>, up=<上涨数>, down=<下跌数>, flat=<平盘数>。"})
	reads, final := run(restored)
	var readRef bool
	for _, event := range reads {
		if event.Name != "read_tool_result" {
			t.Fatalf("second turn made an unexpected fresh tool call: %s", event.Name)
		}
		if event.ResultRef == receipt.ResultRef && event.AsOf == expected.AsOf && event.MS != nil {
			readRef = true
		}
	}
	if !readRef {
		t.Fatal("second turn did not read the saved reference at its original time")
	}
	summary := expected.Data.CurrentState.Summary
	want := fmt.Sprintf("as_of=%s,fetched=%d,up=%d,down=%d,flat=%d", expected.AsOf, summary.Fetched, summary.Up, summary.Down, summary.Flat)
	normalize := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "，", ",") }
	if !strings.Contains(normalize(final), normalize(want)) {
		t.Fatalf("second turn did not report original packet values: want %s", want)
	}
}

func TestHistoricalBarsLive(t *testing.T) {
	if os.Getenv("WB_SNAPSHOT_CONFIG") == "" {
		t.Skip("set WB_SNAPSHOT_CONFIG to the candidate TickFlow configuration")
	}
	run := liveModelRunner(t)
	events, answer := run([]Turn{{Role: "user", Content: "调用 historical_bars 读取 sh600519 在 2026-11-04 的 5m K 线，start_date 和 end_date 均填 2026-11-04，time 填 09:41。从原始回包仅输出一行，格式 rows=<行数>, as_of=<原始完整时点>, close=<末根收盘>, adjustment=<复权字段原值>。"}})
	var packet struct {
		Params capability.HistoricalBarsInput
		Data   struct {
			Current struct {
				Adjustment string
				Rows       []struct {
					Date, Time string
					Close      float64
				}
			} `json:"current_state"`
			Evidence struct {
				Mode      string
				TimeBasis string `json:"time_basis"`
			}
		}
	}
	for _, event := range events {
		if event.Name != "historical_bars" {
			t.Fatalf("unexpected tool call: %s", event.Name)
		}
		if event.ResultRef == "" {
			continue
		}
		if err := contract.ValidatePacket([]byte(event.Result)); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(event.Result), &packet); err != nil {
			t.Fatal(err)
		}
		query, rows := packet.Params, packet.Data.Current.Rows
		if event.Status != "ok" || event.AsOf != "2026-11-04 09:40:00" ||
			query.Code != "sh600519" || query.Period != "5m" || query.StartDate != "2026-11-04" ||
			query.EndDate != "2026-11-04" || query.Time != "09:41:00" || len(rows) != 2 ||
			rows[0].Date != "2026-11-04" || rows[0].Time != "09:35" ||
			rows[1].Date != "2026-11-04" || rows[1].Time != "09:40" || rows[1].Close != 1471.14 ||
			packet.Data.Current.Adjustment != "none" || packet.Data.Evidence.Mode != "retrospective" || packet.Data.Evidence.TimeBasis == "" {
			t.Fatal("historical bars packet diverged from the requested pinned source and cutoff")
		}
		if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(answer, " ", ""), "，", ","), "rows=2,as_of=2026-11-0409:40:00,close=1471.14,adjustment=none") {
			t.Fatal("model response diverged from the historical bars packet")
		}
		return
	}
	t.Fatal("model did not receive a historical_bars packet")
}

func TestHistoricalBarsOnlinePageLive(t *testing.T) {
	if os.Getenv("WB_SNAPSHOT_CONFIG") == "" {
		t.Skip("set WB_SNAPSHOT_CONFIG to the candidate TickFlow configuration")
	}
	run := liveModelRunner(t)
	events, _ := run([]Turn{{Role: "user", Content: "请实际调用 historical_bars 一次，明确用以下参数：code=sh600519，period=1d，start_date=2026-11-01，end_date=2026-11-20，before=2026-11-14，page_days=10，online_fill=true。查看回包的实际日期分页、下一页日期和本地/在线来源，再简短回答。"}})
	for _, event := range events {
		if event.Name != "historical_bars" || event.ResultRef == "" {
			continue
		}
		var input capability.HistoricalBarsInput
		if err := json.Unmarshal([]byte(event.Args), &input); err != nil {
			t.Fatal(err)
		}
		if input.Before != "2026-11-14" || input.PageDays != 10 || !input.OnlineFill {
			t.Fatalf("model omitted requested date or online options: %+v", input)
		}
		if err := contract.ValidatePacket([]byte(event.Result)); err != nil {
			t.Fatal(err)
		}
		var packet struct {
			Provider string
			Layer    string
			Status   string
			Params   struct {
				StartDate  string `json:"start_date"`
				EndDate    string `json:"end_date"`
				NextBefore string `json:"next_before"`
			}
			Data struct {
				Current struct {
					Rows []struct{ Date, Provider string }
				} `json:"current_state"`
			}
		}
		if err := json.Unmarshal([]byte(event.Result), &packet); err != nil {
			t.Fatal(err)
		}
		rows := packet.Data.Current.Rows
		local := packet.Layer == "frozen" && packet.Status == "ok" && packet.Provider == "tickflow"
		mixed := packet.Layer == "live" && packet.Status == "partial" && packet.Provider == "tickflow+tencent" &&
			len(rows) > 0 && rows[len(rows)-1].Provider == "tencent"
		if (!local && !mixed) || packet.Params.StartDate != "2026-11-04" || packet.Params.EndDate != "2026-11-13" ||
			packet.Params.NextBefore != "2026-11-04" || len(rows) != 8 || rows[0].Provider == "tencent" ||
			rows[len(rows)-1].Date != "2026-11-13" {
			t.Fatalf("unexpected historical tool receipt: %s", event.Result)
		}
		t.Logf("model executed historical_bars with before/page_days/online_fill and received %s/%s date page", packet.Layer, packet.Provider)
		return
	}
	t.Fatal("model did not receive the historical_bars page")
}

func TestHistoricalCoverageDiscoveryLive(t *testing.T) {
	if os.Getenv("WB_SNAPSHOT_CONFIG") == "" {
		t.Skip("set WB_SNAPSHOT_CONFIG to the local TickFlow configuration")
	}
	run := liveModelRunner(t)
	events, _ := run([]Turn{{Role: "user", Content: "先调用 data_coverage 发现本地 TickFlow 5m 日期和查询模板，从最近观测交易日中选最新一天，再调用 historical_bars 读取 sh600519 该日截至上海09:41的5m，简短报告日期、行数和末根时点。"}})
	var discoveredDate string
	read := false
	for _, event := range events {
		if event.ResultRef == "" {
			continue
		}
		if err := contract.ValidatePacket([]byte(event.Result)); err != nil {
			t.Fatal(err)
		}
		switch event.Name {
		case "data_coverage":
			var packet struct {
				Data struct {
					Current struct {
						Bars map[string]struct {
							Query struct {
								Args capability.HistoricalBarsInput
							}
						} `json:"historical_bars"`
					} `json:"current_state"`
				}
			}
			if err := json.Unmarshal([]byte(event.Result), &packet); err != nil {
				t.Fatal(err)
			}
			discoveredDate = packet.Data.Current.Bars["5m"].Query.Args.EndDate
		case "historical_bars":
			var args capability.HistoricalBarsInput
			if err := json.Unmarshal([]byte(event.Args), &args); err != nil {
				t.Fatal(err)
			}
			var packet struct {
				Data struct {
					Current struct{ Rows []json.RawMessage } `json:"current_state"`
				}
			}
			if err := json.Unmarshal([]byte(event.Result), &packet); err != nil {
				t.Fatal(err)
			}
			read = discoveredDate != "" && args.Code == "sh600519" && args.Period == "5m" &&
				args.StartDate == discoveredDate && args.EndDate == discoveredDate &&
				strings.HasPrefix(args.Time, "09:41") && len(packet.Data.Current.Rows) == 2 &&
				(event.Status == "ok" || event.Status == "partial") && event.AsOf == discoveredDate+" 09:40:00"
		}
	}
	if !read {
		t.Fatal("model did not discover the latest observed date and read its completed bars")
	}
}

func TestHistoricalSeriesLive(t *testing.T) {
	if os.Getenv("WB_SNAPSHOT_CONFIG") == "" {
		t.Skip("set WB_SNAPSHOT_CONFIG to the six-snapshot series profile")
	}
	run := liveModelRunner(t)
	events, _ := run([]Turn{{Role: "user", Content: "请分别实际调用 historical_snapshot 的 series 动作查询 2026-11-06 和 2026-11-05 这两个基准日，time 都用15:00。简述11月6日历史样本数、范围和上涨占比（含平盘）、涨幅中位数、成交额三项分位，以及11月5日为什么没有分位。"}})
	expected := map[string]int{"2026-11-06": 5, "2026-11-05": 4}
	for _, event := range events {
		if event.Name != "historical_snapshot" || event.ResultRef == "" {
			continue
		}
		var query capability.HistoricalSnapshotInput
		if err := json.Unmarshal([]byte(event.Args), &query); err != nil {
			t.Fatal(err)
		}
		samples, wanted := expected[query.Date]
		if query.Action != "series" || !wanted {
			continue
		}
		if err := contract.ValidatePacket([]byte(event.Result)); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Data struct {
				Date      string `json:"baseline_date"`
				Positions map[string]struct {
					Samples                 int
					Pct                     *float64
					From, To, Basis, Reason string
				}
			}
		}
		if err := json.Unmarshal([]byte(event.Result), &result); err != nil {
			t.Fatal(err)
		}
		if result.Data.Date != query.Date || event.AsOf != query.Date+" 15:00:00" {
			t.Fatalf("wrong series baseline for %s", query.Date)
		}
		for metric, want := range map[string]float64{"up_pct_including_flat": 0, "median_return_pct": 20, "covered_amount_yuan": 0} {
			position := result.Data.Positions[metric]
			if position.Samples != samples || position.From != "2026-10-30" || position.Basis != "15:00:00" {
				t.Fatalf("%s %s has wrong historical sample: %+v", query.Date, metric, position)
			}
			if samples == 5 {
				if position.Pct == nil || *position.Pct != want || position.To != "2026-11-05" {
					t.Fatalf("%s %s has wrong percentile or end date", query.Date, metric)
				}
			} else if position.Pct != nil || position.Reason == "" || position.To != "2026-11-04" {
				t.Fatalf("%s %s did not preserve insufficient-sample evidence", query.Date, metric)
			}
		}
		delete(expected, query.Date)
	}
	if len(expected) > 0 {
		t.Fatalf("model did not retrieve both registered series: missing %v", expected)
	}
}

func TestLiveFundFlowHistory(t *testing.T) {
	run := liveModelRunner(t)
	events, answer := run([]Turn{{Role: "user", Content: "从 data_coverage 查找本机资金流日度归档和查询入口。再调用 fund_flow_history 查 industry 板块 BK0475，start_date=2026-11-12, end_date=2026-11-13。从真实回包报告采集时点、金额、是否收盘后采集及日期缺口。"}})
	sawCoverage := false
	for _, event := range events {
		if event.Name == "data_coverage" && strings.Contains(event.Result, "fund_flow_history") {
			sawCoverage = true
		}
		if event.Name == "fund_flow_history" && strings.Contains(event.Result, "1225672704") {
			if !sawCoverage || contract.ValidatePacket([]byte(event.Result)) != nil || !strings.Contains(answer, "23:50:23") {
				t.Fatal("model did not use the coverage and original fund flow capture time")
			}
			return
		}
	}
	t.Fatal("missing fund flow archive tool result")
}

func TestLivePolicyNewsArchive(t *testing.T) {
	run := liveModelRunner(t)
	events, answer := run([]Turn{{Role: "user", Content: "调用 data_coverage 查政策归档，再调用 policy_news_archive 查国家发展和改革委员会 2026-11-01 至 2026-11-14 的已归档新闻，limit=1。报告该页标题、发布日期、首次入库时点、原文链接、总数和正文可用性，限于工具回包。"}})
	sawCoverage := false
	for _, event := range events {
		if event.Name == "data_coverage" && strings.Contains(event.Result, "policy_news_archive") {
			sawCoverage = true
		}
	}
	for _, event := range events {
		if event.Name != "policy_news_archive" || event.Result == "" {
			continue
		}
		if err := contract.ValidatePacket([]byte(event.Result)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(event.Result, `"body_available":false`) || !strings.Contains(event.Result, `"total_matches":30`) ||
			!strings.Contains(answer, "2026-11-13") || !strings.Contains(answer, "2026-11-14 23:32:40") ||
			!strings.Contains(answer, "1408810.html") {
			t.Fatal("model did not use the archived page, dates and link")
		}
		if !sawCoverage {
			t.Fatal("missing policy news coverage tool result")
		}
		return
	}
	t.Fatal("missing policy news archive tool result")
}
