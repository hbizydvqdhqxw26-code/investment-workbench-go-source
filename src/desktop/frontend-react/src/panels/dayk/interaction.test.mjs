import assert from 'node:assert/strict'
import {brushToZoom, panZoom, reduceMode, regionAt} from './interaction.ts'
import {CHART_TIP_SHOW_DELAY_MS} from './tip.ts'

// 运行：node --experimental-strip-types src/panels/dayk/interaction.test.mjs
// 对应 WB-PORT-09 验收第 3 条：延迟常量、模式状态机、区间→dataZoom 换算（含整段/极窄）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
const near = (actual, expected, msg, eps = 1e-9) => {
  assert.ok(Math.abs(actual - expected) < eps, `${msg}: ${actual} != ${expected}`)
  n++
}

// 1. 悬浮延迟常量：三张图共用一份（R-WB-130 2026-11-09 定为 1s，常量见 tip.ts）
eq(CHART_TIP_SHOW_DELAY_MS, 1000, '图表悬浮延迟 1000ms（分时/日K/大盘温度共用）')

// 2. 模式状态机：开关开（或没点过）= 两处都平移；开关关 = 价格区框选、量能区仍平移
const down = (panOn, region) => ({type: 'down', panOn, region})
eq(reduceMode('idle', down(true, 'price')), 'pan', '开关开：价格区拖动平移')
eq(reduceMode('idle', down(true, 'volume')), 'pan', '开关开：量能区拖动平移')
eq(reduceMode('idle', down(false, 'price')), 'brush', '开关关：价格区拖动框选')
eq(reduceMode('idle', down(false, 'volume')), 'pan', '开关关：量能区拖动仍平移')
eq(reduceMode('idle', down(false, 'other')), 'idle', '绘图区外按下不进入手势')
eq(reduceMode('idle', down(true, 'other')), 'idle', '绘图区外按下也不平移')
eq(reduceMode('brush', down(true, 'price')), 'brush', '手势进行中再按下不改模式')
eq(reduceMode('pan', down(false, 'price')), 'pan', '平移中再按下不改模式')
eq(reduceMode('brush', {type: 'up'}), 'idle', '松手回到空闲')
eq(reduceMode('pan', {type: 'up'}), 'idle', '平移松手回到空闲')
eq(reduceMode('brush', {type: 'cancel'}), 'idle', 'Esc 取消回到空闲')
eq(reduceMode('idle', {type: 'up'}), 'idle', '空闲时松手仍是空闲')

// 3. 区域判定：价格主图 / 量能副图 / 其余
const price = {left: 54, right: 756, top: 24, bottom: 584}
const vol = {left: 54, right: 756, top: 624, bottom: 778}
eq(regionAt(400, 300, price, vol), 'price', '主图内')
eq(regionAt(400, 700, price, vol), 'volume', '量能内')
eq(regionAt(400, 600, price, vol), 'other', '两图之间的缝')
eq(regionAt(20, 300, price, vol), 'other', '左边距')
eq(regionAt(800, 700, price, vol), 'other', '右边距')

// 4. 框选 → dataZoom：画布 800 宽，绘制区 54–754（700px），250 根，整份窗口 0–100
const plot = {left: 54, right: 754}
const FULL = {start: 0, end: 100}
let z = brushToZoom(54, 754, plot, 250, FULL)
eq(z, {start: 0, end: 100}, '整段选择 = 0–100')
z = brushToZoom(754, 54, plot, 250, FULL)
eq(z, {start: 0, end: 100}, '从右往左拉也是整段')
z = brushToZoom(404, 544, plot, 250, FULL)
near(z.start, 50, '中点开始 50%')
near(z.end, 70, '右边 70%')
z = brushToZoom(300, 300, plot, 250, FULL)
near(z.end - z.start, 100 / 250, '零宽选择撑到 1 根')
near((z.start + z.end) / 2, (300 - 54) / 700 * 100, '撑开时以选区中心为准')
z = brushToZoom(54, 54, plot, 250, FULL)
eq(z.start, 0, '贴左缘零宽选择从 0 开始')
near(z.end, 100 / 250, '贴左缘零宽选择正好 1 根')
z = brushToZoom(754, 754, plot, 250, FULL)
near(z.end, 100, '贴右缘零宽选择到 100')
near(z.start, 100 - 100 / 250, '贴右缘零宽选择正好 1 根')
z = brushToZoom(10, 200, plot, 250, FULL)
eq(z.start, 0, '选区超出左边界夹到 0')
z = brushToZoom(700, 900, plot, 250, FULL)
eq(z.end, 100, '选区超出右边界夹到 100')
eq(brushToZoom(400, 500, {left: 54, right: 54}, 250, FULL), {start: 0, end: 100}, '没有绘制宽度时保持当前窗口')
eq(brushToZoom(400, 500, plot, 1, FULL), {start: 0, end: 100}, '只有一根时整段')

// 4b. 选区在「当前可见窗口」里画：必须和窗口复合（R-WB-057 返修，主 Worker 2026-11-08 复现）
// 日K 默认显示末 120/250 根 → 窗口 52–100；像素比例先换到窗口内再复合。
const DEF = {start: 52, end: 100} // 250 根默认窗口
z = brushToZoom(54 + 700 * 0.15, 54 + 700 * 0.3, plot, 250, DEF)
near(z.start, 59.2, '默认窗口 15% → 52+0.15×48 = 59.2')
near(z.end, 66.4, '默认窗口 30% → 52+0.30×48 = 66.4')
z = brushToZoom(54, 754, plot, 250, DEF)
eq(z, {start: 52, end: 100}, '整段选择 = 当前窗口，不是 0–100')
z = brushToZoom(754, 54, plot, 250, DEF)
eq(z, {start: 52, end: 100}, '默认窗口里从右往左拉也是当前窗口')
z = brushToZoom(54 + 700 * 0.5, 54 + 700 * 0.7, plot, 250, {start: 60, end: 80})
near(z.start, 70, '窗口 60–80 的 50% → 70')
near(z.end, 74, '窗口 60–80 的 70% → 74')
// 最小跨度仍是一根 K = 100/250 个百分点（整份口径），但要夹在当前窗口里
z = brushToZoom(54 + 700 * 0.5, 54 + 700 * 0.5, plot, 250, DEF)
near(z.end - z.start, 100 / 250, '窗口内零宽选择也撑到 1 根')
near((z.start + z.end) / 2, 52 + 0.5 * 48, '撑开中心落在窗口内对应位置')
z = brushToZoom(54, 54, plot, 250, DEF)
eq(z.start, 52, '贴窗口左缘零宽选择从窗口起点开始')
near(z.end, 52 + 100 / 250, '贴窗口左缘正好 1 根')
z = brushToZoom(754, 754, plot, 250, DEF)
near(z.end, 100, '贴窗口右缘零宽选择到 100')
near(z.start, 100 - 100 / 250, '贴窗口右缘正好 1 根')
z = brushToZoom(10, 200, plot, 250, DEF)
eq(z.start, 52, '选区超出左边界夹到窗口起点')
z = brushToZoom(700, 900, plot, 250, DEF)
eq(z.end, 100, '选区超出右边界夹到窗口终点')
// 窗口本身不到一根 K：没有放大余地，原样返回
eq(brushToZoom(300, 600, plot, 250, {start: 50, end: 50.2}), {start: 50, end: 50.2}, '窗口不到一根时原样返回')
eq(brushToZoom(300, 600, plot, 250, {start: 50, end: 50}), {start: 50, end: 50}, '窗口没有宽度时原样返回')
eq(brushToZoom(400, 500, {left: 54, right: 54}, 250, DEF), {start: 52, end: 100}, '没有绘制宽度时保持当前窗口（非整段）')

// 5. 拖动平移：跨度不变、两端夹住、方向跟手
z = panZoom({start: 40, end: 60}, 70, 700)
near(z.start, 38, '右拖 1/10 窗口 = 左移 2 个点')
near(z.end, 58, '跨度不变')
z = panZoom({start: 40, end: 60}, -70, 700)
near(z.start, 42, '左拖看更晚的数据')
z = panZoom({start: 0, end: 20}, 700, 700)
eq(z, {start: 0, end: 20}, '已经在最左时夹住')
z = panZoom({start: 80, end: 100}, -700, 700)
eq(z, {start: 80, end: 100}, '已经在最右时夹住')
z = panZoom({start: 0, end: 100}, 200, 700)
eq(z, {start: 0, end: 100}, '整段窗口拖不动')
eq(panZoom({start: 40, end: 60}, 70, 0), {start: 40, end: 60}, '没有绘制宽度时不改窗口')

console.log(`PASS panels.dayk.interaction: ${n} 条断言全部通过`)
