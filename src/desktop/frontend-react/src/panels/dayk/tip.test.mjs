import assert from 'node:assert/strict'
import {
  axisPointers, CHART_TIP_EDGE_PAD, CHART_TIP_HIDE_DELAY_MS, CHART_TIP_SHOW_DELAY_MS,
  fmtPricePointer, fmtYiPointer, installTipCalm, tipPosition, tipPositionFixed,
} from './tip.ts'

// 运行：node --experimental-strip-types src/panels/dayk/tip.test.mjs
// 对应 WB-CHART-TIP-CALM-FE 验收 g：延迟常量、固定右下定位、「每方向只有一条轴开指针标签」、标签格式化。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. 延迟：三个图表共用的两个常量（用户 R-WB-130「悬停改 1s」「鼠标挪动就消失」）
eq(CHART_TIP_SHOW_DELAY_MS, 1000, '出框 1 秒')
eq(CHART_TIP_HIDE_DELAY_MS, 0, '离开即收')
eq(CHART_TIP_EDGE_PAD, 10, '右下内边距 10px')

// 2. 定位：只由绘图区与框的尺寸决定，和光标位置无关（签名里根本没有 pt）
eq(tipPositionFixed({contentSize: [200, 100], viewSize: [800, 600]}), [590, 490], '右下角 = viewSize - contentSize - 10')
eq(tipPositionFixed({contentSize: [160, 60], viewSize: [400, 300]}), [230, 230], '窄格同一规则')
eq(tipPositionFixed({contentSize: [200, 100], viewSize: [150, 120]}), [6, 10], '框比绘图区还大时兜底到左上 6px')
eq(tipPositionFixed({contentSize: [0, 0], viewSize: [300, 200]}), [290, 190], '空内容也落在右下')

// 2b. 挂给 tooltip.position 的包装：echarts 的实参是 (point, params, dom, rect, size)，尺寸在第 5 个
//     ——直接把 tipPositionFixed 挂上去会把光标坐标当 size，解构出 undefined（真浏览器里框会退回正中）
eq(tipPosition([100, 120], [], {}, {}, {contentSize: [200, 100], viewSize: [800, 600]}), [590, 490], '第 5 个参数才是尺寸')
eq(tipPosition([100, 120], [], {}, {}, {contentSize: [160, 60], viewSize: [400, 300]}), [230, 230], '光标位置不参与计算')
eq(tipPosition([5, 5]), [6, 6], '拿不到 size 时兜底左上，不返回 undefined')

// 3. 每方向只有一条轴画指针标签（分时 2×x/3×y、日K 2×2、大盘温度 1×2 与 1×1）
const countOn = (cfgs) => cfgs.filter(c => c.label.show).length
const shown = (cfgs) => cfgs.map(c => c.label.show)

eq(shown(axisPointers(2, 1)), [false, true], '分时/日K 的 x：只有最下面那条开')
eq(shown(axisPointers(3, 0)), [true, false, false], '分时的 y：只有左价格轴开')
eq(shown(axisPointers(2, 0)), [true, false], '日K 的 y：价格轴开、量图隐藏轴关')
eq(shown(axisPointers(1, 0)), [true], '大盘温度单轴开')
for (const [count, keep] of [[2, 1], [3, 0], [2, 0], [1, 0]]) {
  eq(countOn(axisPointers(count, keep)), 1, `${count} 条轴里恰好 1 条开（keep=${keep}）`)
}

// formatter 只挂在开着的那条轴上
const withFmt = axisPointers(2, 0, fmtPricePointer(2))
eq(typeof withFmt[0].label.formatter, 'function', '开着的那条带 formatter')
eq(withFmt[1].label.formatter, undefined, '关掉的不带 formatter')
eq(withFmt[1].label, {show: false}, '关掉的只有 show:false')
eq(axisPointers(1, 0)[0].label, {show: true}, '不传 formatter 时不凭空加字段')

// 4. 价格标签：按轴精度，不贴内部浮点（截图里的 4,159.742736866370 / 3,696.2541343448275494）
eq(fmtPricePointer(2)(4159.742736866370), '4159.74', '分时/日K 两位')
eq(fmtPricePointer(3)(12.3456), '12.346', '三位小数的标的照标的小数位')
eq(fmtPricePointer(2)({value: 3696.2541343448275494}), '3696.25', '指数两位（axisPointer 传 {value}）')
eq(fmtPricePointer(2)(null), '—', '未知不硬凑数字')
eq(fmtPricePointer(2)('abc'), '—', '非数值不硬凑数字')

// 5. 成交额标签（值单位已是亿）：同样不贴浮点，≥1 万亿写万亿
eq(fmtYiPointer(88.4), '88亿', '整数亿')
eq(fmtYiPointer({value: 12345.6}), '1.23万亿', '≥1 万亿改口径')
eq(fmtYiPointer(null), '—', '未知')

// 6. 移动即收框：mousemove 一响就 dispatch hideTip（假图表，验监听挂上了、动作发对了）
{
  const handlers = {}
  const actions = []
  const fake = {
    getZr: () => ({on: (name, cb) => { (handlers[name] ||= []).push(cb) }}),
    dispatchAction: a => actions.push(a.type),
  }
  installTipCalm(fake)
  eq(Object.keys(handlers), ['mousemove'], '只挂 mousemove 一个事件')
  eq(handlers.mousemove.length, 1, '挂一次')
  eq(actions, [], '装配时不发动作')
  handlers.mousemove[0]()
  handlers.mousemove[0]()
  eq(actions, ['hideTip', 'hideTip'], '每移动一次收一次框')
}

console.log(`tip.test.mjs: ${n} 项通过`)
