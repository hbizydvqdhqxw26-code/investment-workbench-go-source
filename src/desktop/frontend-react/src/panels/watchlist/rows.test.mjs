import assert from 'node:assert/strict'
import {breadth, groupStats, rowsInGroup} from './rows.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/rows.test.mjs
// 分组过滤按归属（一只可在多组）；统计只数当前名单里的行，未取到行情的行不算涨跌家数。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

const row = (code, pct) => ({code, name: code, pct})

const rows = [row('sh600519', 2), row('sz300750', -1), row('sz300059', null)]
const memberships = [
  {stockCode: 'sh600519', groupId: 1},
  {stockCode: 'SZ300750', groupId: 1},
  {stockCode: 'sz300059', groupId: 2},
]

// 1. 分组过滤：0=全部；代码大小写不敏感（Go 侧归一成小写）
eq(rowsInGroup(rows, memberships, 0), rows, '全部原样返回')
eq(rowsInGroup(rows, memberships, 1).map(r => r.code).join('|'), 'sh600519|sz300750', '重点组两只')
eq(rowsInGroup(rows, memberships, 2).map(r => r.code).join('|'), 'sz300059', '观察组一只')
eq(rowsInGroup(rows, memberships, 9).length, 0, '空组')

// 2. 分组统计：n 是行数；均值只算有行情的行
const stats = groupStats(rows, memberships)
eq(stats[0].n, 3, '全部 3 只')
eq(stats[0].avg, 0.5, '全部均涨 (2-1)/2')
eq(stats[1].n, 2, '重点 2 只')
eq(stats[1].avg, 0.5, '重点均涨')
eq(stats[2].n, 1, '观察 1 只')
eq(stats[2].avg, undefined, '观察无行情：均值留空，不写 0')

// 3. 涨跌家数：无行情不计；0 算平
const b = breadth([row('a', 2), row('b', -1), row('c', 0), row('d', null)])
eq(b.up, 1, '涨 1')
eq(b.down, 1, '跌 1')
eq(b.flat, 1, '平 1')
eq(b.avg, (2 - 1 + 0) / 3, '均值不计未知')

// 4. 空名单
const empty = breadth([])
eq(empty.up + empty.down + empty.flat, 0, '空名单无涨跌')
eq(empty.avg, undefined, '空名单无均值')

console.log(`PASS watchlist.rows: ${n} 条断言全部通过`)
