import {backend} from './backend'
import {rescheduleFeeds} from './feed'
import {createStore} from './store'
import {localTradingPhase, parseForcedTrading, resolveTradingState, type TradingPhase, type TradingState} from '../lib/tradingWindow'

// 交易时段：一处查询、每分钟刷新一次。轮询据此在「盘中快、盘后慢」之间切换。
// 阶段与来源由 lib/tradingWindow.ts 解析：注入优先，其次后端绑定 App.TradingPhase / IsTradingTime，
// 都拿不到时用本地兜底。只影响快慢，不影响取数。
// 快慢档真的变了（开盘/收盘/注入切换）就按新节奏重排等待中的取数，不让刚排的旧节奏再跑一轮。

/** 测试注入（WB-037）：`?wb_trading=1/0` 打开页面即按它算；页面里改 `window.__wbTrading = true/false`
 *  随时切换，优先于 URL、后端与本地时钟。两者都不出现时返回 null，等于没有这段。
 *  注入时 source 记 'inject'，包里能看出「这是被注入的盘中/盘后」，不冒充真实时钟。 */
function injected(): boolean | null {
  if (typeof window !== 'undefined' && typeof window.__wbTrading === 'boolean') return window.__wbTrading
  if (typeof location === 'undefined') return null
  return parseForcedTrading(new URLSearchParams(location.search).get('wb_trading'))
}

declare global {
  interface Window { __wbTrading?: boolean }
}

export const trading = createStore<TradingState>({phase: localTradingPhase(), source: 'local'})

let started = false

function isActive(state: TradingState): boolean {
  return state.phase !== 'closed'
}

/** 写状态；快慢档变了就重排等待中的取数。source 变了但快慢没变只更新标签。 */
function apply(next: TradingState): void {
  const prev = trading.get()
  if (prev.phase === next.phase && prev.source === next.source) return
  trading.set(next)
  if (isActive(prev) !== isActive(next)) rescheduleFeeds()
}

export function refreshTrading(): void {
  const be = backend()
  void resolveTradingState({forced: injected(), backend: be}).then(apply)
}

export function startTradingClock(): void {
  if (started) return
  started = true
  refreshTrading()
  // 注入模式下每秒对一次，页面里改 __wbTrading 立刻生效；正常每分钟问一次后端就够
  setInterval(refreshTrading, injected() !== null ? 1000 : 60000)
}

/** 当前阶段：本地来源按读取时刻现算（分钟粒度，不留 60 秒边界滞后）；后端/注入用最近一次解析结果。
 *  轮询快慢与模型时点标签共用这一处，同一时刻两处不会各说各话。 */
export function observedPhase(): TradingPhase {
  const state = trading.get()
  return state.source === 'local' ? localTradingPhase() : state.phase
}

/** 盘中按 fast，盘后按 slow（默认 10 倍、至少 60 秒）——盘后价格几乎不动，不必每 3 秒打一次源。 */
export function pollMs(fast: number, slow = Math.max(fast * 10, 60000)): number {
  return observedPhase() !== 'closed' ? fast : slow
}
