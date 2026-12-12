import assert from 'node:assert/strict'
import {nextMenuIndex} from './menuModel.ts'

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 键盘索引循环与边界
eq(nextMenuIndex(-1, 0, 'ArrowDown'), -1, '空菜单回 -1')
eq(nextMenuIndex(-1, 4, 'ArrowDown'), 0, '未激活时按 ↓ 进首项')
eq(nextMenuIndex(-1, 4, 'ArrowUp'), 3, '未激活时按 ↑ 进末项')
eq(nextMenuIndex(0, 4, 'ArrowUp'), 3, '首项按 ↑ 循环到末项')
eq(nextMenuIndex(3, 4, 'ArrowDown'), 0, '末项按 ↓ 循环到首项')
eq(nextMenuIndex(2, 4, 'Home'), 0, 'Home 到首项')
eq(nextMenuIndex(1, 4, 'End'), 3, 'End 到首项')

console.log(`PASS ui.menuModel: ${n} 条断言全部通过`)
