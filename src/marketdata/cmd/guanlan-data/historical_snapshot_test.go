package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const externalSnapshotPacket = `{"layer":"frozen","provider":"tickflow","projection":"market_snapshot.members","params":{"group":"unknown","limit":1},"as_of":"2026-11-04 15:00:00","fetched_at":null,"status":"ok","errors":{},"note":null,"units":{"amount_yuan":"元","delta":"百分点"},"total_rows":2,"returned_rows":1,"truncated":true,"has_more":true,"next_cursor":"opaque:fixture","data":{"rows":[{"amount_yuan":9007199254740993,"pct":null,"evidence":"/items/bj920000"}]}}`
const unavailableSnapshotPacket = `{"layer":"frozen","provider":null,"projection":"market_snapshot.members","params":{},"as_of":null,"fetched_at":null,"status":"unavailable","errors":{"request":"cursor mismatch"},"note":"cursor mismatch","data":null}`

func TestMain(m *testing.M) {
	if os.Getenv("GUANLAN_SNAPSHOT_TEST_CHILD") == "1" && len(os.Args) > 1 && os.Args[1] == "-B" {
		os.Exit(snapshotTestReader(os.Args[1:]))
	}
	if os.Getenv(cliChildEnv) != "" {
		os.Exit(runCLIChild(os.Args[1:]))
	}
	dir, err := os.MkdirTemp("", "guanlan-cli-test-data-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("LOCALAPPDATA", dir)
	_ = os.Setenv("XDG_DATA_HOME", dir)
	if runtime.GOOS == "darwin" {
		_ = os.Setenv("HOME", dir)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func snapshotTestReader(args []string) int {
	cwd, err := os.Getwd()
	if err != nil || filepath.Clean(cwd) != filepath.Clean(os.Getenv("GUANLAN_SNAPSHOT_TEST_CWD")) || len(args) < 10 || args[2] != "utf8" || args[4] != "2026-11-04" || args[5] != "--time" || args[6] != "15:00:00" || args[7] != "--facts" {
		return 3
	}
	if args[9] == "series" {
		var registry struct {
			Window  int
			History []struct{ Date string }
		}
		if json.NewDecoder(os.Stdin).Decode(&registry) != nil || registry.Window != 3 ||
			len(registry.History) != 1 || registry.History[0].Date != "2026-11-03" {
			return 3
		}
		fmt.Println(`{"layer":"frozen","provider":"tickflow","projection":"market_snapshot.series","params":{},"as_of":"2026-11-04 15:00:00","fetched_at":null,"status":"ok","errors":{},"note":null,"units":{},"data":{"baseline_date":"2026-11-04","rows":[{"date":"2026-11-03","as_of":"2026-11-03 15:00:00","metrics":{"median_return_pct":1}},{"date":"2026-11-04","as_of":"2026-11-04 15:00:00","metrics":{"median_return_pct":2}}]}}`)
		return 0
	}
	if args[9] == "summary" {
		if os.WriteFile(os.Getenv("GUANLAN_SNAPSHOT_TEST_MARKER"), []byte("started"), 0o600) != nil {
			return 3
		}
		time.Sleep(20 * time.Second)
		return 3
	}
	for _, arg := range args[9:] {
		if arg == "--group=not-a-group" {
			fmt.Fprintln(os.Stderr, "argument --group: invalid choice: 'not-a-group'")
			return 2
		}
		if arg == "--cursor=bad" {
			fmt.Println(unavailableSnapshotPacket)
			return 2
		}
	}
	if strings.Join(args[9:], " ") != "members --group=unknown --limit 1 --cursor=opaque:prior" {
		return 3
	}
	payload, err := os.ReadFile(args[8])
	if err != nil {
		return 3
	}
	fmt.Println(string(payload))
	return 0
}

func snapshotProfileFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	python, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := map[string]any{"python": python, "script": "reader.py", "cwd": ".", "snapshots": []map[string]string{
		{"date": "2026-11-04", "time": "15:00", "facts": "facts.json"},
		{"date": "2026-11-03", "time": "15:00", "facts": "facts.json"},
		{"date": "2026-11-05", "time": "15:00:00", "facts": "absent.json"},
	}}
	profile, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range map[string][]byte{"reader.py": {}, "facts.json": []byte(externalSnapshotPacket), "snapshot-link.json": profile} {
		if err := os.WriteFile(filepath.Join(root, name), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "snapshot-link.json"))
	t.Setenv("GUANLAN_SNAPSHOT_TEST_CHILD", "1")
	t.Setenv("GUANLAN_SNAPSHOT_TEST_CWD", root)
	return root
}

func TestHistoricalSnapshotCLIAndMCP(t *testing.T) {
	root := snapshotProfileFixture(t)
	t.Setenv("GUANLAN_DATA_TEST_CHILD", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := func(args ...string) *exec.Cmd {
		return exec.CommandContext(t.Context(), executable, append([]string{"-test.run=^TestChildGuanlanData$", "--"}, args...)...)
	}
	var stderr bytes.Buffer
	cmd := child("mcp")
	cmd.Stderr = &stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "acceptance", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("MCP handshake: %v, %s", err, stderr.String())
	}
	defer session.Close()
	for _, tc := range []struct {
		args []string
		in   map[string]any
		want string
	}{
		{[]string{"--action", "members", "--date", "2026-11-04", "--group", "unknown", "--limit", "1", "--cursor", "opaque:prior"}, map[string]any{"action": "members", "date": "2026-11-04", "group": "unknown", "limit": 1, "cursor": "opaque:prior"}, externalSnapshotPacket},
		{[]string{"--action", "members", "--date", "2026-11-04", "--cursor", "bad"}, map[string]any{"action": "members", "date": "2026-11-04", "cursor": "bad"}, unavailableSnapshotPacket},
		{[]string{"--action", "summary", "--date", "2026-11-02"}, map[string]any{"action": "summary", "date": "2026-11-02"}, "未登记冻结快照"},
		{[]string{"--action", "summary", "--date", "2026-11-05"}, map[string]any{"action": "summary", "date": "2026-11-05"}, "冻结事实文件不可用"},
		{[]string{"--action", "members", "--date", "2026-11-04", "--group", "not-a-group"}, map[string]any{"action": "members", "date": "2026-11-04", "group": "not-a-group"}, "invalid choice: 'not-a-group'"},
		{[]string{"--action", "series", "--date", "2026-11-04", "--window", "3"}, map[string]any{"action": "series", "date": "2026-11-04", "window": 3}, `"median_return_pct":{"pct":null,"samples":1`},
		{nil, map[string]any{}, `"status":"file_present"`},
	} {
		cli, err := child(append([]string{"historical-snapshot"}, tc.args...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		if err := contract.ValidatePacket(cli); err != nil {
			t.Fatal(err)
		}
		raw := strings.TrimRight(string(cli), "\r\n")
		if !strings.Contains(raw, tc.want) || strings.Contains(raw, "reader.py") || strings.Contains(raw, "facts.json") {
			t.Fatalf("unexpected snapshot packet: %s", raw)
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "historical_snapshot", Arguments: tc.in})
		// 标准 isError 语义：恰好在 C06 status=unavailable 时为 true，正文仍是同一份包。
		var head struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(cli, &head)
		if err != nil || result.IsError != (head.Status == "unavailable") || len(result.Content) != 1 {
			t.Fatalf("snapshot tool result = %+v, %v", result, err)
		}
		if block, ok := result.Content[0].(*mcp.TextContent); !ok || block.Text != raw {
			t.Fatal("CLI and MCP text differ")
		}
	}
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(root, "missing-link.json"))
	cli, err := child("historical-snapshot").Output()
	if err != nil || !strings.Contains(string(cli), `"status":"unavailable"`) || !strings.Contains(string(cli), "WB_SNAPSHOT_CONFIG") {
		t.Fatalf("missing profile did not report unavailable: %s, %v", cli, err)
	}
}

func TestHistoricalSnapshotCancelsReader(t *testing.T) {
	root := snapshotProfileFixture(t)
	marker := filepath.Join(root, "reader-started")
	t.Setenv("GUANLAN_SNAPSHOT_TEST_MARKER", marker)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := capability.HistoricalSnapshot(ctx, capability.HistoricalSnapshotInput{Action: "summary", Date: "2026-11-04"})
		result <- err
	}()
	startDeadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("reader returned before marker: %v", err)
		default:
		}
		if time.Now().After(startDeadline) {
			t.Fatal("reader did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel result = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not stop the reader")
	}
}
