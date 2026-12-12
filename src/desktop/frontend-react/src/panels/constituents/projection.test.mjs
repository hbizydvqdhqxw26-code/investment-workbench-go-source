import assert from 'node:assert/strict'
import {
  EMPTY_TEXT,
  UNAVAILABLE_TEXT,
  defaultSortKey,
  errorsText,
  pageFromPacket,
  partialText,
  sortRows,
  statusOf,
} from './packet.ts'

// 运行：node --experimental-strip-types src/panels/constituents/projection.test.mjs
// 成分股四状态（C10）：状态一律取包里的 status，不从行数推断；行映射 pe/pb 分开。
// 夹具是 mock 形态的包（键名照 Go wbConstituentRow），不是行情维护源。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const row = (code, name, pe, pb, pct) => ({
  code, name, price: 10, change_pct: pct, change: 0.1, volume: 1000, amount: 1e8,
  turnover_rate: 1.2, volume_ratio: 1.1, float_mv: 2e10, total_mv: 3e10,
  pe, pb, main_net: 1e7, main_net_pct: 0.5,
})

const UNITS = {price: '元', pe: '倍', pb: '倍'}

// 1. ok：行照常映射（pe/pb 分开），排序仍是降序、未知最后
const okPacket = {
  layer: 'live', provider: '东财 push2 clist', projection: 'constituents', params: {code: 'BK0475'},
  as_of: null, fetched_at: '2026-11-10 20:30:00', status: 'ok', errors: {}, note: '源确认',
  units: UNITS,
  data: {source_total: 3, fetched: 3, failed_pages: [], rows: [
    row('600036', '招商银行', 6.98, 0.92, 1.5),
    row('601398', '工商银行', 5.2, 0.6, 0),
    row('600000', '浦发银行', 4.5, 0.4, null),
  ]},
}
const ok = pageFromPacket(okPacket)
eq(ok.status, 'ok', 'ok：状态取包里的')
eq(ok.rows.length, 3, 'ok：三行都留下')
eq(ok.rows[0].code, 'sh600036', '行映射：6 位代码补交易所前缀')
eq([ok.rows[0].pe, ok.rows[0].pb], [6.98, 0.92], '行映射：pe 与 pb 分开，不互相顶替')
eq(ok.sourceTotal, 3, 'ok：source_total 原样')
eq(ok.fetched, 3, 'ok：fetched 原样')
eq(ok.units.pe, '倍', 'units 用包里那份（pe=倍）')
eq(sortRows(ok.rows, 'changePercent').map(r => r.code), ['sh600036', 'sh601398', 'sh600000'], '排序：降序，未知（null）排最后')
eq(sortRows(ok.rows, 'changePercent')[1].changePct, 0, '真实 0 照常参与，不当未知')
eq(defaultSortKey('nope'), 'changePercent', '排序键不认识就回涨幅')
eq(defaultSortKey('dealAmount'), 'dealAmount', '认识的排序键照用')

// 2. empty：源确认 0 行——界面话是「零只」，不是「取数失败」
const empty = pageFromPacket({...okPacket, status: 'empty', data: {source_total: 0, fetched: 0, failed_pages: [], rows: []}})
eq(empty.status, 'empty', 'empty：状态取包里的')
eq(empty.rows.length, 0, 'empty：没有行')
eq(empty.sourceTotal, 0, 'empty：源总数是 0（不是 null）')
eq(EMPTY_TEXT, '源确认该板块成分股为零', 'empty：界面文案')

// 3. partial：已取行照常出，页脚写已取 / 源共 / 失败页
const partial = pageFromPacket({...okPacket, status: 'partial', errors: {page_2: '超时'}, data: {
  source_total: 40, fetched: 2, failed_pages: [2, 3], rows: [row('600036', '招商银行', 6.98, 0.92, 1.5), row('601398', '工商银行', 5.2, 0.6, 0)],
}})
eq(partial.status, 'partial', 'partial：状态取包里的')
eq(partial.rows.length, 2, 'partial：已取行照常显示')
eq(partial.failedPages, [2, 3], 'partial：失败页原样')
eq(partialText(partial), '已取 2 只 / 源共 40 只 · 失败页 2,3', 'partial：页脚写已取/源共/失败页')

const allMembers = pageFromPacket({...okPacket, status: 'partial', data: {
  source_total: 2, fetched: 2, failed_pages: [], rows: [
    {...row('600036', '招商银行', null, 0.92, 1.5), turnover_rate: 0, main_net_pct: null},
    {...row('601398', '工商银行', null, 0.6, 0), main_net_pct: 0},
  ],
}})
eq(allMembers.status, 'partial', '成员已齐时仍保留后端的行情缺项状态')
eq(partialText(allMembers), '成分已齐 2/2 · 缺主力净占比 1 只、动态市盈率 2 只', '区分成分覆盖和具体缺列，真实 0 不算缺失')

// 4. unavailable：data=null，行空，给说明与 errors，不白屏
const down = pageFromPacket({...okPacket, status: 'unavailable', errors: {fetch: '首请求失败'}, data: null})
eq(down.status, 'unavailable', 'unavailable：状态取包里的')
eq(down.rows.length, 0, 'unavailable：没有行')
eq(down.sourceTotal, null, 'unavailable：源总数未知留 null')
eq(UNAVAILABLE_TEXT, '成分股数据包不可用', 'unavailable：界面文案')
eq(errorsText(down.errors), 'fetch: 首请求失败', 'unavailable：errors 拼成一行给人看')
eq(errorsText({}), '', '没有 errors 时不留空串分隔')

// 5. 状态取值守卫：不认识的取值按 unavailable（不猜成 ok）；坏 failed_pages 当没有
eq(statusOf('ok'), 'ok', 'statusOf：认识的取值原样')
eq(statusOf('stale'), 'unavailable', 'statusOf：包外取值按 unavailable')
const weird = pageFromPacket({...okPacket, status: 'weird', data: {...okPacket.data, failed_pages: null}})
eq(weird.status, 'unavailable', '不认识的 status 不让界面以为有数')
eq(weird.failedPages, [], 'failed_pages 不是数组时按空处理')

// 6. 行映射的缺省：没有 pb 键的行 pb 留 null，不拿 pe 顶
const noPb = pageFromPacket({...okPacket, data: {...okPacket.data, rows: [{code: '600036', name: '招商银行', pe: 6.98}]}})
eq(noPb.rows[0].pb, null, '缺 pb 时是未知（null），不是 0')
eq(noPb.rows[0].pe, 6.98, 'pe 照常')

// 7. 后端补齐的真实来源/行情时点和未知值直接穿透；不伪造当前时间，也不把 null 改成 0。
const sourced = pageFromPacket({...okPacket, provider: '东财板块名单及实时行情', as_of: '2026-11-12T10:30:00+08:00',
  data: {...okPacket.data, rows: [{...row('600036', '招商银行', null, 0, 0), price: null, main_net: null}]}})
eq(sourced.asOf, '2026-11-12 10:30:00', 'C01 归一真实行情时点')
eq(sourced.provider, '东财板块名单及实时行情', '来源取当前返回包')
eq(sourced.fetchedAt, '2026-11-10 20:30:00', '取数时刻不冒充行情时点')
eq(sourced.rows[0].price, null, '源未知价格留 null')
eq(sourced.rows[0].mainNet, null, '源未知资金留 null')
eq(sourced.rows[0].pb, 0, '真实 0 留 0')
eq(sourced.rows[0].changePct, 0, '真实平盘留 0')

console.log(`constituents projection: ${n} 项通过`)
