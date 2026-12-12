import {useState, type FormEvent} from 'react'
import type {ToolDescription} from '../core/commands'

// 由命令的 JSON Schema（同一份 zod 定义生成）画参数表单；校验仍在 execute() 里由 zod 做。

type Json = Record<string, any>
type Kind =
  | {kind: 'enum'; options: unknown[]}
  | {kind: 'bool'}
  | {kind: 'number'}
  | {kind: 'string'}
  | {kind: 'json'}

function kindOf(s: Json): {k: Kind; nullable: boolean} {
  let nullable = false
  if (Array.isArray(s.anyOf)) {
    const rest = s.anyOf.filter((x: Json) => x.type !== 'null')
    nullable = rest.length < s.anyOf.length
    if (rest.length && rest.every((x: Json) => 'const' in x)) return {k: {kind: 'enum', options: rest.map((x: Json) => x.const)}, nullable}
    if (rest.length === 1) return {k: kindOf(rest[0]).k, nullable}
    return {k: {kind: 'json'}, nullable}
  }
  if (Array.isArray(s.enum)) return {k: {kind: 'enum', options: s.enum}, nullable}
  if (s.type === 'boolean') return {k: {kind: 'bool'}, nullable}
  if (s.type === 'number' || s.type === 'integer') return {k: {kind: 'number'}, nullable}
  if (s.type === 'string') return {k: {kind: 'string'}, nullable}
  return {k: {kind: 'json'}, nullable}
}

export function hasParams(schema: Json): boolean {
  return !!schema.properties && Object.keys(schema.properties).length > 0
}

export function ParamForm({cmd, onRun, onBack}: {cmd: ToolDescription; onRun: (p: Record<string, unknown>) => void; onBack: () => void}) {
  const props: Record<string, Json> = (cmd.parameters as Json).properties ?? {}
  const required = new Set<string>((cmd.parameters as Json).required ?? [])
  const [vals, setVals] = useState<Record<string, string>>({})
  const [err, setErr] = useState<string | null>(null)

  function submit(e: FormEvent) {
    e.preventDefault()
    const out: Record<string, unknown> = {}
    try {
      for (const [key, s] of Object.entries(props)) {
        const raw = vals[key] ?? ''
        const {k, nullable} = kindOf(s)
        if (raw === '') {
          if (nullable) out[key] = null
          continue
        }
        if (k.kind === 'enum') out[key] = k.options[Number(raw)]
        else if (k.kind === 'bool') out[key] = raw === 'true'
        else if (k.kind === 'number') out[key] = Number(raw)
        else if (k.kind === 'json') out[key] = JSON.parse(raw)
        else out[key] = raw
      }
    } catch {
      setErr('JSON 参数格式不对')
      return
    }
    setErr(null)
    onRun(out)
  }

  return (
    <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col gap-2.5 overflow-auto px-3.5 py-3">
      <div>
        <div className="num text-[13px] font-medium">{cmd.id}</div>
        <div className="text-[11.5px] text-faint">{cmd.description}</div>
      </div>
      {Object.entries(props).map(([key, s], i) => {
        const {k, nullable} = kindOf(s)
        const label = <span className="text-[12px] text-muted">{key}{required.has(key) ? ' *' : ''}{s.description ? ` · ${s.description}` : ''}{nullable ? ' · 留空为 null' : ''}</span>
        const set = (v: string) => setVals(x => ({...x, [key]: v}))
        const v = vals[key] ?? ''
        return (
          <label key={key} className="flex flex-col gap-1">
            {label}
            {k.kind === 'enum' || k.kind === 'bool' ? (
              <select value={v} onChange={e => set(e.target.value)} className="field" autoFocus={i === 0}>
                <option value="">（不填）</option>
                {k.kind === 'enum'
                  ? k.options.map((o, j) => <option key={j} value={String(j)}>{String(o)}</option>)
                  : ['true', 'false'].map(o => <option key={o} value={o}>{o}</option>)}
              </select>
            ) : k.kind === 'json' ? (
              <textarea value={v} onChange={e => set(e.target.value)} rows={3} className="field h-auto py-1.5 font-mono text-[11.5px]" autoFocus={i === 0} />
            ) : (
              <input value={v} onChange={e => set(e.target.value)} type={k.kind === 'number' ? 'number' : 'text'} className="field" autoFocus={i === 0} />
            )}
          </label>
        )
      })}
      {err && <p className="text-[12px] text-fg">{err}</p>}
      <div className="flex justify-end gap-2 pt-1">
        <button type="button" className="btn" onClick={onBack}>返回</button>
        <button type="submit" className="btn btn-pri">执行</button>
      </div>
    </form>
  )
}
