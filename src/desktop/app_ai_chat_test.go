package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/apppath"
	"go-stock/backend/chat"
	"go-stock/backend/data"
	"go-stock/backend/db"

	"github.com/cloudwego/eino/schema"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestAppProposeScreenDraft(t *testing.T) {
	t.Setenv("GO_STOCK_ROOT_DIR", t.TempDir())
	handle, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(t.TempDir(), "settings.db")}), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := handle.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := db.Dao
	db.Dao = handle
	t.Cleanup(func() {
		db.Dao = oldDB
		_ = connection.Close()
	})
	if err := handle.AutoMigrate(&data.Settings{}, &data.AIConfig{}); err != nil {
		t.Fatal(err)
	}

	app := &App{ctx: t.Context()}
	query, spec := "今红盘", data.ScreenSpec{}
	assertFallback := func(id int) {
		t.Helper()
		if got := app.ProposeScreenDraft(id, query, spec); got.Mode != chat.ScreenDraftModeOfflineFallback || got.Error == "" {
			t.Fatalf("config %d: expected explicit fallback, got %+v", id, got)
		}
	}
	assertFallback(0)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+request.Model+"-key" {
			t.Error("model call did not use the stored connection")
		}
		w.Header().Set("Content-Type", "application/json")
		content := `{"spec":{"where":{"kind":"rule","enabled":true,"rule":{"field":"change_pct","op":">","value":0}}}}`
		fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, content)
	}))
	defer server.Close()
	configs := []data.AIConfig{
		{ModelType: "embedding", ModelName: "embedding-fixture"},
		{ModelType: "chat", ModelName: "first-fixture", BaseUrl: server.URL + "/v1/chat/completions", ApiKey: "first-fixture-key", TimeOut: 5},
		{ModelType: "chat", ModelName: "second-fixture", BaseUrl: server.URL + "/v1", ApiKey: "second-fixture-key", TimeOut: 5},
	}
	if err := handle.Create(&configs).Error; err != nil {
		t.Fatal(err)
	}
	assertFallback(int(configs[0].ID))
	assertFallback(int(configs[2].ID) + 1)
	for _, tc := range []struct {
		id    int
		model string
	}{
		{0, configs[1].ModelName},
		{-1, configs[1].ModelName},
		{int(configs[2].ID), configs[2].ModelName},
	} {
		got := app.ProposeScreenDraft(tc.id, query, spec)
		if got.Mode != chat.ScreenDraftModeLLM || got.Model != tc.model || !got.Validation.Valid || len(got.Spec.Where.ActiveRules()) != 1 {
			t.Fatalf("config %d: expected draft from %q, got %+v", tc.id, tc.model, got)
		}
	}
}

func sidebarChatFixture(t *testing.T, cfg data.AIConfig) (*App, <-chan chat.Event) {
	t.Helper()
	oldConfig := sidebarConfigByID
	sidebarConfigByID = func(id int) (data.AIConfig, bool) { return cfg, id == 1 }
	t.Cleanup(func() { sidebarConfigByID = oldConfig })
	return captureSidebarEvents(t)
}

func captureSidebarEvents(t *testing.T) (*App, <-chan chat.Event) {
	t.Helper()
	app := &App{ctx: t.Context()}
	events := make(chan chat.Event, 4096)
	oldEmit := wailsEmit
	wailsEmit = func(_ context.Context, name string, args ...any) {
		if name == "ai:chat" {
			events <- args[0].(chat.Event)
		}
	}
	t.Cleanup(func() { wailsEmit = oldEmit })
	return app, events
}

func sidebarChatTurn(t *testing.T, app *App, events <-chan chat.Event, configID int, id string, turns []chat.Turn, stopOnDelta bool) []chat.Event {
	t.Helper()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		app.ChatStream(id, configID, "行情时点按取数结果核对。", turns)
	}()
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	var received []chat.Event
	for {
		select {
		case event := <-events:
			if event.ID != id {
				t.Fatalf("unexpected turn %s", event.ID)
			}
			received = append(received, event)
			if stopOnDelta && event.Type == "delta" {
				app.CancelChat(id)
				stopOnDelta = false
				timer.Reset(5 * time.Second)
			}
			switch event.Type {
			case "done", "error", "cancelled":
				select {
				case <-finished:
				case <-timer.C:
					t.Fatal("ChatStream did not return after terminal event")
				}
				select {
				case late := <-events:
					t.Fatalf("late %s event after %s", late.Type, event.Type)
				default:
				}
				return received
			}
		case <-timer.C:
			app.CancelChat(id)
			<-finished
			t.Fatalf("no terminal event for %s", id)
		}
	}
}

func sidebarAnswer(events []chat.Event) string {
	var text strings.Builder
	for _, event := range events {
		if event.Type == "delta" {
			text.WriteString(event.Text)
		}
	}
	return text.String()
}

func sidebarHistory(events []chat.Event) []*schema.Message {
	for _, event := range events {
		if event.Type == "history" {
			return event.Messages
		}
	}
	return nil
}

func sidebarReplay(t *testing.T, turns []chat.Turn, reply []chat.Event, followup string) []chat.Turn {
	t.Helper()
	native := sidebarHistory(reply)
	if len(native) == 0 {
		t.Fatal("completed turn did not publish native history")
	}
	turns = append(turns, chat.Turn{Role: "assistant", Content: sidebarAnswer(reply), Messages: native})
	encoded, err := json.Marshal(turns)
	if err != nil {
		t.Fatal(err)
	}
	var restored []chat.Turn
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	return append(restored, chat.Turn{Role: "user", Content: followup})
}

func sidebarExpectTool(t *testing.T, events []chat.Event, name string) {
	t.Helper()
	calls := map[string]bool{}
	for _, event := range events {
		if event.Type != "tool" || event.Name != name || event.CallID == "" {
			continue
		}
		if event.Status == "running" {
			calls[event.CallID] = true
		} else if calls[event.CallID] && event.MS != nil && event.Status != "error" {
			return
		}
	}
	t.Fatalf("no completed %s tool call", name)
}

func TestSidebarChatBinding(t *testing.T) {
	t.Setenv("WB_POOLS", t.TempDir())
	requestCancelled := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role      string `json:"role"`
				Content   string `json:"content"`
				Reasoning string `json:"reasoning_content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name       string
					Parameters struct{ Properties map[string]json.RawMessage }
				}
			} `json:"tools"`
			Thinking  struct{ Type string } `json:"thinking"`
			MaxTokens *int                  `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("invalid request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" || req.Thinking.Type != "enabled" || req.MaxTokens != nil {
			t.Error("wrong model route, authorization, thinking or default output limit")
		}
		wantTools := map[string]bool{
			"anomaly_process": true, "board_members": true, "board_rank": true,
			"data_coverage": true, "get_current_time": true, "daily_bars": true, "historical_bars": true,
			"fund_flow_history": true, "futures_history": true, "historical_snapshot": true, "market_state": true, "pool_snapshot": true, "policy_news_archive": true, "telegraph": true,
			"stock_notices": true, "stock_research_reports": true,
			"stock_fundamentals": true, "stock_evidence_search": true,
			"security_search": true, "stock_quote": true,
			"market_rank": true, "minute_sparks": true,
			"screener_catalog": true, "screener_draft": true, "stock_screener": true,
			"screener_study": true, "dynamic_boards": true,
			"screener_indicators": true, "lhb": true, "review_market": true,
		}
		for _, tool := range req.Tools {
			if !wantTools[tool.Function.Name] {
				t.Errorf("unexpected or duplicate model tool %q", tool.Function.Name)
			}
			delete(wantTools, tool.Function.Name)
			if tool.Function.Name == "historical_bars" {
				for _, field := range []string{"before", "page_days", "online_fill"} {
					if _, ok := tool.Function.Parameters.Properties[field]; !ok {
						t.Errorf("historical_bars model tool lacks %q", field)
					}
				}
			}
		}
		if len(wantTools) != 0 {
			t.Errorf("missing model tools: %v", wantTools)
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Content == "fail" {
			http.Error(w, `{"error":{"message":"rejected fixture-key"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flush := w.(http.Flusher)
		chunk := func(delta, reason string) {
			fmt.Fprintf(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%s}]}\n\n", delta, reason)
			flush.Flush()
		}
		switch {
		case last.Role == "tool":
			previous := req.Messages[len(req.Messages)-2]
			if previous.Reasoning != "fixture reasoning" || !strings.Contains(last.Content, `"projection":"data_coverage"`) || strings.Contains(last.Content, `"structuredContent"`) {
				t.Error("tool follow-up missed DeepSeek reasoning or the original data packet")
			}
			chunk(`{"role":"assistant","content":"covered"}`, `null`)
			chunk(`{"content":" successfully"}`, `"stop"`)
		case last.Content == "first":
			chunk(`{"role":"assistant","reasoning_content":"fixture reasoning"}`, `null`)
			chunk(`{"tool_calls":[{"index":0,"id":"call_coverage","type":"function","function":{"name":"data_coverage","arguments":"{}"}}]}`, `"tool_calls"`)
		case last.Content == "second":
			if len(req.Messages) != 6 || req.Messages[2].Reasoning != "fixture reasoning" ||
				req.Messages[3].Role != "tool" || !strings.Contains(req.Messages[3].Content, `"projection":"data_coverage"`) ||
				req.Messages[4].Content != "covered successfully" {
				t.Error("second turn missed the original tool sequence or thinking replay data")
			}
			chunk(`{"role":"assistant","content":"follow-up"}`, `"stop"`)
		case last.Content == "stop":
			chunk(`{"role":"assistant","content":"started"}`, `null`)
			select {
			case <-r.Context().Done():
				requestCancelled <- struct{}{}
			case <-time.After(8 * time.Second):
				t.Error("upstream HTTP request did not cancel")
			}
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	app, events := sidebarChatFixture(t, data.AIConfig{BaseUrl: server.URL + "/v1/chat/completions", ApiKey: "fixture-key", ModelName: "deepseek-flash", Thinking: true, TimeOut: 10})
	turns := []chat.Turn{{Role: "user", Content: "first"}}
	first := sidebarChatTurn(t, app, events, 1, "first", turns, false)
	if first[len(first)-1].Type != "done" || sidebarAnswer(first) != "covered successfully" {
		t.Fatalf("first turn did not complete: %v", first[len(first)-1])
	}
	sidebarExpectTool(t, first, "data_coverage")
	turns = sidebarReplay(t, turns, first, "second")
	second := sidebarChatTurn(t, app, events, 1, "second", turns, false)
	if second[len(second)-1].Type != "done" || sidebarAnswer(second) != "follow-up" {
		t.Fatalf("second turn did not complete: %v", second[len(second)-1])
	}
	stop := sidebarChatTurn(t, app, events, 1, "stop", []chat.Turn{{Role: "user", Content: "stop"}}, true)
	if stop[len(stop)-1].Type != "cancelled" || sidebarAnswer(stop) != "started" || len(sidebarHistory(stop)) != 0 {
		t.Fatalf("unexpected stop outcome: %v", stop[len(stop)-1])
	}
	select {
	case <-requestCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not observe cancellation")
	}
	fail := sidebarChatTurn(t, app, events, 1, "fail", []chat.Turn{{Role: "user", Content: "fail"}}, false)
	last := fail[len(fail)-1]
	if last.Type != "error" || !strings.Contains(last.Error, "rejected") || strings.Contains(last.Error, "fixture-key") {
		t.Fatal("model error was lost, had an incorrect terminal type, or leaked the key")
	}
}

func TestSidebarChatCompatibleBinding(t *testing.T) {
	oldCalendar := market.TradingDayLookup
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(day time.Time) (bool, string, error) {
		return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, "", nil
	}
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })

	// 板块排行直取在线源：用可控的在线源出口模拟一次很慢的东财请求。
	remoteStarted, releaseRemote := make(chan struct{}), make(chan struct{})
	var startOnce sync.Once
	t.Cleanup(market.UseSourceGetter(func(ctx context.Context, endpoint, _ string) ([]byte, error) {
		if !strings.Contains(endpoint, "clist") {
			return nil, errors.New("测试：离线")
		}
		startOnce.Do(func() { close(remoteStarted) })
		select {
		case <-releaseRemote:
		case <-ctx.Done():
		}
		return nil, errors.New("测试：慢源已放行")
	}))
	t.Cleanup(func() { close(releaseRemote) })

	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Temperature *float64        `json:"temperature"`
			MaxTokens   *int            `json:"max_tokens"`
			Thinking    json.RawMessage `json:"thinking"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("invalid OpenAI-compatible request: %v", err)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || req.Temperature == nil || *req.Temperature != 0 || req.MaxTokens == nil || *req.MaxTokens != 123 || req.Thinking != nil {
			t.Error("OpenAI-compatible request changed the saved options")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-test\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_rank\",\"type\":\"function\",\"function\":{\"name\":\"board_rank\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(modelServer.Close)
	app, events := sidebarChatFixture(t, data.AIConfig{BaseUrl: modelServer.URL + "/v1", ApiKey: "fixture-key", ModelName: "gpt-test", MaxTokens: 123, TimeOut: 10})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		app.ChatStream("slow-tool", 1, "", []chat.Turn{{Role: "user", Content: "板块排行"}})
	}()
	select {
	case <-remoteStarted:
	case <-finished:
		t.Fatal("turn returned without calling the shared market tool")
	case <-time.After(4 * time.Second):
		t.Fatal("shared market tool did not start")
	}
	app.CancelChat("slow-tool")
	select {
	case <-finished:
	case <-time.After(4 * time.Second):
		t.Fatal("turn waited for the shared market fetch after cancellation")
	}
	var terminal string
	for len(events) != 0 {
		event := <-events
		if terminal != "" {
			t.Fatalf("late %s event after %s", event.Type, terminal)
		}
		if event.Type == "cancelled" || event.Type == "done" || event.Type == "error" {
			terminal = event.Type
		}
	}
	if terminal != "cancelled" {
		t.Fatalf("slow tool turn ended with %q", terminal)
	}
}

// TestSidebarChatLive runs the same desktop binding with an in-memory connection.
func TestSidebarChatLive(t *testing.T) {
	key := os.Getenv("GUANLAN_SIDEBAR_LIVE_API_KEY")
	if key == "" {
		t.Skip("set GUANLAN_SIDEBAR_LIVE_API_KEY in this test process to run")
	}
	base, model := os.Getenv("GUANLAN_SIDEBAR_LIVE_BASE_URL"), os.Getenv("GUANLAN_SIDEBAR_LIVE_MODEL")
	if base == "" {
		base = "https://api.deepseek.com/v1"
	}
	if model == "" {
		model = "deepseek-flash"
	}
	app, events := sidebarChatFixture(t, data.AIConfig{BaseUrl: base, ApiKey: key, ModelName: model, Thinking: true, TimeOut: 75})
	runSidebarChatLive(t, app, events, 1)
}

// TestSidebarChatStoredConnectionLive reads the saved connection without changing the desktop database.
func TestSidebarChatStoredConnectionLive(t *testing.T) {
	rawID := strings.TrimSpace(os.Getenv("GUANLAN_SIDEBAR_STORED_CONFIG_ID"))
	if rawID == "" {
		t.Skip("set GUANLAN_SIDEBAR_STORED_CONFIG_ID and GO_STOCK_ROOT_DIR in this test process to run")
	}
	configID, err := strconv.Atoi(rawID)
	if err != nil || configID <= 0 {
		t.Fatal("GUANLAN_SIDEBAR_STORED_CONFIG_ID must be a positive integer")
	}
	root := strings.TrimSpace(os.Getenv("GO_STOCK_ROOT_DIR"))
	if !filepath.IsAbs(root) {
		t.Fatal("GO_STOCK_ROOT_DIR must be an explicit absolute path")
	}
	path := filepath.Join(root, "data", "stock.db")
	if apppath.File("stock.db") != path {
		t.Fatal("the application database path does not match the explicit GO_STOCK_ROOT_DIR")
	}
	file := url.URL{Path: filepath.ToSlash(path)}
	dsn := "file:" + file.EscapedPath() + "?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)"
	handle, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open existing desktop database read-only: %v", err)
	}
	connection, err := handle.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := db.Dao
	db.Dao = handle
	t.Cleanup(func() {
		db.Dao = oldDB
		_ = connection.Close()
	})
	app, events := captureSidebarEvents(t)
	runSidebarChatLive(t, app, events, configID)
}

func runSidebarChatLive(t *testing.T, app *App, events <-chan chat.Event, configID int) {
	t.Helper()
	question := os.Getenv("GUANLAN_SIDEBAR_LIVE_QUESTION")
	if question == "" {
		question = "我需要核对当前本地行情档案，调用 data_coverage，简短说明四池归档与异动库的覆盖状态。"
	}
	expectTool := os.Getenv("GUANLAN_SIDEBAR_LIVE_EXPECT_TOOL")
	if expectTool == "" {
		expectTool = "data_coverage"
	}
	followup := os.Getenv("GUANLAN_SIDEBAR_LIVE_FOLLOWUP")
	if followup == "" {
		followup = "按上一条回答，只说你查过的两类档案，不再取数。"
	}
	turns := []chat.Turn{{Role: "user", Content: question}}
	first := sidebarChatTurn(t, app, events, configID, "live-first", turns, false)
	if last := first[len(first)-1]; last.Type != "done" || sidebarAnswer(first) == "" {
		t.Fatalf("real tool turn ended with %s: %s", last.Type, last.Error)
	}
	for _, name := range strings.Split(expectTool, ",") {
		sidebarExpectTool(t, first, strings.TrimSpace(name))
	}
	t.Logf("first reply: %s", sidebarAnswer(first))
	turns = sidebarReplay(t, turns, first, followup)
	second := sidebarChatTurn(t, app, events, configID, "live-second", turns, false)
	if last := second[len(second)-1]; last.Type != "done" || sidebarAnswer(second) == "" {
		t.Fatalf("real follow-up ended with %s: %s", last.Type, last.Error)
	}
	t.Logf("second reply: %s", sidebarAnswer(second))
	stopped := sidebarChatTurn(t, app, events, configID, "live-stop", []chat.Turn{{Role: "user", Content: "从1写到1000，每个数字单独一行，不需要取数。"}}, true)
	if last := stopped[len(stopped)-1]; last.Type != "cancelled" {
		t.Fatalf("real stop ended with %s: %s", last.Type, last.Error)
	}
	t.Log("received streamed text and cancelled before completion")
	if output := os.Getenv("GUANLAN_SIDEBAR_LIVE_OUTPUT"); output != "" {
		report := make(map[string][]chat.Event)
		for name, events := range map[string][]chat.Event{"first": first, "second": second, "stopped": stopped} {
			for _, event := range events {
				if event.Type == "reasoning" {
					continue
				}
				if len(event.Messages) > 0 {
					snapshot := make([]*schema.Message, 0, len(event.Messages))
					for _, message := range event.Messages {
						copy := *message
						copy.ReasoningContent = ""
						snapshot = append(snapshot, &copy)
					}
					event.Messages = snapshot
				}
				report[name] = append(report[name], event)
			}
		}
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
