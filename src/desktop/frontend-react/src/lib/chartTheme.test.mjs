import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {
  chartPalette, withAlpha, DASH_AVG, DASH_PRECLOSE, DASH_PREV,
} from './chartTheme.ts'

// 运行：node --experimental-strip-types src/lib/chartTheme.test.mjs
// Node 没有 document：chartPalette 必须走兜底，不能因为读不到 CSS 变量返回空串。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function same(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. 无 DOM 时六个新字段都有可用的浅色兜底（值与 theme.css 浅色 token 相同）
const p = chartPalette()
eq(p.dark, false, '无 data-theme 时按浅色')
eq(p.price, '#1f6fc5', '价格线浅色兜底')
eq(p.avg, '#a8600a', '均价线浅色兜底')
eq(p.prev, '#73726c', '昨日线浅色兜底')
// MA5 跟浅色主墨：直接读 theme.css 的 --fg，调色板改了不用再改这里
const lightFg = readFileSync(new URL('../styles/theme.css', import.meta.url), 'utf8').match(/--fg:\s*(#[0-9a-f]{6})/i)?.[1]
eq(p.ma5, lightFg, 'MA5 跟浅色主墨兜底（theme.css --fg）')
eq(p.ma10, '#a16207', 'MA10 浅色兜底（黄，R-WB-072 取色压暗）')
eq(p.ma20, '#a21caf', 'MA20 浅色兜底（品红）')
eq(p.ma30, '#008000', 'MA30 浅色兜底（绿，与深色 #00E600 同色相，避开阴线绿）')
eq(p.ma60, '#0e7490', 'MA60 浅色兜底（青）')
eq(p.up, '#c92a32', '既有涨色兜底不回归')
eq(p.down, '#0d7a4a', '既跌色兜底不回归')

// 2. 规范线型的精确节奏
// R-WB-065/066（2026-11-08）：MA5/10/20/30/60 全部实线，DASH_MA10/DASH_MA20 已删，
// 这里不再断言它们；分时均价 5-3、昨日 4-3、昨收 2-3 不受影响。
same(DASH_AVG, [5, 3], '均价 5-3')
same(DASH_PREV, [4, 3], '昨日线 4-3')
same(DASH_PRECLOSE, [2, 3], '昨收基线 2-3')

// 3. withAlpha：量柱 0.75、面积渐变、异动底色
eq(withAlpha('#c92a32', 0.75), 'rgba(201, 42, 50, 0.75)', '六位 hex → rgba')
eq(withAlpha('#fff', 0.75), 'rgba(255, 255, 255, 0.75)', '三位 hex → rgba')
eq(withAlpha('rgb(201, 42, 50)', 0.75), 'rgba(201, 42, 50, 0.75)', 'rgb → rgba')
eq(withAlpha('rgba(201, 42, 50, 0.9)', 0.75), 'rgba(201, 42, 50, 0.75)', 'rgba 替换 alpha')
eq(withAlpha('var(--up)', 0.75), 'var(--up)', '认不出的色值原样返回，不伪造')
eq(withAlpha('  #0d7a4a  ', 0.75), 'rgba(13, 122, 74, 0.75)', '前后空白去掉')

console.log(`PASS chartTheme: ${n} 条断言全部通过`)
