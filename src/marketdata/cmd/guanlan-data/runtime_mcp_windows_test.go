package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

// TestNativeMCPIgnoresDesktopFiles：原生 guanlan-data.exe 冷启动时，桌面留在各处的库、运行配置、
// 动态板块与快照链接都不读——CLI 是独立产品，观澜桌面只是使用者之一。
func TestNativeMCPIgnoresDesktopFiles(t *testing.T) {
	root, localData, cwd, appData := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("GUANLAN_MCP_CONFIG_DIR", "")
	t.Setenv("GUANLAN_MCP_DESKTOP_UI", "")
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localData)
	t.Setenv("GO_STOCK_ROOT_DIR", root)
	t.Setenv("WB_SNAPSHOT_CONFIG", "")
	t.Setenv(contract.ContractsDirEnv, "")

	exe := filepath.Join(t.TempDir(), "guanlan-data.exe")
	buildCtx, cancelBuild := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancelBuild()
	if raw, err := exec.CommandContext(buildCtx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("build native guanlan-data.exe: %v\n%s", err, raw)
	}
	// 桌面数据目录、旧版运行配置、可执行文件旁与工作目录下各放一份桌面库。
	for _, dir := range []string{filepath.Join(root, "data"), filepath.Join(cwd, "data")} {
		seedDesktopHistory(t, filepath.Join(dir, "stock.db"))
	}
	writeNativeFixture(t, filepath.Join(root, "data", "dynamic-boards.json"), []byte(`{"version":1,"boards":[{"id":"desktop-board"}]}`))
	snapshot := seedDesktopSnapshot(t, root)
	legacy, err := json.Marshal(map[string]any{"version": 1, "data_root": root,
		"history_db": filepath.Join(root, "data", "stock.db"), "snapshot_config": snapshot})
	if err != nil {
		t.Fatal(err)
	}
	writeNativeFixture(t, filepath.Join(appData, "Guanlan", "runtime.json"), legacy)

	cmd := exec.Command(exe, "mcp")
	cmd.Dir = cwd
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "guanlan-native-acceptance", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("native stdio handshake: %v\n%s", err, stderr.String())
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is missing its read-only annotation", tool.Name)
		}
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	wantTools := strings.Fields(`
anomaly_process board_members board_rank daily_bars data_coverage dynamic_boards fund_flow_history
futures_history get_current_time historical_bars historical_snapshot lhb market_rank market_state
minute_sparks policy_news_archive pool_snapshot review_market screener_catalog screener_draft
screener_indicators screener_study security_search stock_evidence_search stock_fundamentals
stock_notices stock_quote stock_research_reports stock_screener telegraph`)
	if !slices.Equal(names, wantTools) || tools.NextCursor != "" {
		t.Fatalf("tools/list = %v, want %v", names, wantTools)
	}
	call := func(name string, args map[string]any, wantIsError bool) gjson.Result {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError != wantIsError || len(res.Content) != 1 {
			t.Fatalf("%s = %+v, %v (wantIsError=%v)", name, res, err, wantIsError)
		}
		content, ok := res.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("%s content = %T", name, res.Content[0])
		}
		if err := contract.ValidatePacket([]byte(content.Text)); err != nil {
			t.Fatalf("%s packet: %v", name, err)
		}
		return gjson.Parse(content.Text)
	}
	if packet := call("get_current_time", nil, false); packet.Get("status").String() != "ok" || packet.Get("data.current_state.timezone").String() != "Asia/Shanghai" {
		t.Fatalf("clock packet: %s", packet.Raw)
	}
	if news := call("data_coverage", nil, false).Get("data.current_state.policy_news_archive"); news.Get("status").String() != "unconfigured" ||
		strings.Contains(news.Raw, "desktop-fixture") {
		t.Fatalf("data_coverage read a desktop archive: %s", news.Raw)
	}
	if packet := call("dynamic_boards", nil, true); packet.Get("status").String() != "unavailable" || strings.Contains(packet.Raw, "desktop-board") {
		t.Fatalf("dynamic_boards read the desktop file: %s", packet.Raw)
	}
	if packet := call("historical_snapshot", map[string]any{"action": "coverage"}, true); packet.Get("status").String() != "unavailable" || strings.Contains(packet.Raw, "2026-11-06") {
		t.Fatalf("historical_snapshot followed the desktop link: %s", packet.Raw)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close native MCP: %v", err)
	}
	if err := session.Wait(); err != nil {
		t.Fatalf("read native MCP stdout: %v", err)
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 0 {
		t.Fatalf("native server did not exit successfully: %v\n%s", cmd.ProcessState, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(localData, "Guanlan")); !os.IsNotExist(err) {
		t.Fatalf("CLI wrote into the desktop's local data: %v", err)
	}
	t.Logf("%d read-only tools; desktop stock.db / dynamic boards / snapshot link / runtime.json all ignored; exit=0", len(names))
}

func seedDesktopHistory(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE policy_news (source TEXT, date TEXT, deleted_at TEXT)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO policy_news (source, date) VALUES ('desktop-fixture', '2026-11-06')`)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatalf("seed %s: %v / %v", path, err, closeErr)
	}
}

func seedDesktopSnapshot(t *testing.T, root string) string {
	t.Helper()
	python, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"python": python, "script": "reader.py", "cwd": ".",
		"snapshots": []map[string]string{{"date": "2026-11-06", "time": "15:00", "facts": "facts.json"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeNativeFixture(t, filepath.Join(root, "reader.py"), nil)
	writeNativeFixture(t, filepath.Join(root, "facts.json"), []byte("{}"))
	path := filepath.Join(root, "snapshot-link.json")
	writeNativeFixture(t, path, raw)
	return path
}

func writeNativeFixture(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}
