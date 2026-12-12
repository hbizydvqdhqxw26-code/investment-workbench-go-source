import type {ReactNode} from 'react'

// 设置与 AI 接入页共用的卡片与表单行。

export function SetCard({id, title, desc, children}: {id?: string; title: string; desc?: string; children?: ReactNode}) {
  return (
    <section id={id} className="scroll-mt-7 rounded-panel border border-line bg-panel shadow-panel">
      <header className="px-[18px] pt-3.5 pb-2.5">
        <h2 className="text-[14px] font-semibold">{title}</h2>
        {desc && <p className="mt-0.5 text-[12.5px] leading-relaxed text-muted">{desc}</p>}
      </header>
      {children}
    </section>
  )
}

export function SetRow({k, sub, children}: {k: string; sub?: string; children: ReactNode}) {
  return (
    <div className="grid grid-cols-[160px_minmax(0,1fr)] items-center gap-4 border-t border-line-soft px-[18px] py-[11px]">
      <span className="text-[12.5px]">{k}{sub && <small className="mt-px block text-[11.5px] text-faint">{sub}</small>}</span>
      <span className="flex min-w-0 items-center gap-2">{children}</span>
    </div>
  )
}

export function Seg<T extends string | number>({value, options, onChange, label}: {value: T; options: {v: T; label: string}[]; onChange: (v: T) => void; label: string}) {
  return (
    <span className="seg" role="radiogroup" aria-label={label}>
      {options.map(o => (
        <button key={String(o.v)} type="button" role="radio" aria-checked={o.v === value} aria-pressed={o.v === value} onClick={() => onChange(o.v)}>{o.label}</button>
      ))}
    </span>
  )
}
