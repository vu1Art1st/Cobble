# 07 · 最终开发计划：P0–P5 与 M0–M5（AGPL 复用 + norma 集成 + CTF-only）

> 更新：2026-12-20 最终口径。  
> 决策：① Cobble 整体按 AGPL-3.0 发布/提供并履行源码义务；`norma v0.4.3` 在 AGPL 下可用（按用户明确确认，M0 归档授权依据）；② 原生 Go 内核（core 单写者 + ToolBroker + 双模一体）；③ 品牌/PRTS/《使用须知》/第三方截图按合规方式替换/重写/隔离；④ 首期只做 Tier 1（含 Tier 1.5 最小使能页）；⑤ **Tier 2 改为 CTF-only 深化与运维/平台化，不再包含渗透测试管理**。
> 本文为最终计划；[`04-replication-plan.md`](04-replication-plan.md) 保留完整选项/分析，[`06-tier1-followup-plan.md`](06-tier1-followup-plan.md) 保留 Tier1-only 初版与 AGPL 清单；与本文冲突处以本文为准。

---

## 0. 决策落地后的实现策略（重要变化）

AGPL-3.0 接受 + `norma` 可用，改变了“实现路径”，但**不改变架构边界**：

| 项 | 原（clean-room 假设） | 最终（AGPL 复用） |
|---|---|---|
| Agent 循环/工具调度/压缩/transcript/hooks | 自研最小内核 | **优先集成 `norma v0.4.3`**（in-process Go SDK，vendor/固定版本，AGPL 声明与来源记录）；仅对 Cobble 特有边界做适配/必要补丁 |
| prtseek 的 CTF 逻辑/提示词/UI | 仅行为参考，重写 | **可选择性移植**（AGPL 允许）：CTF 提示词、研究控制器/研究记忆、`report_outcome`/派发逻辑、guard/intercept、流量/自定义工具/技能管理、UI 组件/CSS；必须按 Cobble core 单写者/ToolBroker 重构并保留来源/修改声明 |
| 不移植部分 | — | prtseek 的 ARTEX/渗透域（tasks/exploration/findings/cases/retests/assets/companies/intel/Repeater/ScopeSentry）、品牌/PRTS 资产/登录须知/第三方截图；`norma` 中与 prtseek 业务耦合的实现按需裁剪 |
| 内核形态 | 原生 Go | **原生 Go core + in-process norma**；DSH 仍只做可选/诊断，不承担工具/事实；不 fork prtseek 整体 |
| 工具执行 | 自研 ToolBroker 扩展 | **所有 norma `CoreTool.Run` 统一走 Cobble ToolBroker**（策略/审批/租约/幂等/审计/证据）；禁止直连 Bash/HTTP/MCP 绕过 |
| 模型 | 自研适配 | 优先复用 norma `llm` + 移植 prtseek Flash/Responses 适配/限流/配额；Cobble 分层模型解析/密钥/健康作为上层；批处理 gateway 保留 |
| 前端 | 重写 prtseek 风格 | 保留 Cobble Vite/React 18 工作台底座；**移植/适配 prtseek 的 chat 组件/CSS（AGPL）**；替换品牌/文案/须知；不引入 Next 运行时；保留 Cobble 页面 |

**核心理由**：`norma` 是 prtseek 循环/工具/压缩/hooks 的成熟底座（约 20k 行非测试 Go），AGPL 可用后直接节省最大的一块工期；prtseek 的 CTF 研究控制器/派发/outcome/UI 是“像素级能力”的直接来源；但直接 fork prtseek 会带回双执行模型、双库、pentest 遗产与架构冲突，因此采用 **“原生 core 架构 + AGPL 选择性复用 + norma 集成”**。

---

## 1. 范围边界（最终版）

### 1.1 Tier 1（首期必须；含 Tier 1.5 使能页）

| 类别 | 内容 |
|---|---|
| **核心会话/Agent** | 4 角色 `triage/command/solver/writeup`；4h/30min 默认预算；norma loop + 流式工具执行/回注；取消/中断/恢复；transcript/compaction/稳定前缀；仅文字降级；writeup 产出 `WRITEUP.md`+EXP |
| **研究协议** | `research_status`/`record`/`recall`/`experiment`（`guide` 可后置）；t-ID/哈希/脱敏；续研/停滞/同参失败阻断/受控重试；`report_outcome` 四态四级；未收子任务门禁 |
| **多 Agent** | `delegate_agent`、`delegate_agents`（1–6 solver）、`wait_agents`、`cancel_agent`；共享 RunBudget（默认 200 可配）/根 deadline/并发 8/总计 24/深度 4；子会话继承/隔离/收口 |
| **工具** | 受治理 Shell、文件 6 件套、观测 WebFetch、WebSearch、交互 PTY、流量录库+`traffic_*`、自定义 command/script/http/shell、技能库（SKILL.md/脚本/可见性/使用/上传）、MCP（stdio/http/sse/发现/延迟/技能门控）、浏览器/Playwright、现有 22 worker 工具 + device/frida/jadx 接入 |
| **模型/上下文** | 统一 ModelProfile 注入；分层解析/会话覆盖/思考强度验证；norma llm + Flash/Responses 适配；池/故障转移/熔断/额度/限流/重试/原始记录/用量；前缀缓存/会话头；密钥只写；审计/脱敏 |
| **UI/UX** | 新 `/chat` 四栏+概览+转录+审批+子 Agent+附件/题库/文件；Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings；Login/Setup/改密/Basic Auth；主题/开机/更新；保留 Cobble 页面（Overview/Tasks/Challenges/Graph/Reports/Evidence/MCP） |
| **平台/治理** | Contest Auto（自动拉题/提交/早停/grounding/replay/循环证据/去重）；ToolBroker 审批/租约/幂等/哈希链审计/secretstore；RLIMIT/进程组/离线工具链/selfheal；双图/报告/证据；AGPL 合规 |
| **Tier 1.5 最小使能页** | MCP 独立管理页（stdin/http/sse 配置/发现/启停）；System Settings（流量/搜索/模型池/重试/超时/代理/Python 等）；只读 Audit/Log/Usage 入口；会话/任务归档入口（自动 ZIP 之外的最小查看/下载）。**理由**：prtseek 自己缺这些页，但不做 Tier1 能力无法开启/排障 |

### 1.2 Tier 2（Tier 1 发布后，Gate 触发；**CTF-only**）

**先纠正**：上一版 Tier 2 的 findings/cases/retests、资产/公司/情报、漏洞复测等属于**渗透测试/ARTEX 遗产**，不应进入 CTF 产品主线。最终 Tier 2 只保留与 CTF 直接相关的深化与运维/平台化：

| 包 | 内容 | 触发条件 |
|---|---|---|
| **P6a CTF 运维/可观测** | 通知（Webhook/飞书/企微/钉钉/邮件/Telegram；事件 outbox/digest/重试/限流）；完整审计/日志/用量页+导出；备份/保留/GC；会话/任务归档恢复 | 无人值守长跑、赛事运维、数据增长、合规 |
| **P6b CTF 知识与交付** | Writeup/EXP/解题脚本库、题目复盘、题目/会话归档回放、CTF benchmark/模型对比、报告/证据导出（md/zip/csv/json）；CTF 知识/技能包 | 需要沉淀 CTF 资产/复盘/对外交付 |
| **P6c CTF 自动化与规模** | 多平台/CTFd 适配器、赛事题库导入、轮次调度/定时触发器、比分/进度看板、多用户/战队协作/RBAC、跨平台（Windows/macOS）打包 | 多赛事/团队/跨平台需求 |
| **P6d CTF 工具深度** | 更深 pwn/web/crypto/mobile/forensics 工具包/浏览器集群、agent/角色模板、自定义工具/技能生态、模型池扩展 | 题型覆盖/能力天花板需求 |

### 1.3 明确非目标（Non-Goals）

- **渗透测试/ARTEX 遗产**：`tasks` 探索图/资产/公司/情报/findings/cases/retests/Repeater/ScopeSentry/Auto 平台工具/旧任务归档/个人后台等；不复活、不移植。若未来要做“授权渗透测试平台”，单独 ADR/产品线，不混入 CTF 主线。
- **旧 ARTEX 渗透任务引擎**、旧发现/资产 UI、旧任务调度/归档全量。
- **品牌/PRTS/PRTSEEK 图形、Arknights/Rhodes Island 资产、prtseek 登录《使用须知》、第三方活动截图/排名图**；只作内部参考，不随产品/文档分发。
- **prtseek 已知缺陷**：无 token 流（可改进）、无消息级复制/重试/编辑（可改进）、死链（MCP/系统配置）、自定义工具删无确认、工作区可删 DB、密钥明文、JWT 不可撤销、CORS 通配等。

---

## 2. 目标架构（最终）

```text
Browser (Cobble Vite/React 工作台; 移植/适配 prtseek chat 组件/CSS; 替换品牌)
  │  REST + SSE /api/v1/**  （Agent/Session/Turn/Tool/Evidence/Outcome 由 core 实时提供）
  ▼
UI 网关 / BFF
  ├─ 同源代理 core Agent/Tool/Evidence/Outcome/Approval API（或前端直连 core；M0 定）
  ├─ 配置/项目管理/现有 Cobble 页面（逐步回迁/投影；不写 Agent/工具/证据事实）
  └─ 只读投影/兼容旧界面；DSH 仅诊断/可选
  ▼
Cobble Go Core（唯一事实源/唯一写入者）
  ├─ Agent Runtime: norma v0.4.3（AGPL；agentcore/harness/compaction/transcript/hooks/llm）+ Cobble 适配层
  │    ├─ CoreTool → ToolBroker（所有工具执行）；HookRunner（研究协议/Guard/审批/完成门禁）
  │    ├─ 研究控制器/记忆（移植+重构 prtseek ctf_research/research_memory/research_progress/run_budget）
  │    ├─ 多 Agent 派发（移植+重构 ctf_execution：delegate/wait/cancel/共享预算/子会话）
  │    ├─ report_outcome/验证等级（移植+重构 ctf_outcome）
  │    ├─ transcript/工作区/附件/事件/run ledger/usage；稳定前缀/压缩
  │    └─ model provider（norma llm + 移植 Flash/Responses 适配/限流 + Cobble 分层解析/健康/池）
  ├─ ToolBroker（统一治理）: policy/approval/lease/idempotency/audit/evidence/artifact
  │    ├─ file/open shell/observed WebFetch/WebSearch/PTTY
  │    ├─ traffic proxy + traffic_*；custom tools；skills；MCP stdio/http/sse；browser/Playwright
  │    ├─ 22 worker tools + device/frida/jadx adapter（经 worker 或 core/Python adapter）
  │    └─ rules/static script snapshot/LLM judge/approval UI/审计哈希链
  ├─ Contest Auto Engine（保留）: platform/round/bootstrap/reason/intents/worker/grounding/submit/early-stop
  ├─ Evidence/Graph/FlagLedger/Report/Submission/Audit/SecretStore/Selfheal（保留+扩展）
  └─ SQLite（v17+）：sessions/turns/agent_runs/agent_events/tool_runs/artifacts/evidence/outcomes/research/delegations/approvals/leases/model_profiles/usage/traffic...
```

**关键约束**：
1. **core 单写者**：Agent/Session/Turn/Tool/Evidence/Outcome/Research/Traffic/Approval 只由 core 写；BFF/UI 只代理/投影；旧 BFF 表迁移/只读兼容。
2. **所有工具经 ToolBroker**：包括 norma 默认工具（Read/Bash/WebFetch 等）与 prtseek 移植工具；不能在 handler 内绕过（修掉 prtseek 自定义 command 内层 Bash 等缺口）。
3. **AGPL 合规**：复用代码/提示词保留来源/许可/修改声明；`norma` 来源/授权依据记录；源码提供；品牌/须知/截图按 §5 处理。
4. **双模共享底座**：Contest Auto 与 Research Workbench 共享模型/工具/证据/flag/审计；状态机独立；不合并成单一循环。
5. **不做 pentest 资产/发现域**：不把 prtseek 的 assets/companies/findings/cases/retests 带入；CTF 交付围绕 flag/writeup/EXP/evidence。

---

## 3. 最终 P0–P5（能力阶段）

> P = 产品/能力阶段（做什么、达到什么状态）。M0–M5 是与之对应的交付里程碑（见 §4）。

| 阶段 | 目标/产品状态 | 范围（关键项） | 退出/交付 |
|---|---|---|---|
| **P0 基础、合规与架构** | 法律/架构/复用/规格基线就绪；不交付用户功能（除 spike） | AGPL LICENSE/NOTICE/provenance/品牌与须知方案/侵权隔离；ADR-0034（norma 集成+core 单写者+ToolBroker+双模+CTF-only）；复用清单（norma/prtseek adopt/adapt/drop）；数据/事件/API/安全规格；norma+ToolBroker+core 事件 spike；参考截图/基准 | 合规包+ADR+复用清单+规格+spike 演示+参考基线+合成题基准框架 |
| **P1 Agent 运行时与对话 MVP** | 用户能在工作台里用真正会用工具的 CTF Agent 做多步分析（先单角色/默认 CTF 角色） | norma 集成（loop/streaming tool dispatch/compaction/transcript/hooks/llm）；CoreTool→ToolBroker；文件+受治理 Shell+观测 WebFetch；核模型 profile 注入；core sessions/turns/events/tool/evidence/outcome 最小集+API/SSE；UI chat 壳（会话列表/Composer/附件/工具卡/停止/文件/模型）；现有页面保留；自动 ZIP 基础 | UI 中完成合成题多步工具调用与证据/产物；取消/重启/恢复；审批/审计/单写者；无死按钮；现有 Contest Auto 回归 |
| **P2 CTF 研究协议与多 Agent** | 4 角色、4h 长时研究、多 Agent 协作、证据收口与 writeup 可用 | 移植/重构 research_*、t-ID/哈希、续研/停滞/同参阻断/受控重试、report_outcome/4 级/实验隔离；4 角色与 prompt；delegate_agent(s)/wait/cancel/共享预算/子会话树；writeup/自动归档；UI 概览/目标报告/子 Agent 栏/文件/仅文字降级/状态字典 | 3h 模拟/伪报拒绝/证据篡改/多 Agent 1–6/取消收取/writeup；基准 v1 |
| **P3 CTF 工具生态与安全治理** | 全题型工具面与可配置安全治理可用 | 流量代理/traffic_*；自定义工具；SKILL.md/脚本/可见性/上传/统计；MCP stdio/http/sse + 最小管理页；WebSearch；浏览器/Playwright；交互 PTY；现有 worker/device/frida/jadx 接入；规则/脚本快照/LLM judge/审批/审计；网络/SSRF/隔离；System Settings/只读 Audit/Log/Usage；安全红队 | Web/网络/逆向/密码/杂项/移动合成用例；自定义/技能/MCP/流量全链路；攻击性/越界/绕过测试通过 |
| **P4 像素级 UX、管理与品牌/认证** | 活跃 prtseek 工作台体验 + Cobble 治理页 + 认证/合规品牌完成 | 移植/适配 prtseek chat 组件/CSS/布局/交互（AGPL）；`03a`/`03b` 全量；Agents 深度编辑器/LLM/Tools/Skills/Workspace/Contest Import/Settings；Login/Setup/改密/Basic Auth；主题/开机/更新（Cobble 品牌）；保留 Cobble 页面；移动端/视觉回归；Cobble 自有《使用须知》/源码链接/商标声明 | AC-01..AC-63 + C-01..C-12（Tier1 项）；三视口×浅深视觉回归；品牌/法务签核；认证/安全测试 |
| **P5 Tier 1 收口、CTF 基准与发布** | Tier 1 可发布/可运维/可验证 | 模型池/故障转移/熔断/额度/限流/重试/原始记录/用量/思考强度/前缀缓存/Flash 适配；auto ZIP/归档入口；CI（多 OS/浏览器/容器）；安全审计/红队；4h/并发 soak；真实模型 CTF benchmark；迁移/回滚/兼容；发布包/文档/源码提供 | Tier1 P0/P1 全绿；CI 全绿；真实模型 benchmark 报告；安全报告；AGPL 审计通过；RC/发布 |

**范围说明**：P0–P5 只覆盖 Tier 1（含 Tier 1.5）；Tier 2（P6a–P6d CTF-only）在 P5 后按 Gate 启动，详见 §6；非目标项不进入任何阶段。

---

## 4. 最终 M0–M5 开发计划（交付里程碑）

### 4.1 团队与节奏（假设）

- 规模：2–3 名工程师（1 名 core/runtime + 1 名 tools/security + 1 名 frontend/UX；QA/合规/基准可兼职或由 AI 辅助）；Tech Lead 兼架构/合规；
- 节奏：1 周迭代、双周 demo/门禁；每阶段结束 Gate 评审；范围变更走变更记录；
- 依赖：P0 完成前不写大规模产品代码；每个 M 必须同时交付 core/UI/测试/验收；
- 工期为量级估算；AGPL 复用可减少 M1/M2/M4 的编码量，但 **norma 集成、ToolBroker 统一、单写者、UI 适配、真实测试** 是硬成本。

### 4.2 里程碑总表

| 里程碑 | 对应 | 周期 | 核心工作流（WBS 摘要） | 交付/门禁 |
|---|---|---|---|---|
| **M0 基础与合规** | P0 | 1–2 周 | 合规包；ADR/架构；复用清单/norma vendor；数据/事件/API/安全规格；spike（norma loop→ToolBroker→core events/evidence）；参考截图/基准 | G0：合规/ADR/复用清单/规格评审；spike 演示；参考基线+基准框架；Tier1 范围冻结 |
| **M1 Agent MVP** | P1 | 4–6 周 | norma 集成与适配；ToolBroker CoreTool/文件/Shell/WebFetch；模型 profile 注入/Provider；core schema/API/SSE/单写者；UI chat 壳（移植/适配）；附件/工作区/停止/恢复；基础测试 | G1：UI 多步工具解题 demo；工具审计/证据；取消/重启；现有页面/Contest Auto 回归；无死按钮 |
| **M2 研究与多 Agent** | P2 | 3–4 周 | 研究记忆/控制器/status/续研/停滞；outcome/实验/等级；4 角色/prompts；派发/共享预算/子会话/收口；writeup/自动 ZIP；UI 概览/子 Agent/文件/降级；模拟时钟/故障注入 | G2：3h 模拟；伪报/证据篡改/未收子任务拒绝；1–6 solver/wait/cancel；writeup；基准 v1 |
| **M3 工具生态与治理** | P3 | 4–5 周 | 流量；自定义；技能；MCP+最小管理页；WebSearch/浏览器/PTY；现有工具/device/frida；规则/脚本快照/judge/审批；网络/SSRF/隔离；System Settings/Audit；红队 | G3：全题型合成用例；自定义/技能/MCP/流量；越界/绕过/注入/审批测试；单写者/审计/证据全链路 |
| **M4 像素 UX/管理/品牌/认证** | P4 | 3–4 周 | 移植/适配 prtseek chat/CSS/交互；Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings；Login/Setup/Basic Auth；主题/开机/更新（Cobble 品牌）；Cobble 页面整合；移动端/视觉回归；须知/源码链接 | G4：AC/C 验收；三视口×浅深；品牌/法务签核；认证/路由/错误/空态；无死链/假按钮 |
| **M5 Tier1 收口/基准/发布** | P5 | 3–4 周 | 模型池/故障/限额/重试/原始记录/用量/思考/前缀/Flash；archive 入口；CI；安全/性能/4h soak；真实模型 benchmark；迁移/回滚/发布/源码包 | G5：Tier1 全绿；CI 全绿；真实模型 benchmark；安全报告；AGPL 审计；RC/发布 |

**总工期**：约 18–25 周（4–6 个月）；**M1+M2 ≈ 8–12 周（2–3 个月）**交付可实战交互式 Agent MVP；M3–M5 补全 Tier1 全量体验/工具/发布。

### 4.3 各里程碑 WBS 与依赖

**M0（1–2 周）**
- WP0.1 合规：`LICENSE`（AGPL-3.0）、`NOTICE`、`docs/licensing/provenance.md`、`TRADEMARKS/BRAND`、内部参考隔离；记录 `norma` 授权依据、prtseek/ARTEX 来源、复用清单、源码提供方式；依赖：无；输出：合规包。
- WP0.2 架构：ADR-0034（norma in-process + core 单写者 + ToolBroker + 双模 + CTF-only）；修订 0029/0031/0033 冲突条款；API/事件/数据/安全模型；输出：ADR+规格。
- WP0.3 复用审计：prtseek 模块 adopt/adapt/drop 表（含 prompt/UI/研究/派发/outcome/流量/guard/skills）；`norma v0.4.3` vendor/pin + patch 策略；排除 pentest 域/品牌/须知/截图；输出：清单+许可证/来源记录。
- WP0.4 数据/事件/API：sessions/turns/agent_runs/events/tool_runs/artifacts/evidence/outcomes/research/delegations/approvals/leases/model_profiles/usage；SSE/轮询语义；单写者与 BFF 边界；输出：schema/contract。
- WP0.5 Spike：norma `agentcore.Session` + Cobble CoreTool→ToolBroker（1 个受治理 Shell/文件工具）+ core 事件/证据/模型 provider；验证取消/恢复/权限/工具回注；输出：可运行 spike+结论。
- WP0.6 参考与基准：实机 prtseek 截 10 页×3 视口×浅深+关键状态（内部 `var/evidence/prtseek-reference/`）；合成题集/模拟时钟/模型替身/基准框架；输出：基线+脚手架。
- **Gate G0**：合规/ADR/复用/规格通过；spike 演示；基线/基准就绪；Tier1 范围/验收冻结。

**M1（4–6 周）**
- WP1.1 Runtime：集成 norma agentcore/harness/compaction/transcript/hooks/llm；Cobble 适配；流式事件映射；取消/超时/结算；稳定前缀；依赖 WP0.5。
- WP1.2 ToolBroker：CoreTool→ToolBroker；文件 6 件套；受治理 Shell（workdir/超时/资源/审批/审计/网络策略）；观测 WebFetch；ToolRun/Artifact/Evidence；依赖 WP0.2/0.4。
- WP1.3 模型与数据：ModelProfile 解析注入；provider（norma llm/gateway/Flash 适配按需）；sessions/turns/events/tool/evidence/outcome 最小集；core HTTP/SSE；BFF 代理/旧表兼容；依赖 WP0.4。
- WP1.4 UI：移植/适配 prtseek chat 组件/CSS 到 Cobble Vite（品牌替换）；会话列表/Composer/附件/模型选择/转录工具卡/停止/文件弹窗/概览基础；现有 Cobble 页面保留；依赖 WP0.6/1.1/1.3。
- WP1.5 QA：合成题端到端；取消/重启/恢复；审批/审计/证据；单写者/回归；依赖全部。
- **Gate G1**：见 §4.2。

**M2（3–4 周）**
- WP2.1 研究记忆/控制器：移植+重构 research_memory/research_progress/ctf_research/research_runtime/run_budget；t-ID/哈希/脱敏/锁/上限；stop/续研/停滞；依赖 WP1.1。
- WP2.2 Outcome/实验：移植+重构 ctf_outcome/实验隔离/4 级验证；与 flag 候选/grounding/报告关联；依赖 WP2.1。
- WP2.3 角色/prompt：4 角色 seed/DB/默认 4h/30min；AGPL 移植 prompt+清理品牌；AgentProfile/变量/版本基础；依赖 WP1.1。
- WP2.4 多 Agent：移植+重构 ctf_execution 派发/共享预算/wait/cancel/子会话/收口/继承；依赖 WP2.1/2.3。
- WP2.5 Writeup/归档：writeup 角色、WRITEUP/EXP、自动 ZIP、文件入口；依赖 WP2.2/2.4。
- WP2.6 UI：概览完整/目标报告/子 Agent 栏/子会话/文件/降级/状态；依赖 WP2.1–2.5。
- WP2.7 测试：模拟 3h/伪报/证据篡改/多 Agent/取消/重启/基准 v1；依赖全部。
- **Gate G2**。

**M3（4–5 周）**
- WP3.1 流量：MITM/CA/traffic 库/FTS/blob/证据快照/traffic_*；任务隔离/配额/脱敏策略；依赖 WP1.2。
- WP3.2 自定义工具：command/script/http/shell；CRUD/test/bind/deferred；经 ToolBroker（不绕过）；依赖 WP1.2。
- WP3.3 技能：SKILL.md/frontmatter/scripts/references/Skill 元工具/可见性/MCP 门控/使用/miss/上传 zip/文件树；依赖 WP1.2/2.3。
- WP3.4 MCP：stdio/http/sse 执行/发现/缓存/可见性/deferred；最小 MCP 页；依赖 WP1.2/3.3。
- WP3.5 Web/PTY：WebSearch；浏览器/Playwright（或 MCP）；交互 PTY；依赖 WP1.2。
- WP3.6 现有工具接入：22 worker 工具/device/frida/jadx 按 profile/Agent；统一 ToolRun/Evidence/Audit；依赖 WP1.2。
- WP3.7 治理：规则/静态脚本快照/LLM judge/审批 UI/风险分级/SSRF/内网/资源；红队；修 prtseek 绕过面；依赖 WP1.2。
- WP3.8 Tier1.5：System Settings、只读 Audit/Log/Usage、归档入口；依赖 WP1.3/3.1。
- WP3.9 测试：全题型合成用例/攻击性测试/性能。
- **Gate G3**。

**M4（3–4 周）**
- WP4.1 Chat UX 全量：03a/03b 条目；转录/审批详情/子 Agent/旁路提问/会话列表/概览/文件/移动端；依赖 M2/M3。
- WP4.2 管理页：Agents（提示词版本/变量/预览/diff/收尾/可见性/模型/运行）、LLM、Tools、Skills、Workspace、Contest Import、Settings；依赖 M3。
- WP4.3 认证/条款：Login/Setup/改密/登出/Basic Auth/限速/HttpOnly/可撤销；Cobble 自有《使用须知》+源码/许可链接；依赖 M0 合规。
- WP4.4 品牌/视觉：Cobble 品牌替换 PRTS；主题/开机/更新（Cobble）；设计令牌/响应式/无障碍；视觉回归。
- WP4.5 现有页面整合：Overview/Tasks/Challenges/Graph/Reports/Evidence/MCP 与新数据/单写者；修复报告证据/图/任务投影；依赖 WP1.3/M3。
- WP4.6 QA：Playwright/截图 diff/AC-01..63/C-01..12（Tier1 项）/品牌法务签核。
- **Gate G4**。

**M5（3–4 周）**
- WP5.1 模型韧性：池/故障转移/熔断/额度/限流/重试/原始记录/用量/思考验证/前缀缓存/Flash 适配；依赖 WP1.3。
- WP5.2 归档/运维：自动 ZIP 完善/归档入口/保留/备份；依赖 M2/M3。
- WP5.3 CI/安全/性能：多 OS/浏览器/容器 CI；安全审计/红队；4h/并发 soak；故障注入；依赖 M1–M4。
- WP5.4 CTF 基准：真实模型跑合成题/对照；记录 solve rate/time/token/证据正确性；依赖 M2/M3。
- WP5.5 发布：迁移/兼容/回滚/发布包/源码提供/使用文档；AGPL 审计；依赖全部。
- **Gate G5 / Tier1 Release**。

### 4.4 关键路径与并行

- **关键路径**：M0 合规/ADR/复用 → M1 norma+ToolBroker+core 单写者+chat 垂直切片 → M2 研究协议/多 Agent → M3 工具生态/治理 → M4 像素/管理/认证 → M5 发布。
- **可并行**：合规/参考截图（M0 起）；UI 组件移植/设计（M0 后半–M4）；基准/合成题（M0 起）；流量/技能/MCP/浏览器（M3 内并行）；模型/CI/安全（M5 与 M3/M4 后段重叠）。
- **不可跳过的硬门**：core 单写者、ToolBroker 统一、研究协议伪报/证据校验、真实模型 benchmark、AGPL/品牌合规、CI。

---

## 5. 品牌 / PRTS / 《使用须知》/ 第三方截图 / AGPL 合规处理（M0 落地）

| 对象 | 处理方式 | 交付/验收 |
|---|---|---|
| **产品名称/品牌** | 仅使用 **Cobble** 名称/Logo/图标；不使用 `prtseek`、`PRTS`、`Rhodes Island`/Arknights 标志、`PrtsMark`、PRTSEEK 字标、`PRTS / INITIALIZING`、原开机动画品牌；可参考视觉语言/布局（AGPL 代码）但换 Cobble 品牌、图标、文案、启动动画 | 品牌审计通过；无第三方商标/资产；Cobble 品牌规范 |
| **PRTS/Arknights 图形/图标/截图** | 不复制 `prtsseek-mark.svg`、`prtseek.ico`、登录图、PRTS 图形；自有图标/字样由设计产出；必要时用中性几何图形 | 仓库/构建产物/文档无 PRTS 资产 |
| **登录《使用须知》/免责声明** | **不复制 prtseek 文本**；由法务起草 Cobble 自有条款：授权 CTF/合法安全研究用途、禁止未授权攻击、AGPL/源码/第三方声明、责任限制、隐私/数据（本地为主）、条款变更；确保不与竞赛/授权研究用途自相矛盾；登录同意交互可参考但需法务审阅 | 法务签核 `TERMS_OF_USE.md` + UI 同意；不出现 prtseek 原文/冲突条款 |
| **第三方截图/排名图/README 图** | `docs/images/hhb-2026-ranking.jpg`、`prtseek-login.png` 等仅作内部参考（`var/evidence/prtseek-reference/`，忽略、不可分发）；不进入 Cobble docs/frontend/release；发布截图用 Cobble 实机新图 | 发布包/文档 grep 无第三方截图；内部参考隔离 |
| **prtseek/ARTEX 代码/IP** | AGPL-3.0 合规复用：保留原版权/许可头、列出复制/修改文件、在 NOTICE/provenance 记录来源 commit/AGPL；修改文件加声明；按网络服务/分发提供源码；不复制 pentest 域代码（按范围） | `LICENSE`、`NOTICE`、`provenance.md`、源码链接/包、文件头审计 |
| **norma** | 按用户确认可在 AGPL 下使用；vendor/pin v0.4.3；保留版权/许可/来源；在 NOTICE/provenance 记录作者、版本、AGPL 使用依据（建议归档作者确认/公开声明）；修改/补丁随源码公开；若仓库无 LICENSE 文件，将确认依据写入 `docs/licensing/norma.md` 以便审计 | `docs/licensing/norma.md`、NOTICE、vendor/源码；合规审计 |
| **依赖许可** | Go/npm/Python 依赖逐项扫描；与 AGPL 兼容；不引入不兼容/无许可依赖；CI license check；生成第三方清单 | `THIRD_PARTY_NOTICES`；CI 门禁 |
| **源码提供/网络服务** | 若分发二进制：随包/书面提供完整对应源码；若作为网络服务：页面/设置/About 提供源码获取链接与 LICENSE/NOTICE；修改声明；用户可通过网络获取对应版本源码 | About/Settings“源码与许可”入口；发布包/服务验收 |
| **UI 中品牌残留** | 替换 `prtseek`/`PRTS`/`PERSONAL RESEARCH TERMINAL`/`TACTICAL // CTF`（改用 Cobble 口号）/原提示词中的 prtseek 1.2 等；保留通用术语（OPERATOR/CTF CONTROL 等可按需改） | 品牌 grep 审计；视觉回归 |
| **提示词/文档署名** | 移植的 CTF prompts/研究协议保留 AGPL 归属与修改说明；文档中“参考 prtseek”仅作事实性/名义性引用，不暗示作者/赛事背书；不复制其“第一名”宣传素材 | 引用规范/NOTICE；法务审阅 |

**注**：以上为工程/合规执行方案，不替代正式法律意见；M0 需法务/负责人对 `LICENSE/NOTICE/TERMS/brand` 做一次签核。

---

## 6. Tier 1 之后：Gate 与 CTF-only Tier 2（P6a–P6d）

- **Gate G6**：Tier1 发布 + ≥2 次真实比赛/训练或 ≥10 题基准 + 无 P0 数据/安全问题 + 用户需求确认；才启动 Tier2。
- **P6a CTF 运维/可观测**（首选）：通知（Webhook/飞书/企微/钉钉/邮件/Telegram，outbox/digest/重试/限流）；完整审计/日志/用量页+导出；备份/保留/GC；会话/任务归档恢复。
- **P6b CTF 知识与交付**：Writeup/EXP/脚本库、题目复盘/归档回放、CTF benchmark/模型对比、报告/证据导出（md/zip/csv/json）、技能/知识包。
- **P6c CTF 自动化与规模**：多平台/CTFd 适配器、赛事题库/导入、轮次调度/定时触发器、比分/进度看板、多用户/战队/RBAC、Windows/macOS。
- **P6d CTF 工具深度**：更深 pwn/web/crypto/mobile/forensics 工具包、浏览器集群、Agent/角色模板、自定义工具/技能生态。
- **明确不做**：findings/cases/retests、资产/公司/情报、Repeater、ScopeSentry、ARTEX 任务/探索图/旧归档、授权渗透平台功能；若未来做，单独产品线/ADR。

---

## 7. 验收、风险与启动

### 7.1 验收总则

- P_i/M_i 对应的 `03-gap-matrix` Tier1 项全绿；`03a`/`03b` AC+C（Tier1 项）通过；无“API-only/假按钮/测试替身”。
- 每阶段 Gate：功能 demo + 自动化测试 + 安全/合规 + 文档/状态更新；M5 加真实模型 benchmark/安全/AGPL 审计。
- 指标：solve rate、时间、token/cache、工具调用/成功率、伪完成率、恢复成功率、证据正确性、UI 视觉 diff、P0 缺陷数。

### 7.2 主要风险与缓解

| 风险 | 缓解 |
|---|---|
| norma 集成/版本/补丁风险 | vendor/pin v0.4.3；适配层隔离；spike 先验证 loop/工具回注/取消/压缩；补丁清单可审计；必要时自研最小 loop 备选 |
| ToolBroker 统一与性能 | CoreTool 包装 + 明确策略顺序；基准/超时/并发；禁止内层绕过；审批/审计测试 |
| 单写者迁移/旧 BFF 兼容 | 新域只写 core；旧表投影/只读/迁移脚本；回归现有页面/Contest Auto；M0 定义边界 |
| AGPL/品牌/条款合规 | M0 完成合规包+法务签核；grep/CI 审计；内部参考隔离；不复制第三方素材 |
| UI 移植到 Vite/React 18 的兼容性 | 先组件清单/依赖评估；按需升级 React 19；保留 Cobble 既有页面；视觉回归；不引入 Next 运行时 |
| 范围蔓延（Tier2/pentest） | 本文 Non-Goals 明确；Gate 控制；Tier2 仅 CTF-only；变更走 ADR/评审 |
| 真实模型/4h 成本与稳定性 | 稳定前缀/缓存/compact/预算；真实 benchmark；soak/故障注入；模型池/降级 |

### 7.3 立即启动（M0 第一周）

1. 确认并归档：AGPL 合规包、`norma` 授权依据/来源、品牌/条款/截图处理方案；
2. 写 ADR-0034 + 复用清单（norma/prtseek adopt/adapt/drop）+ 数据/事件/API/安全规格；
3. 拉起 spike：norma loop → Cobble ToolBroker（受治理 Shell/文件）→ core 事件/证据 → UI 最小回放；
4. 取参考基线（内部截图/录屏）+ 合成题/模拟时钟/模型替身基准；
5. 冻结 Tier 1/Tier1.5 范围与 `03b` 验收；“照抄/改进”缺陷表定稿。

**结论**：最终计划 = **原生 Go core + norma（AGPL）+ prtseek CTF 逻辑选择性复用 + core 单写者/ToolBroker + 双模 + CTF-only Tier1**；M0–M5 约 18–25 周，M1+M2 约 8–12 周出可实战 MVP；Tier 1 后按 Gate 进入 CTF-only P6a–P6d，明确不扩展到渗透测试。
