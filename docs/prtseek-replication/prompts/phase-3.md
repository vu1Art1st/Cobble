# 阶段 3 提示词（P3 / M3）：CTF 工具生态 + 安全治理 + Tier1.5 使能页

> 使用方式：将下面代码块中的全部内容作为本轮开发任务发给编码 Agent。本轮只做“阶段 3 / 共 5 阶段”。
> 基线：阶段 1–2 已完成（`docs/prtseek-replication/status/phase-1.md`、`phase-2.md`，分支 `feat/prtseek-phase2`）；本阶段从该分支继续，在 `feat/prtseek-phase3` 分支开发。

```text
【阶段 3 / 共 5 阶段】Cobble × prtseek 复刻：CTF 工具生态（流量/自定义/技能/MCP/浏览器/PTY/worker）+ 安全治理 + Tier1.5 使能页
（对应最终计划 P3 / M3；本轮只做阶段 3，不要提前做阶段 4–5）

你是本轮（阶段 3）的 lead engineer / 全栈开发负责人。工作目录：/home/kali/Desktop/Cobble。
阶段 1–2 已完成：原生 norma Agent Runtime、core 单写者、ToolBroker 统一、四角色、研究协议、多 Agent 派发/共享预算、outcome/WriteUP、对话工作台。
本阶段目标：把“全题型 CTF 工具生态 + 安全治理 + 最小可用管理面（Tier1.5）”接到同一 core/ToolBroker 体系，前后端一起交付，使 Agent 在真实 CTF 中具备完整工具面与可配置安全边界。

一、开工前必读
1. `AGENTS.md`、`docs/README.md`、`docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`（阶段 3 = P3/M3）、`03-gap-matrix.md`（TL/TL-08~16、PF/OP 相关）、`03a-ui-ux-parity.md`、`03b-acceptance-checklist.md`。
2. **阶段 2 交接**：`docs/prtseek-replication/status/phase-2.md`（尤其 §7 已知限制/偏差、§8 阶段 3 交接、§9 变更文件）；`docs/decisions/0034-*.md`、`0035-*.md`；`docs/licensing/provenance.md`。
3. 现有实现：`internal/agent/`（`tools.go` 的 `BuildTools`、`broker.go` 的 `policy/executeTool/observeResearch`、`executors.go`、`research_tools.go`、`research_run.go`、`delegation.go`、`runtime.go`、`server.go`、`config.go`、`phase2_*_test.go`）、`internal/blackboard/agent.go`、`agent_v18.go`、`internal/worker/`、`worker/`、`tools/manifest.json`、`control-plane/config/tools.yaml`、`skills/`、`frontend/src/views/workbench/AgentChatView.tsx`、`frontend/src/lib/agent-api.ts`、`frontend/src/app/WorkbenchShell.tsx`、`control-plane/src/cobble/api/routers/agent_runtime.py`、`control-plane/src/cobble/tools/`。
4. 参考实现（只读）：`var/ref/prtseek/` 的 `traffic/`、`intercept/`、`guard/`、`server/customtool.go`、`server/assembly.go`、`server/mcpdiscover.go`、`mcphttp/`、`server/skill*.go`、`skills/`（api-recon / playwright-cli），以及 `var/ref/norma/tool/` 的相关工具协议。
   AGPL-3.0 已接受：可移植/改写 prtseek 原创流量/拦截/自定义工具/技能/MCP 逻辑与提示词，但必须：去品牌、去 pentest/ARTEX 域（不引入 findings/cases/资产/公司/情报/旧任务/Repeater/ScopeSentry）、按 Cobble core 单写者/ToolBroker/事件模型重构、逐文件登记 `docs/licensing/provenance.md` 并保留 AGPL/版权/修改声明。
5. **用户给出的阶段 3 交接要点**（必须利用）：
   - 新工具统一在 `internal/agent/tools.go` 的 `BuildTools(..., roleKey)` 注册 schema，在 `broker.go` 的 `policy()`/`executeTool()` 接执行器；继续强制走 `ToolBroker.Execute`；控制/轮询类工具需同步 `researchOrDelegationTool`/`researchPollingTool`，避免计入 success evidence 或伪报。
   - `broker.observeResearch` 已自动为普通工具生成 `t...` 观察并关联 ToolRun/Evidence/Artifact；流量/自定义/技能/MCP/浏览器/PTY 工具可直接复用；特殊证据语义在观察层扩展。
   - 研究记忆/run.json/共享预算/委派 workflow（容量、深度、drain、重启 interrupted）可复用；新审批风险分级在 broker policy 层扩展。
   - 新事件在前端 `buildTranscript` + `agent-api.ts` + `zh.ts` + `agent-chat.css` 增量接入；阶段 3/4 新管理页沿用 BFF 代理只读投影模式（不要新增 BFF 写权威）。
   - Schema 后续迁移照 `agent_v18.go` 链式追加 `migrateV19`，保持 v17/v18 兼容；新移植 prtseek 文件逐文件登记 provenance；`check_licenses.sh` 与 `check_i18n.sh` 继续作为门禁。
6. **阶段 2 已接受的偏差/未完成项**（本轮不要求补，按计划留阶段 4/5，不要回归）：BFF ModelProfile 自动桥接/Agent profile CRUD（阶段 5）、角色编辑 UI/写接口（阶段 4）、自动 ZIP/归档（阶段 5）、compaction+研究记忆长程自动化测试（阶段 5）、`research_guide`（非目标）、`accepted` 外部回执校验边界/共享预算终态竞态/阶段 1 Playwright Token 时序（已记录）；控制面既有 timing 用例与 `cobble-toolcheck` 环境限制按阶段 2 记录。

二、前提与边界（不可擅改）
- AGPL-3.0 + norma v0.4.3；core 是唯一写入者；所有模型可调用工具（含 worker/流量/自定义/技能/MCP/浏览器/PTY/设备类/控制类）都必须经 `BuildTools` → `ToolBroker.Execute`，禁止内层直接起 Shell/HTTP/PTY/MCP/脚本绕过（修复/不引入 prtseek 的“自定义 command 内层 Bash 绕过”等缺口）。
- 仅 CTF-only Tier 1；不做渗透测试/ARTEX 遗产、Tier 2、DSH 作为内核、fork prtseek、品牌/PRTS/须知/第三方截图；不复制 pentest 域工具/提示词。
- 新增工具/技能/MCP/流量/设置/规则等配置以 **core 为唯一权威**（schema v19 + core API）；BFF 只做同源代理/只读投影；旧的 BFF `mcp_servers`/工具配置/旧 ToolBroker 不写新 Agent 配置，不得形成两套可写的 MCP/工具权威；如果保留旧页面/旧路径，必须明确标注旧路径且不与新 Agent 配置双写（能统一则统一，避免用户误解）。
- 保留阶段 1–2 的 Contest Auto、四角色研究协议、派发/共享预算、outcome/WriteUP、审批/审计/证据、路径/SSRF/密钥约束；新工具必须纳入研究协议（t 观察/失败重复控制/审批/委派/预算/外发证据），不得破坏续研/停滞/收口。
- 新增架构（工具平台/schema v19/流量存储/MCP/技能/策略引擎）如超出 ADR-0034/0035，新增 ADR-0036（建议 `docs/decisions/0036-ctf-tool-platform-and-policy.md`）并同步 `AGENTS.md`/`docs/ARCHITECTURE_REALIGNMENT.md`/`docs/decisions/README.md`/`docs/README.md`。

三、阶段 3 交付物（必须真实实现/测试/证据；未完成项必须显式记录，不得假实现）

A. 工具平台、Schema v19 与可见性/策略（core）
1. v19 增量迁移（`agent_v19.go`；`currentSchemaVersion="19"`；v17/v18 旧库/旧数据兼容/回滚说明）：新增/扩展所需 core 表，至少覆盖：`agent_custom_tools`、`agent_mcp_servers`（含发现工具/健康/可见性/密钥引用）、技能可见性/使用/miss、工具按角色绑定/可见性、系统设置（流量/WebSearch/浏览器/网络/审批策略等）、审批/策略规则（含优先级/匹配/动作/超时/审计）、流量存储/索引/配额（可用独立 core-owned SQLite/FTS5 或 core 表；必须 core 独占写）。字段/表名可按实现调整，但能力/约束必须满足。
2. 工具注册/可见性：`BuildTools(broker, ..., roleKey)` 按角色返回：既有文件/Shell/WebFetch/研究/派发工具 + 阶段 3 新工具（worker 22、流量、自定义、技能、MCP、WebSearch、浏览器、PTY、设备类等）中该角色可见的集合；执行器/second check 再验证角色授权；UI 隐藏不替代后端授权。默认策略明确并写入文档（例如只读分析工具四角色可用；写/执行/设备/浏览器/PTY 等按风险默认仅 command/solver 或需审批；MCP/自定义/技能按绑定）。
3. 工具输出/证据：新工具继续经 ToolBroker 产生 ToolRun/Artifact/Evidence/审计/幂等/租约；普通环境交互工具自动生成 `t...` 观察（复用 `observeResearch`）；在观察层扩展 `ResearchToolEvidence`/kind（如 traffic/browser/mcp/custom/worker/pty）以便 `research_record`/`report_outcome` 引用与校验。
4. 控制/轮询分类：扩展 `researchOrDelegationTool`/`researchPollingTool`（或等价集中分类）：Skill 加载、工具发现/搜索、MCP discover、自定义工具测试/管理、proxy/会话控制等非环境证据不计 success evidence；`wait_agents`/PTY read/轮询类不计新证据；真实环境交互（worker/流量查询/自定义执行/MCP 工具调用/浏览器/PTY/WebSearch/Shell/WebFetch）计 t 观察（失败不计成功）；denied/rejected/cancelled 不生成 t。不得把“调用工具发现/技能加载”当作成功证据。

B. Worker 22 工具 + 设备/Frida/JADX 适配
1. 将 `tools/manifest.json` 的 22 个 worker 工具全部接入 Agent ToolBroker/BuildTools：file、strings、xxd、readelf、objdump、unzip、tar、seven_zip、binwalk、rabin2、radare2、upx、tshark、capinfos、scapy、exiftool、zbar、curl、python_crypto、ghidra、log_analysis、python_script。
   - 复用现有 `worker/` one-shot 协议与 `internal/worker` 的 shim/RLIMIT/进程组/超时/输出上限/安全门（不要复制命令实现或绕过 worker 沙箱；不要把 Agent 工具执行混入旧 intent 状态机/旧任务语义；结果由 core 落 ToolRun/Artifact/Evidence）。
   - 工作目录/文件范围：使用当前会话 workspace/uploads（只读祖先按阶段 2 规则；写仅 workspace）；大输出落 artifact；超时/内存/输出上限按 manifest+policy；角色可见性/审批按风险配置；`python_script`、`ghidra`、`curl` 等高风险/高耗时/网络工具有明确审批/超时/超限策略。
   - 修复已知缺陷：`python_script` 20s 硬编码与 manifest/Go 300s 不一致（统一/可配并测试）；`curl` 仅 GET/POST/HEAD 且 `-o /dev/null` 不返回 body（修复返回 body/headers 或明确迁移到受治理 HTTP 能力并在文档说明）；保持与 Contest Auto 现有 worker 路径兼容。
2. 设备/Frida/JADX：复用现有 `control-plane/src/cobble/tools/`（device_handlers/frida_sessions/reverse_handlers）与 `control-plane/config/tools.yaml` 的动作能力（device.info/install、frida.preflight/start/ps/spawn/spawn_template/attach/stop/session/java_smoke、reverse.jadx_class）接入 Agent 工具面。
   - 执行可在 worker/本地受治理适配器中复用现有实现；策略/审批/审计/证据/ToolRun 必须由 core ToolBroker 掌握；不得让 BFF 成为独立工具权威或双写；写/设备/Frida 操作需审批；依赖缺失（adb/frida-server/JDK/JADX）时必须明确报错/不可用，不得假成功；测试可用 fakes/契约测试并在状态文档列明真实环境验证范围。

C. 流量录制与 `traffic_*` 工具（P0）
1. Core 内提供 HTTP/HTTPS 录制代理（可移植/改写 prtseek `traffic/` 或等价实现；若引入 Go 依赖必须 vendor + 离线构建；否则实现最小可用的 MITM/CA 方案）：可配置开关、监听地址、上游代理/直连、CA 生成/导出；为 Shell/WebFetch/自定义 HTTP/浏览器注入统一代理与 CA 环境；默认关闭，开启后生效；停止/重启清理。
2. 流量存储为 core-owned（独立 traffic SQLite/FTS5 或 core DB，位于 `var/data/` 允许位置；更新文档）；保存请求/响应索引、headers/body、大 body 内容寻址 blob、FTS/子串搜索；支持配额/大小限制/保留/清理/脱敏策略（至少可配置；不要把其他会话流量泄漏给当前会话）。
3. 工具：`traffic_search`（必须 host；URL 子串/正文关键词；只返回轻量索引+分页）、`traffic_get`（按 id 取原文，截断提示 @blob sha256）、`traffic_blob`（按 hash/offset 分段）注册进 ToolBroker；按角色可见性；默认按当前 root/session 隔离（或显式全局 scope，默认不跨会话）；查询/读取产生 t 观察与证据/artifact；大输出/截断/错误明确。
4. 测试：本地 HTTP（必要时 HTTPS self-signed+CA）测试服务器，经代理捕获 Shell/WebFetch/自定义 HTTP 的请求；search/get/blob/隔离/配额/清理/脱敏/禁用捕获等；无外部网络。

D. 自定义工具（command/script/http/shell 声明，P0）
1. Core 管理（v19 表+API）：自定义工具 key/name/description/kind（`command`/`script`/`http`/`shell`）/模板或参数 schema/超时/触发 HTTP 方法/url/headers/body/代理/CA/`deferred`/启用/按角色绑定/默认参数/审计字段；创建、更新、删除、列表、测试运行（不保存也可测）、绑定/启停；`shell` 仅把声明追加到 Shell 工具描述（不单独执行），其余三类可执行。
2. 执行：统一经 ToolBroker（policy/审批/幂等/审计/证据/artifact）；`command`/`script` 使用会话 workdir、资源/超时/输出限制、净化环境、代理/CA；`http` 复用统一 HTTP/网络策略（SSRF/内网/元数据/重定向/大小/超时/凭据掩码/可选录制代理）；**禁止 handler 内再直接调用 Bash/Python 绕过 ToolBroker 的策略/审批/审计**（修正 prtseek 绕过面）。
3. 输入 schema：支持 JSON Schema 参数（`{param}` 模板替换、script stdin JSON/环境变量、http url/header/body 替换）；空 schema 的 command/script 给薄壳；http 必须有合法 schema；参数校验/错误提示；测试运行与正式执行同路径。
4. UI：Tools/Agent 工具管理提供自定义工具最小可用管理（列表/新建/编辑/测试/删除/启停/角色绑定/deferred）；不放假按钮；阶段 4 再像素化。

E. 技能库（SKILL.md/脚本/可见性/使用）
1. 技能格式与加载：支持 `skills/<name>/SKILL.md`（frontmatter：name/description/可选 allowed-tools/mcps）+ `scripts/`/`references/`；保留/兼容 Contest Auto 现有 `skills/manifest.json`/cards（不破坏旧路径；可共存或迁移，文档说明）；至少提供 2 个真实可加载技能（可移植/改写 prtseek `api-recon`/`playwright-cli`，或基于 Cobble cards 新建 CTF 技能；必须去品牌、去 pentest，并登记 provenance）。
2. 按需披露：模型通过 `Skill` 元工具查看/加载可用技能；技能正文/参考只在调用后进入上下文（不是所有技能正文常驻）；`mcps` 门控的 MCP 服务器/工具在 Skill 调用前不可见且不可调用，调用后解锁；所有 Skill/脚本执行仍经 ToolBroker/策略。
3. 可见性/使用：按内建角色绑定可见技能；记录 `skill_usage`（found/miss/调用次数/最近调用）与缺技能；角色/技能 API/UI 可查；`Skill` 调用不计 success evidence（控制类）。
4. 管理：core-owned 技能文件 CRUD（读写/新建/重命名/删除/上传 zip，防 zip slip/路径穿越/大小限制/保留文件约束）；技能库最小页面（树/查看/编辑 SKILL.md/上传/可见性/使用统计/关联 MCP）；不破坏 `check_licenses.sh` 品牌/来源门禁。

F. MCP（stdio/http/sse）
1. Core MCP 配置（v19 表+API/最小页面）：name/transport（stdio|http|sse）/command/args/env 或 url/headers/secret 引用/enabled/按角色可见性/超时/其他白名单；CRUD/测试连接/发现工具/刷新缓存/启停/健康/最近错误；密钥只写/secret 引用/脱敏，不回显/不落日志/事件；角色/工具预览。
2. MCP 客户端：支持 stdio（子进程、净化 env、超时/进程组清理）、Streamable HTTP、SSE；初始化/工具列表/调用/错误分类/超时；连接按会话/run 生命周期管理，结束/取消/重启清理子进程；HTTP MCP 走统一 SSRF/网络策略/代理/CA 配置。
3. 工具命名/可见性/门控：`mcp__<server>__<tool>`；按角色可见；技能 `mcps:` 门控（Skill 调用后解锁）；`deferred`/按需披露（若采用 SearchExtraTools/ExecuteExtraTool 或等价机制，必须同样经 ToolBroker 并防绕过）；工具调用经 ToolBroker（审批按风险/权限、幂等、审计、证据/artifact、t 观察）；工具发现/管理不计 success evidence；MCP 写/破坏性操作默认审批或按规则；工具 schema/annotations 尽量尊重（readOnly/destructive hint）。
4. 测试：本地 stdio MCP 测试服务器（Go/Python fixture）、本地 HTTP/SSE MCP fixture；发现/调用/错误/超时/进程清理/密钥脱敏/角色可见性/技能门控/deferred/审批/审计/证据；无外部网络。

G. WebSearch、浏览器、交互式 PTY
1. WebSearch：注册 `web_search`（ToolBroker/策略/审批按配置/证据）；支持至少一个可配置的真实搜索后端（如 DeepSeek/Responses web_search 或可配置 HTTP 搜索端点；密钥 secret 引用、代理/超时/结果数量/截断/错误）；无配置时明确不可用，不得伪造结果；测试用本地 fake 搜索 HTTP 服务；`System Settings` 可配置/测试。
2. 浏览器：提供至少一条真实可用路径（内置受治理 browser 工具或接入 Playwright/browser MCP + 默认配置/文档）；覆盖打开/导航、读取文本/DOM（或 snapshot）、点击、输入、执行 JS、截图/close 等核心动作；会话隔离、代理/CA、超时、审批风险（写/执行/JS 按配置）、证据/artifact（截图/页面内容）；若 Chromium/Playwright 运行时不存在，工具明确报错并提示安装，不得用 HTTP 假数据冒充浏览器；测试用本地 HTML fixture，环境允许时真实 Playwright，否则测试 gating/错误并在状态文档说明。
3. PTY：实现 `shell_open`/`shell_send`/`shell_read`/`shell_close`/`shell_list` 受治理工具（可基于 norma PTY 或自研）：会话级 PTY、审批（open/send 按风险）、净化环境、代理/CA、空闲/墙钟超时、输出截断/artifact/evidence、会话结束/取消/根 drain 时杀进程组；工具经 ToolBroker，不绕过；测试本地 REPL/脚本（如 python -i/ cat），不依赖真实交互网络。

H. 安全治理（规则/风险/审批/裁判/网络）
1. 策略/审批：在 ToolBroker policy 层实现统一风险分级与规则：按工具/输入（string/regex/优先级）allow|deny|ask、审批超时；内置安全底线（如不可逆破坏、工作区外写、越权设备/目标）；CTF 正常 payload 不误杀（只读分析自动 allow；网络/HTTP 按配置；Shell/PTY/任意脚本/custom command/script/MCP 写/浏览器执行按风险审批或规则）；规则 CRUD/审计（core-owned；System Settings 可管理/最小 UI）。
2. 静态脚本快照（最佳努力，可简化但不能没有）：对 Shell/PTY/自定义 command/script 的审批详情采集命令、heredoc、引用脚本/文件内容、参数摘要；不执行脚本；不完整时明确标记（`incomplete`）；供人工/LLM 裁判查看；不得把脚本原始大文件无限塞入审批/事件（有上限/脱敏）。
3. 可选 LLM 裁判（默认关闭）：规则未命中时可按配置调用独立 profile/model 做 allow/deny/ask 建议（严格 JSON、超时/失败策略明确、超时默认保守或按配置）；密钥/输入脱敏；裁判不计入 Agent 预算/不破坏共享预算语义；记录来源/usage；无配置时完全跳过。
4. 网络/SSRF：统一网络策略（WebFetch/worker curl/自定义 HTTP/MCP HTTP/浏览器/WebSearch/Shell 代理）——默认阻断 loopback/私网/链路本地/元数据/共享地址空间；CTF 本地/内网目标需显式配置允许（如 System Settings/会话/scope 开关）；重定向逐跳校验；代理/CA 一致注入；凭据只写/脱敏。
5. 审批/证据/审计：新工具审批绑定输入 hash、原子决策、过期、拒绝/取消不产生成功证据；审批详情展示风险/规则/脚本快照/来源；所有工具调用/审批/配置变更入哈希链审计；失败/超时/取消明确；不要引入 BFF 独立审批/工具权威。

I. Tier1.5 最小使能页 + 对话体验
1. 新管理面（优先复用/统一现有路由与 BFF 代理；core 为权威；最小可用，阶段 4 再像素/IA 终稿）：
   - **MCP 管理**（沿用/统一现有 `mcp` 路由，或新增 Agent MCP 路由；遵循现有 hash 路由/导航体系）：列表/新建/编辑/删除/测试/发现/健康/启停/角色可见性/工具预览，支持 stdio/http/sse；旧 BFF MCP 配置需迁移/只读兼容/明确标注，不双写。
   - **自定义工具管理**（并入 Tools 页或独立 Agent 工具页）：列表/新建/编辑/测试/删除/启停/角色绑定/deferred；工具种类字段；校验/错误；不放假按钮。
   - **技能库**（新增 `skills` 路由，遵循现有 hash 路由/导航体系）：树/列表、SKILL.md/文件编辑、上传 zip、新建/删除、角色可见性、关联 MCP、使用/miss 统计；修掉“MCP 页不存在”类死链。
   - **系统设置**（新增 Agent 设置页/子页，或并入现有 `settings`；遵循现有路由体系）：流量捕获/监听/CA、WebSearch 后端/密钥、浏览器配置、网络策略/内网允许、审批规则/LLM 裁判、worker/tool 默认项；只暴露真实可写项，写操作审计；不复制 prtseek 死链。
   - **只读审计/日志/用量**（新增 `audit`/`usage` 路由或统一页；遵循现有路由体系）：审计哈希链列表/verify、工具调用/审批/用量只读查询；至少可查当前会话/全局；敏感字段脱敏。
   - 现有 Overview/Tasks/Challenges/Graph/Reports/Evidence/Models/Agents/Settings 页面保留；旧 MCP/Tools 页若与新页重叠，明确统一或标注旧路径，避免双入口/双配置。
2. 对话/工具卡：新工具（worker/流量/自定义/技能/MCP/浏览器/PTY/设备）复用通用工具卡（工具名/输入预览/输出/状态/artifact/evidence/t 观察），对 traffic/browser/websearch/PTY 等增加可读预览（如 URL/命令/查询/截图链接/文件路径）；审批卡显示风险/规则/脚本快照/来源（至少摘要）。
3. 事件/API：新增事件类型（如 `tool.*` 既有可复用；如需 `browser.*`/`mcp.*`/`traffic.*`/`policy.*` 等按需）在 `server.go`/`agent-api.ts`/`AgentChatView.buildTranscript`/`zh.ts`/`agent-chat.css` 增量接入；新管理 API 走 core + BFF 同源代理（`/api/v1/agent/**` 自动代理；确保 BFF 路由/测试覆盖）；错误码/中文/data-testid/i18n 门禁。
4. 品牌/视觉延续 Cobble（石墨+信号黄/青，无 PRTS/第三方素材）；阶段 3 不要求完整像素/移动端/登录认证（阶段 4）。

J. 测试、门禁、文档与合规
1. 确定性单元/集成测试（无外部网络；可本地 HTTP/HTTPS/MCP/PTY fixture；fake provider `FAKE_PLAN`/`NO_TOOLS` 复用；真实依赖缺失明确 skip）：
   - 工具注册/角色可见性/执行二次校验；策略规则/风险/审批/超时/拒绝/脚本快照/可选裁判；控制/轮询不计成功证据、真实工具生成 t 观察、失败/拒绝不产生 t。
   - worker 22 工具（fixture 文件/本地 HTTP；python_script 超时一致；curl body；大输出/artifact/超时/路径/资源）；设备/Frida/JADX 契约/适配（真实依赖缺失 skip/错误）。
   - 流量：捕获/traffic_search/get/blob/隔离/配额/清理/脱敏/CA/代理/禁用；自定义工具 4 类/CRUD/测试/绑定/审批/无绕过；技能加载/正文按需/脚本/zip/路径/可见性/MCP 门控/usage；MCP 三传输/发现/调用/错误/超时/清理/密钥/可见性/门控/deferred；WebSearch/浏览器/PTY 本地 fixture 与 gating；SSRF/网络/密钥/审计/证据。
   - v18→v19 迁移与旧数据兼容；阶段 1–2 全部测试与阶段 1/2 Playwright 回归；Contest Auto `m0_test.sh`/既有回归。
2. 端到端/Playwright（fake provider）：在 UI 中用自定义工具/worker/流量/技能/MCP/PTY/浏览器（按环境可用性）完成一次多工具 CTF 流程 + 审批/拒绝 + 查看工具卡/证据/审计；配置管理页 CRUD 可用；无 pageerror/失败 API/死链；敏感字段脱敏；阶段 4 再做全量视觉/移动端/认证。
3. 门禁：`tools/bin/go vet ./...`、`tools/bin/go test -count=1 ./...`、`./start.sh build`（bash+zsh）、`./start.sh status`、control-plane pytest/mypy（若改 BFF）、前端 typecheck/vitest/build、`bash scripts/check_i18n.sh`、`bash scripts/check_licenses.sh`（bash+zsh）、`scripts/m0_test.sh`/既有回归、阶段 1/2 Playwright；全部真实输出；环境限制逐项说明。
4. 文档/合规：`docs/prtseek-replication/status/phase-3.md`（实现/部分/未实现、schema v19/API/事件/工具矩阵、策略/审批/网络/隔离/证据语义、测试真实结果、安全/合规、偏差、阶段 4 交接）；更新 `docs/licensing/provenance.md`（prtseek 流量/拦截/自定义/技能/MCP 等移植文件与修改）、`README.md`、`AGENTS.md`、`docs/README.md`、`docs/decisions/README.md`；新增 ADR-0036。
5. Git：从 `feat/prtseek-phase2` 切 `feat/prtseek-phase3`；小步提交，不 push/不改远端；保留未跟踪 `route-audit.md`；不提交 `var/`、构建产物、凭据、第三方截图/品牌素材；结束前 `git status --porcelain` 核对。

四、优先级（如单轮时间受限；不得跳过硬门）
- 必须优先：schema v19/工具注册+角色可见性/策略审批框架 → worker 22 工具 → 流量录制+traffic_* → 自定义工具（4 类+测试）→ 技能（SKILL.md/Skill/门控/可见性/上传）→ MCP（三传输+发现/调用+技能门控）→ WebSearch/PTY → 安全治理（规则/风险/审批/SSRF/密钥）→ 最小管理页（MCP/自定义工具/技能/系统设置/只读审计）→ 确定性测试/Playwright/状态报告。
- 次优先：浏览器/Playwright、设备/Frida/JADX 全量动作、静态脚本快照深度解析、可选 LLM 裁判、deferred/按需披露深度、流量独立页面、复杂 UI 细节；未完成项必须写入 `phase-3.md` 并保留可用部分，不得假实现。
- 不可跳过：core 单写者、ToolBroker 统一（无内层/旁路）、工具证据/控制轮询分类、审批/审计/密钥/路径/SSRF、角色授权、阶段 1–2 研究/派发/outcome 不回归、AGPL 来源/品牌合规、测试真实输出。

五、本轮明确不做（Non-Goals）
- 阶段 4：全量像素级 UX/移动端、Agents 深度编辑器/角色编辑写接口、Agent profile CRUD、Workspace 页、Contest Import/题库、Login/Setup/Basic Auth/改密、主题/开机/更新、既有页面像素级重做、品牌/条款终稿。
- 阶段 5：BFF ModelProfile 自动桥接/模型池/故障转移/熔断/重试策略/前缀缓存/Flash 适配/自动 ZIP 与归档恢复/compaction 长程测试/真实模型 4h 基准/完整 CI/发布。
- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、通知、调度、个人后台、Repeater/ScopeSentry；`research_guide`/`noa`；DSH 作为内核；fork prtseek；品牌/PRTS/须知/第三方截图复制。
- 不得把新工具做成仅 API 无 UI、仅 UI 假数据或仅测试替身；不得把 MCP/自定义/技能/流量配置再写一份到 BFF 形成双权威；不得用“禁用/隐藏”替代后端授权。

六、完成定义（DoD）与验收
- 全题型工具可用：Agent 在工作台可调用 worker 22 工具、流量 search/get/blob、自定义 command/script/http/shell 声明、Skill（按需加载/脚本/门控 MCP）、MCP（stdio/http/sse）、WebSearch、PTY、浏览器（环境可用时）、设备/Frida/JADX（按依赖/契约）；全部经 ToolBroker，有 ToolRun/事件/审计/证据/t 观察；控制/轮询不被误计成功证据。
- 流量：可开启捕获并记录 Shell/WebFetch/自定义 HTTP/浏览器流量；traffic 工具能检索/读取/分段；会话/root 隔离、配额/清理/脱敏/CA/代理生效；关闭后不捕获。
- 安全：规则/风险/审批/超时/脚本快照/可选裁判可用；WebFetch/curl/自定义 HTTP/MCP HTTP/浏览器/WebSearch/Shell 的网络与 SSRF 策略一致；密钥只写/脱敏；所有高风险操作可审批/拒绝且不绕过；审计哈希链可 verify；无 BFF 独立工具/配置权威。
- 管理面：MCP/自定义工具/技能/系统设置/只读审计页最小可用，数据准确、无死链/假按钮；现有页面保留；中文/data-testid/i18n 通过；阶段 1–2 对话/研究/派发/outcome/WriteUP 回归通过。
- 测试/门禁真实通过；`phase-3.md` 完整；来源/品牌/AGPL 合规；Git 干净可审计。

七、交付后的交接
- 本轮只交付阶段 3。完成后把 `docs/prtseek-replication/status/phase-3.md`、主要 diff/文件、schema v19/API/事件/工具矩阵、测试命令与结果、未完成项/偏差、阶段 4 接入点（页面/导航/Agents/LLM/Tools/Skills/Workspace/Contest Import/Settings/Login/主题/更新，及阶段 4 可复用的管理 API）整理在最终答复中。
- 阶段 4 提示词将在本轮交付后另行生成（像素级 UX + 管理面 + 认证 + 品牌/条款合规）；本阶段只留扩展点，不提前实现阶段 4。
```
