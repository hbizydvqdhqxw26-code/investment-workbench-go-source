import assert from 'node:assert/strict'
import {
  MIN_HEIGHT,
  MIN_WIDTH,
  applyResizeFlags,
  chromeStateJson,
  defaultChrome,
  geomOf,
  isDragTarget,
  parseChromeState,
  sameGeom,
  showsOutline,
} from './chromeState.ts'

// 运行：node --experimental-strip-types src/shell/chromeState.test.mjs
// 对应 WB-WINDOW-CHROME（R-WB-175）的 CONTRACT §2/§4：window-chrome.json 怎么读、
// 什么时候算「几何变了要写盘」、什么时候画描边。

let n = 0
function ok(cond, msg) {
  assert.ok(cond, msg)
  n++
}
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. 合法状态原样读出来（Go 给的就是这份）
eq(
  parseChromeState('{"version":1,"max":false,"normal":{"x":100,"y":100,"width":1412,"height":834}}'),
  {version: 1, max: false, normal: {x: 100, y: 100, width: 1412, height: 834}},
  'version 1 的完整状态读得出来',
)
eq(
  parseChromeState('{"version":1,"max":true,"normal":{"x":-1900,"y":40,"width":800,"height":600}}'),
  {version: 1, max: true, normal: {x: -1900, y: 40, width: 800, height: 600}},
  '副屏上的负坐标正常读（负数不是越界）',
)

// 2. 不认识的就不采用：坏 JSON / 未知版本 / 缺字段 / 类型不对 / 尺寸过小
eq(parseChromeState(''), null, '空串：没有状态')
eq(parseChromeState(null), null, 'null：没有状态')
eq(parseChromeState(undefined), null, 'undefined：没有状态')
eq(parseChromeState('{oops'), null, '坏 JSON 不猜')
eq(parseChromeState('[]'), null, '数组不是状态')
eq(parseChromeState('{"version":2,"max":false,"normal":{"x":1,"y":1,"width":900,"height":700}}'), null, '未知版本不按 1 硬读')
eq(parseChromeState('{"max":false,"normal":{"x":1,"y":1,"width":900,"height":700}}'), null, '缺 version 不猜')
eq(parseChromeState('{"version":1,"max":"yes","normal":{"x":1,"y":1,"width":900,"height":700}}'), null, 'max 不是布尔')
eq(parseChromeState('{"version":1,"max":false}'), null, '缺 normal')
eq(parseChromeState('{"version":1,"max":false,"normal":{"y":1,"width":900,"height":700}}'), null, '缺 x')
eq(parseChromeState('{"version":1,"max":false,"normal":{"x":"1","y":1,"width":900,"height":700}}'), null, 'x 是字符串')
eq(
  parseChromeState(`{"version":1,"max":false,"normal":{"x":1,"y":1,"width":${MIN_WIDTH - 1},"height":700}}`),
  null,
  '宽度小于最小可用值：当作坏状态',
)
eq(
  parseChromeState(`{"version":1,"max":false,"normal":{"x":1,"y":1,"width":900,"height":${MIN_HEIGHT - 1}}}`),
  null,
  '高度小于最小可用值：当作坏状态',
)

// 3. 小数取整（Go 理论上给整数，但 DPI 换算过来可能是 100.00000001）
eq(
  parseChromeState('{"version":1,"max":false,"normal":{"x":100.4,"y":99.6,"width":900.2,"height":700.8}}'),
  {version: 1, max: false, normal: {x: 100, y: 100, width: 900, height: 701}},
  '小数四舍五入成整数',
)
eq(parseChromeState('{"version":1,"max":false,"normal":{"x":1,"y":1,"width":1e400,"height":700}}'), null, 'Infinity 不是坐标')

// 4. 写出去的形状固定：字段顺序与 version 都按 1 写，不把读到的多余字段带回去
eq(
  chromeStateJson({version: 1, max: true, normal: {x: 10, y: 20, width: 900, height: 700}}),
  '{"version":1,"max":true,"normal":{"x":10,"y":20,"width":900,"height":700}}',
  '写盘 JSON 形状固定',
)
const extra = parseChromeState('{"version":1,"max":false,"note":"x","normal":{"x":1,"y":1,"width":900,"height":700,"zzz":9}}')
eq(chromeStateJson(extra), '{"version":1,"max":false,"normal":{"x":1,"y":1,"width":900,"height":700}}', '未知字段忽略、不回写')

// 5. 几何比较：±1px 抖动不算变，2px 算变
const g = {x: 100, y: 200, width: 1412, height: 834}
ok(sameGeom(g, {...g}), '完全相同：没变')
ok(sameGeom(g, {...g, x: 101}), '差 1px：抖动，不写盘')
ok(sameGeom(g, {...g, width: 1411}), '宽度差 1px：也算抖动')
ok(!sameGeom(g, {...g, x: 102}), '差 2px：真的动了')
ok(!sameGeom(g, {...g, height: 836}), '高度差 2px：真的动了')
ok(!sameGeom(g, null), '没有旧值：按变处理')
ok(!sameGeom(null, g), '没有新值：按变处理')
ok(sameGeom(g, {...g, x: 103}, 3), '容差可传：3px 内算没变')

// 6. Wails 的两条读数拼成一份几何
eq(geomOf({x: 12.6, y: 0.2}, {w: 1412.4, h: 833.5}), {x: 13, y: 0, width: 1412, height: 834}, 'pos + size 拼成整数几何')

// 7. 描边只在「有 Wails 运行时 + 非最大化」时画
eq(showsOutline(false, false), false, '浏览器预览不画')
eq(showsOutline(true, true), false, '最大化不画')
eq(showsOutline(true, false), true, '正常态画')

// 8. 默认值本身必须是合法状态（Go 文件不存在时也用这份）
eq(parseChromeState(chromeStateJson(defaultChrome())), defaultChrome(), '默认值能被自己读回来')

// 9. 缩放热区：关掉 enableResize 必须同时清 resizeEdge。
//    Wails 的 mousedown 先看 resizeEdge（不看 enableResize），而 resizeEdge 只有 mousemove 会清，
//    那条路在 enableResize=false 时直接 return——留着它，最大化后每次点击都会被当成缩放。
{
  const flags = {enableResize: true, resizeEdge: 'n-resize', defaultCursor: null}
  applyResizeFlags(flags, false)
  eq(flags.enableResize, false, '最大化：enableResize 关掉')
  eq(flags.resizeEdge, undefined, '最大化：resizeEdge 一并清掉（不清则点击被当成缩放）')
}
{
  const flags = {enableResize: false, resizeEdge: 'w-resize'}
  applyResizeFlags(flags, true)
  eq(flags.enableResize, true, '还原：enableResize 打开')
  eq(flags.resizeEdge, undefined, '还原：也清掉——指针不在边线时没人会重设它')
}
{
  const flags = {}
  applyResizeFlags(flags, false)
  eq(flags, {enableResize: false, resizeEdge: undefined}, '空 flags 也能处理（老运行时没有这两条）')
}

// 10. 双击最大化只认「顶栏空白」：判据与 Wails dragTest 同一口径（trim 后等于 drag）
eq(isDragTarget('drag'), true, '顶栏本身：是拖动区')
eq(isDragTarget(' drag '), true, '前后有空白也认（Wails 自己也 trim）')
eq(isDragTarget('no-drag'), false, '页签/按钮/搜索框：不是拖动区，双击不切窗口')
eq(isDragTarget(''), false, '没有该属性：不是')
eq(isDragTarget(undefined), false, 'undefined：不是')
eq(isDragTarget(null), false, 'null：不是')

console.log(`PASS chromeState: ${n} 条断言全部通过`)