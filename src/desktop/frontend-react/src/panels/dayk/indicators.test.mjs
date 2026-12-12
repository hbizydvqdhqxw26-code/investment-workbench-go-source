import assert from 'node:assert/strict'
import {
  DEFAULT_SELECTION,
  INDICATOR_PARAMS,
  defaultWindow,
  indicatorRowAt,
  indicatorRowsOf,
  indicatorSeries,
  selectionOf,
  windowRange,
} from './indicators.ts'
import {maSeries} from './ma.ts'

// 运行：node --experimental-strip-types src/panels/dayk/indicators.test.mjs
// FR-05：五类指标的唯一实现。120 根冻结样本上锁死数值——
// 样本不足一律 null（绝不填 0），BOLL 中轨与 ma.ts 的 MA20 逐位相同，
// 快照里 visible/cursor 的行只含当前选择用到的字段、且与 indicators 数组逐点相等。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (c, msg) => { assert.ok(c, msg); n += 1 }

// 冻结样本：只由下标决定（正弦 + 线性项 + 周期取模），改公式等于改基线。
// 价格按 DayKBar 的口径先取整到分再算指标（与投影层一致）；第 5、22、39… 根的成交量是 null。
function bar(i) {
  const close = 10 + Math.sin(i / 7) * 1.2 + i * 0.02
  const high = close + 0.15 + ((i * 3) % 4) * 0.02
  const low = close - 0.18 - ((i * 5) % 3) * 0.03
  const volume = i % 17 === 5 ? null : 1000 + ((i * 37) % 500)
  return {day: `d${String(i).padStart(3, '0')}`, close: +close.toFixed(2), high: +high.toFixed(2), low: +low.toFixed(2), volume}
}
const bars = Array.from({length: 120}, (_, i) => bar(i))
const round = v => Math.round(v * 100) / 100
const ind = indicatorSeries(bars, round)

// 1. 形状与默认：与 bars 等长；空输入不炸
eq(ind.length, bars.length, '指标数组与 K 线等长')
eq(indicatorSeries([], round), [], '空数据没有指标点')
eq(DEFAULT_SELECTION.main, ['MA'], '默认主图 MA')
eq(DEFAULT_SELECTION.sub, 'VOL', '默认副图 VOL')
eq(INDICATOR_PARAMS.boll, {n: 20, k: 2}, 'BOLL(20,2)')
eq(INDICATOR_PARAMS.macd, {fast: 12, slow: 26, signal: 9}, 'MACD(12,26,9)')
eq(INDICATOR_PARAMS.kdj, {n: 9, k: 3, d: 3}, 'KDJ(9,3,3)')

// 2. 选择解析：老存档没有参数按默认；显式 null = 不画副图；坏值不冒充
eq(selectionOf(undefined), {main: ['MA'], sub: 'VOL'}, '没设置过 = 默认 MA+VOL')
eq(selectionOf({main: ['BOLL'], sub: null}), {main: ['BOLL'], sub: null}, '显式 sub:null = 只要主图')
eq(selectionOf({main: ['X'], sub: 'ZZZ'}), {main: [], sub: 'VOL'}, '坏值：未知主图丢弃、未知副图回默认')
eq(selectionOf({main: ['MA', 'MA', 'BOLL']}).main, ['MA', 'BOLL'], '主图去重')

// 3. BOLL(20,2)：不足 20 根为 null；20 根起有值；中轨与 ma.ts 的 MA20 逐位相同
eq([ind[18].boll_mid, ind[18].boll_upper, ind[18].boll_lower], [null, null, null], '第 19 根（i=18）样本不足＝null')
eq([ind[19].boll_mid, ind[19].boll_upper, ind[19].boll_lower], [11, 11.84, 10.17], '第 20 根（i=19）BOLL 冻结值')
eq([ind[119].boll_mid, ind[119].boll_upper, ind[119].boll_lower], [12.24, 13.62, 10.87], '末根 BOLL 冻结值')
const ma20 = maSeries(bars.map(b => b.close), 20, round)
let bollDiff = 0
for (let i = 0; i < bars.length; i++) if (ind[i].boll_mid !== ma20[i]) bollDiff += 1
eq(bollDiff, 0, 'BOLL 中轨 = MA20（与 ma.ts 同一算法、同一取整）')

// 4. VOL 均量线：窗口里有未知就整体未知，不把未知当 0
eq([ind[4].vol_ma5, ind[4].vol_ma10], [1074, null], '第 5 根：MA5 有值、MA10 样本不足 null')
eq([ind[9].vol_ma5, ind[9].vol_ma10], [null, null], '第 10 根：窗口含第 5 根的未知量 → MA5 也 null')
eq([ind[10].vol_ma5, ind[10].vol_ma10], [1296, null], '第 11 根：未知量滑出 MA5 窗口后恢复有值')
eq([ind[21].vol_ma5, ind[22].vol_ma5], [1203, null], '未知量进入窗口的那根起为 null（第 22 根含第 22 根的未知量）')

// 5. MACD(12,26,9)：前 26 根 null；DIF/DEA/柱冻结值；柱 = 2×(DIF−DEA)（差在 3 位取整内）
eq([ind[24].macd_dif, ind[24].macd_dea, ind[24].macd_hist], [null, null, null], '第 25 根（i=24）慢线样本不足＝null')
eq([ind[25].macd_dif, ind[25].macd_dea, ind[25].macd_hist], [-0.078, -0.078, 0], '第 26 根（i=25）MACD 冻结值')
eq([ind[26].macd_dif, ind[26].macd_dea, ind[26].macd_hist], [-0.13, -0.089, -0.083], '第 27 根 MACD 冻结值')
eq([ind[119].macd_dif, ind[119].macd_dea, ind[119].macd_hist], [-0.254, -0.08, -0.348], '末根 MACD 冻结值')
ok(Math.abs(ind[119].macd_hist - 2 * (ind[119].macd_dif - ind[119].macd_dea)) <= 0.002, '柱 = 2×(DIF−DEA)（3 位取整内）')

// 6. KDJ(9,3,3)：前 9 根 null；K/D 在 0–100，J 可以越界；冻结值
eq([ind[7].kdj_k, ind[7].kdj_d, ind[7].kdj_j], [null, null, null], '第 8 根（i=7）样本不足＝null')
eq([ind[8].kdj_k, ind[8].kdj_d, ind[8].kdj_j], [63.502, 54.501, 81.505], '第 9 根（i=8）KDJ 冻结值')
eq([ind[119].kdj_k, ind[119].kdj_d, ind[119].kdj_j], [16.194, 16.028, 16.526], '末根 KDJ 冻结值')
ok(ind.every(p => p.kdj_k == null || (p.kdj_k >= 0 && p.kdj_k <= 100)), 'K 恒在 0–100')
ok(ind.every(p => p.kdj_d == null || (p.kdj_d >= 0 && p.kdj_d <= 100)), 'D 恒在 0–100')

// 7. 快照口径：visible/cursor 只含当前选择用到的字段，值与 indicators 同一份
const d = {bars, indicators: ind}
const bollKdj = selectionOf({main: ['BOLL'], sub: 'KDJ'})
eq(Object.keys(indicatorRowsOf(d, bollKdj, 119, 119)[0]).sort(), ['boll_lower', 'boll_mid', 'boll_upper', 'day', 'kdj_d', 'kdj_j', 'kdj_k'], '只导出选中的指标字段')
eq(indicatorRowsOf(d, bollKdj, 119, 119)[0], {day: bars[119].day, boll_mid: 12.24, boll_upper: 13.62, boll_lower: 10.87, kdj_k: 16.194, kdj_d: 16.028, kdj_j: 16.526}, '行值与 indicators 逐点相等')
eq(indicatorRowAt(d, bollKdj, null), null, '没有光标 = null')
eq(indicatorRowAt(d, bollKdj, '没有这一天'), null, '光标不在数据里 = null')
eq(indicatorRowsOf(d, bollKdj, 5, 3), [], 'from > to 返回空')

// 7b. 全序列逐点相等（FR-05「渲染序列与 getSnapshot 逐点相等」）：
// 与投影层同构——MA 挂在 bars 上（projection.ts 依次跑 ma.ts），其余在 indicators；
// 图上 series 读的就是这两份，快照行也只从这两份抄。四种副图各扫 120 根，含样本不足的 null 段。
const maLines = [5, 10, 20, 30, 60].map(n => maSeries(bars.map(b => b.close), n, round))
const barsFull = bars.map((b, i) => ({...b, ma5: maLines[0][i], ma10: maLines[1][i], ma20: maLines[2][i], ma30: maLines[3][i], ma60: maLines[4][i]}))
const dFull = {bars: barsFull, indicators: ind}
ok(barsFull[58].ma60 === null && barsFull[59].ma60 !== null, 'MA60：第 59 根样本不足为 null，第 60 根起有值')
let diff = 0
for (const sub of ['VOL', 'MACD', 'KDJ', null]) {
  const selAll = selectionOf({main: ['MA', 'BOLL'], sub})
  const rows = indicatorRowsOf(dFull, selAll, 0, 119)
  eq(rows.length, 120, `副图 ${sub ?? '无'}：逐根导出 120 行`)
  const subFields = sub === 'VOL' ? ['vol_ma5', 'vol_ma10'] : sub === 'MACD' ? ['macd_dif', 'macd_dea', 'macd_hist'] : sub === 'KDJ' ? ['kdj_k', 'kdj_d', 'kdj_j'] : []
  for (let i = 0; i < 120; i++) {
    const r = rows[i]
    if (r.day !== barsFull[i].day) diff += 1
    for (const k of ['ma5', 'ma10', 'ma20', 'ma30', 'ma60']) if (r[k] !== barsFull[i][k]) diff += 1
    for (const k of ['boll_mid', 'boll_upper', 'boll_lower', ...subFields]) if (r[k] !== ind[i][k]) diff += 1
  }
}
eq(diff, 0, '120 根 × 4 种副图：快照行与图上读的同一份数组逐点相等')
const macdSel = selectionOf({main: ['MA', 'BOLL'], sub: 'MACD'})
eq(indicatorRowAt(dFull, macdSel, barsFull[42].day), indicatorRowsOf(dFull, macdSel, 0, 119)[42], '光标命中的那根 = visible 里同一行')

// 8. 可见窗口：默认末 120 根；百分比窗口按 ECharts 口径折算（含两端）
eq(defaultWindow(250), {start: 52, end: 100}, '250 根默认窗口 = 末 120 根')
eq(defaultWindow(120), {start: 0, end: 100}, '正好 120 根 = 全部')
eq(defaultWindow(50), {start: 0, end: 100}, '不足 120 根 = 全部')
eq(windowRange(250, defaultWindow(250)), {from: 129, to: 249}, '默认窗口落在 129–249（左边一根是半格边缘）')
eq(windowRange(250, {start: 0, end: 100}), {from: 0, to: 249}, '全窗口 = 全部 K 线')

console.log(`PASS dayk/indicators: ${n} 条断言全部通过`)
