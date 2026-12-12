import {useEffect, useState} from 'react'
import {useChartThemeVersion, useEChartsHost} from '../views/EChartsHost'
import {chartPalette} from '../lib/chartTheme'
import {distributionDataset, formatCell, metricScale, type ComparisonRow, type Evidence, type ResultBlock, type ResultDocument} from './resultModel'

function EvidenceDetails({items, scope}: {items: Evidence[]; scope?: string}) {
  return <details className="mt-2 text-[11px] text-muted">
    <summary className="cursor-pointer">查看依据</summary>
    {scope && <p className="mt-2">{scope}</p>}
    {items.map((item, i) => <div key={i} className="mt-2 break-all">
      <p>{item.label}</p><p>来源：{item.source}</p><p>版本：{item.revision}</p><p>位置：{item.pointer}</p>
    </div>)}
  </details>
}
function ComparisonTable({rows, before, after}: {rows: ComparisonRow[]; before: string; after: string}) {
  return <div className="overflow-auto"><table className="w-full text-left text-[12px]">
    <thead className="text-muted"><tr><th className="p-2">区间</th><th className="p-2">{before}</th><th className="p-2">{after}</th><th className="p-2">变化</th></tr></thead>
    <tbody>{rows.map(row => <tr key={row.label} className="border-t border-line">
      <th className="p-2 font-normal">{row.label}<EvidenceDetails items={row.evidence} scope={row.scope}/></th>
      <td className="p-2 num">{formatCell(row.before, row.unit)}</td><td className="p-2 num">{formatCell(row.after, row.unit)}</td>
      <td className="p-2 num">{formatCell(row.change, row.changeUnit)}</td>
    </tr>)}</tbody></table></div>
}
function Distribution({rows, before, after}: {rows: ComparisonRow[]; before: string; after: string}) {
  const [table, setTable] = useState(false)
  const themeVersion = useChartThemeVersion()
  const {ref: host, chart} = useEChartsHost({renderer: 'canvas'})
  useEffect(() => {
    if (table || !chart) return
    const p = chartPalette()
    chart.setOption({
      animation: false, color: [p.prev, p.accent],
      dataset: {dimensions: ['区间', '前值', '后值'], source: distributionDataset(rows)},
      legend: {bottom: 0, textStyle: {color: p.text, fontSize: 10}},
      tooltip: {trigger: 'axis', renderMode: 'richText'},
      grid: {left: 12, right: 12, top: 28, bottom: 78, containLabel: true},
      xAxis: {type: 'category', axisLabel: {color: p.text, rotate: 35, fontSize: 10, interval: 0}},
      yAxis: {type: 'value', name: '只', axisLabel: {color: p.text}, splitLine: {lineStyle: {color: p.grid}}},
      series: [{name: before, type: 'bar', encode: {x: '区间', y: '前值'}},
        {name: after, type: 'bar', encode: {x: '区间', y: '后值'}}],
    }, true)
  }, [chart, rows, before, after, table, themeVersion])
  return <>
    <div className="flex items-center justify-between gap-2"><p className="text-[11px] text-muted">{rows[0]?.scope}</p>
      <button className="btn" aria-pressed={table} onClick={() => setTable(!table)}>{table ? '查看图表' : '查看数据表'}</button></div>
    {table ? <ComparisonTable rows={rows} before={before} after={after}/> :
      <div ref={host} role="img" aria-label="两日涨跌幅分布，详细数值可切换数据表" className="h-[330px] w-full"/>}
  </>
}
function MetricComparison({row, before, after}: {row: ComparisonRow; before: string; after: string}) {
  const scale = metricScale(row)
  const start = 2, width = 316, x = (value: number) => start + width * scale.position(value)
  const zero = x(0)
  const palette = chartPalette()
  const label = (value: number | null) => value === null ? '未知' : formatCell(value, row.unit)
  const ticks = [scale.min, ...(scale.min < 0 && scale.max > 0 ? [0] : []), scale.max]
  return <article className="rounded-panel border border-line p-4" data-metric={row.label}>
    <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
      <h3 className="font-medium">{row.label}</h3>
      <span className="num text-[12px] text-muted">变化 {row.change !== null && row.change > 0 ? '+' : ''}{formatCell(row.change, row.changeUnit)}</span>
    </div>
    <svg viewBox="0 0 320 130" className="mt-3 w-full" role="img"
      aria-label={row.label + '：' + before + ' ' + label(row.before) + '；' + after + ' ' + label(row.after)}
      data-domain-min={scale.min} data-domain-max={scale.max}>
      <line x1={zero} x2={zero} y1={21} y2={100} stroke={palette.line} strokeWidth={1}/>
      {[{value: row.before, date: before, color: palette.prev}, {value: row.after, date: after, color: palette.accent}].map((item, index) => {
        const y = index * 49
        return <g key={index}>
          <text x={start} y={y + 13} fill={item.color} fontSize={12}>{item.date.slice(0, 10)}</text>
          <text x={318} y={y + 13} fill={palette.fg} fontSize={14} textAnchor="end">{label(item.value)}</text>
          <line x1={start} x2={318} y1={y + 31} y2={y + 31} stroke={palette.grid} strokeWidth={12}/>
          {item.value !== null && Number.isFinite(item.value) && (item.value === 0
            ? <line x1={zero} x2={zero} y1={y + 25} y2={y + 37} stroke={item.color} strokeWidth={2}/>
            : <rect x={Math.min(zero, x(item.value))} y={y + 25}
                width={Math.abs(x(item.value) - zero)} height={12} fill={item.color}/>)}
        </g>
      })}
      {ticks.map((value, i) => <text key={value} x={x(value)} y={120} fill={palette.text} fontSize={10}
        textAnchor={i === 0 ? 'start' : i === ticks.length - 1 ? 'end' : 'middle'}>{formatCell(value, row.unit)}</text>)}
    </svg>
    <p className="text-[11px] text-muted">{row.scope}</p><EvidenceDetails items={row.evidence}/>
  </article>
}
function Block({block, before, after}: {block: ResultBlock; before: string; after: string}) {
  if (block.kind === 'metrics') return <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
    {block.rows.map(row => <MetricComparison key={row.label} row={row} before={before} after={after}/>)}
  </div>
  if (block.kind === 'distribution') return <Distribution rows={block.rows} before={before} after={after}/>
  return <div className="overflow-auto"><table className="w-full text-left text-[12px]">
    <thead className="text-muted"><tr>{block.columns.map(c => <th key={c.key} className="p-2 whitespace-nowrap">{c.label}</th>)}<th>依据</th></tr></thead>
    <tbody>{block.rows.map(row => <tr key={row.id} className="border-t border-line align-top">
      {block.columns.map(c => <td key={c.key} className="p-2 num whitespace-nowrap">{formatCell(row.cells[c.key] ?? null, c.unit)}</td>)}
      <td className="p-2 min-w-40"><EvidenceDetails items={row.evidence}/></td>
    </tr>)}</tbody>
  </table>{!block.rows.length && <p className="p-4 text-muted">本次查询没有匹配成员。</p>}</div>
}

export function ResultView({document: doc}: {document: ResultDocument}) {
  return <section className="min-w-0 space-y-4" aria-label={doc.title} data-result-status={doc.status}>
    <header className="rounded-panel border border-line bg-panel p-4">
      <h2 className="text-[18px] font-semibold">{doc.title}</h2>
      {doc.beforeLabel && <p className="mt-1">{doc.beforeLabel} → {doc.afterLabel}</p>}
      <p className="mt-1 text-[11px] text-muted">来源：{doc.provider ?? '未记录'} · 数据时点：{doc.asOf ?? '未知'} · 状态：{{ok: '已读取', empty: '真实空', partial: '部分缺失', stale: '旧数据', unavailable: '不可用'}[doc.status]}</p>
      {doc.notes.map(note => <p key={note} className="mt-2 text-[12px] text-muted">{note}</p>)}
    </header>
    {doc.blocks.map((block, i) => <section key={i} className="rounded-panel border border-line bg-panel p-4">
      <h2 className="mb-3 text-[14px] font-semibold">{block.title}</h2>
      <Block block={block} before={doc.beforeLabel} after={doc.afterLabel}/>
    </section>)}
  </section>
}
