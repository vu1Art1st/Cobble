# 阶段 1 提示词（P0+P1 / M0+M1）：基础合规 + 原生 Agent Runtime MVP + 对话工作台

> 使用方式：将下面代码块中的全部内容作为本轮开发任务发给编码 Agent。本轮只做“阶段 1 / 共 5 阶段”。

```text
【阶段 1 / 共 5 阶段】Cobble × prtseek 复刻：基础合规 + 原生 Agent Runtime MVP + 对话工作台
（对应最终计划 P0+P1 / M0+M1；本轮只做阶段 1，不要提前做阶段 2–5）

你是本轮（阶段 1）的 lead engineer / 全栈开发负责人。工作目录：/home/kali/Desktop/Cobble。
目标：在不破坏 Cobble 现有 Contest Auto 与工作台的前提下，完成 AGPL 合规与架构落地，并交付一个**真正会调用受治理工具的 CTF Agent + 对话工作台垂直切片**（前后端一起交付）。

一、开工前必读（按顺序）
1. `AGENTS.md`（目录归属/运行期写入/禁止提交/门禁/双 shell 约定，必须遵守）。
2. `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`（最终计划；本阶段范围=P0+P1 / M0+M1）、`03-gap-matrix.md`（P0/P1 项）、`03a-ui-ux-parity.md`、`03b-acceptance-checklist.md`、`02-cobble-baseline.md`、`05-evidence-index.md`。
3. `docs/ARCHITECTURE_REALIGNMENT.md`、`docs/decisions/0029-*.md`、`0031-*.md`、`0033-*.md`、`docs/WORKBENCH_API_CONTRACT.md`、`docs/WORKBENCH_UX_SPEC.md`。
4. 现有实现：`cmd/cobble/`、`internal/state/`、`internal/blackboard/`、`internal/gateway/`、`internal/worker/`、`internal/workbench/`、`control-plane/src/cobble/`、`frontend/src/`、`harness/`。
5. 参考实现（只读，不改）：`var/ref/norma/`（norma v0.4.3）与 `var/ref/prtseek/`（prtseek v2.1.0）。AGPL 复用已获确认：可复用 prtseek 原创代码/提示词/UI 与 norma；必须做来源/修改/许可记录。

二、本轮已拍板前提（不可擅改）
- Cobble 整体按 AGPL-3.0 发布/提供并履行源码义务；`norma v0.4.3` 在 AGPL 下可用（用户明确确认）；可复用 prtseek 的 CTF 原创逻辑/提示词/UI。
- 架构：原生 Go core + in-process norma（不是 DSH 主路径、不 fork prtseek 整体）；**core 是唯一写入者**；**所有工具执行必须经过 ToolBroker**（策略/审批/租约/幂等/审计/证据）；**双模一体**（保留 Contest Auto，新增 Research Workbench）。
- 范围：只做 Tier 1 的阶段 1；Tier 2 全后置；**不做渗透测试/ARTEX 遗产**（tasks 探索图、findings/cases/retests、资产/公司/情报、Repeater/ScopeSentry、旧探索图/归档等）。
- 品牌/合规：只用 Cobble 品牌/资产；**不得复制** prtseek 的 PRTS/Rhodes Island/Arknights 图形、`prtseek.ico`、登录截图、活动/排名截图、登录《使用须知》原文；第三方截图只能留在被忽略的内部参考目录，不进入仓库交付/前端/构建；自写 Cobble 使用条款草案（法务审阅用）。
- 如果与现有 ADR/AGENTS 冲突（尤其 0029 单写者、0031 双图、0033 DSH 边界），写/更新 ADR-0034 并同步文档；不得静默违反单写者、工具治理、安全底线。

三、阶段 1 交付物（必须全部有真实实现/测试/证据，不接受空壳/mock 冒充）

A. 合规与架构（P0 / M0）
1. AGPL 合规包：`LICENSE`（AGPL-3.0 全文）、`NOTICE`、`docs/licensing/provenance.md`（记录 prtseek/ARTEX/norma 来源、commit/版本、复用文件/提示词/UI、修改说明、源码提供方式）、`docs/licensing/norma.md`（记录用户确认/授权依据、版本、许可、补丁）；第三方依赖许可扫描/清单；CI 或脚本 license 检查。
2. 品牌/条款：新增 `docs/legal/BRAND_AND_ASSETS.md`（Cobble 品牌/资产规则、禁止 PRTS/PRTSEEK 素材、内部参考隔离）与 `docs/legal/TERMS_OF_USE_DRAFT.md`（Cobble 自有条款草案：授权 CTF/合法安全研究、禁止未授权攻击、AGPL/源码/第三方声明、责任限制；不抄 prtseek 文本）。确保仓库/构建/文档无复制来的第三方截图/品牌资产。
3. ADR-0034（建议名）：`docs/decisions/0034-native-agent-runtime-and-toolbroker.md`——原生 Go core + in-process norma + core 单写者 + ToolBroker 统一 + 双模一体 + 旧 DSH 对话路径处置 + 数据/API/事件边界；同步修订 `docs/decisions/README.md`、`docs/README.md`、`AGENTS.md`/`ARCHITECTURE_REALIGNMENT` 中冲突条款（保留单写者/安全底线）。
4. 复用审计：`docs/prtseek-replication/status/phase-1.md` 中列明 adopt/adapt/drop 清单（norma 包；prtseek 的 CTF prompt/研究协议/派发/outcome/UI 等哪些复用；哪些禁用/不搬）。

B. 后端（P1 / M1）
1. `norma` 集成：将 `norma v0.4.3` 纳入 Go 依赖并 vendor（离线构建：`GOFLAGS=-mod=vendor`、`GOPROXY=off`；优先用 `var/ref/norma` 本地源码/模块缓存，确保 `go test ./...` 离线通过）。实现/封装 core Agent Runtime：agentcore loop、流式 tool_use 解析/执行/结果回注、多步循环、取消/停止、max turns/墙钟、结算、compaction（内置即可，不做 noa）、transcript/resume、hooks。
2. CoreTool → ToolBroker：所有工具（含依据 norma 适配的文件/Shell/WebFetch）必须经 Cobble ToolBroker 执行；禁止绕过 ToolBroker 直接跑 Bash/HTTP/MCP；记录 ToolRun、Artifact、Evidence、审批/租约/幂等/审计（复用现有审计哈希链/secret/path 约束；审批可复用/扩展现有审批模型，但必须与 Agent 事件打通）。
3. 阶段 1 必做工具（至少）：Read、Write、Edit、MultiEdit、LS、Glob、Grep（路径限制在会话/工作区根）；受治理 Shell（会话 workdir、超时/输出/资源限制、危险操作/越界审批、代理/CA 环境、审计）；观测 WebFetch（状态/最终 URL/重定向/字节/SHA256/截断/raw 保存；SSRF/内网/元数据防护）；如低成本可接入现有 worker 工具，但不是本轮硬要求。
4. 模型：统一 ModelProfile 解析/注入 Agent Runtime；至少支持现有 DeepSeek OpenAI-compatible 配置（`cobble.env`/core 配置），并尽量复用/桥接 BFF 的 ModelProfile（单一来源、密钥只写、不落日志）；不得依赖 DSH 做模型/工具循环；支持流式与 usage。
5. 数据与 API：core schema 迁移（v17+；保留旧数据/回滚能力）：sessions、turns/messages、agent_runs、agent_events、tool_runs（扩展/复用）、artifacts、evidence、outcomes 最小集、approvals/leases（可复用）；会话工作区 `var/data/sessions/<id>/`（上传/产物/证据）；**core 提供本地 API/SSE（或明确同源代理路径）**返回会话/消息/事件/工具/文件/审批；旧 BFF/DSH 对话路径不得与新路径双写；旧路径在 UI 中下线或返回明确废弃错误。
6. 会话/附件/文件：创建会话、发送消息、停止/中断、历史恢复、上传附件（多文件，落会话 uploads，返回可读绝对路径/ID）、会话文件列表/下载/预览；运行状态/错误处理；持久化 turn 用量（token/cache/模型/运行状态）。
7. Contest Auto 回归：不得破坏 `cobble run`、platform/grounding/flag ledger/selfheal/既有 worker；若改 schema/模型/配置，补迁移与回归测试。

C. 前端（P1 / M1）
1. 将对话主入口升级为 prtseek 风格 CTF 工作台（与现有 workbench 导航整合；默认进入对话；不要两套并行/双入口）；保留 Overview/Tasks/Challenges/Graph/Reports/Evidence/MCP/Agents/Models/Settings 等现有页面可访问且不回归。
2. 页面能力（阶段 1 最小闭环，非最终像素全量——像素全量在阶段 4）：四栏结构骨架（应用侧栏 + 会话列 + 主区 + 条件子 Agent 右栏占位）；会话列表（搜索/新建/重命名；置顶/删除可后置但不要放假按钮）；Composer（文本、Enter/Shift+Enter、附件上传/芯片、发送/停止/运行中打断提示）；模型选择（至少默认模型）；转录（用户消息/assistant 文本/thinking 折叠/工具调用卡配对与可展开详情/结果/错误；按 seq 增量拉取或 SSE；工具卡懒加载详情）；概览条基础（状态/模型/token/耗时/停止）；会话文件弹窗；审批卡（允许/拒绝/待决/历史）；空/加载/错误/重试。
3. 视觉与品牌：按 `03a` 的设计令牌/布局方向（石墨+信号黄/青、1–2px 圆角、无阴影、mono 标签、64px 顶栏、264px 侧栏、250px 会话列、max-w-4xl 对话）实现 Cobble 品牌版本；不复制 PRTS 图形/字样/原始截图/文案；使用 Cobble 品牌/图标/启动元素/自有文案；中文 UI、i18n/错误码/data-testid 与现有体系一致。
4. 状态联动：run 中停止/打断/重连恢复/刷新恢复会话；工具审批实时状态；错误码→中文+技术详情；不要只做 happy path。
5. 旧 DSH 对话/模型配置界面：确保新对话不依赖 DSH；不展示误导性按钮；未实现能力可隐藏或显式禁用说明（禁止死链/假按钮）。

D. 测试、门禁与文档
1. Go 单测/集成：norma 集成 loop、ToolBroker 审批/审计/证据、文件/Shell/WebFetch 安全约束、会话/事件/状态/恢复/取消、迁移/回滚；control-plane 若改动需 pytest/mypy；前端 vitest/typecheck/build；Playwright/端到端覆盖：新建会话→附件→发送→模型调用工具→工具结果→继续→最终回复→停止/刷新恢复；用确定性 fake/mock provider 跑自动测试，不依赖真实模型（可另做可选真实模型手工验证）。
2. 运行 AGENTS 门禁：`go vet`/`go test -count=1 ./...`、`compileall`、control-plane pytest、frontend build、`check_i18n`、`./start.sh build`（bash+zsh）、`start.sh status` 等；新增/变更测试必须真实通过；如某项因环境限制无法运行，写明原因/命令/输出。
3. 文档：更新 `README.md` 启动方式/新架构；写 `docs/prtseek-replication/status/phase-1.md`：实现清单（已实现/部分/未实现）、API/数据迁移、复用/来源/许可、测试命令与结果、安全/合规检查、已知限制/与计划的偏差、下一阶段交接（阶段 2 需要接入的数据/接口/扩展点）。在 `docs/README.md`/`docs/prtseek-replication/README.md` 登记状态文档；新法律/合规文档也登记到 `docs/README.md`。
4. Git：在独立分支 `feat/prtseek-phase1` 上开发，小步提交，不 push、不改远端；保留现有未跟踪 `route-audit.md`，不要提交/删除；`docs/prtseek-replication/` 与阶段文档可提交；结束前 `git status --porcelain` 核对，无运行期产物/凭据/第三方截图/构建产物入库。

四、优先级与取舍（如单轮时间受限）
- 必须优先保证“垂直切片”先跑通：合规包/ADR/复用记录 → norma 集成 → 受治理文件/Shell/WebFetch → core 单写者/API/SSE/事件/证据 → chat 主链路（会话/附件/发送/工具卡/停止/恢复）→ 测试/门禁/状态报告。
- 其余阶段 1 范围（如更多 worker 工具、更细的像素/移动端、额外管理入口）可在“保证垂直切片与硬门”前提下按时间取舍；未完成项必须写入 `phase-1.md`，不得以空壳/mock 冒充。
- 不允许借“时间不够”跳过：AGPL/来源/品牌合规、ADR 与单写者、ToolBroker 统一（无绕过）、审批/审计/证据、测试真实输出、状态报告。

五、本轮明确不做（Non-Goals；不要提前做/不要做空壳）
- 完整四角色/多 Agent 派发/研究协议/outcome/writeup（阶段 2）；可留数据/接口扩展点，但不要假实现。
- 流量录制/traffic_*、自定义工具、技能正文/脚本、MCP 管理/执行、WebSearch、浏览器/Playwright、PTY（阶段 3）。
- 像素级全量管理页/Agents 深度编辑器/LLM 池/Login/Setup/认证/主题/开机/更新（阶段 4）。
- 模型池/故障转移/完整 CI/真实模型基准/发布（阶段 5）。
- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、通知、调度、个人后台；品牌/PRTS/须知/第三方截图复制；DSH 作为 Agent 内核；直接 fork prtseek。
- 不得用假数据/仅 API-only/测试替身冒充交付；未完成项必须显式写入状态文档。

六、完成定义（DoD）与验收
- 按文档启动应用后：用户可在 Cobble 工作台新建/恢复对话、选模型、上传附件、发送题目，Agent 至少调用 2 次真实受治理工具（文件/Shell/WebFetch）并继续推理给出结果；运行轨迹（thinking/工具/结果/审批）可见；工具调用/审批/证据/用量落 core；停止/刷新/重启可恢复；更新/重试/错误可处理。
- 架构与合规：core 单写者、ToolBroker 无绕过、无 DSH 依赖；AGPL 合规包/来源清单/品牌隔离/条款草案完成；无 pentest 域/品牌泄漏/第三方截图入库。
- 现有 Contest Auto 与既有页面/测试无回归（或明确记录并修复）。
- 所有测试与门禁有真实输出；`phase-1.md` 完成报告完整；剩余问题/风险/下一步清楚。

七、交付后的交接
- 本轮只交付阶段 1。完成后请把 `docs/prtseek-replication/status/phase-1.md`、主要 diff/文件清单、测试结果、未完成项/偏差、给阶段 2 的接口/迁移说明整理在最终答复中。
- 阶段 2 提示词将在本轮交付后另行生成，届时会以本轮的完成报告/偏差为依据（不提前实现阶段 2）。
```
