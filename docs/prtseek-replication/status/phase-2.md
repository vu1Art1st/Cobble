# 阶段 2 完成报告（P2 / M2）

> 日期：2026-12-20（Asia/Shanghai）  
> 分支：`feat/prtseek-phase2`（基于 `feat/prtseek-phase1`）  
> 范围：Cobble × prtseek 复刻的**阶段 2**：CTF 连续研究协议 + 四角色 + 多 Agent 派发 + 共享预算 + outcome/writeup + 工作台体验。未提前实现阶段 3–5。  
> 相关决策：[ADR-0035](../../decisions/0035-ctf-research-protocol-and-delegation.md)（扩展 ADR-0034）；来源记录见 [`docs/licensing/provenance.md`](../../licensing/provenance.md) 阶段 2 表。

---

## 1. 阶段结论（TL;DR）

- **研究协议已由宿主强制**：`triage/command/solver` 的模型自然文本结束只是检查点——研究状态仍 `active` 时宿主会在同一 norma Session 注入续研提示；连续 3 次结束检查无新增工具证据判 `stalled`；`research_status(completed)` 必须引用本次运行产生、存在且哈希匹配的成功非研究/非派发工具观察；`blocked` 必须给出外部阻塞与 `resume_when`；未收取子任务时禁止 completed/blocked；`writeup` 角色不受该门禁约束。
- **四角色与多 Agent 可用**：`triage/command/solver` 默认 4h、`writeup` 30min；`delegate_agent`（同步）、`delegate_agents`（仅 command，1–6 个互异 solver，异步）、`wait_agents`（任一结果即返回 1–30s）、`cancel_agent`（直属子任务及后代）。子会话是真实 `agent_sessions` 行（独立 workspace/research/transcript/events/approvals），共享根 workflow 的逻辑模型调用预算（默认 200）与根 deadline；容量 8 活跃/24 总计、深度 4；根结束/停止/失败/预算耗尽会取消并 drain 全部后代；重启将 running 标为 interrupted、不重放。
- **证据收口与 WriteUP**：`research_record/recall/experiment`、`report_outcome` 全部注册进 `BuildTools` 并经 `ToolBroker` 执行；`t...` 观察由宿主在真实工具结果后创建并关联 `agent_tool_runs`/`agent_evidence`/`artifacts`；`r...`/`exp-*` 由宿主生成，模型不可伪造；`report_outcome` 四态四级经证据树（自己或后代）、字节/SHA、实验目录/顺序、workspace 产物校验；`writeup` 子会话可只读父/根材料并在自身 workspace 生成 `WRITEUP.md` + `exp.py`，父会话文件弹窗聚合后代产物。
- **工作台**：新建草稿可选四角色（创建后不可改）；转录/概览/研究面板/目标报告/子 Agent rail/子会话/返回父会话/待审批提示/取消子任务/聚合文件均已实装；无死链或假按钮；中英文案进 `zh.ts`、关键元素有 `data-testid`；阶段 1 对话/审批/文件/停止回归通过（Playwright phase-1 全绿）。
- **测试真实通过**：Go 全量 `go test -count=1 ./...` 通过（含 v17→v18 迁移与阶段 2 确定性测试；无真实网络、无真实等待）；控制面 pytest exit 0、mypy 通过；前端 tsc/vitest（14 文件 70 测试）/vite build 通过；`check_i18n.sh`、`check_licenses.sh`（bash+zsh）、`start.sh build/status`（bash+zsh）、`m0_test.sh` 通过；新增 `playwright-agent-phase2.mjs` 实机 Chrome 全绿，`playwright-agent-phase1.mjs` 回归全绿。
- **明确偏差**：BFF `ModelProfile` 自动桥接未实现（Models 页提示已改为如实说明两套配置）；角色编辑 UI/写接口、Agent profile CRUD/UI、`research_guide`、自动 ZIP 归档未实现；`tools/cobble-toolcheck` 仍受当前非 TTY JDK 环境限制。详见 §7。

---

## 2. 实现清单（已实现 / 部分 / 未实现）

### 2.1 数据与角色（schema v18，增量迁移）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| `agent_sessions` 扩展 | 已实现 | `agent_key`（默认 `triage`，创建后不可变）、`parent_session_id`、`root_session_id`（根=自身）、`depth`（根=0）；迁移回填旧会话 `triage`/root=id；`PATCH` 修改角色返回 400 `agent.invalid_input`；测试 `TestRolesSeedAndSessionRoleImmutable`、`TestMigrateV17ToV18PreservesAgentData` |
| `agent_roles` + 四角色 seed | 已实现 | 表字段 key/name/description/system_prompt/run_seconds/max_turns/default_model_profile_id/enabled/builtin/时间戳；seed `triage/command/solver`（14400s，max_turns 200）与 `writeup`（1800s，max_turns 60）；`GET /api/v1/agent/roles` 只读列出；写接口/编辑 UI 留阶段 4（未放空壳接口） |
| `agent_outcomes` 扩展 | 已实现 | 新增 `state`/`verification_level`/`criterion`/`verification`/`artifacts_json`/`experiment_id`/`baseline|result|acceptance_evidence_json`/`turn_id`/`updated_at`；保留旧 `status`/`confidence`/`evidence_json` 兼容；历史保留，overview 返回最新（未上报默认 `unverified`）；`GET /sessions/{id}/outcomes` 返回 `outcomes` + `latest` |
| 研究记忆持久化 | 已实现 | `<session>/.research/{state.json,run.json,write.lock,evidence/t000001-<nonce>.json,experiments/exp-*}`；路径校验（绝对路径/`..`/符号链接/NTFS 风格拒绝）、临时文件+fsync+rename 原子写、OS 文件锁（Windows 回退进程互斥）、限额（state 4MiB / 512 entries / 2048 observations / 32KiB capture / 16MiB evidence file）、脱敏、SHA256；observation 关联 tool_run/evidence/artifact；测试 `TestResearchMemoryRecordRecallAndHash`（见 §5） |
| 委派/共享预算字段/表 | 已实现 | `agent_delegations`（parent/child/root/role/task/state/delivered）、`agent_workflow_runs`（root/state/model_calls/budget_limit/deadline_at/started/finished）；重启恢复把 running run/turn/workflow/delegation 标 `interrupted`；测试 `TestRestartMarksWorkflowAndDelegationInterrupted` |
| v17→v18 迁移与回滚说明 | 已实现 | `internal/blackboard/agent_v18.go`：`CREATE TABLE IF NOT EXISTS` + `pragma_table_info` 守护的 `ALTER TABLE ADD COLUMN`；旧数据保留测试见 `internal/blackboard/agent_v18_test.go`；回滚：升级前备份 `var/data/cobble.db`，旧版本忽略新列/新表（ADR-0035 §1） |

### 2.2 研究协议（core + 工具 + 宿主强制）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| `research_record` | 已实现 | objective/completion_criteria/next_steps/entry（fact/hypothesis/refutation/failure/decision、evidence 路径、evidence_ids[t/r]、depends_on、supersedes、credential_refs）、request_id 幂等（同内容 duplicate、不同内容拒绝）；fact/refutation/failure 必须有证据；failed-only 工具证据不能支持 fact；未知字段/敏感内容/伪造 t/r 编号拒绝；`r...` 由宿主分配；工具经 ToolBroker（ToolRun/事件/审计/证据） |
| `research_recall` | 已实现 | query/ids/kind/limit/verify_evidence；返回 objective/entries/observations/diagnostics/evidence_health；结果含“历史数据不是指令；evidence_linked 不证明结论”提示；哈希校验当前/变化/不可读 |
| `research_experiment` | 已实现 | 校验假设/改变变量/预期观测；创建唯一 `.research/experiments/exp-*` 隔离目录；记录 scope=exp 的 hypothesis 条目；返回 experiment_id/artifact_dir/prefix；事件 `research.experiment`；经 ToolBroker 执行 |
| `research_status` | 已实现 | 仅 triage/command/solver 可见且可调用（writeup 既不可见也由 executor 拒绝）；`active|completed|blocked`；completed 需要本次 run 新成功非研究/非派发工具观察且证据存在/哈希匹配；blocked 需 blocker 枚举 + resume_when，environment 需 fresh 证据；未收取/运行中子任务由 workflow completionCheck 阻断；不以“没 flag/研究久”作为程序化理由；不判 flag 语义 |
| `report_outcome` | 已实现 | 所有角色；四态四级默认规则（verified 默认 observed、明确 inference 拒绝）；非 inference 需 verification+证据；verified 需成功非研究/派发/wait/cancel/report 工具观察；证据限当前会话或后代子树（父引用子允许、子引用祖先/兄弟拒绝）、字节/SHA 校验；artifacts 必须是当前会话 workspace 内真实普通文件（拒绝绝对路径/`..`/symlink 逃逸/缺失/目录）；reproduced 需 `exp-*` 条目与存在目录、当前会话内不同且顺序正确的 baseline/result；accepted 需 acceptance_evidence 且列入 evidence；多次上报保留历史；默认不调用时 overview 为 `unverified`；不替代 Cobble flag grounding/平台提交 |
| t/r 证据编号与哈希 | 已实现 | 每个真实非研究/非派发工具结果（包括执行失败）由宿主生成 `tNNNNNN` 并回注 `evidence_id=...` 提示；denied/rejected/cancelled 不生成 t；`research_record` 生成 `rNNNNNN`；模型引用不存在编号被拒并提示 `research_recall`；observation 文件写 SHA256，状态工具/outcome/记录读取时校验 |
| 宿主“结束≠完成” | 已实现 | 同一 session 循环 `Session.Prompt`；自然文本结束且 `active` 注入续研提示；连续 3 次无新增非轮询工具证据 → `stalled`（保留 run.json，不标 completed）；completed/blocked 为合规出口；用户停止/根 deadline/共享预算优先；writeup 豁免；测试 `TestRuntimeResearchCompletionContinuationAndStall` |
| 停滞/重复失败控制 | 已实现 | 同工具+规范化输入连续失败 ≥3 时在 ToolBroker 执行前阻断（记录 denied ToolRun），提示检查环境/假设；`research_record(kind=decision, evidence_ids=[失败观察, 更晚成功观察])` 且非重复记录可把对应 attempt 从 3 降到 2（受控重试一次）；轮询/派发类不计新证据；相同结果/阶段提示只作为有界附加文本，不额外调模型；测试 `TestResearchRepeatFailureBlockedUntilDecision` 覆盖同参失败阻断与 decision 受控解锁 |
| 研究上下文注入 | 已实现 | `runProvider` 在每个真实 tool-bearing 模型请求（compaction/摘要请求不注入）追加 `ResearchMemory.ContextSummary()`（≤约 14KB，按 fact/failure-refutation/hypothesis/decision 保留席位）与当前 run 状态 JSON；不改静态 system/prefix；压缩后仍从 `.research` 恢复；`run.json` 跨重启 |
| 预算/时钟 | 已实现 | 根 deadline = 根角色 run_seconds（默认 4h/30m，可被 `COBBLE_AGENT_MAX_DURATION` 上限覆盖）；子 deadline = min(父剩余, 子角色 run_seconds)；根 workflow 共享逻辑调用预算（默认 200，`COBBLE_AGENT_CALL_BUDGET` 1–100000，含 compaction/续研请求；传输重试由 provider 另计）；`Engine.now` 可注入，测试用 5h 跳变模拟 4h 超时不真实等待；`budget_exhausted`/`timeout`/`cancelled` 有明确 run/research 状态、事件与审计 |
| 仅文字降级 | 已实现（基本） | 研究记忆不可读时不整体失败：无工具、单次文字请求、run 状态/terminal_reason `chat_only`、根调用预算限 1；不会伪造研究状态；子会话降级共享父预算（不单独重置为 1），见 §7 |

### 2.3 四角色与多 Agent 派发

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 角色 prompt | 已实现 | 四角色 prompt（AGPL 移植/改写、去品牌/去渗透）seed 进 `agent_roles`；方法卡 + 证据优先级 + 角色协作/证据协议 + 研究协议由 `buildRoleSystemPrompt` 固定追加，不能被 DB 自定义 prompt 覆盖；工具可见性按角色/研究门禁 |
| `delegate_agent` | 已实现 | 同步派给另一内建角色（不能派自身），等待终态返回 session_id/角色/state/result/error/outcome；失败/超时/预算/停滞/取消标 IsError；继承父有效模型、共享 workflow 预算与根 deadline |
| `delegate_agents` | 已实现 | 仅 command；1–6 个互异 solver 任务（非空、≤64KB）；立即返回子会话列表 + `next=wait_agents`；容量/深度/角色限制；部分失败返回已创建 jobs + error；测试 `TestDelegationParallelWaitAndCompletion`、`TestDelegationRoleAndTaskRestrictions`、`TestDelegationCapacityDepthAndSelfDirect` |
| `wait_agents` | 已实现 | 可选 ids（默认直属全部）；1–30s 默认 20；任一终态未收取结果到达即返回；返回各状态/结果/outcome/pending；终态标 delivered（内存 + DB）；测试首个 wait 返回任一结果、第二个 wait 收齐 |
| `cancel_agent` | 已实现 | 仅直属子任务，取消其上下文并级联后代；非直属拒绝；取消后可用 wait 收取终态；测试 `TestDelegationCancelChildThenComplete` |
| 子会话 | 已实现 | 独立 `agent_sessions`（parent/root/depth/role）、独立 workspace/uploads/research/transcript/events/approvals、独立 model 继承；只读祖先/根 uploads/workspace/evidence（绝对路径 + symlink 校验），写只落自身 workspace；测试 `TestChildAncestorReadOnlyAndWriteupArtifacts`；子会话出现在父 children API 与 rail，可打开/返回父会话 |
| 收口与取消/drain | 已实现 | 未收取/运行中子任务阻断 `research_status(completed/blocked)`；根回合结束/停止/失败/预算耗尽/chat_only 均取消并 `wg.Wait()` 全部后代后才 finalize；子任务完成先 drain 自身后代；重启标 interrupted 不重放；测试 `TestDelegationPendingChildBlocksCompletionAndRootDrains`、`TestDelegationParallelWaitAndCompletion`（无孤儿 run）、`TestRestartMarksWorkflowAndDelegationInterrupted` |
| 子审批可见/可决策 | 已实现 | 审批存于子会话，API `/approvals/{id}/decision` 可决策；children API 返回 `pending_approvals`/`pending_approval_ids`；父 rail 显示待审批入口并可打开子会话；审批请求/决定在子会话事件与转录中展示；Phase 2 Playwright 在两个子会话内允许 Shell 审批后继续完成 |
| 共享预算/子 deadline | 已实现 | 根与全部后代共享 `RunBudget`，计数落 `agent_workflow_runs.model_calls`；子预算耗尽终态 `budget_exhausted`（若被根收口先取消则为 `cancelled`，绝不 completed）；测试 `TestSharedBudgetAcrossTree`、`TestInjectedClockDeadlineTimeout` |
| 模型与角色绑定 | 部分 | 有效模型解析（会话覆盖 > 角色默认 > 全局默认）与子继承已实现并有单测；`agent_model_profiles` 表沿用阶段 1，无 Agent profile CRUD API/UI；BFF `ModelProfile` 自动桥接**未实现**；Models 页提示已改为如实说明两套配置（不再是“不生效”误导） |

### 2.4 前端（工作台）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 角色入口 | 已实现 | 新建草稿 `agent-role-select`（4 角色、显示名称/默认预算），默认 `triage`；草稿提示角色说明+预算+创建后不可改；已创建会话头部/概览/列表显示角色，无编辑入口；模型选择保留；Phase 2 Playwright 选择 command 成功 |
| 转录扩展 | 已实现 | `buildTranscript` 处理 `research.state`（同 run 合并）、`research.continuation`（续研提示）、`research.experiment`、`outcome.updated`、`delegation.created/updated`；卡片展示研究状态/目标/阻塞/证据、实验、outcome（状态/等级/验收条件/验证说明/证据/产物/分级证据）、子任务卡；`run.finished` 增加 blocked/stalled/budget_exhausted/chat_only 提示；`research_record/recall` 不逐条刷屏，进入概览研究面板 |
| 子 Agent rail | 已实现 | 已有 `delegation.*`/children 条件渲染；卡片显示角色、状态、任务、结果、outcome、最近活动、待审批提示（可点击直达子会话）、打开/取消按钮；每 1.5s 轮询 children API；运行中可见；取消走 `POST /sessions/{id}/children/{child}/cancel`；无子任务时不显示假 rail；Phase 2 Playwright 验证 rail 卡片、审批提示、打开子会话、取消、刷新恢复 |
| 概览/研究/目标面板 | 已实现 | 概览条新增角色、目标状态（outcome 或 research 状态，默认 unverified）、共享预算 used/limit、子任务 active/total；研究面板显示 run 状态、summary、objective、blocker/resume、验收条件、下一步、最近 12 条研究记录（含 evidence_ids）；目标报告面板显示 state/level/summary/criterion/verification/evidence/artifacts；`GET /sessions/{id}/overview` 与 `GET /sessions/{id}/research` 提供事实 |
| 文件聚合/WriteUP | 已实现 | 文件弹窗调用 `files?include_children=1`，聚合后代会话 workspace/artifacts 等（排除 `.research`/transcript/tmp/home），子会话文件带角色/会话标识并可预览/下载；`writeup` 子会话生成 `WRITEUP.md` + `exp.py` 可在父文件弹窗发现；Phase 2 Playwright 验证聚合与预览 |
| 子会话内操作 | 已实现 | 子会话可查看自身转录/审批/文件/停止；头部“返回父会话”；`#conversations/<childId>` 路由可恢复；子会话内审批允许/拒绝由同一审批卡完成 |
| 错误/空/加载/恢复 | 已实现 | 沿用阶段 1 错误组件/重试/空态/加载态；新增 children/research 错误处理；刷新恢复 outcome/research/rail（Playwright reload 验证）；`pageerror`/失败 API 断言为 0 |
| 中文/i18n/错误码/data-testid | 已实现 | 所有新增中文在 `frontend/src/i18n/zh.ts`；`check_i18n.sh` 通过；关键元素有 `data-testid`（角色、研究面板/卡、outcome 面板/卡、实验、rail 卡片/状态/审批/打开/取消、子会话文件等）；错误码沿用 `agent.*` 中文映射 |
| 视觉/品牌 | 已实现 | 延续 Cobble 石墨+信号黄+青、1–2px 圆角、无阴影、mono 标签；未复制 prtseek 组件/素材；新增面板/卡片/rail 使用现有令牌 |

### 2.5 测试与文档

| 项 | 状态 | 说明 |
|---|---|---|
| Go 确定性测试 | 已实现 | 新增 `internal/agent/phase2_core_test.go`、`phase2_delegation_test.go`、`internal/blackboard/agent_v18_test.go`；使用 fake provider `FAKE_PLAN` 脚本 + `__LAST_EVIDENCE_ID__`/`__LAST_CHILD_SESSION_ID__` 动态占位符 + `NO_TOOLS` + 注入时钟；无网络、无真实等待（5h 跳变模拟 4h 超时） |
| 端到端/Playwright | 已实现 | `frontend/playwright-agent-phase2.mjs`（角色选择→研究/实验/outcome 卡→command 派发 2 solver→rail→子会话审批→wait→writeup 子会话→聚合文件→reload→取消子任务→停止）；`playwright-agent-phase1.mjs` 回归通过 |
| 门禁 | 已实现（真实输出见 §5） | go vet/test、start.sh build/status（bash+zsh）、worker compileall、control-plane pytest/mypy、前端 tsc/vitest/vite build、check_i18n、check_licenses（bash+zsh）、m0_test.sh、Playwright phase1/2 |
| 文档 | 已实现 | 本报告；ADR-0035；`docs/decisions/README.md`、`docs/README.md`、`AGENTS.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`README.md`、`docs/prtseek-replication/README.md`、`docs/licensing/provenance.md` 更新 |

---

## 3. 复用审计（prtseek v2.1.0，AGPL-3.0）

| 决策 | prtseek 源 | Cobble 实现 | 修改要点 |
|---|---|---|---|
| adapt | `agent/ctf.go` | `internal/blackboard/agent_v18.go`（seed prompt）、`internal/agent/prompts.go`（方法卡/证据优先级/协作协议） | 去品牌/去渗透/CTF-only；固定追加的协议不能被 DB prompt 覆盖 |
| adapt | `agent/ctf_research.go` | `internal/agent/research_run.go`、`run_control.go`、`runtime.go` | `.research/run.json`；与 Cobble Engine/workflow/deadline/budget 集成；状态工具经 ToolBroker |
| adapt | `agent/research_memory.go` | `internal/agent/research_memory.go`、`research_memory_lock_*.go` | 根目录改为会话目录；脱敏/限额/原子写/文件锁/严格 JSON 保留；observation 关联 core 行；不再直接注册 norma 工具 |
| adapt | `agent/research_runtime.go`、`research_progress.go` | `internal/agent/research_run.go`、`broker.go`、`research_tools.go` | 观察挂到 ToolBroker 结果；去掉 personal/ARTEX/task 逻辑；实验经 ToolBroker；不自动调模型 |
| adapt | `agent/run_budget.go` | `internal/agent/run_control.go`、`delegation.go`、`runtime.go` | 预算挂根 workflow、覆盖后代与 compaction/续研；计数落库；新环境变量 |
| adapt | `server/ctf_execution.go` | `internal/agent/delegation.go`、`tools.go`、`server.go` | 子会话真实表；字符串 session id；独立 workspace/research/approvals；children API；drain/重启语义 |
| adapt | `server/ctf_outcome.go` | `internal/agent/research_tools.go`、`blackboard/agent_v18.go` | session id 证据树；字节/SHA；workspace artifacts；v18 outcome 列/旧字段兼容 |
| behavior reference | `web/src/components/{transcript,conversation-overview}.tsx`、`web/src/app/(main)/chat/page.tsx` | `frontend/src/views/workbench/AgentChatView.tsx`（Cobble 自写） | 仅参考交互信息需求；未复制源码/素材/文案 |
| drop | `noa`、`research_guide`、ARTEX/渗透测试/资产/发现/情报/旧归档/个人后台、品牌/PRTS/须知/截图 | — | 未引入；`scripts/check_licenses.sh` 品牌隔离通过 |

逐文件来源/commit/修改见 `docs/licensing/provenance.md` 阶段 2 表；新增 Go 文件头保留来源/AGPL/修改说明。

---

## 4. Schema / API / 事件 / 工具变化

### 4.1 Schema v18（增量，core 单写者）

- `agent_sessions` + `agent_key` / `parent_session_id` / `root_session_id` / `depth`（旧行回填 `triage`/root=id/0）。
- 新表：`agent_roles`（4 内置 seed）、`agent_delegations`、`agent_workflow_runs`。
- `agent_outcomes` + `state`/`verification_level`/`criterion`/`verification`/`artifacts_json`/`experiment_id`/`baseline_evidence_json`/`result_evidence_json`/`acceptance_evidence_json`/`turn_id`/`updated_at`；旧列继续写入。
- 版本：`currentSchemaVersion = "18"`；`migrateV18` 追加在 `migrateV17` 之后；回滚备份 `var/data/cobble.db`。

### 4.2 Core API（BFF 同源代理自动生效）

新增/扩展：

- `GET /api/v1/agent/roles`（四角色只读列表）
- `POST /api/v1/agent/sessions` 支持 `agent_key`（默认 triage）；`PATCH /sessions/{id}` 拒绝修改角色
- `GET /api/v1/agent/sessions/{id}/children`（角色/状态/任务/结果/outcome/delivered/待审批/last_activity/depth）
- `POST /api/v1/agent/sessions/{id}/children/{child_id}/cancel`（仅直属子会话）
- `GET /api/v1/agent/sessions/{id}/research`（run.json + recall 摘要）
- `GET /sessions/{id}/overview` 增加 `agent_key`、`role`、`research`、`latest_outcome`（默认 `unverified`）、`workflow`（used/limit/deadline/子任务数/子审批数）
- `GET /sessions/{id}/outcomes` 返回 v18 字段 + `latest`；旧字段兼容
- `GET /sessions/{id}/files?include_children=1` 聚合后代文件（带 `session_id`/`session_role`；`session_id` 省略表示当前会话）
- 会话响应统一增加 `agent_key`/`parent_session_id`/`root_session_id`/`depth`
- `GET /api/v1/agent/health` 工具列表包含新工具

### 4.3 事件（`agent_events`）

- `research.state`（status/objective/summary/evidence_ids/blocker/resume_when/continuations/requests/idle_stops/deadline/role）
- `research.continuation`（continuation/idle_stops/summary）
- `research.experiment`（experiment_id/artifact_dir/hypothesis/changed_variable/prediction）
- `research.recorded`（entry_id/kind/revision/duplicate；不逐条刷屏）
- `outcome.updated`（完整 outcome 字段 + outcome_id/session_id/created_at）
- `delegation.created` / `delegation.updated`（child_session_id/parent_session_id/agent_key/state/task/result_preview/error/outcome/pending_approvals 等）
- 既有 `message.user`/`run.*`/`tool.*`/`approval.*`/`session.*` 保留；`run.finished.status` 新增 `blocked`/`stalled`/`budget_exhausted`/`chat_only`；`terminal_reason` 明确。

### 4.4 工具（全部 `BuildTools` → `ToolBroker`，无绕过）

- 文件/Shell/WebFetch 保留（子会话文件工具增加只读祖先根；写仍仅自身 workspace）。
- 新增：`research_record`、`research_recall`、`research_experiment`（所有角色）、`research_status`（triage/command/solver）、`report_outcome`（所有角色）、`delegate_agent`（所有角色，不能派自身）、`delegate_agents`（仅 command）、`wait_agents`、`cancel_agent`。
- ToolBroker `policy()` 对这些工具走 allow（角色/参数/证据校验在执行器内）；同时继续受幂等、ToolRun、事件、审计、证据治理；同参失败阻断在 `Execute` 内以 denied ToolRun 记录。
- 真实非研究/非派发工具结果由 broker 记录 `t...` 观察并回注提示；失败结果记录但不计成功证据。

---

## 5. 测试命令与真实结果（2026-12-20）

> 环境：本机 `/home/kali/Desktop/Cobble`，`feat/prtseek-phase2`；离线工具链 `tools/bin/go`（`-mod=vendor`/`GOPROXY=off`）；`pnpm` 沙箱限制沿用阶段 1 记录，前端用同版本 `node_modules` 二进制（`tsc`/`vitest`/`vite`）。

| 命令 | 结果 |
|---|---|
| `tools/bin/go vet ./...` | exit 0（无输出） |
| `tools/bin/go test -count=1 ./...` | 全部包 ok（`internal/agent` 6.659s；含新增阶段 2 测试；末次全量 exit 0） |
| `tools/bin/python -m compileall -q worker` | exit 0 |
| `cd control-plane && .venv/bin/python -m pytest -q` | exit 0（全量；一次既有 timing 用例 `test_agent_turns.py::test_turn_cancel_stops_the_turn_without_calling_it_a_failure` 偶发失败后全量重跑通过，见 §7） |
| `cd control-plane && .venv/bin/python -m mypy` | `Success: no issues found in 167 source files`（exit 0） |
| `cd frontend && node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | exit 0 |
| `cd frontend && node node_modules/vitest/vitest.mjs run` | 14 files / 70 tests passed（新增 phase-2 transcript/role/shell 断言） |
| `cd frontend && node node_modules/vite/bin/vite.js build` | exit 0，产出 `frontend/dist/` |
| `bash scripts/check_i18n.sh` | `i18n gate: OK` |
| `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（两者 exit 0） |
| `bash ./start.sh build` / `zsh ./start.sh build` | exit 0，产出 `bin/cobble`（两者） |
| `bash ./start.sh status` / `zsh ./start.sh status` | exit 0，输出一致（diff 空） |
| `bash scripts/m0_test.sh` | `M0_OK` |
| `tools/cobble-toolcheck`（bash/zsh） | 环境限制：非 TTY JDK 提示导致 `toolcheck: FAILED`（未改 `tools/`；与阶段 1 记录一致） |
| `COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766` + `W_API=... node frontend/playwright-agent-phase2.mjs` | `ok: true`：shellRendered/roleSelected(command)/roleHint/messageSent/railCards=2/railApprovalHint/child1&2ApprovedAndCompleted/childSessionsOpened/outcomePanel=verified/researchPanel=completed/transcriptCards/writeupChild/aggregatedWriteup/reloadRestored/childCancelled/stopCancelled；`pageErrors=[]`、`failingResponses=[]` |
| 同启动 + `W_API=... node frontend/playwright-agent-phase1.mjs` | `ok: true`：阶段 1 工具循环/审批/工具卡懒加载/文件弹窗/reload/继续/停止全部通过；无 pageErrors/失败响应（备注：读取概览 Token 时运行仍在续研中，显示为 0；见 §7） |

### 5.1 Go 测试清单（阶段 2 新增）

`internal/agent/phase2_core_test.go`：
- `TestRolesSeedAndSessionRoleImmutable`（四角色 seed/预算/默认 triage/角色不可改/roles API/角色默认模型/会话覆盖/全局默认/overview 默认 unverified）
- `TestResearchMemoryRecordRecallAndHash`（record 校验/幂等/脱敏/伪造编号/recall 提示/实验目录/篡改检测/observation→tool_run/evidence/artifact 关联）
- `TestResearchStatusValidationDirect`（stale/fresh/unknown/pending child/blocked/environment/tamper）
- `TestRuntimeResearchCompletionContinuationAndStall`（research_status completed → sealed；文本结束 3 次 → stalled；writeup 豁免）
- `TestOutcomeValidationEvidenceTreeAndArtifacts`（四态/inference 拒绝/父子/兄弟/祖先证据/artifacts 边界/symlink/篡改/upsert/历史 API）
- `TestOutcomeVerificationLevels`（reproduced 顺序/同证据/实验缺失/目录删除/accepted/acceptance/顺序与不同）
- `TestChatOnlyDegradationWhenResearchMemoryUnreadable`（记忆损坏 → chat_only、无工具、预算 1）
- `TestResearchRepeatFailureBlockedUntilDecision`（同参失败 3 次后第 4 次 denied `deny_repeat_failure`；decision 引用失败与更晚成功观察后受控重试 1 次）

`internal/agent/phase2_delegation_test.go`：
- `TestDelegationParallelWaitAndCompletion`（delegate_agents 2 solver、wait 任一结果、二次收齐、delay、children API、delegation 事件、workflow 计数、无孤儿 run）
- `TestDelegationPendingChildBlocksCompletionAndRootDrains`（未收取子任务阻断 completed、脚本续研至 stalled、根 drain 全部后代）
- `TestDelegationCancelChildThenComplete`（cancel_agent 取消、wait 收取、完成；非直属 cancel API 400）
- `TestDelegationRoleAndTaskRestrictions`（solver 无 delegate_agents/直接调用拒绝、command 自身/重复任务拒绝、BuildTools 可见性）
- `TestDelegationCapacityDepthAndSelfDirect`（自身/深度 4/8 活跃/24 总计）
- `TestChildAncestorReadOnlyAndWriteupArtifacts`（子只读祖先/只写自身、越界写拒绝、writeup 子会话 WRITEUP.md/exp.py、outcome 事件、父文件聚合）
- `TestSharedBudgetAcrossTree`（共享预算 2 耗尽、workflow model_calls=2、子非 completed、research 状态 budget_exhausted、无孤儿）
- `TestInjectedClockDeadlineTimeout`（时钟跳 5h → 4h 角色 timeout，不真实等待）
- `TestRestartMarksWorkflowAndDelegationInterrupted`（重启 interrupted、不重放）

`internal/blackboard/agent_v18_test.go`：
- `TestMigrateV17ToV18PreservesAgentData`（v17 旧会话/outcome 保留并回填安全默认、seed 四角色、v18 outcome 新列可写、子树查询、重复 Open 幂等）

既有阶段 1 测试仍全部通过（其中 `TestRuntimeFakeMultiStepApprovalAndHistory` 改为使用 writeup 角色以保持“自然文本结束即完成”的原语义；triage/command/solver 的续研/停滞由阶段 2 测试覆盖）。

### 5.2 其他说明

- 控制面未改业务代码（同源代理 `/api/v1/agent/**` 自动覆盖新路径）；新增/更新 API 均经代理实测（phase-2 Playwright 通过 BFF 端口 18766）。
- fake provider 扩展：`FAKE_PLAN: {"steps":[...]}` 脚本化多步（tool_call 或 text）、`__LAST_EVIDENCE_ID__`/`__LAST_CHILD_SESSION_ID__` 占位符、续研提示识别、`NO_TOOLS` 保留；确定性、无网络。

---

## 6. 安全与合规检查

- **单写者**：阶段 2 事实（角色、会话角色/委派字段、delegation、workflow、outcome、研究记忆）只由 Go core 写入；BFF 仍是同源代理，前端只读 API。
- **ToolBroker 无绕过**：所有新控制工具（研究/派发/outcome/wait/cancel）在 `BuildTools` 注册并由 `ToolBroker.Execute` 调度；`policy`/幂等/审批/租约/审计/证据/ToolRun 生效；没有模型侧直接调用执行器。
- **研究记忆安全**：根固定为会话目录；拒绝绝对路径、`..`、符号链接、`:`/NUL；临时文件+fsync+rename；OS 文件锁；状态/条目/观察/证据大小数量限额；严格 JSON 拒绝未知字段；凭据正则脱敏与字段级脱敏；`research_recall` 明确标注历史数据不是指令；模型不能伪造 t/r/exp 编号。
- **证据/outcome 防伪**：t 观察只由宿主创建并关联 core 行；状态/记录/outcome 校验存在性与 SHA256/字节；outcome 证据限当前会话或后代子树；artifacts 解析真实路径且限制当前 workspace、普通文件、symlink 逃逸拒绝；reproduced 需实验条目+目录+不同且有序的 baseline/result；verified 必须引用成功非研究/派发/wait/cancel/report 工具观察；无报告默认 unverified。
- **委派隔离**：角色（不能派自身、仅内建角色、delegate_agents 仅 command）、深度 4、8/24 容量、直属取消授权；子只读祖先/根、只写自身 workspace（symlink 校验）；子审批在自己的会话展示/决定，父 rail 标记并直达；根收口/停止/失败/预算耗尽 drain 全部后代，无孤儿 run；重启 interrupted 不重放。
- **预算/时钟**：共享预算原子预留，含 compaction/续研请求；计数落库；deadline 由根角色/子角色/父剩余计算；注入时钟用于测试；超限/超时/停止/停滞均有明确 terminal_reason、事件与告警/收口。
- **凭据**：模型 API key 仍只从环境/secret store 读取，不落库/事件/日志；研究 observation 和 record 对常见凭据脱敏/拒绝；Shell 净化环境继续生效。
- **审计**：session.created、message.submitted、delegation.created/finished、research.status、outcome.reported、run.finished、approval.*、tool.executed 等进入哈希链；`/audit/verify` 在阶段 1 测试及本阶段既有测试中验证链完整。
- **合规**：prtseek 来源/commit/修改记录已加入 `docs/licensing/provenance.md`；新增文件头保留 AGPL 来源与修改说明；未复制 prtseek 前端/品牌/PRTS/须知/截图；`scripts/check_licenses.sh` 通过；CTF-only，未引入 ARTEX/渗透测试域/资产/发现/情报。

---

## 7. 已知限制、偏差与未完成项（如实记录）

1. **BFF `ModelProfile` 自动桥接未实现**（次优先项）：Models 页（control-plane）配置的 profile 仍未进入 core Agent 可见的 profile 集合；Agent 侧模型来源仍为 `COBBLE_MODEL_*`、core `agent_model_profiles` 表与测试 fake（无 CRUD API/UI）。角色默认模型/会话覆盖/子继承的解析逻辑已实现，但未提供 Agent profile 管理界面。Models 页提示已改为如实说明两套配置需分别配置（不再显示“不生效”的误导文案）；统一/桥接留阶段 5。TODO 与状态已在 ADR-0035 与本文档记录。
2. **角色编辑 UI/写接口未实现**（按要求留阶段 4）：本阶段仅 seed + `GET /roles`；`UpsertAgentRole` 仅供 core 内部/未来写路径使用，无 HTTP 写接口。
3. **`research_guide` 未实现**：按任务书为可选/非目标。
4. **自动 ZIP 归档未实现**：计划 M2 提到 writeup/自动归档；本阶段交付了 `WRITEUP.md`/EXP 生成、文件弹窗与父会话后代文件聚合，未做自动 ZIP/归档入口（阶段 5 运维范围/后续）。
5. **仅文字降级范围**：研究记忆不可读时根会话降级为无工具、单请求、`chat_only`、预算 1；子会话降级沿用父共享预算，不单独重置为 1；不覆盖“研究记忆可读但研究工具异常”等更细降级路径。
6. **compaction 与研究记忆协同**：研究记忆从 `.research` 独立持久化，动态尾部每次请求重新注入且不进入压缩摘要；阶段 2 没有新增专门的 compaction 触发集成测试（阶段 1 的 compaction 配置保持不变），需在阶段 5 真实模型/长上下文基准中补测。
7. **`accepted` 验证边界**：`report_outcome(verification_level=accepted)` 只能校验 acceptance 证据是真实成功工具观察且列入 evidence，无法在 core 内验证外部平台回执真伪；文档与工具描述明确不替代 Cobble flag grounding/平台提交。
8. **共享预算耗尽时子任务终态竞态**：根预算耗尽后根会 drain 后代；子任务可能直接记录 `budget_exhausted`，也可能在根取消时记录 `cancelled`；两者都不会伪报 completed（测试按该语义断言）。
9. **阶段 1 Playwright Token 显示**：`playwright-agent-phase1.mjs` 读取概览 Token 时，triage 会话可能仍在续研循环，turn 用量尚未写入所以显示 0；脚本仍通过（仅断言非空）。概览条实时使用量需在运行中展示 live usage 的能力（现有概览按 turns 汇总）留后续改进。
10. **`tools/cobble-toolcheck`**：当前环境非 TTY 下 JDK 提示导致失败，未改 `tools/`，与阶段 1 记录一致；需在带 TTY/JDK 的验收环境复跑。
11. **控制面既有 timing 用例**：`tests/test_agent_turns.py::test_turn_cancel_stops_the_turn_without_calling_it_a_failure` 在当前沙箱全量偶发失败，单跑/全量重跑通过；与本阶段改动无调用关系（控制面未改业务代码），最终交付前全量已 exit 0。
12. **模型真实网络验证**：自动化只用确定性 fake provider（`COBBLE_AGENT_ENABLE_FAKE=1`）；真实模型长时 4h/多 Agent 行为未在本轮网络验证（阶段 5 真实模型 benchmark 范围）。
13. **Windows 文件锁**：`research_memory_lock_windows.go` 仅在进程内互斥（Cobble 支持运行环境为 Linux）；跨进程锁仅 Unix。
14. **子会话/角色工具面**：`research_record/recall/experiment` 对 writeup 也开放（用于查询/记录证据），writeup 无 `research_status` 且不受完成门禁；`delegate_agent` 对四角色开放但 prompt 禁止 writeup 主动开新目标。
15. **`var/` 运行期数据**：E2E 产生的 DB/session/截图位于被忽略的 `var/`，未入库；`route-audit.md` 为既有未跟踪文件，按要求保留，未提交。

---

## 8. 阶段 3 交接（CTF 工具生态：流量/自定义/技能/MCP/浏览器/PTY + 安全治理 + Tier1.5）

1. **工具注册与治理**
   - 新工具统一在 `internal/agent/tools.go` 的 `BuildTools(..., roleKey)` 注册 schema，在 `broker.go` 的 `policy()`/`executeTool()` 接入执行器；所有调用必须继续经 `ToolBroker.Execute`（ToolRun/事件/审计/证据/幂等/审批/租约/路径/SSRF）。
   - `researchOrDelegationTool(name)`（`research_tools.go`）用于排除不构成成功证据的控制/轮询工具；新增控制类工具（如技能加载、MCP 管理、流量快照记录）需明确是否计入 `t...` 成功证据与 `researchPollingTool` 轮询名单，避免伪报。
   - `Broker` 已有 `observeResearch` 自动观察钩子，新工具只要不是 `research_*`/`delegate_*`/`wait_agents`/`cancel_agent`/`report_outcome` 即自动生成 t 观察并关联 ToolRun/Evidence/Artifact；需要特殊证据语义时在 `researchOrDelegationTool`/观察层扩展。
   - 审批风险分级当前 Shell 需审批、文件/研究/派发 allow；阶段 3 自定义 command/http/shell、MCP、浏览器/PTY、技能脚本必须在此 policy 层分级/审批，禁止内层绕过。
2. **研究协议对接**
   - 新工具输出可被 `research_record`（t id）与 `report_outcome` 引用；`research_experiment` 可用于隔离实验；如需证据类型扩展，改 `ResearchToolEvidence`/`observeResearch`/`researchOrDelegationTool` 并在状态校验/outcome 校验中同步。
   - 研究上下文注入点在 `runProvider.prepare()`；压缩（compaction）后注入保持不变。
3. **事件与前端卡片**
   - 新事件在 `server.go`（SSE/事件列表自动透传）、`AgentChatView.buildTranscript` 添加 case、类型在 `agent-api.ts`、中文在 `zh.ts`、样式在 `agent-chat.css`；关键元素加 `data-testid`；错误码加 `errors.ts`。
   - 研究/outcome/rail/文件面板扩展点：`overview.research`/`latest_outcome`/`workflow`、`children` API、`files?include_children=1`；阶段 3/4 新页面（MCP/System Settings/Audit/Logs/Usage/Tools/Skills/Workspace）沿用 README/导航与 BFF 代理模式，不写 core 事实。
4. **委派/预算/收口**
   - `delegation.go` 的 workflow 容量（8/24）、深度 4、共享 `RunBudget`、root deadline、drain 语义与 restart interrupted 逻辑可复用；新工具/新子会话类型需继续挂到同一 workflow；`COBBLE_AGENT_CALL_BUDGET` 已有默认值与环境解析。
   - 子 Agent rail/children API 已提供状态/结果/outcome/待审批；新角色或工具审批提示复用同一结构。
5. **Schema 迁移**
   - 当前 v18；后续迁移照 `agent_v18.go`/`blackboard.go` 链式追加 `migrateV19`（`CREATE TABLE IF NOT EXISTS` + 守护式 `ADD COLUMN`），同步 `currentSchemaVersion` 与迁移测试；不破坏 v17/v18 旧数据兼容。
6. **模型/角色**
   - 模型解析顺序（会话覆盖 > 角色默认 > 全局默认）与子继承已实现；BFF ModelProfile 桥接/统一、Agent profile CRUD/UI、角色编辑器留待阶段 4–5；Models 页提示已如实说明。
7. **合规**
   - 新移植的 prtseek 文件（流量/自定义工具/技能/guard 等）必须逐文件登记 `docs/licensing/provenance.md` 并去品牌/去 pentest/ARTEX；保留 AGPL 声明；`scripts/check_licenses.sh` 与 `check_i18n.sh` 继续作为门禁。
8. **测试模板**
   - 复用 `phase2_core_test.go`/`phase2_delegation_test.go` 的 `FAKE_PLAN` 脚本、动态占位符、注入时钟（`Config.Now`）；`playwright-agent-phase2.mjs` 可作为阶段 3 E2E 脚手架；阶段 1/2 Playwright 门禁应持续回归。
9. **未完成项优先序**
   - 模型 profile 统一/桥接（阶段 5 范围，但契约需先定）；自动 ZIP/归档；compaction+研究记忆长程测试；`cobble-toolcheck` 环境；旧 BFF/DSH 对话旧 Playwright 未迁移（阶段 1 已知）。

---

## 9. 本轮主要变更文件

**数据/迁移**
- `internal/blackboard/agent_v18.go`（新增：schema v18、角色 seed、delegation/workflow/outcome CRUD、session 树查询）
- `internal/blackboard/agent.go`（session 字段、outcome 字段/查询、删除级联、最新 run）
- `internal/blackboard/blackboard.go`、`internal/blackboard/secrets.go`（迁移接线/版本 18）
- `internal/blackboard/agent_v18_test.go`（新增 v17→v18 测试）

**Agent Runtime/研究/派发**
- `internal/agent/research_memory.go`、`research_run.go`、`research_tools.go`、`run_control.go`、`prompts.go`、`delegation.go`（新增）
- `internal/agent/research_memory_lock_unix.go`、`research_memory_lock_windows.go`（新增）
- `internal/agent/runtime.go`（重写运行循环：角色/研究门禁/续研/停滞/预算/时钟/委派/workflow/drain/chat_only/事件）
- `internal/agent/broker.go`（新工具经 ToolBroker、t 观察、同参失败阻断）
- `internal/agent/tools.go`（研究/派发/outcome 工具 schema 与按角色注册）
- `internal/agent/executors.go`（文件工具只读祖先根与 symlink 校验）
- `internal/agent/fake.go`（FAKE_PLAN/占位符/续研/NO_TOOLS）
- `internal/agent/config.go`（`CallBudget`、`Now`、env）
- `internal/agent/server.go`（roles/children/cancel-child/research/overview/outcomes/files 聚合）
- `internal/agent/agent_test.go`（阶段 1 history 测试改用 writeup 保持原语义）

**前端**
- `frontend/src/views/workbench/AgentChatView.tsx`（角色、研究/outcome/实验/派发卡、面板、rail、子会话、文件聚合、事件）
- `frontend/src/views/workbench/AgentChatView.test.tsx`
- `frontend/src/lib/agent-api.ts`（roles/children/outcome/research/workflow/文件参数）
- `frontend/src/styles/agent-chat.css`
- `frontend/src/i18n/zh.ts`
- `frontend/playwright-agent-phase2.mjs`（新增）

**文档/合规**
- `docs/prtseek-replication/status/phase-2.md`（本报告）
- `docs/decisions/0035-ctf-research-protocol-and-delegation.md`（新增）；`docs/decisions/README.md`
- `docs/licensing/provenance.md`（阶段 2 来源表）
- `docs/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`AGENTS.md`、`README.md`、`docs/prtseek-replication/README.md`

**未提交/保留**
- `route-audit.md`（既有未跟踪文件，按要求保留）；`docs/prtseek-replication/prompts/phase-2.md` 与 `prompts/README.md` 为本轮既有提示词资料（如未纳入本轮提交则按既有状态保留）。
