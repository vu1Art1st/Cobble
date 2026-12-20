# ADR-0036 — CTF 工具平台与安全治理（阶段 3）

- 状态：Accepted（2026-12-20，阶段 3 / P3 / M3）
- 扩展：ADR-0034（原生 Agent Runtime + ToolBroker + core 单写者）、ADR-0035（CTF 研究协议/角色/派发/outcome）
- 相关：ADR-0029（BFF 不持有事实权威）、ADR-0031（单写者/双图）、ADR-0033（DSH 仅诊断）
- 实现状态：`docs/prtseek-replication/status/phase-3.md`

## 1. 背景

阶段 1–2 已把原生 norma Agent Runtime、ToolBroker、研究协议、四角色、多 Agent 派发/共享预算、
outcome/WriteUP 与对话工作台接入 core（schema v17/v18）。阶段 3 需要把**全题型 CTF 工具面**
（22 个 worker 工具、流量录制与 `traffic_*`、自定义工具、技能库、MCP stdio/http/sse、WebSearch、
受治理浏览器、交互式 PTY、device/frida/jadx）以及**可配置安全治理**（风险分级/策略规则/审批详情/
静态脚本快照/可选 LLM 裁判/统一网络与 SSRF 策略/网络密钥）以 core 为唯一权威接入同一 ToolBroker，
并提供 Tier 1.5 最小管理面。

关键约束：

1. core 是唯一写入者；所有模型可调用工具（含 worker/流量/自定义/技能/MCP/浏览器/PTY/设备类）
   必须经 `BuildTools` → `ToolBroker.Execute`，禁止 handler 内层再起 Shell/HTTP/MCP/脚本绕过审批。
2. 新配置（自定义工具/MCP/技能可见性/流量/网络/策略/系统设置）只存 core（schema v19），BFF 只做同源代理；
   旧 BFF MCP/工具配置不再是 Agent 工具权威。
3. 不引入 prtseek 的 ARTEX/渗透测试域、品牌/PRTS 资产、登录须知或第三方截图；移植/改写的文件逐文件登记
   `docs/licensing/provenance.md` 并保留 AGPL/修改声明。
4. 阶段 1–2 的研究协议、四角色、派发/共享预算、outcome、审批/审计/证据语义不得回归。

## 2. 决策

### 2.1 Schema v19（增量，core 单写者）

在 `internal/blackboard/agent_v19.go` / `agent_v19_traffic.go` 追加：

- `agent_settings`（系统设置 JSON：network/traffic/web_search/browser/judge/pty/approval）
- `agent_policy_rules`（工具模式/输入正则/优先级/动作/超时）
- `agent_custom_tools`（key/kind/template/schema/HTTP 字段/roles/deferred/enabled/default_args）
- `agent_mcp_servers` 与 `agent_mcp_tools`（stdio/http/sse 配置、角色绑定、健康、工具缓存/annotations）
- `agent_skill_meta`、`agent_skill_usage`（可见性/隐藏/调用与 miss 统计）
- `agent_traffic_entries`、`agent_traffic_blobs`（索引/预览/可检索文本/内容寻址 blob）
- `agent_approvals` 增列 `risk`/`rule`/`detail_json`

`currentSchemaVersion="19"`；迁移只做 `CREATE TABLE IF NOT EXISTS` 与守护式 `ADD COLUMN`，v17/v18 旧数据
不变；升级前备份 `var/data/cobble.db`。

### 2.2 统一策略、审批与网络

- `ToolBroker.policy()` 扩展为决策结构：内置风险分类（工具/动作/输入相关）、**安全底线**（不可逆破坏
  命令/模板直接 deny，规则不可覆盖）、**角色二次校验**（执行时再次验证角色绑定，UI 可见性不替代授权）、
  DB 规则（优先级降序、工具名 glob、输入/命令/URL 等字段正则、allow/ask/deny、超时、审计）、可选 LLM 裁判
  （默认关闭，规则未命中时才调用独立 profile，严格 JSON、超时失败按 `fail_action`，不占共享调用预算）、
  审批超时。
- 审批绑定输入 SHA256、原子决策、过期拒绝/取消不产生 t 证据；审批记录与事件包含风险、规则、来源、
  静态脚本快照（命令/模板、heredoc、引用文件内容、参数摘要，带上限与脱敏，不执行，截断/缺失标记
  `incomplete`）。
- 统一网络策略 `EgressPolicy`：默认阻断 loopback/私网/链路本地/元数据/共享地址空间（DNS 解析后逐个 IP
  校验，防 DNS rebinding）；`network.allow_private` 或 `network.allowed_hosts` 显式放行 CTF 本地/内网目标；
  metadata 端点始终阻断；重定向逐跳校验。
- 核心出口代理（`trafficProxy`）常驻（按需启动）作为 Shell/PTY/worker/custom HTTP/WebFetch/browser 的统一
  网络闸门与录制点：`traffic.enabled=false` 时不落库，开启时记录到 core 流量库；生成 CA 并注入环境变量
  （Shell/PTY/worker/custom/browser）；凭据仅以 `secret:`/`env:` 引用存储，密钥 API 只写。
- MCP HTTP/SSE 使用 `governedDirectHTTPClient`（同一 SSRF/重定向/CA 策略，但不经录制代理）以支持
  SSE 长连接流式响应；MCP HTTP 流量不被录制（见 §3 后果）。

### 2.3 工具平台

- **Worker 22 工具**：`BuildTools` 从 `tools/manifest.json` 注册；执行复用 `internal/worker` 的 one-shot
  worker + `__shim` RLIMIT + 进程组 + 超时/输出上限；不接入旧 intent 状态机。工作目录=会话目录（可读 workspace/
  uploads），写根=workspace（`COBBLE_WRITE_ROOT`，压缩解压/unpack/对象导出默认落 workspace）。修复
  `python_script` 20s 硬编码（遵循 manifest/参数上限 300s）、`curl` 丢弃 body（改为 `-i` 返回 headers/body，
  `--max-redirs 0` 逐跳重新校验）。
- **流量**：`traffic_search`（轻量索引/分页、host/URL/正文关键词）、`traffic_get`（headers/body、`@blob sha256`
  提示）、`traffic_blob`（分段，UTF-8/base64）。默认按会话 scope 隔离，`root`/`global` 需显式；配额/保留清理；
  头/查询/正文脱敏；大 body 内容寻址 blob（SQLite 表，受配额约束）。搜索为 LIKE 子串（FTS5 留后续）。
- **自定义工具**：`custom__<key>`，kind=command/script/http/shell；JSON Schema 参数校验/默认参数；
  command `{param}` shell 转义；script 以 stdin JSON + `COBBLE_PARAM_*` 传给 Python；http 走统一受治理
  HTTP 客户端并支持 secret/env 引用；shell 仅把声明追加到 Shell 描述，不单独执行。测试运行经同一
  ToolBroker（OperatorApproved，仍过安全底线/角色/审计/证据），标记 `TestRun` 不写 t 观察。
- **技能**：`skills/<name>/SKILL.md`（YAML frontmatter：name/description/allowed-tools/mcps）+
  scripts/references/assets；`Skill` 元工具按需列出/加载/读取资源，加载后把文件物化到会话 `skills/<name>/`
  并把 `mcps:` 列出的服务器对本会话解锁；使用/miss 统计；角色可见性/隐藏；core API 文件 CRUD、重命名、
  zip 上传（zip-slip/符号链接/大小/隐藏文件/根 SKILL.md 校验）。保留并兼容既有 `skills/manifest.json` 卡片。
- **MCP**：core 配置 CRUD/健康/工具缓存/角色绑定/技能门控/deferred；stdio（净化 env、进程组、超时清理）、
  Streamable HTTP、legacy HTTP+SSE 客户端；`mcp__<server>__<tool>` 经 ToolBroker；annotations
  `readOnlyHint` → allow、`destructiveHint`/未知 → ask；管理/发现不计成功证据。
- **WebSearch/浏览器/PTY/设备**：WebSearch 需 operator 配置 HTTP 后端（未配置明确不可用）；浏览器通过
  `scripts/agent_browser.mjs` + 现有 `frontend/node_modules/playwright-core` 驱动真实 Chromium（缺运行时报明确
  错误，不伪造）；PTY 使用 `creack/pty`，会话级，open/send 审批，read/list 轮询不计新证据，idle/wall 超时，
  close/会话结束/drain 杀进程组；device/frida/jadx 为受治理 CLI 适配器，支持 device_info/device_install/
  frida_preflight/frida_ps/reverse_jadx_class，其余 Frida 会话动作明确报“不可用”（未完成项）。
- **控制/轮询与证据**：`researchOrDelegationTool` 扩展 Skill/tool_search/mcp_discover/shell_read/
  shell_list/shell_close（不生成 t、不计成功证据）；真实环境交互工具继续由 `observeResearch` 生成 t 观察，
  失败记录但不计成功；`ResearchToolEvidence` 增加 `kind`（traffic/browser/mcp/custom/worker/pty/websearch/
  device/file/shell 等）。

### 2.4 管理 API 与 Tier 1.5

core 新增 `/api/v1/agent/{settings,policy/rules,tools/catalog,tools/custom,skills,mcp,secrets,audit,usage,traffic}`
系列路由，全部记录哈希链审计（配置变更、密钥仅元数据）。BFF 的 `/api/v1/agent/**` 同源代理自动覆盖。
前端新增 `agent-tools`、`skills`、`agent-settings`、`audit` 路由；`mcp` 路由改为 core 权威的 Agent MCP
管理页（旧 BFF MCP 页面/配置标记为只读兼容、不再写入，避免双入口）。所有新页面最小可用、真实可写、
带 data-testid 与 i18n。对话转录接入新事件（skill.loaded/browser.action/mcp.discovered/pty.*）与审批
风险/规则/脚本快照展示，工具卡预览覆盖新工具参数。

### 2.5 许可与来源

prtseek v2.1.0（commit `5871f19...`，AGPL-3.0）的 traffic/intercept 脚本快照/customtool/skill/MCP 逻辑作为
**改写参考/适配**引入，全部按 core 单写者/ToolBroker 重构并去品牌/去渗透域；逐文件登记在
`docs/licensing/provenance.md` 的“阶段 3”表。未复制 prtseek 前端、品牌、PRTS、须知、截图或 pentest 域。

## 3. 后果与已知限制

- **浏览器流量捕获受宿主策略影响**：Chromium 的 `--proxy-server` 可能被宿主企业策略
  （如 `/etc/chromium/policies/managed/proxy.json`）覆盖并绕过私网/回环，本机环境即如此；浏览器工具本身
  真实可用（open/snapshot/close 已验证），但浏览器流量经 core 代理录制在该环境无法验证。浏览器 `open`/
  `navigate` 仍经 core 网络策略预检；JS 发起的私网请求依赖 Chromium 代理/策略。阶段 4/后续需在无管理策略的
  环境验证或统一浏览器网络拦截（CDP/上游代理）。
- **流量代理缓冲**：当前录制代理缓冲响应（上限 32MB）再回写，不支持经代理的 SSE/长连接流式；MCP HTTP/SSE
  因此走直连受治理客户端（不录制）。浏览器/页面长连接可能受影响，后续可改为流式 Tee 录制。
- **流量搜索**：使用 SQLite LIKE 子串而非 FTS5；大数据量检索性能留后续。
- **独立 LLM 裁判**：仅在配置独立 profile 且规则未命中时工作；测试只覆盖未配置/规则路径（fake provider 下
  可用但未做真实模型质量评估）。
- **Node/Playwright 浏览器**：依赖 Node、`frontend/node_modules/playwright-core` 与 Chromium；测试环境用
  系统 Chromium 启动成功，缓存版本不匹配时由可执行文件探测回退。
- **device/frida**：仅 5 个动作真实适配；`frida_start/spawn/spawn_template/attach/stop/session/
  java_smoke` 明确返回不可用（不伪造），完整 Frida 会话管理器仍属 legacy control-plane 实现，后续统一。
- **MCP 连接**：按调用一次性连接/关闭（确保无残留进程）；未实现跨调用长驻连接池。
- **策略规则输入正则**同时匹配原始 JSON 与 command/code/url/template 等字段；`deferred` 解锁状态为会话内存态，
  重启后需重新加载技能/搜索。

## 4. 验收与测试

确定性测试见 `internal/agent/phase3_core_test.go`、`phase3_mcp_test.go`、`phase3_worker_test.go`、
`internal/blackboard/agent_v19_test.go`、`worker/tests/test_run_tool.py`；UI E2E 见
`frontend/playwright-agent-phase3.mjs`。真实结果与限制见 `docs/prtseek-replication/status/phase-3.md`。
