import {cn} from '../lib/cn'
import {finite, type Num} from './scale'

// ⑥ 热力格（《看板信息架构》第二节「钱去哪了」第二种画法）：行 × 列一格一个数，正负用涨跌色、
// 深浅按 |值| 相对整张表的最大值。主线是一整行连续的深色。未知的格画斜纹，不画成浅色冒充 0。
// 只管画法：行列是什么、数怎么来由调用方给；行首可以带一个标记（如「拐头」）。

export interface HeatRow {
  key: string
  label: string
  values: readonly Num[]
  /** 行首的提示标记（短字），可空 */
  flag?: string
  flagTitle?: string
}

export function HeatGrid({
  rows,
  cols,
  format,
  onPick,
  onOpen,
  className,
}: {
  rows: readonly HeatRow[]
  /** 列标题（如 09:45、10:00…），与每行 values 等长 */
  cols: readonly string[]
  format: (v: number) => string
  onPick?: (key: string) => void
  onOpen?: (key: string) => void
  className?: string
}) {
  const max = Math.max(0, ...rows.flatMap(r => r.values.map(v => Math.abs(finite(v) ?? 0))))
  const grid = {gridTemplateColumns: `minmax(64px, 96px) repeat(${Math.max(1, cols.length)}, minmax(0, 1fr))`}
  return (
    <div className={cn('flex min-w-0 flex-col gap-[2px]', className)}>
      {rows.map(r => (
        <div key={r.key} className="grid items-center gap-[2px]" style={grid}>
          <button
            type="button"
            className="flex min-w-0 items-center gap-1 pr-1 text-left text-[11px] leading-[16px] hover:underline"
            onClick={onPick ? () => onPick(r.key) : undefined}
            onDoubleClick={onOpen ? () => onOpen(r.key) : undefined}
            title={r.label}
          >
            <span className="min-w-0 truncate">{r.label}</span>
            {r.flag && <span className="flex-none rounded bg-warn-bg px-0.5 text-[10px] text-warn" title={r.flagTitle}>{r.flag}</span>}
          </button>
          {cols.map((c, i) => {
            const v = finite(r.values[i])
            const title = `${r.label} ${c} ${v == null ? '无数据' : format(v)}`
            if (v == null) return <span key={i} className="block h-[16px] rounded-[2px] wb-hatch" title={title} />
            const a = max > 0 ? Math.abs(v) / max : 0
            return (
              <span
                key={i}
                className={cn('block h-[16px] rounded-[2px]', v > 0 ? 'bg-up' : v < 0 ? 'bg-down' : 'bg-line')}
                style={v === 0 ? undefined : {opacity: 0.12 + a * 0.88}}
                title={title}
              />
            )
          })}
        </div>
      ))}
      {/* 列太窄放不下每个钟点：只标首、中、末 */}
      <div className="grid text-[10px] leading-[12px] text-faint" style={{gridTemplateColumns: grid.gridTemplateColumns.split(' repeat')[0] + ' 1fr'}} aria-hidden>
        <span />
        <span className="num flex justify-between">
          <span>{cols[0] ?? ''}</span>
          {cols.length > 2 && <span>{cols[Math.floor((cols.length - 1) / 2)]}</span>}
          <span>{cols.length > 1 ? cols[cols.length - 1] : ''}</span>
        </span>
      </div>
    </div>
  )
}
