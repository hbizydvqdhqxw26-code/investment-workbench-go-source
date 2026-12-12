import {useCallback, useEffect, useId, useMemo, useRef, useState} from 'react'
import {app, panelLink, panelSector} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {InlineCitation} from '../../ui/HoverCard'
import {ScrollArea} from '../../ui/ScrollArea'
import {Segmented, SegmentedPanels} from '../../ui/Segmented'
import {SelectMenu} from '../../ui/SelectMenu'
import {PanelToolbar, ToolbarButton} from '../../ui/Toolbar'
import {dirClass, fmtPct, footProvenance, normalizeCode, shortDate} from '../../lib/format'
import {cn} from '../../lib/cn'
import {dynamicBoardsStore, openBoardInScreener, refreshDynamicBoards} from '../screener/store'
import {formatYi} from '../screener/model'
import {
  BOARD_TABS, boardAsOf, bkDict, defaultBoardType, defaultTab, hmText, lookupBk,
  useBoard, useBoardAnchors, type AnchorRow, type BoardData, type BoardRow, type BoardTab, type BoardType,
} from './projection'
import {SectorCrossPills} from '../crossContext/CrossBadges'
import {lookupSectorCross} from '../crossContext/model'
import {useSectorCrossContext} from '../crossContext/useCrossContext'
import {BoardDetailTable} from './BoardDetailTable'
import {BoardRelationshipChart} from './BoardRelationshipChart'
import {showBoardRelationship} from './relationship'
import {BoardRankUnavailable} from './rankPacket'
import {useTaxonomy} from './taxonomy'
import {expandedOf, levelOf, viewRows, type LevelFilter} from './tree'

// 板块（行业/概念 × 排行/资金/异动）：
//   - 默认展示「关系」象限气泡（涨幅 × 主力净占比 + 四象限标注 + 代表板块贴名），「明细」保留全量表格；
//   - 行业层级在宽屏保留一键分段（全部 / 一级 / 二级 / 三级），仅在窄宽折叠进菜单，零退化；
//   - 明细表直接点击「涨幅 / 主力净额」表头切换方向；关系图合并为单行聚焦控制条并撑满面板可用高度。

const LEVEL_SEG_OPTIONS: readonly {value: string; label: string}[] = [
  {value: '0', label: '全部'},
  {value: '1', label: '一级'},
  {value: '2', label: '二级'},
  {value: '3', label: '三级'},
]
const LEVEL_MENU_OPTIONS: {value: string; label: string}[] = [
  {value: '0', label: '全部层级'},
  {value: '1', label: '一级行业'},
  {value: '2', label: '二级行业'},
  {value: '3', label: '三级行业'},
]
const LEVEL_LABEL: Record<number, string> = {0: '全部', 1: '一级', 2: '二级', 3: '三级'}
const BOARD_TAB_OPTIONS = BOARD_TABS.map(t => ({value: t.key, label: t.label}))

export function BoardView({panel}: PanelProps) {
  const tabsId = useId()
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const tab = defaultTab(params?.tab)
  const board = defaultBoardType(params?.board)
  const rankAsc = !!params?.rankAsc
  const fundOut = !!params?.fundOut
  const link = panelLink(panel)
  const sector = useStore(app, s => panelSector(panel, s))

  const rankFeed = useBoard(board, 'change', rankAsc, tab === 'rank')
  const fundFeed = useBoard(board, 'main', fundOut, tab === 'fund')
  const anchorFeed = useBoardAnchors(tab === 'move')
  const dynState = useStore(dynamicBoardsStore, s => s)

  useEffect(() => {
    if (tab === 'dynamic' && !dynState.summaryLoading) {
      void refreshDynamicBoards(true)
    }
  }, [tab]) // eslint-disable-line react-hooks/exhaustive-deps

  const [hint, setHint] = useState<string | null>(null)
  const hintTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const [dict, setDict] = useState<Record<string, string> | null>(null)

  useEffect(() => () => { if (hintTimer.current) clearTimeout(hintTimer.current) }, [])
  useEffect(() => {
    if (tab !== 'move' || dict) return
    let dead = false
    bkDict().then(m => { if (!dead) setDict(m) }).catch(() => { if (!dead) setDict({}) })
    return () => { dead = true }
  }, [tab, dict])

  function say(msg: string) {
    setHint(msg)
    if (hintTimer.current) clearTimeout(hintTimer.current)
    hintTimer.current = setTimeout(() => setHint(null), 4000)
  }

  function apply(patch: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...patch}})
  }

  function setTab(k: BoardTab) {
    if (k === tab) return
    setHint(null)
    apply({tab: k})
  }

  function setBoard(b: BoardType) {
    if (b === board) return
    apply({board: b})
  }

  function toggleSort() {
    apply(tab === 'fund' ? {fundOut: !fundOut} : {rankAsc: !rankAsc})
  }

  function pickSector(code: string, name: string) {
    if (link === 'none') { say('本格未加入联动组，先右键容器设一个联动组'); return }
    void execute('link.setSector', {link, panelId: panel.id, bk: code, name})
  }

  function openContext(code: string, name: string) {
    void execute('board.openContext', {bk: code, name, kind: board})
  }

  async function openAnchorContext(a: AnchorRow) {
    const m = dict ?? await bkDict().catch(() => ({} as Record<string, string>))
    const bk = lookupBk(m, a.name)
    if (!bk) { say(`东财没有与「${a.name}」同名的板块，打不开板块看板`); return }
    openContext(bk, a.name)
  }

  async function pickAnchor(a: AnchorRow) {
    if (link === 'none') { say('本格未加入联动组，先右键容器设一个联动组'); return }
    const m = dict ?? await bkDict().catch(() => ({} as Record<string, string>))
    const bk = lookupBk(m, a.name)
    if (!bk) { say(`东财没有与「${a.name}」同名的板块，无法列成分股`); return }
    void execute('link.setSector', {link, panelId: panel.id, bk, name: a.name})
  }

  const boardLabel = board === 'concept' ? '概念' : '行业'
  const feed = tab === 'fund' ? fundFeed : rankFeed
  const data: BoardData | null = feed.data
  const relation = showBoardRelationship(params?.display, data?.rows ?? [])
  const rankSource = feed.errorCause instanceof BoardRankUnavailable ? feed.errorCause.source : data
  const asc = tab === 'fund' ? fundOut : rankAsc

  const showTax = tab !== 'move' && tab !== 'dynamic' && board === 'industry'
  const tax = useTaxonomy()
  const showLevels = showTax && tax.status === 'ready'
  const level: LevelFilter = showLevels ? levelOf(params?.level) : 0
  const expanded = useMemo(() => expandedOf(params?.expanded), [params?.expanded])
  const view = useMemo(() => viewRows<BoardRow>(data?.rows ?? [], tax.tree, level, expanded), [data, tax.tree, level, expanded])
  const {sectorMap} = useSectorCrossContext(tab === 'move' ? anchorFeed.asOf : data?.asOf)
  const pointDetail = useCallback((name: string) => {
    const sector = lookupSectorCross(sectorMap, name)
    return {
      ztCount: sector?.ztCount ?? 0,
      maxBoard: sector?.maxBoard ?? null,
      pulseText: sector?.pulse ? `${sector.pulse.hm}${sector.pulse.dir === 'down' ? '↓' : '↑'}` : null,
    }
  }, [sectorMap])

  function setLevel(v: LevelFilter) {
    if (v === level) return
    apply({level: v})
  }

  function toggleExpand(code: string) {
    const next = expanded.includes(code) ? expanded.filter(x => x !== code) : [...expanded, code]
    apply({expanded: next})
  }

  const stamp = data?.asOf ? boardAsOf(data.asOf) : null
  const anchorStamp = anchorFeed.data?.length ? (shortDate(anchorFeed.asOf) || null) : null
  const taxTip = `目录 ${tax.nodes} 个节点${tax.builtAt ? ` · 建于 ${tax.builtAt}` : ''}`

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <PanelToolbar className="justify-between gap-y-1">
        <div className="flex flex-wrap items-center gap-1.5">
          <Segmented
            ariaLabel="板块页签"
            role="tablist"
            tabsId={tabsId}
            value={tab}
            options={BOARD_TAB_OPTIONS}
            onChange={setTab}
          />
          {tab !== 'move' && tab !== 'dynamic' && (
            <Segmented
              ariaLabel="行业或概念"
              role="group"
              value={board}
              options={[
                {value: 'industry', label: '行业'},
                {value: 'concept', label: '概念'},
              ]}
              onChange={setBoard}
            />
          )}
          {showLevels && (
            <>
              <div className="hidden @min-[540px]:inline-flex" title={taxTip}>
                <Segmented
                  ariaLabel="板块层级"
                  role="group"
                  value={String(level)}
                  options={LEVEL_SEG_OPTIONS}
                  onChange={v => setLevel(levelOf(v))}
                />
              </div>
              <div className="inline-flex @min-[540px]:hidden">
                <SelectMenu
                  ariaLabel="板块层级"
                  variant="quiet"
                  value={String(level)}
                  menuMinWidth={136}
                  options={LEVEL_MENU_OPTIONS}
                  onChange={v => setLevel(levelOf(v))}
                  title={taxTip}
                />
              </div>
            </>
          )}
        </div>

        {tab === 'dynamic' ? (
          <div className="flex items-center gap-1">
            <ToolbarButton variant="quiet" onClick={() => void refreshDynamicBoards(true)}>
              {dynState.summaryLoading ? '刷新中…' : '刷新'}
            </ToolbarButton>
            <ToolbarButton
              variant="subtle"
              onClick={() => {
                openBoardInScreener(null)
                void execute('nav.go', {page: 'screener'})
              }}
            >
              + 新建动态板块
            </ToolbarButton>
          </div>
        ) : tab !== 'move' && (
          <Segmented
            ariaLabel="板块展示方式"
            role="group"
            value={relation ? 'relationship' : 'table'}
            options={[
              {value: 'relationship', label: '关系'},
              {value: 'table', label: '明细'},
            ]}
            onChange={mode => apply({display: mode})}
          />
        )}
      </PanelToolbar>

      <SegmentedPanels tabsId={tabsId} value={tab} options={BOARD_TAB_OPTIONS} className="flex min-h-0 flex-1 flex-col">{tab === 'dynamic' ? (
        <ScrollArea className="min-h-0 flex-1">
          {dynState.summaryLoading && dynState.summaries.length === 0 ? (
            <PanelEmpty>正在计算全部动态板块实时表现…</PanelEmpty>
          ) : dynState.summaries.length === 0 ? (
            <PanelEmpty>暂无动态板块，点右上角「+ 新建动态板块」在选股器中创建。</PanelEmpty>
          ) : (
            <table className="tbl w-full">
              <thead className="sticky top-0 z-(--z-sticky) bg-panel">
                <tr>
                  <th className="text-left">动态板块</th>
                  <th className="text-right">家数</th>
                  <th className="text-right">平均涨幅</th>
                  <th className="text-right">涨/跌/涨停</th>
                  <th className="text-right">总成交额</th>
                  <th className="text-left">领涨股</th>
                </tr>
              </thead>
              <tbody>
                {dynState.summaries.map(item => {
                  const spec = dynState.specs.find(s => s.id === item.id) ?? null
                  return (
                    <tr
                      key={item.id}
                      title="单击：在选股器中查看全部成分股并编辑条件"
                      onClick={() => {
                        openBoardInScreener(spec)
                        void execute('nav.go', {page: 'screener'})
                      }}
                    >
                      <td className="text-left">
                        <div className="font-medium text-fg">{item.name}</div>
                        {item.description && <div className="max-w-[220px] truncate text-[10.5px] text-faint">{item.description}</div>}
                      </td>
                      <td className="num text-right">{item.matchedCount}</td>
                      <td className={cn('num text-right font-medium', item.avgChangePct != null ? dirClass(item.avgChangePct) : 'text-faint')}>
                        {item.avgChangePct != null ? fmtPct(item.avgChangePct) : '—'}
                      </td>
                      <td className="num text-right text-[11px]">
                        <span className="text-up">{item.upCount}</span>
                        <span className="text-faint">/</span>
                        <span className="text-down">{item.downCount}</span>
                        <span className="text-faint">/</span>
                        <span className="text-up">{item.limitUpCount}</span>
                      </td>
                      <td className="num text-right">{formatYi(item.totalAmount)}</td>
                      <td className="text-left">
                        {item.leaderName ? (
                          <button
                            type="button"
                            onClick={e => {
                              e.stopPropagation()
                              if (item.leaderCode && link !== 'none') {
                                void execute('link.setSymbol', {link, panelId: panel.id, code: normalizeCode(item.leaderCode), name: item.leaderName})
                              }
                            }}
                            className="inline-flex items-center gap-1 hover:text-accent"
                            title="点击联动领涨股到同组图表"
                          >
                            <span>{item.leaderName}</span>
                            {item.leaderChangePct != null && (
                              <span className={cn('num text-[11px]', dirClass(item.leaderChangePct))}>
                                {fmtPct(item.leaderChangePct)}
                              </span>
                            )}
                          </button>
                        ) : '—'}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
        </ScrollArea>
      ) : tab !== 'move' ? (
        <FeedGate feed={feed} loading="正在读取板块榜单…" showPartial>
          {d => (
            relation && d.rows.length > 0 ? (
              <BoardRelationshipChart
                rows={view.rows}
                selected={sector?.bk ?? ''}
                onSelect={pickSector}
                onOpen={openContext}
                pointDetail={pointDetail}
                fill
                toolbar={
                  d.total != null && d.total > d.rows.length ? (
                    <ToolbarButton variant="quiet" onClick={toggleSort} title="板块总数超出单页上限，点击切换前/后 100 样本">
                      {tab === 'fund'
                        ? (fundOut ? '流出前100' : '流入前100')
                        : (rankAsc ? '领跌前100' : '领涨前100')}
                    </ToolbarButton>
                  ) : undefined
                }
              />
            ) : d.rows.length === 0 ? (
              <PanelEmpty>源已响应，当前没有取到板块数据。</PanelEmpty>
            ) : (
              <BoardDetailTable
                rows={view.rows}
                mode={tab}
                title={boardLabel}
                sort={{ascending: asc, onToggle: toggleSort}}
                hierarchy={showTax ? {onToggle: toggleExpand} : undefined}
                selected={sector?.bk}
                onSelect={pickSector}
                onOpen={openContext}
                rowSuffix={name => <SectorCrossPills sector={lookupSectorCross(sectorMap, name)} sectorName={name} />}
                fill
              />
            )
          )}
        </FeedGate>
      ) : (
        <FeedGate feed={anchorFeed} loading="正在读取盘面板块异动…">
          {list => (
            <ScrollArea className="py-1">
              {list.length === 0 ? (
                <PanelEmpty>今天还没有板块异动记录。</PanelEmpty>
              ) : (
                list.map(a => {
                  const bk = dict ? lookupBk(dict, a.name) : ''
                  const unmapped = !!dict && !bk
                  return (
                    <div
                      key={a.id}
                      role="button"
                      tabIndex={0}
                      title={unmapped ? '东财没有同名板块，只能看时间线' : `点击：成分股与同组图表切到「${a.name}」\n双击：打开板块看板`}
                      onClick={() => void pickAnchor(a)}
                      onDoubleClick={() => { if (!unmapped) void openAnchorContext(a) }}
                      onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void pickAnchor(a) } }}
                      className={cn(
                        'flex items-center gap-2 px-3.5 py-1.5 text-[12.5px] transition-colors hover:bg-hover',
                        unmapped ? 'cursor-default opacity-[.72]' : 'cursor-pointer',
                      )}
                    >
                      <span className="num flex-none text-[11px] text-faint">{hmText(a.time)}</span>
                      <span className={cn('flex-none text-[11.5px] font-semibold', a.dir === 'down' ? 'text-down' : 'text-up')}>{a.dir === 'down' ? '↓' : '↑' /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}</span>
                      <span className="min-w-0 truncate font-medium">{a.name}</span>
                      <SectorCrossPills sector={lookupSectorCross(sectorMap, a.name)} sectorName={a.name} showPulse={false} />
                      {unmapped && <span className="ml-auto flex-none text-[10.5px] text-faint">未映射</span>}
                    </div>
                  )
                })
              )}
            </ScrollArea>
          )}
        </FeedGate>
      )}</SegmentedPanels>

      <PanelFoot
        left={
          hint
            ? <span className="text-accent">{hint}</span>
            : tab === 'dynamic'
              ? `动态板块 ${dynState.summaries.length} 个 · 点击行打开选股器查看成分股`
              : tab === 'move'
              ? `盘面异动 ${anchorFeed.data?.length ?? 0} 条`
              : data
                ? showLevels && level !== 0
                  ? `${boardLabel} · ${LEVEL_LABEL[level]} · ${view.rows.length} / 共 ${data.total ?? '—'}${view.unknown ? ` · 未分类 ${view.unknown}` : ''}`
                  : `${boardLabel} · 前 ${data.rows.length} / 共 ${data.total ?? '—'}${showTax && !showLevels ? ' · 目录未就绪' : ''}`
                : (feed.quality === 'error' ? '未取到' : '')
        }
        right={
          tab === 'dynamic' ? (
            dynState.summaries[0]?.provider
              ? `${dynState.summaries[0].provider} · ${dynState.summaries[0].asOf || '实时'}`
              : '全市场快照'
          ) : tab === 'move' ? (
            anchorFeed.data ? (
              <InlineCitation
                tone={anchorFeed.quality === 'error' ? 'warn' : 'muted'}
                label={footProvenance('财联社', anchorStamp, '暂无异动')}
                heading="板块异动数据依据"
                badge="盘面时间线"
                facts={[
                  {label: '数据来源', value: '财联社盘面异动（cls*）'},
                  {label: '最近日期', value: anchorStamp ?? '—'},
                  {label: '记录条数', value: `${anchorFeed.data.length} 条`},
                ]}
              />
            ) : (anchorFeed.quality === 'error' ? '未取到' : '')
          ) : rankSource ? (
            <InlineCitation
              tone={feed.quality === 'error' || feed.quality === 'partial' || !data?.asOf ? 'warn' : 'muted'}
              label={data ? footProvenance(data.provider, stamp, '未取到') : '来源详情'}
              heading="板块榜单数据依据"
              badge={boardLabel}
              interactive
              facts={[
                {label: '数据来源', value: data?.provider ?? rankSource.provider ?? '来源未记录'},
                {label: '行情时点', value: stamp ?? '未取到'},
                ...(data ? [{label: '板块总数', value: `本页 ${data.rows.length} / 源共 ${data.total ?? '—'} 个`}] : []),
                ...(showTax ? [{label: '行业目录', value: tax.status === 'ready' ? `${tax.nodes} 节点` : '未就绪'}] : []),
              ]}
            >
              {rankSource.issues.length > 0 && (
                <ul className="space-y-1 break-words">
                  {rankSource.issues.map((issue, i) => (
                    <li key={`${issue.code}:${i}`}>{issue.detail || issue.code}</li>
                  ))}
                </ul>
              )}
              {rankSource.tried.length > 0 && (
                <ul className="space-y-1 break-words">
                  {rankSource.tried.map((attempt, i) => (
                    <li key={`${attempt.provider}:${i}`}>
                      <div>{attempt.provider} · {attempt.outcome}{attempt.ms > 0 ? ` · ${attempt.ms} ms` : ''}</div>
                      {attempt.detail && <div className="text-faint">{attempt.detail}</div>}
                    </li>
                  ))}
                </ul>
              )}
              {rankSource.legacyError && <p className="break-words">{rankSource.legacyError}</p>}
            </InlineCitation>
          ) : (feed.quality === 'error' ? '未取到' : '')
        }
      />

      {/* 供验收脚本读：当前页签/行业概念/排序方向/行数 */}
      <span
        className="sr-only"
        data-board={tab}
        data-boardtype={board}
        data-asc={asc ? '1' : '0'}
        data-rows={tab === 'dynamic' ? dynState.summaries.length : tab === 'move' ? (anchorFeed.data?.length ?? 0) : (data?.rows.length ?? 0)}
        data-sector={sector?.bk ?? ''}
        data-tax={showTax ? tax.status : ''}
        data-level={showLevels ? level : ''}
        data-view-rows={view.rows.length}
        data-unknown={view.unknown}
        data-expanded={expanded.join(',')}
      />
    </div>
  )
}
