// 27 个正式注册面板 + 开发样板规范化覆盖台账（随各批次迁移同步更新，供样板台覆盖看板展示）。

export type PanelStageStatus = 'done' | 'p1' | 'p2'

export interface PanelAuditEntry {
  id: string
  name: string
  inWorkbench: boolean
  status: PanelStageStatus
  debts: readonly string[]
}

export const PANEL_AUDIT_LIST: readonly PanelAuditEntry[] = [
  {id: 'klineTemplate', name: '标准K线（开发样板）', inWorkbench: true, status: 'done', debts: []},
  {id: 'superchartShowroom', name: '超级图表（开发样板）', inWorkbench: true, status: 'done', debts: []},
  {id: 'minute', name: '分时走势', inWorkbench: true, status: 'done', debts: []},
  {id: 'pool', name: '涨停池', inWorkbench: true, status: 'p2', debts: ['AddToWatchMenu']},
  {id: 'constituents', name: '板块成分股', inWorkbench: true, status: 'p2', debts: ['AddToWatchMenu']},
  {id: 'futures', name: '期货日线', inWorkbench: true, status: 'done', debts: []},
  {id: 'board', name: '板块榜单', inWorkbench: true, status: 'done', debts: []},
  {id: 'ranking', name: '行情排行', inWorkbench: true, status: 'p2', debts: ['AddToWatchMenu']},
  {id: 'lhb', name: '龙虎榜', inWorkbench: true, status: 'p2', debts: ['AddToWatchMenu']},
  {id: 'markettemp', name: '大盘温度', inWorkbench: true, status: 'done', debts: []},
  {id: 'breadth', name: '涨跌分布', inWorkbench: true, status: 'done', debts: []},
  {id: 'sentiment', name: '短线情绪', inWorkbench: true, status: 'done', debts: []},
  {id: 'boardctx', name: '板块看板', inWorkbench: false, status: 'p2', debts: ['旧.seg', '原生details']},
  {id: 'fundflow', name: '资金流向', inWorkbench: true, status: 'done', debts: []},
  {id: 'flowbars', name: '资金方向', inWorkbench: true, status: 'done', debts: []},
  {id: 'anomaly', name: '异动监控', inWorkbench: true, status: 'done', debts: []},
  {id: 'ladder', name: '连板天梯', inWorkbench: true, status: 'done', debts: []},
  {id: 'screener', name: '选股器', inWorkbench: false, status: 'p2', debts: ['<select>×4']},
  {id: 'watchlist', name: '自选股', inWorkbench: false, status: 'p2', debts: ['<select>×2']},
  {id: 'dayk', name: '日K', inWorkbench: false, status: 'p2', debts: ['<select>']},
  {id: 'fund', name: '基金', inWorkbench: false, status: 'p2', debts: ['<select>×2', '旧.seg×3', 'AddToWatchMenu']},
  {id: 'news', name: '市场快讯', inWorkbench: false, status: 'p2', debts: ['旧.seg', 'PanelError']},
  {id: 'review', name: '每日复盘', inWorkbench: false, status: 'p2', debts: ['旧.seg', 'PanelError']},
  {id: 'orderbook', name: '盘口五档', inWorkbench: true, status: 'done', debts: []},
  {id: 'notice', name: '公告', inWorkbench: false, status: 'done', debts: []},
  {id: 'research', name: '研报', inWorkbench: false, status: 'done', debts: []},
  {id: 'trades', name: '交易记录', inWorkbench: false, status: 'done', debts: []},
]

export function auditSummary() {
  const total = PANEL_AUDIT_LIST.length
  const inWorkbench = PANEL_AUDIT_LIST.filter(p => p.inWorkbench).length
  const clean = PANEL_AUDIT_LIST.filter(p => p.status === 'done').length
  const p1 = PANEL_AUDIT_LIST.filter(p => p.status === 'p1').length
  const p2 = PANEL_AUDIT_LIST.filter(p => p.status === 'p2').length
  return {total, inWorkbench, clean, p1, p2}
}
