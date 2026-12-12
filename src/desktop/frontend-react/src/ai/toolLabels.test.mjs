import assert from 'node:assert/strict'
import {TOOL_LABELS, toolDisplayLabel} from './toolLabels.ts'

// 运行：node --experimental-strip-types src/ai/toolLabels.test.mjs
// R-WB-190 环节 3：卡面点名的 20 个工具都要有中文名，没映射的原样返回，不编造。

// 卡面逐条抄下来的 20 个新增工具 → 中文名
const REQUIRED = {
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
  IsTradingDay: '交易日历核验',
  GetHolidayInfo: '节假日休市安排',
  GetStockMinuteData: '分时走势明细',
  GetTdxTickData: '逐笔成交数据',
  GetStockConceptInfo: '概念与题材归属',
  GetStockMarginTrading: '融资融券明细',
  GetStockFinancialInfo: '财务报表核心指标',
  SearchLongTermMemory: '历史记忆检索',
}

for (const [name, label] of Object.entries(REQUIRED)) {
  assert.equal(TOOL_LABELS[name], label, `${name} 的中文名与卡面一致`)
  assert.equal(toolDisplayLabel(name), label, `${name} 走 toolDisplayLabel 也拿到中文名`)
}
assert.equal(Object.keys(REQUIRED).length, 20, '卡面点名的是 20 个工具')

// 第一批 26 个映射原样保留（抽代表性的几个，全部数量在下面一起数）
for (const [name, label] of Object.entries({
  wb_market_overview: '大盘温度', wb_kline: '日K', wb_run_command: '执行命令',
  wb_run_commands: '批量执行命令',
  wb_web_fetch: '读取网页', dev_find_text: '找源码', dev_propose_tool: '工具提案',
})) {
  assert.equal(toolDisplayLabel(name), label, `${name} 旧映射不能丢`)
}
assert.ok(Object.keys(TOOL_LABELS).length >= 26 + 20, '旧 26 + 新 20 都在表里')

// 没映射：原样返回，不编中文、不改大小写
assert.equal(toolDisplayLabel('SomeNewTool'), 'SomeNewTool', '没映射就露真实名字')
assert.equal(toolDisplayLabel('is_trading_day'), 'is_trading_day', '大小写不同不算映射（Go 的工具名是精确的）')
assert.equal(toolDisplayLabel(''), '', '空名给空串')
assert.equal(toolDisplayLabel(null), '', 'null 给空串')
assert.equal(toolDisplayLabel('  wb_quotes  '), '实时行情', '首尾空白不影响查表')
assert.ok(!Object.values(TOOL_LABELS).some(v => !v.trim()), '没有空映射值')

// 第二批（WB-AI-TOOLLABEL-FE-20261110-01）：与 Go 侧模型可调工具清单逐项差集补出来的四条。
// 差集命令与输出在回执里（`reports/maintenance/jobs/WB-AI-TOOLLABEL-FE-20261110-01/receipt.md`）：
// 测试不读 Go 源码，否则改一条工具描述就要动前端测试。
const LATE = {
  wb_read_transcript: '读会话原文',
  wb_plot: '画图存文件',
  wb_table: '算表存文件',
  wb_convert: '转换文档',
}
for (const [name, label] of Object.entries(LATE)) {
  assert.equal(TOOL_LABELS[name], label, `${name} 的中文名与回执一致`)
  assert.equal(toolDisplayLabel(name), label, `${name} 走 toolDisplayLabel 也拿到中文名`)
}

// 结构化阶段标记（WB-AI-MARK-STEP-20261111-01）：新工具在「自取」行里要有中文名。
assert.equal(toolDisplayLabel('wb_mark_step'), '阶段标记', 'wb_mark_step 有中文名')

// 三端互通 P0-1 五类直读（WB-AI-DIRECT-READ-5GAPS-20261111-01）：与 Go 侧 chatToolLabel 同义。
for (const [name, label] of Object.entries({
  wb_news: '市场快讯', wb_fundflow: '资金流向', wb_fund: '基金数据',
  wb_anomaly: '盘口异动', wb_review_records: '复盘记录',
})) {
  assert.equal(TOOL_LABELS[name], label, `${name} 的中文名与 Go 侧一致`)
  assert.equal(toolDisplayLabel(name), label, `${name} 走 toolDisplayLabel 也拿到中文名`)
}

// 需求理解与证据计划（WB-AI-EVIDENCE-PLAN-T04-GO-20261111-01）：第 45 个侧栏工具有中文名。
assert.equal(TOOL_LABELS.wb_evidence_plan, '证据计划', 'wb_evidence_plan 的中文名与 Go 侧一致')
assert.equal(toolDisplayLabel('wb_evidence_plan'), '证据计划', 'wb_evidence_plan 走 toolDisplayLabel 也拿到中文名')

// 守门：映射表本身只收「精确工具名 → 非空中文名」这一种形状。
// 差集由回执里的命令守（Go 侧加工具时对一遍），这里守格式，防止手滑写进空值、带空格、
// 或用小写/别名冒充（ChartPane 按 Go 给的精确名字查表，大小写不同就查不到）。
for (const [name, label] of Object.entries(TOOL_LABELS)) {
  assert.match(name, /^[A-Za-z][A-Za-z0-9_]*$/, `键是工具名：${name}`)
  assert.equal(label, label.trim(), `${name} 的中文名不带首尾空白`)
  assert.ok(!/^[A-Za-z0-9_]+$/.test(label), `${name} 的中文名不能是英文原名：${label}`)
}
assert.equal(new Set(Object.keys(TOOL_LABELS)).size, Object.keys(TOOL_LABELS).length, '没有重复键')

assert.deepEqual(
  ['anomaly_process', 'market_state', 'historical_snapshot', 'pool_snapshot', 'data_coverage', 'board_rank', 'board_members', 'get_current_time'].map(toolDisplayLabel),
  ['封板与开板过程', '市场行情', '历史市场快照', '四池归档', '数据覆盖', '板块排行', '板块成分股', '查询当前时间'],
)

// 旧工具名仍用于历史消息显示；已退役 Go 登记表不再是前端的运行或测试依赖。
console.log('PASS toolLabels: 历史工具名称、格式与未映射名称回退全部通过')
