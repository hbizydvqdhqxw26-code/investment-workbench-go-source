import {useMemo, useState} from 'react'
import {app, panelSector} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {openScopedDraftInScreener} from '../screener/store'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {cn} from '../../lib/cn'
import {asOfTextOrBlank, fmtYi, formatErrorMap, shortError} from '../../lib/format'
import {DayColumns} from '../../views/DayColumns'
import {MiniTrendGrid, type MiniTrendItem} from '../../views/MiniTrendGrid'
import {StackedSeries} from '../../views/StackedSeries'
import {
  MEMBER_SORTS, SPARK_LIMIT, memberSortOf, readingOf, sortMembers, sparkHalf, sparkSeries, fundFlowDayHints,
  type BoardCtx, type Member, type MemberSort,
} from './model'
import {useBoardCtx, useSparks} from './projection'

// 板块上下文看板（《看板信息架构》第三节「点击即组织」）：四区一屏，主体换了结构不变。
//   头部带：此刻涨幅、主力、涨跌家数、涨停/炸板、成交额（对 20 日均值）、跟风数，上面一行纯数据读法；
//   走势区：分时涨幅与主力累计上下两张共用时间轴；近 15 日涨幅与主力净额两排竖条；
//   归属与原因：板块异动与成分股涨停原因；
//   同组对照：成分股分时小图，共用纵轴，按涨幅/主力/成交排序，点一只高亮并在下面写它的明细。
// 板块来自容器参数（展台里就是这样打开的），参数空着时跟随联动组的板块。

const pctText = (v: number | null, dp = 2) => (v == null ? '—' : `${v > 0 ? '+' : ''}${v.toFixed(dp)}%`)
const moneyText = (v: number | null) => (v == null ? '—' : `${v > 0 ? '+' : ''}${fmtYi(v)}`)
const toneOf = (v: number | null): 'up' | 'down' | 'flat' => (v == null || v === 0 ? 'flat' : v > 0 ? 'up' : 'down')
const toneCls = (v: number | null) => ({up: 'text-up', down: 'text-down', flat: 'text-muted'})[toneOf(v)]

const PART_NAMES: Record<string, string> = {
  fund_flow_history: '资金归档', quote: '行情', trend: '分时', days: '日 K', flow: '资金快照', day_net: '资金日度表', members: '成分股',
  pool: '涨停池', anchors: '板块异动', calendar: '交易日历', code: '代码',
}
function errorsInfo(errors: Record<string, string>): {summary: string; detail: string} {
  return formatErrorMap(errors, k => PART_NAMES[k.split('.')[0]] ?? k)
}

function Kpi({label, value, sub, cls, title}: {label: string; value: string; sub?: string; cls?: string; title?: string}) {
  return (
    <div className="min-w-0 rounded-[6px] bg-tile px-2 py-1" title={title}>
      <div className="truncate text-[10.5px] text-faint">{label}</div>
      <div className={cn('num truncate text-[15px] font-medium leading-[20px]', cls)}>{value}</div>
      {sub && <div className="num truncate text-[10.5px] text-faint">{sub}</div>}
    </div>
  )
}

function Header({c}: {c: BoardCtx}) {
  const q = c.quote
  const s = c.summary
  const updown = q?.upCount != null || q?.downCount != null
    ? `${q?.upCount ?? '—'} / ${q?.downCount ?? '—'}`
    : s.count ? `${s.up} / ${s.down}` : '—'
  return (
    <div className="grid grid-cols-3 gap-1.5 @[560px]:grid-cols-6">
      <Kpi label="涨幅" value={pctText(q?.changePct ?? null)} cls={toneCls(q?.changePct ?? null)} sub={q?.price != null ? q.price.toFixed(2) : undefined} />
      <Kpi label="主力净额" value={moneyText(q?.mainNet ?? null)} cls={toneCls(q?.mainNet ?? null)} sub={q?.mainPct != null ? `占比 ${pctText(q.mainPct)}` : undefined} />
      <Kpi label="涨 / 跌家数" value={updown} sub={s.count ? `成分股 ${s.count} 只` : undefined} />
      <Kpi
        label="涨停 / 炸板"
        value={c.errors.pool ? '— / —' : s.count ? `${s.limitUp} / ${s.broken}` : '—'}
        cls={!c.errors.pool && s.limitUp ? 'text-up' : undefined}
        title={c.errors.pool ? `涨停池未取到：${shortError(c.errors.pool)}` : undefined}
      />
      <Kpi
        label="成交额"
        value={q?.amount != null ? fmtYi(q.amount) : '—'}
        sub={c.amountRatio != null ? `20 日均值 ${c.amountRatio.toFixed(2)} 倍` : c.amountAvg20 == null ? '20 日均值不足' : undefined}
        title={c.amountNote ?? undefined}
      />
      <Kpi label="跟风（涨 >3%）" value={s.count ? String(s.follow) : '—'} sub={q?.leader ? `领涨 ${q.leader} ${pctText(q.leaderPct)}` : undefined} />
    </div>
  )
}

function Events({c, onPick}: {c: BoardCtx; onPick: (code: string) => void}) {
  if (!c.events.length) {
    if (c.errors.pool || c.errors.anchors) {
      return <p className="py-1 text-[11.5px] text-warn">涨停池或板块异动未取到，暂无法确认今日触发情况。</p>
    }
    return <p className="py-1 text-[11.5px] text-faint">今天没有对上这个板块的异动，成分股也没有涨停。</p>
  }
  return (
    <ul className="flex flex-col">
      {c.events.slice(0, 12).map((e, i) => (
        <li key={i} className="flex items-baseline gap-1.5 border-b border-inner py-[3px] text-[11.5px] last:border-b-0">
          <span className="num w-[34px] flex-none text-faint">{e.time ?? ''}</span>
          <span className={cn('flex-none rounded px-1 text-[10px]', e.kind === 'anchor' ? 'bg-hover text-muted' : 'bg-up-bg text-up')}>
            {e.kind === 'anchor' ? '异动' : '涨停'}
          </span>
          {e.code ? (
            <button type="button" className="min-w-0 truncate text-left hover:underline" onClick={() => onPick(e.code!)} title={e.text}>
              <span className="font-medium">{e.name}</span> <span className="text-muted">{e.text}</span>
            </button>
          ) : (
            <span className={cn('min-w-0 truncate', e.dir === 'down' ? 'text-down' : e.dir === 'up' ? 'text-up' : '')}>{e.text}</span>
          )}
        </li>
      ))}
    </ul>
  )
}

function MemberDetail({m}: {m: Member}) {
  return (
    <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 rounded-[6px] bg-tile px-2 py-1 text-[11.5px]">
      <span className="font-medium">{m.name}</span>
      <span className="num text-faint">{m.code}</span>
      <span className={cn('num', toneCls(m.changePct))}>{pctText(m.changePct)}</span>
      <span className="num">主力 <span className={toneCls(m.mainNet)}>{moneyText(m.mainNet)}</span></span>
      <span className="num">成交 {m.amount == null ? '—' : fmtYi(m.amount)}</span>
      <span className="num">换手 {m.turnover == null ? '—' : `${m.turnover.toFixed(2)}%`}</span>
      {m.limitUp && <span className="text-up">{m.boardCount && m.boardCount > 1 ? `${m.boardCount} 连板` : '涨停'}{m.reason ? `：${m.reason}` : ''}</span>}
      {m.broken && <span className="text-warn">今日炸板</span>}
    </div>
  )
}

function Body({c, sort, panelId}: {c: BoardCtx; sort: MemberSort; panelId: string}) {
  const [picked, setPicked] = useState<string | null>(null)
  const sorted = useMemo(() => sortMembers(c.members, sort), [c.members, sort])
  const shown = sorted.slice(0, SPARK_LIMIT)
  const codes = useMemo(() => shown.map(m => m.code), [shown.map(m => m.code).join(',')]) // eslint-disable-line react-hooks/exhaustive-deps
  const sparks = useSparks(codes)
  const series = useMemo(() => sparkSeries(sparks.data, c.tradeDate), [sparks.data, c.tradeDate])
  const half = sparkHalf(series.values(), shown)
  const reading = readingOf(c)
  const {summary: errs, detail: errsRaw} = errorsInfo(c.errors)
  const pickedMember = picked ? c.members.find(m => m.code === picked) ?? null : null

  const items: MiniTrendItem[] = shown.map(m => ({
    key: m.code,
    title: m.name,
    value: pctText(m.changePct),
    tone: toneOf(m.changePct),
    points: sparks.data ? series.get(m.code) ?? [] : null,
    limit: m.limitUp,
    highlight: m.code === picked,
    badge: m.limitUp && m.boardCount && m.boardCount > 1 ? `${m.boardCount}板` : m.broken ? '炸' : undefined,
    hint: `${m.name} ${m.code} ${pctText(m.changePct)} · 主力 ${moneyText(m.mainNet)}${m.reason ? ` · ${m.reason}` : ''}`,
  }))

  function setSort(k: MemberSort) {
    if (k === sort) return
    void execute('panel.setParams', {panelId, params: {sort: k}})
  }

  return (
    <div className="flex flex-col gap-2.5 px-3 py-2">
      {reading.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {reading.map(r => <span key={r} className="rounded-[4px] bg-warn-bg px-1.5 py-[1px] text-[11px] text-warn">{r}</span>)}
        </div>
      )}
      <Header c={c} />
      <div className="grid grid-cols-1 gap-3 @[720px]:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]">
        <section className="min-w-0">
          <h3 className="mb-0.5 text-[11.5px] font-medium">
            走势（1 分钟 K）{c.trendDate && c.trendDate !== c.tradeDate ? <span className="ml-1 font-normal text-warn">（分时是 {c.trendDate} 的）</span> : null}
          </h3>
          <StackedSeries
            rows={[
              {key: 'pct', label: '分时涨幅', points: c.trend, format: v => pctText(v), empty: '板块分时未取到'},
              {key: 'flow', label: '主力累计', points: c.flow, format: v => moneyText(v), minHalf: 1e8,
                empty: '本机今天还没有这个板块的资金快照（盘中每分钟采一次）'},
            ]}
          />
        </section>
        <section className="flex min-w-0 flex-col gap-2">
          <div>
            <h3 className="mb-0.5 text-[11.5px] font-medium">近 {c.days.length || 15} 日</h3>
            {c.days.length ? (
              <DayColumns
                dates={c.days.map(d => d.date)}
                rows={[
                  {key: 'chg', label: '涨幅', values: c.days.map(d => d.changePct), format: v => pctText(v)},
                  {key: 'net', label: '主力净额', values: c.days.map(d => d.mainNet), format: v => moneyText(v), hints: fundFlowDayHints(c)},
                ]}
              />
            ) : <p className="text-[11.5px] text-faint">板块日 K 未取到</p>}
            {c.fundFlowHistory ? (
              <details className="mt-1 text-[10.5px] text-faint">
                <summary className="cursor-pointer">
                  资金归档 {c.fundFlowHistory.data?.current_state?.rows ?? 0} 日
                  {c.fundFlowHistory.data?.current_state?.partial_days ? ` · ${c.fundFlowHistory.data.current_state.partial_days} 日非终值` : ''}
                  {c.fundFlowHistory.data?.current_state?.missing_dates?.length ? ` · ${c.fundFlowHistory.data.current_state.missing_dates.length} 日缺失` : ''}
                  {c.fundFlowHistory.status === 'unavailable' ? ' · 暂不可用' : ''} · 查看依据
                </summary>
                <p>{c.fundFlowHistory.provider ?? '来源未记录'} · {asOfTextOrBlank(c.fundFlowHistory.as_of, c.fundFlowHistory.fetched_at)}</p>
                <p>查询 {String(c.fundFlowHistory.params.start_date ?? '')} 至 {String(c.fundFlowHistory.params.end_date ?? '')}；图中展示最近 {c.days.length} 日</p>
                <p>{c.fundFlowHistory.note}</p>
                {[...new Set([...(c.fundFlowHistory.data?.gaps ?? []), ...Object.values(c.fundFlowHistory.errors ?? {})])].map((message, i) => <p key={i}>{message}</p>)}
              </details>
            ) : c.days.length > 0 && c.days.some(d => d.mainNet == null) ? (
              <p className="mt-0.5 text-[10.5px] text-faint">斜纹表示该日资金归档未取到</p>
            ) : null}
          </div>
          <div>
            <h3 className="mb-0.5 text-[11.5px] font-medium">异动与涨停原因</h3>
            <Events c={c} onPick={setPicked} />
          </div>
        </section>
      </div>
      <section className="min-w-0">
        <div className="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1">
          <h3 className="text-[11.5px] font-medium">同组分时</h3>
          <span className="text-[11px] text-faint">
            {c.summary.count ? `${c.summary.count} 只 · 涨 ${c.summary.up} 跌 ${c.summary.down} · 跟风 ${c.summary.follow}` : ''}
            {sorted.length > shown.length ? ` · 小图画前 ${shown.length} 只` : ''}
            {sparks.error && !sparks.data ? <span title={sparks.error}> · 分时未取到：{shortError(sparks.error)}</span> : ''}
          </span>
          <div className="seg ml-auto" role="group" aria-label="同组排序">
            {MEMBER_SORTS.map(s => (
              <button key={s.key} type="button" aria-pressed={sort === s.key} onClick={() => setSort(s.key)} className="text-[11px]">{s.label}</button>
            ))}
          </div>
        </div>
        {pickedMember && <div className="mb-1.5"><MemberDetail m={pickedMember} /></div>}
        {shown.length ? (
          <MiniTrendGrid items={items} lo={-half} hi={half} onPick={k => setPicked(p => (p === k ? null : k))} />
        ) : (
          <p className="text-[11.5px] text-faint">{c.memberStatus === 'empty' ? '源确认这个板块没有成分股' : '成分股未取到'}</p>
        )}
        {shown.length > 0 && <p className="mt-1 text-[10.5px] text-faint">各股独立缩放 · 虚线为昨收 0% · 斜纹为分时未取到</p>}
      </section>
      {errs && <p className="break-words text-[10.5px] text-faint" title={errsRaw || undefined}>未取到：{errs}</p>}
    </div>
  )
}

export function BoardCtxView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const linked = useStore(app, s => (s.panels[panel.id] ? panelSector(panel, s) : null))
  const bk = typeof params?.bk === 'string' && params.bk ? params.bk : linked?.bk ?? null
  const name = typeof params?.name === 'string' && params.name ? params.name : linked?.name ?? ''
  const sort = memberSortOf(params?.sort)
  const feed = useBoardCtx(bk, name)

  if (!bk) return <PanelEmpty>还没有选板块：在板块、资金方向里点开一个板块，或让同组先选一个板块。</PanelEmpty>
  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <div className="flex h-[30px] flex-none items-center gap-2 border-b border-inner px-3">
        <span className="truncate text-[13px] font-medium">{feed.data?.name || name || bk}</span>
        {(feed.data?.name || name) && <span className="num text-[11px] text-faint">{bk}</span>}
        {feed.data?.kind && <span className="rounded bg-hover px-1 text-[10.5px] text-muted">{feed.data.kind === 'industry' ? '行业' : '概念'}</span>}
        <button
          type="button"
          onClick={() => {
            const label = feed.data?.name || name || bk
            openScopedDraftInScreener({kind: 'board', value: bk}, `${label} · 筛选`)
            void execute('nav.go', {page: 'screener'})
          }}
          title="以本板块成分股为范围新开一份选股草案（不覆盖已存动态板块）"
          className="ml-auto shrink-0 rounded-ctl px-1.5 py-0.5 text-[11.5px] text-muted hover:bg-hover hover:text-fg"
        >
          筛选本板块
        </button>
      </div>
      <FeedGate feed={feed} loading="正在组织这个板块的看板…" showPartial>
        {c => (
          <>
            <ScrollArea>
              <Body c={c} sort={sort} panelId={panel.id} />
            </ScrollArea>
            <PanelFoot left={c.provider ?? '东财板块行情'} right={asOfTextOrBlank(feed.asOf, feed.fetchedAt)} />
          </>
        )}
      </FeedGate>
    </div>
  )
}
