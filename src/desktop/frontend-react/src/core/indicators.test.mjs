import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {
  INDICATORS,
  indicatorById,
  indicatorsOfPanel,
  metricById,
  metricDeltaText,
  metricPositionNote,
  metricPositionText,
  metricDeltaTone,
  metricPrevTag,
  metricPrevText,
  metricRows,
  metricValueText,
  metricValueNote,
  PERCENT_UNIT,
} from './indicators.ts'

// 运行：node --experimental-strip-types src/core/indicators.test.mjs
// 口径：contracts/indicators.json（R-WB-205/206 FR-01）与 Go data.PrevMetric 的 wire 形状。
// 视图、getSnapshot 与侧栏模型都走这里的 metricRows，本测试就是「同一份投影」的自证。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }

// 1. 镜像逐字段等于契约（字段名、顺序、单位原文、精度、对比口径、好坏方向）
const contract = JSON.parse(readFileSync(new URL('../../../../marketdata/contracts/indicators.json', import.meta.url), 'utf8'))
eq(INDICATORS, contract.indicators, '前端镜像 = contracts/indicators.json')
eq(INDICATORS.length, 11, '首批 11 项')
eq(indicatorsOfPanel('sentiment').map(i => i.id), ['zt_count', 'zb_count', 'dt_count', 'seal_rate', 'max_board'])
eq(indicatorsOfPanel('breadth').map(i => i.id), ['up_count', 'flat_count', 'down_count', 'median_pct'])
eq(indicatorsOfPanel('markettemp').map(i => i.id), ['amount_total', 'sh_index_pct'])
eq(indicatorsOfPanel('sentiment').length + indicatorsOfPanel('breadth').length + indicatorsOfPanel('markettemp').length, 11)
eq(indicatorById('amount_total')?.unit, '元')
eq(indicatorById('max_board')?.unit, '板')
eq(indicatorById('median_pct')?.compare_mode, 'prev_close')
eq(indicatorById('sh_index_pct')?.compare_mode, 'prev_same_time')

// 2. Go wire 夹具：10 项正常对比 + median_pct 前值不可用（本地批次不存中位数）+ 1 项真实 0
const wire = {
  as_of: '2026-11-06 15:00:05',
  trade_date: '2026-11-06',
  prev_date: '2026-11-05',
  phase: 'closed',
  metrics: [
    {id: 'zt_count', compare_mode: 'prev_close', value: 44, prev_value: 93, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: -49, delta_pct: -52.69},
    {id: 'zb_count', compare_mode: 'prev_close', value: 20, prev_value: 19, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: 1, delta_pct: 5.26},
    {id: 'dt_count', compare_mode: 'prev_close', value: 0, prev_value: 0, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: 0, delta_pct: 0},
    {id: 'seal_rate', compare_mode: 'prev_close', value: 68.75, prev_value: 83.04, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: -14.29, delta_pct: -17.21},
    {id: 'max_board', compare_mode: 'prev_close', value: 4, prev_value: 7, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: -3, delta_pct: -42.86},
    {id: 'up_count', compare_mode: 'prev_close', value: 2680, prev_value: 2100, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: 580, delta_pct: 27.62},
    {id: 'flat_count', compare_mode: 'prev_close', value: 420, prev_value: 180, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: 240, delta_pct: 133.33},
    {id: 'down_count', compare_mode: 'prev_close', value: 2082, prev_value: 2900, prev_date: '2026-11-05', prev_as_of: '2026-11-05', prev_status: 'ok', delta: -818, delta_pct: -28.21},
    {id: 'median_pct', compare_mode: 'prev_close', value: 0.62, prev_value: null, prev_date: '2026-11-05', prev_as_of: '', prev_status: 'unavailable', prev_reason: '本地复盘批次不保存涨跌中位数', delta: null},
    {id: 'amount_total', compare_mode: 'prev_same_time', value: 798500000000, prev_value: 862600000000, prev_date: '2026-11-05', prev_as_of: '2026-11-05 15:00', prev_at: '15:00', prev_status: 'ok', delta: -64100000000, delta_pct: -7.43},
    {id: 'sh_index_pct', compare_mode: 'prev_same_time', value: -0.23, prev_value: 0.28, prev_date: '2026-11-05', prev_as_of: '2026-11-05 15:00', prev_at: '15:00', prev_status: 'ok', delta: -0.51, delta_pct: -182.14},
  ],
  units: {amount_total: '元', sh_index_pct: PERCENT_UNIT},
  errors: {},
}

// 3. 同一份投影：三个面板合起来仍是 11 项，值原样下发（不改算、不换键）
const s = metricRows(wire, 'sentiment')
const b = metricRows(wire, 'breadth')
const m = metricRows(wire, 'markettemp')
eq([s, b, m].map(rows => rows.length), [5, 4, 2], '三面板 5/4/2')
eq([...s, ...b, ...m].map(r => r.id).sort(), INDICATORS.map(i => i.id).sort(), '合起来 11 项全覆盖')
eq(metricById(s, 'zt_count'), {
  id: 'zt_count', label: '涨停数', unit: '家', precision: 0, compare_mode: 'prev_close', higher_is: 'up',
  value: 44, value_reason: null, prev_value: 93, prev_date: '2026-11-05',
  prev_as_of: '2026-11-05', prev_at: null, prev_status: 'ok', prev_reason: null, delta: -49, delta_pct: -52.69,
  position: null,
}, 'zt_count 原样（旧后端不下发位置：position 为 null）')
eq(metricById(m, 'amount_total')?.prev_at, '15:00', '昨同期时点由 Go 给，不在前端切串')
eq(metricById(m, 'amount_total')?.compare_mode, 'prev_same_time')

// 4. 不可用：prev 为 null 就是 null，prev_status=unavailable，原因保留；绝不变成 0
const med = metricById(b, 'median_pct')
eq(med?.value, 0.62, '今日值照常')
eq(med?.prev_value, null, 'prev 未知是 null')
eq(med?.prev_status, 'unavailable')
eq(med?.prev_reason, '本地复盘批次不保存涨跌中位数')
eq(metricPrevText(med), '—', '未知显示 —')
eq(metricDeltaText(med), '', '没有 delta 不显示 0')
ok(!metricPrevText(med).includes('0'), '不写「昨 0」')

// 5. 真实 0 保留为 0（涨停/跌停 0 家不是未知）
const dt = metricById(s, 'dt_count')
eq(dt?.value, 0, '真实 0')
eq(dt?.prev_value, 0)
eq(metricValueText(dt), '0家')
eq(metricPrevText(dt), '0家')
eq(metricDeltaText(dt), '0家', '变化 0 照实写 0')

// 6. 缺项：整行按未知给原因，不补 0
const partial = metricRows({...wire, metrics: wire.metrics.filter(x => x.id !== 'max_board')}, 'sentiment')
const mb = metricById(partial, 'max_board')
eq(mb?.value, null)
eq(mb?.prev_status, 'unavailable')
eq(mb?.prev_reason, '本次没有下发该指标')
eq(metricValueText(mb), '—')
eq(metricValueNote(mb), '本次没有下发该指标')
eq(metricPrevTag(mb), '昨')
eq(metricRows(null, 'breadth').every(r => r.value == null && r.prev_status === 'unavailable'), true, '没有包时全未知')

// 7. prev_status=ok 却没给 prev_value：按不可用处理，不拿 0 冒充
const broken = metricRows({...wire, metrics: wire.metrics.map(x => x.id === 'up_count' ? {...x, prev_value: null} : x)}, 'breadth')
const up = metricById(broken, 'up_count')
eq(up?.prev_value, null)
eq(up?.prev_status, 'unavailable')
ok(!!up?.prev_reason, '缺值也有原因')
eq(metricPrevText(up), '—')

// 8. 显示口径：单位/精度/符号
eq(metricValueText(metricById(s, 'seal_rate')), '68.8%', '百分数按注册精度 1 位')
eq(metricValueText(metricById(b, 'median_pct')), '0.62%', '中位数 2 位')
eq(metricValueText(metricById(m, 'sh_index_pct')), '-0.23%', '负涨幅带负号')
eq(metricValueText({...metricById(m, 'sh_index_pct'), value: 0.28}), '+0.28%', '涨幅正数带 +')
eq(metricValueText(metricById(m, 'amount_total')), '7985.00亿', '元在视图里换亿')
eq(metricValueText(metricById(s, 'max_board')), '4板', '最高板单位用「板」')
eq(metricValueText(metricById(b, 'up_count')), '2,680家', '家数带千分位')
eq(metricValueText({...metricById(s, 'seal_rate'), value: null}), '—')
eq(metricDeltaText(metricById(s, 'seal_rate')), '-14.3pp', '百分点差写 pp')
eq(metricDeltaText(metricById(b, 'up_count')), '+580家')
eq(metricDeltaText(metricById(m, 'amount_total')), '-641.00亿')
eq(metricDeltaText(metricById(m, 'sh_index_pct')), '-0.51pp')

// 9. 昨值标签：昨收 / 昨同期 HH:MM / 不可用只写「昨」
eq(metricPrevTag(metricById(s, 'zt_count')), '昨收')
eq(metricPrevTag(metricById(m, 'amount_total')), '昨同期 15:00')
eq(metricPrevTag(med), '昨')
// prev_same_time 盘前回退昨收：prev_at 为空 → 仍按「昨收」标注（契约 notes 第 4 条）
const fallback = metricRows({...wire, metrics: wire.metrics.map(x => x.id === 'amount_total' ? {...x, prev_at: undefined, prev_as_of: '2026-11-05'} : x)}, 'markettemp')[0]
eq(metricPrevTag(fallback), '昨收')

// 10. 变化方向只看 higher_is（好坏），不是价格涨跌
eq(metricDeltaTone(metricById(s, 'zt_count')), 'down', '涨停变少 = 坏')
eq(metricDeltaTone(metricById(s, 'zb_count')), 'down', '炸板变多 = 坏')
eq(metricDeltaTone(metricById(s, 'dt_count')), 'flat', '变化 0 不染色')
eq(metricDeltaTone(metricById(b, 'down_count')), 'up', '下跌家数变少 = 好')
eq(metricDeltaTone(metricById(b, 'flat_count')), 'flat', 'higher_is=none 不判好坏')
eq(metricDeltaTone(metricById(m, 'amount_total')), 'flat', '成交额不判好坏')

// 11. 快照形状：11 行的 id/value/prev_value/prev_as_of/compare_mode/prev_status/delta 逐字段可取，
//     与视图同一份对象；序列化后 null 与 0 不互换（G2 的外壳校验在预览页 contract_packet_check 里跑）。
const rows = [...s, ...b, ...m]
const round = JSON.parse(JSON.stringify(rows))
eq(round.map(r => [r.id, r.value, r.prev_value, r.prev_as_of, r.compare_mode, r.prev_status, r.delta]),
  rows.map(r => [r.id, r.value, r.prev_value, r.prev_as_of, r.compare_mode, r.prev_status, r.delta]), '序列化不改值')
ok(round.find(r => r.id === 'median_pct').prev_value === null, 'null 仍是 null')
ok(round.find(r => r.id === 'dt_count').value === 0, '0 仍是 0')

// 12. 位置（分位）：Go 算好原样取；样本为 0 不给分位；盘中加提示；没有历史不占行
const withPos = (position, phase = 'closed') => metricRows({...wire, phase, metrics: wire.metrics.map(w => (w.id === 'zt_count' ? {...w, position} : w))}, 'sentiment')
const zt = p => metricById(p, 'zt_count')
let pr = withPos({pct: 81.25, samples: 16, from: '2026-10-15', to: '2026-11-05', basis: 'close'})
eq(zt(pr).position, {pct: 81.25, samples: 16, from: '2026-10-15', to: '2026-11-05', reason: null, intraday: false}, '位置原样')
eq(metricPositionText(zt(pr)), '81分位', '短文案取整')
ok(metricPositionNote(zt(pr)).includes('16 个交易日') && metricPositionNote(zt(pr)).includes('250 日'), '说明写样本数，并提示 250 日还在补')
pr = withPos({pct: 81, samples: 16}, 'continuous')
ok(metricPositionNote(zt(pr)).includes('盘中'), '盘中提示今日值偏低')
pr = withPos({pct: null, samples: 3, reason: '历史样本不足 5 天，暂不给分位'})
eq(metricPositionText(zt(pr)), '样本 3 天', '样本不足只写样本数')
ok(metricPositionNote(zt(pr)).includes('不足'), '原因进说明')
pr = withPos({pct: 50, samples: 0, reason: '四池归档里没有更早的交易日'})
eq(zt(pr).position.pct, null, '样本为 0 时即使给了 pct 也不认')
eq(metricPositionText(zt(pr)), null, '没有历史不占行')
eq(metricPositionNote(zt(pr)), '分位：四池归档里没有更早的交易日')
eq(withPos({pct: 140, samples: 9}).find(r => r.id === 'zt_count').position.pct, 100, '分位夹在 0–100')

console.log(`PASS indicators: ${n} 条断言全部通过`)
