# 阶段 3 完成报告（P3 / M3）

> 日期：2026-12-20（Asia/Shanghai）  
> 分支：`feat/prtseek-phase3`（基于 `feat/prtseek-phase2`）  
> 范围：Cobble × prtseek 复刻的**阶段 3**：CTF 工具生态（worker 22、流量、自定义工具、技能、MCP、WebSearch、浏览器、PTY、device/frida/jadx 适配）+ 安全治理 + Tier 1.5 最小管理面。未提前实现阶段 4–5。  
> 相关决策：[ADR-0036](../../decisions/0036-ctf-tool-platform-and-policy.md)（扩展 ADR-0034/0035）；来源记录见 [`docs/licensing/provenance.md`](../../licensing/provenance.md) 阶段 3 表。

---

## 1. 阶段结论（TL;DR）

- **工具平台已接入同一 core/ToolBroker**（schema v19）：22 个 worker 工具经 `BuildTools` 注册并复用 `internal/worker` 的 shim/RLIMIT/进程组/超时/输出上限；core 出口与录制代理 + `traffic_search/get/blob`；自定义 `command/script/http/shell`（经 ToolBroker，无内层 Bash 绕过）；`SKILL.md` 技能库（`Skill` 元工具按需加载、会话物化、MCP 门控、usage/miss、文件 CRUD/重命名/zip 上传）；MCP stdio/Streamable HTTP/legacy SSE（发现/缓存/调用/健康/角色/门控/deferred/secret 引用）；WebSearch（可配置 HTTP 后端，未配置明确不可用）；真实 Chromium 浏览器（Playwright helper）；交互式 PTY；device/frida/jadx 受治理适配子集。
- **安全治理**：统一风险分级（工具与动作/输入相关）+ DB 规则（工具 glob/输入或命令/URL 正则/优先级/allow-ask-deny/超时）+ 不可覆盖安全底线 + 执行时角色二次校验 + 审批绑定输入哈希/过期/原子决策；审批详情包含风险/规则/来源/**最佳努力静态脚本快照**（命令/模板、heredoc、引用文件预览、参数摘要；脱敏/上限/`incomplete`）；可选独立 LLM 裁判（默认关闭）；统一 EgressPolicy/SSRF（loopback/私网/链路本地/元数据/共享地址空间默认阻断，显式白名单/`allow_private` 放行，DNS 解析后校验，重定向逐跳）；密钥只写/`secret:`/`env:` 引用，不落事件/审计/日志。
- **证据/控制分类**：真实环境交互工具继续由宿主生成 `t...` 观察（新增 `kind`：worker/traffic/mcp/custom/browser/pty/websearch/device/file/shell）；`Skill`/`tool_search`/`mcp_discover`/PTY `shell_read`/`shell_list`/`shell_close` 为控制/轮询类，不生成 t、不计成功证据；denied/rejected/expired/cancelled 不生成 t；operator 工具测试走同一 ToolBroker 但标记 `TestRun` 不写 t。阶段 1–2 研究协议/派发/预算/outcome/WriteUP 全部回归通过。
- **Tier 1.5 管理面**：前端新增 `agent-tools`（自定义工具 + 按角色工具目录）、`skills`（技能库 CRUD/编辑/上传/可见性/usage）、`agent-settings`（网络/流量/WebSearch/浏览器/PTY/审批/规则/密钥）、`audit`（只读审计哈希链 verify/用量/流量索引）；`mcp` 路由改为 core 权威的 Agent MCP 管理页（旧 BFF 配置只读兼容、不双写）。对话转录接入 `skill.loaded`/`browser.action`/`mcp.discovered`/`pty.*` 事件，审批卡展示风险/规则/来源/脚本快照，工具卡预览覆盖新工具。全部中文进 `zh.ts`、关键控件有 `data-testid`。
- **测试真实通过**：Go 全量 `go test -count=1 ./...`（agent 18.09s；含阶段 3 新增测试与 v18→v19 迁移）、`go vet ./...`、worker pytest 8 项、控制面 pytest/mypy、前端 tsc/vitest 70/构建、`check_i18n.sh`、`check_licenses.sh`（bash+zsh）、`start.sh build`（bash+zsh）/`status`、`m0_test.sh`；新增 `frontend/playwright-agent-phase3.mjs` 实机 Chromium 全绿，阶段 1/2 Playwright 回归全绿。
- **明确偏差/限制**：浏览器流量经 core 代理录制在本机受宿主 Chromium 管理策略（`/etc/chromium/policies/managed/proxy.json` 强制上游代理并绕过私网/回环）影响，未能在本环境验证（浏览器 open/snapshot/close 本身真实验证）；录制代理整包缓冲、不支持经代理 SSE 流式（MCP HTTP/SSE 改走直连受治理客户端，不录制）；Frida 会话动作子集（start/spawn/attach/stop/session/java_smoke）未接入并明确报不可用；流量检索用 LIKE 非 FTS5；LLM 裁判无真实模型质量验证；MCP 为一次性连接。详见 §7。

---

## 2. 实现清单（已实现 / 部分 / 未实现）

### 2.1 Schema v19（增量，core 单写者）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| `internal/blackboard/agent_v19.go` | 已实现 | 新增表：`agent_settings`、`agent_policy_rules`、`agent_custom_tools`、`agent_mcp_servers`、`agent_mcp_tools`、`agent_skill_meta`、`agent_skill_usage`、`agent_traffic_entries`、`agent_traffic_blobs`；`agent_approvals` 增 `risk`/`rule`/`detail_json`；`currentSchemaVersion="19"`；`migrateV19` 追加在 `migrateV18` 之后（`CREATE TABLE IF NOT EXISTS` + `ensureColumn` 守护） |
| CRUD/查询方法 | 已实现 | settings、policy rules、custom tools、MCP servers/tools/health、skill meta/usage/rename、traffic insert/search/get/blob/scope/cleanup/purge/stats；`agent_v19_test.go` 覆盖 v19 表/审批字段/往返/清理 |
| v17/v18 兼容与回滚 | 已实现 | 旧库/旧数据迁移测试通过（阶段 2 的 `TestMigrateV17ToV18PreservesAgentData` 仍通过并检查最新版本）；回滚：升级前备份 `var/data/cobble.db`，旧版本忽略新表/新列（ADR-0036 §2.1） |

### 2.2 工具注册/角色可见性/控制分类（A）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| `BuildTools` 扩展 | 已实现 | `phase3_tools_catalog.go` 追加 worker 22、traffic_*、自定义、Skill/tool_search/mcp_discover、MCP、web_search、browser、PTY、device/frida/jadx；最后按与执行时相同的 `roleCanUseTool` 统一过滤（UI 可见性不替代后端授权） |
| 角色二次校验 | 已实现 | `policy()` 在执行时再次校验角色/绑定/启用/技能门控；`TestPhase3PolicyRolesRulesSafetyFloorAndApproval` 验证 triage 看不到也调不动 solver 绑定的自定义工具、worker 执行类仅 command/solver、browser/PTY/device 仅 command/solver |
| 默认可见性 | 已实现 | 文件/Shell/WebFetch/研究/派发/outcome 保持四角色；只读 worker 工具（file/strings/xxd/readelf/objdump/rabin2/radare2/tshark/capinfos/scapy/exiftool/zbar/python_crypto/log_analysis）四角色；worker 写/执行类（unzip/tar/seven_zip/binwalk/upx/curl/ghidra/python_script）仅 command/solver；traffic_*/web_search/Skill/tool_search/mcp_discover 四角色；browser/PTY/device/frida 仅 command/solver（device_info/reverse_jadx_class 除外）；自定义工具按 `roles`（默认 `command,solver`）；MCP 按服务器 `roles`（空=全部）与技能门控 |
| 策略/风险分级 | 已实现 | `phase3_policy.go`：内置分类（含动作相关：unzip extract、binwalk extract、upx unpack、tshark objects、custom http 写、MCP 写/破坏性、browser click/type/press/eval、PTY open/send、device/frida 写）；安全底线；规则优先；审批超时；可选 LLM 裁判（默认关闭） |
| 控制/轮询分类与证据 kind | 已实现 | `researchOrDelegationTool` 扩展 `Skill`/`tool_search`/`mcp_discover`/`shell_read`/`shell_list`/`shell_close`；`researchPollingTool` 同步；`ResearchToolEvidence.Kind` 新增；失败记录不计成功；denied/rejected/cancelled 不生成 t；`TestPhase3WorkerToolVisibilityAndPolicy`/Skill/PTY 测试验证 |

### 2.3 Worker 22 工具（B）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 22 工具接入与执行 | 已实现 | `phase3_worker.go` 从 `tools/manifest.json` 注册 schema，`executeWorkerTool` 经 `worker.Run`（`__shim` RLIMIT + 进程组 + 超时 + 输出上限）；内存 seal 与 Contest Auto 一致（工具内存+100MB，Ghidra 4096MB），修正 Python worker 因 50MB RLIMIT 无法起线程的问题；不接旧 intent 状态机 |
| 工作目录/文件范围 | 已实现 | `COBBLE_WORKDIR=会话目录`（workspace 可写、uploads 可读），`COBBLE_WRITE_ROOT=workspace`；Python `_safe_write_path` 强制解压/unpack/tshark 导出等 `dest` 落在 workspace；默认解压目录改到 `workspace/data/extracted/...`；`TestPhase3WorkerToolsViaToolBroker` 验证 `uploads/evil` 被拒、默认落 workspace |
| `python_script` 超时 | 已实现 | 修复 20s 硬编码：参数 `timeout_s` 上限为 manifest 的 300s；worker pytest `test_python_script_timeout_matches_manifest_and_override` 与 Go 集成测试覆盖 |
| `curl` 返回体 | 已实现 | 改为 `-i` 返回 headers/body、不再 `-o /dev/null`；`--max-redirs 0` 禁止 worker 内跟随重定向（每次调用重新过 core 网络策略）；worker pytest + Go 集成测试验证 body 与 200 |
| 设备/Frida/JADX | 部分 | `phase3_device.go` 受治理 CLI 适配器：`device_info`、`device_install`、`frida_preflight`、`frida_ps`、`reverse_jadx_class`（依赖缺失明确报错；jadx 路径/类名校验）；`frida_start/spawn/spawn_template/attach/stop/session/java_smoke` 明确返回“not available in phase-3 core adapter”（不伪造），完整 Frida 会话管理仍为 legacy control-plane 实现；策略层写/设备操作需审批、只读允许；`TestPhase3DeviceAdapterContract` 覆盖契约 |

### 2.4 流量录制与 `traffic_*`（C）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| Core 出口/录制代理 | 已实现 | `phase3_traffic.go`：单例本地代理（默认 `127.0.0.1:8899`，可 `:0`）；CONNECT + TLS MITM（自签 CA 生成/加载，叶子证书按主机缓存，IP SAN）；会话级代理鉴权（`Proxy-Authorization` 用户= session id）用于流量归属；上游可选代理；`traffic.enabled` 默认关闭（仅策略闸门，不落库），开启后落库；停止/重启/关闭清理 |
| 注入 | 已实现 | Shell/PTY/custom command/script/worker/browser/WebFetch/custom HTTP 使用有效代理 URL + CA 环境/配置；网络/流量设置更新会重启代理使新策略生效；`TestPhase3TrafficCapturesWebFetchShellCustomAndBrowser` 验证 WebFetch/Shell/自定义 HTTP 经代理落库；浏览器因宿主策略未验证（见 §7） |
| 流量存储 | 已实现 | core 表 `agent_traffic_entries` + `agent_traffic_blobs`（内容寻址 SHA256）；headers/预览/可检索文本（上限）/大 body blob；配额/最大条目/保留/清理/清空；头、查询、正文脱敏（`traffic.redact`/`redact_headers`）；LIKE 子串检索（FTS5 留后续）；默认按 session 隔离，`root`/`global` 显式 |
| `traffic_search/get/blob` | 已实现 | 注册进 ToolBroker（四角色可见）；search 只返回轻量索引+分页；get 返回原文并以 `@blob sha256` 提示；blob 分段读取并检查 blob 仅在本会话流量中被引用；大输出/截断/错误明确；生成 t 观察（kind=traffic） |
| 测试 | 已实现 | `TestPhase3TrafficProxyCaptureHTTPSIsolationRedactionAndPolicy`：HTTP/HTTPS 经代理捕获、search/get/blob、会话隔离（scope global 显式可读）、授权头/正文脱敏、禁用捕获不落库、网络策略 403、清理/配额（blackboard 测试）；无外部网络 |

### 2.5 自定义工具（D）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| core 管理 | 已实现 | `agent_custom_tools` + API `/tools/custom` CRUD、`/tools/custom/test`、启用/停用、角色、deferred、默认参数；`validateCustomToolSpec` 校验 key/kind/template/schema/http 方法/placeholder/反应式 secret；审计记录 |
| 执行（4 类） | 已实现 | `custom__<key>` 经 ToolBroker；command（bash 模板 + `{param}` shell 转义、RLIMIT/超时/进程组/净化 env）；script（Python、stdin JSON + `COBBLE_PARAM_*`、超时/资源）；http（统一受治理 HTTP 客户端：SSRF/重定向/size/timeout/proxy/CA、headers/body `{param}`、`secret:`/`env:` 引用、响应 artifact）；shell 仅追加到 Shell 描述不单独执行；无 handler 内层 Shell/HTTP 绕过 |
| 测试运行 | 已实现 | 测试与正式执行同路径（ToolBroker），OperatorApproved 仍过安全底线/角色/审计/证据，`TestRun` 不写研究 t 观察；未保存定义可在 `/tools/custom/test` 测试；shell 声明不可测试 |
| UI | 已实现 | Agent 工具页：列表/新建/编辑/测试运行/删除（二次确认）/启停/deferred/角色/种类/HTTP 字段/schema/default args + 按角色工具目录；不放假按钮 |
| 测试 | 已实现 | `TestPhase3CustomToolsAllKindsValidationAndAPI`：4 类、schema 校验/缺失参数、shell 注入被转义、script stdin/env、http 模板/secret/SSRF、空 schema http 拒绝、未声明 placeholder 拒绝、shell 仅声明、CRUD/测试 API、deferred+tool_search 解锁 |

### 2.6 技能库（E）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 格式与加载 | 已实现 | `skills/<name>/SKILL.md`（YAML frontmatter：name/description/allowed-tools/mcps）+ scripts/references/assets；目录名=身份（frontmatter name 不一致则忽略）；兼容既有 `skills/manifest.json`/cards/references；新增 2 个真实技能 `skills/api-recon`、`skills/playwright-cli`（含脚本/参考，CTF-only、无品牌/渗透域） |
| 按需披露 / 门控 | 已实现 | `Skill` 元工具 list/load/resource；加载才把正文带入上下文并把技能文件物化到会话 `skills/<name>/`（只读来源）；`mcps:` 列出的服务器在加载前对模型不可见、不可调用，加载后仅本会话解锁；脚本执行仍需经 Shell/PTY 审批；`Skill` 调用不计成功证据、不生成 t |
| 可见性/usage | 已实现 | `agent_skill_meta`（roles/hidden）、`agent_skill_usage`（calls/misses/最近时间）；API 可查；`Skill` 调用/缺失记录；restrict 后 solver 不可列出/加载 |
| 管理 | 已实现 | core 文件 CRUD：列表/详情/读取/写入（1MiB）/新建/重命名（同步 frontmatter+DB）/删除/角色/隐藏；zip 上传（8MiB、≤200 文件、单文件 1MiB、zip-slip/绝对路径/符号链接/隐藏文件/根 SKILL.md/frontmatter 校验、覆盖需显式）；技能页面（列表/编辑 SKILL.md 与文件/角色/隐藏/重命名/删除/zip 上传/usage/mcps） |
| 测试 | 已实现 | `TestPhase3SkillsLibraryVisibilityZipUploadAndMCPGating`：加载/资源/物化/MCP 门控/usage/miss/可见性/路径穿越/zip 正反例/重命名/非法名；前端 Playwright 技能创建/编辑 |

### 2.7 MCP（F）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| core 配置/API/页面 | 已实现 | `agent_mcp_servers`/`agent_mcp_tools`；API list/create/update/delete/test/discover/enabled/tools；字段 transport(stdin/http/sse)/command/args/env 或 url/headers/enabled/roles/timeout/deferred/健康/last_error/发现时间；敏感 env/header 值强制 `secret:`/`env:` 引用（内联明文 400）；API 不回显密钥明文；审计不落明文；页面支持 CRUD/测试/发现/启停/角色/工具预览/健康/旧路径说明 |
| 客户端 | 已实现 | stdio：复用 `internal/mcp` 并扩展 env/dir/进程组/超时/annotations（`StartConfigured`）；Streamable HTTP：POST JSON-RPC + SSE 响应解析 + `Mcp-Session-Id`；legacy HTTP+SSE：GET endpoint 事件 + POST 消息 + SSE 响应；初始化/工具列表/调用/错误分类/超时；连接一次性并按上下文/调用关闭（进程组清理）；HTTP 走统一 EgressPolicy/重定向/CA 的直连受治理客户端（不录制，见 §7） |
| 工具命名/可见性/门控 | 已实现 | `mcp__<server>__<tool>`；角色绑定 + 技能门控 + deferred（`tool_search` 解锁）；annotations `readOnlyHint` 允许、`destructiveHint`/未知需审批；所有调用经 ToolBroker（审批/审计/证据/t 观察）；发现/管理不计成功证据 |
| 测试 | 已实现 | `TestPhase3MCPTransportsDiscoveryVisibilityApprovalAndAPI`（本地 stdio helper、Streamable HTTP fixture、SSE fixture：创建/发现/调用/健康/失败/超时/角色/审批策略/SSRF 策略/审计）；`TestPhase3MCPSecretsAreWriteOnlyAndResolved`（secret 引用解析、API/审计/页面不泄露、内联密钥拒绝、审计链校验） |

### 2.8 WebSearch / 浏览器 / PTY（G）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| WebSearch | 已实现 | `web_search` 工具（ToolBroker/策略/证据/审计）；可配置 HTTP 后端（GET/POST、endpoint、method、API key secret 引用、自定义 headers、结果字段路径、超时、结果数）；未配置明确不可用、HTTP 错误/非法 JSON 报错、不伪造；`TestPhase3WebSearchPTYAndBrowserGating` 用本地 fake 搜索服务验证（含 401 校验、结果路径 `data.items`、max_results） |
| 浏览器 | 已实现（环境受限） | `scripts/agent_browser.mjs` + `frontend/node_modules/playwright-core` 驱动真实 Chromium；动作 open/navigate/snapshot/text/html/click/type/press/eval/screenshot/close；会话级 browser 进程/上下文；代理/CA/忽略 HTTPS 配置；截图落 `workspace/browser/` 并登记 artifact；缺 node/playwright/Chromium 明确错误；策略 click/type/press/eval 需审批；本地 HTML fixture 实测 open/snapshot/close 成功；浏览器流量经代理录制在本机受宿主 Chromium 策略影响未验证（§7） |
| PTY | 已实现 | `shell_open/shell_send/shell_read/shell_close/shell_list` 经 ToolBroker；`creack/pty` 会话级；净化 env+proxy/CA；open/send 审批；idle/wall 超时与 max sessions；输出上限/ring/截断；close/会话结束/drain/引擎 Close 杀进程组；read/list 轮询不生成 t、不计新证据，send 计 t；测试用 `cat` 验证 send/read/list/close/cleanup |

### 2.9 安全治理（H）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 策略/审批 | 已实现 | 风险分级 + 规则（工具 glob/输入正则/优先级/allow-ask-deny/超时/启停）；安全底线（不可逆破坏命令/模板）；越权角色/工作区外写/设备等经角色+执行器校验；规则 CRUD API + 设置页管理；CTF 正常 payload 可用（只读分析自动 allow，执行类按风险审批/规则） |
| 静态脚本快照 | 已实现（最佳努力） | 命令/模板、heredoc、引用本地文件内容（workspace 优先回退会话相对路径，≤4 文件/64KiB/5KB 预览，脱敏）、参数摘要；截断/缺失标记 `incomplete`；不执行；审批卡与事件展示 |
| 可选 LLM 裁判 | 已实现（默认关闭） | `judge.enabled` + 独立 `model_profile_id`；仅规则未命中/默认 ask 时调用；严格 JSON `allow|deny|ask`；超时按 `fail_action`；不占共享预算；记录 `policy.judge`/失败审计；未配置完全跳过；本阶段未用真实模型评估质量 |
| 网络/SSRF | 已实现（浏览器代理受环境限制） | 统一 `EgressPolicy` 用于 WebFetch/worker curl/custom HTTP/MCP HTTP/browser 预检/WebSearch（经受治理客户端）/Shell 与 PTY 代理；默认阻断 loopback/私网/链路本地/元数据/共享地址空间，显式 `network.allow_private` 或 `allowed_hosts`；metadata 始终阻断；DNS 解析后逐 IP 校验；重定向逐跳；代理/CA 注入一致 |
| 审批/证据/审计 | 已实现 | 审批绑定输入 SHA256、原子决策、过期/拒绝/取消不生成 t、事件含 risk/rule/detail；所有工具调用/审批/配置/发现/流量清理/密钥元数据进入哈希链审计；`/audit/verify` 校验；无 BFF 独立工具/审批权威 |

### 2.10 Tier 1.5 管理面 + 对话（I）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 路由/导航 | 已实现 | 新路由 `agent-tools`/`skills`/`agent-settings`/`audit`；`mcp` 改为 core 权威 Agent MCP；旧 Overview/Tasks/Challenges/Graph/Reports/Evidence/Models/Agents/Settings 保留；所有新 nav 正常可达、无死链 |
| Agent 工具页 | 已实现 | 自定义工具列表/新建/编辑/测试/删除（二次确认）/启停/deferred/角色/种类/HTTP/schema/default args；按角色工具目录 |
| 技能页 | 已实现 | 技能列表/usage/miss、新建/编辑 SKILL.md 与文件/角色/隐藏/重命名/删除/zip 上传、关联 MCP/门控显示 |
| MCP 页 | 已实现 | core 服务器 CRUD、stdio/http/sse、测试/发现、健康/错误、启停、角色、deferred、工具预览；旧 BFF MCP 提示“只读兼容、不再写入” |
| Agent 设置页 | 已实现 | 网络/SSRF（allow_private/allowed_hosts）、流量（开关/监听/body/条目/配额/保留/脱敏/清理/清空/代理状态/统计）、WebSearch（后端/端点/密钥引用/结果路径）、浏览器、PTY、审批默认、LLM 裁判、策略规则 CRUD、密钥（只写创建/列表/删除） |
| 只读审计/用量/流量 | 已实现 | 审计哈希链列表 + verify、工具/审批/技能/流量用量汇总、流量索引过滤（host/query/session）/清理 |
| 对话/工具卡 | 已实现 | 新事件 `skill.loaded`/`browser.action`/`mcp.discovered`/`pty.opened|closed` 在 `buildTranscript` 转为通知；工具卡沿用通用渲染并扩展 `toolPreview`（traffic/browser/websearch/PTY/custom/custom 等参数）；审批卡新增风险/规则/来源/脚本快照（命令/heredoc/引用文件）；`agent-api.ts`/`zh.ts`/`agent-chat.css` 更新 |
| 错误/脱敏/i18n/data-testid | 已实现 | 新 API 错误映射/前端错误处理；密钥只写、审批输入脱敏展示；中文全部在 `zh.ts`；关键元素 data-testid；`check_i18n.sh` 通过 |

### 2.11 测试与文档（J）

见 §5 与 §9；`docs/prtseek-replication/status/phase-3.md`（本文）、ADR-0036、provenance、README/AGENTS/docs README/decisions README/ARCHITECTURE_REALIGNMENT 更新。

---

## 3. 工具矩阵（名 / 实现路径 / 默认策略）

| 工具 | 实现 | 角色可见性（默认） | 默认动作 | t 观察 / 备注 |
|---|---|---|---|---|
| Read/Write/Edit/MultiEdit/LS/Glob/Grep | ToolBroker 文件执行器 | 四角色 | allow（写仅 workspace） | 是 |
| Shell | `executeShell` | 四角色 | ask（`COBBLE_AGENT_AUTO_APPROVE_SHELL` 可自动；危险命令 deny） | 是 |
| WebFetch | 受治理 HTTP 客户端（EgressPolicy+代理/CA） | 四角色 | allow | 是 |
| research_*/report_outcome/delegate_agent(s)/wait_agents/cancel_agent | 阶段 2 | 按角色/协议 | allow（研究门禁在 executor） | 否（控制/派发） |
| 22 worker 工具 | `phase3_worker.go` → `internal/worker` | 只读类四角色；写/执行类 command/solver | 只读 allow；extract/unpack/objects/curl/ghidra/python_script ask | 是（kind=worker） |
| traffic_search/get/blob | `phase3_traffic_tools.go` | 四角色 | allow | 是（kind=traffic） |
| web_search | `phase3_web.go` | 四角色 | allow（未配置报错） | 是（kind=websearch） |
| Skill / tool_search / mcp_discover | skills/MCP/server | 四角色 | allow | 否（控制） |
| custom__&lt;key&gt; | `phase3_custom.go` | 按工具 roles（默认 command/solver） | http GET/HEAD allow；http 写 ask；command/script ask；shell 声明不可执行 | 是（kind=custom；TestRun 否） |
| mcp__&lt;server&gt;__&lt;tool&gt; | `phase3_mcp*.go` | 按服务器 roles（空=全部）+ 技能门控 + deferred | readOnlyHint=true allow；destructive/未知 ask | 是（kind=mcp） |
| browser | `phase3_web.go` + `scripts/agent_browser.mjs` | command/solver | open/navigate/snapshot/text/html/screenshot/close allow；click/type/press/eval ask | 是（kind=browser） |
| shell_open/shell_send/shell_close | `phase3_pty.go` | command/solver | open/send ask；close allow | open/send 是；close 否 |
| shell_read/shell_list | `phase3_pty.go` | command/solver | allow | 否（轮询） |
| device_info/device_install/frida_preflight/frida_ps/reverse_jadx_class | `phase3_device.go` | device_info/reverse_jadx_class 四角色；其余 command/solver | device_info/reverse_jadx_class/frida_preflight/frida_ps allow；install ask | 是（kind=device；Frida 会话动作报不可用） |
| frida_start/spawn/spawn_template/attach/stop/session/java_smoke | `phase3_device.go` | command/solver | ask（写） | 显式不可用（不伪造） |

---

## 4. Schema / API / 事件

### 4.1 Schema v19（增量）

见 §2.1；`currentSchemaVersion="19"`；旧 v17/v18 库在 `Open` 时自动迁移。

### 4.2 Core API（BFF `/api/v1/agent/**` 同源代理自动生效）

新增：

- `GET /api/v1/agent/settings`、`PUT /api/v1/agent/settings/{key}`（key：network/traffic/web_search/browser/judge/pty/approval）
- `GET/POST /api/v1/agent/policy/rules`、`PUT/DELETE /api/v1/agent/policy/rules/{id}`
- `GET /api/v1/agent/tools/catalog?role=`
- `GET/POST /api/v1/agent/tools/custom`、`PUT/DELETE /api/v1/agent/tools/custom/{key}`、`POST /api/v1/agent/tools/custom/test`
- `GET/POST /api/v1/agent/skills`、`GET/DELETE /api/v1/agent/skills/{name}`、`PUT /api/v1/agent/skills/{name}`（meta）、`POST /api/v1/agent/skills/{name}/rename`、`GET/PUT /api/v1/agent/skills/{name}/file`、`POST /api/v1/agent/skills/upload`、`GET /api/v1/agent/skills/usage`
- `GET/POST /api/v1/agent/mcp/servers`、`PUT/DELETE /api/v1/agent/mcp/servers/{name}`、`POST /api/v1/agent/mcp/servers/{name}/{test,discover,enabled}`、`GET /api/v1/agent/mcp/tools`
- `GET/POST /api/v1/agent/secrets`、`DELETE /api/v1/agent/secrets/{name}`（只写）
- `GET /api/v1/agent/audit?session_id=&limit=`、`GET /api/v1/agent/usage?session_id=`、`GET /api/v1/agent/traffic`、`POST /api/v1/agent/traffic/cleanup`、`DELETE /api/v1/agent/traffic`
- `GET /api/v1/agent/health` 扩展 schema_version/proxy/新工具；审批响应增加 `risk`/`rule`/`detail`；`GET /api/v1/agent/sessions/{id}/approvals` 已脱敏 input。

### 4.3 事件

- 新增：`skill.loaded`、`browser.action`、`mcp.discovered`、`pty.opened`、`pty.closed`、`tool.requested`/`approval.requested` 扩展 risk/rule/source/judge/detail（脱敏 input）。
- 既有 `tool.*`/`approval.*`/`run.*`/`research.*`/`delegation.*` 保留；SSE 自动透传新事件；前端 `buildTranscript` 已接入新事件（未知事件安全忽略）。

---

## 5. 测试命令与真实结果（2026-12-20）

> 环境：本机 `/home/kali/Desktop/Cobble`，`feat/prtseek-phase3`；离线工具链 `tools/bin/go`；`bin/cobble` 已由 `./start.sh build` 构建；浏览器测试用 `/usr/bin/chromium`（Playwright-core 1.64.1 + 系统 Chromium，缓存 1217 与期望 1248 不一致时由可执行文件探测回退）；宿主存在 Chromium 管理策略 `proxy.json`（影响浏览器代理捕获，见 §7）。

| 命令 | 结果 |
|---|---|
| `tools/bin/go vet ./...` | exit 0（无输出） |
| `tools/bin/go test -count=1 ./...` | 全部包 ok（`internal/agent` 18.090s，含 `TestPhase3*`；`internal/blackboard` 含 v19 迁移测试；`internal/mcp`/`internal/worker` 等通过） |
| `python3 -m pytest -q worker/tests` | 8 passed（新增 curl body/redirect、python_script 超时、写根限制） |
| `tools/bin/python -m compileall -q worker` | exit 0 |
| `cd control-plane && .venv/bin/python -m pytest -q` | exit 0（全量；未改控制面业务代码） |
| `cd control-plane && .venv/bin/python -m mypy` | `Success: no issues found in 167 source files` |
| `cd frontend && node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | exit 0 |
| `cd frontend && node node_modules/vitest/vitest.mjs run` | 14 files / 70 tests passed（原有断言；阶段 3 新增页面由 Playwright 覆盖） |
| `cd frontend && node node_modules/vite/bin/vite.js build` | exit 0，产出 `frontend/dist/`（chunk >500kB 警告，既有） |
| `bash scripts/check_i18n.sh` | `i18n gate: OK` |
| `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（两者 exit 0） |
| `bash ./start.sh build` / `zsh ./start.sh build` | exit 0（两者，产出 `bin/cobble`） |
| `bash ./start.sh status` / `zsh ./start.sh status` | exit 0；输出仅“心跳 xx 秒前更新”因两次运行秒数相差 1 而不一致，其余一致 |
| `bash scripts/m0_test.sh` | `M0_OK` |
| `tools/cobble-toolcheck`（bash/zsh） | 阶段 1–2 已记录的环境限制（非 TTY JDK 提示导致失败）；本轮未改 `tools/` |
| `COBBLE_AGENT_ENABLE_FAKE=1 COBBLE_SKILLS_DIR=var/pw3-skills ./start.sh workbench --no-build --port 18766` + `CHROME_PATH=/usr/bin/chromium W_API=... node frontend/playwright-agent-phase3.mjs` | `ok: true`：customToolCreated/customToolTested/toolCatalogRendered=66/skillEdited/mcpCreated/mcpExplicitFailure/mcpDeleted/settingsSaved/secretWriteOnly/policyRuleCrud/flowSent/approvalDetails/approvalRejected/finalAnswer/multiToolCards=5/transcriptHasToolOutput/auditPage；`pageErrors=[]`、`failingResponses=[]` |
| 同启动（不设技能目录时使用仓库 skills）+ `node frontend/playwright-agent-phase2.mjs` | `ok: true`（阶段 2 全部检查通过；`pageErrors=[]`、`failingResponses=[]`） |
| 同启动 + `node frontend/playwright-agent-phase1.mjs` | `ok: true`（阶段 1 全部检查通过；`pageErrors=[]`、`failingResponses=[]`） |

### 5.1 Go 测试清单（阶段 3 新增）

`internal/agent/phase3_core_test.go`：

- `TestPhase3PolicyRolesRulesSafetyFloorAndApproval`：安全底线、规则允许/拒绝、默认审批详情/脚本快照/审批通过执行、审批超时、角色二次校验（triage 看不到也调不动自定义工具）、worker 工具角色可见性、browser/PTY/device 可见性、python_script/browser 默认策略、operator 测试不写 t
- `TestPhase3ApprovalScriptSnapshotAndRedaction`：参数脱敏、heredoc/引用文件（workspace 相对路径）快照、损坏/超大文件 `incomplete`
- `TestPhase3TrafficProxyCaptureHTTPSIsolationRedactionAndPolicy`：HTTP/HTTPS 捕获、`traffic_get`/`traffic_blob`、会话/root/global 隔离、Authorization 与正文脱敏、禁用捕获不落库、loopback 网络策略 403
- `TestPhase3TrafficCapturesWebFetchShellCustomAndBrowser`：WebFetch/Shell(curl)/自定义 HTTP 经代理落库与正文关键词检索；浏览器在本机受策略影响仅记录限制
- `TestPhase3CustomToolsAllKindsValidationAndAPI`：command/script/http/shell、schema 校验、转义、stdin/env、secret、SSRF、http schema 约束、deferred+tool_search、CRUD/测试 API
- `TestPhase3SkillsLibraryVisibilityZipUploadAndMCPGating`：加载/资源/物化、MCP 门控、usage/miss、可见性、路径穿越、zip 正反例、重命名、非法名
- `TestPhase3WebSearchPTYAndBrowserGating`：未配置/配置搜索、结果路径/密钥/数量、PTY 审批/轮询/发送证据/session cleanup、浏览器策略与真实 open/snapshot/close
- `TestPhase3DeviceAdapterContract`：device 审批/allow、Frida 不可用明确报错、jadx 路径校验

`internal/agent/phase3_worker_test.go`：

- `TestPhase3WorkerToolsViaToolBroker`（需要 `bin/cobble`，本环境已构建）：worker `file`、`python_script`（含 1s 超时）、`curl` 返回 body、`unzip` 解压到 uploads 被拒/默认落 workspace
- `TestPhase3WorkerToolVisibilityAndPolicy`：工具可见性与默认 risk 策略矩阵、控制/环境证据分类、`kind` 映射

`internal/agent/phase3_mcp_test.go`：

- `TestPhase3MCPTransportsDiscoveryVisibilityApprovalAndAPI`：本地 stdio helper、Streamable HTTP、legacy SSE：发现/调用/角色/readOnlyHint/审批/超时/失败健康/审计/网络策略
- `TestPhase3MCPSecretsAreWriteOnlyAndResolved`：secret 引用解析、内联密钥拒绝、API/审计不泄密、密钥 API 只写、审计链 verify

`internal/blackboard/agent_v19_test.go`：

- `TestMigrateV18ToV19ToolPlatform`：版本 19、所有新表、审批新列、settings/policy/custom/MCP/skills/traffic CRUD/scope/cleanup/purge

`worker/tests/test_run_tool.py` 新增：

- `test_curl_returns_body_and_disables_redirects`
- `test_python_script_timeout_matches_manifest_and_override`
- `test_worker_write_root_confines_extraction_destinations`

### 5.2 前端测试

- 原有 14 文件/70 测试全部通过。
- `frontend/playwright-agent-phase3.mjs`：管理页 CRUD（自定义工具/技能/MCP/设置/规则/密钥/审计 verify）+ solver 多工具流程（custom 审批允许 → traffic_search → Skill → shell_open 审批拒绝 → research_status completed）+ 工具卡/审批详情/转录输出/审计页；无 pageerror/失败 API。

---

## 6. 安全与合规检查

- **core 单写者**：工具平台配置/流量/技能元数据/策略/设置只在 core `agent_*` 表与 core API 写入；BFF 不新增写权威；旧 BFF MCP 配置不再由 UI 写入（页面替换 + 标注只读兼容）。
- **ToolBroker 无绕过**：所有新工具（含 worker/流量/自定义/技能/MCP/浏览器/PTY/设备/控制类）在 `BuildTools` 注册并由 `ToolBroker.Execute` 执行；自定义 command/script handler 只在 broker 审批后以受控子进程运行（不调用内部 Shell 工具/不重入 broker），http 走统一受治理客户端；MCP HTTP/SSE 经受治理直连客户端（策略/CA 一致）。
- **角色授权**：BuildTools 最终过滤与 `policy()` 二次校验共用 `roleCanUseTool`；MCP 服务器角色绑定、自定义工具 roles、技能可见性/隐藏均在执行器再验证（Skill/MCP 门控）。
- **审批/证据**：审批绑定 input SHA256、原子决策、过期/拒绝/取消不生成 t；静态脚本快照不执行、有上限/脱敏/incomplete；operator 测试标记 `TestRun` 不写 t；所有工具/审批/配置/密钥元数据/发现/清理入哈希链审计；`/audit/verify` 通过。
- **网络/路径/SSRF**：EgressPolicy 默认阻断私网/回环/元数据/链路本地/共享地址空间（含 DNS 解析后校验与重定向逐跳）；显式 `allow_private`/`allowed_hosts` 仅 operator 配置；WebFetch/curl/custom HTTP/MCP HTTP/浏览器预检/WebSearch 使用同一策略；worker 写路径限制 workspace（Python `_safe_write_path`）；session 文件/技能资源/zip 防路径穿越与符号链接。
- **密钥**：MCP env/headers 敏感值必须 `secret:`/`env:` 引用（内联明文拒绝）；web_search API key 用引用；`/secrets` 只写、仅返回元数据；审计/事件/工具结果脱敏；不落模型 key/master key 到 worker env。
- **合规**：新增/改写文件头与 `docs/licensing/provenance.md` 阶段 3 表登记 prtseek 来源/AGPL/修改说明；未复制品牌/PRTS/须知/截图/pentest 域；`check_licenses.sh` 通过；CTF-only。

---

## 7. 已知限制、偏差与未完成项（如实记录）

1. **浏览器流量经 core 代理录制受宿主 Chromium 策略限制**：本机 `/etc/chromium/policies/managed/proxy.json`（及 `/etc/opt/chrome/...`）以企业策略强制 `ProxyServer=10.28.0.1:12306` 并绕过 `localhost/127.0.0.1/10.0.0.0/8/172.16.0.0/12`，覆盖 Chromium 命令行 `--proxy-server` 与 `--proxy-bypass-list`（直接 `chromium --proxy-server=...` 实测仍直连）。浏览器工具本身真实可用（open/snapshot/close 已通过），但“浏览器流量被 core 代理记录”在本环境未验证；`TestPhase3TrafficCaptures...` 与 Playwright 仅记录该限制。浏览器 open/navigate 仍经 core 网络策略预检；JS 发起的私网请求在存在此类策略的宿主上可能绕过代理，无策略环境/后续 CDP 网络拦截需验证与加强。
2. **录制代理缓冲**：当前代理整包读取响应（上限 32MB）再回写，不支持经代理的 SSE/长连接流式；因此 MCP HTTP/SSE 使用 `governedDirectHTTPClient`（不录制、仍执行 SSRF/重定向/CA 策略）。阶段 4/5 可改流式 Tee 录制并恢复 MCP 流量录制。
3. **Frida 会话动作未接入**：仅 `device_info/device_install/frida_preflight/frida_ps/reverse_jadx_class` 为真实受治理适配；`frida_start/spawn/spawn_template/attach/stop/session/java_smoke` 明确返回“不可用”，完整 Frida 会话管理器仍在 legacy control-plane（device/frida 契约测试仍覆盖旧路径）。JADX 仅单类反编译且依赖本机 jadx。
4. **流量检索**：使用 SQLite LIKE 子串，未启用 FTS5；大流量下性能与索引留后续。
5. **LLM 裁判**：默认关闭；仅在配置独立 profile 且规则未命中时调用；未做真实模型质量/延迟评估；失败策略（ask/allow/deny）与超时已实现并审计；测试未覆盖真实 provider。
6. **MCP 生命周期**：按调用一次性连接/关闭（保证无残留进程），无跨调用长驻连接池；`deferred`/技能解锁状态为会话内存态，重启后需重新加载技能或 `tool_search`。
7. **浏览器运行时**：依赖 Node + `frontend/node_modules/playwright-core` + Chromium；本机 Playwright 期望缓存版本（1248）与现有缓存（1217）不一致，通过探测系统 `/usr/bin/chromium` 回退成功；其他环境可能需要 `browser.executable_path` 或安装匹配浏览器。浏览器截图/页面内容进入 artifact，不做视觉差异断言。
8. **PTY/worker 资源**：PTY 输出 ring 上限内截断；worker `ghidra`/长任务依赖本机工具链；`tools/cobble-toolcheck` 仍受非 TTY JDK 环境限制（阶段 1–2 既有）。
9. **旧路径**：BFF 旧 MCP/工具配置 API 仍存在（控制面既有测试未改），但前端 `mcp` 路由已替换为 core 权威页并标注旧配置只读兼容；旧 BFF 数据库不作为 Agent 工具权威。阶段 4 统一/清理旧 API 与迁移旧数据。
10. **管理面**：Tier 1.5 为最小可用（功能完整、无死链/假按钮），未做阶段 4 的像素级布局/移动端/视觉回归；`settings` 旧页保留（工作区设置），`agent-settings` 为 Agent 设置。
11. **`start.sh status` bash/zsh 输出**：仅心跳秒数因运行时刻不同产生 1 秒差值，其余一致（本轮未改 start.sh；阶段 2 记录的“diff 空”在本轮因运行间隔不成立）。
12. **自动化测试 DB**：Playwright/手动运行会在 `var/data/cobble.db` 累积会话/工具/审计行；`var/` 被忽略不入库。Playwright 阶段 3 使用 `COBBLE_SKILLS_DIR=var/pw3-skills` 避免在仓库 `skills/` 留下测试技能，并在开头通过 API 清理固定测试项。
13. **浏览器 Playwright 启动参数**：`scripts/agent_browser.mjs` 依赖 Playwright 自动注入 `<-loopback>` 与代理凭据；无相关宿主策略时预期可代理回环目标，但本环境无法实证。

---

## 8. 阶段 4 交接（像素 UX + 管理面 + 认证 + 品牌/条款；本阶段只留扩展点）

1. **导航/路由**：`frontend/src/lib/workbench-types.ts` `Route` 与 `frontend/src/App.tsx` `routes`、`frontend/src/app/WorkbenchShell.tsx` 已加入 `agent-tools`、`skills`、`agent-settings`、`audit`，`mcp` 已是 core 权威 MCP 页；阶段 4 可直接重构布局/IA/响应式，保留这些页面与 `data-testid`（`page-agent-tools`/`page-skills`/`page-agent-mcp`/`page-agent-settings`/`page-audit` 等）。
2. **可复用管理 API**：`/api/v1/agent/settings`、`/policy/rules`、`/tools/catalog`、`/tools/custom`、`/skills`、`/mcp/servers`、`/secrets`、`/audit`、`/usage`、`/traffic` 已由 BFF 同源代理；前端客户端在 `frontend/src/lib/agent-admin-api.ts`（可扩展到 Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings 页面）。
3. **阶段 4 页面建议**：Agents 深度编辑器/角色编辑写接口（`agent_roles` 写路径 + UI）、LLM/模型池（BFF ModelProfile 桥接/core profile CRUD 留阶段 5）、Workspace/附件/Contest Import、Settings 统一（工作区设置 + Agent 设置合并或分栏）、Login/Setup/改密/Basic Auth、主题/开机/更新（Cobble 品牌）。`agent-settings` 的分段表单与 `AgentAdminViews.tsx` 的 `AdminPanel`/`RolePicker` 可复用。
4. **对话 UX**：`buildTranscript` 已接入新事件与审批详情；阶段 4 可对工具卡/审批卡/技能通知/浏览器截图做视觉与交互打磨（含截图 artifact 链接、Markdown 渲染、移动端）；事件类型与 `agent-api.ts` 类型已扩展。
5. **安全治理扩展**：规则/风险/裁判/网络设置/密钥 API 稳定；阶段 4/5 可增加规则可视化、脚本快照高亮、浏览器 CDP 网络拦截、Frida 会话统一、流量独立页/分页/FTS、MCP 长驻连接/配置迁移（旧 BFF MCP 数据）。
6. **已知修复点**：浏览器流量录制受宿主策略影响（需在无管理策略环境验证/加强）；录制代理流式（SSE/下载）改造；LLM 裁判真实模型评估；可选 `accepted` 外部回执校验与 compaction+研究记忆长程测试仍按阶段 2/5 范围。

---

## 9. 本轮主要变更文件

**Schema/core**
- `internal/blackboard/agent_v19.go`、`agent_v19_traffic.go`（新增）、`agent_v19_test.go`（新增）
- `internal/blackboard/agent.go`（approval risk/rule/detail）、`blackboard.go`/`secrets.go`（migration v19）
- `internal/mcp/client.go`（StartConfigured/env/dir/process group/annotations）

**Agent 工具/治理**
- `internal/agent/phase3_settings.go`、`phase3_network.go`、`phase3_policy.go`、`phase3_traffic.go`、`phase3_traffic_tools.go`、`phase3_custom.go`、`phase3_skills.go`、`phase3_mcp.go`、`phase3_mcp_manager.go`、`phase3_worker.go`、`phase3_web.go`、`phase3_pty.go`、`phase3_device.go`、`phase3_tools_catalog.go`、`phase3_ecosystem.go`、`phase3_server.go`（新增）
- `internal/agent/tools.go`、`broker.go`、`runtime.go`、`executors.go`、`webfetch.go`、`research_run.go`、`research_memory.go`、`server.go`（扩展）
- `internal/agent/phase3_core_test.go`、`phase3_mcp_test.go`、`phase3_worker_test.go`（新增）
- `internal/worker/runner.go`（Dir/Env）
- `worker/handlers/run_tool.py`（_safe_write_path/写根/默认解压目录/curl body/python_script timeout）、`worker/tests/test_run_tool.py`
- `cmd/cobble/main.go`（engine.Close）
- `scripts/agent_browser.mjs`（新增）

**前端**
- `frontend/src/views/workbench/AgentAdminViews.tsx`（新增：AgentToolsView/AgentSkillsView/AgentMcpView/AgentSettingsView/AgentAuditView）
- `frontend/src/lib/agent-admin-api.ts`（新增）；`frontend/src/lib/agent-api.ts`（export agentJson/approval risk/rule/detail）
- `frontend/src/views/workbench/AgentChatView.tsx`（新事件/审批详情/工具预览）
- `frontend/src/app/WorkbenchShell.tsx`、`frontend/src/App.tsx`、`frontend/src/lib/workbench-types.ts`（路由/导航）
- `frontend/src/i18n/zh.ts`、`frontend/src/styles/agent-chat.css`
- `frontend/playwright-agent-phase3.mjs`（新增）

**技能/文档/合规**
- `skills/api-recon/*`、`skills/playwright-cli/*`（新增 2 个真实技能）
- `docs/prtseek-replication/status/phase-3.md`（本文）、`docs/decisions/0036-ctf-tool-platform-and-policy.md`（新增）
- `docs/licensing/provenance.md`（阶段 3 来源表）、`README.md`、`AGENTS.md`、`docs/README.md`、`docs/decisions/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`

**未提交/保留**
- `route-audit.md`（既有未跟踪，按要求保留）
- `docs/prtseek-replication/prompts/phase-3.md` 及 `prompts/README.md` 修改（任务提示词资料，沿用阶段 2 未跟踪/保留口径，不纳入本轮代码提交）
