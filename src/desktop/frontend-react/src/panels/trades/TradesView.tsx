import {useState} from 'react'
import {app} from '../../core/appState'
import type {PanelProps} from '../../core/panels'
import {usePanelContainerSize} from '../../core/panelBox'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {cn} from '../../lib/cn'
import {planColumns, type TableColSpec} from '../../lib/tableCols'
import {cellStyle, colView} from '../../lib/tableColsUi'
import {asOfText, dirClass, fmtMoney, fmtPrice} from '../../lib/format'
import {useTrades} from './projection'
import {TRADES_LIMIT, filterOf, type TradeRow} from './model'
import {closeHint, closeText, profitHint, profitPctText, profitText, sharesText, statsCells, valuationLine} from './cells'

// 交易记录（三端盘点 ①-3）：本地账本的成交明细 + 统计条。不跟标的联动——它记的是「我做过什么」，
// 与当前点中的股票无关。列按复盘顺序排：时间 / 名称 / 方向 / 价格 / 数量 / 金额 / 盈亏 / 盈亏率 / 理由（主列）；
// 窄格先收盈亏率、再收数量与金额，名称与方向最后收（复盘先看「哪只、买卖方向」）。

type ColKey = 'time' | 'name' | 'direction' | 'price' | 'close' | 'shares' | 'amount' | 'profit' | 'profitPct' | 'reason'

interface Col {
  key: ColKey
  label: string
  width?: number
  min?: number
  keep?: number
  left?: boolean
}

// keep 小的先保：复盘先看「哪只、买卖方向、赚没赚」，时间/数量/金额先让位。
// 240 宽（minPxW）实测留下 名称 + 方向 + 理由，价格与盈亏在 300 以上回来。
const COLS: Col[] = [
  {key: 'time', label: '时间', width: 84, keep: 6},
  {key: 'name', label: '名称', width: 96, keep: 2},
  {key: 'direction', label: '方向', width: 44, keep: 3},
  {key: 'price', label: '价格', width: 64, keep: 5},
  // 行内价格（C11）：值 + 性质（收盘/报价/快照/成交价），成交价表示取不到行情的回退价
  {key: 'close', label: '现价', width: 96, keep: 5},
  {key: 'shares', label: '数量', width: 68, keep: 7},
  {key: 'amount', label: '金额', width: 80, keep: 8},
  {key: 'profit', label: '盈亏', width: 80, keep: 4},
  {key: 'profitPct', label: '盈亏率', width: 68, keep: 9},
  {key: 'reason', label: '理由', min: 96, left: true},
]

// 主列底线用默认的 82（内容 64 = 4 个汉字），不额外抬：抬到 96 会把 240 档的方向列挤掉
const PLAN = planColumns(
  COLS.map((c): TableColSpec => c.min != null ? {key: c.key, main: true} : {key: c.key, width: c.width!, keep: c.keep ?? 1}),
)

const dash = '—'

function cellOf(r: TradeRow, key: ColKey): string {
  switch (key) {
    case 'time': return r.time
    case 'name': return r.name || r.code || dash
    case 'direction': return r.direction || dash
    case 'price': return r.price == null ? dash : fmtPrice(r.price)
    case 'close': return closeText(r)
    case 'shares': return sharesText(r.shares)
    case 'amount': return r.amount == null ? dash : fmtMoney(r.amount)
    case 'profit': return profitText(r)
    case 'profitPct': return profitPctText(r)
    default: return ''
  }
}

/** 可疑数值的 hover 说明：现价的性质、盈亏为什么是「—」。 */
function cellTitle(r: TradeRow, key: ColKey): string | undefined {
  if (key === 'close') return closeHint(r)
  if (key === 'profit' || key === 'profitPct') return profitHint(r)
  return undefined
}

/** 统计条一格：标签小、数值大；未知写「—」，估值不全时写「覆盖不全」而不是把缺的当 0。 */
function Stat({label, text, tone, hint}: {label: string; text: string; tone?: string; hint?: string}) {
  return (
    <div className="min-w-0">
      <div className="text-[11px] text-faint">{label}</div>
      <div className={cn('num truncate text-[13px] font-medium', tone)} title={hint ?? text}>{text}</div>
    </div>
  )
}

export function TradesView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const feed = useTrades(filterOf(params))
  const rows = feed.data?.rows ?? []
  const total = feed.data?.total ?? rows.length
  const {w: panelW} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : panelW || 640
  const view = colView(PLAN, tableW)
  const cols = COLS.filter(c => view.visible.has(c.key))
  const updated = asOfText(feed.asOf, feed.fetchedAt)
  const cells = statsCells(feed.data?.stats ?? null)
  const valuation = valuationLine(feed.data?.stats ?? null)
  const statsError = feed.data?.statsError ?? null

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <div className="flex-none border-b border-inner px-3.5 py-2">
        <div className="flex items-start gap-4">
          {cells.map(c => <Stat key={c.label} label={c.label} text={c.text} tone={c.tone} hint={c.hint} />)}
        </div>
        {/* 估值来源行（C11）：缺报价的持仓点名，说清哪个数是全组合口径 */}
        {valuation && (
          <div className="mt-1 truncate text-[11px] text-faint" title={valuation} data-trades-valuation={feed.data?.stats?.valuationState ?? ''}>
            {valuation}
          </div>
        )}
      </div>
      <FeedGate feed={feed} loading="正在取交易记录…">
        {() => (
          rows.length === 0 ? (
            <PanelEmpty>
              {total === 0 ? '账本里还没有交易记录。' : '这一页没有符合条件的记录。'}
            </PanelEmpty>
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
                    <tr key={r.id} title={`${r.name || r.code} ${r.direction} 理由：${r.reason ?? '未填'}`}>
                      {cols.map(c => c.key === 'reason' ? (
                        <td key={c.key} className="min-w-0 text-left">
                          <span className="block truncate">{r.reason ?? dash}</span>
                        </td>
                      ) : c.key === 'direction' ? (
                        // 非涨跌语义：买入 / 卖出方向色（与个股涨跌无关）
                        <td key={c.key} className={cn('whitespace-nowrap', r.direction === '卖出' ? 'text-down' : r.direction === '买入' ? 'text-up' : '')}>
                          {cellOf(r, c.key)}
                        </td>
                      ) : (
                        <td key={c.key} title={cellTitle(r, c.key)} className={cn('num whitespace-nowrap', (c.key === 'profit' || c.key === 'profitPct') && r.profitKnown && dirClass(r.profit))}>
                          {cellOf(r, c.key)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </ScrollArea>
          )
        )}
      </FeedGate>
      <PanelFoot
        left={statsError ? `记录 ${total} 笔 · 统计未取到` : `记录 ${total} 笔 · 本页 ${rows.length} 笔（上限 ${TRADES_LIMIT}）`}
        right={updated === '—' ? '未取到' : `更新 ${updated}`}
      />
      <span className="sr-only" data-trades={rows.length} data-trades-total={total} data-trades-status={feed.quality} />
    </div>
  )
}
