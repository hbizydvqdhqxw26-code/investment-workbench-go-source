# 观澜独立取数 CLI / MCP

`guanlan-data.exe` 不需要启动桌面或连接模型。CLI 与 MCP 调用相同的能力实现，返回同一份 C06 数据包；取数与状态计算不依赖 `backend/data` 或旧 Agent。

当前源码提供 **30 个 MCP 数据工具**。安装版本的实际入口可查看 MCP 工具列表或运行 `guanlan-data --help`。

`review market`、`review cost-matrix`、`screen scan` 和 `screen study` 联网时自动准备所需的通达信盘后日线。加 `--offline` 使用已有定稿。预算内未补齐时，`partial` 回包的 `data.process.preparation` 给出已完成日期、缺少日期和续跑命令。 [复盘查询实现](../../capability/review.go)

`stock bars --code sh600519 --from 2026-11-30 --to 2026-12-04 --adjust hfq` 读取后复权日线。`--adjust` 和 MCP 的 `adjust` 支持 `none`、`qfq`、`hfq`，缺省为 `none`。前复权以最新一根为基准，后复权以上市首根为基准，按截至该日的除权因子倒数累乘。成交量和成交额沿用实际成交口径。缺基准或因子的区间保留原始价，复权价留空并给出原因。

## 标准命令树与退出码（Cobra，2026-12-04 起）

CLI 由 `spf13/cobra` 构建（边界登记见 `src/desktop/tools/agentcheck/config.json` 的 `cobra` integration）。命令形如 `guanlan-data <域> <动作> [flags]`：

| 域 | 动作 | 对应旧扁平命令（根级隐藏兼容，过渡期保留） |
| --- | --- | --- |
| `market` | `state` `rank` `sparks` `anomaly` | `market-state` `market-rank` `minute-sparks` `anomaly-process` |
| `pool` | `snapshot` | `pool-snapshot` |
| `board` | `rank` `members` `dynamic` | `board-rank` `board-members` `dynamic-boards` |
| `stock` | `search` `quote` `bars` `fundamentals` `notices` `reports` `evidence` | `security-search` `stock-quote` `daily-bars` `stock-fundamentals` `stock-notices` `stock-research-reports` `stock-evidence-search` |
| `lhb` | `summary` `cross` `rank` `seats`（顶层 `lhb --view` 仍兼容） | `lhb` |
| `news` | `telegraph` `policy` | `telegraph` `policy-news-archive` |
| `screen` | `catalog` `indicators` `draft` `scan` `study` | `screener-*` `stock-screener` |
| `review` | `market` `cost-matrix` `catalysts` | `cost-matrix` `catalysts` |
| `history` | `snapshot` `bars` `fund-flow` `futures` | `historical-snapshot` `historical-bars` `fund-flow-history` `futures-history` |
| `data` | `coverage` `time` `doctor` `plan` `prepare` | `data-coverage` `current-time` |
| `probe` | `pools` `breadth` `index` | `pools-probe` `breadth-probe` `index-probe` |
| `mcp` | （`serve` 同一实现） | `guanlan-data mcp` 永久兼容 |

通用选项有 `--format json|md|csv`、表格投影的 `--fields a,b`、`--data-dir`、`--no-store` 和 `--offline`。新命令区间参数用 `--from/--to`，仍接受 `--start-date/--end-date`。`version` 和 `--version` 显示构建版本、commit、协议基线与程序支持的 `schema_version`。

退出码（新分域命令）：`0` 成功（ok/empty/partial/stale）；`1` 运行期失败或数据包 `unavailable`；`2` 用法或参数错误（未知命令/参数、枚举不合法、参数校验类 `unavailable`）；`130` 中断。`unavailable` 时 stdout 仍输出完整 C06 包，stderr 打一行摘要。旧扁平命令过渡期保留旧语义（数据包一律 exit 0，参数错 exit 1）。`--format md` 不再整包倾倒 JSON，正文按表格/多段渲染，上限 24,000 UTF-8 字节。

| 能力 | 返回内容 | 来源 |
| --- | --- | --- |
| `current-time` / `get_current_time` | 指定 IANA 时区的当前民用时间、对应 UTC、星期和夏令时状态 | 本机时钟与 Go IANA 时区库 |
| `historical-snapshot` / `historical_snapshot` | 已登记历史冻结样本的覆盖、汇总、成员、逐股证据和相邻日比较 | 已配置的 `market_snapshot.py` 和冻结 `facts.json` |
| `historical-bars` / `historical_bars` | 单只证券未复权日线或 5 分钟线，可按日期分页 | TickFlow 本地 parquet 与采集清单，沪深日线可选腾讯补档 |
| `policy-news-archive` / `policy_news_archive` | 按发布日期筛选标题、来源和原文链接，返回首次入库时点及分页 | 只读 SQLite 的 `policy_news` |
| `fund-flow-history` / `fund_flow_history` | 单一板块的逐日主力资金净额、收盘后采集标记、采集时点和日期缺口 | 只读 SQLite 的 `fund_flow_daily` |
| `futures-history` / `futures_history` | 确切股指期货合约的逐日持仓、现货、结算、基差和归档覆盖 | 只读 SQLite 的 `futures_position_daily` |
| `data-coverage` / `data_coverage` | 四池已验证的归档日期、分池行数和已观察证券数；封板、开板事件的日期、记录数和证券数；历史 K 线、冻结快照和板块资金归档入口 | 配置的四池归档和只读 SQLite；无需请求行情服务 |
| `anomaly-process` / `anomaly_process` | 封板、开板观察的时序与前后状态；当前状态的依据；独立池证据与缺口 | 指定 SQLite 的 `stock_change_history` 表，只读；已有四池归档 |
| `market-state` / `market_state` | 全市场分布、五指数报价及分时、两市量能过程；各来源时点和缺口 | 共享 `src/marketdata/market`，直连在线源 |
| `pool-snapshot` / `pool_snapshot` | 四池完整成员、计数、连板和晋级分组、同花顺归因及分池缺口 | 指定日期的已有四池归档；与桌面共用解析和计算 |
| `board-rank` / `board_rank` | 行业或概念板块的最新排行首批，含板块代码、来源总数、返回数 | 共享 `src/marketdata/market` 东财板块行情，直连在线源 |
| `board-members` / `board_members` | 按东财板块代码全分页查询最新成分及行情，可选择涨跌分布摘要 | 共享 `src/marketdata/market` 东财成分股行情，直连在线源 |
| `stock-notices` / `stock_notices` | 个股公告列表、发布日期、官方详情链接及续页 | 共用东财公告读取，和桌面同源 |
| `stock-research-reports` / `stock_research_reports` | 个股研报、评级与预测字段、显式日期窗口和续页 | 共用东财研报读取 |
| `security-search` / `security_search` | 沪深京证券名称或代码搜索，显式开启时补查场内基金 | 在线 A 股名单、定稿的本机名单和内置指数目录 |
| `stock-quote` / `stock_quote` | 显式沪深北单券报价、原币、量额和有效五档 | 桌面共用腾讯/新浪路由解析 |
| `market-rank` / `market_rank` | 全市场最新榜单、过滤与覆盖/截断 | 桌面排行共用 `market.GetMarketRank` |
| `minute-sparks` / `minute_sparks` | 指定 A 股当前已确认交易日的小图点/昨收 | 板块成员小图共用 `market.GetMinuteSparks` |
| `stock bars` / `daily_bars` | 沪深京个股支持不复权、前复权和后复权，指数按点位返回 | 已定稿档案与共享在线日线，复权使用通达信除权档案等原始条款 |
| `telegraph` / `telegraph` | 快讯电报按日/关键词/来源或 ID 检索 | 只读 SQLite 快讯归档 |
| `stock-fundamentals` / `stock_fundamentals` | 个股基本面、财务摘要、重要公告与机构预期 | 桌面共用基本面取数 |
| `stock-evidence-search` / `stock_evidence_search` | 公告/研报证据检索与 PDF 原文分页读取（依赖 `pdftotext`） | 东财公告/研报 + 本地 `pdftotext` |
| `screener-catalog` / `screener_catalog` | 选股器字段、观澜原式、形态积木与目录说明 | `src/marketdata/screener` 单一真源 |
| `screener-indicators` / `screener_indicators` | 列出已保存自定义指标定义 | 只读自定义指标配置 |
| `screener-draft` / `screener_draft` | 校验并编译 `ScreenSpec` 草稿 | `src/marketdata/screener` |
| `stock-screener` / `stock_screener` | 全市场或指定池条件选股与排序分组（支持 `--offline`） | `datasets/quotes` + `src/marketdata/screener` |
| `screener-study` / `screener_study` | 历史日期区间选股规则事件回测（含冷静期与前瞻收益） | 本地日线归档 + `src/marketdata/screener` |
| `dynamic-boards` / `dynamic_boards` | 动态板块列表、成分与进出事件 | 只读动态板块配置与状态 |
| `lhb` / `lhb` | 龙虎榜汇总、席位交叉、排行与单股席位明细 | 只读 SQLite + 在线龙虎榜 |
| `review cost-matrix`（仅 CLI） | 多股锚点成本区间矩阵 | 通达信盘后日线和已定稿行情截面 |
| `review catalysts`（仅 CLI） | 催化事件 | 档案留存由 M4 接管 |
| `pools-probe` / `breadth-probe` / `index-probe`（仅 CLI） | 逐源在线探针（不写库） | 东财 / 同花顺 / 通达信 / 扶摇 / 腾讯 |

返回的 `data.current_state`、`data.process`、`data.evidence`、`data.gaps` 分别承载状态、过程、依据和未知。请按实际返回的对象结构读取；外壳中的 `status` 区分正常、真空、部分缺失、陈旧与不可用。这里的状态来自记录和计算，未包含交易方向或收益判断。

## 配置和资料目录

程序只读系统用户配置目录内 `guanlan-data/market-egress.json` 和 `guanlan-data/market-api-keys.json`。行情 Key 也可以通过已有的 `FUYAO_API_KEY` 或 `TICKFLOW_API_KEY` 提供。

| 系统 | 默认资料目录 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\guanlan-data` |
| Linux | `$XDG_DATA_HOME/guanlan-data`，未设置时为 `~/.local/share/guanlan-data` |
| macOS | `~/Library/Application Support/guanlan-data` |

用 `--data-dir <目录>` 指定资料位置。`market.db` 存放行情输入、定稿结果与交易日历。CLI 默认可写，`--offline` 只读本机资料，`--no-store` 只用内存。帮助、版本和目录类命令无需创建资料目录。遇到更新版本生成的库时普通查询只读进行，`note` 写明未持久化的原因；`data prepare` 这类显式写入会报版本错误，需要升级程序或另选资料目录。

```powershell
guanlan-data --data-dir D:\research\market data doctor
guanlan-data --data-dir D:\research\market data plan -- review market --date 2026-12-04
guanlan-data --data-dir D:\research\market data prepare -- review market --date 2026-12-04
guanlan-data --data-dir D:\research\market --offline review market --date 2026-12-04
```

`doctor` 默认只检查本机配置、目录权限、版本及各数据集定稿覆盖。Key 只报告是否配置及来源。`--probe` 才运行在线探针。`plan` 离线执行同一查询并报告输入缺口：`inputs` 列出沿途探到的每个输入，`need_online` 只列影响结果的缺项，离线结果已完整（`result_status` 为 `ok`）时为空。`prepare` 在线补齐输入，查询包仍走 stdout，落盘键和剩余缺口走 stderr。

## 构建与 CLI

在仓库根目录执行下列命令，得到 Windows x64 取数程序、`SHA256SUMS` 与 `release.json`。

```powershell
.\src\marketdata\scripts\build-release.ps1 -OutputDir .\output\candidate\marketdata-release -Version v0.1.0
```

查询指定时区的当前时间：

```powershell
.\output\candidate\guanlan-data.exe current-time --timezone America/New_York
```

`data.current_state` 给出 `timezone`、带 UTC 偏移的 `datetime`、同一瞬间的 `utc`、`weekday` 和 `is_dst`。默认时区是 `Asia/Shanghai`。C06 外壳的 `as_of` 和 `fetched_at` 统一用上海本地时刻。时钟工具不判断交易日、上一交易日或交易阶段。

先查看本机数据覆盖：

```powershell
.\output\candidate\guanlan-data.exe data doctor
```

`data doctor` 按数据集展示 `market.db` 的定稿天数、最早和最晚日期。原 `data coverage` 保留协议字段，异动等还需 M4 采集的档案给出结构化缺口。

广度与指数日线只取在线源（通达信盘后包、扶摇、腾讯），桌面首次打开时后台补齐 250 个交易日；不导入旧广度 / 指数归档（旧库已实测有误，且不是在线源）。两市成交额按同日上证指数与深证综指的成交额合计，两个指数都齐全才计入。

逐个探测来源，输出结果与错误，不写入定稿库。

```powershell
guanlan-data breadth-probe --date 2026-11-20 --source tdx-daily-package --force
guanlan-data index-probe --date 2026-11-20 --symbol sz399106 --source fuyao-index
guanlan-data pools-probe --date 2026-11-20 --source ths-datacenter
```

广度使用通达信官网盘后包。指数可指定 `fuyao-index`、`tdx-daily-package`、`tencent-fqkline`。扶摇密钥沿用运行目录的行情密钥配置，或已有的 `FUYAO_API_KEY`。腾讯指数缺成交额，探针显示部分数据。省略来源时逐个探测，`--force` 允许直接核对能力声明之外的日期。

已收盘四池的 `ths-datacenter` 探针使用同花顺涨停、炸板和跌停名单，以前一交易日的同花顺涨停名单和当日通达信行情拼出昨涨停。不指定来源时（东财在约 15 个交易日内可用），同花顺结果附带 `yzt_diff`：与东财昨涨停名单的差异，每只都由当日、前一交易日盘后包给出原因——`suspended_today`（今天无成交，本口径不计）、`resumed_today`（前一交易日无成交、今天复牌）、`beijing`（北交所，同花顺名单不含）、`unexplained`（需要查来源）。

读取指定证券和日期的过程：

```powershell
.\output\candidate\guanlan-data.exe market anomaly --code 000530 --date 2026-11-11
```

异动过程归档需要 M4 采集。四池证据优先读取本机 `market.db` 的定稿，缺口按来源在线取数并在回包中说明。

从已有归档读取四池：

```powershell
.\output\candidate\guanlan-data.exe --offline pool snapshot --date 2026-11-13
```

省略日期时选择最近的归档清单；指定日期缺失、文件损坏会明确返回错误，不换成另一日。交易日取自清单，`fetched_at` 保留实际采集时间。按历史日期读取不等于“当时可知”查询，也不产生完整盘中过程；未知池和依赖它的统计保留为空值。

使用 `--view summary` 读取计数、连板和晋级分组。`full` 是默认视图，可用 `--pool`（`zt`、`zb`、`dt`、`yzt`）和 `--code` 选择成员明细。

```powershell
.\output\candidate\guanlan-data.exe pool-snapshot --date 2026-11-13 --view summary
.\output\candidate\guanlan-data.exe pool-snapshot --date 2026-11-13 --pool zt --code 000530.SZ
```

使用摘要或筛选时，`selection.stats_scope` 标为 `whole_archive`，统计仍覆盖可读取的整份归档。`selection.member_details` 逐池区分未请求、来源不可用、筛选无匹配和有明细。

最新行情直连在线源（全市场行情数据集 `datasets/quotes`）。证券名单来自名单数据集：在线取扶摇全市场名单（有 Key 时）或通达信代码表，断网时读只读定稿库里最近一份存档并写明日期；不再读静态名单文件或本机 Tushare 表。

```powershell
.\output\candidate\guanlan-data.exe market-state --view state
```

`--view state` 读取市场分布、指数报价和两市成交额。`--view process` 读取指数分时和量能曲线。默认 `full` 同时获取两部分。指定单一视图时，未请求的段落为 `null`，依据标为 `not_requested`。

## 板块排行与成分股

```powershell
.\output\candidate\guanlan-data.exe board-rank --type industry --sort change --limit 100
.\output\candidate\guanlan-data.exe board-rank --type concept --sort main --asc --limit 30
.\output\candidate\guanlan-data.exe board-members --code BK0475
.\output\candidate\guanlan-data.exe board-members --code BK0475 --view summary
```

排行默认读取行业涨幅降序，`--asc` 切换升序。`--sort main` 按来源报告的主力净额排序。每次只取首批，上限 100 行，实际 `limit`、`returned` 和 `source_total` 随包返回。板块可能跨层级且成分重叠，排行中没有出现的名称仍可能存在。

用排行中的东财板块代码查询成分股。默认返回本次取得的全部成员及行情字段，`summary` 只返回涨跌分布和覆盖。`source_total` 是来源报告的总数，`fetched` 是实际取到的成员数，`known_change` 是涨跌平及中位数使用的样本数。缺失的行情字段保留为 `null`，实际零值仍为零。分页失败时保留已取得的数据、失败页和错误；`as_of` 是来源给出的行情时点，`fetched_at` 是采集时点。两项能力均查询最新来源，不提供历史板块排行或历史成员表。

## 全市场排行与成员分时小图

```powershell
.\output\candidate\guanlan-data.exe market-rank --field change_pct --limit 100
.\output\candidate\guanlan-data.exe market-rank --field amount --asc --limit 3 --board 科创板 --board 创业板 --exclude-st
.\output\candidate\guanlan-data.exe minute-sparks --code sh600519 --code sz000001
```

`market_rank` 的 `field/asc/limit/boards/exclude_st` 直接交给共享行情排序；limit默认100且最多100。回包单列证券名单、取得报价、过滤匹配、实际返回数和截断。没有完整快照不当作真实空；源陈旧及部分覆盖保留状态。

`minute_sparks` 的 `codes` 须为1～40个有明确交易所的A股标识，不是历史查询。返回当前已确认交易日的原生时间/价格点与同日昨收，保留盘前/盘后点及逐证券错误，最新有效价格点作为as_of。批次取得时点不表示每个证券绕过了共享短缓存。

## 采集、任务、对照与导出（M4b）

```powershell
.\output\candidate\guanlan-data.exe data collect                      # 各域采一次
.\output\candidate\guanlan-data.exe data collect --domain futures --follow  # 前台持续采集，Ctrl-C 结束
.\output\candidate\guanlan-data.exe data jobs                         # 查看各域状态、水位、漏采、下一次时点
.\output\candidate\guanlan-data.exe data jobs cancel telegraph        # 停采该域，resume 恢复
.\output\candidate\guanlan-data.exe data compare --from-stock-db D:\old\stock.db --days 10   # 只读对照旧库与独立归档
.\output\candidate\guanlan-data.exe data export --to D:\backup\gd --start 2026-12-01
.\output\candidate\guanlan-data.exe --data-dir D:\other data import --from-stock-db D:\backup\gd\archive.db --boards-file D:\backup\gd\dynamic-boards.json
```

当前采集域有八个。`anomaly` 是东财盘口异动全部类型的最新 500 条，交易时段每分钟一次。`concepts` 是全市场个股的概念成员：东财只给当前归属，历史补不回来，所以每个交易日收盘定稿后（15:30 起）取一次，存进 `market.db`，未存成完整定稿时每 30 分钟重试到 22:40；`review market --view panorama` 的概念关系读截止日前一交易日及以前最近的一份。`fundflow` 是行业、概念板块的当日主力净流入，收盘后观测一次即为终值。`futures` 是期指前 20 会员持仓与基差，主力合约回取 120 个交易日。`minute` 是全市场分时特征：用通达信历史分时（免 Key，按股逐日）现算冲高回落、尾盘、早盘见顶等，交易日 15:10 起取当天，并保持最近 60 个交易日齐全，每次最多现算 10 天，没齐每 10 分钟接着补；原始分时只留最近 10 个交易日，跑完即删更早的，特征一直留，供 `review market --view panorama` 的分时关系读。`pools` 是定稿四池：交易日 16:41 盘后包就绪后取当天，当晚采到的才不是补录档；并把同花顺仍能回溯的约 250 个交易日全部补进本地（每次最多 50 天，没齐每 10 分钟接着补），同花顺的窗口每天往前滚，滚出去的日子就再也取不到了。`review market` 的 `regime`、`panorama`、`feedback` 读它。`policy` 是国务院各部委官网政策新闻，每天上海时间 08:20 与 18:20 各采一轮。`telegraph` 是快讯三源：财联社近期快讯缓存、新浪财经 7x24 最新 20 条、外媒（TradingView 中文新闻）前 11 条及其摘要，每分钟一次；单源失败记缺口，三源都失败才算本次失败。快讯只在显式查询时读出（`news telegraph`、MCP `telegraph`、`review_market` 的 `catalysts` 视图），不进入任何默认输出。外媒在国内通常要走代理：在 `market-egress.json` 的 `proxy_domains` 里加 `news-mediator.tradingview.com` 和 `news-headlines.tradingview.com`，并配 `proxy_url`。代理只管 `proxy_domains` 里的域名：开着 TUN 时，新浪、财联社、东财等其余国内源与通达信照常走物理网卡，不因此改走 TUN。除 `concepts`、`minute`、`pools` 外各域都写入资料目录的 `archive.db`，可与普通查询并行。多个 `data collect` 进程同时运行时，同一域同一时间只由持有租约的进程采集。`--follow` 每次运行写一行 JSON 记录，结构同 `data collect` 回包中的 `runs[]`。采集需要联网和可写资料目录，与 `--offline`、`--no-store` 互斥。

`data compare` 只读打开旧库与 `archive.db`，按表列出两边首末日期、最近 N 个有数据日期的逐日行数，以及只有一边有数据的日期。旧库缺表或有只在旧库的日期时回包为 `partial`。快讯另按来源分列（`by_source`），某一源只在旧库有的日期也列进缺口。移交桌面定时任务前先用它确认独立归档已覆盖。

`data export` 的目标目录不能已有导出文件。导出物不含本机采集任务记录；`manifest.json` 写明版本、范围、逐表行数和恢复命令。

## 板块资金流日度归档

```powershell
.\output\candidate\guanlan-data.exe history fund-flow --kind industry --code BK0475 --from 2026-11-12 --to 2026-11-13
```

日期按上海日历，首尾包含，单次最多 366 天。MCP 的 `fund_flow_history` 接受 `kind`、`code`、`start_date`、`end_date`。独立产品的日度值由 `data collect --domain fundflow` 采集。

逐日结果在 `data.process`，金额为元。实际零值保留；已知交易日无相应记录列入 `missing_dates`，交易日历无法确认的日期单独列入 `calendar_unknown_dates`。每行 `fetched_at` 是归档采用的真实采集时点，`complete` 表示归档采用了收盘后的采集。包级 `as_of` 只到交易日；无匹配记录时归档查询返回 `empty`，库或表不可读时返回 `unavailable`。历史查询只读日度档案。

## 股指期货日归档

```powershell
.\output\candidate\guanlan-data.exe history futures --contract IF2612 --from 2026-11-12 --to 2026-11-13
```

查询指定 IF、IH、IC 或 IM 的确切合约，按上海日期首尾包含，最多 366 天。独立产品的期指持仓由 `data collect --domain futures` 采集。数据合同中的前 20 会员多空持仓和变动以手表示，价格、现货指数涨跌和基差以点表示。基差方向是现货指数收盘减期货结算价。缺失字段为 `null`，真实零原样保留。

回包给出当前存储版本、首次及最近入库时点。入库时点转为上海时间，缺少可信偏移的值保留未知。主力标记仅记录某次采集时的主力判断及该次最新日期。归档空表、指定合约无匹配和读取失败分别说明，已归档首尾内的缺失交易日与日历未知日期分开报告。

## 政策新闻归档

```powershell
.\output\candidate\guanlan-data.exe news policy --from 2026-11-01 --to 2026-11-14 --source 国家发展和改革委员会 --limit 10
```

MCP 工具 `policy_news_archive` 共享同一查询。日期按原文发布日期筛选，首尾包含。可选 `source` 精确匹配来源，`keyword` 匹配标题文本。独立产品的部委政策由 `data collect --domain policy` 采集。

CLI 的标准输出只写 JSON，诊断写标准错误。来源失败也可形成 `unavailable` 数据包，调用者应读取 `status` 和 `errors`。



## 证券目录与指定证券报价

```powershell
.\output\candidate\guanlan-data.exe stock search --query 000001 --limit 5
.\output\candidate\guanlan-data.exe security-search --query 513310 --online-etf
.\output\candidate\guanlan-data.exe stock-quote --code sz000001
.\output\candidate\guanlan-data.exe stock-quote --code sh000001
.\output\candidate\guanlan-data.exe stock-quote --code bj920982
```

证券搜索读取在线沪深京 A 股名单、最近的本机定稿及内置指数。按名称搜索需要来源提供名称。支持代码片段和显式交易所，返回行默认 20、上限 50。目录没有统一的供应商数据时点，`as_of` 为 `null`。

`--online-etf` 在联网状态下允许向东方财富发起一次场内基金补查。使用 `data.evidence.etf_online` 查看补源状态。

指定报价要求显式沪深北市场代码，例如平安银行 `sz000001` 与上证指数 `sh000001`。也接受 `000001.SZ` 一类带后缀写法。沪深走腾讯，北交所走新浪。现用桌面继续支持原有港美股报价。工具返回实时源最新一笔可见记录，休市仍可能拿到前一交易日行情。成交量与五档委托量以手表示，价格及成交额按 `currency` 标示的原币币值，指数价格为点；指数不会显示股票盘口。没有源确认的数值为 `null`。供应商明确无匹配为 `empty`，HTTP 失败、格式错误或响应无法确认请求标的为 `unavailable`。行情时点与上海取数时间分别在 `as_of` 和 `fetched_at`。
## 个股公告与研报

```powershell
.\output\candidate\guanlan-data.exe stock-notices --code sh600519 --limit 5
.\output\candidate\guanlan-data.exe stock-research-reports --code 600519.SH --days 7 --end-date 2026-11-15 --limit 5
```

公告读取东方财富证券公告列表，研报读取东方财富个股研报列表，两条查询均只读在线元数据，返回东财来源 ID 及相应详情页链接，无正文或 PDF。使用可以由六位号码唯一识别的沪深北标的，代码在回包里带市场前缀。沪指 `sh000001` 与深市股票 `sz000001` 共用六位号码，前者不能提交到这两个接口。源的零条只表示本次查询范围内零命中，不能证明股票不存在或其他来源没有记录。

`as_of` 是本页最新一条的发布日期，`fetched_at` 是成功取得数据的上海时刻。真实空页返回 `empty` 与 `current_state: []`，网络、HTTP、业务响应失败返回 `unavailable` 与错误。页内部分行与证券或研报日期范围不匹配、或公告发布日期无法确认时保留可用行并报告 `partial`。每页默认及上限 10 条，`data.evidence` 给来源总数、实际行数及 `next_page`。续页保持代码和页长，研报还须保留回包的结束日期及原天数。在线数据会修订，翻页过程中顺序也可能变化。

研报工具须明确指定上海起止日期，或指定 `days`（1–365）并可固定 `end_date`。续页保留标的，把 `params.window.continue_with` 中的查询参数用于下一页。桌面研报面板保留原有浏览范围。研报行的 `research` 保留上次评级、评级变动编码、EPS/PE 预测、目标价上下沿和研究员，缺项为 `null`。

K 线、资金、期指、政策和研报返回 `params.window`。`requested` 是请求区间，`page` 是本次读取区间，`actual` 是本次返回记录的日期首尾。`missing_dates` 表示源或归档已经确认的缺日，无法按日判断时为 `null`。`complete` 对当前回包的请求覆盖负责。资金和期指可用 `page_days` 和 `before` 逐段读取，政策和研报分别按游标和页码续读。事件列表的空白日期不能用于推断资料缺失。
## 历史冻结快照

优先读取 `WB_SNAPSHOT_CONFIG` 指定的文件，其次查找可执行文件同目录的 `snapshot-link.json`，最后使用桌面运行时配置登记的快照路径。

```json
{
  "python": "D:/workspace/.venv/Scripts/python.exe",
  "script": "D:/workspace/replay/market_snapshot.py",
  "cwd": "D:/workspace",
  "snapshots": [
    {"date": "2026-11-04", "time": "15:00", "facts": "D:/archive/2026-11-04/facts.json"},
    {"date": "2026-11-05", "time": "15:00", "facts": "D:/archive/2026-11-05/facts.json"}
  ]
}
```

相对路径以配置文件目录为基准。`cwd` 可省略，默认是脚本目录。`coverage` 仅列登记日期、上海时刻和冻结文件是否存在，内容与输入版本由实际读取核验。未登记日期或时刻返回 `unavailable`。同一日期登记多个时刻时，请显式指定 `--time`。

```powershell
.\output\candidate\guanlan-data.exe historical-snapshot --action coverage
.\output\candidate\guanlan-data.exe historical-snapshot --action summary --date 2026-11-04
.\output\candidate\guanlan-data.exe historical-snapshot --action members --date 2026-11-04 --group unknown --limit 25
.\output\candidate\guanlan-data.exe historical-snapshot --action securities --date 2026-11-04 sh600001 sz000001
.\output\candidate\guanlan-data.exe historical-snapshot --action compare --date 2026-11-04 --to-date 2026-11-05
.\output\candidate\guanlan-data.exe historical-snapshot --action compare-members --date 2026-11-04 --to-date 2026-11-05 --transition down,up --limit 25
```

两种成员分页每页 1–200 只，默认 25。续页保留原查询条件，传回 `next_cursor`。逐股查询一次 1–10 个带市场前缀的代码。MCP 使用 `compare_members` 和 `transition: ["down", "up"]`。相邻来源交易日与样本可比性由原读取程序核验，结果保留原 C06 数据包的证据、未知与分页字段。

## MCP

独立运行时可直接让 MCP 客户端启动 `guanlan-data.exe mcp`。Windows 桌面也会发布配套程序和 `mcp-config.json` 样例。

将 `%APPDATA%\Guanlan\mcp-config.json` 中的 `guanlan` 条目复制到支持 MCP 的客户端。桌面生成的条目包含本机绝对路径，形如下面的配置。

```json
{
  "mcpServers": {
    "guanlan": {
      "command": "C:\\Users\\YourName\\AppData\\Local\\Guanlan\\bin\\guanlan-data.exe",
      "args": ["mcp"]
    }
  }
}
```

原生程序通过官方 Go SDK 提供标准 stdio 传输。配置后实际调用 `get_current_time` 和 `data_coverage`，核对前者返回时间、后者返回预期的历史归档范围。若升级时固定程序被客户端占用，桌面会记录警告并保留已有副本。关闭占用它的 MCP 会话后，下次启动桌面会再次同步。

MCP 默认只读本机 `market.db`，在线结果可以在内存中使用。需要跨进程保留资料时，先用 CLI 准备，或让启动方显式传 `mcp --store-write`。如需指定目录，在启动参数加 `--data-dir`。历史快照独立按 `WB_SNAPSHOT_CONFIG` 或 exe 同目录的 `snapshot-link.json` 查找。

当前提供 30 个只读工具（与 `src/marketdata/capability/mcpserver/server.go` 同步）。

| 工具 | 调用参数 |
| --- | --- |
| `historical_snapshot` | `action`（默认 `coverage`）；按操作可用 `date`、`time`、`to_date`、`group`、`transition`、`limit`、`cursor`、`codes` |
| `get_current_time` | 可选 `timezone`（IANA 时区，默认 `Asia/Shanghai`） |
| `data_coverage` | `{}` |
| `anomaly_process` | 可选 `view`（`stock`、`board_resonance`）、`code`、`date`、`limit` |
| `market_state` | 可选 `view`（`full`、`state`、`process`、`positions`、`history`、`background`）、`days`、`end_date` |
| `pool_snapshot` | 可选 `date`、`view`（`full`、`summary`、`structure`、`by_theme`、`theme_series`、`ladder`、`paths`、`screen`）、`days`、`pool`、`code` |
| `board_rank` | 可选 `view`（`rank`、`flow_lines`）、`type`（`industry`、`concept`）、`sort`（`change`、`main`）、`asc`、`limit`、`query`、`code` |
| `board_members` | `code`、可选 `view`（`full`、`summary`、`context`） |
| `daily_bars` | `code`，可选 `start_date`、`end_date`、`limit` |
| `historical_bars` | `code`、`period`、`start_date`、`end_date`，可选 `time`、`page_days`、`before`、`online_fill` |
| `fund_flow_history` | `kind`、`code`、`start_date`、`end_date` |
| `futures_history` | `contract`、`start_date`、`end_date` |
| `policy_news_archive` | `start_date`、`end_date`，可选 `source`、`keyword`、`limit`、`cursor` |
| `telegraph` | 可选 `article_ids`、`date`、`keyword`、`source`、`limit` |
| `stock_notices` | `code`，可选 `page`、`limit` |
| `stock_research_reports` | `code`、`start_date` + `end_date` 或 `days`，可选 `page`、`limit` |
| `stock_fundamentals` | `code`，可选 `start_date`、`as_of`，返回公司、财务、重要公告及机构预期 |
| `stock_evidence_search` | 搜索用 `code`、`query` 及可选起止日期，选中原文后用同一工具传 `document_id` 和所需 `page` |
| `security_search` | `query`，可选 `limit`、`online_etf` |
| `stock_quote` | `code`（显式沪深北证券代码），可选 `view`（`quote`、`context`） |
| `market_rank` | 可选 `field`、`asc`、`limit`、`boards`、`exclude_st` |
| `minute_sparks` | `codes`（1–40 个标的） |
| `screener_catalog` | 可选 `domain`、`ready_only`、`with_blocks` |
| `screener_indicators` | 可选 `indicator_id` |
| `screener_draft` | `spec`（待校验的 ScreenSpec） |
| `stock_screener` | `spec` 或 `expressions`；可选范围、排序、分组、排雷和 `offline` 参数 |
| `screener_study` | `spec` 或 `expressions`；可选范围、回放日期、`cooldown_days`、`horizons`、`max_hits` 等 |
| `dynamic_boards` | 可选 `board_id`、`events_limit` |
| `lhb` | 可选 `date`、`view`（`summary`、`cross`、`rank`、`seats`）、`code`、`limit` |
| `review_market` | `date`，可选 `days`、`view`、`anchor`、`codes`、`pick` 或只读 `sql` |

文本结果与 `structuredContent` 为同一数据包。

`stock_evidence_search` 的 PDF 文本读取依赖本机可执行的 `pdftotext`。搜索结果保留原文地址，扫描版 PDF 可打开原件查看。

## Go 客户端

导入本模块的 `client`，用 `client.Open(Options{DataDir, ConfigDir, Offline, Writable})` 打开资料配置。选项省略时使用系统默认目录和只读存储。每个进程只能同时使用一份配置，用完调用 `Close`。同一写模式的调用可以并发，共用已打开的行情库；只读的 `Plan` 与可写调用交替时，先等在途调用结束再切换。

`Query(ctx, "security_search", json.RawMessage(...))` 使用现有 MCP 工具名和 JSON 参数，返回 C06 JSON。`Plan` 返回离线覆盖的 C06 包。`Prepare` 返回查询包和本次落盘及缺项报告，需要在线及可写选项。

## 观澜侧栏

侧栏的 `ChatStream` 将本轮消息和对话历史交给官方 Eino ADK 的 `ChatModelAgent` 与 `Runner`。执行器通过官方 Go MCP SDK 的内存传输调用上述只读工具，与独立 MCP 服务共用工具注册和参数定义。侧栏显示流式回答和工具状态。查询参数、原始 C06 回包及结果引用随既有会话保存，工具明细可展开核对；后续轮次通过会话内 `read_tool_result` 按需回读原包，保留原数据时点，也可继续请求新数据。这个会话工具不属于独立 MCP 的取数能力。`@` 仅提示模型用户关注的主题或对象。

桌面侧栏与独立取数进程使用各自的资料配置。桌面中的个股上下文等界面动作由独立的 `guanlan_ui_execute` 服务提供。

Eino 每轮对话默认最多进行 20 次模型生成，应用沿用该默认值。`CancelChat` 停止当前轮的流式输出和工具等待，已经启动的共享行情请求可按各自原有的超时设置收尾。

## 本地历史 K 线

```powershell
.\output\candidate\guanlan-data.exe historical-bars --code sh600519 --period 1d --start-date 2026-11-04 --end-date 2026-11-04
.\output\candidate\guanlan-data.exe historical-bars --code sh600519 --period 5m --start-date 2026-11-04 --end-date 2026-11-04 --time 09:41
```

沿用历史快照的配置查找顺序。配置的相对路径以配置文件所在目录为基准。给既有配置增加 `bars_reader`（`src/research/replay/historical_bars.py`）、`bars_daily_root`（`assets/research/replay/data/daily`）和 `bars_minutes_root`（`assets/research/replay/data/minutes5m`），路径按实际位置填写。两种周期共用配置中的 Python，需要 pandas 和 pyarrow。

截止时点只作用于结束日，默认上海时间 15:00。日线在 15:00 完成，五分钟线使用原始结束时标。回包 `as_of` 记录最后返回的 K 线结束时间。日历取自可观察交易日，缺响应与缺行不代表停牌。回包使用未复权源值，保留成交量（手）、成交额（元）和原料版本。

可用 `--page-days 5` 取请求区间内最新五个自然日。续页保留原起止日期和页长，将回包中的 `params.next_before` 传给 `--before`，续页只查严格早于该日期的数据。游标为 `null` 时已到所请求区间的起点。MCP 和侧栏工具使用同名字段的下划线写法。

默认读取冻结归档。显式传 `--online-fill`（工具参数 `online_fill: true`）时，沪深未复权日线可以用腾讯补本页的缺失日期，每页最多请求 550 个自然日。本地记录优先，在线行带来源及采集时点，成交额留空。补入在线行的回包标 `live/partial`，原本地缺口和未知范围仍保留。腾讯不支持北交所日期区间及五分钟补档，失败时保留本地读数。

候选前端复用现有 K 线组件：点击「本地历史」可选择日期、日线／5 分钟和上海截止时刻；侧栏历史查询回执中的「在K线查看」直接打开原回包，不重复取数。历史图保持未复权口径，并展示缺口；切回「返回行情」恢复原在线图。当前历史视图选择只保存在本次进程，重启后可从已保存的聊天回执再次打开。

可在 `src/desktop` 下设置 `WB_RECEIPT_LIVE_DB`、`WB_RECEIPT_LIVE_CONFIG_ID` 和 `WB_SNAPSHOT_CONFIG` 后运行真实历史 K 线模型验收：

```powershell
go test -tags live -timeout 5m -count=1 -v -run '^TestHistoricalBarsLive$' ./backend/chat
```

`data-coverage` 的 `current_state.historical_bars` 列出两个周期的本地清单状态。清单登记后返回全库文件登记日期的并集范围、观测交易日数、最近五个观测日，另列请求计划和缺响应、空响应条目数（请求与证券组合）。`manifest_registered` 表示清单可读，单券原料须通过 `query` 提供的 `historical_bars` 入口核实。`unconfigured` 和 `unreadable` 分别表示未登记和已配置但不可读取；`current_state.historical_snapshot` 提供已有冻结快照覆盖查询。

如需启用已验证的整日修订，在同一配置中增加可选的 `bars_updates_root`，指向含发布索引 `manifest.json` 的目录。例如，测试可指向 `assets/research/replay/data/daily-updates-acceptance`。读取按有效发布日替换整日原料，已发布日缺少某只证券时保留缺口。目录同时列出发布和失败记录，默认查询日期只用基础清单与通过校验的已发布日期。配置后的索引缺失或损坏会报告读取错误。

使用本地补采索引时，同时配置 `bars_dataset_index`（例如 `assets/research/supplements/20261114/dataset-index.json`）和 `bars_dataset_root`（索引内相对路径的项目根目录）。读取顺序为基础原料、有效整日发布、索引按优先级登记的实际响应行。补采只替换相同证券、日期和结束时间的行。工具校验清单和所读原料的哈希，回包保留行来源和已登记的跨周期差异，存在相关已知异常时标为 `partial`。

```powershell
.\output\candidate\guanlan-data.exe historical-snapshot --action series --date 2026-11-06 --time 15:00 --window 250
```

`series` 以登记的 `date` 和上海行情时点为基准，读取此前最近的至多 250 个登记日期。它列出不兼容、缺文件和不同时点的排除原因，以及来源观测日历中的缺日。序列所有点分别使用同一组有效涨幅证券和同一组有效金额证券。分位按严格早于基准日的有效历史点计算中位秩，少于 5 个历史点时分位为 `null`，并给出实际样本数和原因。


### 日线

`guanlan-data daily-bars --code sh000300 --start-date 2026-11-16 --end-date 2026-11-25`
对应只读 MCP 工具 `daily_bars`。支持沪深京 A 股和带交易所前缀的指数。
不指定日期时返回最近已收盘的交易日线，默认 60 日，最多 260 日。优先读本机通达信和指数归档，
缺口用桌面同源在线日线补读。回包标明未复权、逐日来源、缺日以及成交量和成交额的空值。
五分钟线和冻结样本使用 `historical-bars`。


### 个股基本面与证据检索

- `stock-fundamentals --code CODE [--start-date YYYY-MM-DD] [--as-of YYYY-MM-DD]` 对应 `stock_fundamentals`。
- `stock-evidence-search --code CODE --query TERM [--start-date YYYY-MM-DD] [--end-date YYYY-MM-DD]` 对应 `stock_evidence_search`。读取命中的原文页用 `--document-id ID --page N`。
