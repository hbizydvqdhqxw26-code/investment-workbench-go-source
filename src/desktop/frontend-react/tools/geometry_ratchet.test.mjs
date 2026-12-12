import assert from 'node:assert/strict'
import {spawnSync} from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import {test} from 'node:test'
import {checkGeometryRatchet, scanGeometryRatchet} from './geometry_ratchet.mjs'

const OBSERVER = 'new ResizeObserver(callback)\n'
const RECT = 'element.getBoundingClientRect()\n'
const VIEWPORT = 'window.innerWidth + window.innerHeight\n'
const RAW_Z_INDEX = 'const classes = "z-[999]"\n'
const RESIZE_RULE = 'no-panel-resize-observer'
const Z_INDEX_RULE = 'no-raw-z-index'

function fixture(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'geometry-ratchet-'))
  t.after(() => fs.rmSync(root, {recursive: true, force: true}))
  const srcDir = path.join(root, 'src')
  const toolsDir = path.join(root, 'tools')
  fs.mkdirSync(srcDir)
  fs.mkdirSync(toolsDir)
  const baselinePath = path.join(toolsDir, 'geometry_ratchet_baseline.json')

  return {
    srcDir,
    baselinePath,
    writeSource(file, source) {
      const destination = path.join(srcDir, file)
      fs.mkdirSync(path.dirname(destination), {recursive: true})
      fs.writeFileSync(destination, source)
    },
    writeBaseline(baseline) {
      fs.writeFileSync(baselinePath, JSON.stringify(baseline))
    },
    runCLI(...args) {
      const cli = path.join(toolsDir, 'geometry_ratchet.mjs')
      fs.copyFileSync(new URL('./geometry_ratchet.mjs', import.meta.url), cli)
      const result = spawnSync(process.execPath, [cli, ...args], {cwd: root, encoding: 'utf8'})
      assert.ifError(result.error)
      return result
    },
  }
}

test('an unlisted file has a zero ceiling for ResizeObserver and raw z-index', t => {
  const repo = fixture(t)
  repo.writeBaseline({})
  repo.writeSource('panels/nested/addition.jsx', OBSERVER + RAW_Z_INDEX)

  const {regressions, shrinkable, ruleTotals} = checkGeometryRatchet(repo)
  assert.deepEqual(regressions, [
    RESIZE_RULE + ' | panels/nested/addition.jsx: 1 > baseline 0',
    Z_INDEX_RULE + ' | panels/nested/addition.jsx: 1 > baseline 0',
  ])
  assert.deepEqual(shrinkable, [])
  assert.equal(ruleTotals[RESIZE_RULE], 1)
  assert.equal(ruleTotals[Z_INDEX_RULE], 1)

  const result = repo.runCLI()
  assert.equal(result.status, 1)
  for (const regression of regressions) assert.ok(result.stderr.includes(regression))
})

test('reducing debt in one file cannot offset a regression in another', t => {
  const repo = fixture(t)
  repo.writeBaseline({[RESIZE_RULE]: {'panels/a.ts': 2}})
  repo.writeSource('panels/a.ts', OBSERVER)
  repo.writeSource('panels/b.ts', OBSERVER)

  const {regressions, shrinkable, ruleTotals} = checkGeometryRatchet(repo)
  assert.equal(ruleTotals[RESIZE_RULE], 2)
  assert.deepEqual(regressions, [RESIZE_RULE + ' | panels/b.ts: 1 > baseline 0'])
  assert.deepEqual(shrinkable, [RESIZE_RULE + ' | panels/a.ts: 2 -> 1'])

  const baseline = fs.readFileSync(repo.baselinePath, 'utf8')
  const result = repo.runCLI('--shrink')
  assert.equal(result.status, 1)
  assert.ok(result.stderr.includes(regressions[0]))
  assert.equal(fs.readFileSync(repo.baselinePath, 'utf8'), baseline)
})

test('host exceptions are exact, rule-specific paths', t => {
  const repo = fixture(t)
  for (const file of [
    'views/EChartsHost.tsx', 'ui/ScrollArea.tsx', 'canvas/Canvas.tsx',
    'canvas/StageHost.tsx', 'canvas/PanelFrame.tsx',
  ]) {
    repo.writeSource(file, OBSERVER)
  }
  repo.writeSource('ui/FloatingSurface.tsx', RECT + VIEWPORT + OBSERVER)
  repo.writeSource('views/nested/EChartsHost.tsx', OBSERVER)

  const counts = scanGeometryRatchet(repo.srcDir)
  assert.deepEqual(counts[RESIZE_RULE], {'ui/FloatingSurface.tsx': 1, 'views/nested/EChartsHost.tsx': 1})
  assert.deepEqual(counts['no-panel-bcr'], {})
  assert.deepEqual(counts['no-viewport-clamp'], {})
})

test('strips block and pure line comments while preserving URLs and rule-bearing strings', t => {
  const repo = fixture(t)
  repo.writeSource('views/comments.ts', [
    '  // new ResizeObserver(noop)',
    '/* example:',
    '  new ResizeObserver(noop)',
    '*/',
    'const url = "https://example.com/*"; new ResizeObserver(callback)',
    "const closing = '*/'; root.querySelectorAll('table tr')",
    'const htmlClass = "z-[999]"',
    'const template = `https://example.com',
    '// z-[998] inside the template',
    '`',
    'const value = 1 // comment containing /*',
    'new /* actual inline block */ ResizeObserver(callback)',
  ].join('\r\n'))

  const counts = scanGeometryRatchet(repo.srcDir)
  assert.deepEqual(counts[RESIZE_RULE], {'views/comments.ts': 2})
  assert.deepEqual(counts[Z_INDEX_RULE], {'views/comments.ts': 2})
  assert.deepEqual(counts['no-lwc-dom-crawl'], {'views/comments.ts': 1})
})

test('shrink lowers ceilings and drops entries for zero hits or deleted files', t => {
  const repo = fixture(t)
  repo.writeSource('pages/z.ts', OBSERVER.repeat(2))
  repo.writeSource('canvas/c.ts', OBSERVER)
  repo.writeSource('panels/a.ts', OBSERVER)
  const init = repo.runCLI('--init')
  assert.equal(init.status, 0, init.stderr)
  const baseline = JSON.parse(fs.readFileSync(repo.baselinePath, 'utf8'))
  assert.deepEqual(Object.keys(baseline), Object.keys(baseline).sort())
  assert.deepEqual(Object.keys(baseline[RESIZE_RULE]), ['canvas/c.ts', 'pages/z.ts', 'panels/a.ts'])

  repo.writeSource('pages/z.ts', OBSERVER)
  repo.writeSource('panels/a.ts', '')
  fs.unlinkSync(path.join(repo.srcDir, 'canvas/c.ts'))
  const shrink = repo.runCLI('--shrink')
  assert.equal(shrink.status, 0, shrink.stderr)
  assert.match(shrink.stdout, /3 entries reduced or removed/)

  const shrunk = JSON.parse(fs.readFileSync(repo.baselinePath, 'utf8'))
  assert.deepEqual(shrunk[RESIZE_RULE], {'pages/z.ts': 1})
  assert.deepEqual(shrunk, scanGeometryRatchet(repo.srcDir))
  assert.deepEqual(checkGeometryRatchet(repo).shrinkable, [])
  const check = repo.runCLI()
  assert.equal(check.status, 0, check.stderr)
  assert.match(check.stdout, /PASS/)
})

test('scans only the six source trees and skips generated files and tests', t => {
  const repo = fixture(t)
  for (const file of [
    'panels/node_modules/module.ts', 'views/dist/generated.js', 'shell/__tests__/fixture.jsx',
    'canvas/fixture.test.tsx', 'pages/fixture.test.js', 'ui/unsupported.mjs', 'lib/outside.ts',
  ]) {
    repo.writeSource(file, OBSERVER)
  }
  repo.writeSource('pages/Screen.ts', RECT)
  repo.writeSource('shell/screen.js', VIEWPORT)
  repo.writeSource('ui/Layer.tsx', 'const style = {zIndex: 100}\n')

  const counts = scanGeometryRatchet(repo.srcDir)
  assert.deepEqual(counts[RESIZE_RULE], {})
  assert.deepEqual(counts['no-panel-bcr'], {'pages/Screen.ts': 1})
  assert.deepEqual(counts['no-viewport-clamp'], {'shell/screen.js': 2})
  assert.deepEqual(counts[Z_INDEX_RULE], {'ui/Layer.tsx': 1})
})
