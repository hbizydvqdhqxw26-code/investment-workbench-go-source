import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {BASE_UNITS, UNIT_VOCABULARY, unitsOf} from './units.ts'
import {UNITS_BASE} from '../lib/contract.ts'

// 运行：node --experimental-strip-types src/core/units.test.mjs
// C04：TS 侧单位表与 后端仓 `src/marketdata/contracts/vectors/units.json` 逐键比对（同 G1：Go 与 Node 读同一份样例），
// 词表或基本单位任一侧漂移都会红。样例归 Router，改口径先改样例。

const VECTORS = new URL('../../../../marketdata/contracts/vectors/', import.meta.url)
const json = JSON.parse(readFileSync(new URL('units.json', VECTORS), 'utf8'))

let n = 0
const eq = (actual, expected, msg) => { assert.deepEqual(actual, expected, msg); n += 1 }

// ① 词表：值、顺序都与样例一致
eq([...UNIT_VOCABULARY], json.vocabulary, 'C04 vocabulary 与 vectors/units.json 一致')

// ② 基础单位表：键集合与每个键的值都一致
eq(Object.keys(BASE_UNITS).sort(), Object.keys(json.base).sort(), 'C04 base 键集合与 vectors/units.json 一致')
for (const [k, v] of Object.entries(json.base)) eq(BASE_UNITS[k], v, `C04 base.${k} = ${v}`)

// ③ 表里每个值都出自词表（不在词表里的单位写不进去）
for (const [k, v] of Object.entries(BASE_UNITS)) {
  assert.ok((UNIT_VOCABULARY).includes(v), `C04 base.${k} 的单位「${v}」不在词表里`)
}

// ④ unitsOf：只取表内的键，表外字段不猜单位；空输入给空对象
eq(unitsOf(['price', 'volume']), {price: '元', volume: '手'}, 'unitsOf 取表内键')
eq(unitsOf(['price', 'no_such_field']), {price: '元'}, 'unitsOf 跳过表外字段')
eq(unitsOf([]), {}, 'unitsOf 空输入给空对象')
eq(unitsOf(new Set(['pct'])), {pct: '百分数（3.5 表示 3.5%）'}, 'unitsOf 接受任意 Iterable')

// ⑤ 与 lib/contract 的同一张表：core/units 只是转发，不是第二份
eq(BASE_UNITS, UNITS_BASE, 'core/units 与 lib/contract 是同一张表')

console.log(`PASS units: ${n} 条断言全部通过`)
