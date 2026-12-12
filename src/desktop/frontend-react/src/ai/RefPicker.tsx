import {useEffect, useRef} from 'react'
import {ArrowLeft, Check, Search} from 'lucide-react'
import {cn} from '../lib/cn'
import type {RefCandidate} from './refs'

// 「＋」与 @ 共用的引用浮层：分「当前布局」「组件库」两组。

export interface PickerProps {
  mode: 'plus' | 'at'
  items: RefCandidate[]
  cursor: number
  checked: string[]
  query: string
  onQuery?: (q: string) => void
  onHover: (i: number) => void
  onChoose: (c: RefCandidate) => void
  onDone: () => void
  onBack?: () => void
  onKeyDown?: (e: React.KeyboardEvent) => void
}

export function filterRefs(all: RefCandidate[], q: string): RefCandidate[] {
  const s = q.trim().toLowerCase()
  if (!s) return all
  return all.filter(c => c.title.toLowerCase().includes(s) || c.keywords.toLowerCase().includes(s) || c.description.toLowerCase().includes(s))
}

export function RefPicker(p: PickerProps) {
  const search = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => { if (p.mode === 'plus') search.current?.focus() }, [p.mode])
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({block: 'nearest'})
  }, [p.cursor])

  const on = p.items.filter(c => c.onCanvas)
  const lib = p.items.filter(c => !c.onCanvas)
  const opt = (c: RefCandidate) => {
    const i = p.items.indexOf(c)
    const isOn = p.checked.includes(c.key)
    return (
      <div
        key={c.key}
        role="option"
        id={`pk-${c.key}`}
        aria-selected={i === p.cursor}
        aria-checked={isOn}
        onPointerMove={() => p.onHover(i)}
        onPointerDown={e => e.preventDefault()}
        onClick={() => p.onChoose(c)}
        className={cn('grid min-h-10 grid-cols-[16px_1fr] items-center gap-2.5 rounded-ctl px-2 py-1.5', i === p.cursor && 'bg-hover')}
      >
        <span className={cn('grid size-[15px] place-items-center rounded border-[1.5px] border-field-line', isOn && 'border-accent bg-accent')}>
          {isOn && <Check size={10} strokeWidth={3} className="text-white" />}
        </span>
        <span className="flex min-w-0 flex-col">
          <span className="flex items-center gap-1.5 font-medium whitespace-nowrap">
            {c.title}
          </span>
          <span className="truncate text-[11px] text-faint">{c.description}</span>
        </span>
      </div>
    )
  }

  return (
    <div role="dialog" aria-label="添加关注项" className="anim-float absolute right-2.5 bottom-full left-2.5 z-30 mb-1.5 flex max-h-[430px] flex-col overflow-hidden rounded-panel border border-field-line bg-float shadow-float">
      {p.mode === 'plus' && (
        <label className="flex h-10 flex-none items-center gap-2 border-b border-inner px-3">
          {p.onBack && <button type="button" className="ib flex-none" aria-label="返回添加菜单" onClick={p.onBack}><ArrowLeft size={14} /></button>}
          <Search size={14} className="text-faint" />
          <input
            ref={search}
            value={p.query}
            onChange={e => p.onQuery?.(e.target.value)}
            onKeyDown={p.onKeyDown}
            placeholder="搜索主题或标的"
            aria-label="搜索主题或标的"
            aria-activedescendant={p.items[p.cursor] ? `pk-${p.items[p.cursor].key}` : undefined}
            className="min-w-0 flex-1 bg-transparent text-[12.5px] outline-none placeholder:text-faint"
          />
          <span className="text-[11px] text-faint">可多选</span>
        </label>
      )}
      <div ref={list} role="listbox" aria-multiselectable={p.mode === 'plus'} className="min-h-0 flex-1 overflow-auto p-1">
        {p.items.length === 0 && <div className="px-3 py-7 text-center text-[12px] text-faint">没有匹配「{p.query.trim()}」的关注项</div>}
        {on.length > 0 && <div className="flex justify-between px-2 pt-2 pb-1 text-[11px] text-faint"><span>当前布局</span><span>{on.length}</span></div>}
        {on.map(opt)}
        {lib.length > 0 && <div className="flex justify-between px-2 pt-2 pb-1 text-[11px] text-faint"><span>组件库</span></div>}
        {lib.map(opt)}
      </div>
      <div className="flex h-10 flex-none items-center justify-between gap-2 border-t border-inner pr-2 pl-3 text-[11px] text-faint">
        <span className="flex gap-2 whitespace-nowrap"><span><kbd className="kbd">↑↓</kbd> 选择</span><span><kbd className="kbd">Enter</kbd> {p.mode === 'plus' ? '勾选' : '插入'}</span><span><kbd className="kbd">Esc</kbd> 返回</span></span>
        <button type="button" onPointerDown={e => e.preventDefault()} onClick={p.onDone} className="h-[26px] rounded-[7px] bg-btn px-2.5 text-[11.5px] font-medium text-btn-fg">完成</button>
      </div>
    </div>
  )
}
