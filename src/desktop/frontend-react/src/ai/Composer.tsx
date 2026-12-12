import {useEffect, useMemo, useRef, useState} from 'react'
import {ArrowUp, Plus} from 'lucide-react'
import {app} from '../core/appState'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {pointer} from '../core/uiState'
import {cn} from '../lib/cn'
import {RefChip} from './RefChip'
import {ComposerMenu} from './ComposerMenu'
import {RefPicker, filterRefs} from './RefPicker'
import {refCandidates, refLabel, type RefCandidate} from './refs'
import {stopChat} from './chatClient'
import {chipToPrompt, hasChip, readChip} from '../core/timelineDrag'
import {removeQueued, resumeSendQueue, sendQueue, sendQueuePaused, takeBackQueued, composerTake} from './sendQueue'
import {queueLineLabel} from './sendQueueModel'
import {meterAriaLabel, meterPercent, meterTooltip, meterVisible} from './contextMeter'
import {backend} from '../core/backend'

// 输入框：「＋」多选勾选；直接敲 @ 按后文实时筛选，回车把 @文字 换成引用标签。
// 不再单放一个「插入 @」按钮：和「＋」是同一个入口的两种写法，只留「＋」。
// 标签增删都走 ai.ref.add / ai.ref.remove，画布高亮与标签同步。

type Mode = null | 'plus' | 'refs' | 'at'

/** 余量环（R-WB-052）：16px、2px 描边，12 点起顺时针；没有数据时不画。
 *  只显示 Go 给的 used / limit，悬停出「上下文 5.2k / 12.0k (43%)」。 */
function ContextMeterRing({used, limit}: {used: number; limit: number}) {
  const pct = meterPercent(used, limit)
  const r = 7
  const c = 2 * Math.PI * r
  const dash = (pct / 100) * c
  return (
    <span
      role="img"
      tabIndex={0}
      aria-label={meterAriaLabel(used, limit)}
      className="group relative inline-grid size-4 flex-none place-items-center rounded-full"
    >
      <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" className="-rotate-90">
        <circle cx="8" cy="8" r={r} fill="none" stroke="var(--line-soft)" strokeWidth="2" />
        {pct > 0 && (
          <circle
            cx="8" cy="8" r={r} fill="none" stroke="var(--muted)" strokeWidth="2" strokeLinecap="round"
            strokeDasharray={`${dash} ${c - dash}`}
          />
        )}
      </svg>
      <span className="anim-rise pointer-events-none absolute right-0 bottom-full z-20 mb-1.5 hidden rounded-ctl border border-line bg-float px-2 py-1 text-[11px] whitespace-nowrap text-fg shadow-[var(--panel-shadow)] group-hover:block group-focus-visible:block">
        {meterTooltip(used, limit)}
      </span>
    </span>
  )
}

export function Composer({disabledReason}: {disabledReason?: string} = {}) {
  const refs = useStore(app, s => s.composerRefs)
  const state = useStore(app, s => s)
  const running = state.messages.some(m => m.status === 'streaming')
  // 生成中的浅队列（R-WB-260）：只摆在输入框上方，不是消息；生成中按 Enter 就排进来
  const queue = useStore(sendQueue, s => s)
  const queuePaused = useStore(sendQueuePaused, s => s)
  const take = useStore(composerTake, s => s)
  const [text, setText] = useState('')
  const [mode, setMode] = useState<Mode>(null)
  const [query, setQuery] = useState('')
  const [atFrom, setAtFrom] = useState(-1)
  const [cursor, setCursor] = useState(0)
  const [fresh, setFresh] = useState<string | null>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  const plusBtn = useRef<HTMLButtonElement>(null)
  const wrap = useRef<HTMLDivElement>(null)
  // 取回编辑 / 撤销把原话还回输入框：按 seq 变化消费一次，用户自己改过的文字不覆盖
  const lastTake = useRef(0)
  useEffect(() => {
    if (!take || take.seq === lastTake.current) return
    lastTake.current = take.seq
    setText(take.text)
    field.current?.focus()
  }, [take])

  const items = useMemo(() => filterRefs(refCandidates(state), query), [state, query])
  const cur = items[Math.min(cursor, items.length - 1)]

  // 光标所在的容器同时在画布上亮起
  useEffect(() => {
    const peek = (mode === 'refs' || mode === 'at') && cur?.onCanvas ? cur.key : null
    pointer.set(s => (s.peekPanel === peek ? s : {...s, peekPanel: peek}))
  }, [mode, cur])
  useEffect(() => () => pointer.set(s => ({...s, peekPanel: null})), [])

  useEffect(() => {
    if (!mode) return
    const down = (e: PointerEvent) => { if (!wrap.current?.contains(e.target as Node)) close(false) }
    document.addEventListener('pointerdown', down)
    return () => document.removeEventListener('pointerdown', down)
  })

  function open(m: 'plus' | 'refs' | 'at', q = '') { setMode(m); setQuery(q); setCursor(0) }
  function close(focusBack = true) {
    const was = mode
    setMode(null); setQuery(''); setAtFrom(-1)
    if (focusBack) (was === 'plus' || was === 'refs' ? plusBtn.current : field.current)?.focus()
  }

  async function addRef(key: string) {
    const r = await execute('ai.ref.add', {key})
    if (r.ok) setFresh(key)
  }

  function choose(c: RefCandidate | undefined) {
    if (!c) return
    if (mode === 'refs') {
      void (refs.includes(c.key) ? execute('ai.ref.remove', {key: c.key}) : addRef(c.key))
      return
    }
    const el = field.current
    const end = el?.selectionStart ?? text.length
    const next = text.slice(0, atFrom) + text.slice(end)
    setText(next)
    requestAnimationFrame(() => { el?.focus(); el?.setSelectionRange(atFrom, atFrom) })
    if (!refs.includes(c.key)) void addRef(c.key)
    close(false)
  }

  function detectAt(value: string, caret: number) {
    const m = /(^|\s)@([^\s@]{0,12})$/.exec(value.slice(0, caret))
    if (m) {
      setAtFrom(caret - m[2].length - 1)
      if (mode === 'at') { setQuery(m[2]); setCursor(0) } else open('at', m[2])
    } else if (mode === 'at') close(false)
  }

  function listKeys(e: React.KeyboardEvent): boolean {
    if (!mode) return false
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const d = e.key === 'ArrowDown' ? 1 : -1
      setCursor(c => (c + d + items.length) % Math.max(1, items.length))
      return true
    }
    if (e.key === 'Enter' || (e.key === 'Tab' && mode === 'at')) { e.preventDefault(); choose(cur); return true }
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); return true }
    return false
  }

  async function send() {
    if (disabledReason) return
    const t = text.trim()
    if (!t) return
    // 生成中按 Enter 不再被吞掉：ai.send 会把这一条排进浅队列（引用在入队时冻结），
    // 输入框清空可继续打字；当前轮进入终态后由队列按顺序发出。
    const r = await execute('ai.send', {text: t})
    if (r.ok) { setText(''); close(false); field.current?.focus() }
  }

  return (
    <div ref={wrap} className="relative flex-none">
      {mode === 'plus' && (
        <ComposerMenu
          onClose={() => close()}
          onReferences={() => open('refs')}
          onSkill={name => {
            const request = `请使用技能「${name}」。`
            setText(current => current.includes(request) ? current : `${request}\n${current}`)
            close(false)
            requestAnimationFrame(() => field.current?.focus())
          }}
        />
      )}
      {(mode === 'refs' || mode === 'at') && (
        <RefPicker
          mode={mode === 'refs' ? 'plus' : 'at'}
          onBack={mode === 'refs' ? () => open('plus') : undefined}
          items={items}
          cursor={Math.min(cursor, items.length - 1)}
          checked={refs}
          query={query}
          onQuery={q => { setQuery(q); setCursor(0) }}
          onHover={setCursor}
          onChoose={choose}
          onDone={() => close()}
          onKeyDown={e => { listKeys(e) }}
        />
      )}
      {/* 生成中的浅队列（R-WB-260）：生成中按 Enter 的几条排在这里，不是消息气泡。
          默认一行提示，展开可单条取回编辑/删除；上一轮失败时暂停并给「继续发送」。 */}
      {queue.length > 0 && (
        <details
          className="mx-2.5 mb-1.5 rounded-ctl border border-field-line bg-tile px-2 py-1 text-[11px] leading-snug text-muted"
          data-send-queue={queue.length}
          data-send-queue-state={queuePaused.paused ? 'paused' : 'waiting'}
        >
          <summary className="cursor-default select-none text-faint" title="排队时记录关注项，取回后可编辑">
            已排队 {queue.length} 条 · {queueLineLabel(queuePaused.paused)}
          </summary>
          <ol className="mt-1 flex flex-col gap-1">
            {queue.map((q, i) => (
              <li key={q.id} className="flex min-w-0 items-start gap-1.5" data-queued-id={q.id}>
                <span className="num flex-none text-faint">{i + 1}.</span>
                <span className="num flex-none text-faint">{q.at}</span>
                <span className="min-w-0 flex-1 truncate text-fg" title={q.text}>{q.text}</span>
                <button
                  type="button"
                  className="flex-none text-faint hover:text-fg"
                  aria-label="取回输入框编辑这一条"
                  title="取回输入框编辑"
                  onClick={() => { takeBackQueued(q.id); field.current?.focus() }}
                >
                  编辑
                </button>
                <button
                  type="button"
                  className="flex-none text-faint hover:text-[var(--red)]"
                  aria-label="删除这一条排队"
                  title="删除这一条排队"
                  onClick={() => { removeQueued(q.id) }}
                >
                  删除
                </button>
              </li>
            ))}
          </ol>
          {queuePaused.paused && (
            <div className="mt-1 flex items-center gap-1.5">
              <button type="button" className="btn h-[22px] px-2 text-[11px]" onClick={() => resumeSendQueue()}>继续发送</button>
              <span className="min-w-0 truncate text-faint" title={queuePaused.reason}>上一轮失败：{queuePaused.reason}</span>
            </div>
          )}
        </details>
      )}
      <div
        className="mx-2.5 mb-2.5 rounded-[14px] border border-field-line bg-panel p-2 transition-[border-color,box-shadow] focus-within:border-accent/50 focus-within:shadow-[0_0_0_3px_var(--peek-ring)]"
        data-context-drop="composer"
        onDragOver={e => { if (hasChip(e.dataTransfer)) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy' } }}
        onDrop={e => {
          // 实况轴拖来的上下文芯片：展开成引用块放进输入框，由用户补一句再发
          const chip = readChip(e.dataTransfer)
          if (!chip) return
          e.preventDefault()
          setText(t => (t.trim() ? `${t.trimEnd()}\n\n` : '') + chipToPrompt(chip) + '\n')
          field.current?.focus()
        }}
      >
        {refs.length > 0 && (
          <div className="flex flex-wrap gap-1 pb-1.5" aria-label="已选关注项">
            {refs.map(k => (
              <RefChip key={k} title={refLabel(k, state)} fresh={fresh === k} onRemove={() => { void execute('ai.ref.remove', {key: k}); field.current?.focus() }} />
            ))}
          </div>
        )}
        <textarea
          ref={field}
          rows={2}
          value={text}
          placeholder="问 AI，输入 @ 添加关注项"
          aria-label="给 AI 的消息"
          className="block max-h-[120px] min-h-10 w-full resize-none bg-transparent px-1 py-0.5 text-[12.5px] leading-relaxed outline-none placeholder:text-faint"
          onChange={e => { setText(e.target.value); detectAt(e.target.value, e.target.selectionStart) }}
          onKeyDown={e => {
            if (mode === 'at' && listKeys(e)) return
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void send() }
            if (e.key === 'Backspace' && !text && refs.length) void execute('ai.ref.remove', {key: refs[refs.length - 1]})
          }}
        />
        {/* 底栏（R-WB-200 缺陷 4）：窄侧栏下左边这组自己换行，右侧「上下文环 + 发送/停止」固定留在右下角 */}
        <div className="mt-1 flex flex-wrap items-center gap-x-1 gap-y-1">
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1 gap-y-1">
            <button
              ref={plusBtn}
              type="button"
              aria-label="添加上下文与能力"
              aria-haspopup="dialog"
              aria-expanded={mode === 'plus' || mode === 'refs'}
              onClick={() => (mode === 'plus' || mode === 'refs' ? close() : open('plus'))}
              className={cn('ib size-7 flex-none rounded-ctl border border-field-line', (mode === 'plus' || mode === 'refs') && 'bg-hover text-fg')}
            >
              <Plus size={15} className={cn('transition-transform duration-200', (mode === 'plus' || mode === 'refs') && 'rotate-45')} />
            </button>
            {state.contextMeter?.compressing && (
              <span className="flex flex-none items-center gap-1 text-[11px] whitespace-nowrap text-faint" role="status" aria-label="正在优化上下文" title="正在优化上下文">
                优化中<i className="dot" /><i className="dot" /><i className="dot" />
              </span>
            )}
          </div>
          <div className="ml-auto flex flex-none items-center gap-1">
            {state.contextMeter && meterVisible(state.contextMeter.used, state.contextMeter.limit) && (
              <ContextMeterRing used={state.contextMeter.used} limit={state.contextMeter.limit} />
            )}
            {running && backend().CancelChat ? (
              <button type="button" className="flex-none rounded-ctl border border-field-line px-2 py-1 text-[11px] whitespace-nowrap" onClick={() => void stopChat()}>停止</button>
            ) : <button type="button" aria-label="发送" title={disabledReason} disabled={!!disabledReason || !text.trim() || running} onClick={() => void send()} className="grid size-7 flex-none place-items-center rounded-ctl bg-btn text-btn-fg disabled:opacity-35">
              <ArrowUp size={14} />
            </button>}
          </div>
        </div>
      </div>
      <div className="-mt-1 flex justify-between px-3.5 pb-2 text-[10.5px] text-faint">
        {running
          ? <span><kbd className="kbd">Enter</kbd> 排队，这一轮结束后发 · <kbd className="kbd">Shift</kbd>+<kbd className="kbd">Enter</kbd> 换行</span>
          : <span><kbd className="kbd">Enter</kbd> 发送 · <kbd className="kbd">Shift</kbd>+<kbd className="kbd">Enter</kbd> 换行</span>}
      </div>
    </div>
  )
}
