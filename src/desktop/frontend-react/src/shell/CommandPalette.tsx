import {useEffect, useMemo, useRef, useState} from 'react'
import {Command, Compass, Filter, Layers, Search, Star, TrendingUp} from 'lucide-react'
import {activeLayout, app} from '../core/appState'
import {backend} from '../core/backend'
import {bkDict} from '../core/boardCatalog'
import {execute, listCommands, type ToolDescription} from '../core/commands'
import {useStore} from '../core/store'
import {showToast} from '../core/toast'
import {overlay} from '../commands/ui'
import {superchartTarget} from '../superchart/target'
import {dynamicBoardsStore, openBoardInScreener, refreshDynamicBoards, useWatchlist} from '../commands/paletteData'
import {cn} from '../lib/cn'
import {ParamForm, hasParams} from './ParamForm'
import {
  pinyinInitials,
  searchKeyboardSpirit,
  toSpiritStock,
  type QuickCodeEntry,
  type SpiritBoardEntry,
  type SpiritDynamicBoardEntry,
  type SpiritGroupEntry,
  type SpiritResultItem,
  type SpiritStockEntry,
} from './keyboardSpiritModel'

// 观澜键盘精灵（同花顺/通达信式画布盲打 + 工作台命令面板融合）：
//   - 在看盘画布直接盲打代码/拼音首字母/快捷码，或按 `/` / `Ctrl+K` 呼出；
//   - `>` 前缀或 `Ctrl+Shift+P` 进入纯命令模式（与 AI 共用同一张命令表）；
//   - 证券：Enter 联动当前组看图，Shift+Enter 切超级图表，Alt+W 一键加自选不退出；
//   - 动态板块 / 固定分组 / 行业概念板块 / 快捷码（XG/ZT/SB/SC/KP）一站直达。

let cachedStocks: SpiritStockEntry[] | null = null
let stockLoadPromise: Promise<SpiritStockEntry[]> | null = null
let cachedBoards: SpiritBoardEntry[] | null = null
let boardLoadPromise: Promise<SpiritBoardEntry[]> | null = null

async function loadSpiritStocks(): Promise<SpiritStockEntry[]> {
  if (cachedStocks) return cachedStocks
  if (!stockLoadPromise) {
    stockLoadPromise = backend().GetStockList('')
      .then(rows => {
        const seen = new Set<string>()
        const out: SpiritStockEntry[] = []
        for (const r of rows ?? []) {
          const item = toSpiritStock(r)
          if (!item || seen.has(item.code)) continue
          seen.add(item.code)
          out.push(item)
        }
        if (out.length > 0) cachedStocks = out
        return out
      })
      .catch(() => [])
      .finally(() => { stockLoadPromise = null })
  }
  return stockLoadPromise
}

async function loadSpiritBoards(): Promise<SpiritBoardEntry[]> {
  if (cachedBoards) return cachedBoards
  if (!boardLoadPromise) {
    boardLoadPromise = bkDict()
      .then(dict => {
        const out: SpiritBoardEntry[] = []
        for (const [name, code] of Object.entries(dict ?? {})) {
          if (!code || !name) continue
          out.push({code, name, pinyin: pinyinInitials(name)})
        }
        if (out.length > 0) cachedBoards = out
        return out
      })
      .catch(() => [])
      .finally(() => { boardLoadPromise = null })
  }
  return boardLoadPromise
}

export function CommandPalette() {
  const state = useStore(overlay, s => s)
  if (!state.palette) return null
  return <SpiritOverlay initialQuery={state.paletteQuery} />
}

function SpiritOverlay({initialQuery}: {initialQuery: string}) {
  const [q, setQ] = useState(initialQuery)
  const [cursor, setCursor] = useState(0)
  const [pickedCmd, setPickedCmd] = useState<ToolDescription | null>(null)
  const [out, setOut] = useState<{ok: boolean; text: string} | null>(null)
  const [stocks, setStocks] = useState<SpiritStockEntry[]>(cachedStocks ?? [])
  const [boards, setBoards] = useState<SpiritBoardEntry[]>(cachedBoards ?? [])

  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const back = useRef<Element | null>(document.activeElement)

  const commands = useMemo(() => listCommands(), [])
  const watchFeed = useWatchlist()
  const dynState = useStore(dynamicBoardsStore, s => s)

  useEffect(() => {
    setQ(initialQuery)
    setCursor(0)
    const el = inputRef.current
    if (el) {
      el.focus()
      const end = initialQuery.length
      el.setSelectionRange(end, end)
    }
  }, [initialQuery])

  useEffect(() => {
    let alive = true
    void loadSpiritStocks().then(list => { if (alive && list.length) setStocks(list) })
    void loadSpiritBoards().then(list => { if (alive && list.length) setBoards(list) })
    if (!dynState.specs.length && !dynState.loading) {
      void refreshDynamicBoards(true)
    }
    return () => { alive = false }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  const dynamicBoards = useMemo<SpiritDynamicBoardEntry[]>(() => {
    const sumMap = new Map(dynState.summaries.map(s => [s.id, s]))
    return dynState.specs.map(spec => {
      const sum = sumMap.get(spec.id)
      return {
        id: spec.id,
        name: spec.name,
        matchedCount: sum?.matchedCount,
        avgChangePct: sum?.avgChangePct ?? null,
        pinyin: pinyinInitials(spec.name),
      }
    })
  }, [dynState.specs, dynState.summaries])

  const groups = useMemo<SpiritGroupEntry[]>(() => {
    const list = watchFeed.data?.groups ?? []
    const mem = watchFeed.data?.memberships ?? []
    return list.map(g => ({
      id: g.ID,
      name: g.name,
      count: mem.filter(m => m.groupId === g.ID).length,
      pinyin: pinyinInitials(g.name),
    }))
  }, [watchFeed.data])

  const commandItems = useMemo(
    () => commands.map(c => ({id: c.id, description: c.description, risk: c.risk, undoable: !!c.undoable})),
    [commands],
  )

  const items = useMemo(
    () => searchKeyboardSpirit(q, {stocks, dynamicBoards, groups, boards, commands: commandItems}, 36),
    [q, stocks, dynamicBoards, groups, boards, commandItems],
  )

  useEffect(() => {
    if (cursor >= items.length && items.length > 0) setCursor(0)
  }, [items.length, cursor])

  useEffect(() => {
    const el = listRef.current?.querySelector<HTMLElement>(`[data-spirit-idx="${cursor}"]`)
    el?.scrollIntoView({block: 'nearest'})
  }, [cursor])

  const close = () => {
    void execute('ui.openPalette', {open: false, query: ''})
    ;(back.current as HTMLElement | null)?.focus?.()
  }

  async function runCommand(cmd: ToolDescription, params: Record<string, unknown> = {}) {
    const r = await execute(cmd.id, params, 'user')
    if (!r.ok) { setOut({ok: false, text: r.error}); return }
    if (cmd.risk === 'read' && r.result !== undefined) {
      setOut({ok: true, text: JSON.stringify(r.result, null, 2).slice(0, 6000)})
    } else {
      close()
    }
  }

  async function quickFollowStock(st: SpiritStockEntry) {
    const r = await execute<{added: boolean; message: string}>('watchlist.add', {code: st.code}, 'user')
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    showToast(r.result.added ? `已将「${st.name}」加入自选` : `「${st.name}」已在自选中`)
  }

  function activateItem(item: SpiritResultItem | undefined, shiftKey = false) {
    if (!item) return
    setOut(null)

    if (item.kind === 'stock') {
      const st = item.payload as SpiritStockEntry
      // 同步看盘联动组 1，保证切回看盘画布时也是这只标的不跑偏
      void execute('link.setSymbol', {link: '1', code: st.code, name: st.name})
      if (shiftKey) {
        if (app.get().page !== 'board') void execute('nav.go', {page: 'board'})
        showToast(`已联动看盘画布：${st.name}（${st.code6}）`)
        close()
        return
      }
      // 默认直达超级图表页，焦点明确、一步看全图
      superchartTarget.set({code: st.code, name: st.name})
      void execute('nav.go', {page: 'review'})
      close()
      return
    }

    if (item.kind === 'dynamicBoard') {
      const db = item.payload as SpiritDynamicBoardEntry
      const spec = dynState.specs.find(s => s.id === db.id) ?? null
      openBoardInScreener(spec)
      void execute('nav.go', {page: 'screener'})
      close()
      return
    }

    if (item.kind === 'group') {
      const g = item.payload as SpiritGroupEntry
      const s = app.get()
      const lay = activeLayout(s)
      const wl = lay.items.map(it => s.panels[it.i]).find(p => p?.type === 'watchlist')
      if (wl) {
        void execute('panel.setParams', {panelId: wl.id, params: {...wl.params, groupId: g.id, dynamicBoardId: ''}})
      }
      void execute('nav.go', {page: 'board'})
      showToast(`已切至自选分组「${g.name}」`)
      close()
      return
    }

    if (item.kind === 'board') {
      const b = item.payload as SpiritBoardEntry
      void execute('link.setSector', {link: '1', bk: b.code, name: b.name})
      if (app.get().page !== 'board') void execute('nav.go', {page: 'board'})
      showToast(`已联动板块「${b.name}」`)
      close()
      return
    }

    if (item.kind === 'quick') {
      const qk = item.payload as QuickCodeEntry
      if (qk.action === 'screener') {
        if (qk.preset) {
          const spec = dynState.specs.find(s => s.id === qk.preset) ?? null
          openBoardInScreener(spec)
        }
        void execute('nav.go', {page: 'screener'})
      } else {
        void execute('nav.go', {page: qk.action})
      }
      close()
      return
    }

    if (item.kind === 'command') {
      const cmdEntry = item.payload as {id: string}
      const cmd = commands.find(c => c.id === cmdEntry.id)
      if (!cmd) return
      if (hasParams(cmd.parameters)) setPickedCmd(cmd)
      else void runCommand(cmd)
    }
  }

  function onKey(e: React.KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      if (pickedCmd) { setPickedCmd(null); setOut(null); inputRef.current?.focus() }
      else close()
      return
    }
    if (pickedCmd) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const d = e.key === 'ArrowDown' ? 1 : -1
      setCursor(c => (c + d + items.length) % Math.max(1, items.length))
      return
    }
    if (e.altKey && e.key.toLowerCase() === 'w') {
      const cur = items[cursor]
      if (cur?.kind === 'stock') {
        e.preventDefault()
        void quickFollowStock(cur.payload as SpiritStockEntry)
      }
      return
    }
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      activateItem(items[cursor], e.shiftKey)
    }
  }

  const commandMode = q.trim().startsWith('>')

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/25 pt-[11vh]"
      onPointerDown={e => { if (e.target === e.currentTarget) close() }}
      onKeyDown={onKey}
    >
      <div
        role="dialog"
        aria-label="键盘精灵与命令面板"
        className="anim-float flex max-h-[72vh] w-[580px] max-w-[94vw] flex-col overflow-hidden rounded-panel border border-field-line bg-float shadow-float"
      >
        <label className="flex h-11 flex-none items-center gap-2 border-b border-inner px-3.5">
          {commandMode ? <Command size={15} className="text-accent" /> : <Search size={15} className="text-faint" />}
          <input
            ref={inputRef}
            value={q}
            onChange={e => { setQ(e.target.value); setCursor(0); setPickedCmd(null); setOut(null) }}
            placeholder="输入代码 / 拼音首字母 / 名称 / 板块 / 快捷码（XG 选股），或 > 搜命令"
            className="min-w-0 flex-1 bg-transparent text-[13px] outline-none placeholder:text-faint"
          />
          {!commandMode && (
            <button
              type="button"
              onClick={() => { setQ('>'); setCursor(0); inputRef.current?.focus() }}
              className="chip h-5 px-1.5 text-[10.5px]"
              title="切换到命令模式"
            >
              &gt; 命令
            </button>
          )}
          <kbd className="kbd">Esc</kbd>
        </label>

        {pickedCmd ? (
          <ParamForm
            cmd={pickedCmd}
            onRun={p => runCommand(pickedCmd, p)}
            onBack={() => { setPickedCmd(null); setOut(null); inputRef.current?.focus() }}
          />
        ) : (
          <div ref={listRef} role="listbox" className="min-h-0 flex-1 overflow-auto p-1">
            {items.length === 0 && (
              <p className="px-3 py-6 text-center text-[12px] text-faint">
                没有匹配结果（试试 6 位代码、拼音首字母如 gzmt、XG 选股，或 &gt; 搜索工作台命令）
              </p>
            )}
            {items.map((item, i) => (
              <div
                key={item.key}
                data-spirit-idx={i}
                role="option"
                aria-selected={i === cursor}
                onPointerMove={() => setCursor(i)}
                onClick={e => activateItem(item, e.shiftKey)}
                className={cn(
                  'flex cursor-pointer items-center gap-2.5 rounded-ctl px-2.5 py-1.5 text-left transition-colors',
                  i === cursor && 'bg-hover',
                )}
              >
                <SpiritIcon kind={item.kind} />
                <span className="min-w-0 flex-1">
                  <span className="flex items-center gap-1.5">
                    <span className="truncate text-[12.5px] font-medium text-fg">{item.title}</span>
                    <span className="flex-none rounded bg-tile px-1 py-[1px] text-[10px] text-muted">{item.badge}</span>
                  </span>
                  {item.subtitle && (
                    <span className="num block truncate text-[11px] text-faint">{item.subtitle}</span>
                  )}
                </span>
                {item.kind === 'stock' && (
                  <button
                    type="button"
                    title="一键加入自选（Alt+W）"
                    onClick={e => {
                      e.stopPropagation()
                      void quickFollowStock(item.payload as SpiritStockEntry)
                    }}
                    className="chip h-5 flex-none px-1.5 text-[10.5px]"
                  >
                    +自选
                  </button>
                )}
                {item.rightText && item.kind !== 'stock' && (
                  <span className={cn(
                    'num flex-none text-[11px] whitespace-nowrap',
                    item.rightTone === 'up' ? 'text-up font-medium' : item.rightTone === 'down' ? 'text-down font-medium' : 'text-faint',
                  )}>
                    {item.rightText}
                  </span>
                )}
              </div>
            ))}
          </div>
        )}

        {out && (
          <pre className={cn('max-h-56 flex-none overflow-auto border-t border-inner px-3.5 py-2 text-[11px] leading-relaxed whitespace-pre-wrap', out.ok ? 'text-muted' : 'text-fg')}>
            {out.ok ? out.text : '未执行：' + out.text}
          </pre>
        )}

        <div className="flex flex-none flex-wrap items-center justify-between gap-2 border-t border-inner bg-panel/60 px-3 py-1.5 text-[10.5px] text-faint">
          <div className="flex items-center gap-2.5">
            <span><kbd className="kbd">Enter</kbd> 超级图表</span>
            <span><kbd className="kbd">Shift+Enter</kbd> 看盘联动</span>
            <span><kbd className="kbd">Alt+W</kbd> 加自选</span>
          </div>
          <span>画布直接盲打即可呼出 · <kbd className="kbd">&gt;</kbd> 命令模式</span>
        </div>
      </div>
    </div>
  )
}

function SpiritIcon({kind}: {kind: SpiritResultItem['kind']}) {
  const cls = 'flex-none text-faint'
  switch (kind) {
    case 'stock': return <TrendingUp size={14} className="flex-none text-accent" />
    case 'dynamicBoard': return <Filter size={14} className="flex-none text-accent" />
    case 'group': return <Star size={14} className={cls} />
    case 'board': return <Layers size={14} className={cls} />
    case 'quick': return <Compass size={14} className={cls} />
    default: return <Command size={14} className={cls} />
  }
}
