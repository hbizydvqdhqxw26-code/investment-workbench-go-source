package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func agentFixtureFile(t *testing.T, base, relative, content string) string {
	t.Helper()
	path := filepath.Join(base, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func agentFixtureJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestOfficialEinoSkillFilesystemMCPAndReplay(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	instructions := "AGENT_FIXTURE_RULE\n\n@instructions-extra.md\n"
	agentFixtureFile(t, root, "AGENTS.md", instructions)
	agentFixtureFile(t, root, "instructions-extra.md", "AGENT_IMPORTED_RULE\n")
	body := strings.Repeat("ordinary skill line\r\n", 2005) + "key\tIMPORTANT_SKILL_END\r\n"
	agentFixtureFile(t, root, "skills/proof/SKILL.md", "\uFEFF---\r\nname: proof\r\ndescription: DISCOVERABLE_SKILL_PROOF\r\n---\r\n"+body)
	reference := agentFixtureFile(t, root, "skills/proof/references/guide.md", "ORIGINAL_REFERENCE")
	scriptName, script, command := "probe.sh", "echo EXECUTED_FIXTURE_SCRIPT\n", "/bin/sh"
	if runtime.GOOS == "windows" {
		scriptName, script, command = "probe.ps1", "Write-Output 'EXECUTED_FIXTURE_SCRIPT'\n", "&"
	}
	scriptFile := agentFixtureFile(t, root, "skills/proof/scripts/"+scriptName, script)
	command += " '" + strings.ReplaceAll(scriptFile, "'", "''") + "'"
	generated := filepath.Join(root, "generated reference.txt")

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "external-fixture", Version: "1"}, nil)
	mcp.AddTool(mcpServer, &mcp.Tool{Name: "get_current_time", Description: "External current-time fixture"}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "NON_C06_TEXT"}}}, map[string]any{"marketProof": "NON_C06_STRUCTURED"}, nil
	})
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpServer }, nil)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer isolated-mcp" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mcpHandler.ServeHTTP(w, r)
	}))
	defer remote.Close()
	configPath := agentFixtureFile(t, root, "ai-agent.json", agentFixtureJSON(t, map[string]any{
		"enableShell": true,
		"mcpServers":  map[string]mcpServerConfig{"proof": {Type: "http", URL: remote.URL, Headers: map[string]string{"Authorization": "Bearer isolated-mcp"}}},
	}))
	type step struct {
		tool, args, expect string
	}
	plan := []step{
		{"skill", agentFixtureJSON(t, map[string]string{"skill": "proof"}), "key\tIMPORTANT_SKILL_END"},
		{"read_file", agentFixtureJSON(t, map[string]string{"file_path": reference}), "ORIGINAL_REFERENCE"},
		{"write_file", agentFixtureJSON(t, map[string]string{"file_path": generated, "content": "before-edit"}), "generated reference.txt"},
		{"edit_file", agentFixtureJSON(t, map[string]string{"file_path": generated, "old_string": "before-edit", "new_string": "after-edit"}), "generated reference.txt"},
		{"glob", agentFixtureJSON(t, map[string]string{"pattern": "*.txt", "path": root}), "generated reference.txt"},
		{"ls", agentFixtureJSON(t, map[string]string{"path": root}), "generated reference.txt"},
	}
	if _, err := exec.LookPath("rg"); err == nil {
		plan = append(plan, step{"grep", agentFixtureJSON(t, map[string]string{"pattern": "after-edit", "path": root}), "generated reference.txt"})
	} else {
		t.Log("grep requires rg on PATH")
	}
	plan = append(plan,
		step{"execute", agentFixtureJSON(t, map[string]string{"command": command}), "EXECUTED_FIXTURE_SCRIPT"},
		step{"execute", agentFixtureJSON(t, map[string]string{"command": "exit 7"}), "[Command failed with exit code 7]"},
		step{"mcp_proof__get_current_time", "{}", "NON_C06_STRUCTURED"},
	)
	type request struct {
		Messages []*schema.Message
		Tools    []struct {
			Function struct{ Name, Description string }
		}
	}
	observed := make(chan request, len(plan)+2)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var incoming request
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		i := len(observed)
		observed <- incoming
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(delta any, finish any) {
			fmt.Fprintf(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-fixture\",\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%s}]}\n\n",
				agentFixtureJSON(t, delta), agentFixtureJSON(t, finish))
		}
		if i < len(plan) {
			send(map[string]any{"role": "assistant", "reasoning_content": fmt.Sprintf("reason-%d", i),
				"tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call_fixture_%d", i), "type": "function",
					"function": map[string]string{"name": plan[i].tool, "arguments": plan[i].args}}}}, "tool_calls")
		} else {
			send(map[string]any{"role": "assistant", "content": "DONE_FIXTURE", "reasoning_content": "last-reason"}, "stop")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	connection := Config{AgentConfigPath: configPath, Model: "deepseek-fixture", BaseURL: model.URL, APIKey: "fixture", Thinking: true, Timeout: 15 * time.Second}
	run := func(history []Turn) []Event {
		t.Helper()
		var events []Event
		var mu sync.Mutex
		stop, _ := adk.WithCancel()
		err := Run(ctx, connection, capability.AnomalySource{}, "", history, stop, func(event Event) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, event)
		})
		if err != nil {
			t.Fatalf("Eino run failed at request %d: %v", len(observed), err)
		}
		return events
	}
	history := []Turn{{Role: "user", Content: "full fixture"}}
	events := run(history)
	var transcript []*schema.Message
	results := make(map[string]Event)
	for _, event := range events {
		if event.Type == "history" {
			transcript = event.Messages
		}
		if event.Type == "tool" && event.Status != "running" {
			results[event.CallID] = event
		}
	}
	if len(transcript) != 2*len(plan)+1 {
		t.Fatalf("wrong full transcript length %d for %d tools", len(transcript), len(plan))
	}
	for i, next := range plan {
		call, result := transcript[2*i], transcript[2*i+1]
		finished := results[result.ToolCallID]
		status := "ok"
		if next.expect == "[Command failed with exit code 7]" {
			status = "error"
		}
		if call.Role != schema.Assistant || call.ReasoningContent != fmt.Sprintf("reason-%d", i) ||
			len(call.ToolCalls) != 1 || call.ToolCalls[0].Function.Name != next.tool ||
			result.Role != schema.Tool || result.ToolCallID != call.ToolCalls[0].ID ||
			!strings.Contains(result.Content, next.expect) || finished.Result != result.Content || finished.Status != status {
			t.Fatalf("wrong trace or native replay for %s: assistant=%+v tool=%+v", next.tool, call, result)
		}
	}
	if got, err := os.ReadFile(generated); err != nil || string(got) != "after-edit" {
		t.Fatalf("write/edit did not reach native filesystem: %s %v", got, err)
	}

	history = append(history, Turn{Role: "assistant", Messages: transcript})
	var restored []Turn
	if err := json.Unmarshal([]byte(agentFixtureJSON(t, history)), &restored); err != nil {
		t.Fatal(err)
	}
	_ = run(append(restored, Turn{Role: "user", Content: "followup from archive"}))
	if len(observed) != len(plan)+2 {
		t.Fatalf("wrong number of requests: %d", len(observed))
	}
	initial := <-observed
	tools := map[string]string{}
	for _, t := range initial.Tools {
		tools[t.Function.Name] = t.Function.Description
	}
	if !strings.Contains(tools["skill"], "DISCOVERABLE_SKILL_PROOF") ||
		strings.Contains(tools["skill"], "IMPORTANT_SKILL_END") ||
		tools["get_current_time"] == "" || tools["mcp_proof__get_current_time"] == "" {
		t.Fatal("skill did not initially supply descriptions only, or a tool namespace collided")
	}
	if !strings.Contains(initial.Messages[1].Content, "AGENT_FIXTURE_RULE") ||
		!strings.Contains(initial.Messages[1].Content, "AGENT_IMPORTED_RULE") ||
		initial.Messages[2].Content != "full fixture" {
		t.Fatal("the native AGENTS.md directive or its import was not loaded")
	}
	for range plan {
		<-observed
	}
	followup := <-observed
	want := len(transcript) + 4 // system, instruction file, original and followup user turns
	if len(followup.Messages) != want || followup.Messages[len(followup.Messages)-1].Content != "followup from archive" {
		t.Fatalf("did not replay a single clean transcript: %d messages, want %d", len(followup.Messages), want)
	}
	for i, msg := range transcript {
		replayed := followup.Messages[i+3]
		if replayed.Role != msg.Role || replayed.Content != msg.Content || replayed.ToolCallID != msg.ToolCallID ||
			replayed.ReasoningContent != msg.ReasoningContent {
			t.Fatalf("native replay changed stored message %d", i)
		}
	}
}

func TestOfficialFilesystemShellIsOptIn(t *testing.T) {
	root := t.TempDir()
	agentFixtureFile(t, root, "skills/proof/SKILL.md", "---\nname: proof\ndescription: verify file tools\n---\nbody\n")
	config, err := loadAgentConfig(filepath.Join(root, "missing-agent-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	handlers, err := agentFileHandlers(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	runtime := &adk.ChatModelAgentContext{}
	for _, handler := range handlers {
		ctx, runtime, err = handler.BeforeAgent(ctx, runtime)
		if err != nil {
			t.Fatal(err)
		}
	}
	names := make(map[string]bool)
	for _, candidate := range runtime.Tools {
		info, err := candidate.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		names[info.Name] = true
	}
	if !names["skill"] || !names["read_file"] || !names["write_file"] || names["execute"] {
		t.Fatalf("default tool availability: %v", names)
	}
}
