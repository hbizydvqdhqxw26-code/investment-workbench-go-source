import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {dirname, resolve} from 'node:path'
import test from 'node:test'
import {fileURLToPath} from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const srcRoot = resolve(here, '..')

function readSrc(rel) {
  return readFileSync(resolve(srcRoot, rel), 'utf8')
}

test('Canvas and StageHost guard outer PanelMenu against already-handled inner context menus', () => {
  for (const rel of ['canvas/Canvas.tsx', 'canvas/StageHost.tsx']) {
    const code = readSrc(rel)
    const idx = code.indexOf('onContextMenu={e => {')
    assert.ok(idx >= 0, `${rel} should register container onContextMenu`)
    const body = code.slice(idx, idx + 420)
    assert.match(body, /if\s*\(\s*e\.defaultPrevented\s*\)\s*return/, `${rel} must respect e.defaultPrevented`)
    assert.match(body, /\[role="menu"\].*\[role="dialog"\]:not\(\[data-maximized="true"\]\)/, `${rel} must skip open menus and non-maximized dialogs`)
  }
})

test('Inner panel custom context menus stop propagation to prevent dual-menu overlap', () => {
  const checks = [
    ['panels/superchartShowroom/SuperchartShowroomView.tsx', 'setChartMenu({'],
    ['panels/superchartShowroom/DrawingLeftRail.tsx', 'onContextMenu={e => {'],
    ['panels/superchartShowroom/RightDrawer.tsx', 'setRowMenu({'],
    ['panels/screener/ScreenerView.tsx', 'setBoardMenu({'],
    ['panels/screener/ScreenerView.tsx', 'setEventMenu({'],
    ['panels/screener/ScreenerView.tsx', 'setRowMenu({'],
    ['panels/screener/DynamicBoardSidebar.tsx', 'onContextMenuEvent(e, ev)'],
  ]
  for (const [rel, marker] of checks) {
    const code = readSrc(rel)
    const pos = code.indexOf(marker)
    assert.ok(pos >= 0, `${rel} missing expected marker ${marker}`)
    const windowAround = code.slice(Math.max(0, pos - 260), pos + marker.length + 120)
    assert.match(windowAround, /e\.stopPropagation\(\)/, `${rel} around "${marker}" must call e.stopPropagation()`)
  }
})
