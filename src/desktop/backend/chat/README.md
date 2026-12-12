# 侧栏官方 Eino 组件接入

入口仍是 `App.ChatStream → chat.Run → adk.ChatModelAgent/Runner`。本包直接组合官方中间件，没有增加第二套 agent loop、Skill 解析器或能力展示页。冻结报告 `PrepareFrozen` 保持只读取报告传入证据。

## 配置与包

`apppath.File("ai-agent.json")` 是配置入口；通常是运行目录 `data/ai-agent.json`，设置 `GO_STOCK_ROOT_DIR` 时以该目录为准。每轮重新读取。

```json
{
  "skillsDir": "skills",
  "instructionFiles": ["AGENTS.md"],
  "enableShell": false,
  "mcpServers": {
    "receipt": {
      "type": "stdio",
      "command": "D:/workspace/projects/2026-11_guanlan/output/desktop/guanlan-data.exe",
      "args": ["mcp"]
    }
  }
}
```

省略配置文件也可读取已存在的 `data/skills` 与 `data/AGENTS.md`。`instructionFiles` 为有序路径数组，显式空数组关闭默认指令文件；相对路径相对于配置文件所在目录。Skill 使用官方约定：`skills/<包目录>/SKILL.md`，frontmatter 有 `name` 和 `description`，资料、脚本留在同一包内。目录先作为描述提供给模型，正文通过官方 `skill` 工具按需加载；返回实际 Base Directory，随后由通用文件工具读取资料。

有有效 Skill 时接入官方 `ls/read_file/glob/grep/write_file/edit_file`。`enableShell: true` 再提供 `execute`；Windows 使用 PowerShell，脚本自身的 Python 等依赖沿本机环境。`grep` 依赖 PATH 中的 `rg`。这些文件/执行能力使用本机账户权限，`skillsDir` 是包发现目录，不是沙箱边界。

HTTP MCP 可配置 `{"type":"http","url":"https://example.org/mcp","headers":{"Authorization":"Bearer ..."}}`；stdio 可配置 `env`。连接、分页工具发现和结果转换复用官方 SDK/适配器，工具名以 `mcp_<服务>__<工具>` 区分，超出模型名称格式时使用稳定哈希。文本和 structuredContent 原样进入工具结果，不套用行情 C06 解析。服务每轮连接，结束或取消后关闭；当前范围是 MCP tools，未实现 OAuth 管理、prompts/resources 管理界面。

## 运行和历史

成功轮次在 `done` 之前发 `history` 事件，`messages` 只包含本轮 assistant/tool 原生消息；调用 ID 与结果一一对应。消费者将其存入 assistant Turn 的 `messages`，下次原样回传。旧对话仍接受 content/toolResults。DeepSeek 回放所需 reasoning_content 保存在消息中，独立验证日志不输出该字段。失败、取消不发成功历史。

长期指令直接使用官方 `agentsmd` 的加载和 @import 语义，每轮加载，按官方方式注入模型输入；不把它误当已执行 Skill 的历史正文。Eino Skill 字段遵循 v0.9.21 的实际实现，不声称支持 DSH/其他宿主的私有调用策略；本接入不配置 fork AgentHub 或模型切换 ModelHub。

## 官方来源与本地适配

- `github.com/cloudwego/eino v0.9.21`：`adk/middlewares/skill`、`filesystem.New`、`agentsmd` 与 `AfterAgent`。
- `github.com/cloudwego/eino-ext/adk/backend/local v0.2.1`：复用实际 os/filepath 文件操作；固定无 PDFium 依赖的版本。上游注明 Unix 支持，本包对 Windows 已验证的功能见下方证据。
- `github.com/cloudwego/eino-ext/components/tool/mcp/officialmcp v0.1.1`，`github.com/modelcontextprotocol/go-sdk v1.8.0`：连接与工具适配。
- 仅适配实际缺口：Windows PowerShell 与进程树取消；Skill/指令文件读取避免 local 默认 2,000 行截断；给官方 Skill parser 提供其预期的行号前缀以保留正文 TAB；配置/事件与应用衔接。

`filesystem.New` 使用新版 typed middleware，不启用旧 `NewMiddleware` 中的 Unix 默认大结果落盘路径。

## 验证

2026-11-15，在 Windows 上通过本包真实目录、真实脚本、官方 HTTP/stdio 服务的确定性测试；真实已配置模型从 ChatStream 完成 Skill → 配套资料 → Python 产物 → 外部 MCP → JSON 历史恢复 → 后续问答与取消。第二组真模型反例中，第一轮答案不含附件编号，第二轮零工具调用仍从历史原始资料正确答出编号。

独立基线为 `90e555b`（树等于 `fe8ace5`），只复制本次15个后端源码/测试/依赖文件；共享目录其他任务新增的两项市场工具期望仅在隔离测试副本调整，未改共享源。Go embed 使用已有 dist 以满足编译，不构建或验证新界面。

证据：`output/ai-capabilities-20261115/backend-acceptance/` 中 `isolated-manifest.json`、`isolated-chat-tests.log`、`isolated-app-tests.log`、`live-events.json`、`history-live-events.json`。上游部分 Unix 内存路径测试在 Windows 失败，最小复现存 `upstream-windows-fixture-failure.txt`；未改上游测试，也不声称上游全套通过。正式程序未替换，改动尚未提交或推送。


## 输入框＋入口（2026-11-15 候选）

输入框＋菜单提供关注项、技能、MCP 工具和工作指令。技能目录通过同一官方 Skill backend 读取，前端只取名称和用途；选用后在当前草稿写入明确的技能请求，仍由正常模型/Skill 工具执行。原有 @ 关注项入口保留。

MCP 列表只表示已配置，打开菜单不连接服务；用户点检查才实际连接、列出工具并关闭会话。结果标为“本次检查可用”，不冒充常驻连接。目录、MCP 配置和工作指令按钮打开实际本机文件；只有显式打开时才创建缺失的默认目录/配置/AGENTS.md，不覆盖原文件。自定义指令缺失则报错。`instructionFiles: []` 保持明确禁用，可打开配置修改。

前端消费者在独立 90e555b 候选中验证：从＋选真实 receipt-check 技能并发送，真实模型调用 skill、read_file、execute 和外部 MCP，产物总数81；原生消息落库，切换新会话后重开并追问，零工具调用正确回答。MCP 菜单手动检查返回12个真实工具。相关21项前端测试、类型检查、候选构建、目录/MCP/侧栏后端测试通过。后端阶段上方“未构建界面”描述仅对应其当时阶段。

本轮消费者证据：`output/ai-capabilities-20261115/plus-live-session.json`、`plus-frontend-tests.log`、`plus-build.log`、`plus-design-check.json`。正式程序未替换。
