import assert from 'node:assert/strict'
import {asOfLabel, asOfText, asOfTextOrBlank, clock, dateParam, dirClass, exchangeOf6, fmtHandsShort, fmtMoney, fmtMoneySummary, fmtNum, fmtRate, fmtYi, fmtYiNumber, footProvenance, footSource, formatErrorMap, fullAsOf, inTradingSession, localDate, localHM, localStamp, normCode6, normalizeCode, nowLabel, shortDate, shortError, shortStamp} from './format.ts'

// 明确在非上海时区验证：以下样例不依赖机器本地时区。
process.env.TZ = 'America/New_York'

// 运行：node --experimental-strip-types src/lib/format.test.mjs
// 时点标签由程序算：这里把「隔夜/未开盘/盘中/午休/收盘/日线/取于/未知」逐条钉住。

const sh = (y, m, d, h = 0, mi = 0, s = 0) =>
  new Date(`${y}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}T${String(h).padStart(2, '0')}:${String(mi).padStart(2, '0')}:${String(s).padStart(2, '0')}+08:00`)

const now = sh(2026, 11, 8, 6, 10, 0) // 2026-11-08 06:10 周日（上海时间）
let n = 0

function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

// 1. 全日期：统一上海时区，补零（即使运行在美东 -05:00）
eq(localStamp(sh(2026, 11, 8, 6, 10, 5)), '2026-11-08 06:10:05', 'localStamp 补零')
const estSample = new Date('2026-11-26T10:05:29-05:00')
eq(clock(estSample), '23:05:29', '美东 10:05:29 显示为上海 23:05:29')
eq(localHM(estSample), '23:05', '美东 10:05 显示为上海 23:05')
eq(localStamp(estSample), '2026-11-26 23:05:29', '美东时间戳统一为上海时间')
const estNextShanghaiDay = new Date('2026-11-26T12:00:00-05:00') // 上海 2026-11-27 01:00:00
eq(localDate(estNextShanghaiDay), '2026-11-27', '美东 12:00 对应上海次日')
eq(dateParam('', estNextShanghaiDay), '2026-11-27', 'dateParam 默认取上海日期')
eq(asOfLabel('2026-11-26 15:09:57', null, null, estSample), '2026-11-26 15:09:57（已收盘）', '美东当日收盘不误标隔夜')

// 2. 每轮一行：周日休市（2026-11-08 实际是周日；卡面示例写「周六」是笔误，程序按真实星期）
eq(nowLabel(now), '2026-11-08 06:10 周日（休市）', 'nowLabel 周日')
eq(nowLabel(sh(2026, 11, 9, 10, 0, 0)), '2026-11-09 10:00 周一（连续竞价）', 'nowLabel 周一盘中')

// 3. 交易时段边界：盘前活动窗 09:15 起，连续竞价 09:30–11:30、13:00–15:00（两端都含，秒不参与）
const mon = (h, m, s = 0) => sh(2026, 11, 9, h, m, s)
eq(inTradingSession(mon(9, 14, 59)), false, '09:14:59 未开盘')
eq(inTradingSession(mon(9, 15)), true, '09:15 集合竞价开始')
eq(inTradingSession(mon(9, 29, 59)), true, '09:29:59 集合竞价中')
eq(inTradingSession(mon(9, 30)), true, '09:30 连续竞价开始')
eq(inTradingSession(mon(11, 30)), true, '11:30 上午收盘（含）')
eq(inTradingSession(mon(11, 31)), false, '11:31 午休')
eq(inTradingSession(mon(13, 0)), true, '13:00 下午开盘（含）')
eq(inTradingSession(mon(15, 0)), true, '15:00 收盘时刻（含）')
eq(inTradingSession(mon(15, 0, 59)), true, '15:00:59 仍按 15:00')
eq(inTradingSession(mon(15, 1)), false, '15:01 收盘后')
eq(inTradingSession(sh(2026, 11, 8, 10, 0)), false, '周六不开盘')

// 3.1 模型那一行在契约边界上的三态文案
eq(nowLabel(mon(9, 16)), '2026-11-09 09:16 周一（集合竞价）', '09:16 集合竞价')
eq(nowLabel(mon(9, 30)), '2026-11-09 09:30 周一（连续竞价）', '09:30 连续竞价')
eq(nowLabel(mon(11, 30)), '2026-11-09 11:30 周一（连续竞价）', '11:30 连续竞价')
eq(nowLabel(mon(13, 0)), '2026-11-09 13:00 周一（连续竞价）', '13:00 连续竞价')
eq(nowLabel(mon(15, 0)), '2026-11-09 15:00 周一（连续竞价）', '15:00 连续竞价')

// 4. 隔夜：日期≠本机日期（现场那条 16:14:57 的快照）
eq(asOfLabel('2026-11-07 16:14:57', '2026-11-08 05:15:38', null, now), '2026-11-07 16:14:57（隔夜）', '隔夜带全日期')
eq(asOfLabel('2026-11-06', null, null, now), '2026-11-06（日线）', '日线日期')
eq(asOfLabel('2026-11-08', null, null, now), '2026-11-08（日线）', '当天日期仍按日线标')

// 5. 同日四个相位
eq(asOfLabel('2026-11-08 09:12:00', null, null, now), '2026-11-08 09:12:00（未开盘）', '未开盘')
eq(asOfLabel('2026-11-08 09:16:00', null, null, now), '2026-11-08 09:16:00（集合竞价）', '集合竞价')
eq(asOfLabel('2026-11-08 09:30:00', null, null, now), '2026-11-08 09:30:00（盘中）', '连续竞价开始')
eq(asOfLabel('2026-11-08 10:15:00', null, null, now), '2026-11-08 10:15:00（盘中）', '上午盘中')
eq(asOfLabel('2026-11-08 12:00:00', null, null, now), '2026-11-08 12:00:00（午间休市）', '午休')
eq(asOfLabel('2026-11-08 14:32:05', null, null, now), '2026-11-08 14:32:05（盘中）', '下午盘中')
eq(asOfLabel('2026-11-08 16:14:57', null, null, now), '2026-11-08 16:14:57（已收盘）', '收盘后')
eq(asOfLabel('2026-11-08 15:00:00', null, null, now), '2026-11-08 15:00:00（盘中）', '15:00:00 边界')
eq(asOfLabel('2026-11-08 15:00:59', null, null, now), '2026-11-08 15:00:59（盘中）', '15:00:59 仍按 15:00')
eq(asOfLabel('2026-11-08 15:01:00', null, null, now), '2026-11-08 15:01:00（已收盘）', '15:01 收盘后')

// 6. 只有时刻：有日期提示就补，没提示不按本机日期猜
eq(asOfLabel('16:14:57', null, '2026-11-07', now), '2026-11-07 16:14:57（隔夜）', '时刻+日期提示')
eq(asOfLabel('16:14:57', null, null, now), '16:14:57（时点未给日期）', '时刻无日期')
eq(fullAsOf('16:14:57', '2026-11-07'), '2026-11-07 16:14:57', '包内合成全日期')
eq(fullAsOf('16:14:57', null), '16:14:57', '无日期不补')
eq(fullAsOf('2026-11-06', null), '2026-11-06', '日线原样')
eq(fullAsOf(null, '2026-11-07'), null, '无时点仍 null')

// 7. MM-DD HH:MM:SS：补年份，跨年回退
eq(fullAsOf('11-07 16:14:57', null, now), '2026-11-07 16:14:57', 'MM-DD 补年')
eq(fullAsOf('12-31 15:00:00', null, sh(2027, 1, 1, 8, 0, 0)), '2026-12-31 15:00:00', '跨年回退')

// 8. 只有取数时刻 / 都没有
eq(asOfLabel(null, '2026-11-08 05:15:38', null, now), '取于 2026-11-08 05:15:38', '只有取数时刻')
eq(asOfLabel(null, null, null, now), '—（未知）', '都没有')
eq(asOfLabel('收盘', null, null, now), '收盘（未识别的时间格式）', '未知格式不硬猜')

// 9. 页脚 asOfText 行为不变（用户定：页脚不加日期）
eq(asOfText('16:14:57', '2026-11-08 05:15:38'), '16:14:57', '页脚仍只写行情时点')
eq(asOfText(null, '2026-11-08 05:15:38'), '取于 05:15', '取于 HH:MM 分支保留')
eq(asOfText(null, null), '—', '页脚未知')

// 10. 6 位代码 → 交易所：号段表已归 contract.exchangeOf6（C02，R-WB-204），这里验再导出后的行为
eq(exchangeOf6('920982'), 'bj', '920982 北交所新号段')
eq(exchangeOf6('920007'), 'bj', '920007 北交所')
eq(exchangeOf6('900901'), 'sh', '900901 沪 B 仍归 sh（不是整段 9→bj）')
eq(exchangeOf6('600519'), 'sh', '60 → sh')
eq(exchangeOf6('688981'), 'sh', '68 科创板 → sh')
eq(exchangeOf6('510300'), 'sh', '5 沪市基金 → sh')
eq(exchangeOf6('000001'), 'sz', '00 → sz')
eq(exchangeOf6('300750'), 'sz', '30 创业板 → sz')
eq(exchangeOf6('430047'), 'bj', '43 → bj')
eq(exchangeOf6('830799'), 'bj', '83 → bj')
eq(exchangeOf6('870199'), 'bj', '87 → bj')
eq(exchangeOf6('110038'), 'sh', '11x 沪可转债 → sh（C02 号段表）')
eq(exchangeOf6('123001'), 'sz', '12x 深可转债 → sz')
eq(exchangeOf6('159915'), 'sz', '15x 深 ETF → sz')
eq(exchangeOf6('200002'), 'sz', '200 深 B → sz')
eq(exchangeOf6('204001'), null, '204 沪债券回购不猜市场')
eq(exchangeOf6('60051'), null, '非 6 位不猜')
eq(exchangeOf6('sh600519'), null, '已带前缀不走号段判定')

eq(normalizeCode('920982'), 'bj920982', 'normalizeCode 920982 → bj（原 bug 是 sh920982）')
eq(normalizeCode('920007'), 'bj920007', 'normalizeCode 920007 → bj')
eq(normalizeCode('900901'), 'sh900901', 'normalizeCode 900901 → sh')
eq(normalizeCode('430047'), 'bj430047', 'normalizeCode 43 → bj')
eq(normalizeCode('830799'), 'bj830799', 'normalizeCode 83 → bj')
eq(normalizeCode('870199'), 'bj870199', 'normalizeCode 87 → bj')
eq(normalizeCode('600519'), 'sh600519', 'normalizeCode 60 → sh')
eq(normalizeCode('000001'), 'sz000001', 'normalizeCode 00 → sz')
eq(normalizeCode('300750'), 'sz300750', 'normalizeCode 30 → sz')
eq(normalizeCode(' 920982 '), 'bj920982', '两端空格裁掉')
eq(normalizeCode('SH600519'), 'sh600519', '已带前缀原样（小写化）')
eq(normalizeCode('bj430047'), 'bj430047', '已带前缀原样')
eq(normalizeCode('00700'), '00700', '5 位（港式）不归 C02，原样交给后端')
eq(normalizeCode('110038'), 'sh110038', '11x 沪可转债 → sh（C02 号段表）')
eq(normalizeCode('204001'), '204001', '204 回购不归 C02，原样交给后端')
eq(normalizeCode('AAPL'), 'aapl', '纯字母原样（小写）')
eq(normalizeCode('usAAPL'), 'gb_aapl', 'normalizeCode 复用行情契约：美股前缀')
eq(normalizeCode('00700.HK'), 'hk00700', 'normalizeCode 复用行情契约：港股后缀补零')
eq(normalizeCode('AAPL.US'), 'gb_aapl', 'normalizeCode 复用行情契约：美股后缀')
eq(normalizeCode('us:BRK_B'), 'gb_brk_b', 'normalizeCode 复用行情契约：美股别名与下划线')

// 11. 批量粘贴 normCode6（原 panels/watchlist/batch.test.mjs 第 1 组，函数并入本模块后随迁；
//     与 normalizeCode 的分工：只替 A 股号段，5 基金 / 1 债等返回空串交给 GetStockList 再认）
eq(normCode6('600519'), 'sh600519', '6→sh')
eq(normCode6('900901'), 'sh900901', '9→sh（沪 B 仍 sh）')
eq(normCode6('920982'), 'bj920982', '92→bj（北交所新号段，WB-CODE-NORMALIZE-BJ）')
eq(normCode6('920007'), 'bj920007', '92→bj（另一只）')
eq(normCode6('000001'), 'sz000001', '0→sz')
eq(normCode6('300750'), 'sz300750', '3→sz')
eq(normCode6('830799'), 'bj830799', '8→bj')
eq(normCode6('870199'), 'bj870199', '87→bj')
eq(normCode6('430047'), 'bj430047', '4→bj')
eq(normCode6('510300'), '', '5 开头不猜')
eq(normCode6('110038'), '', '1 开头债券不猜，交给 GetStockList')
eq(normCode6('sh601318'), 'sh601318', '已带前缀原样')
eq(normCode6('SH601318'), 'sh601318', '前缀小写化')
eq(normCode6('600519.SH'), 'sh600519', 'ts_code 形式')
eq(normCode6('00700.HK'), '', '港股不是 6 位纯数字')
eq(normCode6('平安银行'), '', '名称不是代码')

// 12. 金额/比率/手数（R-WB-169 规范 §1）：五类各一个函数，边界逐条钉住
//     fmtMoney：恒亿不换挡的另一条路——这里按大小换挡，万位 2 位
eq(fmtMoney(null), '—', 'fmtMoney 未知')
eq(fmtMoney(0), '0', 'fmtMoney 真实 0')
eq(fmtMoney(9999), '9999', 'fmtMoney 一万以下取整')
eq(fmtMoney(54000), '5.40万', 'fmtMoney 5.4 万保留两位（判据 b）')
eq(fmtMoney(-54000), '-5.40万', 'fmtMoney 负数带符号')
eq(fmtMoney(10000), '1.00万', 'fmtMoney 一万整')
eq(fmtMoney(1e8), '1.00亿', 'fmtMoney 一亿整')
eq(fmtMoney(9.99e11), '9990.00亿', 'fmtMoney 万亿以下仍用亿')
eq(fmtMoney(1.28e12), '1.28万亿', 'fmtMoney 万亿级换挡为万亿')
eq(fmtMoney(-1.28e12), '-1.28万亿', 'fmtMoney 负数万亿')
eq(fmtMoney(-1.2345e8), '-1.23亿', 'fmtMoney 负数亿')
//     fmtMoneySummary：与复盘版一致，万位 0 位，万亿级 2 位
eq(fmtMoneySummary(null), '—', 'fmtMoneySummary 未知')
eq(fmtMoneySummary(0), '0', 'fmtMoneySummary 真实 0')
eq(fmtMoneySummary(9999), '9999', 'fmtMoneySummary 一万以下')
eq(fmtMoneySummary(54000), '5万', 'fmtMoneySummary 5.4 万取整（判据 b）')
eq(fmtMoneySummary(1e8), '1.00亿', 'fmtMoneySummary 一亿')
eq(fmtMoneySummary(2.01e12), '2.01万亿', 'fmtMoneySummary 万亿级')
//     fmtRate：非负比率，不加正号
eq(fmtRate(null), '—', 'fmtRate 未知')
eq(fmtRate(0), '0.00%', 'fmtRate 真实 0')
eq(fmtRate(1.234), '1.23%', 'fmtRate 两位')
eq(fmtRate(55.56, 1), '55.6%', 'fmtRate 一位（封板率这类）')
eq(fmtRate(-1.5), '-1.50%', 'fmtRate 负数照写（调用方保证语义非负）')
//     fmtNum：不换单位、不加百分号的两位小数
eq(fmtNum(null), '—', 'fmtNum 未知')
eq(fmtNum(0), '0.00', 'fmtNum 真实 0')
eq(fmtNum(1234.567), '1234.57', 'fmtNum 不加千分位（量比列宽紧）')
//     fmtYi：恒亿；floor 把「有值但很小」与真实 0 分开
eq(fmtYi(null), '—', 'fmtYi 未知')
eq(fmtYi(54000), '0.00亿', 'fmtYi 5.4 万恒亿（判据 b）')
eq(fmtYi(54000, true), '<0.01亿', 'fmtYi floor 小非零')
eq(fmtYi(0, true), '0.00亿', 'fmtYi floor 不吞真实 0')
eq(fmtYi(1e8, true), '1.00亿', 'fmtYi floor 大值照常')
//     fmtHandsShort：默认输入股，fromLots 时输入已是手；输出不带「手」
eq(fmtHandsShort(null), '—', 'fmtHandsShort 未知')
eq(fmtHandsShort(0), '0', 'fmtHandsShort 真实 0')
eq(fmtHandsShort(50000), '500', 'fmtHandsShort 5 万股 = 500 手')
eq(fmtHandsShort(1.28e6), '1.28万', 'fmtHandsShort 万手两位')
eq(fmtHandsShort(1.28e6, true), '128.00万', 'fmtHandsShort 按手给（自选列）')
eq(fmtHandsShort(1e10), '1.00亿', 'fmtHandsShort 亿手')

// 13. 着色（规范 §3）：未知与真实 0 不同色——null 走 faint，0 才是 flat
eq(dirClass(null), 'text-faint', 'dirClass 未知')
eq(dirClass(0), 'text-flat', 'dirClass 真实 0')
eq(dirClass(1.2), 'text-up', 'dirClass 涨')
eq(dirClass(-1.2), 'text-down', 'dirClass 跌')

// 14. 短日期 / 短时点 / 亿数字（R-WB-204 C01/C04：跨面板同语义只在这里实现一次）
eq(shortDate('2026-11-06'), '11-06', 'shortDate 全日期')
eq(shortDate('20261106'), '11-06', 'shortDate YYYYMMDD')
eq(shortDate('2026-11-06 15:00:00'), '11-06', 'shortDate 带时刻')
eq(shortDate(''), '', 'shortDate 空串')
eq(shortDate(null), '', 'shortDate null')
eq(shortDate('abc'), 'abc', 'shortDate 认不出原样透传（错误键名不被吞）')
eq(shortStamp('2026-11-06', '15:00:05'), '11-06 15:00', 'shortStamp 当天时刻')
eq(shortStamp('2026-11-06', '11-05 15:00:05'), '11-06 15:00', 'shortStamp 旧日时刻按时刻显示')
eq(shortStamp('2026-11-06', null), '11-06', 'shortStamp 没有时刻')
eq(shortStamp(null, '11-05 15:00:05'), '11-05 15:00', 'shortStamp 没有交易日时按原串截')
eq(shortStamp(null, '15:00:05'), '15:00', 'shortStamp 只有时刻且没有交易日：只写 HH:MM，不拼出 :00')
eq(footSource('2026-11-06 15:00:03', null, '东财异动'), '2026-11-06 15:00:03 取数 · 东财异动', 'footSource 有行情时点')
eq(footSource(null, '15:00:03', '东财异动'), '取于 15:00 取数 · 东财异动', 'footSource 没有行情时点写取数时刻')
eq(footSource(null, null, '东财异动'), '东财异动', 'footSource 都没有就只写来源（不写「— 取数」）')
eq(asOfTextOrBlank(null, null), '', 'asOfTextOrBlank 都没有写空串')
eq(asOfTextOrBlank(null, '15:00:03'), '取于 15:00', 'asOfTextOrBlank 没有行情时点写取数时刻')
eq(fmtYiNumber(null), '—', 'fmtYiNumber 未知')
eq(fmtYiNumber(0), '0.00', 'fmtYiNumber 真实 0')
eq(fmtYiNumber(5.4e8), '5.40', 'fmtYiNumber 只写数字不写单位')
eq(footProvenance('东财', '2026-11-06 15:00'), '东财 · 2026-11-06 15:00', 'footProvenance 来源与时点俱全')
eq(footProvenance('', '2026-11-06'), '2026-11-06 · 来源未记录', 'footProvenance 缺来源时保留日期并合并缺失说明')
eq(footProvenance('东财', '—', '日期未知'), '东财 · 日期未知', 'footProvenance 缺日期时只标一次缺失')
eq(footProvenance(null, null), '来源与时点未记录', 'footProvenance 全缺合并为一句')

// 15. shortError：剥离无协议 host/path 与完整 URL，保留可读中文失败原因，绝不把截断域名暴露给用户
eq(
  shortError('vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/MoneyFlow.ssl_bkzj_ssggzj: HTTP 456'),
  '新浪接口限流（HTTP 456）',
  'shortError 新浪无协议路径+限流',
)
eq(
  shortError('vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/MoneyFlow.ssl_bkzj_ssggzj: context deadline exceeded'),
  '新浪接口请求超时',
  'shortError 新浪无协议路径+超时',
)
eq(
  shortError('Get "https://push2ex.eastmoney.com/getAllStockChanges?ut=abc": context deadline exceeded (Client.Timeout exceeded)'),
  '东财接口请求超时',
  'shortError 东财完整URL+超时',
)
eq(
  shortError('push2his.eastmoney.com/api/qt/stock/kline/get: EOF'),
  '东财接口连接中断',
  'shortError 东财无协议路径+EOF',
)
eq(
  shortError('vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/MoneyFlow.ssl_bkzj_ssggzj: HTTP 200 返回 HTML，预期 JSON'),
  '新浪接口返回异常页（HTTP 200）',
  'shortError 新浪返回HTML页',
)
eq(shortError(''), '网络或数据源暂不可用', 'shortError 空错误兜底')

// 16. formatErrorMap：标签与同源前缀去重，输出人话 summary + 原文 detail
{
  const ths = formatErrorMap(
    {THS: 'data.10jqka.com.cn/dataapi/limit_up/limit_up_pool: context deadline exceeded'},
    k => (k === 'THS' ? '同花顺增补' : k),
  )
  eq(ths.summary, '同花顺增补：请求超时', 'formatErrorMap 同花顺去重为人话摘要')
  eq(
    ths.detail,
    '同花顺增补：data.10jqka.com.cn/dataapi/limit_up/limit_up_pool: context deadline exceeded',
    'formatErrorMap detail 保留原文供悬浮排查',
  )
  const mixed = formatErrorMap(
    {ZB: 'push2ex.eastmoney.com/api/qt/clist/get: unexpected EOF', trade_dates: '超时'},
    k => (k === 'ZB' ? '炸板池' : '交易日历'),
  )
  eq(mixed.summary, '炸板池：东财接口连接中断；交易日历：超时', 'formatErrorMap 多项映射')
  const redacted = formatErrorMap(
    {ZT: 'Get "https://user:secret@push2ex.eastmoney.com/getTopicZTPool?ut=secret123&token=abc": context deadline exceeded'},
    () => '涨停池',
  )
  eq(redacted.summary, '涨停池：东财接口请求超时', 'formatErrorMap 完整URL摘要人话化')
  eq(
    redacted.detail,
    '涨停池：Get "https://push2ex.eastmoney.com/getTopicZTPool": context deadline exceeded',
    'formatErrorMap detail 脱敏凭据与查询参数',
  )
}

console.log(`PASS format: ${n} 条断言全部通过`)