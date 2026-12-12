# 观澜复盘与策略研究统一契约（`contracts/review/`）

本目录是观澜复盘记录、策略经验卡与结算口径的**唯一受控真源**，直接继承上级目录的现役契约：
- 单位词表：[units.json](../vectors/units.json)（C04：比例/涨幅一律用 `百分数（3.5 表示 3.5%）`，绝对差用 `百分点`，成交额用 `元`）
- 核心市场指标：[indicators.json](../indicators.json)
- 盘中/四池筛选预设：[pool_presets.json](../pool_presets.json)
- 通用数据包契约：[packet.schema.json](../packet.schema.json)

## 目录文件

| 文件 | 职责 |
|---|---|
| `vocab.json` | 统一词典：时间字段（`issued`/`as_of`/`anchor`/`due`/`cutoff`）、观察组（`cohort_id`）、策略池（`pool_id`）、交易选择（`choice_action`）、规则动作（`rule_action`）、交易结算口径（`settlement_method_id`）及受控枚举 |
| `metrics.json` | 统一指标注册表：每个指标的名称、版本、类型、单位、数值上下界、适用观察组、计算公式、缺失策略与现役 CLI 来源；保留同一概念的多版本定义（如 `mkt_pressure_rule_v1` 与 `mkt_pressure_quantile_v1`） |
| `rule_card.schema.json` | 经验卡 Schema（证据强弱 `kind` 与启停状态 `status` 分离） |
| `daily_decision.schema.json` | 每日受控复盘单 Schema（`issued` 与 `as_of` 分离；`active`/`watch`/`rejected` 独立留档；原样引用现役 `ReviewPlan` 摘要） |
| `settlement.schema.json` | 四维独立结算单 Schema（局面、方向、参与方式、执行受阻独立记账；强制声明 `settlement_method_id`；支持同分母修订对照） |
| `examples/` | 迁入统一口径后的 6 张经验卡（含 `exit@1` 历史版本）与 2026-12-03 / 2026-12-04 复盘与结算样例 |

## 约束与自由度的边界

- **严格校验**：凡正式记录中引用的非临时指标，必须已在 `metrics.json` 注册，且类型、单位与数值范围必须通过 `src/research/tools/validate_review_contract.py` 语义校验（如误把百分数写成 `0..1` 小数或写入未注册指标都会被直接拦截）。
- **允许临时研究（`exp.*`）**：模型提出新猜想时，可在记录中使用 `exp.<name>` 字段，只要在同文件的 `experimental_metrics` 中声明 `label / value_type / unit / formula / bounds` 即可通过校验；经跨期验证后再决定是否升级纳入 `metrics.json`。
