import {useState} from 'react'
import {app, panelSymbol} from '../../core/appState'
import type {PanelProps} from '../../core/panels'
import {usePanelContainerSize} from '../../core/panelBox'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {asOfText} from '../../lib/format'
import {cn} from '../../lib/cn'
import {planColumns, type TableColSpec} from '../../lib/tableCols'
import {cellStyle, colView} from '../../lib/tableColsUi'
import {useReports} from './projection'
import type {ResearchRow} from './model'

// 研报（三端盘点 ①-2）：跟随同组标的列出近 7 日机构研报。列按「读者先看结论」排：
// 日期 / 机构 / 评级（含变动）/ 目标价 / EPS 当年·次年 / 标题（主列）。窄格先收 EPS、再收目标价，
// 机构与评级最后收——那两个是判断「谁说的、什么态度」的核心。

type ColKey = 'date' | 'org' | 'rating' | 'target' | 'eps' | 'title'

interface Col {
  key: ColKey
  label: string
  width?: number
  min?: number
  keep?: number
  left?: boolean
}

const COLS: Col[] = [
  // 宽度按实测内容宽定：2026-11-10 在 12px 下占 91（含内距），机构名 8 字占 80，
  // 目标价区间「112–128」占 92；窄于这些就整列被截（实测 72 的日期列切掉最后一位）。
  {key: 'date', label: '日期', width: 92, keep: 2},
  {key: 'org', label: '机构', width: 80, keep: 3},
  {key: 'rating', label: '评级', width: 84, keep: 4},
  {key: 'target', label: '目标价', width: 92, keep: 6},
  {key: 'eps', label: 'EPS 当年/次年', width: 104, keep: 8},
  {key: 'title', label: '标题', min: 120, left: true},
]

// 主列底线用默认 82：260 档（minPxW）要留得下 日期 + 机构，抬到 96 就只剩日期
const PLAN = planColumns(
  COLS.map((c, i): TableColSpec => c.min != null ? {key: c.key, main: true} : {key: c.key, width: c.width!, keep: c.keep ?? i + 1}),
)

const fmt = (v: number | null): string => (v == null ? '—' : v.toFixed(2))

/** 目标价按源给的原值显示：整数价不补 `.00`（「112–128」比「112.00–128.00」多留出 2 个字的宽度）。 */
const priceText = (v: number): string => String(Number(v.toFixed(2)))

function targetOf(r: ResearchRow): string {
  if (r.targetHigh == null && r.targetLow == null) return '—'
  const hi = r.targetHigh == null ? '—' : priceText(r.targetHigh)
  const lo = r.targetLow == null ? '—' : priceText(r.targetLow)
  return hi === lo ? hi : `${lo}–${hi}`
}

function ratingOf(r: ResearchRow): string {
  const now = r.rating ?? '—'
  // 0 是源明确给的「不变」，写「＝」；null 是源没给变动，不画符号——未知不冒充不变（《投影契约》§5）
  if (r.ratingChange == null) return now
  if (r.ratingChange === 0) return `${now} ＝`
  return `${now} ${r.ratingChange > 0 ? '↑' : '↓'}`
}

function cellOf(r: ResearchRow, key: ColKey): string {
  switch (key) {
    case 'date': return r.date || '—'
    case 'org': return r.org ?? '—'
    case 'rating': return ratingOf(r)
    case 'target': return targetOf(r)
    case 'eps': return `${fmt(r.epsThis)} / ${fmt(r.epsNext)}`
    default: return ''
  }
}

export function ResearchView({panel}: PanelProps) {
  const sym = useStore(app, s => panelSymbol(panel, s))
  const feed = useReports(sym?.code ?? null)
  const rows = feed.data ?? []
  const {w: panelW} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : panelW || 640
  const view = colView(PLAN, tableW)
  const cols = COLS.filter(c => view.visible.has(c.key))
  const updated = asOfText(feed.asOf, feed.fetchedAt)
  const name = sym?.name ?? sym?.code ?? ''

  if (!sym) return <PanelEmpty>在行情里点一只股票，这里列出它的研报。</PanelEmpty>

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <FeedGate feed={feed} loading={`正在取 ${name} 的研报…`}>
        {() => (
          rows.length === 0 ? (
            <PanelEmpty>{`${name} 近 7 日没有研报（源返回空）。`}</PanelEmpty>
          ) : (
            <ScrollArea onWidthChange={setScrollW}>
              <table className="tbl">
                <thead className="sticky top-0 z-(--z-sticky) bg-panel">
                  <tr>
                    {cols.map(c => (
                      <th key={c.key} style={cellStyle(PLAN, c.key, view.mainW)} className={cn(c.left && 'text-left')}>{c.label}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {rows.map(r => (
                    <tr key={r.id ?? `${r.date}|${r.title}`} title={r.title}>
                      {cols.map(c => c.key === 'title' ? (
                        <td key={c.key} className="min-w-0 text-left">
                          <span className="block truncate">{r.title}</span>
                        </td>
                      ) : (
                        <td key={c.key} className="num whitespace-nowrap">{cellOf(r, c.key)}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </ScrollArea>
          )
        )}
      </FeedGate>
      <PanelFoot left={`${rows.length} 篇`} right={updated === '—' ? '未取到' : `更新 ${updated}`} />
      <span className="sr-only" data-research={sym.code} data-research-rows={rows.length} data-research-status={feed.quality} />
    </div>
  )
}
