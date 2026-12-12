# acp-probe 夹具

一例一文件，文件名与用例对应。每个文件头部 `source` 字段写明来源与录制方式。

**当前全部为按官方 schema 手写，不是真实适配器录制**：本机未安装任何 ACP 适配器，
`R-WB-290` 只授权运行已装的 `codex` / `claude` CLI，安装适配器仍需另行授权。

依据：

- `agentclientprotocol/agent-client-protocol` 仓库 `schema/v1/schema.json`（2026-11-11 取 main）
- 同仓库 `schema/v1/meta.json`（`version: 1` 与方法名表）
- `docs/protocol/v1/transports.mdx`（stdio = 按行分隔的 JSON-RPC 2.0）
- `docs/protocol/v1/initialization.mdx`（版本协商与能力声明）
- `docs/protocol/v1/prompt-turn.mdx`、`docs/protocol/v1/cancellation.mdx`（终态与取消）

剧本格式由 `app_acp_probe_test.go` 的 `acpProbeScenario` / `acpProbeStep` 解释：
`on` 是方法名（`*` 为兜底），`emit`/`emitAfter` 是 `session/update` 通知，
`reply`/`replyError` 是响应，`silent` 表示不回响应，`askPermission` 让假 Agent 反向发
`session/request_permission`，`spawnChild` 派生写心跳的孙进程。
