# prtseek 对标拆解与复刻路线（第一步交付）

> 日期：2026-12-20（Asia/Shanghai）
> 基线：prtseek `v2.1.0`（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，依赖 `norma v0.4.3`） vs Cobble `codex/frontend-phase5` HEAD `f2c1e3d`。
> 范围：**只做拆解与对照，不改产品代码**；本目录为分析文档。原始证据草稿在 `var/analysis/*.md`（`var/` 已忽略）。

> **2026-12-20 决策已定（最终口径）**：① 接受 AGPL-3.0（Cobble 按 AGPL-3.0 发布/提供并履行源码义务）；`norma v0.4.3` 在 AGPL 下可用（按用户明确确认，M0 归档授权依据），实现上可集成 norma；②–⑤ 按建议（原生 Go core + norma in-process、core 单写者、受治理宽工具面、双模一体）；⑥ 首期只做 **Tier 1**（含 Tier 1.5 最小使能页）；**Tier 2 改为 CTF-only 深化/运维，不再包含渗透测试管理**。品牌/PRTS/《使用须知》/第三方截图按合规方式替换/重写/隔离。**最终完整 P0–P5 与 M0–M5 开发计划见 [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md)。**

---

## 一句话结论

**prtseek 的制胜壁垒不是某个工具或某句 prompt，而是“宿主强制的研究协议 + 多 Agent 收敛 + 宽工具面 + 证据驱动收口 + 执行轨迹 UX”的组合；Cobble 当前恰好缺这一整套交互式 Agent 内核，而它自己的平台自动化、grounding、工具治理/审计、资源隔离、离线工具链、模型分层治理又是 prtseek 没有的。** 正确目标不是把 Cobble 改成 prtseek 的复制品，而是 **把 prtseek 的交互式长时 CTF 研究能力，长在 Cobble 的比赛执行/安全治理底座上**。

---

## 1. prtseek 为什么能打（拆解后的核心发现）

1. **产品是“单题研究终端”，不是普通聊天**：4 个固定角色 `triage/command/solver/writeup`；10 个页面；对话主区原生展示 thinking/工具成对/审批/子 Agent/预算/目标/文件/归档；不是只给最终回答（`01-prtseek-decomposition.md` §2、§7；`03a-ui-ux-parity.md`）。
2. **4 小时不是靠模型自律，而是宿主强制**：默认 4h 单轮单一 deadline（writeup 30min）；SDK 轮次/时长/收尾被清零；模型文字结尾只是阶段检查点；`research_status` 是唯一合规出口；无新工具证据连续 3 次结束检查判 `stalled`；未收子任务阻断收口（`agent/ctf_research.go:89-128,229-252,405-495`；`server/ctf_execution.go:132-145`）。
3. **证据收口是结构性校验，不只是 prompt**：`research_status(completed)` 必须引用本次 run 新产生的成功观察（SHA256 仍匹配）；`report_outcome` 校验派发树、证据字节完整性、非派发类成功观察、产物路径、独立复现的基线/结果顺序与实验目录。**但它是 Agent 报告，不是判题**；`report_outcome` 也非强制调用（`server/ctf_outcome.go:95-322`；`agent/ctf_research.go:254-336`）。
4. **多 Agent 是受控派发**：`command` 可 `delegate_agents` 1–6 个互补 solver；同时 8、总计 24、深度 4、根回合共享 200 次逻辑调用（可配至 100000）；`wait_agents` 任一结果即返回、`cancel_agent` 停子树；子继承父模型/强度/语言/根 deadline，但独立会话目录与研究记忆；父可引用后代证据，子不能引用祖先（`server/ctf_execution.go:20-35,147-491`）。
5. **工具面宽且按需披露**：Bash/文件 8 件套 + 观测 WebFetch + WebSearch + 交互式 PTY Shell + 自定义 command/script/http/shell + MCP（stdio/http/sse）+ 技能库（SKILL.md/脚本/可见性/MCP 门控）+ 流量录库/traffic_* + 研究/派发/交付工具；MCP/自定义 deferred 只暴露名字、schema 按需取（`agent/chat.go:181-206`；`server/assembly.go:26-202`；`traffic/traffic.go`）。
6. **上下文/成本控制**：`Now` 固定、`NowTurn` 实时；稳定 system 分段 + 缓存断点；deferred/skill 按需披露；大输出落盘只回摘要；研究记忆只注入 ≤14KB 摘要并在压缩后请求边界重新注入；SessionHeader 做粘性缓存路由（`01` §4）。
7. **安全治理可配置**：规则 allow/deny/ask + 人工审批 + 可选 LLM 裁判（带不执行的静态脚本快照）+ 资产闸门 + 审计；但它是“授权渗透操作裁判”，不是铁桶沙箱；且 planner/mainagent 无 Guard、自定义工具内层 Bash 绕过等缺口真实存在（`guard/`；`intercept/`；`01` §5.5）。
8. **工程与运维成熟**：单二进制内嵌前端 + 双 SQLite + MITM 代理；多模型 profile/格式/池/熔断/五层重试/额度故障转移/原始记录；单管理员 JWT + Basic Auth；Windows/Linux/macOS/Docker；多 OS CI + 浏览器/容器 smoke（`01` §6、§8）。

**但 prtseek 也有大量后台不可达/自身缺陷**：旧 ARTEX 任务/探索/发现/资产系统、MCP 页/toolpacks/通知/调度/更新页缺失，LLM 池/重试无 UI；无 token 流、无消息级复制/重试/编辑；工作区 API 可读删 DB/traffic/evidence；密钥明文、JWT 不可撤销、CORS 通配、Docker root；`norma` 无 LICENSE；登录《使用须知》禁止真实联网/渗透使用，与 README 竞赛战绩冲突（`01` §10）。**这些不应照抄。**

---

## 2. Cobble 现在是什么（实测基线）

1. **两套成熟系统未合流**：① Go core 的自主 CTF 批处理机（拉题→bootstrap→stepwise/DAG intents→22 工具 worker→facts/artifacts→grounding→自动提交→solution note；资源隔离/自愈/审计强）；② BFF + React 治理型工作台（Project/Challenge/Task/Session/配置/审批/工具/报告/图谱；模型/MCP/Agent 配置/分层解析/错误/i18n 完整）。
2. **工作台对话没有 Agent**：前端发送 `POST /api/v1/tasks/{id}/turns` → `AgentTurnCoordinator` → DSH `run()`（文本）。DSH 被 `cobble-model-only.yml` 关闭全部工具插件；工具事件直接判 `model.tool_bypass_rejected`；无 DSH→ToolBroker 桥；默认 `harness.enabled=false`；当前环境 overlay 解析失败，Playwright 记录 `503 model.runtime_unavailable`（`02-cobble-baseline.md` §4）。
3. **唯一接 ToolBroker 的模型循环是 API-only**：`POST /api/v1/tasks/{id}/orchestrate` 串 planner turn→JSON intents→ToolBroker→worker turn；前端 0 调用；planner 模板是散文而解析器要严格 JSON；stable prefix 工具目录是占位；只有单轮、无并行/恢复/长期状态（`cobble-workbench` §0-5、§2.2）。
4. **真正的自主 Agent 在 core，但工作台看不到**：`./start.sh workbench` 默认不启动 core；`--with-core` 才 `selfheal run`；core `run` 只写旧 `challenges(pid)`/intents/facts，不写 `workbench_challenges`，运行期图/资产为空（当前 core `graph_edges=0/challenge_assets=0`）。
5. **单写者已破**：Project/Challenge/flag/graph/secret 部分回迁 core；Case/Task/Session/Turn/Usage/ToolRun/Approval/Evidence/Artifact/Report/Configuration 仍在 BFF；当前库 BFF 48 题 ∩ core 57 题 = 28；BFF 导入的附件只落 BFF（core attachments=0）；4 份报告全 failed（`cobble-workbench` §2.3）。
6. **工具/技能两条腿偏科**：core 22 worker 工具/5 namespace（Web 仅 curl 无 body，无浏览器，`python_script` 实际 20s）；BFF 20 action/19 handler（shell/web/subagent/device/frida/jadx/MCP；`network.summary` 无 handler；subagent 只建 task 行；MCP 执行仅 stdio 且 UI 只能建 http/sse）；BFF 与 core 工具互不调用；技能 51 张卡只注入标题/标签，正文/712 references 不加载。
7. **前端壳完整、闭环不完整**：12 路由、中文/错误码/技术详情/data-testid/幂等/SSE 回退/响应式扎实；但无 Project 创建/编辑/归档、无空题新建、无附件上传（composer 禁用）、无 Skills/Workspace/Contest Import/登录/审计/日志页；无 Project 时 UI 无法走通“导入→case→对话”；报告创建恒传 `evidence_ids=[]`。

详细证据与数字见 `02-cobble-baseline.md`；原始盘点见 `var/analysis/cobble-core.md`、`var/analysis/cobble-workbench.md`。

---

## 3. 差距总览（88 条对照 + 12 条领先）

`03-gap-matrix.md` 按 6 大域（交互/研究/工具/模型/平台/运维）列出 **88 条**能力对照，另列 **12 条 Cobble 领先项**。按主判定口径：

| 判定 | 约数 | 说明 |
|---|---:|---|
| **缺失 / 用户路径缺失** | ~30 | 无可用实现，或只有未接线骨架/测试替身 |
| **部分** | ~35 | 有真实实现/API/页面，但缺关键子能力或未接主路径 |
| **对等** | 3–4 | 两边都有真实可用能力 |
| **领先（Cobble）** | 13–15 | 必须保留/不应为复刻拆掉 |
| **休眠（prtseek 后台/无 UI）** | ~7 | 不计入首期页面缺口，可选 Tier 2/3 |
| **决策** | 1 | 许可/合规/架构/安全模型 |

**P0（15 项，不做就没有可实战交互式 Agent）**：AR-01/02/03/05/06/07/09、RP-01/02/07、TL-01/02/03、ML-04、OP-13（许可决策）。
**P1（32 项）**：研究记忆/实验/验证等级/outcome、停滞/重试、工具面（WebSearch/浏览器/流量/自定义/MCP/技能）、模型池/重试/思考验证/前缀缓存、UI 各管理面/题库/工作区/导入等。

### 3.1 Top 10 差距（按“对实战/体验影响”排序）

| # | 差距 | 现状 | 目标 |
|---|---|---|---|
| 1 | 对话无工具循环 | DSH model-only，工具事件被拒；orchestrate 不接 UI | 原生 Agent loop（或 DSH ToolBroker 桥）：流式工具调用/结果回注/多步 |
| 2 | 无 4h 研究控制 | DSH 单次 run；core 90min 固定单轮 | deadline + research_status + 续研/停滞/完成门禁 |
| 3 | 无四角色/多 Agent | 仅 planner/单 task；coordinator 未接线；subagent 只建行 | triage/command/solver/writeup + 派发树/共享预算/wait/cancel/子会话 UI |
| 4 | 无研究记忆/证据收口 | core 有 facts/evidence；无 t-ID/哈希/record/outcome | 研究记忆 + report_outcome/4 级验证 + 实验隔离 |
| 5 | 工具面窄 | core 22 工具/5 ns；Web 仅 curl；对话无工具 | 受治理 Shell/文件/观测 WebFetch/流量/自定义/技能/MCP/浏览器 |
| 6 | 技能是标题 | 51 卡只注标题；正文/scripts/管理/使用缺失 | SKILL.md/脚本/按需加载/可见性/上传/统计 |
| 7 | 模型配置不入运行时 | BFF profile 不注入 core run；无池/故障转移/思考验证 | 统一配置 + 池/熔断/重试 + 思考强度 + 稳定前缀 |
| 8 | 执行轨迹 UX 缺 | 对话只在 turn 后取消息；无步骤流/工具卡/子 Agent 栏/概览/会话文件 | 活动事件/SSE 或轮询 + transcript/工具配对/子 Agent 控制台/概览/文件弹窗 |
| 9 | 管理闭环缺 | 无 Project/空题/附件/题库/Workspace/Skills/登录/审计页 | 按 `03a` 补齐页面与后端闭环 |
| 10 | 双库漂移/DSH 边界 | 两套事实源、两套工具、DSH 不可用 | core 单写 + 新 ADR；DSH 仅可选/诊断 |

### 3.2 Cobble 必须保留的领先项（不要为了“像 prtseek”拆掉）

- 平台自动拉题/提交/早停/round 轮询；
- 严格 flag grounding + replay 缓存 + 循环证据拒绝 + 提交去重 + 平台权威；
- ToolBroker 审批（hash 绑定）/租约/幂等/原始 artifact/哈希链审计/密钥库；
- RLIMIT/进程组/worker 二次 seal/离线工具链（60 硬链接 + Python/rootfs/static-cli/Ghidra/JDK）/三 profile；
- 模型分层解析（session>task>agent>project>global）/健康探测/密钥只写；
- 双图 v16/游标/reopen、报告 lease/版本、中文 i18n/错误码/幂等/data-testid、selfheal、mock 平台/e2e。

---

## 4. 六项决策（2026-12-20 已拍板：AGPL 接受；2–5 按建议；首期仅 Tier 1）

> 下表保留“建议/理由”以便追溯；Tier 1 收口标准、Tier 1.5 最小使能页、Tier 2 的 Gate 与 P6a–P6d 路线见 [`06-tier1-followup-plan.md`](06-tier1-followup-plan.md)。

| # | 决策 | 建议 | 理由 |
|---|---|---|---|
| D0-1 | 复刻方式：clean-room / AGPL 化 / 取得授权 / fork？ | **已定：接受 AGPL-3.0**；Cobble 整体按 AGPL 合规；可复用 prtseek 原创代码/提示词 + `norma v0.4.3`（用户确认 AGPL 下可用）；不 fork 整体；品牌/须知/第三方截图按 07 §5 合规处理 | prtseek AGPL-3.0；`norma` 来源/授权依据需归档；直接复制品牌/须知/第三方素材仍有商标/法律风险 |
| D0-2 | Agent 内核：原生 Go / DSH 桥 / norma / fork？ | **原生 Go Agent Runtime**；DSH 仅可选/诊断 | prtseek 战斗力在宿主控制/工具/研究协议/多 Agent/UX；DSH 当前 model-only、无工具桥；norma 无许可且绕过 ToolBroker |
| D0-3 | 事实源：core vs BFF | **core 唯一写者**；BFF 降为 UI/配置/投影；新 ADR-0034 | 当前双库已实测漂移（交集 28）；继续叠功能会放大不可信 |
| D0-4 | 工具/安全模型 | 授权范围内允许受治理 Shell/自定义/MCP/网络 + 隔离/审批/审计；默认本机；出站按 scope/白名单 | 不放开工具无法复刻 prtseek；全放开会破坏 Cobble 安全底座 |
| D0-5 | 产品形态/IA | **双模一体**：Contest Auto + Research Workbench；保留 Cobble 页面 + 新增 prtseek 风格页面；对话默认 | 保留 Cobble 优势，同时补齐交互式 Agent |
| D0-6 | 范围/“像素级”边界 | 首期只 Tier 1；Tier 2 后置；不复制品牌/须知/缺陷 | 83k Go+17k TS 含大量旧后台；全量搬运会拖垮工期 |

详细选项对比见 `04-replication-plan.md` §1。

---

## 5. 推荐路线（量级估算）

```text
M0 基础与合规（AGPL/ADR/参考基线/loop spike/规格/基准）（1–2周）
 └─ M1 原生 Agent Runtime + 受治理工具（文件/Shell/WebFetch）+ 对话壳（4–6周）
     └─ M2 研究协议 + 四角色 + 多 Agent + outcome/writeup（3–4周）
         └─ M3 流量/自定义/技能/MCP/浏览器/交互 Shell + Tier1.5 使能页（4–5周）
             └─ M4 像素级 UX/管理/认证 + 保留 Cobble 页面（3–4周）
                 └─ M5 Tier1 收口：模型池/自动归档/CI/安全/真实基准/发布（3–4周）
```

- **M1+M2 ≈ 2–3 个月**：得到一个“能在 UI 里 4h 研究/四角色/多 Agent/工具/证据/outcome/writeup”的可实战 Agent；
- **Tier 1 全量（含 M3–M5）≈ 4–6 个月**（2–3 人 + AI 辅助）；改去 Tier 2 扩展后，后续按 Gate 触发式推进（见 `06`）；
- 每阶段必须同时交付 UI + core + 测试 + 真实/模拟验收；不接受“API 有但 UI 无/后端 mock/测试替身”。

详细工作包/验收/风险/30-60-90 天见 `04-replication-plan.md`；Tier1-only 收口标准、Tier1.5 使能页、Tier2 的 P6a–P6d 路线见 `06-tier1-followup-plan.md`。

---

## 6. 文档导航

| 文件 | 内容 | 适合谁 |
|---|---|---|
| `README.md`（本文件） | 执行摘要、Top 结论、决策与路线入口 | 决策者/负责人 |
| [`01-prtseek-decomposition.md`](01-prtseek-decomposition.md) | prtseek 全量拆解：架构、四角色/多 Agent、研究协议、上下文、工具/治理、模型、数据/API/UX、运维、制胜机制、活跃 vs 休眠/缺陷 | 架构师/产品/Agent 开发 |
| [`02-cobble-baseline.md`](02-cobble-baseline.md) | Cobble 实测基线：core、worker、BFF、DSH、前端、数据/单写者、测试、漂移、可复用资产 | 架构师/后端/前端 |
| [`03-gap-matrix.md`](03-gap-matrix.md) | 88 条能力对照（6 域）、Cobble 领先项、Top 10 P0、休眠清单、结论 | 产品/排期/验收 |
| [`03a-ui-ux-parity.md`](03a-ui-ux-parity.md) | 像素级 UI/UX 验收清单：设计令牌、尺寸、页面映射、/chat 全量、管理页、响应式/可访问性、视觉回归方法、不照抄缺陷 | 前端/设计/QA |
| [`03b-acceptance-checklist.md`](03b-acceptance-checklist.md) | AC-01..AC-63 基线验收清单 + Cobble 增量验收（C-01..C-12）；标注需“照抄/改进”的 prtseek 缺陷项 | QA/前端/验收 |
| [`04-replication-plan.md`](04-replication-plan.md) | 先决决策（许可/架构/单写者/安全/IA）、目标架构、P0–P5、验收/评测、风险、30/60/90 天、待拍板问题 | 决策者/负责人/架构师 |
| [`06-tier1-followup-plan.md`](06-tier1-followup-plan.md) | Tier1-only 初版、AGPL 合规清单、Tier1 后 Gate/原 Tier2 表（Tier2 以 07 的 CTF-only 版为准） | 决策者/负责人/项目管理 |
| [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md) | **最终完整版**：AGPL+norma 复用策略、品牌/条款/截图合规处理、Tier1/Tier1.5/CTF-only Tier2、**P0–P5**、**M0–M5 WBS/依赖/Gate**、CTF-only P6a–P6d、验收与启动 | 决策者/负责人/架构/研发/QA |
| [`prompts/README.md`](prompts/README.md) | 五阶段开发提示词索引（阶段 1–5 均已归档；阶段 5 已完成） | 研发/项目管理 |
| [`prompts/phase-1.md`](prompts/phase-1.md) | 阶段 1 / 共 5 阶段（已完成；报告 `status/phase-1.md`）：基础合规 + 原生 Agent Runtime MVP + 对话工作台 | 参考/留档 |
| [`prompts/phase-2.md`](prompts/phase-2.md) | 阶段 2 / 共 5 阶段（已完成；报告 `status/phase-2.md`）：CTF 研究协议 + 四角色 + 多 Agent + outcome/writeup | 参考/留档 |
| [`prompts/phase-3.md`](prompts/phase-3.md) | 阶段 3 / 共 5 阶段（已完成；报告 `status/phase-3.md`）：CTF 工具生态 + 安全治理 + Tier1.5 使能页 | 参考/留档 |
| [`prompts/phase-4.md`](prompts/phase-4.md) | 阶段 4 / 共 5 阶段（已完成；报告 `status/phase-4.md`）：像素级 UX + 管理面 + 认证 + 品牌/条款合规 | 参考/留档 |
| [`prompts/phase-5.md`](prompts/phase-5.md) | 阶段 5 / 共 5 阶段（已完成；报告 `status/phase-5.md`）：Tier 1 收口 + 模型/运维长尾 + CTF 基准 + 安全/CI/发布 | 参考/留档 |
| [`05-evidence-index.md`](05-evidence-index.md) | 基线/统计口径/关键证据入口/复现命令/限制/开放问题 | 复核者/后来者 |
| [`status/phase-1.md`](status/phase-1.md) | **阶段 1（P0+P1 / M0+M1）完成报告**：实现清单、adopt/adapt/drop 复用审计、schema v17/API/事件、测试命令与真实结果、安全/合规检查、已知限制/偏差、阶段 2 交接 | 研发/QA/决策者 |
| [`status/phase-2.md`](status/phase-2.md) | **阶段 2（P2 / M2）完成报告**：研究协议/四角色/多 Agent/outcome/writeup 实现清单、schema v18/API/事件/工具、测试命令与真实结果、安全/合规、已知限制/偏差、阶段 3 交接 | 研发/QA/决策者 |
| [`status/phase-3.md`](status/phase-3.md) | **阶段 3（P3 / M3）完成报告**：工具生态/流量/自定义/技能/MCP/浏览器/PTY/设备适配、安全治理、schema v19/Tier1.5 管理页/测试与阶段 4 交接 | 研发/QA/决策者 |
| [`status/phase-4.md`](status/phase-4.md) | **阶段 4（P4 / M4）完成报告**：像素 IA/视觉、BFF 认证/会话/Basic Auth、角色版本/Workspace/题库、schema v20、旧 MCP 迁移与阶段 5 交接 | 研发/QA/决策者 |
| [`status/phase-5.md`](status/phase-5.md) | **阶段 5（P5 / M5）完成报告 / Tier 1 收口逐项关账**：模型统一与 provider 韧性、Flash、`/btw`/置顶删除/变量/CTFd/ZIP、Traffic FTS5/MCP 池/代理流式/compaction、认证与旧 BFF 清理、基准/CI/发布/合规、未完成/条件项与 Tier 2 建议；含 P5 后最终复核补记 | 研发/QA/决策者 |
| [`status/phase-5-final-review.md`](status/phase-5-final-review.md) | **P5 后最终复核与 Tier 1 收口补记**：独立复核 P0/P1/P2、P1-1/2/3 修复与验证、真实模型 6 题基准、全量工作台发布包、G5/发布条件与收口口径 | 研发/QA/决策者 |
| [`status/phase-5-benchmark.md`](status/phase-5-benchmark.md) | 阶段 5 可复现 CTF Agent 基准（6 个合成/本地 fixture；fake 5/5 + 负对照；**真实模型 5/5 正向、负对照不伪造**；4h/多 Agent/取消 pending） | QA/基准 |

原始证据草稿（不参与提交，位于 `var/analysis/`）：`prtseek-kernel.md`（896 行）、`prtseek-tools.md`（928 行）、`prtseek-platform.md`（894 行）、`prtseek-web.md`（>950 行）、`norma-core.md`（727 行）、`cobble-core.md`（419 行）、`cobble-workbench.md`（403 行）。

---

## 7. 方法与限制

- 本轮只做**静态拆解/对照**：未运行 prtseek/Cobble 的构建、服务、真实模型/真实赛事；未改任何产品代码；仅新增 `docs/prtseek-replication/` 文档（及更新 `docs/README.md` 索引）。
- 数字来自本地快照的只读统计；行号基于基线 commit；prtseek 战绩仅由 README/截图佐证，无法独立核验赛事原始平台；其“3h 测试”为模拟时钟+协议替身。
- 未做 prtseek 实机截图（参考视觉来自 CSS/组件静态推导）；P0 建议先实机截图建立视觉基线。
- 未复核 Cobble 全量测试门禁；旧 `docs/PHASE5_STATUS.md`（已归档，见 `docs/migration/2026-12-docs-cleanup/README.md`）的“全绿”声明未独立复跑；当前 live 证据显示 DSH 503、报告 failed、图资产 0。

---

## 8. 下一步（决策已定，可进入 M0）

1. 落 AGPL：`LICENSE`、`NOTICE`/provenance、源码义务、依赖许可扫描；确认 `norma` 不进入复制/依赖范围（或取得书面许可）；
2. 写 ADR-0034（原生 Agent Runtime + core 单写者 + 双模一体）；冻结 Tier 1/Tier1.5 范围与“照抄/改进”决策表；
3. 在受控环境启动 prtseek 做 10 页 × 3 视口 × 浅深参考截图与关键交互录屏；
4. 启动原生 loop 5 天 spike、事件/数据模型规格、合成题基准；
5. 按 M1 开始“垂直切片”：先让 UI 对话真的能调用 1 个受治理 Shell/文件工具并产生可回查证据。
