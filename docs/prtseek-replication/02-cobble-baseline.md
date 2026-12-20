# 02 · Cobble 当前实现基线（HEAD f2c1e3d）

> 对象：`/home/kali/Desktop/Cobble`，分支 `codex/frontend-phase5`，HEAD `f2c1e3d`（2026-12-18 附近）；工作树基线仅 `route-audit.md` 未跟踪（该文件已于 2026-12 清理归档，见 `docs/migration/2026-12-docs-cleanup/README.md`）。
> 方法：只读静态阅读 + 只读统计/只读 SQLite 查询；未运行 `go test`/`pytest`/build/`start.sh`/`m*_test.sh`。证据标签：**[已验证]** 代码/DDL/只读数据；**[推断]** 由调用链推导；**[未验证]** 需运行/外部环境。
> 详细证据见 `var/analysis/cobble-core.md`（core/worker/工具/技能/测试）、`var/analysis/cobble-workbench.md`（BFF/DSH/前端/图谱）。

---

## 0. 一页结论

1. **Cobble 不是“半成品”，而是两套成熟但未合流的系统：**① Go core 的自主 CTF 批处理解题机（拉题→bootstrap→intent→22 工具 worker→facts/artifacts→grounding→自动提交→solution note），工程完整、证据/grounding/资源隔离/审计/自愈很强；② control-plane + React 的治理型工作台（Project/Challenge/Task/Session/Turn/配置/审批/工具/报告/图谱），配置与治理面较完整。
2. **但工作台里没有可用的“CTF Agent”：**对话发送 `POST /api/v1/tasks/{task_id}/turns` → `AgentTurnCoordinator` → DSH `run(prompt)`；DSH 被 `cobble-model-only.yml` 关闭全部工具插件，工具事件直接判 `model.tool_bypass_rejected`，无 DSH→ToolBroker 桥；默认 `harness.enabled=false`，当前环境 overlay 解析失败，Playwright 记录 `503 model.runtime_unavailable`（`harness/patches/cobble-model-only.yml`；`harness/dsh_runtime.py:458-471`；`control-plane/config/app.yaml:68-77`；`var/evidence/frontend/playwright-phase5/playwright-results.json:18-19,67`）。
3. **唯一接 ToolBroker 的模型循环是 API-only：**`POST /api/v1/tasks/{id}/orchestrate` 串 planner turn→`parse_planner_output`→`TaskIntent`→ToolBroker→worker turn；前端 grep 0 调用；且 planner 模板是散文式 plan，解析器只接受严格 JSON `{"intents":[...]}`，stable prefix 的工具目录只有 `<tool_catalog .../>` 占位（`control-plane/src/cobble/components/agent_orchestrator.py:75-366`；`prompts/templates/planner/1.0.0.yaml:9-11`；`agent/intents.py:28-49`；`prompts/registry.py:438-459`）。
4. **Go core 的自主循环也不在工作台里：**`./start.sh workbench` 默认不启动 core；`--with-core` 才以 `selfheal run` 启动；core 的 `challenges/intents` 与 BFF 的 `tasks/sessions` 是两套；core `cobble run` 只写旧 `challenges(pid)`/intents/facts，不写 `workbench_challenges`，运行期图/资产为空（当前 core `graph_edges=0`、`challenge_assets=0`；`start.sh:631-719,1088-1100`；`var/analysis/cobble-workbench.md` §2.3）。
5. **单写者/单事实源已被实质打破：**Project/Challenge/reopen/flag/graph/secret 已部分回迁 core；但 Case/Task/Session/Turn/Usage/ToolRun/Approval/Evidence/Artifact/Report/Configuration 仍是 BFF 自写；core 另有自己的 run 账本/证据链；两库挑战交集仅 28（BFF 48 ∩ core 57，当前工作区实测），BFF 导入的附件只落 BFF（core `workbench_challenge_attachments=0`）。这是 ADR-0029/0031 尚未闭合的部分（`var/analysis/cobble-workbench.md` §2.3）。
6. **工具是两套权威、两套执行路径：**BFF `tools.yaml` 20 个 action（19 个有 handler，`network.summary` 缺 handler；含 shell/web/subagent/device/frida/jadx/MCP），Python handler 直接跑宿主进程；core `tools/manifest.json` 22 个 worker 工具（`file/strings/readelf/tshark/.../python_script`），经 Go shim+Python one-shot worker 执行。BFF 工作台无法调用 core 的 22 个 worker 工具；core `run` 也不走 BFF handler（`control-plane/config/tools.yaml`；`tools/manifest.json`；`cobble-workbench` §4.1）。
7. **技能体系目前是“标题级路由”：**51 张卡片只注入 `id|title|tags`，`cards/*.md` 正文与 712 个 references 运行期无读取方；`max_loaded_body_bytes` 是死字段；references manifest 为 Windows 反斜杠路径（Linux 0/637 可解析）；`binary-reverse` sha256 失配（`internal/skills/skills.go:69-122`；`internal/state/orchestrator.go:669-677`；`var/analysis/cobble-core.md` §4）。
8. **core 的攻击面很窄：**22 工具/5 namespace；`full` profile 声明的 `device/frida/shell/subagent` 无 core 工具，仅 WARN；`python_script` 实际硬编码 20s（manifest/Go 为 300s）；`curl` 仅 GET/POST/HEAD 且 `-o /dev/null` 不返回 body；无浏览器/Playwright、无 gdb/pwn 专用工具、无 adb/frida（core）。工作台侧虽有 shell/web/subagent/device/frida/jadx handler，但不在 core `run` 链，也不在对话里（`tools/manifest.json`；`worker/handlers/run_tool.py:595-665,772-795`；`cobble-core` §7）。
9. **工作台 UI 壳完整、中文/错误/幂等/无障碍工程扎实，但产品闭环依赖种子数据：**12 路由、约 8.6k 行 TS/TSX、typed i18n（约 1100 键）、错误码→中文+技术详情折叠、data-testid、SSE+15s 轮询回退均真实；缺 Project 创建/编辑/归档、空题新建、附件上传（composer 禁用）、Skills/Workspace/Contest Import/登录/审计/日志页；当前 DB 4 份报告全部 `failed`（`report.markdown_invalid`），DSH live 用例 skip，图边/资产 live 为 0（`var/analysis/cobble-workbench.md` §5；`var/evidence/frontend/playwright-phase5/`）。
10. **Cobble 的真正优势必须保留：**平台自动拉题/提交/早停/round polling、严格 flag grounding+replay+循环证据拒绝、ToolBroker 审批/租约/幂等/审计哈希链、RLIMIT/进程组/离线工具链、双图+证据+报告、中文工作台/错误治理、selfheal、模型分层解析/密钥库。**缺的是 prtseek 那套交互式、长时、多 Agent、宽工具的执行内核与围绕它的 UX。**

---

## 1. 运行拓扑：三套状态、两套 Agent 循环、两套工具权威

```text
Browser (React 18 / Vite 6 / React Query; 12 hash routes)
  │ REST /api/v1/** (142 router routes + health = 143) + SSE /workbench/events + polling fallback
  ▼
control-plane FastAPI (Python 3.14; default 127.0.0.1:8765; serves frontend/dist)
  ├─ BFF SQLite control-plane/data/cobble.sqlite3 (当前工作区实际仍是 legacy cairnre.sqlite3 回退)
  │     projects/challenges/cases/tasks/sessions/turns/messages/evidence/artifacts/reports/
  │     tool_runs/approvals/leases/llm_calls/config_resources/mcp_tool_definitions/audit_events/...
  ├─ BFF ToolBroker (Python handlers: shell/web/subagent/device/frida/jadx/MCP)
  ├─ HarnessControl → DSH Python SDK (default disabled; model-only patch; no tools)
  │     └─ DSH session JSONL.zstd → read-only mirror → BFF dsh_sessions/events
  └─ CoreRunner: subprocess `bin/cobble <verb>` per request (60s timeout)
        └─ core SQLite var/data/cobble.db (schema v16): projects/workbench_challenges/...
           intents/facts/artifacts/flag_*/submissions/secrets + run state

独立进程：cobble run / selfheal run（start.sh 默认或 --with-core）
  └─ autonomous contest loop → var/data/cobble.db + var/data/sessions/round-*/events.jsonl
     （不写 BFF tasks/sessions；不出现在工作台）
```

启动模式（`start.sh`）：

| 命令 | 行为 | 关键点 |
|---|---|---|
| `./start.sh workbench` | 启动 FastAPI + 静态前端；**默认不启动 core**；`--with-core` 才 `selfheal run`；`--dev` 另起 Vite | `start.sh:631-736,1088-1100` |
| `./start.sh run` | `validate → required_files → build → cobble run`，前台 | `start.sh:1101-1114` |
| `./start.sh start` / `selfheal` | `cobble selfheal run` 包裹 `cobble run`；`--with-workbench` 附带工作台 | `start.sh:1129-1142`；`cmd/cobble/main.go:541-580` |
| `./start.sh check` | env/文件/构建 + `profile-check` + `platform-check` + workbench/runtime 检查；模型运行时仅 WARN | `start.sh:1069-1087` |

---

## 2. Go core（`cmd/cobble` + `internal/*`）

### 2.1 形态与命令

- 单进程短生命周期 CLI + 原生 SQLite（modernc，无 CGO）；**没有 HTTP server/daemon**；BFF 每次通过子进程调用 `wb-*`/`secret-*`/`mcp-*`/`graph` 等 JSON 动词（`cmd/cobble/main.go:50-585`；`core/runner.py:21-94`）。
- 主要命令：`run`（自主整轮）、`selfheal run`、`profile-check`、`platform-check`、`wb-*`（Workbench 域 JSON）、`graph export/hint-add`、`secret-*`（AES-256-GCM 密钥库）、`mcp-list/mcp-call`（仅 stdio）、`add/ls/runs/metrics`（legacy/M0）。**不存在** `import/report/submit/status/serve/version`（`cmd/cobble/main.go:114-585`；`cobble-core` §1.1）。
- 状态机：`internal/state/machine.go:115-369`：等题/刷新题 → 每题隔离 bootstrap（并发默认 6）→ stepwise/DAG intents → worker one-shot → submit-first → 并行 reason（按上下文 2–4）→ recovery → 早停/结束。

### 2.2 自主解题主链路（真实强项）

| 阶段 | 实现 | 证据 |
|---|---|---|
| 拉题/附件/分类 | 平台登录（摘要）、list/query/download、cookie 持久化、同源/白名单、169.254 禁访、Markdown 附件抽取；题型关键词分类 | `internal/platform/*`；`machine.go:622-744,1395-1465` |
| Bootstrap | 每题隔离一次模型调用（不跨题污染），失败写 fact 保留 active | `orchestrator.go:89-174` |
| Plan | 严格 JSON：`reasoning + challenges[{pid,verdict,candidate_flags,new_intents[{id,depends_on,direction,kind,payload,rationale}]}]`；`DisallowUnknownFields`+无尾随；支持 stepwise/依赖 DAG | `gateway/schema.go:45-119`；`orchestrator.go:513-556`；`machine.go:308-417` |
| 工具执行 | 22 个 manifest 工具；Go `__shim` 设置 `RLIMIT_AS/CPU`；`Setpgid`+kill 进程组；输出截断；worker 二次 `_seal`+killpg；Python one-shot JSON-RPC | `worker/executor.go`；`worker/shim.go:45-67`；`worker/runner.go:80-110`；`run_tool.py:302-362,827-840` |
| 证据/事实 | stdout/stderr→artifacts+chunks（FTS5）；fact+`evidence_edges`；`read_evidence` 查询；graph 资产提取 | `worker/executor.go:558-781,881-943`；`blackboard.go` |
| Grounding/提交 | 显式 `candidate flag:` 才入候选；格式策略（题面优先/全局 wrapper）；字面证据/模板 body；artifacts 证据边；循环证据拒绝；派生脚本隔离 replay 缓存；提交去重；平台结果权威；确定性 solution note | `machine.go:988-1181,1214-1279`；`grounding/*`；`state/flag_verification.go`；`solution_note.go` |
| 早停/恢复 | 全部可提交题 accepted 早停；kill-safe SQLite；`RecoverRunningIntents`；round deadline 跨重启保持；selfheal 轮内重启/诊断/受限补丁+验证+回滚 | `machine.go:960-984`；`blackboard.go:919-976`；`selfheal/*` |

### 2.3 接口/上下文与预算

- **模型接口是单 `system+user` 文本 → 单个严格 JSON plan，不是多轮 messages/原生 tool-calling**；`gateway/protocol.go` 的 `ToolCall/ToolResult/StepDecision` 无生产引用（`cobble-core` §1.4）。
- Prompt：静态 system（规则+完整工具目录含 schema）+ 每题 challenge block（题面/显式格式/技能标题）+ graph 摘要 + hints + compact facts + budget + 证据/进度 + 最近观察（≤12 条，每条 4KB）+ Known facts；按上下文窗口自适应（1M/半/1/8），deep-reason checkpoint，truncated/parse retry（`orchestrator.go:513-1276`）。
- 预算：`Reserve/Commit` 防并发超支；`COBBLE_TOTAL_TOKEN_HARD_LIMIT` 生效；**per-challenge 仅 soft 限额**；`SetChallengeHardLimit`/`SetRecoveryLimit` 无生产调用点 → `RecoveryReason` 在 `cobble run` 不可达（`main.go:281-291`；`machine.go:747-760,928-955`；`gateway/budget.go:77-194`）。
- `model_calls` 账本 + `model-calls.jsonl` 原始审计；`python_script` 20s 硬上限（与 manifest 300s 不一致）；`curl` 无 body；无浏览器/Playwright；无 pwn/gdb 专用工具（`cobble-core` §2/§7）。

### 2.4 数据模型与 Workbench 域

- SQLite v16（32 表）：`meta, intents, challenges, facts, tool_runs, submissions, artifacts, artifact_chunks(_fts), evidence_edges, progress_state, context_summaries, memories(_fts), flag_candidates, flag_derivations, model_calls, tool_metrics, selfheal_*, hints, graph_edges, challenge_assets, asset_anchors, projects, workbench_challenges, workbench_challenge_attachments, workbench_case_scopes, workbench_domain_events, secrets/secret_versions/secret_references`（`cobble-core` §1.9）。
- **没有** ARCHITECTURE_REALIGNMENT 里的 `cases/sessions/turns/tasks/reports/agent_profiles/model_profiles/mcp_servers/approvals/audit_chain`；这些实体/服务在 BFF 或缺失。
- Workbench 域（core）：Project/Challenge CRUD、bundle 导入、导出/重建、幂等/revision、domain events、flag 候选创建/ground/reject/提交、双图 v16/hints/资产锚点/游标分页、显式 reopen 外部反馈 fact（`internal/workbench/*`；`blackboard/graph*`、`reopen.go`）。
- 当前工作区 core 库实测：`graph_edges=0`、`challenge_assets=0`、`asset_anchors=0`、`workbench_challenge_attachments=0`、`workbench_case_scopes=0`、`intents=0`、`tool_runs=0`、`model_calls=0`（说明 core `run` 与工作台投影尚未联通；`cobble-workbench` §2.3）。

---

## 3. control-plane（FastAPI BFF）

### 3.1 规模与真实可用面

- 31 个 router 文件、**142 个 router 路由 + health = 143**；其中 `/api/v1/workbench/**` 67 个；统一错误信封 `{error:{code,message,hint,request_id}}`、`X-Request-ID`、`Idempotency-Key` 强制（workbench 写路径）、`If-Match`/revision；SSE 全局事件 + 各 scope + `Last-Event-ID`。
- BFF SQLite 31 个迁移、数十张表，覆盖 tasks/sessions/turns/usage/tool_runs/approvals/leases/reports/config/mcp_tool_definitions/prompts/context/audit/dsh mirror/idempotency/events（`cobble-workbench` §2.2/§2.3）。
- **真正完整/产品级的部分**：ModelProfile/McpServer/AgentProfile CRUD+版本回滚+健康四档+真实 probe；分层模型解析（session>task>Agent>project>global，逐字段回落）；ToolBroker 审批/租约/幂等/审计链；报告 lease/attempt/版本/重试；中文 UI/错误码/幂等；SSE+轮询回退；MCP 发现（stdio/http/sse）+ 工具定义审批；Frida 后端；密钥只写并委托 core secret store（`cobble-workbench` §2.2；`components/configuration.py`；`components/probes.py`；`components/model_resolution_service.py`）。

### 3.2 断链与缺口（核心）

1. **对话不接工具**：`/tasks/{id}/turns` 只跑 DSH 文本；ToolBroker 只在 `/orchestrate`、`/tool-calls`、MCP 工具调用与审批恢复中；前端不调用 `/orchestrate`（见 §4）。
2. **orchestrate 契约不闭合**：planner 模板要求散文 plan，`parse_planner_output` 要严格 JSON；stable prefix 工具目录是占位符；`max_intents` 默认 3、无并行/恢复/长期状态；`worker_turn` 只是再一次 DSH 文本；无 UI（`cobble-workbench` §0-5、§2.2）。
3. **两套工具目录**：BFF 20 action（19 handler；`network.summary` 无 handler；shell/web/subagent/device/frida/jadx/MCP）≠ core 22 worker 工具；BFF 自跑宿主进程，不经 Go shim/worker；`subagent.spawn` 只建 child task 行，无执行者（`cobble-workbench` §4）。
4. **MCP**：配置/发现/审批完整；**执行仅 stdio**；UI 只能建 http/sse，新建 stdio 被拒；从 UI 新建的 MCP 无法执行；工具调用审批按 server+schema 一次性授权（`cobble-workbench` §4.2）。
5. **报告**：后端 lease/attempt/markdown 校验/fallback 完整；但前端 `createReport` 恒传 `evidence_ids=[]`；无证据选择/编辑/归档/版本列表；当前库 4 份报告全 `failed`（`report.markdown_invalid`），确定性 fallback 未开；Reporter 需 readonly+role=reporter（`ReportsView.tsx:126`；`cobble-workbench` §2.2/§5.1）。
6. **Project/Challenge 管理面缺位**：后端有 POST/PATCH/archive，但前端无创建/编辑/归档 UI；无空白 Challenge 新建；无平台拉题/同步；导入 bundle 要求已有 project；bundle 的 Case/附件只写 BFF 不写 core；`NewConversationDialog` 需已有 case → 全新 DB 无法从 UI 走通“导入题目→开会话”（`cobble-workbench` §5.1/§5.3）。
7. **设置**：仅 `retentionDays` 可写；模型/MCP/Agent/工具配置分散在各自页；context-policy/prompts 无 UI；无审计页、日志页；无成本/用量页；`network.summary` 缺 handler；BFF 模型配置不注入 `cobble run`（`SettingsView.tsx:9-30`；`cobble-core` §7）。
8. **无认证/登录页**：`app.py` 无 auth 中间件，12 路由无 login/setup；仅绑定 127.0.0.1（`control-plane/src/cobble/app.py:470-560`；`frontend/src/App.tsx:24`）。

---

## 4. DSH / harness 现状

- 资产真实存在：`harness/patches/cobble-model-only.yml` 关闭全部工具插件；`cobble-fake-provider.yml`/`cobble-sdk-fake-provider.yml` 注册 `cobble-openai`/`cobble-anthropic`/`cobble-openai-responses`/`cobble-mock`（`!!js` 动态表达式）；`cobble-prompt-state.yml` + `@cobble/dsh-prompt` 插件；`cobble-sdk`/`cobble-headless` profiles；smoke 脚本（`cobble-workbench` §3.1）。
- **默认关闭**：`control-plane/config/app.yaml:68-77` `harness.enabled: false`、`provider/model: cobble-mock`；`start.sh workbench` 不设置 `COBBLE_HARNESS_ENABLED` → 默认只读工作台，`/turns` 返回 503。
- **当前环境已实证 overlay 失败**：`docs/WORKBENCH_FRONTEND.md:103-109,135` 与 `var/evidence/frontend/playwright-phase5/playwright-results.json:18-19,67` 记录 `YAMLException: unknown tag !<tag:yaml.org,2002:js>` → `503 model.runtime_unavailable`；Phase 3/4/5 的 DSH live/对话 Markdown/工具卡/图资产用例 skip。
- **DSH 不承担 Agent loop**：`DshRuntimeAdapter` 只做单次阻塞 `run(prompt, session_id)`；无迭代/工具回注；若出现 `tool/call|tool/execute` 事件直接判 `model.tool_bypass_rejected`；`cancel` 是关闭整个 runtime 进程；无 token/步骤级流式到前端（`dsh_runtime.py:165-273,315-549,458-471`；`components/workbench_sessions.py:106-152`）。
- **测试现实**：`test_harness_api.py`、`test_dsh_runtime.py`、`test_agent_turns.py` 全部注入 `FakeHarness`（只 import `HarnessError` 类型）；无真实 SDK 启动测试；m6 测的是 core worker，不是 DSH turn（`cobble-workbench` §3.3）。
- **→ 结论**：DSH 当前是“可选模型适配器 + 只读会话镜像”，**不是** Agent 内核，也没有 ToolBroker 桥；与 prtseek 的 `norma`（完整 loop/tool/compaction/transcript/hook）不在一个层级。

---

## 5. 前端工作台现状（12 路由）

- 路由：`overview, conversations, tasks, challenges, graph, reports, evidence, tools, models, mcp, agents, settings`；默认 `conversations`；hash 路由，会话可 `#conversations/<id>` 刷新恢复（`App.tsx:24-27`；`WorkbenchShell.tsx:10-23`）。
- 技术栈：React 18.3 / Vite 6 / React Query 5 / Tailwind 4 / Radix / Zustand（部分遗留）；typed i18n `zh.ts`（约 1100 键）/`errors.ts`（约 180 码）；`ErrorNotice` code→中文+技术详情折叠；`data-testid` 覆盖；`check_i18n.sh` 门禁；Playwright 1440/1024/390 三视口无溢出记录（`cobble-workbench` §5.2）。
- 页面真实可用度（详见 `cobble-workbench` §5.1 表）：
  - **概览**：6 指标 + 最近任务/报告；无时间窗/活动流/健康/图表；缓存命中/工具成功率“未投影”。
  - **对话**：三栏、搜索/新建/重命名、Markdown、工具卡跳转、审批卡、turn usage、token 明细、会话模型覆盖、滚动锚点/贴底/IntersectionObserver 加载更早；**附件禁用**；无删除/置顶/按题筛选/流式/thinking/Agent 选择/工具权限/checkpoint/evidence/report 直读；>200 轮不可达。
  - **任务**：搜索/筛选/前端 4 条分页；9 列表格；详情 5 Tab；按 `can_*` 的 pause/resume/cancel/retry；无创建/时间线/检查点/恢复/wrap-up/子任务树/模型/Agent 选择。
  - **题目**：搜索/环境筛选；bundle 导入；flag 账本（candidate/ground/reject/submit）；solved reopen；无 Project/空题/编辑/归档/平台同步/附件查看。
  - **图谱**：challenge 选择、SVG 分列、筛选、游标分页/加载更多、节点/资产/finding 检视、hint 写；live 边/资产为 0；依赖两库 challenge ID 对齐。
  - **报告**：列表/文档、状态/版本/尝试/模式、Markdown、证据引用跳转、lease 观测、失败重试、重新生成、下载；创建恒空 evidence；无编辑/归档/版本列表/zip/EXP；当前全 failed。
  - **证据**：列表/客户端搜索/筛选、详情+内容+下载；类型恒 artifact；无来源/工具/会话关联、无服务端 FTS、无类型化预览。
  - **工具**：定义目录（native+MCP）、allowlist 审批、JSON Schema 表格/原始参数执行、审批/拒绝、全局审计链、ToolRun 列表/聚焦；`network.summary` 无 handler；BFF 与 core 工具两套；执行只读页面不接对话。
  - **模型**：profile CRUD/测试/发现/健康/版本/回滚；分层解析面板与覆盖编辑；无池/故障转移/成本/用量；配置不注入 core run。
  - **MCP**：列表/编辑器（http/sse）、健康、发现 schema、版本/回滚/删除；不能建/编辑 stdio；执行只能 stdio。
  - **Agent**：列表/编辑器（name/role/model/permission/prompt/budget/timeout/concurrency/max_children）、版本/回滚/删除；tool allowlist 只读；无 validate/测试 prompt；role 自由文本；无 model_overrides。
  - **设置**：只读字段表 + retentionDays；能力表；无运行环境/数据/日志/并发/安全/更新/审计/主题。

---

## 6. 测试、门禁与可运行性

| 层 | 规模 | 真实覆盖/缺口 |
|---|---|---|
| Go unit | 239 个 `Test*` / 36 文件（state 60、blackboard 35、workbench 32、gateway 23、platform 20、selfheal 16…） | 强覆盖状态机/grounding/replay/blackboard/迁移/图/workbench/gateway/platform/selfheal；`cmd/cobble` 无单测；`internal/agents`、`internal/local` 未接线 |
| worker | 15 unittest | 工具 argv/合同/部分安全/ghidra/tshark/adapter；无 `python_script` 20s 上限/curl body/恶意输入/e2e 覆盖 |
| control-plane | 58 测试文件 / 370 用例（collect-only；grep≥313 顶层） | broker/审批/租约、任务/会话/turn、配置/MCP/模型解析、报告、DSH 可选、迁移、命名兼容；DSH 全用 FakeHarness；真实 provider/MCP 仍靠环境 |
| frontend | 12 个 vitest 文件 / ~65 用例；6 个 Playwright 脚本 1272 行 | 工具/图/报告/事件/http/错误/JSON Schema/配置；DSH live/图资产 live/对话 Markdown/工具卡 skip；附件 blocked |
| e2e | m0/m3/m4/m5/m6 | m0 基础；m3 r2 检查可能静默 skip；m4/m5 mock 平台+模型；m6 pcap 夹具缺 skip |

- 当前运行证据：Playwright Phase 5 记录 503 `model.runtime_unavailable`（对话 Markdown/工具卡/图边/资产 skip）；BFF 当前库 4 份报告全 `failed`、46 次 `llm_calls` 的 provider 全为 `cairn-mock`、配置资源 44 条全为 Phase 3/4 测试残留；两库挑战交集 28（`cobble-workbench` §2.3/§5；`var/evidence/frontend/`）。
- 本轮未复跑 `go test ./...`、`pytest`、`start.sh`、`m*_test.sh`；旧 `docs/PHASE5_STATUS.md`（已归档，见 `docs/migration/2026-12-docs-cleanup/README.md`）声称全绿的部分未独立验证。

---

## 7. 文档宣称 vs 代码实际（重点漂移）

| # | 文档/声称 | 实际 | 证据 |
|---|---|---|---|
| 1 | 工作台对话是 Agent 工作台（ARCHITECTURE_REALIGNMENT） | 对话只跑 DSH 文本；DSH model-only；默认关闭且当前 overlay 失败 | `cobble-model-only.yml`；`app.yaml:68-77`；`var/evidence/frontend/playwright-phase5/...` |
| 2 | DSH 工具调用必须经 Cobble ToolBroker（ADR-0029/0033） | core 无 DSH 集成/拦截代码；DSH 工具插件全关；检测到工具事件即拒绝；无桥 | `harness/` 全仓；`dsh_runtime.py:458-471` |
| 3 | 单写者/单事实源（ADR-0029/0031） | BFF 与 core 双库；Case/Task/Session/Turn/Usage/ToolRun/Approval/Evidence/Artifact/Report/Config 仍在 BFF；两库挑战交集 28；附件/图 live 断链 | `cobble-workbench` §2.3 |
| 4 | 新后端能力（计划/上下文/恢复/wrap-up） | API/单测存在，前端无入口；`orchestrate` 前端 0 调用；planner 模板与解析器冲突 | `cobble-workbench` §2.2/§0-5 |
| 5 | skills 按需加载参考库 | 只注入标题/标签；正文与 712 references 无读取方；references manifest 路径 Windows 反斜杠 0/637 可解析；1 张卡 hash 失配 | `internal/skills/skills.go`；`cobble-core` §4 |
| 6 | full profile 支持 device/frida/shell/subagent | core manifest 无这些工具，仅 WARN；BFF 有 handler 但不在 core run 链 | `tools/manifest.json`；`profiles/full.yaml`；`cobble-core` §7 |
| 7 | `python_script` 300s | worker 硬编码 20s；`curl` 不返回 body | `run_tool.py:625,772-795` |
| 8 | `scripts/fixtures/` 禁提交（AGENTS §4） | 实际已入库多份 fixtures；`.gitignore` 未忽略 | `git ls-files scripts/fixtures`；`cobble-core` §8 D10 |
| 9 | 工作台可管理 Project/题目/附件 | 无 Project 创建/编辑/归档 UI；无空题新建；无附件上传；bundle 需已有 project | `cobble-workbench` §5.1/§5.3 |
| 10 | 报告接地证据 | 前端创建恒传 `evidence_ids=[]`；无证据选择器；当前全 failed | `ReportsView.tsx:126`；`cobble-workbench` §2.2 |
| 11 | 模型配置由后端管理并生效 | BFF ModelProfile 不注入独立 `cobble run`；DSH 用 harness 配置；core 仅 env | 旧 `docs/PHASE5_STATUS.md:71`（已归档）；`cobble-core` §7 |
| 12 | MCP 支持 HTTP/SSE/stdio 执行 | 配置/发现全传输；执行仅 stdio；UI 只能建 http/sse | `cobble-workbench` §4.2 |

（另：`tools/wrappers/cobble-dispatch` 注释仍写 symlink 而实际硬链接；`tools/toolcheck.json` 为 2026-10-23 过期产物；`scripts/fixtures` 入库与 AGENTS 冲突；详见 `cobble-core` §8。）

---

## 8. 必须保留的 Cobble 优势与可复用资产

### 8.1 产品级优势（不要为了“像 prtseek”而丢掉）

1. **平台自动化闭环**：API 登录/拉题/下载/轮询/早停/提交/重试；当前 prtseek 无自动提交。
2. **严格 grounding 与反作弊**：显式候选、格式策略、字面证据、证据边、循环证据拒绝、派生脚本隔离 replay、提交去重、平台权威结果。
3. **工具治理与审计**：ToolBroker 审批（hash 绑定）、租约、幂等、原始 artifact、summary/preview 截断、全局哈希链审计、case 范围、secret store。
4. **资源/环境隔离**：Go shim RLIMIT、进程组 kill、worker 二次 seal、离线工具链（`tools/` 60 硬链接 + Python/rootfs/static-cli/Ghidra/JDK）、三 profile。
5. **证据/图谱/报告/中文工作台**：artifact+chunks+FTS、双图 v16/游标/reopen、报告 lease/版本、i18n/错误码/data-testid/幂等/响应式。
6. **模型治理深度**：分层模型解析、密钥只写、健康/probe/discover、配置版本/回滚（尽管尚未注入 core run）。
7. **自愈与运维**：selfheal 轮内诊断/受限补丁/验证/回滚；deploy native/systemd/Docker；离线构建。

### 8.2 可直接复用的“半成品”资产（避免从零造）

- **BFF AgentOrchestrator/TaskIntent/ToolBroker/Approval/Lease/Usage/Audit**：已有 planner→tool→worker 骨架、幂等、审批/恢复、账本；可改造成原生 Agent 运行时的事件/工具层。
- **BFF automation handlers**：`shell.run`、`web.fetch`、`subagent.spawn`（需补执行）、device/frida/jadx；可作为受治理工具适配器（但应下沉/纳入 core 或统一事件模型）。
- **DSH adapter 与 prompt-state/mirror**：可保留为可选模型运行时/诊断；若走桥接路线需补 tool bridge。
- **前端设计/工程底座**：i18n/ErrorNotice/测试 ID/React Query/SSE 回退、模型/Agent/MCP 配置页、审批/证据/报告/图谱页；可扩展为 prtseek 风格聊天+管理面。
- **Go core gateway/worker/grounding/evidence/graph/selfheal**：保留并扩展为“Agent 运行时 + 批处理”共用底座。
- **实验/验收设施**：mock platform、mock_e2e、harness_bench、Playwright 脚本、m0–m6；可扩成 CTF Agent 回归/基准。

---

## 9. 基线判断

| 问题 | 结论 |
|---|---|
| Cobble 是否具备与 prtseek 同类的交互式 CTF Agent？ | **否**。工作台无工具循环、无研究协议、无多 Agent、无附件/技能/流量；core 的自主循环又不接入工作台。 |
| Cobble 是否具备 prtseek 缺少的强能力？ | **是**。平台自动化/自动提交、grounding 反作弊、ToolBroker 治理/审计、资源隔离/离线工具链、模型分层治理、中文工作台/错误/幂等、自愈。 |
| 差距是“补页面”还是“补内核”？ | **两者都要，但内核优先**。没有原生 Agent 运行时/工具桥，补页面只能得到静态壳；没有研究协议/多 Agent/宽工具，无法复现 4h 自主解题体验。 |
| 最现实的目标形态？ | **双模一体**：保留 Contest Auto（core `run` + 平台自动提交），新增 Research Workbench（原生 Agent 会话/4 角色/长时/工具/证据/写up），共享 ToolBroker/证据/图谱/模型/审计。详见 `04-replication-plan.md`。 |
