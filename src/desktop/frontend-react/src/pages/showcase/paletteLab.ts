export type PaletteId = 'default' | 'mono' | 'warm' | 'teal'

export interface PalettePreset {
  id: PaletteId
  label: string
  short: string
  hint: string
  light: Record<string, string>
  dark: Record<string, string>
}

// 样板台实时色卡实验室（仅作用于样板台 DOM 变量覆写，不改 theme.css 默认基线）：
// 依据 frontend-design/references/deep/product-palettes.md：
//  - 80% 像素由中性灰阶决定，浅/深必须同色温，不混用暖浅配冷深；
//  - A 股已有强红/强绿/琥珀三语义通道，避免第四高彩度色到处乱涂。

export const PALETTE_PRESETS: readonly PalettePreset[] = [
  {
    id: 'default',
    label: '标准基线（TradingView 语义分工）',
    short: '标准基线',
    hint: '悬停纯灰 · 选中高对比中性描边框（不垫彩色底）· 涨跌红绿 · 警示琥珀 · 链接/进度强调克制冷蓝',
    light: {},
    dark: {},
  },
  {
    id: 'mono',
    label: '1. 纯灰无彩（R=G=B 零偏色）',
    short: '纯灰无彩',
    hint: 'R=G=B 纯中性黑灰与纯白灰，彻底取消第四彩色强调，只留红绿琥珀表达行情',
    light: {
      '--bg': '#f2f2f2',
      '--panel': '#ffffff',
      '--hover': '#f5f5f5',
      '--row-on': '#eaeaea',
      '--fg': '#181818',
      '--muted': '#595959',
      '--faint': '#666666',
      '--accent': '#262626',
      '--link-fg': '#222222',
      '--link-bg': '#ebebeb',
      '--line': '#e3e3e3',
      '--line-soft': '#eaeaea',
      '--inner-line': '#ececec',
      '--row-line': '#f2f2f2',
      '--field': '#ffffff',
      '--field-line': '#dcdcdc',
      '--seg': '#ececec',
      '--seg-on': '#ffffff',
      '--tile': '#f6f6f6',
      '--float': '#ffffff',
      '--me': '#efefef',
      '--kbd': '#f0f0f0',
      '--btn': '#181818',
      '--btn-fg': '#ffffff',
      '--warn': '#8c5500',
      '--warn-bg': '#f9f2e6',
      '--peek-ring': 'rgba(24, 24, 24, .14)',
    },
    dark: {
      '--bg': '#121212',
      '--panel': '#1a1a1a',
      '--hover': '#222222',
      '--row-on': '#242424',
      '--fg': '#ececec',
      '--muted': '#a3a3a3',
      '--faint': '#8c8c8c',
      '--accent': '#d4d4d4',
      '--link-fg': '#e5e5e5',
      '--link-bg': '#282828',
      '--line': '#282828',
      '--line-soft': '#262626',
      '--inner-line': '#242424',
      '--row-line': '#202020',
      '--field': '#1a1a1a',
      '--field-line': '#303030',
      '--seg': '#121212',
      '--seg-on': '#2a2a2a',
      '--tile': '#212121',
      '--float': '#1f1f1f',
      '--me': '#242424',
      '--kbd': '#242424',
      '--btn': '#ececec',
      '--btn-fg': '#121212',
      '--warn': '#e3b341',
      '--warn-bg': '#2f2511',
      '--peek-ring': 'rgba(236, 236, 236, .16)',
    },
  },
  {
    id: 'warm',
    label: '2. 暖石琥珀 Warm Stone',
    short: '暖石琥珀',
    hint: '浅深同暖温（暖宣纸 / 暖炭黑，彻底消蓝），强调色收束到金融经典暖金琥珀',
    light: {
      '--bg': '#f3f0ea',
      '--panel': '#fffefb',
      '--hover': '#f6f2eb',
      '--row-on': '#eee8dd',
      '--fg': '#1f1b16',
      '--muted': '#5c5347',
      '--faint': '#6b6053',
      '--accent': '#8f5708',
      '--link-fg': '#804d06',
      '--link-bg': '#f5ebd9',
      '--line': '#e3dcd0',
      '--line-soft': '#eae4d9',
      '--inner-line': '#ede7dd',
      '--row-line': '#f3eee6',
      '--field': '#fffefb',
      '--field-line': '#dad2c4',
      '--seg': '#ede8df',
      '--seg-on': '#fffefb',
      '--tile': '#f7f4ee',
      '--float': '#fffefb',
      '--me': '#efeae1',
      '--kbd': '#f0ebe2',
      '--btn': '#1f1b16',
      '--btn-fg': '#fffefb',
      '--warn': '#9a4f06',
      '--warn-bg': '#f8eddc',
      '--peek-ring': 'rgba(143, 87, 8, .15)',
    },
    dark: {
      '--bg': '#13110f',
      '--panel': '#1b1815',
      '--hover': '#25201c',
      '--row-on': '#27221c',
      '--fg': '#f0ebe3',
      '--muted': '#aba296',
      '--faint': '#948a7e',
      '--accent': '#e5a542',
      '--link-fg': '#f0bc66',
      '--link-bg': '#2d2314',
      '--line': '#2c2620',
      '--line-soft': '#28231d',
      '--inner-line': '#25201b',
      '--row-line': '#211d18',
      '--field': '#1b1815',
      '--field-line': '#352e27',
      '--seg': '#13110f',
      '--seg-on': '#2e2822',
      '--tile': '#221e1a',
      '--float': '#201c18',
      '--me': '#25201b',
      '--kbd': '#25201b',
      '--btn': '#f0ebe3',
      '--btn-fg': '#13110f',
      '--warn': '#e5a542',
      '--warn-bg': '#312310',
      '--peek-ring': 'rgba(229, 165, 66, .18)',
    },
  },
  {
    id: 'teal',
    label: '3. 青石石墨 Slate-Teal',
    short: '青石石墨',
    hint: '浅深统一微冷石墨灰 + 低饱和青石强调（避开紫与通用蓝，偏仪器感）',
    light: {
      '--bg': '#eff2f2',
      '--panel': '#ffffff',
      '--hover': '#f2f5f5',
      '--row-on': '#e6eff0',
      '--fg': '#151d1e',
      '--muted': '#505f61',
      '--faint': '#5e6e70',
      '--accent': '#0e6b74',
      '--link-fg': '#0b5d66',
      '--link-bg': '#e3f1f2',
      '--line': '#dfe6e6',
      '--line-soft': '#e6ecec',
      '--inner-line': '#e9efef',
      '--row-line': '#f0f4f4',
      '--field': '#ffffff',
      '--field-line': '#d4dede',
      '--seg': '#e9eeee',
      '--seg-on': '#ffffff',
      '--tile': '#f4f7f7',
      '--float': '#ffffff',
      '--me': '#ecf1f1',
      '--kbd': '#edf2f2',
      '--btn': '#151d1e',
      '--btn-fg': '#ffffff',
      '--warn': '#8f5600',
      '--warn-bg': '#fbf2e3',
      '--peek-ring': 'rgba(14, 107, 116, .14)',
    },
    dark: {
      '--bg': '#101415',
      '--panel': '#171c1e',
      '--hover': '#202729',
      '--row-on': '#1e282b',
      '--fg': '#e8efef',
      '--muted': '#9aa9ab',
      '--faint': '#87979a',
      '--accent': '#3fc1cc',
      '--link-fg': '#6cd6df',
      '--link-bg': '#162c30',
      '--line': '#242e30',
      '--line-soft': '#222b2d',
      '--inner-line': '#20282a',
      '--row-line': '#1c2325',
      '--field': '#171c1e',
      '--field-line': '#2d383b',
      '--seg': '#101415',
      '--seg-on': '#263033',
      '--tile': '#1d2426',
      '--float': '#1b2224',
      '--me': '#1f2729',
      '--kbd': '#1f2729',
      '--btn': '#e8efef',
      '--btn-fg': '#101415',
      '--warn': '#e3b341',
      '--warn-bg': '#312710',
      '--peek-ring': 'rgba(63, 193, 204, .18)',
    },
  },
]

const ALL_OVERRIDE_KEYS = Array.from(
  new Set(PALETTE_PRESETS.flatMap(p => [...Object.keys(p.light), ...Object.keys(p.dark)])),
)

export function isPaletteId(v: string | null | undefined): v is PaletteId {
  return v === 'default' || v === 'mono' || v === 'warm' || v === 'teal'
}

/** 将所选试色卡实时写入 documentElement，切回 default 时完整还原 theme.css 原值。 */
export function applyPalettePreset(id: PaletteId, theme: 'light' | 'dark'): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  for (const k of ALL_OVERRIDE_KEYS) {
    root.style.removeProperty(k)
  }
  const preset = PALETTE_PRESETS.find(p => p.id === id)
  const vars = preset ? (theme === 'dark' ? preset.dark : preset.light) : {}
  for (const [k, v] of Object.entries(vars)) {
    root.style.setProperty(k, v)
  }
  root.setAttribute('data-palette', id)
}
