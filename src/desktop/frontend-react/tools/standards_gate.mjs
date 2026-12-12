import fs from 'node:fs'
import path from 'node:path'
import {fileURLToPath} from 'node:url'
import {checkGeometryRatchet} from './geometry_ratchet.mjs'

// 观澜前端工程与视觉标尺自动化门禁（npm run check:standards / npm test）：
//  把反复出现的视觉、组件、Hook 安全与注释问题固化为可量化检查，替代口头规范。

const HERE = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.resolve(HERE, '..')
const SRC = path.join(ROOT, 'src')

const REPORT_MODE = process.argv.includes('--report')

// ── 工具函数 ──

function walk(dir, exts, out = []) {
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) walk(full, exts, out)
    else if (exts.includes(path.extname(entry.name))) out.push(full)
  }
  return out
}

function rel(full) {
  return path.relative(SRC, full).replace(/\\/g, '/')
}

// ── Gate 1：theme.css 实时 WCAG 2.x 4.5:1 对比度门禁 ──

function parseThemeVars(cssText) {
  const lightMatch = /:root\s*\{([\s\S]*?)\n\}/.exec(cssText)
  const darkMatch = /\[data-theme="dark"\]\s*\{([\s\S]*?)\n\}/.exec(cssText)
  const extract = block => {
    const map = {}
    if (!block) return map
    for (const m of block.matchAll(/--([a-z0-9-]+)\s*:\s*([^;]+);/gi)) {
      map[m[1].trim()] = m[2].trim()
    }
    // 解析一层 var(--xxx) 引用（例如 --up: var(--red)）
    for (const [k, v] of Object.entries(map)) {
      const vm = /^var\(--([a-z0-9-]+)\)$/i.exec(v)
      if (vm && map[vm[1]]) map[k] = map[vm[1]]
    }
    return map
  }
  const light = extract(lightMatch?.[1])
  const dark = {...light, ...extract(darkMatch?.[1])}
  // 深色下 --up/--down 继承 :root 映射，需要重新解引用深色 --red/--green
  if (dark.red) dark.up = dark.red
  if (dark.green) dark.down = dark.green
  return {light, dark}
}

function lum(hex) {
  const m = /^#([0-9a-f]{6})$/i.exec(hex.trim())
  if (!m) return null
  const n = parseInt(m[1], 16)
  const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map(v => {
    const s = v / 255
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a, b) {
  const la = lum(a)
  const lb = lum(b)
  if (la == null || lb == null) return 0
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

function checkThemeContrast() {
  const css = fs.readFileSync(path.join(SRC, 'styles/theme.css'), 'utf8')
  const {light, dark} = parseThemeVars(css)
  const texts = ['fg', 'muted', 'faint', 'up', 'down', 'flat', 'accent', 'warn']
  const bgs = ['bg', 'panel', 'hover', 'row-on', 'float']
  const failures = []
  let total = 0
  const mins = {}

  for (const [mode, t] of [['light', light], ['dark', dark]]) {
    let minR = Infinity
    let minPair = ''
    const testPair = (fgKey, bgKey) => {
      total += 1
      const r = contrast(t[fgKey] ?? '', t[bgKey] ?? '')
      if (r < minR) { minR = r; minPair = `${fgKey}/${bgKey}` }
      if (r < 4.5) failures.push(`${mode} ${fgKey}(${t[fgKey]})/${bgKey}(${t[bgKey]}) = ${r.toFixed(2)}`)
    }
    for (const bg of bgs) for (const fg of texts) testPair(fg, bg)
    testPair('warn', 'warn-bg')
    testPair('link-fg', 'link-bg')
    // WCAG 1.4.11 非文本 UI 对比度（>= 3.0:1）：选中 2px 强调指示 --accent 对面板底与选中底必须清晰可辨
    for (const bgKey of ['panel', 'row-on']) {
      total += 1
      const r = contrast(t['accent'] ?? '', t[bgKey] ?? '')
      if (r < 3.0) failures.push(`${mode} accent(${t['accent']})/${bgKey}(${t[bgKey]}) = ${r.toFixed(2)} (<3.0)`)
    }
    mins[mode] = `${minR.toFixed(2)}:1 (${minPair})`
  }
  return {total, mins, failures}
}

// ── Gate 2：主题既有配色之外，禁止新增默认靛紫 ──

const BANNED_PURPLE_RE = /(?:#4f46e5|#8b85ff|#6366f1|#4338ca|#f1f1fd|#23233a|#eeeefc|#25243f|#bdb9ff|#a855f7|\b(?:purple|violet|indigo|fuchsia)-\d{2,3}\b)/gi
const PURPLE_ALLOWLIST = new Set([])
// 正式浅色/深色主题和图表兜底的现役色值。每条声明只允许出现一次。
const EXISTING_PURPLE_THEME_VALUES = {
  'styles/theme.css': [
    '--row-on: #f1f1fd;',
    '--accent: #4f46e5;',
    '--link-fg: #4338ca;',
    '--link-bg: #eeeefc;',
    '--row-on: #23233a;',
    '--accent: #8b85ff;',
    '--link-fg: #bdb9ff;',
    '--link-bg: #25243f;',
  ],
  'lib/chartTheme.ts': ["accent: read('--accent', dark ? '#8b85ff' : '#4f46e5'),"],
}

function checkNoPurple(files) {
  const hits = []
  for (const file of files) {
    const r = rel(file)
    if (PURPLE_ALLOWLIST.has(r) || r.endsWith('.test.mjs')) continue
    const existing = new Set(EXISTING_PURPLE_THEME_VALUES[r])
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
    lines.forEach((line, idx) => {
      const m = line.match(BANNED_PURPLE_RE)
      if (m && !existing.delete(line.trim())) hits.push(`${r}:${idx + 1} (${m.join(', ')})`)
    })
  }
  return hits
}

// ── Gate 3：React Hook 顺序静态守卫（防条件 return 后调 Hook 触发 React #310） ──

const HOOK_CALL_RE = /\b(useState|useEffect|useLayoutEffect|useMemo|useCallback|useRef|useStore)\s*(?:<[^>]*>)?\s*\(/

function checkHookOrder(tsxFiles) {
  const hits = []
  for (const file of tsxFiles) {
    const r = rel(file)
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
    let fnName = null
    let fnIndent = -1
    let braceDepth = 0
    let earlyReturnSeen = false

    for (let i = 0; i < lines.length; i++) {
      const line = lines[i]
      const trimmed = line.trim()
      if (!trimmed || trimmed.startsWith('//') || trimmed.startsWith('*')) continue

      const fnMatch = /^(\s*)(?:export\s+)?function\s+([A-Z][A-Za-z0-9_]*)\s*\(/.exec(line)
      if (fnMatch && braceDepth === 0) {
        fnName = fnMatch[2]
        fnIndent = fnMatch[1].length
        earlyReturnSeen = false
      }

      if (fnName) {
        // 仅检查组件顶层（depth === 1）的条件 early return 与其后的顶层 Hook 调用
        if (braceDepth === 1 && /^if\s*\([^)]*\)\s*return\b/.test(trimmed)) {
          earlyReturnSeen = true
        }
        if (braceDepth === 1 && earlyReturnSeen && HOOK_CALL_RE.test(trimmed)) {
          hits.push(`${r}:${i + 1} (${fnName} 在提前 return 后调用 Hook: ${trimmed.slice(0, 60)})`)
        }
      }

      // 粗略追踪花括号层级（忽略字符串字面量内的简单括号即可满足组件顶层守卫）
      const opens = (line.match(/\{/g) ?? []).length
      const closes = (line.match(/\}/g) ?? []).length
      braceDepth = Math.max(0, braceDepth + opens - closes)
      if (fnName && braceDepth === 0 && closes > 0 && line.search(/\S/) <= fnIndent) {
        fnName = null
        earlyReturnSeen = false
      }
    }
  }
  return hits
}

// ── Gate 4：组件原语收口棘轮（只降不升） ──

const RATCHET_CEILINGS = {
  rawSelect: 19,        // 原生 <select>（须逐步迁到 ui/SelectMenu，只降不升）
  rawPanelError: 3,     // 旧 PanelError（仅剩 Ladder/News/Review 3 处，只降不升）
  opaqueComments: 579,  // 依赖聊天上下文/内部派单号的注释（冻结当前基线，只降不升）
}

const OPAQUE_COMMENT_RE = /用户\s*20\d{2}-\d{2}-\d{2}\s*原话|\bR-WB-\d+\b|\bWB-[A-Z0-9]+-[A-Z0-9-]+\b|复盘版.*搬运|\bFR-\d{2}\b|\bC0[1-9]\b/

function checkRatchets(files) {
  const rawSelect = []
  const rawPanelError = []
  const opaqueByFile = new Map()
  let opaqueTotal = 0

  for (const file of files) {
    const r = rel(file)
    if (r.endsWith('.test.mjs')) continue
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
    let fileOpaque = 0
    lines.forEach((line, idx) => {
      const trimmed = line.trim()
      const isLineComment = trimmed.startsWith('//') || trimmed.startsWith('/*') || trimmed.startsWith('*') || trimmed.startsWith('{/*')
      if (r.endsWith('.tsx') && !isLineComment) {
        if (/<select\b/.test(line)) rawSelect.push(`${r}:${idx + 1}`)
        if (/<PanelError\b/.test(line)) rawPanelError.push(`${r}:${idx + 1}`)
      }
      const isComment = isLineComment || line.includes('// ') || line.includes('{/*')
      if (isComment && OPAQUE_COMMENT_RE.test(line)) {
        opaqueTotal += 1
        fileOpaque += 1
      }
    })
    if (fileOpaque > 0) opaqueByFile.set(r, fileOpaque)
  }

  return {rawSelect, rawPanelError, opaqueTotal, opaqueByFile}
}

// ── Gate 6：语义 Token 完整性 & 视觉规范页与 theme.css 单一真源同步 ──

const INVALID_SEMANTIC_CLASS_RE = /\b(?:bg|text|border|ring)-(?:accent-bg|warn-fg|up-fg|down-fg|row-on-bg|sel-bg)\b/g

function checkSemanticTokenIntegrity(files) {
  const css = fs.readFileSync(path.join(SRC, 'styles/theme.css'), 'utf8')
  const {light, dark} = parseThemeVars(css)
  const hits = []

  // 6a. 拦截常见幻觉类名（如 bg-accent-bg），防止渲染成静默透明
  for (const file of files) {
    const r = rel(file)
    if (r.endsWith('.test.mjs')) continue
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
    lines.forEach((line, idx) => {
      const m = line.match(INVALID_SEMANTIC_CLASS_RE)
      if (m) hits.push(`${r}:${idx + 1} 未定义语义类 (${m.join(', ')})`)
    })
  }

  // 6b. /component-examples.html (ShowcaseFoundations.tsx) 引用的全部颜色/表面 token 必须在浅/深 theme.css 存在
  const sfPath = path.join(SRC, 'pages/showcase/ShowcaseFoundations.tsx')
  if (fs.existsSync(sfPath)) {
    const sf = fs.readFileSync(sfPath, 'utf8')
    for (const m of sf.matchAll(/(?:background|foreground):\s*'([a-z0-9-]+)'/g)) {
      const tok = m[1]
      if (!light[tok] || !dark[tok]) {
        hits.push(`ShowcaseFoundations.tsx 引用了未定义 token: --${tok}`)
      }
    }
    for (const m of sf.matchAll(/token:\s*'--([a-z0-9-]+)'/g)) {
      const tok = m[1]
      if (!light[tok] && !dark[tok]) {
        hits.push(`ShowcaseFoundations.tsx 引用了未定义表面 token: --${tok}`)
      }
    }
    // 防止规范页文案退回「选中与引用」混用旧口径
    if (/选中与引用|已引用\s*·\s*选中行/.test(sf)) {
      hits.push('ShowcaseFoundations.tsx 仍把「选中」与「引用」混为一类，与 DESIGN.md 语义契约冲突')
    }
    if (!sf.includes('选中 / 当前联动标的')) {
      hits.push('ShowcaseFoundations.tsx 缺少「选中 / 当前联动标的」独立语义通道说明')
    }
  }

  return hits
}

// ── Gate 7：视觉语义与容器自适应硬守卫（把 DESIGN.md 与 /component-examples.html 做成可执行脚本）──

const VIEWPORT_BP_RE = /\b(?:sm|md|lg|xl|2xl):/g
const BROKEN_POINTER_FMT_RE = /axisPointers\([^)]*typeof\s+\w+\s*===\s*['"]number['"]/

export function checkVisualSpecContract(files, srcDir = SRC) {
  const hits = []
  for (const file of files) {
    const r = path.relative(srcDir, file).replace(/\\/g, '/')
    if (r.endsWith('.test.mjs')) continue
    const lines = fs.readFileSync(file, 'utf8').split(/\r?\n/)
    const isShowcasePanel = r.startsWith('pages/showcase/marketP1/') || r.startsWith('pages/showcase/monitorP2/')
    const isDoDont = r === 'pages/showcase/ShowcaseDoDont.tsx'
    const hasCaptionFloor = isShowcasePanel || r.startsWith('views/') || r.startsWith('panels/')
    const source = lines.join('\n')
    // Exempt the exact element, never its neighbours or an entire file.
    const captionLines = source.replace(/<span\b(?:(?!<span\b|<\/span>)[\s\S])*<\/span>/g, span => {
      const body = />\s*([\s\S]*?)\s*<\/span>$/.exec(span)?.[1]
      const arrow = /^(?:[▲▼]|\{[^{}?]+\?\s*['"]▲['"]\s*:\s*['"]▼['"]\})$/.test(body ?? '')
      const magnet = r === 'panels/superchartShowroom/DrawingLeftRail.tsx' && body === "{magnetMode === 'strong' ? '强' : '弱'}"
      const badge = r === 'panels/superchartShowroom/RightDrawer.tsx' && body === "{btn.badge > 99 ? '99' : btn.badge}"
      return arrow || magnet || badge ? span.replace(/\btext-\[(?:8|9|9\.5)px\]/g, token => ' '.repeat(token.length)) : span
    }).split('\n')

    lines.forEach((line, idx) => {
      const trimmed = line.trim()
      if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) return

      // 7a. 十字准星轴标禁止吃强调色 p.accent（必须炭灰白字）
      if (/label:\s*\{[^}]*backgroundColor:\s*p\.accent\b/.test(line)) {
        hits.push(`${r}:${idx + 1} [7a] 十字准星轴标禁止使用 p.accent（须用中性炭灰底白字）`)
      }

      // 7b. 选中行禁止侧边彩柱或重彩叠底（须用纯中性 --row-on + 1px --sel-line；TopBar 标签拖拽插入线与 Do/Don't 反例卡除外）
      if (!isDoDont && r !== 'shell/TopBar.tsx' && (/shadow-\[inset_[23]px_0_0_var\(--accent\)\]/.test(line) || /ring-sel-ring|var\(--sel-ring\)/.test(line))) {
        hits.push(`${r}:${idx + 1} [7b] 选中行禁止侧边彩柱或粗黑框（须用纯中性 --row-on + 1px --sel-line）`)
      }

      // 7c. ECharts axisPointers 禁止手写 typeof v === 'number'（会因 {value} 对象导致空黑块）
      if (BROKEN_POINTER_FMT_RE.test(line)) {
        hits.push(`${r}:${idx + 1} [7c] axisPointers 禁止手写 typeof===number（须用 fmtPricePointer/fmtPctPointer）`)
      }

      // 7d. P1/P2 保持容器断点；文字底线扩至所有 views / panels。
      if (isShowcasePanel) {
        const bps = line.match(VIEWPORT_BP_RE)
        if (bps) hits.push(`${r}:${idx + 1} [7d] 面板内禁止视口断点 (${bps.join(', ')})，须改用 @container`)
      }
      if (hasCaptionFloor && /\btext-\[(?:8|9|9\.5)px\]/.test(captionLines[idx])) {
        hits.push(`${r}:${idx + 1} [7d] 禁止新增 <10px 微字（caption-floor 规范）`)
      }
    })
  }
  return hits
}

// ── 执行汇总 ──

export function runStandardsGate() {
  const allFiles = walk(SRC, ['.ts', '.tsx', '.css'])
  const tsxFiles = allFiles.filter(f => f.endsWith('.tsx'))

  const g1 = checkThemeContrast()
  const g2 = checkNoPurple(allFiles)
  const g3 = checkHookOrder(tsxFiles)
  const g4 = checkRatchets(allFiles)
  const g6 = checkSemanticTokenIntegrity(allFiles)
  const g7 = checkVisualSpecContract(allFiles)
  const g8 = checkGeometryRatchet({
    srcDir: SRC,
    baselinePath: path.join(HERE, 'geometry_ratchet_baseline.json'),
  })

  const errors = []
  if (g1.failures.length) errors.push(`Gate 1 (WCAG 4.5:1 / UI 3.0:1) 失败: ${g1.failures.join('; ')}`)
  if (g2.length) errors.push(`Gate 2 (禁止 AI 靛紫) 发现 ${g2.length} 处: ${g2.slice(0, 8).join(', ')}`)
  if (g3.length) errors.push(`Gate 3 (React Hook 顺序) 发现 ${g3.length} 处: ${g3.join('; ')}`)
  if (g4.rawSelect.length > RATCHET_CEILINGS.rawSelect) {
    errors.push(`Gate 4a (原生 <select> 棘轮) 新增违规: ${g4.rawSelect.length} > 上限 ${RATCHET_CEILINGS.rawSelect}`)
  }
  if (g4.rawPanelError.length > RATCHET_CEILINGS.rawPanelError) {
    errors.push(`Gate 4b (旧 PanelError 棘轮) 新增违规: ${g4.rawPanelError.length} > 上限 ${RATCHET_CEILINGS.rawPanelError}`)
  }
  if (g4.opaqueTotal > RATCHET_CEILINGS.opaqueComments) {
    errors.push(`Gate 5 (上下文依赖注释棘轮) 新增违规: ${g4.opaqueTotal} > 上限 ${RATCHET_CEILINGS.opaqueComments}`)
  }
  if (g6.length) errors.push(`Gate 6 (语义 Token 与规范页同步) 发现 ${g6.length} 处: ${g6.slice(0, 8).join('; ')}`)
  if (g7.length) errors.push(`Gate 7 (视觉语义与容器规范硬守卫) 发现 ${g7.length} 处: ${g7.slice(0, 8).join('; ')}`)

  for (const regression of g8.regressions) errors.push('Gate 8 ' + regression)

  return {g1, g2, g3, g4, g6, g7, g8, errors}
}

if (process.argv[1] && path.resolve(process.argv[1]) === path.resolve(fileURLToPath(import.meta.url))) {
  const {g1, g2, g3, g4, g6, g7, g8, errors} = runStandardsGate()
  console.log(`[Gate 1] theme.css WCAG AA + UI框: ${g1.total} 组对比度 (light min ${g1.mins.light}, dark min ${g1.mins.dark}) => ${g1.failures.length === 0 ? 'PASS' : 'FAIL'}`)
  console.log(`[Gate 2] 禁止默认靛紫/紫色类: ${g2.length} 处 => ${g2.length === 0 ? 'PASS' : 'FAIL'}`)
  console.log(`[Gate 3] React Hook 顺序守卫: ${g3.length} 处 => ${g3.length === 0 ? 'PASS' : 'FAIL'}`)
  console.log(`[Gate 4] 组件原语棘轮: <select> ${g4.rawSelect.length}/${RATCHET_CEILINGS.rawSelect}, <PanelError> ${g4.rawPanelError.length}/${RATCHET_CEILINGS.rawPanelError}`)
  console.log(`[Gate 5] 依赖上下文注释棘轮: ${g4.opaqueTotal}/${RATCHET_CEILINGS.opaqueComments} (波及 ${g4.opaqueByFile.size} 文件)`)
  console.log(`[Gate 6] 语义 Token 与规范页同步: ${g6.length} 处 => ${g6.length === 0 ? 'PASS' : 'FAIL'}`)
  console.log(`[Gate 7] 视觉语义与容器规范守卫: ${g7.length} 处 => ${g7.length === 0 ? 'PASS' : 'FAIL'}`)

  const {regressions, shrinkable} = g8
  console.log(`[Gate 8] 几何与层级逐文件硬棘轮: ${regressions.length} 处回归 => ${regressions.length === 0 ? 'PASS' : 'FAIL'}`)
  if (!regressions.length && shrinkable.length) {
    console.log(`可运行 npm run ratchet:shrink 收紧 ${shrinkable.length} 项`)
    console.log('也可在前端目录直接运行 node tools/geometry_ratchet.mjs --shrink')
  }

  if (REPORT_MODE) {
    console.log('\n--- 待收口原生 <select> ---')
    g4.rawSelect.forEach(s => console.log('  ' + s))
    console.log('\n--- 待收口 <PanelError> ---')
    g4.rawPanelError.forEach(s => console.log('  ' + s))
    console.log('\n--- 上下文依赖注释 Top 15 文件（建议收尾逐文件改写为自解释工程注释）---')
    ;[...g4.opaqueByFile.entries()]
      .sort((a, b) => b[1] - a[1])
      .slice(0, 15)
      .forEach(([f, c]) => console.log(`  ${String(c).padStart(3)}  ${f}`))
  }

  if (errors.length) {
    console.error('\nFAIL 工程与视觉标尺门禁未通过:')
    errors.forEach(e => console.error('  - ' + e))
    process.exit(1)
  }
  console.log('\nPASS 全部工程与视觉标尺门禁通过')
}
