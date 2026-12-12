package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
	_ "modernc.org/sqlite"
)

const productStoreChild = "GUANLAN_TEST_PRODUCT_STORE_CHILD"

var storePoolQuery = []string{"pool", "snapshot", "--date", "2026-12-04", "--view", "summary"}
var storeBarsQuery = []string{"stock", "bars", "--code", "sh600519", "--from", "2026-11-02", "--to", "2026-11-06"}

func TestProductStoreChild(t *testing.T) {
	if os.Getenv(productStoreChild) == "" {
		return
	}
	split := slices.Index(os.Args, "--")
	if split < 0 {
		t.Fatal("missing child CLI args")
	}
	tp, now := productStoreTape(t)
	useTape(t, tp)
	ctx := context.Background()
	mode := os.Getenv(productStoreChild)
	if mode == "prepare" || mode == "prepare-short" {
		sources.TDXFetch = preparationTDXRows
	}
	if mode == "prepare-recorded" {
		loadTDXPreparationTape(t)
	}
	if mode == "prepare-short" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		sources.TDXFetch = func(callCtx context.Context, date string) ([]market.TDXDailyRow, error) {
			<-callCtx.Done()
			return nil, callCtx.Err()
		}
	}
	resolve.FreezeSystemNow(now)
	args := os.Args[split+1:]
	err := run(ctx, args, os.Stdout, os.Stderr)
	if (mode == "prepare" || mode == "prepare-recorded") && (slices.Contains(args, "plan") || slices.Contains(args, "--offline")) && tp.requestCount() != 0 {
		fmt.Fprintln(os.Stderr, "offline preparation test attempted a network request")
		os.Exit(1)
	}
	if err != nil {
		if !isSilentError(err) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(exitCodeFor(err))
	}
	os.Exit(0)
}

func loadTDXPreparationTape(t *testing.T) {
	t.Helper()
	// The tape retains the same selected securities from each official full-market package.
	file, err := os.Open("testdata/replay/tdx-market-preparation.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	var tape map[string][]market.TDXDailyRow
	if err := json.NewDecoder(gz).Decode(&tape); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(ctx context.Context, date string) ([]market.TDXDailyRow, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, found := tape[date]
		if !found {
			return nil, fmt.Errorf("TDX preparation tape has no rows for %s", date)
		}
		return rows, nil
	}
}

func productStoreTape(t *testing.T) (*tape, time.Time) {
	t.Helper()
	f, err := os.Open("testdata/replay/tape.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var file tapeFile
	err = json.NewDecoder(gz).Decode(&file)
	gz.Close()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	tp := &tape{byKey: make(map[string]tapeExchange, len(file.Exchanges))}
	for _, ex := range file.Exchanges {
		tp.byKey[ex.Request] = ex
	}
	return tp, file.Now
}

func storeChild(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	config := t.TempDir()
	argv := append([]string{"-test.run=^TestProductStoreChild$", "--", "--data-dir", dir}, args...)
	cmd := exec.CommandContext(t.Context(), os.Args[0], argv...)
	cmd.Env = append(os.Environ(), productStoreChild+"=1", cliChildEnv+"=",
		"APPDATA="+config, "XDG_CONFIG_HOME="+config, "HOME="+config, "LOCALAPPDATA="+config,
		"FUYAO_API_KEY=test-key", "TICKFLOW_API_KEY=")
	return cmd
}

func readChildPacket(t *testing.T, cmd *exec.Cmd) gjson.Result {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("child: %v: %s\n%s", err, stderr.String(), out)
	}
	if err := contract.ValidatePacket(out); err != nil {
		t.Fatalf("child packet: %v: %s", err, out)
	}
	return gjson.ParseBytes(out)
}

func businessState(t *testing.T, raw string) []byte {
	t.Helper()
	var packet any
	if err := json.Unmarshal([]byte(raw), &packet); err != nil {
		t.Fatal(err)
	}
	var dropFetchTime func(any)
	dropFetchTime = func(value any) {
		switch x := value.(type) {
		case map[string]any:
			delete(x, "fetched_at")
			for _, child := range x {
				dropFetchTime(child)
			}
		case []any:
			for _, child := range x {
				dropFetchTime(child)
			}
		}
	}
	dropFetchTime(packet)
	out, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStoreSurvivesProcessRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	for _, query := range [][]string{storePoolQuery, storeBarsQuery} {
		online := readChildPacket(t, storeChild(t, dir, query...))
		offline := readChildPacket(t, storeChild(t, dir, append([]string{"--offline"}, query...)...))
		want := online.Get("data.current_state")
		got := offline.Get("data.current_state")
		if !want.Exists() || !got.Exists() || !bytes.Equal(businessState(t, want.Raw), businessState(t, got.Raw)) {
			t.Fatalf("%v: current_state after restart differs\nonline=%s\noffline=%s", query, want.Raw, got.Raw)
		}
		if online.Get("status").String() == "ok" && offline.Get("status").String() != "ok" {
			t.Fatalf("%v: offline became %s", query, offline.Get("status"))
		}
	}
}

func TestStoreSchemaNewerIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	readChildPacket(t, storeChild(t, dir, storePoolQuery...))
	path := filepath.Join(dir, "market.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE market_metadata SET schema_version = 999"); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	readChildPacket(t, storeChild(t, dir, append([]string{"--offline"}, storePoolQuery...)...))
	// 普通查询（默认可写）照常出包，只读降级并在 note 写明原因；显式写入（data prepare）才报版本错误。
	read := readChildPacket(t, storeChild(t, dir, storePoolQuery...))
	if read.Get("status").String() == "unavailable" || !strings.Contains(read.Get("note").String(), "schema_version=999") {
		t.Fatalf("newer DB should be read with a note: %s", read.Raw)
	}
	out, err := storeChild(t, dir, append([]string{"data", "prepare", "--"}, storePoolQuery...)...).CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("schema_version=999")) {
		t.Fatalf("newer write: %v %s", err, out)
	}
	last, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(first, last) {
		t.Fatalf("newer DB modified: %v", err)
	}
}

func TestMCPDefaultsToReadOnlyStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	runPool := func(flags ...string) {
		t.Helper()
		args := append([]string{"mcp"}, flags...)
		c := mcp.NewClient(&mcp.Implementation{Name: "m2b-test", Version: "1"}, nil)
		session, err := c.Connect(t.Context(), &mcp.CommandTransport{Command: storeChild(t, dir, args...)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "pool_snapshot", Arguments: map[string]any{"date": "2026-12-04", "view": "summary"}})
		if err != nil || result.IsError {
			t.Fatalf("pool tool: %v %+v", err, result)
		}
	}
	file := filepath.Join(dir, "market.db")
	runPool()
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default MCP created DB: %v", err)
	}
	runPool("--store-write")
	before, err := os.ReadFile(file)
	if err != nil || len(before) == 0 {
		t.Fatalf("write-enabled MCP DB: %v", err)
	}
	runPool()
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("default MCP changed DB: %v", err)
	}
}

func TestSharedDataDirConcurrentWriters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	queries := [][]string{storePoolQuery, storePoolQuery, storeBarsQuery}
	cmds := make([]*exec.Cmd, len(queries))
	outputs := make([]bytes.Buffer, len(queries))
	for i, args := range queries {
		cmds[i] = storeChild(t, dir, args...)
		cmds[i].Stdout = &outputs[i]
		cmds[i].Stderr = &outputs[i]
		if err := cmds[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil || bytes.Contains(outputs[i].Bytes(), []byte("database is locked")) || !gjson.GetBytes(outputs[i].Bytes(), "data.current_state").Exists() {
			t.Errorf("writer %d: %v\n%s", i, err, outputs[i].String())
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "market.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rows, keys int
	err = db.QueryRow("SELECT count(*) FROM resolve_records WHERE finalized").Scan(&rows)
	if err != nil {
		t.Fatal(err)
	}
	err = db.QueryRow("SELECT count(*) FROM (SELECT DISTINCT dataset,subject,date,params FROM resolve_records WHERE finalized)").Scan(&keys)
	if err != nil || rows == 0 || rows != keys {
		t.Fatalf("finalized rows=%d keys=%d err=%v", rows, keys, err)
	}
}

func TestStaticCommandsCreateNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "unused")
	for _, args := range [][]string{{"--help"}, {"version"}, {"screen", "catalog"}} {
		if out, err := storeChild(t, dir, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	cmd := storeChild(t, dir, "review", "market", "--view", "schema", "--date", "2026-12-04")
	out, err := cmd.Output()
	if _, normalGap := err.(*exec.ExitError); !normalGap || !gjson.GetBytes(out, "errors.history").Exists() {
		t.Fatalf("schema in an empty profile: %v %s", err, out)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("static commands touched data dir: %v", err)
	}
}
