import {useEffect, useMemo, useState} from 'react'
import {RefreshCw, SlidersHorizontal, X} from 'lucide-react'
import {app, panelLink, panelSymbol} from '../../core/appState'
import {backend} from '../../core/backend'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {SCREEN_PRESETS, type PoolScreenPresets} from '../../core/poolScreen'
import {useStore} from '../../core/store'
import {ROW_MARK_CLASS, rowMarks} from '../../core/uiState'
import {usePanelContainerSize} from '../../core/panelBox'
import {FeedGate, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {InlineCitation, PopoverPanel} from '../../ui/HoverCard'
import {Segmented} from '../../ui/Segmented'
import {SelectMenu} from '../../ui/SelectMenu'
import {PanelToolbar, ToolbarButton, ToolbarSep} from '../../ui/Toolbar'
import {SegmentedBar} from '../../views/Bars'
import {cn} from '../../lib/cn'
import {dirClass, fmtPct, fmtRate, normalizeCode} from '../../lib/format'
import {StockLhbBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6} from '../crossContext/model'
import {useStockCrossContext} from '../crossContext/useCrossContext'
import {
  columnsAt,
  countText,
  defaultSort,
  derivedThemeGroups,
  isSortKey,
  POOL_ERROR_KEYS,
  POOL_PLANS,
  POOL_TABS,
  poolFootLabel,
  poolProviderLabel,
  poolSourceLine,
  poolSourceOf,
  poolTabOf,
  presetRouteOf,
  screenBundleFor,
  screenRowsToPoolRows,
  sortRows,
  tabColumns,
  viewRows,
  type PoolRow,
  type PoolTab,
  type Seg,
  type SortKey,
  type YztSeg,
} from './model'
import {PoolTable, type PoolRowDecoration} from './PoolTable'
import {errorDetail, errorText, sourceLine, usePool} from './projection'
import {clearPoolScreen, loadPoolScreen, poolScreenDate, poolScreenState, poolScreenStatus} from './screenState'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'
import {BulkWatchlistPicker} from '../watchlist/BulkWatchlistPicker'

// 涨停池（三层正交逻辑）：
//  1. 左侧主池切换（互斥单选）：涨停 / 炸板 / 昨涨停 / 跌停；进入「跨日复盘」时四池滑块熄灭，绝不双头高亮；
//  2. 紧邻主池的池内细分（带拆分数，部分之和 = 池总数）：
//     - 涨停池：全部 / 首板 / 连板(≥2板)；
//     - 昨涨停池：全部 / 晋级 / 断板；
//  3. 右侧视图与跨日复盘：「按题材」只管分组视图；下拉菜单只放真正的跨日复盘专题（最近多板/昨日烂板等），
//     不再重复塞入与左侧页签同义的「昨日涨停 / 今日炸板」，且筛选表头按实际数据源动态配列，依据列转人话中文。

const MIN_TABLE_W = 200
const MIN_TABLE_H = 134

const TAB_LABEL: Record<PoolTab, string> = {zt: '涨停', zb: '炸板', yzt: '昨涨停', dt: '跌停'}
const YZT_SEG_LABEL: Record<YztSeg, string> = {
  all: '全部',
  promoted: '晋级',
  broken: '断板',
  first: '昨首板',
  lb: '昨连板',
}

export function ZtPoolView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const tab = poolTabOf(params?.pool)
  const preset = String(params?.screen ?? '').trim()
  const [seg, setSeg] = useState<Seg>('all')
  const [yztSeg, setYztSeg] = useState<YztSeg>('all')
  const pickSort = isSortKey(params?.sort) ? params.sort : null
  const dflt = defaultSort(tab)
  const sortKey = pickSort ?? dflt.key
  const asc = pickSort ? !!params?.asc : dflt.asc

  const feed = usePool()
  const data = feed.data
  const rows = viewRows(data, tab, seg, sortKey, asc, yztSeg)
  const link = panelLink(panel)
  const current = useStore(app, s => (panelLink(panel) === 'none' ? null : panelSymbol(panel, s)?.code ?? null))
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)
  const [bulkOpen, setBulkOpen] = useState(false)
  const marks = useStore(rowMarks, s => s[panel.id] ?? null)
  const marked = new Set(marks?.codes ?? [])
  const {w, h} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : w || 640

  const [presets, setPresets] = useState<PoolScreenPresets>(SCREEN_PRESETS)
  useEffect(() => {
    let alive = true
    backend().GetPoolScreenPresets()
      .then(p => { if (alive && p?.presets?.length) setPresets(p) })
      .catch(() => { /* 回退 SCREEN_PRESETS：清单与 Go 注册表由单测守 */ })
    return () => { alive = false }
  }, [])

  const screenEntry = useStore(poolScreenState, s => s[panel.id]?.preset === preset ? s[panel.id] : null)
  const screenRes = screenEntry?.result ?? null
  const screenErr = screenEntry?.error ?? null
  const screenStatus = poolScreenStatus(screenEntry)
  const screenDate = poolScreenDate(screenRes)
  const screenSource = poolSourceOf(screenRes)
  const screenInputSources = screenRes?.inputs?.map(input => poolSourceLine(poolSourceOf(input), input.date)).join('\n')
  const screenRows = screenRes ? screenRowsToPoolRows(screenRes.rows) : []
  const screenActive = !!preset
  const presetRoute = useMemo(() => presetRouteOf(preset), [preset])
  const refreshScreen = () => {
    void loadPoolScreen(panel.id, preset, () => backend().ScreenPool({preset}), true).catch(() => {})
  }

  useEffect(() => {
    if (!preset) { clearPoolScreen(panel.id); return }
    void loadPoolScreen(panel.id, preset, () => backend().ScreenPool({preset})).catch(() => {})
  }, [panel.id, preset])

  function applyParams(next: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...next}})
  }

  function setTab(t: PoolTab) {
    if (t === tab && !screenActive) return
    setSeg('all')
    setYztSeg('all')
    applyParams({pool: t, sort: '', asc: false, screen: '', view: 'list'})
  }

  function clearScreen() {
    applyParams({screen: '', sort: '', asc: false})
  }

  function sortBy(k: SortKey) {
    applyParams({pool: tab, sort: k, asc: k === sortKey ? !asc : k === 'name' || k === 'first' || k === 'last'})
  }

  function pick(r: PoolRow) {
    if (link === 'none') return
    void execute('link.setSymbol', {link, panelId: panel.id, code: normalizeCode(r.code), name: r.name})
  }

  const cur = current ? current.toLowerCase() : ''
  const activeScreenPlan = useMemo(() => screenBundleFor(preset).plan, [preset])
  const {cols, flexW} = columnsAt(tableW, tab, screenActive, preset)
  const sortHidden = !cols.some(c => c.sort === sortKey)
  const mini = w < MIN_TABLE_W || h < MIN_TABLE_H
  const view = screenActive ? 'list' : params?.view === 'theme' ? 'theme' : 'list'
  const groups = view === 'theme' && tab === 'zt' ? derivedThemeGroups(data, rows) : []
  const themeUnavailable = !screenActive && tab === 'zt' && !data?.errors.ZT && Boolean(data?.errors.THS || data?.derived?.themeUnavailable)

  const errKey = POOL_ERROR_KEYS[tab]
  const errored = !!data?.errors[errKey]
  const shown = screenActive ? (pickSort ? sortRows(screenRows, sortKey, asc) : screenRows) : rows
  const emptyText = screenActive
    ? (!screenRes && !screenErr ? '正在按「' + preset + '」筛选…' : '')
    : tab === 'zb' ? '当日没有炸板。'
      : tab === 'yzt'
        ? (yztSeg === 'promoted' ? '昨涨停今日无晋级。' : yztSeg === 'broken' ? '昨涨停今日无断板。' : '昨日没有涨停。')
        : tab === 'dt' ? '当日没有跌停。'
          : seg === 'first' ? '当日没有首板。' : seg === 'lb' ? '当日没有连板。' : '当日没有涨停。'

  // 一级页签激活态：进入跨日复盘（最近多板/历史池）时熄灭四池滑块；若由命令传入单池同义预设则对齐到对应页签
  const activePoolTab: PoolTab | '' = screenActive ? (presetRoute?.impliedTab ?? '') : tab

  const tabOptions = useMemo(() => POOL_TABS.map(t => ({
    value: t,
    label: TAB_LABEL[t],
    count: countText(data?.counts[t] ?? null, !!data?.errors[POOL_ERROR_KEYS[t]]),
  })), [data])

  const ztSegOptions = useMemo(() => {
    const ztErr = !!data?.errors.ZT
    const firstCount = ztErr || !data ? undefined : (data.counts.firstBoard ?? undefined)
    const lbCount = ztErr || !data ? undefined : (data.counts.lianBan ?? undefined)
    return [
      {value: 'all' as Seg, label: '全部', title: '显示今日全部涨停（含首板与连板）'},
      {value: 'first' as Seg, label: '首板', count: firstCount, title: '仅看今日 1 板（首封涨停）'},
      {value: 'lb' as Seg, label: '连板', count: lbCount, title: '仅看连续 2 板及以上'},
    ]
  }, [data])

  const yztSegOptions = useMemo(() => {
    const yztErr = !!data?.errors.YZT
    const proCount = yztErr || !data ? undefined : (data.counts.yztPromoted ?? undefined)
    const brkCount = yztErr || !data ? undefined : (data.counts.yztBroken ?? undefined)
    return [
      {value: 'all' as YztSeg, label: '全部', title: '昨日涨停全部个股今日表现'},
      {value: 'promoted' as YztSeg, label: '晋级', count: proCount, title: '今日继续封住涨停'},
      {value: 'broken' as YztSeg, label: '断板', count: brkCount, title: '今日未封住涨停'},
    ]
  }, [data])

  // 右侧下拉菜单只保留真正的跨日复盘专题，不再放与左侧「昨涨停 / 炸板」重复打架的同义项；
  // 若外部命令注入了单日预设名，临时补入当前选中项以保证名称可见并可一键退出。
  const presetOptions = useMemo(() => {
    const crossDay = presets.presets.filter(p => presetRouteOf(p.name)?.crossDay)
    const items = [
      {value: '', label: '跨日复盘', hint: '切回当日实时四池（涨停 / 炸板 / 昨涨停 / 跌停）'},
      ...crossDay.map(p => ({
        value: p.name,
        label: p.name,
        badge: p.batch === 2 ? '需归档' : '5日',
        hint: p.rule,
      })),
    ]
    if (preset && !items.some(i => i.value === preset)) {
      const extra = presets.presets.find(p => p.name === preset)
      items.push({value: preset, label: preset, badge: '命令', hint: extra?.rule ?? ''})
    }
    return items
  }, [presets, preset])

  const sortOptions = useMemo(() =>
    tabColumns(tab).filter(c => c.sort).map(c => ({value: c.sort!, label: c.label})),
  [tab])

  const {stockMap} = useStockCrossContext(screenActive ? screenDate : data?.date)

  const regimeSummary = useMemo(() => {
    if (!data || screenActive) return null
    const c = data.counts
    const errZt = !!data.errors.ZT
    const errZb = !!data.errors.ZB
    const errYzt = !!data.errors.YZT
    const derived = data.derived
    const topThemes = !errZt && derived && !derived.themeUnavailable ? derived.themes.slice(0, 3) : []
    const top3Share = !errZt && derived && !derived.themeUnavailable && derived.top3ThemeSharePct != null
      ? Math.round(derived.top3ThemeSharePct)
      : null
    const top3Hint = topThemes
      .map(g => `${g.name} ${g.count}家`)
      .join(' · ')
    return {
      maxBoard: !errZt ? c.maxBoard : null,
      maxNames: !errZt ? c.maxNames : [],
      sealRate: !errZt && !errZb ? c.sealRate : null,
      yAvg: !errYzt ? c.yAvg : null,
      yRate: !errYzt ? c.yRate : null,
      top3Share,
      top3Hint,
    }
  }, [data, screenActive])

  function decorateRow(r: PoolRow, nameWidth: number): PoolRowDecoration {
    const code = normalizeCode(r.code)
    const markedRow = marked.has(code)
    const cross = stockMap.get(bareCode6(r.code))
    return {
      beforeName: <StockWatchStar profile={cross} />,
      afterName: <StockLhbBadge lhb={cross?.lhb} stockName={r.name} compact={nameWidth < 152} />,
      props: {
        'aria-selected': !!cur && (cur === r.code.toLowerCase() || cur === code.toLowerCase()),
        'data-wb-mark': markedRow ? 'true' : undefined,
        className: cn(markedRow && ROW_MARK_CLASS),
        title: `点击：同组盘口/日K/分时切到「${r.name}」 · 右键：个股上下文或加自选`,
        onClick: () => pick(r),
        onContextMenu: e => {
          e.preventDefault()
          e.stopPropagation()
          setMenu({
            code,
            name: r.name,
            x: e.clientX,
            y: e.clientY + 4,
          })
        },
      },
    }
  }

  const table = (
    <>
      {!screenActive && !mini && regimeSummary && h >= 224 && (
        <div
          data-ztpool-regime
          className="mx-3.5 mb-1 flex flex-none flex-wrap items-center justify-between gap-x-3 gap-y-1 rounded-[8px] bg-tile/70 px-3 py-1.5 text-[11px] text-muted"
        >
          <span
            className="inline-flex items-baseline gap-1 whitespace-nowrap"
            title={regimeSummary.maxNames.length ? `最高空间标：${regimeSummary.maxNames.join('、')}` : undefined}
          >
            <span>空间</span>
            <b className={cn('num text-[12px]', regimeSummary.maxBoard ? 'text-up' : 'text-fg')}>
              {/* 非方向色：最高连板高度（不是涨跌） */}
              {regimeSummary.maxBoard != null ? `${regimeSummary.maxBoard} 板` : '—'}
            </b>
            {regimeSummary.maxNames[0] && (
              <span className="max-w-[92px] truncate text-faint">
                {regimeSummary.maxNames[0]}{regimeSummary.maxNames.length > 1 ? ` 等${regimeSummary.maxNames.length}只` : ''}
              </span>
            )}
          </span>

          <span className="inline-flex items-center gap-1.5 whitespace-nowrap" title="封板率 = 涨停家数 / (涨停 + 炸板)">
            <span>封板率</span>
            <b className="num text-[12px] text-fg">{fmtRate(regimeSummary.sealRate, 0)}</b>
            {regimeSummary.sealRate != null && (
              <SegmentedBar
                className="h-[5px] w-11 rounded-full"
                total={100}
                parts={[
                  {key: 's', value: regimeSummary.sealRate, className: 'bg-up'},
                  {key: 'b', value: Math.max(0, 100 - regimeSummary.sealRate), className: 'bg-faint opacity-50'},
                ]}
              />
            )}
          </span>

          <span className="inline-flex items-baseline gap-1 whitespace-nowrap" title="昨日涨停个股今日平均涨跌幅与再封晋级率">
            <span>昨板溢价</span>
            <b className={cn('num text-[12px]', dirClass(regimeSummary.yAvg))}>
              {regimeSummary.yAvg != null ? fmtPct(regimeSummary.yAvg) : '—'}
            </b>
            <span className="text-faint">· 晋级 {fmtRate(regimeSummary.yRate, 0)}</span>
          </span>

          {regimeSummary.top3Share != null && w >= 540 && (
            <span className="inline-flex items-baseline gap-1 whitespace-nowrap" title={regimeSummary.top3Hint || undefined}>
              <span>前3题材占</span>
              <b className="num text-[12px] text-fg">{regimeSummary.top3Share}%</b>
            </span>
          )}
        </div>
      )}
      {mini && !screenActive ? (
        <div className="flex flex-1 flex-wrap content-center items-center justify-center gap-x-3 gap-y-1 px-2 text-[11.5px] text-muted">
          <span className="whitespace-nowrap">最高 <b className={cn('num text-[15px]', dirClass(1))}>{data?.counts.maxBoard ? `${data?.counts.maxBoard} 板` : '—'}</b></span>
          <span className="whitespace-nowrap">连板 <b className="num text-[15px] text-fg">{countText(data?.counts.lianBan ?? null, !!data?.errors.ZT)}</b></span>
          <span className="whitespace-nowrap">涨停 <b className={cn('num text-[15px]', dirClass(1))}>{countText(data?.counts.zt ?? null, !!data?.errors.ZT)}</b></span>
        </div>
      ) : (errored && !screenActive && !rows.length) ? null : (view === 'theme' && tab === 'zt' && themeUnavailable && groups.length === 0) ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 px-4 text-center text-[12px] text-muted">
          <p>同花顺涨停原因未取到，暂无法按题材归组展示。</p>
          <ToolbarButton variant="subtle" onClick={() => applyParams({view: 'list'})}>
            切回列表视图
          </ToolbarButton>
        </div>
      ) : (
        <PoolTable
          rows={shown}
          layout={{columns: cols, plan: screenActive ? activeScreenPlan : POOL_PLANS[tab], width: tableW, nameWidth: flexW}}
          onScrollportWidthChange={setScrollW}
          order={{key: sortKey, ascending: asc, onChange: screenActive ? undefined : sortBy}}
          groups={view === 'theme' && tab === 'zt' ? groups : undefined}
          emptyText={emptyText}
          decorateRow={decorateRow}
        />
      )}
    </>
  )

  const errEntries = data ? Object.entries(data.errors) : []
  const compactToolbar = w > 0 && w < 620
  const hasZtSub = seg !== 'all' || view === 'theme'
  const hasYztSub = yztSeg !== 'all'

  const footRight = screenActive ? (
    screenRes ? (
      <InlineCitation
        label={poolFootLabel(screenSource, screenDate)}
        heading={`跨日筛选 · ${preset}`}
        badge={`基数 ${screenRes.total}`}
        facts={[
          {label: '基准日期', value: screenDate || '—'},
          {label: '命中数量', value: `${screenRows.length} 只`},
          ...(screenRes.filters ? [{label: '筛选口径', value: screenRes.filters}] : []),
        ]}
      >
        {screenInputSources && <div className="whitespace-pre-line text-[11px]">{screenInputSources}</div>}
      </InlineCitation>
    ) : null
  ) : data ? (
    <InlineCitation
      tone={errEntries.length > 0 ? 'warn' : 'muted'}
      label={poolFootLabel(data, data.date)}
      heading="涨跌停池数据依据"
      badge={errEntries.length > 0 ? '含子池异常' : '四池完备'}
      facts={[
        {label: '快照说明', value: sourceLine(data)},
        ...(poolProviderLabel(data.provider) ? [{label: '数据通道', value: poolProviderLabel(data.provider)}] : []),
        {
          label: '四池家数',
          value: `涨${countText(data.counts.zt, !!data.errors.ZT)} · 炸${countText(data.counts.zb, !!data.errors.ZB)} · 昨${countText(data.counts.yzt, !!data.errors.YZT)} · 跌${countText(data.counts.dt, !!data.errors.DT)}`,
        },
        {
          label: '连板高度',
          value: `最高 ${data.counts.maxBoard ?? '—'} 板 · 连板 ${countText(data.counts.lianBan, !!data.errors.ZT)} 家`,
        },
      ]}
    >
      {errEntries.length > 0 && (
        <div className="text-[11px] text-warn" title={errorDetail(data.errors)}>
          {errorText(data.errors)}
        </div>
      )}
    </InlineCitation>
  ) : feed.quality === 'error' ? (
    '未取到'
  ) : null

  const footLeft = screenActive
    ? (screenRes
      ? `${preset} · 命中 ${screenRows.length} 只（基数 ${screenRes.total}）`
      : screenErr ? '筛选未取到' : '正在筛选…')
    : errored
      ? `${TAB_LABEL[tab]}池未取到`
      : data
        ? `${shown.length} 只 · ${TAB_LABEL[tab]}`
          + (tab === 'zt' && view === 'theme'
            ? ` · ${groups.length} 个题材`
            : tab === 'zt' && seg !== 'all'
              ? (seg === 'first' ? ' · 首板' : ' · 连板')
              : tab === 'yzt' && yztSeg !== 'all'
                ? ` · ${YZT_SEG_LABEL[yztSeg]}`
                : '')
        : (feed.quality === 'error' ? '未取到' : '')

  return (
    <div className="@container relative flex min-h-0 min-w-0 flex-1 flex-col">
      <PanelToolbar className="justify-between">
        {/* 左侧：一级池子切换 + 紧邻的池内子切分（明确包含关系，不跨池串门） */}
        <div className="flex flex-wrap items-center gap-1.5">
          <Segmented
            ariaLabel="池子页签"
            value={activePoolTab}
            options={tabOptions}
            onChange={setTab}
          />
          {!screenActive && tab === 'zt' && !compactToolbar && (
            <>
              <ToolbarSep />
              <Segmented
                ariaLabel="涨停板数细分"
                value={seg}
                options={ztSegOptions}
                onChange={setSeg}
              />
            </>
          )}
          {!screenActive && tab === 'yzt' && !compactToolbar && (
            <>
              <ToolbarSep />
              <Segmented
                ariaLabel="昨涨停表现细分"
                value={yztSeg}
                options={yztSegOptions}
                onChange={setYztSeg}
              />
            </>
          )}
        </div>

        {/* 右侧：视图分组方式 + 真正的跨日复盘专题 */}
        <div className="flex flex-wrap items-center gap-1">
          {!screenActive && tab === 'zt' && (
            compactToolbar ? (
              <PopoverPanel
                ariaLabel="涨停细分与题材分组"
                width={228}
                trigger={({open, toggle, ref}) => (
                  <ToolbarButton
                    ref={ref}
                    active={open || hasZtSub}
                    onClick={toggle}
                    title="板数细分与按题材分组"
                  >
                    <SlidersHorizontal size={12} />
                    <span>{seg === 'first' ? '首板' : seg === 'lb' ? '连板' : view === 'theme' ? '按题材' : '细分'}</span>
                  </ToolbarButton>
                )}
              >
                {() => (
                  <div className="flex flex-col gap-2.5">
                    <div className="flex flex-col gap-1">
                      <span className="text-[11px] text-faint">池内板数拆分</span>
                      <Segmented
                        ariaLabel="涨停板数细分"
                        value={seg}
                        options={ztSegOptions}
                        onChange={setSeg}
                        className="w-full justify-between"
                      />
                    </div>
                    <div className="flex items-center justify-between border-t border-row-line pt-2">
                      <span className="text-[11.5px] text-muted">按首词题材归组</span>
                      <ToolbarButton
                        active={view === 'theme'}
                        variant="subtle"
                        onClick={() => applyParams({view: view === 'theme' ? 'list' : 'theme'})}
                      >
                        {view === 'theme' ? '已开启' : '开启'}
                      </ToolbarButton>
                    </div>
                  </div>
                )}
              </PopoverPanel>
            ) : (
              <ToolbarButton
                active={view === 'theme'}
                onClick={() => applyParams({view: view === 'theme' ? 'list' : 'theme'})}
                title="切换为按涨停原因首词分组展示"
              >
                按题材
              </ToolbarButton>
            )
          )}

          {!screenActive && tab === 'yzt' && compactToolbar && (
            <PopoverPanel
              ariaLabel="昨涨停表现细分"
              width={216}
              trigger={({open, toggle, ref}) => (
                <ToolbarButton
                  ref={ref}
                  active={open || hasYztSub}
                  onClick={toggle}
                  title="昨涨停今日晋级/断板细分"
                >
                  <SlidersHorizontal size={12} />
                  <span>{hasYztSub ? YZT_SEG_LABEL[yztSeg] : '细分'}</span>
                </ToolbarButton>
              )}
            >
              {() => (
                <div className="flex flex-col gap-1">
                  <span className="text-[11px] text-faint">今日晋级结果</span>
                  <Segmented
                    ariaLabel="昨涨停表现细分"
                    value={yztSeg}
                    options={yztSegOptions}
                    onChange={setYztSeg}
                    className="w-full justify-between"
                  />
                </div>
              )}
            </PopoverPanel>
          )}

          <SelectMenu
            ariaLabel="命名筛选"
            variant={screenActive ? 'subtle' : 'quiet'}
            leadingDot={screenActive ? 'bg-accent' : undefined}
            value={preset}
            menuMinWidth={228}
            options={presetOptions}
            onChange={next => {
              setSeg('all')
              setYztSeg('all')
              applyParams({screen: next})
            }}
            title={screenRes?.filters || '跨日连板与历史归档专题筛选'}
            className={cn(screenActive && 'bg-row-on font-medium text-accent ring-1 ring-accent/25')}
          />

          {screenActive && (
            <>
              <button
                type="button"
                className="ib size-[24px]"
                aria-label="退出跨日筛选"
                title="退出跨日筛选，返回当日四池"
                onClick={clearScreen}
              >
                <X size={13} />
              </button>
              <button
                type="button"
                className="ib size-[24px]"
                aria-label="刷新当前筛选"
                title="重新执行当前跨日筛选"
                disabled={screenEntry?.loading}
                onClick={refreshScreen}
              >
                <RefreshCw size={12} className={cn(screenEntry?.loading && 'motion-safe:animate-spin')} />
              </button>
            </>
          )}

          {shown.length > 0 && (
            <ToolbarButton
              variant="quiet"
              onClick={() => setBulkOpen(true)}
              title={`将当前 ${shown.length} 只标的一键批量加入自选或固定分组`}
            >
              批量加自选({shown.length})
            </ToolbarButton>
          )}

          {sortHidden && !screenActive && (
            <SelectMenu
              ariaLabel="排序字段"
              variant="quiet"
              prefix="按"
              value={sortKey}
              options={sortOptions}
              onChange={k => sortBy(k)}
              title="这一档宽度下排序列已收起，排序仍在这里切换"
            />
          )}
        </div>
      </PanelToolbar>

      {screenActive && screenErr && (
        <PanelStatusBar
          tone={screenStatus === 'stale' ? 'stale' : 'error'}
          asOf={screenDate}
        >
          「{preset}」{screenStatus === 'stale' ? '本次未更新，保留上次筛选' : '未取到'}：{screenErr}
        </PanelStatusBar>
      )}
      {screenActive && screenStatus === 'partial' && screenRes && (
        <PanelStatusBar
          tone="partial"
          title={Object.entries(screenEntry?.errors ?? {}).map(([date, reason]) => date + '：' + reason).join('\n')}
        >
          可用日期不全，当前显示已取部分的筛选结果{screenRows.length ? '' : '（已取部分未命中）'}
        </PanelStatusBar>
      )}
      {screenActive && screenStatus === 'empty' && screenRes && (
        <PanelStatusBar tone="empty">
          「{preset}」命中 0 家（池子基数 {screenRes.total}）{screenRes.filters ? ' · ' + screenRes.filters : ''}
        </PanelStatusBar>
      )}
      {!screenActive && errored && (
        <PanelStatusBar tone="partial" title={data?.errors[errKey]}>
          {errorText({[errKey]: data?.errors[errKey] || '本次未更新'})}（不是 0 家）
        </PanelStatusBar>
      )}
      {!screenActive && !errored && tab === 'zt' && data?.errors.THS && (
        <PanelStatusBar tone="partial" title={errorDetail({THS: data.errors.THS})}>
          {errorText({THS: data.errors.THS})}（涨停列表照常展示，涨停原因与板型暂缺）
        </PanelStatusBar>
      )}

      {!mini && marks && (
        <div data-wb-rownote className="flex flex-none items-baseline gap-1.5 px-3.5 pb-1 text-[11px] text-accent">
          <span className="truncate">标记 {marks.codes.length} 只{marks.note ? `：${marks.note}` : ''}</span>
        </div>
      )}

      {screenActive ? table : <FeedGate feed={feed} loading="正在取池子快照…">{() => table}</FeedGate>}

      <PanelFoot left={footLeft} right={footRight} />
      <span
        className="sr-only"
        data-ztpool={tab}
        data-seg={seg}
        data-yzt-seg={yztSeg}
        data-view={view}
        data-screen={preset}
        data-screen-status={screenActive ? (screenEntry?.loading && !screenRes ? 'loading' : screenStatus) : ''}
        data-groups={groups.length}
        data-sort={sortKey}
        data-asc={asc ? '1' : '0'}
        data-err={errored ? '1' : '0'}
        data-mini={mini ? '1' : '0'}
        data-w={w}
        data-h={h}
        data-cols={cols.map(c => c.key).join(',')}
        title={screenActive ? screenInputSources : undefined}
      />
      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
      <BulkWatchlistPicker
        open={bulkOpen}
        items={shown.map(r => ({code: normalizeCode(r.code), name: r.name, price: r.price ?? undefined}))}
        title={screenActive ? `将「${preset}」命中批量加入自选` : `将「${TAB_LABEL[tab]}池」批量加入自选`}
        defaultNewGroupName={screenActive ? preset : ''}
        onClose={() => setBulkOpen(false)}
      />
    </div>
  )
}
