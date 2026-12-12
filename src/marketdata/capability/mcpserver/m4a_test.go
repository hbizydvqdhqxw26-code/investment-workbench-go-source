package mcpserver

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tidwall/gjson"
)

func TestM4aMCPExperienceUpgrade(t *testing.T) {
	seedReviewArchive(t)
	profile := t.TempDir()
	archive := filepath.Join(profile, "archive.db")
	db, err := sql.Open("sqlite", archive)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, statement := range []string{
		`CREATE TABLE telegraph_list(id INTEGER PRIMARY KEY,source_id TEXT,source TEXT,data_time TEXT,title TEXT,content TEXT,url TEXT,is_red INTEGER,deleted_at DATETIME)`,
		`CREATE TABLE stock_change_history(id INTEGER PRIMARY KEY,change_date TEXT,change_time TEXT,stock_code TEXT,stock_name TEXT,change_type INTEGER,type_name TEXT,volume INTEGER,price REAL,change_rate REAL,amount REAL,industry TEXT,concept TEXT)`,
		`INSERT INTO telegraph_list VALUES(1,'m4a-today','财联社','2026-11-30 12:00:00+08:00','000001：采购合同','原文','https://example.invalid/1',0,NULL)`,
		`INSERT INTO telegraph_list VALUES(2,'m4a-prior','财联社','2026-11-29 12:00:00+08:00','000001：回购','前日原文','https://example.invalid/2',0,NULL)`,
	} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	const key, proxySecret = "m4a-doctor-key-fixture", "m4a-proxy-secret-fixture"
	t.Setenv("TICKFLOW_API_KEY", key)
	t.Cleanup(market.UseProviderKeysFile(""))
	egressPath := filepath.Join(profile, "market-egress.json")
	// The domain list accepts arbitrary configuration text. Keep it private even if it looks like a provider domain.
	body, err := json.Marshal(map[string]any{"proxy_url": "http://test:" + proxySecret + "@127.0.0.1:1", "proxy_domains": []string{profile, key}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(egressPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(egress.UseConfig(egressPath))
	session := connect(t, capability.AnomalySource{HistoryDB: archive})
	ctx := t.Context()
	call := func(t *testing.T, tool string, args map[string]any, projection string) gjson.Result {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		packet := result.Content[0].(*mcp.TextContent).Text
		if result.StructuredContent == nil || gjson.Get(packet, "projection").String() != projection {
			t.Fatalf("%s %v: expected C06 projection %s, received %s", tool, args, projection, packet)
		}
		if err := contract.ValidatePacket([]byte(packet)); err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return gjson.Parse(packet)
	}
	t.Run("handshake_and_budget", func(t *testing.T) {
		instructions := session.InitializeResult().Instructions
		if n := len(instructions); n == 0 || n > 1500 {
			t.Errorf("instructions: %d bytes exceeds 1..1500", n)
		}
		for _, text := range []string{"微观", "昨日", "新闻", "lhb seats", "单日", "三日", "stock_notices", "stock_evidence_search", "historical_bars", "minute", "data_coverage(view=doctor)"} {
			if !strings.Contains(instructions, text) {
				t.Errorf("missing instruction %q", text)
			}
		}
		list, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(list.Tools)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Tools) != 30 || len(raw) > 62000 {
			t.Fatalf("tools/list %d tools, %d bytes", len(list.Tools), len(raw))
		}
		t.Logf("%d tools, %d list bytes, %d instruction bytes", len(list.Tools), len(raw), len(instructions))
	})
	t.Run("cost_matrix_anchors", func(t *testing.T) {
		p := call(t, "review_market", map[string]any{"view": "cost_matrix", "date": "2026-11-30", "codes": []string{"sz000001"}, "anchors": []string{"2026-11-26"}}, "cost_matrix")
		if p.Get("data.current_state.rows.0.anchors.2026-11-26.vwap").Float() != 10 {
			t.Fatalf("requested anchor VWAP missing: %s", p.Raw)
		}
	})
	t.Run("catalysts_days", func(t *testing.T) {
		p := call(t, "review_market", map[string]any{"view": "catalysts", "date": "2026-11-30", "days": 1, "codes": []string{"sz000001"}}, "catalysts")
		if rows := p.Get("data.current_state.rows").Array(); len(rows) != 1 || rows[0].Get("source_id").String() != "m4a-today" || p.Get("params.days").Int() != 1 {
			t.Fatalf("calendar window not applied: %s", p.Raw)
		}
	})
	t.Run("coverage_and_redacted_doctor", func(t *testing.T) {
		coverage := call(t, "data_coverage", nil, "data_coverage")
		explicit := call(t, "data_coverage", map[string]any{"view": "coverage"}, "data_coverage")
		if coverage.Get("data.current_state.tdx_daily").Raw != explicit.Get("data.current_state.tdx_daily").Raw {
			t.Fatal("explicit coverage differs from default")
		}
		p := call(t, "data_coverage", map[string]any{"view": "doctor"}, "data_doctor")
		if !p.Get("data.current_state.api_keys.tickflow.configured").Bool() || p.Get("data.current_state.api_keys.tickflow.source").String() != "env" {
			t.Fatalf("missing provider configuration status: %s", p.Raw)
		}
		if p.Get("data.current_state.egress.proxy_domain_count").Int() != 2 {
			t.Fatal("doctor did not report the configured egress rules")
		}
		for _, private := range []string{key, proxySecret, profile, filepath.ToSlash(profile)} {
			encoded, _ := json.Marshal(strings.ToLower(private))
			if strings.Contains(strings.ToLower(p.Raw), strings.Trim(string(encoded), `"`)) || strings.Contains(p.Raw, `"path"`) {
				t.Fatal("doctor leaked a credential or private path")
			}
		}
	})
}
