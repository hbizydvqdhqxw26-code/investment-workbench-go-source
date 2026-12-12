//go:build live

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/product"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

func runM4aColdMatrix(t *testing.T, root, day string,
	command func(context.Context, string, bool, ...string) *exec.Cmd,
	open func(context.Context, string, bool, bool) (*mcp.ClientSession, error),
) {
	t.Helper()
	var outbound atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		outbound.Add(1)
		http.Error(w, "offline M4a replay must not connect", http.StatusBadGateway)
	}))
	defer proxy.Close()
	block := func(t *testing.T, dir string) {
		t.Helper()
		config := filepath.Join(root, "config-"+filepath.Base(dir))
		if runtime.GOOS == "darwin" {
			config = filepath.Join(config, "Library", "Application Support")
		}
		config = filepath.Join(config, product.DirName)
		if err := os.MkdirAll(config, 0o700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(map[string]any{
			"proxy_url": proxy.URL, "proxy_domains": []string{"cls.cn", "eastmoney.com", "szse.cn", "sse.com.cn", "sina.com.cn", "gtimg.cn"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, "market-egress.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cli := func(t *testing.T, dir string, offline bool, args ...string) gjson.Result {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		var stderr bytes.Buffer
		cmd := command(ctx, dir, offline, args...)
		cmd.Stderr = &stderr
		raw, err := cmd.Output()
		if checkErr := contract.ValidatePacket(raw); checkErr != nil {
			t.Fatalf("CLI %q did not return C06: %v / %v / %s", args, err, checkErr, stderr.String())
		}
		return gjson.ParseBytes(raw)
	}
	call := func(t *testing.T, dir string, offline, writable bool, name, args string) gjson.Result {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		session, err := open(ctx, dir, offline, writable)
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		reply, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
		if err != nil || reply == nil || len(reply.Content) != 1 {
			t.Fatalf("MCP %s read failed: %v", name, err)
		}
		content, ok := reply.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("MCP %s did not return a text packet", name)
		}
		if err := contract.ValidatePacket([]byte(content.Text)); err != nil {
			t.Fatalf("MCP %s: %v", name, err)
		}
		return gjson.Parse(content.Text)
	}
	observe := func(t *testing.T, p gjson.Result, value string) {
		t.Helper()
		status, detail := coldMatrixStatus([]byte(p.Raw), "", nil)
		if status != contract.StatusOK && status != contract.StatusPartial || !p.Get(value).Exists() || p.Get(value).Type == gjson.Null {
			t.Fatalf("missing %s, status=%s, %s", value, status, detail)
		}
	}
	t.Run("gross_archive_online_offline_readonly", func(t *testing.T) {
		date, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		thirdFriday := (int(time.Friday)-int(date.AddDate(0, 0, 1-date.Day()).Weekday())+7)%7 + 15
		if date.Day() > thirdFriday {
			date = date.AddDate(0, 1, 1-date.Day())
		}
		code := date.Format("IF0601")
		for _, tc := range []struct {
			name, tool, input, field string
			args                     []string
		}{
			{"futures", "futures_history", fmt.Sprintf(`{"contract":%q,"start_date":%q,"end_date":%q}`, code, day, day),
				"data.process.0.net_position", []string{"history", "futures", "--contract", code, "--from", day, "--to", day}},
			{"telegraph", "telegraph", `{"limit":5}`, "data.process.0.source_id", []string{"news", "telegraph", "--limit", "5"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				for _, surface := range []string{"CLI", "MCP"} {
					t.Run(surface, func(t *testing.T) {
						dir := filepath.Join(root, "m4a-"+tc.name+"-"+surface)
						query := func(dir string, offline, writable bool) gjson.Result {
							if surface == "MCP" {
								return call(t, dir, offline, writable, tc.tool, tc.input)
							}
							args := tc.args
							if !offline && !writable {
								args = append([]string{"--no-store"}, args...)
							}
							return cli(t, dir, offline, args...)
						}
						online := query(dir, false, true)
						observe(t, online, tc.field)
						block(t, dir)
						offline := query(dir, true, false)
						observe(t, offline, tc.field)
						if online.Get("data.process").Raw != offline.Get("data.process").Raw {
							t.Fatalf("archived rows differ: online %s vs offline %s", online.Get("data.process"), offline.Get("data.process"))
						}
						readOnlyDir := dir + "-readonly"
						readOnly := query(readOnlyDir, false, false)
						observe(t, readOnly, tc.field)
						if _, err := os.Stat(readOnlyDir); !os.IsNotExist(err) {
							t.Fatalf("read-only query wrote profile files: %v", err)
						}
						t.Logf("online=%s offline=%s readonly=%s date=%s verified=%s",
							online.Get("status"), offline.Get("status"), readOnly.Get("status"), day, offline.Get(tc.field))
					})
				}
			})
		}
	})
	t.Run("explicit_import_and_archive_views", func(t *testing.T) {
		dir := filepath.Join(root, "m4a-imported")
		author := filepath.Join(root, "m4a-legacy.db")
		m4aLegacyArchive(t, author)
		boards := filepath.Join(root, "m4a-boards.json")
		if err := os.WriteFile(boards, []byte(`{"version":1,"boards":[{"id":"m4a","name":"验收板块"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		imported := cli(t, dir, true, "data", "import", "--from-stock-db", author, "--boards-file", boards)
		if imported.Get("status").String() != contract.StatusOK {
			t.Fatalf("isolated WAL fixture import: %s", imported.Raw)
		}
		block(t, dir)
		for _, tc := range []struct{ tool, args, field string }{
			{"futures_history", `{"contract":"IF2612","start_date":"2026-12-04","end_date":"2026-12-04"}`, "data.process.0.net_position"},
			{"fund_flow_history", `{"kind":"industry","code":"BK0475","start_date":"2026-12-04","end_date":"2026-12-04"}`, "data.process.0.net_inflow"},
			{"policy_news_archive", `{"start_date":"2026-12-04","end_date":"2026-12-04"}`, "data.process.0.title"},
			{"telegraph", `{"article_ids":["42"]}`, "data.process.0.source_id"},
			{"anomaly_process", `{"code":"sh600519","date":"2026-12-04"}`, "data.process.events.0.evidence_id"},
			{"dynamic_boards", `{}`, "data.current_state.boards.0.spec.id"},
			{"review_market", `{"view":"catalysts","date":"2026-12-04","days":1,"codes":["sh600519"]}`, "data.current_state.rows.0.source_id"},
			{"data_coverage", `{"view":"coverage"}`, "data.current_state.policy_news_archive.policy_news_rows"},
			{"data_coverage", `{"view":"doctor"}`, "data.current_state"},
		} {
			p := call(t, dir, true, false, tc.tool, tc.args)
			observe(t, p, tc.field)
			t.Logf("imported fixture %s %s", tc.tool, p.Get("status"))
		}
		cost := call(t, dir, true, false, "review_market", `{"view":"cost_matrix","date":"2026-12-04","anchors":["2026-12-04"],"codes":["sh600519"]}`)
		if cost.Get("projection").String() != "cost_matrix" {
			t.Fatalf("MCP review_market did not route cost_matrix: %s", cost.Raw)
		}
		t.Logf("cost_matrix with no daily bundle reports %s", cost.Get("status"))
	})
	if n := outbound.Load(); n != 0 {
		t.Errorf("M4a offline replay attempted %d outbound proxy requests", n)
	}
	t.Logf("M4A_MATRIX date=%s denied-proxy-requests=%d", day, outbound.Load())
}
