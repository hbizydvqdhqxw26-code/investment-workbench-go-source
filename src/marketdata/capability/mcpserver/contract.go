package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contracts"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Instructions 是跨工具通则，只在这里写一次（初始化握手下发），不在各工具描述里重复。
// TestMCPToolSurfaceBudget 锁定不超过 1500 UTF-8 字节。
const Instructions = `观澜只读行情数据。通则：
1. A 股复盘先查微观结构和昨日名单的今日反馈，再看新闻。用四池、板块与 review_market 的离线定稿日线固定样本跨日跟踪；按 code、board_code、document_id 钻取。
2. 禁停在 lhb summary/cross 和 stock_notices 表头。用 lhb seats 查买卖席位，区分单日和三日榜；用 stock_evidence_search 按 document_id 读原文页，用 historical_bars(period=minute) 核分时。
3. 缺档先查 data_coverage(view=doctor)；不直读 stock.db，缺受治理口径就说明缺口。
4. 读 C06 包先看 status、gaps、units、as_of、truncated。null 不等于 0；partial、stale 不是完整终值；unavailable 时 isError 为 true，原因在 errors。
5. truncated 为 true 时按 note 缩小范围，或在支持的工具上传 detail=full。
6. 静态目录资源：guanlan://catalog/screener、guanlan://catalog/indicators、guanlan://catalog/indicators/{id}。`

// readOnly 给出四项 Annotations。所有数据工具都只读、可重复调用；openWorld 表示会访问外部在线源。
func readOnly(openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(openWorld)}
}

// packetOutputSchema 从 contracts/packet.schema.json 推出 C06 外壳：必填键与带枚举的顶层键（layer、status）。
// 只取这些，避免 30 个工具在 tools/list 里各重复一份 4KB schema；完整校验仍由 contract.ValidatePacket 做，
// TestMCPSourceBoundedAndErrorContract 用两者同时校验线路上的每一帧。
var packetOutputSchema = sync.OnceValue(func() *jsonschema.Schema {
	var full struct {
		Required   []string                  `json:"required"`
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(contracts.PacketSchema), &full); err != nil {
		panic(err)
	}
	schema := &jsonschema.Schema{Type: "object", Required: full.Required, Properties: map[string]*jsonschema.Schema{}}
	for name, prop := range full.Properties {
		if values, ok := prop["enum"].([]any); ok {
			schema.Properties[name] = &jsonschema.Schema{Enum: values}
		}
	}
	if len(schema.Properties) == 0 || len(schema.Required) == 0 {
		panic("packet.schema.json lost its required keys or enums")
	}
	return schema
})

// enumInputSchema 按入参类型推导 InputSchema，再补上业务枚举（jsonschema tag 只能写说明）。
// 业务层精确匹配的字段写 enum。
func enumInputSchema[T any](enums map[string][]string) *jsonschema.Schema {
	return constrainedInputSchema[T](enums, func(prop *jsonschema.Schema, values []string) {
		prop.Enum = nil
		for _, v := range values {
			prop.Enum = append(prop.Enum, v)
		}
	})
}

// foldedInputSchema 用于业务层先去空白、转小写再匹配的字段（如 pool=ZT 一向合法）：
// 写不分大小写的 pattern，列出同一组取值，前置校验不误拒老输入。
func foldedInputSchema[T any](enums map[string][]string) *jsonschema.Schema {
	return constrainedInputSchema[T](enums, func(prop *jsonschema.Schema, values []string) {
		alts := make([]string, 0, len(values))
		for _, v := range values {
			var b strings.Builder
			for _, r := range v {
				if lower, upper := unicode.ToLower(r), unicode.ToUpper(r); lower != upper {
					b.WriteString("[" + string(lower) + string(upper) + "]")
				} else {
					b.WriteString(regexp.QuoteMeta(string(r)))
				}
			}
			alts = append(alts, b.String())
		}
		prop.Pattern = `^\s*(` + strings.Join(alts, "|") + `)\s*$`
	})
}

func constrainedInputSchema[T any](enums map[string][]string, constrain func(*jsonschema.Schema, []string)) *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err)
	}
	for field, values := range enums {
		prop := schema.Properties[field]
		if prop == nil {
			panic(fmt.Sprintf("enum for unknown field %q", field))
		}
		if prop.Items != nil {
			prop = prop.Items
		}
		constrain(prop, values)
	}
	return schema
}

// respond 把能力层结果写成双通道 C06 包。能力层返回的错误（多为参数校验）也写成 unavailable 包，
// 让调用方在同一合同里读到原因；只有取消与超时按工具执行错误交给 SDK。
func respond(tool string, packet capability.Packet, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, err
		}
		packet = failurePacket(tool, err)
	}
	raw, err := packet.JSON()
	if err != nil {
		return nil, nil, err
	}
	return rawMCPPacket(raw), nil, nil
}

func respondRaw(tool string, raw []byte, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return respond(tool, capability.Packet{}, err)
	}
	return rawMCPPacket(raw), nil, nil
}

func failurePacket(tool string, err error) capability.Packet {
	note := "请求未执行：" + err.Error()
	return capability.Packet{Layer: "live", Projection: tool, Params: map[string]any{}, Status: "unavailable",
		Errors: map[string]string{"request": err.Error()}, Note: &note}
}

// rawMCPPacket 把同一份 C06 原始字节写进 TextContent 与 StructuredContent，不经 float64 重编码，
// 大整数两侧都原样保留。status=unavailable 时 isError=true。
func rawMCPPacket(raw []byte) *mcp.CallToolResult {
	var head struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(raw, &head)
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
		StructuredContent: json.RawMessage(raw),
		IsError:           head.Status == "unavailable",
	}
}

// addCatalogResources 把静态目录登记为 Resources，读回内容与对应只读工具同一个能力层函数。
func addCatalogResources(server *mcp.Server) {
	read := func(uri string, packet capability.Packet, err error) (*mcp.ReadResourceResult, error) {
		if err != nil {
			return nil, err
		}
		raw, err := packet.JSON()
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(raw)}}}, nil
	}
	server.AddResource(&mcp.Resource{
		URI: "guanlan://catalog/screener", Name: "screener_catalog", Title: "Screener Field Catalog", MIMEType: "application/json",
		Description: "选股器 6 大域字段、单位与形态积木目录，同 screener_catalog 工具。",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		packet, err := capability.ScreenerCatalog(ctx, capability.ScreenerCatalogInput{})
		return read(req.Params.URI, packet, err)
	})
	server.AddResource(&mcp.Resource{
		URI: "guanlan://catalog/indicators", Name: "screener_indicators", Title: "Screener Indicator Dictionary", MIMEType: "application/json",
		Description: "超级图表内置指标口径词典与自定义指标，同 screener_indicators 工具。",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		packet, err := capability.ScreenerIndicators(ctx, capability.ScreenerIndicatorsInput{})
		return read(req.Params.URI, packet, err)
	})
	const prefix = "guanlan://catalog/indicators/"
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: prefix + "{id}", Name: "screener_indicator", Title: "Screener Indicator", MIMEType: "application/json",
		Description: "单个指标的完整公式口径与防误读红线。",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		id := strings.TrimPrefix(req.Params.URI, prefix)
		if id == "" || strings.Contains(id, "/") {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		packet, err := capability.ScreenerIndicators(ctx, capability.ScreenerIndicatorsInput{IndicatorID: id})
		if err == nil {
			// 未命中的 id 能力层仍回 ok 空目录；资源语义下就是不存在。
			state, _ := packet.Data.CurrentState.(map[string]any)
			if builtin, _ := state["builtin_count"].(int); builtin == 0 {
				if custom, _ := state["custom_count"].(int); custom == 0 {
					return nil, mcp.ResourceNotFoundError(req.Params.URI)
				}
			}
		}
		return read(req.Params.URI, packet, err)
	})
}

// addReviewMarket 注册与 CLI `review market` 同源的离线复盘工具。save 只随包返回记录，不写任何文件。
func addReviewMarket(server *mcp.Server, source capability.AnomalySource) {
	enums := maps.Clone(capability.ReviewMarketEnums)
	enums["view"] = append(slices.Clone(enums["view"]), "cost_matrix", "catalysts")
	schema := enumInputSchema[capability.ReviewMarketToolInput](enums)
	date := `^\d{4}-\d{2}-\d{2}$`
	for _, field := range []string{"date", "anchor", "due"} {
		schema.Properties[field].Pattern = date
	}
	schema.Properties["anchors"].Items.Pattern = date
	schema.Properties["days"].Minimum, schema.Properties["days"].Maximum = new(1.0), new(550.0)
	schema.Properties["limit"].Minimum = new(0.0)
	schema.Properties["neighbors"].Minimum, schema.Properties["neighbors"].Maximum = new(1.0), new(100.0)
	schema.Properties["min_cell"].Minimum = new(1.0)
	mcp.AddTool(server, &mcp.Tool{
		Name: "review_market", Title: "Offline Market Review",
		Description: "离线定稿复盘。先传 view=schema 看表。用 codes/pool/group/pick 固定名单，track/groups/relative/reactions/decisions 跨日跟踪，regime 看逐日全市场与四池梯队，panorama 看几条固定关系今日在近期的罕见程度（不打分、不含新闻），feedback 看已结算参与反馈，sql 自由只读查询。cost_matrix 用 anchors 查锚定日成本和浮盈；catalysts 用 days 查本地快讯和异动。save=true 在 data.process.record 返回原判记录，作为 record 传回可重放结算。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(), InputSchema: schema,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ReviewMarketToolInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.ReviewMarketTool(ctx, in)
		return respond("review_market", packet, err)
	})
}
