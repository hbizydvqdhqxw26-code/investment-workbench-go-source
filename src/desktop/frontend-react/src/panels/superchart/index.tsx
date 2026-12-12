import {useCallback, useEffect, useMemo, useState} from 'react'
import {app, panelLink, panelSymbol, type SymbolRef} from '../../core/appState'
import {backend} from '../../core/backend'
import {execute} from '../../core/commands'
import {definePanel, type PanelProps, type Snapshot} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {useStore} from '../../core/store'
import {cleanSymbolName, ensureSymbolName, knownSymbolName, symbolNameStore} from '../../core/symbolName'
import {showToast} from '../../core/toast'
import {unitsOf} from '../../core/units'
import {normalizeCode, normalizeQuoteInput} from '../../lib/contract'
import {superchartTarget, takeSuperchartTarget} from '../../superchart/target'
import type {Period} from '../dayk/period'
import {peekKlineTemplate, type RequestedAdjust} from '../klineTemplate/projection'
import {MinuteView} from '../minute/MinuteView'
import {NoticeView} from '../notice/NoticeView'
import {OrderBookView} from '../orderbook/OrderBookView'
import {ResearchView} from '../research/ResearchView'
import type {RightDrawerWidgetDef, WatchItem} from '../superchartShowroom/RightDrawer'
import {displayFishStatus} from '../klineTemplate/klineEngine'
import {SuperchartShowroomView} from '../superchartShowroom/SuperchartShowroomView'
import {WatchlistView} from '../watchlist/WatchlistView'
import {useWatchlist} from '../watchlist/projection'
import {resolveSuperchartStarToggle} from './starToggle'

// 超级图表画布组件（全面切换至全新超级图表底座）：
//  - 复用桌面端在线取数 / SQLite 深翻页 / 真实自选 / 全市场搜股 / 联动组 / 最大化宿主；
//  - 保留 panel type: 'superchart'，兼容已有存档布局零迁移；
//  - 实时上报 (code, adjust, klt) 供 AI 侧栏通过 peekKlineTemplate 读取当前图表快照。

const PROJECTION = '超级图表复用 klineTemplate / dayk 共享在线取数与本地历史库，附 4 组原式与扩展指标'
const DEFAULT_SYMBOL: SymbolRef = {code: 'sz300750', name: '宁德时代', type: 'stock'}

interface ActiveChartMeta {
  code: string
  name: string
  adjust: RequestedAdjust
  klt: Period
}

const activeChartMeta = new Map<string, ActiveChartMeta>()

function inferKind(code: string, name: string): WatchItem['kind'] {
  const c = code.toLowerCase()
  if (/^(sh000|sz399|bj899)/.test(c)) return '指数'
  if (/^(sh11|sz12)/.test(c) || name.includes('转债')) return '转债'
  return '个股'
}

function View({panel, maximized}: PanelProps) {
  const link = panelLink(panel)
  const linkedSym = useStore(app, s => panelSymbol(panel, s))
  const theme = useStore(app, s => s.theme)
  const upDown = useStore(app, s => s.upDown)
  const pendingTarget = useStore(superchartTarget, s => s)
  const watchlistFeed = useWatchlist()

  const [docTick, setDocTick] = useState(0)
  const [extraItems, setExtraItems] = useState<WatchItem[]>([])
  const [jumpRequest, setJumpRequest] = useState<{seq: number; studies?: string[]; triggerDate?: string} | null>(null)

  // 监听 <html> 的 data-theme / data-updown 变化（兼容 system 跟随系统深浅色），即时重绘 LWC 画布
  useEffect(() => {
    const el = document.documentElement
    const obs = new MutationObserver(() => setDocTick(t => t + 1))
    obs.observe(el, {attributes: true, attributeFilter: ['data-theme', 'data-updown']})
    return () => obs.disconnect()
  }, [])

  // 响应式消费右键跳转 / 键盘精灵写入的 superchartTarget（即使超级图表已挂载也能立即切股）
  useEffect(() => {
    if (!pendingTarget) return
    const target = takeSuperchartTarget()
    if (!target?.code) return
    const code = normalizeCode(target.code) || target.code.trim().toLowerCase()
    const name = cleanSymbolName(target.name, code)
    if (link === 'none') {
      void execute('link.setSymbol', {link: 'none', panelId: panel.id, code, name})
    } else {
      void execute('link.setSymbol', {link, panelId: panel.id, code, name})
    }
    setExtraItems(prev => {
      if (prev.some(i => i.code.toLowerCase() === code.toLowerCase())) return prev
      const label = name ?? knownSymbolName(code) ?? code.toUpperCase()
      return [{code, name: label, kind: inferKind(code, label), price: null, pct: null}, ...prev].slice(0, 20)
    })
    if ((target.studies && target.studies.length > 0) || target.triggerDate) {
      setJumpRequest(prev => ({
        seq: (prev?.seq ?? 0) + 1,
        studies: target.studies,
        triggerDate: target.triggerDate,
      }))
    }
  }, [pendingTarget, link, panel.id])

  const rawActiveSymbol: SymbolRef = useMemo(() => {
    if (linkedSym?.code) return linkedSym
    const first = watchlistFeed.data?.rows[0]
    if (first) return {code: first.code, name: first.name, type: 'stock'}
    return DEFAULT_SYMBOL
  }, [linkedSym, watchlistFeed.data?.rows])

  const cachedSymbolName = useStore(symbolNameStore, s => knownSymbolName(rawActiveSymbol.code, s))

  const activeSymbol: SymbolRef = useMemo(() => {
    const code = rawActiveSymbol.code
    const explicit = cleanSymbolName(rawActiveSymbol.name, code)
    if (explicit) return explicit === rawActiveSymbol.name ? rawActiveSymbol : {...rawActiveSymbol, name: explicit}
    const low = code.toLowerCase()
    const wlMatch = watchlistFeed.data?.rows.find(r => r.code.toLowerCase() === low)
    const fromWl = wlMatch ? cleanSymbolName(wlMatch.name, code) : undefined
    const resolved = fromWl ?? cachedSymbolName
    return resolved ? {...rawActiveSymbol, name: resolved} : {...rawActiveSymbol, name: undefined}
  }, [rawActiveSymbol, watchlistFeed.data?.rows, cachedSymbolName])

  // 当标的来自缺名入口（布局恢复/外部命令/非自选代码）时，自动向后端证券目录回填真实中文简称。
  useEffect(() => {
    if (!activeSymbol.code || activeSymbol.type === 'sector' || activeSymbol.name) return
    void ensureSymbolName(activeSymbol.code, q => backend().GetStockList(q))
  }, [activeSymbol.code, activeSymbol.type, activeSymbol.name])

  const starredCodes = useMemo(() => {
    const set = new Set<string>()
    for (const r of watchlistFeed.data?.rows ?? []) {
      set.add(r.code.toLowerCase())
    }
    return set
  }, [watchlistFeed.data?.rows])

  const universe: WatchItem[] = useMemo(() => {
    const seen = new Set<string>()
    const list: WatchItem[] = []
    for (const r of watchlistFeed.data?.rows ?? []) {
      const key = r.code.toLowerCase()
      if (seen.has(key)) continue
      seen.add(key)
      list.push({
        code: r.code,
        name: r.name,
        kind: inferKind(r.code, r.name),
        price: r.price,
        pct: r.pct,
      })
    }
    for (const ex of extraItems) {
      const key = ex.code.toLowerCase()
      if (seen.has(key)) continue
      seen.add(key)
      list.push(ex)
    }
    const curKey = activeSymbol.code.toLowerCase()
    if (!seen.has(curKey)) {
      list.unshift({
        code: activeSymbol.code,
        name: activeSymbol.name ?? activeSymbol.code,
        kind: inferKind(activeSymbol.code, activeSymbol.name ?? activeSymbol.code),
        price: null,
        pct: null,
      })
    }
    return list
  }, [watchlistFeed.data?.rows, extraItems, activeSymbol.code, activeSymbol.name])

  const handleChangeSymbol = useCallback(
    (item: WatchItem) => {
      const code = normalizeCode(item.code) || item.code.trim().toLowerCase()
      if (link === 'none') {
        void execute('link.setSymbol', {link: 'none', panelId: panel.id, code, name: item.name})
      } else {
        void execute('link.setSymbol', {link, panelId: panel.id, code, name: item.name})
      }
    },
    [link, panel.id],
  )

  const handleAddToUniverse = useCallback((item: WatchItem) => {
    setExtraItems(prev => {
      if (prev.some(i => i.code.toLowerCase() === item.code.toLowerCase())) return prev
      return [item, ...prev].slice(0, 20)
    })
  }, [])

  const handleToggleStar = useCallback(
    (code: string) => {
      const decision = resolveSuperchartStarToggle(code, watchlistFeed.data?.rows ?? [], normalizeQuoteInput)
      if (decision.action === 'remove') {
        void execute('watchlist.remove', {code: decision.code}).then(r => {
          if (!r.ok) showToast(r.error, {tone: 'error'})
          else showToast(`已移出自选 ${decision.code.toUpperCase()}`)
        })
      } else {
        void execute('watchlist.add', {code: decision.code}).then(r => {
          if (!r.ok) showToast(r.error, {tone: 'error'})
          else showToast(`已加入自选 ${decision.code.toUpperCase()}`)
        })
      }
    },
    [watchlistFeed.data?.rows],
  )

  const handleToggleFullscreen = useCallback(() => {
    void execute(maximized ? 'panel.restore' : 'panel.maximize', {panelId: panel.id})
  }, [maximized, panel.id])

  const handleOpenStockContext = useCallback((item: WatchItem) => {
    void execute('stock.openContext', {
      code: item.code,
      name: item.name,
      ...(item.sector ? {bk: item.sector.bk, sector: item.sector.name} : {}),
    })
  }, [])

  const handleContextStateChange = useCallback(
    (ctx: {code: string; adjust: RequestedAdjust; klt: Period}) => {
      activeChartMeta.set(panel.id, {
        code: ctx.code,
        name: activeSymbol.name ?? ctx.code,
        adjust: ctx.adjust,
        klt: ctx.klt,
      })
    },
    [panel.id, activeSymbol.name],
  )

  const themeKey = `${theme}:${upDown}:${docTick}`
  const isLive = backend().kind === 'wails' || import.meta.env.DEV

  const handleWatchlistRowSelect = useCallback(
    (code: string, name?: string) => {
      const norm = normalizeCode(code) || code.trim().toLowerCase()
      const displayName = cleanSymbolName(name, norm)
      if (link === 'none') {
        void execute('link.setSymbol', {link: 'none', panelId: panel.id, code: norm, name: displayName})
      } else {
        void execute('link.setSymbol', {link, panelId: panel.id, code: norm, name: displayName})
      }
    },
    [link, panel.id],
  )

  // 右侧自由双槽位组件目录（只放与当前个股高度相关的组件，用户可任意上下搭配/互换/折叠/关闭）
  const drawerWidgets = useMemo<readonly RightDrawerWidgetDef[]>(
    () => [
      {
        id: 'watchlist',
        label: '自选',
        render: () => <WatchlistView panel={panel} onSelectRow={handleWatchlistRowSelect} />,
      },
      {
        id: 'minute',
        label: '分时',
        render: () => <MinuteView panel={panel} />,
      },
      {
        id: 'overview',
        label: '概览',
        render: ctx => ctx.defaultOverview,
      },
      {
        id: 'orderbook',
        label: '盘口',
        render: () => <OrderBookView panel={panel} />,
      },
      {
        id: 'notice',
        label: '公告',
        render: () => <NoticeView panel={panel} />,
      },
      {
        id: 'research',
        label: '研报',
        render: () => <ResearchView panel={panel} />,
      },
    ],
    [panel, handleWatchlistRowSelect],
  )

  return (
    <div className="h-full min-h-0">
      <SuperchartShowroomView
        symbol={activeSymbol}
        universe={universe}
        themeKey={themeKey}
        liveMarket={isLive}
        embedded
        maximized={Boolean(maximized)}
        starredCodes={starredCodes}
        onToggleFullscreen={handleToggleFullscreen}
        onToggleStar={handleToggleStar}
        onContextStateChange={handleContextStateChange}
        drawerWidgets={drawerWidgets}
        defaultTopWidgetId="watchlist"
        defaultBottomWidgetId="overview"
        onChangeSymbol={handleChangeSymbol}
        onAddToUniverse={handleAddToUniverse}
        onOpenStockContext={handleOpenStockContext}
        jumpRequest={jumpRequest}
      />
    </div>
  )
}

export const superchartPanel = definePanel({
  type: 'superchart',
  title: '超级图表',
  description: '专业 K 线工作台：25 项经典与观澜原式指标、矢量画线、多图联动、K 线盲训回放与左滑深翻页。',
  keywords: 'superchart chaotu kxian tubiao',
  group: '图表',
  projection: PROJECTION,
  commands: ['link.setSymbol', 'stock.openContext', 'watchlist.add', 'watchlist.remove'],
  minPxW: 520,
  minPxH: 340,
  defaultW: 12,
  defaultH: 24,
  headerSymbol: false,
  snapshot(panel): Snapshot {
    const meta = panel ? activeChartMeta.get(panel.id) : undefined
    const sym = panel ? panelSymbol(panel, app.get()) : null
    const code = meta?.code ?? sym?.code
    const name = meta?.name ?? sym?.name ?? code ?? ''
    const adjust: RequestedAdjust = meta?.adjust ?? 'qfq'
    const klt: Period = meta?.klt ?? '101'
    if (!code) {
      return {
        type: 'superchart',
        source: 'live',
        projection: PROJECTION,
        params: {},
        asOf: null,
        fetchedAt: null,
        status: 'unavailable',
        errors: {},
        note: '当前尚未选定超级图表标的',
        data: null,
      }
    }
    const f = peekKlineTemplate({code, name, type: sym?.type ?? 'stock'}, adjust, klt)
    const d = f.data
    const lastBar = d?.bars.at(-1) ?? null
    const lastSrc = d?.rows.at(-1) ?? null
    return {
      type: 'superchart',
      source: 'live',
      projection: PROJECTION,
      params: {code, klt, adjust: d?.adjust ?? adjust},
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!d, !!d && d.bars.length === 0),
      errors: f.error ? {kline: f.error} : {},
      note: (d as {sourceNote?: string | null} | null)?.sourceNote ?? d?.periodGuard.note ?? null,
      provider: d?.source || null,
      units: unitsOf(['volume', 'amount', 'turnover', 'amp']),
      data: d
        ? {
            code,
            name,
            period: klt,
            adjust: d.adjust,
            bar_count: d.bars.length,
            latest_bar: lastBar
              ? {
                  day: lastBar.day,
                  time: lastBar.time ?? null,
                  open: lastBar.open,
                  high: lastBar.high,
                  low: lastBar.low,
                  close: lastBar.close,
                  pct: lastBar.pct,
                  volume: lastBar.volume,
                  amount: lastBar.amount,
                  turnover: lastBar.turnover,
                }
              : null,
            source_signals: lastSrc
              ? {
                  td: lastSrc.tdText,
                  box_z: lastSrc.boxText,
                  perfect_vol: lastSrc.volText,
                  fish: displayFishStatus(lastSrc),
                }
              : null,
          }
        : null,
    }
  },
  View,
})
