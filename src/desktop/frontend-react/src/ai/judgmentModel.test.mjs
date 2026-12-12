import assert from 'node:assert/strict'
import {
  judgmentBrierText,
  judgmentKindText,
  judgmentPText,
  judgmentReviewSummary,
  judgmentStatusClass,
  judgmentStatusText,
} from './judgmentModel.ts'

// 运行：node --experimental-strip-types src/ai/judgmentModel.test.mjs
// 判断卡（STAGE4）的纯展示规则：题面中文名与单位、概率两位、状态文案、对照汇总。
let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }

// 1. 固定题面的中文名与单位：涨跌幅用 %、价位用元、涨停家数用家
eq(judgmentKindText({propositionKind: 'stock_close_change_pct_gt', threshold: 2}), '收盘涨跌幅 > 2%', '涨跌幅 > 用百分数')
eq(judgmentKindText({propositionKind: 'stock_close_change_pct_lt', threshold: -1.5}), '收盘涨跌幅 < -1.5%', '小数阈值不丢')
eq(judgmentKindText({propositionKind: 'stock_close_price_ge', threshold: 1850}), '收盘价 ≥ 1850 元', '价位用元')
eq(judgmentKindText({propositionKind: 'stock_close_price_le', threshold: 12.34}), '收盘价 ≤ 12.34 元', '价位两位小数')
eq(judgmentKindText({propositionKind: 'sector_limit_up_count_ge', threshold: 8}), '板块涨停家数 ≥ 8 家', '家数用家')

// 2. 认不出的题面原样给枚举值，不猜语义
eq(judgmentKindText({propositionKind: 'some_new_kind', threshold: 3}), 'some_new_kind', '未知题面原样返回')

// 3. 概率固定两位
eq(judgmentPText(0.7), 'p=0.70', '概率两位小数')
eq(judgmentPText(1), 'p=1.00', '边界 1')

// 4. 状态文案：候选明确写未入账
eq(judgmentStatusText('candidate'), '候选（未入账）', '候选未入账')
eq(judgmentStatusText('frozen'), '已冻结', '冻结')
eq(judgmentStatusText('discarded'), '已丢弃', '丢弃')
ok(judgmentStatusClass('frozen').includes('accent'), '冻结用主色')

// 5. 对照汇总：有已判定卡片才给平均 Brier
eq(judgmentReviewSummary({hit: 2, miss: 1, pending: 0, unresolvable: 0, meanBrier: 0.23}),
  '成立 2 / 不成立 1 / 待定 0 / 无法结算 0 · 平均 Brier 0.230', '汇总带 Brier')
eq(judgmentReviewSummary({hit: 0, miss: 0, pending: 1, unresolvable: 0, meanBrier: null}),
  '成立 0 / 不成立 0 / 待定 1 / 无法结算 0', '没有已判定就不写 Brier')

// 6. 结算行 Brier：待定/无法结算写 —，不拿 0 冒充
eq(judgmentBrierText(null), '—', 'null 写破折号')
eq(judgmentBrierText(undefined), '—', 'undefined 写破折号')
eq(judgmentBrierText(0.09), 'Brier 0.090', '三位小数')

console.log(`judgmentModel: ${n} 项通过`)
