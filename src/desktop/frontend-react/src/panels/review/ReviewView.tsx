import {useEffect, useRef, useState, type ReactNode} from 'react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import {RefreshCw} from 'lucide-react'
import {app} from '../../core/appState'
import {execute} from '../../core/commands'
import {refreshFeed} from '../../core/feed'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {showToast} from '../../core/toast'
import {backend} from '../../core/backend'
import {parseReviewContext, type ReviewContext} from '../../core/reviewContext'
import {activeAiConfigId, loadAiConfigs} from '../../core/aiConnections'
import {PanelEmpty, PanelError, PanelFoot} from '../../canvas/PanelStates'
import {asOfText, marketDateParam} from '../../lib/format'
import {cn} from '../../lib/cn'
import {fixedStyle} from '../../lib/tableColsUi'
import {usePanelBox} from '../../core/tier'
import {ScrollArea} from '../../ui/ScrollArea'
import {
  appendChunk,
  canSave,
  deleteOk,
  draftFilename,
  draftText,
  emptyNote,
  eventMatches,
  durationText,
  triggerText,
  HISTORY_COLS,
  HISTORY_PLAN,
  isGenerating,
  KIND_LABEL,
  kindParam,
  mdFilename,
  mdText,
  displayStatus,
  type ReviewKind,
  type ReviewRecord,
} from './model'
import {listKey, recordKey, remove, reviewGenerator, subscribeReview, useList, useRecord} from './projection'

// 每日复盘 / 盘前策略（复盘版 DailyReview.vue / MorningStrategy.vue，迁移清单序 17）：
//   两个页签，各带日期选择与「生成/重新生成」；生成走 Go 后台任务，正文由 *Progress 事件逐段流进来，
//   *Generated 收尾后重取接口（界面与数据包读同一份）；正文按 Markdown 渲染；底部历史表
//   （点行打开那天、删除要二次确认）；「保存 Markdown」把接口正文逐字存成 .md。
// 失败日显示 errorMessage，没有该日记录写「该日未生成…」，都不拿空白成功态糊过去。
// 缩容（卡面第 4 条）：历史表先收耗时/摘要，日期与状态不折行；正文在 360–700 宽仍按 Markdown 排版。
// 2026-11-17：数据底稿不再以卡片铺在容器里（「去掉目前容器里的卡片」），依据只在生成时读取并随报告存档；
// 复盘后续形态按「先和侧栏保持一致」再设计。

const nf = (v: number | null) => (v == null ? '—' : v.toLocaleString('zh-CN'))

/** 回复里的链接交给系统浏览器，别让 WebView 被导航走把工作台顶掉（同 ChatPane 的口径，本组件自带一份）。 */
function MdLink({href, children}: {href?: string; children?: ReactNode}) {
  return (
    <a
      href={href}
      onClick={e => {
        e.preventDefault()
        if (!href) return
        const rt = window.runtime
        if (rt?.BrowserOpenURL) rt.BrowserOpenURL(href)
        else window.open(href, '_blank', 'noopener')
      }}
    >
      {children}
    </a>
  )
}

const TONE_CLASS: Record<string, string> = {
  muted: 'text-faint ring-line',
  accent: 'text-[var(--accent)] ring-line',
  green: 'text-[var(--green)] ring-line',
  red: 'text-[var(--red)] ring-line',
}

const REVIEW_UNAVAILABLE = '当前程序尚未接入复盘生成，请更新桌面程序。侧栏对话可独立使用。'

interface StreamState {
  kind: ReviewKind
  date: string
  text: string
  /** 点下生成的本机时刻：事件全丢时用它判断「等太久了」 */
  at: number
}

export function ReviewView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const kind = kindParam(params?.tab)
  const date = marketDateParam(params?.date)
  const [stream, setStream] = useState<StreamState | null>(null)
  const [confirm, setConfirm] = useState<ReviewRecord | null>(null)
  const [busy, setBusy] = useState(false)
  const submit = useRef(false)
  const selected = useRef('')
  selected.current = kind + ':' + date
  const fast = useRef(false)
  const rootRef = useRef<HTMLDivElement>(null)
  const {w: panelW} = usePanelBox(rootRef)
  // 历史表按列预算取可见列：日期 / 状态 / 操作常驻，摘要是主列，耗时在窄格先收
  const historyCols = HISTORY_COLS.filter(c => HISTORY_PLAN.visibleAt(panelW).has(c.key))

  const recFeed = useRecord(kind, date, () => fast.current)
  const listFeed = useList(kind)
  const rec = recFeed.data

  const live = stream && stream.kind === kind && stream.date === date ? stream : null
  const streamingText = live?.text ?? null
  const generate = reviewGenerator(kind)
  const interrupted = !generate && isGenerating(rec?.status)
  const generating = !!generate && (isGenerating(rec?.status) || streamingText != null)
  // 共享投影的轮询节奏读的是 ref：点生成后立刻转快档，不用等下一轮渲染重建订阅
  fast.current = generating

  /** 生成前取这一天的归档依据；取不到就把原因抛给 onGenerate 的提示，不在面板里铺占位卡。 */
  async function loadFacts(): Promise<ReviewContext> {
    const read = backend().ReadReviewContext
    if (!read) throw new Error('当前程序尚未接入按日复盘数据，请更新桌面程序。')
    const data = parseReviewContext(await read(kind, date), kind, date)
    if (!data) throw new Error('复盘数据与所选日期不一致')
    return data
  }
  useEffect(() => {
    void loadAiConfigs()
  }, [kind, date])

  function apply(patch: Record<string, unknown>) {
    void execute('panel.setParams', {panelId: panel.id, params: {...(params ?? {}), ...patch}})
  }

  function setTab(k: ReviewKind) {
    if (k === kind) return
    setStream(null)
    apply({tab: k})
  }

  function setDate(next: string) {
    if (!next || next === date) return
    setStream(null)
    apply({date: next})
  }

  // 生成事件：*Progress 逐段流进来，*Generated 收尾后重取接口（正文以接口为准）
  useEffect(() => {
    return subscribeReview(kind, ev => {
      if (!eventMatches(ev.date, date)) return
      fast.current = true
      setStream(prev => ({
        kind,
        date,
        at: prev && prev.kind === kind && prev.date === date ? prev.at : Date.now(),
        text: appendChunk(prev && prev.kind === kind && prev.date === date ? prev.text : '', ev.chunk),
      }))
    }, ev => {
      if (eventMatches(ev.date, date)) {
        setStream(null)
        refreshFeed(recordKey(kind, date))
      }
      refreshFeed(listKey(kind))
      if (ev.status === 'failed') {
        showToast(`${KIND_LABEL[kind]}生成失败：${ev.errorMessage || '未知错误'}`, {tone: 'error'})
      } else if (ev.status === 'success') {
        showToast(`${KIND_LABEL[kind]}已生成（${ev.date}）`)
      }
    })
  }, [kind, date])

  // 事件一个都没到、或提前掉了：取数轮询把状态翻回非生成中时就收掉流式区，
  // 让正文以接口结果为准（不把半截流式内容当最终报告）。
  useEffect(() => {
    if (!live) return
    if (!rec || isGenerating(rec.status)) return
    if (!live.text && Date.now() - live.at < 15000) return
    setStream(null)
  }, [live, rec?.status, rec?.generatedAt])

  // 每日复盘的生成入口已收口到「复盘」工作台（工作流出报告）；这里只保留旧报告只读查阅。
  // 盘前策略不属于复盘工作流，生成入口照旧。
  const toFupan = kind === 'daily'
  function onGenerateEntry() {
    if (!toFupan) { void onGenerate(); return }
    void execute('fupan.setView', {view: 'report'}, 'user').then(r => { if (!r.ok) showToast(r.error, {tone: 'error'}) })
  }
  const regenLabel = toFupan ? '到复盘工作台重跑' : '重新生成'

  async function onGenerate() {
    if (submit.current) return
    if (!generate) {showToast(REVIEW_UNAVAILABLE, {tone: 'error'}); return}
    submit.current = true
    setBusy(true)
    const key = kind + ':' + date
    try {
      await loadAiConfigs()
      const configId = activeAiConfigId()
      if (configId == null) throw new Error('请先在 AI 接入选择已保存的模型连接')
      const input = await loadFacts()
      if (selected.current !== key) return
      if (!input.asOf) throw new Error('该日期尚无可用归档，不会用最新行情替代生成。')
      setStream({kind, date, text: '', at: Date.now()})
      const msg = await generate(date, configId, input.digest)
      if (msg) showToast(msg)
      refreshFeed(recordKey(kind, date))
    } catch (e) {
      setStream(null)
      showToast(`生成没有发起：${e instanceof Error ? e.message : String(e)}`, {tone: 'error'})
    } finally {
      submit.current = false
      setBusy(false)
    }
  }

  async function onCancel() {
    try { await backend().CancelReview?.(kind, date) }
    catch (e) { showToast(`停止失败：${e instanceof Error ? e.message : String(e)}`, {tone: 'error'}) }
  }

  function saveMarkdown(text: string, name: string) {
    // 逐字导出（换行统一由 Go 侧给出；这里不做任何改写）
    const blob = new Blob([text], {type: 'text/markdown;charset=utf-8'})
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 0)
    showToast(`已保存 ${name}`)
  }

  function onSave() {
    const text = mdText(rec)
    if (!text) {
      showToast('没有可保存的正文', {tone: 'warn'})
      return
    }
    saveMarkdown(text, mdFilename(kind, rec?.date || date))
  }

  /** 从断点续写：导出中断前那半篇（去掉报告起点标记之前的过程叙述），拿去接着写。 */
  function onSaveDraft() {
    const text = draftText(rec)
    if (!text) {
      showToast('没有可导出的草稿', {tone: 'warn'})
      return
    }
    saveMarkdown(text, draftFilename(kind, rec?.date || date))
  }

  async function onDelete(r: ReviewRecord) {
    if (r.id == null) return
    try {
      const res = await remove(kind, r.id)
      if (deleteOk(res)) {
        showToast(`已删除 ${r.date} 的${KIND_LABEL[kind]}`)
        setConfirm(null)
        if (r.date === date) refreshFeed(recordKey(kind, date))
        refreshFeed(listKey(kind))
      } else {
        setConfirm(null)
        showToast(res || '删除失败：后端没有返回结果', {tone: 'error'})
      }
    } catch (e) {
      setConfirm(null)
      showToast(`删除失败：${e instanceof Error ? e.message : String(e)}`, {tone: 'error'})
    }
  }

  // 状态块：有记录就用 displayStatus（success+空正文判「生成失败（无内容）」）；
  // 没有记录时把「读取中 / 未取到 / 未生成」分开，不让「没读到」看起来像「没生成」。
  const ds = displayStatus(rec)
  const meta = interrupted
    ? {label: '生成已中断', tone: 'red' as const}
    : rec
      ? ds
    : recFeed.quality === 'loading'
      ? {label: '读取中', tone: 'muted' as const}
      : recFeed.quality === 'error'
        ? {label: '未取到', tone: 'red' as const}
        : {label: '未生成', tone: 'muted' as const}
  const shown = streamingText || rec?.content || ''
  const err = recFeed.quality === 'error' ? recFeed.error : null
  const list = listFeed.data
  const rows = list?.list ?? []

  const body = () => {
    // 成功但没有报告（历史库旧记录）：按失败显示，给原因与重新生成入口，不显示空白成功页。
    // 两种旧形状：正文为空；或正文只有那句报错（真实库 2026-11-05）。
    if (ds.emptySuccess || ds.errorDump) {
      return (
        <div className="rounded-ctl bg-[var(--red-bg)] px-2.5 py-2 text-[12px] leading-relaxed text-[var(--red)]">
          生成失败（无内容）：{ds.reason ?? '后端没有给出失败原因'}
          <div className="mt-1 text-[11px] text-muted">
            {ds.errorDump
              ? '该日没有生成出正文（历史记录状态是 success，正文里只有这段报错，不是报告）。可以点「重新生成」再跑一次。'
              : '该日没有生成出正文（历史记录状态是 success，但正文为空）。可以点「重新生成」再跑一次。'}
          </div>
          <button type="button" className="btn mt-2 h-7 px-2.5 text-[12px]" onClick={onGenerateEntry}>{regenLabel}</button>
        </div>
      )
    }
    if (rec?.status === 'failed') {
      // 生成中断但库里留了半成品：失败提示不替代内容，断点前生成的部分照常渲染。
      if (ds.interrupted) {
        const draft = draftText(rec)
        return (
          <div className="flex flex-col gap-2">
            <div className="rounded-ctl bg-[var(--red-bg)] px-2.5 py-2 text-[12px] leading-relaxed text-[var(--red)]">
              {ds.reason ?? '后端没有给出失败原因'}
              <div className="mt-1 text-[11px] text-muted">
                以下是中断前已经生成的部分（{rec.draftChars.toLocaleString('zh-CN')} 字，原样保留）。可以「从断点续写」导出这份草稿接着写，或「重新生成」整篇重跑。
              </div>
              <div className="mt-2 flex gap-1.5">
                <button type="button" className="btn h-7 px-2.5 text-[12px]" onClick={onSaveDraft} disabled={!draft} title="把中断前的半篇存成 .md，接着往下写">从断点续写</button>
                <button type="button" className="btn h-7 px-2.5 text-[12px]" onClick={onGenerateEntry}>{regenLabel}</button>
              </div>
            </div>
            {draft
              ? <Md body={draft} />
              : <div className="text-[12px] text-faint">草稿还在库里（{rec.draftChars} 字），重新打开这一天的记录后显示全文。</div>}
          </div>
        )
      }
      return (
        <div className="rounded-ctl bg-[var(--red-bg)] px-2.5 py-2 text-[12px] leading-relaxed text-[var(--red)]">
          生成失败：{ds.reason ?? '后端没有给出失败原因'}
          <div className="mt-1 text-[11px] text-muted">可改日期或稍后点「重新生成」；失败记录不会当成空报告。</div>
        </div>
      )
    }
    if (streamingText != null) {
      return (
        <>
          <div className="mb-2 flex items-center gap-1.5 text-[11.5px] text-muted" aria-live="polite">
            <span className="flex items-center gap-0.5" aria-hidden><i className="dot" /><i className="dot" /><i className="dot" /></span>
            AI 正在逐段生成，以下为实时内容…
          </div>
          {streamingText
            ? <Md body={streamingText} />
            : <div className="text-[12px] text-faint">已发起生成，等待第一段内容…</div>}
        </>
      )
    }
    if (recFeed.quality === 'loading' && !rec) return <PanelEmpty>正在读取{KIND_LABEL[kind]}…</PanelEmpty>
    if (!rec) {
      return (
        <PanelEmpty>
          <div>
            <div>{emptyNote(kind)}（{date}）</div>
            <button type="button" className="btn mt-2 h-7 px-2.5 text-[12px]" onClick={onGenerateEntry}>{toFupan ? '去复盘工作台生成' : `生成这一天的${KIND_LABEL[kind]}`}</button>
          </div>
        </PanelEmpty>
      )
    }
    if (interrupted) {
      return <div className="text-[12px] text-faint">{REVIEW_UNAVAILABLE}</div>
    }
    if (generating) {
      return <div className="text-[12px] text-faint">AI 正在生成{KIND_LABEL[kind]}，完成后自动显示（进度会逐段出现）…</div>
    }
    return <Md body={shown} />
  }

  return (
    <div ref={rootRef} className="@container relative flex min-h-0 flex-1 flex-col">
      {/* 顶部：页签 + 日期（不折行） */}
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 py-1.5">
        <div className="seg" role="tablist" aria-label="复盘页签">
          <button type="button" role="tab" aria-selected={kind === 'daily'} onClick={() => setTab('daily')} className="text-[11.5px] whitespace-nowrap">每日复盘</button>
          <button type="button" role="tab" aria-selected={kind === 'strategy'} onClick={() => setTab('strategy')} className="text-[11.5px] whitespace-nowrap">盘前策略</button>
        </div>
        <input
          type="date"
          value={date}
          max={marketDateParam(undefined)}
          onChange={e => setDate(e.target.value)}
          aria-label={`${KIND_LABEL[kind]}日期`}
          title="选择日期（默认今天）"
          className="field h-7 !px-1.5 text-[11.5px] whitespace-nowrap"
        />
        <span className={cn('rounded-full px-1.5 py-0.5 text-[11px] ring-1 whitespace-nowrap', TONE_CLASS[meta.tone])}>{meta.label}</span>
        <span className="flex-1" />
        {generating && backend().CancelReview && <button className="btn h-7 px-2.5 text-[12px]" onClick={() => void onCancel()}>停止生成</button>}
        <button
          type="button"
          className="btn h-7 px-2.5 text-[12px] whitespace-nowrap"
          disabled={!toFupan && (generating || busy)}
          onClick={onGenerateEntry}
          title={toFupan ? '每日复盘改由「复盘」工作台的工作流生成；这里的历史报告保留只读查阅' : '使用当前模型连接解释所选日期的数据；完成后保存，重新生成保留历史版本'}
        >
          {toFupan ? '去复盘工作台' : rec?.status === 'success' || rec?.status === 'failed' ? '重新生成' : '生成'}
        </button>
        <button
          type="button"
          className="btn h-7 px-2.5 text-[12px] whitespace-nowrap"
          disabled={!canSave(rec)}
          onClick={onSave}
          title="把接口返回的 Markdown 正文逐字存成 .md"
        >
          保存 Markdown
        </button>
      </div>

      {err && (
        <PanelError>
          {KIND_LABEL[kind]}未更新：{err}
          {rec && <span className="text-faint">（下面是上一份内容）</span>}
        </PanelError>
      )}

      {/* 正文：目前只放报告；数据底稿不在这里铺卡片（改版由后续设计决定） */}
      <ScrollArea className="min-h-0 flex-1 px-3 pb-2">
        <div className={cn('md text-[12.5px] leading-relaxed', rec?.status === 'failed' && !shown && 'pb-1')}>
          {body()}
        </div>
      </ScrollArea>

      {/* 历史 */}
      <div className="flex min-h-[74px] max-h-[42%] flex-none flex-col border-t border-inner">
        <div className="flex h-6 flex-none items-center justify-between px-2">
          <span className="text-[11px] text-faint">历史{KIND_LABEL[kind]}{list ? `（${nf(list.total)} 条）` : ''}</span>
          <button type="button" className="flex items-center gap-1 text-[11px] text-faint hover:text-fg" onClick={() => refreshFeed(listKey(kind))} title="重新取历史列表">
            <RefreshCw size={11} />刷新
          </button>
        </div>
        {listFeed.quality === 'error' && !listFeed.data
          ? <div className="px-2 pb-1 text-[11.5px] text-muted">{listFeed.error}</div>
          : rows.length === 0
            ? <div className="px-2 pb-1 text-[11.5px] text-faint">{listFeed.data ? '历史里还没有任何记录' : '正在读取历史…'}</div>
            : (
              <ScrollArea className="min-h-0 flex-1 pb-1">
                <table className="tbl w-full table-fixed">
                  <thead>
                    <tr>
                      {historyCols.map(c => <th key={c.key} style={fixedStyle(HISTORY_PLAN, c.key)} className={cn(c.cls, c.key === 'date' || c.key === 'status' ? 'text-left' : '')}>{c.label}</th>)}
                      <th style={fixedStyle(HISTORY_PLAN, 'ops')} className="text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map(r => {
                      // success 但正文里没有报告（历史库旧记录）：状态列警示色 + 原因写到摘要列，悬停也能看
                      const rs = displayStatus(r)
                      const reason = rs.noReport || rs.interrupted ? (rs.reason ?? '后端没有给出失败原因') : null
                      return (
                      <tr
                        key={`${r.kind}-${r.date}-${r.id ?? ''}`}
                        onClick={() => setDate(r.date)}
                        className={cn('cursor-default hover:bg-hover', r.date === date && 'bg-hover')}
                        title={`打开 ${r.date} 的${KIND_LABEL[kind]}${reason ? `；${reason}` : ''}`}
                      >
                        <td style={fixedStyle(HISTORY_PLAN, 'date')} className={cn(HISTORY_COLS[0].cls, 'text-left')}>{r.date || '—'}</td>
                        <td
                          style={fixedStyle(HISTORY_PLAN, 'status')}
                          className={cn(HISTORY_COLS[1].cls, 'text-left', rs.tone === 'red' ? 'text-[var(--red)]' : rs.tone === 'green' ? 'text-[var(--green)]' : 'text-muted')}
                          title={reason ?? undefined}
                        >{rs.label}</td>
                        <td
                          style={fixedStyle(HISTORY_PLAN, 'summary')}
                          className={cn(HISTORY_COLS[2].cls, 'truncate text-left', reason && 'text-[var(--red)]')}
                          title={reason ?? r.summary ?? undefined}
                        >{reason ?? r.summary ?? '—'}</td>
                        {historyCols.some(c => c.key === 'duration') && (
                          <td style={fixedStyle(HISTORY_PLAN, 'duration')} className={cn(HISTORY_COLS[3].cls, 'text-right')}>{durationText(r.durationMs)}</td>
                        )}
                        <td style={fixedStyle(HISTORY_PLAN, 'ops')} className="text-right">
                          <button
                            type="button"
                            className="text-[11px] text-faint hover:text-[var(--red)]"
                            onClick={e => { e.stopPropagation(); setConfirm(r) }}
                            title={`删除 ${r.date} 的记录（二次确认）`}
                          >删除</button>
                        </td>
                      </tr>
                      )
                    })}
                  </tbody>
                </table>
              </ScrollArea>
            )}
      </div>

      <PanelFoot
        left={rec ? `${triggerText(rec.triggerType)} · 耗时 ${durationText(rec.durationMs)}${rec.generatedAt ? ` · 生成于 ${rec.generatedAt.slice(0, 16).replace('T', ' ')}` : ''}` : (list ? `${nf(list.total)} 条历史` : '')}
        right={asOfText(recFeed.asOf, recFeed.fetchedAt)}
      />

      {/* 删除二次确认（面板内，盖住容器内容） */}
      {confirm && (
        <div className="absolute inset-0 z-40 flex items-center justify-center bg-black/30 p-4">
          <div role="alertdialog" aria-modal="true" className="w-full max-w-[300px] rounded-panel border border-line bg-panel p-3 shadow-float anim-pop">
            <p className="text-[12.5px] leading-relaxed">删除 {confirm.date} 的{KIND_LABEL[kind]}？删除后不能恢复。</p>
            <div className="mt-3 flex justify-end gap-1.5">
              <button type="button" autoFocus className="btn h-7 px-2.5 text-[12px]" onClick={() => setConfirm(null)}>取消</button>
              <button type="button" className="btn h-7 px-2.5 text-[12px] text-[var(--red)]" onClick={() => void onDelete(confirm)}>确定</button>
            </div>
          </div>
        </div>
      )}

      {/* 无障碍 + 验收脚本读取（不进视觉） */}
      <span className="sr-only" data-review-tab={kind}>{KIND_LABEL[kind]}</span>
      <span className="sr-only" data-review-date={date} />
      <span className="sr-only" data-review-status={rec?.status ?? 'missing'} />
      <span className="sr-only" data-review-stream={streamingText == null ? 'none' : String(streamingText.length)} />
      <span className="sr-only" data-review-rows={rows.length} />
      <span className="sr-only" data-review-draft-chars={rec?.draftChars ?? 0} />
    </div>
  )
}

/** Markdown 正文：项目已有 react-markdown + remark-gfm（与 AI 对话同一套），样式走 base.css 的 .md。 */
function Md({body}: {body: string}) {
  return <Markdown remarkPlugins={[remarkGfm]} components={{a: MdLink}}>{body}</Markdown>
}
