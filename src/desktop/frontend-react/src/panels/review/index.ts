import {z} from 'zod'
import type {PanelInstance} from '../../core/appState'
import {defineCommand} from '../../core/commands'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {marketDateParam} from '../../lib/format'
import {displayStatus, KIND_LABEL, kindParam, noReportSuccess, recordPacket, UNITS, type ReviewKind} from './model'
import {loadRecord, peekList, peekRecord} from './projection'
import {ReviewView} from './ReviewView'

const PROJECTION =
  'ReadReviewContext · GenerateReview · CancelReview · GetDailyReviewByDate · GetDailyReviewList · DeleteDailyReview（盘前策略同套）· 事件 dailyReviewProgress/Generated · morningStrategyProgress/Generated'

/** 报告是本机生成并落库的，不经外部数据源；回包也没有来源字段（C05：说明为什么没有 provider） */
const NO_PROVIDER = '源未记来源：复盘/盘前策略是 AI 按保存的证据输入生成后存进本机报告库的记录，读的是本机表，包里没有外部来源'

export const reviewPanel = definePanel({
  type: 'review',
  title: '每日复盘 / 盘前策略',
  description: '每日复盘历史只读查阅（生成已迁到「复盘」工作台）与盘前策略：选日期生成、流式进度、Markdown 正文、历史查看与删除、保存 .md',
  keywords: 'fupan review strategy 每日复盘 盘前策略 复盘 策略 AI 报告',
  group: '研究与复盘',
  // 报告是全市场的结论，不跟组内标的（同榜单/快讯，R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const kind: ReviewKind = kindParam(panel?.params?.tab)
    const date = marketDateParam(panel?.params?.date)
    const rec = peekRecord(kind, date)
    const list = peekList(kind)
    const errors: Record<string, string> = {}
    if (rec.error) errors[`${KIND_LABEL[kind]} ${date}`] = rec.error
    if (list.error) errors['历史列表'] = list.error

    const fs = [rec, list]
    const qs = fs.map(f => f.quality)
    const hasData = rec.data != null || list.data != null
    // 空：该日确实没有报告（rec ok + 无记录），历史列表也真的没有记录（list ok + 0 条）
    const empty = rec.quality === 'ok' && rec.data == null
      && list.quality === 'ok' && list.data != null && list.data.list.length === 0
    const status = packetStatus(
      qs.every(q => q === 'ok') ? 'ok' : qs.every(q => q === 'error') ? 'error' : hasData ? 'partial' : 'loading',
      hasData,
      empty,
    )

    const notes: string[] = []
    for (const [k, v] of Object.entries(errors)) notes.push(`${k}未更新：${v}`)
    if (rec.quality === 'ok' && rec.data == null) notes.push(`该日未生成${KIND_LABEL[kind]}（${date}）`)
    if (rec.data?.status === 'failed') notes.push(`生成失败：${rec.data.errorMessage ?? '后端没有给出原因'}`)
    // 老记录 status=success 但正文里没有报告（空或只有错误话术）：数据不改写，只在包与界面上按失败说明
    if (noReportSuccess(rec.data)) {
      notes.push(`该日记录状态是 success 但没有报告正文，按「生成失败（无内容）」显示：${displayStatus(rec.data).reason ?? '后端没有给出失败原因'}`)
    }
    notes.push(NO_PROVIDER)

    const loaded = rec.quality !== 'loading' || list.quality !== 'loading'
    const fetchedAt = [rec.fetchedAt, list.fetchedAt].filter(Boolean).sort().pop() ?? null
    return {
      type: 'review',
      source: 'live',
      projection: PROJECTION,
      params: {tab: kind, date},
      // 报告日期就是这天的行情日期；没有报告时不给时点（不拿查询日期冒充）
      asOf: rec.data?.date || null,
      fetchedAt,
      status,
      errors,
      provider: null,
      // 包里没有 base 表里的数值字段（耗时是毫秒，不是金额/量），不出假声明
      units: {},
      note: notes.join('；'),
      data: loaded
        ? {
            kind,
            kind_label: KIND_LABEL[kind],
            date,
            units: UNITS,
            record: rec.data ? recordPacket(rec.data) : null,
            history: list.data
              ? list.data.list.map(r => ({date: r.date, status: r.status, summary: r.summary, duration_ms: r.durationMs, trigger_type: r.triggerType}))
              : null,
            history_total: list.data?.total ?? null,
          }
        : null,
    }
  },
  commands: ['review.daily', 'review.strategy'],
  // 内容块清单（规范 v2.1 §7.2）：页签与操作条 / 正文 / 历史表
  blocks: [
    {id: 'head', minW: 220, minH: 62},
    {id: 'body', minW: 200, minH: 120},
    {id: 'history', minW: 200, minH: 78},
  ],
  minPxW: 240,
  minPxH: 200,
  defaultW: 8,
  defaultH: 12,
  View: ReviewView,
})

/** 一条只读命令取某天的报告全文：与界面读同一条绑定（GetDailyReviewByDate / GetMorningStrategyByDate），
 *  界面与模型看到的是同一份。没生成过就 record=null + note，不编一份空报告。 */
function reportCommand(kind: ReviewKind, title: string) {
  defineCommand({
    id: kind === 'daily' ? 'review.daily' : 'review.strategy',
    title,
    params: z.object({
      date: z.string().optional().describe('YYYY-MM-DD；不给取今天'),
    }),
    risk: 'read',
    log: false,
    async run({date}) {
      const d = marketDateParam(date)
      const {data: rec} = await loadRecord(kind, d)
      return {
        date: d,
        status: rec?.status ?? null,
        summary: rec?.summary ?? null,
        content: rec?.content ?? null,
        errorMessage: rec?.errorMessage ?? null,
        generatedAt: rec?.generatedAt ?? null,
        durationMs: rec?.durationMs ?? null,
        units: UNITS,
        note: rec ? null : `该日未生成${KIND_LABEL[kind]}（${d}）`,
      }
    },
  })
}

reportCommand('daily', '取某日的每日复盘报告全文（状态、摘要、Markdown 正文、失败原因、生成时刻与耗时）')
reportCommand('strategy', '取某日的盘前策略全文（状态、摘要、Markdown 正文、失败原因、生成时刻与耗时）')
