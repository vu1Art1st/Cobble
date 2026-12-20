# 阶段 5 提示词（P5 / M5）：Tier 1 收口 + 模型/运维长尾 + CTF 基准 + 安全/CI/发布

> 使用方式：将下面代码块中的全部内容作为本轮开发任务发给编码 Agent。本轮只做“阶段 5 / 共 5 阶段”（最终阶段）。
> 基线：阶段 1–4 已完成（`docs/prtseek-replication/status/phase-1..4.md`，分支 `feat/prtseek-phase4`）；本阶段从该分支继续，在 `feat/prtseek-phase5` 分支开发。

```text
【阶段 5 / 共 5 阶段】Cobble × prtseek 复刻：Tier 1 收口 + 模型/运维长尾 + CTF 基准 + 安全/CI/发布
（对应最终计划 P5 / M5；本轮只做阶段 5，完成 Tier 1 收口；不要扩展到 Tier 2/渗透测试）

你是本轮（阶段 5）的 lead engineer / 全栈开发负责人。工作目录：/home/kali/Desktop/Cobble。
阶段 1–4 已完成：原生 Agent Runtime、四角色/研究协议/多 Agent/outcome/WriteUP、工具生态与安全治理、Tier1.5 管理面、像素级 IA/视觉、认证/网关、Agents 深度编辑、Workspace、Contest Import/core 题库、主题/开机/更新、旧 BFF 部分统一。
本阶段目标：**把 Tier 1 收口到可发布、可验证、可运营的状态**：完成模型配置统一与 provider 韧性、补齐阶段 4 长尾（/btw、会话置顶/删除、提示词变量、题库取题、自动 ZIP 等）、清理旧 BFF/DSH、加固认证/安全、补齐阶段 3 遗留（Traffic FTS5、MCP 长驻、代理流式等）、建立可复现 CTF 基准、CI/发布与最终合规审计。

一、开工前必读
1. `AGENTS.md`、`docs/README.md`、`docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`（阶段 5 = P5/M5）、`03-gap-matrix.md`、`03a-ui-ux-parity.md`、`03b-acceptance-checklist.md`；`docs/legal/*`、`docs/licensing/provenance.md`、`README.md`。
2. **阶段 4 交接**：`docs/prtseek-replication/status/phase-4.md`（尤其 §7 已知限制/偏差、§8 阶段 5 交接、§9 变更文件、§10 Git/运行期）；`docs/decisions/0034-*.md`、`0035-*.md`、`0036-*.md`、`0037-*.md`。
3. 现有实现：`internal/agent/`（`provider.go`、`config.go`、`runtime.go`、`broker.go`、`phase3_*`、`phase4_*`、`research_*`、`delegation.go`、`server.go`、`fake.go` 与测试）；`internal/blackboard/agent*.go`（当前 schema v20）；`internal/gateway/`、`internal/worker/`、`worker/`；`control-plane/src/cobble/`（`auth/`、`api/routers/*`、`storage/*`、`migrations/0032_auth.sql`、`legacy_mcp_migrate.py`、`settings.py`）；`frontend/src/{App.tsx,app/WorkbenchShell.tsx,views/**/*,lib/{agent-api,agent-admin-api,auth,theme,chat-draft-bridge}.ts}`；`scripts/`、`benchmarks/`、`deploy/`。
4. 参考实现（只读，AGPL 可复用/改写，逐文件登记 provenance 并保留声明）：`var/ref/prtseek/` 的 `agent/provider.go`、`agent/flash_provider*.go`、`agent/flash_responses*.go`、`agent/request_limiter.go`、`llmpool/`、`audit`/`llmrec/`、`server/ctf_execution.go`（预算/收口参考）、`server/side_questions.go`、`sidequestion/`、`traffic/`、`intercept/`、`server/conversation_archive.go`、对应前端 `side-question-workspace.tsx`、`approval-records.tsx`。
5. **用户给出的阶段 5 交接要点**（必须利用/逐项关账）：
   - 法务签核 pending：`TERMS_OF_USE.md` 为工程定稿，待法务/负责人签核；未宣称已获批准。
   - prtseek 实机参考截图未生成：无构建产物、未下载/分发第三方素材；以 03a 源码规格 + 计算样式/布局断言 + Cobble 实机截图替代（内部 `var/evidence/prtseek-reference/NOTE.md`）。
   - 未实现（阶段 5）：`/btw` 旁路提问、会话置顶/删除 UI、提示词变量/收尾/触发器、Contest 书签/CTFd 抓取、自动 ZIP、ModelProfile↔core Agent 自动桥接/Agent profile CRUD/模型池/故障转移/熔断/重试/前缀缓存/Flash 适配、浏览器代理流式、Frida 统一、Traffic FTS5、MCP 长驻、CI/发布。
   - Basic Auth 由 pytest 覆盖，未在 Playwright 启用（避免自锁）；旧 BFF MCP/AgentProfile 写 API 仍保留兼容（弃用头、未双写），最终移除留阶段 5。
   - Git 仅保留既有未跟踪 `route-audit.md` 与阶段提示词资料；不提交 `var/`、构建产物、凭据。
6. **阶段 5 归属/关账原则**：
   - 必须在本阶段交付或明确记录为“条件未满足/非目标”的项：模型统一/池/重试/思考/前缀/Flash、自动 ZIP、compaction+研究记忆长程测试、`/btw`、会话置顶/删除、提示词变量、题库 CTFd/书签（至少一条真实路径）、Traffic FTS5、MCP 长驻、代理流式、旧 BFF/DSH 清理、认证加固、CTF 基准、CI/发布、合规审计。
   - **不纳入 Tier 1 / 继续不做**：定时/日历触发器与任务调度（Tier 2）、可编辑收尾/任务超时收尾提示词（需 runtime 新语义，列为阶段 5 后/Tier2，不做假 UI）、多用户/RBAC/SSO、自动更新/自更新、Tier 2/渗透测试/ARTEX 遗产、DSH 内核、品牌/PRTS/须知/第三方截图复制。

二、前提与边界（不可擅改）
- AGPL-3.0；core 单写者；所有 Agent 工具/模型配置/证据/审批/审计/题库/工作区/角色版本继续 core 权威；BFF 仅认证/同源代理/旧任务兼容/投影；不新增 BFF 第二权威；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发；core 仅绑本机/受信网络。
- 仅 CTF-only Tier 1；不做 Tier 2/渗透测试域/旧 ARTEX/findings/cases/资产/公司/情报/Repeater/ScopeSentry；不复制 pentest/品牌/PRTS/须知/第三方截图；不照抄 prtseek 缺陷（无 token 流、无消息操作、工作区暴露 DB、密钥明文、JWT 不可撤销、CORS 通配、Docker root 等）。
- 保留阶段 1–4 全部能力与测试：对话/审批/文件/研究/派发/outcome/WriteUP/工具生态/安全治理/管理页/认证/IA/Workspace/题库/旧页面；不因模型/清理/CI 改动造成语义回退；Contest Auto（`cobble run`、platform/grounding/flag/selfheal/worker）不回归。
- 新增架构/模型池/side question/归档/清理/发布策略等新增 ADR-0038（或扩展既有 ADR）并同步 `AGENTS.md`/`docs/ARCHITECTURE_REALIGNMENT.md`/`docs/decisions/README.md`/`docs/README.md`；schema 变更走 `migrateV21`（v17–v20 兼容/回滚说明）。

三、阶段 5 交付物（必须真实实现/测试/证据；条件未满足/未完成项必须显式记录，不得假实现）

A. 模型统一、Provider 韧性与 LLM 管理（P5 核心）
1. **模型配置统一（core 权威 + BFF 桥接）**：
   - Core 拥有 Agent 模型 profile 的权威存储/API（扩展现有 `agent_model_profiles` 或 v21 表）：id/name/format（openai/anthropic/openai-responses）/base_url/model/context_window/max_tokens/思考强度与模式/超时/重试/代理/优先级/池启用/default/启用/密钥只写（env 或 secret 引用；永不回显/落日志/事件）。
   - 根/会话有效模型解析：会话覆盖 > 角色默认 profile > 全局 default > 环境默认；子会话继承父有效模型；角色编辑器（阶段 4）默认模型选项来自统一 Agent profile；Agent 对话/派发/研究/side-question 全部走同一解析。
   - Models/LLM 页以 **Agent 模型 profile** 为主（core API 读写/测试/发现/健康/默认/角色绑定提示）；旧 BFF ModelProfile 用于旧任务/报告者：提供一次性幂等导入/迁移命令（密钥转 secret/env 引用，不迁明文、不写日志；失败清单/回滚说明）与 legacy 分区说明；BFF 旧写 API 标 deprecated/只读并最终移除（见 C.3）；**不能再让 Agent 模型与 Models 页配置互不相通**；当前 `COBBLE_MODEL_*` 环境默认保留为无 profile 时 fallback。
2. **Provider 池/失败转移/熔断/重试/限流**：
   - 多个 Agent profile 参与有序池（default→priority→轮转/或等价；上下文窗口过滤；绑定/池开关；手动 default）；失败分类：401/402/403/404（硬）/配额耗尽型 429→402（规范化）/5xx/网络/超时/空响应/流中断；硬失败与瞬时连续失败熔断（含冷却 1/5/30min 或等价、持久化 health/cooldown）；仅在有可用 profile 且**尚未向调用方提交任何输出/工具副作用**时转移；已输出/已执行工具后不得重放；记录 attempt/转移原因；无可用 profile 时明确错误（不静默降级）。
   - 重试：连接/5xx/429/空响应/流式安全窗口（未 yield 任何事件前）重试；不可重试错误（schema/工具协议/上下文超长/确定性 4xx/配额耗尽）不重试；流中断语义明确（已有输出不重复）；超时/header/idle/总时长；共享滚动限速（1s/1min 或等价，可配置）；profile 覆盖与全局默认；审计/usage。
   - 测试用本地 fake provider/HTTP 替身覆盖：success、每类失败、硬/软熔断冷却、配额 429→402、流前转移、流后不重放、重试次数/退避、限速、无 profile、health 恢复；不依赖真实网络。
3. **思考强度/前缀缓存/Flash/用量与录制**：
   - 思考强度能力探测/缓存：按 profile+format+model+key hash+effort 验证（不把未验证 effort 发给模型/UI 不显示可用）；会话/角色/全局可选并持久化；无验证时使用模型默认；记录探测结果；测试 fake/本地 provider。
   - 前缀稳定性/缓存：system 组装静态前缀与动态尾部分离（含阶段 5 变量：Now 固定/NowTurn 实时、研究状态/记忆摘要动态尾部）；提供可测试的前缀字节稳定性；如 provider 支持会话粘性 header/缓存字段（session_header_key/cache usage）按配置实现并展示 cache tokens；无支持时文档说明。
   - DeepSeek Flash 适配：参考/移植 prtseek `agent/flash_provider*.go`/`flash_responses*.go`（AGPL；登记 provenance）或等价实现：流式工具事件缓冲/完整性校验、思考回放缓存、Responses reasoning item 签名回放、未配对/截断/缺 finish_reason 错误分类（不重试）；用协议替身/录制 fixture 测试；无真实凭据时标明未做真实模型验证；真实模型可用时纳入基准。
   - 原始记录/用量：每轮/每次调用/attempt 的 profile、model、输入/输出/缓存/推理 token、耗时、错误、重试/转移；可选 raw request/response 录制（开关、脱敏、大小/保留、不落密钥）；Models/Usage 页展示池健康、转移、用量/成本估算（无价格配置时仅 token）；测试/脱敏审计。
   - 模型评估/健康：Models 页测试连接/模型发现/健康四档/cooldown/池状态/重试策略；与真实 provider 联调（如环境有 key/网络）并记录；无则明确未验证。

B. 阶段 4 对话/题库长尾
1. **`/btw` 审批旁路提问**：在审批详情内实现真实无工具问答：独立模型调用（当前会话有效模型/或配置 profile，不注入工具、不写会话 transcript/研究记忆/预算、不触发派发；独立 1–2 调用/超时约 120s 上限/并发限制）；上下文为审批快照/当前第轮摘要/历史旁路问答（有界：最近 20 条/滚动摘要或等价）；`POST/GET/cancel` API（core-owned；SSE 或 2s 轮询）+ 前端右侧可拖拽面板/移动 Drawer；清空确认/错误/超时/取消/加载；审计；测试（fake provider、无工具、不污染主会话、预算独立）。
2. **会话置顶/删除 UI**：`agent_sessions` 增加 `pinned_at`/等价（若需 schema v21 迁移）；core API 置顶/取消置顶/删除（复用/完善 `DeleteSession`：运行中拒绝；清理会话 workspace/uploads/artifacts/` .research`/相关元数据；子会话策略明确：级联删除或先删子，测试；不误删共享/其他会话；审计/事件）；会话列表排序 pinned desc/updated desc、置顶星标、删除确认（含工作区清理提示）、移动端；测试/Playwright。
3. **提示词变量（最小真实实现）**：至少 `{{.Now}}`（会话首轮固定，保证同会话多轮前缀字节稳定）、`{{.NowTurn}}`（每轮刷新）、`{{.AgentKey}}`、`{{.Workspace}}`（如适用）在 runtime 真实渲染；Agents 编辑器变量说明/一键插入/预览用示例值；未知变量或格式错误优雅处理/校验；与固定追加方法卡/研究协议不冲突；测试前缀稳定性、预览与实际一致；若时间不足，**不做任何假变量 UI**，在 `phase-5.md` 明确未完成；**收尾提示词/任务超时收尾/触发器继续不做**（列非目标/Tier2）。
4. **Contest Import/题库取题长尾**：至少实现一条**真实可用**的 CTFd/当前题页/题面抓取路径并导入到 core-owned 题库（浏览器书签/reader 或服务端安全抓取/CTFd API；同源/跨域/登录态/CORS/SSRF/白名单/大小限制说明；去品牌、AGPL 登记、不复制第三方素材）；支持题库导出/导入 JSON（跨端/备份）；保留本地题包/文件导入；与 `challenges`/flag 账本关系文档化；本地 fixture 测试（模拟 CTFd 页面/API 或本地上传）+ 真实环境可选验证；不得留空壳/假按钮；若某路径无法在本机验证，必须保留可测的等价路径并记录限制。
5. **像素/可访问性收尾**：对照 `03a`/`03b` 做最终缺口清单并修复高价值项（键盘快捷键/焦点/空错误态/弹窗/微交互/移动端）；prtseek 实机参考截图若环境提供则补拍（否则保留 `NOTE.md` 与计算样式/布局断言，不阻塞，不下载第三方素材）；Cobble 实机截图/视觉回归归档 `var/evidence/frontend/`。

C. 认证/安全加固与旧 BFF/DSH 清理
1. **认证/安全加固**：Basic Auth 端到端（Playwright 或独立 HTTP 客户端测试启用/401 质询/凭据/关闭/CSRF，避免浏览器自锁）；会话管理：列表当前设备/撤销其他/全部、改密撤销、过期/空闲、记住设备（可选）；HTTPS 反向代理部署文档（Caddy/nginx 示例、`X-Forwarded-Proto` 信任/`Secure` Cookie、TLS 验证、不要直接暴露 core）；安全响应头/CSP 可行范围、限制请求体/上传、登录限速、CSRF/Origin、CORS 同源、错误不泄密、`COBBLE_AUTH_DISABLED` 警告/仅测试；安全测试/红队用例（越权、CSRF、会话固定、路径、SSRF、绕过审批/角色、密钥泄露、日志脱敏、旧 API 保护）；`docs/DEPLOYMENT`/README 威胁模型。
2. **旧 BFF MCP/AgentProfile 写 API 清理**：移除/410/只读旧 BFF MCP 写 API 与旧 AgentProfile 写 API + 对应兼容测试（保留旧任务/报告所需最小读取/解析并标 legacy；不在新流程使用；更新旧测试/文档）；`legacy_mcp_migrate` 使用说明集成部署/升级文档；确保旧迁移命令/测试仍可用；不双写。
3. **旧工具/DSH/别名清理**：审计旧 BFF ToolBroker/工具 API/旧 MCP 评审/旧 DSH 对话/旧测试：移除确认无调用/已被替代的写面/死代码/死测试；保留旧任务/报告/证据页所需的最小兼容面并明确标注；`agent-tools`/`agent-settings` 深链别名最终处置（重定向或移除并更新测试）；`legacy-agents` 若仍保留须只读/明确；不得破坏 Contest Auto、旧任务/报告/证据页、阶段 1–4 旧 Playwright（按最终 IA/认证更新后回归）。

D. 阶段 3/4 遗留与可靠性（能验证则验证，不能则明确记录）
1. **自动 ZIP 归档**：根会话/回合 ≥ 4h 或超时/显式触发（阈值可配以便测试）自动打包：摘要/outcome、会话产物（uploads/workspace/artifacts/WriteUP 等，排除 `.research`/`.git`/node_modules/凭据/密钥/内部 transcript 状态；上限 2000 项/单文件 8MiB/总 64MiB）；安全 zip（路径遍历/符号链接/大小）；core-owned 归档存储、列表/下载/保留/清理策略；事件/概览/文件入口；测试用短阈值/模拟时钟，不真等 4h；完整归档恢复如不做，明确列为 Tier2/后续（不阻塞 Tier1 收口）。
2. **compaction + 研究记忆长程测试**：在真实触发 norma compaction（小 context window/足够多轮工具/研究）条件下，验证压缩后 `researchContextProvider` 仍注入最新研究摘要/run 状态、研究记忆/证据不丢失、稳定前缀；用 fake provider/注入时钟覆盖 3h/4h 模拟与多 Agent；补自动化 Go 测试。
3. **代理流式 + 浏览器录制（尽量验证）**：录制代理改为流式 Tee（SSE/长响应边录边回写，避免整包缓冲；保留大小/超时/截断/错误语义），本地 SSE/长响应 fixture 验证；MCP HTTP/SSE 经代理录制可按需启用；浏览器流量仍受宿主 Chromium 管理策略影响则记录（CDP 网络拦截为可选研究项，不阻塞）；保持无策略环境可验证的路径与文档。
4. **Traffic FTS5**：为流量检索启用 FTS5/索引（migration v21；回填/触发器/降级 LIKE）；host/URL/正文关键词检索与分页；性能/一致性/旧数据/测试；不破坏 traffic_get/blob/隔离/配额/脱敏。
5. **MCP 长驻连接**：会话/run 内复用 MCP 连接（stdio/http/sse）或池化+TTL；取消/结束/根 drain/重启清理子进程/连接；健康/失败重连；测试本地 MCP fixture 验证复用与清理；不破坏发现/门控/审批/证据。
6. **Frida 会话统一（条件）**：将 `frida_start/spawn/spawn_template/attach/stop/session/java_smoke` 等现有 legacy 会话管理器能力以受治理适配器接入 Agent 工具面（审批/审计/证据/角色/会话生命周期）；依赖缺失时明确不可用；测试可用 fake/契约；若因环境/依赖无法完整统一，明确列出已完成/未完成，不阻塞发布。
7. **LLM 裁判真实评估 / accepted 回执（条件）**：有真实模型/平台回执条件时做小规模评估/校验并记录；否则保持既有边界并文档化，不伪造结果；`accepted` 如能关联 Cobble 平台提交/回执 ledger 则增加真实回执校验，否则保留“不替 flag grounding/平台提交”的明确说明。

E. CTF 基准、可靠性/安全门禁与发布
1. **可复现 CTF Agent 基准**：新增 `benchmarks/agent/` 或 `scripts/agent_bench*` + 合成题/本地 fixture（至少 reverse、crypto、forensics、misc、本地 Web 靶场；避免外部目标）；支持 deterministic fake provider 与真实模型模式；记录 solve rate、时间、token/cache、工具调用/失败、伪完成/证据正确性、恢复/取消、多 Agent；模拟 3h/4h 与 compaction 场景；真实模型有凭据/网络则跑并记录（无则明确 pending）；结果写 `docs/prtseek-replication/status/phase-5-benchmark.md` 或 phase-5 报告，不夸大/不把替身当真实模型；可对照 Cobble 基线（非 prtseek 实机）。
2. **CI/本地门禁**：新增 `.github/workflows/ci.yml`（Go vet/test、worker pytest/compileall、control-plane pytest/mypy、frontend typecheck/vitest/build、check_licenses/check_i18n；Playwright 按 runner/环境配置或独立 job；容器构建/冒烟可选）；提供本地一键门禁脚本（复用现有命令）；实际运行本地全量门禁并记录真实结果；远端 CI 若未运行不得声称通过。
3. **安全/稳定性 audit**：认证/会话/CSRF/限速/Basic Auth/旧 API；工作区/题库/归档路径；SSRF/代理/网络策略；ToolBroker 审批/规则/裁判/角色二次校验/研究/派发预算；密钥/日志/事件/审计脱敏；撞库/越权/自锁/重启/取消/孤儿进程/DB 锁；4h 模拟/并发/多 Agent/内存/磁盘/归档；产出安全测试/审计结果。
4. **发布与迁移**：版本/build_id/发布说明/源码提供/AGPL 合规（LICENSE/NOTICE/provenance/第三方/条款）；`deploy/` 更新（反向代理 HTTPS、备份/恢复、升级/回滚、旧库 v17–v20→v21 迁移、legacy MCP 迁移步骤、auth 首次初始化）；`scripts/package_release*`/Docker/systemd 验证（环境允许则运行，否则记录）；发布包/安装/升级文档；最终 `README`/`docs/README` 索引；Git 分支 `feat/prtseek-phase5` 小步提交，不 push/不改远端，保留 `route-audit.md`/既有提示词资料，无 `var/`/构建产物/凭据/第三方素材入库。
5. **合规/法务状态**：`TERMS_OF_USE.md` 法务/负责人签核若已提供则更新版本/日期/记录并重跑 licenses；未提供则保持 pending 并在发布说明/`phase-5.md` 明确（不得宣称已批准）；`BRAND_AND_ASSETS.md`/provenance（阶段 5 新移植代码/提示词/UI 等）更新；`check_licenses.sh`（bash+zsh）与 `check_i18n.sh`、依赖/第三方清单、源码链接/入口复核；prtseek 参考截图仍无则保留 `NOTE.md`，不下载/分发第三方素材。
6. **最终报告/交接**：`docs/prtseek-replication/status/phase-5.md`：Tier 1 收口逐项关账（已实现/条件/未完成/明确不做）、模型池/重试/思考/前缀/Flash 结果、/btw/置顶删除/变量/题库/自动 ZIP/compaction/代理流式/Frida/Traffic FTS/MCP 长驻/旧 API 清理/认证/CI/基准/发布/安全/合规；更新 ADR-0038（如新增）、provenance、README、docs/README、decisions/README、AGENTS、部署/发布文档；给出最终已知限制/后续（Tier 2 CTF-only P6a–P6d）。

四、优先级（如单轮时间受限；不得跳过硬门）
- 必须优先：模型配置统一 + 池/故障转移/熔断/配额/重试/限流 + 思考强度 + 前缀稳定 + 用量/健康/Models 页真实接入 → 自动 ZIP + compaction 长程测试 → `/btw` + 会话置顶/删除 + 最小提示词变量 → 题库至少一条真实 CTFd/书签路径 → Traffic FTS5 → MCP 长驻 → 代理流式 Tee → 认证加固/旧 BFF 写 API 清理/别名清理 → CTF 基准 + CI/本地门禁 + 安全审计 + 发布/合规 → 最终报告。
- 次优先/条件：Frida 会话统一、LLM 裁判真实模型评估、`accepted` 平台回执关联、完整归档恢复/跨端题库同步、浏览器 CDP 拦截、额外像素细节/动效/快捷键、完整键盘与 a11y 审计、真实模型 4h 实跑（若成本/凭据允许）；未完成/条件项必须如实写入 `phase-5.md` 与发布说明，不得假实现/假成功。
- 不可跳过：core 单写者/ToolBroker 无绕过、模型配置不能双权威/密钥不落明文日志、自动 ZIP 安全（排除凭据/隐藏目录/路径遍历）、认证默认启用/可撤销/CSRF/限速、旧 BFF 清理不破坏旧任务/报告、Contest Auto/阶段 1–4 不回归、AGPL/品牌/条款合规、测试真实输出、Git 干净。

五、本轮明确不做（Non-Goals）
- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、通知/调度/触发器/日历、个人后台、Repeater/ScopeSentry；多用户/RBAC/SSO；自动更新/自更新；DSH 作为内核；fork prtseek；品牌/PRTS/须知/第三方截图复制。
- 可编辑收尾提示词/任务超时收尾提示词、定时触发器/任务调度（Tier2；不做假 UI）；完整任务/会话归档恢复若未实现，明确列 Tier2 后续（不阻塞 Tier1 收口）。
- 不复制 prtseek 的缺陷/历史遗留；不得用假数据/空壳/默认禁用认证/假模型配置/假归档/假 Frida 等冒充交付；未完成/环境限制（浏览器代理策略、Frida 依赖、参考截图、法务签核、真实模型凭据）必须显式记录。

六、完成定义（DoD）与验收（Tier 1 收口）
- **模型**：Agent 模型配置在 core 统一管理，Models 页真实可用（profile CRUD/测试/发现/健康/默认/池/重试策略/用量/思考强度）；会话/角色/子会话解析正确；失败转移/熔断/配额/限流/流前重试/流后不重放/前缀稳定/Flash 协议替身通过；旧 BFF ModelProfile 有迁移/legacy 说明，无两套互不相通；真实模型可用时联调/基准有记录。
- **长尾**：`/btw` 真实无工具、独立预算、不污染主会话；会话置顶/删除 UI + 清理安全；提示词变量最小真实实现（或明确不做）；题库至少一条真实导入路径 + 草稿联动；自动 ZIP 安全/列表/下载；compaction+研究记忆长程测试通过；Traffic FTS5；MCP 长驻；代理流式 Tee 本地验证；Frida/LLM 裁判/accepted 按条件交付/记录。
- **清理/认证**：旧 BFF MCP/AgentProfile 写 API、死旧工具/DSH/别名清理完成且不破坏旧任务/报告/证据；Basic Auth 端到端/会话管理/HTTPS 文档/安全审计通过；认证默认启用、无已知高危。
- **基准/CI/发布**：CTF 基准可复现（fake + 真实模型可用时），指标/结果记录；CI 配置 + 本地全量门禁真实通过；发布包/源码/许可/条款/迁移/回滚/部署文档完成；AGPL/品牌/法务状态如实；`phase-5.md` 完整关账。
- **不回归**：Contest Auto、阶段 1–4 功能/Playwright/Go/pytest/前端/worker/license/i18n/start.sh 全部真实通过；无死链/假按钮；Git 仅预期提交/保留项。

七、交付后的最终交接
- 本轮为最终阶段（阶段 5 / 共 5 阶段）。完成后提交 `docs/prtseek-replication/status/phase-5.md`、`phase-5-benchmark.md`（如有）、发布说明/迁移/部署/合规/安全报告、主要 diff 与测试真实结果、Tier 1 逐项关账表、未完成/条件/明确不做项、Tier 2 CTF-only 后续建议（P6a–P6d）。
- 不再生成阶段 6 提示词；后续如启动 Tier 2，按最终计划 P6a–P6d（CTF 运维/知识/自动化/工具深度）另立 ADR/提示词。
```
