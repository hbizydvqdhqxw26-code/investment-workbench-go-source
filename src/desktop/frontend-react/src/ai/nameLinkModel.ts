import {INDEX_CODES, INDEX_NAMES} from '../core/overviewModel.ts'

// 正文里的指数 / 板块名可点联动（R-WB-284 D5）：只认两张**精确词表**，不做正则猜词（R-WB-204 C02）。
//   · 指数：从 overviewModel 的五个指数码派生（name → code），加指数就自动可点，不抄第二份；
//   · 板块：运行时由 nameLinks.ts 从 Go 的 GetAllBKCodes + GetAllConceptCodes 装进来（复用 bkDict 的缓存）。
// 纯函数、无 React / 无后端：识别、切段与点击指令的映射都在这里，单测直接验「常见指数/真实板块名命中、
// 日常词汇零误触」。渲染层（MarkdownWidgets.tsx）只把命中段画成可点链接。

export type NameLinkKind = 'index' | 'sector'

export interface NameLink {
  kind: NameLinkKind
  /** 词表里的原名（逐字），点击时随指令一起带上 */
  name: string
  /** 指数＝sh000001 这类联动码；板块＝东财 BK 码 */
  code: string
  /** 在原文里的起止（UTF-16 下标，end 不含） */
  start: number
  end: number
}

export interface NameLinkTable {
  index: Record<string, string>
  sector: Record<string, string>
}

/** 指数名表：五码派生，顺序与顶栏一致。 */
export const INDEX_LINK_TABLE: Record<string, string> = Object.fromEntries(
  INDEX_CODES.map(code => [INDEX_NAMES[code], code]),
)

let sectorTable: Record<string, string> = {}

interface Candidate {
  name: string
  kind: NameLinkKind
  code: string
}

interface NameLinkMatcher {
  byFirst: Map<string, Candidate[]>
}

/** 词表预处理只在装载或显式换表时做；渲染热路径共享编译结果。 */
function compileNameLinkTable(table: NameLinkTable): NameLinkMatcher {
  const candidates = candidatesOf(table.index, table.sector)
  const byFirst = new Map<string, Candidate[]>()
  for (const c of candidates) {
    const first = c.name[0]!
    const list = byFirst.get(first)
    if (list) list.push(c)
    else byFirst.set(first, [c])
  }
  return {byFirst}
}

let defaultMatcher = compileNameLinkTable({index: INDEX_LINK_TABLE, sector: {}})

/** 当前默认匹配器：连续渲染必须返回同一实例，供回归测试钉住缓存边界。 */
export function defaultNameLinkMatcher(): NameLinkMatcher {
  return defaultMatcher
}

/** 装板块名录（nameLinks.ts 在启动时调用一次；传空＝清掉，渲染层就不再认板块）。 */
export function setSectorLinkTable(table: Record<string, string> | null | undefined): void {
  const next: Record<string, string> = {}
  for (const [name, code] of Object.entries(table ?? {})) {
    const n = String(name ?? '').trim()
    const c = String(code ?? '').trim()
    if (n && c) next[n] = c
  }
  sectorTable = next
  defaultMatcher = compileNameLinkTable({index: INDEX_LINK_TABLE, sector: next})
}

/** 当前生效的两张表（单测与诊断用；返回副本，调用方改不到内部）。 */
export function nameLinkTable(): NameLinkTable {
  return {index: {...INDEX_LINK_TABLE}, sector: {...sectorTable}}
}

/** 词表里可做链接的名字：至少两个字符、不是纯数字。单字板块名（如「银行」两字没问题，单字一律不收）
 *  会在正文里到处误触，不收；纯数字（代码/年份）不是名字。 */
function usableNames(table: Record<string, string>): string[] {
  return Object.keys(table).filter(name => [...name].length >= 2 && !/^\d+$/.test(name))
}

/** 两张表合成候选，按「长度优先」排序（最长匹配），同长时指数在前（同名时指数语义更具体）。 */
function candidatesOf(index: Record<string, string>, sector: Record<string, string>): Candidate[] {
  const out: Candidate[] = []
  for (const name of usableNames(index)) out.push({name, kind: 'index', code: index[name]})
  for (const name of usableNames(sector)) {
    if (index[name]) continue
    out.push({name, kind: 'sector', code: sector[name]})
  }
  out.sort((a, b) => [...b.name].length - [...a.name].length || a.name.localeCompare(b.name))
  return out
}

const ASCII_ALNUM = /[A-Za-z0-9]/

/** 名字边界是否落在 ASCII 字母数字中间（防止把「AIGC」里的「AI」、代码里的数字当名字）。 */
function asciiBoundaryOk(text: string, start: number, name: string): boolean {
  const first = name[0] ?? ''
  const last = name[name.length - 1] ?? ''
  if (ASCII_ALNUM.test(first) && start > 0 && ASCII_ALNUM.test(text[start - 1] ?? '')) return false
  const end = start + name.length
  if (ASCII_ALNUM.test(last) && end < text.length && ASCII_ALNUM.test(text[end] ?? '')) return false
  return true
}

/**
 * 一段文本里命中的指数/板块名。只在完整名字出现处命中，最长优先、不重叠：
 * 「半导体设备」在表里时不会再拆出一个「半导体」；表里没有的词一个都不认（不猜）。
 */
export function nameLinkSegmentsOf(text: string, table?: NameLinkTable): NameLink[] {
  const s = String(text ?? '')
  if (!s) return []
  // 生产渲染走默认编译缓存；显式传表只用于测试/诊断，保留每次按传入内容解析的旧语义。
  const matcher = table ? compileNameLinkTable(table) : defaultMatcher
  if (!matcher.byFirst.size) return []
  const out: NameLink[] = []
  let i = 0
  while (i < s.length) {
    const list = matcher.byFirst.get(s[i]!)
    let hit: Candidate | null = null
    if (list) {
      for (const c of list) {
        if (s.startsWith(c.name, i) && asciiBoundaryOk(s, i, c.name)) { hit = c; break }
      }
    }
    if (!hit) { i += 1; continue }
    out.push({kind: hit.kind, name: hit.name, code: hit.code, start: i, end: i + hit.name.length})
    i += hit.name.length
  }
  return out
}

/** 点击的指令映射（界面只负责执行）：指数走 link.setSymbol（与大盘面板推指数同一条），板块走 link.setSector。
 *  group 是当前激活的联动组（1–4）；板块没有「固定到容器」形态，调用方在容器为「无」时回落到组 1。 */
export interface NameLinkPlan {
  id: 'link.setSymbol' | 'link.setSector'
  params: Record<string, unknown>
}

export function nameLinkPlanOf(link: Pick<NameLink, 'kind' | 'name' | 'code'>, group: '1' | '2' | '3' | '4'): NameLinkPlan {
  if (link.kind === 'sector') return {id: 'link.setSector', params: {link: group, bk: link.code, name: link.name}}
  // 指数与大盘面板一致：带 type:'stock' 的联动码（指数没有独立的联动类型）
  return {id: 'link.setSymbol', params: {link: group, code: link.code, name: link.name, type: 'stock'}}
}
