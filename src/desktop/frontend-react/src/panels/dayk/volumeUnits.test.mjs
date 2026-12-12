import assert from 'node:assert/strict'
import {daykVolumeUnit, isAShareStock, volumeNote, volumeToHands} from './volumeUnits.ts'

// 运行：node --experimental-strip-types src/panels/dayk/volumeUnits.test.mjs
// WB-049：日K 成交量按「市场 + 源」换算为手，表照抄 Go wbKLineVolumeDiv。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

const unit = (src, code) => daykVolumeUnit(src, code)

// A 股交易代码：sh/sz/bj + 6 位；含基金、可转债和 B 股，指数不算
eq(isAShareStock('sz300750'), true, '深市个股')
eq(isAShareStock('sh600519'), true, '沪市个股')
eq(isAShareStock('bj430047'), true, '北交所个股')
eq(isAShareStock('bj920001'), true, '北交所新号段个股')
eq(isAShareStock('sh510300'), true, '沪 ETF 沿用 A 股成交量单位')
eq(isAShareStock('sz159915'), true, '深 ETF 沿用 A 股成交量单位')
eq(isAShareStock('sh113050'), true, '沪可转债沿用 A 股成交量单位')
eq(isAShareStock('sh900901'), true, '沪 B 股沿用 A 股成交量单位')
eq(isAShareStock('bj899001'), false, '北证指数不是个股')
eq(isAShareStock('sh000001'), false, '沪指不是个股')
eq(isAShareStock('sz399001'), false, '深指不是个股')
eq(isAShareStock('hk00700'), false, '港股不是 A 股')
eq(isAShareStock('BK0475'), false, '板块不是个股')
eq(isAShareStock('600519'), false, '无市场前缀不猜')

// 源单位表：A 股 tdx-mac/tdx/sina 给股，eastmoney/tencent 给手
eq(unit('tdx-mac', 'sz300750').div, 100, 'A股 tdx-mac 给股')
eq(unit('tdx', 'sz300750').div, 100, 'A股 tdx 给股')
eq(unit('sina', 'sz300750').div, 100, 'A股 sina 给股')
eq(unit('eastmoney', 'sz300750').div, 1, 'A股 eastmoney 给手')
eq(unit('tencent', 'sz300750').div, 1, 'A股非科创板 tencent 给手')
eq(unit('tencent', 'sh688981').div, 100, '科创板 688 tencent 给股')
eq(unit('tencent', 'sh689009').div, 100, '科创板 689 tencent 给股')
eq(unit('tdx-mac', 'sh510300')?.div, 100, 'ETF 分钟线保留股到手的换算')
eq(unit('eastmoney', 'sz159915')?.div, 1, 'ETF 东财分钟线保留手单位')

// 港股走 MAC 时 source 仍是 tdx-mac：原样，不能再除 100
eq(unit('tdx-mac', 'hk00700').div, 1, '港股 MAC 给手，不能多除一次')
eq(unit('tdx-mac-ex', 'hk00700').div, 1, '港股 MAC 扩展源给手')
eq(unit('eastmoney', 'hk00700'), null, '港股其它源没核实，不猜')

// 指数、板块、认不出的源：null + note，不猜
eq(unit('tdx-mac', 'sh000001'), null, '沪指口径不同')
eq(unit('eastmoney', 'sz399001'), null, '深指口径不同')
eq(unit('eastmoney', 'bk0475'), null, '板块指数口径不同')
eq(unit('futu', 'usAAPL'), null, '港美股扩展源不猜')
eq(unit('tdx-mac', 'if2412'), null, '期货不猜')

// 换算：源给股 ÷100，保留两位小数；源即手原样
eq(volumeToHands(57164792, unit('tdx-mac', 'sz300750')), 571647.92, 'sz300750 2026-11-06 实测')
eq(volumeToHands(571648, unit('eastmoney', 'sz300750')), 571648, '东财已是手')
eq(volumeToHands(571648, unit('tencent', 'sz300750')), 571648, '腾讯已是手')
eq(volumeToHands(296055, unit('tdx-mac', 'hk00700')), 296055, '港股 MAC 不再除')
eq(volumeToHands(50, unit('tdx-mac', 'sz300750')), 0.5, '50 股＝0.5 手，不抹成 0')
eq(volumeToHands(1, unit('tdx-mac', 'sz300750')), 0.01, '1 股＝0.01 手')
eq(volumeToHands(0, unit('tdx-mac', 'sz300750')), 0, '真实 0 不丢')
eq(volumeToHands(12345, unit('tdx-mac', 'sz300750')), 123.45, '两位小数')
eq(volumeToHands(57164792, null), null, '单位没核实就 null')
eq(volumeToHands(null, unit('tdx-mac', 'sz300750')), null, '源没给量')
eq(volumeToHands(-5, unit('tdx-mac', 'sz300750')), null, '负量按缺失')

// note：三种口径各一句话，与 Go wbKline 同义
eq(volumeNote('tdx-mac', unit('tdx-mac', 'sz300750')), '日K 成交量已由源换算为手（源=tdx-mac，原始单位=股，÷100）', '股源换算说明')
eq(volumeNote('eastmoney', unit('eastmoney', 'sz300750')), '日K 成交量源即手，未换算', '手源说明')
eq(volumeNote('sh000001', null), '源=sh000001 的日K 成交量单位没核实过，volume 一律留 null（不猜）', '未知源说明')

console.log(`PASS dayk volumeUnits: ${n} 条断言全部通过`)
