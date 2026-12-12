import {Bell} from 'lucide-react'

// 监控（规范 v3 §4）：条件由用户设、程序按行情判定触发，AI 只解释。MVP 未实现，不放假条件。

export function MonitorPane() {
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-3.5 py-3.5">
      <div className="flex flex-col items-center gap-2 rounded-ctl border border-dashed border-field-line px-4 py-8 text-center">
        <Bell size={18} className="text-muted" />
        <p className="font-medium">还没有监控条件</p>
        <p className="text-[12.5px] leading-relaxed text-muted">以后在这里设置「某股开板」「某板块跌破阈值」等条件，列出当前状态与最近触发时间。</p>
        <span className="mt-1 rounded-full border border-line-soft px-2.5 text-[11.5px] leading-5 text-muted">待开发 · 不在本次 MVP</span>
      </div>
      <p className="px-0.5 text-[11px] leading-relaxed text-faint">条件由程序按行情判定，触发后才交给 AI 解释；AI 不轮询行情，也不会因此下单。</p>
    </div>
  )
}
