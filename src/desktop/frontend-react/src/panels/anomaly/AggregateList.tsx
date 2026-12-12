import {cn} from '../../lib/cn'
import {fmtPct} from '../../lib/format'
import {bullClass} from './model'
import type {FlowItem} from './aggregate'

// 异动监控的「聚合」画法（⑮ 异常流，《现有组件换画法》·异动监控）：同一行业 5 分钟内 3 只以上异动
// 合成一张板块卡（领头的几只 + 多空条数），财联社板块异动单独成条，凑不成卡的个股保留单条。
// 点票走原来的点行（同组标的切过去），右键菜单打开个股看板；双击板块卡或财联社条目打开板块看板。

export function AggregateList({items, onStock, onOpenStock, onBoard, onMenu}: {
  items: readonly FlowItem[]
  onStock: (code: string, name: string) => void
  /** 右键菜单：打开个股看板 */
  onOpenStock?: (code: string, name: string, industry: string | null) => void
  onBoard: (name: string) => void
  onMenu?: (code: string, name: string, x: number, y: number, onOpenContext?: () => void) => void
}) {
  return (
    <ul className="flex flex-col" data-anomaly-aggregate={items.filter(i => i.kind === 'board').length}>
      {items.map(it => {
        if (it.kind === 'board') {
          return (
            <li
              key={it.key}
              className="cursor-pointer border-b border-inner bg-warn-bg px-3 py-1.5"
              onDoubleClick={() => onBoard(it.industry)}
              title={`双击：打开「${it.industry}」板块看板`}
            >
              <div className="flex items-baseline gap-1.5 text-[12px]">
                <span className="num w-[40px] flex-none text-faint">{it.time}</span>
                <span className="flex-none rounded bg-warn px-1 text-[10px] text-panel">板块</span>
                <span className="truncate font-medium">{it.industry}</span>
                <span className="flex-none text-[11px] text-muted">{it.from}–{it.time} {it.count} 只异动</span>
                <span className="ml-auto flex-none text-[11px]">
                  <span className="text-up">多 {it.bull}</span> / <span className="text-down">空 {it.bear}</span>
                </span>
              </div>
              <div className="mt-0.5 flex flex-wrap gap-x-2 pl-[46px] text-[11px]">
                {it.leaders.map(r => (
                  <button key={r.code} type="button" className="hover:underline" onClick={e => { e.stopPropagation(); onStock(r.code, r.name) }}
                    onContextMenu={e => { e.preventDefault(); e.stopPropagation(); onMenu?.(r.code, r.name, e.clientX, e.clientY, () => onOpenStock?.(r.code, r.name, r.industry)) }}>
                    {r.name} <span className="text-faint">{r.typeName}</span> <span className={cn('num', bullClass(r.bull))}>{r.changeRate == null ? '' : fmtPct(r.changeRate)}</span>
                  </button>
                ))}
              </div>
            </li>
          )
        }
        if (it.kind === 'anchor') {
          return (
            <li
              key={it.key}
              className="flex cursor-pointer items-baseline gap-1.5 border-b border-inner px-3 py-1 text-[12px] hover:bg-hover"
              onDoubleClick={() => onBoard(it.name)}
              title="双击：打开板块看板"
            >
              <span className="num w-[40px] flex-none text-faint">{it.time}</span>
              <span className="flex-none rounded bg-hover px-1 text-[10px] text-muted">财联社</span>
              <span className={cn('truncate', it.dir === 'up' ? 'text-up' : 'text-down')}>{it.name} 板块异动{it.dir === 'up' ? '拉升' : '下挫'}</span>
            </li>
          )
        }
        const r = it.row
        return (
          <li key={it.key}>
            <button
              type="button"
              className="flex w-full items-baseline gap-1.5 border-b border-inner px-3 py-1 text-left text-[12px] hover:bg-hover"
              onClick={() => onStock(r.code, r.name)}
              onContextMenu={e => { e.preventDefault(); e.stopPropagation(); onMenu?.(r.code, r.name, e.clientX, e.clientY, () => onOpenStock?.(r.code, r.name, r.industry)) }}
              title="单击：同组标的切过去 · 右键：个股上下文或加自选"
            >
              <span className="num w-[40px] flex-none text-faint">{it.time}</span>
              <span className="flex-none truncate">{r.name}</span>
              <span className={cn('flex-none text-[11px]', bullClass(r.bull))}>{r.typeName}</span>
              <span className={cn('num flex-none text-[11px]', bullClass(r.bull))}>{r.changeRate == null ? '' : fmtPct(r.changeRate)}</span>
              {r.industry && <span className="ml-auto truncate text-[10.5px] text-faint">{r.industry}</span>}
            </button>
          </li>
        )
      })}
    </ul>
  )
}
