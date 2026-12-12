import {z} from 'zod'
import {backend} from '../core/backend'
import {defineCommand} from '../core/commands'
import {getPanelDef} from '../core/panels'
import {SCREEN_PRESETS} from '../core/poolScreen.ts'
import {findPanel, updatePanel} from '../core/stage'
import {markRowsOf, setRowMarks} from '../core/uiState'
import {localStamp, normalizeCode} from '../lib/format'
import {loadPoolScreen} from '../panels/pool/screenState'
import {mergePanelParams} from './panelParams'

// 表格行标记（WB-CHART-ANNOTATION，FR-06）：独立于联动选中的**视图状态**，按代码匹配。
// - 不存档、不随布局走；同一张表下一次 markRows 整份替换，clearMarks 清空。
// - 行 key 不是代码的表（异动 = 日期+时间+代码+类型、龙虎榜 = 交易日+代码+原因）同样按代码匹配，
//   一只代码多行时全部标出。
// - 「未找到」的代码在命令结果里列出，不静默丢弃。
// - 容器经 findPanel 解析：展台里的表格同样是真组件（《AI展台》FR-03），写回走 updatePanel。

/** 这张表现在有哪些代码：读同一份快照（投影一处实现），只认 rows[].code；表结构不同就报「核对不了」。 */
function tableCodes(panelId: string): string[] | null {
  const panel = findPanel(panelId)
  const def = panel?.type ? getPanelDef(panel.type) : undefined
  if (!panel || !def) return null
  try {
    const snap = def.snapshot(panel)
    const data = snap?.data as {rows?: unknown} | null
    const rows = Array.isArray(data?.rows) ? (data!.rows as {code?: unknown}[]) : null
    if (!rows) return null
    return rows.map(r => normalizeCode(String(r?.code ?? ''))).filter(Boolean)
  } catch {
    return null
  }
}

defineCommand({
  id: 'table.markRows',
  title: '在表格容器里标出几只证券的行（独立于联动选中的醒目标记，表头旁显示注文；不在表里的代码会在结果里列为未找到）。行标记是视图状态，不存档',
  params: z.object({
    panelId: z.string().describe('表格容器的 id'),
    codes: z.array(z.string()).min(1).max(50).describe('要标出的代码，带前缀（如 sz301010）或不带（301010）都行，按契约 C02 归一'),
    note: z.string().max(120).optional().describe('注文，显示在表头旁'),
  }),
  risk: 'edit',
  describe({codes, note}) {
    return `标出 ${codes.length} 只证券` + (note ? `，注「${note}」` : '')
  },
  run({panelId, codes, note}) {
    const panel = findPanel(panelId)
    if (!panel) throw new Error(`没有容器 ${panelId}`)
    if (!panel.type) throw new Error(`容器 ${panelId} 是空白容器，还没有表格可标`)
    const normalized = [...new Set(codes.map(c => normalizeCode(c)).filter(Boolean))]
    if (!normalized.length) throw new Error(`codes 里没有可用的证券代码：${JSON.stringify(codes)}`)
    const prev = markRowsOf(panelId)
    setRowMarks(panelId, {codes: normalized, note, at: localStamp()})
    const present = tableCodes(panelId)
    const missing = present ? normalized.filter(c => !present.includes(c)) : []
    const found = present ? normalized.filter(c => present.includes(c)) : normalized
    return {panelId, codes: normalized, found, missing, checked: present != null, prev}
  },
  undo({panelId, prev}) {
    setRowMarks(panelId, prev)
  },
})

defineCommand({
  id: 'table.clearMarks',
  title: '清掉一个表格容器上的行标记（视图状态，可撤销）',
  params: z.object({panelId: z.string()}),
  risk: 'edit',
  describe({panelId}) {
    return `清掉容器 ${panelId} 的行标记`
  },
  changed(_p, {prev}: {prev: unknown}) {
    return !!prev
  },
  run({panelId}) {
    if (!findPanel(panelId)) throw new Error(`没有容器 ${panelId}`)
    const prev = markRowsOf(panelId)
    if (prev) setRowMarks(panelId, null)
    return {panelId, prev}
  },
  undo({panelId, prev}) {
    setRowMarks(panelId, prev)
  },
})

// 池子命名筛选（R-WB-205/206 FR-04）：命令与页面筛选栏、侧栏 wb_screen_pool 都调同一个 Go ScreenPool。
// 命令先把面板切到该预设，再返回同一次筛选的命中名单；人看到的顺序与模型拿到的逐行一致。
defineCommand({
  id: 'pool.screen',
  title: '把涨停池容器切到命名筛选预设（昨日涨停/昨日断板/最近多板…）；传空串清除筛选。与侧栏 wb_screen_pool 同一份实现',
  params: z.object({
    panelId: z.string().describe('涨停池容器的 id'),
    preset: z.string().max(20).describe('命名预设；空串 = 清除筛选'),
    note: z.string().max(120).optional().describe('附注：结果会显示在容器表头的标记行'),
  }),
  risk: 'edit',
  describe({preset}) {
    return preset ? `涨停池切到筛选「${preset}」` : '涨停池清除命名筛选'
  },
  changed(_params, result) {
    return result.prevScreen !== result.preset
  },
  async run({panelId, preset, note}) {
    const panel = findPanel(panelId)
    if (!panel) throw new Error(`没有容器 ${panelId}`)
    if (panel.type !== 'ztPool') throw new Error(`容器 ${panelId} 不是涨停池，不能套池子筛选`)
    const name = String(preset ?? '').trim()
    if (name && !SCREEN_PRESETS.presets.some(p => p.name === name)) {
      throw new Error(`没有这个预设：${name}；可选 ${SCREEN_PRESETS.presets.map(p => p.name).join(' / ')}`)
    }
    const prev = panel.params ?? {}
    const prevScreen = String(prev.screen ?? '').trim()
    updatePanel({...panel, params: mergePanelParams(prev, {screen: name})})
    let result: {status: string; total: number | null; filters: string; reason?: string; errors?: Record<string, string> | null; codes: string[]} = {
      status: 'ok', total: 0, filters: '', codes: [],
    }
    if (name) {
      const res = await loadPoolScreen(panelId, name, () => backend().ScreenPool({preset: name}), prevScreen === name)
      result = {
        status: res.status,
        total: res.status === 'unavailable' ? null : res.total,
        filters: res.filters,
        reason: res.reason,
        errors: res.errors,
        codes: res.rows.map(r => normalizeCode(String(r.code ?? ''))).filter(Boolean),
      }
    }
    if (note && result.status !== 'unavailable' && String(findPanel(panelId)?.params?.screen ?? '') === name) setRowMarks(panelId, {codes: result.codes, note, at: localStamp()})
    return {panelId, preset: name, prevScreen, ...result}
  },
  undo({panelId, prevScreen}) {
    const p = findPanel(panelId)
    if (!p) return
    updatePanel({...p, params: mergePanelParams(p.params ?? {}, {screen: prevScreen ?? ''})})
  },
})
