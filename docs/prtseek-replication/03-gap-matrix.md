# 03 · Cobble vs prtseek 能力差距矩阵

> 基线：prtseek `v2.1.0`（commit `5871f19`，含 `norma v0.4.3`） vs Cobble `codex/frontend-phase5` HEAD `f2c1e3d`。
> 口径：**只看真实可感知/可执行能力**，不把“仅有文档/骨架/测试替身/未接 UI 的后端”当作已具备。证据主要来自 `01-prtseek-decomposition.md`、`02-cobble-baseline.md` 与 `05-evidence-index.md`；原始草稿在 `var/analysis/`。

## 0. 状态图例与读法

| 标记 | 含义 |
|---|---|
| **对等** | 两边都有真实用户可用能力，质量/覆盖接近；实现可不同 |
| **部分** | Cobble 有真实实现或页面/API，但缺关键子能力、未接当前主路径、或明显弱于 prtseek |
| **缺失** | Cobble 没有可用的对应能力；或只有未接线骨架/测试替身 |
| **领先** | Cobble 有 prtseek 没有或明显更强的能力；**必须保留，不应为复刻而丢失** |
| **休眠** | prtseek 代码/API 存在，但当前 UI/主路径不可达；不计入“像素级页面”缺口，列为可选 Tier 2/3 |
| **决策** | 涉及许可证、架构边界或安全模型的取舍，需要先拍板 |

**优先级**：`P0` = 不做就没有“可实战的交互式 CTF Agent”；`P1` = 能力对等/体验关键；`P2` = 完整度/治理；`P3` = 长尾/可选。

**一句话结论**：Cobble 不是缺几个按钮，而是缺 **① 原生可执行工具的长时研究 Agent 内核；② 四角色/多 Agent 派发与共享预算；③ 研究协议/证据收口；④ 宽工具面（Shell/Web/流量/自定义/MCP/技能）；⑤ 执行轨迹 UX**。同时 Cobble 在 **平台自动化解题、grounding、工具治理/审计、资源隔离、离线工具链、模型分层治理** 上明显领先，应作为“第二引擎”保留。

---

## 1. A · 交互与 Agent 运行时（AR）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| AR-01 | 会话式多轮交互（会话/消息/持久化） | 四角色会话、活动流、续聊、工作目录隔离（`conversations.go:473-568,635-790`；`chat.go:163-303`） | 有 sessions/turns/messages 与 12 路由会话页；但 turn 只触发 DSH 文本，无工具、无步骤流；DSH 默认关（`sessions.ts:23`；`agent_turn.py:173-245`；`app.yaml:68-77`） | **部分** | P0 | 把会话主路径切到可执行工具的 Agent Runtime；保留会话/历史/模型覆盖 UI |
| AR-02 | 原生工具调用循环（模型→tool→result→再推理） | norma `harness.Query` 流式工具调度 + 结果回注 + 多步（`norma/harness/query.go:779-909`；`streaming.go`） | DSH 工具插件全关，工具事件判 `model.tool_bypass_rejected`；BFF `/orchestrate` 仅单轮 planner→ToolBroker→worker 且前端不调用；core `run` 是另一套 JSON plan 批循环（`dsh_runtime.py:458-471`；`agent_orchestrator.py:75-260`） | **部分**（用户路径=缺失） | P0 | Go 原生 Agent loop 或 DSH ToolBroker 桥；必须支持多步/工具回注/流式 |
| AR-03 | 4h+ 持续研究/自动续研 | 根单一 deadline + `research_status` + 续研外循环 + 停滞（`chat.go:186-193`；`ctf_research.go:89-128,229-252,405-495`） | 无交互式长时 Agent；DSH 单次 run；core `run` 单轮 90min 固定时钟；BFF task timeout 600s（`agent_turn.py:244`；`internal/state/round.go`） | **缺失** | P0 | 研究控制器 + deadline/续研/停滞；与批处理轮次区分 |
| AR-04 | 运行中中断/停止/打断并发送/继续 | 停止当前回复；`interrupt=true` 取消旧轮并等释放≤15s；停止后可再发消息继续（`conversations.go:573-608`；`chat/page.tsx:530-562`） | 有 turn cancel（置 cancel 并关闭 runtime）；无打断式发送/继续；无 token/步骤流（`workbench_sessions.py:106-152`；`ConversationsView.tsx:213-218`） | **部分** | P1 | 复用 BFF 取消/Release 语义；补 interrupt+send 与按步骤流 |
| AR-05 | 多 Agent 角色与派发（同步/异步） | 4 角色；`delegate_agent`、`delegate_agents` 1–6、`wait_agents`、`cancel_agent`；子会话树（`ctf_execution.go:147-254,277-491`） | `internal/agents/coordinator.go` 未接线；BFF `orchestrate` 只有 planner→worker 顺序；`subagent.spawn` 只建 child task 行无执行者；前端无 Agent 选择/子任务栏（`cobble-workbench` §4.3；`AutomationHandlers`） | **缺失** | P0 | 派发树/子会话/异步 waiting/cancel；子任务事件；UI 控制台 |
| AR-06 | 子任务共享预算/期限/容量/深度 | 共享 200 calls、单根 deadline、并发 8、总计 24、深度 4（`ctf_execution.go:20-35,132-145,285-311`） | BFF AgentProfile 有 budget/timeout/concurrency/max_children 字段；无共享 RunBudget/派发树/容量约束（`configuration.py:173-198`） | **缺失** | P0 | RunBudget + root deadline + 派发上限；账本按树聚合 |
| AR-07 | 完成门禁（未收子任务/研究完成） | `completionCheck` 阻断 `research_status`/Stop；未收子任务不能 completed（`ctf_execution.go:132-145`；`ctf_research.go:285-289`） | 无对应；BFF task 可任意 `done`；无子任务门禁 | **缺失** | P0 | 与 research_status/report_outcome 绑定 |
| AR-08 | 仅文字降级问答（研究记忆坏时） | 自动降级 2min 单次文本、无工具、状态 `chat_only`、overview 1/1（`conversation_text.go`；`chat_text.go`） | 无；DSH 错误只记 failed turn（`agent_turn.py`） | **缺失** | P2 | 降级链路与显式状态 |
| AR-09 | 默认四角色入口（triage/command/solver/writeup） | 4 角色、4h/30min、入口默认 triage、不可改角色（`agent_workflows.go:47-105`；`agents/page.tsx:14-19`） | 无 triage/command/solver/writeup；BFF prompts 有 planner/static/network/device/reporter/summarizer；AgentProfile role 自由文本；对话 fixed `role:planner`（`sessions.ts:23`；`prompts/templates`） | **缺失** | P0 | 角色作为正式 AgentProfile + 默认 seed + 入口选择；角色 prompt 固定追加段 |
| AR-10 | 会话内切换模型/思考强度 | 模型 profile popover + 思考强度（需能力验证）；会话级保存（`chat/page.tsx:183-298`；`personal_settings.go:120-235`） | 有会话级模型覆盖（context panel）；模型 profile 有 reasoning_effort，但无会话级 effort 选择/验证（`ConversationsView.tsx:419-447`；`models.ts`） | **部分** | P1 | 会话内改模型/强度；思考强度探测与缓存 |
| AR-11 | 会话恢复/transcript | 每会话 JSONL + resume；损坏则拒跑；守卫失败不静默重放（`agent/session_resume.go`；`norma/agentcore`） | 有 BFF turns/messages 与 DSH session resume；DSH 镜像只读；无工具 transcript；无步骤流（`agent_turn.py`；`session_mirror.py`） | **部分** | P1 | 原生 transcript（消息+工具+压缩边界），恢复不重放副作用 |
| AR-12 | 执行轨迹实时可见（步骤级/流式） | 轮询活动（1s/3s/10s），thinking/tool/result 成对展示、子 Agent rail、概览；无 token 流（`chat/page.tsx:463-509`；`transcript.tsx`） | 对话只在 turn 完成后取消息；无工具事件/thinking/步骤流；SSE 仅触发整页 refetch（`App.tsx:44-75`；`cobble-workbench` §5.1） | **缺失** | P1 | 活动事件模型 + 增量拉取/SSE；工具配对/折叠/详情懒加载 |
| AR-13 | 会话列表管理 | 搜索标题/agent、置顶、重命名、删除（含工作区清理）、移动端切换；无批量 UI（`conversation-list.tsx`；`api.ts` 批量接口存在） | 搜索、新建、重命名；无置顶/删除/按题筛选/批量；`limit≤200` 无游标（`ConversationsView.tsx:256-274`；`sessions.ts`） | **部分** | P2 | 置顶/删除（含文件清理）/游标分页/按题筛选 |
| AR-14 | 会话概览与目标报告 | 执行态/目标态/耗时/token/cache/结束原因/调用 x/limit/活动子任务/最近动态；目标报告 details；会话文件弹窗；4h ZIP 留档（`conversation-overview.tsx`） | 三栏 + inspector 有 turn/token/model/会话模型覆盖；无 outcome/调用预算/结束原因/子任务；无会话文件弹窗/归档（`ConversationsView.tsx:389-448`） | **部分** | P1 | 概览条 + outcome + 文件弹窗 + 自动归档 |
| AR-15 | 会话文件/产物入口 | 树内附件/产物/证据列表、预览≤128KiB、下载、打开工作区（`ctf_overview.go:103-260`；`conversation-overview.tsx`） | 有全局 Evidence/Artifact 页；无按会话文件入口；无 workspace 文件管理（`cobble-workbench` §5.1） | **部分** | P1 | 会话树文件 API + 文件弹窗 + Workspace 页 |
| AR-16 | 附件上传/拖拽/题库插入 | 多文件选择/拖拽/题库；落 `uploads/`；发送时带绝对路径；失败重试不重复上传（`chat/page.tsx:33-155`；`chatupload.go`） | composer 回形针 disabled；无会话附件路由；仅 APK artifact ingest（`ConversationsView.tsx:380-386`；`capabilities.ts`） | **缺失** | P1 | 会话附件上传/落盘/绝对路径/重试；与工作区打通 |
| AR-17 | 审批交互/旁路提问 | 内联审批卡（允许/拒绝/超时/只读历史）+ 详情（脚本快照/模型输入/执行输出/指纹）+ 审批旁路提问（`transcript.tsx:184-353`；`approval-records.tsx`） | BFF 审批/`arguments_sha256` 绑定/租约/工具页审批；对话内审批卡存在；无旁路提问；审批页无脚本快照/模型裁判视图（`ConversationsView.tsx:316-327`） | **部分** | P1 | 对话内审批卡 + 详情；旁路提问为 P2 |
| AR-18 | 个人助手/后台持续执行 | `personal` agent + 转后台 checkpoint/控制/恢复；但 CTF 入口 `workflowEntry` 拒绝，UI 无入口 → 基本休眠（`personal_background.go`；`agent_workflows.go:97-105`） | BFF subagent 仅建 task 行；task pause/resume/cancel 有（但非长时 agent）；无 personal/background 交接 | **休眠** | P3 | 不复刻 personal；用新 Agent 会话的“后台持续执行”替代即可 |

---

## 2. B · 研究协议、记忆与证据收口（RP）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| RP-01 | 研究记忆 record/recall | `.research/state.json`；r/t 编号；证据哈希/脱敏/幂等/依赖/替代；≤4MiB/512/2048（`research_memory.go`） | core 有 facts/context_summaries/memories（remember/recall intent），但无 agent 研究记忆模型/t-ID/文件锁；BFF 无会话研究记忆（`cobble-core` §1.5；`cobble-workbench` §2.2） | **缺失** | P0 | 先做任务级研究记忆（文件或表）+ t/r 编号 + hash 校验 + 摘要注入 |
| RP-02 | `research_status` 结束门禁 | 仅 triage/command/solver；completed 需本次新证据；blocked 需 blocker+resume_when；env 需 fresh 证据；未收子任务拒绝（`ctf_research.go:254-336`） | 无 Agent 出口；BFF task/wrap-up 与 reporter 可任意完成；core `run` 用 verdict 但非 Agent 工具（`agent_turn.py`；`machine.go`） | **缺失** | P0 | 作为 Agent 工具 + Stop hook + completionCheck；与 outcome 正交 |
| RP-03 | 停滞/重复失败/复核提示 | 同参数失败 3 次阻断；结果重复/失败提示；跨参数最近 8 条重复≥3/失败≥4；自动 checkpoint（`research_runtime.go:187-259`；`research_progress.go`） | core `harness.Progress` 有 action signature/去重/yield，`RecoveryReason` 但生产不可达；无 agent-facing 停滞协议/hooks | **部分** | P1 | 把 core Progress 经验迁到 Agent hooks；补同参阻断/受控重试 |
| RP-04 | 研究实验隔离 | `research_experiment` 生成 `exp-*` 唯一目录/前缀；`reproduced` 校验基线与结果顺序（`research_progress.go:75-108`；`ctf_outcome.go:254-296`） | 无实验/实验目录概念；worker 工具共享 workdir；无 baseline/result 结构（`cobble-core` §2） | **缺失** | P1 | 实验目录/编号 + baseline/result 证据等级 |
| RP-05 | 研究方法卡/指南 | `research_guide` 5 张方法卡（CTF 关闭；legacy 可用）（`research_examples.go`） | 无；Cobble skills 是 51 张短卡片，但只注入标题 | **缺失** | P3 | 可复用 Cobble skills 卡片体系，不必照搬 research_guide |
| RP-06 | 证据存储/FTS/哈希/审计 | research evidence 文件 + SHA；artifact/evidence/traffic 快照（`research_memory.go`；`evidence/store.go`） | **强**：artifacts+chunks+FTS5+evidence_edges+flag_derivations+audit hash chain；core/BFF 两套证据库未统一（`cobble-core` §1.8；`cobble-workbench` §2.3） | **领先** | P1（整合） | 保留并统一证据源；给 Agent 提供 t-ID/检索/预览 |
| RP-07 | Agent 可引用的证据 ID/健康校验 | `t...` 工具观察自动落盘、hash 校验；模型不可伪造（`research_runtime.go:381-403`；`ctf_outcome.go:141-179`） | 有 artifact ID/evidence edge，但工具输出→fact 自动压 2.4KB；无 agent 引用 ID + 校验协议；BFF evidence 字段弱（`evidence.py:27-45`） | **部分** | P0 | 工具观察自动绑定 t-ID/hash；Agent 可引用；校验器 |
| RP-08 | `report_outcome` 目标/验收/产物 | 4 态 + 4 级验证 + 派发树/证据/产物校验 + 脱敏（`ctf_outcome.go`） | 有 task/checkpoint/reporter/reports/flag ledger；无每轮 outcome；报告无 evidence 选择；BFF evidence 未接报告（`ReportsView.tsx:126`） | **缺失** | P1 | 每轮 outcome（可先复用 task/checkpoint）；与 flag 候选/报告关联 |
| RP-09 | 验证等级（inference/observed/reproduced/accepted） | 4 级；reproduced 需实验/基线/结果；accepted 需平台回执（`ctf_outcome.go:102-297`） | 有 fact confidence(observed/inferred)、flag grounding/direct/replay、submission accepted；无统一 4 级 Agent 报告模型（`cobble-core` §1.8） | **部分** | P1 | 映射/复用现有 grounding 证据；避免与 platform accepted 混淆 |
| RP-10 | 反循环证据/独立复现/提交去重 | `report_outcome` 排除派发回执；无自动平台判题 | **强**：显式候选+证据边+循环证据拒绝+隔离 replay 缓存+平台提交去重/权威结果（`machine.go:988-1181`；`flag_verification.go`） | **领先** | — | 保留；Agent 报告不得替代 grounding |
| RP-11 | 上下文压缩/研究状态注入 | Micro/Auto/Reactive + boundary；压缩后注入 ≤14KB 研究摘要 + run 状态（`compaction`；`ctf_research.go:338-361`） | core 有 facts 折叠/deep-reason/最近观察；BFF 有 ContextPlanner/Compactor；无会话级长上下文压缩/研究记忆注入（`orchestrator.go:1148-1276`；`context/planner.py`） | **部分** | P1 | 会话级 compaction + 稳定前缀 + 研究摘要请求边界注入 |
| RP-12 | 仅文字降级 | 见 AR-08 | 无 | **缺失** | P2 | 同 AR-08 |
| RP-13 | 证据/报告导出（md/zip/csv/json） | finding 导出 4 格式 + 流量证据 zip；任务报告；无专用报告页（`report/findings.go`；`finding_cases_export.go`） | 报告下载 .md；无 findings/csv/zip/证据包；无报告版本列表/编辑（`ReportsView.tsx:52-60`） | **部分** | P2 | 报告/证据导出；与 findings 模型一起做 |

---

## 3. C · 工具、执行与安全治理（TL）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| TL-01 | 受治理 Shell / Bash | Bash 全能力 + CTF 角色 base tools；Guard/intercept 可管；交互式 shell 可选（`chat.go:186-206`；`guard/guard.go`；`norma/tool/bash.go`） | BFF `shell.run` handler（默认 30s、ToolBroker、r3 审批）与 orchestrate/tool-call 可执行；**对话不调用**；core 无 shell 工具（`automation_handlers.py:33-123`；`broker.py`） | **部分** | P0 | 统一受治理 Shell：会话 workdir、超时/输出/资源限制、审批/拦截/审计、网络策略；接到 Agent 工具层 |
| TL-02 | 文件读写工具（Read/Write/Edit/MultiEdit/LS/Glob/Grep） | 9 个默认工具，CTF 去 Sleep；大输出落盘（`norma/tool/files.go`；`registry.go:58-67`） | core 无通用文件工具；worker 仅工具产物；BFF 有 workspace API（无 UI） | **缺失** | P0 | 会话文件工具 + 路径限制 + 与 workspace/evidence 打通 |
| TL-03 | 观测 WebFetch | 重定向链、最终 URL、状态、耗时、字节、SHA、HTML 去噪/表单/链接/脚本/注释、原始 body 存 `.research/http`、空/验证页提示（`http_observation.go`） | BFF `WebFetchHandler` + `SafeWebClient`（SSRF 防护、状态/最终 URL/字节/截断/证据/raw artifact）；仅 ToolBroker/手动；core `curl` 无 body（`automation_handlers.py:126-183`；`web_client.py`；`run_tool.py:772-795`） | **部分** | P0 | 以 BFF SafeWebClient 为底，补重定向链/SHA/HTML 提取/body 落盘/Agent 工具化 |
| TL-04 | WebSearch | ddgs/brave/tavily/deepseek 后端；可配代理/键；`web_search` 工具（`norma/tool/websearch.go`；`agent/provider.go`） | 无；core 无 web_search；BFF 无搜索配置/工具 | **缺失** | P2 | 可后置；CTF 离线题少用，Web 题需要 |
| TL-05 | 浏览器自动化/Playwright | `playwright-cli` 技能（420 行 + 8 参考）+ browser MCP（@playwright/mcp）+ 代理联动（`skills/playwright-cli`；`db/db.go:201-211`；`manager.go:795-843`） | 无浏览器/Playwright/Chromium；无 JS 执行；BFF 无 browser handler（`cobble-core` §7） | **缺失** | P1 | 对 Web/动态题关键；可接 Playwright MCP 或专用受治理 runner |
| TL-06 | 流量录制 + traffic_search/get/blob | go-mitmproxy 代理、CA、FTS5、blob、会话流量检索、证据快照绑定（`traffic/traffic.go`；`evidence/store.go`） | 无 MITM/流量录库/流量工具；BFF 无抓包；只有 requests/curl 单次（`cobble-core` §7） | **缺失** | P1 | 对 Web/协议题高价值；注意任务隔离/脱敏/存储配额 |
| TL-07 | 自定义工具（shell/command/script/http） | 4 类自定义工具 CRUD/测试/绑定/延迟/默认值；工具管理页完整（`customtool.go`；`tools/page.tsx:517-970`） | 无用户自定义工具；BFF ToolBroker 是固定 action；core manifest 固定 22（`cobble-workbench` §4） | **缺失** | P1 | 在 ToolBroker 上开放自定义 command/python/HTTP；审批/审计/沙箱/限流 |
| TL-08 | MCP 客户端/发现/可见性/延迟披露 | stdio/http/sse；按 Agent 可见；技能门控；deferred schema；工具管理/技能页关联；无独立 MCP 页（`server/assembly.go:63-147`；`mcphttp/client.go`；`skills/page.tsx`） | BFF MCP 配置/发现（stdio/http/sse）+ 审批 + stdio 执行；**执行仅 stdio**；UI 不能建 stdio；MCP 工具不进入对话；无 per-agent 可见性/延迟披露（`cobble-workbench` §4.2） | **部分** | P1 | 补执行传输（http/sse）、Agent 可见性、deferred schema、工具名映射；接对话 |
| TL-09 | 技能库（SKILL.md/脚本/可见性/使用/管理） | 3 个深度技能（425/420/364 行，含脚本/参考）；Skill 元工具按需加载；MCP 门控；zip 上传/文件树/可见性/使用统计/缺失排行（`server/assembly.go:34-147`；`server_mgmt.go:1020-1780`；`skills/`） | 51 短卡片仅标题/tags 注入；正文/712 references 不加载；无 Skill 工具/脚本/上传/管理/可见性/统计；1 卡 hash 失配（`internal/skills/skills.go`；`cobble-core` §4） | **部分** | P1 | 保留卡片路由，补正文按需加载/技能文件/脚本/可见性/使用；可做成“技能包 + 工具” |
| TL-10 | 交互式 PTY Shell | `shell_open/send/read/close/list`；用于 REPL/ssh/交互程序（`norma/tool/shell_tools.go`；`server/assembly.go:356-366`） | 无；BFF shell 非交互；无 PTY 管理（`cobble-workbench` §4.1） | **缺失** | P2 | 交互程序/远程会话需要；注意审计/超时/进程清理 |
| TL-11 | 工具输出捕获/截断/原始落盘 | 30,000 字符全局 CaptureOnce，超限溢写 `cmd-output/`；工具结果 paired | core 原始 stdout/stderr 文件+artifacts+chunks；worker 截断；BFF ToolBroker raw artifact/summary/preview（`runner.go`；`broker.py`） | **对等** | — | 保留 raw artifact + 摘要；对 Agent 回注做可配置截断/溢出路径 |
| TL-12 | 审批/租约/幂等/审计 | intercept rules + ask + 模型裁判 + 静态脚本快照 + 审批历史；无租约/幂等；审计内存+表；Guard 缺覆盖（`guard/`；`intercept/`） | **强**：ToolBroker 审批绑定 `arguments_sha256`、r0-r3、lease、idempotency、summary/preview、全局哈希链审计、case 审计；但工具覆盖不完整（`broker.py`；`audit.py`） | **领先** | — | 保留并扩展到所有新工具/Agent 调用；补规则+脚本快照+可选 LLM 裁判 |
| TL-13 | 工具白名单/profile/命名空间 | DB `tools` 绑定/覆盖/默认参数；按 Agent 可见；profiles 能力命名空间（`server/assembly.go`；`internal/profiles`） | **强**：22 工具/5 namespace、三 profile、`profile-check`、per-tool resources；但 `full` 4 个 namespace 空挂（`tools/manifest.json`；`profiles/`） | **领先**（需扩展） | P1 | 扩展工具/namespace；把新 Shell/Web/流量/技能纳入治理；解决空挂 |
| TL-14 | 资源限制/进程隔离/离线工具链 | 无 RLIMIT/进程组/沙箱；Docker root；Bash 直接宿主（粗略） | **强**：Go shim RLIMIT_AS/CPU、Setpgid+kill、worker 二次 seal、输出 cap、离线 60 硬链接+Python/rootfs/Ghidra/JDK；无网络/磁盘 namespace（`worker/shim.go`；`runner.go`；`tools/`） | **领先** | — | 保留；给受治理 Shell 加 cgroup/namespace/网络策略（更强于 prtseek） |
| TL-15 | 工具/技能使用统计 | `tool_usage`/`skill_usage`（含 miss）；无 MCP/动态工具计量（`db/tool_usage.go`；`skill_usage.go`） | core `tool_metrics`；BFF tool_runs/usage；无 skill/MCP 使用计量（`cobble-core` §1.5） | **部分** | P2 | 统一 Agent 工具调用计量（含 MCP/skill） |
| TL-16 | 扩展工具包（nuclei） | 后端 toolpacks 安装/校验/扫描（无 UI；未 seed tools）；`nuclei_*` 工具（`server/toolpacks*.go`） | 无 toolpacks；core 无 nuclei（`cobble-core` §3） | **休眠** | P3 | 可选；不属于 CTF 核心硬需求 |
| TL-17 | 跨任务编排工具/平台操作工具 | `list_tasks/spawn_task/pause_task/get_task_*`、`create_skill/create_custom_tool/create_mcp` 等（Auto agent；无 UI 入口） | BFF `subagent.spawn` 仅建 task；orchestrate 无跨任务；无平台操作 agent | **休眠** | P3 | 可后置；先做会话内多 Agent |

---

## 4. D · 模型与 LLM 治理（ML）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| ML-01 | 多 LLM profile（格式/参数/密钥只写） | 格式 3 种、base/model/context/effort/thinking/proxy/流式/限速/retry；key 不回显（`db/schema.sql:173-202`；`server_mgmt.go`） | **强**：model-profiles CRUD、3 格式、context/max tokens/thinking/reasoning/timeout/retry/rate/proxy/scope/is_default；key 只写+尾号（`ConfigurationViews.tsx:640-810`；`configuration.py`） | **对等** | — | 保留；补 provider 池/健康/重试 UI |
| ML-02 | 模型发现/连接测试/健康 | `/api/llm/models`、`/api/llm/test`、工具往返测试、健康四档 | **强**：discover/probe/test/health 四档/cooldown/latency；真实 httpx 探测；模型页 UI（`probes.py`；`ConfigurationViews.tsx`） | **对等/领先** | — | 保留；把健康/冷却用于 Agent 路由 |
| ML-03 | 分层模型解析 | 会话 pin、Agent 绑定、任务链、全局 active；无项目层/逐字段覆盖 | **强**：session>task>agent>project>global 逐字段回落 + 来源展示 + override API/UI；不是所有层都注入执行（`model_resolution_service.py`；`Phase5`） | **领先** | P1（打通执行） | 保留；把解析结果注入 Agent Runtime 与 core run |
| ML-04 | 模型配置注入运行时 | 所有角色/会话使用 DB profile/active；动态切换；按角色绑定 | BFF ModelProfile **不注入** `cobble run`；DSH 用 harness 配置；core 仅 env；对话 DSH 模型选择与实际模型存在断裂（旧 `PHASE5_STATUS.md:71`，已归档；见 `docs/migration/2026-12-docs-cleanup/README.md`；`cobble-core` §7） | **缺失** | P0 | Agent Runtime 必须从 core/统一配置读取 profile；热切换/会话级覆盖生效 |
| ML-05 | 故障转移池/熔断/额度感知 | 有序池、轮转、上下文过滤、401/402/403 硬熔断、瞬时 3 次软熔断、冷却 1/5/30min、持久化、额度 429→402、任务链推进（`llmpool/`；`task_llm.go`） | BFF 有 profile health/cooldown（probe 级）；core gateway 单 profile 重试；无跨 profile 轮询/熔断/额度故障转移；无任务链（`configuration.py`；`gateway/client.go`） | **缺失**（健康有） | P1 | Agent/批处理共用 provider 池；熔断/冷却/额度分类；流式已输出不重放 |
| ML-06 | 多层重试/限流/超时 | 5 层重试（connect/empty/stream-safe/breaker/intent）；共享滚动 limiter；profile 覆盖；429/5xx/超时；流式中断不重放副作用 | core gateway 重试（429/5xx/网络，默认 3）；模型 profile 有 retries/timeouts/rate 字段；无流式安全窗口/任务链/共享 limiter 验证（`gateway/client.go`；`configuration.py`） | **部分** | P1 | 补安全窗口重试、限流执行、错误分类、流中断语义 |
| ML-07 | 逐轮用量账本/缓存 token | `conversation_turns` 每轮 calls/4 token + executions + overview 树聚合 + `llm_usage`（`conversation_turns.go`；`ctf_overview.go`） | BFF usage ledger（llm_calls/attempts/usage）+ turn usage；DSH 取 usage（可能 unavailable）；core `model_calls` 另一套；两套不汇总（`cobble-workbench` §2.3；`models.ts`） | **部分** | P1 | 统一账本/可空语义；会话树聚合；cache read/write 展示 |
| ML-08 | 原始请求/响应/思考录制 | `llm_records`（可关）存 body/raw request/response/thinking；`llmrec` 捕获多 attempt（`llmrec/`；`db/commands.go`） | core model-calls.jsonl 全量审计；BFF llm_calls/attempts 只有 token/错误，未发现 raw request/response/thinking 录制 UI（`cobble-core` §1.11；`agent_turn.py`） | **部分** | P2 | 可选 raw 录制（脱敏/开关/保留策略）；供审计/回放 |
| ML-09 | 思考强度能力探测/缓存 | 按 profile/format/model/key hash+effort 实测验证并缓存；未验证不能选（`personal_settings.go:120-235`；`reasoning-control.tsx`） | 模型 profile 有 reasoning_effort 字段；无会话级探测/验证/可用列表（`ConfigurationViews.tsx`） | **缺失** | P1 | 探测 + 按模型缓存 + UI 选择 |
| ML-10 | 前缀稳定/会话粘性/缓存控制 | Now 固定、DynamicBoundary/cache_control、SessionHeaderKey、稳定 prompt 顺序（`prompt.go`；`provider.go:377-386`；`anthropic.go:86-106`） | 无会话级稳定前缀/缓存断点/session header；BFF prompt stable prefix 是占位（`prompts/registry.py:438-459`）；core 每轮重建 prompt（`orchestrator.go:513-556`） | **缺失** | P1 | 稳定 system 分段 + 会话 session id header + 缓存观测；对 4h 成本关键 |
| ML-11 | DeepSeek Flash 专用协议完整性 | 流式工具事件缓冲/校验、思考回放、Responses reasoning item、未配对/截断/缺 finish_reason → FlashProtocolError 不重试（`flash_provider*.go`；`flash_responses*.go`） | core gateway 支持 OpenAI/Anthropic/Responses 格式与流式解析；无 Flash 专用完整性/思考回放/协议校验（`gateway/formats.go`；`cobble-core` §1.4） | **部分** | P2 | 若继续用 DeepSeek Flash，补流式工具完整性/思考回放/错误分类 |
| ML-12 | 模型连接测试工具往返 | `TestAgentConnection` 注入只读 `connection_probe` 并验证模型调用+复述 nonce（`provider.go:502-582`） | 模型 probe 做真实 completion/format 探测；无工具调用往返验证（`probes.py`） | **部分** | P2 | Agent 可用性依赖工具调用；补工具往返探测 |

---

## 5. E · 平台、赛事与任务自动化（PF）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| PF-01 | 平台登录/拉题/附件下载 | 无（仅浏览器题库书签/手动导入） | **强**：平台登录摘要、cookie、list/query/download、附件、重试、同源/白名单、169.254 禁访、Markdown 附件（`internal/platform/*`） | **领先** | — | 保留；探索接入赛事题库/本地导入 |
| PF-02 | 自动提交/早停/轮次轮询/失败反馈 | 无自动提交；人工写 flag/提交 | **强**：grounded submit、already_solved→accepted、submitted/rejected/error 映射、早停、round/CoolDown/arm 策略（`machine.go:960-1212`） | **领先** | — | 保留；Agent 找到 flag 可交给同一 flag ledger/提交 |
| PF-03 | Flag grounding/replay/反作弊 | 只有 Agent 报告 + 人判断；无平台提交 | **强**：显式候选、格式策略、字面证据/模板 body、artifacts 证据边、循环证据拒绝、隔离 replay 缓存、提交去重、平台权威（`machine.go:988-1181`；`flag_verification.go`） | **领先** | — | 保留；不要用 Agent 报告替代 grounding |
| PF-04 | 本地题目包导入（bundle） | 无本地 bundle；有浏览器题库（CTFd/当前页书签，纯前端 IndexedDB）（`contest-library.ts`；`contest-import/page.tsx`） | BFF `POST /workbench/challenges/import-bundle`（base64 多文件）写 core Challenge + BFF Case/Artifact；要求已有 project；无新建 Project/空白题；core `internal/local` 未接线（`ChallengesView.tsx`；`projects.py:433-469`） | **部分** | P1 | 补 Project 创建/空题/编辑；导入同时写 core attachments/case scope；本地题库/CTFd 书签 |
| PF-05 | 浏览器题库/CTFd 一键拉题 | 聊天输入框“题库”+ `/contest-import`；CTFd/当前题页两种模式；bookmarklet 复用官网登录态；本地书签库可批量取题面/附件（32 附件/64MiB）（`contest-import/page.tsx`；`contest-library.ts`） | 无；仅 bundle 导入；无平台题面/附件抓取（`cobble-workbench` §5.3） | **缺失** | P1 | 无需复刻 bookmarklet 细节，但应做“赛事题库/取题→本地题目”闭环 |
| PF-06 | 任务生命周期（暂停/继续/取消/重试） | 任务/会话 stop、pause；任务队列/归档；会话停止/打断 | BFF tasks pause/resume/cancel/retry + can_* 门控 + UI；core run 仅 SIGINT/信号，无 pause/resume API（`cobble-workbench` §2.2；`cobble-core` §7） | **对等** | — | 保留 BFF 状态机；Agent 会话沿用 cancel/interrupt/continue |
| PF-07 | 任务归档/恢复/导出 | `task_archives` 10 状态机、zstd tar+manifest+sha、冷热分离、崩溃恢复、依赖校验、批量拓扑序（`task_archives*.go`） | 无任务归档/恢复；无运行快照导出（`package_release.sh` 是发布包，不是任务归档） | **缺失** | P2 | 需先定义会话/任务归档模型（BFF vs core）；可后置 |
| PF-08 | 会话轮次自动归档（4h/ZIP） | 单轮≥4h/timed_out 自动打包 ZIP（摘要+文件；2000项/8MiB/64MiB；排除隐藏/凭据/密钥）+ 活动提示（`conversation_archive.go`） | 无；无归档管理（`cobble-core` §1.11） | **缺失** | P2 | 与长时会话一起做；保留排除规则/配额 |
| PF-09 | 漏洞发现/复测/案例合并 | `report_finding`→findings+节点双写；流量绑定/reporter/重复检测/归并/复核/复测；导出；无 UI 页面（`agent/tools.go:1224-1303`；`server/finding_*.go`） | 无 vulnerability findings/cases/retests 模型；Cobble 只有 facts/flag/graph（`cobble-core` §1.9） | **缺失**（prtseek UI 也无独立页） | P2 | CTF 核心是 flag，可先做 outcome/evidence；漏洞管理工作流可后置 |
| PF-10 | 报告/WriteUP | WriteUP Agent 生成 `WRITEUP.md`+EXP；reporter 自动写漏洞报告；无独立报告页（`agent/ctf.go:13`；`reporter`） | BFF ReportService、reporter AgentProfile、lease/版本/attempt/重试/fallback、Markdown 校验；报告创建无 evidence、当前全 failed；无 WriteUP agent/EXP 生成（`ReportsView.tsx`；`cobble-workbench` §2.2） | **部分** | P1 | 报告接地证据/版本/导出；加 writeup 角色产出 WRITEUP+EXP；与证据/候选 flag 关联 |
| PF-11 | 证据/报告导出（md/zip/csv/json） | findings/evidence/流量导出多格式（`report/findings.go`；`finding_cases_export.go`） | 仅单报告 .md 下载；无 zip/csv/json/证据包；无版本列表（`ReportsView.tsx:52-60`） | **部分** | P2 | 报告/证据/候选 flag 导出；与归档统一 |
| PF-12 | 调度/日历/触发器 | Scheduler + 6 类 agent triggers + once/weekly 日历 + 水位线；UI 无调度页；custom agent 触发 Tab 不可达（`scheduler.go`；`triggers.go`） | 无调度/触发器；无后台定时任务（`cobble-workbench` §2.2） | **休眠** | P3 | 先不做；如需做，用 core outbox/水位线正确实现 |
| PF-13 | 通知（IM/邮件/Webhook） | 6 类渠道、realtime/digest、过滤、令牌桶、3 次退避、租约、掩码/SSRF；无 UI 页（`notify/`；`notifier.go`） | 无通知渠道/事件/投递（`cobble-workbench` §2.2） | **休眠** | P3 | 可选；若做优先 Webhook/飞书/企微/邮件 + 事件 outbox |
| PF-14 | 跨任务编排工具/平台操作 | `spawn_task/pause_task/get_task_*`、`create_skill/custom_tool/mcp`（Auto；无 UI） | `subagent.spawn` 仅建 task 行；orchestrate 不跨任务；无 Auto agent | **休眠** | P3 | 等 Agent 运行时稳定后再做“编排型 Agent” |
| PF-15 | 任务模板/分类/scope/goals/constraints | 模板/分类/任务 scope/约束；UI 不可达 | BFF projects/challenges/cases/tasks；无模板/分类/scope/goals/constraints | **休眠/部分** | P3 | 低优先；用 case/task 模型简化替代 |

---

## 6. F · 运维、安全与工程（OP/EN）

| ID | 能力 | prtseek 参考（证据） | Cobble 现状（证据） | 判定 | 优先级 | 复刻要点 |
|---|---|---|---|---|---|---|
| OP-01 | 认证/首次初始化/改密/Basic Auth | 单管理员：init→login→JWT 7d→改密；Basic Auth 网关；`reset-password` CLI；用户名固定；无登录限速/JWT 撤销（`auth.go`；`basic_auth.go`） | 无 auth/登录页；默认绑定 127.0.0.1；BFF 无认证中间件；无用户/角色/会话（`app.py`；`App.tsx`） | **缺失** | P1 | 若仅本机可后置；若局域网/多人必须补：首次初始化、登录、改密、限速、HttpOnly、可撤销、Basic Auth/反代 |
| OP-02 | 路径/文件/密钥安全 | 有 `os.OpenRoot`/safe path/脱敏，但工作区 API 可读删 DB/traffic/evidence；key 明文；`jwt.key` 迁出；Docker root（`workspace.go`；`auth.go`；`Dockerfile`） | secretstore AES-GCM/版本/引用保护；core path 校验；secret 只写；但 BFF workspace API 也存在；无全局 auth（`cobble-core` §1.12；`cobble-workbench`） | **领先/部分** | P1 | 保留 secret store/路径限制；复刻时必须把 DB/流量/证据移出工作区根；给工作区 API 加黑名单/只读根 |
| OP-03 | 审计/日志/会话记录 | `server_logs`、llm_usage/records、llm-records、model-calls、会话日志、trace；无全局哈希链；Guard 审计不跨 Chat | **强**：全局哈希链审计（seq/hash），case audit verify/export，session events hash chain，model-calls JSONL；无独立审计/日志 UI 页（`internal/harness/harness.go`；`audit.py`；`cobble-core` §1.11） | **领先** | P1（UI） | 保留；补审计/日志页与导出 |
| OP-04 | 自愈/监督/恢复 | start.sh 退避重启/目录锁/退出码 75；自更新回滚；无进程内自愈 | **强**：selfheal supervisor（心跳/停滞/错误/崩溃/启动快速失败/去重/模型诊断/受限补丁/测试门禁/回滚）；仅轮内（`selfheal/*`） | **领先** | — | 保留；后续可扩展到 Agent 会话/长任务 |
| OP-05 | 部署形态 | 单二进制内嵌前端；Linux/macOS/Windows/Docker；Windows 启动器/桌面图标/发行包；CI 多 OS（`build.sh`；`Dockerfile`；`start-prtseek.*`） | Linux native/systemd/Docker/Vite 前端；多进程（Go core/CLI + Python BFF + Node 构建）；未发现 Windows/macOS 支持/CI（`deploy/`；`.github` 不存在） | **部分** | P2 | 保留 Linux/Docker；若要 Windows 需 Python/工具链/服务化改造，成本高 |
| OP-06 | 版本/构建标识/更新提示 | build-info/source_id；页面每 30s/focus 检查 build_id 提示刷新并保留草稿；自更新 fork 禁用（`webui_embed.go`；`build-update-notice.tsx`；`update.go`） | 有 version flag/构建产物；无 build id 注入/页面更新提示/自更新（`cobble-core` §1.1；`start.sh`） | **部分** | P2 | 先做 build id + 更新提示（低成本）；自更新可选 |
| OP-07 | CI/发布门禁 | GitHub Actions 多 OS、关键测试、前端、浏览器回归、容器 smoke、发行包；`eval-ctf.py`/`smoke.py` | 无 `.github`；有本地 `scripts/m*`、mock_e2e、Playwright、package_release；无多 OS CI（`ls .github` 不存在） | **部分** | P1 | 建 CI：Go/Python/前端/Playwright/容器/e2e；把现有脚本接进门禁 |
| OP-08 | 备份/保留/GC | 任务归档、证据 GC（24h 未引用）、流量 GC、llm 保留（无自动清理）；无保留 UI | BFF retentionDays 设置；无归档/GC/备份/恢复演练；`control-plane/data`/`var/data` 手工备份（`SettingsView.tsx`；`cobble-workbench`） | **部分** | P2 | 定义保留策略/归档/清理/备份；与任务归档一起 |
| OP-09 | 配置兼容/命名迁移/错误规范 | 部分 legacy env/settings；错误多为字符串；无统一错误码 | **强**：`COBBLE_*` 主 + `CAIRNRE_*` 兼容、DB 复制迁移+校验、错误码表/中文映射、幂等/If-Match、`data-testid`、i18n 门禁（旧 `docs/PHASE5_STATUS.md`（已归档）；`api/errors.py`） | **领先** | — | 保留并扩展到 Agent/工具错误 |
| OP-10 | 模型/MCP/Agent 配置治理 | profiles/agents/tools/skills/mcp API 完整；MCP 无 UI 页、toolpacks 无 UI、LLM 池/健康/重试用无 UI | **强**：模型/MCP/Agent CRUD+版本+回滚+健康+profile 解析；工具定义/审批/审计；缺模型池/故障转移、Agent allowlist 写面、MCP stdio UI（`ConfigurationViews.tsx`；`cobble-workbench` §2.2） | **领先** | P1（补缺口） | 保留；补池/故障转移/用量/Agent allowlist/stdio MCP |
| OP-11 | 测试工程 | 1,017 Go Test + 前端 node:test + Playwright check-ui + 容器 smoke；明显偏重 CTF/长时/安全回归 | 239 Go + 370 cp + 12 前端文件 + 6 Playwright + m0–m6；DSH 用 FakeHarness；真实集成弱；未复跑；当前 live 有 503/报告 failed | **部分** | P1 | 保持本地测试厚度；建 CI；补真实 DSH/Agent/浏览器/长时回归；不要只靠 Fake |
| OP-12 | 评测/基准 | `scripts/eval-ctf.py` self-test、smoke、模拟时钟 3h/180+ 请求测试；无公开真实比赛基准 | `benchmarks/harness_cases.json` 6 用例 + `sim_competition.py`/`mock_e2e.py`；无 Agent 解题基准/真实模型结果（`cobble-core` §5） | **部分** | P1 | 建“可复现的 CTF Agent 基准”：固定合成题 + 长时模拟 + 多 Agent；记录成功率/token/时间/证据正确性 |
| OP-13 | 许可证与合规 | AGPL-3.0；登录《使用须知》禁止真实联网/渗透使用；norma 无 LICENSE；品牌/截图第三方 IP 风险 | 仓库未见 LICENSE 文件；无第三方声明（`find` 无 LICENSE）；若直接搬 prtseek 代码/norma/提示词将引入 AGPL/无许可风险 | **决策** | P0 | **先法务决策**：clean-room 行为复刻（推荐）；或 Cobble 整体 AGPL 化并履行义务；或取得书面授权。不要复制代码/提示词/品牌/须知 |

---

## 7. Cobble 领先项（必须保留；不要为了“像 prtseek”而拆掉）

| ID | 能力 | Cobble 证据 | 对 prtseek 的价值 |
|---|---|---|---|
| CE-01 | 平台自动拉题/提交/早停/round 轮询 | `internal/platform/*`；`state/machine.go` | prtseek 没有自动提交/轮询；Cobble 独有的比赛执行引擎 |
| CE-02 | Flag grounding/replay/循环证据拒绝/提交去重 | `state/machine.go:988-1181`；`flag_verification.go` | 比 prtseek 的 Agent 报告更硬的反作弊；应把 Agent 候选 flag 接入同一闸门 |
| CE-03 | ToolBroker 审批/租约/幂等/审计哈希链 | `tools/broker.py`；`audit.py`；`broker.py:248-307` | prtseek 有 intercept/judge 但无租约/幂等/哈希链；可做更安全底座 |
| CE-04 | RLIMIT/进程组/离线工具链 | `worker/shim.go`；`runner.go`；`tools/` | prtseek 直接 Bash/宿主；Cobble 更适合受控比赛环境 |
| CE-05 | 模型分层解析/密钥库/健康探测 | `model_resolution_service.py`；`secretstore/`；`probes.py` | prtseek 只有 profile+链+池，无分层解析/secret store |
| CE-06 | FTS 证据/双图 v16/游标/reopen/报告 lease | `internal/blackboard/*`；`components/reports.py` | prtseek 有发现/流量/任务归档，但无同等图谱/审计/报告治理 |
| CE-07 | selfheal | `internal/selfheal/*` | prtseek 只有 start.sh 重启/自更新；Cobble 轮内自愈更强 |
| CE-08 | 中文 UI/错误码/幂等/data-testid/响应式 | `i18n/`；`ErrorNotice`；`scripts/check_i18n.sh`；Playwright | prtseek 中文也完整，但无错误码/幂等/测试 ID 体系；Cobble 工程更规范 |
| CE-09 | 设备/Frida/JADX 后端 | `tools/device_handlers.py`；`frida_sessions.py`；`reverse_handlers.py` | prtseek 是一般 Shell（无托管 Frida/ADB）；Cobble 移动题有独特底座 |
| CE-10 | 离线 profile 裁剪/mini 适配 | `profiles/`；`package_profile.sh`；`tools/` | prtseek 单二进制但依赖宿主工具/网络/npx；Cobble 在离线/低配比赛更强 |
| CE-11 | 模拟平台/端到端验收 | `testing/mockplatform`；`scripts/mock_e2e.py`；`m0–m6` | prtseek 有 eval-ctf/CI smoke，但没有等效 mock 比赛平台 |
| CE-12 | 模型配置/Agent/MCP 管理面深度 | `ConfigurationViews.tsx`；`configuration.py` | prtseek 管理页较少/部分后台无 UI；Cobble 可用这些页作为“治理面”底座 |

---

## 8. Top 10 P0 缺口（建议按此顺序立项）

1. **原生/桥接的 Agent 工具循环（AR-02 / TL-01/02/03）**：让对话真的能调用工具、回注结果、多步推理；否则其他都是壳。
2. **4h 研究控制器（AR-03 / RP-02）**：单 deadline、`research_status`、续研/停滞/完成门禁；这是 prtseek 的核心体验。
3. **四角色与多 Agent 派发（AR-05/06/07/09）**：triage/command/solver/writeup、delegate_agents/wait/cancel、共享预算、子会话树与 UI。
4. **研究记忆与证据收口（RP-01/07/08）**：t/r 证据 ID+hash、record/recall、outcome 校验、验证等级、实验隔离。
5. **宽工具面（TL-01/02/03/06）**：受治理 Shell、文件工具、观测 WebFetch、流量录库/traffic 工具。
6. **技能/MCP/自定义工具真实化（TL-07/08/09）**：技能正文/脚本/可见性/管理；MCP http/sse 执行+Agent 可见性；自定义 command/python/HTTP。
7. **模型配置注入运行时 + 前缀稳定（ML-04/10）**：BFF/统一配置驱动 Agent/core；会话级模型/思考强度；稳定前缀/缓存。
8. **执行轨迹 UX（AR-12/14/15/17）**：步骤级实时事件、工具配对/懒详情、概览/目标/预算、子 Agent 控制台、会话文件/审批详情。
9. **管理闭环（PF-04/05、AR-16、OP-11）**：Project/空题/附件/题库导入/Workspace/Skills 页；CI 与真实回归。
10. **架构与合规先决（OP-13、单写者、DSH 边界）**：确定 clean-room/许可、原生内核 vs DSH 桥接、core 单一事实源；否则后续会在错误底座上堆功能。

---

## 9. 休眠/不建议照抄清单（范围控制）

- **旧 ARTEX 任务/探索图/资产/公司/情报系统**：API 全量在、UI 无入口；仅当需要“发现/复测/归档/调度”时按 Tier 2 选择性实现，不要整包搬。
- **个人助手/personal/后台交接/旁路问答（除审批场景）/Repeater/ScopeSentry/平台 Auto 工具/工具包**：多为后台或 UI 不可达；首期不做。
- **prtseek 的 UI 缺陷**：无 token 流、无消息级复制/重试/编辑/分支；MCP/通知/调度/LLM 池/toolpacks/更新无页面；移动端风险 → 复刻时可在不违背“能力对等”的前提下修好，但要先确认用户是否要求“像素级复刻缺陷”。
- **prtseek 的安全债**：工作区暴露 DB、明文密钥、JWT 不可撤销、CORS 通配、无登录限速、Docker root、未覆盖 Guard 路径 → **不要照抄**，用 Cobble 的审批/审计/隔离/secret 底座实现更强版本。
- **品牌/文案/免责声明**：PRTS 风格品牌、登录《使用须知》与真实竞赛用途冲突；不要复制品牌资产/法律文本。

---

## 10. 结论

- 以“用户可感知能力”计，Cobble 当前与 prtseek 的差距集中在 **Agent 内核/研究协议/多 Agent/工具面/轨迹 UX**，不是单页；按本矩阵约 **60+ 条缺口**，其中 **P0 级约 10 组**（见 §8）。
- 同时 Cobble 的 **平台自动化、grounding、ToolBroker 治理/审计、资源隔离、离线工具链、模型分层治理** 是 prtseek 没有的；正确目标是 **“prtseek 的交互式研究能力 + Cobble 的比赛执行/安全治理底座”**，而不是把 Cobble 换成 prtseek 的复制品。
- 具体架构选项、阶段路线、验收标准与“像素级 UI”执行方法见 `04-replication-plan.md` 与 `03a-ui-ux-parity.md`。
