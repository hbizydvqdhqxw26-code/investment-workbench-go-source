# 观澜桌面与独立取数源码

本目录是已经裁剪的 Go/Wails 源码，React 位于 `frontend-react`。现行运行、构建、数据位置与迁移状态以[项目入口](../../README.md)为准。

- `run-react.vbs`：启动 `../../output/desktop/guanlan.exe`，使用已迁移的应用状态。
- `build-react.cmd`：构建当前源码至 `../../output/candidate`。
- `dev-react.cmd`：使用独立开发状态启动 Wails。
- [独立行情数据模块](../marketdata/cmd/guanlan-data/README.md) 提供 CLI 与 stdio MCP。桌面通过本地 Go 模块依赖消费同一份取数实现。
- `backend/chat`：现有模型对话实现；配置来自应用数据库，本轮保持原连接配置。
- `contracts`、`src/marketdata/contract`：现有客观数据口径与共用样例。

- `PORTABLE.md`：绿色便携版的使用说明。

沿用 go-stock 项目代码与 [GPL-3.0 许可证](LICENSE)。上游项目为 <https://github.com/ArvinLovegood/go-stock>；上游的 README、使用手册、发布流水线和 Linux/macOS 构建脚本已从本仓库移除，需要时到上游查阅，它们不代表当前裁剪版的功能。本程序只按 Windows 构建与验收。
