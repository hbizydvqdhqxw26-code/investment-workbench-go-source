import assert from 'node:assert/strict'
import {blockMinH, fitBlocks, minHAtWidth, rowsOf, variantMinH} from './tier.ts'

// 运行：node --experimental-strip-types src/core/tier.test.mjs
// 只测纯函数（fitBlocks）。hook 只是量内容盒，判定都在这里。
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const box = (w, h) => ({w, h})
const fixed = (id, minW, minH) => ({id, minW, minH})
const row = (id, minW, headH, rowH, minRows, maxRows) => ({id, minW, rows: {headH, rowH, minRows, maxRows}})

// 1. 刚好放得下 / 刚好放不下（宽或高任一不足都算放不下）
{
  const b = [fixed('a', 200, 100)]
  eq(fitBlocks(b, box(200, 100)).mode('a'), 'full', '恰好 200×100 放得下')
  eq(fitBlocks(b, box(199, 100)).mode('a'), 'omit', '宽差 1px 整块不画')
  eq(fitBlocks(b, box(200, 99)).mode('a'), 'omit', '高差 1px 整块不画')
  eq(fitBlocks(b, box(0, 0)).mode('a'), 'omit', '还没量到尺寸时不画')
}

// 2. 取整：尺寸先 floor，半像素按「放不下」算
{
  const b = [fixed('a', 199, 100)]
  eq(fitBlocks(b, box(199.9, 100.9)).mode('a'), 'full', '199.9 取整成 199 仍放得下')
  eq(fitBlocks(b, box(199.9, 99.9)).mode('a'), 'omit', '99.9 取整成 99 放不下')
  eq(fitBlocks(b, box(NaN, 500)).mode('a'), 'omit', '坏尺寸按 0 处理')
}

// 3. 摘要：宽度或高度放不下完整块、但够摘要时退摘要；摘要也放不下才省略
{
  const b = [{id: 'h', minW: 420, minH: 116, summary: {minW: 150, minH: 22}}]
  eq(fitBlocks(b, box(500, 116)).mode('h'), 'full')
  eq(fitBlocks(b, box(419, 116)).mode('h'), 'summary', '宽不够退摘要')
  eq(fitBlocks(b, box(500, 115)).mode('h'), 'summary', '高不够退摘要')
  eq(fitBlocks(b, box(149, 116)).mode('h'), 'omit', '摘要的宽也不够就省略')
  eq(fitBlocks(b, box(500, 21)).mode('h'), 'omit', '摘要的高也不够就省略')
  const r = fitBlocks(b, box(300, 50))
  eq(r.height('h'), 22, '摘要分到摘要的高度')
}

// 4. 顺序即优先级：前面的块先拿高度，后面的放不下就整块省略，不倒挤前面的
{
  const b = [fixed('a', 100, 100), fixed('b', 100, 50)]
  const tight = fitBlocks(b, box(100, 140))
  eq(tight.mode('a'), 'full')
  eq(tight.mode('b'), 'omit', '只剩 40 不够 b 的 50，b 整块省略')
  eq(tight.usedH, 100)
  eq(tight.spareH, 40)
  const loose = fitBlocks(b, box(100, 150))
  eq(loose.mode('b'), 'full', '150 正好两块都放得下')
  eq(loose.usedH, 150)
  eq(loose.spareH, 0)
}

// 5. 行式块：最小高度 = 块头 + 最小行数 × 行高；余高按行补，补到 maxRows 为止
{
  const r = row('list', 100, 20, 18, 3, 10)
  eq(blockMinH(r), 74, '20 + 3×18 = 74')
  eq(fitBlocks([r], box(100, 73)).mode('list'), 'omit', '差 1px 连块头都放不下')
  eq(fitBlocks([r], box(100, 74)).rows('list'), 3)
  eq(fitBlocks([r], box(100, 91)).rows('list'), 3, '多 17px 不够一行，不加半行')
  eq(fitBlocks([r], box(100, 92)).rows('list'), 4, '多 18px 正好加一行')
  const capped = fitBlocks([r], box(100, 1000))
  eq(capped.rows('list'), 10, '行数到 maxRows 封顶')
  eq(capped.height('list'), 20 + 10 * 18)
  eq(capped.spareH, 1000 - 200, '封顶后的余高留底部')
}

// 6. 余高只补「已完整纳入」的行块，且按声明顺序补给靠前的块
{
  const a = row('a', 100, 20, 18, 2, 4)
  const b = row('b', 100, 20, 18, 2, 4)
  const f = fitBlocks([a, b], box(100, 20 * 2 + 18 * 7))
  eq(f.rows('a'), 4, '先补满 a')
  eq(f.rows('b'), 3, '剩下的给 b')
  eq(f.spareH, 0)

  const tight = fitBlocks([a, b], box(100, 20 * 2 + 18 * 5))
  eq(tight.rows('a'), 3, '余高不够补满时按行分配')
  eq(tight.rows('b'), 2, 'b 只剩最小行数')
  eq(tight.spareH, 0)

  const omitted = fitBlocks([fixed('x', 100, 500), a], box(100, 100))
  eq(omitted.mode('x'), 'omit')
  eq(omitted.rows('a'), 4, '前面的块被省略后，后面的行块照常拿余高')
}

// 7. 行块的摘要：完整放不下时按摘要高度退，不再补行
{
  const r = {id: 'list', minW: 100, rows: {headH: 20, rowH: 18, minRows: 3, maxRows: 10}, summary: {minW: 80, minH: 22}}
  const f = fitBlocks([r], box(100, 50))
  eq(f.mode('list'), 'summary')
  eq(f.rows('list'), 0, '摘要模式没有行数')
  eq(f.height('list'), 22)
}

// 8. 未给 minH 的块最小高度按 0（只有宽度门槛）
{
  eq(blockMinH({id: 'x', minW: 100}), 0)
  eq(fitBlocks([{id: 'x', minW: 100}], box(100, 0)).mode('x'), 'full')
}

// 9. 缩小（compact）：首选高度不够、宽度够时选紧凑形态，不是直接省略
{
  const b = [{id: 'c', minW: 252, minH: 40, variants: [
    {id: 'compact', minW: 182, minH: 35},
    {id: 'lean', minW: 132, minH: 35},
    {id: 'wrapped', minW: 80, minH: 60},
  ]}]
  eq(variantMinH(b[0].variants[0]), 35)
  eq(fitBlocks(b, box(300, 40)).variant('c'), null, '高 40 用首选')
  eq(fitBlocks(b, box(300, 40)).height('c'), 40)
  eq(fitBlocks(b, box(300, 39)).variant('c'), 'compact', '差 1px 缩小一档，不省略')
  eq(fitBlocks(b, box(300, 39)).height('c'), 35)
  eq(fitBlocks(b, box(300, 34)).mode('c'), 'omit', '连最小形态也不到就整块不画')
}

// 10. 换排版：首选宽度不够时按声明顺序换更窄的排法
{
  const b = [{id: 'm', minW: 246, minH: 21, variants: [
    {id: 'lean', minW: 177, minH: 21},
    {id: 'wrapped', minW: 100, minH: 40},
  ]}]
  eq(fitBlocks(b, box(246, 100)).variant('m'), null)
  eq(fitBlocks(b, box(245, 100)).variant('m'), 'lean', '窄一点先换成一行少一项')
  eq(fitBlocks(b, box(176, 100)).variant('m'), 'wrapped', '再窄就一行拆两行')
  eq(fitBlocks(b, box(176, 100)).height('m'), 40, '换排版后的高度按它自己的最小高')
  eq(fitBlocks(b, box(99, 100)).mode('m'), 'omit')
}

// 11. 变体顺序：缩小排在换排版前面，先能放下的胜出
{
  const b = [{id: 'c', minW: 300, minH: 50, variants: [
    {id: 'compact', minW: 200, minH: 40},
    {id: 'narrow', minW: 120, minH: 30},
  ]}]
  eq(fitBlocks(b, box(250, 100)).variant('c'), 'compact', '宽度够 compact 就不换排法')
  eq(fitBlocks(b, box(150, 100)).variant('c'), 'narrow')
  eq(fitBlocks(b, box(250, 39)).variant('c'), 'narrow', 'compact 高度不够时跳到下一个变体')
  eq(fitBlocks(b, box(250, 39)).height('c'), 30)
}

// 12. 变体可以带自己的行参数（行高降一档），不写就沿用块的行参数
{
  const b = {id: 'bins', minW: 210, rows: {headH: 25, rowH: 18, minRows: 11, maxRows: 11},
    variants: [{id: 'compact', minW: 210, rows: {headH: 25, rowH: 16, minRows: 11, maxRows: 11}}]}
  eq(blockMinH(b), 223, '首选 25 + 11×18')
  eq(fitBlocks([b], box(210, 222)).variant('bins'), 'compact', '高 222 缩小行高')
  eq(fitBlocks([b], box(210, 222)).height('bins'), 201, '紧凑形态 25 + 11×16')
  eq(fitBlocks([b], box(210, 200)).mode('bins'), 'omit', '201 也不到就整块不画')
  eq(fitBlocks([b], box(210, 223)).variant('bins'), null)

  const grow = {id: 'g', minW: 100, rows: {headH: 20, rowH: 18, minRows: 4, maxRows: 9},
    variants: [{id: 'compact', minW: 100, rows: {headH: 20, rowH: 16, minRows: 2, maxRows: 6}}]}
  const tall = fitBlocks([grow], box(100, 1000))
  eq(tall.variant('g'), null, '首选放得下就用首选')
  const short = fitBlocks([grow], box(100, 55))
  eq(short.variant('g'), 'compact', '首选 92 放不下，走紧凑 52')
  eq(short.rows('g'), 2, '紧凑形态的最小行数')
  eq(short.height('g'), 20 + 2 * 16)
  const mid = fitBlocks([grow], box(100, 76))
  eq(mid.rows('g'), 3, '余高按紧凑行高 16 加行')
  eq(mid.height('g'), 20 + 3 * 16)

  const inherit = {id: 'h', minW: 280, rows: {headH: 59, rowH: 18, minRows: 3, maxRows: 10},
    variants: [{id: 'narrow', minW: 170}]}
  eq(rowsOf(inherit, 'narrow'), inherit.rows, '变体不写行参数就沿用块的')
  eq(fitBlocks([inherit], box(200, 200)).variant('h'), 'narrow')
  eq(fitBlocks([inherit], box(200, 200)).height('h'), 113 + 4 * 18, '换排版的最小高与行参数都沿用块的')
  eq(fitBlocks([inherit], box(200, 113)).rows('h'), 3, '换排版不影响最小行数')
  eq(fitBlocks([inherit], box(200, 112)).mode('h'), 'omit', '沿用块的最小高，差 1px 也不画')
}

// 13. 变体都放不下才退摘要；摘要优先于整块省略
{
  const b = [{id: 'x', minW: 300, minH: 60, variants: [{id: 'compact', minW: 200, minH: 40}],
    summary: {minW: 150, minH: 21}}]
  eq(fitBlocks(b, box(300, 39)).mode('x'), 'summary', '宽够首选、高只够摘要 → 摘要')
  eq(fitBlocks(b, box(200, 100)).variant('x'), 'compact')
  eq(fitBlocks(b, box(199, 100)).mode('x'), 'summary', '连变体的宽都不够，但有摘要宽')
  eq(fitBlocks(b, box(149, 20)).mode('x'), 'omit')
}

// 14. 给定宽度下的最矮形态：宽度不够的形态不计，一种都不行返回 0
{
  const b = {id: 'c', minW: 252, minH: 40, variants: [
    {id: 'compact', minW: 182, minH: 35},
    {id: 'wrapped', minW: 80, minH: 60},
  ], summary: {minW: 60, minH: 21}}
  eq(minHAtWidth(b, 300), 35, '宽 300 时首选和紧凑都能用，取最矮的 35')
  eq(minHAtWidth(b, 200), 35)
  eq(minHAtWidth(b, 100), 60, '窄到只剩换排版，最矮就是 60')
  eq(minHAtWidth(b, 50), 0, '一种形态都放不下 → 0，页脚据此判断')
}

console.log(`PASS coreTier: ${n} 条断言全部通过`)
