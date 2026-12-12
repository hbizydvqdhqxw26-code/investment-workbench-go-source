import {createStore} from '../core/store.ts'
import {normalizeCode} from '../lib/format.ts'

// 从任意面板双击证券统一打开个股上下文 / 跳到超级图表（R-WB-347）：
// 面板只在证券行或名称格写 data-superchart-code（6 位裸码或带前缀均可），
// 统一由本模块的 resolveStockDblClickTarget 提取并归一，避免每个面板各自维护双击与代码补前缀逻辑。

export interface SuperchartTarget {
  code: string
  name?: string
  kind?: string
  /** 选股器跳转时自动挂载的指标 ID 列表（支持 PRO_STUDY_CATALOG ID 与 custom:<id>）。 */
  studies?: string[]
  /** 选股器/历史研究跳转时高亮标注的信号触发交易日 YYYY-MM-DD。 */
  triggerDate?: string
}

export const superchartTarget = createStore<SuperchartTarget | null>(null)

export function takeSuperchartTarget(): SuperchartTarget | null {
  const target = superchartTarget.get()
  if (target) superchartTarget.set(null)
  return target
}

/** 从双击事件目标提取归一化后的证券代码与名称：
 *  - 表单输入、链接与 [data-no-stock-dblclick] 不触发；
 *  - 普通按钮不触发，但本身就是证券名称/芯片的按钮（位于 [data-superchart-code] 上或内）允许触发；
 *  - 自动兼容 6 位裸码（002579）与带交易所前缀代码（sz002579）。 */
export function resolveStockDblClickTarget(target: EventTarget | null): {code: string; name: string} | null {
  const node = target instanceof Element ? target : null
  if (!node) return null
  if (node.closest('input, textarea, select, a, [data-no-stock-dblclick]')) return null
  const btn = node.closest('button')
  if (btn && !btn.closest('[data-superchart-code]')) return null
  const el = node.closest('[data-superchart-code]') ?? node.closest('tr')?.querySelector('[data-superchart-code]')
  const raw = el?.getAttribute('data-superchart-code')?.trim() ?? ''
  if (!raw) return null
  const code = normalizeCode(raw).toLowerCase()
  if (!/^(sh|sz|bj)\d{6}$/.test(code)) return null
  return {
    code,
    name: el?.getAttribute('data-superchart-name')?.trim() || code,
  }
}
