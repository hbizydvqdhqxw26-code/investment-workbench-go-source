package mcpserver

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var updateSurface = flag.Bool("update", false, "rewrite testdata/tool_surface.golden.json")

func connect(t *testing.T, source capability.AnomalySource) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(source).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { serverSession.Close() })
	session, err := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

// 标准 MCP 底座的表面守卫：握手说明、能力广告、Title 与四项 Annotations、枚举、OutputSchema、
// 静态目录资源与 tools/list 体积；完整表面锁进快照，改动须同时更新快照（go test -run TestMCPToolSurfaceBudget -update）。
func TestMCPToolSurfaceBudget(t *testing.T) {
	session := connect(t, capability.AnomalySource{})
	ctx := t.Context()
	init := session.InitializeResult()
	if n := len(init.Instructions); n == 0 || n > 1500 {
		t.Fatalf("instructions must be 1..1500 UTF-8 bytes, got %d", n)
	}
	caps := init.Capabilities
	if caps.Tools == nil || caps.Tools.ListChanged || caps.Resources == nil || caps.Resources.ListChanged || caps.Resources.Subscribe || caps.Logging != nil {
		t.Fatalf("capabilities must be explicit, fixed lists, no deprecated logging: %+v", caps)
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 29 个数据工具加 review_market；桌面 UI 工具只在 guanlan-data mcp 按桌面条件另行注册。
	if len(list.Tools) != 30 {
		t.Fatalf("tool count %d", len(list.Tools))
	}
	offline := []string{"get_current_time", "data_coverage", "historical_snapshot", "policy_news_archive", "screener_catalog", "screener_indicators", "screener_draft", "screener_study", "dynamic_boards", "review_market"}
	constrained := map[string][]string{
		"anomaly_process": {"view"}, "market_state": {"view"}, "pool_snapshot": {"view", "pool"}, "board_rank": {"view", "type", "sort"},
		"board_members": {"view"}, "historical_snapshot": {"action", "comparison_mode"}, "historical_bars": {"period"},
		"fund_flow_history": {"kind"}, "stock_quote": {"view"}, "lhb": {"view"},
		"data_coverage": {"view"},
		"review_market": {"view", "scope_mode", "level", "pool", "metric", "stance", "layer", "revision", "detail"},
	}
	for _, tool := range list.Tools {
		a := tool.Annotations
		if tool.Title == "" || a == nil || !a.ReadOnlyHint || !a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil {
			t.Errorf("%s: title and four annotations required: %q %+v", tool.Name, tool.Title, a)
			continue
		}
		if *a.OpenWorldHint == slices.Contains(offline, tool.Name) {
			t.Errorf("%s: openWorldHint=%v", tool.Name, *a.OpenWorldHint)
		}
		if len(tool.Description) > 1000 {
			t.Errorf("%s: description %d bytes exceeds 1000", tool.Name, len(tool.Description))
		}
		if tool.OutputSchema == nil {
			t.Errorf("%s: missing OutputSchema", tool.Name)
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var input struct {
			Properties map[string]map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(raw, &input)
		for _, field := range constrained[tool.Name] {
			p := input.Properties[field]
			if p["enum"] == nil && p["pattern"] == nil {
				t.Errorf("%s.%s: enumerated field needs enum or pattern", tool.Name, field)
			}
		}
	}
	listBytes, _ := json.Marshal(list.Tools)
	// 2026-12-04 实测 tools/list 约 55KB；上限留约 10% 余量。超出说明描述或 schema 膨胀，先删重复话术再考虑 toolsets。
	t.Logf("tools/list %d bytes", len(listBytes))
	if len(listBytes) > 62000 {
		t.Fatalf("tools/list %d bytes exceeds 62000", len(listBytes))
	}

	resources, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	templates, err := session.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	uris := []string{}
	for _, r := range resources.Resources {
		uris = append(uris, r.URI+" "+r.MIMEType)
	}
	slices.Sort(uris)
	if !slices.Equal(uris, []string{"guanlan://catalog/indicators application/json", "guanlan://catalog/screener application/json"}) ||
		len(templates.ResourceTemplates) != 1 || templates.ResourceTemplates[0].URITemplate != "guanlan://catalog/indicators/{id}" {
		t.Fatalf("resources %v templates %+v", uris, templates.ResourceTemplates)
	}
	for _, uri := range []string{"guanlan://catalog/screener", "guanlan://catalog/indicators", "guanlan://catalog/indicators/perfectVol"} {
		read, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		if err != nil || len(read.Contents) != 1 || read.Contents[0].MIMEType != "application/json" {
			t.Fatalf("%s: %+v %v", uri, read, err)
		}
		if err := contract.ValidatePacket([]byte(read.Contents[0].Text)); err != nil {
			t.Fatalf("%s: %v", uri, err)
		}
	}
	// 资源与只读工具共用同一个能力层函数：读回内容与工具正文一致。
	read, _ := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "guanlan://catalog/indicators/perfectVol"})
	tool, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "screener_indicators", Arguments: map[string]any{"indicator_id": "perfectVol"}})
	if err != nil || tool.Content[0].(*mcp.TextContent).Text != read.Contents[0].Text {
		t.Fatal("resource and tool must return the same packet", err)
	}
	if _, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "guanlan://catalog/indicators/no_such_indicator"}); err == nil {
		t.Fatal("unknown indicator must be resource-not-found")
	}

	surface, _ := json.MarshalIndent(map[string]any{"instructions": init.Instructions, "tools": list.Tools, "resources": resources.Resources, "templates": templates.ResourceTemplates}, "", " ")
	golden := filepath.Join("testdata", "tool_surface.golden.json")
	if *updateSurface {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(surface, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != string(surface)+"\n" {
		t.Fatal("MCP tool surface drifted from testdata/tool_surface.golden.json; review the change, then rerun with -update")
	}
}

func seedReviewArchive(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GO_STOCK_ROOT_DIR", dir)
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(dir, "stock.db")}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db, _ := dao.DB()
	t.Cleanup(func() { db.Close() })
	store := resolve.NewGormStore(func() *gorm.DB { return dao })
	t.Cleanup(sources.Use(store))
	cache := resolve.RawCache{Store: store}
	for i, day := range []string{"2026-11-26", "2026-11-27", "2026-11-30"} {
		c, prev := []float64{10, 9, 11}[i], []float64{10, 10, 9}[i]
		rows := []market.TDXDailyRow{
			{Date: day, Market: "sz", Code: "000001", Name: "甲", Open: 10, High: 11, Low: 9, Close: c, PrevClose: prev, Volume: 100, AmountYuan: 1000},
			{Date: day, Market: "sh", Code: "600519", Name: "乙", Open: 12, High: 12, Low: 12, Close: 12, PrevClose: 12, Volume: 100, AmountYuan: 1200},
		}
		raw, _ := json.Marshal(rows)
		if err := cache.Keep(t.Context(), "tdx.day", day, "rows", raw); err != nil {
			t.Fatal(err)
		}
	}
}

func resolvedOutputSchema(t *testing.T, tool *mcp.Tool) *jsonschema.Resolved {
	t.Helper()
	raw, _ := json.Marshal(tool.OutputSchema)
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// isError 三层语义、源头 24KB 完整行预算、大整数双通道保真，以及 review_market 只读签发与回放。
func TestMCPSourceBoundedAndErrorContract(t *testing.T) {
	seedReviewArchive(t)
	session := connect(t, capability.AnomalySource{})
	ctx := t.Context()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	schemas := map[string]*jsonschema.Resolved{}
	for _, tool := range list.Tools {
		schemas[tool.Name] = resolvedOutputSchema(t, tool)
	}
	call := func(name string, args map[string]any) (*mcp.CallToolResult, string) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: protocol error %v", name, err)
		}
		text := result.Content[0].(*mcp.TextContent).Text
		if result.StructuredContent != nil {
			if err := contract.ValidatePacket([]byte(text)); err != nil {
				t.Fatalf("%s: text is not C06: %v", name, err)
			}
			if err := schemas[name].Validate(result.StructuredContent); err != nil {
				t.Fatalf("%s: structured content violates OutputSchema: %v", name, err)
			}
			var head struct {
				Status string `json:"status"`
			}
			_ = json.Unmarshal([]byte(text), &head)
			if result.IsError != (head.Status == "unavailable") {
				t.Fatalf("%s: isError=%v for status %s", name, result.IsError, head.Status)
			}
		}
		return result, text
	}

	// 1) SDK 前置拦截：非法枚举不进 handler，isError 纯文本。
	if r, text := call("review_market", map[string]any{"date": "2026-11-30", "view": "bogus"}); !r.IsError || r.StructuredContent != nil || !strings.Contains(text, "enum") {
		t.Fatalf("schema rejection: %+v", r)
	}
	// 2) 业务层校验失败：isError + 合法 C06，原因在 errors。
	if r, text := call("review_market", map[string]any{"date": "2026-02-30"}); !r.IsError || !strings.Contains(text, `"request"`) {
		t.Fatalf("business validation: %s", text)
	}
	// 3) 数据不可用：isError + C06。
	if r, _ := call("review_market", map[string]any{"date": "2026-11-28"}); !r.IsError {
		t.Fatal("missing archive must be unavailable")
	}
	// 4) ok：isError=false。
	if r, _ := call("get_current_time", map[string]any{}); r.IsError {
		t.Fatal("current time must not be an error")
	}

	// 源头按完整行裁到 24000 字节；detail=full 取全量。
	big := "with recursive r(x) as (select 1 union all select x+1 from r where x<2000) select x,'填充文字填充文字' pad from r"
	_, text := call("review_market", map[string]any{"date": "2026-11-30", "sql": big, "limit": 2000})
	var packet struct {
		Truncated    bool `json:"truncated"`
		ReturnedRows int  `json:"returned_rows"`
		TotalRows    int  `json:"total_rows"`
	}
	_ = json.Unmarshal([]byte(text), &packet)
	if len(text) > capability.DefaultPacketMaxBytes || !packet.Truncated || packet.TotalRows != 2000 || packet.ReturnedRows == 0 || packet.ReturnedRows >= 2000 {
		t.Fatalf("bounded rows: %d bytes %+v", len(text), packet)
	}
	if _, text = call("review_market", map[string]any{"date": "2026-11-30", "sql": big, "limit": 2000, "detail": "full"}); strings.Count(text, `"pad"`) != 2000 {
		t.Fatal("detail=full must return every row")
	}

	// 大于 2^53 的整数在文本通道逐位保真（结构化通道是同一份原始字节）。
	if _, text = call("review_market", map[string]any{"date": "2026-11-30", "sql": "select 9007199254740993 big"}); !strings.Contains(text, `"big":9007199254740993`) {
		t.Fatalf("big integer lost: %s", text)
	}

	// 盘面全景：归档没有指数、四池、概念时不报错，七条关系都在，缺什么写进 gaps。
	if r, text := call("review_market", map[string]any{"date": "2026-11-30", "view": "panorama", "days": 3}); r.IsError ||
		!strings.Contains(text, `"returned":7`) || !strings.Contains(text, `"current_state":{"quality":[`) || !strings.Contains(text, `"status":"partial"`) || !strings.Contains(text, "截止日无观测") {
		t.Fatalf("panorama: %s", text)
	}

	// 只读签发：save 随包返回记录，不写文件；把记录传回即结算。
	cwd, _ := os.Getwd()
	before, _ := os.ReadDir(cwd)
	_, text = call("review_market", map[string]any{"date": "2026-11-26", "codes": []string{"sz000001"}, "save": true,
		"thesis": "收复", "due": "2026-11-30", "expect": "select min(c>=level) result from track where t=0"})
	var issued struct {
		Data struct {
			Process struct {
				Record json.RawMessage `json:"record"`
				Output string          `json:"record_output"`
			} `json:"process"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(text), &issued); err != nil || len(issued.Data.Process.Record) == 0 || issued.Data.Process.Output != "returned_not_written" {
		t.Fatalf("record not returned: %s", text)
	}
	if after, _ := os.ReadDir(cwd); len(after) != len(before) {
		t.Fatal("save must not write files")
	}
	var record map[string]any
	_ = json.Unmarshal(issued.Data.Process.Record, &record)
	if _, text = call("review_market", map[string]any{"date": "2026-11-30", "record": record}); !strings.Contains(text, `"outcome":"hit"`) {
		t.Fatalf("replay must settle the returned record: %s", text)
	}
}
