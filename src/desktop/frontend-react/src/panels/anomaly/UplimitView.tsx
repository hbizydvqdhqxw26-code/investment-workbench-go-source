import {useState} from 'react'
import {RefreshCw} from 'lucide-react'
import {app, panelLink} from '../../core/appState'
import {showToast} from '../../core/toast'
import {execute} from '../../core/commands'
import {refreshFeed} from '../../core/feed'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {usePanelContainerSize} from '../../core/panelBox'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {cn} from '../../lib/cn'
import {dateParam, footSource, normalizeCode} from '../../lib/format'
import {planColumns, STOCK_NAME_MIN_BOX, type TableColSpec} from '../../lib/tableCols'
import {cellStyle, colView, type ColView} from '../../lib/tableColsUi'
import {
  barPct, boardText, expandedOf, fdText, scoreText, summaryText, typeClass, typeText, UP_VIEWS, viewOf, yiText,
  type UpData, type UpHot, type UpLevel, type UpPlate, type UpStock,
} from './uplimitModel'
import {upKey, UP_PLATE_LIMIT, useUplimit} from './uplimitProjection'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'

// 涨停梯队（复盘版 UplimitLadder.vue，迁移序 16）：一份 GetUplimitHot(日期, 20) 切四视图。
//  涨停高度：按连板数分档（最高在上），每档标**全量家数**；明细只覆盖热门板块，缺的写「另有 N 只无板块明细」。
//  板块热度：热门板块热度分 + 该板块涨停/炸板只数。
//  个股热度：热度分降序，≥ 超级热门门槛的标出来。
//  炸板股：按封板时间，曾到几板、封单比、成交、市值。
// 点股票名 → link.setSymbol（同组日K/分时跟过去，多周期在日K容器头切）。窄容器四视图收成下拉，
// 表格按 lib/tableCols.ts 的列预算收列：名称列先保可读宽度，其余整列让位，不出横向滚动条（R-WB-195）。

const MIN_BODY_W = 180
const MIN_BODY_H = 110

// 四张表的列宽与收列顺序（keep 越大越先收）。名称列是主列、统一保住 4 字证券名完整显示（STOCK_NAME_MIN_BOX）。
const LADDER_PLAN = planColumns([
  {key: 'name', main: true},
  {key: 'time', width: 64, keep: 1},
  {key: 'fdMax', width: 62, keep: 2},
  {key: 'fdClose', width: 70, keep: 3},
  {key: 'amount', width: 68, keep: 4},
  {key: 'cap', width: 72, keep: 5},
] satisfies TableColSpec[], {mainMin: STOCK_NAME_MIN_BOX})

const ZB_PLAN = planColumns([
  {key: 'name', main: true},
  {key: 'time', width: 64, keep: 1},
  {key: 'boards', width: 62, keep: 2},
  {key: 'fdMax', width: 62, keep: 3},
  {key: 'amount', width: 68, keep: 4},
  {key: 'cap', width: 72, keep: 5},
] satisfies TableColSpec[], {mainMin: STOCK_NAME_MIN_BOX})

const PLATE_PLAN = planColumns([
  {key: 'name', main: true},
  {key: 'score', width: 54, keep: 1},
  {key: 'zt', width: 54, keep: 2},
  {key: 'zb', width: 54, keep: 3},
  {key: 'bar', width: 86, keep: 4},
] satisfies TableColSpec[], {mainMin: STOCK_NAME_MIN_BOX})

const HOT_PLAN = planColumns([
  {key: 'name', main: true},
  {key: 'score', width: 54, keep: 1},
  {key: 'plates', width: 130, keep: 2},
] satisfies TableColSpec[], {mainMin: STOCK_NAME_MIN_BOX})

export function UplimitView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const view = viewOf(params?.view)
  const date = dateParam(params?.date)
  const feed = useUplimit(date)
  const link = panelLink(panel)
  const {w, h} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  // 表体列宽按滚动口实际可视宽算（竖向滚动条占 12px，按容器宽算会多出 12px 横向溢出）
  const tableW = scrollW > 0 ? scrollW : w || 640
  const [expanded, setExpanded] = useState<number[] | null>(null)
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)

  function apply(next: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...next}})
  }

  function pick(s: {code: string; name: string}) {
    // 点不动时要说清为什么：静默返回在界面上等于「坏了」
    if (link === 'none') { showToast('本格未加入联动组：右键容器 → 联动组，选 1–4 后再点名字'); return }
    if (!s.code) { showToast(`「${s.name || '这只'}」没有股票代码，无法联动`); return }
    void execute('link.setSymbol', {link, panelId: panel.id, code: normalizeCode(s.code), name: s.name})
  }

  function openMenu(s: {code: string; name: string}, x: number, y: number) {
    setMenu({code: s.code, name: s.name, x, y})
  }

  const mini = w < MIN_BODY_W || h < MIN_BODY_H
  const d = feed.data
  const err = feed.quality === 'error' ? feed.error : null
  const stale = !!err && !!d

  return (
    <div className="@container relative flex min-h-0 min-w-0 flex-1 flex-col">
      {/* 工具条：宽容器四个页签，窄容器收成下拉（同一份 view 参数） */}
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 py-1.5">
        <div className="seg hidden @min-[430px]:inline-flex" role="tablist" aria-label="涨停梯队视图">
          {UP_VIEWS.map(v => (
            <button
              key={v.id}
              type="button"
              role="tab"
              aria-selected={view === v.id}
              onClick={() => apply({view: v.id})}
              className="text-[11.5px]"
            >{v.label}</button>
          ))}
        </div>
        <select
          value={view}
          onChange={e => apply({view: e.target.value})}
          aria-label="涨停梯队视图"
          className="field h-7 !px-1.5 text-[11.5px] @min-[430px]:hidden"
        >
          {UP_VIEWS.map(v => <option key={v.id} value={v.id}>{v.label}</option>)}
        </select>
        <input
          type="date"
          value={date}
          onChange={e => apply({date: e.target.value})}
          aria-label="涨停梯队日期"
          title="涨停梯队日期"
          className="field h-7 !px-1.5 text-[11.5px]"
        />
        <span className="flex-1" />
        {d && !d.empty && (
          <span className="num flex-none text-[11px] text-muted">
            涨停 <b className="text-[12px] text-up">{d.totalZt ?? '—'}</b> 只 · 最高 <b className="text-[12px] text-up">{d.maxCount == null ? '—' : `${d.maxCount} 连板` /* 非方向色：涨停/强势标记（不是涨跌） */}</b>
            {d.today && <i className="ml-1 not-italic text-[10.5px] text-faint">实时</i>}
          </span>
        )}
        <button
          type="button"
          onClick={() => refreshFeed(upKey(date))}
          title="重取这一日的涨停梯队"
          className="grid size-[22px] place-items-center rounded text-faint hover:bg-hover hover:text-fg"
        >
          <RefreshCw size={12} />
        </button>
      </div>

      {stale && (
        <div className="mx-3 mb-1.5 rounded-ctl bg-warn-bg px-2.5 py-1.5 text-[12px] text-warn">
          本次未更新，沿用上一份：{err}
        </div>
      )}

      {!d ? (
        <FeedGate feed={feed} loading="正在取涨停梯队…">{() => <PanelEmpty>没有拿到涨停梯队</PanelEmpty>}</FeedGate>
      ) : d.empty ? (
        <PanelEmpty>
          <div>
            <div>该日没有涨停梯队数据</div>
            <div className="mt-1 text-[11.5px] text-faint">非交易日，或数据源还没更新——不是 0 家涨停</div>
          </div>
        </PanelEmpty>
      ) : mini ? (
        <div className="flex flex-1 flex-wrap content-center items-center justify-center gap-x-3 gap-y-1 px-2 text-[11.5px] text-muted">
          <span className="whitespace-nowrap">{summaryText(view, d)}</span>
        </div>
      ) : view === 'ladder' ? (
        <LadderBody d={d} w={tableW} onWidthChange={setScrollW} expanded={expanded ?? expandedOf(d.levels)} onToggle={boards => {
          const cur = expanded ?? expandedOf(d.levels)
          setExpanded(cur.includes(boards) ? cur.filter(b => b !== boards) : [...cur, boards])
        }} onPick={pick} onMenu={openMenu} />
      ) : view === 'plate' ? (
        <PlateBody d={d} w={tableW} onWidthChange={setScrollW} />
      ) : view === 'hot' ? (
        <HotBody d={d} w={tableW} onWidthChange={setScrollW} onPick={pick} onMenu={openMenu} />
      ) : (
        <ZbBody d={d} w={tableW} onWidthChange={setScrollW} onPick={pick} onMenu={openMenu} />
      )}

      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
      {d && !d.empty && (
        <PanelFoot
          left={summaryText(view, d)}
          right={footSource(feed.asOf, feed.fetchedAt, w < 340 ? '东财涨停热度' : `东财涨停热度（前 ${UP_PLATE_LIMIT} 板块有明细）`)}
        />
      )}
      {/* 供验收脚本读：视图、家数、各视图条数、空日/失败、量到的盒 */}
      <span
        className="sr-only"
        data-uplimit={view}
        data-date={date}
        data-state={d ? (d.empty ? 'empty' : 'ok') : err ? 'error' : 'loading'}
        data-zt={d?.totalZt ?? ''}
        data-max={d?.maxCount ?? ''}
        data-levels={d?.levels.length ?? 0}
        data-plates={d?.plates.length ?? 0}
        data-hot={d?.hot.length ?? 0}
        data-zb={d?.zb.length ?? 0}
        data-mini={mini ? '1' : '0'}
        data-w={w}
        data-h={h}
      />
    </div>
  )
}

/** 涨停高度：按连板数分档，最高在上；档头是全量家数，明细不足时如实写出缺多少。 */
function LadderBody({d, w, onWidthChange, expanded, onToggle, onPick, onMenu}: {
  d: UpData
  w: number
  onWidthChange: (width: number) => void
  expanded: number[]
  onToggle: (boards: number) => void
  onPick: (s: {code: string; name: string}) => void
  onMenu: (s: {code: string; name: string}, x: number, y: number) => void
}) {
  const open = new Set(expanded)
  const cols = colView(LADDER_PLAN, w)
  const on = (k: string) => cols.visible.has(k)
  if (!d.levels.length) return <PanelEmpty>该日没有连板分档（涨停家数为 0）</PanelEmpty>
  return (
    <ScrollArea onWidthChange={onWidthChange}>
      <table className="tbl">
        <thead className="sticky top-0 z-(--z-sticky) bg-panel">
          <tr>
            <th style={cellStyle(LADDER_PLAN, 'name', cols.mainW)} className="truncate text-left">名称 / 板型</th>
            {on('time') && <th style={cellStyle(LADDER_PLAN, 'time', cols.mainW)}>首封</th>}
            {on('fdMax') && <th style={cellStyle(LADDER_PLAN, 'fdMax', cols.mainW)} title="封单比（封单额 / 流通市值）">封单比</th>}
            {on('fdClose') && <th style={cellStyle(LADDER_PLAN, 'fdClose', cols.mainW)} title="收盘封单比">收盘封单</th>}
            {on('amount') && <th style={cellStyle(LADDER_PLAN, 'amount', cols.mainW)}>成交额</th>}
            {on('cap') && <th style={cellStyle(LADDER_PLAN, 'cap', cols.mainW)}>市值</th>}
          </tr>
        </thead>
        <tbody>
          {d.levels.map(l => (
            <LevelRows key={l.boards} level={l} open={open.has(l.boards)} w={w} onToggle={() => onToggle(l.boards)} onPick={onPick} onMenu={onMenu} />
          ))}
        </tbody>
      </table>
    </ScrollArea>
  )
}

function LevelRows({level, open, w, onToggle, onPick, onMenu}: {
  level: UpLevel
  open: boolean
  w: number
  onToggle: () => void
  onPick: (s: {code: string; name: string}) => void
  onMenu: (s: {code: string; name: string}, x: number, y: number) => void
}) {
  const total = level.count ?? level.stocks.length
  const empty = level.stocks.length === 0
  const cols = colView(LADDER_PLAN, w)
  const on = (k: string) => cols.visible.has(k)
  const st = (k: string) => cellStyle(LADDER_PLAN, k, cols.mainW)
  return (
    <>
      <tr className="cursor-pointer select-none bg-hover/40" onClick={empty ? undefined : onToggle} aria-expanded={open}>
        <td colSpan={cols.visible.size} className="text-left">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <b className={cn('num text-[12px]', level.boards >= 5 ? 'text-up' : level.boards >= 3 ? 'text-warn' : 'text-fg') /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}>
              {level.boards} 板
            </b>
            <span className="num text-[11px] text-muted">{total} 只</span>
            {level.missing > 0 && (
              <span className="text-[10.5px] text-faint" title="ban_info 是全集；plate_stocks 只覆盖热门板块">
                另有 {level.missing} 只无板块明细
              </span>
            )}
            {!empty && <span className="text-[10.5px] text-faint">{open ? '▾' : '▸'}</span>}
          </div>
        </td>
      </tr>
      {open && level.stocks.map(s => (
        <tr key={s.code} className="cursor-pointer hover:bg-row-on" title={`点击：同组盘口/日K 切到「${s.name || s.code}」`}
          onClick={() => onPick(s)}
          onContextMenu={e => { e.preventDefault(); e.stopPropagation(); onMenu(s, e.clientX, e.clientY) }}>
          <td style={st('name')} className="min-w-0 text-left" data-superchart-code={s.code} data-superchart-name={s.name}>
            <div className="flex min-w-0 items-baseline gap-1.5">
              <button
                type="button"
                onClick={e => { e.stopPropagation(); onPick(s) }}
                className="min-w-0 truncate font-medium text-fg underline decoration-line underline-offset-2 hover:text-accent"
              >{s.name || s.code}</button>
              {cols.mainW >= 150 && <span className="num flex-none text-[10.5px] text-faint">{s.code}</span>}
              {s.type && cols.mainW >= 150 && <span className={cn('flex-none text-[10.5px]', typeClass(s.type))}>{typeText(s.type)}</span>}
              {s.desc && cols.mainW >= 150 && <span className="flex-none text-[10.5px] text-warn">{s.desc}</span>}
              {s.plates.length > 0 && cols.mainW >= 260 && (
                <span className="truncate text-[10.5px] text-faint">{s.plates.slice(0, 2).join(' · ')}</span>
              )}
            </div>
          </td>
          {on('time') && <td style={st('time')} className="num text-left text-muted">{s.time || '—'}</td>}
          {on('fdMax') && <td style={st('fdMax')} className="num">{fdText(s.fdMax)}</td>}
          {on('fdClose') && <td style={st('fdClose')} className="num">{fdText(s.fdClose)}</td>}
          {on('amount') && <td style={st('amount')} className="num">{yiText(s.amount)}</td>}
          {on('cap') && <td style={st('cap')} className="num text-muted">{yiText(s.cap)}</td>}
        </tr>
      ))}
    </>
  )
}

/** 板块热度：回包自带热度分（不复算）；涨停/炸板只数从板块明细里数。 */
function PlateBody({d, w, onWidthChange}: {d: UpData; w: number; onWidthChange: (width: number) => void}) {
  if (!d.plates.length) return <PanelEmpty>该日没有热门板块</PanelEmpty>
  const max = d.plates.reduce<number | null>((m, p) => (p.score != null && (m == null || p.score > m) ? p.score : m), null)
  const cols = colView(PLATE_PLAN, w)
  const on = (k: string) => cols.visible.has(k)
  return (
    <ScrollArea onWidthChange={onWidthChange}>
      <table className="tbl">
        <thead className="sticky top-0 z-(--z-sticky) bg-panel">
          <tr>
            <th style={cellStyle(PLATE_PLAN, 'name', cols.mainW)} className="truncate text-left">板块</th>
            {on('score') && <th style={cellStyle(PLATE_PLAN, 'score', cols.mainW)}>热度</th>}
            {on('zt') && <th style={cellStyle(PLATE_PLAN, 'zt', cols.mainW)}>涨停</th>}
            {on('zb') && <th style={cellStyle(PLATE_PLAN, 'zb', cols.mainW)}>炸板</th>}
            {on('bar') && <th style={cellStyle(PLATE_PLAN, 'bar', cols.mainW)}>热度条</th>}
          </tr>
        </thead>
        <tbody>
          {d.plates.map(p => <PlateRow key={p.code || p.name} p={p} max={max} cols={cols} />)}
        </tbody>
      </table>
    </ScrollArea>
  )
}

function PlateRow({p, max, cols}: {p: UpPlate; max: number | null; cols: ColView}) {
  const on = (k: string) => cols.visible.has(k)
  const st = (k: string) => cellStyle(PLATE_PLAN, k, cols.mainW)
  return (
    <tr>
      <td style={st('name')} className="min-w-0 text-left">
        <div className="flex min-w-0 items-baseline gap-1.5">
          <span className="min-w-0 truncate font-medium">{p.name}</span>
          {cols.mainW >= 150 && <span className="num flex-none text-[10.5px] text-faint">{p.code}</span>}
        </div>
      </td>
      {on('score') && <td style={st('score')} className="num text-right">{scoreText(p.score)}</td>}
      {on('zt') && <td style={st('zt')} className="num text-up">{p.zt ?? '—' /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}</td>}
      {on('zb') && <td style={st('zb')} className="num text-down">{p.zb ?? '—' /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}</td>}
      {on('bar') && (
        <td style={st('bar')}>
          <span className="block h-1.5 rounded-full bg-hover">
            <span className="block h-1.5 rounded-full bg-up/70" style={{width: `${barPct(p.score, max)}%`}} />
          </span>
        </td>
      )}
    </tr>
  )
}

/** 个股热度：回包自带热度分与门槛，不自己算「人气」。 */
function HotBody({d, w, onWidthChange, onPick, onMenu}: {d: UpData; w: number; onWidthChange: (width: number) => void; onPick: (s: {code: string; name: string}) => void; onMenu: (s: {code: string; name: string}, x: number, y: number) => void}) {
  if (!d.hot.length) return <PanelEmpty>该日没有个股热度</PanelEmpty>
  const cols = colView(HOT_PLAN, w)
  const on = (k: string) => cols.visible.has(k)
  return (
    <ScrollArea onWidthChange={onWidthChange}>
      <table className="tbl">
        <thead className="sticky top-0 z-(--z-sticky) bg-panel">
          <tr>
            <th style={cellStyle(HOT_PLAN, 'name', cols.mainW)} className="truncate text-left">名称</th>
            {on('score') && (
              <th style={cellStyle(HOT_PLAN, 'score', cols.mainW)} title={d.hotN == null ? '热度分' : `热度分（≥${d.hotN} 为超级热门）`}>热度</th>
            )}
            {on('plates') && <th style={cellStyle(HOT_PLAN, 'plates', cols.mainW)} className="text-left">板块</th>}
          </tr>
        </thead>
        <tbody>
          {d.hot.map(h => <HotRow key={h.code} h={h} cols={cols} onPick={onPick} onMenu={onMenu} />)}
        </tbody>
      </table>
    </ScrollArea>
  )
}

function HotRow({h, cols, onPick, onMenu}: {h: UpHot; cols: ColView; onPick: (s: {code: string; name: string}) => void; onMenu: (s: {code: string; name: string}, x: number, y: number) => void}) {
  const on = (k: string) => cols.visible.has(k)
  const st = (k: string) => cellStyle(HOT_PLAN, k, cols.mainW)
  return (
    <tr className="cursor-pointer hover:bg-row-on" title={`点击：同组盘口/日K 切到「${h.name || h.code}」`}
      onClick={() => onPick(h)}
      onContextMenu={e => { e.preventDefault(); e.stopPropagation(); onMenu(h, e.clientX, e.clientY) }}>
      <td style={st('name')} className="min-w-0 text-left" data-superchart-code={h.code} data-superchart-name={h.name}>
        <div className="flex min-w-0 items-baseline gap-1.5">
          <button
            type="button"
            onClick={e => { e.stopPropagation(); onPick(h) }}
            className={cn('min-w-0 truncate font-medium underline decoration-line underline-offset-2 hover:text-accent', h.superHot ? 'text-up' : 'text-fg') /* 非方向色：涨停/强势标记（不是涨跌） */}
          >{h.name || h.code}</button>
          {cols.mainW >= 150 && <span className="num flex-none text-[10.5px] text-faint">{h.code}</span>}
          {h.superHot && cols.mainW >= 150 && <span className="flex-none rounded-[4px] bg-warn-bg px-1 text-[10px] text-warn">超热</span>}
        </div>
      </td>
      {on('score') && <td style={st('score')} className="num text-right">{scoreText(h.score)}</td>}
      {on('plates') && <td style={st('plates')} className="truncate text-left text-muted" title={h.plates.join(' · ')}>{h.plates.length ? h.plates.join(' · ') : '—'}</td>}
    </tr>
  )
}

/** 炸板股：回包里是多板块重复列出，model 已按代码去重。 */
function ZbBody({d, w, onWidthChange, onPick, onMenu}: {d: UpData; w: number; onWidthChange: (width: number) => void; onPick: (s: {code: string; name: string}) => void; onMenu: (s: {code: string; name: string}, x: number, y: number) => void}) {
  if (!d.zb.length) return <PanelEmpty>该日没有炸板股（真的没有，不是没取到）</PanelEmpty>
  const cols = colView(ZB_PLAN, w)
  const on = (k: string) => cols.visible.has(k)
  return (
    <ScrollArea onWidthChange={onWidthChange}>
      <table className="tbl">
        <thead className="sticky top-0 z-(--z-sticky) bg-panel">
          <tr>
            <th style={cellStyle(ZB_PLAN, 'name', cols.mainW)} className="truncate text-left">名称</th>
            {on('time') && <th style={cellStyle(ZB_PLAN, 'time', cols.mainW)}>炸板时间</th>}
            {on('boards') && <th style={cellStyle(ZB_PLAN, 'boards', cols.mainW)} title="曾到几板">曾到</th>}
            {on('fdMax') && <th style={cellStyle(ZB_PLAN, 'fdMax', cols.mainW)}>封单比</th>}
            {on('amount') && <th style={cellStyle(ZB_PLAN, 'amount', cols.mainW)}>成交额</th>}
            {on('cap') && <th style={cellStyle(ZB_PLAN, 'cap', cols.mainW)}>市值</th>}
          </tr>
        </thead>
        <tbody>
          {d.zb.map(s => <ZbRow key={s.code} s={s} cols={cols} onPick={onPick} onMenu={onMenu} />)}
        </tbody>
      </table>
    </ScrollArea>
  )
}

function ZbRow({s, cols, onPick, onMenu}: {s: UpStock; cols: ColView; onPick: (s: {code: string; name: string}) => void; onMenu: (s: {code: string; name: string}, x: number, y: number) => void}) {
  const on = (k: string) => cols.visible.has(k)
  const st = (k: string) => cellStyle(ZB_PLAN, k, cols.mainW)
  return (
    <tr className="cursor-pointer hover:bg-row-on" title={`点击：同组盘口/日K 切到「${s.name || s.code}」`}
      onClick={() => onPick(s)}
      onContextMenu={e => { e.preventDefault(); e.stopPropagation(); onMenu(s, e.clientX, e.clientY) }}>
      <td style={st('name')} className="min-w-0 text-left" data-superchart-code={s.code} data-superchart-name={s.name}>
        <div className="flex min-w-0 items-baseline gap-1.5">
          <button
            type="button"
            onClick={e => { e.stopPropagation(); onPick(s) }}
            className="min-w-0 truncate font-medium text-fg underline decoration-line underline-offset-2 hover:text-accent"
          >{s.name || s.code}</button>
          {cols.mainW >= 150 && <span className="num flex-none text-[10.5px] text-faint">{s.code}</span>}
          {s.plates.length > 0 && cols.mainW >= 260 && (
            <span className="truncate text-[10.5px] text-faint">{s.plates.slice(0, 2).join(' · ')}</span>
          )}
        </div>
      </td>
      {on('time') && <td style={st('time')} className="num text-left text-muted">{s.time || '—'}</td>}
      {on('boards') && <td style={st('boards')} className="num text-left">{boardText(s.boards)}</td>}
      {on('fdMax') && <td style={st('fdMax')} className="num">{fdText(s.fdMax)}</td>}
      {on('amount') && <td style={st('amount')} className="num">{yiText(s.amount)}</td>}
      {on('cap') && <td style={st('cap')} className="num text-muted">{yiText(s.cap)}</td>}
    </tr>
  )
}
