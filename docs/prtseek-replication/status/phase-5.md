# 阶段 5 完成报告（P5 / M5，Tier 1 收口）

> 日期：2026-12-20（Asia/Shanghai）
> 分支：`feat/prtseek-phase5`（基于 `feat/prtseek-phase4`）
> 范围：Cobble × prtseek 复刻的**最终阶段（5/5）**：模型配置统一/provider 韧性/思考/前缀/Flash/用量，
> `/btw`、会话置顶删除、提示词变量、CTFd 取题与题库导出、自动 ZIP、compaction 长程、Traffic FTS5、MCP 长驻、
> 代理流式 Tee、认证/安全加固、旧 BFF/DSH 清理、CTF 基准、CI/本地门禁、发布/迁移/合规审计。
> 未扩展到 Tier 2/渗透测试域；未实现条件项在 §5/§6 如实标注。
> 相关决策：[ADR-0038](../../decisions/0038-phase5-model-resilience-tier1-closeout.md)；基准：
> [`phase-5-benchmark.md`](phase-5-benchmark.md)；安全审计： [`docs/SECURITY_AUDIT_PHASE5.md`](../../SECURITY_AUDIT_PHASE5.md)；
> 发布说明：[`docs/PHASE5_TIER1_RELEASE_NOTES.md`](../../PHASE5_TIER1_RELEASE_NOTES.md)；
> 部署/升级/回滚： [`deploy/README.md`](../../../deploy/README.md)。

---

## 1. 阶段结论（TL;DR）

- **模型统一已落地**：core 拥有完整 Agent 模型 profile（元数据/池/重试/限速/健康/用量/思考探测/默认），
  密钥只写（secret store/`secret:`/`env:` 引用），Models 页改为 core 权威（CRUD/测试/发现/健康/默认/池/用量/
  角色绑定/legacy 通知）；会话覆盖 > 角色默认 > 全局默认 > 环境默认解析统一，子会话继承；旧 BFF ModelProfile
  保留 legacy 分区并提供一次性幂等迁移命令（只映射 secret 引用）；旧 BFF MCP/AgentProfile 写 API 已 410。
- **Provider 韧性已落地并测试**：有序池/上下文过滤/硬软熔断（1/5/30min、硬 30min）/冷却持久化/429+quota 规范化、
  安全窗口重试/流后不重放/缺 finish_reason 判失败/共享滚动限速/无法连接显式错误/冷却后恢复；每条 attempt 记录
  profile/transfer/错误分类/延迟/input/output/cache/reasoning tokens；可选 wire 原始记录脱敏且默认关闭。
- **思考强度/前缀/Flash**：effort 探测缓存，未验证强度不发送；`Now` 会话固定、`NowTurn` 每轮刷新与稳定前缀测试；
  Chat Completions Flash SSE 工具串行化/历史修复/推理缓存、Responses 推理 item 签名回放/流式终态完整性校验，
  协议替身测试通过（真实 DeepSeek 凭据联调 pending）。
- **对话/题库长尾**：真实无工具、独立用量/预算/超时/并发/取消的 `/btw`（core API + 审批/概览入口 + 可拖拽面板）；
  会话置顶/级联删除（运行中拒绝、清理会话树、隔离其他会话）；角色提示词 4 个模板变量（校验/预览/一键插入/runtime 渲染）；
  真实 CTFd API 安全拉题（SSRF/白名单/大小/凭据只写）+ JSON 导出/再导入；自动 ZIP 安全归档（阈值/超时/显式、
  2000 项/8MiB/64MiB、排除 `.research`/hidden/密钥/符号链接等）。
- **阶段 3 遗留**：Traffic FTS5（v21 表+触发器+回填+FTS/LIKE 回退）；MCP 连接池（stdio/http/sse 复用、TTL、
  取消/结束/重启清理、重连）；代理 SSE 流式 Tee（逐块 Flush、有界捕获、HTTPS 流式 chunked writer、实际字节数）；
  compaction+研究记忆长程测试（真实触发 compaction，仍注入研究摘要/run 状态、稳定前缀、证据/条目不丢，完成）。
- **安全/清理**：认证默认启用、会话撤销其他/全部、改密撤销、CSRF/Origin/限速/Basic Auth 测试、132MiB 请求体上限；
  修复幂等响应回放丢失安全头；旧 BFF MCP/AgentProfile/MCP 评审与本页写面 410；旧工具页分区移除，legacy-agents
  只读；工具/模型密钥/日志/审计脱敏检查通过。
- **基准/CI/发布**：CTF 基准 6 个合成/本地 fixture（fake 模式 5/5 正向解出 + 负对照正确识别伪完成；真实模型模式
  因无凭据 pending，不伪造）；`.github/workflows/ci.yml` + `scripts/ci_gate.sh` 本地全量门禁真实通过；
  `scripts/package_release.sh` 发布包构建/解包验证通过（修复 profiles 漏打包、toolcheck 根解析、Ghidra 只读 HOME）；
  条款法务签核仍 **pending**。
- **最终复核与 P1 修复（P5 后补记）**：独立只读复核未发现 P0；3 个 P1 已修复并重新验证——① 发布包改为**全量工作台包**
  （core/Contest Auto + `control-plane/` + `frontend/` 源码/预构建 dist），从解包产物实际启动工作台验证；`workbench_check`
  缺前置返回非 0；由最终提交构建、sha 在 `dist/*.sha256`；② Models 页保留完整 `env:`/`secret:` 凭据引用、内置
  `default`/`fake` 只读、`max_retries=0` 不再被改成 3；③ `run.finished` 事件先于终态 run 可见、订阅者在终态后唤醒，
  补终态不变量测试；**真实模型 6 题基准已跑**（5/5 正向、负对照不伪造、0 false completion、约 1.07M tokens、198.3s，
  见 `phase-5-benchmark.md`）；真实模式基准修复了隔离 fixture 自动放行审批、事件分页、结构性 `evidence_ok`；
  详见 [`phase-5-final-review.md`](phase-5-final-review.md)。
- **测试真实通过**：Go vet/全量 test、worker compileall+pytest 8、control-plane pytest 381+mypy 175、frontend
  tsc/vitest 70/build、i18n、licenses（bash+zsh）、start.sh build/status（bash+zsh）、toolcheck（`toolcheck: OK`）、
  m0、Playwright phase1–4 回归 + 新 phase5 7 项检查、发布包验证。

---

## 2. Tier 1 逐项关账

图例：**已实现**（真实代码+测试/真实运行证据）；**部分/条件**（有真实实现或明确条件但未完整达成）；
**未实现/非目标**（明确不做或环境/条件缺失，不冒充）。

### A. 模型统一、Provider 韧性与 LLM 管理

| 项 | 状态 | 证据/说明 |
|---|---|---|
| Agent 模型 profile core 权威 CRUD/元数据/池/重试/超时/代理/优先级/密钥只写/默认/启用 | 已实现 | `internal/blackboard/agent_v21.go` + `internal/agent/phase5_models.go`；Go `TestPhase5ModelProfileAPI*`；secret store 仅存密文，响应/审计无明文 |
| 有效模型解析（会话>角色>全局>环境，子会话继承） | 已实现 | `EffectiveModelProfileID`/`ProviderPoolFor`；`GET /models/effective`；角色默认选项来自 core |
| Models 页真实管理（CRUD/测试/发现/健康默认/池/重试/用量/角色绑定/legacy 分区） | 已实现 | `CoreModelsView.tsx`；Playwright phase5 `coreModels`；旧 BFF ModelProfile 作为 legacy 只读展示 |
| 旧 BFF ModelProfile 一次性幂等迁移（secret/env 引用、dry-run/apply/report/rollback、无明文） | 已实现 | `control-plane/src/cobble/legacy_model_migrate.py` + 5 个 pytest |
| 旧 BFF ModelProfile 写 API 标 deprecated/只读并最终移除 | **部分/偏差** | 已加 `Deprecation/Sunset/Warning` 且新 UI/Agent 不读不用；**写接口仍可工作**（兼容旧任务/报告者），未改为只读；计划兼容窗口结束移除，见 ADR-0038 §2.8 |
| 多 profile 有序池/上下文过滤/轮转或等价 | 已实现 | 有效 profile 优先+default/priority/id；上下文超限跳过（全部超限选最大窗口）；测试 `TestPhase5ModelPool*`/context filter |
| 失败分类（401/402/403/404 硬，429+quota→402，5xx/network/timeout/empty，确定性 4xx/协议） | 已实现 | `classifyModelError`；测试 auth/quota/5xx/429/empty/context/protocol |
| 硬/软熔断+冷却 1/5/30min+持久化 health/cooldown+恢复 | 已实现 | `agent_model_health`；硬 30min、软 3 次 1/5/30；冷却后探测恢复；测试通过 |
| 仅未提交输出/工具副作用前转移；流后不重放；无可用显式错误 | 已实现 | `resilientProvider.Stream` 安全窗口；测试 partial 后不调用 B、全部 cooling 返回 `ErrNoAvailableModel` |
| 重试（连接/5xx/429/empty/流前安全窗口，退避/次数）；不可重试（schema/协议/上下文/确定性 4xx/配额） | 已实现 | `maxRetries`/`retry_interval_ms`/backoff；测试 503 两次后成功（3 calls）、429 quota 1 call、协议不重试 |
| 超时（header/idle/总时长等价范围） | 部分/等价 | core 使用 per-attempt 请求超时（`request_timeout_ms`）+ 上游 SDK 超时/context；没有独立 header/idle 三段细分配置，文档明确等价边界 |
| 共享滚动限速（1s/1min） | 已实现 | Engine per-profile limiter；测试第二次同秒调用等待 ≥900ms；profile/环境可配 |
| 逐 attempt 用量/转移/错误/延迟/缓存/推理 token 账本 | 已实现 | `agent_model_usage` + Models 页用量；Go 断言 transfer/usage；reasoning tokens 通常由 provider 未上报时为 0 |
| 可选 raw request/response 记录（开关/脱敏/大小/保留/不落密钥） | 已实现（wire 层，默认关闭） | `agent_model_records` + wire transport；256KiB/条、最近 500、测试脱敏 `sk-`/`api_key`；不记录 headers |
| Models/Usage 页健康四档/cooldown/池状态/重试/转移/用量 | 已实现 | health state/cooldown；Models 页健康/池提示/用量明细；重试策略在编辑表单 |
| 思考强度探测/缓存/未验证不发/持久化 | 已实现 | `agent_model_effort_probes` + `probeEffort`；测试未验证不发送、探测 high 支持/low 拒绝、仅 verified 发送 |
| 前缀稳定（静态/动态分离、Now 固定、NowTurn、DynamicBoundary、cache tokens） | 已实现 | `phase5_prompts.go`；`DynamicBoundary=1`；compaction 测试前缀字节稳定；cache token 来自 usage 展示；无 provider cache 字段支持时文档说明（providers 默认自动缓存/usage） |
| 会话粘性 header/缓存字段按配置 | 已实现（可配 header） | `session_header_key` 通过 transport 注入；`cache_enabled` 元数据/展示；不支持 profile 级 cache_control 的协议不伪造 |
| DeepSeek Flash 适配（流式工具缓冲/完整性/思考回放/Responses 签名/错误分类） | 已实现（协议替身）；真实模型 chat 路径已跑，Responses 真实分支未验证 | `internal/agent/phase5_flash.go` 移植 prtseek 逻辑；`phase5_flash_test.go` 覆盖交错并行工具、截断/缺 finish_reason/错误帧、历史修复/会话隔离、Responses cold replay/tool 身份；真实模型 6 题使用 `deepseek-v4.1-flash` 的 OpenAI-compatible chat/SSE 路径 |
| 真实模型测试连接/发现/联调记录 | 真实模型 6 题基准已跑；`/test`、`/discover` 仍仅本地 fixture 验证 | `/test` `/discover` 对本地 HTTP fixture 完成；真实端点上的 Models 测试/发现未单独跑；真实模型走 core 6 题基准/直接 HTTP smoke |
| 无模型显式错误/环境默认 fallback | 已实现 | 无 DB/无 key 返回 ErrModelNotConfigured；`COBBLE_MODEL_*` 保留 fallback；测试 |

### B. 阶段 4 长尾

| 项 | 状态 | 证据/说明 |
|---|---|---|
| `/btw` 真实无工具/独立预算/独立=1–2 调用（实际 1 次 Complete）/120s/并发限制/不写 transcript/研究记忆/主预算/不派发 | 已实现 | `phase5_btw.go`；测试无 tools、usage session 为空、turns/messages/evidence 主会话未增加、并发第 3 个 429、取消 cancelled、审批快照/历史≤20；面板 2s 轮询/清空/取消/错误/超时状态；Playwright `btwPanel` |
| 会话置顶/删除 UI + 清理安全 + 子会话策略 | 已实现 | `pinned_at`+pin API+排序；DeleteSession 子树级联/运行拒绝/目录清理/其他会话隔离；Go `TestPhase5SessionPinAndCascadeDelete`；Playwright `sessionPin/sessionDelete` |
| 提示词变量最小真实实现（Now/NowTurn/AgentKey/Workspace）+校验+预览+一键插入+运行渲染+不冲突固定追加 | 已实现 | `phase5_prompts.go`/`prompts.go`/`RolesView.tsx`；Go `TestPhase5PromptVariables*`（稳定前缀、校验、preview sample、真实 runtime 请求渲染）；Playwright `promptVariables` |
| 可编辑收尾/任务超时收尾提示词、定时/日历触发器 | **非目标/Tier2** | 需 runtime 新语义，未做假 UI；按用户边界记录 |
| CTFd/当前题页真实导入路径（至少一条） | 已实现（CTFd API） | `POST /library/import/ctfd`；本地 CTFd fixture/凭据/附件/SSRF 策略/导出再导入测试；浏览器书签/CTFd 页面脚本未做 |
| 题库 JSON 导出/导入/备份、跨端 | 已实现（单题导出/现有 JSON 导入 + 草稿联动） | `/library/{id}/export` + 测试 re-import；批量整库打包/跨端同步未做 |
| 像素/可访问性收尾/视觉证据 | 部分/环境限制 | 关键主题/布局/移动端/焦点/reduced-motion 断言通过；新增 Models/BTW/session 控件有 testid/aria；03a 全部细节未逐条；prtseek 实机截图仍无（环境无构建/C 环境，不下载第三方），保留 `var/evidence/prtseek-reference/NOTE.md` 与 Cobble 实机截图（phase4 26 张 + phase5 2 张） |

### C. 认证/安全与旧 BFF/DSH 清理

| 项 | 状态 | 证据/说明 |
|---|---|---|
| Basic Auth 端到端（启用/401 质询/凭据/关闭/CSRF） | 已实现（pytest 独立 HTTP 客户端） | `test_auth.py`；Playwright 未启用避免自锁；UI 提示与保存 |
| 会话管理列表/撤销其他/全部/改密撤销/过期/空闲 | 已实现 | 新增 `revoke-others`/`revoke-all` API+UI+测试；改密撤销；TTL 测试 |
| HTTPS 反向代理文档 + TLS/Secure cookie/信任边界 | 已实现 | `deploy/README.md` + `Caddyfile.example`/`nginx.conf.example`；`X-Forwarded-Proto` 仅信任受控代理文档 |
| 安全响应头/CSP/请求体限制/限速/CSRF/Origin/CORS 同源/错误不泄密 | 已实现 | 修复幂等回放安全头；132MiB 上限测试；无 CORS 通配；脱敏/错误 envelope |
| 安全测试/红队用例（越权/CSRF/会话固定/路径/SSRF/审批/角色/密钥/日志/旧 API） | 已实现（既有+新增） | Go 工作区/题库/归档路径、网络策略/SSRF、ToolBroker 审批/角色测试；pytest 认证/限速/CSRF/Basic/旧 API 410；审计脱敏测试；未做外部渗透测试 |
| 旧 BFF MCP/AgentProfile 写 API 移除/410 + 兼容测试清理 | 已实现 | 认证后路由前 410（`legacy.api_removed`）；旧测试删除/改清理断言；旧读取/解析保留供旧任务/报告 |
| 旧 BFF MCP 工具评审/调用写面与旧工具页分区清理 | 已实现 | `/mcp-tools/*`、`/mcp-tool-calls` 410；`ToolsHubView` 仅 core Agent 工具；旧 `ToolsView` 不再接入导航；阶段 3 Playwright 仍通过 |
| `legacy-agents` 只读/明确 | 已移除（Tier 1 收口补强） | 阶段 5 时只读；P5 后按用户要求移除 `legacy-agents` 路由/页面/入口（旧 AgentProfile GET 仅内部/旧报告兼容） |
| 旧 DSH 对话/死代码/别名处置 | 已移除公开 HTTP（Tier 1 收口补强） | 旧 BFF `sessions`/`turns`/`harness`/`harness_diagnostics`/`agent_turns`/`model_aliases` HTTP 移除；`agent-tools`/`agent-settings` 别名移除；旧任务/报告内部 runner/协调器与只读兼容保留；详见 ADR-0039/phase-5-final-review §8 |
| `legacy_mcp_migrate` 使用指引集成部署/升级文档 | 已实现 | `deploy/README.md`；命令测试通过 |
| 旧 BFF ModelProfile 写 API 最终移除 | 未完成（兼容窗口） | 见 A 表；已 deprecated 且新路径不依赖 |

### D. 阶段 3/4 遗留与可靠性

| 项 | 状态 | 证据/说明 |
|---|---|---|
| 自动 ZIP（≥4h/timeout/显式；2000 项/8MiB/64MiB；安全路径/排除凭据/`.research`/hidden；core 存储/列表/下载/删除/清理；事件/入口） | 已实现（完整恢复未实现=后续/Tier2） | `phase5_archive.go`；Go `TestPhase5ArchiveSafetyAndAutoTrigger` 校验 zip 条目/排除/下载/删除/时长+timeout；`ArchiveDir`/阈值可配；文件弹窗归档列表+overview 创建按钮 |
| compaction+研究记忆长程（3h/4h 模拟、多 Agent 条件） | 已实现 compaction/研究记忆；3h/4h/多 Agent 由既有测试覆盖 | `TestPhase5CompactionKeepsResearchContextAndStablePrefix` 真实触发 norma compaction（7 次压缩调用）、研究条目/观察保留、完成、稳定前缀；3h/4h 见阶段2/归档模拟；多 Agent 见阶段2 delegation；未做真实模型 4h 实跑 |
| 代理流式 Tee（SSE/长响应/记录/大小/超时/错误语义） | 已实现（本地验证） | 代理逐块 Flush + 有界捕获 + 实际字节数；HTTPS 自定义 chunked 流式 writer；`TestPhase5ProxyStreamsSSEWhileRecording` 首块提前到达+记录完整；MCP HTTP/SSE 默认走 governed direct（不经录制缓冲，保留策略） |
| 浏览器录制/CDP 拦截（条件） | 未实现/研究项 | 仍受宿主 Chromium 管理策略影响；不阻塞 Tier1；文档记录 |
| Traffic FTS5（v21、回填/触发器/降级 LIKE、host/URL/正文、分页/一致性） | 已实现 | `agent_v21.go` + `agent_v19_traffic.go`；`TestPhase5TrafficFTS5*` 覆盖插入/更新/删除/purge/回退/隔离/分页/标点安全 |
| MCP 长驻（stdio/http/sse 复用/池/TTL/取消/结束/重启清理/健康重连） | 已实现 | `phase3_mcp_manager.go` 池；`TestPhase5MCPConnectionPoolReusesAndCleansUp` 复用/discover/会话清理/engine restart/TTL；phase3 测试回归通过 |
| Frida 会话统一（条件） | 未完成/明确不可用 | core 仅受治理子集 `frida_preflight/frida_ps`；legacy 会话动作返回明确不可用（新增契约测试），未伪造；依赖/迁移风险记录为后续 |
| LLM 裁判真实评估（条件） | 部分 | 裁判走 ProviderPoolFor（池/健康/用量、独立预算）；无真实凭据质量评估，pending |
| `accepted` 平台回执关联（条件） | 保持既有边界 | 仍要求 acceptance 证据且明确不替代 flag grounding/平台提交；未伪造回执校验 |

### E. 基准、CI、发布、合规

| 项 | 状态 | 证据/说明 |
|---|---|---|
| 可复现 CTF Agent 基准（reverse/crypto/forensics/misc/本地 Web + 负对照；fake+real 模式；指标/场景） | 已实现（fake + 真实模型各 1 次） | `benchmarks/agent/`；`phase-5-benchmark.md`；fake 正向 5/5、负对照 false completion 检出；real 正向 5/5、负对照不伪造、0 false completion；真实模式修复审批自动放行/事件分页/结构性 `evidence_ok` |
| 真实模型基准 | **已完成单次 6 题**；4h/多 Agent/取消/成本仍 pending | `COBBLE_MODEL=deepseek-v4.1-flash`；198.3s、98 工具调用/16 失败、1.07M tokens、cache_read 400k；不宣称 4h/真实比赛 |
| CI 配置（Go/worker/control-plane/frontend/license/i18n/Playwright 条件 job） | 已实现（本地真实通过；远端未运行） | `.github/workflows/ci.yml`；未声称远端 CI 通过 |
| 本地一键门禁 | 已实现并真实通过（P1 修复后重跑） | `scripts/ci_gate.sh` -> `CI_GATE_OK`；最终日志 `var/evidence/frontend/ci-gate-final.log` |
| 安全/稳定性审计（认证/CSRF/限速/密钥/SSRF/审批/预算/清理/并发/4h模拟） | 已实现 | `docs/SECURITY_AUDIT_PHASE5.md`；修复 active-run 终态竞态/幂等安全头/HTTPS 测试时序；4h 由模拟阈值测试覆盖（不真等） |
| 发布/迁移（版本/build_id/发布说明/源码/AGPL/迁移/回滚/备份/旧库 v17–v21/legacy 迁移/auth 初始化） | 已实现（Docker 镜像构建未验证） | `deploy/README.md`、`docs/PHASE5_TIER1_RELEASE_NOTES.md`、`scripts/package_release.sh`；全量工作台包由最终提交构建，sha 在 `dist/*.sha256`；Docker 未构建（记录） |
| 发布包/Docker/systemd 验证 | 部分 | **全量工作台包**（含 control-plane/frontend/预构建 dist）解包后实际启动 workbench 通过（health/页面 200/未认证 401/auth status/stop）；Docker 未构建；systemd 文件保留未新跑 |
| 合规（AGPL/provenance/第三方/条款/品牌/许可/i18n/check_licenses bash+zsh） | 已实现，法务 pending | 阶段 5 provenance 表；license/i18n gate OK；`TERMS_OF_USE.md` 仍 **PENDING**，未宣称批准；无第三方素材/品牌 |
| 最终报告/交接 | 已实现 | 本文件 + benchmark + security + release notes + ADR-0038 + 索引更新 |

---

## 3. 本轮关键实现摘要（代码/接口）

### 3.1 Schema v21（core，增量）

- `internal/blackboard/agent_v21.go`：`agent_model_profiles` 新列（context_window/max_tokens/reasoning_effort/
  thinking_type/request_timeout_ms/max_retries/retry_interval_ms/proxy/priority/pool_enabled/enabled/
  rate_limit_per_sec/rate_limit_per_min/session_header_key/cache_enabled）；`agent_sessions.pinned_at`；
  `agent_model_health`、`agent_model_usage`、`agent_model_effort_probes`、`agent_model_records`、
  `agent_side_questions`、`agent_archives`、`agent_traffic_fts`（外部内容表+INSERT/DELETE/UPDATE 触发器+旧行回填）。
  `currentSchemaVersion=21`；旧 v17–v20 自动升级；重复迁移幂等。
- 回滚：升级前备份 `var/data/cobble.db` 并回退旧二进制（旧版本忽略新增表/列）；v17–v20 兼容读取。

### 3.2 Core API（新增/扩展；BFF 同源代理）

- 模型：`GET/POST /api/v1/agent/model-profiles`、`GET/PATCH/DELETE /model-profiles/{id}`、
  `POST /{id}/default|test|discover|effort/probe|health/reset`、`GET /{id}/effort-probes`、`GET /model-health`、
  `GET /model-usage`、`GET /model-records`、`GET /models/effective`。
- 对话：`POST /sessions/{id}/pin`；`GET/POST/DELETE /sessions/{id}/side-questions`、`GET /side-questions/{id}`、
  `POST /side-questions/{id}/cancel`；`POST /sessions/{id}/archive`、`GET /archives`、
  `GET /archives/{id}/download`、`DELETE /archives/{id}`、`POST /archives/cleanup`。
- 题库：`POST /api/v1/agent/library/import/ctfd`、`GET /api/v1/agent/library/{id}/export`（保留旧导入/列表/删除/文件/attach）。
- 事件增量：`model.attempt_failed`、`model.fallback`、`model.health`、`prompt.template_error`、`archive.created`、
  `side_question.*`（审计）、session.updated(pin)。用量/健康/审计均脱敏。
- BFF 旧接口：`/api/v1/workbench/{mcp-servers,agent-profiles,mcp-tools,mcp-tool-call}` 非 GET 410；
  ModelProfile 旧写保留并加 Deprecation/Sunset/Warning；旧 MCP/ModelProfile 迁移命令。

### 3.3 前端

- 新 `CoreModelsView`（core 模型 CRUD/测试/发现/思考探测/健康/默认/池字段/用量/角色绑定/legacy 区）。
- `AgentChatView`：会话置顶/删除、归档创建/文件弹窗归档列表、`/btw` 右侧可拖拽面板/移动底部抽屉/2s 轮询/
  清空/取消/错误/超时状态、审批卡旁路提问入口。
- `RolesView`：变量说明/一键插入/预览示例值；`RolesView`/API 类型 `sample_values`。
- `ContestImportView`：CTFd 拉取表单（URL/题目 ID/token/cookie 只写）与 JSON 导出链接。
- `SettingsView`：撤销其他会话/全部登出；`LegacyAgentsView` 只读；`ToolsHubView` 移除旧 BFF 工具分区。
- `agent-api.ts`/`agent-admin-api.ts` 扩展 core models/sessions pin/side-question/archive/library 类型与方法。

### 3.4 阶段 3/4 遗留/发布修复

- `phase3_mcp_manager.go` 池化连接（session+配置哈希、TTL、重连、清理）；`phase3_traffic.go` 流式转发与 HTTPS 流式 writer；
  `phase3_policy.go` 裁判走 ProviderPoolFor；`run_control.go`/`runtime.go` active-run 终态一致性。
- `control-plane/src/cobble/legacy_model_migrate.py`；`tests/legacy_seed.py` 兼容测试种子；
  删除旧 BFF MCP 写/评审测试文件并改为 410 清理断言；auth tests 新增 revoke/size。
- `scripts/package_release.sh` 纳入 `profiles/`；`tools/cobble-toolcheck` 修正脚本根解析（兼容 tools/ 与 tools/bin）；
  `scripts/ghidra-headless-capped` 使用临时 XDG 配置/缓存适配只读 HOME；`deploy/Dockerfile` Go 1.26 + vendor。
- 新 `.github/workflows/ci.yml`、`scripts/ci_gate.sh`、`benchmarks/agent/*`、`deploy/{Caddyfile,nginx.conf}.example`。

---

## 4. 测试与真实结果（2026-12-20）

环境：`/home/kali/Desktop/Cobble`，`feat/prtseek-phase5`；离线工具链；Chromium `/usr/bin/chromium`。
日志位于 `var/evidence/frontend/`（忽略）。

| 命令 | 结果 |
|---|---|
| `tools/bin/go vet ./...` | exit 0 |
| `tools/bin/go test -count=1 ./...` | 全部包 ok（`internal/agent` ~26.9s；含 phase1–5/Flash/Provider/Compaction/MCP/Proxy 测试） |
| `tools/bin/python -m compileall -q worker` | exit 0 |
| `python3 -m pytest -q worker/tests` | 8 passed |
| `cd control-plane && .venv/bin/python -m pytest -q` | 381 collected，全部通过 |
| `cd control-plane && .venv/bin/python -m mypy` | `Success: no issues found in 175 source files` |
| `cd frontend && node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | exit 0 |
| `cd frontend && node node_modules/vitest/vitest.mjs run` | 14 files / 70 tests passed |
| `cd frontend && node node_modules/vite/bin/vite.js build` | exit 0（chunk >500kB 警告，既有） |
| `bash scripts/check_i18n.sh` | `i18n gate: OK` |
| `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（两者） |
| `bash ./start.sh build` / `zsh ./start.sh build` | exit 0 |
| `bash ./start.sh status` / `zsh ./start.sh status` | exit 0；两者内容一致（心跳秒数差异属运行间隔） |
| `tools/cobble-toolcheck`（Ghidra XDG 修复后） | `toolcheck: OK`（20 项） |
| `bash scripts/m0_test.sh` | `M0_OK`（阶段 4 已通过；本轮 CI 可选 Playwright 路径包含） |
| `bash scripts/ci_gate.sh` | 最终输出 `CI_GATE_OK`（Go vet/test、worker、control-plane、frontend、i18n、licenses、build/status） |
| `COBBLE_RELEASE_CHECK_PORT=18085 bash scripts/package_release.sh`（P1 修复后） | exit 0；tar 构建/解包/工具链/平台连接/worker/`start.sh check`/**解包后全量工作台启动（health、页面 200、未认证 401、auth status、stop）** 通过；全量工作台包由最终提交构建，sha256 写同目录 `.sha256`（`dist/` 忽略，不入库；不内嵌固定 hash，避免 docs-only 提交失配） |
| `python3 benchmarks/agent/run_bench.py --mode fake --out var/evidence/agent-benchmark/bench-fake.json` | 6 cases；正向 5/5 solved，负对照正确识别 false completion；详见 benchmark 文档 |
| `set -a; . ./cobble.env; set +a; python3 benchmarks/agent/run_bench.py --mode real --timeout 300 ...`（P1 后） | exit 0；真实模型 6 题：正向 5/5、负对照不伪造、0 false completion、98 工具调用/16 失败、1.07M tokens/cache_read 400k、198.3s；详见 benchmark 文档 |
| 无凭据 real 模式（干净环境/无 `COBBLE_MODEL_API_KEY` 且无 `cobble.env`） | exit 2，明确要求真实配置，不伪造结果 |
| `W_API=http://127.0.0.1:18769 ... node frontend/playwright-agent-phase4.mjs` | `ok: true`；23 项检查全绿；26 张截图；`pageErrors=[]`、`failingResponses=[]` |
| 同启动 `COBBLE_AUTH_DISABLED=1` + `playwright-agent-phase{1,2,3}.mjs` | 三者 `ok: true`，`pageErrors=[]`、`failingResponses=[]`（阶段 1–3 回归） |
| `W_API=http://127.0.0.1:18771 ... node frontend/playwright-agent-phase5.mjs` | `ok: true`；login/coreModels/promptVariables/sessionPin/btwPanel/sessionDelete/toolsAndLegacyCleanup 全绿；2 张截图；`pageErrors=[]`、`failingResponses=[]` |
| `docker build`（未运行） | 环境有 Docker 29.5.2，但本轮未执行镜像构建/smoke；`deploy/Dockerfile` 已更新 Go 1.26/vendor 构建，记录为未验证 |

### 4.1 关键新增/更新测试覆盖

- Go `phase5_provider_test.go`：池/401 硬熔断/转移与 usage transferred_from/冷却跳过与 30min 后恢复；软熔断 3 次/
  quota 429→quota/冷却错误/健康复位/无模型；重试 3 次/流前重试/流后不重放+缺 finish_reason；共享限速/未验证 effort/
  verified high/低支持拒绝/上下文窗口过滤；模型发现/原始记录脱敏。
- Go `phase5_core_test.go`：模型 profile CRUD/key 只写/测试/发现/探测/用量/默认/引用删除保护/审计脱敏/effective；
  会话置顶/运行拒绝/子树级联/隔离；提示词变量稳定前缀/校验/preview/真实 runtime 渲染；side-question 无工具/
  独立 usage/不写主会话/审批快照/历史≤20/并发 3→busy/取消/清空；归档安全排除/阈值/下载/删除/timeout；CTFd 导入
  凭据/附件/导出/再导入/审计无凭据/网络策略阻断；Frida 不可用契约。
- Go `phase5_compaction_test.go`：真实 compaction + 研究记忆/run 状态注入/稳定前缀/证据/条目/完成。
- Go `phase5_flash_test.go`：Flash Chat 交错并行工具/推理回放/错误流不执行；历史修复/会话隔离/结构错误；
  Responses 推理 item 持久化回放/并行工具/usage/流式+非流式/畸形流不执行。
- Go `phase5_mcp_pool_test.go`：MCP 连接复用/discover 复用/会话清理/engine 重启/idle TTL。
- Go `phase5_proxy_test.go`：SSE 流式首块提前到达+有界记录完整。
- Go `blackboard/agent_v21_test.go`：v21 表/列/重复迁移；FTS5 插入/更新/删除/purge/回退/隔离/分页/标点安全；模型扩展字段/default 唯一。
- Python `test_legacy_model_migrate.py`：dry-run/密钥引用映射/幂等 skip/缺 secret/非法格式/回滚；`test_auth.py` 新增
  revoke-others/revoke-all/CSRF/大请求体 413；`test_configuration_api.py` 等验证 410 清理/旧 ModelProfile deprecated
  仍兼容与读面；`test_configuration_secrets.py` 读面不泄密。
- 前端 Playwright phase5 新增 7 项检查覆盖 core Models 页/变量插入与预览/session pin-delete//btw/工具与旧页清理。

---

## 5. 未完成/条件/明确不做（如实）

1. **真实模型**：已用本机配置的真实模型（`deepseek-v4.1-flash`）完成 6 题单次基准（5/5 正向、负对照不伪造、0 false completion）；
   **真实 4h/真实比赛/多 Agent/取消恢复/真实成本仍 pending**；fake 结果不冒充真实；无凭据时 `run_bench.py --mode real` 仍明确 exit 2。
2. **法务/负责人条款签核**：`TERMS_OF_USE.md` 仍为工程定稿、**PENDING**；未宣称批准；签核后需更新版本/日期并重跑 licenses。
3. **prtseek 实机参考截图/逐像素 diff**：无参考构建产物/C 环境，未下载/分发第三方素材；保留 `var/evidence/prtseek-reference/NOTE.md`
   （忽略）与 03a/计算样式断言/Cobble 实机截图；不阻塞。
4. **Frida 会话统一**：legacy 会话动作（start/spawn/spawn_template/attach/stop/session/java_smoke）未接入 core 受治理工具面，
   明确不可用（契约测试）；core 子集 frida_preflight/frida_ps 保留。属环境/迁移条件项。
5. **LLM 裁判真实模型评估 / `accepted` 平台回执关联**：无真实模型/平台回执条件，保留既有边界；不伪造。
6. **旧 BFF 兼容面（P5 后已按用户要求清理）**：ModelProfile 写 API 已改 410 `legacy.api_removed`；旧 `sessions`/`turns`/`harness`/`harness_diagnostics`/`agent_turns`/`model_aliases` HTTP 已移除；旧任务/报告/证据/Contest Auto 所需内部读/runner 与旧 ModelProfile/AgentProfile/MCP GET 只读保留。旧 BFF Frida 控制台/旧 ToolBroker 旧任务工具仅 legacy；新 Agent 一律走 core。
7. **完整归档恢复/跨端恢复**：未实现（Tier 2 后续）；归档只提供安全导出/证据和保留。
8. **题库批量整库导出/跨端同步、浏览器书签/CTFd 页面脚本**：只实现 CTFd API + 单题 JSON 导出/导入；无整库批处理/书签。
9. **浏览器流量 CDP 拦截/宿主 Chromium 管理策略**：未统一，沿用阶段 3 环境限制。
10. **Docker 镜像构建/容器 smoke、systemd 实机启动**：Docker 未构建验证（仍只构建 Contest Auto core）；systemd 文件保留未新跑；
    **全量工作台 native 发布包**已构建/解包/实际启动验证（core + control-plane + frontend）。
11. **03a 全部像素/动效/键盘/A11y 细节**：关键主题/布局/响应式/触控/焦点/reduced-motion 已有断言与回归；未逐条全部完成。
12. **模型超时 header/idle/总时长三段细分**、**provider 级 cache_control**（仅支持通用 usage/缓存与配置 header）：
    等价边界已实现并文档化；不是完整复制 prtseek 的三段/缓存控制字段。

## 6. 明确不做（Non-Goals，Tier 1 边界）

- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、Repeater/ScopeSentry；定时/日历/触发器/
  任务调度、个人后台、可编辑收尾/任务超时收尾提示词（需 runtime 新语义，不做假 UI）；多用户/RBAC/SSO；自动更新/自更新；
  DSH 作为对话/执行内核；fork prtseek 或复制品牌/PRTS/须知/第三方截图；完整归档恢复（Tier 2 后续）。

---

## 7. 发布/升级/迁移/回滚摘要

- **升级**：备份 `var/data/cobble.db`、`control-plane/data/cobble.sqlite3`、sessions/workspace/library/archives、master key、
  `cobble.env`；构建/门禁；首次启动自动 v17–v20 → v21；验证 Agent 对话/工具/审批/模型/旧任务报告/Contest Auto。
- **回滚**：恢复升级前备份并回退旧二进制；旧版本忽略新增表/列；不要用新库回退后继续写旧版。
- **旧配置迁移**：`python -m cobble.legacy_mcp_migrate` / `python -m cobble.legacy_model_migrate`（dry-run/apply/report/
  rollback-report，均不迁明文）；旧 BFF MCP/AgentProfile 写 API 410，读面保留；ModelProfile 旧写 deprecated。
- **部署**：BFF 仅在 TLS 反代后暴露；core 只绑本机/受信网络；认证默认启用，首次 setup 需接受条款；Basic Auth 与
  会话叠加且写仍需 CSRF；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发。详见 `deploy/README.md`。
- **发布包**：`scripts/package_release.sh` 通过，修复 profiles/toolcheck/Ghidra/README；**P1 后改为全量工作台包**
  （含 `control-plane/`、`frontend/` 源码与预构建 `frontend/dist`；排除 `.venv`/`data`/`node_modules`/`var`/凭据），
  解包后实际启动 workbench 验证；由最终提交构建，sha256 在同目录 `.sha256`（不写入 Git、不内嵌 docs）。

## 8. 遗留与 Tier 2 CTF-only 建议（不启动）

Tier 1 **功能/代码收口（条件 RC）**；正式公开发布仍需法务/负责人签核或明确接受条件项、负责人接受 §5 已登记条件；Tier 2 需 Gate G6（真实比赛/训练≥2 次或≥10 题基准、无 P0 数据/安全问题、用户确认）后另立 ADR/提示词：
- **P6a CTF 运维/可观测**：通知（Webhook/IM/邮件）、outbox/digest/重试/限流；完整审计/日志/用量页+导出；备份/保留/GC；
  会话/任务归档恢复。
- **P6b CTF 知识与交付**：Writeup/EXP/脚本库、复盘/回放、基准对比、报告/证据导出（md/zip/csv/json）、技能/知识包。
- **P6c CTF 自动化与规模**：多平台/CTFd 适配器、赛事题库、调度/触发器、比分/进度、多用户/战队/RBAC、Windows/macOS。
- **P6d CTF 工具深度**：pwn/web/crypto/mobile/forensics 工具包、浏览器集群、Agent/角色模板、自定义工具/技能生态。
- 明确不做：findings/cases/retests、资产/公司/情报、Repeater、ScopeSentry、ARTEX 旧任务；如未来要做另立产品线/ADR。

## 9. 本轮主要变更文件

**Core/schema**：`internal/blackboard/agent_v21.go`、`agent_v21_test.go`、`agent.go`、`agent_v18.go`、`agent_v19_traffic.go`、`blackboard.go`、`secrets.go`、`agent_v19_test.go`、`agent_v20_test.go`；
`internal/agent/phase5_models.go`、`phase5_provider.go`、`phase5_flash.go`、`phase5_prompts.go`、`phase5_btw.go`、`phase5_btw_llm.go`、`phase5_archive.go`、`phase5_library.go`、`phase5_server.go`、`phase5_*_test.go`、`provider.go`、`prompts.go`、`runtime.go`、`run_control.go`、`config.go`、`server.go`、`phase3_mcp_manager.go`、`phase3_mcp_test.go`、`phase3_policy.go`、`phase3_traffic.go`、`phase3_settings.go`、`phase4_roles.go`、`phase4_core_test.go`；
**Control-plane**：`src/cobble/legacy_model_migrate.py`、`api/routers/configuration.py`、`api/routers/mcp_tools.py`、`api/routers/auth.py`、`auth/middleware.py`、`auth/service.py`、`storage/auth.py`、`api/errors.py`、`tests/legacy_seed.py`、`tests/test_legacy_model_migrate.py`、`test_auth.py`、`test_configuration_api.py`、`test_configuration_secrets.py`、`test_tool_definitions_api.py`、`test_phase5_model_resolution*.py`、`test_reports_api.py`、`test_report_leases.py`；删除 `test_mcp_tools.py`、`test_mcp_transports.py`（改为 410 清理测试）；
**Frontend**：`src/views/workbench/CoreModelsView.tsx`、`AgentChatView.tsx`、`RolesView.tsx`、`ContestImportView.tsx`、`LegacyAgentsView.tsx`、`ToolsHubView.tsx`、`SettingsView.tsx`、`src/lib/agent-api.ts`、`agent-admin-api.ts`、`auth.ts`、`styles/agent-chat.css`、`i18n/zh.ts`、`playwright-agent-phase5.mjs` 等；
**脚本/部署/CI**：`benchmarks/agent/{cases.json,run_bench.py,fixtures/**}`、`.github/workflows/ci.yml`、`scripts/ci_gate.sh`、`scripts/package_release.sh`、`tools/cobble-toolcheck`、`scripts/ghidra-headless-capped`、`deploy/{README.md,Caddyfile.example,nginx.conf.example,cobble.env.example,Dockerfile}`；
**文档**：`docs/decisions/0038-*.md`、`docs/prtseek-replication/status/phase-5.md`、`phase-5-benchmark.md`、`docs/SECURITY_AUDIT_PHASE5.md`、`docs/PHASE5_TIER1_RELEASE_NOTES.md`、`docs/licensing/provenance.md`、`docs/legal/BRAND_AND_ASSETS.md`（如有更新）、`docs/README.md`、`docs/decisions/README.md`、`README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`AGENTS.md`。

## 10. Git/运行期

- 分支 `feat/prtseek-phase5`；按层小步提交；阶段 5 当时不 push/不改远端（P5 后收口补强已推送 GitHub `vu1Art1st/Cobble`，见 §12）；阶段提示词已纳入版本控制；`route-audit.md` 已清理/归档（var）。
- 不提交 `var/`、`bin/`、`frontend/dist/`、`control-plane/data/`、`*.db`、`cobble.env`、cookies、凭据、第三方素材；发布包产物在 `dist/`（忽略/运行期，不提交）。
- 运行期证据：`var/evidence/frontend/gate5-*.log`、`pw5*` 日志/截图、`var/evidence/agent-benchmark/bench-fake.json`、`var/evidence/frontend/package-release.log`（均忽略）。

---

## 11. P5 后最终复核与 P1 修复补记（2026-12-20）

> 独立复核报告（内部、忽略）：`var/analysis/final-tier1-audit.md`；正式补记：[`phase-5-final-review.md`](phase-5-final-review.md)。

- **独立复核结论**：未发现 P0；3 个 P1 已全部修复并重新验证（发布包范围/工作台检查/hash；Models 页 `env:` 引用/`max_retries=0`/只读行；`run.finished` 终态事件顺序与持久门禁证据）。P2 未全部修复项已在 `phase-5-final-review.md` §4 登记为后续/Tier 2。
- **P1-1**：`scripts/package_release.sh` 改为全量工作台包（`control-plane/` + `frontend/` 源码/预构建 dist；排除 `.venv`/`data`/`node_modules`/`var`/凭据），解包后实际启动 workbench 验证（health、页面 200、未认证 401、auth status、stop）；`workbench_check` 缺前置返回非 0；由最终提交构建、sha 在 `dist/*.sha256`；`deploy/README.md`/README/发布说明同步。
- **P1-2**：`CoreModelsView` 保留完整 `credential_ref`（`env:`/`secret:`），`default`/`fake` 只读，`buildModelProfilePayload` 保留引用/密钥优先级；`UpsertAgentModelProfile` 不再把 `MaxRetries=0` 改成 3；新增 `TestPhase5ModelProfileCredentialRefsAndMaxRetries` + `CoreModelsView.test.tsx`（4 tests）；Go/tsc/vitest/i18n 通过。
- **P1-3**：`runtime.go` 终态顺序改为 `detachActive → 持久化 run.finished 审计+事件（不唤醒）→ turn/session 终态 → run 终态 → wakeSession → 自动归档`；`failRun`/`recoverStale` 同方向；有界重试 + 失败仍终态化；`requireRunFinishedPersisted` 在首次观察到 `EndedAt>0` 时验证事件已存在且恰好 1 条；目标测试 `-count=20`、`internal/agent` 多次全量通过。
- **真实模型**：无凭据时真实模式 exit 2；配置真实模型（`deepseek-v4.1-flash`，OpenAI-compatible）后完成 6 题：正向 5/5、负对照不伪造、0 false completion、98 工具调用/16 探索性失败、1.07M tokens/cache_read 400k、198.3s；修复基准的隔离 fixture 自动放行审批、事件增量分页、结构性 `evidence_ok`（不要求 0 失败、不宣称语义 flag 关联）；4h/真实比赛/多 Agent/取消/成本仍 pending。
- **最终门禁/包**：`scripts/ci_gate.sh` 在最终提交上重跑并记录 `CI_GATE_OK`（`var/evidence/frontend/ci-gate-final.log`）；`scripts/package_release.sh` 全量工作台包实际构建/解包/工作台验证通过；构建提交/hash 以最终答复与 `dist/*.sha256` 为准；Docker/systemd/远端 CI 未验证项如实保留。
- **收口口径**：Tier 1 功能/代码收口 + 条件 RC；正式公开发布仍需法务/负责人签核或明确接受条件项，以及负责人接受 §5/`phase-5-final-review.md` 的已登记条件。

---

## 12. P5 后 Tier 1 收口补强（2026-12-20 后续；ADR-0039）

> 完整验收与 Tier 2 建议见 [`phase-5-final-review.md`](phase-5-final-review.md) §8；决策见 [`ADR-0039`](../../decisions/0039-tier1-closeout-addendum.md)；发布说明见 [`PHASE5_TIER1_RELEASE_NOTES.md`](../../PHASE5_TIER1_RELEASE_NOTES.md)。

- **所有者接受 conditional release**：Tier 1 条件收口（Conditional Release RC2）；2026-12-21 所有者决定本轮 RC2 不要求法务签核（见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；不宣称法务批准/不构成法律意见）；Docker/systemd 不验证、真实 4h/真实比赛/多 Agent/取消/成本登记后续；拟以 50 题模拟作为 Tier 2 Gate 替代基准（待执行；见 `phase-5-final-review.md` §8.5）。
- **补强完成**：Frida 会话统一到 core（真实设备 pending）；LLM 裁判真实评估（11/14 → 14/14）；`accepted` 宿主平台回执（fake/台账测试；真实在线平台 pending）；浏览器 CDP 拦截/录制（真实 Chromium 本地通过；WS/worker/大 body 受限）；v2 归档恢复（新会话 + 安全解包 + UI 恢复按钮）；03a 像素/动效/A11y 收尾（UI parity 20 项 + 29 截图，非目标/仍缺项见矩阵）；旧 BFF ModelProfile 写/旧 sessions/turns/DSH 诊断/agent_turns HTTP 移除（旧任务读/内部 runner/只读兼容保留）；docs/var 规范与旧文档清理；阶段提示词入库。
- **GitHub/CI**：仓库 [`vu1Art1st/Cobble`](https://github.com/vu1Art1st/Cobble)（`main`）；完整 vendor 跟踪；Go/worker/control-plane/frontend/compliance jobs 全绿；Playwright self-hosted 可选（远端 skipped，本地 phase1–5 + UI parity 全通过）。
- **最终验证**：远端 Actions 全绿；本地 `ci_gate.sh` `CI_GATE_OK`；真实模型 6 题复跑 5/5 正向、负对照不伪造、0 false completion、98 工具调用/16 失败、1.07M tokens、198.3s；全量工作台包由最终提交构建并解包验证；Playwright phase2/phase4 本轮全新 workbench 实跑通过；旧核心-only 包清理。
- **Tier 2 建议**：可启动 P6a–P6d 规划/低风险基础工作；先做 1–2 周 Gate 补强（真实 4h/多 Agent/取消/成本、50 题模拟基准/真实比赛、真实 Frida（Windows 模拟器见 `docs/FRIDA_WINDOWS_EMULATOR.md`）/平台闭环、Docker/systemd（如需）、目标环境 Playwright/视觉），再规模化 P6c 自动化/多用户。历史段落中“法务 pending/真实比赛”以 §12 与 acceptance record 为准。
