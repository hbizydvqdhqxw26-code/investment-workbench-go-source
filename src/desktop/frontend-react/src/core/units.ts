// C04 单位表在 core 层的入口（R-WB-204）。词表与基础单位只有一份，定义在 `src/lib/contract.ts`；
// 本文件不另写一份键值，只做转发与按字段取单位的工具。
// 与 `contracts/vectors/units.json` 的逐键比对在 `units.test.mjs`（同 G1：Go 与 Node 读同一份样例）。

import {UNITS_BASE} from '../lib/contract.ts'

export {UNIT_VOCABULARY, UNITS_BASE as BASE_UNITS} from '../lib/contract.ts'

/** 按字段名取基本单位：只返回 base 表里有的键；表外的字段不猜单位，由调用方决定是否补。 */
export function unitsOf(keys: Iterable<string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const k of keys) {
    const u = UNITS_BASE[k]
    if (u) out[k] = u
  }
  return out
}
