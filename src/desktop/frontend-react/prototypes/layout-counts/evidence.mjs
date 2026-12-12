// 逐数量布局原型的取证脚本（v3）：打开真实页面，按冻结版实测画布跑 1–9 格，
// 断言几何/覆盖/撤销/换位/空白/追加位置，量真实渲染宽度，并逐结构截图。
//
// v3（R-WB-040）：S2 5/7 目标改为上 2×6 + 下 3×4、上 3×4 + 下 4×3；每次添加的新格
// 必须落在本次扩展排的最右，旧格补位可左移，不得让新格占中间。v2 证据文件保留不动。
//
// 运行前：在 frontend-react 下起 dev server（不要用测试实例）
//   npx vite --port 5181 --strictPort
// 运行：
//   node prototypes/layout-counts/evidence.mjs
// 图与数据落 frontend-react/tmp/layout-counts/（不入库，README 里写明）。
//
// 画布样本来自 tmp/layout-counts/canvas-measure.json（冻结版 4700d5d 独立预览实测）。
// 926/1336 是旧估算，已作废，本脚本不再使用。
import {createRequire} from 'module'
import {existsSync, mkdirSync, writeFileSync} from 'fs'
import {dirname, join} from 'path'
import {fileURLToPath} from 'url'

const here = dirname(fileURLToPath(import.meta.url))
const PW = join(here, '../../../../../../runtime/verification/workbench/pw/')
if (!existsSync(PW)) throw new Error(`找不到 playwright-core：${PW}`)
const require = createRequire(PW)
const {chromium} = require('playwright-core')

const URL = process.env.PROTO_URL || 'http://127.0.0.1:5181/prototypes/layout-counts/index.html'
const OUT = join(here, '../../tmp/layout-counts')
const VERSION = process.env.PROTO_VERSION || 'v3'
mkdirSync(OUT, {recursive: true})

const COMP_IDS = ['dayk', 'orderbook', 'watchlist']
const COMP_TITLE = {dayk: '日K', orderbook: '盘口', watchlist: '自选'}
const EXPECT_STRUCTS = {1: 1, 2: 4, 3: 7, 4: 1, 5: 2, 6: 2, 7: 2, 8: 1, 9: 2}
const EXPECT_3 = {
  A: [['c1', 0, 0, 6, 12], ['c2', 0, 12, 12, 12], ['c3', 6, 0, 6, 12]],
  B: [['c1', 0, 0, 12, 12], ['c2', 0, 12, 6, 12], ['c3', 6, 12, 6, 12]],
  C: [['c1', 0, 0, 6, 12], ['c2', 0, 12, 6, 12], ['c3', 6, 0, 6, 24]],
}
const CANVASES = [
  {id: '1366-default', vw: 1366, vh: 768, w: 742, h: 720, primary: true},
  {id: '1366-narrow', vw: 1366, vh: 768, w: 598, h: 720},
  {id: '1366-wide', vw: 1366, vh: 768, w: 1280, h: 720},
  {id: '1920-default', vw: 1920, vh: 1080, w: 1152, h: 1032, primary: true},
  {id: '1920-wide', vw: 1920, vh: 1080, w: 1834, h: 1032},
]

let fails = 0
const ok = (name, cond, extra = '') => {
  if (!cond) fails++
  console.log(`${cond ? 'PASS' : 'FAIL'} ${name}${extra ? ' · ' + extra : ''}`)
}
const r1 = n => Math.round(n * 10) / 10
const rects = placed => placed.map(p => [p.id, p.rect.x, p.rect.y, p.rect.w, p.rect.h])
const moved = st => st.moves.filter(m => m.dx || m.dy || m.dw || m.dh).map(m => [m.id, m.dx, m.dy, m.dw, m.dh])
const shapeSet = placed => placed.map(p => `${p.rect.w}x${p.rect.h}@${p.rect.x},${p.rect.y}`).sort()

const browser = await chromium.launch()
const report = {version: VERSION, url: URL, canvases: {}, live3: {}, moves: {}, shapes: {}, samples: {}, screenshots: [], fails: 0}

async function openCanvas(c) {
  const vw = Math.max(c.vw, c.w + 360)
  const vh = Math.max(c.vh, c.h + 48)
  const p = await browser.newPage({viewport: {width: vw, height: vh}})
  // 关掉位移动画，量到的是最终几何（proto.css 在 reduced-motion 下把过渡清零）
  await p.emulateMedia({reducedMotion: 'reduce'})
  const errors = []
  p.on('console', m => { if (m.type() === 'error') errors.push(m.text()) })
  p.on('pageerror', e => errors.push('pageerror: ' + e.message))
  await p.goto(`${URL}?canvas=${c.w}x${c.h}`, {waitUntil: 'load'})
  await p.waitForTimeout(1500)
  const st = await state(p)
  // 静态产物会带 Vite 的内容哈希文件名；dev server 是 main.tsx。把它记进证据，便于核对跑的是哪份产物。
  const asset = await p.evaluate(() => document.querySelector('script[type="module"]')?.getAttribute('src') ?? null)
  ok(`${c.id} 画布实测 ${c.w}×${c.h}`, st.canvas.w === c.w && st.canvas.h === c.h, JSON.stringify(st.canvas))
  return {p, errors, st, vw, vh, asset}
}

const state = p => p.evaluate(() => window.__layoutCounts.state())
const structuresOf = (p, n) => p.evaluate(n => window.__layoutCounts.structures(n), n)
const preview = (p, id) => p.evaluate(id => window.__layoutCounts.preview(id), id)
const setBlank = (p, b) => p.evaluate(b => window.__layoutCounts.setBlank(b), b)
const setRotation = (p, r) => p.evaluate(r => window.__layoutCounts.setRotation(r), r)
const run = (p, c, s, n) => p.evaluate(([c, s, n]) => window.__layoutCounts.run(c, s, n), [c, s, n])
const domCells = p => p.evaluate(() =>
  [...document.querySelectorAll('section[data-cell]')].map(el => {
    const r = el.getBoundingClientRect()
    return {id: el.dataset.cell, comp: el.dataset.comp, blank: el.dataset.blank, w: r.width, h: r.height}
  }),
)
const shoot = async (p, name) => {
  await p.waitForTimeout(340)
  await p.screenshot({path: join(OUT, name)})
  report.screenshots.push(name)
}

for (const c of CANVASES) {
  const {p, errors, st, asset} = await openCanvas(c)
  report.artifact = report.artifact ?? asset
  if (report.artifact !== asset) report.artifactMixed = [...(report.artifactMixed ?? []), asset]
  ok(`${c.id} 序列自检 54/54`, st.check.seriesPass === 54 && st.check.seriesTotal === 54, JSON.stringify([st.check.seriesPass, st.check.seriesTotal]))
  ok(`${c.id} 结构自检 22/22`, st.check.structurePass === 22 && st.check.structureTotal === 22, JSON.stringify([st.check.structurePass, st.check.structureTotal]))
  ok(`${c.id} 一步撤销自检`, st.check.undoOk, st.check.undoDetail)
  ok(`${c.id} 换位自检`, st.check.rotationOk, st.check.rotationDetail)
  ok(`${c.id} 追加自检`, st.check.appendOk, st.check.appendDetail)
  const app = st.check.appendSteps
  ok(`${c.id} 追加步数 27`, app.length === 27, `${app.length}`)
  for (const cand of ['A', 'B', 'C']) {
    const steps = app.filter(s => s.candidate === cand)
    for (let n = 2; n <= 9; n++) {
      const s = steps.find(x => x.n === n)
      ok(
        `${c.id} ${cand}/S2 第 ${n} 格落最右`,
        !!s && s.matches && s.rightEdge,
        s ? `${s.rect.x},${s.rect.y} ${s.rect.w}×${s.rect.h}` : 'missing',
      )
    }
  }
  const entry = {
    canvas: st.canvas,
    asset,
    viewport: {w: Math.max(c.vw, c.w + 360), h: Math.max(c.vh, c.h + 48)},
    check: {
      seriesPass: st.check.seriesPass, seriesTotal: st.check.seriesTotal,
      structurePass: st.check.structurePass, structureTotal: st.check.structureTotal,
      undoOk: st.check.undoOk, rotationOk: st.check.rotationOk,
      appendOk: st.check.appendOk, appendDetail: st.check.appendDetail,
    },
    append: app,
    structures: {},
  }

  for (let n = 1; n <= 9; n++) {
    const list = await structuresOf(p, n)
    ok(`${c.id} N=${n} 结构数 ${EXPECT_STRUCTS[n]}`, list.length === EXPECT_STRUCTS[n], list.map(s => s.id).join(' | '))
    entry.structures[n] = []
    for (let i = 0; i < list.length; i++) {
      const s = list[i]
      await preview(p, s.id)
      ok(`${c.id} N=${n} ${s.id} 几何`, s.check.geometryOk, s.check.problems.join('、'))
      let dom = null
      if (c.primary || i === 0) {
        await p.waitForTimeout(200)
        dom = await domCells(p)
      }
      if (dom) {
        ok(`${c.id} N=${n} ${s.id} DOM ${n} 格`, dom.length === n, `${dom.length}`)
        const worstId = s.check.worst.dayk.id
        const cell = dom.find(d => d.id === worstId)
        ok(
          `${c.id} N=${n} ${s.id} 日K 最差格 ${worstId} 实际宽度`,
          !!cell && Math.abs(cell.w - s.check.worst.dayk.width) <= 1,
          cell ? `${r1(cell.w)} vs ${r1(s.check.worst.dayk.width)}` : 'missing',
        )
      }
      const worst = {}
      for (const comp of COMP_IDS) {
        const w = s.check.worst[comp]
        worst[comp] = {id: w.id, fit: w.fit, width: r1(w.width), height: r1(w.height)}
      }
      entry.structures[n].push({
        id: s.id, label: s.label, detail: s.detail, source: s.source,
        cells: s.cells, geometryOk: s.check.geometryOk, problems: s.check.problems,
        minW: r1(s.check.minW), minH: r1(s.check.minH), worst,
      })
      if (c.primary || i === 0) {
        await shoot(p, `${VERSION}-${c.id}-${n}-${s.id}.png`)
      }
    }
  }

  // 三格候选（真实序列，不是模板）
  for (const cand of ['A', 'B', 'C']) {
    await run(p, cand, 'S1', 3)
    await p.waitForTimeout(280)
    const cur = await state(p)
    ok(`${c.id} 候选 ${cand} 三格几何`, JSON.stringify(rects(cur.placed)) === JSON.stringify(EXPECT_3[cand]), JSON.stringify(rects(cur.placed)))
    if (c.id === '1366-default') {
      report.live3[cand] = rects(cur.placed)
      await shoot(p, `${VERSION}-live3-${cand}.png`)
    }
  }

  // 形状等价：4/8 格跨策略、跨候选同形；9 格 S1/S2 不同
  if (c.id === '1366-default') {
    const shapes = {}
    for (const s of ['S1', 'S2']) {
      for (const cand of ['A', 'B', 'C']) {
        for (const n of [4, 8, 9]) {
          await run(p, cand, s, n)
          await p.waitForTimeout(150)
          const cur = await state(p)
          shapes[`${s}/${cand}/${n}`] = shapeSet(cur.placed)
        }
      }
    }
    for (const n of [4, 8]) {
      const same = ['S1', 'S2'].every(s =>
        ['A', 'B', 'C'].every(cand => JSON.stringify(shapes[`${s}/${cand}/${n}`]) === JSON.stringify(shapes[`S1/A/${n}`])),
      )
      ok(`1366-default ${n} 格跨策略/候选同形`, same, JSON.stringify(shapes[`S1/A/${n}`]))
    }
    ok('1366-default 9 格 S1/S2 形状不同', JSON.stringify(shapes['S1/A/9']) !== JSON.stringify(shapes['S2/A/9']), `${JSON.stringify(shapes['S1/A/9'])} vs ${JSON.stringify(shapes['S2/A/9'])}`)
    report.shapes = shapes
  }

  // 移动量：A/S1、A/S2 与 B/S2 全序列（README 表格直接从 JSON 生成）
  if (c.id === '1366-default') {
    for (const [cand, s] of [['A', 'S1'], ['A', 'S2'], ['B', 'S2']]) {
      await run(p, cand, s, 9)
      await p.waitForTimeout(250)
      const cur = await state(p)
      report.moves[`${cand}/${s}`] = cur.steps.map(st => ({
        n: st.n,
        added: {id: st.added.id, comp: st.added.comp, rect: st.added.rect},
        moves: moved(st),
        canvas: st.canvas,
      }))
    }
    report.append = entry.append
  }

  ok(`${c.id} 无控制台错误`, errors.length === 0, errors.slice(0, 3).join(' | '))
  report.canvases[c.id] = entry
  await p.close()
}

// 空白容器与换位样本（1366 默认实测画布，六格结构）
{
  const {p, errors} = await openCanvas(CANVASES[0])
  await preview(p, 'tpl-grid6')
  await p.waitForTimeout(300)

  await setBlank(p, 'all')
  await p.waitForTimeout(300)
  let dom = await domCells(p)
  ok('空白样本「全部」6 格全空', dom.length === 6 && dom.every(d => d.blank === '1' && d.comp === ''), JSON.stringify(dom.map(d => d.id + ':' + d.blank)))
  report.samples.blankAll = dom.map(d => ({id: d.id, blank: d.blank}))
  await shoot(p, `${VERSION}-blank-all-grid6.png`)

  await setBlank(p, 'first')
  dom = await domCells(p)
  ok('空白样本「首格」只有 p1 空', dom.filter(d => d.blank === '1').map(d => d.id).join(',') === 'p1', JSON.stringify(dom.map(d => d.id + ':' + d.blank)))
  await setBlank(p, 'last')
  dom = await domCells(p)
  ok('空白样本「末格」只有 p6 空', dom.filter(d => d.blank === '1').map(d => d.id).join(',') === 'p6', JSON.stringify(dom.map(d => d.id + ':' + d.blank)))

  await setBlank(p, 'none')
  const base = await state(p)
  const baseComps = base.display.map(d => d.base)
  const baseRects = base.display.map(d => `${d.rect.w}x${d.rect.h}@${d.rect.x},${d.rect.y}`).join('|')
  for (const r of [0, 1, 2]) {
    await setRotation(p, r)
    await p.waitForTimeout(220)
    dom = await domCells(p)
    const expected = baseComps.map(c => ['dayk', 'orderbook', 'watchlist'][( ['dayk', 'orderbook', 'watchlist'].indexOf(c) + r) % 3])
    ok(`换位 ×${r} 组件顺序`, JSON.stringify(dom.map(d => d.comp)) === JSON.stringify(expected), JSON.stringify(dom.map(d => d.comp)))
    const cur = await state(p)
    ok(`换位 ×${r} 几何不变`, cur.display.map(d => `${d.rect.w}x${d.rect.h}@${d.rect.x},${d.rect.y}`).join('|') === baseRects)
    if (r === 1) await shoot(p, `${VERSION}-rotation-1-grid6.png`)
  }
  await setRotation(p, 0)
  await setBlank(p, 'none')
  ok('空白/换位页无控制台错误', errors.length === 0, errors.slice(0, 3).join(' | '))
  await p.close()
}

// 一步撤销：真实按钮路径 8 → 9 → 撤销 → 8
{
  const {p, errors} = await openCanvas(CANVASES[0])
  await run(p, 'A', 'S1', 8)
  await p.waitForTimeout(350)
  const eight = (await state(p)).placed
  await p.click('button:has-text("＋ 添加一格")')
  await p.waitForTimeout(420)
  const nine = await state(p)
  ok('界面点一次添加一格 → 9 格', nine.placed.length === 9, `${nine.placed.length} 格`)
  await shoot(p, `${VERSION}-live-9.png`)
  await p.click('button:has-text("撤销第 9 格")')
  await p.waitForTimeout(420)
  const back = await state(p)
  ok('界面点一次撤销 → 回到 8 格逐格一致', JSON.stringify(back.placed) === JSON.stringify(eight), JSON.stringify(rects(back.placed)))
  ok('第 9 步记录标「已撤销」', back.steps.length === 9 && back.steps[8].undone === true)
  report.samples.undo = {eight: rects(eight), nineAdded: rects(nine.placed)[8], back: rects(back.placed), step9Undone: back.steps[8].undone}
  await shoot(p, `${VERSION}-undo-8.png`)
  ok('撤销页无控制台错误', errors.length === 0, errors.slice(0, 3).join(' | '))
  await p.close()
}

// R-WB-040：B + S2 真实按钮 3→9，重点核对 4→5、5→6、6→7、7→8 新格落最右、旧格只左移
{
  const {p, errors} = await openCanvas(CANVASES[0])
  await run(p, 'B', 'S2', 3)
  await p.waitForTimeout(300)
  const expected = [
    [4, {x: 6, y: 0, w: 6, h: 12}],
    [5, {x: 8, y: 12, w: 4, h: 12}],
    [6, {x: 8, y: 0, w: 4, h: 12}],
    [7, {x: 9, y: 12, w: 3, h: 12}],
    [8, {x: 9, y: 0, w: 3, h: 12}],
    [9, {x: 8, y: 16, w: 4, h: 8}],
  ]
  let four = null
  let eight = null
  let five = null
  const stepMoves = {}
  for (const [n, rect] of expected) {
    const before = (await state(p)).placed
    await p.click('button:has-text("＋ 添加一格")')
    await p.waitForTimeout(380)
    const cur = await state(p)
    const added = cur.placed[cur.placed.length - 1]
    const mv = before.map(b => {
      const a = cur.placed.find(x => x.id === b.id)
      return {id: b.id, dx: a.rect.x - b.rect.x, dy: a.rect.y - b.rect.y, dw: a.rect.w - b.rect.w, dh: a.rect.h - b.rect.h}
    })
    stepMoves[n] = mv
    ok(
      `B/S2 真实按钮第 ${n} 格落最右`,
      JSON.stringify(added.rect) === JSON.stringify(rect) && added.rect.x + added.rect.w === 12,
      `${added.id} ${added.rect.x},${added.rect.y} ${added.rect.w}×${added.rect.h}`,
    )
    if (n >= 4 && n <= 8) {
      ok(`B/S2 ${n - 1}→${n} 旧格不右移`, mv.every(m => m.dx <= 0), JSON.stringify(mv))
    }
    if (n === 4) four = cur.placed
    if (n === 5) {
      five = cur.placed
      await shoot(p, `${VERSION}-live-b-s2-5.png`)
    }
    if (n === 8) eight = cur.placed
    if (n === 9) await shoot(p, `${VERSION}-live-b-s2-9.png`)
  }
  await p.click('button:has-text("撤销第 9 格")')
  await p.waitForTimeout(420)
  const back = await state(p)
  ok('B/S2 撤销第 9 格 → 回到 8 格逐格一致', JSON.stringify(back.placed) === JSON.stringify(eight), JSON.stringify(rects(back.placed)))
  ok('B/S2 第 9 步记录标「已撤销」', back.steps.length === 9 && back.steps[8].undone === true)
  report.samples.bS2 = {four: rects(four), five: rects(five), moves: stepMoves, eight: rects(eight), back: rects(back.placed)}
  ok('B/S2 追加页无控制台错误', errors.length === 0, errors.slice(0, 3).join(' | '))
  await p.close()
}

// 关键内容判定：同一结构在不同画布下的日K判定（记录，不是断言业务结论）
const content = {}
for (const cid of ['1366-default', '1366-narrow', '1366-wide', '1920-default', '1920-wide']) {
  content[cid] = {}
  for (const [n, list] of Object.entries(report.canvases[cid].structures)) {
    content[cid][n] = list.map(s => ({id: s.id, dayk: s.worst.dayk, other: COMP_IDS.slice(1).filter(k => s.worst[k].fit !== 'ok').map(k => `${COMP_TITLE[k]} ${s.worst[k].width}×${s.worst[k].height} ${s.worst[k].fit}`)}))
  }
}
report.content = content

await browser.close()
report.fails = fails
writeFileSync(join(OUT, `evidence-${VERSION}.json`), JSON.stringify(report, null, 1))
console.log(`\n${fails ? `${fails} FAIL` : 'ALL PASS'} · 证据在 ${OUT} · 截图 ${report.screenshots.length} 张`)
process.exit(fails ? 1 : 0)
