import {cn} from '../lib/cn'
import {finite, type Num} from './scale'

// 近 N 日的竖条（《看板信息架构》第三节走势区下半：近 15 日涨幅、主力净额上下两排，共用日期轴）。
// 每排以 0 为中线、各自的标尺；正值向上（涨色）、负值向下（跌色）。未知的那天画斜纹，不画零高度冒充。
// 只管画法：哪几排、数从哪来、怎么格式化由调用方给。

export interface DayColumnRow {
  key: string
  label: string
  values: readonly Num[]
  format: (v: number) => string
  /** 与 values 等长的逐日补充说明（板块上下文用它标当天资金是收盘后还是盘中采集），进柱子的 title */
  hints?: readonly string[]
}

export function DayColumns({
  dates,
  rows,
  highlightLast = true,
  className,
}: {
  /** 与每排 values 等长，显示 MM-DD */
  dates: readonly string[]
  rows: readonly DayColumnRow[]
  /** 最后一天（今天）加深 */
  highlightLast?: boolean
  className?: string
}) {
  const n = dates.length
  const cols = {gridTemplateColumns: `repeat(${Math.max(1, n)}, minmax(0, 1fr))`}
  return (
    <div className={cn('flex flex-col gap-1', className)}>
      {rows.map(r => {
        const vals = r.values.map(finite)
        const max = Math.max(0, ...vals.map(v => (v == null ? 0 : Math.abs(v))))
        const known = vals.filter(v => v != null).length
        const sum = vals.reduce<number>((s, v) => s + (v ?? 0), 0)
        return (
          <div key={r.key}>
            <div className="flex items-baseline gap-2 text-[11px] leading-[16px]">
              <span className="text-faint">{r.label}</span>
              {known > 0 && <span className="text-[10.5px] text-faint">{known} 日合计 <span className={cn('num', sum > 0 ? 'text-up' : sum < 0 ? 'text-down' : '')}>{r.format(sum)}</span></span>}
            </div>
            <div className="grid h-[40px] gap-[2px]" style={cols}>
              {vals.map((v, i) => {
                const last = highlightLast && i === n - 1
                const title = `${dates[i] ?? ''} ${r.label} ${v == null ? '无数据' : r.format(v)}${r.hints?.[i] ? ` · ${r.hints[i]}` : ''}`
                if (v == null) return <span key={i} className="block h-full rounded-[1px] wb-hatch" title={title} />
                const pct = max > 0 ? (Math.abs(v) / max) * 50 : 0
                return (
                  <span key={i} className="relative block h-full" title={title}>
                    <i className="absolute inset-x-0 top-1/2 block h-px bg-line" aria-hidden />
                    {pct > 0 && (
                      <i
                        className={cn('absolute inset-x-0 block rounded-[1px]', v > 0 ? 'bg-up' : 'bg-down', last ? 'opacity-100' : 'opacity-60')}
                        style={v > 0 ? {bottom: '50%', height: `${pct}%`} : {top: '50%', height: `${pct}%`}}
                        aria-hidden
                      />
                    )}
                  </span>
                )
              })}
            </div>
          </div>
        )
      })}
      {/* 只标首、中、末三天：每格太窄放不下日期，强塞只会被截成「10-…」 */}
      <div className="num flex justify-between text-[10px] leading-[12px] text-faint" aria-hidden>
        <span>{dates[0]?.slice(5) ?? ''}</span>
        {n > 2 && <span>{dates[Math.floor((n - 1) / 2)]?.slice(5)}</span>}
        <span>{n > 1 ? dates[n - 1]?.slice(5) : ''}</span>
      </div>
    </div>
  )
}
