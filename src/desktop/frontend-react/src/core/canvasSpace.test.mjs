import assert from 'node:assert/strict'
import {
  canvasSpace, contentHeightPx, contentRows, fitCount, gridRows, readCanvasViewport, rowHeightFor, visibleRows,
} from './canvasSpace.ts'

// 运行：node --experimental-strip-types src/core/canvasSpace.test.mjs
// R-WB-194 更正 + R-WB-212：画布用库的纵向压紧后，空位只有一种——内容最低处以下的整宽区域。
// 这里验的就是这件事：报「还剩几行整宽」与「按尺寸放得下几个」，不再报合并后的空格矩形与空格计数。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 现场那张布局：12 个 3×6，排在 x=0/3/6/9 × y=0/6/12——压紧后内容到底 18 行，下方 6 行整宽空着。
const packed = [0, 6, 12].flatMap(y => [0, 3, 6, 9].map(x => ({x, y, w: 3, h: 6})))

// 1. 行数口径：至少初始 24 行；容器落得更低就向下长；内容行数只看到最下一行
eq(gridRows([], 24), 24, '空画布也按初始 24 行算')
eq(gridRows(packed, 24), 24, '12 个 3×6 铺到第 18 行，仍在 24 行内')
eq(contentRows(packed), 18, '内容占到第 18 行')
eq(contentRows([]), 0, '没有容器时内容行数为 0（不是 24）')
eq(gridRows([{x: 0, y: 30, w: 4, h: 8}], 24), 38, '落到 24 行以下的容器把画布拉长')

// 2. 空位＝内容最低处以下、可视区以内的整宽行数
const one = canvasSpace(packed, 12, 24)
eq(one.occupiedCells, 216, '12 个 3×6 占 216 格')
eq(one.rows, 24, '行数按初始 24 行')
eq(one.contentRows, 18, '内容最低处 18')
eq(one.freeRowsInView, 6, '可视区还剩 6 行整宽空着')
eq(canvasSpace(packed, 12, 18).freeRowsInView, 0, '内容正好铺满可视区时没有空行')
eq(canvasSpace([], 12, 24).freeRowsInView, 24, '空画布：可视区 24 行全空')
eq(canvasSpace([{x: 0, y: 30, w: 12, h: 8}], 12, 24).freeRowsInView, 0, '内容长到 24 行以下：可视区没有空行（不是负数）')

// 3. 空白容器同样占格子——它不是空位
const blank = canvasSpace([{x: 0, y: 0, w: 4, h: 8}], 12, 24)
eq(blank.occupiedCells, 32, '空白容器占 32 格')
eq(blank.freeRowsInView, 16, '空白容器下方还剩 16 行整宽')

// 4. 按尺寸判可行性（R-WB-211 的正解）：12×1 的缝放不下任何组件
eq(fitCount(1, 12, 6, 22), 0, '12×1 放不下 6×22 的日K——这就是当时被报成「放一张图正好」的那条缝')
eq(fitCount(6, 12, 4, 8), 0, '6 行放不下 8 行的空白容器（整格算，不足一行不算）')
eq(fitCount(8, 12, 4, 8), 3, '8 行 × 12 列放得下 3 个 4×8')
eq(fitCount(16, 12, 4, 8), 6, '16 行 × 12 列放得下 6 个 4×8（2 排 × 3 列）')
eq(fitCount(20, 12, 6, 22), 0, '20 行放不下 22 行的日K')
eq(fitCount(44, 12, 6, 22), 4, '44 行 × 12 列放得下 4 个 6×22（2 排 × 2 列）')
eq(fitCount(0, 12, 4, 8), 0, '没有空行时放不下任何东西')

// 5. 可视范围：行高、内容高、滚动判定（与 Canvas.tsx 同一算式）
eq(rowHeightFor(900, 24), 29, '可视高 900 → 行高 29')
eq(contentHeightPx(24, 29), 896, '24 行内容高 896，装得下 900 的可视高')
eq(contentHeightPx(36, 29), 1340, '36 行内容高 1340，超过 900 就能滚')
eq(visibleRows(0, 900, 24, 29), {first: 0, last: 23}, '没滚时 24 行全在可视区')
eq(visibleRows(0, 900, 36, 29), {first: 0, last: 24}, '36 行时可视区到底 25 行')
eq(visibleRows(440, 900, 36, 29), {first: 11, last: 35}, '滚到底：第 11..35 行')
eq(visibleRows(120, 900, 36, 29).first, 3, '滚 120px：第一行是第 3 行')

// 6. 读不到屏幕时如实说未知，不拿 0 顶（node 里没有 document）
const unknown = readCanvasViewport(24, 24)
eq(unknown.ok, false, '没有 document 时返回未知')
ok(!('scrollTop' in unknown), '未知结果里没有 scrollTop 字段——0 会被读成「已在最顶上」')

console.log(`PASS canvas.canvasSpace: ${n} 条断言全部通过`)
