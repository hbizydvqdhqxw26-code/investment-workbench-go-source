package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"reflect"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type coverageInput struct {
	View string `json:"view,omitempty" jsonschema:"Local archive coverage (default) or redacted profile diagnostics"`
}

// UseProfile applies the standalone profile policy to the shared tool handlers.
func UseProfile(server *mcp.Server, offline bool, warning string, diagnostics ...io.Writer) {
	var stderr io.Writer
	if len(diagnostics) > 0 {
		stderr = diagnostics[0]
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			ctx = capability.WithDailyPreparationOutput(ctx, nil, stderr)
			if offline {
				ctx = resolve.WithOffline(ctx)
			}
			result, err := next(ctx, method, req)
			if err != nil || warning == "" {
				return result, err
			}
			if tool, ok := result.(*mcp.CallToolResult); ok {
				if raw, ok := tool.StructuredContent.(json.RawMessage); ok {
					raw, err = contract.AppendPacketNote(raw, warning)
					if err != nil {
						return nil, err
					}
					return rawMCPPacket(raw), nil
				}
			}
			return result, nil
		}
	})
}

// New builds the shared read-only data tool server. The standalone caller may provide its profile diagnostics.
func New(source capability.AnomalySource, profileDoctor ...func(context.Context) capability.Packet) *mcp.Server {
	doctor := func(ctx context.Context) capability.Packet {
		return capability.Doctor(ctx, capability.DoctorInput{})
	}
	if len(profileDoctor) != 0 && profileDoctor[0] != nil {
		doctor = profileDoctor[0]
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "guanlan-data", Title: "Guanlan Market Data", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: Instructions,
		// 进程生命周期内工具与资源列表固定；不广告 SEP-2577 已弃用的 logging。
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}, Resources: &mcp.ResourceCapabilities{}},
	})
	addCatalogResources(server)
	addReviewMarket(server, source)
	mcp.AddTool(server, &mcp.Tool{
		Name: "anomaly_process", Title: "Limit Board Process and Board Resonance",
		Description: "stock 默认读取单股同日封开板过程与收盘池证据；board_resonance 返回最近 200 条东财异动中按行业聚合的 5 分钟共振与同日财联社板块锚点（自动按本机快讯库补齐标题与摘要），无需 code。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.AnomalyInput](map[string][]string{"view": {"stock", "board_resonance"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.AnomalyInput) (*mcp.CallToolResult, any, error) {
		return respond("anomaly_process", source.Read(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "market_state", Title: "Market State",
		Description: "读取与桌面端同源的行情视角：state（涨跌分布、五指数、两市成交额）、process（分时及量能过程）、full（两者，默认）、positions（桌面同源 11+ 核心指标今昨对比与 250 日精确历史分位）、history（近 N 日涨跌宽度、全 A 成交额、连板高度、宽基收益及本地 TDX 统计，支持 end_date 严格截止）、background（一键复盘背景包：合并五大指数 60 日均线与区间位置 + 当日广度与两市成交 + 250 日分位 + 近 N 日节奏序列；传历史 end_date 时严格屏蔽当日实时数以防写预期前泄露）。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.MarketInput](map[string][]string{"view": {"state", "process", "full", "positions", "history", "background"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.MarketInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.MarketState(ctx, in)
		return respond("market_state", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "pool_snapshot", Title: "Limit Pools Snapshot",
		Description: "读取与桌面端同源的短线四池多视角加工投影：structure（推荐：封板结构、一字板、首封节奏、晋级阶梯、昨涨停去向及按首封时段/市值/板型/昨板数分层统计 yzt_breakdown（含今昨额比中位数）、昨跌停/昨一字次日转化率、主线题材/行业前 10 及封流比/封成比）、by_theme（按题材完整分组）、theme_series（近 1–15 个交易日题材和行业涨停轮动矩阵，自动并入当日新爆前 5 题材）、ladder（近 10–15 日连板天梯矩阵与高度序列，支持 date 严格截止）、paths（批量前复权 5/10/20/60 日涨跌、启动前回撤、量能倍数、今额/昨额、个股 CYS13、封流比/封成比、60 日新高与近 5 日客观板型序列）、screen（桌面跨日复盘专题筛选）、summary（仅计数）或 full（原始成员）。四池默认覆盖沪深非 ST。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.PoolInput](map[string][]string{"view": {"summary", "full", "structure", "by_theme", "theme_series", "ladder", "paths", "screen"}, "pool": {"zt", "zb", "dt", "yzt"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.PoolInput) (*mcp.CallToolResult, any, error) {
		return respond("pool_snapshot", capability.PoolSnapshot(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "data_coverage", Title: "Local Archive Coverage",
		Description: "coverage（默认）列出四池近 250 个交易日、异动、TDX 和指数日线、TickFlow 清单、资金、期指、政策新闻及市场分位的本地覆盖，并给出 daily_bars、historical_bars、historical_snapshot、fund_flow_history、futures_history 和 policy_news_archive 查询入口。期指按确切合约列出。market_state 仅提供最新行情。doctor 检查配置状态、行情库和归档文件，脱敏且只读，不探测网络。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
		InputSchema: enumInputSchema[coverageInput](map[string][]string{"view": {"coverage", "doctor"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in coverageInput) (*mcp.CallToolResult, any, error) {
		if in.View == "doctor" {
			return respond("data_coverage", doctor(ctx), nil)
		}
		packet, err := source.Coverage(ctx)
		return respond("data_coverage", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "board_rank", Title: "Board Ranking",
		Description: "读取东财最新行业或概念板块排行，返回板块代码、排序结果和覆盖。到定稿时段优先读取本地定稿。默认单批最多 100 行；传入 query（名称/代码子串）或 codes（BK 代码列表）时在全量板块目录（含 500+ 概念）上过滤并返回真实全量排名 rank。需要完整成分分布时按行内代码调用 board_members。flow_lines 返回行业或概念的桌面盘中主力资金线、两侧排名和连续净流入天数。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.BoardRankInput](map[string][]string{"view": {"rank", "flow_lines"}, "type": {"industry", "concept"}, "sort": {"change", "main"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.BoardRankInput) (*mcp.CallToolResult, any, error) {
		in.HistoryDB = source.HistoryDB
		return respond("board_rank", capability.BoardRank(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "board_members", Title: "Board Members",
		Description: "用东财板块代码读取最新成分和行情。默认全分页成员明细；summary 只返回涨跌分布和覆盖。保留源报总数、取到的样本和失败页。context 返回桌面板块上下文、资金轨迹、近 15 日日线、事件和最多 15 只成分。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.BoardMembersInput](map[string][]string{"view": {"full", "summary", "context"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.BoardMembersInput) (*mcp.CallToolResult, any, error) {
		in.HistoryDB = source.HistoryDB
		return respond("board_members", capability.BoardMembers(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "get_current_time", Title: "Current Time and Trading Context",
		Description: "读取指定 IANA 时区的当前民用时间，默认 Asia/Shanghai。返回本地日期时间（含 UTC 偏移）、同一时刻的 UTC 时间、星期和夏令时状态。trading_context 始终使用上海日期，提供 A 股交易日、交易阶段、基准交易日、上一交易日及日历可用性。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.CurrentTimeInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.CurrentTimeContext(ctx, in)
		return respond("get_current_time", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "historical_snapshot", Title: "Historical Frozen Snapshots",
		Description: "读取本机已登记的历史冻结快照。coverage 列日期和上海时点，summary 读样本汇总，members 分页读成员，securities 读指定证券。compare 或 compare_members 默认按 adjacent 比较同一时点的相邻来源交易日，可显式使用 comparison_mode=snapshot_pair 比较两个已登记端点及成员迁移。series 以 date 为基准，按同一时点和跨日共同样本返回指标序列与历史分位。保留样本边界、未知和原件证据。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
		InputSchema: enumInputSchema[capability.HistoricalSnapshotInput](map[string][]string{"action": {"coverage", "summary", "members", "securities", "compare", "compare_members", "series"}, "comparison_mode": {"adjacent", "snapshot_pair"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.HistoricalSnapshotInput) (*mcp.CallToolResult, any, error) {
		raw, err := capability.HistoricalSnapshot(ctx, in)
		return respondRaw("historical_snapshot", raw, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "historical_bars", Title: "Historical Frozen Bars",
		Description: "按证券查历史行情。1d/5m 读本地冻结档；常规日线优先 daily_bars。minute 取单日通达信分时采样价和供应商均价（免 Key）；1m 取单日 TickFlow 未复权原生 OHLCV、成交额和累计均价（冷取需 Key，缺开头或连续性时均价为 null）。单日分钟结果按 columns 解读 rows，已定稿可离线读取。time 截取 end_date 上已结束的点或线。冻结档可设 page_days，用 params.next_before 续页；仅沪深日线可用 online_fill=true 从腾讯补缺。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: enumInputSchema[capability.HistoricalBarsInput](map[string][]string{"period": {"1d", "5m", "minute", "1m"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.HistoricalBarsInput) (*mcp.CallToolResult, any, error) {
		raw, err := capability.HistoricalBars(ctx, in)
		return respondRaw("historical_bars", raw, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "daily_bars", Title: "Daily Bars",
		Description: "查询沪深京 A 股个股及带交易所前缀的指数未复权收盘日线。默认最近 60 个交易日，最多 260 个，支持上海起止日期。优先本地，缺口在线补读；返回逐日来源、成交量（手）、成交额（元）、个股当日成交均价 vwap（成本线）和缺日。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.DailyBarsInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.DailyBars(ctx, in)
		return respond("daily_bars", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "fund_flow_history", Title: "Board Fund Flow History",
		Description: "按东财板块类型、代码和上海日期查询主力资金日归档（元）。返回收盘后采集标记和缺日。长区间指定 page_days，保留标的和原日期，按 params.window.continue_with 续读。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.FundFlowHistoryInput](map[string][]string{"kind": {"industry", "concept"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.FundFlowHistoryInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.FundFlowHistory(ctx, in)
		return respond("fund_flow_history", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "futures_history", Title: "Index Futures History",
		Description: "按确切合约和上海交易日查本机期指归档。已收盘当日缺档时在线只读补查，见 evidence.online_fill。用 data_coverage 查合约和覆盖；长区间指定 page_days，按 params.window.continue_with 续读。持仓为多头榜、空头榜各前20名的合计（手）；基差为该品种对应现货指数同日收盘减期指结算（点），正值表示期货结算价低于现货收盘。缺少指数日线的日期见 spot_missing_dates。最近两个相邻交易日可比时单独返回净持仓变动、空头榜增减仓及可计算的减仓比例。主力标记只代表采集观察。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.FuturesHistoryInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.FuturesHistory(ctx, in)
		return respond("futures_history", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "policy_news_archive", Title: "Policy News Archive",
		Description: "查询本机政策新闻归档，按发布日期区间和可选来源、标题关键词过滤。返回标题、原文链接、发布日期和首次入库时点，支持续页。无正文，归档可能含后续补采且覆盖不完整。用 data_coverage 查归档范围和实际来源全名。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.PolicyNewsArchiveInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.PolicyNewsArchive(ctx, in)
		return respond("policy_news_archive", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "telegraph", Title: "Market Telegraph Archive",
		Description: "按财联社编号（article_ids，如 board_resonance 返回的 article_id）或上海日期/关键词/来源查询本机市场快讯归档（telegraph_list，含财联社电报/新浪财经/外媒完整标题与正文，时间统一换算为上海时间）；未命中编号在在线模式下尝试财联社近期实时缓存兜底。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.TelegraphInput) (*mcp.CallToolResult, any, error) {
		packet, err := source.Telegraph(ctx, in)
		return respond("telegraph", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_notices", Title: "Stock Notices",
		Description: "按确切沪深北证券代码查询东方财富在线公告列表。返回标题、发布日期、公告 ID、详情链接及取数时点。默认首页，保留相同代码与 limit，按 next_page 续读。结果无公告正文，源的列表和页序会更新。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.StockDisclosuresInput) (*mcp.CallToolResult, any, error) {
		return respond("stock_notices", capability.StockNotices(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_research_reports", Title: "Stock Research Reports",
		Description: "按确切证券和上海发布日期查询东财研报摘要。须提供 start_date/end_date 或明确 days，最多 365 天。按 params.window.continue_with 续读，保留标的。无正文。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.StockResearchReportsInput) (*mcp.CallToolResult, any, error) {
		return respond("stock_research_reports", capability.StockResearchReports(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_fundamentals", Title: "Stock Fundamentals",
		Description: "按确切证券代码读取个股基本面摘要。公司资料、已披露财务、重要公告与机构预测分别提供，保留来源、时点依据和缺口。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.StockFundamentalsInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.StockFundamentals(ctx, in)
		return respond("stock_fundamentals", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_evidence_search", Title: "Stock Evidence Search",
		Description: "按证券和关键词搜索公告、研报，返回标题、日期、来源与原文入口。选中后用本工具传入搜索或基本面摘要提供的 document_id 和所需页，引用实际读到的内容。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.StockEvidenceInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.StockEvidence(ctx, in)
		return respond("stock_evidence_search", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "security_search", Title: "Security Search",
		Description: "按名称、代码片段或带交易所代码搜索证券：在线沪深京 A 股名单与内置沪深指数目录（不含港美股与拼音检索）。回包保留可用表、各行来源及缺口。需要时显式 online_etf=true，只读查东财场内 ETF，无缓存写入。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.SecuritySearchInput) (*mcp.CallToolResult, any, error) {
		return respond("security_search", source.SecuritySearch(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_quote", Title: "Stock Quote",
		Description: "按带交易所的确切代码查询沪深北证券最新报价（quote 视图必须带市场前缀，因 sh000001 上证指数与 sz000001 平安银行不同）。context 仅支持 A 股个股（同时兼容 6 位裸码如 000831），返回同日核心报价、四池身份、龙虎榜席位、异动与财联社锚点、前复权路径。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.StockQuoteInput](map[string][]string{"view": {"quote", "context"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.StockQuoteInput) (*mcp.CallToolResult, any, error) {
		return respond("stock_quote", source.StockQuote(ctx, in), nil)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "market_rank", Title: "Market Rank",
		Description: "查询桌面榜单共用的最新 A 股行情快照，可选排序指标、方向、板别与排除 ST，最多返回 100 条。返回名单、报价和过滤覆盖、主动截断标记，以及源行情时点和快照取得时点。刷新失败时可能沿用上次快照。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.MarketRankInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.MarketRank(ctx, in)
		return respond("market_rank", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "minute_sparks", Title: "Minute Sparks",
		Description: "查询 1 至 40 个沪深北股票、ETF、指数或同花顺 .TI 板块的分时。返回当前已确认交易日的上海分钟报价、昨收，以及各标的来源、取得时间与错误。休市期间可返回最近已确认交易日。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.MinuteSparksInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.MinuteSparks(ctx, in)
		return respond("minute_sparks", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "screener_catalog", Title: "Screener Field Catalog",
		Description: "只读返回与桌面端同源的选股器 6 大域字段注册表（含单位、分档快选、更新频率、历史防穿越语义、Batch 1/2 状态）及 26 个可参数化中文形态积木目录，目录字段的 id（例如 change_pct）填在 spec.rules[].field。expressions 只接受时序公式（例如 close > ma(close, 20)）。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ScreenerCatalogInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.ScreenerCatalog(ctx, in)
		return respond("screener_catalog", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "screener_draft", Title: "Screener Draft Validation",
		Description: "只读校验桌面端 ScreenSpec 草案，返回规范化结果、积木编译预览、数据集依赖与历史回放限制。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
		InputSchema: screenerInputSchema[capability.ScreenerDraftInput](),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ScreenerDraftInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.ScreenerDraft(ctx, in)
		return respond("screener_draft", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "stock_screener", Title: "Stock Screener",
		Description: "使用桌面端 ScreenSpec 或白名单公式筛选。spec.rules[].field 填目录字段 id（例如 change_pct）；expressions 只填写时序公式（例如 close > ma(close, 20)）。规则省略 enabled 时默认启用。支持范围、排雷、AND/OR 规则组、形态积木、排序、分组和漏斗（最多 8 条表达式，如 exist(in_zt, 10)、均线金叉+放量+MACD、自定义底分型等）。每条命中返回精确触发日期、关键 K 线列表与具体数值依据；offline=true 时仅读本地档案，不联网。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: screenerInputSchema[capability.ScreenerScanInput](),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ScreenerScanInput) (*mcp.CallToolResult, any, error) {
		in.HistoryDB = source.HistoryDB
		packet, err := capability.ScreenerScan(ctx, in)
		return respond("stock_screener", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "screener_study", Title: "Screener Historical Study",
		Description: "使用桌面端 ScreenSpec 或白名单公式在本地通达信盘后日线上做历史命中验证：每个回放日按回放日定点前复权求值、冷却期去重（默认 10 日）、按 T+1 开盘买入并剔除停牌与一字涨停，统计 1/3/5/10/20 日胜率、均值、中位数、P10/P90 与相对全市场等权超额，并附按年/按日拆解及具体命中样本。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
		InputSchema: screenerInputSchema[capability.ScreenerStudyInput](),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ScreenerStudyInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.ScreenerStudy(ctx, in)
		return respond("screener_study", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "dynamic_boards", Title: "Dynamic Boards",
		Description: "只读查看 dynamic-boards.json 中的动态板块定义、当前已确认在池成员与最近入池/出池事件；不修改配置或触发调度。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.DynamicBoardsInput) (*mcp.CallToolResult, any, error) {
		if in.BoardsFile == "" {
			in.BoardsFile = source.BoardsFile
		}
		packet, err := capability.DynamicBoards(ctx, in)
		return respond("dynamic_boards", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "screener_indicators", Title: "Screener Indicator Dictionary",
		Description: "只读查询超级图表 25 个内置指标术语词典（含观澜原式公式口径、图例说明与防误读红线）及桌面端 custom-indicators.json 中的自定义指标定义。",
		Annotations: readOnly(false), OutputSchema: packetOutputSchema(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.ScreenerIndicatorsInput) (*mcp.CallToolResult, any, error) {
		packet, err := capability.ScreenerIndicators(ctx, in)
		return respond("screener_indicators", packet, err)
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "lhb", Title: "Dragon-Tiger List",
		Description: "查询与桌面端「龙虎榜」同源的机构与游资动向：summary（默认：当日机构买卖与活跃游资汇总）、cross（同一营业部当日跨多只上榜股的买卖汇总，优先列出双向换仓席位）、rank（当日龙虎榜完整榜单，3 日榜时 ACCUM_AMOUNT 为 3 日累计）、seats（单只个股买五卖五席位明细与机构/游资/北向识别，须传 code）。",
		Annotations: readOnly(true), OutputSchema: packetOutputSchema(),
		InputSchema: foldedInputSchema[capability.LhbInput](map[string][]string{"view": {"summary", "cross", "rank", "seats"}}),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in capability.LhbInput) (*mcp.CallToolResult, any, error) {
		return respond("lhb", capability.Lhb(ctx, in), nil)
	})
	return server
}

func screenerInputSchema[T any]() *jsonschema.Schema {
	const nodeDefinition = "screenRuleNode"
	options := &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[[]screener.ScreenRuleNode](): {
			Type: "array", Items: &jsonschema.Schema{Ref: "#/$defs/" + nodeDefinition},
		},
	}}
	nodeSchema, err := jsonschema.For[screener.ScreenRuleNode](options)
	if err != nil {
		panic(err)
	}
	schema, err := jsonschema.For[T](options)
	if err != nil {
		panic(err)
	}
	// The desktop's output fields can be omitted on input. Let ValidateDraft
	// interpret those defaults and report domain errors in the same C06 packet.
	optionalScreenFields(schema.Properties["spec"])
	optionalScreenFields(nodeSchema)
	schema.Defs = map[string]*jsonschema.Schema{nodeDefinition: nodeSchema}
	return schema
}

func optionalScreenFields(schema *jsonschema.Schema) {
	schema.Required = nil
	for _, field := range schema.Properties {
		optionalScreenFields(field)
	}
	if schema.Items != nil {
		optionalScreenFields(schema.Items)
	}
}
