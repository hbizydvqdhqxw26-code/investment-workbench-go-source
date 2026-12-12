import assert from 'node:assert/strict'
import {fmtPct} from '../../lib/format.ts'
import {
  anchorShift,
  canExpand,
  CARD_NAMES,
  COLUMN_CAP,
  columnFrom,
  indexCards,
  marqueeFrom,
  shownSources,
  statsFrom,
  telegraphFrom,
  toggleExpanded,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/news/news.test.mjs
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 三列映射：Go models.Telegraph → 视图条目；坏行不造空行
const raw = {
  ID: 11, time: '09:31:05', dataTime: '2026-11-06 09:31:05',
  title: '央行开展 2000 亿元逆回购', content: '为维护银行体系流动性合理充裕，……',
  isRed: true, subjects: ['货币政策'], stocks: ['sh600000'], url: 'https://example.com/a', source: '财联社电报',
}
const t = telegraphFrom(raw)
eq(t.key, '11', '有 ID 就用 ID 做稳定键')
eq(t.date, '2026-11-06', 'dataTime 前 10 位当日期')
eq(t.time, '09:31:05')
eq(t.isRed, true)
eq(t.subjects, ['货币政策'])
eq(t.stocks, ['sh600000'])
eq(t.url, 'https://example.com/a')

// 没 ID 时键由日期/时刻/标题拼出来，刷新前后不变
const noId = telegraphFrom({time: '10:00:00', dataTime: '2026-11-06 10:00:00', title: 'A', content: 'B'})
eq(noId.key, '2026-11-06 10:00:00 A B')
eq(telegraphFrom({time: '10:00:00', dataTime: '2026-11-06 10:00:00', title: 'A', content: 'B'}).key, noId.key, '同一条重取键不变')

// 只有时刻、没有日期：不按本机日期补
const noDate = telegraphFrom({ID: 3, time: '09:00', title: 'x', content: 'y'})
eq(noDate.date, null)
eq(noDate.time, '09:00')
eq(telegraphFrom({ID: 4, time: '09:00'}), null, '标题正文都空：丢行')
eq(telegraphFrom(null), null)
eq(telegraphFrom('not an object'), null)

// 一列：保持源序，坏行跳过
const col = columnFrom([raw, null, {ID: 12, time: '09:20', title: 't2', content: 'c2'}, {ID: 13, time: '09:10'}])
eq(col.map(x => x.key), ['11', '12'], '坏行不占位，其余顺序不变')

// 超过上限截断（Go 也是 Limit(50)）
const many = Array.from({length: 60}, (_, i) => ({ID: i, time: '09:00', title: `t${i}`, content: `c${i}`}))
eq(columnFrom(many).length, COLUMN_CAP, '最多 50 条')

// 3. 展开状态：按稳定键存取，刷新后同一条仍展开；再点收起
let set = new Set()
set = toggleExpanded(set, '11')
ok(set.has('11'), '点一下展开')
ok(toggleExpanded(set, '11').size === 0, '再点收起')
ok(set.has('11'), '传入的集合不被改')
const refreshed = columnFrom([{...raw, title: '标题更新了'}])
ok(toggleExpanded(new Set(['11']), refreshed[0].key).size === 0, '同一条刷新后键不变，仍能收起')

// 只有标题或标题=正文时没有可展开的内容
eq(canExpand(telegraphFrom({ID: 5, time: '09:00', title: 't'})), false, '没有正文不展开')
eq(canExpand(telegraphFrom({ID: 6, time: '09:00', title: 't', content: 't'})), false, '正文与标题相同不展开')
eq(canExpand(telegraphFrom({ID: 7, time: '09:00', title: 't', content: 'cc'})), true)

// 4. 列显隐与 errors：外媒没内容就不占一列；某列失败时列必须还在（好标「缺失」）
eq(shownSources({'财联社电报': [1], '新浪财经': [2], '外媒': []}, {}), ['财联社电报', '新浪财经'], '外媒空且没失败：两列')
eq(shownSources({'财联社电报': [1], '新浪财经': [2], '外媒': [3]}, {}), ['财联社电报', '新浪财经', '外媒'], '外媒有内容：三列')
eq(shownSources({'财联社电报': [], '新浪财经': [], '外媒': []}, {'新浪财经': '超时'}), ['财联社电报', '新浪财经'], '失败列仍在（标缺失），其余列照常')
eq(shownSources({'财联社电报': [], '新浪财经': [], '外媒': []}, {'外媒': '超时'}), ['财联社电报', '新浪财经', '外媒'], '外媒失败也占一列')
eq(shownSources({}, {}), ['财联社电报', '新浪财经'], '一条都没有：只留固定的两列')

// 5. 市场统计：缺字段是「—」，0 是真实 0
const st = statsFrom({
  market_degree: '56', shsz_balance: '1.23万亿', shsz_balance_change_px: '+1234.56亿',
  up_down_dis: {rise_num: 3100, fall_num: 1900, up_num: 0, down_num: 12},
})
eq(st, {heat: 56, turnover: '1.23万亿', turnoverChange: '+1234.56亿', up: 3100, down: 1900, limitUp: 0, limitDown: 12}, '0 涨停是真实 0')
const st2 = statsFrom({up_down_dis: {rise_num: 3100}})
eq(st2.heat, null, '没有热度 = 未知')
eq(st2.turnover, null)
eq(st2.limitUp, null, '缺字段 = 未知，不写 0')
eq(st2.up, 3100, '有字段照常')
eq(statsFrom(null), {heat: null, turnover: null, turnoverChange: null, up: null, down: null, limitUp: null, limitDown: null}, '整体没取到全是未知')

// 6. 全球股指跑马灯：按 common/asia/america/europe/other 展平，跳过无名的，重码只留一个
const global = marqueeFrom({
  common: [{name: '恒生指数', code: 'hkHSI', zxj: '26123.45', zdf: '+0.86', state: 'open'}],
  asia: [{name: '日经225', code: 'jpN225', zxj: '39876.5', zdf: '-0.32'}, {code: 'krKS11', zxj: '2501.2', zdf: '0.11'}],
  america: [{name: '纳斯达克', code: 'usIXIC', zxj: '18234.9', zdf: '1.24'}, {name: '恒生指数', code: 'hkHSI', zxj: '26123.45', zdf: '+0.86'}],
  europe: null,
})
eq(global.map(i => i.name), ['恒生指数', '日经225', 'krKS11', '纳斯达克'], '顺序 = 区域顺序；重复代码只留一次；无名称用代码')
eq(global[0].lastPx, 26123.45)
eq(global[0].changePct, 0.86)
eq(global[0].state, 'open')
eq(global[2].name, 'krKS11', '没有 name 用 code')
eq(global[1].changePct, -0.32)
eq(global[3].state, null, '源没给状态就是 null')
eq(marqueeFrom(null), [])
eq(marqueeFrom({asia: 'oops'}), [], '形状不对当没有，不抛')

// 7. 四大指数卡：缺谁那一张写—，不补 0
const cards = indexCards([
  {secu_code: '000001.SH', secu_name: '上证指数', last_px: 3968.52, change: 0.0042},
  {secu_code: '399001.SZ', secu_name: '深证成指', last_px: 12634.1, change: -0.0112},
  {secu_code: '399006.SZ', secu_name: '创业板指指数', last_px: 2688.3, change: 0.02},
])
eq(cards.map(c => c.name), [...CARD_NAMES], '固定四张、顺序不动')
eq(cards[0].changePct, 0.42, 'Go 的 change 是小数，乘 100 成百分数')
eq(cards[1].changePct, -1.12)
eq(cards[2].found, true, '前缀匹配（创业板指 / 创业板指指数）')
eq(cards[3], {name: '科创50', lastPx: null, changePct: null, found: false}, '缺的那张是未知，不是 0')
eq(indexCards(null).length, 4, '整体没取到也是四张空卡')

// 8. 新条目入列不跳滚动：锚点条目移动多少就补多少 scrollTop
eq(anchorShift(0, 0, 40), 40, '顶部进来 40px 新条目：滚下去 40，眼前那条不动')
eq(anchorShift(120, 10, 70), 180, '已经滚下去时同理')
eq(anchorShift(10, 100, 40), 0, '条目整体上移把 scrollTop 推成负数就夹到 0')
eq(anchorShift(10, 0, 40), 50, '锚点在顶上时新条目照常把视口推下去')
eq(anchorShift(120, null, 70), 120, '首次渲染没有锚点：不动')
eq(anchorShift(120, 10, null), 120, '锚点那条被截掉：不动')
eq(anchorShift(120, 10, 10), 120, '位置没变：不动')

// 9. 涨跌幅写法（与复盘版 formatChange 同形）
eq(fmtPct(0.86), '+0.86%')
eq(fmtPct(-1.2), '-1.20%')
eq(fmtPct(0), '0.00%')
eq(fmtPct(null), '—', '未知不写 0.00%')

console.log(`PASS newsModel: ${n} 条断言全部通过`)
