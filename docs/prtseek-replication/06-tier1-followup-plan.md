# 06 · Tier 1 收口后的后续规划（含 AGPL 决策落地）

> 更新：2026-12-20，用户已拍板：**1）接受 AGPL-3.0；2–5 按建议；6）首期只做 Tier 1，并询问后续规划。**
> **2026-12-20 二次更新（以 07 为准）**：`norma v0.4.3` 在 AGPL 下可用（用户确认），实现上可集成 norma；Tier 2 中 findings/cases/retests/资产/公司/情报等渗透管理项不再纳入 CTF 路线，Tier 2 改为 CTF-only 深化/运维/平台化；品牌/PRTS/《使用须知》/第三方截图按合规替换/重写/隔离。**最终 P0–P5、M0–M5 与 CTF-only Tier2 以 [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md) 为准；本文保留 Tier1-only 初版与 AGPL 清单，Tier2 表旧版与 07 冲突处以 07 为准。**

---

## 0. 决策状态与假设

| 决策 | 结果 | 落地含义 |
|---|---|---|
| D0-1 许可 | **接受 AGPL-3.0** | Cobble 以 AGPL-3.0 发布/提供网络服务并履行对应源码义务；可复用 prtseek 原创代码/提示词 + `norma v0.4.3`（用户确认 AGPL 下可用，见 07）；保留版权/许可/修改声明；品牌/登录须知/第三方 IP 不当然被 AGPL 覆盖 |
| D0-2 内核 | **原生 Go core + in-process norma（按 07 最终口径）**；DSH 仅可选/诊断 | core 集成 norma loop/tool dispatch/compaction/transcript/hooks/llm，加 Cobble 研究协议/多 Agent/ToolBroker 适配；不 fork prtseek 整体 |
| D0-3 事实源 | **core 唯一写者** | Agent/Session/Turn/ToolRun/Evidence/Outcome 由 core 写；BFF 为 UI API/配置/投影；需 ADR-0034 |
| D0-4 工具安全 | **受治理宽工具面** | 授权范围内允许 Shell/文件/Web/自定义/MCP + 隔离/审批/审计；默认本机；开放局域网前先做认证 |
| D0-5 产品形态 | **双模一体** | Contest Auto（保留） + Research Workbench（新增）；保留 Cobble 优势页面；对话默认入口 |
| D0-6 范围 | **首期 Tier 1** | 完整覆盖 prtseek 活跃用户能力；Tier 2 后置并按 Gate 触发；Tier 3 不搬 |

**AGPL 关键假设（请确认）**：接受 AGPL-3.0 意味着 Cobble 本身按 AGPL-3.0 提供（若分发二进制或作为网络服务提供，须向用户提供完整对应源码与许可/修改声明）。如果只是“可以依赖 AGPL 代码但 Cobble 仍闭源分发”，则不能直接复制 prtseek 代码/提示词，需回到 clean-room 或取得单独授权。

**`norma` 口径（2026-12-20 最终）**：用户明确 `norma` 在 AGPL 下可用，最终计划按可集成/可复用 `norma` 执行（见 `07`）；M0 需归档作者/项目方授权依据，保留版权/来源/许可声明，vendor/pin v0.4.3，补丁随源码公开。若仓库暂无 LICENSE 文件，将确认依据写入 `docs/licensing/norma.md` 以便下游审计。

---

## 1. Tier 1 到底包含什么

### 1.1 Tier 1 范围（首期交付）

**A. 活跃 CTF 会话与 Agent（核心）**
- 4 角色 `triage/command/solver/writeup`（提示词可编辑/版本化；clean-room 或按 AGPL 复用并声明）；默认 4h（writeup 30min）预算；
- 原生 Agent loop：流式模型→工具→结果回注、多步、并行安全工具、取消/中断、max turns/墙钟/结算；transcript/恢复；compaction；稳定前缀；
- 研究协议：`research_status`/`research_record`/`research_recall`/`research_experiment`（`research_guide` 可后置）；证据 t-ID/hash；续研/停滞/受控重试；完成门禁；
- 多 Agent：`delegate_agent`、`delegate_agents`、`wait_agents`、`cancel_agent`；共享 RunBudget/根 deadline/并发 8/总计 24/深度 4；子会话树/继承/隔离；
- `report_outcome`（4 态/4 级，派发树/证据/产物/实验校验）；仅文字降级；writeup 角色产出 `WRITEUP.md`+EXP。

**B. 工具体系（受治理）**
- 文件：Read/Write/Edit/MultiEdit/LS/Glob/Grep；受治理 Shell（会话 workdir、资源/超时/输出、审批/审计）；观测 WebFetch；WebSearch（可 P2/P3）；
- 交互式 PTY Shell（可选）；
- 流量录制 + `traffic_search/get/blob`（P3，按 Tier1 能力项）；
- 自定义工具（shell/command/script/http）：CRUD/测试/绑定/deferred；
- 技能库：SKILL.md/脚本/参考/按需加载/可见性/使用/上传/文件编辑；
- MCP：stdio/http/sse 执行、发现、Agent 可见性、技能门控、deferred；
- 浏览器/Playwright（或 MCP 方案）；现有 22 worker 工具 + device/frida/jadx 按 profile/Agent 接入；
- 统一 ToolBroker：审批/规则/可选 LLM judge/租约/幂等/审计/证据/Artifact。

**C. 模型与上下文**
- 统一 ModelProfile 配置注入 Agent Runtime 与 `cobble run`；会话/任务/Agent/项目/全局分层解析；思考强度验证；
- 模型池/故障转移/熔断/额度/限流/重试（P5 完善）；原始记录/用量；前缀稳定/缓存观测；
- 安全：密钥只写/脱敏；workdir 不暴露 DB/traffic/evidence/归档；SSRF/内网策略；默认本机；
- 认证（若开放非本机）：首次初始化/登录/改密/登出/限速/HttpOnly/可撤销/Basic Auth；若仅本机，先以“本机单用户”威胁模型交付并明示。

**D. 工作台/UX**
- 新 `/chat`：四栏布局、会话列表、Composer/附件/题库、Agent/模型/思考强度条、missionBar、概览条、目标报告、会话文件/自动归档、转录（thinking/工具配对/结果/审批卡/懒详情）、子 Agent 侧栏、旁路提问（审批场景）；
- 管理/入口页：Agents 深度编辑（提示词版本/变量/预览/diff/收尾/可见性/模型/运行）、LLM（profile/测试/发现/健康/思考验证/池/重试/用量）、Tools（系统/自定义/绑定/测试）、Skills、Workspace、Contest Import/题库、Settings、Login/Setup、更新提示/主题/开机动画；
- 保留 Cobble 页面：Overview/Tasks/Challenges/Graph/Reports/Evidence/MCP；按新单写者模型改造/接数据；
- **Tier 1.5 最小使能面**（prtseek 自身缺页，但不做就无法用 Tier1 能力）：MCP 独立管理页（至少 stdio/http/sse 配置/发现/启停）、System Settings（流量捕获/WebSearch/池/重试/超时/代理/Python 等开关）、只读 Audit/Log/Usage 页（至少能查工具调用/审批/用量）、会话/任务归档入口；
- 视觉/响应式/无障碍：按 `03a` 设计令牌与 `03b` AC 清单；1440/1024/390 × 浅深；保留 Cobble 中文/错误码/幂等/data-testid。

**E. 竞赛与底座**
- Contest Auto 全部保留：平台拉题/下载/round 轮询/早停/grounding/replay/循环证据/提交去重/自动提交；
- ToolBroker 审批/租约/幂等/审计哈希链/secretstore/RLIMIT/进程组/离线工具链/selfheal/双图/报告/证据；
- 单写者迁移：Agent/Session/Turn/Tool/Evidence/Outcome 新域写 core；旧 BFF 数据投影/迁移/只读兼容；
- CI、合成题基准、真实模型跑、安全门禁、发布/迁移/回滚文档。

### 1.2 Tier 1 不包含（Tier 2 / Tier 3）

- **Tier 2（后置，按 Gate；CTF-only）**：通知/完整审计日志用量/归档恢复；Writeup/EXP/解题资产/CTF 基准/导出；多平台/CTFd/轮次调度/比分/团队/RBAC/跨平台；更深 CTF 工具包。findings/cases/retests/资产/公司/情报/旧 ARTEX 任务等**不纳入**（见 07 §1.2）。
- **Tier 3（不做）**：旧 ARTEX 渗透任务引擎全量、ScopeSentry、Repeater、旧发现/资产 UI、prtseek 品牌/须知/既有缺陷。`norma` 按用户确认可在 AGPL 下使用（见 07），不算 Tier3 禁用项。

> 说明：Tier 1 已覆盖 prtseek **当前 UI 可感知的全部活跃能力**，并额外补上 prtseek 自己缺失的 MCP/系统设置/审计使能页。若“全部能力”被理解为连后台不可达/旧系统也 100% 搬，则需要 Tier 2（见 §3）；但那是产品扩展，不是“像素级页面复刻”本身。

---

## 2. Tier 1-only 执行计划（M0–M5）

> 与 `04` 的 P0–P5 对应，但去掉 Tier 2 的 P5 扩展，把 P5 改为 Tier 1 收口/加固/发布；Tier 1.5 使能页并入 M3/M4。工期为 2–3 人 + AI 辅助量级估算。

| 阶段 | 周期 | 核心范围 | 主要交付 | 退出标准 |
|---|---|---|---|---|
| **M0 基础与合规** | 1–2 周 | AGPL 落地、ADR-0034、参考基线、原生 loop spike、数据/事件 schema、基准框架 | LICENSE/NOTICE/来源清单；ADR；10 页×3 视口截图；spike 报告；schema/API 规格；合成题集 | 决策/ADR 签署；spike 跑通 1 个工具循环；合规清单完成；参考截图完成 |
| **M1 原生 Agent MVP + 工具 + 对话** | 4–6 周 | loop/streaming tool dispatch/transcript/compaction/events；文件+受治理 Shell+WebFetch；模型配置注入；core 单写者写入；新 `/chat` 壳；附件/文件弹窗/停止 | core runtime + ToolBroker 扩展 + 模型适配；UI 对话/工具卡/概览基础；合成题端到端 | UI 里完成 1 道题的多步工具调用与证据/产物；取消/重启/恢复；审批/审计；无死按钮 |
| **M2 研究协议 + 四角色 + 多 Agent** | 3–4 周 | research_*/证据 t-ID/outcome/实验/停滞/续研；4 角色；delegation/wait/cancel/共享预算/子会话；writeup；UI 子 Agent 栏/概览/outcome/文件 | 研究控制器 + 角色 + 派发树 + UI；3h 模拟/故障注入；writeup 产物 | 3h 模拟续研；伪报/证据篡改/未收子任务被拒；1–6 solver；writeup 产出；基准 v1 |
| **M3 工具生态 + Tier1.5 使能页** | 4–5 周 | 流量代理/traffic_*；自定义工具；技能正文/脚本/可见性；MCP 三传输 + 最小管理页；WebSearch/浏览器/PTY；现有工具接入；规则/审批/judge | 工具链 + 管理页 + 安全用例；工具/证据/审计打通 | Web/网络/自定义/技能/MCP 用例；越界/内网/未审批/恶意脚本被拒；MCP/系统设置可用 |
| **M4 像素级 UX + 管理/认证** | 3–4 周 | `03a`/`03b` 全量；Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings/Login/Setup；主题/开机/更新；保留 Cobble 页面；移动端/视觉回归 | UI 全量 + 后端闭环；Playwright/视觉基线；认证 | AC-01..AC-63 + C-01..C-12（去掉 Tier2 项）；三视口×浅深；无死链；真实流程 |
| **M5 Tier 1 收口/加固/发布** | 3–4 周 | 模型池/故障转移/限流/重试/原始记录/用量/思考验证/前缀缓存；自动 ZIP；CI；安全红队；4h/并发 soak；真实模型基准；迁移/兼容/发布 | 发布候选 + CI + benchmark 报告 + 安全报告 + 迁移/回滚文档 | Tier1 矩阵 P0/P1 全绿；CI 全绿；真实模型/合成题达标；AGPL 合规；可发布/可部署 |

**合计**：约 18–25 周（约 4–6 个月）；**M1+M2 约 8–12 周（2–3 个月）形成可实战的交互式 Agent MVP**。按 AGPL 复用 prtseek UI/提示词/服务端逻辑 + 集成 norma，可压缩 M1/M4；单写者/ToolBroker/研究协议/真实测试仍需工期。最终以 07 的 M0–M5 为准。

### 2.1 Tier 1 验收 / 退出标准（DoD）

1. **能力**：`03-gap-matrix` 中 Tier 1 的 P0/P1 全绿；无“仅 API/仅骨架/测试替身”；Tier 1.5 使能页可用。
2. **体验**：`03a` + `03b` 的 AC/C 清单通过；像素级视觉回归（三视口×浅深）；无死链/假按钮；移动端可用。
3. **行为**：4h 模拟续研/停滞/伪报/证据篡改/多 Agent wait-cancel/未收子任务/取消/重启/仅文字降级通过；真实模型跑合成题基准。
4. **数据**：core 单写者；Agent/Session/Turn/Tool/Evidence/Outcome 无双库漂移；图/附件/报告/证据与真实链路一致；现有 Contest Auto 回归通过。
5. **安全/合规**：审批/审计/哈希链/密钥/路径/SSRF/内网/资源/认证门禁；AGPL LICENSE/NOTICE/源码义务；`norma` 按授权记录并声明；品牌/须知未照抄。
6. **交付**：可部署/可回滚/可迁移；CI 全绿；运维/使用/迁移文档；一次真实比赛/训练或 2–3 次 dry-run 记录指标（solve/time/token/证据正确性/故障率）。

---

## 3. Tier 1 之后：Gate 与 CTF-only Tier 2 后续规划（以 07 §6 为准）

> **2026-12-20 最终修订**：Tier 2 不再包含 findings/cases/retests、资产/公司/情报、漏洞复测等渗透测试管理项（用户指出其已脱离 CTF）；改为 **CTF-only 深化/运维/平台化**。完整版见 [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md) §6；下表为摘要。

### 3.1 先过 Gate，不自动开工

| Gate | 条件 | 产出/决策 |
|---|---|---|
| **G1 稳定运行** | Tier 1 发布并完成 ≥2 次真实比赛/训练或 ≥10 题基准；无 P0 级数据/安全问题 | Tier1 复盘、指标基线、用户访谈；判断是否开 Tier2 |
| **G2 需求/价值** | 有明确 CTF 场景与优先级（如无人值守赛事、writeup/EXP 沉淀、多平台/团队） | 选定 Tier2 包；评估工期/安全/合规；单独排期 |
| **G3 架构就绪** | 对应依赖已存在（core 事件/outbox、归档/快照、认证等） | 启动 P6 包；不破坏单写者/工具治理 |

### 3.2 CTF-only Tier 2 候选与顺序（触发式）

| 包 | 内容 | 触发条件 | 依赖 | 规模 | 建议阶段 |
|---|---|---|---|---|---|
| **P6a CTF 运维/可观测** | 通知（Webhook/飞书/企微/钉钉/邮件/Telegram；事件 outbox/digest/重试/限流）；完整审计/日志/用量页+导出；备份/保留/GC；会话/任务归档恢复 | 无人值守长跑、赛事运维、数据增长、合规 | core 事件/outbox、快照/归档、audit 查询；认证 | S–L | **首选** |
| **P6b CTF 知识与交付** | Writeup/EXP/解题脚本库、题目复盘/归档回放、CTF benchmark/模型对比、报告/证据导出（md/zip/csv/json）、技能/知识包 | 需要沉淀 CTF 资产/复盘/对外交付 | 报告/证据/技能/归档；基准 | M–L | 有明确需求再做 |
| **P6c CTF 自动化与规模** | 多平台/CTFd 适配器、赛事题库/导入、轮次调度/定时触发器、比分/进度看板、多用户/战队协作/RBAC、Windows/macOS 打包 | 多赛事/团队/跨平台需求 | 平台适配、scheduler/outbox、认证/RBAC、打包 | M–XL | 需求驱动 |
| **P6d CTF 工具深度** | 更深 pwn/web/crypto/mobile/forensics 工具包、浏览器集群、Agent/角色模板、自定义工具/技能生态 | 题型覆盖/能力天花板需求 | 工具/技能/浏览器/模型扩展 | M–XL | 远期/按战略 |

**排序建议**：**P6a（CTF 运维/通知/归档/审计）→ P6b（CTF 知识/Writeup/EXP/基准/导出）→ P6c（CTF 自动化/多赛事/团队/跨平台）→ P6d（CTF 工具深度）**。

**Tier 2 原则**：
- **CTF-only**：findings/cases/retests、资产/公司/情报、Repeater/ScopeSentry、旧 ARTEX 任务/探索图/资产库不纳入；若未来做授权渗透测试产品，单独 ADR/产品线；
- 每个 Tier2 包复用 core 单写者/ToolBroker/证据/审计，不允许再开第二套权威；
- 通知/调度先做持久化 outbox 再推水位线（避免 prtseek Scheduler 崩溃丢触发问题）；
- 多用户/战队需先完成认证/授权/审计模型；
- 每个 Tier2 包单独 ADR/威胁模型/验收，不混入 Tier1 导致主线失焦。

### 3.3 如果后续仍想“全量 prtseek 后台能力”

1. 先做 P6a（CTF 运维）与 P6b（CTF 知识/导出/归档）——覆盖大部分后台价值；
2. 旧任务探索图/资产/公司/情报/发现等**不复活**；若未来做授权渗透产品，另立产品线/ADR；
3. 个人后台/Repeater/ScopeSentry/toolpacks 按 CTF 用户价值逐个评估；
4. 始终保持双模一体：Contest Auto + Research Workbench 共享底座，不回到 prtseek 的双执行模型并存的复杂度。

---

## 4. AGPL-3.0 落地清单（M0 必须完成）

| # | 动作 | 说明 |
|---|---|---|
| 1 | 增加 `LICENSE`（AGPL-3.0 全文） | 与 prtseek 相同的 AGPL-3.0；保留上游版权声明 |
| 2 | 增加 `NOTICE`/`docs/licensing/provenance.md` | 记录 prtseek/ARTEX 来源、commit、复制文件/提示词/UI 片段、修改说明、对应源码获取方式 |
| 3 | 源码提供义务 | 分发二进制/提供网络服务时，向用户提供完整对应源码（仓库链接/源码包/书面 offer）；网络服务界面提供源码入口 |
| 4 | 版权头/许可头 | 被复制的 prtseek 文件保留原版权/许可；修改文件加修改声明；不要移除 AGPL 声明 |
| 5 | 禁止复制项 | prtseek 登录《使用须知》/品牌/PRTS 图形/第三方截图 → 不复制；`norma` 按用户确认/授权依据使用并声明；自写 Cobble 使用条款（法务审阅，确保与《授权 CTF/合法研究》一致） |
| 6 | 依赖清单/许可证扫描 | Go/npm/Python 依赖逐项记录许可证；CI 加 license 检查；`norma` 写入 NOTICE/provenance 与授权依据；vendor/源码随包 |
| 7 | 外部分发/服务模式确认 | 若只内网自用，仍需注意 AGPL 对“网络交互用户”的源码提供义务；若对外分发，必须随包提供源码/许可；商业闭源分发不可行（除非获单独授权） |
| 8 | 代码来源审查 | 若直接移植 prtseek UI/提示词/服务端代码：记录文件清单、是否依赖 norma、是否含第三方内容（如 Claude Code 压缩提示词不复制）；保留 AGPL 来源/修改声明 |

**重要提醒**：`norma` 按用户明确确认可在 AGPL 下使用；M0 应归档该授权依据（作者确认/邮件/公开声明），并在 NOTICE/provenance 中保留来源、版本、许可信息；若下游继续分发，仍需确保完整对应源码/许可随附。品牌/须知/第三方素材仍不因 AGPL 自动可用。

---

## 5. 建议的下一步（Tier 1 启动）

1. **本周**：确认 AGPL 范围（Cobble 整体 AGPL 发布/源码义务）与 `norma` 处理；建 `LICENSE`/`NOTICE`/ADR-0034；冻结 Tier 1 范围（含 Tier 1.5 使能页）；
2. **1–2 周**：实机 prtseek 参考截图/录屏；原生 loop 5 天 spike；数据/事件/API 规格；合成题基准；列出可 AGPL 复用 vs 自研 vs 禁用的代码清单；
3. **2–3 周**：启动 M1 垂直切片（core loop + 文件/受治理 Shell/WebFetch + UI chat）；先跑通 1 道合成题；
4. **每 2 周**：对照 `03`/`03a`/`03b` 更新进度；不把 Tier2 提前混入；
5. **M1+M2 结束**：做一次内部真实模型/题目演练，评估是否按计划继续 M3–M5 或调整范围。

---

## 6. 结论

- **只做 Tier 1 是可行的，而且足以覆盖 prtseek 当前活跃用户能力**；Tier 1.5 最小使能页（MCP/系统设置/只读审计）补齐 prtseek 自身的死链，避免“复刻了页面却打不开能力”。
- **Tier 1 后并非没有规划**：先过 G1–G3，再按 P6a→P6d 的 CTF-only Tier2 路线推进（见 07 §6）；默认首选 P6a 运维/通知/归档/审计，其次 P6b writeup/EXP/基准/导出；旧 ARTEX/渗透管理不纳入。
- **AGPL 接受后**：可复用 prtseek 原创代码/提示词/UI + `norma`（用户确认 AGPL 下可用）加速，但必须完成 AGPL 合规（LICENSE/NOTICE/源码义务/修改声明/授权依据）；品牌/须知/第三方内容仍不可照搬。
- 推荐立即进入 M0：**合规落地 + 参考基线 + 原生 loop spike + Tier1 规格/基准**；随后 M1 让“UI 里真的能带工具做题”先跑通。
