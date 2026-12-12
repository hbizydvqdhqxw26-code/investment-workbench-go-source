import {useMemo} from 'react'
import {X} from 'lucide-react'
import {cn} from '../../lib/cn'
import {dirClass, fmtMoney, shortError} from '../../lib/format'
import {DivergingBar, SegmentedBar} from '../../views/Bars'
import {findDualSideSeats} from '../crossContext/model'
import {seatsEmpty, type LhbRow, type SeatIn, type SeatsIn} from './model'

export interface SeatLoadEntry {
  state: 'loading' | 'ok' | 'error'
  data?: SeatsIn
  error?: string
}

export function LhbSeatDetails({
  row,
  id,
  entry,
  onClose,
}: {
  row: LhbRow
  id: string
  entry?: SeatLoadEntry
  onClose: () => void
}) {
  const data = entry?.data
  const buyTotal = useMemo(
    () => (data?.buy ?? []).reduce((s, x) => s + (x.amount ?? 0), 0),
    [data],
  )
  const sellTotal = useMemo(
    () => (data?.sell ?? []).reduce((s, x) => s + (x.amount ?? 0), 0),
    [data],
  )
  const maxSeatAmt = useMemo(() => {
    const all = [...(data?.buy ?? []), ...(data?.sell ?? [])].map(x => x.amount ?? 0)
    return Math.max(1, ...all)
  }, [data])
  const dualSeats = useMemo(
    () => (data ? findDualSideSeats(data.buy, data.sell) : new Set<string>()),
    [data],
  )

  return (
    <div id={id} className="anim-status-in border-y border-line-soft bg-tile/70 px-3.5 py-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2 pb-2">
        <div className="flex min-w-0 items-center gap-2 text-[11.5px]">
          <span className="font-semibold text-fg">{row.name} · 买五 / 卖五席位</span>
          {dualSeats.size > 0 && (
            <span
              className="flex-none rounded bg-seg px-1.5 py-px text-[10px] text-muted"
              title={`买卖前五同时现身（做T/双边）：${[...dualSeats].join('、')}`}
            >
              双边 {dualSeats.size} 席
            </span>
          )}
          <span className="truncate text-[11px] text-muted" title={data?.explanation || row.reason || undefined}>
            {data?.explanation || row.reason || ''}
          </span>
        </div>

        <div className="flex items-center gap-2.5 text-[11px]">
          {entry?.state === 'ok' && data && !seatsEmpty(data) && (
            <div className="flex items-center gap-2">
              <span className="num text-up">买五 {fmtMoney(buyTotal) /* 非方向色：买卖方向（不是涨跌） */}</span>
              <SegmentedBar
                className="h-[6px] w-20 rounded-full"
                trackClass="bg-line"
                parts={[
                  {key: 'buy', value: buyTotal, className: 'bg-up/75', title: `买五合计 ${fmtMoney(buyTotal)}`},
                  {key: 'sell', value: sellTotal, className: 'bg-down/75', title: `卖五合计 ${fmtMoney(sellTotal)}`},
                ]}
              />
              <span className="num text-down">卖五 {fmtMoney(sellTotal) /* 非方向色：买卖方向（不是涨跌） */}</span>
              <span className={cn('num font-semibold', dirClass(buyTotal - sellTotal))}>
                净 {fmtMoney(buyTotal - sellTotal)}
              </span>
            </div>
          )}
          <button
            type="button"
            onClick={onClose}
            aria-label="收起席位明细"
            title="收起席位明细"
            className="inline-grid size-[22px] shrink-0 place-items-center rounded-[7px] text-muted transition-colors hover:bg-hover hover:text-fg active:scale-[.96]"
          >
            <X size={12} />
          </button>
        </div>
      </div>

      {(!entry || entry.state === 'loading') && (
        <p className="py-4 text-center text-[11.5px] text-faint">正在读取买五/卖五席位…</p>
      )}
      {entry?.state === 'error' && (
        <p className="py-4 text-center text-[11.5px] text-warn" title={entry.error}>席位明细未取到：{shortError(entry.error, 64)}</p>
      )}
      {entry?.state === 'ok' && data && (
        seatsEmpty(data) ? (
          <p className="py-4 text-center text-[11.5px] text-faint">该股当日没有席位明细（东财未发布或未上榜）。</p>
        ) : (
          <div className="flex flex-col gap-1">
            {data.buy.map((s, idx) => (
              <DivergingSeatRow
                key={`buy-${idx}-${s.name}`}
                seat={s}
                side="buy"
                rank={idx + 1}
                maxAmt={maxSeatAmt}
                isDual={dualSeats.has(s.name.trim())}
              />
            ))}
            {data.buy.length > 0 && data.sell.length > 0 && (
              <div className="my-0.5 border-t border-dashed border-row-line" />
            )}
            {data.sell.map((s, idx) => (
              <DivergingSeatRow
                key={`sell-${idx}-${s.name}`}
                seat={s}
                side="sell"
                rank={idx + 1}
                maxAmt={maxSeatAmt}
                isDual={dualSeats.has(s.name.trim())}
              />
            ))}
          </div>
        )
      )}
    </div>
  )
}

function DivergingSeatRow({
  seat,
  side,
  rank,
  maxAmt,
  isDual,
}: {
  seat: SeatIn
  side: 'buy' | 'sell'
  rank: number
  maxAmt: number
  isDual: boolean
}) {
  // 买入向右（+amount）、卖出向左（-amount）；源未给金额（null）由 DivergingBar 自动画斜纹 .wb-hatch
  const signed = seat.amount == null ? null : side === 'buy' ? seat.amount : -seat.amount
  const showTypeBadge = seat.type && seat.type !== '营业部' && !(seat.type === '游资' && seat.hotMoney)

  return (
    <div
      className="grid grid-cols-[28px_minmax(110px,1.35fr)_minmax(76px,1fr)_76px_52px] items-center gap-2 rounded-[5px] px-1.5 py-1 text-[11.5px] transition-colors hover:bg-hover/70 @max-[460px]:grid-cols-[28px_minmax(96px,1fr)_72px]"
      title={seat.note ? `${seat.name} · ${seat.note}` : seat.name}
    >
      <span className={cn('num text-[10.5px] font-medium', side === 'buy' ? 'text-up' : 'text-down')}>
        {side === 'buy' ? `买${rank}` : `卖${rank}` /* 非方向色：买卖方向（不是涨跌） */}
      </span>

      <div className="flex min-w-0 items-center gap-1.5">
        <span className="truncate text-fg">{seat.name}</span>
        {seat.hotMoney && (
          <span
            className="flex-none rounded bg-warn-bg px-1.5 py-px text-[10px] font-medium text-warn"
            title={seat.note ?? undefined}
          >
            {seat.hotMoney}
          </span>
        )}
        {showTypeBadge && (
          <span
            className={cn(
              'flex-none rounded px-1.5 py-px text-[10px]',
              seat.type === '机构' ? 'bg-link-bg font-medium text-link' : 'bg-seg text-muted',
            )}
          >
            {seat.type}
          </span>
        )}
        {isDual && (
          <span
            className="flex-none rounded bg-seg px-1 py-px text-[10px] text-muted"
            title="该席位同时出现在当日买五与卖五（对倒/做T）"
          >
            双边
          </span>
        )}
      </div>

      <DivergingBar
        value={signed}
        maxAbs={maxAmt}
        minVisible={3}
        trackClass="bg-line/70"
        posClass="bg-up/65"
        negClass="bg-down/65"
        axisClass="bg-faint/70"
        className="h-[7px] rounded-[2px] @max-[460px]:hidden"
        title={seat.amount == null ? '源未提供该席位金额（非 0）' : `${side === 'buy' ? '买入' : '卖出'} ${fmtMoney(seat.amount)}`}
      />

      <span className={cn('num text-right whitespace-nowrap', seat.amount == null ? 'text-faint' : side === 'buy' ? 'text-up' : 'text-down')}>
        {fmtMoney(seat.amount) /* 非方向色：买卖方向（不是涨跌） */}
      </span>

      <span className="num text-right whitespace-nowrap text-muted @max-[460px]:hidden">
        {seat.ratio == null ? '—' : `${seat.ratio.toFixed(2)}%`}
      </span>
    </div>
  )
}
