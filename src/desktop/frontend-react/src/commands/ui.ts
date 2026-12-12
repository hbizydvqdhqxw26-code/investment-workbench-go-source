import {z} from 'zod'
import {activeLayout} from '../core/appState'
import {defineCommand} from '../core/commands'
import {createStore} from '../core/store'
import {getPanelDef, toPacket, type Packet} from '../core/panels'
import {firstPacketPending, markSnapshotBatch, type SnapshotPanelInput} from '../core/snapshotBatch'
import {findPanel, stage} from '../core/stage'
import {getUiState} from '../core/uiState'

// 只读命令：模型「看屏幕」。以及命令面板的开关（浮层不进撤销）。

export const overlay = createStore<{palette: boolean; paletteQuery: string}>({palette: false, paletteQuery: ''})

defineCommand({
  id: 'ui.getState',
  title: '读取当前界面状态：页面、布局、每个容器显示什么及其快照、选中证券',
  params: z.object({}),
  risk: 'read',
  run: () => getUiState(),
})

/** 一格的包：空白容器与未注册类型不抛错，各给一份「为什么没有」的包——
 *  批量读回时不能因为其中一格是空白就把整批打断（契约 T06 第 4 条）。
 *  容器由 findPanel 解析：展台里的真组件也能按 id 读快照（《AI展台》FR-03）。 */
function packetOf(id: string): {type: string | null; packet: Packet} {
  const p = findPanel(id)
  if (!p) throw new Error(`没有容器 ${id}`)
  const def = getPanelDef(p.type)
  if (!def) {
    const packet: Packet = {
      layer: 'live',
      provider: null,
      projection: '',
      params: {},
      as_of: null,
      fetched_at: null,
      status: 'unavailable',
      errors: {},
      note: `组件类型「${p.type}」未注册，取不到投影`,
      units: {},
      data: null,
    }
    return {type: p.type, packet}
  }
  return {type: p.type, packet: toPacket(def.snapshot(p))}
}

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms))

defineCommand({
  id: 'panel.getSnapshot',
  title: '读取容器的同版快照（值 + 时点 + 质量）：给 panelId 读一格；给 panelIds 或 all:true 一次读全。'
    + '刚建好还没取到数的格标 status=unavailable、note=「取数中」，可给 waitMs（≤3000）等首包',
  params: z.object({
    panelId: z.string().optional().describe('读一格（返回该格自己的包，形状与以前一致）'),
    panelIds: z.array(z.string()).optional().describe('一次读多格的 id 清单（返回每格一项）'),
    all: z.boolean().optional().describe('读当前布局的全部容器'),
    waitMs: z.number().int().min(0).max(3000).optional().describe('最多等首包多少毫秒（上限 3000）；不影响已取到的格'),
  }),
  risk: 'read',
  async run({panelId, panelIds, all, waitMs}) {
    // 单格：形状与以前完全一致（老调用方与引用块都按裸包读）。waitMs 与批量同一套判据：
    // 「首包还没回来」才等，等到或等满都如实返回当前这一包，不假装等到（R-WB-244 三端盘点 F-02）。
    if (panelId && !panelIds?.length && !all) {
      const p = findPanel(panelId)
      // 不存在 ≠ 空白容器：没有这个 id 时如实说没有，别把未知读成真实空（技术维护规范：未知与真实空不可互换）
      if (!p) throw new Error(`没有容器 ${panelId}`)
      if (!p.type) throw new Error(`容器 ${panelId} 是空白容器（type 为空），还没有可取的投影；先用 panel.fill 给它填一个组件`)
      if (!getPanelDef(p.type)) throw new Error(`容器 ${panelId} 的组件类型「${p.type}」未注册，取不到投影`)
      const singleDeadline = Date.now() + (waitMs ?? 0)
      let single = packetOf(panelId).packet
      while (waitMs && firstPacketPending(single) && Date.now() < singleDeadline) {
        await sleep(Math.min(50, Math.max(1, singleDeadline - Date.now())))
        single = packetOf(panelId).packet
      }
      return single
    }
    // all:true 而这块布局还没有容器：这是「画面上什么都没有」，不是调用方少给了参数——
    // 回空批次，别让模型把「空白画布」读成「参数写错了」（R-WB-244 三端盘点 F-01）。
    // all:true = 屏幕上全部容器：当前布局的加上 AI 展台里的（展台是看得见的真组件，FR-03）
    const st = stage.get()
    const ids = panelIds?.length ? [...new Set(panelIds)]
      : all ? [...activeLayout().items.map(it => it.i), ...(st?.items.map(it => it.i) ?? [])] : []
    if (!ids.length) {
      if (all) return {count: 0, waitedMs: 0, pending: [], panels: []}
      throw new Error('要读哪些容器：给 panelId、panelIds，或 all:true')
    }
    const read = (): SnapshotPanelInput[] => ids.map(id => ({id, ...packetOf(id)}))
    const start = Date.now()
    const deadline = start + (waitMs ?? 0)
    let inputs = read()
    let view = markSnapshotBatch(inputs, {waitedMs: 0})
    // 等首包：隔 50ms 重读一次，直到没有待回的格或等满 waitMs（不假装等到、也不超过上限）
    let waited = 0
    while (waitMs && view.pending.length && Date.now() < deadline) {
      await sleep(Math.min(50, Math.max(1, deadline - Date.now())))
      waited = Math.min(waitMs, Date.now() - start)
      inputs = read()
      view = markSnapshotBatch(inputs, {waitedMs: waited})
    }
    return {count: view.panels.length, waitedMs: waited, pending: view.pending, panels: view.panels}
  },
})

defineCommand({
  id: 'ui.openPalette',
  title: '打开键盘精灵与命令面板（画布盲打 / Ctrl+K / /）',
  params: z.object({
    open: z.boolean().optional(),
    query: z.string().optional().describe('可选初始检索词（如画布盲打首字或 > 进入命令模式）'),
  }),
  risk: 'read',
  view: true,
  run({open, query}) {
    const cur = overlay.get()
    const nextOpen = open ?? !cur.palette
    overlay.set({palette: nextOpen, paletteQuery: nextOpen ? (query ?? '') : ''})
  },
})
