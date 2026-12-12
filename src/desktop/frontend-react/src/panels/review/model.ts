import {parseReviewContext} from '../../core/reviewContext.ts'
// 每日复盘 / 盘前策略（WB-PORT-DAILY-REVIEW-FE，迁移清单序 17）的纯逻辑：
// 日期、状态映射、记录与历史页的归一、Markdown 导出的文件名与正文、耗时写法、窄格列规则。
// 不碰 DOM/React；日期与数值只用 lib 的唯一实现（R-WB-204），只用纯函数 lib/tableCols 算列预算，
// Node 可直接单测。

import {num} from '../../lib/contract.ts'
import {planColumns} from '../../lib/tableCols.ts'

export type ReviewKind = 'daily' | 'strategy'

export const KIND_LABEL: Record<ReviewKind, string> = {daily: '每日复盘', strategy: '盘前策略'}

/** 两个页签各自的日期字段（Go 的 DailyReview.reviewDate / MorningStrategy.strategyDate）。 */
export const DATE_FIELD: Record<ReviewKind, 'reviewDate' | 'strategyDate'> = {
  daily: 'reviewDate',
  strategy: 'strategyDate',
}

/** 页签参数：只认 'daily' / 'strategy'，其余回默认「每日复盘」。 */
export function kindParam(raw: unknown): ReviewKind {
  return raw === 'strategy' ? 'strategy' : 'daily'
}

// ---------------- 状态 ----------------

export interface StatusMeta {
  label: string
  /** 展示色：muted=灰、accent=进行中、green=成功、red=失败 */
  tone: 'muted' | 'accent' | 'green' | 'red'
}

/** Go 的状态是 pending/generating/success/failed。**不认识的状态原样报出来**，
 *  不当成功、也不当成失败——数据包与界面都按「未知」展示（不许把缺失写成成功）。 */
export function statusMeta(status: string | null | undefined): StatusMeta {
  switch (status) {
    case 'pending': return {label: '待生成', tone: 'muted'}
    case 'generating': return {label: '生成中', tone: 'accent'}
    case 'success': return {label: '已生成', tone: 'green'}
    case 'failed': return {label: '生成失败', tone: 'red'}
    default: return {label: status ? `未知状态（${status}）` : '未知状态', tone: 'muted'}
  }
}

/** 生成中（含排队）：这两个状态下按钮锁住、进度区常开。 */
export function isGenerating(status: string | null | undefined): boolean {
  return status === 'generating' || status === 'pending'
}

// ---------------- 记录归一 ----------------

export interface ReviewRecord {
  /** 数据库 id；没有记录时为 null */
  id: number | null
  kind: ReviewKind
  /** 报告日期 YYYY-MM-DD */
  date: string
  /** 原始状态串（pending/generating/success/failed，未知原样保留） */
  status: string
  /** 摘要：源里空串＝没有摘要，写 null（不拿 '' 冒充有一句话） */
  summary: string | null
  /** Markdown 正文：只有按日取才有，列表接口给的是空串（Go 列表不返回正文） */
  content: string | null
  /** 中断前累积的半成品：按日取才有全文，列表接口只给字数（R-WB-255） */
  draft: string | null
  /** 草稿字数：Go 按日/列表都算好下发（列表只给这个，不给全文） */
  draftChars: number
  /** 最后一次有内容的时刻（ISO 串，Go *time.Time）；判中断看它，不看开始时间 */
  lastProgressAt: string | null
  errorMessage: string | null
  /** 生成完成时刻（ISO 串，Go *time.Time）；没生成为 null */
  generatedAt: string | null
  /** 生成耗时（毫秒）；0＝Go 零值（没算过），按未知写 null */
  durationMs: number | null
  triggerType: string | null
  aiConfigId: number | null
  sysPromptId: number | null
  /** 这条记录带不带正文：按日取回的是完整记录（true）；列表接口 Go 不返回正文（false），
   *  列表行不能拿「没有正文」当「没有报告」判失败。 */
  contentKnown: boolean
  /** 现行正文的版本号：每次成功生成 +1，首版 1；迁移前的老记录 / 未成功生成为 0（按未知写 null）。 */
  version: number | null
  /** 生成这条判断所用素材的最后时点（C01：YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS）；认不出为 null。 */
  inputAsOf: string | null
  /** inputAsOf 认不出或只到日时的原因说明（C01 的 note 写法）；没有要说明的为 null。 */
  inputAsOfNote: string | null
  /** 冻结输入的 SHA-256 前 12 位：证明这条判断依据的是哪份素材。 */
  inputDigest: string | null
  inputContext?: string | null
  draftInputContext?: string | null
}

function str(v: unknown): string {
  return typeof v === 'string' ? v.trim() : typeof v === 'number' ? String(v) : ''
}

/** 正文不 trim：保存 Markdown 要逐字（只有 CRLF→LF 的换行规范化）。 */
function rawStr(v: unknown): string {
  return typeof v === 'string' ? v : typeof v === 'number' ? String(v) : ''
}

/** DailyReview / MorningStrategy 一行 → 视图一行。没有记录（Go 按日取回 null）→ null，
 *  与「有一条但内容是空的」分开：前者是「该日未生成」，后者是失败/空正文。 */
export function recordFrom(raw: unknown, kind: ReviewKind, contentKnown = true): ReviewRecord | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const date = str(r[DATE_FIELD[kind]]).slice(0, 10)
  const status = str(r.status)
  const id = num(r.id)
  // 既没有日期也没有 id：不是一条记录（接口出错时的零值形状），按「没有」处理
  if (!date && id == null) return null
  const content = rawStr(r.content).replace(/\r\n/g, '\n')
  const draft = rawStr(r.draft).replace(/\r\n/g, '\n')
  const duration = num(r.durationMs)
  const draftChars = num(r.draftChars)
  const version = num(r.version)
  return {
    id,
    kind,
    date,
    status,
    summary: str(r.summary) || null,
    content: content || null,
    draft: draft || null,
    // 列表接口只给字数、不给全文：没有字数时退回按全文算
    draftChars: draftChars != null && draftChars > 0 ? draftChars : [...draft].length,
    lastProgressAt: str(r.lastProgressAt) || null,
    errorMessage: str(r.errorMessage) || null,
    generatedAt: str(r.generatedAt) || null,
    // Go 的 durationMs 零值 0 表示「没算过」（没生成），不是真的 0 毫秒
    durationMs: duration != null && duration > 0 ? duration : null,
    triggerType: str(r.triggerType) || null,
    aiConfigId: num(r.aiConfigId),
    sysPromptId: num(r.sysPromptId),
    contentKnown,
    // Go 零值 0 表示「没有版本」（未成功生成 / 迁移前的老记录），不是第 0 版
    version: version != null && version > 0 ? version : null,
    inputAsOf: str(r.inputAsOf) || null,
    inputAsOfNote: str(r.inputAsOfNote) || null,
    inputDigest: str(r.inputDigest) || null,
    inputContext: rawStr(r.inputContext) || null,
    draftInputContext: rawStr(r.draftInputContext) || null,
  }
}

// ---------------- 记录包 ----------------

/** 交给模型的一条记录：键名与 Go models.DailyReview / MorningStrategy 同义；没有记录时整条 null，
 *  不拿空串冒充「生成过但是空的」。raw 的 status 原样保留（数据不改写），另给 display_status：
 *  success 但正文为空的老记录显示为「生成失败（无内容）」，模型看到的和屏幕上一致。 */
export function recordPacket(rec: ReviewRecord) {
  const ds = displayStatus(rec)
  return {
    status: rec.status,
    summary: rec.summary,
    content: rec.content,
    /** 中断前累积的半成品：成功生成后 Go 会清空；failed/generating 时如实带出，模型与界面读同一份 */
    draft: rec.draft,
    /** 草稿字数（Go 按 rune 算好下发；列表接口只给字数） */
    draft_chars: rec.draftChars,
    /** 最后一次有内容的时刻：判「生成中断」看它，不看开始时间 */
    last_progress_at: rec.lastProgressAt,
    error_message: rec.errorMessage,
    generated_at: rec.generatedAt,
    duration_ms: rec.durationMs,
    trigger_type: rec.triggerType,
    ai_config_id: rec.aiConfigId,
    sys_prompt_id: rec.sysPromptId,
    /** 这条记录是 AI 生成的研究判断：只描述来源，不是可信度门槛（不新增准入判断） */
    content_kind: 'ai_judgment' as const,
    /** 现行正文的版本号（每次成功生成 +1）；历史版本在 report_versions 里只读，默认读最新 */
    version: rec.version,
    /** 生成这条判断所用素材的最后时点；null＝认不出，原因见 input_note */
    input_as_of: rec.inputAsOf,
    input_note: rec.inputAsOfNote,
    /** 冻结输入的 SHA-256 前 12 位：证明这条判断依据的是哪份素材 */
    input_digest: rec.inputDigest,
    input_context: parseReviewContext(rec.inputContext, rec.kind, rec.date),
    draft_input_context: rec.draft ? parseReviewContext(rec.draftInputContext, rec.kind, rec.date) : null,
    /** success 且正文里没有报告（空，或只有错误话术）：按失败显示，不当成「已生成」 */
    content_missing: ds.emptySuccess || ds.errorDump,
    /** 正文只剩错误话术（真实库 2026-11-05 那条的样子） */
    content_is_error: ds.errorDump,
    display_status: ds.label,
    failure_reason: ds.reason,
  }
}

// ---------------- 历史页 ----------------

export interface ReviewPage {
  list: ReviewRecord[]
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 分页结果归一：null/坏形状 → null（取数失败），空 list → []（这一页真的没有记录）。 */
export function pageFrom(raw: unknown, kind: ReviewKind): ReviewPage | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const list = (Array.isArray(r.list) ? r.list : [])
    .map(x => recordFrom(x, kind, false))
    .filter((x): x is ReviewRecord => x != null)
  return {
    list: sortHistory(list),
    total: num(r.total) ?? list.length,
    page: num(r.page) ?? 1,
    pageSize: num(r.pageSize) ?? list.length,
    totalPages: num(r.totalPages) ?? 1,
  }
}

/** 历史表按报告日期倒序（与 Go 的 `review_date DESC` 同序；同一天只有一条）。 */
export function sortHistory(list: readonly ReviewRecord[]): ReviewRecord[] {
  return [...list].sort((a, b) => (a.date < b.date ? 1 : a.date > b.date ? -1 : 0))
}

/** 历史表的列（卡面第 4 条：宽 360–700 时先收耗时，标题与日期不折行）。
 *  日期与状态永远在：日期 92 + 状态 76 + 操作 52 = 220，再窄也放得下。
 *  状态列不锁不折行：「生成失败（无内容）」在 76px 里折成两行，不收字也不被截断。
 *  摘要列是主列：窄格上截断显示（title 里有全文），不再整列消失。 */
export interface HistoryCol {
  key: 'date' | 'status' | 'summary' | 'duration'
  label: string
  cls: string
}

export const HISTORY_COLS: readonly HistoryCol[] = [
  {key: 'date', label: '日期', cls: 'whitespace-nowrap'},
  {key: 'status', label: '状态', cls: 'whitespace-normal'},
  {key: 'summary', label: '摘要', cls: 'min-w-0'},
  {key: 'duration', label: '耗时', cls: 'whitespace-nowrap'},
]

/** 列预算：日期 / 状态 / 操作三列常驻，耗时在 300 出现（与旧手写断点一致），摘要吃剩余宽度。
 *  主列底线 16 是「摘要缩小到只剩省略号」的那一档，再窄就由表格横滑兜。 */
export const HISTORY_PLAN = planColumns([
  {key: 'date', width: 92, always: true},
  {key: 'status', width: 76, always: true},
  {key: 'summary', main: true},
  {key: 'duration', width: 64, keep: 1},
  {key: 'ops', width: 52, always: true},
], {mainMin: 16})

// ---------------- 文案与小工具 ----------------

/** 耗时写法（与复盘版一致）：没算过写「—」，不足 1 秒写毫秒，否则秒保留一位。 */
export function durationText(ms: number | null): string {
  if (ms == null) return '—'
  return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`
}

/** 触发方式：cron=定时、manual=手动；没有值写「—」。 */
export function triggerText(t: string | null): string {
  if (!t) return '—'
  if (t === 'cron') return '定时'
  if (t === 'manual') return '手动'
  return t
}

/** 保存 Markdown 的文件名：每日复盘_2026-11-06.md / 盘前策略_2026-11-06.md。 */
export function mdFilename(kind: ReviewKind, date: string): string {
  return `${KIND_LABEL[kind]}_${date}.md`
}

/** 中断草稿的文件名：从断点续写时导出这份，拿去接着写。 */
export function draftFilename(kind: ReviewKind, date: string): string {
  return `${KIND_LABEL[kind]}_${date}_中断草稿.md`
}

const REPORT_START = '<!--daily-report-->'

/** 草稿可读正文：去掉报告起点标记及其之前的过程叙述（与 Go 的 extractReportBody 同口径）。
 *  没有标记时从「## 一、」起；两样都没有就原样。空草稿 → null。 */
export function draftBody(draft: string | null | undefined): string | null {
  if (!draft) return null
  const text = draft.replace(/\r\n/g, '\n')
  const at = text.indexOf(REPORT_START)
  if (at >= 0) {
    const rest = text.slice(at + REPORT_START.length).trim()
    return rest || null
  }
  const sec = text.indexOf('## 一、')
  const body = (sec >= 0 ? text.slice(sec) : text).trim()
  return body || null
}

/** 这条记录有没有中断前留下的半成品（列表行只有字数，也算有）。 */
export function hasDraft(rec: ReviewRecord | null): boolean {
  return !!rec && (rec.draftChars > 0 || !!draftBody(rec.draft))
}

/** 中断草稿的可读正文：按日取回时用全文，只有字数时没有正文可渲染（null）。 */
export function draftText(rec: ReviewRecord | null): string | null {
  return rec ? draftBody(rec.draft) : null
}

/** 导出的正文**逐字**取接口 content（不做换行转换、不加标题）；没有正文、或正文只是错误话术时为 null。 */
export function mdText(rec: ReviewRecord | null): string | null {
  return rec && rec.content && !isErrorDump(rec) ? rec.content : null
}

/** 删除接口只回一句中文结果（Go DeleteDailyReview 没有错误通道）：只有「删除成功」算成功。 */
export function deleteOk(result: unknown): boolean {
  return str(result) === '删除成功'
}

/** 空日的说明：空表不是「没有上榜」，要写清楚这一天没生成。 */
export function emptyNote(kind: ReviewKind): string {
  return `该日未生成${KIND_LABEL[kind]}`
}

/** 进度事件按日期对齐：只看当前这一天的流（换个日期在生成时不会串）。 */
export function eventMatches(evDate: unknown, date: string): boolean {
  return str(evDate) === date
}

/** 流式正文追加：chunk 不是字符串按空串处理，不抛。 */
export function appendChunk(prev: string, chunk: unknown): string {
  return typeof chunk === 'string' ? prev + chunk : prev
}

/** 去掉开头的装饰符（emoji 符号区 / 空白 / 引号前的中英文冒号）；逐字符判，不依赖正则字面量。 */
function stripDecor(s: string): string {
  let t = s.trim()
  for (let guard = 0; guard < 8; guard++) {
    const ch = [...t][0]
    if (!ch) break
    const code = ch.codePointAt(0) ?? 0
    const decor = code === 0xFE0F
      || (code >= 0x2600 && code <= 0x27BF)
      || (code >= 0x2B00 && code <= 0x2BFF)
      || /\s/.test(ch)
      || ch === '：' || ch === ':'
    if (!decor) break
    t = t.slice(ch.length).trim()
  }
  return t
}

/** 失败原因的原文：errorMessage 优先，其次 summary；去掉开头的 ❌/✅/⚠️ 之类装饰，其余逐字保留。 */
export function failureReason(rec: ReviewRecord | null): string | null {
  if (!rec) return null
  const raw = (rec.errorMessage || rec.summary || '').trim()
  if (!raw) return null
  // 只去掉开头连续的 emoji/空白（与「❌ Agent 初始化失败」这类旧数据对齐），正文一个字都不动
  const stripped = stripDecor(raw)
  return stripped || raw
}

// ---------------- 「成功但不是报告」的显示判定（WB-DAILY-REVIEW-EMPTY-SUCCESS-FE） ----------------
// 库里旧代码留下的坏记录（只读核对 data/stock.db：id=5 / 2026-11-05）真实形状是：
//   status=success、error_message 为空、summary=「❌ React Agent 调用失败：…401…」，
//   content 也只有这句报错 + Go 的收尾（「-----」分隔线、「node path: [chat]」），没有一句报告正文。
// 坏记录有两种同一性质的样子：正文为空；正文只有错误话术。数据按冻结规则不改写，
// 只在显示层判成「生成失败（无内容）」——不许把「没有报告」当成功。
// 判定与 canSave 同源（可保存＝有报告正文），不另造第二套。

/** 正文去掉 Go 失败输出带的收尾（分隔线、node path）与空行后，是不是只剩摘要那一句。 */
function onlySummaryBody(content: string, summary: string | null): boolean {
  if (!summary) return false
  // 带 Markdown 标题的就是一份报告，不参与这句判断
  if (/(^|\n)#{1,6}\s/.test(content)) return false
  const lines = content.split('\n')
    .map(l => l.trim())
    .filter(l => l && !/^-{3,}$/.test(l) && !/^node path\s*:/i.test(l))
  if (lines.length !== 1) return false
  const a = stripDecor(lines[0])
  return !!a && a === stripDecor(summary)
}

/** 正文是否可保存：生成成功，且正文里有一份报告（不是空、也不是只有错误话术）。 */
export function canSave(rec: ReviewRecord | null): boolean {
  return !!rec && rec.status === 'success' && !!rec.content && !isErrorDump(rec)
}

/** 成功但正文为空。 */
export function isEmptySuccess(rec: ReviewRecord | null): boolean {
  return !!rec && rec.contentKnown && rec.status === 'success' && !rec.content
}

/** 成功但正文只剩错误话术（真实库里 2026-11-05 那条的样子）。 */
export function isErrorDump(rec: ReviewRecord | null): boolean {
  return !!rec && rec.contentKnown && rec.status === 'success' && !!rec.content && onlySummaryBody(rec.content, rec.summary)
}

/** 摘要一开头就是失败标记（❌ ⚠️ ⛔…）。列表接口不带正文，只能靠摘要这条线索认坏记录；
 *  正常报告的摘要取自正文第一句，不会以失败标记开头。 */
const FAIL_MARKS = new Set([0x274c, 0x2716, 0x2717, 0x2718, 0x26a0, 0x26d4, 0x2757, 0x1f6ab, 0x1f6a8])
function summaryFailed(summary: string | null): boolean {
  if (!summary) return false
  const ch = [...summary.trim()][0]
  if (!ch) return false
  return FAIL_MARKS.has(ch.codePointAt(0) ?? 0)
}

/** 成功但正文里没有报告：这是失败，不是「已生成」。
 *  带正文的记录按正文判（空 / 只有错误话术）；列表行没有正文，按摘要开头的失败标记判。 */
export function noReportSuccess(rec: ReviewRecord | null): boolean {
  if (!rec || rec.status !== 'success') return false
  return rec.contentKnown ? !canSave(rec) : summaryFailed(rec.summary)
}

export interface DisplayStatus extends StatusMeta {
  /** 失败原因（failed / 空成功 / 错误话术都有；都没有时为 null，由界面写「后端没有给出失败原因」） */
  reason: string | null
  /** success 但正文为空 */
  emptySuccess: boolean
  /** success 但正文只有错误话术 */
  errorDump: boolean
  /** success 但没有报告（空、只有错误话术，或列表行摘要就是失败标记） */
  noReport: boolean
  /** 生成中断且库里留了半成品：正文区显示断点前的内容，别被失败提示替代 */
  interrupted: boolean
}

/** 状态列的最终显示：success 但没有报告 判失败；其余状态维持原映射（未知原样报）。
 *  生成中断留下草稿的，状态写「生成中断」而不是笼统的「生成失败」。 */
export function displayStatus(rec: ReviewRecord | null): DisplayStatus {
  if (!rec) return {...statusMeta(null), reason: null, emptySuccess: false, errorDump: false, noReport: false, interrupted: false}
  if (noReportSuccess(rec)) {
    return {
      label: '生成失败（无内容）',
      tone: 'red',
      reason: failureReason(rec),
      emptySuccess: isEmptySuccess(rec),
      errorDump: isErrorDump(rec),
      noReport: true,
      interrupted: false,
    }
  }
  const interrupted = rec.status === 'failed' && hasDraft(rec)
  if (interrupted) {
    return {label: '生成中断', tone: 'red', reason: failureReason(rec), emptySuccess: false, errorDump: false, noReport: false, interrupted: true}
  }
  return {
    ...statusMeta(rec.status),
    reason: rec.status === 'failed' ? failureReason(rec) : null,
    emptySuccess: false,
    errorDump: false,
    noReport: false,
    interrupted: false,
  }
}

export const UNITS = {
  duration_ms: '毫秒',
  status: 'pending/generating/success/failed',
  date: 'YYYY-MM-DD',
} as const
