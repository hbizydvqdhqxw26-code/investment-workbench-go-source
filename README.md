# 观澜原版源码导读

这里收录观澜桌面工作台、独立行情 CLI / MCP 和历史研究工具的同一版源码。想在浏览器里运行轻量版，请访问 [观澜 Web](https://github.com/hbizydvqdhqxw26-code/guanlan-web)。[原版与独立版能力对照](https://github.com/hbizydvqdhqxw26-code/guanlan-web/blob/main/docs/原观澜剩余核心能力.md) 逐项说明两版的覆盖范围。

## 从一个问题开始读

| 想了解什么 | 先看界面 | 再看实现 |
| --- | --- | --- |
| 看盘页面如何装配 | [应用入口](src/desktop/frontend-react/src/App.tsx) 和 [组件注册表](src/desktop/frontend-react/src/panels/index.ts) | [前端调用入口](src/desktop/frontend-react/src/core/backend.ts) 和 [桌面 Go 绑定](src/desktop/app.go) |
| 市场广度和情绪如何展示 | [广度面板](src/desktop/frontend-react/src/panels/breadth) 和 [情绪面板](src/desktop/frontend-react/src/panels/sentiment) | [情绪派生值](src/desktop/frontend-react/src/panels/sentiment/derived.ts) 和 [涨跌分布数据集](src/marketdata/datasets/breadth) |
| 板块、成分股和个股如何联读 | [板块](src/desktop/frontend-react/src/panels/board)、[成分股](src/desktop/frontend-react/src/panels/constituents)、[分时](src/desktop/frontend-react/src/panels/minute) 和 [日 K](src/desktop/frontend-react/src/panels/dayk) | [桌面数据实现](src/desktop/backend/data) 和 [独立行情模块](src/marketdata/market) |
| 选股条件怎样落到计算 | [选股页](src/desktop/frontend-react/src/pages/ScreenerPage.tsx) | [查询入口](src/marketdata/capability/screener.go)、[条件求值](src/marketdata/screener/engine_eval.go) 和 [指标目录](src/marketdata/screener/catalog.go) |
| 如何复盘和跨日研究 | [复盘页](src/desktop/frontend-react/src/pages/FupanPage.tsx) | [复盘查询](src/marketdata/capability/review.go)、[数据契约](src/marketdata/contracts/review) 和 [Python 历史重放](src/research/replay) |

桌面端和 CLI 各有入口。表中把同一主题的实现放在一起，具体调用关系以源码为准。查看某个命令时，可以从 [CLI 使用说明](src/marketdata/cmd/guanlan-data/README.md) 找到名称，在 [命令目录](src/marketdata/cmd/guanlan-data) 中搜索，再查 [能力实现](src/marketdata/capability) 和 [数据集](src/marketdata/datasets)。

## 先运行 CLI 帮助

在仓库根目录执行下列命令。Go 版本要求见 [go.mod](src/marketdata/go.mod)，首次构建需要获取依赖。查看帮助无需行情密钥。

```sh
cd src/marketdata
go run ./cmd/guanlan-data --help
```

桌面端的 [Go 模块](src/desktop/go.mod) 通过本地 `replace` 引用相邻的 `src/marketdata`。请保留两个目录的相对位置。源码中的 Go 模块名沿用原项目路径。桌面开发还需要 Node.js、Wails 和平台相关依赖，详见 [前端说明](src/desktop/frontend-react/README.md)。

## 快照范围

- 来源为原仓默认分支提交 `03b4fffaf398`。本仓从一个独立提交开始，后续不会自动同步。
- 包含源码、依赖清单、界面资源、随源码维护的测试样本和示例。保留原作者署名及桌面目录的 [GPL v3 许可证文本](src/desktop/LICENSE)。
- 未带入原仓历史、分支、标签、自动化工作流、内部交接资料、编译好的行情程序、股票列表缓存、本地配置及运行数据库。原工作区的构建产物、资料路径和内部文档在这里可能不可用。
- 公开副本移除了旧联网测试中的代理凭据、请求头和固定标识，改为从本机环境读取。另调整了一个测试样例值、部分机器路径和文档链接。示例路径需要按本机环境设置。联网取数所需的个人凭据请在本地配置，勿提交到仓库。

## 这份快照验证到了哪里

Windows 上使用 Go 1.27.3 验证了上述 CLI 帮助命令。在 `src/marketdata` 下，`go vet ./...` 通过。两次运行 `go test -short -count=1 ./...` 均有 34 个包通过，1 个包失败，另有 6 个包没有测试。

失败项是 [TestMCPAndCLIUseTheSamePackets](src/marketdata/cmd/guanlan-data/main_test.go) 的 `market_state` 比对。两端均返回行情不可用，`errors.overview` 中的行情时间分别相差 1 秒和 3 秒，导致文本不相等。保留原始断言，便于复现。桌面端仅对 `backend/data` 做了测试编译，未在这份快照上构建或启动完整桌面程序。
