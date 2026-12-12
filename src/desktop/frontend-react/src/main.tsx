import {StrictMode} from 'react'
import {createRoot} from 'react-dom/client'
import {QueryClientProvider} from '@tanstack/react-query'
import './styles/base.css'
// 顺序要紧：先注册组件，再注册命令（canvas.addPanel 的类型枚举取自已注册组件）
import './panels'
import './commands'
import {execute, listCommands, opsLog, setConfirmer, undo} from './core/commands'
import {askConfirm} from './core/confirm'
import {getUiState} from './core/uiState'
import {backend} from './core/backend'
import {feedStats, refreshAllFeeds} from './core/feed'
import {queryClient} from './core/queryClient'
import {hydrate, startAutoSave} from './core/persist'
import {hydrateSettings, startAutoSaveSettings} from './core/settings'
import {startTradingClock} from './core/trading'
import {startStockNameTable} from './ai/stockNameTable'
import {collectFeedback, lastFeedback, startDiagCollector} from './core/diag'
import {startMcpUiBridge} from './core/mcpUiBridge'
import {App} from './App'

// 工作台开发与验收入口。
declare global {
  interface Window {
    workbench: {
      execute: typeof execute
      undo: typeof undo
      listCommands: typeof listCommands
      getUiState: typeof getUiState
      ops: () => ReturnType<typeof opsLog.get>
      backend: () => string
      /** 立刻重取所有在用投影（验收脚本用它逼出「刷新失败」那一路） */
      refreshFeeds: () => void
      /** 只读诊断：每个共享投影 key 的订阅者数量；放大前后都应是 1（WB-PORT-10 验收） */
      feedStats: typeof feedStats
    }
    /** 回放用（WB-038）：等价于 Go 的 wb:turn end —— 把这一轮没提交的 AI 编辑事务整份回到编辑前。
     *  返回与 execute('edit.endTurn') 相同的结果。 */
    __wbTurnEnd?: (turnId?: string) => ReturnType<typeof execute>
    /** 一键报问题（工具收拢 T7）：collect 打包一份记录（不写盘），submit 走命令（写盘+T3 字段），
     *  last 取最近一份。 */
    __wbReport?: {
      collect: (note?: {title?: string; detail?: string}) => ReturnType<typeof collectFeedback>
      submit: (note?: {title?: string; detail?: string}) => ReturnType<typeof execute>
      last: () => ReturnType<typeof lastFeedback>
    }
  }
}
window.workbench = {execute, undo, listCommands, getUiState, ops: () => opsLog.get(), backend: () => backend().kind, refreshFeeds: refreshAllFeeds, feedStats}
window.__wbTurnEnd = (turnId = '') => execute('edit.endTurn', {turnId}, 'user')
window.__wbReport = {
  collect: (note = {}) => collectFeedback(note),
  submit: (note = {}) => execute('ui.reportIssue', note, 'user'),
  last: () => lastFeedback(),
}
// 尽早开收：之后页面里的 console.error、未捕获异常与未处理拒绝都留在环形缓冲里，报问题一起带走
startDiagCollector()

// 用户操作的确认框统一用工作台弹窗。
setConfirmer((cmd, params) => askConfirm({
  id: cmd.id,
  title: cmd.title,
  params: JSON.stringify(params ?? {}, null, 2),
  reason: cmd.risk === 'confirm'
    ? `这条命令标为需确认${cmd.undo ? '；可撤销，但撤销不一定恢复原样（如原分组）' : '；不可撤销'}`
    : '这条命令不能撤销',
}))

// 先把上次的布局读回来，再开始监听改动（否则恢复动作本身会被当成一次编辑写回去）；
hydrate()
// 设置（主题/涨跌色/密度/刷新）自己的存档：与布局存档互不干扰，各存各的 key
hydrateSettings()
startAutoSave()
startAutoSaveSettings()
startTradingClock()

// 股票名称表（R-WB-210 追加条）：侧栏解析层判断「这段是不是真股票名」用。异步拉、失败静默；
// 拉不到也没旧表时，解析层退回正则，历史消息照旧渲染。
void startStockNameTable(() => backend().GetStockList(''))
startMcpUiBridge()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <App />
    </QueryClientProvider>
  </StrictMode>,
)
