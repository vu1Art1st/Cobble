# 阶段 2 提示词（P2 / M2）：CTF 研究协议 + 四角色 + 多 Agent 派发 + Outcome/Writeup

> 使用方式：将下面代码块中的全部内容作为本轮开发任务发给编码 Agent。本轮只做“阶段 2 / 共 5 阶段”。
> 基线：阶段 1 已完成（见 `docs/prtseek-replication/status/phase-1.md`，分支 `feat/prtseek-phase1`）；本阶段从该分支继续，在 `feat/prtseek-phase2` 分支开发。

```text
【阶段 2 / 共 5 阶段】Cobble × prtseek 复刻：CTF 研究协议 + 四角色 + 多 Agent 派发 + Outcome/Writeup
（对应最终计划 P2 / M2；本轮只做阶段 2，不要提前做阶段 3–5）

你是本轮（阶段 2）的 lead engineer / 全栈开发负责人。工作目录：/home/kali/Desktop/Cobble。
阶段 1 已完成：原生 norma Agent Runtime、core 单写者、ToolBroker 统一、会话/事件/证据/审批/审计、对话工作台垂直切片。
本阶段目标：在阶段 1 的 Agent Runtime 之上，交付完整的“CTF 连续研究 + 四角色协作 + 多 Agent 派发 + 证据收口 + WriteUP”能力与对应工作台体验（前后端一起交付）。

一、开工前必读
1. `AGENTS.md`、`docs/README.md`、`docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`（阶段 2 = P2/M2）、`03-gap-matrix.md`（AR/RP/PF 的 P0/P1 项）、`03a-ui-ux-parity.md`、`03b-acceptance-checklist.md`。
2. **阶段 1 交接**：`docs/prtseek-replication/status/phase-1.md`（尤其 §4 数据/API/事件、§7 已知限制、§8 阶段 2 交接）；`docs/decisions/0034-native-agent-runtime-and-toolbroker.md`；`docs/licensing/provenance.md`。
3. 现有代码：`internal/agent/`（`runtime.go`、`broker.go`、`tools.go`、`executors.go`、`provider.go`、`server.go`、`fake.go`、`agent_test.go`）、`internal/blackboard/agent.go`、`cmd/cobble/`、`frontend/src/views/workbench/AgentChatView.tsx`、`frontend/src/lib/agent-api.ts`、`control-plane/src/cobble/api/routers/agent_runtime.py`。
4. 参考实现（只读）：`var/ref/prtseek/` 的 `agent/ctf.go`、`agent/ctf_research.go`、`agent/research_memory.go`、`agent/research_runtime.go`、`agent/research_progress.go`、`agent/run_budget.go`、`server/ctf_execution.go`、`server/ctf_outcome.go`、`server/agent_workflows.go` 及对应前端 `web/src/components/{transcript,conversation-overview}.tsx`、`web/src/app/(main)/chat/page.tsx`。
   AGPL-3.0 已接受：可移植/改写这些 prtseek 原创 CTF 逻辑/提示词/组件，但必须：去品牌、去 pentest/ARTEX 域、按 Cobble core 单写者/ToolBroker/事件模型重构、在 `docs/licensing/provenance.md` 登记来源/修改，并保留 AGPL 声明。
5. **用户给出的阶段 2 交接要点**（已与阶段 1 代码核对，必须利用）：
   - 数据：`agent_sessions/turns/runs/messages/events/tool_runs/evidence/approvals/leases/outcomes/audit` 已就绪；`agent_outcomes` 等由阶段 2 写入；`agent_events` 可扩展 `research.*` / `delegation.*` / `outcome.*`。
   - 扩展点：`runtime.go` 的 `executeRun`（研究控制器/派发/收尾唯一入口）；`ToolBroker.policy/executeTool/BuildTools`（新工具自动继承治理/审批/审计/证据）；`ProviderFor/ModelProfiles`（BFF ModelProfile 桥接）；`AgentChatView.buildTranscript`（新事件卡片）；条件子 Agent 右栏已按 `delegation.*` 检测预留。
   - 测试：fake provider 支持 `TOOL_CALL: {"name":"...","input":{...}}` 指令与 `NO_TOOLS`，可直接用于阶段 2 研究协议/派发/outcome 的确定性回归（必要时可扩展，但保持确定性、无网络）。

二、前提与边界（不可擅改）
- AGPL-3.0 + norma v0.4.3（AGPL 可用）；core 是唯一写入者；所有模型可调用工具（包括 research/delegate/outcome 等控制工具）都必须经 `BuildTools` → `ToolBroker` 治理（至少 ToolRun/事件/审计；审批按风险策略），禁止在模型侧直接绕过 ToolBroker 执行。
- 仅 CTF-only Tier 1；不做渗透测试/ARTEX 遗产（tasks 探索图、findings/cases/retests、资产/公司/情报、Repeater/ScopeSentry、旧归档/个人后台）；不复制品牌/PRTS/须知/第三方截图。
- 保留阶段 1 的 Contest Auto、既有页面、审批/审计/证据/路径/SSRF/密钥约束；不得回归。
- 新增/变更架构（研究存储、委派树、共享预算、outcome schema、模型 profile 桥接）如超出 ADR-0034，追加 ADR-0035 或 ADR-0034 附录，并同步 `AGENTS.md`/`docs/ARCHITECTURE_REALIGNMENT.md`/`docs/decisions/README.md`。

三、阶段 2 交付物（必须真实实现/测试/证据；未完成项必须显式记录，不得假实现）

A. 数据与角色（core schema v18，增量迁移、旧数据兼容/可回滚）
1. `agent_sessions` 扩展：`agent_key`（角色，默认 `triage`；创建后不可变）、`parent_session_id`、`root_session_id`、`depth`（根=0）；旧会话迁移默认值安全。
2. 新增 `agent_roles`（key/name/description/system_prompt/run_seconds/max_turns/default_model_profile_id/enabled/内置标记等）并 seed 四个内置 CTF 角色：`triage`、`command`、`solver`、`writeup`；默认入口 `triage`；triage/command/solver 默认 4h（14400s），writeup 默认 30min（1800s）；角色编辑 UI 留阶段 4（本阶段只读 seed + API 可列；如提供写接口须有单写者/版本/审计）。
3. `agent_outcomes` 扩展（或等价新表，保持旧 `GET /outcomes` 兼容）：保存最近/历史 outcome：`state`(unverified|partial|blocked|verified)、`verification_level`(inference|observed|reproduced|accepted)、`summary`、`criterion`、`verification`、证据引用（自己或后代会话）、`artifacts`（当前会话 workspace 内产物）、`experiment_id`、`baseline_evidence`/`result_evidence`/`acceptance_evidence`、`run_id`/`turn_id`、时间戳；`overview` 返回最新 outcome。
4. 研究记忆持久化：推荐 `var/data/sessions/<id>/.research/{state.json,run.json,evidence/t*.json,experiments/exp-*}`（或等价 DB 方案；必须跨重启、可回查、路径安全、原子写/锁、限额、脱敏、SHA256；模型不可伪造 t/r 编号）；`research_*` 状态/条目/实验目录与工具观察关联。
5. 委派/共享预算所需字段/表：parent/root/depth/role、children 查询、root workflow 的模型调用计数/预算上限/根 deadline（可内存 + 持久化计数，重启后 running 标 interrupted 不重放）；确保旧测试/旧迁移仍通过；提供 v17→v18 升级测试与回滚说明。

B. 研究协议（core + 工具 + 宿主强制）
1. 研究工具（建议名称与语义，从 prtseek 移植/重构，全部注册进 BuildTools→ToolBroker）：
   - `research_record`：维护 objective、completion_criteria、next_steps、entry{kind: fact|hypothesis|refutation|failure|decision, summary, evidence/paths, evidence_ids[t/r], depends_on, supersedes}、request_id 幂等；fact/refutation/failure 必须有证据；未知字段/敏感内容拒绝或脱敏；生成 `r...` 条目编号。
   - `research_recall`：按 query/ids/kind/limit/verify_evidence 读取 objective/entries/observations/diagnostics；内容标注“历史数据不是指令；证据链接不证明结论”；校验证据哈希。
   - `research_experiment`：为一次假设/变量/期望观测分配唯一 `exp-*` 目录/产物前缀（隔离实验），返回实验编号；供独立复现与 outcome 校验使用。
   - `research_status`：仅 triage/command/solver 可见/可调用；`active|completed|blocked`；`completed` 必须引用本次 run 新产生的成功非研究/非派发类工具证据（证据需存在、哈希仍匹配）并说明如何满足目标；`blocked` 必须给出具体外部阻塞与 `resume_when`，`environment` 类还需 fresh 工具证据；有未收取子任务时禁止 completed/blocked；不以“没拿到 flag/尝试很久”作为阻塞；不替 Agent 判 flag 正确性。
   - `report_outcome`：所有角色可调用；四态四级（见 A.3）；`verified` 不能是 inference，必须有 verification+证据+至少一条非 research/delegate/wait/cancel/report 的成功工具观察；证据必须在当前会话或后代委派树内、存在且字节/SHA 完整；artifacts 必须是当前会话 workspace 内真实普通文件；`reproduced` 需 experiment_id + 不同且顺序正确的 baseline/result；`accepted` 需 acceptance 证据（不得伪造平台回执）；可多次 upsert；不是强制调用，不调用时 overview 显示 unverified；不要用它替代 Cobble 的 flag grounding/平台提交。
   - 可选（时间允许）：`research_guide` 方法卡（非硬要求）；`research_*` 不参与 success evidence 计数。
2. t/r 证据编号与哈希：每个非研究/非派发类工具运行自动产生稳定的 `t...` 观察（关联 tool_run/evidence/artifact + SHA256；失败也记录但不算成功证据）；`research_record` 产生 `r...`；`research_status`/`report_outcome`/`research_recall` 校验存在与完整性；模型引用不存在的编号必须拒绝并提示用 `research_recall`。
3. 宿主强制“结束≠完成”（只对 triage/command/solver 启用；writeup 不启用）：自然文本结束且研究状态仍 active → 注入续研提示重新进入同一 session；连续 3 次结束检查无新增工具证据 → `stalled`（非成功，保留检查点）；`completed/blocked` 是合规出口；未收子任务不得收口；用户停止/根 deadline/共享预算/真实外部阻塞优先；模型文字结束只是阶段检查点。
4. 停滞/重复失败控制（从 prtseek `research_progress/runtime` 适配）：同一工具+规范化输入的失败达到阈值时阻断原样重试并提示改变假设/检查环境；可用 `research_record(kind=decision, evidence_ids=[失败观察, 新成功观察])` 受控解锁；重复结果/阶段检查点提示；轮询类工具（wait_agents 等）不计新证据；只提示/有限阻断，不额外调模型。
5. 研究上下文注入与压缩协同：每次真实模型请求（compaction 之后、且非压缩摘要请求）把有界的 `ContextSummary`（≤约14KB，按 fact/failure-refutation/hypothesis/decision 保留席位）与当前 run 状态注入动态尾部，保持静态 system/前缀稳定；压缩不得压掉研究记忆；重启/恢复后从 `.research` 恢复。
6. 预算/时钟：根会话单一 deadline = 根角色 `run_seconds`（默认 4h/30m）；子会话 deadline = min(父剩余, 子角色 run_seconds)；整棵委派树共享逻辑模型调用预算（默认 200，环境变量可配 1–100000，建议 `COBBLE_AGENT_CALL_BUDGET`；含 compaction/续研请求；底层传输重试另计）；超限/超时/停止/停滞均有明确 `terminal_reason`/事件/收口语义；为测试提供可注入时钟（如 Engine clock/test hook 或 env），模拟 3h/4h 不得真等待。
7. 仅文字降级（低优先/可后置）：研究记忆不可读时不让会话整体失败；降级为无工具文本回复、状态 `chat_only`、调用预算 1；不能伪造研究状态；如时间不足写入状态文档。

C. 四角色与多 Agent 派发
1. 角色 prompt（AGPL 移植/改写 prtseek `agent/ctf.go` + 方法卡 + 研究协议，去品牌/去 pentest）：triage 入口/材料盘点；command 编排/派发 solver/收敛/交 writeup；solver 执行子任务/证据/产物；writeup 只整理真实证据产出 `WRITEUP.md` + EXP 脚本（不主动新目标、不伪造成功）；固定追加角色协作/证据优先级/方法卡，不能被 DB 自定义 prompt 覆盖掉。角色默认预算与工具可见性按 A.2/B 实现。
2. 委派工具（注册进 ToolBroker；父/子会话共享根 workflow）：
   - `delegate_agent`：同步派给另一角色（不能派自己；默认四角色内）；等待子会话终态返回子会话 ID/状态/结果/outcome；失败/超时标错误。
   - `delegate_agents`：仅 `command` 可用；异步 1–6 个互异 `solver` 任务（任务非空、≤64KB）；立即返回子会话编号列表 + next=wait_agents；容量限制：同时活跃 ≤8、总计 ≤24、深度 ≤4（根 depth=0；depth>=4 拒绝）。
   - `wait_agents`：可选 ids；等待 1–30s（默认 20s，任一结果到达即返回）；返回各子任务状态/结果/outcome；标记结果已收取（delivered）。
   - `cancel_agent`：只可取消直属子任务及其后代；取消后可用 wait 收取终态；不得越权取消非授权会话。
   - 子会话：独立 `agent_sessions`（parent/root/depth/role）、独立 transcript/workspace/research/events/approvals；继承父有效模型 profile/思考强度（如有）/响应语言（如有）/根 deadline；可**只读**访问祖先/根会话的 uploads/workspace/evidence（写只能写自己 workspace）；父可引用后代证据（outcome/tree），子不能引用祖先证据；子会话可出现在父的委派 rail/子会话列表并可打开。
   - 收口与取消：父 `research_status`/Stop 完成检查在存在运行中或未收取子任务时阻止收口；根回合结束/停止/失败/预算耗尽时必须取消并等待（drain）所有后代，不得留孤儿 run；重启把 running 标记 interrupted，不自动重放；子审批（如 Shell 审批）在子会话展示/决策，父 rail 必须标出等待审批并提供直达链接，避免子任务卡在不可见审批；父可取消子任务。
   - 共享预算按整个根委派树计数；子任务耗尽共享预算/子 deadline 时终态明确，不伪报 completed。
3. 模型与角色绑定（最小统一，不做阶段 5 的池/故障转移）：根会话有效模型 = 会话覆盖 > 角色默认 profile > 全局默认；子会话继承父有效模型；`ModelProfiles/ProviderFor` 支持角色默认与会话覆盖；桥接现有 BFF ModelProfile（至少让 Models 页创建/编辑的 profile 可供 Agent 选择，或把 Agent profile 管理统一到单一来源；密钥只写、secret store/env、不落 core 明文/日志；Models 页对 Agent 不再显示“不生效”的误导提示，若未完全统一须显式说明并写入状态）。

D. 前端（prtseek 风格持续研究/多 Agent 体验；非阶段 4 全量像素）
1. 角色入口：新建会话草稿/会话头部增加角色选择（4 角色，显示名称/说明/默认预算；默认 triage；创建后不可改）；会话列表/子会话显示角色与状态；模型选择保留；切换角色不破坏现有发送/附件/模型逻辑。
2. 转录扩展（修改 `AgentChatView.buildTranscript`）：处理 `research.*`、`delegation.*`、`outcome.*` 事件；至少可视化：研究状态（active/completed/blocked/stalled/预算/超时等）、停滞/续研提示、实验创建、outcome 卡（状态/验证等级/验收条件/验证说明/证据引用/产物）、错误/取消；`research_record/recall` 可收敛到“研究记录”详情/概览而非每条刷屏（但用户必须能查到最新目标/验收/下一步/失败路线/证据）。
3. 子 Agent rail 实装（已有 `delegation.*` 条件检测）：显示子会话卡片：角色、状态、任务/标题、outcome、最近活动、待审批提示；运行中默认展开；点击打开子会话（支持 `#conversations/<childId>` 或等价路由并恢复）；子会话内可审批/停止/查看文件；父 rail 实时更新（轮询/事件）；子会话可返回父会话；不出现死链/假按钮。
4. 概览条/面板扩展：角色、运行/执行状态、目标/outcome 状态、本轮耗时、Token/缓存、共享调用预算 used/limit、活跃子任务数、待审批数、结束原因；目标报告详情（criterion/verification/verification_level/evidence/artifacts）；会话文件可找到 WriteUP/EXP/实验产物（至少通过子会话/rail 可达；建议父会话文件/概览聚合后代产物以便发现）。
5. WriteUP：writeup 角色可被直接选择或由 command/其他角色 `delegate_agent` 派发；可只读读取父/根材料/证据，在自身 workspace 生成 `WRITEUP.md` 与匹配题型的 EXP（如 exp.py）；产物出现在会话文件；不得伪造成功/flag；未验证时明确写“未完成/未验证”。
6. 错误/取消/恢复/空态/加载态保持阶段 1 标准；所有新中文进 `zh.ts`、错误码进 `errors.ts`、关键元素 `data-testid`；Cobble 品牌/视觉延续（不复制 PRTS 素材）；阶段 2 不要求完整像素/移动端/管理页（阶段 4）。

E. 测试、门禁、文档与合规
1. 确定性测试（fake provider；必要时扩展 fake 以脚本化多步 research/派发/outcome；支持现有 `TOOL_CALL`/`NO_TOOLS`；可注入时钟，禁止真等 3h）：
   - 研究：research_record/recall/experiment 校验/幂等/脱敏/限额/t-r 编号/hash；research_status completed 无 fresh 证据/证据篡改/未收子任务/阻塞校验；自然结束续研、3 次无新证据 stalled、writeup 豁免；共享预算/根 deadline/子 deadline/超时/取消；仅文字降级（若做）。
   - 多 Agent：delegate_agent 同步、delegate_agents 1–6 异步、wait 任一结果即返回、cancel 子树、容量 8/24、深度 4、角色限制、非法任务、未收取子任务阻断收口、停止/根结束 drain 所有子任务、重启 interrupted 不重放、子只读祖先/只写自己、子审批可见/可决策（至少 API/事件层）、共享预算跨子计数。
   - Outcome：verified/partial/blocked/unverified 与 4 级；缺证据/假证据/哈希失配/跨树/祖先引用/artifacts 越界/不存在/复现顺序错/实验目录缺失/无 success 工具观察等拒绝；父子证据规则；upsert/overview。
   - 角色/模型：seed 4 角色/预算/默认 triage/创建后不可改；角色默认模型/会话覆盖/子继承；BFF ModelProfile 桥接（若做）；v17→v18 迁移与旧数据兼容。
2. 端到端/Playwright（fake provider）：新建→选角色（triage/command）→研究记录/状态卡→command 派发 2 个 solver→rail 出现→打开子会话→子工具/审批（必要时）→wait/结果→父 outcome 引用子证据→writeup 产出文件→取消/停止/刷新恢复；验证无 pageerror/失败 API/死链。
3. 门禁：`tools/bin/go vet ./...`、`tools/bin/go test -count=1 ./...`、`./start.sh build`（bash+zsh）、`./start.sh status`、control-plane pytest/mypy（若改 BFF）、前端 typecheck/vitest/build、`bash scripts/check_i18n.sh`、`bash scripts/check_licenses.sh`、阶段 1 `playwright-agent-phase1.mjs`、`m0_test.sh`/既有回归；全部真实输出；环境限制逐项说明。
4. 文档：`docs/prtseek-replication/status/phase-2.md`（实现/部分/未实现、schema v18/API/事件/工具、研究协议/派发/outcome 语义、测试结果、安全/合规、偏差、阶段 3 交接）；更新 `docs/licensing/provenance.md`（移植的 prtseek 研究/派发/outcome/prompt/UI 文件与修改）、`README.md`、`AGENTS.md`/`docs/README.md`（新 ADR/状态/路由）；登记阶段 2 状态文档。
5. Git：从 `feat/prtseek-phase1` 切 `feat/prtseek-phase2`；小步提交，不 push/不改远端；保留未跟踪 `route-audit.md`；不提交 `var/`、构建产物、凭据、第三方截图；结束前 `git status --porcelain` 核对。

四、优先级（如单轮时间受限；不得跳过硬门）
- 必须优先：schema v18/四角色 seed+创建选择 → t/r 证据+研究记忆 → research_record/recall/status（续研/停滞/完成校验）→ report_outcome 校验 → delegate_agent(s)/wait/cancel/共享预算/收口 → 前端角色/rail/研究/outcome → 确定性测试/Playwright/状态报告。
- 次优先：research_experiment + reproduced 校验、同参失败阻断/受控重试、writeup 完整 EXP 流、BFF ModelProfile 统一、研究记录详情面板、仅文字降级；不得用假实现替代未完成项，必须在 `phase-2.md` 标注。
- 不可跳过：core 单写者、ToolBroker 统一（新工具无绕过）、研究协议伪报/证据校验、父子证据/隔离、共享预算/deadline/drain、审计/审批、AGPL 来源/品牌合规、测试真实输出。

五、本轮明确不做（Non-Goals）
- 阶段 3：流量录制/traffic_*、自定义工具、技能正文/脚本、MCP 管理/执行、WebSearch、浏览器/Playwright、PTY、worker 22 工具/device/frida/jadx 接入。
- 阶段 4：像素级全量/完整 Agents 编辑器/LLM 池/Login/Setup/认证/主题/开机/更新/品牌条款终稿。
- 阶段 5：provider 池/故障转移/熔断/重试策略/前缀缓存/完整 CI/真实模型基准/发布。
- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、通知、调度、个人后台；品牌/PRTS/须知/第三方截图复制；DSH 作为内核；fork prtseek；`research_guide`/`noa` 非目标。
- 不得把“研究记录/派发/outcome”做成仅 API 无 UI、仅 UI 假数据、或仅测试替身；未完成项如实记录。

六、完成定义（DoD）与验收
- 在工作台可选择 4 角色；triage/command/solver 具备 4h 预算（可配/测试用模拟时钟）与自动续研/停滞/完成门禁；writeup 30min 且可产出 `WRITEUP.md`+EXP；自然文本结束不会把 active 研究误判 completed；连续 3 次无新证据判 stalled。
- command 可派发 1–6 个 solver（异步）或同步派其他角色；wait/cancel 可用；父在子未收/未完成时不能 completed；根结束/停止会取消并 drain 子任务；子会话独立且可只读父材料、写自己 workspace；共享调用预算/根 deadline 生效；无孤儿 run。
- `research_record/recall/experiment/status` 与 `report_outcome` 全链路可用，t/r 证据编号/hash 可回查；伪报、证据篡改、越界产物、错误复现顺序、祖先证据引用等被拒绝；outcome 在 UI/overview 可见；writeup 文件可发现。
- 前端：角色选择/会话角色、research 状态/停滞/续研、outcome 卡、子 Agent rail/子会话/tab 切换、待审批提示、概览预算/子任务/outcome、文件入口；空/加载/错误/取消/恢复；无死链/假按钮；中文/data-testid/i18n 通过；阶段 1 对话/审批/文件/停止不回归。
- 测试/门禁真实通过；`docs/prtseek-replication/status/phase-2.md` 完整；来源/品牌/AGPL 合规；Git 干净可审计。

七、交付后的交接
- 本轮只交付阶段 2。完成后把 `docs/prtseek-replication/status/phase-2.md`、主要 diff/文件、schema/API/事件/工具变化、测试结果、未完成项/偏差、阶段 3 接入点（工具注册/ToolBroker/事件/UI 卡片/技能/流量/自定义工具/MCP 等）整理在最终答复中。
- 阶段 3 提示词将在本轮交付后另行生成（CTF 工具生态：流量/自定义/技能/MCP/浏览器/PTY + 安全治理 + Tier1.5 使能页）；本阶段只留扩展点，不提前实现阶段 3。
```
