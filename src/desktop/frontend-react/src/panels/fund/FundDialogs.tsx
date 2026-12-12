import {useEffect, useRef, useState, type ReactNode} from 'react'
import {createPortal} from 'react-dom'
import {useChartThemeVersion, useEChartsHost} from '../../views/EChartsHost'
import {X} from 'lucide-react'
import {PanelEmpty} from '../../canvas/PanelStates'
import {chartPalette} from '../../lib/chartTheme'
import {cn} from '../../lib/cn'
import {ScrollArea} from '../../ui/ScrollArea'
import {dirClass, fmtPct} from '../../lib/format'
import {
  FUND_PERIODS, growthText, isOnExchangeFund, navText, priceText, ratioText,
  type Bar, type FundKlt,
} from './model'
import {useFundKline, useHistory, useHoldings} from './projection'

// 基金两个弹窗（迁移序 20）：十大持仓、历史净值（多周期净值 K 线 + 近 30 条净值）。
// 只在打开时订阅对应的共享投影（关掉即退订），换周期＝换 key 重取，不另算第二份。

function Modal({label, title, sub, onClose, children}: {
  label: string
  title: string
  sub?: ReactNode
  onClose: () => void
  children: ReactNode
}) {
  const closeRef = useRef<HTMLButtonElement>(null)
  useEffect(() => { closeRef.current?.focus() }, [])
  // Esc 只关本弹窗并截住传播：容器自己的 Esc（收菜单等）此时不跟着触发
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      onClose()
    }
    document.addEventListener('keydown', onKey, true)
    return () => document.removeEventListener('keydown', onKey, true)
  }, [onClose])

  return createPortal(
    <div
      className="fixed inset-0 z-50 grid place-items-center bg-black/20 p-4"
      onPointerDown={e => { if (e.target === e.currentTarget) onClose() }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={label}
        className="anim-float flex max-h-[86vh] w-[640px] max-w-[94vw] flex-col rounded-panel border border-line bg-float shadow-float"
      >
        <header className="flex flex-none items-start justify-between gap-3 border-b border-inner px-4 py-2.5">
          <div className="min-w-0">
            <h2 className="truncate text-[13px] font-semibold">{title}</h2>
            {sub && <div className="num mt-0.5 text-[11.5px] text-muted">{sub}</div>}
          </div>
          <button ref={closeRef} type="button" className="ib" aria-label={`关闭${label}`} title="关闭" onClick={onClose}>
            <X size={15} />
          </button>
        </header>
        {children}
      </div>
    </div>,
    document.body,
  )
}

/** 十大持仓：名称 / 占比 / 最新价 / 涨跌幅；空表写明「可能没披露，也可能取数失败」。 */
export function HoldingsDialog({code, name, onClose}: {code: string; name: string; onClose: () => void}) {
  const feed = useHoldings(code)
  const d = feed.data
  return (
    <Modal label="十大持仓" title={`十大持仓 · ${name} ${code}`} sub={d?.quarter ? `报告期 ${d.quarter}` : undefined} onClose={onClose}>
      <div
        className="flex min-h-0 flex-1 flex-col"
        data-fund-holdings={code}
        data-fund-holdings-rows={d ? String(d.rows.length) : ''}
        data-fund-holdings-quarter={d?.quarter ?? ''}
      >
        {feed.quality === 'error' && d && (
          <p className="mx-4 mt-2 flex-none rounded-ctl bg-hover px-2.5 py-1.5 text-[12px] text-muted ring-1 ring-line">
            本次未更新，显示上一份：{feed.error}
          </p>
        )}
        {!d ? (
          <PanelEmpty>{feed.quality === 'error' ? feed.error : '正在取十大持仓…'}</PanelEmpty>
        ) : d.rows.length === 0 ? (
          <PanelEmpty>{d.note}</PanelEmpty>
        ) : (
          // 宽表接进公共滚动区（审计 L1-05）：横向溢出时按同一套手势横滑、横条随组件显隐；
          // 主列：名称——吸收剩余宽度，其余列固定宽
          <ScrollArea>
            <table className="tbl">
              <thead className="sticky top-0 z-(--z-sticky) bg-panel">
                <tr>
                  <th className="w-[32px] text-left">#</th>
                  <th className="min-w-0 text-left">名称</th>
                  <th className="w-[76px]">占比</th>
                  <th className="w-[76px]">最新价</th>
                  <th className="w-[76px]">涨跌幅</th>
                </tr>
              </thead>
              <tbody>
                {d.rows.map(r => (
                  <tr key={`${r.code}-${r.rank}`}>
                    <td className="num text-left text-faint">{r.rank}</td>
                    <td className="min-w-0 text-left">
                      <div className="flex min-w-0 items-baseline gap-1.5">
                        <span className="truncate font-medium">{r.name}</span>
                        <span className="num flex-none text-[10.5px] text-faint">{r.code}</span>
                      </div>
                    </td>
                    <td className="num">{ratioText(r.ratio)}</td>
                    <td className={cn('num', dirClass(r.changeRate))}>{priceText(r.price)}</td>
                    <td className={cn('num', dirClass(r.changeRate))}>{growthText(r.changeRate)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollArea>
        )}
      </div>
      <footer className="flex-none border-t border-inner px-4 py-2 text-[11px] text-faint">
        <p>占比为占基金净资产的比例；报告期取最近一期季报。价格与涨跌幅为最新行情，取不到时显示「—」。</p>
      </footer>
    </Modal>
  )
}

// —— 历史净值（多周期 K 线 + 近 30 条净值）——

export function HistoryDialog({code, name, onClose}: {code: string; name: string; onClose: () => void}) {
  // 周期状态放在本地：同一只基金在弹窗里换周期只影响这张图，不写进容器参数
  const [period, setPeriod] = useState<FundKlt>('101')
  const onExchange = isOnExchangeFund(code)
  const kline = useFundKline(code, period)
  const hist = useHistory(code)
  const data = hist.data
  const bars = kline.data?.bars ?? []

  return (
    <Modal
      label="历史净值"
      title={`历史净值 · ${name} ${code}`}
      sub={
        <span>
          {onExchange ? '场内基金（ETF/LOF）：收盘价口径' : '场外基金：单位净值口径'}
          {kline.data?.source ? ` · 来源 ${kline.data.source}` : ''}
          {kline.data?.adjustment === 'qfq' ? ' · 前复权' : null}
          {kline.data?.adjustment === 'none' ? ' · 不复权' : null}
          {kline.data?.adjustment === 'unknown' ? ' · 复权口径未知' : null}
        </span>
      }
      onClose={onClose}
    >
      <div className="flex flex-none items-center gap-1 px-4 py-2">
        <div className="seg" role="group" aria-label="净值 K 线周期">
          {FUND_PERIODS.map(p => (
            <button key={p.klt} type="button" aria-pressed={period === p.klt} onClick={() => setPeriod(p.klt)} className="text-[11.5px]">
              {p.label}
            </button>
          ))}
        </div>
        <span className="flex-1" />
        <span className="num text-[11px] text-faint">{bars.length ? `${bars.length} 根` : '无 K 线'}</span>
        {kline.quality === 'error' && <small className="text-[11px] text-up" title={kline.error ?? undefined}>本次未更新</small> /* 非方向色：数据陈旧提示（不是涨跌） */}
      </div>

      <div className="@container min-h-[180px] flex-1 px-4" data-fund-klt={period} data-fund-kline-bars={String(bars.length)}>
        {bars.length === 0 ? (
          <PanelEmpty>{kline.data?.note ?? kline.error ?? '正在取净值 K 线…'}</PanelEmpty>
        ) : (
          <KLineChart bars={bars} onExchange={onExchange} />
        )}
      </div>

      <div
        className="@container min-h-0 max-h-[36vh] flex-1 overflow-y-auto border-t border-inner"
        data-fund-history-rows={data ? String(data.rows.length) : ''}
      >
        {data?.rows.length ? (
          <table className="tbl">
            <thead className="sticky top-0 z-(--z-sticky) bg-panel">
              <tr>
                <th className="w-[100px] text-left">日期</th>
                <th className="w-[84px]">{onExchange ? '收盘价' : '单位净值'}</th>
                {!onExchange && <th className="w-[84px]">累计净值</th>}
                <th className="w-[80px]">日涨幅</th>
                {!onExchange && <th className="w-[76px] @max-[520px]:hidden">申购</th>}
                {!onExchange && <th className="w-[76px] @max-[520px]:hidden">赎回</th>}
              </tr>
            </thead>
            <tbody>
              {data.rows.map(r => (
                <tr key={r.date}>
                  <td className="num text-left">{r.date || '—'}</td>
                  <td className="num">{navText(r.netValue)}</td>
                  {!onExchange && <td className="num">{navText(r.accumValue)}</td>}
                  <td className={cn('num', dirClass(r.dailyGrowth))}>{fmtPct(r.dailyGrowth)}</td>
                  {!onExchange && <td className="truncate text-[11px] text-muted @max-[520px]:hidden">{r.buyStatus ?? '—'}</td>}
                  {!onExchange && <td className="truncate text-[11px] text-muted @max-[520px]:hidden">{r.sellStatus ?? '—'}</td>}
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <PanelEmpty>{data?.note ?? (hist.quality === 'error' ? hist.error : '正在取历史净值…')}</PanelEmpty>
        )}
      </div>
    </Modal>
  )
}

// —— 净值 K 线：场内用蜡烛（真实开高低收），场外用收盘连线（Go 侧 OHLC 全等于净值，画蜡烛会是一条线）——

function KLineChart({bars, onExchange}: {bars: Bar[]; onExchange: boolean}) {
  const themeVersion = useChartThemeVersion()
  const {ref: box, chart} = useEChartsHost({renderer: 'canvas'})

  useEffect(() => {
    if (!chart) return
    const p = chartPalette()
    const closes = bars.map(b => b.close)
    const ma = (n: number) => bars.map((_, i) => {
      if (i + 1 < n) return null
      const seg = closes.slice(i + 1 - n, i + 1)
      if (seg.some(v => v == null)) return null
      const sum = seg.reduce<number>((s, v) => s + (v as number), 0)
      return Number((sum / n).toFixed(4))
    })
    const priceSeries = onExchange
      ? {
          name: '收盘价',
          type: 'candlestick' as const,
          data: bars.map(b => [b.open, b.close, b.low, b.high]),
          itemStyle: {color: p.up, color0: p.down, borderColor: p.up, borderColor0: p.down},
        }
      : {
          name: '单位净值',
          type: 'line' as const,
          data: closes,
          showSymbol: false,
          lineStyle: {width: 1.6, color: p.accent},
          itemStyle: {color: p.accent},
        }
    chart.setOption({
      animation: false,
      grid: {left: 6, right: 10, top: 22, bottom: 22, containLabel: true},
      tooltip: {
        trigger: 'axis',
        backgroundColor: p.float,
        borderColor: p.line,
        textStyle: {color: p.fg, fontSize: 11},
        axisPointer: {type: 'cross', lineStyle: {color: p.faint, type: 'dashed', width: 1}, crossStyle: {color: p.faint, type: 'dashed', width: 1}, label: {backgroundColor: p.dark ? '#303136' : '#27272a', color: '#f4f4f5', fontSize: 10}},
      },
      legend: {top: 0, itemWidth: 12, itemHeight: 2, textStyle: {color: p.faint, fontSize: 10}},
      xAxis: {
        type: 'category',
        data: bars.map(b => b.day),
        axisLine: {lineStyle: {color: p.line}},
        axisTick: {show: false},
        axisLabel: {color: p.faint, fontSize: 10, hideOverlap: true},
      },
      yAxis: {
        type: 'value',
        scale: true,
        axisLine: {show: false},
        splitLine: {lineStyle: {color: p.grid}},
        axisLabel: {color: p.faint, fontSize: 10, formatter: (v: number) => v.toFixed(3)},
      },
      dataZoom: [{type: 'inside', start: Math.max(0, 100 - (120 / Math.max(1, bars.length)) * 100), end: 100}],
      series: [
        priceSeries,
        ...(onExchange ? [] : [
          {name: 'MA5', type: 'line' as const, data: ma(5), showSymbol: false, lineStyle: {width: 1, color: p.up}, itemStyle: {color: p.up}, emphasis: {disabled: true}},
          {name: 'MA20', type: 'line' as const, data: ma(20), showSymbol: false, lineStyle: {width: 1, color: p.down}, itemStyle: {color: p.down}, emphasis: {disabled: true}},
        ]),
      ],
    }, true)
  }, [chart, bars, onExchange, themeVersion])

  return <div ref={box} className="h-full min-h-[180px] w-full" />
}
