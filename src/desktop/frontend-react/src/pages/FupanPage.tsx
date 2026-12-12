import {useEffect, useMemo, useState, type ReactNode} from 'react'
import {History, Trash} from 'lucide-react'
import Markdown, {defaultUrlTransform} from 'react-markdown'
import remarkGfm from 'remark-gfm'
import {ChatPane} from '../ai/ChatPane'
import {Composer} from '../ai/Composer'
import {EngineSwitch} from '../ai/EngineSwitch'
import {ensureSessionsLoaded} from '../ai/session'
import {SessionList} from '../ai/SessionList'
import {execute} from '../core/commands'
import {fupanState} from '../core/fupanState'
import {drillFromHref, parseReviewDoc, type DrillCommand} from '../core/reviewDoc'
import {useStore} from '../core/store'
import {showToast} from '../core/toast'
import {localDate} from '../lib/format'
import {TimelinePanel} from '../panels/timeline/TimelinePanel'
import {Segmented} from '../ui/Segmented'
import {SelectMenu} from '../ui/SelectMenu'

// 「复盘」一级页：主区默认 ACP 智能体通用会话（直接复用右侧 AI 助手会话组件整页版），
// 另保留已有每日报告与盘中实况轴的只读查看；原工作流画布与运行入口已撤下。

const VIEW_OPTIONS = [
  {value: 'session' as const, label: '通用会话'},
  {value: 'report' as const, label: '每日报告'},
]

function recentDays(today: string, n = 10): string[] {
  const out: string[] = []
  const d = new Date(`${today}T12:00:00`)
  while (out.length < n) {
    const wd = d.getDay()
    if (wd !== 0 && wd !== 6) out.push(localDate(d))
    d.setDate(d.getDate() - 1)
  }
  return out
}

async function run(id: string, params: Record<string, unknown> = {}) {
  const r = await execute(id, params, 'user')
  if (!r.ok) showToast(r.error, {tone: 'error'})
  return r
}

const drill = (d: DrillCommand) => void run(d.id, d.params)

const urlTransform = (url: string) => (/^(stock|board):/.test(url) ? url : defaultUrlTransform(url))

function DrillLink({href, children}: {href?: string; children?: ReactNode}) {
  const label = typeof children === 'string' ? children : Array.isArray(children) ? children.filter(c => typeof c === 'string').join('') : ''
  const cmd = drillFromHref(href, label)
  if (cmd) {
    return (
      <button type="button" className="md-name-link" onClick={() => drill(cmd)} title={`打开${cmd.id === 'stock.openContext' ? '个股' : '板块'}上下文浮窗`}>
        {children}
      </button>
    )
  }
  return <a href={href} target="_blank" rel="noreferrer">{children}</a>
}

export function ReportView({doc, error, day}: {doc: string | null; error: string | null; day: string}) {
  const view = useMemo(() => parseReviewDoc(doc ?? ''), [doc])
  if (!doc) {
    return (
      <div className="flex flex-col items-center gap-2 px-4 py-10 text-center text-[12.5px] text-muted" data-report-empty="1">
        <p>{day} 暂无已生成的复盘报告（只读查看）。</p>
        {error && <p className="max-w-[520px] break-all text-[11.5px] text-faint">说明：{error}</p>}
      </div>
    )
  }
  return (
    <article className="mx-auto flex w-full max-w-[860px] min-w-0 flex-col gap-3 px-4 py-4" data-report-readonly="1">
      <h1 className="text-[16px] font-semibold text-fg">{view.title || `${day} 复盘`}</h1>
      {view.intro && <div className="md text-[13px]"><Markdown remarkPlugins={[remarkGfm]} urlTransform={urlTransform} components={{a: DrillLink}}>{view.intro}</Markdown></div>}
      {view.sections.map(sec => (
        <section key={sec.index} className="group relative min-w-0 rounded-panel border border-line bg-panel px-4 py-3">
          {sec.nodeId && (
            <div className="mb-1 flex min-w-0 items-center gap-2">
              <span className="min-w-0 truncate text-[11px] text-faint num">记录段落 {sec.nodeId}</span>
            </div>
          )}
          <div className="md min-w-0 text-[13px] leading-relaxed text-fg">
            <Markdown remarkPlugins={[remarkGfm]} urlTransform={urlTransform} components={{a: DrillLink}}>{sec.markdown}</Markdown>
          </div>
          {sec.drills.length > 0 && (
            <div className="mt-2 flex min-w-0 flex-wrap gap-1.5">
              {sec.drills.map(d => (
                <button key={`${d.id}:${d.label}`} type="button" className="rounded-ctl border border-line bg-tile px-2 py-0.5 text-[11.5px] text-fg hover:bg-hover" onClick={() => drill(d)}>
                  {d.id === 'stock.openContext' ? '个股' : '板块'} · {d.label}
                </button>
              ))}
            </div>
          )}
        </section>
      ))}
    </article>
  )
}

export function FupanPage() {
  const s = useStore(fupanState, x => x)
  const today = localDate()
  const days = useMemo(() => recentDays(today), [today])
  const [narrow, setNarrow] = useState(false)
  const [sessionsOpen, setSessionsOpen] = useState(false)

  useEffect(() => { ensureSessionsLoaded() }, [])
  useEffect(() => {
    if (s.view === 'report' && !fupanState.get().day) {
      void execute('fupan.selectDay', {day: today}, 'user')
    }
  }, [s.view, today])

  return (
    <div className="@container flex size-full min-h-0 min-w-0 flex-col bg-bg" data-fupan-page={s.view}>
      <div className="flex min-h-11 min-w-0 shrink-0 flex-wrap items-center gap-2 border-b border-inner-line bg-panel px-3 py-1.5">
        <b className="shrink-0 text-[13px] font-semibold text-fg">复盘</b>
        <Segmented value={s.view} options={VIEW_OPTIONS} onChange={v => void run('fupan.setView', {view: v})} ariaLabel="复盘视图" />
        {s.view === 'session' ? (
          <>
            <EngineSwitch mode="acp" />
            <div className="ml-auto flex shrink-0 items-center gap-1">
              <button
                type="button"
                className="ib"
                aria-label="会话"
                aria-pressed={sessionsOpen}
                title={sessionsOpen ? '收起会话列表' : '会话（挑一段以前的对话）'}
                onClick={() => setSessionsOpen(v => !v)}
              >
                <History size={14} className={sessionsOpen ? 'text-accent' : undefined} />
              </button>
              {!sessionsOpen && (
                <button type="button" className="ib" aria-label="清空对话" title="清空对话（可撤销）" onClick={() => void run('ai.clearChat', {})}>
                  <Trash size={14} />
                </button>
              )}
            </div>
          </>
        ) : (
          <>
            <SelectMenu value={s.day || today} options={days.map(d => ({value: d, label: d}))} onChange={d => void run('fupan.selectDay', {day: d})} ariaLabel="交易日" prefix="交易日" />
            <div className="ml-auto flex shrink-0 items-center gap-1.5">
              <button type="button" className="btn @max-[640px]:hidden" onClick={() => setNarrow(v => !v)}>{narrow ? '显示实况' : '收起实况'}</button>
            </div>
          </>
        )}
      </div>

      {s.view === 'session' ? (
        <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-panel" data-fupan-session="1">
          {sessionsOpen && (
            <div className="flex h-[34%] max-h-[300px] min-h-[160px] min-w-0 flex-none flex-col border-b border-inner" data-sessions-slot>
              <SessionList onClose={() => setSessionsOpen(false)} />
            </div>
          )}
          <div className="mx-auto flex min-h-0 w-full max-w-[960px] min-w-0 flex-1 flex-col">
            <ChatPane />
            <Composer />
          </div>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1">
          {!narrow && (
            <aside className="flex w-[320px] min-w-0 shrink-0 flex-col border-r border-inner-line @max-[640px]:hidden">
              <TimelinePanel day={s.day || today} compact />
            </aside>
          )}
          <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
            <ReportView doc={s.doc} error={s.docError} day={s.day || today} />
          </div>
        </div>
      )}
    </div>
  )
}
