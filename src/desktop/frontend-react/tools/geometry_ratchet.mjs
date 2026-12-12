import fs from 'node:fs'
import path from 'node:path'
import {fileURLToPath} from 'node:url'

const SCAN_ROOTS = ['panels', 'views', 'pages', 'shell', 'canvas', 'ui']
const SKIP_DIRS = new Set(['node_modules', 'dist', '__tests__'])
const SOURCE_EXT = /\.(ts|tsx|js|jsx)$/
const RULES = [
  {
    id: 'no-lwc-dom-crawl',
    pattern: /querySelector(?:All)?\(\s*['"][^'"]*table\s+tr/g,
    allowFiles: [],
  },
  {
    id: 'no-panel-bcr',
    pattern: /\.getBoundingClientRect\s*\(/g,
    allowFiles: ['ui/FloatingSurface.tsx', 'lib/lwcCoordAdapter.ts'],
  },
  {
    id: 'no-panel-resize-observer',
    pattern: /\bnew\s+ResizeObserver\s*\(/g,
    allowFiles: ['views/EChartsHost.tsx', 'ui/ScrollArea.tsx', 'canvas/Canvas.tsx', 'canvas/StageHost.tsx', 'canvas/PanelFrame.tsx'],
  },
  {
    id: 'no-raw-z-index',
    pattern: /\bz-\[\d+\]|\bzIndex\s*:\s*(?:[1-9]\d{2,})\b/g,
    allowFiles: [],
  },
  {
    id: 'no-viewport-clamp',
    pattern: /\bwindow\.(?:innerWidth|innerHeight)\b/g,
    allowFiles: ['ui/FloatingSurface.tsx'],
  },
]

function stripComments(source) {
  // Match literals first: selectors and class strings still need to be scanned.
  // Consume trailing line comments as a unit, so their quotes or /* markers
  // cannot start a token that would consume code on later lines.
  const tokens = /"(?:\\[\s\S]|[^"\\\r\n])*"|'(?:\\[\s\S]|[^'\\\r\n])*'|\x60(?:\\[\s\S]|[^\x60\\])*\x60|(\/\*[\s\S]*?\*\/|^[^\S\r\n]*\/\/[^\r\n]*)|\/\/[^\r\n]*/gm
  return source.replace(tokens, (token, comment) =>
    comment ? comment.replace(/[^\r\n]/g, ' ') : token)
}

function collectFiles(dir, files) {
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    const fullPath = path.join(dir, entry.name)
    if (entry.isDirectory() && !SKIP_DIRS.has(entry.name)) {
      collectFiles(fullPath, files)
    } else if (entry.isFile() && SOURCE_EXT.test(entry.name) && !entry.name.includes('.test.')) {
      files.push(fullPath)
    }
  }
}

export function scanGeometryRatchet(srcDir) {
  const folders = new Set(fs.readdirSync(srcDir))
  const files = []
  for (const root of SCAN_ROOTS) {
    if (folders.has(root)) collectFiles(path.join(srcDir, root), files)
  }

  const counts = Object.fromEntries(RULES.map(({id}) => [id, {}]))
  const relativeFiles = files.map(file => path.relative(srcDir, file).split(path.sep).join('/'))
  for (const file of relativeFiles.sort()) {
    const source = stripComments(fs.readFileSync(path.join(srcDir, file), 'utf8'))
    for (const {id, pattern, allowFiles} of RULES) {
      if (allowFiles.includes(file)) continue
      const count = source.match(pattern)?.length ?? 0
      if (count > 0) counts[id][file] = count
    }
  }
  return counts
}

export function checkGeometryRatchet({srcDir, baselinePath}) {
  const baseline = JSON.parse(fs.readFileSync(baselinePath, 'utf8'))
  const current = scanGeometryRatchet(srcDir)
  const regressions = []
  const shrinkable = []
  const ruleTotals = {}

  for (const {id} of RULES) {
    const counts = current[id]
    const ceilings = baseline[id] ?? {}
    ruleTotals[id] = Object.values(counts).reduce((total, count) => total + count, 0)

    const files = new Set([...Object.keys(counts), ...Object.keys(ceilings)])
    for (const file of [...files].sort()) {
      const count = counts[file] ?? 0
      const ceiling = Object.hasOwn(ceilings, file) ? ceilings[file] : 0
      if (!Number.isSafeInteger(ceiling) || ceiling < 0) {
        throw new Error('[geometry-ratchet] Invalid baseline count: ' + id + ' | ' + file)
      }
      if (count > ceiling) {
        regressions.push(id + ' | ' + file + ': ' + count + ' > baseline ' + ceiling)
      } else if (count < ceiling) {
        shrinkable.push(id + ' | ' + file + ': ' + ceiling + ' -> ' + count)
      }
    }
  }
  return {regressions, shrinkable, current, ruleTotals}
}

function writeBaseline(baselinePath, counts, flag) {
  fs.writeFileSync(baselinePath, JSON.stringify(counts, null, 2) + '\n', {encoding: 'utf8', flag})
}

function main(args) {
  const [mode] = args
  if (args.length > 1 || (mode !== undefined && mode !== '--init' && mode !== '--shrink')) {
    console.error('Usage: node tools/geometry_ratchet.mjs [--init | --shrink]')
    process.exit(1)
  }

  const toolsDir = path.dirname(fileURLToPath(import.meta.url))
  const srcDir = path.join(toolsDir, '..', 'src')
  const baselinePath = path.join(toolsDir, 'geometry_ratchet_baseline.json')

  if (mode === '--init') {
    writeBaseline(baselinePath, scanGeometryRatchet(srcDir), 'wx')
    console.log('[geometry-ratchet] Baseline initialized: ' + baselinePath)
    return
  }

  const {regressions, shrinkable, current} = checkGeometryRatchet({srcDir, baselinePath})
  if (regressions.length) {
    console.error('[geometry-ratchet] FAIL: ' + regressions.length + ' per-file regression(s)\n  ' + regressions.join('\n  '))
    process.exit(1)
  }
  if (mode === '--shrink') {
    writeBaseline(baselinePath, current, 'w')
    console.log('[geometry-ratchet] Baseline tightened: ' + shrinkable.length + ' entries reduced or removed')
    return
  }
  console.log('[geometry-ratchet] PASS: 0 regressions, ' + shrinkable.length + ' shrinkable entries')
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2))
}
