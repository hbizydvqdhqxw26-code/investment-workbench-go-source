import {useEffect, useRef, useState, type FormEvent} from 'react'
import {X} from 'lucide-react'
import {backend, type Group} from '../../core/backend'
import {execute} from '../../core/commands'
import {showToast} from '../../core/toast'
import {superchartTarget} from '../../superchart/target'
import {cn} from '../../lib/cn'
import {normalizeCode, shortError} from '../../lib/format'
import {FloatingSurface} from '../../ui/FloatingSurface'

// 跨组件的「加自选」小菜单（复盘版 watchlist/actions.js askAddToWatch 的同一条路）：
// 只加自选 / 加入已有分组 / 顺手新建分组再加入。写入只走 commands 里既有的
// `watchlist.add` / `watchlist.createGroup`（可撤销、进操作记录），这里不另写一套写库逻辑。

export interface AddToWatchTarget {
  code: string
  name: string
  x: number
  y: number
  onOpenContext?: () => void
}

export function AddToWatchMenu({target, onClose}: {target: AddToWatchTarget; onClose: () => void}) {
  const [groups, setGroups] = useState<Group[] | null>(null)
  const [groupError, setGroupError] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [newName, setNewName] = useState('')
  const [creating, setCreating] = useState(false)
  const nameInput = useRef<HTMLInputElement>(null)
  const menuBox = useRef<HTMLDivElement>(null)
  const openerRef = useRef<HTMLElement | null>(null)

  function dismiss() {
    const opener = openerRef.current
    onClose()
    requestAnimationFrame(() => opener?.focus())
  }

  // 分组每次打开现取（复盘版同口径）；取不到时只提示一句，仍可「只加自选」
  useEffect(() => {
    openerRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    let dead = false
    backend()
      .GetGroupList()
      .then(g => {
        if (!Array.isArray(g)) throw new Error('未返回分组列表')
        if (!dead) setGroups(g.slice().sort((a, b) => (a.sort ?? a.ID) - (b.sort ?? b.ID)))
      })
      .catch(error => { if (!dead) setGroupError('分组列表未取到：' + shortError(error, 120)) })
    return () => { dead = true }
  }, [])

  useEffect(() => {
    let raf = 0
    let frames = 0
    const focusWhenVisible = () => {
      const first = menuBox.current?.querySelector<HTMLButtonElement>('[role="menuitem"]')
      if (!first) {
        if (++frames < 30) raf = requestAnimationFrame(focusWhenVisible)
        return
      }
      if (window.getComputedStyle(first).visibility === 'visible') {
        first.focus()
        return
      }
      if (++frames < 30) raf = requestAnimationFrame(focusWhenVisible)
    }
    raf = requestAnimationFrame(focusWhenVisible)
    return () => cancelAnimationFrame(raf)
  }, [])

  useEffect(() => {
    if (creating) nameInput.current?.focus()
  }, [creating])

  const normCode = normalizeCode(target.code) || target.code.trim()

  async function addTo(groupId?: number, groupName?: string) {
    if (busy) return
    setBusy(true)
    const r = await execute('watchlist.add', groupId ? {code: normCode, groupId} : {code: normCode})
    setBusy(false)
    if (!r.ok) { setError(r.error); showToast(r.error, {tone: 'error'}); return }
    showToast(groupName ? `已把 ${target.name} 加入「${groupName}」` : `已把 ${target.name} 加入自选`)
    onClose()
  }

  async function createAndAdd(e?: FormEvent) {
    e?.preventDefault()
    const name = newName.trim()
    if (!name || busy) return
    setBusy(true)
    const r = await execute<{name: string; id?: number; warning?: string}>('watchlist.createGroup', {name})
    if (!r.ok) { setBusy(false); setError(r.error); return }
    const id = r.result.id
    if (!id) { setBusy(false); setError(r.result.warning ?? '分组已建，刷新自选分组后可选择它'); return }
    setBusy(false)
    await addTo(id, name)
  }

  return (
    <FloatingSurface
      open
      onClose={onClose}
      anchorPoint={{x: target.x, y: target.y}}
      offsetPx={2}
      surfaceRef={menuBox}
      returnFocusRef={openerRef}
      role="menu"
      ariaLabel={`${target.name} 加入自选`}
      onKeyDown={e => {
        if (creating || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return
        const items = Array.from(menuBox.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [])
        if (!items.length) return
        e.preventDefault()
        const cur = items.findIndex(el => el === document.activeElement)
        const next = e.key === 'ArrowDown'
          ? (cur + 1 + items.length) % items.length
          : (cur - 1 + items.length) % items.length
        items[next]?.focus()
      }}
      className="w-[200px] overflow-y-auto rounded-ctl border border-line bg-float p-1 text-[12px] shadow-float anim-float"
    >
      <div className="flex items-center justify-between px-2 pb-1 pt-0.5">
        <span className="min-w-0 truncate text-[11px] text-faint">{target.name}</span>
        <button type="button" className="ib h-6 w-6 flex-none" aria-label="关闭加自选菜单" onClick={dismiss}>
          <X size={12} />
        </button>
      </div>
      <MenuItem onClick={() => {
        onClose()
        superchartTarget.set({code: normCode, name: target.name})
        void execute('nav.go', {page: 'review'})
      }}>在超级图表中打开</MenuItem>
      <MenuItem onClick={() => {
        onClose()
        if (target.onOpenContext) target.onOpenContext()
        else void execute('stock.openContext', {code: normCode, name: target.name}).then(r => {
          if (!r.ok) showToast(r.error, {tone: 'error'})
        })
      }}>打开个股上下文</MenuItem>
      <div className="my-1 h-px bg-inner" />
      <MenuItem onClick={() => void addTo()}>只加入自选</MenuItem>
      <div className="my-1 h-px bg-inner" />
      <div className="px-2 pb-0.5 pt-0.5 text-[10.5px] text-faint">加入分组</div>
      {groups == null && !groupError && <div className="px-2 py-1 text-[11px] text-faint">正在取分组…</div>}
      {groupError && <div className="px-2 py-1 text-[11px] text-warn">{groupError}</div>}
      {groups?.length === 0 && <div className="px-2 py-1 text-[11px] text-faint">还没有分组</div>}
      {groups?.map(g => (
        <MenuItem key={g.ID} onClick={() => void addTo(g.ID, g.name)}>
          <span className="min-w-0 flex-1 truncate">{g.name}</span>
        </MenuItem>
      ))}
      <div className="my-1 h-px bg-inner" />
      {creating ? (
        <form onSubmit={createAndAdd} className="flex items-center gap-1 px-1 pb-0.5">
          <input
            ref={nameInput}
            value={newName}
            onChange={e => setNewName(e.target.value)}
            placeholder="新分组名"
            aria-label="新分组名"
            className="field h-6 min-w-0 flex-1 !px-1.5 text-[11.5px]"
          />
          <button type="button" className="btn h-6 flex-none px-1.5 text-[11px]" disabled={busy} onClick={() => void createAndAdd()}>
            建
          </button>
        </form>
      ) : (
        <MenuItem onClick={() => setCreating(true)}>新建分组并加入…</MenuItem>
      )}
      {error && <p className="px-2 py-1 text-[11px] text-[var(--red)]">{error}</p>}
    </FloatingSurface>
  )
}

function MenuItem({children, onClick}: {children: React.ReactNode; onClick: () => void}) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className={cn('flex h-7 w-full items-center gap-2 rounded-[6px] px-2 text-left text-fg hover:bg-hover')}
    >
      {children}
    </button>
  )
}
