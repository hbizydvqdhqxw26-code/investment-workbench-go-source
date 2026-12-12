// 样板台专用标准配色标尺与 WCAG 对比度检验器（仅在开发样板台生效，不改动线上 theme.css）：
//  - 所有候选色板均直接取样自《工作台视觉规范 v3》及 library/skills/awesome-design-md-main 大厂设计系统；
//  - 每一套色板的浅色/深色均内置 contrast-v3a.py 同源 WCAG 2.x 4.5:1 硬门槛校验，杜绝拍脑袋配色。

export type ThemePresetId =
  | 'v3-baseline'
  | 'guanlan-semantic-blue'
  | 'claude-stone'
  | 'vercel-raycast'
  | 'apple-coinbase'
  | 'binance-desk'

export interface PaletteTokens {
  bg: string
  panel: string
  hover: string
  'row-on': string
  float: string
  tile: string
  fg: string
  muted: string
  faint: string
  line: string
  'line-soft': string
  'inner-line': string
  'row-line': string
  'field-line': string
  seg: string
  'seg-on': string
  accent: string
  'link-fg': string
  'link-bg': string
  'peek-ring': string
  up: string
  down: string
  flat: string
  warn: string
  'warn-bg': string
}

export interface ThemePreset {
  id: ThemePresetId
  label: string
  shortLabel: string
  source: string
  summary: string
  accentDiscipline: string
  light: PaletteTokens
  dark: PaletteTokens
}

export const THEME_PRESETS: readonly ThemePreset[] = [
  {
    id: 'v3-baseline',
    label: '观澜正式标准（浅 Claude 净白 / 深 纯黑炭×暖金）',
    shortLabel: '观澜正式',
    source: '工作台视觉规范 v3（2026-11-20：浅色对照 claude/DESIGN.md #faf9f5 × 深色保留原版中性炭黑 #111113/#19191c + 暖金）',
    summary: '现行线上 theme.css 正式值：浅色严格对照 Claude 桌面净白 #faf9f5/#ffffff + 中性灰选中 #f0f0ee + 陶土 #a35238；深色沿用原版零偏蓝中性暗炭 #111113/#19191c + 纯灰选中 #252529 + 暖金 #f0b90b。',
    accentDiscipline: '全站零默认靛紫，浅色去米黄发闷，深色去发蓝钢灰，选中行纯中性灰阶，容器选中态仅 1px 亮度边线。',
    light: {
      bg: '#faf9f5', panel: '#ffffff', hover: '#f5f5f3', 'row-on': '#f0f0ee', float: '#ffffff', tile: '#f7f7f5',
      fg: '#141413', muted: '#555450', faint: '#666560',
      line: '#e8e7e3', 'line-soft': '#efeeea', 'inner-line': '#f0efec', 'row-line': '#f5f4f1', 'field-line': '#e2e1dd',
      seg: '#f0efec', 'seg-on': '#ffffff',
      accent: '#a35238', 'link-fg': '#8c432c', 'link-bg': '#f6ece8', 'peek-ring': 'rgba(163, 82, 56, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#666560', warn: '#8a5300', 'warn-bg': '#fbf1e0',
    },
    dark: {
      bg: '#111113', panel: '#19191c', hover: '#202024', 'row-on': '#252529', float: '#1e1e22', tile: '#1f1f23',
      fg: '#ececee', muted: '#a1a1a8', faint: '#8e8e96',
      line: '#26262a', 'line-soft': '#26262a', 'inner-line': '#232327', 'row-line': '#1f1f23', 'field-line': '#2a2a2f',
      seg: '#111113', 'seg-on': '#2a2a2f',
      accent: '#f0b90b', 'link-fg': '#fcd535', 'link-bg': '#2e2715', 'peek-ring': 'rgba(240, 185, 11, .14)',
      up: '#f2555a', down: '#2fb877', flat: '#9a9aa2', warn: '#e3b341', 'warn-bg': '#33280f',
    },
  },
  {
    id: 'guanlan-semantic-blue',
    label: '观澜语义分权方案（纯黑/净白 + 精密蓝交互）',
    shortLabel: '语义分权',
    source: '样板台候选：深色 100% 沿用现用纯黑 #111113/#19191c + 浅色 Claude #faf9f5 + 精密蓝交互强调（零撞金/零紫）',
    summary: '红涨绿跌、琥珀仅给警示风险、精密蓝仅给交互与极冷/机构侧，十字光标读数与炸板线全归中性墨阶，六类色相完全隔离。',
    accentDiscipline: '严格一色一职：--accent 绝不与 --warn 琥珀撞色，十字光标底改中性灰，全屏零紫色。',
    light: {
      bg: '#faf9f5', panel: '#ffffff', hover: '#f5f5f3', 'row-on': '#f0f0ee', float: '#ffffff', tile: '#f7f7f5',
      fg: '#141413', muted: '#555450', faint: '#666560',
      line: '#e8e7e3', 'line-soft': '#efeeea', 'inner-line': '#f0efec', 'row-line': '#f5f4f1', 'field-line': '#e2e1dd',
      seg: '#f0efec', 'seg-on': '#ffffff',
      accent: '#0969da', 'link-fg': '#0550ae', 'link-bg': '#e7f1fd', 'peek-ring': 'rgba(9, 105, 218, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#666560', warn: '#9a5b00', 'warn-bg': '#fbf1e0',
    },
    dark: {
      bg: '#111113', panel: '#19191c', hover: '#202024', 'row-on': '#252529', float: '#1e1e22', tile: '#1f1f23',
      fg: '#ececee', muted: '#a1a1a8', faint: '#8e8e96',
      line: '#26262a', 'line-soft': '#26262a', 'inner-line': '#232327', 'row-line': '#1f1f23', 'field-line': '#2a2a2f',
      seg: '#111113', 'seg-on': '#2a2a2f',
      accent: '#58a6ff', 'link-fg': '#79c0ff', 'link-bg': '#17273a', 'peek-ring': 'rgba(88, 166, 255, .14)',
      up: '#f2555a', down: '#2fb877', flat: '#9a9aa2', warn: '#e3b341', 'warn-bg': '#33280f',
    },
  },
  {
    id: 'claude-stone',
    label: 'Claude 官方设计系（#faf9f5 净白 + 陶土）',
    shortLabel: 'Claude 净白',
    source: 'awesome-design-md/claude/DESIGN.md（canvas #faf9f5 + ink #141413 + primary-active 标定）',
    summary: '严格对照 claude/DESIGN.md 主画布 #faf9f5 与真实桌面端浅灰中性选中行 #f0f0ee，浅色清爽不泛黄；深色走 Claude surface-dark #181715。',
    accentDiscipline: '选中行纯中性浅灰，零米黄发闷、零紫色；陶土强调色仅给焦点与链接。',
    light: {
      bg: '#faf9f5', panel: '#ffffff', hover: '#f5f5f3', 'row-on': '#f0f0ee', float: '#ffffff', tile: '#f7f7f5',
      fg: '#141413', muted: '#555450', faint: '#666560',
      line: '#e8e7e3', 'line-soft': '#efeeea', 'inner-line': '#f0efec', 'row-line': '#f5f4f1', 'field-line': '#e2e1dd',
      seg: '#f0efec', 'seg-on': '#ffffff',
      accent: '#a35238', 'link-fg': '#8c432c', 'link-bg': '#f6ece8', 'peek-ring': 'rgba(163, 82, 56, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#666560', warn: '#8a5300', 'warn-bg': '#fbf1e0',
    },
    dark: {
      bg: '#161513', panel: '#1e1d1a', hover: '#25231f', 'row-on': '#2b2823', float: '#23211e', tile: '#24221e',
      fg: '#f3f1ec', muted: '#b2aea5', faint: '#969288',
      line: '#2e2c27', 'line-soft': '#2b2924', 'inner-line': '#26241f', 'row-line': '#23211d', 'field-line': '#35322c',
      seg: '#161513', 'seg-on': '#2f2c27',
      accent: '#e08d70', 'link-fg': '#ebb09b', 'link-bg': '#322520', 'peek-ring': 'rgba(224, 141, 112, .14)',
      up: '#f56267', down: '#36c280', flat: '#a29e95', warn: '#e5b646', 'warn-bg': '#33280f',
    },
  },
  {
    id: 'vercel-raycast',
    label: 'Vercel × Raycast 精密单色仪',
    shortLabel: 'Vercel 精密',
    source: 'awesome-design-md/vercel + awesome-design-md/raycast',
    summary: '全屏壳层退至极致冷灰单色，表格选中行与容器边线零彩色污染；仅链接与键盘焦点用克制冰蓝，把全部色相预算留给红绿行情。',
    accentDiscipline: '最高降噪度：80% 中性冷灰 + 红绿行情语义 + ≤3% 精密蓝功能提示。',
    light: {
      bg: '#f4f4f5', panel: '#ffffff', hover: '#f4f4f6', 'row-on': '#ededf0', float: '#ffffff', tile: '#f7f7f8',
      fg: '#171717', muted: '#525258', faint: '#66666d',
      line: '#e4e4e7', 'line-soft': '#ebebf0', 'inner-line': '#ededf0', 'row-line': '#f3f3f5', 'field-line': '#dcdce0',
      seg: '#ededf0', 'seg-on': '#ffffff',
      accent: '#005ec4', 'link-fg': '#004ea8', 'link-bg': '#e8f1fc', 'peek-ring': 'rgba(0, 94, 196, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#66666d', warn: '#8a5300', 'warn-bg': '#fbf1e0',
    },
    dark: {
      bg: '#0b0c0e', panel: '#131518', hover: '#1b1e23', 'row-on': '#242830', float: '#191c21', tile: '#181b20',
      fg: '#f3f4f6', muted: '#a7acb5', faint: '#9096a1',
      line: '#24272d', 'line-soft': '#22252b', 'inner-line': '#1e2126', 'row-line': '#1a1d22', 'field-line': '#2c3038',
      seg: '#0b0c0e', 'seg-on': '#252930',
      accent: '#57c1ff', 'link-fg': '#83d2ff', 'link-bg': '#172736', 'peek-ring': 'rgba(87, 193, 255, .14)',
      up: '#f45c61', down: '#36c280', flat: '#9ca2ad', warn: '#e5b646', 'warn-bg': '#33280f',
    },
  },
  {
    id: 'apple-coinbase',
    label: 'Apple × Coinbase 机构清晰蓝',
    shortLabel: '机构清晰蓝',
    source: 'awesome-design-md/apple + awesome-design-md/coinbase',
    summary: 'Apple 羊皮白底 #f5f5f7 与 Coinbase 机构暗炭 #0a0b0d，搭配单一高辨识机构蓝（浅 #0052d9 / 深 #5ea0ff），层级靠表面明度阶梯而非重阴影。',
    accentDiscipline: '标准机构金融蓝：与红涨绿跌色相完全隔离，选中行极轻冷灰蓝不抢数字。',
    light: {
      bg: '#f5f5f7', panel: '#ffffff', hover: '#eff1f5', 'row-on': '#e7edf8', float: '#ffffff', tile: '#f7f8fa',
      fg: '#0a0b0d', muted: '#505664', faint: '#636a78',
      line: '#dfe2e8', 'line-soft': '#e8ebf0', 'inner-line': '#ebeef3', 'row-line': '#f2f4f8', 'field-line': '#d7dbe3',
      seg: '#eceef2', 'seg-on': '#ffffff',
      accent: '#0052d9', 'link-fg': '#0043b8', 'link-bg': '#e7effd', 'peek-ring': 'rgba(0, 82, 217, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#636a78', warn: '#8a5300', 'warn-bg': '#fbf1e0',
    },
    dark: {
      bg: '#0a0b0d', panel: '#15171c', hover: '#1d2027', 'row-on': '#1f2736', float: '#1b1e24', tile: '#1a1d23',
      fg: '#f3f4f6', muted: '#a5abb8', faint: '#8e95a3',
      line: '#252932', 'line-soft': '#22262e', 'inner-line': '#1f232b', 'row-line': '#1b1e25', 'field-line': '#2d323d',
      seg: '#0a0b0d', 'seg-on': '#252a33',
      accent: '#63a4ff', 'link-fg': '#8cbeff', 'link-bg': '#19263c', 'peek-ring': 'rgba(99, 164, 255, .14)',
      up: '#f45c61', down: '#36c280', flat: '#9ba2b0', warn: '#e5b646', 'warn-bg': '#33280f',
    },
  },
  {
    id: 'binance-desk',
    label: 'Binance 交易台（暖金×深炭）',
    shortLabel: '交易台暖金',
    source: 'awesome-design-md/binance（浅色按 WCAG AA 压深标定）',
    summary: '专业交易台经典秩序：深炭蓝灰底 #0b0e11 / #161a20 配 Binance 金 #f0b90b；浅色版以深琥珀金 #855e00 保证白底 ≥ 4.5:1，红绿绝对专用涨跌。',
    accentDiscipline: '深色盯盘最具交易台质感；暖金主强调与红/绿天然三角隔离，零紫零蓝。',
    light: {
      bg: '#f4f4f2', panel: '#ffffff', hover: '#f5f6f7', 'row-on': '#f3efe4', float: '#ffffff', tile: '#f7f7f5',
      fg: '#181a20', muted: '#535a66', faint: '#626976',
      line: '#e3e5e8', 'line-soft': '#eceef0', 'inner-line': '#edeef1', 'row-line': '#f3f4f6', 'field-line': '#d8dce0',
      seg: '#eceef0', 'seg-on': '#ffffff',
      accent: '#855e00', 'link-fg': '#704f00', 'link-bg': '#f6efd6', 'peek-ring': 'rgba(133, 94, 0, .10)',
      up: '#c92a32', down: '#0d7a4a', flat: '#626976', warn: '#9a4d00', 'warn-bg': '#fcede0',
    },
    dark: {
      bg: '#0b0e11', panel: '#161a20', hover: '#1d2228', 'row-on': '#242931', float: '#1c2128', tile: '#1b2026',
      fg: '#eaecef', muted: '#a7afb9', faint: '#919aa6',
      line: '#2b3139', 'line-soft': '#262c34', 'inner-line': '#232830', 'row-line': '#1e2229', 'field-line': '#343b45',
      seg: '#0b0e11', 'seg-on': '#2b3139',
      accent: '#f0b90b', 'link-fg': '#fcd535', 'link-bg': '#2f2713', 'peek-ring': 'rgba(240, 185, 11, .14)',
      up: '#f56267', down: '#36c280', flat: '#9fa8b4', warn: '#f2994a', 'warn-bg': '#352312',
    },
  },
] as const

export function presetById(id: string | null | undefined): ThemePreset {
  return THEME_PRESETS.find(p => p.id === id) ?? THEME_PRESETS[0]
}

// ── WCAG 2.x 相对亮度与对比度（与 v3方向/shots/contrast-v3a.py 同公式） ──

function relativeLuminance(hex: string): number {
  const m = /^#([0-9a-f]{6})$/i.exec(hex.trim())
  if (!m) return 0
  const n = parseInt(m[1], 16)
  const channels = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map(v => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
}

export function contrastRatio(hexA: string, hexB: string): number {
  const la = relativeLuminance(hexA)
  const lb = relativeLuminance(hexB)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

export interface ContrastFailure {
  fg: string
  bg: string
  ratio: number
}

export interface ContrastReport {
  total: number
  minRatio: number
  minPair: string
  failures: ContrastFailure[]
  pass: boolean
}

const AUDIT_TEXT_KEYS = ['fg', 'muted', 'faint', 'up', 'down', 'flat', 'accent', 'warn'] as const
const AUDIT_BG_KEYS = ['bg', 'panel', 'hover', 'row-on', 'float'] as const

export function auditTokensContrast(t: PaletteTokens): ContrastReport {
  const failures: ContrastFailure[] = []
  let total = 0
  let minRatio = Infinity
  let minPair = ''

  const check = (fgKey: string, bgKey: string, fgHex: string, bgHex: string) => {
    const r = contrastRatio(fgHex, bgHex)
    total += 1
    if (r < minRatio) {
      minRatio = r
      minPair = `${fgKey} / ${bgKey}`
    }
    if (r < 4.5) {
      failures.push({fg: fgKey, bg: bgKey, ratio: Math.round(r * 100) / 100})
    }
  }

  for (const bg of AUDIT_BG_KEYS) {
    for (const fg of AUDIT_TEXT_KEYS) {
      check(fg, bg, t[fg], t[bg])
    }
  }
  check('warn', 'warn-bg', t.warn, t['warn-bg'])
  check('link-fg', 'link-bg', t['link-fg'], t['link-bg'])

  return {
    total,
    minRatio: Math.round(minRatio * 100) / 100,
    minPair,
    failures,
    pass: failures.length === 0,
  }
}

/** 仅在样板台运行时，把当前选定标尺覆写到 <html> 内联变量；切回 v3-baseline 时完全清除。 */
export function applyWorkbenchPreset(presetId: ThemePresetId, mode: 'light' | 'dark', quietChrome: boolean): () => void {
  if (typeof document === 'undefined') return () => {}
  const el = document.documentElement
  const preset = presetById(presetId)
  const tokens = mode === 'dark' ? preset.dark : preset.light
  const keys = Object.keys(tokens) as (keyof PaletteTokens)[]

  if (presetId === 'v3-baseline') {
    for (const k of keys) el.style.removeProperty(`--${k}`)
    el.style.removeProperty('--red')
    el.style.removeProperty('--green')
  } else {
    for (const k of keys) el.style.setProperty(`--${k}`, tokens[k])
    el.style.setProperty('--red', tokens.up)
    el.style.setProperty('--green', tokens.down)
  }

  if (quietChrome) el.dataset.wbQuiet = '1'
  else delete el.dataset.wbQuiet

  return () => {
    for (const k of keys) el.style.removeProperty(`--${k}`)
    el.style.removeProperty('--red')
    el.style.removeProperty('--green')
    delete el.dataset.wbQuiet
  }
}
