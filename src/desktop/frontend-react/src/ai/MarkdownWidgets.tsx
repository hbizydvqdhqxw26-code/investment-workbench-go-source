// 侧栏复盘富渲染（R-WB-200）：在 react-markdown 的 components 上接三类原位渲染——
//   · 行内股票代码 → 可点击联动胶囊（点一下让左侧画布跟过去），涨跌幅/正负金额套金融涨跌色；
//   · ```kpi / ```metric 围栏 → 2 列指标网格卡；
//   · ```echarts / ```chart 围栏 → 175px 迷你图（已装的 echarts 6.1.0，注入当前主题色）；
//   · Markdown 表格 → 独立横滚兜底；≥5 列给「卡片视图 / 表格视图」切换（384 窄栏可读）。
// 解析全部在 markdownWidgetsModel.ts（纯函数、可单测）；这里只画，不含口径。

import {useEffect, useMemo, useState, type ReactNode} from 'react'
import {Link2} from 'lucide-react'
import type {Components} from 'react-markdown'
import {app, panelLink} from '../core/appState'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {usePanelContainerSize} from '../core/panelBox'
import {pointer} from '../core/uiState'
import {cn} from '../lib/cn'
import {chartPalette, type ChartPalette} from '../lib/chartTheme'
import {useChartThemeVersion, useEChartsHost} from '../views/EChartsHost'
import {nameLinkPlanOf, type NameLink} from './nameLinkModel'
import {nameLinkTick} from './nameLinks'
import {
  cardOfRow,
  changeToneOf,
  isNumericText,
  isWideTable,
  parseChartBlock,
  parseKpiBlock,
  richSegmentsOf,
  tickerOfText,
  type CardRow,
  type ChartParse,
  type Ticker,
  type Tone,
} from './markdownWidgetsModel'

// —— hast 节点上的纯文本（react-markdown 固定 passNode，components 都能拿到 node）——

type HNode = {type?: string; value?: string; tagName?: string; properties?: Record<string, unknown>; children?: HNode[]}

function hastText(node?: HNode): string {
  if (!node) return ''
  if (node.type === 'text') return node.value ?? ''
  return (node.children ?? []).map(hastText).join('')
}

function langOf(pre?: HNode): string {
  const code = (pre?.children ?? []).find(c => c.tagName === 'code')
  const cls = code?.properties?.className
  const names = Array.isArray(cls) ? cls.map(String) : typeof cls === 'string' ? cls.split(/\s+/) : []
  const hit = names.find(n => n.startsWith('language-'))
  return hit ? hit.slice('language-'.length).toLowerCase() : ''
}

// —— 联动 ——

/** 点胶囊时让哪一组跟过去：用户刚点过的容器在「无」组就固定它自己，否则跟着它所在的联动组；没选中就动组 1。 */
function linkTicker(t: Ticker, name?: string): void {
  const sel = pointer.get().selectedPanel
  const panel = sel ? app.get().panels[sel] : undefined
  const params: Record<string, unknown> = {code: t.link, name}
  if (panel) {
    const l = panelLink(panel)
    if (l === 'none') {
      params.link = 'none'
      params.panelId = panel.id
    } else {
      params.link = l
    }
  } else {
    params.link = '1'
  }
  void execute('link.setSymbol', params)
}

// —— 股票胶囊 / 涨跌着色 ——

function toneClass(tone: Tone): string {
  return tone === 'up' ? 'text-up' : tone === 'down' ? 'text-down' : 'text-flat'
}

function TickerChip({ticker, name}: {ticker: Ticker; name?: string}) {
  return (
    <button
      type="button"
      className="chip md-ticker"
      title={`点击在画布查看 ${name ? `${name}（${ticker.code}）` : ticker.code}`}
      data-md-ticker={ticker.code}
      onClick={() => linkTicker(ticker, name)}
    >
      <Link2 size={11} className="md-ticker-icon" />
      {name && <span className="md-ticker-name">{name}</span>}
      <span className="md-ticker-code">{ticker.code}</span>
    </button>
  )
}

// —— 指数 / 板块名（R-WB-284 D5）——

/** 点正文里的指数/板块名：指数与个股胶囊同一套「跟当前容器所在的组」；板块只能推联动组
 *  （固定到单容器不改变组的 sector），容器是「无」时回落到组 1。 */
function linkName(link: NameLink): void {
  const sel = pointer.get().selectedPanel
  const panel = sel ? app.get().panels[sel] : undefined
  const l = panel ? panelLink(panel) : '1'
  if (link.kind === 'index' && panel && l === 'none') {
    // 指数有完整证券码，和胶囊一样可以固定单个容器
    void execute('link.setSymbol', {link: 'none', panelId: panel.id, code: link.code, name: link.name, type: 'stock'})
    return
  }
  const plan = nameLinkPlanOf(link, l === 'none' ? '1' : l)
  void execute(plan.id, plan.params)
}

function NameLinkChip({link}: {link: NameLink}) {
  const what = link.kind === 'index' ? '指数' : '板块'
  return (
    <button
      type="button"
      className="md-name-link"
      title={`点击在画布查看${what}「${link.name}」`}
      data-md-name-link={link.kind}
      data-md-name={link.name}
      onClick={() => linkName(link)}
    >
      {link.name}
    </button>
  )
}

/** 一段纯文本里的代码/涨跌分词：代码出胶囊、带符号数值套涨跌色，其余原样。 */
function RichText({text}: {text: string}) {
  // 板块名录晚到（ensureNameLinks）时重画一次：首屏按纯文本、表到齐后名字变可点
  useStore(nameLinkTick, n => n)
  const segs = richSegmentsOf(text)
  if (!segs.length) return null
  return (
    <>
      {segs.map((s, i) => {
        if (s.kind === 'ticker') return <TickerChip key={i} ticker={s.ticker} />
        if (s.kind === 'name') return <NameLinkChip key={i} link={s.link} />
        if (s.kind === 'change') return <span key={i} className={cn('num', toneClass(s.tone))}>{s.text}</span>
        return <span key={i}>{s.text}</span>
      })}
    </>
  )
}

/** 段落/列表/单元格：字符串子节点走富文本，元素（链接、加粗、行内代码组件）原样保留。 */
function withRich(children: ReactNode): ReactNode {
  let i = 0
  return Array.isArray(children)
    ? children.map(c => (typeof c === 'string' ? <RichText key={i++} text={c} /> : c))
    : typeof children === 'string'
      ? <RichText text={children} />
      : children
}

// —— ```kpi ——

function KpiGrid({src}: {src: string}) {
  const {items} = parseKpiBlock(src)
  if (!items.length) return <pre className="md-pre md-widget-raw">{src}</pre>
  return (
    <div className="md-kpi" data-md-kpi>
      {items.map((it, i) => (
        <div className="md-kpi-item" key={`${it.label}-${i}`}>
          <span className="md-kpi-label">{it.label}</span>
          <span className={cn('md-kpi-value num', it.tone && toneClass(it.tone))}>{it.value || '…'}</span>
          {it.note && <span className={cn('md-kpi-note', it.tone && toneClass(it.tone))}>{it.note}</span>}
        </div>
      ))}
    </div>
  )
}

// —— ```echarts / ```chart ——

function themed(option: Record<string, unknown>, p: ChartPalette): Record<string, unknown> {
  const out: Record<string, unknown> = {...option}
  out.color = out.color ?? [p.accent, p.up, p.down, p.avg, p.ma20, p.ma30]
  const axis = (a: unknown): unknown => {
    if (Array.isArray(a)) return a.map(axis)
    if (!a || typeof a !== 'object') return a
    const o = {...(a as Record<string, unknown>)}
    o.axisLabel = {color: p.faint, ...((o.axisLabel as Record<string, unknown>) ?? {})}
    o.axisLine = {lineStyle: {color: p.line}, ...((o.axisLine as Record<string, unknown>) ?? {})}
    o.splitLine = {lineStyle: {color: p.grid}, ...((o.splitLine as Record<string, unknown>) ?? {})}
    return o
  }
  if (out.xAxis) out.xAxis = axis(out.xAxis)
  if (out.yAxis) out.yAxis = axis(out.yAxis)
  if (out.title && typeof out.title === 'object') {
    const t = out.title as Record<string, unknown>
    out.title = {...t, textStyle: {color: p.fg, ...((t.textStyle as Record<string, unknown>) ?? {})}}
  }
  out.textStyle = {color: p.text, ...((out.textStyle as Record<string, unknown>) ?? {})}
  return out
}

function ChartBlock({src}: {src: string}) {
  const parsed: ChartParse = useMemo(() => parseChartBlock(src), [src])
  const [mode, setMode] = useState<'chart' | 'source'>('chart')
  const themeTick = useChartThemeVersion()
  const {ref: box, chart} = useEChartsHost({renderer: 'canvas'})

  // 切主题 / 涨跌色对调时按共享主题版本重绘（chartPalette 是计算后的色值，canvas 读不到 CSS 变量）
  useEffect(() => {
    if (!parsed.ok || mode !== 'chart' || !chart) return
    chart.setOption(themed(parsed.option ?? {}, chartPalette()), true)
  }, [chart, parsed, mode, themeTick])

  if (!parsed.ok) return <pre className="md-pre md-widget-raw">{src}</pre>
  return (
    <div className="md-chart" data-md-chart>
      <div className="md-chart-bar">
        <span className="md-chart-title">迷你图</span>
        <button type="button" className="md-chart-swap" onClick={() => setMode(m => (m === 'chart' ? 'source' : 'chart'))}>
          {mode === 'chart' ? '源码' : '图表'}
        </button>
      </div>
      {mode === 'chart' ? <div ref={box} className="md-chart-box" /> : <pre className="md-pre md-widget-raw">{src}</pre>}
    </div>
  )
}

// —— 表格 ——

function tableOfHast(node?: HNode): {header: string[]; rows: string[][]} {
  const header: string[] = []
  const rows: string[][] = []
  for (const part of node?.children ?? []) {
    const walk = (el: HNode): void => {
      for (const tr of el.children ?? []) {
        if (tr.tagName !== 'tr') continue
        const cells = (tr.children ?? []).filter(c => c.tagName === 'th' || c.tagName === 'td')
        const texts = cells.map(hastText).map(t => t.trim())
        if (cells.some(c => c.tagName === 'th') && !header.length) header.push(...texts)
        else rows.push(texts)
      }
    }
    walk(part)
  }
  return {header, rows}
}

function MdCard({row}: {row: CardRow}) {
  const {head, fields} = row
  return (
    <div className="md-card">
      <div className="md-card-head">
        {head.code && head.link
          ? <TickerChip ticker={{code: head.code, link: head.link}} name={head.name || undefined} />
          : <span className="md-card-code">{head.text || head.name || '—'}</span>}
        {!head.code && head.name && <span className="md-card-name">{head.name}</span>}
        {head.change && <span className={cn('md-card-chg num', toneClass(head.change.tone))}>{head.change.text}</span>}
      </div>
      {fields.length > 0 && (
        <div className="md-card-fields">
          {fields.map((f, i) => (
            <span className="md-card-field" key={`${f.key}-${i}`}>
              <span className="md-card-key">{f.key}</span>
              <span className={cn('num', f.tone && toneClass(f.tone))}>{f.value}</span>
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

function MdTable({node, children}: {node?: HNode; children?: ReactNode}) {
  const {header, rows} = useMemo(() => tableOfHast(node), [node])
  const wide = isWideTable(header.length || (rows[0]?.length ?? 0))
  const {w} = usePanelContainerSize()
  const [pref, setPref] = useState<'auto' | 'cards' | 'table'>('auto')

  // 窄档（<420px）默认卡片流；宽了默认原表；用户手点后听用户的
  const view = !wide ? 'table' : pref === 'auto' ? (w > 0 && w < 420 ? 'cards' : 'table') : pref

  const bar = wide ? (
    <div className="md-table-bar">
      <span className="md-table-count">{header.length || rows[0]?.length || 0} 列</span>
      <button type="button" className="md-table-swap" data-md-table-view={view}
        onClick={() => setPref(view === 'cards' ? 'table' : 'cards')}>
        {view === 'cards' ? '表格视图' : '卡片视图'}
      </button>
    </div>
  ) : null

  if (view === 'cards') {
    return (
      <div className="md-table-wrap" data-md-table={wide ? 'wide' : 'plain'} data-md-view="cards">
        {bar}
        <div className="md-cards">
          {rows.map((r, i) => <MdCard key={i} row={cardOfRow(header, r)} />)}
        </div>
      </div>
    )
  }
  return (
    <div className={cn('md-table-wrap', wide && 'md-wide')} data-md-table={wide ? 'wide' : 'plain'} data-md-view="table">
      {bar}
      <table>{children}</table>
    </div>
  )
}

// —— react-markdown 组件表 ——

function MdP({children}: {children?: ReactNode}) {
  return <p>{withRich(children)}</p>
}

function MdLi({children}: {children?: ReactNode}) {
  return <li>{withRich(children)}</li>
}

function cellClass(raw: string): string {
  return isNumericText(raw) ? 'num md-num' : ''
}

function MdTh({children, node}: {children?: ReactNode; node?: HNode}) {
  const raw = hastText(node).trim()
  return <th className={cellClass(raw)}>{withRich(children)}</th>
}

function MdTd({children, node}: {children?: ReactNode; node?: HNode}) {
  const raw = hastText(node).trim()
  return <td className={cellClass(raw)}>{withRich(children)}</td>
}

function MdPre({children, node}: {children?: ReactNode; node?: HNode}) {
  const lang = langOf(node)
  const src = hastText(node).replace(/\n$/, '')
  if (lang === 'kpi' || lang === 'metric') return <KpiGrid src={src} />
  if (lang === 'echarts' || lang === 'chart') return <ChartBlock src={src} />
  return <pre className="md-pre">{children}</pre>
}

function MdCode({className, children, node}: {className?: string; children?: ReactNode; node?: HNode}) {
  // 围栏里的代码（有 language-*）交给 MdPre 与默认 pre 渲染；这里只处理行内
  if (className && /language-/.test(className)) return <code className={className}>{children}</code>
  const raw = hastText(node)
  const tick = tickerOfText(raw)
  if (tick) return <TickerChip ticker={tick} name={tick.name} />
  const tone = changeToneOf(raw)
  if (tone) return <span className={cn('num', toneClass(tone))}>{raw}</span>
  return <code className={className}>{children}</code>
}

/** 接进 ChatPane 的 components：外层再叠 a: SafeLink（见 ChatPane）。 */
export const MD_WIDGETS: Components = {
  p: MdP as Components['p'],
  li: MdLi as Components['li'],
  th: MdTh as Components['th'],
  td: MdTd as Components['td'],
  pre: MdPre as Components['pre'],
  code: MdCode as Components['code'],
  table: MdTable as Components['table'],
}
