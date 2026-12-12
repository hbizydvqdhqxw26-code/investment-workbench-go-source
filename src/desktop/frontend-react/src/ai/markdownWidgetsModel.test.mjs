import assert from 'node:assert/strict'
import {
  WIDE_TABLE_COLS,
  cardOfRow,
  changeToneOf,
  isNumericText,
  isTickerCode,
  isWideTable,
  parseChartBlock,
  parseKpiBlock,
  richSegmentsOf,
  setNameMatcher,
  tickerOfText,
} from './markdownWidgetsModel.ts'
import {setSectorLinkTable} from './nameLinkModel.ts'

// 运行：node --experimental-strip-types src/ai/markdownWidgetsModel.test.mjs
// R-WB-200：侧栏复盘富渲染的纯函数——代码识别、涨跌色、kpi 围栏、chart 围栏、宽表转卡片。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (v, msg) => { assert.ok(v, msg); n += 1 }

// 1. 股票代码：沪深北三市场 + 688 科创板 + 83/87 北交所，大小写都认
eq(tickerOfText('600519.SH'), {code: '600519.SH', link: 'sh600519'}, '沪市主板')
eq(tickerOfText(' 002085.sz '), {code: '002085.SZ', link: 'sz002085'}, '小写后缀也认，前后空白剥掉')
eq(tickerOfText('300750.SZ'), {code: '300750.SZ', link: 'sz300750'}, '创业板')
eq(tickerOfText('688981.SH'), {code: '688981.SH', link: 'sh688981'}, '科创板')
eq(tickerOfText('832000.BJ'), {code: '832000.BJ', link: 'bj832000'}, '北交所 83')
eq(tickerOfText('002085.SZ 万丰奥威'), {code: '002085.SZ', link: 'sz002085', name: '万丰奥威'}, '带名称')
eq(tickerOfText('600519.SH *ST华泽'), {code: '600519.SH', link: 'sh600519', name: '*ST华泽'}, 'ST 名称')
// 裸 6 位、错后缀、带句子的都不算整段代码（联想要用户明确，不猜）
eq(tickerOfText('002085'), null, '裸 6 位不认')
eq(tickerOfText('600519.SZ'), null, '后缀与市场对不上不认')
eq(tickerOfText('关注 600519.SH'), null, '整段不是代码就不算')
eq(tickerOfText(''), null, '空串')
eq(isTickerCode('600519.SH'), true, 'isTickerCode：纯代码')
eq(isTickerCode('600519.SH 贵州茅台'), false, 'isTickerCode：带名称不算纯代码')

// 2. 涨跌色：带符号的百分比/金额/两位小数；0 算平；不带符号不染
eq(changeToneOf('+9.98%'), 'up', '涨')
eq(changeToneOf('-4.35%'), 'down', '跌')
eq(changeToneOf('+0.00%'), 'flat', '0 不染红绿')
eq(changeToneOf('+3.25亿'), 'up', '净流入')
eq(changeToneOf('-1.80亿'), 'down', '净流出')
eq(changeToneOf('+2.10'), 'up', '两位小数金额')
eq(changeToneOf('10.5%'), null, '没符号不染')
eq(changeToneOf('+9.98%的涨幅'), null, '整段必须是数值')
eq(changeToneOf('abc'), null, '文字')

// 3. 正文切段：文字/代码/涨跌交替，代码只认带后缀
const segs = richSegmentsOf('关注 600519.SH 与 002085.SZ 今日 +2.31%，主力 -3.25亿。')
eq(segs.map(s => s.kind), ['text', 'ticker', 'text', 'ticker', 'text', 'change', 'text', 'change', 'text'], '切段顺序')
eq(segs[1].ticker.link, 'sh600519', '第一只联动代码')
eq(segs[7].tone, 'down', '第二个涨跌片段是跌')
eq(richSegmentsOf(''), [], '空串没有片段')
eq(richSegmentsOf('没有代码也没有数字'), [{kind: 'text', text: '没有代码也没有数字'}], '纯文字一段')

// 3b. 文字里的指数/板块名（R-WB-284 D5）：只认词表精确命中，日常词不误触
setSectorLinkTable({'半导体': 'BK1036', '光伏设备': 'BK1031'})
const named = richSegmentsOf('上证指数收涨，半导体走强，光伏设备回调；成交额缩量 600519.SH +2.31%。')
eq(named.map(s => s.kind), ['name', 'text', 'name', 'text', 'name', 'text', 'ticker', 'text', 'change', 'text'], '名字/代码/涨跌交替切段')
eq(named.filter(s => s.kind === 'name').map(s => `${s.link.kind}:${s.link.name}`), ['index:上证指数', 'sector:半导体', 'sector:光伏设备'], '指数与板块都命中词表')
eq(named[3].text, '走强，', '名字之间的文字原样保留')
ok(!named.some(s => s.kind === 'name' && /收涨|成交额|缩量/.test(s.text)), '日常词不出链接')
eq(richSegmentsOf('今天大盘量能一般').filter(s => s.kind === 'name').length, 0, '没有词表命中的句子不出名字片段')
setSectorLinkTable(null)

// 4. 数值列：右对齐判据
eq(isNumericText('-'), true, '占位横线算数值列')
eq(isNumericText('1,234.56'), true, '千分位')
eq(isNumericText('3.2亿'), true, '亿')
eq(isNumericText('12.3%'), true, '百分数')
eq(isNumericText('贵州茅台'), false, '名称不算')
eq(isNumericText(''), false, '空串不算')

// 5. ```kpi：JSON 数组 / {items} / 行式简写 / 半截行
const kJson = parseKpiBlock('[{"label":"涨停","value":"68","note":"较昨 +12","tone":"up"},{"label":"封板率","value":"72.5%"}]')
eq(kJson.fromJson, true, 'JSON 数组认出来')
eq(kJson.items.length, 2, '两条')
eq(kJson.items[0], {label: '涨停', value: '68', note: '较昨 +12', tone: 'up'}, '显式 tone')
eq(kJson.items[1].tone, undefined, '没有符号也不给 tone')
eq(parseKpiBlock('{"items":[{"name":"炸板","value":"-3.1%"}]}').items, [{label: '炸板', value: '-3.1%', tone: 'down'}], '{items} 形式，tone 由数值推')

const kLines = parseKpiBlock('涨停: 68 | 较昨 +12 | up\n封板率: 72.5%\n净流入: -3.25亿')
eq(kLines.fromJson, false, '行式')
eq(kLines.items, [
  {label: '涨停', value: '68', note: '较昨 +12', tone: 'up'},
  {label: '封板率', value: '72.5%'},
  {label: '净流入', value: '-3.25亿', tone: 'down'},
], '行式三项')
eq(parseKpiBlock('涨停').items, [{label: '涨停', value: ''}], '流式半截行只给标签')
eq(parseKpiBlock('[{"label":"涨停",').fromJson, false, 'JSON 半截退回行式不抛错')
eq(parseKpiBlock('').items, [], '空块')
eq(parseKpiBlock('提示：注意节奏').items, [{label: '提示', value: '注意节奏'}], '全角冒号也分行')

// 6. ```chart：简写 / 标准 option / 饼图 / 非法
const bar = parseChartBlock('{"type":"bar","title":"近5日涨停","categories":["11-04","11-05"],"series":[3,5]}')
ok(bar.ok, '简写可解析')
eq(bar.option.series, [{type: 'bar', data: [3, 5]}], '简写 series 补成对象')
eq(bar.option.xAxis.type, 'category', '类目轴')
eq(bar.option.title.text, '近5日涨停', '标题进 option')

const multi = parseChartBlock('{"type":"line","categories":["a"],"series":[{"name":"上证","data":[1]}]}')
eq(multi.option.series, [{type: 'line', name: '上证', data: [1]}], '对象 series 保留 name')

const std = parseChartBlock('{"xAxis":{"type":"category"},"series":[{"type":"line","data":[1,2]}]}')
ok(std.ok, '标准 option 放行')
eq(std.option.series, [{type: 'line', data: [1, 2]}], '标准 option 原样')

const pie = parseChartBlock('{"type":"pie","categories":["涨","跌"],"series":[60,40]}')
eq(pie.option.series[0].type, 'pie', '饼图')
eq(pie.option.series[0].data, [{name: '涨', value: 60}, {name: '跌', value: 40}], '饼图数据成对')

eq(parseChartBlock('{"type":"bar",').ok, false, '半截 JSON 不抛错、给 ok:false')
eq(parseChartBlock('[1,2]').ok, false, '数组不是 option')
eq(parseChartBlock('').ok, false, '空块')
eq(parseChartBlock('{"type":"pie"}').ok, false, '饼图缺 categories')

// 7. 宽表 → 卡片：≥5 列才切；首列代码出胶囊、首个涨跌列上标题行、其余进字段
eq(WIDE_TABLE_COLS, 5, '判据写死 5 列')
eq(isWideTable(4), false, '4 列还是表')
eq(isWideTable(5), true, '5 列可切卡片')

const header = ['代码', '名称', '涨幅', '成交额', '换手']
const card = cardOfRow(header, ['600519.SH', '贵州茅台', '+1.25%', '32.5亿', '0.42%'])
eq(card.head.code, '600519.SH', '首列代码')
eq(card.head.link, 'sh600519', '联动代码')
eq(card.head.name, '贵州茅台', '名称上标题行')
eq(card.head.change, {text: '+1.25%', tone: 'up'}, '首个涨跌列当涨幅')
eq(card.fields, [
  {key: '成交额', value: '32.5亿'},
  {key: '换手', value: '0.42%'},
], '其余列成字段，涨跌列不重复')

const plain = cardOfRow(['板块', '涨停', '封板率'], ['半导体', '8', '75%'])
eq(plain.head.code, undefined, '首列不是代码就没有胶囊')
eq(plain.head.text, '半导体', '原文保留')
eq(plain.fields, [{key: '封板率', value: '75%'}], '第三列起为字段')
eq(cardOfRow(['代码', '名称', '涨幅'], ['300750.SZ', '宁德时代', '-2.10%']).head.change, {text: '-2.10%', tone: 'down'}, '跌也上标题行')

// 8. R-WB-210：名称在前（新写法）与代码在前（历史消息）都认；两边都有名字的不算整段 ticker
eq(tickerOfText('贵州茅台 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '贵州茅台'}, '名称在前')
eq(tickerOfText('万丰奥威 002085.sz'), {code: '002085.SZ', link: 'sz002085', name: '万丰奥威'}, '名称在前、小写后缀')
eq(tickerOfText('*ST华泽 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '*ST华泽'}, '名称在前、带 * 前缀')
eq(tickerOfText('600519.SH *ST华泽'), {code: '600519.SH', link: 'sh600519', name: '*ST华泽'}, '名称在后（历史写法）不变')
eq(tickerOfText('贵州茅台600519.SH'), null, '名称与代码之间要空格，黏在一起不认')
eq(tickerOfText('今日复盘 600519.SH 涨停'), null, '两边都有文字的是句子/标题，不出胶囊')
eq(tickerOfText('贵州茅台'), null, '纯名称不认')
eq(tickerOfText('关注 600519.SH'), null, '两个字的动词短语在前不算名称（旧负例保持）')
eq(tickerOfText('股票池 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '股票池'}, '三字以上在前按名称认（整段只有一个名称 + 代码）')
eq(isTickerCode('贵州茅台 600519.SH'), false, 'isTickerCode：名称在前不算纯代码')

// 「中文 + 字母后缀」的名称在前也要认（2026-11-10：原来只放行了字母/* 开头的，中文开头的漏掉）
eq(tickerOfText('万科A 000002.SZ'), {code: '000002.SZ', link: 'sz000002', name: '万科A'}, '万科A 名称在前')
eq(tickerOfText('京东方A 000725.SZ'), {code: '000725.SZ', link: 'sz000725', name: '京东方A'}, '京东方A 名称在前')
eq(tickerOfText('特力A 000025.SZ'), {code: '000025.SZ', link: 'sz000025', name: '特力A'}, '特力A 名称在前')
eq(tickerOfText('深振业A 000006.SZ'), {code: '000006.SZ', link: 'sz000006', name: '深振业A'}, '深振业A 名称在前')
eq(tickerOfText('000002.SZ 万科A'), {code: '000002.SZ', link: 'sz000002', name: '万科A'}, '万科A 名称在后（老写法）不变')

// 正则回退路径的事实：没有表时正则分不出「三字公司名」和「三字短语」，三个中文字在前会按形状被当名称。
// 装上名称表后这段由查表判定接管，见下方第 11 节；这里钉住的是表不可用时的那条路。
eq(tickerOfText('涨停了 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '涨停了'}, '无表（正则回退）：三字短语按形状被当名称')

const cardNew = cardOfRow(['股票', '涨幅', '成交额', '换手', '量比'], ['贵州茅台 600519.SH', '+1.25%', '32.5亿', '0.42%', '1.1'])
eq(cardNew.head.code, '600519.SH', '新写法：代码仍上标题行')
eq(cardNew.head.name, '贵州茅台', '新写法：名称取自首格，不拿第 1 列（涨幅）当名称')
eq(cardNew.head.change, {text: '+1.25%', tone: 'up'}, '新写法：第 1 列的涨跌幅照旧')
const cardOld = cardOfRow(['代码', '名称', '涨幅', '成交额', '换手'], ['600519.SH', '贵州茅台', '+1.25%', '32.5亿', '0.42%'])
eq(cardOld.head.name, '贵州茅台', '旧写法：名称仍取第 1 列')

// 11. R-WB-210 追加条：名称判定改查表后，三字短语不再被当成名称（表由 stockNameTable 注册，这里用假表）
const TABLE = new Set(['万科A', '贵州茅台'])
setNameMatcher(t => TABLE.has(t))
eq(tickerOfText('涨停了 600519.SH'), null, '查表：三字短语不在表里，不出名称')
eq(tickerOfText('股票池 600519.SH'), null, '查表：同上')
eq(tickerOfText('今日复盘 600519.SH'), null, '查表：四字短语同样不认')
eq(tickerOfText('万科A 000002.SZ'), {code: '000002.SZ', link: 'sz000002', name: '万科A'}, '查表：表里的名称在前照认')
eq(tickerOfText('贵州茅台 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '贵州茅台'}, '查表：长名称在前照认')
eq(tickerOfText('万丰奥威 002085.sz'), null, '查表：不在表里的名称不出胶囊（表是全量，查不到就是短语）')
eq(tickerOfText('今日复盘 600519.SH 涨停'), null, '查表：两侧都有文字仍不认')
eq(tickerOfText('600519.SH 万科A'), {code: '600519.SH', link: 'sh600519', name: '万科A'}, '查表：代码在前的历史写法不变')
eq(tickerOfText('600519.SH'), {code: '600519.SH', link: 'sh600519'}, '查表：纯代码')
setNameMatcher(null)
eq(tickerOfText('涨停了 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '涨停了'}, '撤掉表后回到正则（表不可用时的回退，历史行为逐字不变）')

console.log(`markdownWidgetsModel: ${n} 项通过`)
