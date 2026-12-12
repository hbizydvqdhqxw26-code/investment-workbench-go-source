import {cn} from '../../lib/cn'
import {auditSummary, PANEL_AUDIT_LIST} from './panelAuditData'

const STATUS_BADGE = {
  done: {label: '已收口', cls: 'bg-up-bg text-up'},
  p1: {label: 'P1 重点', cls: 'bg-link-bg text-link'},
  p2: {label: 'P2 清债', cls: 'bg-seg text-muted'},
} as const

export function PanelCoverageTable({className}: {className?: string}) {
  const s = auditSummary()
  return (
    <div className={cn('flex flex-col gap-2.5', className)}>
      <div className="flex flex-wrap items-baseline justify-between gap-2 text-[12px]">
        <span className="font-semibold text-fg">面板规范化覆盖台账</span>
        <span className="num text-[11.5px] text-muted">
          样板台已纳 <b className="font-semibold text-fg">{s.inWorkbench}</b> / {s.total} · 已收口 {s.clean} · P1 重点 {s.p1} · P2 待清债 {s.p2}
        </span>
      </div>
      <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
        {PANEL_AUDIT_LIST.map(item => {
          const badge = STATUS_BADGE[item.status]
          return (
            <div
              key={item.id}
              className="flex items-center justify-between gap-2 rounded-ctl bg-tile px-2.5 py-1.5 text-[11.5px]"
            >
              <div className="flex min-w-0 items-center gap-1.5">
                <span
                  aria-label={item.inWorkbench ? '已入样板台' : '未入样板台'}
                  className={cn('size-1.5 flex-none rounded-full', item.inWorkbench ? 'bg-live' : 'bg-line')}
                />
                <span className="truncate font-medium text-fg">{item.name}</span>
              </div>
              <div className="flex flex-none items-center gap-1.5">
                {item.debts.length > 0 && (
                  <span className="max-w-[128px] truncate text-[11px] text-faint" title={item.debts.join(' · ')}>
                    {item.debts[0]}{item.debts.length > 1 ? ` +${item.debts.length - 1}` : ''}
                  </span>
                )}
                <span className={cn('rounded px-1.5 py-0.5 text-[11px] leading-none font-medium', badge.cls)}>
                  {badge.label}
                </span>
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
