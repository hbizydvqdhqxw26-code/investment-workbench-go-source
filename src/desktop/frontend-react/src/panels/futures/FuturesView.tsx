import {useMemo, useState} from 'react'
import {ArrowUpRight} from 'lucide-react'
import {app, panelLink} from '../../core/appState'
import {execute} from '../../core/commands'
import {useFuturesCoverage} from '../../core/archiveHistory'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {cn} from '../../lib/cn'
import {dirClass, fmtMoney, fmtPct, fmtPrice, footProvenance} from '../../lib/format'
import {InlineCitation} from '../../ui/HoverCard'
import {ScrollArea} from '../../ui/ScrollArea'
import {SelectMenu} from '../../ui/SelectMenu'
import {
  cleanSectorName,
  datesCompatible,
  futuresCrossSpec,
} from '../crossContext/model'
import {useAmbientIndustryBoards, useAmbientMinute} from '../crossContext/useCrossContext'
import {FUTURES_PRODUCTS, selectedFuturesCode, useFuturesDaily} from './projection'
import {FuturesDailyChart, type FuturesDailyReading} from './FuturesDailyChart'

export function FuturesView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const code = selectedFuturesCode(params)
  const feed = useFuturesDaily(code)
  const coverage = useFuturesCoverage()
  const [selectionError, setSelectionError] = useState('')
  const list = useMemo(() => {
    const next = [...FUTURES_PRODUCTS]
    for (const item of coverage.data?.contracts ?? []) {
      if (!next.some(product => product.code === item.contract)) {
        next.push({
          code: item.contract,
          name: FUTURES_PRODUCTS.find(product => product.code === item.variety + '0')?.name ?? item.variety,
          group: '确切合约',
        })
      }
    }
    if (!next.some(item => item.code === code)) next.push({code, name: code, group: '确切合约'})
    return next
  }, [coverage.data?.contracts, code])

  const selected = list.find(item => item.code === code)
  const bars = feed.data?.bars ?? []
  const last = bars.at(-1) ?? null
  const stale = feed.quality === 'error' && !!feed.data

  async function select(next: string) {
    if (next === code) return
    setSelectionError('')
    const p = app.get().panels[panel.id] ?? panel
    const result = await execute('panel.setParams', {panelId: panel.id, params: {...p.params, symbol: next}})
    if (!result.ok) setSelectionError(result.error)
  }

  const continuous = code.endsWith('0')
  const provider = feed.data?.provider ?? null
  const link = panelLink(panel)

  const crossSpec = useMemo(() => futuresCrossSpec(code), [code])
  const spotFeed = useAmbientMinute(
    crossSpec?.spotIndex ? {code: crossSpec.spotIndex.code, name: crossSpec.spotIndex.name, type: 'stock'} : null,
  )
  const industryBoardsFeed = useAmbientIndustryBoards(!!crossSpec?.mappedSector)

  function renderContext({bar: activeBar, changePct: chgPct, digits: dp}: FuturesDailyReading) {
    const spot = spotFeed.data
    const spotClose = spot && datesCompatible(activeBar.date, spot.date)
      ? [...spot.points].reverse().find(point => point.price != null)?.price ?? null
      : null
    const spotPre = spot?.preClose
    const spotPct = spotClose != null && spotPre != null && spotPre > 0 ? (spotClose / spotPre - 1) * 100 : null
    const spotCompare = spotClose != null && crossSpec?.spotIndex
      ? {
          name: crossSpec.spotIndex.name,
          spotClose,
          spotPct,
          basis: activeBar.close - spotClose,
          spreadPct: chgPct != null && spotPct != null ? chgPct - spotPct : null,
        }
      : null

    const industryBoards = industryBoardsFeed.data
    const mappedSector = crossSpec?.mappedSector
    const mappedSectorBoard = mappedSector && industryBoards && datesCompatible(activeBar.date, industryBoards.asOf)
      ? industryBoards.rows.find(row => cleanSectorName(row.name) === cleanSectorName(mappedSector.name))
      : null

    return (
      <>
        {spotCompare && (
          <InlineCitation
            size="xs"
            tone={spotCompare.basis >= 0 ? 'accent' : 'subtle'}
            width={248}
            label={`现货 ${spotCompare.spotPct != null ? fmtPct(spotCompare.spotPct) : '—'} · ${spotCompare.basis >= 0 ? '升水' : '贴水'} ${spotCompare.basis >= 0 ? '+' : ''}${spotCompare.basis.toFixed(1)}`}
            heading={`${selected?.name ?? code} · 期现同日对照`}
            badge={spotCompare.basis >= 0 ? '期指升水' : '期指贴水'}
            facts={[
              {label: `${spotCompare.name}现货`, value: `${fmtPrice(spotCompare.spotClose, 2)}${spotCompare.spotPct != null ? `（${fmtPct(spotCompare.spotPct)}）` : ''}`},
              {label: `${code} 收盘`, value: `${fmtPrice(activeBar?.close ?? null, dp)}${chgPct != null ? `（${fmtPct(chgPct)}）` : ''}`},
              {
                label: '期现基差',
                value: `${spotCompare.basis >= 0 ? '+' : ''}${spotCompare.basis.toFixed(2)} 点（期货 - 现货）`,
              },
              ...(spotCompare.spreadPct != null
                ? [{label: '期现强弱差', value: `${spotCompare.spreadPct >= 0 ? '+' : ''}${spotCompare.spreadPct.toFixed(2)}%`}]
                : []),
            ]}
          />
        )}

        {mappedSectorBoard && (
          <button
            type="button"
            onClick={() => {
              if (link === 'none') return
              void execute('link.setSector', {link, panelId: panel.id, bk: mappedSectorBoard.code, name: mappedSectorBoard.name})
            }}
            title={[
              mappedSector?.relation ?? 'A股产业链映射',
              `板块主力净额 ${fmtMoney(mappedSectorBoard.mainNet)}`,
              mappedSectorBoard.leader ? `领涨 ${mappedSectorBoard.leader} ${fmtPct(mappedSectorBoard.leaderPct)}` : '',
              link !== 'none' ? `点击切换同组成分股至「${mappedSectorBoard.name}」` : '',
            ].filter(Boolean).join(' · ')}
            className={cn(
              'inline-flex h-[18px] items-center gap-1 rounded-[4px] bg-seg px-1.5 text-[10.5px] leading-none font-medium text-fg transition-colors',
              link !== 'none' ? 'cursor-pointer hover:bg-hover' : 'cursor-default',
            )}
          >
            <span className="text-muted">映射·{mappedSectorBoard.name}</span>
            <span className={cn('num font-semibold', dirClass(mappedSectorBoard.changePct))}>
              {fmtPct(mappedSectorBoard.changePct)}
            </span>
            {link !== 'none' && <ArrowUpRight size={10} className="text-faint" />}
          </button>
        )}
      </>
    )
  }

  return (
    <div className="@container flex h-full min-h-0 min-w-0 flex-col">
      <div className="flex min-h-0 flex-1">
        <nav
          aria-label="期货列表"
          className="hidden w-[142px] shrink-0 border-r border-row-line bg-panel @min-[460px]:flex @min-[460px]:flex-col"
        >
          <ScrollArea className="py-1.5 text-[12px]">
            {['股指', '商品', '确切合约'].filter(group => list.some(item => item.group === group)).map(group => (
              <section key={group} className="mb-1 last:mb-0">
                <h3 className="px-3 pb-1 pt-2 text-[10.5px] font-medium tracking-wide text-faint">{group}</h3>
                {list.filter(item => item.group === group).map(item => {
                  const active = item.code === code
                  return (
                    <button
                      key={item.code}
                      type="button"
                      aria-pressed={active}
                      onClick={() => void select(item.code)}
                      className={cn(
                        'mx-1.5 flex w-[calc(100%-12px)] items-baseline justify-between gap-x-2 rounded-[6px] px-2 py-1.5 text-left transition-colors',
                        active
                          ? 'bg-row-on font-semibold text-fg ring-1 ring-inset ring-sel-line'
                          : 'text-fg hover:bg-hover',
                      )}
                    >
                      <span className="truncate">{item.name}</span>
                      <span className={cn('num flex-none text-[10.5px]', active ? 'text-muted' : 'text-faint')}>
                        {item.code}
                      </span>
                    </button>
                  )
                })}
              </section>
            ))}
          </ScrollArea>
        </nav>

        <FuturesDailyChart
          key={code}
          code={code}
          name={selected?.name}
          bars={bars}
          stale={stale}
          fill
          slots={{
            contractPicker: (
              <div className="hidden @max-[459px]:inline-flex">
                <SelectMenu
                  ariaLabel="切换期货合约"
                  value={code}
                  menuMinWidth={196}
                  options={list.map(it => ({
                    value: it.code,
                    label: it.name,
                    badge: it.code,
                    hint: it.group,
                  }))}
                  onChange={next => void select(next)}
                />
              </div>
            ),
            readingContext: renderContext,
            details: continuous && (
              <InlineCitation
                tone="muted"
                label="主力连续"
                heading="主力连续口径说明"
                badge={code}
                facts={[
                  {label: '复权处理', value: '未复权（原值日线）'},
                  {label: '跳空提示', value: '主力合约换月处可能存在跳空缺口'},
                ]}
              >
                如需核对单一交割月无跳空走势，可在左侧「确切合约」分组切换归档合约。
              </InlineCitation>
            ),
            plot: plot => (
              <>
                {selectionError && <PanelStatusBar tone="error">{selectionError}</PanelStatusBar>}
                <FeedGate feed={feed} loading={`正在读取 ${selected?.name ?? code}（${code}）日 K…`}>
                  {series => series.bars.length ? plot : (
                    <PanelEmpty>源已响应，{selected?.name ?? code}（{code}）当前暂无日 K 记录。</PanelEmpty>
                  )}
                </FeedGate>
              </>
            ),
          }}
        />
      </div>

      <PanelFoot
        left={
          feed.data
            ? `${selected?.name ?? code} · ${bars.length} 根日 K`
            : feed.quality === 'error'
              ? '未取到'
              : ''
        }
        right={
          feed.data ? (
            <InlineCitation
              tone={stale || !last?.date ? 'warn' : 'muted'}
              label={footProvenance(provider, last?.date ?? null, '日期未知')}
              heading="期货日 K 数据依据"
              badge={stale ? '旧图缓存' : continuous ? '主力连续' : '确切合约'}
              facts={[
                {label: '品种合约', value: `${selected?.name ?? code}（${code}）`},
                {label: '数据来源', value: provider || '来源未记录'},
                {label: '最新交易日', value: last?.date ?? '日期未知'},
                {label: '样本区间', value: bars.length ? `${bars[0].date} … ${bars[bars.length - 1].date}（${bars.length} 根）` : '0 根'},
              ]}
            />
          ) : feed.quality === 'error' ? (
            '未取到'
          ) : (
            ''
          )
        }
      />
    </div>
  )
}
