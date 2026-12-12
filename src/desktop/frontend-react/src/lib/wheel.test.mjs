import assert from 'node:assert/strict'
import {canScrollX, consumeShiftWheel, shiftWheelDelta, wheelPixels} from './wheel.ts'

// 运行：node --experimental-strip-types src/lib/wheel.test.mjs
// 审计 L1/S-01 的三条规则：deltaMode 归一、Shift 按横轴、只在真消费位移时接管（边界让出）。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. deltaMode 归一：0 像素 / 1 行 × 行高 / 2 页 × 视口高
eq(wheelPixels({deltaX: 0, deltaY: 100, deltaMode: 0}), {x: 0, y: 100}, '像素模式原样')
eq(wheelPixels({deltaX: 0, deltaY: 3, deltaMode: 1}, {lineHeight: 20}), {x: 0, y: 60}, '行模式 × 行高')
eq(wheelPixels({deltaX: 0, deltaY: 3, deltaMode: 1}), {x: 0, y: 48}, '行模式没给行高时用 16')
eq(wheelPixels({deltaX: 0, deltaY: 1, deltaMode: 2}, {pageHeight: 800}), {x: 0, y: 800}, '页模式 × 视口高')
eq(wheelPixels({deltaX: 0, deltaY: 1, deltaMode: 2}), {x: 0, y: 600}, '页模式没给视口高时用 600')
eq(wheelPixels({deltaX: 2, deltaY: -1, deltaMode: 1}, {lineHeight: 10}), {x: 20, y: -10}, '两轴分别换算')
eq(wheelPixels({deltaX: 0, deltaY: 7, deltaMode: 9}), {x: 0, y: 7}, '不认识的模式按像素（不吞滚轮）')
eq(wheelPixels({deltaX: Number.NaN, deltaY: 7, deltaMode: 0}), {x: 0, y: 7}, 'NaN 分量当 0')

// 2. 同一个 deltaY，三种模式位移不同（审计判据 a 的原话）
{
  const d = {deltaX: 0, deltaY: 3}
  const px = shiftWheelDelta({...d, deltaMode: 0})
  const ln = shiftWheelDelta({...d, deltaMode: 1}, {lineHeight: 18})
  const pg = shiftWheelDelta({...d, deltaMode: 2}, {pageHeight: 400})
  eq([px, ln, pg], [3, 54, 1200], '同 deltaY=3：像素 3 / 行 54 / 页 1200')
}

// 3. Shift 按横轴：对角输入以 deltaX 为准，deltaX 为 0 才用 deltaY
eq(shiftWheelDelta({deltaX: 30, deltaY: -100, deltaMode: 0}), 30, '对角输入取横轴')
eq(shiftWheelDelta({deltaX: 0, deltaY: -100, deltaMode: 0}), -100, '只有竖轴时退化用竖轴')
eq(shiftWheelDelta({deltaX: -12, deltaY: 3, deltaMode: 1}, {lineHeight: 10}), -120, '横轴也按行换算')

// 4. 只在真消费位移时接管；到边界让出
eq(consumeShiftWheel(50, 100, 30), {next: 80, dx: 30, handled: true}, '中间：消费整段')
eq(consumeShiftWheel(90, 100, 30), {next: 100, dx: 10, handled: true}, '贴边：消费到边')
eq(consumeShiftWheel(100, 100, 30), {next: 100, dx: 0, handled: false}, '在最右继续往外：不接管（让外层收到）')
eq(consumeShiftWheel(0, 100, -30), {next: 0, dx: 0, handled: false}, '在最左继续往外：不接管')
eq(consumeShiftWheel(0, 0, 30), {next: 0, dx: 0, handled: false}, '滚不动（max=0）：不接管')
eq(consumeShiftWheel(0, 100, 0), {next: 0, dx: 0, handled: false}, '位移 0：不接管')
eq(consumeShiftWheel(0, 100, Number.NaN), {next: 0, dx: 0, handled: false}, 'NaN：不接管')
eq(consumeShiftWheel(-5, 100, 10), {next: 5, dx: 10, handled: true}, '越界位置先夹回 0 再算')
eq(consumeShiftWheel(50, 100, -200), {next: 0, dx: -50, handled: true}, '整段滚过左端：夹到 0 仍算消费')

// 5. 能不能横滚（找最近可滚祖先时用）
eq(canScrollX({scrollWidth: 400, clientWidth: 300}), true, '内容宽过容器')
eq(canScrollX({scrollWidth: 301, clientWidth: 300}), false, '1px 内算没溢出（与 thumb 的判据一致）')
eq(canScrollX({scrollWidth: 0, clientWidth: 0}), false, '空元素')
eq(canScrollX(null), false, 'null')

console.log(`PASS wheel: ${n} 条断言全部通过`)
