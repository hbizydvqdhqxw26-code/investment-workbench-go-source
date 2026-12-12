import {ChevronLeft, LayoutGrid} from 'lucide-react'
import {app} from '../core/appState'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {cn} from '../lib/cn'
import {NAV_BOTTOM, NAV_GROUPS, type NavItem} from './navItems'

// 左侧导航：宽 200，收起 56 只留图标，名称进 title 提示。

export function Nav() {
  const mini = useStore(app, s => s.navMini)
  const page = useStore(app, s => s.page)
  return (
    <nav
      aria-label="主导航"
      className={cn('flex flex-none flex-col gap-0.5 border-r border-line-soft bg-bg px-2 py-2.5 transition-[width] duration-200 ease-[cubic-bezier(.23,1,.32,1)]', mini ? 'w-14' : 'w-[200px]')}
    >
      <div className={cn('mb-1.5 flex h-9 items-center gap-2.5 px-1.5 text-[13px] font-semibold', mini && 'justify-center px-0')}>
        <span className="grid size-6 flex-none place-items-center rounded-[7px] bg-btn text-btn-fg"><LayoutGrid size={14} /></span>
        {!mini && <span className="truncate">观澜</span>}
      </div>
      {NAV_GROUPS.map(g => (
        <div key={g.group} className="flex flex-col gap-0.5">
          {mini ? <div className="mx-1.5 my-2 h-px bg-line-soft" /> : <div className="mx-2 mt-3 mb-1 text-[11px] text-muted">{g.group}</div>}
          {g.items.map(it => <Item key={it.id} it={it} on={page === it.id} mini={mini} />)}
        </div>
      ))}
      <div className="flex-1" />
      {NAV_BOTTOM.map(it => <Item key={it.id} it={it} on={page === it.id} mini={mini} />)}
      <button
        type="button"
        title={mini ? '展开导航' : '收起导航'}
        onClick={() => execute('nav.toggle', {})}
        className={cn('mt-1 flex h-8 items-center gap-2.5 rounded-[7px] px-2.5 text-[13px] text-muted hover:bg-hover hover:text-fg', mini && 'justify-center px-0')}
      >
        <ChevronLeft size={16} className={cn('flex-none transition-transform', mini && '-scale-x-100')} />
        {!mini && <span>收起</span>}
      </button>
    </nav>
  )
}

function Item({it, on, mini}: {it: NavItem; on: boolean; mini: boolean}) {
  const Icon = it.icon
  return (
    <button
      type="button"
      title={it.ready ? it.label : `${it.label}（待开发）`}
      aria-current={on ? 'page' : undefined}
      onClick={() => execute('nav.go', {page: it.id})}
      className={cn(
        'relative flex h-8 items-center gap-2.5 rounded-[7px] px-2.5 text-left text-[13px] whitespace-nowrap text-muted hover:bg-hover hover:text-fg',
        on && 'bg-panel font-medium text-fg shadow-[0_1px_2px_rgba(20,20,15,.06),0_0_0_1px_var(--line-soft)] hover:bg-panel',
        mini && 'justify-center px-0',
      )}
    >
      <Icon size={16} className={cn('flex-none', on && 'text-accent')} />
      {!mini && <span className="flex-1 truncate">{it.label}</span>}
      {!mini && !it.ready && <span className="rounded border border-line-soft px-1.5 text-[10.5px] leading-[17px] text-faint">待开发</span>}
    </button>
  )
}
