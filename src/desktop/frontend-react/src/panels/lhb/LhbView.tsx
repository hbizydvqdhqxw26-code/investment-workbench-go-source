import {useEffect, useId, useMemo, useState} from 'react'
import {ArrowDown, RefreshCw, X} from 'lucide-react'
import {app, panelLink, panelSymbol} from '../../core/appState'
import {execute} from '../../core/commands'
import {refreshFeed} from '../../core/feed'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {ROW_MARK_CLASS, rowMarks} from '../../core/uiState'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {InlineCitation} from '../../ui/HoverCard'
import {ScrollArea} from '../../ui/ScrollArea'
import {Segmented, SegmentedPanels, type SegmentedOption} from '../../ui/Segmented'
import {SelectMenu} from '../../ui/SelectMenu'
import {PanelToolbar} from '../../ui/Toolbar'
import {
  asOfText,
  dirClass,
  fmtMoney,
  fmtPct,
  footProvenance,
  localDate,
  normalizeCode,
} from '../../lib/format'
import {cn} from '../../lib/cn'
import {usePanelContainerSize} from '../../core/panelBox'
import {planColumns, type TableColSpec} from '../../lib/tableCols'
import {fixedStyle} from '../../lib/tableColsUi'
import {StockLhbBadge, StockPoolBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6, type StockCrossProfile} from '../crossContext/model'
import {useStockCrossContext} from '../crossContext/useCrossContext'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'
import {
  DEFAULT_SORT,
  filterByReason,
  filterHotMoney,
  reasonsOf,
  resolveLhbTabs,
  sortInstitutions,
  sortRows,
  type InstSortKey,
  type LhbRow,
  type SortKey,
  type SummaryIn,
} from './model'
import {loadSeats, panelDate, rankKey, summaryKey, useRank, useSummary} from './projection'
import {BoardBadge, LhbRankTable, rankBadgeCls, type LhbRankDecoration} from './LhbRankTable'
import type {SeatLoadEntry} from './LhbSeatDetails'

// 龙虎榜（对齐 DragonTigerCard 三榜结构 + 《可视化组件规划》§八.2 席位双极条读法）：
//   - 顶部直切「游资 / 机构 / 全部」三榜，默认游资；
//   - 全部与机构榜：表头列直接点击排序；股票列合并「名称 + 6位代码 + 创/科/北标签」，净买额嵌比例条；
//   - 股票名旁的箭头在行内展开买五 / 卖五双极条；
//   - 游资榜：奖牌序号卡片 + 梯队风格签 + 可点选个股胶囊。

type BoardTab = 'all' | 'inst' | 'hot'

export function LhbView({panel}: PanelProps) {
  const tabsId = useId()
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const {tab, sub} = resolveLhbTabs(params)
  const boardTab: BoardTab = tab === 'rank' ? 'all' : sub
  const date = panelDate(params)
  const reason = typeof params?.reason === 'string' ? params.reason : ''
  const sortKey: SortKey = isSortKey(params?.sort) ? params.sort : DEFAULT_SORT.key
  const asc = params?.asc === true
  const hmFilter = typeof params?.hm === 'string' && params.hm ? params.hm : null

  const rankFeed = useRank(date, tab === 'rank')
  const summaryFeed = useSummary(date, tab === 'summary')
  const {stockMap} = useStockCrossContext(date)
  const link = panelLink(panel)
  const current = useStore(app, s => (panelLink(panel) === 'none' ? null : panelSymbol(panel, s)?.code ?? null))
  const [hint, setHint] = useState<string | null>(null)
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const [seatMap, setSeatMap] = useState<Record<string, SeatLoadEntry>>({})
  const [instSort, setInstSort] = useState<{key: InstSortKey; asc: boolean}>({key: 'net', asc: false})

  useEffect(() => {
    if (!hint) return
    const t = setTimeout(() => setHint(null), 4000)
    return () => clearTimeout(t)
  }, [hint])

  useEffect(() => {
    setExpandedKey(null)
  }, [date])

  function apply(patch: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...patch}})
  }

  function selectBoardTab(next: BoardTab) {
    if (next === boardTab) return
    if (next === 'all') apply({tab: 'rank'})
    else if (next === 'inst') apply({tab: 'summary', sub: 'inst', hm: null})
    else apply({tab: 'summary', sub: 'hot'})
  }

  function setDate(next: string) {
    if (!next || next === date) return
    apply({date: next, reason: '', hm: null})
  }

  const rows = rankFeed.data ?? []
  const reasons = useMemo(() => reasonsOf(rows), [rows])
  const shown = useMemo(() => sortRows(filterByReason(rows, reason), sortKey, asc), [rows, reason, sortKey, asc])
  const {w: panelW} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : panelW || 640

  function sortBy(key: SortKey) {
    apply({sort: key, asc: key === sortKey ? !asc : false})
  }

  function pick(row: {code: string; name: string}) {
    if (link === 'none') { setHint('本格未加入联动组，先右键容器设一个联动组'); return }
    void execute('link.setSymbol', {link, panelId: panel.id, code: row.code, name: row.name})
  }

  function openWatchMenu(e: {preventDefault: () => void; stopPropagation: () => void; clientX: number; clientY: number}, code: string, name: string) {
    e.preventDefault()
    e.stopPropagation()
    setMenu({
      code,
      name,
      x: e.clientX,
      y: e.clientY + 4,
    })
  }

  function decorateRankRow(row: LhbRow): LhbRankDecoration {
    const norm = normalizeCode(row.code)
    const markedRow = marked.has(norm)
    const cross = stockMap.get(row.code6 || bareCode6(row.code))
    const lhb = cross?.lhb
    const enrichedSeatVerdict =
      lhb && (lhb.instBuyCount != null || lhb.instSellCount != null || lhb.hotMoney.length > 0 || lhb.verdict === '高占比独食')
        ? lhb
        : null
    const reasonHint = row.reason ? `\n上榜原因：${row.reason}` : ''
    return {
      rowProps: {
        'aria-selected': !!currentNorm && currentNorm === norm,
        'data-wb-mark': markedRow ? 'true' : undefined,
        className: cn(markedRow && ROW_MARK_CLASS),
        title: `点击：同组盘口/日K 切到「${row.name}」 · 右键加自选${reasonHint}`,
        onClick: () => pick(row),
        onContextMenu: e => openWatchMenu(e, row.code, row.name),
      },
      beforeName: <StockWatchStar profile={cross} />,
      afterName: (
        <>
          <StockPoolBadge pool={cross?.pool} stockName={row.name} />
          <StockLhbBadge lhb={enrichedSeatVerdict} stockName={row.name} />
        </>
      ),
    }
  }

  function toggleSeats(r: LhbRow) {
    if (expandedKey === r.key) {
      setExpandedKey(null)
      return
    }
    setExpandedKey(r.key)
    const cacheKey = `${date}|${r.code6}`
    const existing = seatMap[cacheKey]
    if (existing && existing.state !== 'error') return
    setSeatMap(prev => ({...prev, [cacheKey]: {state: 'loading'}}))
    void loadSeats(r.code6, date)
      .then(data => setSeatMap(prev => ({...prev, [cacheKey]: {state: 'ok', data}})))
      .catch(err => setSeatMap(prev => ({
        ...prev,
        [cacheKey]: {state: 'error', error: err instanceof Error ? err.message : String(err)},
      })))
  }

  function refresh() {
    setSeatMap({})
    refreshFeed(tab === 'rank' ? rankKey(date) : summaryKey(date))
  }

  const marks = useStore(rowMarks, s => s[panel.id] ?? null)
  const marked = new Set(marks?.codes ?? [])
  const activeFeed = tab === 'rank' ? rankFeed : summaryFeed
  const activeStale = activeFeed.quality === 'error' && !!activeFeed.data
  const currentNorm = current ? normalizeCode(current) : null
  const tabOptions: readonly SegmentedOption<BoardTab>[] = [
    {value: 'hot', label: '游资', count: summaryFeed.data ? summaryFeed.data.hotMoney.length : undefined},
    {value: 'inst', label: '机构', count: summaryFeed.data ? summaryFeed.data.institutions.length : undefined},
    {value: 'all', label: '全部', count: rankFeed.data ? rows.length : undefined},
  ]

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <PanelToolbar className="justify-between gap-y-1">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <Segmented
            ariaLabel="龙虎榜三榜切换"
            role="tablist"
            tabsId={tabsId}
            value={boardTab}
            options={tabOptions}
            onChange={selectBoardTab}
          />
          <input
            type="date"
            value={date}
            max={localDate(new Date())}
            onChange={e => setDate(e.target.value)}
            aria-label="龙虎榜日期"
            title="龙虎榜日期（默认最近交易日，约 17:00 后发布当日榜单）"
            className="num h-[26px] rounded-ctl bg-seg px-2 text-[11.5px] text-fg outline-none ring-1 ring-transparent transition-colors hover:bg-hover focus-visible:ring-accent"
          />
          {boardTab === 'all' && reasons.length > 0 && (
            <SelectMenu
              ariaLabel="上榜原因"
              variant="quiet"
              value={reason}
              menuMinWidth={248}
              className="max-w-[156px]"
              options={[
                {value: '', label: '全部原因'},
                ...reasons.map(r => ({value: r, label: r})),
              ]}
              onChange={v => apply({reason: v})}
              title="按上榜原因过滤"
            />
          )}
          {boardTab === 'hot' && hmFilter && (
            <button
              type="button"
              onClick={() => apply({hm: null})}
              title="取消游资筛选"
              className="inline-flex h-[24px] items-center gap-1 rounded-ctl bg-accent/10 px-2 text-[11px] font-medium text-accent transition-colors hover:bg-accent/15"
            >
              <span>只看 {hmFilter}</span>
              <X size={11} />
            </button>
          )}
        </div>

        <button
          type="button"
          onClick={refresh}
          aria-label="重新取这一日的榜单"
          title="重新取这一日的榜单"
          className="ib flex-none"
        >
          <RefreshCw size={13} />
        </button>
      </PanelToolbar>

      {marks && (
        <div data-wb-rownote className="flex flex-none items-baseline gap-1.5 px-3.5 pb-1 text-[11px] text-accent">
          <span className="truncate">标记 {marks.codes.length} 只{marks.note ? `：${marks.note}` : ''}</span>
        </div>
      )}

      <SegmentedPanels tabsId={tabsId} value={boardTab} options={tabOptions} className="flex min-h-0 flex-1 flex-col">{boardTab === 'all' ? (
        <FeedGate feed={rankFeed} loading="正在读取这一日的龙虎榜…">
          {list => (
            list.length === 0 ? (
              <PanelEmpty>该日无榜单（{date} 没有上榜记录；交易日收盘后约 17:00 发布）。</PanelEmpty>
            ) : (
              <LhbRankTable
                rows={shown}
                order={{key: sortKey, ascending: asc, onChange: sortBy}}
                seats={{
                  expandedKey,
                  entry: row => seatMap[`${date}|${row.code6}`],
                  onToggle: toggleSeats,
                  onClose: () => setExpandedKey(null),
                }}
                decorateRow={decorateRankRow}
                emptyText="该上榜原因下当日没有匹配个股"
                scrollportWidth={tableW}
                onScrollportWidthChange={setScrollW}
              />
            )
          )}
        </FeedGate>
      ) : (
        <FeedGate feed={summaryFeed} loading={boardTab === 'inst' ? '正在汇总当日机构席位…' : '正在汇总当日游资席位…'}>
          {sum =>
            boardTab === 'inst' ? (
              <InstTable
                sum={sum}
                stockMap={stockMap}
                sort={instSort}
                onSort={k => setInstSort(s => (s.key === k ? {key: k, asc: !s.asc} : {key: k, asc: false}))}
                onPick={pick}
                onContextMenu={openWatchMenu}
                planW={tableW}
                onWidthChange={setScrollW}
                currentNorm={currentNorm}
              />
            ) : (
              <HotMoneyList
                sum={sum}
                stockMap={stockMap}
                hm={hmFilter}
                onToggleFilter={name => apply({hm: hmFilter === name ? null : name})}
                onPick={pick}
                onContextMenu={openWatchMenu}
                currentNorm={currentNorm}
              />
            )
          }
        </FeedGate>
      )}</SegmentedPanels>

      <PanelFoot
        left={
          hint ? <span className="text-accent">{hint}</span>
            : boardTab === 'all'
              ? rankFeed.data
                ? `${shown.length} 条${reason ? `（共 ${rows.length}，已筛原因）` : shown.length ? ' · 箭头展开买五卖五' : ''}`
                : (rankFeed.quality === 'error' ? '未取到' : '')
              : summaryFeed.data
                ? `上榜 ${summaryFeed.data.stockCount} 只 · 机构 ${summaryFeed.data.institutions.length} 只 · 游资 ${summaryFeed.data.hotMoney.length} 家`
                : (summaryFeed.quality === 'error' ? '未取到' : '')
        }
        right={
          activeFeed.data ? (
            <InlineCitation
              tone={activeStale ? 'warn' : 'muted'}
              label={footProvenance('东方财富', `${date} 收盘榜`, '日期未知')}
              heading="龙虎榜数据依据"
              badge={boardTab === 'all' ? '全部上榜' : boardTab === 'inst' ? '机构席位' : '游资席位'}
              facts={[
                {label: '数据来源', value: '东方财富龙虎榜'},
                {label: '榜单日期', value: date},
                {label: '取数时点', value: asOfText(activeFeed.asOf, activeFeed.fetchedAt)},
                ...(boardTab !== 'all' ? [{label: '口径提示', value: '游资花名来自社区公开席位归纳，仅供参考'}] : []),
              ]}
            />
          ) : (activeFeed.quality === 'error' ? '未取到' : '')
        }
      />

      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}

      {/* 供验收脚本读：页签 / 日期 / 行数 / 原因 / 游资筛选 */}
      <span
        className="sr-only"
        data-lhb-tab={tab}
        data-lhb-sub={sub}
        data-lhb-date={date}
        data-lhb-rows={tab === 'rank' ? shown.length : (sub === 'inst' ? (summaryFeed.data?.institutions.length ?? 0) : (summaryFeed.data?.hotMoney.length ?? 0))}
        data-lhb-reason={reason}
        data-lhb-hm={hmFilter ?? ''}
      />
    </div>
  )
}

// ---------------- 机构榜（对齐 DragonTigerCard org 页签 + 列头点击排序） ----------------

const INST_PLAN = planColumns([
  {key: 'rank', width: 28, always: true},
  {key: 'name', main: true},
  {key: 'net', width: 96, always: true},
  {key: 'change', width: 68, keep: 1},
  {key: 'buyOrg', width: 68, keep: 2},
  {key: 'sellOrg', width: 68, keep: 3},
  {key: 'buyAmt', width: 82, keep: 4},
  {key: 'sellAmt', width: 82, keep: 5},
] satisfies TableColSpec[], {mainMin: 132})

function InstTable({
  sum,
  stockMap,
  sort,
  onSort,
  onPick,
  onContextMenu,
  planW,
  onWidthChange,
  currentNorm,
}: {
  sum: SummaryIn
  stockMap: ReadonlyMap<string, StockCrossProfile>
  sort: {key: InstSortKey; asc: boolean}
  onSort: (k: InstSortKey) => void
  onPick: (row: {code: string; name: string}) => void
  onContextMenu: (e: {preventDefault: () => void; stopPropagation: () => void; clientX: number; clientY: number}, code: string, name: string) => void
  planW: number
  onWidthChange: (width: number) => void
  currentNorm: string | null
}) {
  const sorted = useMemo(() => sortInstitutions(sum.institutions, sort.key, sort.asc), [sum.institutions, sort])
  const maxAbs = useMemo(() => Math.max(1, ...sorted.map(i => Math.abs(i.net ?? 0))), [sorted])
  const on = (k: string) => INST_PLAN.visibleAt(planW).has(k)

  if (sorted.length === 0) {
    return <PanelEmpty>当日无机构席位上榜。</PanelEmpty>
  }

  const renderSortTh = (colKey: string, label: string, sortKey: InstSortKey, title?: string) => {
    const active = sort.key === sortKey
    return (
      <th
        style={fixedStyle(INST_PLAN, colKey)}
        aria-sort={active ? (sort.asc ? 'ascending' : 'descending') : 'none'}
        title={title}
        className="group/th"
      >
        <button
          type="button"
          onClick={() => onSort(sortKey)}
          title={`点击按${label}${active ? (sort.asc ? '改为降序' : '改为升序') : '排序'}`}
          className={cn(
            'flex w-full items-center justify-end gap-0.5 whitespace-nowrap transition-colors hover:text-fg',
            active && 'font-semibold text-fg',
          )}
        >
          <span>{label}</span>
          {active ? (
            <ArrowDown size={11} className={cn('flex-none text-accent transition-transform duration-200', sort.asc && 'rotate-180')} />
          ) : (
            <ArrowDown size={10} className="flex-none text-faint opacity-0 transition-opacity group-hover/th:opacity-50" />
          )}
        </button>
      </th>
    )
  }

  return (
    <ScrollArea onWidthChange={onWidthChange}>
      <table className="tbl">
        <thead className="sticky top-0 z-(--z-sticky) bg-panel">
          <tr>
            <th style={fixedStyle(INST_PLAN, 'rank')} className="!px-1 text-center">#</th>
            <th data-align="left" style={fixedStyle(INST_PLAN, 'name')} className="text-left">股票</th>
            {on('change') && renderSortTh('change', '涨跌幅', 'change')}
            {on('buyOrg') && renderSortTh('buyOrg', '买方机构', 'buyCount', '买方机构专用席位数')}
            {on('sellOrg') && renderSortTh('sellOrg', '卖方机构', 'sellCount', '卖方机构专用席位数')}
            {renderSortTh('net', '机构净买', 'net', '机构买入 − 机构卖出（含比例条）')}
            {on('buyAmt') && renderSortTh('buyAmt', '机构买入', 'buy')}
            {on('sellAmt') && renderSortTh('sellAmt', '机构卖出', 'sell')}
          </tr>
        </thead>
        <tbody>
          {sorted.map((i, idx) => {
            const code6 = i.code.replace(/^(sh|sz|bj)/i, '')
            const cross = stockMap.get(code6)
            const selected = !!currentNorm && currentNorm === normalizeCode(i.code)
            const barPct = i.net == null || i.net === 0 ? 0 : Math.max(3, Math.min(100, (Math.abs(i.net) / maxAbs) * 100))
            const pos = (i.net ?? 0) >= 0
            return (
              <tr
                key={i.code + i.name}
                aria-selected={selected}
                title={`点击：同组盘口/日K 切到「${i.name}」 · 右键加自选`}
                onClick={() => onPick({code: i.code, name: i.name})}
                onContextMenu={e => onContextMenu(e, i.code, i.name)}
              >
                <td style={fixedStyle(INST_PLAN, 'rank')} className="!px-1 text-center">
                  <span className={cn('num inline-grid size-[18px] place-items-center rounded-full text-[10px]', rankBadgeCls(idx))}>
                    {idx + 1}
                  </span>
                </td>
                <td data-align="left" style={fixedStyle(INST_PLAN, 'name')} className="min-w-0 text-left" data-superchart-code={i.code} data-superchart-name={i.name}>
                  <div className="flex min-w-0 items-center gap-1">
                    <StockWatchStar profile={cross} />
                    <span className="truncate font-medium">{i.name || i.code}</span>
                    <span className="num flex-none text-[10.5px] text-faint @max-[290px]:hidden">{code6}</span>
                    <BoardBadge code={i.code} />
                    <StockPoolBadge pool={cross?.pool} stockName={i.name} />
                  </div>
                </td>
                {on('change') && (
                  <td style={fixedStyle(INST_PLAN, 'change')} className={cn('num whitespace-nowrap', dirClass(i.changeRate))}>
                    {fmtPct(i.changeRate)}
                  </td>
                )}
                {on('buyOrg') && (
                  <td style={fixedStyle(INST_PLAN, 'buyOrg')} className="num whitespace-nowrap">
                    {i.buyCount ?? '—'}
                  </td>
                )}
                {on('sellOrg') && (
                  <td style={fixedStyle(INST_PLAN, 'sellOrg')} className="num whitespace-nowrap">
                    {i.sellCount ?? '—'}
                  </td>
                )}
                <td style={fixedStyle(INST_PLAN, 'net')} className="num whitespace-nowrap">
                  <span className="relative block py-0.5">
                    {barPct > 0 && (
                      <span
                        aria-hidden
                        className={cn(
                          'pointer-events-none absolute inset-y-0 right-0 rounded-[3px]',
                          pos ? 'bg-up/14' : 'bg-down/14',
                        )}
                        style={{width: `${barPct}%`}}
                      />
                    )}
                    <span className={cn('relative block pr-1 font-medium', dirClass(i.net))}>
                      {fmtMoney(i.net)}
                    </span>
                  </span>
                </td>
                {on('buyAmt') && (
                  <td style={fixedStyle(INST_PLAN, 'buyAmt')} className="num whitespace-nowrap text-muted">
                    {fmtMoney(i.buy)}
                  </td>
                )}
                {on('sellAmt') && (
                  <td style={fixedStyle(INST_PLAN, 'sellAmt')} className="num whitespace-nowrap text-muted">
                    {fmtMoney(i.sell)}
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
      </table>
    </ScrollArea>
  )
}

// ---------------- 游资榜（对齐 DragonTigerCard _DtSeatList 奖牌卡片 + 个股胶囊） ----------------

function HotMoneyList({
  sum,
  stockMap,
  hm,
  onToggleFilter,
  onPick,
  onContextMenu,
  currentNorm,
}: {
  sum: SummaryIn
  stockMap: ReadonlyMap<string, StockCrossProfile>
  hm: string | null
  onToggleFilter: (name: string) => void
  onPick: (row: {code: string; name: string}) => void
  onContextMenu: (e: {preventDefault: () => void; stopPropagation: () => void; clientX: number; clientY: number}, code: string, name: string) => void
  currentNorm: string | null
}) {
  if (sum.hotMoney.length === 0) {
    return <PanelEmpty>当日无游资上榜（或名录未收录）。</PanelEmpty>
  }
  const filtered = filterHotMoney(sum, hm)
  if (hm && filtered.length === 0) {
    return <PanelEmpty>「{hm}」这一日没有上榜记录。</PanelEmpty>
  }

  return (
    <ScrollArea className="px-3 py-2">
      <div className="flex flex-col gap-2">
        {filtered.map((h, idx) => {
          const net = (h.totalBuy ?? 0) - (h.totalSell ?? 0)
          const activeFilter = hm === h.name
          return (
            <section
              key={h.name}
              className={cn(
                'flex items-start gap-2.5 rounded-[9px] border bg-tile/45 px-3 py-2.5 transition-colors',
                activeFilter ? 'border-accent/40 bg-row-on/50' : 'border-line-soft hover:border-line',
              )}
            >
              <span className={cn('num mt-0.5 grid size-5 flex-none place-items-center rounded-full text-[10px]', rankBadgeCls(idx))}>
                {idx + 1}
              </span>

              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
                  <button
                    type="button"
                    onClick={() => onToggleFilter(h.name)}
                    title={activeFilter ? '再次点击返回全部游资' : `只看「${h.name}」当日上榜`}
                    className="text-[12.5px] font-semibold text-fg transition-colors hover:text-accent"
                  >
                    {h.name}
                  </button>
                  {h.tier && (
                    <span className="rounded bg-seg px-1.5 py-px text-[10px] text-muted" title={h.note ?? undefined}>
                      {h.tier}
                    </span>
                  )}
                  {h.note && <span className="truncate text-[10.5px] text-faint @max-[440px]:hidden">{h.note}</span>}

                  <span className="ml-auto flex items-baseline gap-2 text-[11px]">
                    <span className={cn('num font-semibold', dirClass(net))}>净 {fmtMoney(net)}</span>
                    <span className="num text-muted @max-[380px]:hidden">
                      买 {fmtMoney(h.totalBuy)} / 卖 {fmtMoney(h.totalSell)}
                    </span>
                  </span>
                </div>

                <div className="mt-2 flex flex-wrap items-center gap-1.5">
                  {h.stocks.map(s => {
                    const selected = !!currentNorm && currentNorm === normalizeCode(s.code)
                    const cross = stockMap.get(bareCode6(s.code))
                    return (
                      <button
                        key={s.code + s.name}
                        type="button"
                        onClick={() => onPick({code: s.code, name: s.name})}
                        onContextMenu={e => onContextMenu(e, s.code, s.name)}
                        title={[
                          `点击：同组盘口/日K 切到「${s.name}」`,
                          `涨跌幅 ${fmtPct(s.changeRate)}`,
                          cross?.pool ? `四池身位：${cross.pool.shortLabel}${cross.pool.reason ? `（${cross.pool.reason}）` : ''}` : '',
                          `买 ${fmtMoney(s.buy)} / 卖 ${fmtMoney(s.sell)}`,
                        ].filter(Boolean).join(' · ')}
                        className={cn(
                          'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] transition-all',
                          selected
                            ? 'border-sel-line bg-row-on font-semibold text-fg'
                            : 'border-line bg-panel text-fg hover:border-muted/60 hover:bg-hover',
                        )}
                      >
                        <span>{s.name}</span>
                        <BoardBadge code={s.code} />
                        {cross?.pool && (
                          <span
                            className={cn(
                              'rounded px-1 py-px text-[10px] leading-none font-medium',
                              cross.pool.kind === 'zt' ? 'bg-up-bg text-up' : 'bg-seg text-muted',
                            )}
                          >
                            {/* 非方向色：连板/炸板身位短签 */}
                            {cross.pool.shortLabel}
                          </span>
                        )}
                        <span className={cn('num text-[10.5px]', dirClass(s.net ?? s.changeRate))}>
                          {fmtMoney(s.net)}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            </section>
          )
        })}
      </div>
    </ScrollArea>
  )
}

function isSortKey(v: unknown): v is SortKey {
  return v === 'name' || v === 'close' || v === 'change' || v === 'net' || v === 'netRatio'
    || v === 'buy' || v === 'sell' || v === 'deal' || v === 'turnover' || v === 'mv'
}
