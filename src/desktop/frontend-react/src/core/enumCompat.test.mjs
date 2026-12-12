import assert from 'node:assert/strict'
import {z} from 'zod'
import {ENUM_COMPAT, compatEnum} from './enumCompat.ts'

// 运行：node --experimental-strip-types src/core/enumCompat.test.mjs
// 契约 T02：常见误写在 zod 层兼容（bottom→down、数字 1→'1'），命令拿到的都是规范值；
// 对模型可见的 schema 仍是规范枚举，别把别名当成第二套取值。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const dir = compatEnum(['left', 'right', 'up', 'down'], ENUM_COMPAT.direction)
const link = compatEnum(['1', '2', '3', '4', 'none'], ENUM_COMPAT.link)

// 1. 别名归一
eq(dir.parse('bottom'), 'down', 'bottom 当 down')
eq(dir.parse('top'), 'up', 'top 当 up')
eq(dir.parse('left'), 'left', '规范值原样')
eq(link.parse(1), '1', '数字 1 → 字符串 1')
eq(link.parse(4), '4', '数字 4 → 字符串 4')
eq(link.parse('none'), 'none', 'none 原样')

// 2. 规范以外的值照样拒绝（兼容不等于放宽）
ok(!dir.safeParse('BOTTOMx').success, '无关值不会被接受')
ok(!link.safeParse(5).success, '联动组 5 不在 1–4')
ok(!link.safeParse('9').success, '字符串 9 也不在')

// 3. 对模型可见的 schema 仍是规范枚举（别名不进 enum）
const schema = z.toJSONSchema(z.object({direction: dir, link}), {unrepresentable: 'any'})
eq(schema.properties.direction.enum, ['left', 'right', 'up', 'down'], '方向 schema 只列规范值')
eq(schema.properties.link.enum, ['1', '2', '3', '4', 'none'], '联动组 schema 只列规范值')

console.log(`PASS core.enumCompat: ${n} 条断言全部通过`)
