# 来源与复用记录（provenance）

> 状态：阶段 1（2026-12-20）与阶段 2（2026-12-20）实现记录。Cobble 整体按 AGPL-3.0 发布/提供；
> 本文件记录与 prtseek、ARTEX、norma 相关的来源、版本、复用范围、修改说明与源码提供方式，
> 供合规审计使用。本文件是工程合规记录，不替代法律意见。

## 1. Cobble 自身的许可

- 仓库根 `LICENSE`：GNU Affero General Public License v3.0 全文（661 行，与 AGPL-3.0 标准文本一致）。
- 仓库根 `NOTICE`：Cobble 版权与第三方组件、源码提供说明。
- 网络服务义务：Cobble 作为网络服务运行时，页面/设置与本文档应提供对应源码获取方式（阶段 1 提供仓库内
  完整源码与 `docs/licensing/` 说明；发布期的源码链接/About 入口在阶段 4–5 补齐）。
- 源码提供方式：Git 仓库（含 `vendor/` 中实际参与构建的 norma 源码）+ 发布包；任何修改均随源码公开。

## 2. prtseek（只读参考 + 后续阶段的选择性 AGPL 复用）

| 项 | 记录 |
|---|---|
| 项目 | prtseek（上游仓库模块名 `github.com/Autumn-27/artex`，产品版本 `prtseek-v2.1.0`） |
| 参考位置 | `var/ref/prtseek/`（**被 .gitignore 忽略的内部参考目录，不进入仓库交付/构建/发布包**） |
| 版本/commit | v2.1.0，commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`（2026-12-12） |
| 许可 | AGPL-3.0（上游 `LICENSE`，与 Cobble 整体许可兼容） |
| 作者授权/使用依据 | 项目负责人明确确认：Cobble 整体 AGPL-3.0，可复用 prtseek 的 CTF 原创逻辑/提示词/UI；同时明确禁止复制品牌/PRTS 资产/登录《使用须知》原文/第三方截图。记录见最终计划 `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md` §1、§5。 |

### 阶段 1 实际复用情况

阶段 1 **没有把 prtseek 源码、提示词或 UI 文件复制进仓库**。Cobble 的 Agent Runtime 直接集成
`norma v0.4.3`（prtseek 也使用同一 SDK），CTF 系统提示词与聊天工作台为 Cobble 自写（只借鉴交互形态/布局参数，
见 `docs/prtseek-replication/03a-ui-ux-parity.md`）。阶段 2–4 如需复用 prtseek 的 CTF 研究协议/派发/outcome/UI
组件，必须在合并时逐文件登记以下信息：源文件路径与 commit、复制/修改方式、修改说明、保留的版权/许可头；
并继续排除 ARTEX/渗透测试域、品牌资产、登录须知和第三方截图。

### 阶段 2 实际复用情况（2026-12-20，feat/prtseek-phase2）

阶段 2 开始移植/改写 prtseek v2.1.0（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，
AGPL-3.0）的 CTF 研究协议、四角色提示词、多 Agent 派发与 outcome 校验逻辑。所有移植文件均按
Cobble core 单写者 / ToolBroker 统一 / 事件模型重构，去品牌、去 ARTEX/渗透测试域；文件头保留
来源、AGPL-3.0 与修改说明。未复制任何 prtseek 前端组件/品牌素材/截图/《使用须知》文本。

| prtseek 源文件（v2.1.0） | Cobble 目标文件 | 方式 | 主要修改 |
|---|---|---|---|
| `agent/ctf.go`（四角色 prompt + 方法卡 + 证据优先级） | `internal/blackboard/agent_v18.go`（seed 角色 prompt）、`internal/agent/prompts.go`（方法卡/证据优先级/协作协议） | adapt | 去品牌、去渗透/外部设备措辞、CTF-only；角色 prompt 存 `agent_roles`，方法卡/证据优先级/研究协议由宿主固定追加，不能被 DB prompt 覆盖 |
| `agent/ctf_research.go`（研究状态/续研/停滞/sealed reply/上下文注入） | `internal/agent/research_run.go`、`internal/agent/run_control.go`、`internal/agent/runtime.go` | adapt | 改为 Cobble `.research/run.json` + Engine 会话循环；run deadline/budget 接入共享 workflow；状态工具经 ToolBroker；continuation 注入同一 norma Session |
| `agent/research_memory.go`（研究记忆/证据/脱敏/锁/上下文摘要） | `internal/agent/research_memory.go`、`internal/agent/research_memory_lock_unix.go`、`internal/agent/research_memory_lock_windows.go` | adapt | 根目录改为 core 会话目录；去掉直接注册 norma tool 的方式（改由 BuildTools/ToolBroker 执行）；observation 增加 tool_run/evidence/artifact 关联；保留脱敏、限额、原子写、文件锁、严格 JSON、SHA256 |
| `agent/research_runtime.go`（工具观察包装、同参失败阻断、受控解锁、进度提示） | `internal/agent/research_run.go`、`internal/agent/broker.go`、`internal/agent/research_tools.go` | adapt | 观察挂到 ToolBroker 真实执行结果；去掉 personal/ARTEX/task 逻辑；decision 解锁基于持久化记录；不额外调模型 |
| `agent/research_progress.go`（实验工具、阶段复核提示） | `internal/agent/research_run.go`、`internal/agent/research_tools.go` | adapt | `research_experiment` 经 ToolBroker 执行并创建 `.research/experiments/exp-*`；移除自动写 hypothesis 记录，仅保留提示 |
| `agent/run_budget.go`（共享 RunBudget） | `internal/agent/run_control.go`、`internal/agent/delegation.go`、`internal/agent/runtime.go` | adapt | 预算挂在根 workflow，覆盖根与全部后代及 compaction/续研请求；计数镜像到 `agent_workflow_runs`；`COBBLE_AGENT_CALL_BUDGET` 替代原环境变量 |
| `server/ctf_execution.go`（delegate/wait/cancel/子会话/容量/深度/共享预算） | `internal/agent/delegation.go`、`internal/agent/tools.go`、`internal/agent/server.go` | adapt | 子会话为真实 `agent_sessions`（parent/root/depth/role）；使用 session id 字符串；子会话独立 workspace/research/approvals；新增父 rail children API 与 cancel-child 接口；根结束/取消 drain 全部后代；重启标记 interrupted |
| `server/ctf_outcome.go`（report_outcome 四态四级/证据树/实验/产物校验） | `internal/agent/research_tools.go`、`internal/blackboard/agent_v18.go` | adapt | 证据会话由 integer conversation id 改为 session id；子树校验基于 `agent_sessions.parent_session_id`；证据字节/SHA 校验；artifacts 限定当前会话 workspace 真实普通文件；写入 `agent_outcomes` v18 扩展列并保留旧字段兼容 |
| `web/src/components/{transcript,conversation-overview}.tsx`、`web/src/app/(main)/chat/page.tsx` | 未复制；`frontend/src/views/workbench/AgentChatView.tsx` 为 Cobble 自写 | behavior reference | 仅参考研究/子 Agent/outcome 交互信息需求；布局、样式、文案、组件为 Cobble 自有，不复制 prtseek Next/组件源码或素材 |

阶段 2 明确未移植：`noa`、`research_guide`、ARTEX/渗透测试/资产/发现/情报域、旧任务归档/个人后台、
品牌/PRTS 资产/登录须知/第三方截图。

### 阶段 3 实际复用情况（2026-12-20，feat/prtseek-phase3）

阶段 3 以 prtseek v2.1.0（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，AGPL-3.0）的流量/拦截/自定义工具/
技能/MCP 模块作为**改写参考与适配基础**，全部按 Cobble core 单写者 / ToolBroker 统一 / 事件与证据模型重写，
去品牌、去 ARTEX/渗透测试域；未复制 prtseek 前端组件、品牌素材、截图或《使用须知》文本。改动文件头保留来源/
AGPL/修改说明（见各 `phase3_*.go` 注释）。

| prtseek 源文件（v2.1.0） | Cobble 目标文件 | 方式 | 主要修改 |
|---|---|---|---|
| `traffic/traffic.go`、`traffic/archive.go`（代理/CA/请求响应录制/归档） | `internal/agent/phase3_traffic.go`、`internal/agent/phase3_traffic_tools.go`、`internal/blackboard/agent_v19_traffic.go` | adapt（重写） | 改为 core 独占的 egress/录制代理 + 独立 CA 生成；会话级代理鉴权与 root/session/global scope 隔离；SQLite 索引 + 内容寻址 blob（LIKE 检索）、配额/保留清理、头/查询/正文脱敏；去掉资产/task/ARTEX/旧归档语义；`traffic_*` 经 ToolBroker |
| `intercept/scripts.go`、`intercept/static_sed.go`、`intercept/review_context.go`、`intercept/guard.go`（脚本静态解析/审批上下文/guard） | `internal/agent/phase3_policy.go`、`internal/agent/phase3_network.go` | adapt/behavior reference（重写） | 仅保留有界静态脚本快照（命令/heredoc/引用文件/参数摘要、不执行、`incomplete` 标记、脱敏）；不要 Python 内层 shell/Repeater/ARTEX 审查逻辑；统一风险/规则/审批/网络策略 |
| `guard/guard.go` | `internal/agent/phase3_network.go`、`internal/agent/phase3_policy.go` | behavior reference | 重写为 EgressPolicy（loopback/私网/链路本地/元数据/共享地址空间阻断 + 显式白名单 + DNS 解析后校验 + 重定向逐跳校验） |
| `server/customtool.go`（自定义工具定义/执行/测试） | `internal/agent/phase3_custom.go`、`internal/agent/phase3_tools_catalog.go`、`internal/agent/phase3_server.go` | adapt（重写） | core 表/API + ToolBroker 统一执行；JSON Schema 校验、command `{param}` 转义、script stdin/env、http 统一受治理客户端与 secret 引用；去除 handler 内 Bash/Python 绕过面；shell 仅声明；测试经同一路径但标记 TestRun 不写 t 证据 |
| `server/skill*.go`、`skills/api-recon/`、`skills/playwright-cli/`（技能加载/库/脚本/上传） | `internal/agent/phase3_skills.go`、`skills/api-recon/`、`skills/playwright-cli/` | adapt（重写） | `Skill` 元工具按需加载 + 会话物化 + MCP 门控/usage；core 文件 CRUD/重命名/zip 上传（zip-slip/符号链接/大小/根 SKILL.md）；去除原品牌/pentest 文案，技能正文按 Cobble 工具面重写；未复制 prtseek 提示词原文/素材 |
| `server/mcpdiscover.go`、`mcphttp/*`、`server/assembly.go`（MCP 配置/发现/http 传输） | `internal/agent/phase3_mcp.go`、`internal/agent/phase3_mcp_manager.go`、`internal/agent/phase3_mcp_test.go`、`internal/mcp/client.go`（已有文件，阶段 3 修改） | adapt | core MCP 配置/工具缓存/健康/角色绑定/技能门控/deferred；新增 Streamable HTTP 与 legacy HTTP+SSE 客户端（stdio 复用并扩展 env/dir/进程组/annotations）；secret 引用与解析；工具调用经 ToolBroker；去除 prtseek 资产/工具审核/旧数据库耦合 |
| `server/assembly.go` 中 MCP/工具装配（行为参考） | `internal/agent/tools.go`、`internal/agent/phase3_tools_catalog.go` | behavior reference | 工具按角色/技能门控注册；所有调用经 ToolBroker；无 BFF 工具权威 |

阶段 3 明确未移植：prtseek 的品牌/PRTS/须知/第三方截图、渗透测试/ARTEX 域（findings/cases/retests/资产/公司/情报/Repeater/
ScopeSentry）、Python 内层 shell 执行、旧任务归档/个人后台/调度/通知；`research_guide`/`noa` 仍不引入。
新增 `scripts/agent_browser.mjs` 为 Cobble 原创（仅使用仓库已有 `playwright-core` 依赖）；`worker/handlers/run_tool.py`、
`internal/worker/runner.go` 的阶段 3 修改（`python_script` 超时统一、`curl` 返回 body/禁用重定向、写根限制、env/dir 支持）
为 Cobble 自有代码修改，不来自 prtseek。

### 阶段 4 实际复用情况（2026-12-20，feat/prtseek-phase4）

阶段 4 以 prtseek v2.1.0（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，AGPL-3.0）的页面信息架构、交互状态与
设计令牌作为**规格参考**；阶段 4 新增 UI/样式/服务端代码均由 Cobble 自写，未复制 prtseek 图形、品牌、截图、《使用须知》
原文或现有组件源码。参考文件未进入仓库（仅 `var/ref/prtseek/` 忽略目录）。

| prtseek 参考（v2.1.0） | Cobble 文件 | 方式 | 主要修改 |
|---|---|---|---|
| `web/src/styles/prtsseek.css`、`chat-workspace.module.css`、`scripts/check-ui.cjs`（令牌/布局/强断言） | `frontend/src/styles/theme.css`、`frontend/src/styles/agent-chat.css`、`frontend/src/styles/globals.css` | behavior/spec reference（自写） | 自写 graphite/signal-yellow/cyan 浅深令牌、1–2px 圆角、无阴影、64/264/250/896 布局、移动端断点与减少动效；按 Cobble 品牌重排，未复制原始样式文本/PRTS 标记 |
| `web/src/components/agent-editor.tsx`、`app/(main)/system/agents/page.tsx`（4 角色卡/Sheet/提示词版本/预览） | `frontend/src/views/workbench/RolesView.tsx`、`frontend/src/lib/diff.ts`、`internal/blackboard/agent_v20.go`、`internal/agent/phase4_roles.go`、`internal/agent/phase4_server.go` | adapt/behavior reference（自写） | 适配 Cobble core 四角色与现有 `/api/v1/agent/roles` 契约；新增 core 追加式角色版本表、恢复/预览/可见性 API 与哈希链审计；未搬运 prtseek 变量/收尾/触发表与品牌文案 |
| `app/(main)/function/workspace/page.tsx`（文件浏览/编辑/上传/删除） | `frontend/src/views/workbench/WorkspaceView.tsx`、`internal/agent/phase4_workspace.go` | behavior reference（自写） | 改为 core 受治理文件 API（会话 workspace 读写、uploads/artifacts 只读、全局 workspace），严格根限制/符号链接拒绝/大小限制/审计；不照搬 prtseek“工作区=数据根”缺陷 |
| `app/(main)/contest-import/page.tsx`、`lib/contest-library.ts`（题库/取题/草稿联动） | `frontend/src/views/workbench/ContestImportView.tsx`、`frontend/src/lib/chat-draft-bridge.ts`、`internal/agent/phase4_library.go` | behavior reference（自写） | 改为 core 权威题库（导入/列表/搜索/删除/材料预览/attach 到会话 uploads）；不支持书签/CTFd 抓取（阶段 5 边界），未复制 prtseek 题库组件/第三方素材 |
| `app/(auth)/login/page.tsx`、`setup/page.tsx`（双栏身份卡/初始化/条款） | `frontend/src/views/auth/AuthView.tsx`、`frontend/src/lib/auth.ts`、`frontend/src/components/workbench/LegalDialog.tsx`、`control-plane/src/cobble/auth/*`、`control-plane/src/cobble/api/routers/auth.py` | behavior reference（自写） | Cobble 自有品牌/条款；BFF stdlib scrypt + 服务端可撤销不透明会话 Cookie + CSRF/Origin + 限速 + 可选 Basic Auth（不照搬 JWT/不可撤销/CORS 通配缺陷）；条款文本为 Cobble 自写 |
| `web/src/navigation/sidebar/sidebar-items.ts`（侧栏分组/路由） | `frontend/src/app/WorkbenchShell.tsx`、`frontend/src/App.tsx`、`frontend/src/lib/workbench-types.ts` | behavior reference（自写） | 最终 IA 统一为工作/能力/系统分组；保留 Cobble 既有页面并合并 tools/settings 入口；无重复/死链 |
| prtseek 管理面（LLM/Tools/Skills）布局参考 | `frontend/src/views/workbench/SettingsView.tsx`、`ToolsHubView.tsx`、`RolesView.tsx`、`AgentAdminViews.tsx`（阶段 3） | behavior reference（自写） | 统一设置分组与旧任务兼容分区；Models 页如实区分 BFF ModelProfile 与 core Agent 模型（桥接留阶段 5）；未复制品牌/文案 |
| 旧 BFF MCP 配置（上下文参考，无源文件复制） | `control-plane/src/cobble/legacy_mcp_migrate.py`、`control-plane/tests/test_legacy_mcp_migrate.py` | Cobble 原创 | 读取 control-plane 旧 MCP 配置 -> core `agent_mcp_servers` 的幂等迁移（secret 引用映射、干跑/应用/回滚报告）；不迁移明文 |

阶段 4 未复制 prtseek 任何品牌素材、登录/排名截图、`prtseek.ico`、PRTS 标记、原始《使用须知》或 pentest/ARTEX 域。
Cobble 自有文件：`docs/legal/TERMS_OF_USE.md`、`frontend/src/styles/theme.css` 中全部视觉规则、
`scripts/check_ui`/Playwright 视觉断言（`frontend/playwright-agent-phase4.mjs`）与 Go/Python 测试均为原创。

### 阶段 5 实际复用情况（2026-12-20，feat/prtseek-phase5）

阶段 5 以 prtseek v2.1.0（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，AGPL-3.0）的 Provider/Flash/
限流/提示词变量/旁路问答/归档实现为参考，改写为 Cobble core 的 Go 实现与自有 UI；未复制品牌素材、截图、
《使用须知》原文或 prtseek 前端组件源码。改动文件头保留来源/AGPL 与修改说明。

| prtseek 源文件（v2.1.0） | Cobble 目标文件 | 方式 | 主要修改 |
|---|---|---|---|
| `llmpool/{pool,health}.go`、`agent/request_limiter.go`、`agent/provider.go`（失败分类/限额/熔断/转移） | `internal/agent/phase5_provider.go`、`provider.go`、`phase5_provider_test.go` | adapt（改写） | 改为 Cobble core 单一模型 profile 权威 + secret 引用；持久化 health/usage/effort probe/原始记录；共享 rolling 限速器；safe-window 流式重试/不重放；无 profile 显式错误；事件/审计脱敏 |
| `agent/flash_provider*.go`、`agent/flash_responses*.go`（DeepSeek Flash SSE 工具串行化/完整性/推理回放） | `internal/agent/phase5_flash.go`、`phase5_flash_test.go` | adapt（改写） | 适配 Cobble `llm.Config/Provider` 与 provider pool；保留协议完整性/历史修复/思考回放/Responses 签名回放；测试用本地协议替身，无真实凭据 |
| `agent/prompt.go`（Now/NowTurn 模板变量与固定前缀语义） | `internal/agent/phase5_prompts.go`、`prompts.go`、`phase5_prompts` 测试 | adapt（最小实现） | 仅 4 个变量（Now/NowTurn/AgentKey/Workspace）；模板校验+安全 fallback；host 固定方法卡/研究协议仍不可覆盖；固定/动态 system 分段 |
| `server/side_questions.go`、`agent/side_questions.go`、`web .../side-question-workspace.tsx`（审批旁路问答） | `internal/agent/phase5_btw.go`、`phase5_btw_llm.go`、`frontend/src/views/workbench/AgentChatView.tsx` 面板 | behavior reference + core 自写 | 无工具独立调用/独立用量/超时/并发/取消/审批快照+有界历史；不写主 transcript/研究记忆/预算；前端为 Cobble 自有可拖拽面板/移动 drawer，未复制 prtseek 组件 |
| `server/conversation_archive.go`（自动归档概念） | `internal/agent/phase5_archive.go`、`AgentChatView` 归档入口/文件弹窗 | behavior reference + core 自写 | 安全 allowlist zip/排除凭据与隐藏目录/大小数量限制/core 存储/下载/清理；完整恢复未做；未复制 prtseek 归档组件 |
| `traffic/`、`server/ctf_execution.go`、`server/conversation_archive.go` 等（阶段 3/5 参考） | `phase3_traffic.go`、`phase5_proxy_test.go` 等 | Cobble 自写/改写 | 流式 Tee、HTTPS 流式 writer、FTS5 与隔离为本轮 Cobble 自写；不复制品牌/缺陷 |

阶段 5 Cobble 原创：`legacy_model_migrate.py`、CTFd 导入/JSON 导出、MCP 连接池、Traffic FTS5、CI/门禁、
合成 CTF benchmark/fixtures、CoreModelsView、认证 revoke-*、旧 BFF 410 清理/测试、发布/部署文档；
均未复制第三方素材/品牌/法律文本。无真实 prtseek 截图进入仓库；参考截图仍未生成（环境限制）。

### 明确不复用（drop）

- 渗透测试 / ARTEX 遗产：tasks 探索图、findings/cases/retests、资产/公司/情报、Repeater、ScopeSentry、
  旧任务归档、个人后台、调度/通知等（Non-Goals）。
- 品牌与法律文本：PRTS / Rhodes Island / Arknights 图形、`prtseek.ico`、`prtsseek-mark.svg`、
  `prtseek-login.png`、活动/排名截图（`hhb-2026-ranking.jpg` 等）、登录《使用须知》原文。
- prtseek 已知安全缺陷：工作区可读删 DB/密钥明文/JWT 不可撤销/CORS 通配等。
- 直接 fork prtseek 或把 DSH 作为 Agent 内核。

## 3. norma（实际 vendor 复用）

| 项 | 记录 |
|---|---|
| 模块 | `github.com/Autumn-27/norma` |
| 版本 | `v0.4.3` |
| 参考位置 | `var/ref/norma/`（内部只读参考，已忽略，不入库） |
| 上游 commit | `320ae32989da97dd91469bb89164cbfe87d83d5d`（2026-09-29，v0.4.3 工作树） |
| 许可 | 上游仓库未附 `LICENSE` 文件；项目负责人已明确确认 norma v0.4.3 可在 AGPL-3.0 下使用，授权/确认依据见 `docs/licensing/norma.md`。 |

### vendor 内容与修改说明

- 位置：`vendor/github.com/Autumn-27/norma/`，随源码提交，离线构建（`GOFLAGS=-mod=vendor`、`GOPROXY=off`）。
- 复制方式：从 `var/ref/norma` 复制以下包（**删除上游 `*_test.go`，不复制 `cmd/`、`examples/`、`noa/`、
  `noaadapter/`、`go.mod`、`go.sum`**）：`agentcore`、`compaction`、`coordinator`、`harness`、`hook`、
  `llm`、`mcp`、`memory`、`permission`、`plan`、`skill`、`subagent`、`tool`、`transcript`。
- 修改：**阶段 1 未修改 norma 任何 Go 源码**（无补丁）。Cobble 的适配全部在 `internal/agent/`：
  - 自研 `brokerTool` 实现 norma `tool.CoreTool`，所有 `Call` 进入 Cobble `ToolBroker`（不直接使用
    norma 默认 Bash/Read/WebFetch 执行路径）；
  - `PermissionMode=bypassPermissions` 仅用于把审批/拒绝权交给 Cobble ToolBroker（ToolBroker 仍是唯一治理点）；
  - 自研 SSRF 防护的 `WebFetch` 与受治理 `Shell`，未启用 norma 自带网络/PTY 工具；
  - 使用 norma `agentcore.Session` + `harness.Query` 的流式多步循环、`compaction.Config` 自动压缩、
    `transcript.Store` JSONL 持久化/恢复、`hook.Registry` 生命周期钩子、`llm.NewProvider` 双格式 provider。
- 依赖（随 vendor 提供）：`github.com/creack/pty`（MIT）、`github.com/hinshun/vt10x`（MIT）、
  `golang.org/x/net`（BSD-3-Clause）、`gopkg.in/yaml.v3`（MIT/Apache-2.0）。
- 补丁策略：如果后续阶段需要修改 norma，必须在本文件与 `docs/licensing/norma.md` 记录补丁（文件/行/原因），
  补丁随源码公开；能通过适配层解决的不改 vendor。

## 4. ARTEX

prtseek 上游模块仍使用 `github.com/Autumn-27/artex` 名称；Cobble **没有**复用 ARTEX 的渗透任务/探索图/
发现/案例/资产/情报代码、数据模型或 UI。本仓库不包含 ARTEX 源码。

## 5. 内部参考隔离

- `var/ref/norma/`、`var/ref/prtseek/`、`var/analysis/` 等参考目录都在 `var/` 下，被 `.gitignore` 忽略，
  不进入 git 仓库、前端构建产物或发布包。
- 第三方截图（如 prtseek 登录页/排名截图）只允许留在被忽略的内部参考目录；仓库 `docs/`、`frontend/`、
  `frontend/public/` 不得新增此类图片。品牌审计脚本见 `scripts/check_licenses.sh`。

## 6. 第三方依赖

完整清单与许可见 `docs/THIRD_PARTY_NOTICES.md`；检查脚本 `scripts/check_licenses.sh` 验证清单覆盖
`vendor/modules.txt` 中的 Go 模块与 `frontend/package.json` 中的 npm 依赖，并执行品牌/素材隔离检查。
