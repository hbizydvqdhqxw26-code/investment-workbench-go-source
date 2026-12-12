import {useEffect, useMemo, useState} from 'react'
import {FeedGate, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {app, panelLink, panelSector, panelSymbol} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {usePanelContainerSize} from '../../core/panelBox'
import {useStore} from '../../core/store'
import {cn} from '../../lib/cn'
import {asOfTextOrBlank, dirClass, fmtPct, fmtRate} from '../../lib/format'
import {useBoard, type BoardType} from '../board/projection'
import {StockLhbBadge, StockPoolBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6, lookupSectorCross} from '../crossContext/model'
import {useSectorCrossContext, useStockCrossContext} from '../crossContext/useCrossContext'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'
import {ScrollArea} from '../../ui/ScrollArea'
import {Segmented} from '../../ui/Segmented'
import {DivergingBar, MeterBar} from '../../views/Bars'
import {EmphasisLines} from '../../views/EmphasisLines'
import {finite} from '../../views/scale'
import {BoardFlowSeriesView} from './BoardFlowSeriesView'
import {
  buildBipolarBoards,
  buildFlowSignalBadges,
  signedYi,
  stockBattleTag,
  type EnrichedBoardFlowRow,
} from './derived'
import {emphasisCls, type FlowModel} from './flowLines'
import {barMax, boardFlowSelection, STOCK_SORTS, stockSortOf, type StockRow, type StockSort} from './model'
import {useFlowLines, useStock} from './projection'

// 资金流向（统一「资金流向」与「资金方向」两张视图）：
//  - 行业 / 概念：默认双极流向（主力净流入 Top 8 vs 净流出 Top 8，单行横排对齐 + 背离区分「跌而进」与「涨而出」），
//    可一键切换「盘中轨迹（5 分钟累计线族）」与「15 分热力矩阵」，顶部置顶拐头与连流信号；
//  - 个股：主力 vs 散户对垒定性（筹码集中 / 主力派发），支持一键筛「仅筹码集中」与跨源身份标；
//  - 板块看板内带 selection 参数时直出单板块当日分时资金序列（BoardFlowSeriesView）。

type ScopeTab = 'industry' | 'concept' | 'stock'
type BoardViewMode = 'bipolar' | 'lines' | 'heat'

const SCOPE_OPTIONS: readonly {value: ScopeTab; label: string}[] = [
  {value: 'industry', label: '行业'},
  {value: 'concept', label: '概念'},
  {value: 'stock', label: '个股'},
]

const VIEW_OPTIONS: readonly {value: BoardViewMode; label: string}[] = [
  {value: 'bipolar', label: '双极流向'},
  {value: 'lines', label: '盘中轨迹'},
  {value: 'heat', label: '15分热力'},
]

function scopeFromParams(params: Record<string, unknown> | undefined): ScopeTab {
  if (params?.tab === 'stock') return 'stock'
  if (params?.tab === 'concept' || params?.kind === 'concept') return 'concept'
  return 'industry'
}

function viewFromParams(params: Record<string, unknown> | undefined): BoardViewMode {
  if (params?.view === 'lines') return 'lines'
  if (params?.view === 'heat') return 'heat'
  return 'bipolar'
}

export function FundFlowView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const selection = boardFlowSelection(params)
  return selection ? <BoardFlowSeriesView {...selection} /> : <MarketFlowView panel={panel} params={params} />
}

function MarketFlowView({
  panel,
  params,
}: {
  panel: PanelProps['panel']
  params: PanelProps['panel']['params']
}) {
  const [scope, setScope] = useState<ScopeTab>(() => scopeFromParams(params))
  const [viewMode, setViewMode] = useState<BoardViewMode>(() => viewFromParams(params))
  const [stockSort, setStockSort] = useState<StockSort>(() => stockSortOf(params?.stock))
  const [onlyConcentrated, setOnlyConcentrated] = useState(false)
  const [hint, setHint] = useState<string | null>(null)
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)

  const link = panelLink(panel)
  const currentSector = useStore(app, s => panelSector(panel, s))
  const currentSymbol = useStore(app, s => (panelLink(panel) === 'none' ? null : panelSymbol(panel, s)?.code ?? null))

  const isBoard = scope === 'industry' || scope === 'concept'
  const boardType: BoardType = scope === 'concept' ? 'concept' : 'industry'

  const descFeed = useBoard(boardType, 'main', false, isBoard)
  const ascFeed = useBoard(boardType, 'main', true, isBoard && viewMode === 'bipolar')
  const linesFeed = useFlowLines(boardType, isBoard)
  const stockFeed = useStock(stockSort, scope === 'stock')

  const {sectorMap} = useSectorCrossContext(descFeed.data?.asOf)
  const {stockMap} = useStockCrossContext(descFeed.data?.asOf, scope === 'stock')

  useEffect(() => {
    if (!hint) return
    const t = setTimeout(() => setHint(null), 3500)
    return () => clearTimeout(t)
  }, [hint])

  function applyParams(patch: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...patch}})
  }

  function pickSector(code: string, name: string) {
    if (link === 'none') {
      setHint('本格未加入联动组，右键容器设联动组后可同步切换板块成分股')
      return
    }
    void execute('link.setSector', {link, panelId: panel.id, bk: code, name})
    setHint(`已联动至板块：${name} (${code})`)
  }

  function openBoard(code: string, name: string) {
    void execute('board.openContext', {bk: code, name, kind: boardType})
  }

  function pickStock(r: StockRow) {
    if (link === 'none') {
      setHint('本格未加入联动组，右键容器设联动组后可同步切换盘口与 K 线')
      return
    }
    void execute('link.setSymbol', {link, panelId: panel.id, code: r.code, name: r.name})
    setHint(`已联动至个股：${r.name} (${r.code})`)
  }

  const allQuoteRows = useMemo(
    () => [...(descFeed.data?.rows ?? []), ...(ascFeed.data?.rows ?? [])],
    [descFeed.data?.rows, ascFeed.data?.rows],
  )
  const signals = useMemo(
    () => (isBoard ? buildFlowSignalBadges(linesFeed.data, allQuoteRows, viewMode !== 'bipolar') : []),
    [isBoard, linesFeed.data, allQuoteRows, viewMode],
  )

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* 工具栏：左对象（行业/概念/个股），右视图切换或个股排序 */}
      <div className="flex flex-none flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-b border-row-line px-3 py-1.5">
        <Segmented
          ariaLabel="资金流向对象"
          value={scope}
          options={SCOPE_OPTIONS}
          onChange={next => {
            setScope(next)
            setHint(null)
            applyParams({tab: next, kind: next === 'concept' ? 'concept' : 'industry'})
          }}
        />
        {isBoard ? (
          <Segmented
            ariaLabel="板块资金视图"
            value={viewMode}
            options={VIEW_OPTIONS}
            onChange={next => {
              setViewMode(next)
              applyParams({view: next === 'bipolar' ? 'rank' : next})
            }}
          />
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              ariaLabel="个股资金排序"
              value={stockSort}
              options={STOCK_SORTS.map(s => ({value: s.key, label: s.label}))}
              onChange={next => {
                setStockSort(next)
                applyParams({stock: next})
              }}
            />
            <button
              type="button"
              aria-pressed={onlyConcentrated}
              onClick={() => setOnlyConcentrated(v => !v)}
              className={cn(
                'cursor-pointer rounded-ctl border px-2 py-1 text-[11px] leading-none',
                onlyConcentrated
                  ? 'border-up/40 bg-up-bg font-medium text-up'
                  : 'border-line bg-panel text-muted hover:bg-hover hover:text-fg',
              )}
              title="只看主力净流入且散户净流出（筹码集中）的标的"
            >
              仅筹码集中
            </button>
          </div>
        )}
      </div>

      {/* 板块信号带：拐头/背离用警示浅底，连日流入/流出用中性描边卡 + 语义方向字 */}
      {isBoard && signals.length > 0 && (
        <div className="flex flex-none flex-wrap items-center gap-1.5 border-b border-row-line bg-tile/25 px-3 py-1.5 text-[11px]">
          {signals.map(sig => {
            const suffix = sig.text.slice(sig.name.length).trim()
            return (
              <button
                key={sig.key}
                type="button"
                title={`${sig.detail} · 点击联动「${sig.name}」`}
                onClick={() => pickSector(sig.code, sig.name)}
                className={cn(
                  'inline-flex cursor-pointer items-baseline gap-1 rounded-[4px] px-1.5 py-0.5 leading-snug',
                  sig.tone === 'warn'
                    ? 'bg-warn-bg font-medium text-warn hover:brightness-95'
                    : 'border border-line bg-panel text-fg hover:bg-hover',
                )}
              >
                <span className={sig.tone === 'warn' ? undefined : 'font-medium text-fg'}>{sig.name}</span>
                {suffix && (
                  <span
                    className={cn(
                      sig.tone === 'warn'
                        ? 'text-warn'
                        : sig.tone === 'up'
                          ? 'font-medium text-up'
                          : 'font-medium text-down',
                    )}
                  >
                    {suffix}
                  </span>
                )}
              </button>
            )
          })}
        </div>
      )}

      {hint && (
        <div className="flex flex-none items-center justify-between bg-link-bg px-3 py-1 text-[11px] text-link">
          <span className="truncate">{hint}</span>
          <button type="button" className="ml-2 cursor-pointer text-faint hover:text-fg" onClick={() => setHint(null)}>关闭</button>
        </div>
      )}

      {/* 主体内容区 */}
      {isBoard && viewMode === 'bipolar' && (
        <FeedGate feed={descFeed} loading="正在取板块资金流向…">
          {dd => {
            const bipolar = buildBipolarBoards(dd.rows, ascFeed.data?.rows, 8)
            return (
              <>
                {ascFeed.error && (
                  <PanelStatusBar tone="partial">
                    流出一侧未更新：{ascFeed.error}
                  </PanelStatusBar>
                )}
                <ScrollArea>
                  <div className="grid min-h-full grid-cols-1 divide-y divide-row-line @[540px]:grid-cols-2 @[540px]:divide-x @[540px]:divide-y-0">
                    <BoardSideColumn
                      title={`主力净流入 Top ${bipolar.inflow.length}`}
                      sumText={`合计 ${signedYi(bipolar.inflowSum)}`}
                      side="in"
                      rows={bipolar.inflow}
                      maxAbs={bipolar.maxAbs}
                      activeBk={currentSector?.bk ?? null}
                      sectorMap={sectorMap}
                      emptyText="当前没有主力净流入的板块"
                      onPick={pickSector}
                      onOpen={openBoard}
                    />
                    <BoardSideColumn
                      title={`主力净流出 Top ${bipolar.outflow.length}`}
                      sumText={`合计 ${signedYi(bipolar.outflowSum)}`}
                      side="out"
                      rows={bipolar.outflow}
                      maxAbs={bipolar.maxAbs}
                      activeBk={currentSector?.bk ?? null}
                      sectorMap={sectorMap}
                      emptyText={ascFeed.data ? '当前没有主力净流出的板块' : '流出一侧加载中…'}
                      onPick={pickSector}
                      onOpen={openBoard}
                    />
                  </div>
                </ScrollArea>
                <PanelFoot
                  left={`${boardType === 'concept' ? '概念' : '行业'}双极 · 背离 ${bipolar.divCount} 项`}
                  right={`${dd.provider ?? '东财板块'} · ${asOfTextOrBlank(dd.asOf, descFeed.fetchedAt) || '—'}`}
                />
              </>
            )
          }}
        </FeedGate>
      )}

      {isBoard && viewMode !== 'bipolar' && (
        <FeedGate feed={linesFeed} loading="正在取盘中资金轨迹…">
          {m => (
            <>
              <FlowLinesBody
                model={m}
                view={viewMode}
                onPick={code => {
                  const b = m.boards.find(x => x.code === code)
                  pickSector(code, b?.name ?? code)
                }}
                onOpen={code => {
                  const b = m.boards.find(x => x.code === code)
                  openBoard(code, b?.name ?? '')
                }}
              />
              <PanelFoot
                left={`${boardType === 'concept' ? '概念' : '行业'} ${m.boards.length} 板块 · ${viewMode === 'lines' ? '5 分钟累计' : '15 分钟增量'}`}
                right={m.asOf ?? (m.date || '—')}
              />
            </>
          )}
        </FeedGate>
      )}

      {scope === 'stock' && (
        <FeedGate feed={stockFeed} loading="正在取个股资金排行…">
          {sd => {
            const allRows = sd.rows
            const concCount = allRows.filter(r => stockBattleTag(r) === '筹码集中').length
            const distCount = allRows.filter(r => stockBattleTag(r) === '主力派发').length
            const shown = onlyConcentrated ? allRows.filter(r => stockBattleTag(r) === '筹码集中') : allRows
            const valOf = (r: StockRow): number | null =>
              stockSort === 'ratioamount' ? r.netPct : stockSort === 'r0_net' ? r.mainNet : stockSort === 'r3_net' ? r.retailNet : r.netAmount
            const vals = shown.map(valOf).filter((v): v is number => v != null && Number.isFinite(v))
            const hasBothSigns = vals.some(v => v > 0) && vals.some(v => v < 0)
            const maxAbs = barMax(vals)
            const sortLabel = STOCK_SORTS.find(s => s.key === stockSort)?.label ?? '净流入额'

            return (
              <>
                <div className="num flex flex-none flex-wrap items-center justify-between gap-2 border-b border-row-line bg-tile/35 px-3 py-1 text-[11px] text-muted">
                  <span>
                    主力vs散户：筹码集中 <b className="font-medium text-up">{concCount}</b>
                    <span className="mx-1.5 text-faint">·</span>
                    主力派发 <b className="font-medium text-down">{distCount}</b>
                  </span>
                  <span className="text-faint">点击个股联动同组盘口</span>
                </div>
                {shown.length === 0 ? (
                  <PanelEmpty>{onlyConcentrated ? '当前榜单暂无「主力买+散户卖」标的' : '暂无个股资金记录'}</PanelEmpty>
                ) : (
                  <ScrollArea>
                    <div className="sticky top-0 z-(--z-sticky) grid grid-cols-[minmax(124px,1.25fr)_minmax(0,1fr)_72px_58px_62px] items-center gap-2 border-b border-row-line bg-panel px-3 py-1 text-[10.5px] text-faint @max-[440px]:grid-cols-[minmax(112px,1.3fr)_minmax(0,1fr)_70px_54px]">
                      <span>股票 · 身份</span>
                      <span>资金强度</span>
                      <span className="text-right">{sortLabel}</span>
                      <span className="text-right">涨幅</span>
                      <span className="text-right @max-[440px]:hidden">博弈定性</span>
                    </div>
                    {shown.slice(0, 40).map(r => {
                      const metric = valOf(r)
                      const cross = stockMap.get(bareCode6(r.code))
                      const battle = stockBattleTag(r)
                      const active = !!currentSymbol && currentSymbol.toLowerCase() === r.code.toLowerCase()
                      return (
                        <div
                          key={r.code}
                          role="button"
                          tabIndex={0}
                          data-superchart-code={r.code}
                          data-superchart-name={r.name}
                          onClick={() => pickStock(r)}
                          onContextMenu={e => {
                            e.preventDefault()
                            e.stopPropagation()
                            setMenu({code: r.code, name: r.name, x: e.clientX, y: e.clientY})
                          }}
                          onKeyDown={e => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              pickStock(r)
                            }
                          }}
                          title={`现价 ${r.price ?? '—'} · 成交额 ${signedYi(r.amount)} · 主力 ${signedYi(r.mainNet)} · 散户 ${signedYi(r.retailNet)}`}
                          className={cn(
                            'grid h-[29px] w-full cursor-pointer grid-cols-[minmax(124px,1.25fr)_minmax(0,1fr)_72px_58px_62px] items-center gap-2 border-b border-row-line/60 px-3 text-left text-[11.5px] last:border-b-0 hover:bg-hover focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-accent @max-[440px]:grid-cols-[minmax(112px,1.3fr)_minmax(0,1fr)_70px_54px]',
                            active && 'bg-row-on shadow-[inset_0_1px_0_var(--sel-line),inset_0_-1px_0_var(--sel-line)]',
                          )}
                        >
                          <span className="flex min-w-0 items-center gap-1">
                            <StockWatchStar profile={cross} />
                            <span className="truncate font-medium text-fg">{r.name}</span>
                            <StockPoolBadge pool={cross?.pool} stockName={r.name} />
                            <StockLhbBadge lhb={cross?.lhb} stockName={r.name} compact />
                          </span>
                          {hasBothSigns ? (
                            <DivergingBar
                              className="h-[6px] w-full rounded-[2px]"
                              trackClass="bg-tile"
                              value={metric}
                              maxAbs={maxAbs}
                              posClass="bg-up/75"
                              negClass="bg-down/75"
                            />
                          ) : (
                            <MeterBar
                              className="h-[6px] w-full rounded-[2px]"
                              trackClass="bg-tile"
                              value={metric == null ? null : Math.abs(metric)}
                              max={maxAbs}
                              minVisible={3}
                              fillClass={metric != null && metric < 0 ? 'bg-down/75' : 'bg-up/75'}
                            />
                          )}
                          <span className={cn('num text-right font-medium', dirClass(metric))}>
                            {stockSort === 'ratioamount' ? fmtRate(metric) : signedYi(metric)}
                          </span>
                          <span className={cn('num text-right', dirClass(r.changePct))}>
                            {fmtPct(r.changePct)}
                          </span>
                          <span className="text-right @max-[440px]:hidden">
                            {battle ? (
                              <span
                                className={cn(
                                  'inline-block rounded-[3px] px-1 py-px text-[10px] leading-tight font-medium',
                                  battle === '筹码集中'
                                    ? 'bg-up-bg text-up'
                                    : battle === '主力派发'
                                      ? 'bg-down-bg text-down'
                                      : 'bg-tile text-muted',
                                )}
                              >
                                {battle}
                              </span>
                            ) : (
                              <span className="text-faint">—</span>
                            )}
                          </span>
                        </div>
                      )
                    })}
                  </ScrollArea>
                )}
                <PanelFoot
                  left={`个股 ${shown.length} 只 · 按${sortLabel}`}
                  right="新浪个股资金流"
                />
              </>
            )
          }}
        </FeedGate>
      )}

      <span
        className="sr-only"
        data-ff-tab={scope}
        data-ff-sort={scope === 'stock' ? stockSort : viewMode}
        data-ff-sector={currentSector?.bk ?? ''}
      />
      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
    </div>
  )
}

function BoardSideColumn({
  title,
  sumText,
  side,
  rows,
  maxAbs,
  activeBk,
  sectorMap,
  emptyText,
  onPick,
  onOpen,
}: {
  title: string
  sumText: string
  side: 'in' | 'out'
  rows: readonly EnrichedBoardFlowRow[]
  maxAbs: number
  activeBk: string | null
  sectorMap: ReturnType<typeof useSectorCrossContext>['sectorMap']
  emptyText: string
  onPick: (code: string, name: string) => void
  onOpen: (code: string, name: string) => void
}) {
  return (
    <section className="@container flex min-h-full min-w-0 flex-col">
      <div className="sticky top-0 z-(--z-sticky) grid flex-none grid-cols-[minmax(0,1.2fr)_minmax(64px,1fr)_68px_54px] items-center gap-2 border-b border-row-line bg-panel px-3 py-1.5 text-[11px] text-faint @max-[360px]:grid-cols-[minmax(0,1fr)_66px_50px]">
        <span className={cn('truncate font-semibold', side === 'in' ? 'text-up' : 'text-down')}>{title}</span>
        <span className="truncate text-right @max-[360px]:hidden">资金强度</span>
        <span className="num text-right">{sumText.replace(/^合计\s*/, '')}</span>
        <span className="text-right">涨幅</span>
      </div>
      {rows.length === 0 ? (
        <div className="px-3 py-6 text-center text-[11.5px] text-faint">{emptyText}</div>
      ) : (
        <div className="flex flex-1 flex-col">
          {rows.map(r => {
            const cross = lookupSectorCross(sectorMap, r.name)
            const active = activeBk === r.code
            const hoverFacts = [
              `单击联动成分股 · 双击打开「${r.name}」板块看板`,
              `主力净额 ${signedYi(r.mainNet)}${r.superLargeNet != null ? ` · 超大单 ${signedYi(r.superLargeNet)}` : ''}`,
              r.upCount != null && r.downCount != null ? `涨 ${r.upCount} / 跌 ${r.downCount}` : '',
              r.leader ? `领涨 ${r.leader} ${fmtPct(r.leaderPct)}` : '',
              r.flag ? `背离提示：${r.flag}` : '',
            ].filter(Boolean).join('\n')
            return (
              <button
                key={r.code}
                type="button"
                onClick={() => onPick(r.code, r.name)}
                onDoubleClick={() => onOpen(r.code, r.name)}
                title={hoverFacts}
                className={cn(
                  'grid min-h-[32px] max-h-[44px] w-full flex-1 cursor-pointer grid-cols-[minmax(0,1.2fr)_minmax(64px,1fr)_68px_54px] items-center gap-2 border-b border-row-line/55 px-3 text-left last:border-b-0 hover:bg-hover @max-[360px]:grid-cols-[minmax(0,1fr)_66px_50px]',
                  active && 'bg-row-on shadow-[inset_0_1px_0_var(--sel-line),inset_0_-1px_0_var(--sel-line)]',
                )}
              >
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className={cn('truncate text-[12px] text-fg', active ? 'font-semibold' : 'font-medium')}>{r.name}</span>
                  {r.flag ? (
                    <span
                      title={r.flag}
                      className={cn(
                        'flex-none rounded-[3px] px-1.5 py-px text-[10.5px] leading-tight font-medium',
                        r.flag === '涨而资金出' ? 'bg-warn-bg text-warn' : 'bg-up-bg text-up',
                      )}
                    >
                      {r.flag === '涨而资金出' ? '涨而出' : '跌而进'}
                    </span>
                  ) : cross && cross.ztCount > 0 ? (
                    <span className="num flex-none rounded-[3px] bg-tile px-1 py-px text-[10px] leading-tight text-muted @max-[420px]:hidden">
                      {cross.maxBoard && cross.maxBoard >= 2 ? `${cross.maxBoard}板` : `${cross.ztCount}停`}
                    </span>
                  ) : null}
                </span>

                <div className="@max-[360px]:hidden">
                  <MeterBar
                    className="h-[5px] w-full rounded-[2px]"
                    trackClass="bg-row-line/60"
                    value={Math.abs(r.mainNet)}
                    max={maxAbs}
                    minVisible={5}
                    fillClass={side === 'in' ? 'bg-up/72' : 'bg-down/72'}
                  />
                </div>

                <span className={cn('num text-right text-[12px] font-semibold', side === 'in' ? 'text-up' : 'text-down')}>
                  {signedYi(r.mainNet)}
                </span>

                <span className={cn('num text-right text-[11.5px]', dirClass(r.changePct))}>
                  {fmtPct(r.changePct)}
                </span>
              </button>
            )
          })}
        </div>
      )}
    </section>
  )
}

function FlowLinesBody({
  model,
  view,
  onPick,
  onOpen,
}: {
  model: FlowModel
  view: 'lines' | 'heat'
  onPick: (code: string) => void
  onOpen: (code: string) => void
}) {
  const panelBox = usePanelContainerSize()
  // 工具栏单行 39px（26px Segmented + 12px padding + 1px 边线），PanelFoot 28px。
  const size = panelBox.w > 0
    ? {w: panelBox.w, h: Math.max(0, panelBox.h - 39 - 28)}
    : {w: 640, h: 320}

  if (!model.boards.length) {
    return <PanelEmpty>{model.note ?? '本机还没有盘中资金轨迹快照（盘中每 5 分钟留存）'}</PanelEmpty>
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {view === 'lines' ? (
        <div className="flex min-h-0 flex-1 flex-col justify-between gap-1.5 px-3 py-2">
          <EmphasisLines
            height={Math.max(160, size.h - 38)}
            lines={model.boards.map(b => ({key: b.code, label: b.name, points: b.points, cls: emphasisCls(b)}))}
            format={signedYi}
            onPick={onPick}
            onOpen={onOpen}
          />
          <p className="flex-none text-[10.5px] leading-tight text-faint">
            流入/流出各前 8 板块 5 分钟主力累计线；红绿为前 3 名，单击联动板块、双击打开板块看板
          </p>
        </div>
      ) : (
        <FluidHeatGrid
          model={model}
          containerW={size.w}
          containerH={size.h}
          onPick={onPick}
          onOpen={onOpen}
        />
      )}
    </div>
  )
}

function FluidHeatGrid({
  model,
  containerW,
  containerH,
  onPick,
  onOpen,
}: {
  model: FlowModel
  containerW: number
  containerH: number
  onPick: (code: string) => void
  onOpen: (code: string) => void
}) {
  const cols = model.heatCols
  const rows = model.boards
  const maxVal = useMemo(
    () => Math.max(0, ...rows.flatMap(r => r.deltas.map(v => Math.abs(finite(v) ?? 0)))),
    [rows],
  )
  const showTotal = containerW >= 460
  const showMidTicks = containerW >= 660 && cols.length >= 9
  const firstOutIdx = rows.findIndex(r => r.side === 'out')

  const chromeH = 44
  const minRowH = 16
  const needScroll = rows.length * (minRowH + 2) + chromeH > containerH
  const labelCol = containerW < 360 ? '62px' : 'minmax(68px, 12%)'
  const gridCols = showTotal
    ? `${labelCol} repeat(${Math.max(1, cols.length)}, minmax(0, 1fr)) 54px`
    : `${labelCol} repeat(${Math.max(1, cols.length)}, minmax(0, 1fr))`
  const axisCols = showTotal ? `${labelCol} 1fr 54px` : `${labelCol} 1fr`

  const ticks = useMemo(() => {
    if (!cols.length) return []
    if (showMidTicks) {
      const n = cols.length - 1
      return [cols[0], cols[Math.round(n * 0.25)], cols[Math.round(n * 0.5)], cols[Math.round(n * 0.75)], cols[n]]
    }
    return cols.length > 2
      ? [cols[0], cols[Math.floor((cols.length - 1) / 2)], cols[cols.length - 1]]
      : [cols[0], ...(cols.length > 1 ? [cols[cols.length - 1]] : [])]
  }, [cols, showMidTicks])

  const content = (
    <div className={cn('flex w-full flex-col gap-1.5 px-3 py-2', !needScroll && 'h-full')}>
      <div className="flex min-h-0 flex-1 flex-col gap-[2px]">
        {rows.map((r, rowIdx) => {
          const splitBefore = firstOutIdx > 0 && rowIdx === firstOutIdx
          return (
            <div
              key={r.code}
              className={cn(
                'grid min-h-[16px] max-h-[34px] flex-1 items-center gap-[2px]',
                splitBefore && 'mt-1 border-t border-row-line/60 pt-1',
              )}
              style={{gridTemplateColumns: gridCols}}
            >
              <button
                type="button"
                className="flex min-w-0 cursor-pointer items-center gap-1 pr-1 text-left text-[11px] leading-none hover:underline"
                onClick={() => onPick(r.code)}
                onDoubleClick={() => onOpen(r.code)}
                title={`${r.name} · 累计 ${signedYi(r.last)} · 单击联动、双击看板`}
              >
                <span className="min-w-0 truncate text-fg">{r.name}</span>
                {r.turn && (
                  <span
                    className="flex-none text-[10px] font-medium text-warn"
                    title="最近 15 分钟的方向与前两段相反"
                  >
                    {r.turn === 'down' ? '拐' : '回'}
                  </span>
                )}
              </button>
              {cols.map((c, i) => {
                const v = finite(r.deltas[i])
                const title = `${r.name} ${c} ${v == null ? '无数据' : signedYi(v)}`
                if (v == null) {
                  return <span key={i} className="block h-full min-h-[14px] rounded-[2px] wb-hatch" title={title} />
                }
                const a = maxVal > 0 ? Math.abs(v) / maxVal : 0
                return (
                  <span
                    key={i}
                    className={cn('block h-full min-h-[14px] rounded-[2px]', v > 0 ? 'bg-up' : v < 0 ? 'bg-down' : 'bg-line')}
                    style={v === 0 ? undefined : {opacity: 0.14 + a * 0.86}}
                    title={title}
                  />
                )
              })}
              {showTotal && (
                <span className={cn('num pl-1 text-right text-[10.5px] leading-none font-medium', dirClass(r.last))}>
                  {signedYi(r.last)}
                </span>
              )}
            </div>
          )
        })}
      </div>

      <div className="flex flex-none flex-col gap-1">
        <div className="grid text-[10px] leading-none text-faint" style={{gridTemplateColumns: axisCols}} aria-hidden>
          <span />
          <span className="num flex justify-between">
            {ticks.map((t, idx) => (
              <span key={`${t}-${idx}`}>{t}</span>
            ))}
          </span>
          {showTotal && <span className="text-right">累计</span>}
        </div>
        <p className="truncate text-[10.5px] leading-tight text-faint">
          每格为 15 分钟主力净额增量，斜纹表示缺快照；单击联动板块、双击打开板块看板
        </p>
      </div>
    </div>
  )

  return needScroll ? <ScrollArea>{content}</ScrollArea> : content
}
