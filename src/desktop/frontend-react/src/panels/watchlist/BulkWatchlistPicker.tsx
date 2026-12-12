import {useEffect, useMemo, useRef, useState} from 'react'
import {createPortal} from 'react-dom'
import {FolderPlus, Layers, Plus, Search, X} from 'lucide-react'
import {execute, undo} from '../../core/commands'
import {showToast} from '../../core/toast'
import type {BatchWatchlistItemWire, BatchWatchlistResultWire, Group} from '../../core/backend'
import {useWatchlist} from './projection'
import {cn} from '../../lib/cn'

// 事务级批量加自选分组选择器（键盘友好）：
//   - 输入关键词即时模糊过滤已有分组，或直接回车新建分组并在同事务内把所选标的整批写入；
//   - 返回精确回执（新增 / 归组 / 已在组内跳过），toast 带一键「撤销」精确回滚。

export interface BulkWatchlistPickerProps {
  open: boolean
  items: BatchWatchlistItemWire[]
  title?: string
  defaultNewGroupName?: string
  onClose: () => void
  onDone?: (res: BatchWatchlistResultWire) => void
}

type Option =
  | {kind: 'all'; key: string; label: string; sub: string}
  | {kind: 'group'; key: string; group: Group}
  | {kind: 'create'; key: string; name: string}

export function BulkWatchlistPicker({
  open,
  items,
  title,
  defaultNewGroupName,
  onClose,
  onDone,
}: BulkWatchlistPickerProps) {
  const feed = useWatchlist()
  const groups = useMemo(
    () => [...(feed.data?.groups ?? [])].sort((a, b) => (a.sort ?? a.ID) - (b.sort ?? b.ID)),
    [feed.data],
  )
  const [q, setQ] = useState('')
  const [cursor, setCursor] = useState(0)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!open) return
    setQ(defaultNewGroupName ?? '')
    setCursor(0)
    setError(null)
    requestAnimationFrame(() => inputRef.current?.focus())
  }, [open, defaultNewGroupName])

  const options = useMemo<Option[]>(() => {
    const kw = q.trim().toLowerCase()
    const out: Option[] = []
    if (!kw || '全部自选'.includes(kw)) {
      out.push({kind: 'all', key: 'all', label: '仅加入全部自选', sub: '不指定固定分组'})
    }
    for (const g of groups) {
      if (!kw || g.name.toLowerCase().includes(kw)) {
        out.push({kind: 'group', key: `g:${g.ID}`, group: g})
      }
    }
    const raw = q.trim()
    if (raw && !groups.some(g => g.name.toLowerCase() === raw.toLowerCase())) {
      out.push({kind: 'create', key: `new:${raw}`, name: raw})
    }
    return out
  }, [groups, q])

  if (!open) return null

  async function submit(opt: Option | undefined) {
    if (!opt || busy) return
    if (items.length === 0) {
      setError('当前没有可加入的标的')
      return
    }
    setBusy(true)
    setError(null)
    const params = opt.kind === 'create'
      ? {items, createGroupName: opt.name}
      : opt.kind === 'group'
        ? {items, groupId: opt.group.ID}
        : {items, groupId: 0}
    const r = await execute<BatchWatchlistResultWire>('watchlist.batchAddItems', params, 'user')
    setBusy(false)
    if (!r.ok) {
      setError(r.error)
      return
    }
    const changed = r.result.newlyFollowed.length + r.result.addedToGroupOnly.length > 0 || !!r.result.createdGroup
    showToast(r.result.message, changed ? {action: {label: '撤销', run: () => { void undo(r.seq) }}} : undefined)
    onDone?.(r.result)
    onClose()
  }

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onClose()
      return
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const d = e.key === 'ArrowDown' ? 1 : -1
      setCursor(c => (c + d + options.length) % Math.max(1, options.length))
      return
    }
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void submit(options[cursor])
    }
  }

  return createPortal(
    <div
      className="fixed inset-0 z-(--z-modal) flex items-start justify-center bg-black/25 pt-[16vh]"
      onPointerDown={e => { if (e.target === e.currentTarget) onClose() }}
      onKeyDown={onKeyDown}
    >
      <div
        role="dialog"
        aria-label={title ?? '批量加入自选分组'}
        className="anim-float flex w-[400px] max-w-[92vw] flex-col overflow-hidden rounded-panel border border-field-line bg-float shadow-float"
      >
        <div className="flex items-center justify-between border-b border-inner px-3.5 py-2.5">
          <div className="min-w-0">
            <div className="text-[13px] font-medium text-fg">{title ?? '批量加入自选 / 分组'}</div>
            <div className="text-[11px] text-faint">共 {items.length} 只标的 · 事务写入 · 支持 Ctrl+Z 精确撤销</div>
          </div>
          <button type="button" className="ib size-6" onClick={onClose} aria-label="关闭">
            <X size={14} />
          </button>
        </div>

        <label className="flex h-10 items-center gap-2 border-b border-inner px-3">
          <Search size={14} className="text-faint" />
          <input
            ref={inputRef}
            value={q}
            onChange={e => { setQ(e.target.value); setCursor(0); setError(null) }}
            placeholder="搜索已有分组，或输入新分组名直接创建…"
            className="min-w-0 flex-1 bg-transparent text-[12.5px] outline-none placeholder:text-faint"
          />
          <kbd className="kbd">Enter</kbd>
        </label>

        <div role="listbox" className="max-h-[260px] overflow-auto p-1.5">
          {options.map((opt, idx) => (
            <button
              key={opt.key}
              type="button"
              role="option"
              aria-selected={idx === cursor}
              disabled={busy}
              onPointerMove={() => setCursor(idx)}
              onClick={() => void submit(opt)}
              className={cn(
                'flex w-full items-center gap-2.5 rounded-ctl px-2.5 py-2 text-left text-[12.5px] transition-colors',
                idx === cursor ? 'bg-hover text-fg' : 'text-muted',
              )}
            >
              {opt.kind === 'all' && <Layers size={14} className="flex-none text-faint" />}
              {opt.kind === 'group' && <Plus size={14} className="flex-none text-accent" />}
              {opt.kind === 'create' && <FolderPlus size={14} className="flex-none text-accent" />}
              <span className="min-w-0 flex-1 truncate font-medium">
                {opt.kind === 'all' && opt.label}
                {opt.kind === 'group' && opt.group.name}
                {opt.kind === 'create' && `新建固定分组「${opt.name}」并加入`}
              </span>
              {opt.kind === 'all' && <span className="text-[11px] text-faint">{opt.sub}</span>}
              {opt.kind === 'create' && <span className="rounded bg-row-on px-1.5 py-0.5 text-[10px] text-accent">新建</span>}
            </button>
          ))}
        </div>

        {error && (
          <div className="border-t border-inner px-3.5 py-2 text-[11.5px] text-warn" role="alert">
            {error}
          </div>
        )}
      </div>
    </div>,
    document.body,
  )
}
