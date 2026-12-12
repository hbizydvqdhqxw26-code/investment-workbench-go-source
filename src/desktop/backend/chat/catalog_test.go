package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBuiltinToolsCatalogNeedsNoSource(t *testing.T) {
	tools, err := BuiltinTools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) < 10 {
		t.Fatalf("内置工具太少：%d", len(tools))
	}
	names := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if tool.Name == "" || tool.Description == "" {
			t.Fatalf("工具缺名称或说明：%+v", tool)
		}
		if names[tool.Name] {
			t.Fatalf("工具名重复：%s", tool.Name)
		}
		names[tool.Name] = true
	}
	for _, want := range []string{"market_state", "historical_bars", "futures_history"} {
		if !names[want] {
			t.Fatalf("内置工具目录缺少 %s：%v", want, names)
		}
	}
}

func TestAgentCapabilitiesReadSameConfigWithoutStartingMCP(t *testing.T) {
	root := t.TempDir()
	const body = "BODY_NOT_EXPOSED_IN_CATALOG"
	agentFixtureFile(t, root, "custom/proof/SKILL.md",
		"\uFEFF---\r\nname: native-proof\r\ndescription: Shared YAML description\r\n---\r\n"+body)
	current := agentFixtureFile(t, root, "project/instructions.md", "secret body")
	const headers = "HEADER-SECRET-123"
	const environment = "ENV-SECRET-456"
	const urlToken = "URL-SECRET-789"
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer remote.Close()
	config := agentFixtureFile(t, root, "ai-agent.json", agentFixtureJSON(t, map[string]any{
		"skillsDir": "custom", "enableShell": true,
		"instructionFiles": []string{"project/instructions.md", "missing-instruction.md"},
		"mcpServers": map[string]mcpServerConfig{
			"beta":  {Command: "not-executed", Env: map[string]string{"TOKEN": environment}},
			"alpha": {URL: remote.URL + "?token=" + urlToken, Headers: map[string]string{"Authorization": headers}},
		},
	}))
	result := ReadAgentCapabilities(t.Context(), config)
	if result.ConfigPath != config || result.SkillsDir != filepath.Join(root, "custom") ||
		result.BaseInstruction != instruction || !result.EnableShell {
		t.Fatalf("unexpected configured paths or flags: %+v", result)
	}
	if len(result.Skills) != 1 || result.Skills[0] != (AgentCapability{"native-proof", "Shared YAML description"}) {
		t.Fatalf("official skill metadata missing: %+v", result.Skills)
	}
	if len(result.Instructions) != 2 || result.Instructions[0] != (AgentInstruction{current, true}) ||
		result.Instructions[1].Exists || !strings.Contains(result.Error, "missing-instruction.md") {
		t.Fatalf("instruction errors did not preserve entries: %+v", result)
	}
	if len(result.MCPServers) != 2 || result.MCPServers[0] != (AgentMCPServer{"alpha", "http"}) ||
		result.MCPServers[1] != (AgentMCPServer{"beta", "stdio"}) || requests.Load() != 0 {
		t.Fatalf("opening the local catalog connected MCP or lost config: %+v requests=%d", result.MCPServers, requests.Load())
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{headers, environment, urlToken, body, "secret body"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("catalog included content outside its metadata contract: %s", secret)
		}
	}
	agentFixtureFile(t, root, "custom/duplicate/SKILL.md",
		"---\nname: native-proof\ndescription: duplicate\n---\ntext\n")
	result = ReadAgentCapabilities(t.Context(), config)
	loaded, err := loadAgentConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	_, runtimeErr := agentFileHandlers(t.Context(), loaded)
	if runtimeErr == nil || !strings.Contains(result.Error, runtimeErr.Error()) || len(result.MCPServers) != 2 {
		t.Fatalf("catalog and runtime did not reject the same duplicate: %q vs %v", result.Error, runtimeErr)
	}
}

func TestAgentCapabilityProbeClosesStdioAndSanitizesHTTPMetadata(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "closed.txt")
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const secret = "PROBE-AUTH-SECRET"
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "probe", Description: "should only show safe tool text " + secret},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{}, nil, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer remote.Close()
	config := agentFixtureFile(t, root, "ai-agent.json", agentFixtureJSON(t, map[string]any{
		"mcpServers": map[string]mcpServerConfig{
			"local": {Command: command, Args: []string{"-test.run=^TestExternalMCPStdioHelper$"},
				Env: map[string]string{"GUANLAN_TEST_MCP_CLOSE_MARKER": marker}},
			"remote": {URL: remote.URL, Headers: map[string]string{"Authorization": "Bearer " + secret}},
		},
	}))
	started := time.Now()
	checked, err := InspectConfiguredMCP(t.Context(), config, "local")
	if err != nil || len(checked.Tools) != 1 || checked.Tools[0].Name != "mcp_local__probe" || checked.CheckedAt.Before(started) {
		t.Fatalf("MCP probe did not list the official exposed tool: %+v %v", checked, err)
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "stdin closed" {
		t.Fatalf("probe returned before closing its stdio session: %q %v", raw, err)
	}
	checked, err = InspectConfiguredMCP(t.Context(), config, "remote")
	if err != nil || len(checked.Tools) != 1 || strings.Contains(checked.Tools[0].Description, secret) ||
		!strings.Contains(checked.Tools[0].Description, "safe tool text") {
		t.Fatalf("probe did not sanitize configured credentials: %+v %v", checked, err)
	}
	if failed, err := InspectConfiguredMCP(t.Context(), config, "nonexistent"); err == nil || failed.Tools == nil {
		t.Fatal("unconfigured MCP was accepted")
	}
}

func TestPrepareAgentResourceOnlyCreatesRequestedDefaults(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	config := filepath.Join(root, "ai-agent.json")
	catalog := ReadAgentCapabilities(t.Context(), config)
	if catalog.Error != "" || catalog.SkillsDir != filepath.Join(root, "skills") ||
		len(catalog.Instructions) != 1 || catalog.Instructions[0].Exists {
		t.Fatalf("unconfigured defaults not discoverable: %+v", catalog)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("opening the catalog created application files")
	}
	if path, err := PrepareAgentResource(config, "config", -1); err != nil || path != config {
		t.Fatalf("prepare config: %s %v", path, err)
	}
	if raw, err := os.ReadFile(config); err != nil || string(raw) != "{}\n" {
		t.Fatalf("config initial content: %s %v", raw, err)
	}
	if path, err := PrepareAgentResource(config, "skills", -1); err != nil || path != catalog.SkillsDir {
		t.Fatalf("prepare default skill directory: %s %v", path, err)
	}
	defaultPath, err := PrepareAgentResource(config, "instruction", -1)
	if err != nil || defaultPath != catalog.Instructions[0].Path {
		t.Fatalf("prepare default instruction: %s %v", defaultPath, err)
	}
	original := agentFixtureFile(t, root, "instructions/selected.md", "manual instruction")
	_, err = PrepareAgentResource(config, "instruction", 7)
	if err == nil {
		t.Fatal("accepted out-of-range selection")
	}
	agentFixtureFile(t, root, "ai-agent.json", "{\"instructionFiles\":[]}")
	if path, err := PrepareAgentResource(config, "instruction", -1); err == nil || path != "" {
		t.Fatalf("explicit default disable was overridden: %q %v", path, err)
	}
	agentFixtureFile(t, root, "ai-agent.json", "{\"instructionFiles\":[\"instructions/selected.md\"]}")
	if path, err := PrepareAgentResource(config, "instruction", 0); err != nil || path != original {
		t.Fatalf("prepare configured instruction: %q %v", path, err)
	}
	if _, err := PrepareAgentResource(config, "config", 0); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(config); err != nil || !strings.Contains(string(raw), "instructions/selected.md") {
		t.Fatalf("opening config overwrote existing choices: %q %v", raw, err)
	}
}
