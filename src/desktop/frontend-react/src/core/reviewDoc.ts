// 每日复盘报告（Go buildReviewDoc 产出的 report.md）的前端读法（纯函数，可单测）。
// 格式：`# <day> 复盘` + 若干段，每段前一行 `<!-- guanlan-source {"run_id","node_id","drill_targets":[...]} -->`。
// 段落 → 源节点（展开深挖定位画布）；drill_targets / 正文 stock:/board: 链接 → 上下文浮窗命令。

export interface DrillCommand {
  id: 'stock.openContext' | 'board.openContext'
  params: Record<string, string>
  label: string
}

export interface ReviewSectionView {
  index: number
  runId: string
  nodeId: string
  markdown: string
  drills: DrillCommand[]
}

export interface ReviewDocView {
  title: string
  intro: string
  sections: ReviewSectionView[]
}

const SOURCE_RE = /^<!-- guanlan-source (\{.*\}) -->$/

/** drill target 是 Go 侧透传的原始 JSON：只认 stock / board 两类，其它忽略。 */
export function drillOf(raw: unknown): DrillCommand | null {
  if (!raw || typeof raw !== 'object') return null
  const t = raw as Record<string, unknown>
  const name = typeof t.name === 'string' ? t.name.trim() : ''
  if (t.kind === 'stock' && typeof t.code === 'string' && /^(?:(sh|sz|bj))?\d{6}$/i.test(t.code)) {
    return {id: 'stock.openContext', params: {code: t.code, ...(name ? {name} : {})}, label: name || t.code}
  }
  const bk = typeof t.bk === 'string' ? t.bk : typeof t.code === 'string' ? t.code : ''
  if (t.kind === 'board' && (/^BK\d+$/i.test(bk) || /^\d{6}\.TI$/i.test(bk))) {
    return {id: 'board.openContext', params: {bk: bk.toUpperCase(), ...(name ? {name} : {})}, label: name || bk.toUpperCase()}
  }
  return null
}

/** 正文链接 `[贵州茅台](stock:sh600519)` / `[半导体](board:BK1036)` → 浮窗命令；其它链接返回 null。 */
export function drillFromHref(href: string | null | undefined, label = ''): DrillCommand | null {
  const m = /^(stock|board):([A-Za-z0-9.]+)$/.exec(String(href ?? ''))
  if (!m) return null
  return m[1] === 'stock' ? drillOf({kind: 'stock', code: m[2], name: label}) : drillOf({kind: 'board', bk: m[2], name: label})
}

export function parseReviewDoc(doc: string): ReviewDocView {
  const lines = String(doc ?? '').replace(/\r\n/g, '\n').split('\n')
  let title = ''
  const intro: string[] = []
  const sections: ReviewSectionView[] = []
  let cur: {meta: Record<string, unknown>; body: string[]} | null = null
  const flush = () => {
    if (!cur) return
    const drills = (Array.isArray(cur.meta.drill_targets) ? cur.meta.drill_targets : []).map(drillOf).filter((d): d is DrillCommand => d != null)
    sections.push({
      index: sections.length,
      runId: String(cur.meta.run_id ?? ''),
      nodeId: String(cur.meta.node_id ?? ''),
      markdown: cur.body.join('\n').trim(),
      drills,
    })
  }
  for (const line of lines) {
    const src = SOURCE_RE.exec(line.trim())
    if (src) {
      flush()
      let meta: Record<string, unknown> = {}
      try { meta = JSON.parse(src[1]) as Record<string, unknown> } catch { meta = {} }
      cur = {meta, body: []}
      continue
    }
    if (cur) {
      cur.body.push(line)
    } else if (!title && /^#\s+/.test(line)) {
      title = line.replace(/^#\s+/, '').trim()
    } else {
      intro.push(line)
    }
  }
  flush()
  return {title, intro: intro.join('\n').trim(), sections}
}
