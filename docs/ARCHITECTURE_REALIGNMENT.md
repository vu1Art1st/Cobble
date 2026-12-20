# Cobble 架构与产品纠偏基线

> 状态：authoritative  
> 日期：2026-10-31  
> 适用范围：Cobble core、full workbench、control-plane、DSH 适配层、LLM/MCP 配置、报告与 Web UI  
> 决策记录：`docs/decisions/0029-cobble-native-backend-workbench.md`

## 1. 文档目的

本文纠正 2026-10-29 至 2026-10-31 期间出现的实现偏移。后续设计、开发、测试和发布必须同时满足本文与 ADR-0029；与本文冲突的阶段性实现描述不再构成产品方向。

需要特别区分：

- **Cobble core**：Go 实现的模型网关、状态机、worker、工具边界、证据、grounding、提交和原生 SQLite。它是执行与事实源。
- **Workbench**：面向用户的 Web 工作台，提供仪表盘、对话、任务、题目、证据、报告、LLM、MCP、Agent 和系统设置。
- **DSH**：可选模型/Agent 运行时与 UI/交互参考，不得成为独立执行内核、任务事实源或工具旁路。
- **ARTEX / CyberStrikeAI**：成熟产品参考，用于提炼仪表盘、会话、任务、配置和治理交互，不直接复制其领域模型或代码。

## 2. 结论摘要

当前工作台已经出现“后端倒置”：

1. Web 页面主要连接 Python `control-plane`，而不是 Cobble core。
2. `control-plane` 直接驱动 DSH，并允许 DSH 内置 `bash` 独立执行工具。
3. 同一道 PCAP 题实测产生 39 次 DSH 内部工具调用，而 Cobble ToolBroker 记录为 0。
4. DSH 模型错误仍可被上层记录为 `completed`，任务还可进入 `done`。
5. 模型实际用量存在于 DSH Session 日志，控制面 `llm_calls` 却记录为 0。
6. 工作台缺少 DSH 式主对话、Session 管理、LLM 配置、MCP 配置、Agent 管理和持久化报告。
7. 当前 `Case`、`Task`、会话、题目、尝试和报告没有形成稳定的领域层级。
8. 现有数据库混入大量 smoke、approval、intent-loop 测试记录，题目列表没有生产/测试隔离。

因此，后续不能继续围绕当前 `control-plane` 的任务时间线扩展 UI。必须先把 Cobble core 恢复为唯一后端，再重构工作台。

## 3. 实测证据

### 3.1 同题对比

题目：`6ad85d1aeb498d3d53b0d356`，PCAP 流量分析。

| 指标 | Cobble 自动解题基线 | 当前 DSH 工作台路径 |
| --- | ---: | ---: |
| 模型请求 | 10 | 24 |
| 总 Token | 66,907 | 418,572 |
| 缓存读取 Token | 15,424 | 299,328 |
| 模型等待 | 155.6 s | 93.0 s |
| 工具执行 | 8.6 s | 61.0 s |
| 工具调用 | 10 次 Cobble ToolBroker | 39 次 DSH 内部工具 |
| 活跃耗时 | 164.2 s | 162.8 s |

结论：当前路径没有显著节省总时间，却消耗约 6.26 倍 Token，并且失去了 Cobble 的工具治理和证据链。

### 3.2 事实链断裂

- Flag 由 DSH 的 `bash` + `tshark` 输出发现。
- 工具输出没有进入 Cobble `tool_runs`。
- Flag 没有自动物化为 Evidence。
- 最终 DSH reporter 返回 `PI_AI_ERROR: VM memory limit exceeded during streaming`。
- DSH Session 标为 `error`，但 `llm_call` 和 `agent_session` 标为 `completed`。
- 报告内容没有持久化，刷新页面无法恢复完整对话与 writeup。

## 4. 根因

### 4.1 执行权倒置

`AgentTurnCoordinator` 直接调用 DSH。模型、工具和证据链路由 control-plane/DSH 掌管，Cobble 成为旁路。

### 4.2 事实源分裂

当前至少存在三套运行状态：

- Cobble：`var/data/cobble.db`
- control-plane：`control-plane/data/cobble.sqlite3`
- DSH：Session JSONL/Zstd 与镜像表

三者没有唯一写入者，也没有可重放投影。

### 4.3 工具边界失效

DSH 内置 `bash` 绕过 `ToolBroker` 的白名单、schema、审批、租约、超时、输出上限、Artifact 和 Evidence 物化。

### 4.4 状态语义错误

`completed` 被同时用于模型成功、工具成功、分析完成、报告完成和用户确认。错误事件没有传播到任务状态及用量账本。

### 4.5 UI 模型错误

当前 UI 以 `Case -> Task -> timeline` 为中心，不是以 Session/Conversation 为中心。页面更像调试面板，而不是持续工作的 Agent 工作台。

## 5. 目标架构

```text
Browser Workbench
  │
  ├── Dashboard / Conversations / Tasks / Challenges
  ├── Reports / Evidence / Tools
  └── Models / MCP / Agents / Settings
          │
          ▼
Cobble Workbench API（稳定应用边界）
          │
          ▼
Cobble Domain Services
  ├── ChallengeService
  ├── SessionService
  ├── TaskService
  ├── ToolBroker
  ├── EvidenceService
  ├── ReportService
  ├── SubmissionService
  └── AuditService
          │
          ├── Cobble Go orchestrator / worker / gateway
          ├── Cobble-native SQLite（唯一业务事实源）
          └── Optional DSH model runtime（无独立工具与任务事实）
```

### 5.1 不可变边界

- Cobble core 是挑战、任务、工具、证据、候选 Flag、提交、报告的唯一写入者。
- Workbench API 不得另建同名业务事实，只能调用领域服务或读取可重建投影。
- DSH 只能执行模型推理和 Agent turn；工具请求必须回到 Cobble ToolBroker。
- DSH 不得直接访问宿主 shell、文件系统或网络执行入口。
- UI 不直接读取 DSH Session 文件或 Cobble 私有 SQLite 表。
- LLM/MCP/Agent 配置由正式后端服务管理，YAML 仅作为部署默认值和逃生入口。

## 6. 目标领域模型

| 实体 | 含义 | 关键关系 |
| --- | --- | --- |
| Project | 比赛、训练集或研究项目 | 包含多个 Challenge |
| Challenge | 一道题 | 属于 Project，拥有附件、Flag 格式和提交规则 |
| Case | 一次受控分析范围 | 绑定一个 Challenge，可包含多个 Session/Task |
| Session | 长期对话与工作上下文 | 属于 Case，包含多 Turn 和消息 |
| Task | 有明确目标的可恢复执行单元 | 属于 Session/Challenge，拥有子任务和状态 |
| Turn | 一次用户/模型交互 | 属于 Session，可触发多个 ToolRun |
| ToolRun | 一次受治理工具调用 | 由 ToolBroker 写入，关联 Artifact/Evidence |
| Artifact | 原始字节或文件 | 内容寻址、不可变 |
| Evidence | 对 Artifact 的定位与解释 | 可关联 ToolRun、Turn、Report |
| CandidateFlag | 模型或人工提出的候选答案 | 必须通过 grounding |
| Submission | 向平台或人工提交的记录 | 保存 accepted/rejected 权威结果 |
| Report | 独立 writeup 交付物 | Markdown/HTML/PDF Artifact，可版本化 |
| AgentProfile | Agent 角色、模型、工具权限和预算 | 可被 Session/Task 引用 |
| ModelProfile | LLM 端点、模型、限速和凭据引用 | 可设置全局默认或按 Agent 覆盖 |
| McpServer | 外部 MCP 连接配置 | 工具需被 ToolBroker 吸收并治理 |

过渡阶段可以保留现有表名，但 API 和 UI 必须先采用上述语义，不得继续把 Case 当题目、把 Task 当对话。

## 7. Cobble 与 DSH 职责

| 能力 | Cobble core | DSH 适配层 | Workbench |
| --- | --- | --- | --- |
| 挑战与平台数据 | 所有者 | 只读 | 展示与操作入口 |
| 任务状态机 | 所有者 | 不持久化 | 展示与控制 |
| 工具白名单与执行 | 所有者 | 只能提交请求 | 审批与查看 |
| Shell/Web/MCP | ToolBroker 治理 | 不得直连 | 配置与审批 |
| Evidence/Artifact | 所有者 | 引用 ID | 检索与预览 |
| Session 对话 | 业务映射所有者 | 可提供 turn/runtime | 主界面 |
| Token 用量 | 所有者 | 提供原始 provider usage | 仪表盘 |
| Report | ReportService 所有者 | 只读证据输入 | 预览、导出、确认 |
| 平台提交 | 所有者 | 不参与 | 人工确认入口 |

DSH 允许保留：模型 provider 适配、流式推理、Agent turn、工具调用意图、Session 运行时状态。

DSH 不允许保留：独立任务数据库、独立证据事实、直接 `bash`/文件/网络执行、绕过审批的 MCP 调用、独立报告交付物。

## 8. 工作台产品边界

主产品不是“题目详情 + 调试时间线”，而是“仪表盘 + 会话优先的 Agent 工作台”。

核心导航固定为：

```text
概览
对话
任务
题目
报告
证据
工具
模型
MCP
Agent
设置
```

- 对话是默认入口，支持 Session 列表、消息流、工具折叠、审批、附件和报告引用。
- 仪表盘展示活跃任务、已解决题目、Token、缓存、工具成功率、最近活动和待审批。
- 任务页展示可检索、可过滤、可分页的任务表。
- 题目页展示来源、赛事、状态、附件、Flag 格式和提交结果。
- 报告页展示独立 writeup，不把通用 Agent 回答当报告。
- 模型页管理 ModelProfile、凭据提示、上下文、限速、代理和连接测试。
- MCP 页管理 HTTP/SSE/stdio 服务、工具发现、启用状态和健康度。
- Agent 页管理角色、Prompt、模型绑定、工具权限、预算和子代理关系。
- 设置页管理运行环境、并发、日志、保留策略和安全开关。

详细交互见 `docs/WORKBENCH_UX_SPEC.md`。

## 9. 配置与服务边界

### 9.1 LLM 配置

正式后端必须提供 ModelProfile 管理：

- provider 类型、Base URL、模型名；
- API Key 只写不回显，仅返回掩码/尾号；
- context window、max tokens、reasoning effort；
- 请求/流空闲超时、重试、限速、代理；
- 全局默认、Agent 覆盖和 Session/Task 覆盖；
- 连接测试与模型列表；
- 配置版本、审计和回滚。

不得要求用户修改 `app.yaml`、环境变量或临时 patch 文件才能切换模型。

### 9.2 MCP 配置

正式后端必须提供 McpServer 管理：

- stdio / HTTP / SSE；
- 命令、URL、headers、超时和环境变量引用；
- 测试连接、发现工具、启用/停用；
- 工具 schema 进入 Cobble ToolBroker；
- MCP 健康状态、失败率、熔断和并发上限；
- 所有调用保留审批、Artifact、Evidence 和审计。

### 9.3 Agent 配置

正式后端必须提供 AgentProfile 管理：

- 角色、系统 Prompt、模型 profile、工具 allowlist；
- 预算、超时、并发、子代理数量；
- 输出 schema；
- 只读/可执行权限；
- 可版本化、可审计、可按项目覆盖。

### 9.4 Report 子代理

Reporter 必须是独立 AgentProfile：

- 输入仅限 Challenge、Task 摘要、Evidence ID、ToolRun 摘要和候选 Flag；
- 默认只读，不拥有 shell/MCP/网络执行工具；
- 不继续使用全功能 planner 的完整上下文；
- 输出 Markdown Report Artifact；
- 失败必须标记 report failed，不能把空内容写入交付物。

## 10. 迁移顺序

### Phase 0：冻结错误方向

- 停止扩展 control-plane 自有 Task/Evidence 语义。
- 新功能不得直接调用 DSH shell。
- 新 UI 不得继续围绕 timeline JSON 设计。
- 文档、API 和 UI 以本文为入口。

### Phase 1：恢复后端边界

- 定义 Cobble Workbench API。
- UI 通过单一 API 访问 Cobble core。
- DSH 工具请求经 ToolBroker。
- 修复 usage/error/completion 语义。
- 建立可重放投影和测试/生产数据隔离。

### Phase 2：工作台重构

- 引入 Dashboard、Session/Conversation、Tasks、Challenges、Reports、Models、MCP、Agents、Settings。
- 对话成为默认入口。
- 配置页接入正式后端。
- 报告和证据成为持久化交付物。

### Phase 3：治理与发布

- 审计、权限、预算、保留策略。
- 真实 provider/MCP 验收。
- 桌面/移动端视觉验收。
- full/contest/mini profile 打包一致性与资源门禁。

## 11. 禁止事项

- 禁止继续把 `control-plane` SQLite 当作 Cobble 业务事实源。
- 禁止把 DSH Session 日志当作任务、证据或用量权威。
- 禁止 DSH 内置 shell 绕过 ToolBroker。
- 禁止 UI 和 CLI 各自实现业务规则。
- 禁止只靠 YAML/环境变量管理模型和 MCP。
- 禁止把 reporter 通用 turn 当 writeup。
- 禁止把 smoke/fixture 数据混入真实题目列表。
- 禁止只复刻 ARTEX/CyberStrikeAI/DSH 的外观而不复刻其状态与配置闭环。

## 12. 验收标准

一条端到端验收必须同时满足：

1. 用户从 UI 配置 LLM profile 并完成连接测试。
2. 导入一道带附件的本地 Challenge。
3. 创建 Session，输入自然语言目标。
4. Cobble ToolBroker 执行所有工具，记录审批、Artifact 和 Evidence。
5. DSH 仅负责模型推理，不能直接执行 shell。
6. provider usage 完整写入 Cobble 账本。
7. provider 错误将 Task/Session 标记为失败，不产生假 `done`。
8. Flag candidate 通过 literal grounding 后确认提交。
9. Report 子代理生成持久化 Markdown，可在页面预览和导出。
10. 刷新、重启和重放后，Session、Task、Evidence、Usage、Report 一致。

## 13. 问题登记册

### P0：阻断继续开发

| ID | 问题 | 纠偏目标 |
| --- | --- | --- |
| A-01 | Web 主路径绕过 Cobble core | UI 只通过 Cobble Workbench API 调用领域服务 |
| A-02 | Cobble/control-plane/DSH 三套事实源 | Cobble-native SQLite 唯一写入，其他为投影或运行日志 |
| A-03 | DSH bash 绕过 ToolBroker | 禁用产品态 DSH shell，工具意图回 ToolBroker |
| A-04 | 错误 provider turn 被标记 completed | 错误传播到 Call、Session、Task、Report |
| A-05 | Usage 账本被零用量覆盖 | 聚合每个模型 step，保留失败调用已消耗用量 |
| A-06 | LLM 配置依赖 YAML/patch/env | 正式 ModelProfile API 和 UI |
| A-07 | 没有独立 Report 子代理和持久化交付物 | Reporter AgentProfile + Markdown Artifact |

### P1：产品闭环

| ID | 问题 | 纠偏目标 |
| --- | --- | --- |
| U-01 | 没有 Session/Conversation 主窗口 | 会话优先，消息和最终回答刷新可恢复 |
| U-02 | 页面导航以调试对象为中心 | 采用概览/对话/任务/题目/报告/证据/配置信息架构 |
| U-03 | 题目、任务、尝试、对话语义混淆 | 建立 Project/Challenge/Case/Session/Task/Turn 层级 |
| U-04 | 题目列表包含大量 smoke/fixture | 环境隔离、来源过滤、归档和清理 |
| U-05 | 通用附件导入缺失 | 支持本地 bundle 和 PCAP/二进制等通用 Artifact |
| U-06 | 缺少 LLM/MCP/Agent 页面 | 配置 CRUD、连接测试、健康度和审计 |
| U-07 | 页面未达到 DSH/ARTEX/CyberStrikeAI 信息密度 | 按 UX 规格重构，不以换皮代替状态闭环 |
| U-08 | 报告按钮只是通用 wrap-up | 独立生成、版本、预览、导出和失败恢复 |

### P2：治理与质量

| ID | 问题 | 纠偏目标 |
| --- | --- | --- |
| Q-01 | 缺少用户可见 Token/缓存/耗时监控 | Dashboard 和 Session 详情使用真实账本 |
| Q-02 | DSH 内置工具未经审批和证据物化 | 所有工具统一 ToolRun、Artifact、Evidence、Audit |
| Q-03 | 测试只覆盖 API/UI 冒烟 | 增加真实 provider/MCP/报告端到端验收 |
| Q-04 | 测试数据与生产数据混用 | 独立测试库、环境标签和可恢复清理 |
| Q-05 | 文档把过渡实现写成终态 | 新文档、ADR 索引和路线图统一维护实现/目标状态 |

---

## 阶段 1 更新（2026-12-20，ADR-0034 生效）

本节只修订上文与新决策冲突的执行路径条款；单写者、安全底线与既有页面保留原则不变。

- **新对话主路径 = core 内原生 Agent Runtime**：`internal/agent/` 集成 in-process `norma v0.4.3`（vendor 固定、离线构建），通过 `agentcore.Session` / `harness.Query` 完成流式工具调用、结果回注、多步循环、取消/停止、max turns/墙钟、compaction、transcript/resume、hooks。**DSH 不再是对话/Agent 内核**；DSH 仅保留为可选诊断与旧路径兼容（ADR-0033 边界继续有效）。
- **core 单写者扩展**：`agent_sessions/turns/runs/messages/events/tool_runs/evidence/approvals/leases/outcomes/audit/model_profiles` 只由 Go core 写入（schema v17，增量迁移）；BFF 通过同源代理 `/api/v1/agent/**` 透传，不写第二套事实。原“control-plane 拥有 Session/Turn/Usage”等过渡性描述在本阶段只作为历史/兼容投影，不再作为新功能方向。
- **ToolBroker 唯一治理点**：所有 Agent 工具（文件 7 件套、受治理 Shell、观测 WebFetch）都经 `ToolBroker.Execute`（策略、审批、会话租约、幂等、路径/符号链接约束、SSH/SSRF 防护、资源限制、ToolRun/Artifact/Evidence 落库、哈希链审计）。禁止绕过 ToolBroker 直接执行 Bash/HTTP；`cobble run`/worker 既有工具路径不变。
- **双模一体**：Contest Auto（platform/round/bootstrap/intents/worker/grounding/submit/early-stop/selfheal）与 Research Workbench（对话工作台）共享 core 数据库、模型配置/凭据来源、工具治理、证据/审计；状态机独立。既有 Overview/Tasks/Challenges/Graph/Reports/Evidence/Tools/Models/MCP/Agents/Settings 页面保留并可访问；对话为默认入口。
- **旧 BFF/DSH 对话路径**：前端 `conversations` 切换为 `AgentChatView`，不再调用旧 tasks/turns/DSH 文本链；旧 API 保留兼容/管理/诊断用途，不写新 Agent 表，也不与新路径双写。
- **合规**：Cobble 整体 AGPL-3.0；`LICENSE`/`NOTICE`/`docs/licensing/`/`docs/legal/`/`docs/THIRD_PARTY_NOTICES.md` 随仓库提供；检查脚本 `scripts/check_licenses.sh`。
- **范围**：CTF-only；不引入 ARTEX/渗透测试域、品牌/PRTS 资产、登录须知原文或第三方截图。

实现状态、复用审计、测试与偏差见 `docs/prtseek-replication/status/phase-1.md`。

---

## 阶段 2 更新（2026-12-20，ADR-0035 生效）

本节补充阶段 1 附录；单写者、ToolBroker 唯一治理、CTF-only 与既有页面保留原则不变。

- **Schema v18（增量）**：`agent_sessions` 增加 `agent_key`/`parent_session_id`/`root_session_id`/`depth`；新增 `agent_roles`（seed 四角色 `triage`/`command`/`solver` 4h、`writeup` 30min）、`agent_delegations`、`agent_workflow_runs`；`agent_outcomes` 扩展四态四级、criterion/verification、证据引用、artifacts、experiment_id 与 baseline/result/acceptance 证据列，旧字段保持兼容。旧库启动自动升级；回滚依赖升级前备份 `var/data/cobble.db`。
- **研究协议**：研究记忆落 `var/data/sessions/<id>/.research/`（`state.json`/`run.json`/`evidence/t*.json`/`experiments/exp-*`，路径安全、原子写、文件锁、限额、脱敏、SHA256）；`research_record`/`recall`/`experiment`/`status` 与 `report_outcome` 全部注册进 `BuildTools` 并经 `ToolBroker` 执行。`triage/command/solver` 受宿主“结束≠完成”门禁约束：自然文本结束且研究状态仍 active 时注入续研提示，连续 3 次无新增工具证据判 `stalled`；`completed`/`blocked` 需要新成功工具证据/具体外部阻塞与恢复条件；未收取子任务阻止收口；`writeup` 豁免研究门禁。
- **四角色与委派树**：`delegate_agent`（同步）、`delegate_agents`（仅 command，1–6 solver，异步）、`wait_agents`、`cancel_agent`；子会话是真实 `agent_sessions` 行（独立 workspace/research/transcript/events/approvals），只读访问祖先/根材料、只写自己 workspace；容量 8 活跃/24 总计、深度 4；根 workflow 共享逻辑模型调用预算（默认 200，`COBBLE_AGENT_CALL_BUDGET`）与根 deadline（根角色 run_seconds，子取父剩余与子角色预算较小值）；根回合结束/停止/失败/预算耗尽时取消并 drain 全部后代，重启将 running 标为 `interrupted` 不重放。
- **Outcome**：`report_outcome` 支持 `unverified|partial|blocked|verified` 与 `inference|observed|reproduced|accepted`；证据限当前会话或后代委派树并校验字节/SHA；`verified` 不能是 `inference` 且需成功非研究/非派发工具观察；`reproduced` 需 `research_experiment` 实验目录与顺序正确的不同 baseline/result；`accepted` 需 acceptance 证据；artifacts 限当前会话 workspace 真实普通文件；多次上报保留历史，`overview` 显示最新（未上报默认 `unverified`）。不替代 Cobble flag grounding/平台提交。
- **前端**：新建会话可选四角色（创建后不可改）；转录新增研究状态/续研提示/实验/outcome/子任务卡；概览条显示角色、目标状态、共享预算、子任务；研究状态与目标报告面板；子 Agent rail 显示角色/状态/结果/outcome/待审批/取消/打开子会话；子会话可返回父会话；会话文件聚合后代产物（含 `WRITEUP.md`/`exp.py`）。
- **模型绑定**：根会话有效模型 = 会话覆盖 > 角色默认 profile > 全局默认；子会话继承父有效模型。BFF `ModelProfile` 自动桥接未在阶段 2 完成，Models 页提示改为如实说明两套配置（桥接/统一见阶段 5 范围与阶段 2 状态报告）。
- **合规**：prtseek 研究/派发/outcome/提示词移植记录见 `docs/licensing/provenance.md` 阶段 2 表；未复制 prtseek 前端组件/品牌/须知/截图；仍为 CTF-only。

实现状态、接口/事件/工具、测试结果与阶段 3 交接见 `docs/prtseek-replication/status/phase-2.md`。


## 阶段 3 更新（2026-12-20，ADR-0036 生效）

- core 新增工具平台与治理域（schema v19）：worker 22 工具经 ToolBroker；core 出口/录制代理 + `traffic_*`；
  自定义工具（command/script/http/shell）；SKILL.md 技能库（按需加载、MCP 门控、可见性、usage、zip 上传）；
  MCP stdio/http/sse 与工具缓存；WebSearch；受治理 Chromium 浏览器；交互式 PTY；device/frida/jadx 受治理适配
  （当前子集）。所有模型可调用工具仍在 `BuildTools` 注册并经 `ToolBroker.Execute`。
- 统一安全治理：内置风险分级 + DB 策略规则（allow/ask/deny、优先级、超时）+ 不可覆盖安全底线 + 执行时角色
  二次校验 + 审批详情/静态脚本快照 + 可选独立 LLM 裁判 + 统一 EgressPolicy/SSRF + 密钥只写/引用。
- 配置权威：自定义工具/MCP/技能/系统设置/策略/流量全部只存 core（`agent_*` 表），BFF 仅同源代理；旧 BFF MCP
  页面由 core 权威 Agent MCP 页取代，旧配置不再写入。
- 证据语义：真实环境工具继续生成 t 观察（新增 kind）；Skill/tool_search/mcp_discover/PTY read/list 等控制
  轮询不生成 t、不计成功证据；operator 测试运行不写 t。
- 管理面：Agent 工具/技能/MCP/Agent 设置（网络/流量/搜索/浏览器/PTY/审批/规则/密钥）/只读审计与用量/流量索引。
- 已知限制：浏览器流量经代理录制受宿主 Chromium 代理策略影响；录制代理不流式转发（MCP HTTP/SSE 走直连受
  治理客户端）；Frida 会话动作子集未接入；详见 `docs/prtseek-replication/status/phase-3.md`。
- 实现状态、接口/事件/工具矩阵、测试结果与阶段 4 交接见 `docs/prtseek-replication/status/phase-3.md`。

## 阶段 4 更新（2026-12-20，ADR-0037 生效）

- BFF 安全域：本地用户（加盐 scrypt）与服务端可撤销不透明会话 Cookie（HttpOnly/SameSite=Lax/HTTPS 时 Secure）、
  CSRF/Origin 校验、登录失败限速、改密撤销全部旧会话、可选 HTTP Basic Auth 网关（覆盖静态与 API）；默认启用，
  `COBBLE_AUTH_DISABLED=1` 仅显式测试/开发。core 仍只绑本机/受信网络，BFF 是唯一认证边界；认证/会话/用户表不写
  Agent 事实，也不成为工具/证据/权限权威。条款/许可只读 API 读取仓库 `docs/legal/TERMS_OF_USE.md` 等文档。
- 统一 IA 与视觉：工作（概览/对话/任务/题目/题库/图谱/报告/证据/工作区）、能力（工具/技能/MCP/模型/Agents）、
  系统（设置/审计）；`tools` 合并 Agent 工具与旧任务兼容分区，`settings` 统一分组，`agent-tools`/`agent-settings`
  保留深链别名，`agents` 改为 core 四角色编辑器，旧 BFF AgentProfile 降级到 `legacy-agents`（隐藏导航）；
  graphite/signal-yellow/cyan 浅深令牌、1–2px 圆角、无阴影、64/264/250/896 布局、Cobble 开机动画、更新提示、
  响应式/可访问性与移动端。
- core schema v20：`agent_role_versions`（append-only 版本）与 `agent_library_challenges`；角色编辑 API 校验字段、
  保存即追版本、恢复/默认恢复均追加新版本并入哈希链审计；固定方法卡/证据优先级/协作/研究协议仍由 runtime
  追加不可覆盖；角色修改下一 run 生效。可见性 API 只更新既有 MCP/技能/自定义工具绑定，不新增权威。
- Workspace：core 受治理文件 API（会话 workspace 读写、uploads/artifacts 只读、全局 `var/data/workspace` 读写），
  严格根限制/符号链接拒绝/大小限制/审计；BFF 仅同源代理。题库：core-owned 题面+材料（`var/data/library/<id>/files`），
  导入/列表/搜索/删除/预览/附加到会话 uploads，Composer 草稿联动且不自动发送；与 Challenges 的 flag/提交账本分离。
- 旧 BFF MCP/AgentProfile/工具 API 保留兼容并加 Deprecation/Sunset/Warning 响应头；提供一次性幂等迁移命令
  `cobble.legacy_mcp_migrate`（dry-run/apply/rollback report，不迁移明文，secret 引用映射）。
- 已知限制与未完成项：legal 签核 pending；prtseek 实机参考截图未生成（环境限制）；`/btw`、会话置顶/删除 UI、
  提示词变量/收尾/触发器、ModelProfile↔core Agent 桥接等留阶段 5；详见 `docs/prtseek-replication/status/phase-4.md`。

实现状态、测试结果、视觉/移动端证据与阶段 5 交接见 `docs/prtseek-replication/status/phase-4.md`。


---

## 阶段 5 更新（2026-12-20，ADR-0038，Tier 1 收口）

本节补记阶段 5 的权威边界与运行语义；阶段 1–4 更新继续有效。

- **模型配置单一权威**：core `agent_model_profiles`（schema v21）是 Agent 模型配置唯一事实源；BFF 不再保存 Agent
  模型/健康/用量。BFF 旧 ModelProfile 仅供旧任务/报告者读取并已标 deprecated（写接口兼容窗口仍在，计划移除）；
  `legacy_model_migrate` 一次性迁移到 core。密钥只写 secret store/`secret:`/`env:`，不得明文/回显/日志/事件。
- **Provider 韧性**：core 统一 pool（default/priority/context filter）+ failure taxonomy + persisted circuit
  breaker/cooldown + safe-window retries + rolling limiter + per-attempt usage/transfer/health；无可用 profile 显式
  错误；流后不重放；Flash 协议完整性校验不执行未验证工具。真实模型联调/基准在无凭据环境 pending。
- **对话与数据长尾**：`/btw` 独立模型调用（无工具/无主 transcript/研究记忆/预算）、会话置顶/级联删除（运行中拒绝、
  仅目标子树）、提示词变量（Now 固定/NowTurn 动态，host 固定协议仍追加）、CTFd 导入/JSON 导出（统一 EgressPolicy/
  大小/凭据只写）、安全 ZIP 归档（排除 `.research`/隐藏/凭据/符号链接；数量/大小上限）、Traffic FTS5（v21+触发器+
  回填+LIKE 回退）、MCP 连接池（复用/TTL/清理）、代理流式 Tee（有界记录）。完整归档恢复/Frida 会话统一/浏览器 CDP
  拦截等为条件/后续项，不得写成终态。
- **安全/旧面**：认证默认启用并支持会话撤销其他/全部；BFF 请求体上限、安全头在幂等回放中保留；旧 BFF MCP/
  AgentProfile/MCP 评审写接口 410；旧工具页兼容分区移除，`legacy-agents` 只读；旧 BFF sessions/turns/DSH 诊断仅
  兼容残留、新主路径不依赖。core 仍只绑本机/受信网络，BFF 在同源 TLS 代理之后暴露。
- **工程门禁/发布**：CI/本地门禁、合成 CTF benchmark（fake/real 模式）、发布包/部署/迁移/回滚/合规文档在
  ADR-0038 与 `phase-5.md` 中逐项关账；条款法务签核仍 pending，真实模型结果/条件项如实标注。
