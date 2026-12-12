/** 工具名 → 中文显示名（R-WB-190 环节 3）：聊天气泡「自取 / 过程」里不露英文函数名。
 *
 *  映射只在 Go 那边注册的工具集内维护：这里是显示层，不决定工具是否存在。
 *  查不到就原样返回名字——宁可露出真实工具名，也不编一个像模像样的中文。
 */
const FETCH_LABELS: Record<string, string> = {
  anomaly_process: '封板与开板过程',
  market_state: '市场行情',
  historical_bars: '本地历史K线',
  historical_snapshot: '历史市场快照',
  pool_snapshot: '四池归档',
  data_coverage: '数据覆盖',
  board_rank: '板块排行',
  board_members: '板块成分股',
  lhb: '龙虎榜',
  stock_quote: '个股报价与画像',
  market_rank: '全市场排行',
  minute_sparks: '分时走势',
  get_current_time: '查询当前时间',
  read_tool_result: '读取已有取数结果',
  // 第一批（wb_* 数据与工作台工具）
  wb_market_overview: '大盘温度',
  wb_market_rank: '榜单',
  wb_pool_snapshot: '池子快照',
  wb_screen_pool: '池子筛选',
  wb_board_rank: '板块排行',
  wb_quotes: '实时行情',
  wb_watchlist: '自选',
  wb_kline: '日K',
  wb_search_stock: '搜股票',
  wb_breadth_history: '涨跌家数历史',
  wb_app_errors: '错误日志',
  wb_report_issue: '问题上报',
  wb_run_command: '执行命令',
  wb_run_commands: '批量执行命令',
  wb_web_search: '搜索网页',
  wb_web_fetch: '读取网页',
  wb_web_download: '下载附件',
  wb_files_list: '列出文件',
  wb_files_read: '读取文件',
  wb_files_search: '查找文件内容',
  wb_files_write: '写入文件',
  wb_run_python: '运行 Python',
  dev_find_text: '找源码',
  dev_read_file: '读源码',
  dev_glob: '找文件',
  dev_run_command: '跑命令',
  dev_source_status: '仓库状态',
  dev_propose_tool: '工具提案',
  // 二批 wb_* 数据与工作台工具
  wb_watch_metrics: '自选股扩展指标',
  wb_lhb_detail: '龙虎榜席位明细',
  wb_board_detail: '板块成分股明细',
  wb_trading_records: '交易日志记录',
  wb_notices: '上市公司公告',
  wb_research_reports: '券商个股研报',
  wb_plan_list: '复盘与交易计划列表',
  wb_plan_save: '保存复盘计划',
  wb_market_emotion: '市场情绪周期',
  wb_global_index_trend: '全球指数走势',
  wb_fetch_recent: '近期拉取缓存',
  wb_commands: '工作台命令清单',
  // 三端互通 P0-1 五类直读（WB-AI-DIRECT-READ-5GAPS-20261111-01）：不依赖画布的取数入口
  wb_news: '市场快讯',
  wb_fundflow: '资金流向',
  wb_fund: '基金数据',
  wb_anomaly: '盘口异动',
  wb_review_records: '复盘记录',
  // 需求理解与证据计划（WB-AI-EVIDENCE-PLAN-T04-GO-20261111-01）
  wb_evidence_plan: '证据计划',
  // 判断卡与次日对账（WB-STAGE4-JUDGMENT-CARD-SETTLE-20261111-01）：与 Go 侧 chatToolLabel 同义
  wb_propose_judgment: '判断卡',
  wb_judgment_review: '判断对照',
  // 工作区产物工具与读回（WB-AI-TOOLLABEL-FE-20261110-01）：注册表与 FETCH_LABELS 逐项差集补出来的四条
  wb_read_transcript: '读会话原文',
  wb_plot: '画图存文件',
  wb_table: '算表存文件',
  wb_convert: '转换文档',
  // 结构化阶段标记（WB-AI-MARK-STEP-20261111-01）
  wb_mark_step: '阶段标记',
  // 归档读回（与 Go 的 chatToolLabel 对齐守卫差出来的条目，WB-AI-DISPLAY-POLISH-FE-20261111-01）
  wb_read_archive: '读归档',
  // Eino ADK 原生工具与长期记忆
  IsTradingDay: '交易日历核验',
  GetHolidayInfo: '节假日休市安排',
  GetStockMinuteData: '分时走势明细',
  GetTdxTickData: '逐笔成交数据',
  GetStockConceptInfo: '概念与题材归属',
  GetStockMarginTrading: '融资融券明细',
  GetStockFinancialInfo: '财务报表核心指标',
  SearchLongTermMemory: '历史记忆检索',
  // ADK 内建的子代理 / 待办 / 工具检索：也在 workbenchTools() 登记面里，摘要行不能露英文裸名
  task: '委派子代理',
  task_create: '新建子任务',
  task_update: '更新子任务',
  task_get: '查看子任务',
  task_list: '列出子任务',
  write_todos: '写待办清单',
  ToolSearch: '工具检索',
}

/** 工具的中文显示名：没有映射就原样返回（不编造），空白名给空串。 */
export function toolDisplayLabel(name: string | null | undefined): string {
  const key = String(name ?? '').trim()
  if (!key) return ''
  return FETCH_LABELS[key] ?? key
}

/** 只读快照，单测用来核验「卡面列的每一个工具都有映射」。 */
export const TOOL_LABELS: Readonly<Record<string, string>> = FETCH_LABELS
