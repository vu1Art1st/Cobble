# ADR-0038：阶段 5 模型韧性与 Tier 1 收口（schema v21）

- 状态：已接受（阶段 5，2026-12-20）
- 关联：ADR-0029/0031/0034/0035/0036/0037
- 实现状态：已实现并通过本地门禁与 Playwright 回归；未验证/条件项如实见
  [`docs/prtseek-replication/status/phase-5.md`](../prtseek-replication/status/phase-5.md)

## 1. 背景

阶段 1–4 完成了原生 Agent Runtime、研究协议/四角色/多 Agent、工具生态与治理、Tier 1.5 管理面、
粗粒度视觉与认证、core 角色版本/Workspace/题库（schema v20）。阶段 5 需要把 Tier 1 收口为可发布、
可运营、可验证的状态：模型配置必须由 core 单一权威管理并具备真实故障转移/熔断/重试/限流/健康/用量；
`/btw`、会话置顶/删除、提示词变量、CTFd 取题、自动 ZIP、Traffic FTS5、MCP 长驻、代理流式 Tee 等
长尾必须真实落地；旧 BFF 写面清理、认证/安全审计、CI/基准/发布/合规需要闭环。

## 2. 决策

### 2.1 模型配置统一（core 权威，write-only 凭据）

- core 表 `agent_model_profiles` 扩展为完整 profile：id/name/format（openai/anthropic/openai-responses/fake）/
  base_url/model/context_window/max_tokens/reasoning_effort/thinking_type/request_timeout_ms/max_retries/
  retry_interval_ms/proxy/priority/pool_enabled/enabled/rate_limit_per_sec/rate_limit_per_min/
  session_header_key/cache_enabled/secret_name/is_default。**密钥永不明文存储/回显/写日志/事件/审计**：
  - API 接受只写 `api_key`，写入 core AES-GCM secret store（scope `model`），行内保存 `secret:<name>` 引用；
  - 接受 `secret:<name>` / `env:<VAR>` 引用；无引用时回退 `COBBLE_MODEL_API_KEY`；
  - 列表/详情只返回 `credential_ref` 与 `has_api_key`，审计仅记字段名/格式/模型/是否有凭据。
- core API（BFF `/api/v1/agent/**` 同源代理）：`GET/POST /model-profiles`、`GET/PATCH/DELETE /model-profiles/{id}`、
  `POST .../{id}/default|test|discover|effort/probe|health/reset`、`GET /model-profiles/{id}/effort-probes`、
  `GET /model-health`、`GET /model-usage`、`GET /model-records`（默认关闭）、`GET /models/effective`。
- 有效模型解析：**会话覆盖 > 角色默认 profile > 全局 default（DB） > 环境默认（`COBBLE_MODEL_*`）**；
  子会话继承父有效模型；Agent 对话、派发、研究、side-question、judge 均走同一解析。
- Models 页面改为 CoreModelsView（core profile CRUD/测试/发现/健康/默认/池重试/思考探测/用量/角色绑定提示）；
  旧 BFF `ModelProfile` 作为 legacy 分区只读展示，原 BFF 写接口保留兼容但带
  `Deprecation`/`Sunset`/`Warning` 响应头，不再被新 Models/Agent 页面调用；一次性幂等迁移命令
  `python -m cobble.legacy_model_migrate` 将旧行导入 core（只映射 `secret:` 引用，不迁明文；支持 dry-run/apply/
  report/rollback-report，报告不含 secret 名称/值）。
- BFF 旧 MCP 与 AgentProfile 写 API 已返回 **410**（`legacy.api_removed`），对应兼容测试已删除/改为清理断言；
  旧行仅保留读取/解析用于旧任务/报告，页面 `legacy-agents` 改为只读，工具页移除旧 BFF 工具/评审分区。

### 2.2 Provider 池、熔断、重试、限流与用量/健康

- 池顺序：有效 profile 优先，其余 DB 启用且 `pool_enabled` 的 profile 按 default/priority/id 排序；上下文窗口
  估计过滤（全部超限时选最大窗口）；环境 `default` 仅在无 DB profile 时作为兜底成员。
- 失败分类：401/auth、402/quota（429+额度文案规范化为 quota/402）、403/forbidden、404/not_found 为**硬失败**；
  5xx/408/429/network/timeout/empty 为**瞬时失败**；400/413/context_length/invalid/协议错误为**确定性不可重试**；
  流中断/协议完整性错误不重试、不转移。
- 熔断：硬失败立即熔断，冷却默认 30min（`COBBLE_MODEL_HARD_COOLDOWN` 可调）；瞬时失败连续 3 次熔断，
  冷却阶梯 1/5/30min；`agent_model_health` 持久化 state（healthy/degraded/cooling/hard）、连续失败、hard 标志、
  cooldown_until、错误分类/摘要、最后成功/耗时。全部 cooling 时返回显式 `no available model profile` 错误，
  不静默降级；冷却后可半开探测，成功即复位。
- 重试：仅瞬时失败且未熔断时按 profile `max_retries` 重试（间隔 `retry_interval_ms` 或指数退避）；流式仅在
  **尚未向调用方 yield 内容/工具事件** 前保留安全窗口；已输出后的流中断直接报错且不重放/不转移；
  缺少 finish_reason 的终止不被视为成功。
- 共享滚动限速：per-profile 1s/1min 窗口（`rate_limit_per_sec`/`rate_limit_per_min`，环境默认可配），重试也计数，
  限速器按 profile 在 Engine 内共享重建不丢配额。
- 用量：`agent_model_usage` 记录每 attempt 的 session/run/profile/model/attempt/status/error_class/
  transferred_from/start/end/latency/input/output/cache read+write/reasoning/request/response chars；
  fallback 事件与审计（`model.fallback`）、健康事件（`model.health`）；Models 页展示池健康、转移与用量。
  可选 `COBBLE_AGENT_RAW_MODEL_RECORDS=1` 时把 HTTP wire request/response 脱敏后写入 `agent_model_records`
  （限制 256KiB/条、保留最近 500 条；不记录 Authorization 等 header；`sk-...`/Bearer/等模式脱敏）。
- 思考强度：`agent_model_effort_probes` 以 profile+format+model+key hash+effort+thinking_type 缓存实测结果；
  **未验证或探测失败的 effort 不会发给模型**（使用模型默认）；Models 页提供探测按钮并只显示已验证强度的提示。
- Flash 适配：移植 prtseek 的 Chat Completions 完整性、SSE 工具事件串行化、推理内容缓存/历史修复、
  Responses 推理 item 签名回放与流式终态校验；协议不完整/未配对工具/缺 finish_reason 报 `FlashProtocolError`
  且不执行任何缓冲工具、不重试。未使用真实 DeepSeek 凭据做真实模型联调（环境无凭据），已用协议替身/录制
  fixture 测试覆盖。

### 2.3 提示词变量与稳定前缀

- 可编辑角色提示词支持最小 Go template 变量：`{{.Now}}`（会话创建时间固定，跨重启/多轮字节稳定）、
  `{{.NowTurn}}`（每轮刷新）、`{{.AgentKey}}`、`{{.Workspace}}`。
- 保存/预览时校验模板：未知变量/语法错误返回 400，不保存；runtime 渲染失败时使用安全默认角色提示词并写
  `prompt.template_error` 事件与审计，不发送半渲染模板。
- 固定方法卡/证据优先级/协作/研究协议仍在渲染结果之后由 host 追加，模板不能覆盖。AgentCore 使用
  `DynamicBoundary=1` 标注静态 system 段；研究记忆/运行状态作为后续动态 system 段追加，不改变静态前缀字节。
- Agents 编辑器显示变量说明、一键插入、预览示例值；预览与实际渲染共用同一函数。

### 2.4 对话长尾：/btw、会话置顶/删除

- `/btw`（审批旁路提问）：`agent_side_questions` 表 + core API
  `GET/POST/DELETE /sessions/{id}/side-questions`、`GET /side-questions/{id}`、`POST .../cancel`。
  - 独立模型调用：复用统一有效模型/池/健康/用量（usage 的 session_id 为空，独立于主 workflow 预算），
    不注入任何工具、不写主会话 transcript/研究记忆/run 预算、不派发；
  - 上下文：审批快照（input/detail 脱敏有界）+ 当前轮摘要 + 研究/outcome 摘要 + 最近最多 20 条历史旁路问答
    （总量有界）；超时默认 120s、每会话最多 2 个并发；支持 timeout/cancelled/failed 状态与取消；
  - 前端审批卡/概览提供入口，右侧可拖拽面板（移动端底部 Drawer）、2s 轮询、清空确认、错误/超时/取消/加载；
  - 每次创建/完成/失败/取消/清空入会话审计；Go 测试覆盖无工具、独立用量、不污染主会话、上下文有界、
    并发上限/取消，Playwright 覆盖真实 UI。
- 会话置顶/删除：`agent_sessions.pinned_at`（v21 增量）；`POST /sessions/{id}/pin`；列表排序 pinned desc/updated desc；
  `DeleteSession` 明确级联删除目标会话子树（任意运行中→409），清理每个会话目录/归档元数据，不触碰其他会话或
  全局工作区；根/子策略在 API/UI/文档明确。前端会话列表置顶/取消置顶、删除确认（提示工作区清理）、移动端可用。

### 2.5 题库长尾与导入/导出

- 真实 CTFd 路径：`POST /api/v1/agent/library/import/ctfd`（base_url+challenge_id 或直接 url；可选只写 token/cookie）。
  - 使用 core 统一 EgressPolicy/governedDirectHTTPClient（SSRF/私网/元数据/重定向检查；跨源附件不携带凭据）；响应/附件
    大小上限（8MiB API、32MiB/文件、64MiB 总、32 文件）；凭据不落日志/审计/响应；失败明确。
  - 题目名称/描述/分类/连接信息/tags 与附件写入 core-owned 题库（`var/data/library/<id>/files`）；不复制第三方素材/品牌。
- JSON 导出：`GET /api/v1/agent/library/{id}/export` 输出 `cobble-library-v1`（含 base64 文件），可被现有 JSON 导入
  再次导入，支持跨端/备份；保留本地题面/文件/题包导入与 Composer 草稿联动。与 Challenges/flag 账本关系保持分离。
- 测试覆盖本地 CTFd fixture（含 token/cookie/附件/审计不泄密/导入再导入/网络策略阻断）。

### 2.6 自动 ZIP 归档

- core-owned 归档：`var/data/archives/`（`COBBLE_AGENT_ARCHIVE_DIR` 可覆盖）+ `agent_archives` 表。
- 自动触发：根 run 结束且总时长 ≥ `COBBLE_AGENT_ARCHIVE_THRESHOLD`（默认 4h）或结果/原因含 timeout/deadline；
  显式 `POST /sessions/{id}/archive`；60s 去重；事件/审计/列表/下载/删除/清理 API。
- 安全边界：只打包 allowlist 根（workspace/uploads/artifacts/evidence）与根级 WRITEUP/EXP/REPORT/*.md；
  排除 `.research`、`.git`、node_modules、__pycache__、transcript、tmp/home、隐藏文件、符号链接、环境/密钥/
  凭据文件及内容级可识别凭据；限制 2000 项/单文件 8MiB/总 64MiB（跳过项写 `archive-skipped.json`）；
  Zip 内路径限定相对安全路径；归档文件名/SHA/大小/项数入库，下载经 core API（BFF 同源代理）。
- 完整恢复/跨端恢复明确列为 Tier 2 后续（不阻塞 Tier 1）。

### 2.7 阶段 3 遗留

- **Traffic FTS5**：v21 新增 `agent_traffic_fts`（url/req_body_text/resp_body_text/host 外部内容表 + INSERT/DELETE/
  UPDATE 触发器，旧行回填）；`SearchAgentTraffic` 关键词先走安全引用化的 FTS5 MATCH（token 上限 16），无 token 命中/
  语法问题时回退 LIKE；host/URL/正文关键词与分页/隔离语义保持；测试覆盖插入/更新/删除/purge/回退/标点安全。
- **MCP 长驻连接池**：`mcpManager` 按 session+server 配置哈希池化连接（stdio/http/sse），初始化一次复用；配置变更/超时/
  取消/unreachable 逐出重建；`COBBLE_AGENT_MCP_IDLE_TTL`（默认 5m）空闲回收；会话/run 结束、删除、engine Close
  清理连接/子进程；read-only 发现失败重试一次，工具调用不自动重放副作用。测试用本地 HTTP MCP fixture 验证复用、
  discover 复用、会话/重启清理与 idle TTL。
- **代理流式 Tee**：代理响应边读边转发（SSE/长响应逐块 Flush），仅保留有界捕获（`max_body_bytes+1`）供流量索引/
  blob 写入并保留实际请求/响应字节数；HTTPS 使用直接写连接的 HTTP/1.1 流式 chunked writer，异常中断不写终止 chunk；
  保留原有策略/拦截/超时/错误语义。测试用本地 SSE fixture 验证首块在服务端延迟前到达且记录完整。
- **Compaction + 研究记忆长程**：真实触发 norma compaction（本地协议替身 provider、低 context window、多轮工具/研究），
  验证压缩后仍注入最新研究摘要与 run 状态、静态 system 前缀字节稳定、`.research` 证据/条目/运行状态不丢失、
  最终完成；另有 3h/4h 模拟由既有阶段 2 deadline 测试与阶段 5 归档时长测试覆盖。
- **Frida 会话统一（条件未完成）**：core 已保留受治理子集 `frida_preflight/frida_ps` 与 contract；
  `frida_start/spawn/spawn_template/attach/stop/session/java_smoke` 仍由旧 BFF 会话管理器实现，core 适配器明确返回
  “不可用”，未伪造成功。因环境/依赖与迁移风险，该条件项如实记录为后续，不阻塞发布；测试断言不可用契约。
- **LLM 裁判/真实评估（条件未完成）**：裁判已改走统一 ProviderPoolFor（获得池/健康/用量，独立于 workflow 预算），
  但无真实模型凭据做质量评估；`accepted` 仍要求 acceptance 证据且明确不替代 Cobble flag grounding/平台提交，
  未伪造平台回执。

### 2.8 认证/安全与旧面清理

- BFF 认证继续默认启用；新增 `POST /auth/sessions/revoke-others`、`POST /auth/sessions/revoke-all`（全部撤销时清 Cookie）
  与 UI 按钮；请求体声明大小上限 132MiB（BFF 先拒绝更大请求体），保留各端点自身限制。
- 修复安全响应头在幂等响应缓冲/回放中丢失的问题：`_snapshot_headers` 保留 CSP/XFO/Referrer/Permissions/COOP/
  Cache-Control/WWW-Authenticate/Deprecation/Sunset/Warning。
- 旧 BFF MCP/AgentProfile 写 API 统一在认证/CSRF 之后、路由校验之前返回 410；旧 MCP 工具评审/调用路由 410；
  旧 BFF 工具页分区分区移除（保留旧任务/报告/证据页与读取）；`legacy-agents` 只读。
- 保留旧 BFF ModelProfile 写接口作为有到期日头的兼容窗口（仅旧任务/报告者），新 Agent/Models 路径不读它；
  迁移命令将其导入 core。**明确偏差**：未在本阶段把旧 ModelProfile 写 API 改为只读，计划在兼容窗口结束移除。

### 2.9 CI、基准、发布与合规

- `.github/workflows/ci.yml`：Go vet/test、worker compileall/pytest、control-plane pytest/mypy、frontend
  typecheck/vitest/build、license/i18n，另设需 runner 变量启用的 self-hosted Playwright job。
- `scripts/ci_gate.sh`：本地一键全量门禁（含 build/status 与可选 Playwright）；本轮真实运行通过。
- `benchmarks/agent/`：6 个合成/本地 fixture 用例（reverse/crypto/forensics/misc/web + 无证据负对照）、
  deterministic fake 与 real 两种模式；fake 结果与真实模型 pending 状态如实记录于
  `docs/prtseek-replication/status/phase-5-benchmark.md`。
- 发布：`deploy/README.md`（威胁模型/初始化/HTTPS Caddy+nginx/备份恢复/升级回滚 v17–v21/迁移命令/发布包），
  `deploy/cobble.env.example` 新增开关；修复发布包缺失 `profiles/` 与 `cobble-toolcheck` 根解析、Ghidra 在只读
  `$HOME` 下使用临时 XDG 配置；发布包构建与解包验证真实通过。
- 合规：条款仍为**工程定稿、法务/负责人签核 pending**；`provenance.md` 增加阶段 5 逐文件复用表；
  未复制品牌/PRTS/第三方截图/原条款；`check_licenses.sh`（bash+zsh）与 `check_i18n.sh` 通过。

## 3. 被拒绝的备选

- BFF 保存模型 profile/健康/用量形成第二权威：拒绝；BFF 仅代理，core 是唯一写入者。
- 依赖 SDK 内部自动重试而忽略流式安全窗口/副作用重放：拒绝；宿主外层的安全窗口和分类是唯一策略。
- 直接把未验证 effort 发给模型或 UI 展示为可选：拒绝；必须 probe 缓存。
- 用伪实现/空按钮冒充 `/btw`、归档、CTFd、Frida 或真实模型基准：拒绝；条件项必须显式标注。
- 继续保留旧 BFF MCP/AgentProfile 写接口或旧工具评审 UI：拒绝；已 410/移除，只保留最小读取兼容面。

## 4. 迁移与兼容

- Schema 从 v20 → **v21**（增量）：`agent_model_profiles` 新列、`agent_sessions.pinned_at`、`agent_model_health/
  usage/effort_probes/records`、`agent_side_questions`、`agent_archives`、`agent_traffic_fts`+触发器+回填；
  v17–v20 自动升级且旧数据可读。回滚：用升级前备份 `var/data/cobble.db` 并回退旧二进制；旧版本忽略新增表/列。
- 旧 BFF ModelProfile/MCP 迁移：两个 `cobble.legacy_*_migrate` 命令幂等、默认 dry-run、支持报告与回滚报告。
- 旧 BFF MCP/AgentProfile 写调用方应改走 core `/api/v1/agent/**`；旧读页面继续工作。

## 5. 验证与已知限制

- 真实运行结果见 `phase-5.md`；基准见 `phase-5-benchmark.md`；安全审计见 `docs/SECURITY_AUDIT_PHASE5.md`。
- 环境/条件未完成：真实模型联调与真实模型基准（无凭据）、法务签核（pending）、prtseek 实机参考截图（无构建/C 环境，
  不下载第三方素材）、Frida 会话统一、LLM 裁判真实评估、真实平台 `accepted` 回执校验、浏览器 CDP 拦截、
  完整归档恢复、旧 ModelProfile 写 API 最终移除、Docker 镜像构建（本轮未验证构建）。
