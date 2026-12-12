import {useEffect, useRef, useState, type DragEvent} from 'react'
import {GripVertical, Minus, Plus, Search, X} from 'lucide-react'
import {showToast} from '../../core/toast'
import {cn} from '../../lib/cn'
import {
  CATEGORIES, COL_MAP, COLUMNS, DEFAULT_KEYS, addCategory, applyPresetCols,
  moveColumn, presetToast, removeCategory, removeColumn, toggleColumn, type ColCat, type WatchColumn,
} from './columns'
import type {CustomPreset} from './prefsModel'
import {FloatingSurface} from '../../ui/FloatingSurface'

// 复盘版 WatchlistPanel.vue 的表头浮层：搜索、预设、我的预设、拖动排序、整类增删、
// 关闭/默认/分组栏开关。定位、碰撞避让与外点退出统一由 FloatingSurface 托管。
export interface ColumnSettingsProps {
  id: string
  anchor: HTMLElement | null
  cols: string[]
  preset: string
  customPresets: CustomPreset[]
  sidebar: boolean
  onApply: (cols: string[], preset: string) => void
  onSavePreset: (name: string, cols: string[]) => void
  onToggleSidebar: () => void
  onClose: (restoreFocus?: boolean) => void
}

export function ColumnSettings({
  id, anchor, cols, preset, customPresets, sidebar,
  onApply, onSavePreset, onToggleSidebar, onClose,
}: ColumnSettingsProps) {
  const searchRef = useRef<HTMLInputElement>(null)
  const [search, setSearch] = useState('')
  const [presetName, setPresetName] = useState('')
  const [dragKey, setDragKey] = useState<string | null>(null)

  useEffect(() => {
    let raf = 0
    let frames = 0
    const focusWhenVisible = () => {
      const input = searchRef.current
      if (!input) {
        if (++frames < 30) raf = requestAnimationFrame(focusWhenVisible)
        return
      }
      if (window.getComputedStyle(input).visibility === 'visible') {
        input.focus()
        return
      }
      if (++frames < 30) raf = requestAnimationFrame(focusWhenVisible)
    }
    raf = requestAnimationFrame(focusWhenVisible)
    return () => cancelAnimationFrame(raf)
  }, [])

  const q = search.trim().toLowerCase()
  const match = (c: WatchColumn) => !q
    || c.title.toLowerCase().includes(q)
    || c.key.toLowerCase().includes(q)
    || c.src.toLowerCase().includes(q)
  const visible = COLUMNS.filter(match)

  function apply(next: string[], nextPreset: string) {
    if (next === cols) return
    onApply(next, nextPreset)
  }

  function toggle(key: string) {
    const r = toggleColumn(cols, key)
    if (r.blocked) { showToast('至少保留一列', {tone: 'error'}); return }
    apply(r.cols, '')
  }

  function remove(key: string) {
    const r = removeColumn(cols, key)
    if (r.blocked) { showToast('至少保留一列', {tone: 'error'}); return }
    apply(r.cols, '')
  }

  function addCat(cat: ColCat | 'all') {
    const r = addCategory(cols, cat)
    if (r.cols === cols) return
    apply(r.cols, '')
  }

  function removeCat(cat: ColCat | 'all') {
    const r = removeCategory(cols, cat)
    if (r.blocked) { showToast('至少保留一列', {tone: 'error'}); return }
    apply(r.cols, '')
  }

  function dropOn(e: DragEvent<HTMLElement>, to: string) {
    e.preventDefault()
    e.stopPropagation()
    const from = dragKey
    setDragKey(null)
    if (!from) return
    const next = moveColumn(cols, from, to)
    if (next === cols) return
    apply(next, '')
  }

  function pickPreset(v: string) {
    if (v === '') {
      if (preset !== '') onApply(cols, '')
      return
    }
    if (v === 'p0') {
      apply([...DEFAULT_KEYS], 'p0')
      return
    }
    const p = customPresets.find(x => x.id === v)
    if (!p) return
    const r = applyPresetCols(p.cols, COLUMNS.map(c => c.key))
    if (r.cols.length === 0) {
      showToast(presetToast(0, r.skipped), {tone: 'error'})
      return
    }
    apply(r.cols, p.id)
    showToast(presetToast(r.cols.length, r.skipped))
  }

  function savePreset() {
    const name = presetName.trim()
    if (!name) { showToast('先写预设名'); return }
    if (cols.length === 0) { showToast('至少保留一列', {tone: 'error'}); return }
    onSavePreset(name, cols)
    setPresetName('')
  }

  if (!anchor) return null

  return (
    <FloatingSurface
      open
      onClose={() => onClose(false)}
      anchorEl={anchor}
      placement="bottom-start"
      offsetPx={2}
      maxHeight={560}
      id={id}
      role="dialog"
      ariaLabel="表头设置"
      className="flex w-[480px] flex-col overflow-hidden rounded-panel border border-line bg-float text-fg shadow-float anim-float"
    >
      <div className="flex flex-none items-center gap-1.5 border-b border-inner px-2 py-1.5">
        <span className="flex-none text-[12px] font-medium">表头</span>
        <div className="relative min-w-0 flex-1">
          <Search size={12} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-faint" />
          <input
            ref={searchRef}
            value={search}
            onChange={e => setSearch(e.target.value)}
            placeholder="搜索字段"
            aria-label="搜索表头字段"
            className="field h-7 w-full !pl-6 text-[11.5px]"
          />
        </div>
        <button
          type="button"
          className="ib h-6 w-6 flex-none"
          onClick={() => onClose(true)}
          aria-label="关闭表头设置"
        >
          <X size={13} />
        </button>
      </div>

      <div className="flex flex-none flex-wrap items-center gap-1 border-b border-inner px-2 py-1.5">
        <select
          value={preset}
          onChange={e => pickPreset(e.target.value)}
          aria-label="表头预设"
          className="field h-7 min-w-0 flex-1 !px-1.5 text-[11.5px]"
        >
          <option value="">自定义</option>
          <option value="p0">默认（工作台）</option>
          {customPresets.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        <button
          type="button"
          className="btn h-7 flex-none px-2 text-[11px]"
          onClick={() => apply([...DEFAULT_KEYS], 'p0')}
          title="恢复工作台默认表头"
        >
          默认
        </button>
        <button
          type="button"
          className="btn h-7 flex-none px-2 text-[11px]"
          onClick={onToggleSidebar}
        >
          {sidebar ? '隐藏分组栏' : '显示分组栏'}
        </button>
      </div>

      <div className="min-h-0 flex-1 overflow-auto px-2 py-1.5">
        <div className="mb-1 text-[10.5px] text-faint">已选 {cols.length} 列（拖动排序）</div>
        <div className="flex flex-wrap items-center gap-1">
          {cols.map(k => {
            const c = COL_MAP[k]
            if (!c) return null
            return (
              <div
                key={k}
                draggable
                onDragStart={e => {
                  setDragKey(k)
                  e.dataTransfer.effectAllowed = 'move'
                  e.dataTransfer.setData('text/plain', k)
                }}
                onDragEnd={() => setDragKey(null)}
                onDragOver={e => { e.preventDefault(); e.dataTransfer.dropEffect = 'move' }}
                onDrop={e => dropOn(e, k)}
                className={cn(
                  'flex h-6 cursor-grab items-center gap-0.5 rounded-full border border-field-line bg-panel pl-1.5 pr-0.5 text-[10.5px] text-muted active:cursor-grabbing',
                  dragKey === k && 'opacity-50',
                )}
                title="拖动排序"
              >
                <GripVertical size={10} className="flex-none text-faint" />
                <span className="max-w-[92px] truncate">{c.title}</span>
                <button
                  type="button"
                  className="ib h-4 w-4 flex-none"
                  disabled={cols.length <= 1}
                  onClick={() => remove(k)}
                  aria-label={`移除${c.title}列`}
                  title={cols.length <= 1 ? '至少保留一列' : `移除${c.title}`}
                >
                  <X size={10} />
                </button>
              </div>
            )
          })}
          <div
            onDragOver={e => { e.preventDefault(); e.dataTransfer.dropEffect = 'move' }}
            onDrop={e => dropOn(e, '__end__')}
            className="flex h-6 items-center rounded-full border border-dashed border-field-line px-2 text-[10.5px] text-faint"
          >
            放到末尾
          </div>
        </div>

        <div className="mt-2 flex flex-wrap gap-1">
          {CATEGORIES.map(cat => {
            const list = cat.key === 'all' ? COLUMNS : COLUMNS.filter(c => c.cat === cat.key)
            const selected = list.filter(c => cols.includes(c.key)).length
            const add = addCategory(cols, cat.key)
            const rem = removeCategory(cols, cat.key)
            return (
              <div
                key={cat.key}
                className="flex h-6 items-center gap-1 rounded-full border border-field-line bg-panel px-1.5 text-[10.5px] text-muted"
              >
                <span>{cat.title}</span>
                <span className="num text-faint">{selected}/{list.length}</span>
                <button
                  type="button"
                  className="ib h-4 w-4 flex-none"
                  disabled={add.cols === cols}
                  onClick={() => addCat(cat.key)}
                  aria-label={`加入全部${cat.title}字段`}
                  title={add.cols === cols ? '已全部加入' : `加入${cat.title}字段`}
                >
                  <Plus size={10} />
                </button>
                <button
                  type="button"
                  className="ib h-4 w-4 flex-none"
                  disabled={rem.blocked || rem.cols === cols}
                  onClick={() => removeCat(cat.key)}
                  aria-label={`移除全部${cat.title}字段`}
                  title={rem.blocked ? '至少保留一列' : `移除${cat.title}字段`}
                >
                  <Minus size={10} />
                </button>
              </div>
            )
          })}
        </div>

        <div className="mt-1.5">
          {CATEGORIES.filter(cat => cat.key !== 'all').map(cat => {
            const list = visible.filter(c => c.cat === cat.key)
            if (list.length === 0) return null
            return (
              <div key={cat.key} className="mb-1">
                <div className="px-1 pb-0.5 text-[10.5px] text-faint">{cat.title}</div>
                {list.map(c => {
                  const on = cols.includes(c.key)
                  return (
                    <label
                      key={c.key}
                      className="flex h-7 items-center gap-1.5 rounded-[6px] px-1 text-[11.5px] hover:bg-hover"
                      title={c.key}
                    >
                      <input
                        type="checkbox"
                        checked={on}
                        disabled={on && cols.length <= 1}
                        onChange={() => toggle(c.key)}
                        className="h-3 w-3 flex-none"
                        aria-label={`${on ? '移除' : '加入'}${c.title}列`}
                      />
                      <span className="min-w-0 flex-1 truncate">{c.title}</span>
                      <span className="flex-none text-[10px] text-faint">{c.src}</span>
                    </label>
                  )
                })}
              </div>
            )
          })}
          {visible.length === 0 && <p className="px-1 py-2 text-[11px] text-faint">没有匹配的字段。</p>}
        </div>
      </div>

      <div className="flex flex-none items-center gap-1.5 border-t border-inner px-2 py-1.5">
        <input
          value={presetName}
          onChange={e => setPresetName(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter') savePreset() }}
          placeholder="预设名"
          aria-label="预设名"
          className="field h-7 min-w-0 flex-1 !px-1.5 text-[11.5px]"
        />
        <button type="button" className="btn h-7 flex-none px-2 text-[11px]" onClick={savePreset}>
          存为预设
        </button>
      </div>
      <p className="flex-none px-2 pb-1.5 text-[10.5px] text-faint">预设只存当前已选列；列宽单独保留。</p>
    </FloatingSurface>
  )
}
