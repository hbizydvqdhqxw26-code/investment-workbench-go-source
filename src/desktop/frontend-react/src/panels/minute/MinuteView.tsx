import {useMemo, useState} from 'react'
import {app, panelSymbol, type SymbolRef} from '../../core/appState'
import {annotationsFor} from '../../core/annotations'
import {backend} from '../../core/backend'
import type {BoardCatalogEntry} from '../../core/boardCatalog'
import {useStore} from '../../core/store'
import {clearCursorSync, cursorSync} from '../../core/uiState'
import type {PanelProps} from '../../core/panels'
import {FeedRetryNote, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {InlineCitation} from '../../ui/HoverCard'
import {MinuteChart, type MinuteChartBenchmark} from '../../views/MinuteChart'
import {asOfText, footProvenance, priceDigits} from '../../lib/format'
import {isIndexCode, minutePct, minuteSlots, slotIndex, useMinute} from './projection'
import {minuteSourceLabel} from './model'
import {thsBoardID} from '../../lib/contract'
import {marksFrom} from './marks'
import {useMinuteMarks} from './marksFeed'
import {MinuteSectorPicker} from './MinuteSectorPicker'
import {StockLhbBadge, StockPoolBadge} from '../crossContext/CrossBadges'
import {
  bareCode6,
  matchSectorPulse,
  mergeIntradayEvents,
  normDate,
  type UnifiedMinuteEvent,
} from '../crossContext/model'
import {useAmbientMinute, useStockCrossContext} from '../crossContext/useCrossContext'

export function MinuteView({panel}: PanelProps) {
  const api = backend()
  const archive = api.minuteArchive
  const sym = useStore(app, s => panelSymbol(panel, s))
  const [sectorsByStock, setSectorsByStock] = useState(() => new Map<string, BoardCatalogEntry>())
  const feed = useMinute(sym)
  const cursor = useStore(cursorSync, s => s)
  const data = feed.data
  const code = sym?.code ?? null
  const thsBoard = thsBoardID(code ?? '')
  const isSectorSym = sym?.type === 'sector' || /^bk\d+$/i.test(code ?? '') || thsBoard !== null
  const isStockSym = !!code && !isSectorSym && !isIndexCode(code)
  const selectionKey = code ? `${archive?.date ?? 'current'}:${code}` : null
  const selectedSector = isStockSym && selectionKey ? sectorsByStock.get(selectionKey) ?? null : null
  const day = normDate(data?.date)
  const plottedCount = useMemo(() => data ? minuteSlots(data).filter(slot => slot.price != null).length : 0, [data])

  // 个股事件保留，板块异动只读手选板块的同日资料。
  const {stockMap, anchors} = useStockCrossContext(data?.date, !archive)
  const stockCross = useMemo(
    () => (isStockSym && code ? stockMap.get(bareCode6(code)) ?? null : null),
    [isStockSym, code, stockMap],
  )
  const sectorPulse = useMemo(
    () => day && selectedSector
      ? matchSectorPulse(selectedSector.name, anchors?.filter(anchor => normDate(anchor.time) === day), day)
      : null,
    [selectedSector, anchors, day],
  )

  const benchTarget = useMemo<SymbolRef | null>(() => selectedSector
    ? {code: selectedSector.bk, name: selectedSector.name, type: 'sector'}
    : null, [selectedSector])
  const benchFeed = useAmbientMinute(benchTarget)
  const {overlay: benchOverlay, status: benchStatus} = useMemo<{
    overlay: MinuteChartBenchmark | null
    status: string | null
  }>(() => {
    if (!selectedSector) return {overlay: null, status: null}
    if (!data?.points.length) return {overlay: null, status: feed.quality === 'loading' ? '等待个股分时' : '无个股分时'}
    if (!day) return {overlay: null, status: '个股交易日未知'}
    if (data.preClose == null || data.preClose <= 0) return {overlay: null, status: '个股缺昨收'}

    const bd = benchFeed.data
    if (benchFeed.quality === 'loading') return {overlay: null, status: '取数中…'}
    if (!bd?.points.length) return {overlay: null, status: archive ? '归档无同日分时' : '无可用分时'}
    if (normDate(bd.date) !== day) return {overlay: null, status: '无同日分时'}
    if (bd.preClose == null || bd.preClose <= 0) return {overlay: null, status: '板块缺昨收'}
    const pctBySlot = minuteSlots(bd).map(slot => minutePct(slot.price, bd.preClose))
    if (!pctBySlot.some(pct => pct != null)) return {overlay: null, status: '无可用分时'}
    return {
      overlay: {id: selectedSector.bk, label: selectedSector.name, date: day, pctBySlot},
      status: benchFeed.quality === 'error' ? '旧数据' : null,
    }
  }, [archive, benchFeed.data, benchFeed.quality, data, day, feed.quality, selectedSector])

  function chooseSector(sector: BoardCatalogEntry | null) {
    if (!selectionKey) return
    setSectorsByStock(previous => {
      const next = new Map(previous)
      if (sector) next.set(selectionKey, sector)
      else next.delete(selectionKey)
      return next
    })
  }

  const marksFeed = useMinuteMarks(archive || thsBoard ? null : code, data?.date ?? null)
  const rawMarks = useMemo(() => marksFrom(marksFeed.data, data?.date ?? null, slotIndex), [marksFeed.data, data?.date])
  const events = useMemo<UnifiedMinuteEvent[]>(
    () =>
      isStockSym
        ? mergeIntradayEvents({
            slotIndex,
            marks: rawMarks,
            pool: stockCross?.pool,
            sectorPulse,
          })
        : rawMarks.map((m): UnifiedMinuteEvent => ({slot: m.slot, time: m.time, label: m.label, kind: 'anomaly', bull: m.bull})),
    [isStockSym, rawMarks, stockCross?.pool, sectorPulse],
  )

  const ranges = useMemo(
    () => annotationsFor(panel, code, 'min').filter(item => item.kind === 'range'),
    [panel, code],
  )
  const stale = feed.quality === 'error' && !!data
  const simulated = api.kind === 'mock' && !archive
  const provider = data ? minuteSourceLabel[data.source] : ''
  const source = data ? (simulated ? '合成行情（样板）' : archive ? provider + '归档' : provider) : ''
  const asOfLabel = asOfText(feed.asOf, feed.fetchedAt)

  if (!sym) return <PanelEmpty>还没有选中证券。点自选或表格里的一行，或在命令面板执行 panel.setSymbol。</PanelEmpty>

  return (
    <MinuteChart
      series={data}
      seriesKey={sym.code}
      label={sym.name}
      digits={priceDigits(sym.code)}
      fill
      stale={stale}
      benchmark={benchOverlay}
      ranges={ranges}
      events={events}
      cursor={cursor}
      onLocalInput={clearCursorSync}
      slots={{
        controls: isStockSym && <MinuteSectorPicker key={selectionKey} selected={selectedSector} status={benchStatus} onSelect={chooseSector} />,
        readout: <>
          <StockPoolBadge pool={stockCross?.pool} stockName={sym.name} />
          <StockLhbBadge lhb={stockCross?.lhb} stockName={sym.name} />
        </>,
        status: stale && (
          <PanelStatusBar tone="stale" asOf={asOfLabel} action={<FeedRetryNote feed={feed} />}>
            本次未更新：{feed.error}
          </PanelStatusBar>
        ),
        empty: <PanelEmpty>{data
          ? '源已响应，当前暂无分时成交点（0 点）。'
          : feed.quality === 'error'
            ? archive ? '本批真实归档未收录所选标的的分时。' : <>{feed.error}<FeedRetryNote feed={feed} /></>
            : '正在取 ' + (sym.name ?? sym.code) + ' 分时…'}
        </PanelEmpty>,
        footer: (
          <PanelFoot
            left={
              data
                ? `${plottedCount} 点 · 分时${benchOverlay ? ` · 对照 ${benchOverlay.label}` : ''}`
                : (feed.quality === 'error' ? '未取到' : '')
            }
            right={data ? (
              <InlineCitation
                tone={stale || !data.date ? 'warn' : 'muted'}
                label={footProvenance(source || null, data.date ? asOfLabel : null, '日期未知')}
                heading="分时数据依据"
                badge={archive ? '真实回放' : simulated ? '演示数据' : stale ? '旧图缓存' : '实时/归档'}
                facts={[
                  {label: '取数通道', value: source},
                  {label: '交易日期', value: data.date ?? '日期未知'},
                  {label: '截至时点', value: asOfLabel},
                  {label: '有效采样', value: `${plottedCount} / 241 点`},
                  ...(archive ? [{label: '源记录 / 采集时点', value: `${data.points.length} 条 · ${archive.capturedAt}`}] : []),
                  ...(benchOverlay ? [{label: '板块对照', value: `${benchOverlay.label} · ${benchStatus ?? '同日昨收 0% 轴'}`}] : []),
                  {label: '量能单位', value: data.volumeUnit === 'unknown' ? '单位未知（原值）' : '手'},
                ]}
              />
            ) : (feed.quality === 'error' ? '未取到' : '')}
          />
        ),
      }}
    />
  )
}
