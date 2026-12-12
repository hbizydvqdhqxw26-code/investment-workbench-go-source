import {app, panelSymbol} from '../../core/appState'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {asOfText} from '../../lib/format'
import {useNotices} from './projection'

// 公告（三端盘点 ①-1）：跟随同组标的列出最近公告。数据走 App.StockNotice，与 stock_notices 共用后端公告读取，
// 面板不另取一份。行里只有源给的字段（日期/类型/标题），点不开就只给 title 提示，不造一个假链接。

export function NoticeView({panel}: PanelProps) {
  const sym = useStore(app, s => panelSymbol(panel, s))
  const feed = useNotices(sym?.code ?? null)
  const rows = feed.data ?? []
  const updated = asOfText(feed.asOf, feed.fetchedAt)
  const name = sym?.name ?? sym?.code ?? ''

  if (!sym) return <PanelEmpty>在行情里点一只股票，这里列出它的公告。</PanelEmpty>

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <FeedGate feed={feed} loading={`正在取 ${name} 的公告…`}>
        {() => (
          rows.length === 0 ? (
            <PanelEmpty>{`${name} 近期没有公告（源返回空）。`}</PanelEmpty>
          ) : (
            <ScrollArea>
              <ul className="px-2.5 py-1">
                {rows.map(r => (
                  <li
                    key={r.id ?? `${r.date}|${r.title}`}
                    className="flex items-start gap-2 border-b border-inner py-1.5 last:border-0"
                    title={r.title}
                  >
                    {/* 窄格按「日期 → 类型 → 标题」依次让位：标题永远单行截断，不掉成竖排单字 */}
                    <span className="num hidden flex-none pt-[1px] text-[11px] text-faint @[150px]:block">{r.date || '—'}</span>
                    {r.type && (
                      <span className="hidden flex-none rounded px-1 text-[10.5px] whitespace-nowrap text-muted ring-1 ring-line @[210px]:inline-block">{r.type}</span>
                    )}
                    <span className="min-w-0 flex-1 truncate text-[12px] leading-snug">{r.title}</span>
                  </li>
                ))}
              </ul>
            </ScrollArea>
          )
        )}
      </FeedGate>
      <PanelFoot left={`${rows.length} 条`} right={updated === '—' ? '未取到' : `更新 ${updated}`} />
      {/* 验收读数：标的 / 行数 / 包状态 */}
      <span className="sr-only" data-notice={sym.code} data-notice-rows={rows.length} data-notice-status={feed.quality} />
    </div>
  )
}
