import {useState} from 'react'
import {app, panelLink, panelSymbol} from '../../core/appState'
import {execute} from '../../core/commands'
import {usePanelContainerSize} from '../../core/panelBox'
import type {PanelProps} from '../../core/panels'
import {SNAPSHOT_BUILDING_TEXT} from '../../core/retry'
import {useStore} from '../../core/store'
import {FeedGate, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {InlineCitation} from '../../ui/HoverCard'
import {asOfText, asOfTextOrBlank, footProvenance, shortError} from '../../lib/format'
import {RANK_FIELDS, defaultRankField, useRank, type RankField, type RankRow} from './projection'
import {StockLhbBadge, StockPoolBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6, matchSectorPulse} from '../crossContext/model'
import {useStockCrossContext} from '../crossContext/useCrossContext'
import {AddToWatchMenu, type AddToWatchTarget} from './AddToWatchMenu'
import {RankingTable} from './RankingTable'

export function RankingView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const field = defaultRankField(params?.field)
  const asc = !!params?.asc
  const feed = useRank(field, asc)
  const data = feed.data
  const link = panelLink(panel)
  const current = useStore(app, s => (panelLink(panel) === 'none' ? null : panelSymbol(panel, s)?.code ?? null))
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)
  const {w: panelW} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : panelW || 640

  function apply(nextField: RankField, nextAsc: boolean) {
    if (nextField === field && nextAsc === asc) return
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, field: nextField, asc: nextAsc}})
  }

  function sortBy(key: RankField) {
    apply(key, key === field ? !asc : false)
  }

  function pick(r: RankRow) {
    if (link === 'none') return
    void execute('link.setSymbol', {link, panelId: panel.id, code: r.code, name: r.name})
  }

  const activeFieldLabel = RANK_FIELDS.find(f => f.key === field)?.label ?? '涨幅'
  const stamp = data ? asOfTextOrBlank(data.asOf, feed.fetchedAt) : ''
  const {stockMap, anchors} = useStockCrossContext(data?.asOf)

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      {data?.stale && feed.quality !== 'error' && (
        <PanelStatusBar tone="stale" asOf={asOfText(data.asOf, feed.fetchedAt)} title={data.sourceError ?? undefined}>
          {data.sourceError ? `本次未更新：${shortError(data.sourceError, 64)}` : '本轮全市场快照刷新未完成，当前展示上一轮行情'}
        </PanelStatusBar>
      )}

      <FeedGate feed={feed} loading={SNAPSHOT_BUILDING_TEXT}>
        {d => (
          <RankingTable
            rows={d.rows}
            viewportWidth={tableW}
            onScrollportWidthChange={setScrollW}
            order={{field, ascending: asc, onChange: sortBy}}
            selectedCode={current}
            onSelect={link === 'none' ? undefined : pick}
            onRowContextMenu={(row, event) => {
              event.preventDefault()
              event.stopPropagation()
              setMenu({
                code: row.code,
                name: row.name,
                x: event.clientX,
                y: event.clientY + 4,
              })
            }}
            decorateRow={row => {
              const cross = stockMap.get(bareCode6(row.code))
              const pulse = matchSectorPulse(row.industry, anchors, d.asOf)
              return {
                title: `点击：同组盘口/日K 切到「${row.name}」 · 右键：加自选`,
                beforeName: <StockWatchStar profile={cross} />,
                afterName: <>
                  <StockPoolBadge pool={cross?.pool} stockName={row.name} />
                  <StockLhbBadge lhb={cross?.lhb} stockName={row.name} compact />
                </>,
                industrySignal: pulse ? {time: pulse.hm, direction: pulse.dir === 'down' ? 'down' : 'up'} : undefined,
              }
            }}
          />
        )}
      </FeedGate>

      <PanelFoot
        left={
          data
            ? `${data.rows.length} 行 · ${activeFieldLabel}${asc ? '↑' : '↓'}${data.quoted != null ? ` · 报价 ${data.quoted}/${data.universe ?? '—'}` : ''}`
            : (feed.quality === 'error' ? '未取到' : '')
        }
        right={data ? (
          <InlineCitation
            tone={data.stale || !stamp ? 'warn' : 'muted'}
            label={footProvenance('全市场快照', stamp || null, '时点未知')}
            heading="行情排行数据依据"
            badge={data.stale ? '旧快照' : '实时/归档'}
            facts={[
              {label: '排序维度', value: `${activeFieldLabel}（${asc ? '从小到大' : '从大到小'}）`},
              {label: '样本覆盖', value: `已报价 ${data.quoted ?? '—'} / 全市场 ${data.universe ?? '—'} 只`},
              {label: '行情时点', value: asOfText(data.asOf, feed.fetchedAt)},
            ]}
          />
        ) : (feed.quality === 'error' ? '未取到' : '')}
      />

      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
      {/* 供验收脚本读：当前排序来源/方向与新鲜度 */}
      <span className="sr-only" data-ranking={field} data-asc={asc ? '1' : '0'} data-stale={data?.stale ? '1' : '0'} />
    </div>
  )
}
