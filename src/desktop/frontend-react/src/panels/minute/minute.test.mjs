import assert from 'node:assert/strict'
import {
  SLOTS,
  hhmm,
  isIndexCode,
  minutePacketData,
  minutePct,
  minuteScale,
  minuteSlots,
  minuteFromSpark,
  slotIndex,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/minute/minute.test.mjs
// 口径对照复盘版 MinutePanel.vue：241 格、下午 13:01 起、对称 span ×1.08、按 HH:MM 落槽。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
function near(actual, expected, msg) {
  assert.ok(Math.abs(actual - expected) < 1e-9, `${msg}: ${actual} ≠ ${expected}`)
  n++
}

const minute = (over = {}) => ({
  date: '2026-11-06',
  preClose: 100,
  showAvg: true,
  source: 'eastmoney',
  volumeUnit: 'hands',
  points: [],
  ...over,
})
const point = (t, price, avg = price, volume = 1) => ({t, price, avg, volume})

// 1. 固定槽位：09:30…11:30 + 13:01…15:00，共 241 格
eq(SLOTS.length, 241, '241 格')
eq(SLOTS[0], '09:30', '首格 09:30')
eq(SLOTS[120], '11:30', '上午末格 11:30')
eq(SLOTS[121], '13:01', '下午首格 13:01')
eq(SLOTS[240], '15:00', '末格 15:00')
eq(slotIndex('09:30'), 0, '09:30 → 0')
eq(slotIndex('11:30'), 120, '11:30 → 120')
eq(slotIndex('13:01'), 121, '13:01 → 121')
eq(slotIndex('15:00'), 240, '15:00 → 240')
eq(slotIndex('13:00'), undefined, '13:00 不是槽位')

// 2. 时间串取 HH:MM
eq(hhmm('2026-11-06 09:30'), '09:30', '日期时间串')
eq(hhmm('09:30:00'), '09:30', '带秒')
eq(hhmm(''), '', '空串')
eq(hhmm(null), '', 'null')

// 3. 指数识别与涨幅
eq(isIndexCode('sh000001'), true, '沪指')
eq(isIndexCode('sz399001'), true, '深成指')
eq(isIndexCode('bj899050'), true, '北证指数')
eq(isIndexCode('sz300750'), false, '个股不是指数')
eq(isIndexCode('bk0475'), false, '板块不是指数')
near(minutePct(101, 100), 1, '涨 1%')
near(minutePct(99, 100), -1, '跌 1%')
eq(minutePct(101, null), null, '昨收未知')
eq(minutePct(101, 0), null, '昨收为 0 不当分母')

// 4. 对称跨度：max(|p−昨收|, 昨收×0.5%) × 1.08
eq(minuteScale(minute({points: [point('09:30', 101), point('10:00', 99)]})), {base: 100, span: 1.08, hasPreClose: true}, '最大偏离 1')
eq(minuteScale(minute({points: [point('09:30', 100), point('10:00', 100)]})), {base: 100, span: 0.54, hasPreClose: true}, '平盘走 0.5% 兜底')
eq(minuteScale(minute({preClose: null, points: [point('09:30', 10), point('10:00', 11)]})), {base: 10, span: 1.08, hasPreClose: false}, '昨收未知按首点')
const zeroPc = minuteScale(minute({preClose: 0, points: [point('09:30', 10)]}))
eq(zeroPc.base, 10, '昨收 0 按首点')
eq(zeroPc.hasPreClose, false, '昨收 0 按未知')
near(zeroPc.span, 0.054, '昨收 0 的 0.5% 兜底')

// 5. 落槽：按 HH:MM、序号兜底、13:00 丢弃、方向按前一点
const slots = minuteSlots(minute({
  points: [point('09:30', 101), point('11:30', 102), point('13:01', 99), point('15:00', 100)],
}))
eq(slots.length, 241, '落槽后仍是 241')
eq(slots[0], {price: 101, avg: 101, volume: 1, up: true}, '首点比昨收')
eq(slots[120].price, 102, '11:30 落 120')
eq(slots[120].up, true, '11:30 比前一点')
eq(slots[121].price, 99, '13:01 落 121')
eq(slots[121].up, false, '13:01 下跌')
eq(slots[240].price, 100, '15:00 落 240')

const fallback = minuteSlots(minute({preClose: 4, points: [point('', 5)]}))
eq(fallback[0].price, 5, '无时间按序号兜底到 0')
eq(fallback[0].up, true, '兜底点方向')

const skipped = minuteSlots(minute({points: [point('13:00', 5)]}))
eq(skipped[121].price, null, '13:00 落不进去被丢弃')

const indexSlots = minuteSlots(minute({
  showAvg: false,
  points: [{t: '09:30', price: 101, avg: 100.5, volume: 1}],
}))
eq(indexSlots[0].avg, null, '指数不画均价')

// 6. 模型包：量单位、派生涨幅
const packet = minutePacketData('sz300750', minute({points: [point('09:30', 101)]}))
eq(packet.volume_unit, '手', '东财按手')
near(packet.points[0].change_pct, 1, '包里涨幅')
eq(minutePacketData('sz300750', null), null, '无数据为 null')

const tdx = minutePacketData('sz300750', minute({source: 'tdx', volumeUnit: 'unknown', date: null, preClose: null}))
eq(tdx.volume_unit, null, '通达信量单位未知')
eq(tdx.date, null, '通达信日期不冒充')

const tencent = minuteFromSpark({code: 'sh000001', date: '2026-11-16', pre_close: 3600, provider: '腾讯',
  points: [{time: '09:30', price: 3601.2, volume: 187}, {time: '09:31', price: null, volume: 0}]}, 'sh000001')
eq([tencent.source, tencent.date, tencent.preClose, tencent.points[0].t], ['tencent', '2026-11-16', 3600, '09:30'], '腾讯保留来源、日期、昨收与原生分钟')
eq([tencent.points[0].avg, tencent.points[0].volume, tencent.points[1].price, tencent.points[1].volume], [null, 187, null, 0], '腾讯分钟量与真实零保留，未给的价格和均价保持未知')

console.log(`PASS panels.minute: ${n} 条断言全部通过`)
