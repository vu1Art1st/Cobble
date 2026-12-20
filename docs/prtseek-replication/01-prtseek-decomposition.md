# 01 · prtseek 全面拆解（v2.1.0）

> 基线：`var/ref/prtseek`，commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`（2026-12-12），`VERSION=prtseek-v2.1.0`；依赖 `norma v0.4.3`（`var/ref/norma`）。
> 方法：源码静态阅读 + 只读统计 + 仓库 README/CHANGELOG/截图核对；未运行服务/测试/真实模型。证据标签：**[已验证]** 代码/DDL 直接可见；**[推断]** 由控制流推导；**[未验证]** 依赖运行期/外部战略效果。
> 详细原始证据见 `var/analysis/prtseek-*.md`、`var/analysis/norma-core.md`，索引见 `05-evidence-index.md`。

---

## 0. 一页结论

1. **prtseek 的本质是“CTF 单题研究终端”，不是通用聊天 UI，也不是普通自动化流水线。**它把 Agent 执行轨迹（模型阶段总结、工具命令与输出、审批、子 Agent、调用预算、证据、产物文件）作为一等公民展示给操作者；核心对象是带执行状态/预算/目标/证据/子会话树的 CTF 研究会话（`web/src/app/(main)/chat/page.tsx`；`server/conversations.go`）。
2. **prtseek 自己不含 Agent 循环。**循环、流式工具调度、压缩、权限模型、transcript、LLM 协议在外部 Go SDK `github.com/Autumn-27/norma v0.4.3`；prtseek 在它之上实现领域工具、CTF 研究控制器、研究证据记忆、多 Agent 派发、安全拦截、模型池、通知、Web/DB 外壳。**复刻者必须把 norma 的 ~20k 行能力视为 prtseek 的组成部分。**（`go.mod:5`；`var/analysis/norma-core.md`）
3. **“4 小时连续研究”不是模型自律，是宿主强制的协议：**默认 4h 单轮 deadline（writeup 30min）；SDK 的轮次/时长/收尾被清零；模型文字结尾只算阶段检查点；`research_status` 是唯一合规出口；无新工具证据连续 3 次结束检查判 `stalled`；研究状态在每次模型请求前（压缩之后）重新注入；未收取的子任务阻断父级收口。（`agent_workflows.go:62-70`；`agent/ctf_research.go:89-128,229-252,405-495`；`agent/chat.go:186-193`）
4. **证据驱动被做成两道宿主校验，而不是只写在 prompt 里：**`research_status(completed)` 必须引用本次 run 新产生的成功工具观察（证据文件 SHA256 仍匹配）；`report_outcome(verified/reproduced/accepted)` 校验派生树、证据存在与字节完整性、非派发类成功观察、产物路径、独立复现的基线/结果顺序与实验目录。**但 `report_outcome` 不是强制调用，也不是语义判题；它仍是 Agent 报告。**（`agent/ctf_research.go:254-336`；`server/ctf_outcome.go:95-322`）
5. **多 Agent 是受控异步派发，不是自由聊天：**`command` 可一次 `delegate_agents` 1–6 个互补 `solver`；同时 ≤8、总计 ≤24、深度 ≤4；根回合共享 200 次逻辑模型调用（可配至 100000）；`wait_agents` 任一结果即返回；`cancel_agent` 停子树；子任务继承父的模型 profile/思考强度/语言/根 deadline，但有独立会话工作目录与研究记忆；父可引用后代证据，子不能引用祖先证据。（`server/ctf_execution.go:20-35,147-254,277-491`）
6. **工具面的宽度与“按需披露”是战斗力来源：**基础文件/Shell 工具 + 观测版 WebFetch + 可选 WebSearch + 交互式 PTY Shell + 自定义 `command/script/http/shell` 工具 + MCP（stdio/http/sse）+ 技能库（SKILL.md + 脚本 + 引用 + 按 Agent 可见性 + MCP 门控）+ 流量录制与 `traffic_*` 检索 + 研究/派发/交付工具。MCP/deferred 自定义工具默认只暴露名字，schema 按需取；技能正文只在调用 Skill 后进入上下文。（`agent/chat.go:181-206`；`server/assembly.go:26-202`；`server/customtool.go`；`traffic/traffic.go:1897-2120`；`skills/`）
7. **上下文与成本控制的关键不是“压得狠”，而是前缀稳定 + 按需披露 + 请求边界注入：**`{{.Now}}` 按会话固定、`{{.NowTurn}}` 每轮刷新；skill/MCP 延迟披露；大输出溢写文件只回 head/路径；研究记忆只注入 ≤14KB 摘要；压缩采用非破坏性 boundary + 摘要（Micro/Auto/Reactive）并在压缩后重新注入研究状态；支持 `SessionHeaderKey` 做按会话粘性路由/前缀缓存；支持 128K Flash 工作窗口。（`agent/prompt.go:19-70`；`agent/ctf_research.go:338-361`；`agent/provider.go:137-145`；`norma/compaction/compaction.go`）
8. **安全治理是“可配置的渗透操作裁判”，不是铁桶沙箱：**norma 权限被 `ModeBypass` 绕过；实际靠 Guard 的 `PreToolUse/PostToolUse` hook + DB 规则（allow/deny/ask）+ 人工审批 + 可选 LLM 裁判（带静态脚本快照）+ 资产闸门 + 审计。它的默认目标是在“授权渗透不误杀正常攻击”与“阻止不可逆真实破坏”之间分级，而不是阻止所有攻击；且 planner/mainagent 未挂 Guard、自定义工具内层 Bash 绕过 hooks 等缺口真实存在。（`guard/guard.go`；`intercept/`；`server/assembly.go`；`var/analysis/prtseek-tools.md` §4）
9. **模型/运维壳层成熟：**单二进制 + 内嵌前端 + 双 SQLite + MITM 代理；多 LLM profile/格式/思考强度/限流/五层重试/全局池+熔断+额度故障转移；逐轮运行账本；任务归档/恢复；调度/通知；单管理员认证 + Basic Auth；多 OS/容器 CI + 浏览器回归。**但 prtseek 也留有大量“后台强、UI 不可达”的旧 ARTEX 能力与安全债。**
10. **对 Cobble 的启示：**prtseek 的制胜壁垒不是某个工具或某句 prompt，而是 **“宿主强制的长时研究协议 + 宽工具面 + 多 Agent 收敛 + 证据驱动收口 + 围绕执行轨迹的 UX”** 的组合。Cobble 当前强在平台自动化、严格工具治理、grounding/提交、审计/资源隔离；缺的正是这套 **交互式 Agent 运行时与研究工作台**（见 `03-gap-matrix.md`）。

---

## 1. 定位、来源与仓库形态

| 项 | 事实 | 证据 |
|---|---|---|
| 上游 | 基于 `RuoJi6/ARTEX`（原始 `Autumn-27/ARTEX`）二开，保留 Go module `github.com/Autumn-27/artex` 与 AGPL-3.0 | `README.md:7,68-70`；`go.mod:1`；`LICENSE` |
| 定位 | 以 DeepSeek 系模型驱动的 CTF Agent；针对单目标 4 小时以上使用优化；“内核为自研而非来自 ARTEX” | `README.md:3,11-17` |
| 战绩（仓库自述） | beta 版在 2026-07 黄鹤杯网络安全大赛获第一名；截图显示 2026-07-25、排名 1、攻克 11、得分 5481（Web/ICV/Pwn/AI/Misc/Crypto/Reverse） | `README.md:13-15`；`docs/images/hhb-2026-ranking.jpg` |
| 模型针对性 | README 明言为 DeepSeek v4.1 flash 优化，换模型可能无法发挥最佳效果 | `README.md:17`；`agent/flash_provider.go:21-52` |
| 版本 | `prtseek-v2.1.0`；仓库 HEAD `5871f19` | `VERSION`；`git log -1` |
| 许可 | GNU AGPL-3.0；登录《使用须知》明确衍生/网络服务须 AGPL 开源并公开完整源码 | `LICENSE`；`web/src/app/(auth)/login/page.tsx:172-178` |
| 规模 | 非测试 Go 83,385 行（244 文件）；测试 Go 45,107 行（230 文件、1,017 个 `Test*`）；前端 TS/TSX 17,081 行（另 6,931 行 mock）；295 条 API 路由；主库 69 表（60+9）+ 独立 traffic DB | 见 `05-evidence-index.md` §2 |
| 运行形态 | 单 Go 进程：HTTP `:8787`、MITM 代理 `127.0.0.1:8788`、调度器、通知投递器、归档 worker；静态前端默认 dev 走 Next、发行内嵌 Go | `cmd/prtseek/main.go`；`server/server.go`；`server/webui_embed.go` |

### 1.1 两套并存的执行模型（最重要的范围判断）

| 模型 | 主入口/UI | 实体 | 现状 | 证据 |
|---|---|---|---|---|
| **CTF 对话工作流（当前主路径）** | `/chat`，`POST /api/conversations...` | `conversations`、`conversation_activities`、`conversation_turns`、`conversation_executions/delegations/outcomes`、`.research/` 文件 | **v2.1.0 的活跃产品面**；被 README/CHANGELOG/UI 围绕 | `server/conversations.go`；`server/ctf_execution.go`；`server/agent_workflows.go`；`web/src/app/(main)/chat/page.tsx` |
| **ARTEX 探索图任务（遗留）** | 旧 `/api/tasks`、`/api/exploration/*` 等；当前 UI 无任务页 | `tasks`、`explorations`、`exploration_nodes/edges`、`findings`、`assets`、`task_archives`、调度/通知/个人后台等 | 代码仍在、API 仍全量暴露、部分后台仍运行；与 CTF 会话共用 DB/Agent/LLM/工具；**多数不在当前侧边栏/页面** | `server/goals.go`；`server/engine.go`；`server/task_archives.go`；`server/scheduler.go`；`web/src/navigation/sidebar/sidebar-items.ts:41-55` |

> 复刻范围结论：若目标是“复刻当前用户可感知的 prtseek 能力”，应以 **CTF 对话工作流 + 其依赖的横向能力（工具/技能/流量/LLM/工作区/认证/操作台）** 为主；遗留任务系统只在其能力被 CTF 主动复用或高价值后台能力（归档/通知/发现/调度）时才纳入。UI 上大量旧页面已在 v2.1.0 移除，但后端 API 还在——这会造成“看 README/API 以为有、实际界面没有”的误判。

### 1.2 分层架构

```text
Browser (Next static export / dev)
  ├─ 10 routes: login/setup, chat, contest-import, workspace, settings,
  │             system/{agents,llm,tools,skills}
  │  polling for chat (1s active / 3s idle / 10s hidden); SSE only side-questions
  ▼
Go HTTP Server (single binary, :8787)
  ├─ JWT auth (+ optional Basic Auth gateway), CORS, static embed
  ├─ CTF conversation routes → ConversationRunner → ChatAgent
  ├─ legacy task/exploration/finding/traffic/... routes
  ├─ scheduler / notifier / archive worker / log sink / update
  ▼
norma Agent SDK v0.4.3 (external module)
  ├─ agentcore.Session (+ resume/transcript)
  ├─ harness.Query loop: streaming tool dispatch, compaction hooks, settlement
  ├─ tools: DefaultTools + WebFetch/WebSearch/Todo/Ask/Skill/MCP/PTY/background
  ├─ llm: OpenAI Chat / Anthropic / OpenAI Responses + retry/ratelimit
  └─ permission (bypassed) / hook / transcript / compaction / noa
  ▼
prtseek domain layer
  ├─ CTF research controller (research_* / continuation / stall / outcome)
  ├─ role prompts & tool assembly, research memory, delegation tree & shared budget
  ├─ Guard/Interceptor/Judge, custom tools, skills, MCP discovery, traffic proxy
  ├─ LLM profiles/pool/health/usage/raw records, notifications, reminders
  ▼
Persistence
  ├─ main SQLite (60+9 tables) + traffic SQLite (3 tables+FTS5)
  ├─ data/sessions/conv-<id>/ (workdir, uploads, .research, cmd-output, artifacts)
  └─ data/traffic, evidence blobs, task-archives, transcripts, toolpacks
```

---

## 2. 四角色 CTF 工作流

### 2.1 角色定义与默认预算

四个角色由 `initAgentWorkflows()` 启动时按 key 懒创建/补齐（`server/agent_workflows.go:47-89`），DB 中可编辑 prompt/模型/工具绑定；旧 `ctf_*` 角色被归档。`GET /api/agents` 与 Agents 页只暴露这 4 个默认角色（`server/server_mgmt.go:221-248`；`web/src/app/(main)/system/agents/page.tsx:14-19`）。`workflowEntry` 默认 `triage`，且只接受这 4 个 key（`agent_workflows.go:97-105`）；**service 层注释说可选自定义 agent，但代码与 UI 实际不可达**。

| key | 职责 | prompt 来源 | 代码固定追加 | 默认 `run_seconds` | 研究控制器 |
|---|---|---|---|---:|---|
| `triage` | 入口/材料盘点/题型识别/交接 | `CTFTriagePrompt`（`agent/ctf.go:3-4`） | triage 协作约定 + `CTFEvidencePriority` + `CTFTriageMethod` + 实验/交付段 + workdir 规约 | 4h | `attachCTFResearch`（强制） |
| `command` | 目标拆分、异步派发 solver、收敛、交 writeup | `CTFPlannerPrompt`（`ctf.go:6-8`） | command 协作约定 + 同上共同段 | 4h | 同上 |
| `solver` | 执行子任务、验证链路、回传证据/产物 | `CTFWorkerPrompt`（`ctf.go:10-11`） | `CTFEvidencePriority` + `CTFSolverMethod` + 共同段 | 4h | 同上 |
| `writeup` | 基于证据产出 `WRITEUP.md` + EXP | `CTFWriteupPrompt`（`ctf.go:13-14`） | `CTFEvidencePriority` + `CTFWriteupMethod` + 共同段 | 30min | **无 supervisor**（仅 `researchRuntime` 记录/停滞/检查点） |

关键点：
- 默认预算只在新角色创建时写入；既有 DB 的自定义值优先；`run_seconds=0` 表示不限时（`agent_workflows.go:62-70`）。
- `prompt` 是 DB 可编辑正文；但**协作约定、`CTFEvidencePriority`、角色 Method 卡、实验/交付段、workdir 规约、研究协议是按角色/上下文固定追加的**，即便用户改了 prompt 也不会丢失（`agent/chat.go:125-138`；`agent/ctf_research.go:122`）。
- CTF 角色不注入 ARTEX 的任务域工具（`record_fact`/`report_finding`/`add_intent`/`graph_overview` 等默认不给 CTF；`server/assembly.go:318-333`）；CTF 的“图/事实/发现”被研究记忆与 `report_outcome` 替代。
- 协议**不是硬编码状态机**：宿主只强制“能派给谁、多少、多深、共享预算、未收子任务不能收口”；不强制必须走 `triage→command→solver→writeup`；操作员可直接以任意角色开会话。

### 2.2 协作工具矩阵

| 能力 | triage | command | solver | writeup | 证据 |
|---|---:|---:|---:|---:|---|
| `delegate_agent`（同步，可派其他默认角色；不能派自己） | ✓ | ✓ | ✓ | ✓ | `server/ctf_execution.go:147-164,289-291` |
| `delegate_agents`（异步 1–6 个 solver，立即返回编号） | ✗ | ✓ | ✗ | ✗ | `ctf_execution.go:165-167,210-254` |
| `wait_agents`（1–30s，默认 20s；任一结果到达即返回） | ✓ | ✓ | ✓ | ✓ | `ctf_execution.go:170-185,435-491` |
| `cancel_agent`（只可取消直属子任务） | ✓ | ✓ | ✓ | ✓ | `ctf_execution.go:186-208` |
| `report_outcome` | ✓ | ✓ | ✓ | ✓ | `server/ctf_outcome.go:66-93` |
| `research_status`（completed/blocked/active） | ✓ | ✓ | ✓ | ✗ | `agent/ctf_research.go:85-87,254-336` |
| `research_record` / `research_recall` / `research_experiment` | ✓ | ✓ | ✓ | ✓ | `agent/research_runtime.go:138-144`；`research_memory.go` |
| 自动续研/停滞检测 | ✓ | ✓ | ✓ | ✗ | `agent/ctf_research.go:89-128` |

### 2.3 同步/异步派发与收口时序

```text
triage/command/solver/writeup (root conversation)
  ├─ command: delegate_agents([{agent_key:'solver',task}, ... 1..6])
  │     └─ 校验容量(active<=8,total<=24)、深度<4、任务<=64KB且互异
  │     └─ 每个子任务: CreateConversation(solver) + conversation_delegations
  │           + startCTFExecution + child workdir sessions/conv-<child>
  │           + shared RunBudget(200) + parent profile/settings + min(parent deadline, child RunSecs)
  │     └─ 立即返回 {jobs:[...], next:'wait_agents'}
  ├─ wait_agents(ids?, 1..30s): 任一新结果到达/无运行/超时返回
  ├─ cancel_agent(id): 取消直属子任务及其后代；再用 wait_agents 收取
  ├─ 子任务结束时：先 drain 全部后代，再置终态、发 changed 信号
  ├─ research_status(completed/blocked) / Stop hook：completionCheck 阻止未收取子任务时收口
  └─ 根回合结束：closeCTFWorkflow 取消并等待全部子任务，释放 busy 槽
```

**强约束与边界（已验证）**：
- 容量：同时 8、总计 24、深度 4（根 depth=0；`depth>=4` 拒绝）、每批 1–6 个、任务 ≤64,000 字节且互异（`ctf_execution.go:30-35,210-254,285-311`）。容量预检与 `startCTFChild` 计数不在同一临界区，极端并发下可能部分成功（返回 `{jobs,error}`）。
- 共享预算：`RunBudget{Limit: ctfModelCallLimit()}` 默认 200，`prtseek_CTF_MODEL_CALL_LIMIT` 可改 1–100000；整棵派发树共享；按**逻辑 provider 请求**计数（含压缩/续研请求；底层传输重试不计）；请求前记账（`agent/run_budget.go`；`ctf_execution.go:20-35,86-91`）。
- deadline：根会话有 4h/30min 单一 deadline；子任务 = `min(父剩余, 子 RunSecs)`；用户停止/取消/预算/外部阻塞优先（`agent/chat.go:186-193`；`ctf_execution.go:354-362`）。
- 继承：父模型 profile、推理强度、响应语言、工具/技能/MCP 可见性（按角色重新装配，不继承父对话历史）；子独立 `.research/` 与 transcript；子可读父/根材料目录（**只是 prompt 声明“只读引用”，文件系统没有强制只读挂载**）；父可引用后代证据（`ctfTreeIDs` 向下递归），子不能引用祖先证据（`ctf_outcome.go:124-140`；`ctf_execution.go:347-362`）。
- 重启：启动时把 `running` 的 execution/turn/delegation 标 `interrupted`，不自动重放；`conversation_outcomes` 保留（`ctf_execution.go:68-77`；`agent_workflows.go:35-36`）。
- 收口门禁：`completionCheck` 同时挂在 `research_status(non-active)` 与 `Stop` hook；未收取/运行中的子任务会阻止父级完成，模型被迫 `wait/cancel`；若始终不收，续研/停滞最终以 `stalled`/`incomplete` 收口，而非伪造 `completed`（`ctf_execution.go:132-145`；`ctf_research.go:285-289`；`chat.go:271-273`）。

---

## 3. “为什么能连续研究 4 小时” —— 宿主强制的研究协议

### 3.1 单一 deadline + 清空 SDK 预算，改宿主外循环

- `Chat` 对 CTF 角色 `context.WithTimeout(ctx, maxDuration)`，整轮只定一次；子任务继承；不会因模型一次 `end_turn` 重置（`agent/chat.go:186-193`）。
- `attachCTFResearch` 仅对 `triage/command/solver`：要求 `opts.Hooks` 已是 `*researchRuntime`，创建 `ctfResearchRun`（`.research/run.json`，0600、临时文件+fsync+原子 rename、跨进程锁），并设置 `opts.MaxTurns=0; opts.MaxDuration=0; opts.Settlement=nil`，把控制权交给宿主（`agent/ctf_research.go:89-128`）。
- 外层 `captureCTFResearch` 循环调用 `captureRunSession`：模型自然结束且 `research_status` 仍 `active` → `run.continuation()` 生成阻塞续研文本，作为新的 user 输入重新进入同一 Session；直到 status 非 active 或预算/取消/错误（`ctf_research.go:405-495`）。
- `researchContextProvider` 包在最外层：每次真正模型请求前（且 `req.Tools` 非空，避免污染压缩摘要请求）计入 `Requests`、检查 `MaxRequests`/deadline，并把 `ContextSummary()` + `run.json` 状态追加到 system 尾部；若 status 已 completed/blocked，本地合成 `end_turn` 回复，省一次请求（`ctf_research.go:195-209,338-403`）。

### 3.2 停滞与失败：三层机制

1. **同参数连续失败拦截**：`researchRuntime.PreToolUse` 对非只读/非轮询工具按 `(tool, canonical input)` 指纹计数；`failures>=3` 直接阻止本次调用，返回“不要原样重复；先检查环境/参数/前置条件或改变假设”，并附最近 `t...` 证据；若通过 `research_record(kind=decision, evidence_ids=[失败观察, 之后的新成功观察])` 提供受控理由，可解锁重试一次（`research_runtime.go:187-212,294-334`）。
2. **结果重复/失败提示**：`observe` 对比同一 `(tool,input)` 的结果 hash；`repeats`/`failures` 累加；`failures>=2 || repeats>=3` 追加停滞提示；每 4/8 次非轮询工具触发阶段检查点提示，并自动写 `hypothesis` 摘要（**仅提示，不阻断，不额外调模型**）（`research_runtime.go:214-259`；`research_progress.go:34-73`）。
3. **结束检查无新证据**：`continuation()` 比较 `novel` 与 `lastNovel`；连续 3 次结束检查无新增工具证据 → `status=stalled`（保留检查点，不判解题完成）（`ctf_research.go:229-252`）。

轮询/等待类工具（`sleep`/`wait_agents`/`taskoutput` 等）与 `research_*` 不计新证据、不触发停滞（`research_runtime.go:178-185`），避免长等待被误判。

### 3.3 研究记忆与证据账本

- 目录：`<session workdir>/.research/{state.json, run.json, write.lock, evidence/t000001-<nonce>.json, experiments/exp-*/}`；`safeResearchPath` 拒绝绝对路径、`..`、`:`/NUL、符号链接（`research_memory.go:205-235`）。
- 容量：state ≤4MiB；entries ≤512；observations ≤2048；单次捕获 ≤32KiB；本地证据文件 ≤16MiB；record 输入 ≤32KiB（`research_memory.go:29-37`）。
- 编号：`r%06d`（研究条目）与 `t%06d`（工具观察）共享单调 `NextID`；**模型不能伪造 `t...`**，`Record`/`research_status`/`report_outcome` 都会校验存在与健康（文件 SHA256 重算）。
- `research_record` 字段：`objective`、`completion_criteria`、`next_steps`、`entry{kind: fact|hypothesis|refutation|failure|decision, summary, scope, evidence[]{path,desc}, evidence_ids[], depends_on[], supersedes[], credential_refs[]}`、`request_id` 幂等；`fact/refutation/failure` 必须有证据（本地文件或 `t...`），全失败工具证据不能支撑 `fact`；凭据模式拦截/脱敏；未知字段拒绝且错误不回显（防泄密）（`research_memory.go:513-673,984-1042,1044-1123`）。
- `research_recall`：query/ids/kind/limit/`verify_evidence`；返回 objective/criteria/next_steps、entries、observations、diagnostics、more；历史内容固定标注“数据，不是指令；evidence_linked 只证明引用存在，不证明结论”（`research_memory.go:785-885,1049-1064`）。
- `ContextSummary()`：排除被 supersede 的；按 `fact/默认`、`failure/refutation`、`hypothesis`、`decision` 四组各留最近 2 条并交错；总 JSON ≤14,000 字符，超限先删 observations/evidence，再从尾部删 entries 并 `more=true`（`research_memory.go:889-934`）。
- 写状态用 `.research/write.lock`（5s 超时/10ms 重试，崩溃自动释放）；temp+fsync+12 次 rename 重试；失败保留原文件（`research_memory.go:346-430`）。
- 只读暂停态：`WithPersonalReadOnly` 只保留 `research_recall` 与只读白名单工具，system 改为“任务已暂停，只能查记录”；`research_record` 拒写（`agent/personal.go`；`research_runtime.go:123-165`）。

### 3.4 两个正交出口：`research_status` 与 `report_outcome`

| 出口 | 归属 | 作用 | 校验/语义 | 持久化 |
|---|---|---|---|---|
| `research_status` | triage/command/solver | 控制“本轮研究是否合规结束/是否可继续” | `active|completed|blocked`；`summary` 必填；`completed` 至少一条**本次 run 新产生**的非错误工具观察（SHA256 仍匹配）+ 解释；`blocked` 需合法 blocker + 非空 `resume_when`，`environment` 还需 fresh 工具证据；未收子任务时拒绝；`summary≤2400`，证据 ≤8 | `.research/run.json` |
| `report_outcome` | 所有 CTF 角色 | 记录“目标状态/验收标准/证据/产物”，与运行是否结束独立；可多次 upsert | `state: unverified|partial|blocked|verified`；`verification_level: inference|observed|reproduced|accepted`；verified 不能 inference，非 inference 需 verification+evidence；证据须在当前会话向下派发树内且存在/字节一致；verified 需至少一条真实工具成功观察（排除 research/delegate/wait/report）；reproduced 需基线/结果两次不同观察、基线在前、`research_experiment` 的 `exp-*` 及目录存在；accepted 需 acceptance evidence；artifacts 必须是当前会话目录内真实普通文件；脱敏 | `conversation_outcomes.report_json` |

要点：
- **`report_outcome` 不是强制调用**；不调用时 overview 显示 `unverified`。它保证的是“Agent 报告的证据可回查/字节完整/不是派发回执”，**不判断 flag 是否真的正确**（`ctf_outcome.go` 注释明示）。
- `research_status(completed)` 也不等于拿到 flag：`solver` 可用反证完成局部目标；但 `completed` 必须解释证据如何满足目标，且不能只引用 research/派发工具。
- 验证等级是**Agent 报告的证据等级**，不是自动语义判题；平台接受必须有真实回执（`README.md:84-85`；`ctf_outcome.go:73`）。

### 3.5 终止/状态映射（摘要）

| 触发 | `run.json` status | turn state/reason | 子任务 state | 说明 |
|---|---|---|---|---|
| `research_status(completed)` 校验通过 | completed | completed | completed | 唯一“正常完成”出口 |
| `research_status(blocked)` 校验通过 | blocked | blocked | blocked | 根 execution 可能记 failed（runner 返回 error）；overview 取 turn state |
| 连续 3 次结束检查无新证据 | stalled | stalled | stalled | 非成功；保留检查点 |
| 根/子 deadline 到点；共享预算耗尽 | budget_exhausted / timed_out | timed_out 或 budget_exhausted | 同左 | 4h 或调用预算 |
| 用户停止/删除/取消 | cancelled | cancelled | cancelled | 取消 cause 具名 |
| 模型/网络错误或流中断 | interrupted | interrupted/failed | interrupted/failed | 不自动重放副作用 |
| 研究记忆不可读（root 首次消息） | 不建 run | `chat_only / research_memory_unavailable` | — | 仅文字问答，2min，无工具 |

---

## 4. 上下文工程与压缩

### 4.1 最终 system 组装（CTF 角色）

```text
[0] 角色 DB prompt
    + 角色协作约定（triage/command）
    + CTFEvidencePriority + CTF<Triage|Command|Solver|Writeup>Method
    + 实验/交付段（research_experiment、verification_level、report_outcome）
    + chatWorkDirSpec + responseLanguageBlock
[1] finding/case/intelligence guidance（若启用）
[2] <available-deferred-tools>（有全局 MCP/custom deferred 时；DynamicBoundary=len(system)）
[3+] researchRuntimePrompt + 证据根 +（初始 ContextSummary 被移除）
    + ctfResearchPrompt
每次请求前（仅 tools 非空的真实请求）：
    + ContextSummary()（≤14KB） + 当前运行状态 run.json
```

（`agent/chat.go:125-138,208-245`；`agent/deferred.go:18-27`；`agent/research_runtime.go:155-163`；`agent/ctf_research.go:119-127,338-361`）

### 4.2 前缀稳定与缓存

- `{{.Now}}` 按会话首次渲染时间固定（map 上限 4096）；`{{.NowTurn}}` 每轮实时；回归测试固定“同会话两轮 `Now` 字节一致、`NowTurn` 刷新”（`agent/prompt.go:19-70`；`agent/prompt_prefix_test.go`）。
- `DynamicBoundary` 把静态 system 段与动态尾部分开；Anthropic 只在静态前缀打 `cache_control: ephemeral`；OpenAI/DeepSeek 依赖服务端自动前缀缓存（`norma/llm/anthropic.go:86-106`；`norma/llm/openai.go`）。
- 会话粘性：profile 的 `SessionHeaderKey` 通过自定义 RoundTripper 把 `transcript.SessionIDFrom(ctx)` 写入请求头（chat=`conv-<id>`、worker=`exp<id>-worker-i<intent>`、compactor=`exp<id>-compactor`、goals=`exp<id>-goals`），供按会话做缓存/粘性路由的网关（`agent/provider.go:77-82,377-386`；`agent/compaction.go:89-94`）。
- 按需披露：MCP/自定义 deferred 工具默认只暴露名字，schema 通过 `SearchExtraTools`/`ExecuteExtraTool` 取；Skill 正文只在调用 Skill 后进入上下文；大输出溢写到 `cmd-output/` 并只回 head+路径；研究记忆只注入摘要（`norma/tool/deferred.go`；`norma/agentcore/agentcore.go:247-331`；`agent/chat.go:237-239`）。

### 4.3 压缩（norma compaction）

- 默认配置 `compaction.Config{ContextWindow: window}`；窗口：profile 配置 > Flash 工作窗口 128K > 默认 200K，下限 32K/上限 1000K；`MaxOutputTokens` 未接 profile，默认 8000 → Flash 有效窗口 120K（`agent/provider.go:108-145`；`agent/chat.go:235`）。
- 三阶段：**MicroCompact**（清旧可压缩工具结果，保留最近 5 条，非破坏性可重读）；**AutoCompact**（阈值/预测性触发，插入 boundary + 摘要 + 保留最近 8 条非 marker 消息 + 重注入压缩前的 Skill 指令）；**Reactive**（模型返回 too long/context length/413 时强制一次压缩重试，API view 必须变小；否则 `prompt_too_long`）（`norma/compaction/compaction.go`；`var/analysis/norma-core.md` §4）。
- 历史完整保留在 transcript，仅 API 视图发送 boundary 之后；压缩后 `researchContextProvider` 仍注入最新研究状态（真实压缩回归测试 `TestCTFResearchContextFreshAfterActualCompaction`）。
- 研究记忆是独立的：压缩压对话，不压 `.research/state.json`；请求边界再注入摘要。
- `noa`（模型驱动压缩，约 7,300 行含测试）是互斥实验开关，默认关闭；失败回退内置压缩（`agent/noa.go:17-48`；`norma/noaadapter`）。**不建议首期复刻**（成熟度/维护成本最高）。

---

## 5. 工具体系与执行治理

### 5.1 CTF 角色可见工具面（按装配链）

```text
base DefaultTools（去掉 Sleep）: Read, Write, Edit, MultiEdit, LS, Glob, Grep, Bash
  + observed WebFetch（替代 SDK WebFetch）
  + 可选 WebSearch（按 agent.web_search）
  + 可选交互式 shell: shell_open/send/read/close/list（按 agent.interactive_shell）
  + Skill 元工具（按可见技能；调用后解锁技能声明的 MCP）
  + MCP 工具 mcp__<server>__<tool>（按 agent_visibility；skill-gated 的延迟到 Skill 调用后解锁）
  + host tools（CTF 白名单）：traffic_search/get/blob（capture 开启且 DB 绑定）+ 用户自定义工具（需绑定）
  + deferred 包装：SearchExtraTools / ExecuteExtraTool（有 deferred 时）
  + conversationTools: delegate_agent, report_outcome；command 加 delegate_agents；workflow 内加 wait_agents/cancel_agent
  + researchRuntime: research_record, research_recall, research_experiment；research_status（仅 triage/command/solver）
```

证据：`agent/chat.go:181-206,259-268`；`agent/host_tools.go:24-48`；`server/assembly.go:26-202,283-368`；`server/ctf_execution.go:147-254`；`agent/research_runtime.go:93-166`；`agent/ctf_research.go:89-128`。

**默认状态注意**：`traffic_*` 新库默认仅绑定 `worker`，启动迁移后扩到 `worker/reporter`；CTF 角色需在 Agent 管理里显式绑定（`server/assembly.go:268-278`；`finding_workflow.go:88-95`）；`capture` 默认关（`manager.go:240,258`）；`web_search` 默认关；`interactive_shell` 对 CTF 新角色默认未开。也就是说，工具面虽宽，**开箱即用的 CTF 会话并非全部默认开启，需要配置/绑定**。

### 5.2 基础工具与观测 WebFetch

- `DefaultTools`（norma）：Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash/Sleep；CTF 去掉 Sleep，保留 MultiEdit/Glob/Grep（`norma/tool/registry.go:58-67`；`agent/chat.go:194-199`）。
- `hostShellTool`：Windows 下 Bash 实为 PowerShell 5.1，描述注入平台注意事项；`hostHTTPEnv` 显式统一代理/CA，清空继承代理与 `NO_PROXY`，避免 Shell 实验与 WebFetch 走不同出口（`agent/host_tools.go:9-48`）。
- `observedWebFetch`：2MiB 正文读取上限；重定向链（≤10 次；跨主机/协议剥离敏感头）；拒绝含 userinfo URL；明确 direct/configured_proxy 路由不静默切换；原始正文写入 `<workdir>/.research/http/*.body`；HTML 去噪，可选提取表单/链接/脚本/注释；返回 `original_url/final_url/status/redirects/elapsed_ms/body_bytes/observed_body_sha256/body_truncated/text_truncated/content_type/route/body_file/content`；HTTP≥400 或读中断标错误；空正文/验证码/限流提示（`agent/http_observation.go:22-289`）。
- 交互式 shell（PTY）：`shell_open/send/read/close/list`；用于 REPL/ssh/交互登录/密码提示等非一次性命令（`norma/tool/shell_tools.go:19-350`；`server/assembly.go:356-366`）。

### 5.3 自定义工具、MCP、技能

| 能力 | 实现要点 | 证据 |
|---|---|---|
| 自定义 `command` | 模板 `{param}` 经 `shellQuote` 渲染后复用 `actool.NewBash()`；继承超时/代理/输出溢出 | `server/customtool.go:390-406,562-581` |
| 自定义 `script` | 仅 Python；写临时文件 `.tools/<key>-*.py`；参数 JSON 走 stdin，标量镜像 `TOOL_<NAME>` env；默认 120s | `server/customtool.go:408-475` |
| 自定义 `http` | 原生 http.Client；`{param}` 直接替换 URL/header/body；默认 30s、1MiB body；可选走录制代理+CA | `server/customtool.go:479-556` |
| 自定义 `shell` | 不可调用；仅把 `- key: desc` 附加到该 Agent 的 Bash 描述（环境声明） | `server/assembly.go:342-353` |
| CRUD/测试/绑定 | 创建/更新/删除/测试未保存 exec；`enabled` + `agents` + `deferred`；空 schema 自动 `{args}` 薄壳；http 必须显式 schema | `server/customtool.go:46-180,355-386`；`ui`：`web/src/app/(main)/system/tools/page.tsx:517-970` |
| MCP | stdio（norma）+ HTTP（Streamable HTTP 2025-06-18）+ SSE（2024-11-05）；`mcp__server__tool`；`agent_visibility` 控制；技能 `mcps:` 门控；启动发现+缓存；每次 run 连接/关闭；Browser MCP 自动注入录制代理参数 | `server/assembly.go:63-147`；`mcphttp/client.go:31-180`；`server/mcpdiscover.go:23-90`；`server/manager.go:795-843` |
| 技能 | `skills/<name>/SKILL.md` + 可选 scripts/references；`skill.LoadDir` 扫描；按 Agent 可见性过滤；打包为单个 Skill 元工具；调用后返回正文/脚本并解锁 MCP；`skill_usage` 记 found/miss；zip 上传/文件树/可见性 API | `server/assembly.go:34-147`；`server/server_mgmt.go:1020-1780`；`skills/api-recon/SKILL.md`（425 行+7 脚本）；`playwright-cli/SKILL.md`（420 行+8 参考） |

### 5.4 流量录制与观测

- 内嵌 `go-mitmproxy` 代理（默认 `127.0.0.1:8788`）；CA 在 `data/traffic/_ca/`；全局出口代理可选；MITM 协议错误对 host fail-open 透传（`traffic/traffic.go:176-238,408-433`）。
- 存储：`traffic/_index/index.sqlite`（`exchanges`/`exchange_bodies`/`blob_refs` + FTS5 trigram）；>256KiB 正文内容寻址写 `_blobs/sha256/...`，内联保留预览；`traffic_search` 仅返回轻量索引，`traffic_get` 读原文（截断提示 `@blob sha256:`），`traffic_blob` 分段 ≤8KiB（`traffic/traffic.go:40-135,436-630,721-817,950-990,1897-2120`）。
- 流量默认不按任务隔离（全局库）；`traffic_*` 无 task 参数；完整明文、不脱敏；搜索要求 host 必填（避免全库扫描）；`body_contains` 支持 ≥3 字符 trigram（含中文）（`traffic/traffic.go:134,1897-1998`）。
- 证据快照：`traffic_evidence_snapshots` + `finding_traffic_bindings`，内容寻址复制 body 到 `evidence/blobs`，SHA/长度校验；绑定使 finding `evidence_version+1`；报告写入可带版本防覆盖；24h 未引用 GC（`evidence/store.go:187-218,367-439`；`db/finding_traffic.go:37-247,451-471`）。

### 5.5 安全治理：Guard / Intercept / LLM Judge

- **norma 权限实际被绕过**：所有会话 `PermissionMode: ModeBypass`，无 `CanUseTool`（`agent/chat.go:216`、`worker.go:438`、`planner.go:415`、`mainagent.go:142`）；MCP `AskUser` 也不生效。真实边界是 Guard hook。
- Guard 仅挂在 **ChatAgent/CTF 对话** 与 **task worker**；**planner/mainagent 没有 Guard**（`agent/planner.go:408-445`；`agent/mainagent.go:141-193` 未设 Hooks）。Task 路径之外，CTF 的动态工具（delegate/report/research）默认也不在 intercept 启用工具集合里。
- 默认启用拦截的工具：`Bash, WebFetch, web_search, shell_open/send, Write, Edit, MultiEdit`；规则按 priority 匹配 tool_name/tool_input（string/regex），动作 `allow|deny|ask`；`ask` 阻塞等人审/超时（默认 300s，超时 deny）；可配置 `intercept_enabled_tools`（`intercept/intercept.go:135-151,430-480`；`guard/guard.go:83-124`）。
- 内置规则：v1 17 条（系统破坏、DB 破坏、HTTP 破坏）、v2 2 条（破坏性系统命令启用；数据外泄管道默认关）、v3 1 条（删除类接口路径）；默认首启一次，用户可禁用/删除（`db/db.go:303-572`）。
- 模型兜底裁判（默认关）：规则未命中 → 启用则调独立 profile 的模型；默认 prompt 把动作分 ALLOW/DENY/ASK：DENY 仅针对“本次调用直接造成真实生产资产不可逆破坏/服务中断/DoS”；只读、普通攻击 payload、测试产物写入、常规爆破允许；不确定且代价大才 ASK。支持重试、失败动作、脚本快照不完整升级 ASK；严格 JSON 输出（`actual operation / consequence / rule`）；`MaxTokens=1024,Temperature=0,Thinking=disabled`（`intercept/prompt.go:50-205`；`intercept/intercept.go:337-490`；`server/intercept.go:25-97`）。
- **静态脚本快照**：用 `mvdan.cc/sh` AST 解析 Bash 命令，不执行；支持 heredoc/重定向/`&&` 前置 cd/mkdir、`source`、解释器、包装器、`sudo/exec/timeout/nohup` 等；`python -m` 按 PATH/PYTHONPATH 定位源码；`sed` 有限生成；动态展开/函数/未知包装器/`shell_send` 标 `incomplete`；最多 8 文件/单文件 1MiB/总 1MiB（`intercept/scripts.go`；`shell_static.go`；`python_modules.go`；`review_context.go`）。
- 审批历史/详情/执行关联：`intercept_pending`、`Audit` 快照、`tool_use_id` 精确/ambiguous/unavailable 关联、审批旁路提问（side questions）；审批卡片直接嵌在 transcript（`transcript.tsx:184-353`；`approval-records.tsx`；`db/intercept_detail.go`）。
- 资产闸门（全局黑名单 `.gov/.gov.cn/.edu/.edu.cn` + 任务级 block/allow）只在 `add_intent.asset_ids` 与 `insert_assets` 两处执行；Bash/curl/WebFetch/nuclei/自定义工具等**不经过**资产闸门（`db/asset_intercept_match.go`；`agent/tools.go:1056-1071`；`agent/tools_insert.go:239-257`）。
- **已知绕过/风险**：自定义 `command` 内层直接调 Bash，绕过 session PreToolUse；自定义/动态工具默认不在 intercept 启用表；planner/mainagent 无 Guard；toolpacks nuclei 未 seed 进 tools 表不按绑定过滤；MCP/动态工具无计量。复刻时应把这些纳入统一治理（`var/analysis/prtseek-tools.md` §4.7、§14）。

---

## 6. 模型、预算与用量

### 6.1 Provider 与 profile

- `llm_profiles`：`format(openai|anthropic|openai-responses)`、`base_url`、`proxy`、`model`、明文 `api_key`（GET 不回显，只给 hint）、限速、`context_window_k`、`reasoning_effort`、`thinking_type`、`is_default`（唯一）、`priority`、`pool_exclude`、`streaming`、`max_tokens`、`max_tokens_field`、`session_header_key`、per-profile retry 覆盖（`db/schema.sql:173-202`；`server/server_mgmt.go:1845-1861`）。
- DeepSeek Flash 专门适配：`IsDeepSeekFlash` 精确匹配 `deepseek-flash`/`deepseek-v4.1-flash-1017`/`deepseek-v4-flash`（允许 `deepseek/` 前缀）；能力：WorkingContext=128000、MaxOutput=393216、DefaultThinking=true、ReasoningEfforts=low/high/max；自研 `flashProvider`/`flashResponsesProvider` 处理流式工具事件缓冲、完整性校验、思考回放、Responses reasoning item 回放（`agent/flash_provider*.go`；`flash_responses*.go`）。
- 连接测试：真实 completion + `llmrec.Capture` 原始 wire；`TestAgentConnection` 注入只读 `connection_probe` 工具并验证模型能调用且复述 nonce（`agent/provider.go:502-582`）。模型列表 `/api/llm/models`；思考强度能力探测按 profile+format+model+key+effort 缓存验证结果（`server/personal_settings.go:120-235`）。

### 6.2 池、熔断、重试

- 失败分层：① 建连重试（norma `MaxRetries`，默认 3，指数退避）；② 空响应重试（OpenAI，默认 2）；③ 同 provider 安全窗口重试（未向调用方 yield 任何事件前；≤2 次；不重试 FlashProtocolError/额度/上下文过长/确定性 4xx）；④ 跨 profile 有序池 + 熔断（激活→priority DESC、同优先级轮转、上下文过滤；401/402/403/404 硬熔断，瞬时连续 3 次软熔断；冷却 1/5/30min，持久化 `llm_profile_health`）；⑤ 意图重跑/空转续跑（task 遗留）。流式一旦已有输出不转移，避免重复输出/工具副作用（`agent/provider.go:328-430`；`llmpool/*`；`server/task_llm.go:280-507`；`server/llmretry.go`）。
- 任务级 LLM 链（遗留）：`task_llm_profiles.position` 有序；额度类错误按 `llm_chain_revision` CAS 推进；绑定优先于链；流式已 commit 不切换（`server/task_llm.go:245-435`）。
- 限流：滚动 1s/1min 双窗口共享 limiter，按 HTTP attempt 计（重试也计）（`agent/request_limiter.go:15-140`）。

### 6.3 用量与录制

- `conversation_turns`：逐轮 state/reason/model_calls/input/output/cache_read/cache_write；请求前先记 calls（`TestCTFModelCallsPersistBeforeRequest`）；`conversation_executions` 记根/最新状态与 calls；overview 汇总整棵派发树 token/cache（`db/conversation_turns.go`；`ctf_execution.go:69`；`ctf_overview.go:61-64`）。
- `llm_usage` 常开轻量计量；`llm_records` 可选全量请求/响应/raw wire；`modelMeterProvider` 按累计快照差取增量，保留流中断前 usage（`llmrec/`；`agent/model_meter.go`）。
- `RunBudget` 计逻辑请求数（含 compaction/续研，不含传输重试）；与 token 预算独立。

---

## 7. 数据、API 与前端工作台

### 7.1 持久化结构（摘要）

- 主 SQLite 69 表：资产/公司 6、探索图/任务 13、配置/LLM/Agent 14、会话/发现/证据 17、调度/拦截/通知 11、运行期 9。关键表：`conversations`、`conversation_activities`、`conversation_turns`、`conversation_executions`、`conversation_delegations`、`conversation_outcomes`、`research` 为文件而非表、`agents`/`agent_prompts`/`agent_prompt_vars`、`tools`、`llm_profiles`、`llm_profile_health`、`intercept_rules/pending`、`traffic`（独立 DB）、`evidence`（文件 blob）、`task_archives`、`notification_*`、`task_schedules`、`agent_triggers`（平台草稿 §3.2 全表）。
- 文件布局：`data/sessions/conv-<id>/{uploads/,.research/,cmd-output/,产物}`；`data/tasks/<id>`；`data/traffic`；`data/evidence/blobs`；`data/task-archives/*.tar.zst`；`data/transcripts/<session>.jsonl`；`data/toolpacks/nuclei`；`keyDir/jwt.key` 在项目根（避免被工作区列到）（平台草稿 §3.3）。
- 会话文件 API：遍历整棵派发树，先 uploads/产物再 `.research/{experiments,evidence,http}`/`cmd-output`；上限 2000 访问/300 文件；跳过符号链接、`.git/node_modules/__pycache__`；预览 ≤128KiB UTF-8，否则 binary/too_large；支持下载（`ctf_overview.go:103-260`）。

### 7.2 API 与前端路由

- 295 条静态路由，覆盖 17 组：认证/系统、任务 46、探索图/发现/证据、会话/CTF、Agent/工具/MCP/技能/Toolpack、模型/记录/用量、资产/公司/情报/流量/工作区/拦截/通知/同步等（平台草稿 §13）。
- **当前 UI 只有 10 个页面**：`/login`、`/setup`、`/chat`、`/contest-import`、`/function/workspace`、`/settings`、`/system/{agents,llm,tools,skills}`，`/`→`/chat`，404。侧边栏 8 项：对话、一键拉题、Agents、LLM、工具、设置、文件工作区、技能库（`web/src/navigation/sidebar/sidebar-items.ts:41-55`）。**不存在** MCP 页、通知页、任务页、发现/证据页、Repeater 页、更新页、日志页（`var/analysis/prtseek-web.md` §2.2）。
- 工作台输入/交互要点：三栏（应用侧栏 264px + 会话列 250px + 对话 + 条件子 Agent 栏 260–320px）；`missionBar` + 概览条 + transcript（max-w-4xl）+ Composer + 模型/角色条；运行中 1s 轮询、空闲 3s、隐藏 10s；步骤级而非 token 级；打断式发送（`interrupt=true`，等服务端释放最多 15s）与“仅停止当前回复”；附件/题库插入；子 Agent 侧栏可打开子会话新标签；审批卡片内嵌并支持旁路提问；会话概览显示执行状态/目标/耗时/累计 token/缓存/结束原因/调用 x/200/子任务数 + “会话文件”弹窗（`chat/page.tsx`；`transcript.tsx`；`conversation-overview.tsx`；`approval-records.tsx`）。
- 管理页：Agents（4 角色卡+Sheet 编辑；Tabs：配置与提示词/收尾/MCP/Skill/Tools/触发（仅自定义，当前不可达）；提示词模板变量/预览/差异/重置；模型绑定、maxTurns、runSeconds、web_search、interactive_shell；wrapup 两套提示词）；LLM（profiles CRUD/设默认/测试并保存；**无池/健康/重试/限流/用量 UI**）；工具（系统/自定义两 Tab；系统工具描述/参数默认值/绑定；自定义 4 类编辑器+测试运行+删除/绑定/deferred；**无 toolpacks UI**；删除无二次确认）；技能（总览/使用统计/未使用/缺失；左文件树+详情；新建/上传 zip/文件/目录读写删；MCP 关联；按 Agent 可见性；**MCP 页缺失但此处引用**）；设置（仅主题循环、发送快捷键、HTTP Basic Auth）；工作区（文件列表/面包屑/编辑保存/新建目录/上传/下载/删除）；题库（浏览器 IndexedDB + CTFd/当前题页书签，不等服务端）。

### 7.3 视觉语言（像素级复刻依据）

- 战术终端风：石墨/信号黄/青；浅 `#edf0ed`、深 `#0e1416`；卡片 `#f8f9f6`/`#141d20`；信号黄 `#d89b27`/`#e3a62d`；青 `#359c9b`/`#4bb6b1`；圆角 1–2px、无阴影、按钮/侧栏切角 `clip-path`、64px 网格背景、等宽标题/标签/代码（`web/src/styles/prtsseek.css:3-84,868-1098`）。
- 顶栏 64px、顶边 2px 琥珀线 + `TACTICAL // CTF` 伪元素；侧栏 264/56px（Ctrl/Cmd+B 折叠），移动端 288px Sheet；聊天区 `calc(100dvh - 64px)` 内部滚动，转录 max-w-4xl；移动断点 768px（`prt-web` 草稿 §2.7）。
- 开机动画 2s（PRTS 标记→wordmark，可跳过/Esc，reduced-motion 600ms，每次硬加载播放）；更新提示每 30s/focus/visibility 比对 `/api/health.build_id`，保留草稿；主题 light→dark→system 三态循环（presets/font 无 UI 或为离线占位）（`prts-boot.tsx`；`build-update-notice.tsx`；`theme-switcher.tsx`）。
- 登录/初始化：`PrtsAuthShell` 双栏身份卡+表单；用户名固定 `prtseek`；密码 ≥8 位；《使用须知》必须滚到底才能同意（但外部复选框可直接点绕过）；JWT 7 天 + 非 HttpOnly cookie；初始化失败关闭入口避免覆盖密码（`login/page.tsx`；`setup/page.tsx`；`lib/auth.ts`）。

---

## 8. 运维、部署与工程

- 构建：Linux/macOS `install.sh`→`./prtseek`；Windows `start-prtseek.cmd`（首次自动装前端/构建/后台）；Docker 多阶段、`docker compose up`；`build.sh` 支持多目标与发行包；`-tags embedui` 内嵌 `web/out` 并注入 build id；`start.sh` 目录锁、SIGTERM 转发、退出码 75 重启、1→2→4…60s 退避（`build.sh`；`start.sh`；`Dockerfile`；`server/webui_embed.go`）。
- 自更新：代码完整（GitHub release、SHA256SUMS、域名白名单、退出 75、回滚），但对 `prtseek-v*` fork 构建被禁用（`IsPersonalBuild`）；`/api/update/check` 返回 `mode=personal`，`apply` 409；版本前缀一改可能激活上游更新覆盖二开（`server/update.go:32-35`；`cmd/prtseek/main.go:73-79`；`build.sh:111-118`）。
- CI：GitHub Actions 多 OS（Ubuntu/macOS/Windows）编译、CTF 关键测试子集、eval-ctf self-test、前端 node:test/build、Unix/Windows 启动器与嵌入路由、浏览器主题/开机/更新回归、Windows 发行包、Docker 构建+smoke+持久化；脚本 `eval-ctf.py`、`smoke.py`、`smoke-container.py`、`check-ui.cjs`、`test-windows-launcher.py`（`.github/workflows/validate.yml`；`scripts/`）。
- 安全姿态：单管理员/单租户；无登录限速/锁定；JWT 7 天不可撤销、支持 `?token=`；CORS `/api/*` 默认 `*`；Docker 以 root 运行；Bash/自定义工具/工作区写=管理员全权；LLM key/MCP header/IM 配置/情报/llm_records 明文；工作区 API 根=数据目录，可列出/下载/删除主 DB/traffic/evidence/archives（只有 `jwt.key` 迁出）；`DELETE /api/agents/{key}` 恒 403；`/api/gc` 空实现；Scheduler 水位线先推进后入内存队列，崩溃可能丢 pending fire；删 skill 不校验绑定（`server/auth.go`；`server/workspace.go:29-47,201-240`；`server/server.go:4100-4125`；平台草稿 §11、§15.2）。

---

## 9. 制胜机制抽象（复刻时真正要复制什么）

| # | 机制 | 为什么有效 | 复刻要点/难点 |
|---|---|---|---|
| 1 | **宿主强制研究循环** | 把“模型停=任务停”改成“模型停=检查点”；用状态机/续研/停滞防止早停与伪报；4h 单轮保持目标不漂移 | 需要原生 agent loop + 可中断续研 + checkpoint/状态注入；不能只靠 prompt |
| 2 | **证据约束的收口** | `research_status` + `report_outcome` + 证据哈希/实验隔离把结论锚在真实工具观察上；模型不能只凭叙述成功 | 需要证据账本（t 编号/哈希）、工具观察包装、校验器；以及“报告≠判题”的边界 |
| 3 | **探索/反证/停滞协议** | 强制区分观察/假设/反证/失败路线；重复失败拦截与受控重试；防止无限空转和原样重试 | 工具 fingerprint/结果 hash、attempt 计数、decision 解锁、stall 判定 |
| 4 | **多 Agent 分工与收敛** | command 并行派互补 solver；wait 提前利用结果；cancel 砍无价值分支；共享预算/deadline 防止失控 | 派发树/容量/深度/共享 RunBudget/wait-cancel/子会话事件/收口门禁；UI 子 Agent 控制台 |
| 5 | **宽工具面 + 按需披露** | 真实 CTF 需要任意脚本/HTTP/浏览器/流量/自定义工具/MCP/技能；deferred 与 Skill 控制上下文膨胀 | 工具目录/绑定/延迟 schema/Skill 元工具/MCP 门控/脚本资源 |
| 6 | **前缀稳定 + 记忆外置** | 4h 长会话成本靠缓存命中与稳定前缀；研究记忆只注入摘要，不压对话；压缩边界非破坏 | Now/NowTurn、DynamicBoundary、SessionHeader、研究摘要注入、compaction |
| 7 | **执行轨迹 UX** | 操作者要能实时看到工具/子任务/审批/预算/目标/文件，才能干预和信任；不是只读最终答案 | 活动事件模型、轮询/流式、工具配对、子 Agent 栏、概览、文件入口、审批卡 |
| 8 | **可配置安全裁判** | 授权渗透中“一律拒绝”会毁掉解题；按不可逆+生产资产分级，LLM 裁判补规则，人工审批兜底 | 规则引擎/脚本静态快照/审批/审计/资产闸门；但需补齐绕过面（Cobble 应统一到 ToolBroker） |
| 9 | **模型适配与容错** | DeepSeek Flash 工具流/思考回放/失败分层/池熔断让 4h 长跑更稳；profile 化让不同角色用不同价格/能力 | provider 适配层、流式完整性、重试/熔断/额度、用量/原始记录 |
| 10 | **极简但高密度的产品壳** | 10 个页面聚焦单题研究；导航极简；操作台信息密度高；管理页集中 | 信息架构、视觉系统、组件/交互；不要照抄已废弃/后台直通/品牌资产 |

**不可直接照搬的成分**：① 针对 DeepSeek Flash 的模型行为优化（换模型效果未验证）；② 未在 UI 暴露的后台能力/旧 ARTEX 任务系统；③ 不安全的默认（工作区可删 DB、密钥明文、JWT 不可撤销、品牌/须知文本）；④ 其宣称战绩无法由仓库独立复现（无真实模型/比赛平台基线）。

---

## 10. 活跃能力 vs 后台/休眠能力 vs 自身缺陷

### 10.1 当前 UI 可直接感知（Tier 1）

对话与会话（4 角色、研究续研、派发、子会话、审批卡、旁路提问、附件、题库、会话文件、概览/预算）、Agents 管理（4 角色编辑/提示词/模型/工具/MCP/Skill/收尾/可见性）、LLM profiles（CRUD/测试/默认/思考强度）、工具管理（系统/自定义编辑与测试/绑定）、技能库（文件树/上传/可见性/MCP 关联/使用统计/缺失）、设置（主题/发送键位/Basic Auth）、文件工作区、一键拉题（浏览器题库/书签）、登录/初始化/改密、开机动画/更新提示、主题切换。

### 10.2 仅后台/API 可达或已休眠（Tier 2/3，不应误算为“已复刻”）

- 任务/探索图/资产/公司/情报/固定流程（旧 ARTEX）：API 全量在，UI 无入口；部分后台（归档、个人交接）仍可能运行。
- 发现/案例/复测/报告导出：API+后台工作流完整，UI 无发现/案例/报告页。
- MCP 管理页缺失（API/技能关联存在；Skills 页文案仍写“MCP 页”）；toolpacks/nuclei 后端存在但无 UI；通知/调度/日历/触发器（custom agent 不可达）；Repeater 前端组件残留但无入口；个人助手/personal 模式在 CTF 入口不可达；`/api/intercept/*` 配置与历史无独立管理页（审批卡只在 transcript 中展开）。
- 自动更新：fork 禁用；仅 build_id 更新提示活跃。

### 10.3 prtseek 自身明显缺陷/安全债（复刻时不应照抄）

1. **合规矛盾**：登录《使用须知》禁止对任何联网系统/实际渗透/攻防演练使用，与 README 竞赛战绩和 CTF 定位冲突（`login/page.tsx:183-210` vs `README.md:13-17`）；AGPL 要求衍生/网络服务开源；品牌/截图含第三方 IP（PRTS/Rhodes Island 风格）风险。
2. **权限绕过面**：planner/mainagent 无 Guard；自定义 command 内层 Bash；动态/研究工具与 MCP 默认不在 intercept 集合；资产闸门只覆盖两处；MCP 在 ModeBypass 下 AskUser 不生效。
3. **数据/凭据**：LLM key/MCP headers/IM 配置明文；工作区 API 可读删 DB/traffic/evidence；JWT 无撤销、非 HttpOnly cookie；`?token=`；CORS 通配；无登录限速；Docker root。
4. **可靠性**：`delegate_agents` 容量临界区竞争；关闭时 DB 先关/goroutine 后收尾竞态；归档恢复高复杂；Scheduler 水位线丢触发；`DELETE /api/agents` 恒 403；`/api/gc` 空；删 skill 不校验绑定。
5. **语义边界**：`report_outcome`/`research_status` 不是判题；证据存在/字节一致不等于结论正确；模型仍可能选错/伪造语义；无自动平台验证（Cobble 在此有优势）。
6. **产品缺口**：无 token 级流式（步骤级轮询）；无“重新生成/编辑消息/分支”；无 MCP/toolpacks/通知/调度/更新管理页；LLM 池/健康/重试无 UI；部分页面移动端可能溢出；`report_outcome` 非强制。
7. **依赖许可**：`norma` 仓库无 LICENSE 文件（事实），内置 compaction 摘要 prompt 自称逐字移植 Claude Code；**2026-12-20 用户明确确认 `norma` 可在 AGPL 下使用**，M0 需归档授权依据/来源/许可并保留声明；第三方 prompt 片段（如 Claude Code 压缩提示词）仍不复制（`var/analysis/norma-core.md` §9）。

---

## 11. 对 Cobble 的直接含义（详见 03/04）

- prtseek 的能力核心是 **“交互式 Agent 运行时 + 研究协议 + 多 Agent + 宽工具面 + 执行轨迹 UX”**，不是平台自动提交；Cobble 的 **平台自动化/grounding/工具治理/审计/资源隔离** 是互补优势。
- 复刻需要先做一个 **原生 Go Agent Runtime**（或经评审的 DSH 桥接），把 ToolBroker 扩展为支持“受治理的 Shell/Web/文件/MCP/技能/自定义工具”，再把研究协议、多 Agent、轨迹 UI 叠上去；否则只在现有 BFF/DSH 上补页面无法达到能力对等。
- 最终决策（2026-12-20）：接受 AGPL-3.0，可合规复用 prtseek 原创代码/提示词/UI 与 `norma`（用户确认 AGPL 下可用）；不复制品牌资产、登录《使用须知》、第三方截图/素材；架构按原生 core + norma + ToolBroker 单写者（详见 `07-final-p0-p5-m0-m5-plan.md`）。
