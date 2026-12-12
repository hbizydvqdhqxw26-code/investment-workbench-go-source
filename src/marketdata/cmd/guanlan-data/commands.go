package main

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability/mcpserver"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/tidwall/gjson"
)

// packetRunner 在解析完参数、装好运行环境后取数，返回一份 C06 原始 JSON。
type packetRunner func(ctx context.Context, source capability.AnomalySource, args []string) ([]byte, error)

type packetBinder func(cmd *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner

type packetSpec struct {
	legacy, domain, leaf, short string
	positional                  bool
	bind                        packetBinder
}

// flagBuilder 让同一份绑定在新分域命令（严格枚举、新参数名）与旧兼容命令（宽松、旧参数名）之间切换。
type flagBuilder struct {
	cmd    *cobra.Command
	strict bool
}

func (b flagBuilder) enum(fs *pflag.FlagSet, p *string, name, def string, options []string, usage string) {
	if b.strict {
		stringEnumFlag(b.cmd, fs, p, name, def, options, usage)
		return
	}
	fs.StringVar(p, name, def, usage+" {"+strings.Join(options, "|")+"}")
}

// dateRange 新命令主名 --from/--to，旧名 --start-date/--end-date 作为隐藏别名（旧命令反之）。
func (b flagBuilder) dateRange(fs *pflag.FlagSet, start, end *string) {
	if b.strict {
		fs.StringVar(start, "from", "", "first Shanghai date YYYY-MM-DD (inclusive)")
		fs.StringVar(end, "to", "", "last Shanghai date YYYY-MM-DD (inclusive)")
		addHiddenFlagAlias(fs, "from", "start-date")
		addHiddenFlagAlias(fs, "to", "end-date")
		return
	}
	fs.StringVar(start, "start-date", "", "first Shanghai date YYYY-MM-DD (inclusive)")
	fs.StringVar(end, "end-date", "", "last Shanghai date YYYY-MM-DD (inclusive)")
	addHiddenFlagAlias(fs, "start-date", "from")
	addHiddenFlagAlias(fs, "end-date", "to")
}

func packetJSON(p capability.Packet, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	return p.JSON()
}

func newPacketCmd(app *cliApp, spec packetSpec, use string, strict bool) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: spec.short, Args: noArgs, Annotations: map[string]string{annotationQuery: "true"}}
	if spec.positional {
		cmd.Args = cobra.ArbitraryArgs
	}
	runner := spec.bind(cmd, cmd.Flags(), flagBuilder{cmd: cmd, strict: strict})
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if app.offline {
			ctx = resolve.WithOffline(ctx)
		}
		if app.noStore {
			ctx = capability.WithoutDailyPreparation(ctx)
		}
		var warning string
		switch spec.legacy {
		case "screener-catalog", "screener-indicators", "screener-draft":
			configureProduct()
		default:
			var closeStore func() error
			var err error
			warning, closeStore, err = app.openStore(ctx, !app.offline)
			if err != nil {
				return err
			}
			defer closeStore()
		}
		raw, err := runner(ctx, app.source, args)
		if err != nil {
			if strict && isInputError(err) {
				return wrapFlagError(err)
			}
			return err
		}
		resolve.RecordResult(ctx, gjson.GetBytes(raw, "status").String())
		return emitRawPacket(app.out, app.stderr, raw, outputOpts{format: app.format, fields: app.fields, strictExit: strict, storeWarning: warning})
	}
	return cmd
}

// inputError 标记由 CLI 自身在取数前判定的参数错误。
type inputError struct{ msg string }

func (e inputError) Error() string { return e.msg }

func isInputError(err error) bool {
	_, ok := err.(inputError)
	return ok
}

func readSpec(specJSON, specFile string) (string, error) {
	if specFile == "" {
		return specJSON, nil
	}
	if specJSON != "" {
		return "", inputError{"--spec-json and --spec-file are mutually exclusive"}
	}
	raw, err := os.ReadFile(specFile)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func packetSpecs() []packetSpec {
	return []packetSpec{
		{legacy: "anomaly-process", domain: "market", leaf: "anomaly", short: "Single-stock seal/open process or board resonance",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.AnomalyInput
				b.enum(fs, &in.View, "view", "", []string{"stock", "board_resonance"}, "view")
				fs.IntVar(&in.Limit, "limit", 0, "board resonance entries per list (default 20, max 50)")
				fs.StringVar(&in.Code, "code", "", "A-share securities code")
				fs.StringVar(&in.Date, "date", "", "trading day YYYY-MM-DD")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return s.Read(ctx, in).JSON()
				}
			}},
		{legacy: "pool-snapshot", domain: "pool", leaf: "snapshot", short: "Archived four-pool projections",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.PoolInput
				fs.StringVar(&in.Date, "date", "", "archived trading day YYYY-MM-DD")
				b.enum(fs, &in.View, "view", "", []string{"full", "summary", "structure", "by_theme", "theme_series", "ladder", "paths", "screen"}, "view")
				fs.StringVar(&in.Pool, "pool", "", "details for one pool: zt, zb, dt or yzt")
				fs.StringVar(&in.Code, "code", "", "details for this A-share securities code")
				fs.IntVar(&in.Days, "days", 0, "trading days for ladder or theme_series (default 10, max 15)")
				fs.IntVar(&in.Limit, "limit", 0, "max rows for paths view (default 30, max 80)")
				fs.StringVar(&in.Preset, "preset", "", "preset name for screen view")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.PoolSnapshot(ctx, in).JSON()
				}
			}},
		{legacy: "market-state", domain: "market", leaf: "state", short: "Market distribution, indices, volume process, positions, history",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.MarketInput
				b.enum(fs, &in.View, "view", "", []string{"full", "state", "process", "positions", "history", "background"}, "view")
				fs.IntVar(&in.Days, "days", 0, "trading days for history (default 20) or background (default 15, max 30)")
				if b.strict {
					fs.StringVar(&in.EndDate, "date", "", "inclusive cutoff YYYY-MM-DD for history or background")
					addHiddenFlagAlias(fs, "date", "end-date")
				} else {
					fs.StringVar(&in.EndDate, "end-date", "", "inclusive cutoff YYYY-MM-DD for history or background")
				}
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.MarketState(ctx, in))
				}
			}},
		{legacy: "board-rank", domain: "board", leaf: "rank", short: "Industry or concept board rank",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.BoardRankInput
				b.enum(fs, &in.View, "view", "", []string{"rank", "flow_lines"}, "view")
				b.enum(fs, &in.Type, "type", "", []string{"industry", "concept"}, "board type")
				b.enum(fs, &in.Sort, "sort", "", []string{"change", "main"}, "sort key")
				fs.BoolVar(&in.Asc, "asc", false, "sort ascending")
				fs.IntVar(&in.Limit, "limit", 0, "maximum rows (default and upper limit 100)")
				fs.StringVar(&in.Query, "query", "", "filter full board catalog by name or BK code substring")
				csvListFlag(fs, &in.Codes, "code", "exact BK codes; repeat or separate with commas")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.BoardRank(ctx, in).JSON()
				}
			}},
		{legacy: "board-members", domain: "board", leaf: "members", short: "Board constituents by Eastmoney BK code",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.BoardMembersInput
				fs.StringVar(&in.Code, "code", "", "Eastmoney board code, e.g. BK0475")
				b.enum(fs, &in.View, "view", "", []string{"full", "summary", "context"}, "view")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.BoardMembers(ctx, in).JSON()
				}
			}},
		{legacy: "current-time", domain: "data", leaf: "time", short: "Current civil time in an IANA time zone",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.CurrentTimeInput
				fs.StringVar(&in.Timezone, "timezone", "", "IANA time zone (default Asia/Shanghai)")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.CurrentTimeContext(ctx, in))
				}
			}},
		{legacy: "historical-snapshot", domain: "history", leaf: "snapshot", short: "Registered frozen historical snapshots", positional: true,
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.HistoricalSnapshotInput
				var transition string
				b.enum(fs, &in.Action, "action", "coverage", []string{"coverage", "summary", "members", "securities", "compare", "compare-members", "series"}, "action")
				fs.IntVar(&in.Window, "window", 0, "series history window, 1..250 (default 250)")
				fs.StringVar(&in.Date, "date", "", "frozen snapshot date YYYY-MM-DD")
				fs.StringVar(&in.Time, "time", "", "Shanghai time HH:MM or HH:MM:SS")
				fs.StringVar(&in.ToDate, "to-date", "", "later frozen date for comparison")
				fs.StringVar(&in.Group, "group", "", "member group")
				fs.IntVar(&in.Limit, "limit", 25, "members per page, 1..200")
				fs.StringVar(&in.ComparisonMode, "comparison-mode", "", "adjacent (default) or snapshot_pair")
				fs.StringVar(&in.Cursor, "cursor", "", "continue from the preceding next_cursor")
				fs.StringVar(&transition, "transition", "", "comma-separated earlier,later return states for compare-members")
				return func(ctx context.Context, _ capability.AnomalySource, args []string) ([]byte, error) {
					if in.Action == "securities" {
						in.Codes = args
					} else if len(args) != 0 {
						return nil, inputError{"unexpected positional arguments"}
					}
					if transition != "" {
						in.Transition = strings.Split(transition, ",")
					}
					return capability.HistoricalSnapshot(ctx, in)
				}
			}},
		{legacy: "daily-bars", domain: "stock", leaf: "bars", short: "Daily bars for stocks and indices (--adjust none|qfq|hfq)",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.DailyBarsInput
				fs.StringVar(&in.Code, "code", "", "A-share stock or exchange-qualified index code")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.IntVar(&in.Limit, "limit", 0, "maximum trading days (default 60, max 260)")
				b.enum(fs, &in.Adjust, "adjust", "", []string{"none", "qfq", "hfq"}, "price adjustment (default none)")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.DailyBars(ctx, in))
				}
			}},
		{legacy: "historical-bars", domain: "history", leaf: "bars", short: "Frozen daily and 5m bars, TDX minutes, or native TickFlow 1m",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.HistoricalBarsInput
				fs.StringVar(&in.Code, "code", "", "security code")
				b.enum(fs, &in.Period, "period", "", []string{"1d", "5m", "minute", "1m"}, "frozen 1d/5m or single-day TDX minute / TickFlow native 1m")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.StringVar(&in.Time, "time", "", "Shanghai cutoff on the end date (default: afternoon close)")
				fs.StringVar(&in.Before, "before", "", "exclusive continuation date from params.next_before")
				fs.IntVar(&in.PageDays, "page-days", 0, "calendar days per page (1 to 550)")
				fs.BoolVar(&in.OnlineFill, "online-fill", false, "fill missing unadjusted Shanghai/Shenzhen daily dates from Tencent")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.HistoricalBars(ctx, in)
				}
			}},
		{legacy: "fund-flow-history", domain: "history", leaf: "fund-flow", short: "Daily board main-fund flow archive",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.FundFlowHistoryInput
				b.enum(fs, &in.Kind, "kind", "", []string{"industry", "concept"}, "board kind")
				fs.StringVar(&in.Code, "code", "", "Eastmoney board code")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.StringVar(&in.Before, "before", "", "exclusive continuation date from params.window")
				fs.IntVar(&in.PageDays, "page-days", 0, "calendar days per page (1 to 366)")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.FundFlowHistory(ctx, in))
				}
			}},
		{legacy: "futures-history", domain: "history", leaf: "futures", short: "Index futures daily position archive",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.FuturesHistoryInput
				fs.StringVar(&in.Contract, "contract", "", "exact futures contract, e.g. IF2612")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.StringVar(&in.Before, "before", "", "exclusive continuation date from params.window")
				fs.IntVar(&in.PageDays, "page-days", 0, "calendar days per page (1 to 366)")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.FuturesHistory(ctx, in))
				}
			}},
		{legacy: "policy-news-archive", domain: "news", leaf: "policy", short: "Archived policy news titles",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.PolicyNewsArchiveInput
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.StringVar(&in.Source, "source", "", "exact archived source")
				fs.StringVar(&in.Keyword, "keyword", "", "title substring")
				fs.IntVar(&in.Limit, "limit", 0, "page size 1 to 50 (default 30)")
				fs.StringVar(&in.Cursor, "cursor", "", "the next_cursor from the preceding page")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.PolicyNewsArchive(ctx, in))
				}
			}},
		{legacy: "telegraph", domain: "news", leaf: "telegraph", short: "Archived telegraph search",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.TelegraphInput
				csvListFlag(fs, &in.ArticleIDs, "article-id", "CLS article_id / source_id values; repeat or separate with commas")
				fs.StringVar(&in.Date, "date", "", "Shanghai calendar date YYYY-MM-DD")
				fs.StringVar(&in.Keyword, "keyword", "", "literal substring matched against title or content")
				fs.StringVar(&in.Source, "source", "", "exact archived source name")
				fs.IntVar(&in.Limit, "limit", 0, "max rows returned, 1 to 50 (default 20)")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.Telegraph(ctx, in))
				}
			}},
		{legacy: "stock-fundamentals", domain: "stock", leaf: "fundamentals", short: "Company, financials, key notices, and expectations",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.StockFundamentalsInput
				fs.StringVar(&in.Code, "code", "", "exact A-share stock code")
				if b.strict {
					fs.StringVar(&in.StartDate, "from", "", "first Shanghai publication date YYYY-MM-DD")
					fs.StringVar(&in.AsOf, "date", "", "last Shanghai publication date YYYY-MM-DD")
					addHiddenFlagAlias(fs, "from", "start-date")
					addHiddenFlagAlias(fs, "date", "as-of")
				} else {
					fs.StringVar(&in.StartDate, "start-date", "", "first Shanghai publication date YYYY-MM-DD")
					fs.StringVar(&in.AsOf, "as-of", "", "last Shanghai publication date YYYY-MM-DD")
				}
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.StockFundamentals(ctx, in))
				}
			}},
		{legacy: "stock-evidence-search", domain: "stock", leaf: "evidence", short: "Search notices/reports and page through PDF text",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.StockEvidenceInput
				fs.StringVar(&in.Code, "code", "", "exact A-share stock code for search")
				fs.StringVar(&in.Query, "query", "", "literal search term")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				fs.StringVar(&in.DocumentID, "document-id", "", "read a document from a previous search")
				fs.IntVar(&in.Page, "page", 0, "document page number")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.StockEvidence(ctx, in))
				}
			}},
		{legacy: "stock-notices", domain: "stock", leaf: "notices", short: "Eastmoney notice list for one stock",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.StockDisclosuresInput
				fs.StringVar(&in.Code, "code", "", "Shanghai, Shenzhen or Beijing security code")
				fs.IntVar(&in.Page, "page", 0, "page starting at 1 (default 1)")
				fs.IntVar(&in.Limit, "limit", 0, "rows per page, 1 to 10 (default 10)")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.StockNotices(ctx, in).JSON()
				}
			}},
		{legacy: "stock-research-reports", domain: "stock", leaf: "reports", short: "Eastmoney research report list for one stock",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.StockResearchReportsInput
				fs.StringVar(&in.Code, "code", "", "Shanghai, Shenzhen or Beijing security code")
				fs.IntVar(&in.Page, "page", 0, "page starting at 1 (default 1)")
				fs.IntVar(&in.Limit, "limit", 0, "rows per page, 1 to 10 (default 10)")
				fs.IntVar(&in.Days, "days", 0, "inclusive Shanghai calendar days, 1 to 365")
				b.dateRange(fs, &in.StartDate, &in.EndDate)
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return capability.StockResearchReports(ctx, in).JSON()
				}
			}},
		{legacy: "security-search", domain: "stock", leaf: "search", short: "Security search (online A-share list and built-in indices)",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.SecuritySearchInput
				fs.StringVar(&in.Query, "query", "", "name, code fragment, or explicit exchange code")
				fs.IntVar(&in.Limit, "limit", 0, "return up to N matches (1 to 50, default 20)")
				fs.BoolVar(&in.OnlineETF, "online-etf", false, "permit a read-only Eastmoney ETF fallback")
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return s.SecuritySearch(ctx, in).JSON()
				}
			}},
		stockQuoteSpec(),
		{legacy: "market-rank", domain: "market", leaf: "rank", short: "Whole-market latest rank",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.MarketRankInput
				fs.StringVar(&in.Field, "field", "", "sort field (default change_pct)")
				fs.BoolVar(&in.Asc, "asc", false, "sort ascending")
				fs.IntVar(&in.Limit, "limit", 0, "maximum rows, 1 to 100 (default 100)")
				repeatFlag(fs, &in.Boards, "board", "board filter; repeat for each board")
				fs.BoolVar(&in.ExcludeST, "exclude-st", false, "exclude ST rows")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.MarketRank(ctx, in))
				}
			}},
		{legacy: "minute-sparks", domain: "market", leaf: "sparks", short: "Current trading-day minute sparks",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.MinuteSparksInput
				repeatFlag(fs, &in.Codes, "code", "instrument code; repeat per instrument (max 40)")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.MinuteSparks(ctx, in))
				}
			}},
		reviewInputSpec("cost-matrix", "Multi-stock anchor cost matrix"),
		reviewInputSpec("catalysts", "Recent catalyst events for a stock set"),
		{legacy: "screener-catalog", domain: "screen", leaf: "catalog", short: "Screener fields, formulas, and pattern blocks",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.ScreenerCatalogInput
				var noBlocks bool
				fs.StringVar(&in.Domain, "domain", "", "optional domain filter")
				fs.BoolVar(&in.ReadyOnly, "ready-only", false, "only return ready fields")
				fs.BoolVar(&noBlocks, "no-blocks", false, "omit parameterized pattern blocks")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					if noBlocks {
						f := false
						in.WithBlocks = &f
					}
					return packetJSON(capability.ScreenerCatalog(ctx, in))
				}
			}},
		{legacy: "screener-indicators", domain: "screen", leaf: "indicators", short: "Saved custom indicator definitions",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.ScreenerIndicatorsInput
				fs.StringVar(&in.IndicatorID, "indicator-id", "", "optional built-in or custom indicator ID/abbr")
				fs.StringVar(&in.IndicatorsFile, "indicators-file", "", "optional path to custom-indicators.json")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(capability.ScreenerIndicators(ctx, in))
				}
			}},
		{legacy: "screener-draft", domain: "screen", leaf: "draft", short: "Validate and compile a ScreenSpec draft",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.ScreenerDraftInput
				var specJSON, specFile string
				fs.StringVar(&specJSON, "spec-json", "", "structured ScreenSpec as JSON text")
				fs.StringVar(&specFile, "spec-file", "", "read a ScreenSpec from a JSON file")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					spec, err := readSpec(specJSON, specFile)
					if err != nil {
						return nil, err
					}
					in.SpecJSON = spec
					return packetJSON(capability.ScreenerDraft(ctx, in))
				}
			}},
		screenerScanSpec(),
		screenerStudySpec(),
		{legacy: "dynamic-boards", domain: "board", leaf: "dynamic", short: "Dynamic boards, members, and events",
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
				var in capability.DynamicBoardsInput
				fs.StringVar(&in.BoardID, "board-id", "", "optional exact dynamic board ID")
				fs.IntVar(&in.EventsLimit, "events-limit", 0, "max recent events (default 30, max 200)")
				fs.StringVar(&in.BoardsFile, "boards-file", "", "optional path to dynamic-boards.json")
				return func(ctx context.Context, source capability.AnomalySource, _ []string) ([]byte, error) {
					input := in
					if input.BoardsFile == "" {
						input.BoardsFile = source.BoardsFile
					}
					return packetJSON(capability.DynamicBoards(ctx, input))
				}
			}},
		{legacy: "data-coverage", domain: "data", leaf: "coverage", short: "Local archive coverage",
			bind: func(_ *cobra.Command, _ *pflag.FlagSet, _ flagBuilder) packetRunner {
				return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
					return packetJSON(s.Coverage(ctx))
				}
			}},
	}
}

func stockQuoteSpec() packetSpec {
	spec := packetSpec{legacy: "stock-quote", domain: "stock", leaf: "quote", short: "Explicit Shanghai/Shenzhen/Beijing quote"}
	spec.bind = func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
		var in capability.StockQuoteInput
		b.enum(fs, &in.View, "view", "", []string{"quote", "context"}, "view")
		fs.StringVar(&in.Code, "code", "", "exact security code with market")
		return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
			return s.StockQuote(ctx, in).JSON()
		}
	}
	return spec
}

func reviewInputSpec(name, short string) packetSpec {
	return packetSpec{legacy: name, domain: "review", leaf: name, short: short,
		bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
			var in capability.ReviewInput
			csvListFlag(fs, &in.Codes, "code", "stock codes; repeat or separate with commas")
			addHiddenFlagAlias(fs, "code", "codes")
			csvListFlag(fs, &in.Anchors, "anchors", "anchor dates YYYY-MM-DD")
			fs.StringVar(&in.Group, "group", "", "watchlist group name")
			fs.StringVar(&in.Date, "date", "", "local archive cutoff YYYY-MM-DD")
			fs.IntVar(&in.Days, "days", 7, "calendar days of catalysts")
			return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
				if name == "cost-matrix" {
					return packetJSON(s.CostMatrix(ctx, in))
				}
				return packetJSON(s.Catalysts(ctx, in))
			}
		}}
}

func screenerScanSpec() packetSpec {
	return packetSpec{legacy: "stock-screener", domain: "screen", leaf: "scan", short: "Whole-market or pool condition screening",
		bind: func(_ *cobra.Command, fs *pflag.FlagSet, _ flagBuilder) packetRunner {
			var in capability.ScreenerScanInput
			var specJSON, specFile string
			csvListFlag(fs, &in.Codes, "code", "security codes; repeat or separate with commas")
			csvListFlag(fs, &in.ExcludeBoards, "exclude-board", "exclude boards; repeat or separate with commas")
			fs.BoolVar(&in.ExcludeSuspended, "exclude-suspended", false, "exclude suspended stocks")
			fs.IntVar(&in.ExcludeNewDays, "exclude-new-days", 0, "exclude stocks listed for fewer calendar days")
			fs.StringVar(&in.SortBy, "sort-by", "", "sort by a catalog field, code or name")
			fs.StringVar(&in.SortExpr, "sort-expr", "", "sort by a whitelist numeric expression")
			fs.StringVar(&in.SortDir, "sort-dir", "", "sort direction: asc or desc")
			fs.StringVar(&in.GroupBy, "group-by", "", "aggregate by industry, board, board_count, board_type or reason")
			repeatFlag(fs, &in.Expressions, "expr", "whitelist time-series expression; repeat up to 8 times")
			fs.StringVar(&in.Date, "date", "", "optional target trading day YYYY-MM-DD")
			fs.StringVar(&in.Board, "board", "", "optional board filter")
			fs.BoolVar(&in.ExcludeST, "exclude-st", false, "exclude ST stocks")
			fs.IntVar(&in.Limit, "limit", 0, "max returned hits (1 to 200, default 50)")
			fs.StringVar(&specJSON, "spec-json", "", "structured ScreenSpec as JSON text")
			fs.StringVar(&specFile, "spec-file", "", "read a ScreenSpec from a JSON file")
			return func(ctx context.Context, s capability.AnomalySource, _ []string) ([]byte, error) {
				spec, err := readSpec(specJSON, specFile)
				if err != nil {
					return nil, err
				}
				in.SpecJSON = spec
				if resolve.Offline(ctx) {
					in.Offline = true
				}
				return packetJSON(capability.ScreenerScan(ctx, in))
			}
		}}
}

func screenerStudySpec() packetSpec {
	return packetSpec{legacy: "screener-study", domain: "screen", leaf: "study", short: "Historical screening rule event study",
		bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
			var in capability.ScreenerStudyInput
			var specJSON, specFile, horizons string
			csvListFlag(fs, &in.Codes, "code", "security codes; repeat or separate with commas")
			csvListFlag(fs, &in.ExcludeBoards, "exclude-board", "exclude boards; repeat or separate with commas")
			repeatFlag(fs, &in.Expressions, "expr", "whitelist time-series expression; repeat up to 8 times")
			fs.IntVar(&in.LookbackDays, "lookback-days", 0, "trading days to load from local TDX archive (default 120)")
			b.dateRange(fs, &in.StartDate, &in.EndDate)
			fs.StringVar(&in.Board, "board", "", "optional board filter")
			fs.BoolVar(&in.ExcludeST, "exclude-st", false, "exclude ST stocks on signal date")
			fs.IntVar(&in.CooldownDays, "cooldown-days", 0, "per-stock cooldown trading days (default 10)")
			fs.StringVar(&horizons, "horizons", "", "comma-separated holding horizons in trading days (default 1,3,5,10,20)")
			fs.IntVar(&in.MaxHits, "max-hits", 0, "max hit sample rows returned (default 50, max 200)")
			fs.StringVar(&specJSON, "spec-json", "", "structured ScreenSpec as JSON text")
			fs.StringVar(&specFile, "spec-file", "", "read a ScreenSpec from a JSON file")
			return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
				spec, err := readSpec(specJSON, specFile)
				if err != nil {
					return nil, err
				}
				in.SpecJSON = spec
				for _, part := range strings.Split(horizons, ",") {
					part = strings.TrimSpace(part)
					if part == "" {
						continue
					}
					v, err := strconv.Atoi(part)
					if err != nil || v <= 0 {
						return nil, inputError{"invalid horizon " + strconv.Quote(part)}
					}
					in.Horizons = append(in.Horizons, v)
				}
				return packetJSON(capability.ScreenerStudy(ctx, in))
			}
		}}
}

// newLhbCmd：顶层 lhb 保留 --view 兼容（旧语义），子命令 summary|cross|rank|seats 走新标准。
func newLhbCmd(app *cliApp) *cobra.Command {
	build := func(use, view, short string, strict bool) *cobra.Command {
		spec := packetSpec{short: short,
			bind: func(_ *cobra.Command, fs *pflag.FlagSet, b flagBuilder) packetRunner {
				var in capability.LhbInput
				fs.StringVar(&in.Date, "date", "", "trading day YYYY-MM-DD")
				if view == "" {
					b.enum(fs, &in.View, "view", "", []string{"summary", "cross", "rank", "seats"}, "view")
				}
				fs.StringVar(&in.Code, "code", "", "A-share code (required for seats)")
				fs.IntVar(&in.Limit, "limit", 0, "max rows in rank or cross view (default 50, max 100)")
				return func(ctx context.Context, _ capability.AnomalySource, _ []string) ([]byte, error) {
					if view != "" {
						in.View = view
					}
					return capability.Lhb(ctx, in).JSON()
				}
			}}
		return newPacketCmd(app, spec, use, strict)
	}
	root := markLegacy(build("lhb", "", "Dragon-tiger list summary, cross flows, rank, and seats", false), app.stderr)
	root.Hidden = false
	for _, entry := range []struct{ view, short string }{
		{"summary", "Summarize dragon-tiger institutional and hot-money flows"},
		{"cross", "Compare the same seats' buy and sell flows across stocks"},
		{"rank", "Show the full ranked dragon-tiger stock list for the day"},
		{"seats", "Show buy and sell seats for one stock (requires --code)"},
	} {
		child := build(entry.view, entry.view, entry.short, true)
		child.SetOut(app.out)
		root.AddCommand(child)
	}
	return root
}

// newMCPCmd：guanlan-data mcp 为 mcp-config.json 永久入口；mcp serve 共用同一实现。
func newMCPCmd(app *cliApp) *cobra.Command {
	var storeWrite bool
	build := func(use string) *cobra.Command {
		cmd := &cobra.Command{Use: use, Short: "Serve the read-only data tools over MCP stdio", Args: noArgs}
		cmd.RunE = func(cmd *cobra.Command, _ []string) error {
			if app.format != "json" {
				return flagErrorf("mcp only supports json")
			}
			ctx := capability.WithoutDailyPreparation(cmd.Context())
			if app.offline {
				ctx = resolve.WithOffline(ctx)
			}
			if storeWrite && (app.noStore || app.offline) {
				return flagErrorf("--store-write is incompatible with --no-store and --offline")
			}
			warning, closeStore, err := app.openStore(ctx, storeWrite)
			if err != nil {
				return err
			}
			defer closeStore()
			server := mcpserver.New(app.source, app.mcpDoctor)
			if !app.noStore || app.offline || warning != "" {
				mcpserver.UseProfile(server, app.offline, warning, app.stderr)
			}
			return server.Run(ctx, &mcp.StdioTransport{})
		}
		return cmd
	}
	root := build("mcp")
	root.PersistentFlags().BoolVar(&storeWrite, "store-write", false, "allow MCP to persist market data")
	root.AddCommand(build("serve"))
	return root
}
