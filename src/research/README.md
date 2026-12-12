# 历史研究

本目录保存冻结快照读取、固定窗口比较和 TickFlow 事实重算所用的 Python 模块。数据来自项目的 `assets/research`。`assets/research/SHA256SUMS` 以项目根目录为基准登记复制时的源码与数据哈希。`assets/research/provenance-paths.json` 记录冻结日线清单内绝对路径所对应的本地身份原件。读取时沿用清单及其日期关系。

## 运行

在项目根目录执行。这个 Windows 环境使用 Python 3.11.15 和 `src/research/requirements.txt` 中的定版依赖。

~~~powershell
$python = '.\src\research\.venv\Scripts\python.exe'
$code = '.\src\research\replay'
$data = '.\assets\research'
$facts03 = "$data\reports\maintenance\jobs\WB-MARKET-SNAPSHOT-COMPARE-20261113-01\evidence\reconstruction\2026-11-03\facts.json"
$facts05 = "$data\replay\out\acceptance-tickflow-v2\2026-11-05\facts.json"
$plan = "$data\reports\maintenance\jobs\WB-MARKET-OBSERVATION-20261113-01\evidence\window-plan.json"

& $python -B -X utf8 "$code\market_snapshot.py" 2026-11-05 --time 15:00 --facts $facts05 summary
& $python -B -X utf8 "$code\market_snapshot.py" 2026-11-03 --time 15:00 --facts $facts03 compare --to-date 2026-11-05 --to-facts $facts05 --comparison-mode snapshot_pair
& $python -B -X utf8 "$code\market_observation.py" --manifest $plan
& $python -B -X utf8 "$code\reconstruct.py" 2026-11-06 --time 15:00 --daily-root "$data\replay\data\daily" --minute-root "$data\replay\data\minutes5m" --output '.\output\research\2026-11-06'
~~~

两端模式比较 11 月 3 日和 5 日，依据冻结来源的观察日历。五日窗口同时包括四次相邻比较。重算输出写入指定目录，原始事实与计划保留冻结版本。若需重放已发布日更修订，可显式加 `--updates-root ".\assets\research\replay\data\daily-updates-acceptance"`，其中 2026-11-04 有已发布修订。 现有 `historical_bars.py` 查询及覆盖目录也可加 `--updates-root` 读取同一发布索引；Go/CLI/MCP 配置使用可选 `bars_updates_root`。已发布修订按整日替换，缺券不能回退基础库；已发布证据损坏显式报错，未发布失败记录仅列入目录诊断。

TickFlow 日线的计划窗口为 1990-12-19 至 2026-11-08，5 分钟线的计划窗口为 2025-11-09 至 2026-11-08。清单登记的原料日期并集分别为 1990-12-19 至 2026-11-06、2025-11-10 至 2026-11-06。CLI `data-coverage` 和同名 MCP 工具提供两种周期的目录，单券实际可用日期和分钟以 `historical_bars` 查询为准。原料采用事后取得的未复权版本。实时补采与旧 SQLite 来源留在各自原有入口。

重建虚拟环境时，从项目根目录运行 `py -3.11 -m venv src/research/.venv`，然后运行 `src/research/.venv/Scripts/python.exe -m pip install -r src/research/requirements.txt`。迁入时使用本机已安装的相同版本，逐文件核对了分发包 RECORD。

连续日更使用独立生产根 `output/research/daily-updates-production`，不改写 acceptance 的失败尝试。TickFlow SDK 版本固定在 `requirements.txt`，`tools/api_keys.py` 是本地实现，读写本机既有密钥库 `%LOCALAPPDATA%\investment-system\api_keys.json`（2026-11-17 从旧工作区搬入，不再转发；同目录 `dispatch_log.py` 提供文件锁）。`Invoke-DailyUpdate.ps1` 负责启动补跑及盘后更新，`Register-DailyUpdateTask.ps1` 注册 `Guanlan-Research-Daily-Update`；任务复用既有交易日、15:40 门、断点、日/5m 对账和原子 manifest 发布，不放宽质量门槛。2026-11-16 生产回执记录 5572 只有双周期数据、7 只双源空响应；因子缺失与无效事件单独保留，不属于原始量已完成发布范围。

现有补采已到 2026-11-13，位于 `assets/research/supplements/20261114`，并非没有原料。共享历史查询通过 `bars_dataset_index`（该目录的 `dataset-index.json`）和 `bars_dataset_root`（项目根）消费其优先级、身份回补、异常复查与尾段。选择顺序为基础库 → 已发布整日修订 → 索引补采实际行；按证券、日期、分钟去重，补采空响应不删除旧真实行。涉及已知跨周期差异的单券查询标为 partial。日线/5m 目录的有效末日均为 11 月 13 日，5m 为 246 个观测日并集，不能当作每只证券完整历史或 250 日分位。冻结市场事实仍沿已登记快照读取，不因接入原料而自动生成新日期事实。

## 专项研究目录

- [studies/s2_supercapital](studies/s2_supercapital/README.md)（2026-12-01 归档，提交 `89e6919a`）：超级资金 SVIP 数学解剖及「赚钱效应 × 原式指标」猜想 A/B/C 无未来函数分层回测证伪（样本 2022–2026 共 1,188 日 / 6,072,198 证券日）；四项均未达产品化门槛，不合入 `src/desktop/`。完整报告位于 `output/research/s2-supercapital-study/report.md`。
