import assert from 'node:assert/strict'
import {okState} from './feedState.ts'

// 运行：node --experimental-strip-types src/core/feedState.test.mjs
// 对应 R-WB-160 的一处收尾：一轮成功之后，上一轮留下的「正在建全市场快照」必须被清掉。
// 当前消费点都以「没有数据」为前提才读 building，界面上看不出来，但状态本身不能留着。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 先在建、后成功：building 变 null，其余痕迹（error/retry）也一起清掉
const building = {
  data: null, asOf: null, fetchedAt: null, quality: 'loading', error: null,
  key: 'breadth-overview', retry: null, building: '正在建全市场快照，首次约 30 秒',
}
const set1 = okState(building, {data: {up: 1}, asOf: '2026-11-09 10:39:02'}, '2026-11-09 10:39:03')
eq(set1.building, null, '成功之后不再挂着「在建」')
eq(set1.quality, 'ok', '这一轮成功就是 ok')
eq(set1.error, null, '错误清掉')
eq(set1.retry, null, '重试进度清掉')
eq(set1.data, {up: 1}, '新数据进来')
eq(set1.asOf, '2026-11-09 10:39:02', '行情时点用数据自带的那一个')
eq(set1.fetchedAt, '2026-11-09 10:39:03', '取数时刻是本机这一轮')
eq(set1.key, 'breadth-overview', '共享 key 跟着走（刷新按钮据此只重取这一条）')

// 2. 带附加错误的成功（partial）：building 同样清掉，错误改成这一轮自己的
const retrying = {...building, quality: 'error', error: '取数超时（60 秒）', retry: {attempt: 2, max: 3, nextInMs: 4000, exhausted: false}}
const set2 = okState(retrying, {data: {up: 2}, asOf: null, partial: '指数取数失败'}, '2026-11-09 10:40:00')
eq(set2.building, null, 'partial 也把「在建」清掉')
eq(set2.quality, 'partial', '带附加错误是 partial 不是 ok')
eq(set2.error, '指数取数失败', '错误换成这一轮自己的')
eq(set2.retry, null, '重试进度清掉')
eq(set2.asOf, null, '数据没给时点就是 null，不拿取数时刻顶')

// 3. 正常连着成功：building 一直是 null，不会因为上一次是 ok 就变回 undefined
const fresh = {data: null, asOf: null, fetchedAt: null, quality: 'loading', error: null}
const set3 = okState(fresh, {data: [1], asOf: 'a'}, 't1')
eq(set3.building, null, '没有过在建的状态也给 null（不是 undefined）')
const set4 = okState(set3, {data: [2], asOf: 'b'}, 't2')
eq(set4.building, null, '连着成功仍是 null')
eq(set4.data, [2], '数据换成新的')

// 4. 桥抛错仍由 feed 保旧；后端返回旧缓存包也经过这一个转换，不丢掉首次开屏可用的旧值。
eq(typeof okState, 'function', '数据包只有这一条 transition')
eq(set1.data === building.data, false, '旧数据没有被原地改')
const stale = okState(fresh, {data: ['cached'], stale: true, asOf: '2026-11-10 15:00:00', fetchedAt: '2026-11-10 15:00:02', retryError: '源超时'}, '2026-11-12 10:00:00')
eq(stale.data, ['cached'], '首载后端旧缓存仍可显示')
eq(stale.quality, 'error', '后端旧包走 error + 有数据，即 C06 stale')
eq(stale.fetchedAt, '2026-11-10 15:00:02', '旧包取数时刻不改成本机当前时刻')
eq(stale.asOf, '2026-11-10 15:00:00', '旧行情时点保留')
eq(okState(set1, {data: ['cached'], stale: true}, 'now').fetchedAt, null, '旧包未给取数时刻就未知，不挪用另一份包的时间')
const freshPartial = okState(stale, {data: ['new'], partial: '名单回退', retryError: '名单回退', fetchedAt: '2026-11-12 10:01:00'}, 'browser-now')
eq(freshPartial.quality, 'partial', '本轮有新报价的部分失败不标 stale')
eq(freshPartial.fetchedAt, '2026-11-12 10:01:00', '新包也可携带实际源取数时刻')

// 5. 后端 retryError 夹带裸接口路径时，okState 统一清洗为可读原因，并保留原串在 errorCause 供悬停查看
const rawUrlErr = 'vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/MoneyFlow.ssl_bkzj_ssggzj: HTTP 456'
const staleUrl = okState(fresh, {data: ['cached'], stale: true, retryError: rawUrlErr}, 'now')
eq(staleUrl.error, '新浪接口限流（HTTP 456）', 'okState 清洗无协议 URL 为可读提示')
eq(staleUrl.errorCause, rawUrlErr, 'okState 保留原始报错到 errorCause')

console.log(`PASS core.feedState: ${n} 条断言全部通过`)
