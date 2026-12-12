import {useEffect, useRef, useState} from 'react'
import {ArrowDown, ArrowUp} from 'lucide-react'
import {app} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {showToast} from '../../core/toast'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {cn} from '../../lib/cn'
import {usePanelBox} from '../../core/tier'
import {asOfText, dirClass, fmtPct} from '../../lib/format'
import {
  codeFieldOf, DEFAULT_SORT, FUND_BUDGET, FUND_TABS, fundTabOf, fundTypeOf, fundTypeOptionsOf, growthText, isOnExchangeFund,
  MARKET_OPTIONS, marketOf, navText, nextSort, PAGE_SIZE, pageOf, RANK_COLS, SORT_FIELDS, sortFieldOf,
  sortOrderOf, type FundCard, type FundRankRow, type Market, type SortOrder,
} from './model'
import {
  FOLLOW_PAGE_SIZE, followFund, refreshFollow, searchFunds, unfollowFund, useFollow, useRanking,
  type FundSearchHit,
} from './projection'
import {HistoryDialog, HoldingsDialog} from './FundDialogs'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'

// 基金（迁移序 20）：两个页签。
//  - 基金自选：关注表里的卡（估值/净值/涨跌 + 十大持仓入口），60 秒刷新（Go 每页顺带抓一轮净值/估值），
//    按代码/名称搜索即可关注，卡上可取关；分页与复盘版 FundFollow.vue 同为每页 4 张。
//  - 基金排行：场外/场内 × 类型 × 排序（表头可点，换列默认降序）× 分页，与复盘版 FundRanking.vue
//    同一条 GetFundRanking；每行可关注、看持仓、看净值走势。
// 关注/取关只走 Go 的 FollowFund / UnFollowFund（与复盘版同一张 followed_fund 表），不新开写库路径。
// 空值口径：净值/涨跌/规模取不到一律「—」，不写 0；空表与失败都写明「可能失败」，不假装没有。

interface DialogState {
  kind: 'holdings' | 'history'
  code: string
  name: string
}

export function FundView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const tab = fundTabOf(params?.tab)

  function apply(patch: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...patch}})
  }

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 py-1.5">
        <div className="seg" role="tablist" aria-label="基金页签">
          {FUND_TABS.map(t => (
            <button
              key={t.key}
              type="button"
              role="tab"
              aria-selected={tab === t.key}
              onClick={() => { if (t.key !== tab) apply({tab: t.key}) }}
              className="text-[11.5px]"
            >
              {t.label}
            </button>
          ))}
        </div>
      </div>
      {tab === 'follow'
        ? <FollowTab params={params ?? {}} apply={apply} />
        : <RankTab params={params ?? {}} apply={apply} />}
    </div>
  )
}

// —— 基金自选 ——

function FollowTab({params, apply}: {
  params: Record<string, unknown>
  apply: (patch: Record<string, unknown>) => void
}) {
  const page = pageOf(params.fpage)
  const keyword = typeof params.kw === 'string' ? params.kw : ''
  const feed = useFollow(page, FOLLOW_PAGE_SIZE, keyword)
  const data = feed.data
  // 时点文案只由 lib 给出：有行情时点写行情时点，没有写「取于 HH:MM」，都没有是「—」
  const at = asOfText(feed.asOf, feed.fetchedAt)

  const [input, setInput] = useState(keyword)
  const [hits, setHits] = useState<FundSearchHit[]>([])
  const [searching, setSearching] = useState(false)
  const [dialog, setDialog] = useState<DialogState | null>(null)
  const debounce = useRef<ReturnType<typeof setTimeout> | null>(null)

  // 输入停顿 400ms：一半用于改关键词（重取关注页），一半用于拉搜索候选
  useEffect(() => {
    if (debounce.current) clearTimeout(debounce.current)
    const kw = input.trim()
    debounce.current = setTimeout(() => {
      if (kw !== keyword) apply({kw, fpage: 1})
      if (!kw) { setHits([]); setSearching(false); return }
      setSearching(true)
      searchFunds(kw)
        .then(list => setHits(list.slice(0, 8)))
        .catch(() => setHits([]))
        .finally(() => setSearching(false))
    }, 400)
    return () => { if (debounce.current) clearTimeout(debounce.current) }
    // keyword/apply 变化不该重排输入框自己的防抖
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [input])

  async function follow(code: string, name?: string) {
    const r = await followFund(code).catch(e => `失败：${String((e as {message?: string})?.message ?? e)}`)
    const t = String(r ?? '').trim()
    if (t === '关注成功') showToast(`已关注 ${name ?? code}（${code}）`)
    else if (t === '已经关注了') showToast(`${name ?? code} 已在关注列表`)
    else showToast(`关注失败：${t || '后端没有返回结果'}`, {tone: 'error'})
    setHits([])
    setInput('')
    if (t === '关注成功' || t === '已经关注了') {
      if (keyword) apply({kw: '', fpage: 1})
      else refreshFollow(page, FOLLOW_PAGE_SIZE, keyword)
    }
  }

  async function unfollow(c: FundCard) {
    const r = await unfollowFund(c.code).catch(e => `失败：${String((e as {message?: string})?.message ?? e)}`)
    const t = String(r ?? '').trim()
    if (t === '取消关注成功') {
      showToast(`已取消关注 ${c.name}`)
      // 取关的是本页最后一张：退回上一页（复盘版同义）
      if ((data?.cards.length ?? 0) <= 1 && page > 1) apply({fpage: page - 1})
      else refreshFollow(page, FOLLOW_PAGE_SIZE, keyword)
    } else showToast(`取消关注失败：${t || '后端没有返回结果'}`, {tone: 'error'})
  }

  const codeLike = /^\d{6}$/.test(input.trim()) && !hits.some(h => h.code === input.trim())

  return (
    <>
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 pb-1.5">
        <div className="relative min-w-0 flex-1">
          <input
            value={input}
            onChange={e => setInput(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter' && /^\d{6}$/.test(input.trim())) void follow(input.trim()) }}
            placeholder="搜索基金代码/名称关注"
            aria-label="搜索基金代码或名称"
            className="field h-7 w-full text-[11.5px]"
          />
          {(hits.length > 0 || codeLike || searching) && (
            <div className="absolute left-0 right-0 top-8 z-20 max-h-[240px] overflow-y-auto rounded-ctl border border-line bg-float shadow-float" role="listbox" aria-label="基金搜索结果">
              {hits.map(h => (
                <button
                  key={h.code}
                  type="button"
                  role="option"
                  aria-selected={false}
                  onClick={() => void follow(h.code, h.name)}
                  className="flex w-full items-baseline gap-2 px-2 py-1 text-left text-[11.5px] hover:bg-hover"
                >
                  <span className="truncate">{h.name || h.code}</span>
                  <span className="num flex-none text-[10.5px] text-faint">{h.code}</span>
                  {h.type && <span className="flex-none text-[10.5px] text-faint">{h.type}</span>}
                </button>
              ))}
              {codeLike && (
                <button
                  type="button"
                  onClick={() => void follow(input.trim())}
                  className="flex w-full items-baseline gap-2 px-2 py-1 text-left text-[11.5px] hover:bg-hover"
                >
                  <span>直接关注代码 <span className="num">{input.trim()}</span></span>
                </button>
              )}
              {searching && hits.length === 0 && !codeLike && (
                <div className="px-2 py-1 text-[11px] text-faint">正在搜索…</div>
              )}
            </div>
          )}
        </div>
        {/* 60 秒刷新由 feed 负责；这里把取数时刻露出来，刷新成功它会变 */}
        <span className="num text-[10.5px] text-faint" title="每 60 秒自动刷新（非交易时段 5 分钟）">
          {at === '—' ? '' : at}
        </span>
        {data && data.pages > 1 && (
          <div className="flex items-center gap-1">
            <button type="button" className="btn h-7 px-1.5 text-[11.5px]" disabled={page <= 1} onClick={() => apply({fpage: page - 1})} title="上一页">‹</button>
            <span className="num text-[11px] text-faint">{page}/{data.pages}</span>
            <button type="button" className="btn h-7 px-1.5 text-[11.5px]" disabled={page >= data.pages} onClick={() => apply({fpage: page + 1})} title="下一页">›</button>
          </div>
        )}
      </div>

      <FeedGate feed={feed} loading="正在取基金关注表（Go 会顺带抓一轮净值/估值）…">
        {d => (
          <ScrollArea>
            {d.cards.length === 0 ? (
              <PanelEmpty>{d.note ?? '还没有关注基金'}</PanelEmpty>
            ) : (
              <div className="grid grid-cols-1 gap-2 px-2 pb-2 @min-[660px]:grid-cols-2">
                {d.cards.map(c => (
                  <FundCardView
                    key={c.code}
                    card={c}
                    onHoldings={() => setDialog({kind: 'holdings', code: c.code, name: c.name})}
                    onHistory={() => setDialog({kind: 'history', code: c.code, name: c.name})}
                    onUnfollow={() => void unfollow(c)}
                  />
                ))}
              </div>
            )}
          </ScrollArea>
        )}
      </FeedGate>

      <PanelFoot
        left={data ? `关注 ${data.total} 只${keyword ? ` · 匹配「${keyword}」` : ''}` : ''}
        right={data ? `第 ${data.page}/${data.pages} 页 · ${at}` : ''}
      />
      <span
        className="sr-only"
        data-fund-tab="follow"
        data-fund-page={page}
        data-fund-cards={data ? String(data.cards.length) : ''}
        data-fund-total={data ? String(data.total) : ''}
        data-fund-fetched={feed.fetchedAt ?? ''}
      />
      {dialog?.kind === 'holdings' && <HoldingsDialog code={dialog.code} name={dialog.name} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'history' && <HistoryDialog code={dialog.code} name={dialog.name} onClose={() => setDialog(null)} />}
    </>
  )
}

/** 大数字那一块：场外先看实际净值（有前一日净值时），再退估值、单位净值；场内看实时价格。 */
function headline(c: FundCard): {label: string; value: string; rate: number | null; sub: string | null} {
  const onEx = isOnExchangeFund(c.code)
  if (!onEx && c.nav != null && c.actualRate != null) {
    return {label: '实际净值', value: navText(c.nav), rate: c.actualRate, sub: c.navDate}
  }
  if (c.estimate != null) {
    return {label: onEx ? '实时价格' : '估算净值', value: navText(c.estimate), rate: c.estimateRate, sub: c.estimateTime}
  }
  if (c.nav != null) {
    return {label: '单位净值', value: navText(c.nav), rate: onEx ? null : c.actualRate, sub: c.navDate}
  }
  return {label: onEx ? '实时价格' : '估算净值', value: '—', rate: null, sub: null}
}

function FundCardView({card, onHoldings, onHistory, onUnfollow}: {
  card: FundCard
  onHoldings: () => void
  onHistory: () => void
  onUnfollow: () => void
}) {
  const h = headline(card)
  const growths = card.growths.filter(g => g.value != null)
  return (
    <div
      className="flex min-w-0 flex-col rounded-ctl border border-line bg-panel2/40 p-2.5"
      data-fund-card={card.code}
      data-fund-nav={card.nav == null ? '' : String(card.nav)}
      data-fund-rate={card.actualRate == null ? '' : String(card.actualRate)}
      data-fund-estimate={card.estimate == null ? '' : String(card.estimate)}
    >
      <div className="flex min-w-0 items-baseline justify-between gap-2">
        <span className="truncate text-[12.5px] font-medium" title={card.name}>{card.name}</span>
        <span className="num flex-none text-[10.5px] text-faint">{card.code}</span>
      </div>

      <div className="mt-1.5 flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
        <span className="text-[10.5px] text-faint">{h.label}</span>
        <span className={cn('num text-[20px] font-semibold leading-none', dirClass(h.rate))}>{h.value}</span>
        <span className={cn('num text-[12px]', dirClass(h.rate))}>{h.rate == null ? '—' : growthText(h.rate)}</span>
        {h.sub && <span className="num text-[10.5px] text-faint">{h.sub}</span>}
      </div>

      {growths.length > 0 && (
        <div className="mt-1.5 flex flex-wrap gap-1">
          {growths.map(g => (
            <span key={g.key} className={cn('num rounded-ctl bg-hover px-1 py-px text-[10.5px]', dirClass(g.value))} title={`${g.label}涨幅`}>
              {g.label} {fmtPct(g.value)}
            </span>
          ))}
        </div>
      )}

      <div className="mt-1.5 flex min-w-0 items-baseline justify-between gap-2">
        <span className="truncate text-[10.5px] text-faint">{card.company ?? '—'} · {card.manager ?? '—'}</span>
        <span className="num flex-none text-[10.5px] text-faint">{card.type ?? ''}</span>
      </div>

      {/* 窄卡时按钮换行而不是把卡片撑出横向滚动条 */}
      <div className="mt-1.5 flex flex-none flex-wrap items-center gap-1">
        <button type="button" className="btn h-6 px-1.5 text-[11px]" onClick={onHoldings} title="看十大持仓">十大持仓</button>
        <button type="button" className="btn h-6 px-1.5 text-[11px]" onClick={onHistory} title="看净值走势与近 30 条历史净值">净值走势</button>
        <span className="flex-1" />
        <button type="button" className="btn h-6 px-1.5 text-[11px]" onClick={onUnfollow} title="从基金关注表里移除">取关</button>
      </div>
    </div>
  )
}

// —— 基金排行 ——

function RankTab({params, apply}: {
  params: Record<string, unknown>
  apply: (patch: Record<string, unknown>) => void
}) {
  const market: Market = marketOf(params.market)
  const fundType = fundTypeOf(market, params.ftype)
  const sortField = sortFieldOf(params.sort)
  const sortOrder: SortOrder = sortOrderOf(params.order)
  const page = pageOf(params.page)
  const feed = useRanking(market, fundType, sortField, sortOrder, page, PAGE_SIZE)
  const data = feed.data
  const at = asOfText(feed.asOf, feed.fetchedAt)
  const rows = data?.rows ?? []
  const [dialog, setDialog] = useState<DialogState | null>(null)
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)
  // 列预算按表自身量到的宽算（§4.1）：表是 width:100% + 最小宽，宽度由容器定，收列不会反过来改变量值
  const tableRef = useRef<HTMLTableElement>(null)
  const {w: tableW} = usePanelBox(tableRef)
  const vis = FUND_BUDGET.visibleAt(tableW)
  const shownCols = RANK_COLS.filter(c => vis.has(c.key))

  function setMarket(m: Market) {
    if (m === market) return
    apply({market: m, ftype: fundTypeOf(m, undefined), page: 1})
  }

  function sortBy(field: string) {
    const n = nextSort(sortField, sortOrder, field)
    if (n.field === sortField && n.order === sortOrder) return
    apply({sort: n.field, order: n.order, page: 1})
  }

  async function follow(r: FundRankRow) {
    const res = await followFund(r.code).catch(e => `失败：${String((e as {message?: string})?.message ?? e)}`)
    const t = String(res ?? '').trim()
    if (t === '关注成功') showToast(`已关注 ${r.name}（${r.code}）`)
    else if (t === '已经关注了') showToast(`${r.name} 已在关注列表`)
    else showToast(`关注失败：${t || '后端没有返回结果'}`, {tone: 'error'})
  }

  return (
    <>
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 pb-1.5">
        <div className="seg" role="group" aria-label="场内或场外">
          {MARKET_OPTIONS.map(o => (
            <button key={o.key} type="button" aria-pressed={market === o.key} onClick={() => setMarket(o.key)} className="text-[11.5px]">
              {o.label}
            </button>
          ))}
        </div>
        <select
          value={fundType}
          onChange={e => apply({ftype: fundTypeOf(market, e.target.value), page: 1})}
          aria-label="基金类型"
          title="基金类型"
          className="field h-7 !px-1.5 text-[11.5px]"
        >
          {fundTypeOptionsOf(market).map(o => <option key={o.key} value={o.key}>{o.label}</option>)}
        </select>
        <select
          value={sortField}
          onChange={e => apply({sort: sortFieldOf(e.target.value), order: 'desc', page: 1})}
          aria-label="排序字段"
          title="排序字段"
          className="field h-7 !px-1.5 text-[11.5px]"
        >
          {SORT_FIELDS.map(f => <option key={f.key} value={f.key}>{f.label}</option>)}
        </select>
        <button
          type="button"
          onClick={() => apply({order: sortOrder === 'asc' ? 'desc' : 'asc', page: 1})}
          title={sortOrder === 'asc' ? '当前：从小到大' : '当前：从大到小'}
          aria-label={sortOrder === 'asc' ? '当前升序，点击改为降序' : '当前降序，点击改为升序'}
          className="btn inline-flex h-7 items-center gap-1 px-2 text-[11.5px]"
        >
          {sortOrder === 'asc' ? <ArrowUp size={12} /> : <ArrowDown size={12} />}
          {sortOrder === 'asc' ? '升序' : '降序'}
        </button>
        <span className="flex-1" />
        <button type="button" className="btn h-7 px-1.5 text-[11.5px]" disabled={page <= 1} onClick={() => apply({page: page - 1})} title="上一页">‹</button>
        <span className="num text-[11px] text-faint">{data ? `${data.page}/${data.pages || '—'}` : '—'}</span>
        <button
          type="button"
          className="btn h-7 px-1.5 text-[11.5px]"
          disabled={!data || data.pages === 0 || page >= data.pages}
          onClick={() => apply({page: page + 1})}
          title="下一页"
        >›</button>
      </div>

      {/* 表用 .tbl（width:100%，表宽由容器定）而不是 .tbl-x（width:auto，表宽由列宽和定）：
          后者量到的宽会被「刚放出来的列」撑大，收列结果反过来喂给量值，宽度会在两档之间来回跳。 */}
      <FeedGate feed={feed} loading="正在取基金排行…">
        {d => (
          <ScrollArea>
            {d.rows.length === 0 ? (
              <PanelEmpty>{d.note ?? '这一档没有排行数据'}</PanelEmpty>
            ) : (
              // 主列：名称——由 fund/model 的 RANK_COLS 声明（任何宽度都保留），这里按预算渲染
              <table ref={tableRef} className="tbl" style={{minWidth: FUND_BUDGET.minWidth}}>
                <thead className="sticky top-0 z-(--z-sticky) bg-panel">
                  <tr>
                    {shownCols.map(c => {
                      const sorted = c.field === sortField
                      const mark = sorted ? (sortOrder === 'asc' ? ' ↑' : ' ↓') : ''
                      return (
                        <th
                          key={c.key}
                          aria-sort={sorted ? (sortOrder === 'asc' ? 'ascending' : 'descending') : c.field ? 'none' : undefined}
                          className={cn(c.left && 'text-left')}
                          style={{width: FUND_BUDGET.widthOf(c.key) ?? undefined}}
                        >
                          {c.field ? (
                            <button
                              type="button"
                              onClick={() => sortBy(c.field!)}
                              title={`按${c.label}排序`}
                              className={cn('flex w-full items-center gap-1', c.left ? 'justify-start' : 'justify-end')}
                            >
                              {c.label}{mark}
                            </button>
                          ) : c.label}
                        </th>
                      )
                    })}
                    <th style={{width: FUND_BUDGET.widthOf('ops') ?? undefined}}>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map(r => (
                    <tr key={r.code} data-fund-rank-row={r.code} onContextMenu={e => {
                      e.preventDefault()
                      e.stopPropagation()
                      setMenu({code: r.code, name: r.name, x: e.clientX, y: e.clientY})
                    }}>
                      {shownCols.map(c => (
                        c.key === 'name' ? (
                          <td key={c.key} className="min-w-0 text-left" data-superchart-code={r.code} data-superchart-name={r.name}>
                            <div className="flex min-w-0 items-baseline gap-1.5">
                              <span className="truncate font-medium" title={r.name}>{r.name}</span>
                              <span className="num flex-none text-[10.5px] text-faint @max-[300px]:hidden">{r.code}</span>
                            </div>
                          </td>
                        ) : c.key === 'nav' ? (
                          <td key={c.key} className="num">{navText(r.nav)}</td>
                        ) : c.key === 'acc' ? (
                          <td key={c.key} className="num">{navText(r.accumulated)}</td>
                        ) : c.key === 'scale' ? (
                          <td key={c.key} className="num">{r.scale == null ? '—' : r.scale.toFixed(2)}</td>
                        ) : c.key === 'type' ? (
                          <td key={c.key} className="truncate text-[11px] text-muted" title={r.typeDetail ?? undefined}>{r.typeDetail ?? '—'}</td>
                        ) : (
                          <td key={c.key} className={cn('num', dirClass(r.growth[c.key]))}>
                            {fmtPct(r.growth[c.key])}
                          </td>
                        )
                      ))}
                      <td>
                        <div className="flex items-center justify-end gap-0.5">
                          <button type="button" className="btn h-6 px-1 text-[11px]" title="关注这只基金" onClick={() => void follow(r)}>关注</button>
                          <button
                            type="button"
                            className="btn h-6 px-1 text-[11px]"
                            title="看十大持仓"
                            onClick={() => setDialog({kind: 'holdings', code: r.code, name: r.name})}
                          >持仓</button>
                          <button
                            type="button"
                            className="btn h-6 px-1 text-[11px]"
                            title="看净值走势与历史净值"
                            onClick={() => setDialog({kind: 'history', code: r.code, name: r.name})}
                          >详情</button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </ScrollArea>
        )}
      </FeedGate>

      <PanelFoot
        left={data ? `${d0(data.total)} 只基金` : ''}
        right={data ? `第 ${data.page}/${data.pages || '—'} 页 · 净值日期 ${data.asOf ?? '—'} · ${at}` : ''}
      />
      <span
        className="sr-only"
        data-fund-tab="rank"
        data-fund-market={market}
        data-fund-type={fundType}
        data-fund-sort={sortField}
        data-fund-order={sortOrder}
        data-fund-page={page}
        data-fund-rows={data ? String(data.rows.length) : ''}
        data-fund-fetched={feed.fetchedAt ?? ''}
      />
      {dialog?.kind === 'holdings' && <HoldingsDialog code={dialog.code} name={dialog.name} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'history' && <HistoryDialog code={dialog.code} name={dialog.name} onClose={() => setDialog(null)} />}
      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
    </>
  )
}

const d0 = (n: number) => (n > 0 ? String(n) : '—')

/** 排行页签的默认参数（容器新建时的 params 可能为空）。 */
export const FUND_DEFAULTS = {tab: 'follow', market: 'kf', ftype: 'all', sort: DEFAULT_SORT, order: 'desc', page: 1, fpage: 1, kw: ''}

/** 给 index.ts 的 snapshot 用：把行压成包里的样子（字段名 snake_case）。 */
export const rankRowPacket = (r: FundRankRow) => ({
  ...codeFieldOf(r.code),
  name: r.name,
  type: r.typeDetail,
  nav: r.nav,
  accumulated: r.accumulated,
  nav_date: r.navDate,
  growth: {...r.growth},
  // 规模的基本单位是元：源给的是亿元，这里只改名标明口径，不换数（C04）
  scale_yi: r.scale,
  purchasable: r.purchasable,
})

/** 供 index.ts 复用：排行的行在 snapshot 里截到这么多。 */
export const ROWS_CAP = 50
