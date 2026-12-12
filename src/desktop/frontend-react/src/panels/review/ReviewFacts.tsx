import {MeterBar} from '../../views/Bars'
import {fmtMoney, fmtNum} from '../../lib/format'
import type {ReviewContext} from '../../core/reviewContext'
import {reviewFacts} from './facts'

function Rows({rows}: {rows: {label: string; value: number | null}[]}) {
  const max = Math.max(1, ...rows.map(r => r.value ?? 0))
  return <div className="space-y-2">{rows.map(r => <div key={r.label} className="grid grid-cols-[64px_1fr_44px] items-center gap-2 text-[11px]">
    <span>{r.label}</span><MeterBar value={r.value} max={max} fillClass="bg-accent" className="h-1.5" title={r.value == null ? '该日数据未取得' : r.label + ' ' + r.value + '只'}/><span className="num text-right">{r.value ?? '—'}</span>
  </div>)}</div>
}

export function ReviewFacts({context, frozen}: {context: ReviewContext; frozen?: boolean}) {
  const f = reviewFacts(context)
  return <section className="mb-4 space-y-3 border-b border-inner pb-3" aria-label="复盘数据底稿" data-review-facts={context.date}>
    <div className="flex flex-wrap items-baseline justify-between gap-2 text-[12px]"><strong>{context.date} · 数据底稿</strong><span className="text-[11px] text-muted">{frozen ? '随报告保存的依据' : '先看数据，AI 解读随后生成'}</span></div>
    {context.evidenceDate && context.evidenceDate !== context.date && <p className="text-[11px] text-muted">行情依据日：{context.evidenceDate}</p>}
    <div className="grid grid-cols-1 gap-4 @[500px]:grid-cols-2">
      <section className="space-y-2"><h3 className="text-[12px] font-medium">短线情绪 · 四池</h3><Rows rows={f.counts}/><div className="text-[11px]">封板率 <span className="num">{f.sealRate == null ? '—' : fmtNum(f.sealRate, 2) + '%'}</span></div>{f.ladder.length > 0 && <Rows rows={f.ladder}/>}</section>
      <section className="space-y-2"><h3 className="text-[12px] font-medium">历史样本 · 涨跌分布</h3>{f.breadth.some(r => r.value !== null) ? <><Rows rows={f.breadth}/><Rows rows={f.bins}/></> : <p className="rounded bg-hover p-3 text-[11px] text-muted">该日历史市场快照未取得，涨跌分布保留缺口。</p>}<div className="text-[11px]">涨幅中位数 {f.median == null ? '—' : fmtNum(f.median, 2) + '%'} · 样本成交额 {fmtMoney(f.amount)}</div><p className="text-[10px] text-faint">有效样本 {f.covered ?? '—'} · 缺失 {f.missing ?? '—'}，不代表完整历史全市场</p></section>
    </div>
    {context.notes.map((note,i) => <p key={i} className="text-[11px] text-muted">{note}</p>)}
    <details className="text-[11px] text-muted"><summary className="cursor-pointer">来源与数据缺口</summary>
      {f.sources.map(source => <div className="mt-2" key={source.label}><strong>{source.label}</strong> · {source.asOf ?? '时点未知'} · {source.provider ?? '来源未返回'}{source.notes.map((note,i)=><p key={i}>{note}</p>)}</div>)}
    </details>
  </section>
}
