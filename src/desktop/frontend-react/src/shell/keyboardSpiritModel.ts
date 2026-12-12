import {normalizeCode} from '../lib/contract.ts'

// 键盘精灵纯逻辑模型（零 React/DOM 依赖，供单测直接覆盖）：
//   - 中文拼音首字母提取（基于 GB2312 汉语拼音首字边界，零外部大字典）
//   - 统一排序：代码前缀 / 完整代码 / 拼音首字母 / 中文名称 / 交易快捷码 / 动态板块 / 板块 / 固定分组 / 工作台命令
//   - 「>」前缀强制进入命令模式；盲打数字/字母默认全维度统一检索

export type SpiritItemKind = 'stock' | 'quick' | 'dynamicBoard' | 'group' | 'board' | 'command'

export interface SpiritStockEntry {
  code: string // 内部前缀代码，如 sh600519
  code6: string // 6 位纯数字代码，如 600519
  name: string
  pinyin: string // 小写拼音首字母，如 gzmt
  market?: string
}

export interface SpiritBoardEntry {
  code: string // BKxxxx
  name: string
  pinyin: string
}

export interface SpiritDynamicBoardEntry {
  id: string
  name: string
  matchedCount?: number
  avgChangePct?: number | null
  pinyin: string
}

export interface SpiritGroupEntry {
  id: number
  name: string
  count?: number
  pinyin: string
}

export interface SpiritCommandEntry {
  id: string
  description: string
  risk: string
  undoable: boolean
}

export interface SpiritResultItem {
  key: string
  kind: SpiritItemKind
  title: string
  subtitle?: string
  badge: string
  rightText?: string
  rightTone?: 'up' | 'down' | 'muted'
  score: number
  payload: unknown
}

export interface QuickCodeEntry {
  code: string
  aliases: string[]
  title: string
  subtitle: string
  action: 'screener' | 'review' | 'board' | 'settings' | 'ai'
  preset?: string
}

export const QUICK_CODES: readonly QuickCodeEntry[] = [
  {code: 'XG', aliases: ['xg', 'xuangu', 'sx'], title: '选股筛选器', subtitle: '打开全市场选股器与动态板块工作区', action: 'screener'},
  {code: 'ZT', aliases: ['zt', '81', 'zhangting'], title: '昨日涨停 / 涨停池', subtitle: '打开选股器查看涨停/昨涨停动态板块', action: 'screener', preset: 'dyn_yzt'},
  {code: 'SB', aliases: ['sb', 'shouban'], title: '首板涨停；非ST', subtitle: '打开今日首板涨停动态板块', action: 'screener', preset: 'dyn_first_board'},
  {code: 'SC', aliases: ['sc', '60', 'kline', 'tu'], title: '超级图表', subtitle: '切换到全屏超级图表画布', action: 'review'},
  {code: 'KP', aliases: ['kp', 'kanpan', 'hb'], title: '看盘画布', subtitle: '返回多组件看盘画布', action: 'board'},
  {code: 'AI', aliases: ['ai', 'zs'], title: 'AI 接入设置', subtitle: '管理 AI 模型与连接配置', action: 'ai'},
  {code: 'SZ', aliases: ['sz', 'set', 'api'], title: '设置与数据源 API', subtitle: '配置扶摇 / TickFlow API Key 与外观', action: 'settings'},
]

// GB2312 一级汉字拼音首字母边界表（按 zh-CN 拼音排序）
const PY_BOUNDARIES: readonly [string, string][] = [
  ['a', '阿'], ['b', '芭'], ['c', '擦'], ['d', '搭'], ['e', '蛾'],
  ['f', '发'], ['g', '噶'], ['h', '哈'], ['j', '击'], ['k', '喀'],
  ['l', '垃'], ['m', '妈'], ['n', '拿'], ['o', '哦'], ['p', '啪'],
  ['q', '期'], ['r', '然'], ['s', '撒'], ['t', '塌'], ['w', '挖'],
  ['x', '昔'], ['y', '压'], ['z', '匝'],
]

// 高频证券名中易错/多音/二级汉字补充映射
const PY_OVERRIDES: Record<string, string> = {
  '宁': 'n', '德': 'd', '茅': 'm', '台': 't', '贵': 'g', '州': 'z',
  '行': 'h', '重': 'c', '长': 'c', '藏': 'z', '厦': 'x', '晟': 's',
  '睿': 'r', '鑫': 'x', '皓': 'h', '祺': 'q', '昱': 'y', '恒': 'h',
  '汇': 'h', '创': 'c', '科': 'k', '技': 'j', '股': 'g', '份': 'f',
  '银': 'y', '证': 'z', '券': 'q', '药': 'y', '医': 'y', '疗': 'l',
  '光': 'g', '伏': 'f', '锂': 'l', '电': 'd', '芯': 'x', '片': 'p',
  '半': 'b', '导': 'd', '体': 't', '算': 's', '力': 'l', '涨': 'z',
  '停': 't', '首': 's', '板': 'b', '连': 'l', '昨': 'z', '日': 'r',
  '放': 'f', '量': 'l', '活': 'h', '跃': 'y', '冲': 'c', '刺': 'c',
}

const zhCollator = typeof Intl !== 'undefined'
  ? new Intl.Collator('zh-CN-u-co-pinyin')
  : null

/** 提取中英文混合字符串的拼音首字母（小写）。 */
export function pinyinInitials(text: string): string {
  const s = String(text ?? '').trim()
  if (!s) return ''
  let out = ''
  for (const ch of s) {
    if (/[a-zA-Z0-9]/.test(ch)) {
      out += ch.toLowerCase()
      continue
    }
    const ov = PY_OVERRIDES[ch]
    if (ov) {
      out += ov
      continue
    }
    if (ch >= '\u4e00' && ch <= '\u9fff' && zhCollator) {
      let letter = ''
      for (let i = PY_BOUNDARIES.length - 1; i >= 0; i--) {
        if (zhCollator.compare(ch, PY_BOUNDARIES[i][1]) >= 0) {
          letter = PY_BOUNDARIES[i][0]
          break
        }
      }
      if (letter) out += letter
    }
  }
  return out
}

/** 将 StockBasic 转换为键盘精灵索引项，优先复用后端自带 cnspell 并补充拼音首字母。 */
export function toSpiritStock(row: {ts_code?: string; symbol?: string; name?: string; cnspell?: unknown; market?: unknown}): SpiritStockEntry | null {
  const name = String(row?.name ?? '').trim()
  const ts = String(row?.ts_code ?? '').trim()
  if (!ts || !name) return null
  const market = String(row?.market ?? '').trim().toLowerCase()
  const code = normalizeCode(/^\d{6}$/.test(ts) && /^(sh|sz|bj)$/.test(market) ? market + ts : ts)
  if (!code) return null
  const code6 = code.slice(2)
  const rawSpell = typeof row?.cnspell === 'string' ? row.cnspell.trim().toLowerCase() : ''
  const py = rawSpell || pinyinInitials(name)
  return {
    code,
    code6,
    name,
    pinyin: py,
    market: typeof row?.market === 'string' ? row.market : undefined,
  }
}

/** 判断某次键盘事件是否应触发画布盲打呼出键盘精灵。 */
export function shouldTriggerBlindTyping(ev: {
  key: string
  ctrlKey?: boolean
  metaKey?: boolean
  altKey?: boolean
  isComposing?: boolean
  inEditable?: boolean
  modalOpen?: boolean
}): boolean {
  if (ev.ctrlKey || ev.metaKey || ev.altKey || ev.isComposing) return false
  if (ev.inEditable || ev.modalOpen) return false
  return /^[0-9a-zA-Z]$/.test(ev.key)
}

export interface SpiritSearchSources {
  stocks: SpiritStockEntry[]
  dynamicBoards: SpiritDynamicBoardEntry[]
  groups: SpiritGroupEntry[]
  boards: SpiritBoardEntry[]
  commands: SpiritCommandEntry[]
}

/** 键盘精灵统一检索与排序。`>` 开头进入纯命令模式；空串展示常用入口与命令。 */
export function searchKeyboardSpirit(rawQuery: string, src: SpiritSearchSources, limit = 30): SpiritResultItem[] {
  const trimmed = rawQuery.trim()
  const commandOnly = trimmed.startsWith('>')
  const q = (commandOnly ? trimmed.slice(1) : trimmed).trim().toLowerCase()

  if (commandOnly) {
    return src.commands
      .map(cmd => {
        const text = `${cmd.id} ${cmd.description}`.toLowerCase()
        if (q && !text.includes(q)) return null
        const score = !q ? 100 : cmd.id.toLowerCase().startsWith(q) ? 200 : 120
        return {
          key: `cmd:${cmd.id}`,
          kind: 'command' as const,
          title: cmd.id,
          subtitle: cmd.description,
          badge: '命令',
          rightText: `${cmd.risk}${cmd.undoable ? ' · 可撤' : ''}`,
          rightTone: 'muted' as const,
          score,
          payload: cmd,
        }
      })
      .filter((x): x is NonNullable<typeof x> => x !== null)
      .sort((a, b) => b.score - a.score)
      .slice(0, limit)
  }

  // 空输入：展示快捷功能 + 已有动态板块 + 常用命令提示
  if (!q) {
    const out: SpiritResultItem[] = []
    for (const qk of QUICK_CODES.slice(0, 4)) {
      out.push({
        key: `quick:${qk.code}`,
        kind: 'quick',
        title: qk.title,
        subtitle: qk.subtitle,
        badge: qk.code,
        rightText: '快捷码',
        rightTone: 'muted',
        score: 90,
        payload: qk,
      })
    }
    for (const db of src.dynamicBoards.slice(0, 5)) {
      const pct = db.avgChangePct
      out.push({
        key: `dyn:${db.id}`,
        kind: 'dynamicBoard',
        title: db.name,
        subtitle: db.matchedCount != null ? `动态板块 · ${db.matchedCount} 只` : '动态板块',
        badge: '动态',
        rightText: pct != null ? `${pct >= 0 ? '+' : ''}${pct.toFixed(2)}%` : undefined,
        rightTone: pct == null ? 'muted' : pct > 0 ? 'up' : pct < 0 ? 'down' : 'muted',
        score: 80,
        payload: db,
      })
    }
    for (const cmd of src.commands.slice(0, 6)) {
      out.push({
        key: `cmd:${cmd.id}`,
        kind: 'command',
        title: cmd.id,
        subtitle: cmd.description,
        badge: '命令',
        rightText: cmd.risk,
        rightTone: 'muted',
        score: 50,
        payload: cmd,
      })
    }
    return out.slice(0, limit)
  }

  const hits: SpiritResultItem[] = []
  const isDigits = /^\d+$/.test(q)

  // 1. 交易快捷码
  for (const qk of QUICK_CODES) {
    const exact = qk.code.toLowerCase() === q || qk.aliases.includes(q)
    const pref = qk.code.toLowerCase().startsWith(q) || qk.aliases.some(a => a.startsWith(q)) || qk.title.toLowerCase().includes(q)
    if (!exact && !pref) continue
    hits.push({
      key: `quick:${qk.code}`,
      kind: 'quick',
      title: qk.title,
      subtitle: qk.subtitle,
      badge: qk.code,
      rightText: '快捷跳转',
      rightTone: 'muted',
      score: exact ? 980 : 420,
      payload: qk,
    })
  }

  // 2. 证券（代码前缀 > 精确代码 > 拼音首字母精确/前缀 > 名称包含）
  let stockHits = 0
  for (const st of src.stocks) {
    let score = 0
    if (st.code6 === q || st.code === q) score = 1000
    else if (st.code6.startsWith(q) || st.code.startsWith(q)) score = 860 - Math.min(40, st.code6.length - q.length)
    else if (!isDigits && st.pinyin === q) score = 950
    else if (!isDigits && st.pinyin.startsWith(q)) score = 820 - Math.min(30, st.pinyin.length - q.length)
    else if (st.name.toLowerCase() === q) score = 960
    else if (st.name.toLowerCase().includes(q)) score = 760
    else if (!isDigits && q.length >= 2 && st.pinyin.includes(q)) score = 620
    else if (isDigits && q.length >= 3 && st.code6.includes(q)) score = 600
    if (score <= 0) continue
    hits.push({
      key: `stock:${st.code}`,
      kind: 'stock',
      title: st.name,
      subtitle: `${st.code6} · ${st.code.slice(0, 2).toUpperCase()}${st.pinyin ? ` · ${st.pinyin.toUpperCase()}` : ''}`,
      badge: '证券',
      rightText: 'Enter 看图 · Alt+W 自选',
      rightTone: 'muted',
      score,
      payload: st,
    })
    stockHits++
    if (stockHits >= 60 && score < 850) continue
  }

  // 3. 动态板块
  for (const db of src.dynamicBoards) {
    const nl = db.name.toLowerCase()
    let score = 0
    if (nl === q || db.pinyin === q) score = 920
    else if (nl.startsWith(q) || db.pinyin.startsWith(q)) score = 790
    else if (nl.includes(q) || db.pinyin.includes(q)) score = 680
    if (score <= 0) continue
    const pct = db.avgChangePct
    hits.push({
      key: `dyn:${db.id}`,
      kind: 'dynamicBoard',
      title: db.name,
      subtitle: db.matchedCount != null ? `动态板块 · ${db.matchedCount} 只` : '动态板块',
      badge: '动态',
      rightText: pct != null ? `${pct >= 0 ? '+' : ''}${pct.toFixed(2)}%` : undefined,
      rightTone: pct == null ? 'muted' : pct > 0 ? 'up' : pct < 0 ? 'down' : 'muted',
      score,
      payload: db,
    })
  }

  // 4. 自选固定分组
  for (const g of src.groups) {
    const nl = g.name.toLowerCase()
    let score = 0
    if (nl === q || g.pinyin === q) score = 880
    else if (nl.startsWith(q) || g.pinyin.startsWith(q)) score = 740
    else if (nl.includes(q) || g.pinyin.includes(q)) score = 640
    if (score <= 0) continue
    hits.push({
      key: `grp:${g.id}`,
      kind: 'group',
      title: g.name,
      subtitle: g.count != null ? `自选分组 · ${g.count} 只` : '自选分组',
      badge: '分组',
      rightTone: 'muted',
      score,
      payload: g,
    })
  }

  // 5. 行业/概念板块
  if (!isDigits) {
    let boardHits = 0
    for (const b of src.boards) {
      const nl = b.name.toLowerCase()
      let score = 0
      if (nl === q || b.pinyin === q) score = 870
      else if (nl.startsWith(q) || b.pinyin.startsWith(q)) score = 730
      else if (nl.includes(q) || b.pinyin.includes(q)) score = 610
      if (score <= 0) continue
      hits.push({
        key: `bk:${b.code}`,
        kind: 'board',
        title: b.name,
        subtitle: b.code,
        badge: '板块',
        rightText: '联动成分股',
        rightTone: 'muted',
        score,
        payload: b,
      })
      boardHits++
      if (boardHits >= 12) break
    }
  }

  // 6. 工作台命令（支持在键盘精灵中直接搜命令，如 layout / theme / watchlist）
  if (!isDigits && q.length >= 2) {
    for (const cmd of src.commands) {
      const idL = cmd.id.toLowerCase()
      const descL = cmd.description.toLowerCase()
      let score = 0
      if (idL === q) score = 850
      else if (idL.startsWith(q)) score = 700
      else if (idL.includes(q) || descL.includes(q)) score = 520
      if (score <= 0) continue
      hits.push({
        key: `cmd:${cmd.id}`,
        kind: 'command',
        title: cmd.id,
        subtitle: cmd.description,
        badge: '命令',
        rightText: cmd.risk,
        rightTone: 'muted',
        score,
        payload: cmd,
      })
    }
  }

  return hits.sort((a, b) => b.score - a.score || a.title.localeCompare(b.title)).slice(0, limit)
}
