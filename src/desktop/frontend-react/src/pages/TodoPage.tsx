import type {NavItem} from '../shell/navItems'

// 待开发占位页（规范 v3 §6）：图标、名称、一句「以后做什么」、角标。不放假数据。

export function TodoPage({item}: {item: NavItem}) {
  const Icon = item.icon
  return (
    <div className="grid h-full place-items-center p-10 text-center">
      <div>
        <span className="mx-auto mb-3.5 grid size-11 place-items-center rounded-panel bg-panel text-muted shadow-[0_0_0_1px_var(--line-soft)]"><Icon size={20} /></span>
        <h1 className="text-[17px] font-semibold">{item.label}</h1>
        <p className="mx-auto mt-1.5 max-w-[420px] text-[13px] leading-relaxed text-muted">{item.todo}</p>
        <span className="mt-3.5 inline-block rounded-full border border-line-soft bg-panel px-2.5 text-[11.5px] leading-5 text-muted">待开发 · 不在本次 MVP</span>
      </div>
    </div>
  )
}
