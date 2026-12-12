import assert from 'node:assert/strict'
import {RESEARCH_LIMIT, UNITS, rowsFrom} from './model.ts'

// 运行：node --experimental-strip-types src/panels/research/research.test.mjs
// 研报：源行 → 行（评级/变动/EPS/目标价的解析），空串读作「没给」而不是 0。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const full = {
  title: '三季报超预期，维持买入',
  publishDate: '2026-11-09 00:00:00',
  stockName: '贵州茅台',
  orgSName: '中信证券',
  emRatingName: '买入',
  lastEmRatingName: '增持',
  ratingChange: 1,
  predictThisYearEps: '62.35',
  predictThisYearPe: '24.10',
  predictNextYearEps: '70.02',
  predictNextYearPe: '21.46',
  indvAimPriceT: '1800',
  indvAimPriceL: '1650',
  researcher: '张三',
  infoCode: 'AP202611090001',
}

// —— 全字段：逐项取对，数值转 number ——
{
  const [r] = rowsFrom([full])
  eq(r.title, full.title, '标题原样')
  eq(r.date, '2026-11-09', '日期截前 10 位')
  eq(r.name, '贵州茅台', '股票名取 stockName')
  eq(r.org, '中信证券', '机构取 orgSName')
  eq([r.rating, r.ratingPrev, r.ratingChange], ['买入', '增持', 1], '评级原文与本/上次变动')
  eq([r.epsThis, r.peThis, r.epsNext, r.peNext], [62.35, 24.1, 70.02, 21.46], 'EPS/PE 解析成数')
  eq([r.targetHigh, r.targetLow], [1800, 1650], '目标价上下沿')
  eq([r.researcher, r.id], ['张三', 'AP202611090001'], '研究员与 infoCode')
}

// —— 目标是空串：未知为 null，不当 0 ——
{
  const [r] = rowsFrom([{...full, indvAimPriceT: '', indvAimPriceL: '', predictNextYearEps: '-', ratingChange: null}])
  eq([r.targetHigh, r.targetLow], [null, null], '目标价空串 → null')
  eq(r.epsNext, null, '非数（-）→ null')
  eq(r.ratingChange, null, '变动没给 → null')
  eq(r.epsThis, 62.35, '别的字段不受影响')
}

// —— 数字直接给也收；没有标题的行丢掉 ——
{
  const rows = rowsFrom([
    {title: '', stockName: 'X'},
    {...full, title: '有标题', indvAimPriceT: 1800},
  ])
  eq(rows.length, 1, '没有标题的研报不算一条')
  eq(rows[0].targetHigh, 1800, '数字型目标价照收')
}

// —— 缺字段：机构/评级/研究员为 null，不填空串冒充「有值」 ——
{
  const [r] = rowsFrom([{title: '只给标题'}])
  eq([r.org, r.rating, r.ratingPrev, r.researcher, r.id], [null, null, null, null, null], '缺字段一律 null')
  eq(r.date, '', '没有日期 → 空串')
}

// —— 单位与上限 ——
eq(UNITS, {target_high: '元', target_low: '元'}, '只有目标价带单位（EPS/PE 是机构口径，写进 note）')
eq(RESEARCH_LIMIT, 20, '面板一次取 20 篇（自定）')

console.log(`research: ${n} 条断言通过`)
