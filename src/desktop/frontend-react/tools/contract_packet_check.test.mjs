// G2（前端半）code 规则的正/负向自测：只测 inspect() 的代码判据，不起预览页。
//   node tools/contract_packet_check.test.mjs
import assert from 'node:assert/strict'
import {inspect} from './contract_packet_check.mjs'

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const packet = data => ({as_of: '2026-11-10', provider: 'test', data, units: {}})
const codeHits = (pkt, panel) => inspect(pkt, panel).filter(v => v.rule === 'code')
const hitText = (pkt, panel) => codeHits(pkt, panel).map(v => `${v.path} ${v.detail}`).join(' | ')

// ---- ① fund 专项：场外基金写成交易所前缀必须报 ----
{
  const pkt = packet({rows: [{code: 'sh110022', fund_code: '110022'}]})
  eq(codeHits(pkt, 'fund').length, 1, 'fund 包的 sh110022 必须报一条')
  assert.match(hitText(pkt, 'fund'), /不是场内基金号段/, '报的是号段判据')
  n += 1
}
eq(codeHits(packet({rows: [{code: 'sz110022'}]}), 'fund').length, 1, 'sz110022 同样报（前缀对、号段不对）')
eq(codeHits(packet({rows: [{code: '110022'}]}), 'fund').length, 1, 'fund 包里的裸 6 位仍然报（批 B 的裸码判据不变）')
eq(codeHits(packet({rows: [{fund_code: 'sh110022'}]}), 'fund').length, 1, 'fund_code 带前缀要报')
eq(codeHits(packet({rows: [{fund_code: '110022'}]}), 'fund').length, 0, 'fund_code 裸 6 位不报')
eq(codeHits(packet({rows: [{code: 'sh510300', fund_code: '110022'}]}), 'fund').length, 0, '场内基金 sh510300 不报')
eq(codeHits(packet({rows: [{code: 'sz159915'}]}), 'fund').length, 0, '场内基金 sz159915（15 号段）不报')

// ---- ② 正向形态：合法写法不报，错前缀/后缀要报 ----
for (const [panel, val] of [
  ['board', 'BK0475'],
  ['fund', 'sh510300'],
  ['markettemp', 'sh000001'],
  ['news', 'hkHSI'],
  ['news', 'usDJI'],
  ['news', 'ukFTSE'],
  ['ranking', 'bj430047'],
  ['lhb', 'sz002241'],
]) {
  eq(codeHits(packet({rows: [{code: val}]}), panel).length, 0, `${panel} 的 ${val} 是合法形态，不报`)
}

eq(codeHits(packet({rows: [{code: '600000.SH'}]}), 'ranking').length, 1, '600000.SH 后缀写法要报')
assert.match(hitText(packet({rows: [{code: '600000.SH'}]}), 'ranking'), /后缀/, '报的是后缀写法')
n += 1
eq(codeHits(packet({rows: [{code: 'sh600519'}]}), 'ztPool').length, 0, 'sh600519 不报')
eq(codeHits(packet({rows: [{code: 'xx600519'}]}), 'ztPool').length, 1, 'xx600519 前缀不在范围，要报')
eq(codeHits(packet({rows: [{code: '600519'}]}), 'ztPool').length, 1, '裸 6 位仍归 code 规则（键不变）')
eq(codeHits(packet({rows: [{parent_code: 'BQ0475'}]}), 'board').length, 1, 'parent_code 的 BQ0475 要报')
eq(codeHits(packet({rows: [{leader_code: 'sz002475'}]}), 'board').length, 0, 'leader_code 合法不报')
eq(codeHits(packet({rows: [{code: '半导体'}]}), 'board').length, 0, '不像证券代码的字符串不判')
eq(codeHits(packet({rows: [{code: '600519.SS'}]}), 'ranking').length, 0, '600519.SS 不像证券代码，不判（.SS 不在判据里）')

// ---- ③ codes 数组：逐项判，路径写到具体下标 ----
{
  const pkt = packet({ladder: [{codes: ['600519', 'sh601318', '300124']}]})
  const hits = codeHits(pkt, 'sentiment')
  eq(hits.length, 2, 'codes 数组里两个裸 6 位各报一条')
  eq(hits.map(v => v.path), ['/data/ladder/0/codes/0', '/data/ladder/0/codes/2'], '路径写到具体下标')
  assert.match(hitText(pkt, 'sentiment'), /600519/, '报文带原值')
  n += 1
}
eq(codeHits(packet({ladder: [{codes: ['sh600519', 'sz300124', 'bj430047']}]}), 'sentiment').length, 0, '全带交易所前缀的 codes 数组不报')
eq(codeHits(packet({ladder: [{codes: ['BK0475']}]}), 'board').length, 0, 'codes 数组里的 BK0475 不报')
eq(codeHits(packet({indices: [{codes: ['hkHSI', 'usDJI', 'jpN225', 'krKS11', 'sgSTI']}]}), 'news').length, 0, '海外指数 codes 数组不报')
eq(codeHits(packet({rows: [{codes: ['600519']}]}), 'ztPool').length, 1, 'ztPool 的 codes 数组同样判（键名带 code 就审）')
eq(codeHits(packet({rows: [{stock_codes: ['600519']}]}), 'lhb').length, 1, 'stock_codes 这类 *_codes 键也逐项判')
eq(codeHits(packet({rows: [{codes: [null, 'sh600519']}]}), 'sentiment').length, 0, 'codes 数组里的 null 占位不判')
eq(codeHits(packet({rows: [{name: '贵州茅台', codes: ['sh600519']}]}), 'sentiment').length, 0, '同级的名称数组不受影响')
eq(codeHits(packet({rows: [{codes: ['600519.SH']}]}), 'sentiment').length, 1, 'codes 数组里的后缀写法要报')

console.log(`PASS contractPacketCheck: ${n} 条断言全部通过`)
