# 04 · 像素级复刻路线图（从拆解到落地）

> 本文件回答“下一步怎么走”。依据 `01-prtseek-decomposition.md`、`02-cobble-baseline.md`、`03-gap-matrix.md`、`03a-ui-ux-parity.md`。
> 工期为**量级估算**（按 2–3 名工程师 + AI 辅助、已有 Cobble 代码可复用），不是承诺；真实周期取决于 D0 决策、是否保留双模、以及 Tier 2 范围。

> **2026-12-20 最终决策**：① 接受 AGPL-3.0（Cobble 按 AGPL-3.0 发布/提供并履行源码义务）；`norma v0.4.3` 在 AGPL 下可用（用户确认），实现上可集成/复用；②–⑤ 按建议（原生 Go core + in-process norma、core 单写者、受治理宽工具面、双模一体）；⑥ 首期只做 Tier 1（含 Tier 1.5 最小使能页）；**Tier 2 改为 CTF-only 深化/运维/平台化，不再包含渗透测试管理**；品牌/PRTS/须知/第三方截图按合规替换/重写/隔离。**最终完整 P0–P5 与 M0–M5 开发计划以 [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md) 为准**；本文保留完整选项/分析/历史版本。

---

## 0. 目标定义：什么叫“像素级复刻全部能力”

建议拆成四层验收，避免“页面像了但不会解题”或“能力有了但体验不像”：

| 层 | 含义 | 验收 |
|---|---|---|
| **L1 能力对等** | prtseek 能做的事，Cobble 的 Agent 也能做：4h 研究、4 角色、多 Agent、工具/技能/自定义/MCP/流量、写 up、证据/outcome | `03-gap-matrix.md` P0/P1 项全部有真实可执行路径；合成 CTF 与实操验证 |
| **L2 行为语义对等** | 状态机/预算/完成门禁/证据等级/派发/取消/停滞/降级语义一致；不是只摆 UI | 模拟时钟/故障注入/证据篡改/多 Agent 测试；与 prtseek 对照用例 |
| **L3 体验对等（像素级）** | IA、页面、布局尺寸、组件形态、状态表达、交互流、视觉令牌、响应式、可访问性对齐 | `03a-ui-ux-parity.md` 清单逐项通过；Playwright 视觉+交互回归；实机截图对比 |
| **L4 运行/生态对等** | 认证、模型治理、通知/调度/归档/发现（按 Tier）、部署、CI、评测 | 运维/安全/CI 门禁；可选 Tier 2 清单 |

### 0.1 范围分层（建议）

| Tier | 内容 | 是否首期 |
|---|---|---|
| **Tier 1：活跃产品面** | 4 角色 CTF 会话、研究协议、多 Agent 派发、宽工具面（Shell/文件/Web/自定义/MCP/技能/流量）、模型/思考强度、工作区/附件、Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings/Login、审批/审计、自动归档 | **必须** |
| **Tier 2：高价值后台能力** | findings/cases/retests、报告/证据导出、任务/会话归档与恢复、通知（Webhook/IM/邮件）、调度/触发器、个人后台（可用会话后台替代）、toolpacks、完整审计/日志/用量页、多用户/RBAC 等 | 按 Gate 触发（见 06 §3） |
| **Tier 3：不复刻/替代** | 旧 ARTEX 任务探索图/资产/公司/情报全量、ScopeSentry、Repeater、个人助手、旧任务队列/归档全量、品牌/法律文本、prtseek 的 UI/安全缺陷 | **不做**（或按新模型替代） |

### 0.2 非目标

- 不复制 prtseek 的 PRTS/Rhodes Island 品牌、图标、登录《使用须知》文本、截图；不复制其与真实竞赛用途冲突的条款。
- 按 AGPL-3.0 合规复用 prtseek 原创代码/提示词（保留版权/许可/修改声明，履行源码义务，详见 06 §4）；**`norma` 无许可仍不复制**；品牌/登录须知/第三方内容不复制。
- 不照抄明显缺陷（无 token 流/无消息级操作/死链/工作区可删 DB/密钥明文/JWT 不可撤销/CORS 通配等）；能做好的应做好，但要先确认“像素级”是否包含缺陷。

### 0.3 成功定义（可验收）

1. 用户能在 Cobble 工作台里：导入题目/附件 → 选择 `triage`/`command`/`solver`/`writeup` → Agent 带工具持续研究（可数小时）→ 派发/收取多个 solver → 产出可回查证据与目标报告 → 生成 `WRITEUP.md`+EXP；全程可在 UI 看到执行轨迹/预算/审批/子任务/文件。
2. 同一套底座仍能运行 **Contest Auto**（平台拉题→grounding→自动提交→早停），并保留 Cobble 现有的审计/资源隔离/自愈/离线工具链优势。
3. 能力矩阵 P0/P1 无“仅文档/假按钮/测试替身”；UI 清单（03a）与视觉回归通过；CI 与真实模型/真实题目的基准可复现。

---

## 1. 先决决策（D0，必须先拍板）

### D0-1 许可与复刻方式（最高优先）

| 事实 | 影响 |
|---|---|
| prtseek 为 **AGPL-3.0**；登录须知明确衍生/网络服务须 AGPL 开源并公开完整源码（`LICENSE`；`login/page.tsx:172-178`） | 直接复制/改写 prtseek 代码并分发/提供网络服务，将触发 AGPL 义务 |
| `norma` 仓库无 LICENSE 文件；**用户明确确认其可在 AGPL 下使用**（2026-12-20）；内置压缩摘要 prompt 自称逐字移植 Claude Code（`var/analysis/norma-core.md` §9） | 可按 AGPL 集成/复用 norma；M0 归档授权依据/来源/许可；第三方 prompt 片段仍不复制 |
| Cobble 仓库当前**未见 LICENSE 文件**；无第三方声明 | 需补 AGPL LICENSE/NOTICE/源码义务/第三方清单 |

**选项：**

| 选项 | 做法 | 优点 | 风险/成本 | 建议 |
|---|---|---|---|---|
| **A. Clean-room 行为复刻** | 以本报告为规格，独立实现；不复制 prtseek/norma 源码、提示词原文、品牌/法律文本；代码审计来源 | 许可清晰；可保留 Cobble 架构/安全底座；可控 | 工作量大；需严格“规格—实现”隔离；不能用原文提示词 | 未选（AGPL 已接受） |
| **B. 整体 AGPL 化 + AGPL 复用（最终选择）** | Cobble 采用 AGPL-3.0，合规复用 prtseek 原创代码/提示词/UI + `norma v0.4.3`（用户确认可用），履行源码义务 | 实现最快（尤其“像素级”UI/提示词/研究协议/norma）；可按需移植 | 须完成 AGPL/LICENSE/NOTICE/源码/修改声明/授权依据；品牌/须知/第三方素材不可照搬；不 fork 整体 | **最终采用** |
| C. 取得书面授权/商业许可 | 联系 prtseek/norma 作者获授权 | 可合法复用 | 不确定能否获得；时间/成本 | 可并行接触，不作依赖 |
| D. 直接 fork prtseek 当 Cobble（AGPL） | 以 prtseek 为底座，把 Cobble 的 platform/grounding/审计/离线工具迁过去 | 最快获得“像素级”功能；能用现成 83k Go/17k TS | AGPL；架构/安全债/品牌冲突；Cobble 现有优势需重做；长期分叉治理难 | 仅当目标就是“尽快有一个像 prtseek 的产品”且可接受 AGPL/重做底座 |

**最终（2026-12-20）**：接受 AGPL-3.0，按 **B（整体 AGPL 化/公开源码）+ 合规复用 prtseek 原创代码/提示词/UI + `norma v0.4.3`** 执行；内核仍为原生 Go core（in-process norma，不 fork prtseek 整体、不进 DSH 主路径）。`norma` 按用户确认在 AGPL 下可用，M0 归档授权依据/来源/许可；**仍不要复制品牌/须知/第三方素材**。最终 P0–P5/M0–M5 见 07。

### D0-2 Agent 运行时架构（最关键技术决策）

| 选项 | 做法 | 边界符合性（ADR-0029/0033） | 能力上限 | 工作量/风险 | 建议 |
|---|---|---|---|---|---|
| **A. 原生 Go Agent Runtime（推荐）** | 在 Cobble core 新增 session/loop/tool dispatch/compaction/transcript/hooks/研究协议/多 Agent；ToolBroker 统一治理；core 提供本地 HTTP/SSE 或由 BFF 代理 | **最符合** core 单一执行/事实源；DSH 保持可选/只读 | 最高；与 prtseek 行为对齐可控；可复用 core gateway/evidence/flag/audit | 大（核心 ~4–6k+ Go LOC，加测试/UI）；需新 ADR | **推荐主线** |
| B. DSH + ToolBroker 桥 | 保留 DSH 作为模型/循环运行时；加插件把工具调用转给 Cobble ToolBroker；用 DSH hooks 注入研究协议/审批/证据 | 若工具/事实都回 core，可符合；但 DSH 目前 model-only、无桥；需改 ADR/DSH 边界说明 | 中高，但受 DSH 能力/版本/钩子限制；4h 续研/停滞/多 Agent/研究记忆需大量外部编排；UI 行为与 prtseek 差异难控 | 中；原型不确定；DSH 当前 overlay 还不兼容 | **可做 1–2 周技术 spike 评估，不作为默认主线** |
| C. 引入 norma 作为库 | Go 直接依赖 `norma`，复用 loop/tool/compaction | 会绕过/冲突 ToolBroker；需重写工具执行与权限/审计；`norma` 无许可；AGPL 项目依赖 | 高；与 prtseek 最接近 | 中；法律+架构风险 | **不建议** |
| D. Fork prtseek | 以 prtseek 代码为底座改造 | 违反 Cobble 现有边界/单写者（除非整体换底座）；AGPL | 最高即战力 | 大；长期双产品/品牌/安全债 | 仅作 D0-1 的备选 |

**推荐 A**；理由：prtseek 的战斗力 80% 在“宿主控制 + 工具面 + 研究协议 + 多 Agent + 轨迹 UX”，这些必须由 Cobble core 掌握才能和现有 grounding/审计/平台自动化融合；DSH 只擅长模型调用/通用 chat，当前连工具都被产品策略禁用，桥接的改造成本和不确定性不低于自研最小内核。

**若选 A，最小内核范围**（首期，不必复刻 norma 全部 20k 行）：
- 单会话循环：流式模型调用、tool_use 解析/执行/结果回注、并行安全工具、取消、最大轮次/墙钟、结算/wrapup。
- 工具契约/注册表/schema 校验/结果截断与大输出落盘；ToolBroker 统一审批/租约/幂等/审计/证据。
- Transcript（JSONL/DB）+ 恢复（丢弃未闭合 tool_use，不重放副作用）+ compaction（边界+摘要+保留尾；先内置，不做 noa）。
- Hooks（Pre/PostToolUse、Stop、UserPromptSubmit、SessionStart/End 足够）与完成门禁；研究记忆/状态注入。
- RunBudget/usage/run ledger/活动事件（SSE/增量）。

### D0-3 单一事实源（core vs BFF）

当前 BFF 与 core 双库已实测漂移（`02-cobble-baseline.md` §0-5；`cobble-workbench` §2.3）。建议：

- **core 成为以下事实的唯一写入者**：Project/Challenge/Case/Session/AgentSession/Turn/AgentRun/ToolRun/Approval/Lease/Artifact/Evidence/CandidateFlag/Submission/Outcome/Report?（Report 可先 BFF，但必须由 core 证据生成）。
- **BFF 降级为 UI API/投影/配置服务**：不直写 session/turn/tool/evidence；配置（ModelProfile/McpServer/AgentProfile）可先由 BFF 管，但 core 执行时读取同一配置源（BFF 导出/core 表）。
- **DSH 仅保留为可选模型运行时/诊断/只读镜像**，不得拥有任务/工具/证据事实。
- 这需要**新 ADR**（建议 `ADR-0034: Native Agent Runtime and Single-Writer Workbench`），并更新 `ARCHITECTURE_REALIGNMENT.md`/`AGENTS.md` 中冲突条款；在 D0 明确。

**落地策略**：不搞“大爆炸”迁移；新 Agent 域直接写 core；旧 BFF tasks/sessions 数据提供兼容投影/迁移脚本；旧任务页逐步切读 core 或冻结为只读。

### D0-4 工具与安全模型（必须重新定义）

prtseek 的战斗力依赖**几乎无限制的 Shell/HTTP/自定义工具**；Cobble 当前是**严格白名单 + 无对话工具**。要复刻能力，必须放开工具面，但不能丢掉 Cobble 的安全底座。建议模型：

| 控制 | 建议 |
|---|---|
| 目标范围 | 会话绑定 Challenge/Case 与授权范围；目标网络策略/allowlist（赛事目标 + 用户显式授权），默认拒绝内网/本机/元数据地址（WebFetch/Shell 出站统一策略） |
| 工作目录 | 每会话独立 `sessions/<id>/`；文件工具只能在该根；工具/产物/证据路径校验；不暴露 host `var/data`/DB/其他会话 |
| 执行隔离 | 受治理 Shell 使用 cgroup/namespace（或现有 shim+RLIMIT+进程组）；超时/输出/内存/并发；长时任务可配更高上限 |
| 审批/规则 | 全工具走 ToolBroker：risk 分级、规则（allow/deny/ask）、可选 LLM judge（带静态脚本快照）、人工审批；默认对破坏性/越界操作 ask/deny；对 CTF 攻击 payload 放行（不同于企业运维策略） |
| 凭据 | 密钥只写/引用；不进入 prompt/日志；证据脱敏；会话隔离；禁止把目标凭据带入其他会话 |
| 审计 | 所有工具调用/审批/文件/网络/模型调用写哈希链；保留 raw artifact；可按会话导出 |
| 认证/暴露 | 默认仅 127.0.0.1；若要局域网/公网，必须有登录/初始设置/改密/限速/HttpOnly/可撤销会话/Basic Auth/CSRF/Origin 检查；不要复制 prtseek 的 JWT/CORS 缺陷 |

**决策点**：是否允许 Agent 对比赛外目标发起网络请求？是否允许自定义工具执行任意命令？是否允许 MCP stdio 起任意进程？建议：CTF 模式下“允许（显式授权范围内）+ 强审计/审批 + 隔离”，默认关闭非必要的外部网络；由产品/法务定。

### D0-5 产品形态与 IA

- 建议**双模一体**：`Contest Auto`（现有 core run + 平台自动提交，保留后台/CLI/可选工作台视图）+ `Research Workbench`（新交互式 Agent 会话，默认入口）。两者共享 ToolBroker/Evidence/Graph/FlagLedger/Model/审计。
- IA 建议：**工作**（概览、对话、任务、题目、题库/取题、图谱）/**产出**（报告、证据、文件工作区）/**能力**（工具、技能、模型、MCP、Agent）/**系统**（设置、认证、审计/日志、更新）。保留 Cobble 已有页面；对话默认。
- 视觉：以 Cobble 现有中文/错误/数据密度为基础，引入 prtseek 的战术终端令牌（signal yellow/cyan、1–2px 圆角、无阴影、mono 标签、64px 顶栏、264/250px 列、双栏登录），但用 Cobble 品牌/图标；不复制 PRTS 图形。

### D0-6 范围与优先级

- 首期只做 Tier 1（含 Tier1.5 最小使能页：MCP 配置、系统设置、只读审计入口）；Tier 2 在 Tier1 发布并过 Gate 后按真实需求选（详见 06 §3：P6a 运维/通知/归档/审计 → P6b findings/导出 → P6c 调度/toolpacks → P6d 多用户/跨平台/旧系统）。
- 旧 ARTEX 任务系统/个人助手/Repeater/ScopeSentry 不搬；如需要“发现/复测”，按新模型重做，不复活旧引擎。

---

## 2. 目标架构（推荐方案 A）

```text
Browser (Cobble Workbench, Vite/React保留; 新聊天工作台 + 管理页 + 现有页面)
  │  REST + SSE /api/v1/**（core-owned for Agent/Session/Tool/Evidence/Outcome）
  ▼
Cobble Workbench BFF (可保留为 UI API/配置/投影；不再拥有 Agent/ToolRun/Evidence 事实)
  │ 或直接代理 core API；配置读取统一模型/Agent/MCP/技能配置
  ▼
Cobble Go Core (single writer)
  ├─ NEW: Native Agent Runtime
  │    ├─ AgentSession loop: streaming model → tool dispatch → results → resume
  │    ├─ Role/Runtime profiles: triage/command/solver/writeup + custom(optional)
  │    ├─ Research controller: research_* tools, checkpoint, continuation, stall, outcome
  │    ├─ Delegation: delegate_agent(s), wait/cancel, shared RunBudget, child sessions
  │    ├─ Context: prompt assembly, stable prefix, compaction, research summary injection
  │    ├─ Hooks: Pre/PostTool, Stop, PromptSubmit/SessionStart; completionCheck
  │    ├─ Transcript/workspace/attachments/files; run ledger/usage; event log
  │    └─ Model adapter: core gateway formats + profile resolution + retries/pool
  ├─ ToolBroker (unified; extend existing)
  │    ├─ policy/approval/risk/lease/idempotency/audit/evidence/artifact
  │    ├─ files(read/write/edit/ls/glob/grep), governed shell/PTY, observed WebFetch/WebSearch
  │    ├─ traffic capture + traffic_search/get/blob
  │    ├─ custom tools (command/script/http/shell), skills (SKILL.md/scripts), MCP (stdio/http/sse)
  │    ├─ existing 22 worker tools + device/frida/jadx (via worker or Go/Python adapters)
  │    └─ browser/Playwright adapter (MCP or dedicated runner)
  ├─ Contest Auto Engine (existing): platform pull, round polling, bootstrap/reason/intents, worker, grounding, submit, early stop
  ├─ Evidence/Graph/FlagLedger/Report/Submission/Audit (existing + extend)
  └─ SQLite (schema v17+: sessions, turns, agent_runs, tool_runs, artifacts, evidence, outcomes, research_*, model profiles/usage, approvals/audit)
  ▼
Optional DSH: diagnostic/chat only, or optional alternate model runtime (no tool/facts ownership)
```

**关键设计约束**：
1. **单写者**：Agent 会话/消息/工具/证据/outcome 只由 core 写；BFF/前端只读/转发。
2. **工具必须经 ToolBroker**：Agent 不直接起 Shell/HTTP/MCP；所有执行产生 tool_run/artifact/evidence/audit。
3. **策略与执行分离**：规则/审批/LLM judge 在 core；执行可在 Go/worker/Python adapter，但结果回 core。
4. **证据优先**：工具结果自动生成可引用 ID/hash；研究记忆/outcome 只能引用真实观察；flag 候选必须过 grounding 才能提交。
5. **可恢复/不重放副作用**：transcript/checkpoint 恢复；工具副作用不自动重放；取消/重启有明确状态。
6. **保留 Contest Auto**：批处理与交互式共享 Model/Tool/Evidence/Flag，但状态机独立，避免互相拖累。

---

## 3. 分阶段实施计划（P0–P5）

> 建议按“垂直切片”推进：每个阶段都交付 UI+core+测试+验收，不做“先写半年内核再连 UI”。

### P0 · 决策与规格（约 1–2 周）

**交付**：
- D0 六项决策记录（许可/架构/单写者/工具安全/IA/范围），新增 ADR-0034 + 修订相关 ADR/ARCHITECTURE；
- 像素级参考基线：实机运行 prtseek 截取 10 页 × 3 视口 × 浅深 + 关键状态截图/交互录屏（存 `var/evidence/prtseek-reference/`）；
- 详细 API/事件/数据模型规格（Session/Turn/AgentRun/ToolRun/Artifact/Evidence/Research/Outcome/Delegation/Approval）；
- 技术 spike（≤5 天）：原生 Go agent loop 最小原型（一次流式模型→工具→回注）vs DSH bridge 可行性验证；结论回填 ADR；
- 基准/验收框架：合成题集（reverse/log/pcap/web/crypto）、模拟时钟、模型替身、证据篡改/取消/重启用例。

**验收**：ADR 签署；规格评审；spike 能跑通至少 1 个工具循环并输出事件；参考截图完成。

### P1 · 原生 Agent Runtime MVP + 受治理工具 + 对话工作台（约 4–6 周）

**范围**：
- Core：Agent loop（流式 tool_use、并行安全工具、结果回注、取消、max turns/墙钟、settlement）；transcript/resume；compaction（内置版）；活动事件/增量 API（SSE 或轮询）；RunBudget/usage/run ledger；稳定 system 分段。
- 工具：文件 6 件套 + 受治理 Bash（会话 workdir、超时/输出/资源、审批/审计） + 观测 WebFetch + 现有 worker 工具按需接入；ToolBroker 统一策略/审批/证据/审计；模型配置从统一配置注入（profile/会话覆盖/思考强度基础）。
- 数据：core schema 迁移（sessions/turns/agent_runs/messages/events/tool_runs/artifacts/evidence/outcomes/research 目录/attachments）；core HTTP/SSE 或 BFF 代理路径。
- UI：新 `/chat` 壳（侧栏+会话列+主区+条件子 Agent 栏的骨架）；草稿/发送/停止/打断；步骤级工具卡（折叠/展开/配对）；概览条基础；模型选择；会话文件弹窗；附件上传；重命名/置顶/删除基础；保留现有 Cobble 页面入口。
- 角色：先 `solver`（或 `triage`+`solver`）单角色跑通；AgentProfile 化（DB/配置）。

**验收**：在 UI 中完成至少 1 道真实/合成 CTF 题的“导入→对话→多次工具调用→得到并核对 flag/产物→写回”；工具调用全部落 ToolRun/审批/审计/证据；取消/重启/断线可恢复；Playwright 关键路径；无死按钮。

### P2 · 研究协议 + 四角色 + 多 Agent + 目标收口（约 3–4 周）

**范围**：
- `research_record/recall/experiment/status/guide`（按需要；CTF 可先不做 guide）；t/r 证据 ID/hash；研究记忆目录/锁/脱敏/摘要注入；停滞/重复失败/受控重试；完成门禁；未收子任务阻断；4h/30min 默认预算；共享 RunBudget。
- `report_outcome`（4 态 4 级 + 派发树/证据/产物校验）；实验目录/基线/结果；与 flag 候选/grounding 关联。
- 四角色 + 角色 prompt 固定追加段（clean-room 重写）；`delegate_agent`、`delegate_agents`、`wait_agents`、`cancel_agent`；派发树/容量/深度；子会话继承/隔离；writeup 角色（WRITEUP.md+EXP）与归档/导出。
- UI：概览完整（执行/目标/耗时/token/cache/结束/调用/子任务）；目标报告 details；子 Agent 控制台；子会话链接；会话文件/归档；仅文字降级；状态字典。

**验收**：模拟时钟 3h+ 续研/停滞；`research_status` 伪报拒绝（无新证据/证据篡改/未收子任务）；4 角色协作 1–6 solver；wait 提前返回/取消收取；子任务全部 drain；writeup 产出；基准记录。

### P3 · 工具生态：流量/自定义/技能/MCP/浏览器/交互 Shell（约 4–5 周）

**范围**：
- 流量录制代理 + `traffic_search/get/blob` + 原始流量/证据快照/任务隔离/存储配额/脱敏策略（不要全量明文无限）；与 WebFetch/Shell 代理/CA 联动。
- 自定义工具（command/script/http/shell 声明）：CRUD/测试/绑定/deferred/超时/沙箱/审计；管理页。
- MCP：stdio/http/sse 执行、发现、缓存、按 Agent 可见性、技能门控、deferred schema、工具命名/审批/审计；独立 MCP 管理页（修掉 prtseek 缺失）。
- 技能：SKILL.md/frontmatter/scripts/references；按需加载（Skill 工具）；可见性/使用/miss；上传 zip/文件树/编辑/删除；把 Cobble 51 卡片升级为可加载正文/脚本的技能或保留为“知识卡”混合。
- WebSearch、浏览器/Playwright（或 MCP）、交互式 PTY Shell；现有 22 worker 工具/device/frida/jadx 接入统一 Agent 工具层（按 profile/agent 授权）。
- 安全：规则引擎/静态脚本快照/LLM judge（可先规则+审批，judge 后置）、统一绕过面检查、SSRF/内网/元数据防护、资源限制。

**验收**：Web 动态题（浏览器/HTTP/流量）、网络 pcap、自定义 script/http 工具、MCP 工具、技能脚本用例；所有调用有 tool_run/evidence/audit；安全用例（越界路径/内网/未审批/恶意脚本）通过。

### P4 · 像素级 UX 与管理面 + 认证（约 3–4 周）

**范围**：
- 按 `03a-ui-ux-parity.md` 全量：聊天四栏/Composer/附件/题库/概览/转录/子 Agent/审批详情/旁路提问；Agents 深度编辑器（提示词版本/变量/预览/diff/收尾/可见性/模型/运行）；LLM 页（含池/健康/重试/思考验证）；Tools 页（系统/自定义/绑定/测试）；Skills 页；Workspace 页；Contest Import/题库；Settings/认证（登录/初始化/改密/Basic Auth/限速/HttpOnly/可撤销）；主题/开机动画/更新提示；移动端/无障碍/视觉回归。
- 保留 Cobble 页面并整合：overview/tasks/challenges/graph/reports/evidence/mcp；项目/题目/附件管理闭环；报告接地证据/版本/导出。
- 移除/冻结 DSH 主路径的“假对话”；旧 BFF 任务/会话兼容投影或只读；清理死代码/死链。

**验收**：03a 清单逐项通过；Playwright 三视口×浅深截图 diff；交互用例覆盖关键流程；无死按钮/死链；真实 DSH/Agent 路径与视觉验收。

### P5 · 运维/生态/评测/加固（约 3–4 周；Tier1-only 时改为收口/加固/发布，见 06 M5）

**范围**：
- 模型池/故障转移/熔断/额度/限流/重试策略/原始记录/用量页/成本；思考强度探测；Flash 专用完整性（若继续 DeepSeek）；前缀缓存/会话头。
- 任务/会话归档与恢复、自动 ZIP、备份/保留/GC；通知（Webhook/飞书/企微/邮件/钉钉/Telegram 按需）；调度/触发器（可选）；audit/log 页；CI 多 OS/浏览器/容器；真实 Agent 基准与回归；安全红队/渗透测试。
- **Tier 2 不在首期**：findings/cases/retests/导出、通知、调度、toolpacks、多用户/RBAC 等按 06 §3 的 Gate 与 P6a–P6d 后置；首期 M5 只做 Tier1 收口/加固/发布。

**验收**：全量矩阵 P0/P1 无缺失；CI 全绿；基准报告；安全评审；4h/并发/长会话 soak；发布包/部署演练。

### 3.1 里程碑与规模（量级估算）

| 里程碑 | 内容 | 估算 | 可展示结果 |
|---|---|---|---|
| M0 | P0 决策/规格/参考基线/spike | 1–2 周 | 架构决策 + 技术验证 + 截图基线 |
| M1 | P1 原生 Agent MVP + 工具 + 对话壳 | 4–6 周 | UI 里能带工具做题 |
| M2 | P2 研究协议 + 4 角色 + 多 Agent | 3–4 周 | 4h 自主研究/多 Agent/取证/写 up |
| M3 | P3 流量/自定义/技能/MCP/浏览器 | 4–5 周 | 全题型工具面 |
| M4 | P4 像素级 UX/管理/认证 | 3–4 周 | 页面/交互验收通过 |
| M5 | P5 Tier1 收口/加固/发布（原 Tier2 扩展后置，见 06） | 3–4 周 | 发布候选/基准/CI |
| **合计** | 2–3 人 + AI | **约 4–6 个月**（M1+M2 约 2–3 个月可实战） | 完整像素级能力 |

> 说明：prtseek 本体约 83k 非测试 Go + 17k TS；其中大量是遗留任务/发现/归档/调度，不在 Tier 1。Cobble 已有 core/worker/evidence/audit/模型/前端底座，可省去相当部分。若选 D（fork）或 B（DSH 桥）周期会不同。

---

## 4. 关键实施细节

### 4.1 从现有资产到目标（复用清单）

| 现有资产 | 目标用法 | 需要改造 |
|---|---|---|
| `internal/state` 批处理状态机 | Contest Auto 保留；其 `Progress`/deep-reason/evidence 经验可参考 | 不直接当 Agent loop；预算 hard 限额修复 |
| `internal/gateway` | 三格式/流式/重试/审计；Agent 模型适配底座 | 接入统一 model profile/resolution；补流式工具事件完整性/用量；错误分类 |
| `internal/worker` + Python worker | 22 工具执行；受治理 Shell/文件/网络可走同 worker 或 Go handler | 扩展工具清单；`python_script` 超时/curl body/浏览器等；工具注册到统一 ToolBroker |
| `internal/blackboard` evidence/graph/flags | Agent 证据/图谱/flag 底座 | 新表/迁移 v17；工具观察 t-ID 与 hash；研究记忆/outcome/派发/审批 |
| `internal/workbench` | Project/Challenge/flag/graph 服务 | 纳入 core API；补齐 Case/Session/Turn 实体或明确归属 |
| BFF `ToolBroker`/审批/审计/lease/幂等 | 统一 ToolBroker 的安全语义 | 下沉/迁移到 core 或让 core ToolBroker 调用相同策略；去掉双权威 |
| BFF 配置/模型/MCP/Agent CRUD | 治理面 | 配置源统一，core 可读；补池/重试/思考/stdio |
| BFF automation handlers | 受治理工具适配器 | 纳入统一 ToolBroker/证据/审批；`subagent.spawn` 接派发 |
| DSH adapter/prompt state/mirror | 可选模型运行时/诊断 | 不承担 Agent loop/工具；若不用可降级/保留只读 |
| 前端 i18n/ErrorNotice/data-testid/React Query/SSE | 新 UI 工程底座 | 设计令牌/新组件/页面；保留现有页面 |
| `selfheal`/secretstore/audit/mock platform/bench | 运维/安全/评测 | 扩展 Agent 评测与 CI |

### 4.2 数据模型建议（最小集）

新增/扩展（具体表名以 code review 定）：
- `agent_sessions`（绑定 Challenge/Case/AgentProfile/ModelProfile；状态/标题/时间）、`agent_turns`/`agent_messages`（或复用 conversation 结构）、`agent_runs`（root/turn/calls/usage/state/reason/outcome）。
- `agent_events`（活动流：turn/user/text/thinking/tool_use/tool_result/result/error/intercept_request；含 seq/worker/tool/use_id/detail 引用）；`agent_tool_runs`（可复用 core tool_runs，加 session/turn/agent/tool_use_id）；`approvals`/`leases` 复用 ToolBroker；`artifacts`/`evidence` 复用 + 观察 ID/hash。
- `research_entries`/`research_observations`（或文件 `.research/` + 索引；建议文件为权威、DB 为索引，与 prtseek 语义一致）、`research_runs`（objective/criteria/next_steps/status/deadline/requests/continuations/evidence_ids/blocker/resume_when）。
- `agent_outcomes`（state/verification_level/summary/criterion/verification/evidence refs/artifacts/experiment/acceptance）、`experiments`（id/scope/dir/created）、`delegations`（parent/child/state）。
- `agent_profiles`/`agent_prompt_versions`/`agent_variables`（或复用 BFF 配置并同步）；`model_profiles`/`model_usage`/`llm_records`/`provider_health`（统一）。
- 保留 `flag_candidates`/`flag_derivations`/`submissions`/`grounding` 为唯一提交权威。

### 4.3 事件/流式协议

- 建议 core 提供 `GET /api/v1/agent/sessions/{id}/events?since=seq`（SSE 或增量 JSON），事件带 seq、稳定排序、心跳、Last-Event-ID；前端可轮询回退。
- 事件至少：turn.started/user.message/assistant.delta(可选)/assistant.text/tool_use/tool_result/approval.request/approval.decided/usage/run.state/outcome/error；保留 summary/detail 懒加载（避免大 payload 全量推）。
- 工具结果大输出存 artifact/evidence，只推摘要+ID；UI 展开时按需取详情（与 prtseek 的 `fetchDetail` 一致）。
- 取消/中断：`POST .../stop`、`POST .../messages {interrupt:true}`；服务端保证旧轮释放后再写新消息，状态不清空；恢复不重放。

### 4.4 研究协议实现细节

- 先做“最小强制”：`research_status` + Stop/外循环 + 3 次无新证据 stalled + 共享 deadline/RunBudget；`research_record/recall` + t-ID/hash；`report_outcome` 校验。`research_experiment` 与 4 级验证可 P2 后半。
- 不要把 `report_outcome` 当判题：它与 Cobble grounding/flag ledger 是两层；`verified` 只代表“Agent 按 criterion 验证”，平台 accepted 仍由 grounding/提交回执决定。
- CTF 角色固定追加段需 clean-room 重写（不要抄 prtseek 提示词原文）；但保留“flag 收敛链/最小区分实验/禁止原样重试/证据等级”语义。
- 研究记忆可做成文件（`.research/`）+ DB 索引，便于审计/回放/导入；必须加锁/原子写/脱敏/限额（参考 prtseek 的容量上限）。

### 4.5 工具安全实现细节

- 统一 `ToolBroker` 决策点：**先策略（规则/风险/scope/审批）→ 再执行 → 再证据/审计**；所有工具（含 MCP/custom/skill/builtin）必须经过，禁止在 handler 内绕过内层执行（修正 prtseek 的 custom command 绕过问题）。
- 为 Bash/Shell 保存“命令+脚本快照+工作目录+环境+代理+退出码+输出 hash”；对 LLM judge 提供静态脚本快照（可后置，先规则+审批）。
- WebFetch/Shell/MCP 网络统一出口策略：目标 allowlist/scope、私有地址/云元数据拒绝（CTF 需访问比赛目标，不照搬 BFF `allow_private=true` 默认；按会话 profile 配置）、重定向校验、证书策略。
- 审批体验：`ask` 在 UI 中显示审批卡+详情；超时策略明确；审批绑定参数 hash；禁止“盲批准”。
- 资源：Shell 用 cgroup/namespace（至少 RLIMIT+进程组）；输出/磁盘配额；长时任务/大文件策略；定期清理/归档。
- 认证：如果仅 127.0.0.1 且单用户，可先不做登录但必须写清威胁模型；一旦局域网/多人访问，先做认证再开放工具面。

---

## 5. 验收与评测体系

### 5.1 功能/交互验收

- `03-gap-matrix.md`：P0/P1 行全部有真实实现/测试/演示；不接受“API 有但 UI 无”或“UI 有但后端 mock”。
- `03a-ui-ux-parity.md`：逐 ID 勾选 + Playwright 截图/交互；三视口×浅深；死链/空态/错误态检查。
- 每阶段 DoD：Go/Python/前端单测 + 集成/Playwright + 手动演示 + 文档更新 + 无回归。

### 5.2 CTF Agent 基准（必须做，避免自欺）

- **合成题集**：reverse（ELF/pyc）、crypto（RSA/编码）、forensics（pcap/log/zip）、misc（隐写）、Web（本地靶场：HTTP/JS/表单/目录）、pwn（基础栈/ROP，若工具允许）。
- **模拟时钟**：3h/4h 续研；停滞/失败/恢复/取消；多 Agent 1–6；权限/预算；证据篡改；子任务遗留。
- **真实模型跑**：至少 DeepSeek v4.1 flash 与一个备选模型；记录 solve rate、时间、token/cache、工具调用数、首次成功时间、伪完成率、恢复成功率、证据正确性、成本。
- **对照**：同一题集跑 prtseek（在合法授权环境）作为参考，而不是只看 Cobble 自测；不公开/不夸大未验证结果。
- **回归**：模型/协议替身用于 CI 稳定性；真实模型用于周期性 benchmark；两者分开标注（prtseek CHANGELOG 也明确“协议替身不等于真实能力”）。

### 5.3 安全/可靠性门禁

- 工具越界（路径/内网/元数据/符号链接）、审批绕过、自定义工具/MCP 内层执行、注入（题面/工具输出/技能/MCP 返回）不得改变系统策略；
- 认证/CSRF/Origin/限速/会话撤销/JWT 存储；密钥只写/日志脱敏/证据脱敏；
- 取消/崩溃/重启/DB 关闭竞态；长时/并发/内存/磁盘；归档/清理；
- 所有工具/审批/文件/网络/模型调用审计可验证。

---

## 6. 风险与缓解

| # | 风险 | 影响 | 缓解 |
|---|---|---|---|
| R1 | 许可/合规（AGPL/norma 无许可/品牌/须知） | 发布/商业风险 | D0 决策；clean-room；法务审阅；不复制品牌/须知；记录来源与授权 |
| R2 | “像素级”范围失控（83k Go+17k TS+后台旧系统） | 工期爆炸 | 分层 Tier 1/2/3；先 P0–P2；旧系统不搬；按能力而非代码行数验收 |
| R3 | 安全模型冲突：宽工具面 vs Cobble 严格白名单 | 要么打不开能力，要么引入 RCE/越界风险 | D0-4 新模型；统一 ToolBroker；隔离/审批/审计；威胁建模；红队 |
| R4 | 单写者/双库漂移继续 | 数据不一致/UI 不可信 | D0-3 ADR；新 Agent 域先单写；迁移/投影/测试；不双写 |
| R5 | DSH 方案误判（若选 B） | 时间浪费/能力受限 | P0 5 天 spike；先验证工具桥/取消/研究协议；不行立即回 A |
| R6 | 长会话成本/上下文爆炸 | 4h 不可持续/账单高 | 稳定前缀/缓存、compact、按需披露、预算/调用上限、模型成本观测；DeepSeek Flash 适配 |
| R7 | 真实模型能力依赖 | 换模型效果下降/基准不达预期 | 不把某模型优化当架构；模型池/可配；真实模型 benchmark；提示词可编辑 |
| R8 | 稳定性（4h/多 Agent/取消/重启/归档） | 丢数据/伪完成/副作用重放 | 单写/事务/outbox/幂等/恢复不重放；模拟时钟+故障注入；soak |
| R9 | UI 工作量/视觉回归 | 像了但不可用/漏状态 | 03a 清单+截图基线+Playwright 在每阶段；避免“先做页面再接后端” |
| R10 | 工程治理（CI/测试/文档） | 迭代回归 | P0 即建 CI/基准；测试分层（unit/integration/e2e/live）；文档状态区分实现/目标 |
| R11 | 遗留任务/发现/归档需求 | 范围蔓延 | 明确 Tier 2/3；先做 CTF 主闭环；用户确认后再开 |

---

## 7. 前 30/60/90 天建议

**前 30 天（P0 + P1 启动）**
- D0 六项拍板；ADR-0034；参考截图/清单；原生 loop spike；统一会话/事件/证据 schema；
- 拆出 core `internal/agent` 最小包（session/loop/tool dispatch/transcript/compaction/events）；
- 工具：文件 6 件套 + 受治理 Shell（会话 workdir/审批/审计）+ WebFetch；模型 profile 注入；
- 前端新 `/chat` 壳：会话列/消息/工具卡/Composer/停止；先跑通 1 个合成题。

**60 天（P1 收尾 + P2 启动）**
- 工具回注/多步/流式事件/恢复/取消/附件/会话文件；ToolBroker 统一治理；
- research_status/record/recall/停滞/续研；4 角色初版；delegate/wait/cancel；共享预算；
- 子 Agent 侧栏 + 概览 + outcome；Playwright 关键流程；基准 v0。

**90 天（P2 收尾/P3 启动）**
- 3h+ 模拟续研/伪报/证据篡改/多 Agent/写入 writeup；真实模型跑合成题；
- 流量/自定义工具/技能/MCP/浏览器选型与起步；CI/安全门禁；
- 与 prtseek 同题对照（合法环境）；评估是否继续 P4/P5。

---

## 8. 已拍板问题（2026-12-20 决策记录）

| # | 问题 | 决策/落地 |
|---|---|---|
| 1 | 复刻方式：clean-room / AGPL 化 / 授权 / fork？ | **接受 AGPL-3.0**：Cobble 按 AGPL 合规（LICENSE/NOTICE/源码义务）；可复用 prtseek 原创代码/提示词；`norma` 无许可仍不复制；不 fork 整体 |
| 2 | 内核：原生 Go / DSH 桥 / norma / fork？ | **原生 Go Agent Runtime**；DSH 仅可选/诊断 |
| 3 | 事实源：core 唯一写者？ | **是**；BFF 降为 UI/配置/投影；新增 ADR-0034 |
| 4 | 工具安全：允许受治理 Shell/自定义/MCP/网络到什么程度？ | CTF 授权范围内允许 + 隔离/审批/审计；默认仅本机；出站按 scope/白名单 |
| 5 | 产品形态：双模（Contest Auto + Research Workbench）还是只做其一？ | **双模一体**，共享底座；保留 Cobble 优势 |
| 6 | 范围：只 Tier 1，还是含 Tier 2（发现/通知/调度/归档）？ | **首期只 Tier 1**；Tier 1.5 最小使能页纳入；Tier 2 按 Gate 触发（详见 06） |
| 7 | “像素级”是否包含 prtseek 的缺陷/品牌/须知？ | **不包含**：复刻有效能力与视觉语言，修缺陷、换品牌、法务重写须知 |

---

## 9. 结论

- 目标不是“把 Cobble 改成 prtseek”，而是 **把 prtseek 的交互式长时 CTF 研究能力，长在 Cobble 的平台自动化/grounding/治理/隔离底座上**。
- 先决条件是 D0 六项决策（尤其许可、内核、单写者、工具安全）；否则会在错误底座上堆功能。
- 最短可实战路径：**P0（1–2 周）+ P1（4–6 周）+ P2（3–4 周）≈ 2–3 个月**，得到一个能在 UI 里跑 4h 研究/四角色/多 Agent/工具/证据/outcome/writeup 的 Agent；完整像素级管理面/工具生态/运维约再加 2–3 个月。
- 期间必须坚持：**单一事实源、工具必须经 ToolBroker、证据/flag grounding 不被 Agent 报告替代、真实模型/真实题基准、每阶段 UI 与后端一起验收**。
