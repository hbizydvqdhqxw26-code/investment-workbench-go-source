import {useState, type ReactNode} from 'react'
import {DATA_COVERAGE, useDataCoverage, type CoverageState} from '../core/archiveHistory'
import {refreshFeed} from '../core/feed'

const STATUS_LABELS: Record<string, string> = {
  ok: '已读取',
  empty: '无归档记录',
  partial: '部分记录不可用',
  unavailable: '不可读取',
  unconfigured: '未配置',
  unreadable: '不可读取',
  manifest_registered: '清单已登记',
}

const POOLS = [
  ['zt', '涨停'],
  ['zb', '炸板'],
  ['dt', '跌停'],
  ['yzt', '昨涨停'],
] as const

const PERIODS = [['1d', '日线'], ['5m', '5 分钟']] as const

function statusLabel(status: string) {
  return STATUS_LABELS[status] ?? status
}

function dateRange(start: string | null | undefined, end: string | null | undefined) {
  if (!start || !end) return '日期范围未知'
  return start === end ? start : start + ' 至 ' + end
}

function CoverageRow({title, summary, children}: {title: string; summary: ReactNode; children?: ReactNode}) {
  return <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-0.5 border-t border-line-soft py-2 first:border-t-0">
    <dt className="font-medium">{title}</dt>
    <dd className="text-muted">{summary}</dd>
    {children && <dd className="mt-0.5 basis-full text-muted">{children}</dd>}
  </div>
}

function CoverageDetails({label, children}: {label: string; children: ReactNode}) {
  return <details>
    <summary className="cursor-pointer py-1 text-fg">{label}</summary>
    <ul className="space-y-1 border-t border-line-soft pt-1.5">{children}</ul>
  </details>
}

function CoverageRows({data}: {data: CoverageState}) {
  const pools = data.pool_snapshot
  const anomalies = data.anomaly_process
  const flow = data.fund_flow_history
  const futures = data.futures_history
  const policy = data.policy_news_archive

  return <dl className="text-[12px] leading-relaxed">
    <CoverageRow title="四池归档" summary={pools.dates == null ? statusLabel(pools.status) :
      <>{pools.dates.length} 个登记日 · {statusLabel(pools.status)}</>}>
      {pools.dates && pools.dates.length > 0 && <CoverageDetails label="逐日查看池文件和采集时间">
        {pools.dates.map(day => <li className="border-b border-line-soft pb-1.5 last:border-b-0" key={day.date}>
          <div className="flex flex-wrap gap-x-3">
            <time className="num font-medium text-fg">{day.date}</time>
            <span>{POOLS.map(([key, name]) => {
              const pool = day.pools[key]
              return name + ' ' + (pool?.rows ?? statusLabel(pool?.status ?? 'unavailable'))
            }).join(' · ')}</span>
            {day.observed_securities != null && <span>观察证券 {day.observed_securities} 只</span>}
          </div>
          <div className="text-muted">采集于 {day.fetched_at ?? '未知'}</div>
          {day.errors && <div className="break-words text-warn">{Object.values(day.errors).join(' · ')}</div>}
        </li>)}
      </CoverageDetails>}
    </CoverageRow>
    <CoverageRow title="封板及开板异动" summary={anomalies.records == null ? statusLabel(anomalies.status) :
      <>{anomalies.records} 条记录 · {anomalies.dates?.length ?? '未知'} 个观察日</>}>
      {anomalies.dates && anomalies.dates.length > 0 && <CoverageDetails label="逐日查看异动记录">
        {anomalies.dates.map(day => <li key={day.date}>{day.date} · {day.records} 条记录 · {day.securities} 只证券</li>)}
        {anomalies.invalid_records != null && anomalies.invalid_records > 0 && <li>无法识别的记录 {anomalies.invalid_records} 条</li>}
      </CoverageDetails>}
    </CoverageRow>
    {PERIODS.map(([period, label]) => {
      const bars = data.historical_bars[period]
      const span = bars.effective_observed_date_span ?? bars.manifest?.date_span
      const observed = bars.effective_observed_trading_day_count ?? bars.manifest?.observed_trading_day_count
      return <CoverageRow key={period} title={label + '原料清单'} summary={
        <>{statusLabel(bars.status)}{observed != null ? ' · ' + observed + ' 个观测日' : ''}</>}>
        {span && <p>{dateRange(span.start_date, span.end_date)} · {bars.source} · 单券以历史 K 线查询为准</p>}
        {bars.response_quality && <p>请求缺响应 {bars.response_quality.missing_response_entries} 项 · 响应为空 {bars.response_quality.empty_response_entries} 项</p>}
        {bars.reason && <p className="break-words">{bars.reason}</p>}
      </CoverageRow>
    })}
    <CoverageRow title="板块资金日归档" summary={statusLabel(flow.status)}>
      {flow.kinds.map(kind => <p key={kind.kind}>{kind.kind === 'industry' ? '行业' : kind.kind === 'concept' ? '概念' : kind.kind}
        {' · '}{dateRange(kind.start_date, kind.end_date)} · {kind.observed_trading_day_count} 个观察日 · {kind.fund_flow_rows} 条（完整 {kind.complete_rows} 条）
      </p>)}
    </CoverageRow>
    <CoverageRow title="股指期货日归档" summary={futures.status === 'ok' ? futures.contracts.length + ' 个确切合约' : statusLabel(futures.status)}>
      {futures.contracts.length > 0 && <CoverageDetails label="查看合约与归档首尾">
        {futures.contracts.map(item => <li key={item.contract}>{item.contract} · {dateRange(item.start_date, item.end_date)} · {item.futures_rows} 条</li>)}
      </CoverageDetails>}
    </CoverageRow>
    <CoverageRow title="政策新闻归档" summary={policy.policy_news_rows == null ? statusLabel(policy.status) : policy.policy_news_rows + ' 条'}>
      {policy.start_date && <p>发布日期 {dateRange(policy.start_date, policy.end_date)}</p>}
      {policy.sources.length > 0 && <CoverageDetails label="查看归档来源">
        {policy.sources.map(source => <li key={source.name}>{source.name} · {source.policy_news_rows} 条</li>)}
      </CoverageDetails>}
    </CoverageRow>
    <CoverageRow title="冻结市场快照" summary="单独登记">
      <p>在历史研究中按已登记日期和时刻选择。</p>
    </CoverageRow>
  </dl>
}

export function DataCoverage() {
  const [open, setOpen] = useState(false)
  const feed = useDataCoverage(open)
  const packet = feed.data
  return <details className="border-t border-line-soft px-[18px] py-[11px]" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer text-[12.5px] font-medium">本机数据覆盖</summary>
    {open && <div className="pt-2.5">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <p className="text-[12px] text-muted">日期为本机归档观测范围，区间内仍可能缺日或缺券。</p>
        <button type="button" className="btn" disabled={feed.refreshing || (!packet && !feed.error)}
          onClick={() => refreshFeed(DATA_COVERAGE)}>{feed.refreshing ? '读取中…' : '刷新覆盖'}</button>
      </div>
      {!packet && !feed.error && <p role="status" className="py-2 text-[12px] text-muted">正在读取本机归档覆盖…</p>}
      {feed.error && <p role="alert" className="break-words py-2 text-[12px] text-warn">{feed.error}{packet ? '。当前显示上次读取结果。' : ''}</p>}
      {packet?.status === 'partial' && <p role="status" className="py-2 text-[12px] text-warn">部分归档未能验证。</p>}
      {packet?.data && <CoverageRows data={packet.data.current_state}/>}
      {packet && packet.data && packet.data.gaps.length > 0 && <details className="pt-2 text-[12px] text-warn">
        <summary className="cursor-pointer">查看覆盖缺口</summary>
        <ul className="ml-4 list-disc">{packet.data.gaps.map(gap => <li key={gap} className="break-words">{gap}</li>)}</ul>
      </details>}
    </div>}
  </details>
}
