# 观澜 React 前端

观澜桌面程序的 React 前端。此快照直接收录前端源码。桌面构建入口见 [build-react.cmd](../build-react.cmd)，整体说明见[源码导读](../../../README.md)。

## 运行

Node.js 与 npm 需在 PATH 中。

```bash
npm ci                   # 按 package-lock.json 安装
npm run dev -- --port 5180 --strictPort   # 浏览器里用 mock 后端
npm run typecheck
npm test                 # node --test 跑 src/**/*.test.mjs
npm run depcruise        # 依赖方向检查（已知违例见 .dependency-cruiser-known-violations.json）
npm run build            # 输出 dist/
```

`npm test` 会读后端仓的 `src/marketdata/contracts/`，要在子模块位置（后端仓 `src/desktop/frontend-react`）运行。`tools/contract_packet_check.mjs` 与 `tools/feed_packet_recovery_check.mjs` 还依赖旧工作区的 workbench_page.mjs（预览页驱动），该文件未迁入任何仓库，目前在两仓内无法运行。Windows 上命令写作 `npm.cmd`。技术栈与锁定版本见 `package.json`（全部精确版本）：React 19、Vite 8、TypeScript 5、Tailwind 4、react-grid-layout 2、zod 4、ECharts 6。状态容器是 `core/store.ts` 里的 `useSyncExternalStore` 小实现。

`tools/` 下是数据包契约与 feed 恢复的检查脚本；`prototypes/`、`research-*.html` 与 `scripts/research-preview.mjs` 是布局与研究页的原型和预览。

## 独立组件示例

启动 Vite 后打开 `/component-examples.html`。该入口只加载 React、公共样式和示例组件，可以独立核对主题、键盘与数据展示。接入页先引入 [`src/styles/components.css`](src/styles/components.css)，再按示例导入组件。桌面入口使用自己的 [`base.css`](src/styles/base.css) 加载同一套公共样式与网格规则。

- [`Segmented`](src/ui/Segmented.tsx) 的按钮组传 `options` 与 `ariaLabel` 即可运行，默认选中第一项。需要联动时传 `value` 和 `onChange`。有对应内容的页签使用 `role="tablist"`，并将 `useId()` 生成的 `tabsId`、选中值和选项交给 `SegmentedPanels`。
- [`InlineCitation`](src/ui/HoverCard.tsx) 的纯文本可经指针或键盘焦点预览。内容有链接或按钮时加 `interactive`，点击、Enter 或 Space 后可进入浮层，Esc 回到原触发器。
- [`ChartLegend`](src/views/ChartLegend.tsx) 接收 `items`。图例项传入 `onToggle` 即可点击或用键盘切换对应曲线，通过 `visible` 同步当前状态，省略时视为可见。外围设置 `@container` 后，宽度小于 340px 时收起标有 `optional` 的静态项和按钮读数，保留可点击的标签。
- [`QuoteHeadline`](src/views/QuoteHeadline.tsx) 接收当前点的 `price` 和 `changePct`，固定主价格与涨跌槽位。需要读数随光标变化的图例用 `valueWidth`，例如均量用 `volume`，固定位置并保留缺值占位。
- [`MinuteChart`](src/views/MinuteChart.tsx) 接收交易日、昨收和分钟点。默认含图高、价格、涨幅与光标，可用方向键、Home 和 End 查点，Esc 返回最新。未知日期、昨收或读数传 `null`，成交量以手为单位。正式 [`MinuteView`](src/panels/minute/MinuteView.tsx) 使用 `fill` 填满容器，并提供行情、重试、图上标注和跨面板光标。
- [`PoolTable`](src/panels/pool/PoolTable.tsx) 默认显示名称、涨幅、现价，`rows` 只需 `code`、`name`、`changePct` 与 `price`。空数组显示空态，`null` 显示「—」。正式涨停池提供完整行和列布局，并由外层接排序、分组和证券联动。
- [`ConstituentOverlayPlot`](src/panels/constituents/ConstituentOverlayPlot.tsx) 接收 `rows`、`day` 和 `series`。序列以证券代码索引，`x` 为 0–240 分钟槽，`y` 为相对昨收的百分比。缺分钟会断线，默认选三只，最多四只。正式 [`ConstituentOverlay`](src/panels/constituents/ConstituentOverlay.tsx) 按所选证券取同日数据。
- [`FuturesDailyChart`](src/panels/futures/FuturesDailyChart.tsx) 最小传 `code` 和按日期升序的 `bars`（`date/open/high/low/close`）。内置默认高度和悬停读数，空序列显示空态。业务面板提供合约切换、同日现货或板块对照和来源状态。
- [`BoardRelationshipChart`](src/panels/board/BoardRelationshipChart.tsx) 与 [`BoardDetailTable`](src/panels/board/BoardDetailTable.tsx) 可共用包含 `code`、`name` 与 `quote` 的行。关系图用涨幅与主力净占比定位，缺坐标单独计数。明细表可由上层控制排序、层级和联动。
- [`RankingTable`](src/panels/ranking/RankingTable.tsx) 的默认列只需要 `code`、`name`、`price` 和 `changePct`。正式榜单传入完整行情行、排序状态及行操作，缺值与真实零分开显示。
- [`LhbRankTable`](src/panels/lhb/LhbRankTable.tsx) 接收归一后的榜单行。提供 `seats` 时可展开行内席位，取数和缓存由调用方负责。独立样例演示正常、空席位和读取失败。

对应的最小调用在 [`src/pages/componentExamples.tsx`](src/pages/componentExamples.tsx)。组件接上行情及联动后的实际行为由 `/component-workbench.html` 校验。

开发数据可从样板台菜单选择「真实分时回放」，也可直接打开 `/component-workbench.html?scenario=archive`。首批使用 [中际旭创 2026-10-16 腾讯归档](src/pages/sampleMarketArchive/minute-2026-10-16.json)，包括来源时间、原始归档摘要和按手的分钟成交量。归档数据经 [回放适配器](src/pages/sampleMarketArchive/replay.ts) 提供给现有分时接口。后续板块样本按实际 `secid` 录入 `boardMinutes`，格式沿用 `GetGlobalIndexTrend` 回包。当前光通信模块目录可用，价格分时缺档。

[`checkComponentExamples(page, baseUrl)`](tools/component_examples_check.mjs) 可接入已有的无界面 Playwright 会话。也可在开发服务器运行时，使用环境中的 Playwright 执行 `node tools/component_examples_check.mjs`。命令可依次传预览地址、Playwright 模块路径和 Chromium 可执行路径。

```tsx
<MinuteChart series={{
  date: '2026-11-06',
  preClose: 23.28,
  points: [
    {t: '09:30', price: 23.28, avg: 23.28, volume: 0},
    {t: '09:31', price: 23.32, avg: 23.30, volume: 350},
  ],
}} />
```

## 目录

| 位置 | 职责 |
|---|---|
| `core/commands.ts` | 命令注册表、`execute()`、操作记录、`undo()`、`listCommands()` |
| `core/panels.ts` | 组件声明 `PanelDef` 注册表 |
| `core/uiState.ts` | `getUiState()`：给模型读的界面状态 |
| `core/appState.ts` | 应用状态（页面、布局、容器实例、选中、引用、消息）；只由命令改写 |
| `core/backend.ts` / `mockBackend.ts` | 后端适配：有 `window.go.main.App` 用 Wails，否则用确定性 mock |
| `core/feed.ts` | 共享轮询投影：同一 key 一个源，视图与 `snapshot()` 读同一份；在途不叠加、隐藏暂停、切回即补 |
| `core/trading.ts` | 交易时段（后端口径，失败退回本地时钟）：盘中按刷新间隔、盘后 10 倍（至少 60 秒） |
| `core/persist.ts` | 布局持久化：600ms 自动存，失败重试，写成功才更新 `savedAt`；坏档备份为 `.broken` |
| `core/quote.ts` | 从 StockInfo 派生涨跌，只算一次 |
| `commands/*` | 各领域命令（nav、canvas、panel、link、layout、edit、stage、chart、table、board、pool、watchlist、settings、ai、ui、history） |
| `panels/*` | 组件：投影 + 视图 + PanelDef，见下文「现有组件」 |
| `canvas/` | 网格画布（react-grid-layout v2，12 列）、容器框、左侧组件库、二级组件菜单、右键短菜单、布局中心（预制/自定义布局） |
| `shell/` | 导航、顶栏、命令面板（Ctrl+K）、快捷键、主题 |
| `ai/` | AI 侧栏：对话（流式）、监控占位、操作记录、输入框与 ＋/@ 引用；`aiConfigs.ts` 管连接列表，`chatClient.ts` 拼上下文并收流 |
| `pages/` | 占位页、AI 接入页（连接增删改测、设为默认）、设置页 |
| `styles/theme.css` | §5.1 浅色/深色变量，经 Tailwind v4 `@theme inline` 生成工具类 |

## 命令怎样工作

```ts
defineCommand({id, title, params: zodSchema, run, undo?, risk: 'read' | 'edit' | 'confirm'})
await execute('watchlist.add', {code: '601318'}, 'user' | 'ai')
await undo()          // 撤销最近一条可撤销记录；undo(seq) 撤销指定记录
listCommands()        // [{id, name, description, risk, undoable, requiresConfirmation, parameters: JSONSchema}]
```

- `execute()` 先用 zod 校验参数，再执行，结果（含失败与拒绝）都写进操作记录 `{seq, time, source, id, title, text, params, undoable, ok, error?, undone?}`。
- 操作记录按实际变化记（R-WB-023）：纯界面命令（`view`：翻页、开合侧栏/导航、切 AI 页签、开合组件库、命令面板）与编辑事务边界（`edit.begin/commit/abort`）不进记录；`layout.switch` 例外留一条中文记录（`log: true`），不占撤销栈；命令可给 `changed()` 声明「没有实际变化」而不记——已覆盖重复填同一组件同参数、同几何提交（RGL 数组顺序不算）、切回当前布局/同一设置值、固定同一只标的、点同一联动标的/同一板块、重复加入同一 AI 引用、移除不存在的引用、清空空对话、自选已关注、布局改成原名。主文案用命令的 `describe()` 给中文一句（如「把容器填入「盘口」」），`id`/`params` 只作诊断。撤销（界面按钮与模型的 `history.undo`）都不新增记录，只把原条目标「已撤」。
- `source: 'ai'` 时，`risk: 'confirm'` 或没有 `undo` 的非只读命令要先经用户确认（默认 `window.confirm`，可用 `setConfirmer()` 换成自己的对话框）。用户点击不弹确认。
- 界面按钮一律调 `execute()`，不直接改状态。拖动、缩放结束后提交 `canvas.setLayout`；自选点行是 `link.setSymbol`（把本容器所在联动组切到该只，同时更新全局选中）。只有浮层开合（新建容器按钮、联动组菜单、组件清单）这类瞬时界面状态不走命令；选中哪一格、组件库收没收起仍各走一条 view 命令（`panel.select` / `canvas.setLibrary`），模型读到的与界面上一致。
- `listCommands()` 的 `parameters` 由同一份 zod 定义经 `z.toJSONSchema()` 生成，可直接转成 Vercel AI SDK / OpenAI 的工具定义；`name` 把点号换成下划线以符合工具名规则。
- 开发时在浏览器控制台可用 `window.workbench.execute / undo / listCommands / getUiState / ops()`。
- 撤销本身不是命令，不进记录，免得「撤销的撤销」无限套叠。

现有命令按命名空间分组（完整清单以 `listCommands()` 为准）：`nav.*`、`layout.*`、`canvas.*`、`panel.*`（含 `fill / select / setSymbol / setLink / setParams / setNote / maximize / restore / point / getSnapshot`）、`link.*`、`selection.set`、`edit.*`（编辑事务）、`stage.*`、`chart.*`（指标、平移、画线、区间标记）、`table.*`、`board.children`、`pool.screen`、`watchlist.*`（含分组、列、排序、批量添加）、`settings.setAiConfig`、`review.openBaseline`、`ai.*`、`ui.*`、`history.list / undo`。没有下单命令。

**先有容器、再放组件**（卡 1，照复盘版）：入口只调 `canvas.addPanel {}` 建空白容器（`type: null`，id 前缀 `bl`，4×8 起，放不下退 2×8、2×3，再不行提示「画布已满，先删除容器或换一个布局模板」）；组件只经 `panel.fill {panelId, type}` 放进去（填空白或换掉已有，保 id、联动组、几何）。`canvas.addPanel` 的 `type/code` 是给模型与脚本的捷径（等价于建空白容器 + 立刻填充），`at {x,y}` 是拖到画布空处时的鼠标落点（压到别的容器就退回第一个空位）；界面入口只传 `{}`。

## 组件库与放组件（卡 1 第 3–8 行）

- 左侧纵列 `canvas/PanelLibrary.tsx` 常驻、可收起；收起状态存 `LayoutDef.library`（`closed` / `open`，随布局存档）。收起入口在库自己标题行右侧（`aria-label="收起组件库"`，R-WB-024：顶栏不重复放），收起后原位置留 30px 窄轨，上面是「展开组件库」按钮。顶上四行用法，按 `def.group` 分组，每项只有名字，悬停出一行 `def.description`（不做预览图）。
- 点选：填**数组里第一个**空白容器（复盘版 `clickAdd`），没有就新建一格再填；拖入容器：空白填上、已有组件替换，走同一条 `panel.fill`，可撤销。
- 拖到画布空处：在鼠标处新建 4×8 并填入；压到已有容器就挪到第一个空位。落点不再画蓝/黄描边与「替换为 X」（旧派单带来的表现，用户没要过，已撤）。
- 「添加组件 / 换组件」是二级菜单（大类 ▸ 组件），`canvas/ComponentMenu.tsx`：空白容器「＋ 添加组件」、标题栏「⇄ 换组件」、右键「添加/换组件 ▸」三处共用。弹层用 `createPortal` 挂到 `body`、固定定位（`z-70`），按按钮矩形摆放，空间不够翻到上方、左右夹进视口——放在容器里会被 `overflow:hidden` 裁掉、也会被左侧组件库盖住（WB-041）。
- 右键短菜单（`canvas/PanelMenu.tsx`）：添加/换组件 ▸、展开组件库、上方/下方/左侧/右侧插入容器（接 `canvas.insertAt`，把目标对半分）、加入联动组 ▸、删除该容器；菜单开着时 Esc 先收菜单。
- 空白容器：正文「空白容器」+「从左侧组件库拖进来，或在这里选一个组件」+「＋ 添加组件」，底行「联动组 N · 标的 · 编辑布局时可右键换组件、拆分插入、删除」；标题栏只留联动组色点。

## 布局中心（卡 1 第 9–12 行）

- 空白画布「选布局模板」或顶栏「布局中心」打开（`canvas/LayoutCenter.tsx`）。预制页按窗口数分组、升序（1/2/3/4/6/8/9），每格画带边框的小块、相邻留缝，格数与比例一眼可数（R-WB-025）；现有 15 种一个不删、不新增 5/7 窗口。
- 预制布局：15 个等分空格缩略图，坐标照抄旧 Vue 复盘版 `Workbench.vue:255-271`（该前端已移除）；套用后每格都是空白容器。编辑态重排当前布局（现有组件按数组顺序带入前 N 格，多出的移除并提示）；看盘态新建一套布局、当前布局不动——两条路都写在 `canvas.applyTemplate` 里，开发期 `canEditLayout()` 恒真走编辑态。
- 自定义布局：各套布局的缩略图卡片，按组件大类着色，显示容器数与保存时间；点击切换、× 删除、「新建自定义布局」开空白画布。
- 底部：取消编辑（整份回滚，用 `edit.begin/abort` 快照）、关闭、保存模板…（复制当前布局）、保存并应用（`edit.commit`）。
- 编辑态只有一个开关：`core/mode.ts` 的 `canEditLayout()`，开发期恒为真；MVP 收尾只改这一处。

联动组（同花顺式）：每组持有 `symbol` 与 `sector`，按布局分别保存；「无」= 该容器自己的固定标的。换组时把当前看到的标的固定下来，显示不跳变。

## AI 对话怎样走

- 前端只拿连接信息与掩码（`GetAiConfigsMasked`）；Key 明文留在 Go 后端，WebView 拿不到。
- 发送时 `chatClient.ts` 拼两段：用户引用的冻结快照（排最前）＋ 最近 12 条对话，再调 `ChatStream`。
- Go 侧 `ChatStream`（`backend/chat`）按所选连接建模型，流式增量经 Wails 事件 `ai:chat` 回来，写进同一条 AI 消息；
  `CancelChat` 取消在途请求。
- 失败落在同一条消息里（状态 error），不另造错误气泡；过期请求的事件按 `id` 丢弃。
- 模型可自己取数：Go 侧在进程内起一个 MCP 服务（`src/marketdata/capability/mcpserver`），把只读工具交给模型；与独立 `guanlan-data` CLI/MCP 共用同一套工具注册（共 30 个只读工具，完整清单与参数见 `src/marketdata/cmd/guanlan-data/README.md`）。
  每次取数另发一条 `{type:'tool'}` 事件，在回复里列出来。工具只读：不写盘、不下单；取不到写 `unavailable`，不拿 0 顶。
- 两条数据路同一外壳：前端快照经 `toPacket()` 在边界转一次，与 Go 侧数据包同一组必填键
  （`layer / provider / projection / params / as_of / fetched_at / status / errors / note / data`，含数值时另有 `units`），`data` 用 snake_case 键名。
  两端都按后端仓 `src/marketdata/contracts/packet.schema.json` 校验（Go：`src/marketdata/contract.ValidatePacket`；前端：`tools/contract_packet_check.mjs`，目前缺预览页驱动，见「运行」一节）。
- 时点口径：`as_of` 一律是**行情时点**（供应商给的时间），不是本机取数时刻；取不到就留空并在 `note` 里说明。
- 日K口径：按 `qfq` 取，`source` 与 `data.adjust` 写明复权方式。新浪那条回退链不认复权参数
  （2026-11-07 实测与东财 `fqt=0` 逐日一致），落到它时会标「不复权」并加 `note`，不与前复权序列混算。

## 新增一个组件

1. 在 `panels/<type>/` 写投影（`useFeed` 取数并派生）、视图、`definePanel({...})`。
2. 在 `panels/index.ts` 加一行 import。`canvas.addPanel` 的类型枚举、组件库分组、「＋ 添加组件」清单自动带上（分组取 `def.group`）。
3. `snapshot()` 读同一份投影（`peekFeed`），不在视图里另算。未知用 `null`、真实空用 `[]`、零用 `0`。
4. `snapshot().asOf` 只填行情时点，由投影的 `load()` 从数据里取（盘口取新浪「时间」，自选取各行 `time` 最大值）；
   取不到就 `null`——`feed` 会另存 `fetchedAt`，界面自动写「取于 HH:MM」，不能拿取数时刻冒充行情时点。
   读页面时点用 `lib/format.ts` 的 `asOfText(asOf, fetchedAt)` 一处出，别各写各的。
   带复权的图表（日K）必须在页面上写明口径（前复权/不复权）。

## 怎样接进 Wails

以下路径相对后端仓 `src/desktop/`（本仓库在那里的位置是 `frontend-react/`）。

1. 打包：`build-react.cmd`（先 `tsc` 与 `vite build`，再 `wails build -tags "desktop,production,custom,reactui" -o guanlan.exe`），产物进项目的 `output/candidate`。`assets_react.go` 用 `//go:embed frontend-react/dist` 嵌入本仓库的构建结果。
2. 运行：`run-react.vbs`（打包版，无控制台，`GO_STOCK_INSTANCE=guanlan`）或 `dev-react.cmd`（vite 5180 + wails dev 34125，`GO_STOCK_INSTANCE=guanlan-dev`，状态在 `scratch/desktop-dev`）。
3. 运行时适配：`core/backend.ts` 每次调用都检查 `window.go.main.App`，Wails 注入后自动走真实后端，不需要改组件。
4. 需要更多后端方法或修改 Go 导出 DTO 时：在 `src/desktop` 运行 `wails generate module` 同步 `wailsjs/go/models.ts`，并在 `Backend` 接口、`wailsBackend()` 与 `mockBackend` 补齐对应方法。`build-react.cmd` 打包阶段带 `-skipbindings` 以避免构建期隐式覆写绑定。
5. 后端事件可经 `window.runtime.EventsOn` 接入 `core/feed.ts`，推送到达时 `refreshFeed(key)`。

## 现有组件

`panels/` 下每个目录一个组件（投影 + 视图 + `definePanel`）：盘口、自选、日K、分时、涨跌分布、大盘温度、短线情绪、异动监控、涨停池、连板天梯、榜单、板块、板块成分股、资金流向、龙虎榜、基金、市场快讯、公告、研报、每日复盘 / 盘前策略、交易记录。

「读法」分组是《可视化组件规划》（后端仓 `docs/可视化组件规划.md`）的通用视图，回答一个固定问题而不是展示某个数据源：资金方向（板块主力净流入两头，中线为零）。画法原语在 `src/views/`（计量条、双极条、分段条、刻度点），只依赖 `lib`。

每个容器都有解读槽：`panel.setNote` 写一两句话，显示在标题下方，按调用来源标「模型解读」或「我的解读」，随布局存档。每日复盘组件的「画布底稿」（`review.openBaseline`）在展台按固定模板摆好大盘温度、短线情绪、涨跌分布、连板天梯、资金方向，数据来自当前数据包，不经过模型。

各项需求的完成与验收状态记在后端仓的 `docs/MIGRATION.md` 与 `docs/requirements/`，这里不重复维护。

### 2026-11-14 原组件内的读法

- 分位通过 `MetricPosition` 跟随原指标，位于短线情绪、涨跌分布和大盘温度；大盘温度只在基准日与当前值对齐时附加分位，不重复显示摘要数字。独立 `positions` 组件已退役，读旧布局先备份原档及解读，再移除其重复格子。
- 板块面板默认「关系」，展示当前榜单、当前层级的涨幅与主力净占比。点大小是涨跌家数，颜色表示不含平盘的上涨占比；坐标缺失不绘制、不补零。「明细」保留原排行、排序、目录展开与联动。榜单前 100 行不代表全市场。
- 成分股在原表上方呈现涨跌分布、中位数、有效/已取/源总数，分页失败和未知涨幅继续显示。点击板块、个股沿原命令和共享 feed，不新增后端。
- 真实香港回包的独立浏览器验收覆盖 100 个板块、42 只银行Ⅱ及 18 只影视院线成分股，包含气泡/表格联动、部分缺失、失败保留旧值、主题/窄容器与布局备份恢复；这项验收不等同于原生 Wails IPC 验收。
