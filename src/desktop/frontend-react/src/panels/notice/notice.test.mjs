import assert from 'node:assert/strict'
import {NOTICE_LIMIT, UNITS, rowsFrom} from './model.ts'

// 运行：node --experimental-strip-types src/panels/notice/notice.test.mjs
// 公告：源行 → 行的取法（codes[0] / columns[0] / 日期截 10 位）与「没有标题的行不算一条」。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// —— 源行取法：与 Go wbNoticeRow 同一取法 ——
{
  const rows = rowsFrom([{
    title: '关于回购股份的进展公告',
    notice_date: '2026-11-10 00:00:00',
    art_code: 'AN202611100001',
    columns: [{column_name: '回购'}],
    codes: [{stock_code: '600519', short_name: '贵州茅台'}],
    extra_that_frontend_does_not_use: 1,
  }])
  eq(rows.length, 1, '一行进一行出')
  eq(rows[0].code, '600519', '代码取 codes[0]')
  eq(rows[0].name, '贵州茅台', '简称取 codes[0]')
  eq(rows[0].date, '2026-11-10', '日期截前 10 位（与 wbShortDate 同口径）')
  eq(rows[0].type, '回购', '类型取 columns[0].column_name')
  eq(rows[0].id, 'AN202611100001', 'id 是 art_code')
  eq(Object.keys(rows[0]).sort(), ['code', 'date', 'id', 'name', 'title', 'type'], '不多带源里的其它字段')
}

// —— 一条公告挂多只：只取第一只（与 Go 同） ——
{
  const [r] = rowsFrom([{title: '对子公司担保', codes: [{stock_code: '000001', short_name: '平安银行'}, {stock_code: '000002', short_name: '万科A'}]}])
  eq([r.code, r.name], ['000001', '平安银行'], '多只挂靠取第一只')
}

// —— 缺字段：未知为 null / 空串，不编值 ——
{
  const [r] = rowsFrom([{title: '只给了标题'}])
  eq(r.type, null, '没有 columns → type 为 null')
  eq(r.id, null, '没有 art_code → id 为 null')
  eq([r.code, r.name], ['', ''], '没有 codes → 码/名为空串（源没给）')
  eq(r.date, '', '没有日期 → 空串，不按本机日期补')
}

// —— 没有标题的行直接丢掉：点不开也认不出 ——
{
  const rows = rowsFrom([
    {title: '', codes: [{stock_code: '600000'}]},
    {title: '   ', art_code: 'X'},
    {title: '有标题', art_code: 'Y'},
  ])
  eq(rows.length, 1, '空标题（含纯空白）不算一条公告')
  eq(rows[0].title, '有标题', '留下的那一条')
}

// —— 数字型字段当字符串收（源有时给数字） ——
{
  const [r] = rowsFrom([{title: 'T', art_code: 123456, columns: [{column_name: 7}], codes: [{stock_code: 600519, short_name: '茅台'}]}])
  eq([r.id, r.type, r.code, r.name], ['123456', '7', '600519', '茅台'], '数字字段统一成字符串')
}

// —— 单位表为空：公告没有数值字段 ——
eq(UNITS, {}, '公告不给用不上的单位')
eq(NOTICE_LIMIT, 30, '面板一次取 30 条（自定）')

console.log(`notice: ${n} 条断言通过`)
