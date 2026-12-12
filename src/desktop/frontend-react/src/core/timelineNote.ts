import {normalizeCode} from '../lib/contract.ts'

// 盘中速记的 @股票 / @板块 解析（纯函数，可单测）。
// 口径：代码直接认（sh600519 / 600519 / BK0477 / 881121.TI）；名称交给调用方给的候选表解析，
// 认不出的 @词 原样留在正文里、不进 entities，不猜代码。

export type MentionKind = 'stock' | 'board'

export interface MentionCandidate {
  kind: MentionKind
  code: string
  name: string
}

export interface ParsedMention {
  raw: string
  start: number
  end: number
  entity: MentionCandidate | null
}

const MENTION_RE = /@([^\s@，。,;；:：!！?？()（）]+)/g

/** 只认代码形态；名称返回 null 交给候选表。 */
export function codeEntity(token: string): MentionCandidate | null {
  const t = token.trim()
  const normalized = normalizeCode(t)
  if (normalized) return {kind: 'stock', code: normalized, name: ''}
  let m = /^(BK\d{4,})$/i.exec(t)
  if (m) return {kind: 'board', code: m[1].toUpperCase(), name: ''}
  m = /^(\d{6}\.TI)$/i.exec(t)
  if (m) return {kind: 'board', code: m[1].toUpperCase(), name: ''}
  return null
}

export function parseMentions(text: string, candidates: readonly MentionCandidate[] = []): ParsedMention[] {
  const out: ParsedMention[] = []
  for (const m of text.matchAll(MENTION_RE)) {
    const raw = m[1]
    const byCode = codeEntity(raw)
    const known = byCode
      ? candidates.find(c => c.kind === byCode.kind && c.code.toLowerCase() === byCode.code.toLowerCase()) ?? byCode
      : candidates.find(c => c.name === raw) ?? null
    out.push({raw, start: m.index ?? 0, end: (m.index ?? 0) + m[0].length, entity: known})
  }
  return out
}

/** 写给 AppendTimelineNote 的 entities：去重后的代码（个股小写带交易所前缀，板块大写）。 */
export function noteEntities(text: string, candidates: readonly MentionCandidate[] = []): string[] {
  const seen = new Set<string>()
  for (const p of parseMentions(text, candidates)) if (p.entity) seen.add(p.entity.code)
  return [...seen]
}

/** 光标前正在输入的 @词（联想用）；不在 @词 里返回 null。 */
export function activeMentionQuery(text: string, caret: number): {query: string; start: number} | null {
  const head = text.slice(0, caret)
  const m = /@([^\s@，。,;；:：!！?？()（）]*)$/.exec(head)
  if (!m) return null
  return {query: m[1], start: head.length - m[0].length}
}

export function suggestMentions(query: string, candidates: readonly MentionCandidate[], limit = 6): MentionCandidate[] {
  const q = query.trim().toLowerCase()
  if (!q) return candidates.slice(0, limit)
  return candidates
    .filter(c => c.name.toLowerCase().includes(q) || c.code.toLowerCase().includes(q))
    .slice(0, limit)
}

/** 选中联想项：把光标前的 @词 换成 @名称 + 空格，返回新正文与新光标。 */
export function applyMention(text: string, caret: number, pick: MentionCandidate): {text: string; caret: number} {
  const q = activeMentionQuery(text, caret)
  if (!q) return {text, caret}
  const label = `@${pick.name || pick.code} `
  const next = text.slice(0, q.start) + label + text.slice(caret)
  return {text: next, caret: q.start + label.length}
}
