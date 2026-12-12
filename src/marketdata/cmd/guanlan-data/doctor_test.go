package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

func TestDoctorReportsWithoutNetwork(t *testing.T) {
	const placeholder = "doctor-fixture-key-value"
	inst := newConfigInstance(t, "doctor", placeholder)
	ctx := t.Context()
	empty := inst.run(t, ctx, "data", "doctor")
	state := empty.Get("data.current_state")
	if empty.Get("projection").String() != "data_doctor" || state.Get("data_dir.exists").Bool() ||
		!state.Get("config_files.market-api-keys\\.json.valid").Bool() ||
		state.Get("api_keys.fuyao.source").String() != "local" {
		t.Fatal("doctor did not report the empty profile and its configured key source")
	}
	if _, err := os.Stat(inst.dataDir); !os.IsNotExist(err) {
		t.Fatalf("doctor touched the empty data directory: %v", err)
	}
	readChildPacket(t, storeChild(t, inst.dataDir, storePoolQuery...))
	db := filepath.Join(inst.dataDir, "market.db")
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	populated := inst.run(t, ctx, "data", "doctor")
	state = populated.Get("data.current_state")
	if !state.Get("data_dir.exists").Bool() || !state.Get("data_dir.writable").Bool() ||
		state.Get("schema_version").Int() < 1 || len(state.Get("coverage").Array()) == 0 {
		t.Fatalf("doctor did not report database coverage: %s", state.Get("coverage").Raw)
	}
	after, err := os.ReadFile(db)
	if err != nil || string(before) != string(after) {
		t.Fatalf("doctor modified the database: %v", err)
	}
	if len(inst.proxy.snapshot()) != 0 || strings.Contains(empty.Raw, placeholder) || strings.Contains(populated.Raw, placeholder) {
		t.Fatal("doctor contacted a network provider or disclosed its key")
	}
}

func TestM4aDoctorMCPUsesStandaloneProfile(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "profile-private")
	readChildPacket(t, storeChild(t, dataDir, storePoolQuery...))
	local := readChildPacket(t, storeChild(t, dataDir, "data", "doctor")).Get("data.current_state")
	command := storeChild(t, dataDir, "--offline", "mcp")
	client := mcp.NewClient(&mcp.Implementation{Name: "m4a-doctor-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "data_coverage", Arguments: map[string]string{"view": "doctor"}})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("doctor failed: result=%+v error=%v", result, err)
	}
	raw := result.Content[0].(*mcp.TextContent).Text
	if err := contract.ValidatePacket([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	state := gjson.Get(raw, "data.current_state")
	for _, field := range []string{"schema_version", "version", "commit", "protocol", "data_dir.exists", "api_keys.fuyao.source"} {
		if !state.Get(field).Exists() || state.Get(field).Raw != local.Get(field).Raw {
			t.Errorf("CLI and MCP diagnosis differ for %s", field)
		}
	}
	if state.Get("coverage.dataset_count").Int() == 0 || state.Get("coverage.dataset_count").Int() != int64(len(local.Get("coverage").Array())) {
		t.Fatal("MCP diagnosis did not inspect the opened market database")
	}
	private, _ := json.Marshal(dataDir)
	if strings.Contains(raw, "test-key") || strings.Contains(raw, strings.Trim(string(private), `"`)) || state.Get("data_dir.path").Exists() || state.Get("config_dir.path").Exists() {
		t.Fatal("MCP diagnosis disclosed a credential or profile path")
	}
}
