import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {normalizeAsOf} from '../../lib/contract'
import {normalizeCode, shortDate} from '../../lib/format'
import {
  LABEL_W, MATRIX_GRID_MIN_H, matrixMinWidth, SINGLE_GRID_MIN_H, SINGLE_MIN_W,
  type LadderData,
} from './model'
import {LADDER_DAYS, peekLadder} from './projection'
import {LadderView} from './LadderView'

const PROJECTION = `go-stock GetLadderHistory(days=${LADDER_DAYS})`

/** 交给模型的 data（卡面第 4 条）：键名与 Go capability.LadderHistory 对齐（snake_case）。
 *  days 只列真的取到的交易日；errors 的键就是缺的那天（YYYYMMDD）或 trade_dates——
 *  缺哪天就少哪天，不用 0 家冒充。 */
function ladderPacket(d: LadderData | null) {
  if (!d) return null
  return {
    units: {
      date: 'YYYYMMDD（交易日）',
      total: '家（当日涨停家数）',
      boards: '连板数（1 = 首板）',
      count: '家（该板级家数；首板只给家数、不列名）',
    },
    days: d.days.map(day => ({
      date: day.date,
      layer: day.layer,
      provider: day.provider,
      fetched_at: day.fetchedAt,
      total: day.total,
      steps: day.steps.map(s => ({
        boards: s.boards,
        count: s.count,
        names: s.names,
        codes: s.codes.map(normalizeCode),
      })),
    })),
    errors: {...d.errors},
    fetched_at: d.fetchedAt,
  }
}

export const ladderPanel = definePanel({
  type: 'ladder',
  title: '连板天梯',
  description: '近十日连板梯队 · 最新在左、最高板在上 · 点名字联动',
  keywords: 'lianban tianti lbtt 连板 天梯 涨停梯队',
  group: '板块与连板',
  // 全市场统计，不跟任何个股/板块（与榜单、涨停池同口径，R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(): Snapshot {
    const f = peekLadder(LADDER_DAYS)
    const d = f.data
    const errors: Record<string, string> = {}
    if (d) for (const [k, v] of Object.entries(d.errors)) errors[k] = v
    // 单日缺是 partial（数据照常新鲜，缺的那天已进 errors 的日期键），只有整份取不到才算「本次未更新」
    if (f.quality === 'error') errors.feed = f.error ?? '本次未更新'

    const notes: string[] = []
    if (!d) {
      notes.push(f.error ?? `还没有取到近 ${LADDER_DAYS} 日连板天梯`)
    } else {
      notes.push(
        `口径：近 ${d.days.length} 个交易日各一份涨停池，按连板数分档；1 板=首板只记家数、≥2 板列名称；` +
        '最新交易日在前（面板最新在左、最高板在上）',
      )
      if (d.missing.length) {
        notes.push(
          `缺 ${d.missing.length} 日（${d.missing.map(shortDate).join('、')}）：当日涨停池没取到，` +
          '列显示「缺」，errors 的键就是缺的那天，不是 0 家',
        )
      }
      if (d.tradeDatesError) notes.push(`交易日历未取到：${d.tradeDatesError}`)
      if (f.quality === 'error') notes.push(`本轮未更新，沿用上一份：${f.error ?? '取数失败'}`)
    }
    if (d?.note) notes.push(d.note)
    if (!d?.provider) notes.push('梯队来源不统一或未记录，见各日来源')
    if (!d?.layer) notes.push('包头 source 沿用协议默认值，各日实际类型见 days[].layer')
    notes.push('采集时点按日记录')

    return {
      type: 'ladder',
      source: d?.layer ?? 'live',
      projection: PROJECTION,
      params: {days: LADDER_DAYS},
      // 行情时点取最近一个真实交易日；缺日不拿来冒充「最新」
      asOf: normalizeAsOf(d?.days[0]?.date),
      fetchedAt: d?.fetchedAt ?? null,
      // 空：这几天一个交易日都没有、也没有缺日（缺日=未知，不是空）
      status: packetStatus(f.quality, !!d, !!d && d.days.length === 0 && !Object.keys(d.errors).length),
      errors,
      provider: d?.provider ?? null,
      // 包里没有 base 表里的数值字段（家数/连板数是计数，不是金额/量），不出假声明
      units: {},
      note: notes.join('；'),
      data: ladderPacket(d),
    }
  },
  commands: ['link.setSymbol', 'canvas.removePanel', 'ai.ref.add'],
  // 内容块清单（规范 v2.1 §7.2）：矩阵 / 单日竖排 / 页脚。
  // 矩阵最小宽 = 左栏 38 + 10 日 × 64 + 内距 12（与 model.ts 同一处算法，不在这里写死 690）；
  // 放不下先换单日竖排（148×74），再小退一行摘要；页脚高 28。
  blocks: [
    {
      id: 'grid',
      minW: matrixMinWidth(LADDER_DAYS, LABEL_W),
      minH: MATRIX_GRID_MIN_H,
      variants: [{id: 'single', minW: SINGLE_MIN_W, minH: SINGLE_GRID_MIN_H}],
      summary: {minW: 120, minH: 28},
    },
    {id: 'foot', minW: 180, minH: 28},
  ],
  // 自定：拖缩下限取「单日竖排 + 页脚」刚好放得下的量级；再小只显示一行摘要。
  minPxW: SINGLE_MIN_W,
  minPxH: SINGLE_GRID_MIN_H + 28,
  defaultW: 8,
  defaultH: 12,
  View: LadderView,
})
