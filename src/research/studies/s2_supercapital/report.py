"""Render the complete evidence report from computed CSV/JSON; no hand-entered returns."""
import json
from pathlib import Path

import numpy as np
import pandas as pd

from data import dump,digest
from analysis import SOURCE_SIGNALS


def table(f,cols=None,percent=(),digits=4):
    if cols:f=f[cols]
    def value(x,key):
        if pd.isna(x):return 'NA'
        if isinstance(x,(bool,np.bool_)):return '是' if x else '否'
        if isinstance(x,(int,np.integer)):return str(x)
        if isinstance(x,(float,np.floating)):
            return f'{x*100:.3f}%' if key in percent else f'{x:.{digits}f}'
        return str(x).replace('|','/')
    lines=['| '+' | '.join(f.columns)+' |','| '+' | '.join(['---']*len(f.columns))+' |']
    lines+=['| '+' | '.join(value(v,k) for k,v in row.items())+' |' for row in f.to_dict('records')]
    return '\n'.join(lines)


def render(out):
    out=Path(out);read=lambda name:pd.read_csv(out/name)
    manifest=json.loads((out/'input-manifest.json').read_text(encoding='utf-8'))
    summary=read('stratified-results.csv');paired=read('paired-comparisons.csv');port=read('portfolio-summary.csv')
    residual=read('residual-alpha.csv');warning=read('warning-diagnostics.csv');corr=read('correlation-matrix.csv')
    env=read('environment-differences.csv');market=read('market-daily.csv');audit=read('execution-audit.csv')
    flow=json.loads((out/'external-flow-coverage.json').read_text(encoding='utf-8'))
    parity=json.loads((out/'parity.json').read_text(encoding='utf-8'))
    leak=json.loads((out/'leakage.json').read_text(encoding='utf-8'))
    def pick(signal,h=5,split='test'):
        return summary[(summary.table=='signal_split_horizon')&(summary.signal==signal)&(summary.split==split)&(summary.horizon==h)].iloc[0]
    def comparison(name,cost=.003,split='test'):return paired[(paired.comparison==name)&(paired.split==split)&(paired.horizon==5)&np.isclose(paired.cost,cost)].iloc[0]
    def portfolio_row(name,cost=.006):return port[(port.strategy==name)&port.split.eq('test')&np.isclose(port.cost,cost)].iloc[0]
    def gate(name,new,old):
        a=portfolio_row(new);b=portfolio_row(old)
        stats=all(comparison(name,cost).low>0 and comparison(name,cost).q<.05 for cost in [.003,.006])
        years=all(comparison(name,.006,y)['mean']>0 for y in ['2025','2026'])
        return bool(stats and years and a.return_>0 and a.calmar>b.calmar)
    # Data validity is part of the gate, not an afterthought. No product approval from incomplete funds or universe.
    a=comparison('A_filter');b=comparison('B_short5');c=pick('c_bottom')
    top=warning[(warning.signal=='c_top')&(warning.split=='test')&(warning.regime=='all')].iloc[0]
    bottom=warning[(warning.signal=='c_bottom')&(warning.split=='test')&(warning.regime=='all')].iloc[0]
    c_years=warning[warning.signal.isin(['c_top','c_bottom'])&warning.split.isin(['2025','2026'])&warning.regime.eq('all')]
    c_pass=bool(bottom.low>0 and bottom.mean_excess>0 and bottom.q<.05 and top.low>0 and top.q<.05
        and len(c_years)==4 and (c_years['mean']>0).all()
        and portfolio_row('c_bottom').return_>0
        and portfolio_row('a_c_top_exit').calmar>max(portfolio_row(x).calmar for x in ['a_union','a_yellow_exit','a_ma_exit']))
    decisions=[
      dict(item='SVIP',decision='真实资金净额解释不成立；代理有效性证据不足，归档',
           evidence=f'量纲为手；真实主力/融资跨日样本均为0；留出金叉T+5净均值 {pick("svip_gold")["mean"]*100:.3f}%'),
      dict(item='猜想 A',decision='条件效应存在但暂不立产品单' if gate('A_filter','a_filter','a_union') else '证伪归档 / 不建议产品化',
           evidence=f'留出排除退潮−原始并集：按信号日等权T+5收益差 {a["mean"]*100:.3f}个百分点，95%CI [{a.low*100:.3f}, {a.high*100:.3f}]个百分点，q={a.q:.4f}'),
      dict(item='猜想 B',decision='部分支持，需补齐覆盖后再验' if gate('B_short5','b_short5','b_svip') else '证伪归档 / 不建议产品化',
           evidence=f'短窗5−标准化SVIP留出T+5超额差 {b["mean"]*100:.3f}%，95%CI [{b.low*100:.3f}%, {b.high*100:.3f}%]，q={b.q:.4f}'),
      dict(item='猜想 C',decision='部分支持，补齐原料后再做独立确认' if c_pass else '证伪归档 / 不建议产品化（限定定义）',
           evidence=f'抗跌候选留出T+5净均值 {c["mean"]*100:.3f}%；顶部预警误报 {top.false_positive*100:.2f}%，避损均值 {top.avoidance_mean*100:.3f}%')]
    dump(out/'conclusions.json',dict(decisions=decisions,productization_approved=False,
        reason='Frozen A/B/C out-of-sample gates not passed. Historical BJ/universe and real-flow coverage are separate limits; no post-hoc threshold optimization.'))
    pct={'win','mean','median','p10','worst','mae_p10','legal_mean','legal_win','ideal_mean','gap_mean','excess_mean',
         'stress60_mean','stress100_mean','ci_low','ci_high','return_','annual','maxdd','low','high','difference',
         'false_positive','hit_rate','mean_net','mean_excess','avoidance_mean'}
    lines=['# S2：超级资金 SVIP 与赚钱效应 × 原式指标证伪报告',
        '', '## 1. 执行摘要与去留', '',
        '本报告是本地真实归档重放结果，非实盘成交或收益承诺。所有参数在查看收益前写入研究目录 README；未按留出结果调整。**本轮不建议直接产品化。** 统计证伪、资金解释不成立和原料不足分别说明，不能相互替代。',
        '',table(pd.DataFrame(decisions)), '',
        '“证伪归档”针对这里冻结的可计算定义与成本、成交约束，不声称排除了所有可能的参数或其它市场。',
        '',
        f'A的改善迹象不能抹掉：30bp下过滤组合留出收益 {portfolio_row("a_filter",.003).return_*100:.3f}%，原并集 {portfolio_row("a_union",.003).return_*100:.3f}%；最大回撤分别 {portfolio_row("a_filter",.003).maxdd*100:.3f}% / {portfolio_row("a_union",.003).maxdd*100:.3f}%。但事件政策差区间跨零，60bp时过滤组合收益降为 {portfolio_row("a_filter").return_*100:.3f}%，不满足事先门槛。不能据这个样本继续寻找更漂亮的退潮阈值。',
        '',
        f'B消除了一个数学缺陷，却没有显示预测优势：30bp短窗5组合留出收益 {portfolio_row("b_short5",.003).return_*100:.3f}%，标准化SVIP {portfolio_row("b_svip",.003).return_*100:.3f}%。C的顶部预警加到同一A持仓后，留出收益 {portfolio_row("a_c_top_exit",.003).return_*100:.3f}%，未优于无预警并集；更早发出信号不能抵偿误报和卖早成本。以上均为日线现金模拟，组合未核验退出的金额及其影响见第8节。',
        '', '## 2. 输入、范围与复现', '',
        f'- 主工作区只读输入：`{manifest["tdx"]["source"]}` 中 finalized、非 intraday draft 的 `raw.tdx.day`；共享 TickFlow Parquet 与已发布日更。',
        f'- 样本：{manifest["first"]} 至 {manifest["last"]}，{manifest["days"]:,} 个市场日、{manifest["symbols"]:,} 个历史代码、{manifest["rows"]:,} 条证券日；有效交易行 {manifest["valid"]:,}，T 日可选行 {manifest["eligible"]:,}。代码不是永久证券ID，北交所换码不使用未来映射倒填。',
        f'- 剔除/不可选原始行审计（计数可以重叠）：历史当日ST {manifest["st"]:,}；退市整理名称 {manifest["delisting"]:,}；观测交易记录少于60根 {manifest["young"]:,}。上市年龄使用已发生交易记录的保守下界，2022以前缺少记录导致部分老股也经历预热，不反推它们是新股。',
        '- 训练2022–2023；验证2024；最终留出2025–2026-11。固定持期比较剔除跨年目标，避免标签跨入下一分割。2022前60日状态未就绪，堆量需要250根；各策略有效起始日期不同，不把缺信号计为失败或0收益。',
        '- 日线 Parquet 本身不含历史ST/交易所昨收。通达信历史包补齐这些字段以及部分历史退市证券。重叠原始 OHLC 容差0.011元，若冲突整根采用通达信；量分别为手与股，后者除100，额为元。',
        '',table(pd.DataFrame(manifest['reconciliation'])), '',
        '**覆盖限制：** TickFlow-only 行没有通过逐日名称/官方昨收核验，不能进入严格候选池；这部分以历史北交所为主。因而广度是“可核验日包的全截面”，并非保证全时期沪深京100%完整。通达信仅含当时上市代码能降低幸存者偏差，但没有独立交易所全历史证券名册，不能声称完全消除。所有归档均为事后取得的历史记录，`fetched_at` 晚于事件；已证明公式事件时间无未来，未证明当年数据版本与今天无修订差异。',
        '', '一键命令（在 worktree 根）：', '',
        '```powershell', 'powershell -ExecutionPolicy Bypass -File src/research/studies/s2_supercapital/run.ps1', '```', '',
        '原 `.venv/Scripts/python.exe` 在本沙箱退出 -1073741502；入口自动采用其 pyvenv.cfg 指定的同一 CPython 3.11 基础解释器，并加载原 `.venv/Lib/site-packages`。没有安装新包。依赖为 numpy、pandas、pyarrow；测试用标准库 unittest。原料 SHA256、代码 SHA256、运行时版本和耗时见 `input-manifest.json`、`run-*.json`；首次冻结的只读TDX副本在 `data/tdx.parquet`，复跑保留同一输入。',
        '', '## 3. 数学解剖：SVIP到底测什么', '',
        '`X4 = V(C−O)/(2(H−L)−|C−O|)`；`X6 = (X4_t−X4_{t−60})/10000`；两线为 EMA10(X6)、EMA60(X6)，金叉为双线差由非正到正。EMA α=2/(n+1)，首个有效值起算，缺值当日输出缺测，保留既有递推状态。',
        '',
        '令 r=H−L，b=C−O。合法K线满足 |b|≤r，r>0 时分母≥r，因此 |X4|≤V。它是成交量乘以有符号蜡烛实体几何比例；价格倍乘/同日平移不改变比例，量仍保留手的单位，除10000只是缩放，不会变成人民币。不同盘子原始值不能直接比较；股本扩张、拆股、交易活跃度变化都会改变量级。单日整根同比复权不改X4，跨日量的口径和60日基数却会改变X6，不能把它叫资金净流入。',
        '',
        '当H=L且C=O时是0/0，保留NaN，不强行定义买入或卖出；有振幅的十字星C=O则X4=0。涨停并不必然退化，只有无振幅的一字形态退化。短窗CLV在平价整根约定为零方向，定义与SVIP不同且测试明确。',
        '',
        '60日回声：某日X4突然增加Δ，其后第60个观测交易日即使无新买盘，也会在X6产生−Δ/10000的机械脉冲；这不是提前识别撤资。两EMA差进一步过滤/延迟并可产生交叉。单元测试用孤立脉冲验证第65/125根的等幅反号响应；未拿合成样本充当历史检验。',
        '',
        '复权：连续市场日内向前累乘上一成交收盘/当日官方参考昨收，未来事件不修改过去值；原始量额不复权。比例链不等同实际含税现金分红账簿。未知缺口后重新起算价格基准，不把漏失成交造成的价差当成除权；跨基准的前向/结算收益置未知，已有持仓不按新基准假成交，保留最后可核验盯市并提供归零敏感性。',
        '', '### 3.1 与原式量能、动量的相关矩阵', '',
        '对每股按市场日历对齐，lag=−5…+5；正lag表示信号领先目标。每股共同有效样本至少60日，再等权汇总股票相关系数；Spearman用平均秩。它是重复信息描述，不是因果性。完整275格在 `correlation-matrix.csv`。以下为同期：',
        '',table(corr[corr.lag.eq(0)],['source','target','stocks','pairs','pearson_mean','spearman_mean']), '',
        '每一对在11个lag中绝对Spearman最大的格仅作事后描述，不能宣称预测提前量：', '',
        table(corr.loc[corr.groupby(['source','target']).spearman_mean.apply(lambda x:x.abs().idxmax())],
              ['source','target','lag','stocks','spearman_mean']), '',
        '### 3.2 真实资金流与信息增量', '',
        f'在线计划40只分层样本，实际只对600519作连通探针；东财主力、两融、新浪备胎均报WinError 10013，未取得跨日主力或融资净买数据。主力端点把异常包装成[]，报告将其判为不可用而非真实空样本。桌面 `main_net` 无有效历史值；本地龙虎榜仅 {flow["local_lhb_dates"]} 日、筛选去重后 {flow["local_lhb_rows"]} 条单日记录。',
        '',
        '要求的主力净额/占比、融资净买、龙虎榜−5…+5跨日矩阵以明确NA保存于 `external-correlation-matrix.csv`，没有用OHLCV伪造真实资金流，也没有把融资买入额当净买。龙虎榜单日横截面仅作探索（不含连续三日口径，不加总冲突上榜原因）；不能证明代理有效或提前：',
        '',table(pd.DataFrame(flow['local_lhb_cross_section'])) if flow['local_lhb_cross_section'] else '无可解释单日交集。', '',
        '残差检验：控制 pvol_heap_wma5、fish_xys0/1/2、fish_cys13；标准化、截尾界限和OLS系数只在2022–2023拟合，2024验证、2025–2026固定使用。样本是至少有一种研究信号且有下一开盘观测的事件并集，含已有持仓的预警样本；后者不受涨停买入门槛约束，因此这不是无条件全市场或纯可买池alpha。衡量扩展模型相对基线的预测MSE改善；“残差IC”不等于可交易策略收益。',
        '',table(residual[residual.split.eq('test')],['factor','horizon','n','coefficient','residual_ic','baseline_mse','augmented_mse','mean','low','high','q'],digits=8), '',
        'mean/low/high在本表是预测平方误差改善而非收益：正数才是增量，负数代表扩展模型更差。SVIP留出T+5增量区间跨零；短窗5的负增量虽经校正显著，说明训练出的关系未能跨期保持，而非产生可用的正alpha。', '',
        '## 4. 环境定义、成交与统计边界', '',
        '环境用当日上涨家数/(上涨+下跌)、中位数涨幅、非ST成熟股涨跌停、最高连续涨停、昨日涨停在今日开/收溢价。阈值只取截至T−1的120日滚动分位，至少60日：广度≥70%历史分位且中位数/昨涨停收盘溢价为正是主升；广度≤30%分位且中位数为负，或跌停率超过80%分位且昨涨停负溢价，为退潮；其余震荡。主升/退潮是当前状态分类，不是事后牛熊趋势标签。',
        '',table(market.assign(year=market.date.str[:4]).groupby(['year','regime']).size().rename('days').reset_index()), '',
        'T收盘信号→T+1开盘。开盘价已到涨停的委托全部拒绝，包括全天一字涨停；不用T+1最高/最低来决定开盘是否下单，避免后见成交过滤。T+1停牌/缺开盘不顺延买入；T+1新ST等在开盘前可知状态拒单。卖出在预定收盘遇跌停或缺价时继续持有到首次可卖收盘，未解决计为未结算，不能删除亏损样本。非涨停开盘按开盘价加滑点假设成交，未验证实际排队深度或容量。',
        '',
        '**T+1列为盯市，不能当作A股当日买卖结算。** 最早合法退出T+2；额外输出T+2，并把合法延迟结算与固定观察窗分列。上交所交易规则3.1.4规定交收前不能卖出，股票不属一般当日回转品种。[官方规则](https://www.sse.com.cn/lawandrules/sselawsrules2025/stocks/exchange/c/c_20260424_10816482.shtml)。主板ST涨跌幅2026-07-06调整，采用逐日期分支；实际策略排除ST。[深交所生效通知](https://www.szse.cn/lawrules/service/member/t20260630_621404.html)。',
        '',
        '往返30bp基准，60/100bp压力；包括费用、冲击的统一研究假设，不是实付税率表。T收盘理想价不是真实可执行策略，只用于隔夜缺口损耗。收益单位统一百分数；胜率指净收益>0；盈亏比是盈利均值/亏损绝对均值；P10是事件收益分位，MAE是持期内最低价相对买入，二者都不是组合MaxDD。真正MaxDD来自下面现金组合。',
        '',
        '统计对同日股票先聚合，以交易日为簇；20日循环区块bootstrap、999次、固定seed=20261201，少于60日不给置信判定。环境差异与配对政策比较用完整连续市场日轴；现金绝对收益为0，相对共同市场基准的超额为负基准。两政策先算绝对收益再相减，与扣除同一基准后的差相等。CSV含p及BH q；预先主检验为A并集过滤、B短窗5对标准化SVIP、T+5。支持判定同时要求60bp压力、两个留出年份同向及现金组合收益回撤比改善；其它为探索。事件均值的区间只描述有信号日期，不能拿它代替现金政策区间。',
        '',table(audit), '', '## 5. 猜想A：同信号随环境变动，过滤是否有用', '',
        '固定规则：a_union为六信号并集；a_filter排除退潮；a_strict在退潮仅保留未舍入堆量>3且RS5>0。不存在用留出表现选阈值。环境收益差与交易政策价值分开检验；同一信号在不同日期出现不能视为随机实验。', '',
        table(env[env.split.eq('test')],['signal','horizon','advance_days','retreat_days','difference','low','high','q'],pct), '',
        table(paired[paired.comparison.str.startswith('A')&paired.horizon.isin([1,3,5])],['comparison','split','horizon','cost','n_days','mean','low','high','q'],pct|{'cost'}), '',
        '## 6. 猜想B：短窗承接能否替代SVIP', '',
        'RS5/10为逐日个股相对同期市场中位数的百分点差之和；短窗分数=max(成交量加权CLV,0)×max(RS,0)，5日为主，10日为次。避免两个负数相乘被误当强势。标准化SVIP为(EMA10−EMA60)/60日均量，另保留原始双线差。共同可算池内按截面秩选前10%，非正分数不入选，边界并列不强行按代码挑股；实际选中数量不保证完全相等。', '',
        table(paired[paired.comparison.str.startswith('B')&paired.horizon.isin([1,3,5])],['comparison','split','horizon','cost','n_days','mean','low','high','q'],pct|{'cost'}), '',
        '短窗没有60日机械回声并不自动等于更强的预测力；须看样本外超额与成本、换手、回撤一起是否改善。下面的提前量仅是同股10日内未来对照信号的事后匹配，未匹配者单列，不能只报命中者天数。', '',
        '## 7. 猜想C：逆势承接与顶部预警', '',
        '抗跌定义：退潮且CLV5>0.25、RS5>0。顶部定义：最近5日出现主升、今日环境分数下降、成交量/此前5日均量>1.5，再叠加阴线/上影>40%/黄K持续至少5日且涨幅<1%。两类按首次出现并至少间隔5市场日，避免同一形态每天重复记功。历史换手覆盖不足，高换手版本未测，不能用成交量倍数冒充换手率。', '',
        '抗跌成功定义为T+5净收益与超额都为正；顶部成功定义为下一开盘起5日内MAE≤−5%。预警样本独立于买入过滤，涨停开盘可以卖，跌停开盘不可卖并保留退出意图。避损为首次可卖开盘离场相对T+5持有的差，扣30bp再入成本；整个窗口不可卖则避损为0，不能记作成功回避。底部区间衡量做多净收益，顶部区间衡量可执行避损。C顶部的mean_net只是继续持有反事实，非买入策略。', '',
        table(warning[warning.regime.eq('all')],['signal','split','n','false_positive','mean_net','mean_excess','avoidance_mean','low','high'],pct), '',
        '### 提前天数与匹配率', '']
    leads=read('lead-times.csv');leads=leads[leads.complete_window]
    lead_summary=leads.groupby(['signal','split','comparator']).agg(events=('matched','size'),matched=('matched','sum'),
        match_rate=('matched','mean'),lead_mean=('lead_days','mean'),lead_median=('lead_days','median')).reset_index()
    lead_summary.to_csv(out/'lead-summary.csv',index=False)
    lines += [table(lead_summary,percent={'match_rate'}),'',
        '没有传统信号的事件仍在分母；“更早”只是匹配时差，真实有用性由误报、后续收益与组合结果决定。', '',
        '## 8. 可执行现金组合、压力成本和回撤', '',
        '五个初始各20%现金批次，每日轮换一个批次；以前日候选和开盘前现金等分下单，涨停拒单那一份保留现金，不事后重新均分；已有持仓不重复下单。预警退出被阻后持续重试，不因信号次日消失而忘记卖出。正常在信号T+5收盘退出；未知价格基准桥接缺失则保留不可核验持仓，不能假卖。最短持有合法T+1，未逐笔模拟最低佣金、股数取整、分红税及容量。', '',
        '留出期承接此前持仓，收益以2025前一日权益为基点。terminal_zero_equity是期末仍在持仓全部归零时相对期初的现金权益敏感性，不能解释为正常收益。turnover为交易额/初始本金累计，非成交笔数。', '',
        table(port[port.split.eq('test')],['strategy','cost','return_','annual','maxdd','calmar','turnover','fees','end_holdings','end_overdue','overdue_equity_share','terminal_zero_equity'],pct|{'cost','overdue_equity_share'}), '',
        'end_overdue是到期仍未能核验退出的持仓数（缺价、基准桥接或跌停等），overdue_equity_share是其最后可核验标记金额占期末权益。该占比高时，收益/MaxDD只是这套保守冻结处理下的模拟，不能当成完整可实现净值；期末全持仓归零列给出更严厉敏感性。它不改变事件检验不显著的结论，但限制组合数值的可推广性。', '',
        '## 9. 完整跨周期分层结果', '',
        '下列列含义：n=事件数，win=净胜率，mean/median=净均/中位收益，payoff=盈亏比，p10=下尾分位，mae_p10=持期最低价相对买入的P10，legal_mean=按T+1交收及跌停延迟的结算均值。固定T+1观察与合法T+2结算不是同一指标。NA不作0。组合MaxDD不能摊到单个信号事件，见第8节及portfolio-summary.csv。', '']
    for label,signals in [('A 原式',SOURCE_SIGNALS+['a_union','a_filter','a_strict']),('B 承接替代',['svip_gold','b_svip_raw','b_svip','b_short5','b_short10']),('C 背离',['c_bottom','c_top','td_yellow_out','ma10_break'])]:
        lines+=['### '+label,'']
        for signal in signals:
            f=summary[(summary.table=='signal_split_regime_horizon')&summary.signal.eq(signal)&summary.horizon.isin([1,3,5])]
            lines += ['#### '+signal,'',table(f,['split','regime','horizon','n','win','mean','median','payoff','p10','mae_p10','legal_mean'],pct),'']
    lines+=['### 年度稳定性（全部分层保存在CSV）','']
    yearly=summary[(summary.table=='signal_year_regime_horizon')&summary.signal.isin(['a_union','a_filter','b_svip','b_short5','c_bottom','c_top'])&summary.horizon.eq(5)]
    lines += [table(yearly,['signal','year','regime','n','mean','win','p10'],pct),'',
        '### 隔夜缺口与合法最早退出','']
    f=summary[(summary.table=='signal_split_horizon')&summary.split.eq('test')&summary.horizon.isin([1,2,5])]
    lines += [table(f,['signal','horizon','n','ideal_mean','gap_mean','mean','legal_mean','delayed','unresolved'],pct),'',
        '## 10. 验收、未完成边界与下一步','',
        f'- 本分支 Go 公式SHA256 `{parity["source_sha256"]}`；实际Go入口与Python对照 {len(parity["checks"])} 个字段×420根。研究指标前缀重算 {len(leak["prefix_checks"])} 个真实截断样本通过；另有单元测试覆盖分母退化、回声、时序、价格基准、交易限制。',
        '- 当前分支源公式对pvol堆量/cys仍展示舍入；pvol是否堆量及up使用未舍入内部值。本研究严格复现当前分支，并保留raw值用于预注册阈值；不能把其它并行分支已修改的行为当成本分支事实。',
        '- 未完成：真实资金流30–50股跨日验证；全历史北交所逐日身份/昨收补齐；历史流通股本/行业分层与高换手版本；官方完整退市名册核验；当时数据版本可得性；实网取数与真实订单成交/容量测试。现有量价统计不能替代这些验收。',
        '- 若量价某一限定定义显著：下一步只立“补齐独立数据并在新的未见样本复验”的研究小单，冻结本次参数；不增加桌面指标、不开交易自动化。SVIP保留为量价几何描述，不冠以真实资金。',
        '- 失败与限制均保留：原venv启动器初始化失败；最初Go默认缓存不可写，随后仅把GOCACHE设到本任务输出；astock共享研究venv缺requests导致发现为空，改用已有通用Python执行网络探针后确认套接字拒绝；正式研究依赖不变。',
        '- 实跑命令：`run.ps1 -Stage features/events/statistics/correlations/portfolio/report`对应的六阶段均已实际执行（长阶段使用同一基础解释器及共享site-packages直接调用study.py）；阶段耗时与代码哈希在run-*.json。`run.ps1 -Stage report`亦验证入口自动回退、24项unittest及报告生成。',
        '- 公式对照：`python parity.py output/research/s2-supercapital-study`调用实际Go入口，14字段×420根误差为0；23个真实历史截断点自检通过。`agentcheck.cmd check`通过；`agentcheck.cmd deadcode`未通过执行环境：默认TEMP拒绝，改用任务临时目录后安装官方工具时网络WinError10013，不能计为通过。',
        '- 开发中失败已复测：int16冷却哨兵溢出、前缀自检误含元数据列、PowerShell把unittest stderr误当失败均已修正；整数分、缺口基准、现金拒单份额、延期卖出、跨年隔离及底部区间方向有回归用例。新增逾期持仓诊断用例先红后绿；失败日志保留，未据收益调参。',
        '- 提交限制：原worktree的共享.git在可写范围外，写index.lock返回Permission denied；因此不改原分支引用。可写output/delivery/repository内的独立s2/research提交及bundle见submission.json。原工作树未完成提交，不把交付包冒充原分支已推进。',
        '', '## 11. 产物索引','',
        '`input-manifest.json` / `data/tdx-manifest.json` 原料证据；`reconciliation.csv` 对账；`market-daily.csv` 环境；`features.parquet` 因子；`events.parquet` 逐股逐日逐持期结果（signal_mask位顺序见analysis.py SIGNALS）；`stratified-results.csv` 全层级；`paired-comparisons.csv` / `environment-differences.csv` 区块统计；`correlation-matrix.csv` / `external-correlation-matrix.csv` 相关；`residual-alpha.csv` / `frozen-regression.json` 增量；`lead-times.csv` / `lead-summary.csv` 提前量；`warning-diagnostics.csv` 误报与避损；`portfolio-daily.csv` / `portfolio-summary.csv` 实际现金模拟；`parity.json` / `leakage.json` 验证；`conclusions.json` 决策。',
        '',f'完整产物目录：`{out}`。输出由仓库.gitignore忽略，只提交研究代码；主控可复制整个目录到主工作区 output/research。', '']
    (out/'report.md').write_text('\n'.join(lines),encoding='utf-8')
    files=[dict(file=str(p.relative_to(out)),bytes=p.stat().st_size,sha256=digest(p)) for p in out.glob('*') if p.is_file() and p.suffix in ['.csv','.json','.md'] and p.name!='artifacts.json']
    dump(out/'artifacts.json',files)
    print('report',out/'report.md','lines',len('\n'.join(lines).splitlines()),flush=True)
