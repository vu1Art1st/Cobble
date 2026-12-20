# 阶段 1 完成报告（P0 + P1 / M0 + M1）

> 日期：2026-12-20（Asia/Shanghai）  
> 分支：`feat/prtseek-phase1`  
> 范围：Cobble × prtseek 复刻的**阶段 1**（合规与架构 + 原生 Agent Runtime MVP + 对话工作台垂直切片）。未提前实现阶段 2–5。  
> 相关决策：[ADR-0034](../../decisions/0034-native-agent-runtime-and-toolbroker.md)；合规文档：`LICENSE`、`NOTICE`、`docs/licensing/`、`docs/legal/`、`docs/THIRD_PARTY_NOTICES.md`。

---

## 1. 阶段结论（TL;DR）

- **垂直切片已跑通**：在工作台默认对话页可新建会话、选择模型（默认或测试 fake）、上传附件、发送消息；Agent 通过 **norma v0.4.3 原生多步循环**调用 **至少 2 个真实受治理工具**（Write + Shell；可触发 WebFetch/Edit 等），工具调用经过 **Cobble ToolBroker**（策略、审批、会话租约、幂等、路径/SSRF 约束、ToolRun/Artifact/Evidence 落库、哈希链审计），工具结果回注后继续推理给出最终回复；运行轨迹（thinking/文本/工具卡/审批卡/结果/错误）可见；Shell 审批可允许/拒绝；停止、刷新恢复、重启中断恢复、失败/超时/取消均有状态。
- **架构合规**：core 是 Agent 会话/回合/运行/事件/工具/证据/审批/审计的唯一写入者；BFF 只做同源代理；新对话不依赖 DSH；Contest Auto 与既有页面保持；
- **AGPL/品牌/来源合规包完成**：`LICENSE`（AGPL-3.0）、`NOTICE`、`docs/licensing/provenance.md`、`docs/licensing/norma.md`、`docs/legal/BRAND_AND_ASSETS.md`、`docs/legal/TERMS_OF_USE_DRAFT.md`、`docs/THIRD_PARTY_NOTICES.md`、`scripts/check_licenses.sh`；无第三方截图/品牌资产入库。
- **已知偏差/未完成**：见 §7。没有用 mock 冒充交付；自动化使用显式、可追溯的确定性 fake provider（`COBBLE_AGENT_ENABLE_FAKE=1`），真实模型走 `COBBLE_MODEL_*` 配置。

---

## 2. 实现清单（已实现 / 部分 / 未实现）

### 2.1 合规与架构（P0 / M0）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| AGPL-3.0 `LICENSE` | 已实现 | 仓库根 `LICENSE`（661 行 AGPL-3.0 全文） |
| `NOTICE` | 已实现 | 版权、许可证、源码提供、第三方组件、品牌/条款指向 |
| prtseek/ARTEX/norma 来源与复用记录 | 已实现 | `docs/licensing/provenance.md`（含 prtseek v2.1.0 commit 5871f19…、norma v0.4.3 commit 320ae32…、vendor 范围、修改说明、源码提供方式） |
| norma 授权依据/版本/补丁 | 已实现 | `docs/licensing/norma.md`（用户确认作 AGPL 使用；当前无源码补丁） |
| 第三方依赖许可清单/扫描 | 已实现 | `docs/THIRD_PARTY_NOTICES.md`；`scripts/check_licenses.sh` 校验 Go vendor 模块、npm 依赖、AGPL/来源标记与品牌隔离 |
| 品牌与素材规则 | 已实现 | `docs/legal/BRAND_AND_ASSETS.md`；前端/代码扫描无 PRTS/Arknights/prtseek 品牌字样；`docs/`、`frontend/public/` 无第三方截图/图标 |
| Cobble 自有条款草案 | 已实现 | `docs/legal/TERMS_OF_USE_DRAFT.md`（自写，法务审阅用；未复制 prtseek 文本） |
| ADR-0034 | 已实现 | `docs/decisions/0034-native-agent-runtime-and-toolbroker.md`；已同步 `docs/decisions/README.md`、`docs/README.md`、`AGENTS.md`、`docs/ARCHITECTURE_REALIGNMENT.md` 阶段 1 附录 |
| 复用审计（adopt/adapt/drop） | 已实现 | 见本文 §3 |

### 2.2 后端（P1 / M1）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| norma v0.4.3 集成 + vendor + 离线构建 | 已实现 | `go.mod` 固定 `github.com/Autumn-27/norma v0.4.3`；`vendor/github.com/Autumn-27/norma`（去测试文件，无源码修改）；依赖 pty/vt10x/x/net/yaml.v3 一并 vendor；`GOFLAGS=-mod=vendor`、`GOPROXY=off` 下 `go test ./...` 通过 |
| Agent Runtime（loop/流式工具/结果回注/多步/取消/墙钟/max turns/结算/compaction/transcript/resume/hooks） | 已实现 | `internal/agent/runtime.go`：`agentcore.Session` + `harness.Query`；流式事件映射并持久化；`MaxTurns/MaxDuration/Settlement`、`compaction.Config`、`transcript.Store` 恢复、`hook.Registry`；停止/取消/重启中断恢复；`TestRuntimeFakeMultiStepApprovalAndHistory`、`TestRuntimeStopAndRecovery`、`TestRuntimeMaxTurnsSettlement` |
| CoreTool → ToolBroker 统一 | 已实现 | `internal/agent/tools.go`（CoreTool 包装）/ `broker.go`（`ToolBroker.Execute`）：策略、审批、租约、幂等、超时、路径/符号链接、SSRF、ToolRun/Artifact/Evidence、哈希链审计；norma 内置 Bash/Read/WebFetch 路径未启用 |
| 阶段 1 工具：Read/Write/Edit/MultiEdit/LS/Glob/Grep | 已实现 | `internal/agent/executors.go`：会话目录限制、写仅 workspace/、符号链接防护、行号/二进制/大小/输出上限；测试覆盖正常与越界 |
| 受治理 Shell | 已实现 | 会话 workspace、bash、默认 30s 超时（可配上限 5m）、ulimit CPU/内存、进程组清理、净化环境（不透传 API key 等）、代理/CA 注入、危险命令硬拒绝、默认人工审批、输出截断与证据化；测试覆盖审批/拒绝/超时/环境隔离/危险命令 |
| 观测 WebFetch | 已实现 | `internal/agent/webfetch.go`：http/https、SSRF/loopback/私网/链路本地/元数据/共享地址空间拦截、逐跳重定向校验（最多 5 跳）、状态/最终 URL/重定向链/字节/SHA256/截断、原始 body 存 artifact、HTML 去 script/style 提取 title/text/links/forms；测试覆盖拦截、本地测试（显式开关）、重定向与元数据拦截 |
| 模型 ModelProfile 解析/注入 | 部分 | 已实现环境默认 profile（`COBBLE_MODEL_*`，支持 openai/openai-responses/anthropic 格式）+ core `agent_model_profiles` 表 + 可选 secret store 引用 + 测试 fake profile；流式与 usage 已落 turn/run；**尚未桥接 BFF 既有 ModelProfile CRUD 到 core**（Models 页有显式提示；阶段 2 统一） |
| core schema v17+ 迁移 | 已实现 | `internal/blackboard/agent.go`：v17 增量新增 `agent_sessions/turns/runs/messages/events/tool_runs/evidence/approvals/leases/outcomes/audit/model_profiles` + 索引；复用了 `artifacts`（`agt-*`/`http-*`）；旧表/旧数据不变；既有迁移测试（v1→当前版本）通过 |
| 会话工作区 | 已实现 | `var/data/sessions/<id>/{workspace,uploads,artifacts,evidence,transcript,tmp,home}`；可通过 `COBBLE_AGENT_SESSIONS_DIR` 覆盖 |
| core 本地 API + SSE | 已实现 | `internal/agent/server.go`：`cobble serve -addr 127.0.0.1:8766`（`/api/v1/agent/**`）：health/models/sessions CRUD/messages/stop/runs stop/turns/messages/events/tool-runs/tool-run 详情/approvals+decision/uploads/files/content/download/overview/evidence/outcomes/audit/audit verify/SSE stream；错误统一 `{error:{code,message}}` |
| BFF 同源代理 | 已实现 | `control-plane/src/cobble/api/routers/agent_runtime.py` 转发 REST/SSE 到 `COBBLE_AGENT_CORE_URL`（默认 `http://127.0.0.1:8766`），不写事实；核心不可达返回 `agent.core_unavailable`；pytest 用本地 upstream 验证 JSON/SSE/错误与不可达 |
| 会话/附件/文件 | 已实现 | 创建/搜索/重命名、发送（幂等键、interrupt 打断并发送）、停止、历史恢复、多文件上传（`uploads/`，返回绝对路径/ID/大小/SHA256，单文件 64MiB、总量限制）、文件列表/预览(128KiB)/下载、turn 用量（token/cache/model/状态）持久化 |
| 旧 BFF/DSH 对话路径 | 已实现（UI 下线） | 前端 `conversations` 改为 `AgentChatView`，不再调用旧 tasks/turns/DSH；旧 API 保留兼容/诊断，不写新 `agent_*` 表；新路径不依赖 DSH |
| outcomes 最小集 | 部分 | 表 + `GET /sessions/{id}/outcomes` 已存在；阶段 1 尚无 Agent 工具写入 outcome（阶段 2 的 `report_outcome` 使用）；不伪造数据 |
| worker 22 工具/MCP/WebSearch/PTY/浏览器/流量/技能/自定义工具 | 未实现（按范围后置） | 属阶段 3；ToolBroker/工具注册已留扩展点 |
| Contest Auto 回归 | 已实现 | `cobble run`、worker/platform/grounding/flag ledger/selfheal 未改；`go test ./...`、`scripts/m0_test.sh` 通过 |

### 2.3 前端（P1 / M1）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 对话主入口升级 | 已实现 | 默认 `#conversations` 渲染 `AgentChatView`；无旧/新双入口；Overview/Tasks/Challenges/Graph/Reports/Evidence/Tools/Models/MCP/Agents/Settings 仍通过导航访问 |
| 四栏结构骨架 | 部分/已实现 | 264px 应用侧栏 + 250px 会话列 + 主区 + **条件子 Agent 右栏**（仅出现 `delegation.*` 事件时渲染，阶段 1 无派发数据故不显示，非假按钮） |
| 会话列表 | 已实现 | 搜索（标题/ID/模型）、新建、重命名、运行中标记、token；置顶/删除按计划后置且未放假按钮 |
| Composer | 已实现 | 多行自适应、Enter 发送 / Shift+Enter 换行 / IME 防误发、附件多选+拖拽+芯片+移除、发送/停止/运行中打断提示、失败保留输入与附件、上传回执复用避免重试重复上传 |
| 模型选择 | 已实现（默认+可用 profile） | 底部模型选择；运行中/发送中禁用；草稿选择在创建会话时生效；会话内切换 PATCH 到 core |
| 转录 | 已实现 | 用户消息（含附件芯片/时间）、assistant 文本（Markdown）、thinking 折叠、工具卡配对（tool_use_id/tool_run_id）+ 状态/预览、展开懒加载完整输入/输出/evidence/退出码/耗时/SHA/artifact、审批卡（允许/拒绝/待决/已决/过期/历史）、错误/取消/超时/中断提示；按 seq 增量轮询；刷新/重连从事件恢复 |
| 概览条 | 已实现 | 状态/模型/回合/工具调用/Token/缓存读取/耗时/待审批/结束原因/刷新/会话文件/运行中停止 |
| 会话文件弹窗 | 已实现 | 列表（upload/workspace/artifact/evidence）、预览（加载/空/截断/二进制说明）、下载、刷新、关闭 |
| 审批交互 | 已实现 | 审批卡允许/拒绝/备注、处理中禁用、重复决策返回冲突、错误提示与技术详情、决定后实时更新 |
| 视觉与品牌 | 已实现 | 石墨(#0e1416/#141d20)+信号黄(#e3a62d)+青(#4bb6b1)、1–2px 圆角、无阴影、mono 标签、64px 顶栏、264px 侧栏、250px 会话列、max-w-4xl(896px) 转录；Cobble 品牌/自有文案；无 PRTS/第三方素材 |
| 中文/i18n/错误码/data-testid | 已实现 | 所有中文在 `frontend/src/i18n/zh.ts`、错误码在 `errors.ts`；`check_i18n.sh` 通过；新增错误码 `agent.*` 中文映射；关键元素有 data-testid |
| 状态联动 | 已实现 | 停止/打断提示、刷新恢复 URL 会话、审批实时刷新、错误码→中文+技术详情、空/加载/错误/重试 |
| 旧 DSH/模型配置界面说明 | 部分 | 新对话不依赖 DSH；Models 页增加显式提示：阶段 1 对话使用 core 模型配置（`COBBLE_MODEL_*`），此页配置供既有任务/诊断路径，阶段 2 统一桥接（避免误导） |

### 2.4 测试与文档

| 项 | 状态 | 说明 |
|---|---|---|
| Go 单测/集成 | 已实现 | `internal/agent/agent_test.go` 覆盖文件沙箱、Shell 审批/超时/环境隔离/危险命令、WebFetch SSRF/重定向、fake provider 多步/审批/历史/幂等、停止/恢复、max turns 结算、HTTP API 上传/消息/审批/会话忙碌、审计链校验 |
| 控制面 pytest/mypy | 已实现 | 新增 `tests/test_agent_runtime_proxy.py`（转发/SSE/错误/核心不可达）；全量 pytest 与 mypy 结果见 §5（一次既有时序用例偶发失败，单跑通过，重跑见 §5） |
| 前端 vitest/typecheck/build | 已实现 | 新增 `AgentChatView.test.tsx`（转录取证、失败/取消、外壳/草稿）、`agent-api.test.ts`；全量 14 文件 69 测试通过；tsc/vite build 通过 |
| Playwright/端到端 | 已实现 | 新增 `frontend/playwright-agent-phase1.mjs`：新建→选 fake→附件→发送→Write+Shell→审批允许→最终回复→工具卡懒加载→文件弹窗→刷新恢复→继续→stop 取消；实机 Chrome 通过；另用 BFF 代理 API 脚本验证上传/会话/审批/证据/审计 |
| 文档 | 已实现 | 本报告；`README.md`、`AGENTS.md`、`docs/README.md`、`docs/decisions/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`docs/prtseek-replication/README.md` 更新 |

---

## 3. 复用审计（adopt / adapt / drop）

### 3.1 norma v0.4.3（AGPL-3.0，vendor，无源码修改）

| 决策 | 包/文件 | 说明 |
|---|---|---|
| **adopt** | `agentcore`（Session/Prompt/Resume/Options） | 原生会话循环、transcript/resume、compaction hooks 入口 |
| **adopt** | `harness`（Query/Event/Settlement/Recorder） | 流式文本/thinking/tool_use/tool_result/usage/result 事件与结算；结果回注 |
| **adopt** | `compaction` | 自动上下文压缩（ContextWindow 来自 `COBBLE_MODEL_CONTEXT_TOKENS`）；不启用 noa |
| **adopt** | `transcript` | JSONL 会话持久化与恢复；写入 `var/data/sessions/<id>/transcript/` |
| **adopt** | `hook` | 生命周期钩子（UserPromptSubmit/Stop 等注册点） |
| **adopt** | `llm`（Provider/Config/NewProvider/Usage） | OpenAI/Anthropic/Responses 流式 provider；统一 usage（含 cache token）；不依赖 DSH |
| **adapt** | `tool.CoreTool` 接口 | Cobble 自研 `brokerTool` 包装（`internal/agent/tools.go`），所有 Call 走 ToolBroker；**不采用** norma 内置 Bash/Read/WebFetch/WebSearch/PTY/后台任务执行路径 |
| **adapt** | `permission` | 使用 `ModeBypass` 仅作为 pass-through；审批/拒绝/策略完全由 Cobble ToolBroker 负责 |
| **vendored 未接线** | `mcp`、`skill`、`plan`、`memory`、`subagent`、`coordinator` | 作为后续阶段扩展点保留在 vendor（完整性/未来阶段），阶段 1 不启用 |
| **drop** | `noa`、`noaadapter`、`cmd/`、`examples/`、全部上游测试文件 | 不复制；明确不做 noa |

### 3.2 prtseek v2.1.0（AGPL-3.0，只读参考）

阶段 1 **未复制 prtseek 源码/提示词/UI 文件**；复用的是交互信息架构与布局参数（参考 `03a`）以及“Agent 用工具多步分析 + 可见轨迹 + 审批卡 + 会话文件 + 概览条”的产品行为。后续阶段的 adopt/adapt 计划：

| 决策 | 项 | 说明 |
|---|---|---|
| **adopt/adapt（阶段 2+）** | CTF 系统提示词/研究协议（`research_*`、t-ID/哈希、续研/停滞/同参阻断、`report_outcome` 4 态 4 级） | 移植时必须去品牌/去 pentest 域、经 ToolBroker/core 单写者重构、登记来源/修改 |
| **adopt/adapt（阶段 2+）** | 四角色 `triage/command/solver/writeup` 与多 Agent 派发/共享预算/子会话 | 阶段 2 范围；本阶段仅留 `agent_outcomes`/事件/右栏扩展点 |
| **adopt/adapt（阶段 4）** | chat 组件/CSS/交互状态（转录、审批详情、子 Agent 栏、文件弹窗、概览） | 阶段 1 已自写 Cobble 版本；阶段 4 可按像素清单完善，仍需保留 Cobble 品牌/文案 |
| **adapt（阶段 3）** | 流量/自定义工具/技能/MCP/WebSearch/PTY/浏览器 | 全部必须经 ToolBroker，并排除 pentest/ARTEX 域 |
| **drop** | ARTEX/渗透测试域：tasks 探索图、findings/cases/retests、资产/公司/情报、Repeater、ScopeSentry、旧任务归档、个人后台、调度/通知 | Non-Goals；不引入数据模型/API/UI |
| **drop** | 品牌/PRTS/Rhodes Island/Arknights 资产、`prtseek.ico`、`prtsseek-mark.svg`、登录/排名截图、登录《使用须知》原文 | 合规包已隔离；`scripts/check_licenses.sh` 防回归 |
| **drop** | prtseek 已知缺陷（无 token 流、无消息操作、死链、工作区可读删 DB、密钥明文、JWT 不可撤销、CORS 通配、Docker root 等） | 不照抄缺陷 |
| **drop** | 直接 fork prtseek、把 DSH 当 Agent 内核 | 原生 Go core + in-process norma |

### 3.3 既有 Cobble

| 决策 | 项 | 说明 |
|---|---|---|
| **保留** | Contest Auto（`cobble run`、platform、grounding、flag ledger、selfheal、worker 22 工具） | 未改语义；schema 增量迁移 |
| **保留** | 既有工作台页面（Overview/Tasks/Challenges/Graph/Reports/Evidence/Tools/Models/MCP/Agents/Settings） | 导航/路由保留；对话路由替换为新工作台 |
| **保留/复用** | `internal/blackboard` SQLite、`artifacts` 表、审计模式、`secretstore` | 新增 agent 表；artifact 复用；审计升级为 `agent_audit` 哈希链；模型密钥可选从 secretstore 读取 |
| **新增** | `internal/agent/`、`serve` 子命令、BFF 代理、`AgentChatView`、合规文档/脚本 | 本阶段交付 |
| **未改动** | BFF 旧 ToolBroker/旧任务/旧 DSH 路径 | 仅兼容/诊断；新 Agent 不调用；阶段 3 再统一旧工具面 |

---

## 4. 数据、迁移与 API

### 4.1 Schema v17（增量）

新增表：`agent_sessions`、`agent_turns`（含 `attachments_json`、会话内幂等键唯一）、`agent_runs`、`agent_messages`、`agent_events`（全局自增 seq）、`agent_tool_runs`（含 policy/approval/lease/idempotency/artifact/evidence/exit/duration/sha/error，唯一 `(session_id,idempotency_key)`）、`agent_evidence`、`agent_approvals`（`input_sha256`、pending/approved/rejected/expired、decided_by/note、expires_at）、`agent_leases`、`agent_outcomes`、`agent_audit`（prev_hash/hash 链）、`agent_model_profiles`。复用 `artifacts`（`artifact_id = agt-<toolrun> / http-<sha16>`）。

迁移：`migrateV17()` 只做 `CREATE TABLE/INDEX IF NOT EXISTS`；不改旧表/旧列。旧数据库启动自动升级（`currentSchemaVersion = "17"`）。回滚：升级前备份 `var/data/cobble.db`（SQLite 单文件），回退版本用备份恢复；阶段 1 未引入破坏性迁移。

### 4.2 会话工作区

`var/data/sessions/<sessionId>/`：
- `workspace/`：Agent 可写工作区；
- `uploads/`：用户附件（只读于 Agent 文件写入）；
- `artifacts/tool-runs/`、`artifacts/http/`、`artifacts/tool-output/`：原始工具/HTTP 产物；
- `evidence/`、`transcript/<sessionId>.jsonl`、`tmp/`、`home/`。

### 4.3 Core API（`/api/v1/agent`，BFF 同源代理）

- `GET health`、`GET models`
- `GET/POST /sessions`、`GET/PATCH/DELETE /sessions/{id}`
- `POST /sessions/{id}/messages`（`content, idempotency_key, attachments[{id,name}], interrupt, model_profile_id`）→ `{session_id, turn, run_id}`（202）
- `POST /sessions/{id}/stop`、`POST /runs/{run_id}/stop`
- `GET /sessions/{id}/turns`、`GET /sessions/{id}/messages?after_id`、`GET /sessions/{id}/events?after_seq&limit`、`GET /sessions/{id}/stream?after_seq`（SSE，`Last-Event-ID`）
- `GET /sessions/{id}/tool-runs`、`GET /sessions/{id}/tool-runs/{run_id}`（懒加载详情 + evidence）
- `GET /sessions/{id}/approvals`、`POST /approvals/{id}/decision`（`decision: approve|reject, note`）
- `POST/GET /sessions/{id}/uploads`、`GET /sessions/{id}/files`、`GET /files/content?path`、`GET /files/download?path`
- `GET /sessions/{id}/overview`、`/evidence`、`/outcomes`、`/audit`、`GET /audit/verify`

错误码：`agent.invalid_input`、`agent.invalid_json`、`agent.session_not_found`、`agent.run_not_found`、`agent.tool_run_not_found`、`agent.approval_not_found`、`agent.session_busy`、`agent.approval_resolved`、`agent.upload_too_large`、`agent.upload_failed`、`agent.core_unavailable`、`agent.internal_error`（前端有中文映射 + 技术详情折叠）。

### 4.4 事件类型（`agent_events`）

`session.created/updated`、`message.user`、`run.started`、`assistant.thinking_delta`、`assistant.text_delta`、`run.usage`、`tool.requested`、`tool.started`、`tool.progress`、`tool.result`、`approval.requested`、`approval.resolved`、`run.finished`、`run.interrupted`。前端按 `seq` 增量拉取并去重；阶段 2 可增加 `research.*`/`delegation.*`/`outcome.*`。

---

## 5. 测试命令与真实结果（2026-12-20）

> 环境：本机 repository `/home/kali/Desktop/Cobble`，`feat/prtseek-phase1`。离线工具链 `tools/bin/go`（GOFLAGS=`-mod=vendor`，GOPROXY=`off`）。  
> 说明：`pnpm` 在当前沙箱中因 `$HOME` 只读/锁文件写入失败无法直接执行，因此用同版本 `node_modules` 二进制运行等价命令（`tsc` / `vite` / `vitest`）；详见 §7。

| 命令 | 结果 |
|---|---|
| `tools/bin/go vet ./...` | exit 0（`VET_OK`） |
| `tools/bin/go test -count=1 ./...` | 全部 ok，包括新增 `cobble/internal/agent`（见 §5.1） |
| `tools/bin/python -m compileall -q worker` | exit 0（`COMPILEALL_OK`） |
| `cd control-plane && .venv/bin/python -m mypy` | `Success: no issues found in 167 source files`（exit 0） |
| `cd control-plane && .venv/bin/python -m pytest -q` | 见 §5.2（含新增代理测试；全量一次既有时序用例偶发失败，单跑通过，重跑结果见 §5.2） |
| `cd frontend && node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | exit 0 |
| `cd frontend && node node_modules/vitest/vitest.mjs run` | 14 files / 69 tests passed |
| `cd frontend && node node_modules/vite/bin/vite.js build` | `built in ~2s`，产出 `frontend/dist/` |
| `bash scripts/check_i18n.sh` | `i18n gate: OK` |
| `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（两者） |
| `bash ./start.sh build` / `zsh ./start.sh build` | exit 0，产出 `bin/cobble`（两者） |
| `bash ./start.sh status` / `zsh ./start.sh status` | exit 0；新增 `Agent API: stopped/running` 行，bash/zsh 输出一致（除秒级时间） |
| `bash scripts/m0_test.sh` | `M0_OK`（Contest Auto 回归） |
| `tools/cobble-toolcheck` | 环境限制：非 TTY 下 JDK 路径提示导致 `toolcheck: FAILED`（未改动 tools/；与阶段 1 变更无关，见 §7） |
| `COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766` + API 脚本 | 页面 HTTP 200；health ok；创建/发送/审批/最终回复；overview tools=2/evidence=2/tokens=1472；事件含 message.user→run.started→assistant.*→tool.requested/started/result→approval.requested/resolved→run.finished；tool runs `Write/Shell completed`；assistant final 落库；文件 artifact 落盘；`audit verify valid=true` |
| `W_API=http://127.0.0.1:18766 node frontend/playwright-agent-phase1.mjs` | `ok: true`：shellRendered/messageSent/approvalCardRendered/toolLoopCompleted/toolCards=2/approvalHistoryRendered/toolDetailLazyLoaded/overviewTokens=1,472/filesModal/reloadRestored/continuedConversation/stopCancelled；无 pageErrors/failingResponses |
| 前端页面/既有页面 | 手工 Playwright 冒烟 `playwright-workbench.mjs` 已更新对话页选择器（见 §7 说明） |

### 5.1 Go 测试列表（真实输出摘要）

```
ok  cobble/internal/agent         (TestBrokerFileToolsAndSandbox, TestShellRequiresApprovalAndRecords,
                                  TestShellEnvSanitizedAndTimeout, TestWebFetchSSRFAndObservation,
                                  TestRuntimeFakeMultiStepApprovalAndHistory, TestRuntimeStopAndRecovery,
                                  TestServerAPIUploadAndMessage, TestRuntimeMaxTurnsSettlement)
ok  cobble/internal/blackboard   (既有迁移/图/证据/秘密/标志测试，schema v17)
ok  cobble/internal/gateway ... 其他既有包全部 ok
```

### 5.2 控制面 pytest 结果

- 新增 `tests/test_agent_runtime_proxy.py`（2 项）通过。
- 全量首次运行：除 `tests/test_agent_turns.py::test_turn_cancel_stops_the_turn_without_calling_it_a_failure`（既有 BFF/DSH 路径的时序用例）偶发失败外全部通过；单独重跑该用例通过；随后全量重跑：`372 tests` 全绿、`PYTEST_EXIT=0`（2026-12-20 交付前最终执行；仅剩 Starlette/httpx 弃用 warning）。  
- mypy：167 源文件无问题。

---

## 6. 安全与合规检查

- **单写者**：新 Agent 事实仅由 Go core `internal/agent` + `internal/blackboard` 写入；BFF 代理只转发；前端无本地事实合成。
- **ToolBroker 无绕过**：`brokerTool.Call` 唯一路径进入 `ToolBroker.Execute`；norma 内置 Bash/Read/WebFetch 不启用；ToolBroker 在最终返回结果前完成审计/证据/产物落库。
- **路径/文件**：会话目录限制 + 符号链接解析越界拒绝；写仅允许 `workspace/`；上传目录只读；预览大小限制；文件名清洗。
- **Shell**：默认审批、审批绑定 `input_sha256`、原子决定且不可重复、过期失效；净化环境不透传 `COBBLE_MODEL_API_KEY` 等；CPU/内存 ulimit、墙钟超时、进程组 SIGKILL；危险命令策略层直接拒绝不产生审批请求。
- **WebFetch**：scheme 限制、URL 凭据拒绝、loopback/私网/链路本地/元数据/共享地址空间/0.0.0.0 阻塞、DNS 解析后校验、重定向逐跳校验（上限 5）、2MiB 截断、原始 body SHA256/artifact、HTML 去 script/style 提取。
- **凭据**：模型 API key 仅从环境/secret store 读取，不入会话/事件/工具行/日志；模型 profile API 不回显密钥；Shell 环境白名单。
- **幂等/租约**：会话运行租约（防止并发、重启释放）；turn 幂等键；tool 幂等键（run+tool_use+input）；重启将 running 标记 interrupted 并产出事件；审批重复决策 409。
- **审计**：`agent_audit` 哈希链（session.created、message.submitted、tool.executed、approval.decided、run.finished 等），`GET /api/v1/agent/audit/verify` 返回 `valid`；测试校验链完整。
- **合规**：`scripts/check_licenses.sh` 校验 AGPL/LICENSE/NOTICE/来源标记/Go vendor 模块/npm 依赖清单/被禁品牌字样/第三方素材文件；`var/ref/*` 与 `var/evidence/*` 被忽略，不入库。
- **范围**：无 pentest/ARTEX 域、无品牌资产/第三方截图、无 DSH 新依赖。

---

## 7. 已知限制、偏差与未完成项（如实记录）

1. **模型 profile 桥接未完成**：阶段 1 新对话使用 core 环境默认 profile（`COBBLE_MODEL_*`）+ core `agent_model_profiles` 表 + fake profile；尚未把 BFF 既有 ModelProfile CRUD/分层解析桥接到 core。Models 页已加提示避免误导；阶段 2/5 统一。BFF 现有模型页仍用于旧路径/诊断。
2. **旧 BFF/DSH 对话/模型相关旧测试**：`frontend/playwright-phase3-integration.mjs`、`phase4-integration.mjs`、`phase5-integration.mjs` 中依赖旧 `ConversationsView`（`conversation-*`、新对话 dialog、DSH token detail 等）的用例已被新对话工作台取代，阶段 1 未逐条改写（新等价覆盖为 `playwright-agent-phase1.mjs` 与 Go 测试）；`playwright-workbench.mjs` 已更新对话页选择器。旧 BFF API/DSH 文本链仍保留兼容，未删除。
3. **前端 SSE**：core 提供 SSE 并已被 BFF 代理测试；前端当前使用按 `seq` 增量轮询（运行 650ms / 空闲 2s），未接 EventSource（功能等价，要求允许“增量拉取或 SSE”）。
4. **outcomes**：仅表 + 只读 API，无阶段 1 写入者；阶段 2 的 `report_outcome` 填充。
5. **阶段 2+ 工具**：worker 22 工具、MCP、WebSearch、PTY、浏览器、流量、技能、自定义工具未接入（按范围）。
6. **子 Agent 右栏**：仅条件占位（无 `delegation.*` 事件时不渲染），无假按钮；阶段 2 实装。
7. **会话列表置顶/删除**：按任务书允许后置；未放置假按钮；core DELETE 与会话重命名/搜索/新建已实现。
8. **自动备份/回滚脚本**：v17 为增量迁移，回滚依赖升级前手动备份 `var/data/cobble.db`；未自动备份（避免改变启动行为）。
9. **`pnpm` 沙箱限制**：`pnpm run build/test` 因 `$HOME`/锁文件只读无法写缓存；改用等价 `node_modules/.bin` 命令（tsc/vite/vitest，版本由 `frontend/pnpm-lock.yaml` 固定）。在正常可写环境应直接用 `pnpm`。
10. **`tools/cobble-toolcheck`**：当前环境非 TTY 下 JDK 安装提示导致失败；本阶段未修改 tools/，非回归项，需在带 TTY/JDK 配置的验收环境复跑。
11. **`bash ./start.sh workbench` 端口**：验收时 8765 被既有外部进程占用，因此实测使用 `--port 18766`；核心 Agent API 默认 8766（可用 `COBBLE_AGENT_PORT/ADDR` 覆盖），停止由 `./start.sh stop` 回收。
12. **真实模型验证**：自动化只使用确定性 fake provider；真实 DeepSeek/OpenAI-compatible 手工验证未在自动化中强制（配置 `COBBLE_MODEL_*` 后即可使用同一路径）。
13. **控制面全量 pytest 偶发**：既有 `test_agent_turns.py::test_turn_cancel_...` 时序用例首次全量失败、单跑通过；与本阶段新增路由无调用关系，交付前重跑见 §5.2/提交说明。
14. **`var/data/cobble.db` 与 `var/data/sessions/`**：E2E 产生的运行期数据位于被忽略的 `var/`，不入库。

---

## 8. 阶段 2 交接（接口/数据/扩展点）

- **数据**：`agent_sessions/turns/runs/messages/events/tool_runs/evidence/approvals/leases/outcomes/audit` 已就绪；`agent_outcomes` 期待阶段 2 的 `report_outcome` 写入；`agent_events` 可新增 `research.*`、`delegation.*`、`outcome.*`；会话租约/预算字段（`MaxTurns/MaxDuration/Settlement`）可通过 `Config`/env 扩展为每角色预算。
- **Agent Runtime**：`runtime.go` 的 `executeRun` 是接入研究控制器/派发/收尾的唯一入口；`Options.SystemPrompt/AppendSystemPrompt/Hooks/Settlement` 可扩展；角色可通过 system prompt + 工具面按会话选择；多 Agent 可复用 `agent_sessions` 子会话与 `agent_runs` 树字段（需新增 parent/delegation 列，走 v18 迁移）。
- **ToolBroker 扩展**：在 `policy()` 增加策略、在 `executeTool()` 增加执行器、在 `BuildTools()` 注册 CoreTool；所有新工具自动获得审批/租约/幂等/审计/证据/产物/路径约束。需要新工具专属配置时加 `Config` 字段。
- **模型**：`ProviderFor`/`ModelProfiles`/`agent_model_profiles` + secretstore 已留口；阶段 2 可在此桥接 BFF ModelProfile/角色绑定/会话覆盖，并接入真实模型手工与基准。
- **BFF**：同源代理对新增 `/api/v1/agent/**` 路径自动生效，无需改动；旧的 BFF/DSH 路径保持不动待后续清理。
- **前端**：`AgentChatView.tsx` 的 `buildTranscript` 可增加 `research/outcome/delegation` 事件类型与卡片；子 Agent 右栏已有条件渲染与 `delegation.*` 检测；`agent-api.ts` 增加接口即可；`var/data/sessions/<id>/files` 已有文件弹窗。
- **测试**：fake provider 支持 `TOOL_CALL: {"name":"...","input":{...}}` 指令行与 `NO_TOOLS`，可用它给阶段 2 研究/派发/outcome 做确定性回归；Go 测试模板在 `internal/agent/agent_test.go`。
- **合规**：阶段 2 若移植 prtseek 研究协议/提示词/派发/outcome，逐文件登记 `provenance.md` 并在修改文件加来源/修改说明；继续排除 pentest/ARTEX/品牌/须知/截图。

---

## 9. 本轮主要变更文件

**合规/文档**
- `LICENSE`（新增，AGPL-3.0）
- `NOTICE`（新增）
- `docs/licensing/provenance.md`、`docs/licensing/norma.md`（新增）
- `docs/legal/BRAND_AND_ASSETS.md`、`docs/legal/TERMS_OF_USE_DRAFT.md`（新增）
- `docs/THIRD_PARTY_NOTICES.md`（新增）
- `scripts/check_licenses.sh`（新增，bash/zsh）
- `docs/decisions/0034-native-agent-runtime-and-toolbroker.md`（新增）；`docs/decisions/README.md`、`docs/README.md`、`AGENTS.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`README.md`（更新）
- `docs/prtseek-replication/status/phase-1.md`（本报告）

**后端**
- `internal/blackboard/agent.go`（schema v17 + 存储/审计链）；`internal/blackboard/blackboard.go`、`secrets.go`（迁移接线/版本）
- `internal/agent/`：`config.go`、`ids.go`、`broker.go`、`executors.go`、`webfetch.go`、`tools.go`、`fake.go`、`provider.go`、`runtime.go`、`server.go`、`agent_test.go`
- `cmd/cobble/main.go`（`serve` 子命令 + agent server）
- `go.mod`、`go.sum`、`vendor/`（norma v0.4.3 及依赖）
- `control-plane/src/cobble/api/routers/agent_runtime.py`（同源代理）；`control-plane/src/cobble/app.py`（注册）；`control-plane/tests/test_agent_runtime_proxy.py`

**前端**
- `frontend/src/views/workbench/AgentChatView.tsx`、`AgentChatView.test.tsx`
- `frontend/src/lib/agent-api.ts`、`agent-api.test.ts`
- `frontend/src/styles/agent-chat.css`
- `frontend/src/App.tsx`、`frontend/src/app/WorkbenchShell.tsx`、`frontend/src/views/workbench/ConfigurationViews.tsx`
- `frontend/src/i18n/zh.ts`、`frontend/src/i18n/errors.ts`
- `frontend/playwright-agent-phase1.mjs`（新增）、`frontend/playwright-workbench.mjs`（对话页选择器更新）

**启动/运维**
- `start.sh`（`workbench` 启动核心 Agent API、PID/日志、`stop/status` 集成、`COBBLE_AGENT_CORE_URL` 导出）
