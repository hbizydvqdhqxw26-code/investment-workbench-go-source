import type {TimelineEventWire} from './workflowWire'

// 实况轴 → AI 侧栏 / 复盘画布的拖拽上下文芯片（纯函数，可单测）。
// 芯片 = 时间点或时段 + 冻结快照 + 原文 + 标的列表；序列化成自定义 MIME，落区只认这个 MIME。

export const CONTEXT_CHIP_MIME = 'application/x-guanlan-context'

export interface ContextChipItem {
  id: string
  at: string
  kind: string
  text: string
  entities: string[]
  snapshot: unknown
}

export interface ContextChip {
  v: 1
  scope: 'event' | 'range'
  day: string
  from: string
  to: string
  items: ContextChipItem[]
  entities: string[]
}

const hhmm = (iso: string) => {
  const m = /T(\d{2}:\d{2})/.exec(iso)
  return m ? m[1] : iso
}

function itemOf(e: TimelineEventWire): ContextChipItem {
  return {id: e.id, at: e.at, kind: e.kind, text: e.text, entities: [...(e.entities ?? [])], snapshot: e.snapshot ?? null}
}

const union = (items: ContextChipItem[]) => [...new Set(items.flatMap(i => i.entities))]

export function eventChip(e: TimelineEventWire): ContextChip {
  const item = itemOf(e)
  return {v: 1, scope: 'event', day: e.day, from: e.at, to: e.at, items: [item], entities: union([item])}
}

/** 时段芯片：收 [from, to] 内（含端点）的事件；from/to 顺序无所谓。 */
export function rangeChip(day: string, from: string, to: string, events: readonly TimelineEventWire[]): ContextChip {
  const [a, b] = Date.parse(from) <= Date.parse(to) ? [from, to] : [to, from]
  const ta = Date.parse(a)
  const tb = Date.parse(b)
  const items = events
    .filter(e => {
      const t = Date.parse(e.at)
      return t >= ta && t <= tb
    })
    .sort((x, y) => Date.parse(x.at) - Date.parse(y.at))
    .map(itemOf)
  return {v: 1, scope: 'range', day, from: a, to: b, items, entities: union(items)}
}

export function chipLabel(chip: ContextChip): string {
  const when = chip.scope === 'event' ? hhmm(chip.from) : `${hhmm(chip.from)}–${hhmm(chip.to)}`
  return `实况 ${when} · ${chip.items.length} 条${chip.entities.length ? ` · ${chip.entities.length} 个标的` : ''}`
}

export function serializeChip(chip: ContextChip): string {
  return JSON.stringify(chip)
}

/** 落区解析：不是本 MIME 的 JSON、结构不对一律 null（不吞外部拖进来的任意文本）。 */
export function parseChip(raw: string | null | undefined): ContextChip | null {
  if (!raw) return null
  try {
    const v = JSON.parse(raw) as Partial<ContextChip>
    if (v?.v !== 1 || (v.scope !== 'event' && v.scope !== 'range') || !Array.isArray(v.items)) return null
    if (typeof v.day !== 'string' || typeof v.from !== 'string' || typeof v.to !== 'string') return null
    const items = v.items.filter(i => i && typeof i.text === 'string' && typeof i.at === 'string')
    return {v: 1, scope: v.scope, day: v.day, from: v.from, to: v.to, items, entities: Array.isArray(v.entities) ? v.entities.map(String) : union(items)}
  } catch {
    return null
  }
}

/** 给模型的引用块：时间点 + 原文 + 标的 + 冻结快照（JSON 原样，不在前端换算）。 */
export function chipToPrompt(chip: ContextChip): string {
  const lines = [`【${chipLabel(chip)}｜${chip.day}】`]
  for (const it of chip.items) {
    const ents = it.entities.length ? ` [${it.entities.join(', ')}]` : ''
    lines.push(`- ${hhmm(it.at)} ${it.text}${ents}`)
    if (it.snapshot != null) lines.push(`  快照：${JSON.stringify(it.snapshot)}`)
  }
  return lines.join('\n')
}

interface DataTransferLike {
  setData(type: string, data: string): void
  getData(type: string): string
  types?: readonly string[] | DOMStringList
}

export function writeChip(dt: DataTransferLike, chip: ContextChip): void {
  dt.setData(CONTEXT_CHIP_MIME, serializeChip(chip))
  dt.setData('text/plain', chipToPrompt(chip))
}

export function hasChip(dt: {types?: readonly string[] | DOMStringList} | null | undefined): boolean {
  const types = dt?.types
  if (!types) return false
  return Array.from(types as ArrayLike<string>).includes(CONTEXT_CHIP_MIME)
}

export function readChip(dt: DataTransferLike | null | undefined): ContextChip | null {
  return dt ? parseChip(dt.getData(CONTEXT_CHIP_MIME)) : null
}
