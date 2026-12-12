import {app} from '../../core/appState'
import {execute} from '../../core/commands'
import {useStore} from '../../core/store'
import {PolicyArchive} from './PolicyArchive'
import {useLayoutEffect, useRef, useState, type RefObject} from 'react'
import {ChevronRight, RefreshCw} from 'lucide-react'
import {PanelError, PanelFoot} from '../../canvas/PanelStates'
import {refreshFeed, type FeedState} from '../../core/feed'
import type {PanelProps} from '../../core/panels'
import {cn} from '../../lib/cn'
import {dirClass, fmtPct} from '../../lib/format'
import {
  anchorShift,
  canExpand,
  shownSources,
  toggleExpanded,
  type IndexCardIn,
  type MarqueeIn,
  type Source,
  type StatsIn,
  type TelegraphIn,
} from './model'
import {telegraphKey, useEmotion, useGlobal, useQuotes, useTelegraph} from './projection'

// 市场快讯（复盘版 market.vue 的「市场快讯」页 + AnalyzeMartket 顶部，迁移清单序 13）：
// 顶部全球股指跑马灯（悬停暂停）+ 市场热度/成交额/涨跌家数 + A 股四大指数卡，下方三列快讯
// （财联社电报 / 新浪财经 / 外媒），点标题展开全文、列头可刷新。外媒列与复盘版一致：没内容就不占一列。
//
// 缩容（v2.1 §7.1 / R-WB-126）：三列在窄容器里改成单列堆叠（容器查询，不用横向滚动条兜）；
// 跑马灯窄到放不下时只留「指数名 + 涨幅」，点位藏起来。内容靠上，余高留底部。
// 未知与 0 分开：取不到写「—」，不拿 0 冒充；某一路失败只在列头标「缺失」，其余列照常。

const n = (v: number | null | undefined) => (v == null ? '—' : v.toLocaleString('zh-CN'))

/** 跑马灯的动画。列表复制一份首尾相接、整体平移一半宽度，看起来就是无缝循环；
 *  指针停在跑马灯上时暂停（复盘版 n-marquee 的自动滚动心智，浏览器里用 CSS 实现）。
 *  系统开了「减少动态效果」时整条改换行铺开，不动也不藏内容。 */
const MARQUEE_CSS = `
@keyframes wb-news-marquee { from { transform: translateX(0); } to { transform: translateX(-50%); } }
.wb-news-strip:hover .wb-news-track { animation-play-state: paused; }
.wb-news-track { animation: wb-news-marquee var(--wb-marquee-dur, 40s) linear infinite; }
@media (prefers-reduced-motion: reduce) {
  .wb-news-track { animation: none; flex-wrap: wrap; width: auto; }
  .wb-news-track[data-dup] { display: none; }
}
`

function Marquee({items, failed}: {items: MarqueeIn[]; failed: boolean}) {
  if (!items.length) {
    return (
      <div className="flex h-6 flex-none items-center px-2.5 text-[11.5px] text-faint">
        {failed ? '全球股指未取到' : '全球股指暂无数据'}
      </div>
    )
  }
  // 速度按条数给（自定）：一条 2.6 秒，最少 24 秒跑完一遍，条数多也不会变快
  const dur = `${Math.max(24, Math.round(items.length * 2.6))}s`
  const row = (dup: boolean) => (
    <div className="flex shrink-0 items-center" aria-hidden={dup || undefined}>
      {items.map(it => (
        <span key={`${dup ? 'd' : 'u'}-${it.code || it.name}`} className="mr-4 inline-flex items-baseline gap-1 whitespace-nowrap text-[11.5px]">
          <span className="text-muted">{it.name}</span>
          {/* 窄容器只留指数名与涨幅：点位是次要信息 */}
          <span className={cn('num hidden @min-[420px]:inline', dirClass(it.changePct))}>{it.lastPx == null ? '—' : it.lastPx.toFixed(2)}</span>
          <span className={cn('num font-medium', dirClass(it.changePct))}>{fmtPct(it.changePct)}</span>
        </span>
      ))}
    </div>
  )
  return (
    <div className="wb-news-strip flex-none overflow-hidden whitespace-nowrap px-2.5 py-1" title="悬停可暂停滚动">
      <style>{MARQUEE_CSS}</style>
      <div className="wb-news-track flex w-max" style={{['--wb-marquee-dur' as string]: dur}}>
        {row(false)}
        <div data-dup>{row(true)}</div>
      </div>
    </div>
  )
}

function Stat({label, value, tone}: {label: string; value: string; tone?: string}) {
  return (
    <span className="inline-flex items-baseline gap-1 whitespace-nowrap text-[11.5px]">
      <span className="text-muted">{label}</span>
      <b className={cn('num text-[13px] font-semibold', tone ?? 'text-fg')}>{value}</b>
    </span>
  )
}

function StatsRow({stats, cards, failed}: {stats: StatsIn | null; cards: IndexCardIn[]; failed: boolean}) {
  return (
    <div className="flex flex-none flex-wrap items-center gap-x-3 gap-y-1 px-2.5 py-1">
      {failed && <span className="text-[11.5px] text-warn">市场热度未取到</span>}
      {stats && (
        <>
          <Stat label="热度" value={stats.heat == null ? '—' : `${stats.heat}°`} tone={stats.heat != null && stats.heat >= 50 ? 'text-up' : 'text-down' /* 非方向色：热度档位（不是涨跌） */} />
          <Stat label="总成交额" value={stats.turnover ?? '—'} />
          {stats.turnoverChange && (
            <span className={cn('num text-[11px]', stats.turnoverChange.startsWith('+') ? 'text-up' : 'text-down') /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}>
              {stats.turnoverChange.startsWith('+') ? '放量' : '缩量'} {stats.turnoverChange}
            </span>
          )}
          <Stat label="上涨" value={n(stats.up) /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */} tone="text-up" />
          <Stat label="下跌" value={n(stats.down) /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */} tone="text-down" />
          <Stat label="涨停" value={n(stats.limitUp) /* 非方向色：涨停/强势标记（不是涨跌） */} tone="text-up" />
          <Stat label="跌停" value={n(stats.limitDown) /* 非方向色：跌停标记（不是涨跌） */} tone="text-down" />
        </>
      )}
      {cards.map(c => (
        <span key={c.name} className="inline-flex items-baseline gap-1 whitespace-nowrap text-[11.5px]" title={c.found ? undefined : '这一路点位未取到'}>
          <span className="text-muted">{c.name}</span>
          <span className={cn('num font-medium', dirClass(c.changePct))}>{c.lastPx == null ? '—' : c.lastPx.toFixed(2)}</span>
          <span className={cn('num font-medium', dirClass(c.changePct))}>{fmtPct(c.changePct)}</span>
        </span>
      ))}
    </div>
  )
}

/**
 * 「新条目入列顶、不跳滚动」：记住视口最上面那条在内容坐标里的位置，列表更新后把 scrollTop
 * 补上它移动的差值——用户正在看的那条停在原地，新条目从上方推入。首次渲染与那条被截掉时不动。
 */
function useStickyAnchor(ref: RefObject<HTMLDivElement | null>, items: TelegraphIn[]) {
  const anchor = useRef<{key: string; top: number} | null>(null)
  const measure = (): {key: string; top: number} | null => {
    const el = ref.current
    if (!el) return null
    const base = el.getBoundingClientRect().top - el.scrollTop
    for (const node of el.querySelectorAll<HTMLElement>('[data-k]')) {
      const top = node.getBoundingClientRect().top - base
      if (top + node.offsetHeight > el.scrollTop) return {key: node.dataset.k ?? '', top}
    }
    return null
  }
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const prev = anchor.current
    if (prev) {
      const node = [...el.querySelectorAll<HTMLElement>('[data-k]')].find(k => k.dataset.k === prev.key)
      if (node) {
        const top = node.getBoundingClientRect().top - (el.getBoundingClientRect().top - el.scrollTop)
        const next = anchorShift(el.scrollTop, prev.top, top)
        if (Math.abs(next - el.scrollTop) > 0.5) el.scrollTop = next
      }
    }
    anchor.current = measure()
    // items 变了才重排；measure/ref 都是稳定的读数动作
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items])
  return () => { anchor.current = measure() }
}

function Item({t, splitDate, expanded, onToggle}: {t: TelegraphIn; splitDate: boolean; expanded: boolean; onToggle: () => void}) {
  const open = canExpand(t) && expanded
  return (
    <div data-k={t.key} className="py-1">
      {splitDate && t.date && (
        <div className="my-1 border-t border-inner pt-1 text-center text-[10.5px] text-faint">{t.date}</div>
      )}
      <div className="flex items-start gap-1.5">
        <span className={cn('num mt-0.5 shrink-0 rounded px-1 text-[10.5px]', t.isRed ? 'bg-up-bg text-up' : 'bg-hover text-muted') /* 非方向色：快讯红字（编辑语义，不是涨跌） */}>
          {t.time ? t.time.slice(0, 5) : '—'}
        </span>
        {canExpand(t) ? (
          <button
            type="button"
            onClick={onToggle}
            title={open ? '收起' : '展开全文'}
            className={cn('flex min-w-0 flex-1 items-start gap-0.5 text-left text-[12px] leading-snug', t.isRed ? 'text-up' : 'text-fg') /* 非方向色：快讯红字（编辑语义，不是涨跌） */}
          >
            <ChevronRight size={12} className={cn('mt-0.5 shrink-0 text-faint transition-transform', open && 'rotate-90')} />
            <span className="min-w-0 break-words">{t.title}</span>
          </button>
        ) : (
          <span className={cn('min-w-0 flex-1 break-words text-[12px] leading-snug', t.isRed ? 'text-up' : 'text-fg') /* 非方向色：快讯红字（编辑语义，不是涨跌） */}>
            {t.title || t.content}
          </span>
        )}
      </div>
      {open && <p className="mt-1 whitespace-pre-wrap break-words pl-[42px] text-[11.5px] leading-relaxed text-muted">{t.content}</p>}
      {(t.subjects.length > 0 || t.stocks.length > 0 || t.url) && (
        <div className="mt-0.5 flex flex-wrap gap-1 pl-[42px]">
          {t.subjects.map(s => <span key={`s-${s}`} className="rounded bg-down-bg px-1 text-[10.5px] text-down">{s}</span>) /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}
          {t.stocks.map(s => <span key={`k-${s}`} className="rounded bg-warn-bg px-1 text-[10.5px] text-warn">{s}</span>)}
          {t.url && (
            <a href={t.url} target="_blank" rel="noreferrer" className="rounded bg-link-bg px-1 text-[10.5px] text-link hover:underline">原文</a>
          )}
        </div>
      )}
    </div>
  )
}

function Column({source, feed, expanded, onToggle}: {
  source: Source
  feed: FeedState<TelegraphIn[]>
  expanded: ReadonlySet<string>
  onToggle: (key: string) => void
}) {
  const bodyRef = useRef<HTMLDivElement>(null)
  const items = feed.data ?? []
  const onScroll = useStickyAnchor(bodyRef, items)
  const err = feed.quality === 'error' ? (feed.error ?? '取数失败') : null
  return (
    <section className="flex min-h-0 flex-col rounded-ctl ring-1 ring-line" data-source={source}>
      <header className="flex h-[26px] flex-none items-center justify-between gap-1 border-b border-inner px-1.5">
        <span className="flex min-w-0 items-baseline gap-1">
          <b className="truncate text-[11.5px] font-medium text-fg">{source}</b>
          <span className="num shrink-0 text-[10.5px] text-faint">{items.length ? `${items.length} 条` : ''}</span>
          {err && <span className="shrink-0 rounded bg-warn-bg px-1 text-[10px] text-warn" title={err}>{feed.data ? '旧缓存' : '未取到'}</span>}
        </span>
        <button
          type="button"
          onClick={() => refreshFeed(telegraphKey(source))}
          title={`刷新「${source}」`}
          className="grid size-[20px] flex-none place-items-center rounded text-faint hover:bg-hover hover:text-fg"
        >
          <RefreshCw size={12} />
        </button>
      </header>
      <div
        ref={bodyRef}
        onScroll={onScroll}
        // overflow-anchor:none：Chromium 自带的滚动锚定也会补偿顶部插入，和上面按条目位置算的
        // 补偿叠加会把列表多推一整条。这里只留自己这一份补偿（WebView2/Chrome 都受这一条控制）。
        className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-1.5 [overflow-anchor:none]"
      >
        {!items.length && (
          <p className="px-1 py-2 text-[11.5px] leading-relaxed text-faint">
            {err ? `这一列取数失败：${err}` : feed.quality === 'loading' ? '正在取快讯…' : '暂无快讯'}
          </p>
        )}
        {items.map((t, i) => (
          <Item
            key={t.key}
            t={t}
            splitDate={i > 0 && !!t.date && t.date !== items[i - 1].date}
            expanded={expanded.has(t.key)}
            onToggle={() => onToggle(t.key)}
          />
        ))}
      </div>
    </section>
  )
}

export function NewsView({panel}: PanelProps) {
  const current = useStore(app,s=>s.panels[panel.id]??panel)
  const policy=current.params?.newsMode==='policy'
  return <div className="@container flex min-h-0 flex-1 flex-col">
    <div className="flex-none border-b border-inner px-2 py-1"><div className="seg" role="tablist" aria-label="资讯类型">
      <button role="tab" aria-selected={!policy} onClick={()=>void execute('panel.setParams',{panelId:panel.id,params:{...current.params,newsMode:'live'}})}>市场快讯</button>
      <button role="tab" aria-selected={policy} onClick={()=>void execute('panel.setParams',{panelId:panel.id,params:{...current.params,newsMode:'policy'}})}>政策归档</button>
    </div></div>
    {policy?<PolicyArchive panel={current}/>:<LiveNewsView/>}
  </div>
}
function LiveNewsView() {
  const global = useGlobal()
  const emotion = useEmotion()
  const quotes = useQuotes()
  const cls = useTelegraph('财联社电报')
  const sina = useTelegraph('新浪财经')
  const foreign = useTelegraph('外媒')
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set())

  const feeds: Record<Source, FeedState<TelegraphIn[]>> = {'财联社电报': cls, '新浪财经': sina, '外媒': foreign}
  const errors: Record<Source, string | null> = {
    财联社电报: colError(cls), 新浪财经: colError(sina), 外媒: colError(foreign),
  }
  const shown = shownSources(
    {'财联社电报': cls.data ?? [], '新浪财经': sina.data ?? [], '外媒': foreign.data ?? []},
    errors,
  )

  const gridCls = shown.length >= 3
    ? 'grid-cols-1 grid-rows-3 @min-[560px]:grid-cols-3 @min-[560px]:grid-rows-1'
    : shown.length === 2
      ? 'grid-cols-1 grid-rows-2 @min-[420px]:grid-cols-2 @min-[420px]:grid-rows-1'
      : 'grid-cols-1 grid-rows-1'

  const failed = [
    global.quality === 'error' ? `全球股指：${global.error ?? '取数失败'}` : null,
    quotes.quality === 'error' ? `四大指数：${quotes.error ?? '取数失败'}` : null,
  ].filter(Boolean) as string[]


  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <Marquee items={global.data ?? []} failed={global.quality === 'error'} />
      <StatsRow stats={emotion.data} cards={quotes.data ?? []} failed={emotion.quality === 'error'} />
      {failed.length > 0 && <PanelError>{failed.join('；')}</PanelError>}
      <div className={cn('grid min-h-0 flex-1 gap-1.5 px-2 pb-1.5', gridCls)}>
        {shown.map(s => (
          <Column
            key={s}
            source={s}
            feed={feeds[s]}
            expanded={expanded}
            onToggle={key => setExpanded(prev => toggleExpanded(prev, key))}
          />
        ))}
      </div>
      <PanelFoot left={`${shown.length} 列快讯 · 点标题展开`} />
    </div>
  )
}

function colError(feed: FeedState<unknown>): string | null {
  return feed.quality === 'error' ? (feed.error ?? '取数失败') : null
}
