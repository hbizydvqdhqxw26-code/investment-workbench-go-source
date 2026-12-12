import {useMemo} from 'react'
import {FeedGate, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {app, panelSymbol} from '../../core/appState'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {cn} from '../../lib/cn'
import {asOfText, dirClass, fmtHands, fmtLots, fmtMoney, fmtPct, fmtPrice, fmtSigned} from '../../lib/format'
import {StockLhbBadge, StockPoolBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6, type StockCrossProfile} from '../crossContext/model'
import {useStockCrossContext} from '../crossContext/useCrossContext'
import {ScrollArea} from '../../ui/ScrollArea'
import {
  deriveOrderBookMetrics,
  fmtBookAmount,
  levelAmountYuan,
  synthesizeLimitBook,
} from './derived'
import {useOrderBook, useQuoteProvider, type Level, type OrderBook} from './projection'

// 盘口五档：现价与封板状态 + 跨源身份签（自选/连板/龙虎榜/题材）+ 委比委差与买卖五力量条 +
// 五档价量/估算挂单额（高亮最大压单与托单）+ 日内高低区间刻度条与均价/振幅概览。
// 价格颜色相对昨收；昨收未知时一律平色并标示「昨收未知」；来源读后端 QuoteProvider。

export type OrderBookDemoMode = 'live' | 'limit_up' | 'limit_down'

export function OrderBookView({
  panel,
  demoMode = 'live',
}: PanelProps & {demoMode?: OrderBookDemoMode}) {
  const sym = useStore(app, s => panelSymbol(panel, s))
  const isSector = sym?.type === 'sector'
  const feed = useOrderBook(sym && !isSector ? sym.code : null)
  const provider = useQuoteProvider(sym && !isSector ? sym.code : null)
  const {stockMap} = useStockCrossContext(feed.data?.date, !!sym && !isSector)

  const cross = useMemo(
    () => (sym && !isSector ? stockMap.get(bareCode6(sym.code)) : undefined),
    [stockMap, sym, isSector],
  )

  if (!sym) return <PanelEmpty>还没有选中证券。点自选里的一行，或在命令面板执行 panel.setSymbol。</PanelEmpty>
  if (isSector) return <PanelEmpty>板块没有五档盘口。点成分股或自选里的个股查看。</PanelEmpty>

  return (
    <div className="@container flex min-h-0 flex-1 flex-col overflow-hidden">
      {feed.quality === 'error' && feed.data && (
        <PanelStatusBar tone="stale" asOf={asOfText(feed.asOf, feed.fetchedAt)}>
          本次未更新，保留上一份盘口快照
        </PanelStatusBar>
      )}
      <FeedGate feed={feed} loading="正在取实时行情…">
        {rawOb => {
          const ob = demoMode === 'live' ? rawOb : synthesizeLimitBook(rawOb, demoMode)
          return <BookBody ob={ob} cross={cross} demoMode={demoMode} />
        }}
      </FeedGate>
      <PanelFoot
        left={demoMode === 'live' ? '五档' : demoMode === 'limit_up' ? '五档 · 涨停封板演示' : '五档 · 跌停封死演示'}
        right={`截至 ${asOfText(feed.asOf, feed.fetchedAt)}${provider === undefined ? '' : ` · ${provider || '来源未知'}`}`}
      />
    </div>
  )
}

function BookBody({
  ob,
  cross,
  demoMode,
}: {
  ob: OrderBook
  cross?: StockCrossProfile
  demoMode: OrderBookDemoMode
}) {
  const m = useMemo(() => deriveOrderBookMetrics(ob), [ob])
  const rel = (p: number | null) => (p == null || ob.preClose == null ? null : p - ob.preClose)
  const tone = dirClass(ob.pct)

  return (
    <ScrollArea>
      <div className="flex min-h-full flex-col gap-2.5 px-3.5 py-2.5">
        {/* 现价 + 涨跌幅 + 封板状态 + 跨源身份签 */}
        <section className="flex flex-col gap-1">
          <div className="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1">
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <span className={cn('num text-[24px] leading-none font-semibold tracking-tight', tone)}>
                {fmtPrice(ob.price, ob.digits)}
              </span>
              <span
                className={cn(
                  'num rounded-[5px] px-1.5 py-0.5 text-[12px] leading-none font-semibold',
                  tone,
                  ob.pct != null && ob.pct > 0 && 'bg-up-bg',
                  ob.pct != null && ob.pct < 0 && 'bg-down-bg',
                )}
              >
                {fmtPct(ob.pct)}
              </span>
              <span className={cn('num text-[12px]', tone)}>
                {fmtSigned(ob.change, ob.digits)}
              </span>
              {ob.preClose == null && (
                <span className="rounded-[4px] bg-tile px-1.5 py-0.5 text-[11px] leading-none text-faint">
                  昨收未知
                </span>
              )}
            </div>

            {m.limitState !== 'normal' && (
              <span
                className={cn(
                  'num inline-flex items-center gap-1 rounded-[5px] px-2 py-0.5 text-[11px] leading-tight font-semibold',
                  m.limitState === 'limit_up' ? 'bg-up-bg text-up' : 'bg-down-bg text-down',
                )}
              >
                <span>{m.limitState === 'limit_up' ? '涨停封板' : '跌停封死'}</span>
                {m.sealAmount != null && <span>· 封单 {fmtBookAmount(m.sealAmount)}</span>}
              </span>
            )}
          </div>

          {(cross?.inWatchlist || cross?.pool || cross?.lhb) && (
            <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
              <StockWatchStar profile={cross} />
              <StockPoolBadge pool={cross?.pool} stockName={ob.name} />
              <StockLhbBadge lhb={cross?.lhb} stockName={ob.name} />
              {cross?.pool?.reason && (
                <span className="min-w-0 truncate text-muted" title={`涨停原因：${cross.pool.reason}`}>
                  {cross.pool.reason}
                </span>
              )}
            </div>
          )}
        </section>

        {/* 委比 / 委差 / 买五vs卖五力量条 */}
        {ob.hasDepth && (
          <section className="flex flex-col gap-1 border-t border-row-line pt-1.5">
            <div className="num flex flex-wrap items-baseline justify-between gap-x-2 text-[11px]">
              <span className="flex items-baseline gap-2">
                <span className="text-faint">
                  委比{' '}
                  <b className={cn('font-semibold', dirClass(m.weibiPct))}>
                    {m.weibiPct == null ? '—' : `${m.weibiPct > 0 ? '+' : ''}${m.weibiPct.toFixed(1)}%`}
                  </b>
                </span>
                <span className="text-faint">
                  委差{' '}
                  <b className={cn('font-medium', dirClass(m.weichaLots))}>
                    {m.weichaLots == null ? '—' : `${m.weichaLots > 0 ? '+' : ''}${fmtLots(m.weichaLots)}手`}
                  </b>
                </span>
              </span>
              <span className="text-faint">
                买五 <b className="font-medium text-up">{fmtLots(m.bidLots)}</b>
                <span className="mx-1">/</span>
                卖五 <b className="font-medium text-down">{fmtLots(m.askLots)}</b>
              </span>
            </div>
            <div className="flex h-[5px] w-full overflow-hidden rounded-[2px] bg-tile">
              {m.bidSharePct != null ? (
                <>
                  <div className="h-full bg-up/80" style={{width: `${m.bidSharePct}%`}} />
                  <div className="h-full bg-down/75" style={{width: `${100 - m.bidSharePct}%`}} />
                </>
              ) : (
                <div className="h-full w-full wb-hatch" />
              )}
            </div>
          </section>
        )}

        {/* 五档盘口（含估算挂单额列 + 最大压单/托单轻高亮） */}
        {ob.hasDepth ? (
          <section className="flex flex-col border-t border-row-line pt-1.5">
            <div className="grid flex-none grid-cols-[34px_minmax(0,1fr)_minmax(0,1.15fr)_58px] items-center gap-1.5 pb-1 text-[10.5px] text-faint @max-[290px]:grid-cols-[30px_minmax(52px,1fr)_minmax(44px,1fr)]">
              <span>档位</span>
              <span className="text-right">价格</span>
              <span className="text-right">手数</span>
              <span className="text-right @max-[290px]:hidden">挂单额</span>
            </div>

            {m.limitState === 'limit_up' ? (
              <div className="flex min-h-[48px] items-center justify-center rounded-[6px] bg-up-bg/45 text-[11.5px] font-medium text-up">
                卖一至卖五全空 · 涨停封板中
              </div>
            ) : (
              <div className="flex flex-col gap-0.5">
                {ob.asks.map(l => (
                  <DepthRow
                    key={l.label}
                    level={l}
                    digits={ob.digits}
                    rel={rel(l.price)}
                    maxLots={m.maxLots}
                    side="ask"
                    isWall={l.price != null && l.price === m.maxAskPrice && (l.volume ?? 0) > 0}
                  />
                ))}
              </div>
            )}

            <div className="my-1.5 flex-none border-t border-dashed border-line" aria-hidden />

            {m.limitState === 'limit_down' ? (
              <div className="flex min-h-[48px] items-center justify-center rounded-[6px] bg-down-bg/45 text-[11.5px] font-medium text-down">
                买一至买五全空 · 跌停封死中
              </div>
            ) : (
              <div className="flex flex-col gap-0.5">
                {ob.bids.map(l => (
                  <DepthRow
                    key={l.label}
                    level={l}
                    digits={ob.digits}
                    rel={rel(l.price)}
                    maxLots={m.maxLots}
                    side="bid"
                    isWall={l.price != null && l.price === m.maxBidPrice && (l.volume ?? 0) > 0}
                  />
                ))}
              </div>
            )}
          </section>
        ) : (
          <div className="rounded-[7px] bg-tile px-3 py-2 text-[12px] text-muted">
            该标的没有五档报价（指数或停牌）。
          </div>
        )}

        {/* 日内高低区间刻度条 + 均价/振幅/开高低量额 */}
        <section className="flex flex-col gap-2 border-t border-row-line pt-2">
          {m.pricePosPct != null && (
            <div className="flex flex-col gap-1">
              <div className="num flex flex-wrap items-baseline justify-between gap-x-2 text-[11px]">
                <span className="text-faint">
                  日内低 <b className={cn('font-medium', dirClass(rel(ob.low)))}>{fmtPrice(ob.low, ob.digits)}</b>
                </span>
                <span className="text-faint">
                  振幅 <b className="font-medium text-fg">{m.amplitudePct == null ? '—' : `${m.amplitudePct.toFixed(2)}%`}</b>
                </span>
                <span className="text-faint">
                  高 <b className={cn('font-medium', dirClass(rel(ob.high)))}>{fmtPrice(ob.high, ob.digits)}</b>
                </span>
              </div>
              <div className="relative h-[6px] w-full rounded-full bg-tile">
                <div
                  className="absolute inset-y-0 left-0 rounded-full bg-fg/18"
                  style={{width: `${m.pricePosPct}%`}}
                />
                {m.avgPosPct != null && (
                  <i
                    className="absolute top-[-2px] bottom-[-2px] w-[2px] -translate-x-1/2 bg-chart-avg"
                    style={{left: `${m.avgPosPct}%`}}
                    title={`当日均价 ${fmtPrice(m.avgPrice, ob.digits)}`}
                  />
                )}
                <i
                  className={cn(
                    'absolute top-1/2 size-[9px] -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-panel',
                    ob.pct != null && ob.pct > 0 ? 'bg-up' : ob.pct != null && ob.pct < 0 ? 'bg-down' : 'bg-fg',
                  )}
                  style={{left: `${m.pricePosPct}%`}}
                  title={`当前价 ${fmtPrice(ob.price, ob.digits)}`}
                />
              </div>
            </div>
          )}

          <dl className="grid grid-cols-2 gap-x-4 gap-y-0.5 text-[11.5px] @[520px]:grid-cols-3">
            <KvItem label="今开" value={fmtPrice(ob.open, ob.digits)} tone={dirClass(rel(ob.open))} />
            <KvItem label="昨收" value={fmtPrice(ob.preClose, ob.digits)} />
            <KvItem
              label="均价"
              value={
                m.avgPrice == null
                  ? '—'
                  : `${fmtPrice(m.avgPrice, ob.digits)}${m.vsAvgPct != null ? ` (${m.vsAvgPct >= 0 ? '+' : ''}${m.vsAvgPct.toFixed(1)}%)` : ''}`
              }
              tone={m.vsAvgPct != null ? dirClass(m.vsAvgPct) : undefined}
            />
            <KvItem label="成交额" value={fmtMoney(ob.amount)} />
            <KvItem label="成交量" value={ob.volume == null ? '—' : `${fmtHands(ob.volume)} 手`} />
            {m.pricePosPct == null && (
              <KvItem label="振幅" value={m.amplitudePct == null ? '—' : `${m.amplitudePct.toFixed(2)}%`} />
            )}
          </dl>

          {demoMode !== 'live' && (
            <div className="text-[11px] text-faint">
              当前为样板台合成的{demoMode === 'limit_up' ? '涨停封板' : '跌停封死'}盘口状态，用于验收封单额与空档表达。
            </div>
          )}
        </section>
      </div>
    </ScrollArea>
  )
}

function DepthRow({
  level,
  digits,
  rel,
  maxLots,
  side,
  isWall,
}: {
  level: Level
  digits: number
  rel: number | null
  maxLots: number
  side: 'ask' | 'bid'
  isWall: boolean
}) {
  const wPct = level.volume != null && maxLots > 0 ? Math.min(100, (level.volume / maxLots) * 100) : 0
  const amt = levelAmountYuan(level)
  return (
    <div className="grid min-h-[24px] max-h-[30px] grid-cols-[34px_minmax(0,1fr)_minmax(0,1.15fr)_58px] items-center gap-1.5 rounded-[4px] px-0.5 text-[12px] hover:bg-hover/65 @max-[290px]:grid-cols-[30px_minmax(52px,1fr)_minmax(44px,1fr)]">
      <span className="truncate text-[11px] text-muted">{level.label}</span>
      <span className={cn('num min-w-0 truncate text-right font-medium', dirClass(rel))}>
        {level.price == null ? '--' : fmtPrice(level.price, digits)}
      </span>
      <span className="num relative flex h-full min-w-0 items-center justify-end overflow-hidden pr-1">
        {wPct > 0 && (
          <i
            className={cn(
              'absolute top-[3px] right-0 bottom-[3px] rounded-[2px]',
              side === 'ask' ? 'bg-down' : 'bg-up',
              isWall ? 'opacity-28' : 'opacity-14',
            )}
            style={{width: `${wPct}%`}}
            aria-hidden
          />
        )}
        <span className={cn('relative', isWall ? 'font-semibold text-fg' : 'text-fg')}>
          {level.price == null ? '' : fmtLots(level.volume)}
        </span>
      </span>
      <span className="num text-right text-[11px] text-muted @max-[290px]:hidden">
        {level.price == null ? '' : fmtBookAmount(amt)}
      </span>
    </div>
  )
}

function KvItem({label, value, tone}: {label: string; value: string; tone?: string}) {
  return (
    <div className="flex items-baseline justify-between gap-2">
      <dt className="flex-none text-faint">{label}</dt>
      <dd className={cn('num truncate text-right font-medium text-fg', tone)}>{value}</dd>
    </div>
  )
}
