import {Star} from 'lucide-react'
import {cn} from '../../lib/cn'
import {dirClass, fmtMoney} from '../../lib/format'
import {InlineCitation, type CitationTone} from '../../ui/HoverCard'
import {SegmentedBar} from '../../views/Bars'
import type {SectorCrossProfile, StockCrossProfile, StockLhbIdentity, StockPoolIdentity} from './model'

// 跨源语义微胶囊（HeroUI + shadcn AI Elements 渐进披露模式）：
//  - 第三层（内联层）：命中才渲染 17px 紧凑胶囊，未命中返回 null（0 宽度、0 噪音，不给整表多开空列）；
//  - 第四层（披露层）：悬停即展开跨源证据卡（封板时点/封单/题材归因，或龙虎榜买卖力量对比条与主导席位）。

export function StockPoolBadge({
  pool,
  stockName,
  align = 'start',
  className,
}: {
  pool: StockPoolIdentity | null | undefined
  stockName?: string
  align?: 'start' | 'end'
  className?: string
}) {
  if (!pool) return null
  const tone: CitationTone =
    pool.kind === 'zt'
      ? 'up'
      : pool.kind === 'zb'
        ? 'warn'
        : pool.kind === 'dt'
          ? 'down'
          : 'subtle'

  const spanText =
    pool.days != null && pool.boards != null && pool.days > pool.boards
      ? `${pool.days}天${pool.boards}板`
      : pool.shortLabel

  return (
    <InlineCitation
      size="xs"
      tone={tone}
      align={align}
      width={244}
      label={pool.shortLabel}
      heading={`${stockName ? `${stockName} · ` : ''}四池同日身位`}
      badge={spanText}
      className={className}
      facts={[
        ...(pool.boardType ? [{label: '封板形态', value: pool.boardType}] : []),
        ...(pool.firstSeal ? [{label: '首封时刻', value: pool.firstSeal}] : []),
        ...(pool.lastSeal && pool.lastSeal !== pool.firstSeal ? [{label: '末封时刻', value: pool.lastSeal}] : []),
        ...(pool.sealFund != null ? [{label: '封单金额', value: fmtMoney(pool.sealFund)}] : []),
        ...(pool.breaks != null ? [{label: '开板次数', value: `${Math.round(pool.breaks)} 次`}] : []),
        ...(pool.industry ? [{label: '所属行业', value: pool.industry}] : []),
        ...(pool.reason ? [{label: '涨停题材', value: pool.reason}] : []),
      ]}
    />
  )
}

export function StockLhbBadge({
  lhb,
  stockName,
  compact = false,
  align = 'start',
  className,
}: {
  lhb: StockLhbIdentity | null | undefined
  stockName?: string
  /** true 时表面只写「榜」（适合窄列/密集表），false 时直接写席位定性如「3机构净买 / 游资甲」 */
  compact?: boolean
  align?: 'start' | 'end'
  className?: string
}) {
  if (!lhb) return null
  const buy = lhb.buyAmt ?? 0
  const sell = lhb.sellAmt ?? 0
  const hasBar = buy > 0 || sell > 0

  return (
    <InlineCitation
      size="xs"
      // 紧凑列仅展示单字「榜」，统一中性底色（避免单字背 5 种无图例隐形色码）；悬停再看完整席位定性与买卖对比
      tone={compact ? 'subtle' : lhb.verdictTone}
      align={align}
      width={272}
      label={compact ? '榜' : lhb.verdict}
      heading={`${stockName ? `${stockName} · ` : ''}当日龙虎榜底牌`}
      badge={lhb.isThreeDay ? `${lhb.verdict} · 3日` : lhb.verdict}
      className={className}
      facts={[
        {
          label: '龙虎净买',
          value: <span className={cn('font-semibold', dirClass(lhb.netAmt))}>{fmtMoney(lhb.netAmt)}</span>,
        },
        ...(lhb.netRatio != null
          ? [{label: '净买占成交', value: `${lhb.netRatio >= 0 ? '+' : ''}${lhb.netRatio.toFixed(2)}%`}]
          : []),
        {label: '买五 / 卖五', value: `${fmtMoney(lhb.buyAmt)} / ${fmtMoney(lhb.sellAmt)}`},
        ...(lhb.instBuyCount != null || lhb.instSellCount != null
          ? [{
              label: '机构专用',
              value: `${lhb.instBuyCount ?? 0} 买 / ${lhb.instSellCount ?? 0} 卖（净 ${fmtMoney(lhb.instNetAmt)}）`,
            }]
          : []),
        ...(lhb.hotMoney.length > 0
          ? [{
              label: '上榜游资',
              value: lhb.hotMoney.map(h => `${h.name}${h.net != null ? `(${fmtMoney(h.net)})` : ''}`).join('、'),
            }]
          : []),
      ]}
    >
      <div className="flex flex-col gap-1.5">
        {hasBar && (
          <div className="flex items-center gap-2 text-[10.5px]">
            <span className="num text-up">买方 {/* 非方向色：买卖方向（不是涨跌） */}</span>
            <SegmentedBar
              className="h-[5px] flex-1 rounded-full"
              trackClass="bg-line"
              parts={[
                {key: 'b', value: buy, className: 'bg-up/75'},
                {key: 's', value: sell, className: 'bg-down/75'},
              ]}
            />
            <span className="num text-down">卖方 {/* 非方向色：买卖方向（不是涨跌） */}</span>
          </div>
        )}
        {lhb.reason && <div className="text-[11px] leading-snug text-faint">原因：{lhb.reason}</div>}
      </div>
    </InlineCitation>
  )
}

export function StockWatchStar({
  profile,
  className,
}: {
  profile: StockCrossProfile | null | undefined
  className?: string
}) {
  if (!profile?.inWatchlist) return null
  const groupText = profile.watchGroups.length ? `（${profile.watchGroups.join('、')}）` : ''
  return (
    <span
      className={cn('inline-flex flex-none items-center text-warn/85', className)}
      title={`已在自选${groupText}`}
      aria-label={`已在自选${groupText}`}
    >
      <Star size={10} fill="currentColor" />
    </span>
  )
}

export function SectorCrossPills({
  sector,
  sectorName,
  align = 'start',
  showZt = true,
  showPulse = true,
}: {
  sector: SectorCrossProfile | null | undefined
  sectorName?: string
  align?: 'start' | 'end'
  showZt?: boolean
  showPulse?: boolean
}) {
  if (!sector) return null
  return (
    <>
      {showZt && sector.ztCount > 0 && (
        <InlineCitation
          size="xs"
          tone="up"
          align={align}
          width={252}
          label={
            sector.maxBoard != null && sector.maxBoard >= 2
              ? `涨停${sector.ztCount}·${sector.maxBoard}板`
              : `涨停${sector.ztCount}`
          }
          heading={`${sectorName ? `${sectorName} · ` : ''}涨停爆发力`}
          badge={`涨停 ${sector.ztCount} 家`}
          facts={[
            ...(sector.topStock
              ? [{
                  label: '最高阵眼',
                  value: `${sector.topStock.name}${sector.topStock.boards ? `（${sector.topStock.boards}板）` : ''}${sector.topStock.firstSeal ? ` · ${sector.topStock.firstSeal}封` : ''}`,
                }]
              : []),
            ...(sector.zbCount > 0 ? [{label: '同板炸板', value: `${sector.zbCount} 家`}] : []),
            {label: '涨停成员', value: sector.ztNames.slice(0, 6).join('、') + (sector.ztNames.length > 6 ? ' 等' : '')},
          ]}
        />
      )}
      {showPulse && sector.pulse && (
        <InlineCitation
          size="xs"
          tone={sector.pulse.dir === 'down' ? 'subtle' : 'warn'}
          align={align}
          width={220}
          label={`${sector.pulse.hm}${sector.pulse.dir === 'down' ? '↓' : '↑'}`}
          heading={`${sectorName ? `${sectorName} · ` : ''}盘面异动脉搏`}
          badge={sector.pulse.dir === 'down' ? '板块走弱异动' : '板块拉升异动'}
          facts={[
            {label: '最近时刻', value: sector.pulse.hm || '—'},
            {label: '今日触发', value: `${sector.pulse.count} 次（财联社）`},
          ]}
        />
      )}
    </>
  )
}
