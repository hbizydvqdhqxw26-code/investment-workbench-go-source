//go:build live

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

func runM3dColdMatrix(t *testing.T, root, day string,
	command func(context.Context, string, bool, ...string) *exec.Cmd,
	open func(context.Context, string, bool, bool) (*mcp.ClientSession, error),
) {
	t.Helper()
	var attempted atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempted.Add(1)
		http.Error(w, "outbound requests are disabled during offline replay", http.StatusBadGateway)
	}))
	defer proxy.Close()
	block := func(t *testing.T, dir string) {
		t.Helper()
		config := filepath.Join(root, "config-"+filepath.Base(dir))
		if runtime.GOOS == "darwin" {
			config = filepath.Join(config, "Library", "Application Support")
		}
		config = filepath.Join(config, "guanlan-data")
		if err := os.MkdirAll(config, 0o700); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(map[string]any{"proxy_url": proxy.URL, "proxy_domains": []string{
			"eastmoney.com", "gtimg.cn", "sina.com.cn", "sinajs.cn", "cninfo.com.cn", "dfcfw.com", "szse.cn", "sse.com.cn",
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, "market-egress.json"), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type query struct {
		name, args, tool, input string
		extra, stock            bool
	}
	cases := []query{
		{"lhb_summary", "lhb summary --date @D", "lhb", `{"date":"@D","view":"summary"}`, false, false},
		{"lhb_cross", "lhb cross --date @D --limit 8", "lhb", `{"date":"@D","view":"cross","limit":8}`, false, false},
		{"lhb_rank", "lhb rank --date @D --limit 8", "lhb", `{"date":"@D","view":"rank","limit":8}`, false, false},
		{"lhb_seats", "lhb seats --date @D --code sh600519", "lhb", `{"date":"@D","view":"seats","code":"sh600519"}`, true, false},
		{"board_members", "board members --code BK0475", "board_members", `{"code":"BK0475"}`, false, false},
		{"notices", "stock notices --code sh600519 --limit 5", "stock_notices", `{"code":"sh600519","limit":5}`, false, true},
		{"reports", "stock reports --code sh600519 --limit 5 --days 30", "stock_research_reports", `{"code":"sh600519","limit":5,"days":30}`, false, true},
		{"fundamentals", "stock fundamentals --code sh600519", "stock_fundamentals", `{"code":"sh600519"}`, false, true},
		{"quote", "stock quote --code sh600519", "stock_quote", `{"code":"sh600519"}`, false, true},
		{"evidence", "stock evidence --code sh600519 --query 分红", "stock_evidence_search", `{"code":"sh600519","query":"分红"}`, true, true},
		{"evidence_page", "stock evidence --document-id cninfo:2026-11-28/1225692801.PDF --page 1", "stock_evidence_search", `{"document_id":"cninfo:2026-11-28/1225692801.PDF","page":1}`, false, true},
	}
	for _, tc := range cases {
		for _, viaMCP := range []bool{false, true} {
			entry := "CLI_" + tc.name
			if viaMCP {
				entry = "MCP_" + tc.name
			}
			t.Run(entry, func(t *testing.T) {
				base := filepath.Join(root, "m3d-"+entry)
				call := func(dir string, offline, writable bool) ([]byte, bool) {
					ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
					defer cancel()
					if viaMCP {
						session, err := open(ctx, dir, offline, writable)
						if err != nil {
							t.Fatal(err)
						}
						defer session.Close()
						input := json.RawMessage(strings.ReplaceAll(tc.input, "@D", day))
						result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: input})
						if err != nil || result == nil || len(result.Content) != 1 {
							t.Fatalf("MCP %s did not return one C06 content block: %v", tc.tool, err)
						}
						content, ok := result.Content[0].(*mcp.TextContent)
						if !ok {
							t.Fatal("MCP result is not a C06 text packet")
						}
						return []byte(content.Text), result.IsError
					}
					args := strings.Fields(strings.ReplaceAll(tc.args, "@D", day))
					if !writable && !offline {
						args = append([]string{"--no-store"}, args...)
					}
					var stderr bytes.Buffer
					cmd := command(ctx, dir, offline, args...)
					cmd.Stderr = &stderr
					raw, err := cmd.Output()
					if len(raw) == 0 {
						t.Fatalf("CLI returned no C06 packet: %v %s", err, stderr.String())
					}
					return raw, err != nil
				}
				check := func(raw []byte, failed bool, mode string) string {
					t.Helper()
					status, gaps := coldMatrixStatus(raw, "", nil)
					allowed := status == contract.StatusOK || tc.extra &&
						(tc.name == "lhb_seats" && status == contract.StatusEmpty || tc.name == "evidence" && status == contract.StatusPartial)
					if failed || !allowed {
						t.Fatalf("%s status=%s failed=%v detail=%s", mode, status, failed, gaps)
					}
					return status
				}
				if tc.stock {
					cold := base + "-cold"
					block(t, cold)
					empty, isError := call(cold, true, false)
					status, _ := coldMatrixStatus(empty, "", nil)
					if status != contract.StatusUnavailable || !isError || gjson.GetBytes(empty, "errors.cache").String() == "" {
						t.Fatalf("empty offline prerequisite failed: %s", empty)
					}
				}
				online, onlineErr := call(base, false, true)
				first := check(online, onlineErr, "online")
				block(t, base)
				offline, offlineErr := call(base, true, false)
				cached := check(offline, offlineErr, "offline")
				if gjson.GetBytes(offline, "layer").String() != "frozen" {
					t.Fatal("offline packet did not identify its frozen layer")
				}
				for _, field := range []string{"status", "provider", "as_of", "fetched_at", "errors", "data"} {
					a, b := gjson.GetBytes(online, field).Value(), gjson.GetBytes(offline, field).Value()
					if !reflect.DeepEqual(a, b) {
						t.Errorf("offline %s differs from online", field)
					}
				}
				readonly := base + "-readonly"
				read, readErr := call(readonly, false, false)
				readStatus := check(read, readErr, "read-only")
				if _, err := os.Stat(filepath.Join(readonly, "market.db")); !os.IsNotExist(err) {
					t.Errorf("read-only opened a writable market.db: %v", err)
				}
				t.Logf("%s online=%s offline=%s read-only=%s same-data=true", entry, first, cached, readStatus)
			})
		}
	}
	if got := attempted.Load(); got != 0 {
		t.Errorf("strict offline replay initiated %d external proxy requests", got)
	}
	t.Logf("M3D_MATRIX sample=%s denied-proxy-requests=%d", day, attempted.Load())
}
