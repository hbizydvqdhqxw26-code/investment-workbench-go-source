import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {usePanelContainerSize} from '../../core/panelBox'
import {thsBoardID} from '../../lib/contract'
import {StackedSeries} from '../../views/StackedSeries'
import {sessionX, type SeriesPoint as ChartPoint} from '../../views/series'
import {useAmbientMinute} from '../crossContext/useCrossContext'
import {boardFlowDate, moneyYi, type FlowKind, type SeriesPoint} from './model'
import {useBoardSeries} from './projection'

/** 价格分时和资金各有自己的纵轴，横轴统一用连续竞价分钟。 */
function chartPoints(points: readonly SeriesPoint[]): ChartPoint[] {
  const chart: ChartPoint[] = []
  for (const point of points) {
    const x = sessionX(point.time)
    if (x == null) continue
    const previous = chart[chart.length - 1]
    if (previous && x - previous.x > 5) chart.push({x: x - 1, y: null})
    chart.push({x, y: point.value})
  }
  return chart
}

const formatNet = (value: number) => (value > 0 ? '+' : '') + moneyYi(value)

export function BoardFlowSeriesView({kind, code, name}: {kind: FlowKind; code: string; name: string}) {
  const {h: boxH} = usePanelContainerSize()
  const chartH = Math.max(88, Math.min(260, Math.round((boxH > 0 ? boxH : 320) - 140)))
  const price = useAmbientMinute({code, name, type: 'sector'})
  const priceDate = boardFlowDate(price.data?.date)
  const feed = useBoardSeries(kind, code, priceDate)
  const date = feed.data?.actualDate ?? priceDate
  const ths = !!thsBoardID(code)
  const metric = ths ? '榜单净额' : '主力净额'
  const source = ths ? '同花顺资金榜' : '本机资金快照'
  const samples = feed.data?.points.length ?? 0

  return (
    <section aria-label={`${name}资金分时`} className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <div className="flex flex-none flex-wrap items-baseline justify-between gap-x-2 gap-y-1 px-3.5 pt-3">
        <span className="flex min-w-0 items-baseline gap-1.5">
          <b className="truncate text-[13px] font-semibold text-fg" title={name}>{name}</b>
          {name !== code && <span className="num flex-none text-[10px] text-muted">{code}</span>}
        </span>
        {date && <time dateTime={date} className="num text-[11px] text-muted">{date}</time>}
      </div>
      <FeedGate feed={feed} loading="正在读取该板块资金采集…">
        {data => {
          const latest = data.points.at(-1)
          if (!latest) return <PanelEmpty>{data.note}</PanelEmpty>
          if (data.points.length === 1) {
            return <PanelEmpty>仅 {latest.time} 一笔采集 · {metric} <b className="num">{formatNet(latest.value)}</b></PanelEmpty>
          }
          return (
            <figure className="mx-3.5 py-2.5" aria-label={`${name}${metric}分时，最近采集 ${latest.time}，${formatNet(latest.value)}`}>
              <StackedSeries
                chartH={chartH}
                rows={[{key: 'board-flow', label: metric, points: chartPoints(data.points), minHalf: 1e8, format: formatNet}]}
              />
            </figure>
          )
        }}
      </FeedGate>
      <PanelFoot
        left={samples ? `${source} · ${samples} 个采集点` : source}
        right={feed.data?.collectedAt ? `采集至 ${feed.data.collectedAt.slice(11)}` : undefined}
      />
    </section>
  )
}
