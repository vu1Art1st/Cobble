# 阶段 4 完成报告（P4 / M4）

> 日期：2026-12-20（Asia/Shanghai）  
> 分支：`feat/prtseek-phase4`（基于 `feat/prtseek-phase3`）  
> 范围：Cobble × prtseek 复刻的**阶段 4**：像素级 UX/统一 IA、BFF 认证与网关、Agents 深度编辑器（core 角色写接口/版本/可见性）、Workspace、Contest Import/题库、主题/开机/更新、旧 BFF MCP 迁移与兼容分区、品牌/条款合规、视觉/移动端/认证回归。未提前实现阶段 5。  
> 相关决策：[ADR-0037](../../decisions/0037-phase4-auth-ia-role-versions-workspace-library.md)（扩展 ADR-0034/0035/0036）；来源登记见 [`docs/licensing/provenance.md`](../../licensing/provenance.md) 阶段 4 表；条款见 [`docs/legal/TERMS_OF_USE.md`](../../legal/TERMS_OF_USE.md)。

---

## 1. 阶段结论（TL;DR）

- **认证/网关已真实落地且默认启用**：BFF 新增用户/会话/限速/Basic Auth 迁移（`0032_auth.sql`），首次 `setup → 登录`；密码 stdlib scrypt 加盐；不透明会话令牌仅存哈希、HttpOnly/SameSite=Lax Cookie（HTTPS 时 Secure）、空闲/绝对 TTL、登出/改密撤销旧会话；写请求 Origin + CSRF；登录失败统一文案与 5 次/15 分钟（IP 30 次）限速；可选 HTTP Basic Auth 覆盖静态与 API；所有 `/api/**`（含 core Agent 代理与 SSE）默认受保护，白名单最小化；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发开关（启动 WARN）。未引入 JWT/localStorage token/CORS 通配缺陷。
- **统一 IA/视觉**：导航收敛为 工作（概览/对话/任务/题目/题库取题/图谱/报告/证据/工作区）、能力（工具/技能/MCP/模型/Agents）、系统（设置/审计）；`tools` 合并 Agent 工具与旧任务兼容分区，`settings` 统一分组，`agent-tools`/`agent-settings` 保留深链别名，`agents` 改为 core 四角色编辑器，旧 BFF AgentProfile 降级到隐藏 `legacy-agents`；graphite/信号黄/青浅深令牌、1–2px 圆角、无阴影、64/264/250/896 布局、Cobble 自有 2s 开机动画（可跳过/reduced-motion 600ms/登录登出重播、SPA 不重播）、构建 ID 更新提示、1440/1024/390 响应式与 44px/16px/safe-area/减少动效。
- **Agents 深度编辑 + core 角色写接口**：schema v20 新增追加式 `agent_role_versions`；`PUT/PATCH /api/v1/agent/roles/{key}` 字段校验、版本同事务追加、哈希链审计；版本列表/查看/恢复、恢复内置默认、有效提示词预览（固定方法卡/证据优先级/协作/研究协议由 runtime 追加，不可覆盖）；可见性勾选只更新既有 MCP/技能/自定义工具绑定并审计；角色修改下一 run 生效（运行中不热改）；前端角色卡 + Sheet 编辑器 + 预览 + LCS diff + 加载/恢复/未保存提示。
- **Workspace 与 Contest Import**：core 受治理文件 API（会话 `workspace` 读写、`uploads`/`artifacts` 只读、全局 `var/data/workspace` 读写）含根限制/符号链接拒绝/大小上限/二进制/截断/删除确认/审计；core-owned 题库（`agent_library_challenges` + `var/data/library/<id>/files`）支持 multipart / 题包 JSON 导入、列表/搜索/删除/材料预览、附加到会话 uploads；Composer 提供题库选择、题面入草稿、附件排队（不自动发送）、草稿 localStorage 持久化、切换会话清队列。
- **旧 BFF 统一与迁移**：旧 MCP 数据幂等迁移命令 `cobble.legacy_mcp_migrate`（默认 dry-run；`--apply`；missing-secret/传输失败清单；report 不含 secret 值；`--rollback-report` 仅删本次创建）；旧 BFF MCP/AgentProfile API 保留兼容并加 `Deprecation`/`Sunset`/`Warning` 响应头；旧 BFF 工具在工具页“旧任务工具（兼容）”分区；Models 页如实说明 BFF ModelProfile 与 core Agent 模型两套配置（桥接留阶段 5）。
- **测试真实通过**：Go `vet`/全量 `test`、worker pytest 8 + compileall、控制面 pytest/mypy、前端 tsc/70 vitest/build、i18n、licenses（bash+zsh）、`start.sh build`（bash+zsh）/`status`、`m0_test.sh`；新增 `frontend/playwright-agent-phase4.mjs` 使用真实认证，23 项检查全绿、26 张截图、无 pageerror/失败 API；阶段 1/2/3 Playwright 回归全绿（显式 `COBBLE_AUTH_DISABLED=1` 测试配置）。
- **明确未完成/偏差**：prtseek 实机参考截图未生成（参考仓库无依赖/构建产物，环境限制）；`/btw`、会话置顶/删除 UI、提示词变量/收尾/触发器、Contest 浏览器书签/CTFd 抓取、自动 ZIP、ModelProfile↔core Agent 桥接/模型池/重试等留阶段 5；法务/负责人条款签核 **pending**；Basic Auth 仅由 pytest 覆盖（Playwright 避免自锁）；旧 BFF MCP 写 API 仍保留兼容（不用于新流程，带弃用头）。详见 §7。

---

## 2. 实现清单（已实现 / 部分 / 未实现）

### A. 信息架构、路由与导航（IA）

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 统一入口与路由 | 已实现 | `frontend/src/lib/workbench-types.ts` Route 扩展：`contest-import`、`workspace`、`legacy-agents`、`login`、`setup`，`chat` 别名映射 `conversations`；`frontend/src/App.tsx` 路由表/守卫；`WorkbenchShell.tsx` 导航分组 |
| 工具入口合并 | 已实现 | `ToolsHubView.tsx`：Agent 工具（`AgentToolsView` 嵌入：自定义/目录） + “旧任务工具（兼容）”（旧 `ToolsView` 嵌入，BFF ToolBroker/旧 MCP 评审执行），`tools` 默认入口；`agent-tools` 为隐藏深链别名（`page-agent-tools` testid 保留）；不双写 |
| 设置统一 | 已实现 | `SettingsView.tsx` 重构为分组：通用/外观/快捷键/认证与账号/Basic Auth/Agent 设置（嵌入 `AgentSettingsView`）/工作区设置（原 retention/refused/capabilities 能力保留）/关于与源码许可/能力说明；`agent-settings` 为隐藏深链别名并定位 Agent 分组（`page-agent-settings` 保留） |
| Agents 路由/旧 BFF | 已实现 | `agents` → `RolesView`（core 4 角色）；旧 `AgentsView` 移入隐藏 `legacy-agents`（设置/角色页链接进入，标注旧任务/报告链路） |
| MCP/Models/Skills/Audit | 已实现 | `mcp` 维持 core 权威页；`models` 增加两套配置说明；`skills`/`audit` 保留；旧页面（overview/tasks/challenges/graph/reports/evidence）全部保留并共享主题/响应式 |
| 无死链/重复入口 | 已实现 | 16 个导航路由在 Playwright 中逐个渲染检查；`pageErrors=[]`、`failingResponses=[]` |

### B. 视觉系统、主题、品牌、开机/更新

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 设计令牌 | 已实现 | `frontend/src/styles/theme.css` 自写浅/深令牌（--bg/--surface/--fg/--muted/--border/--primary 信号黄/--ring 青/--danger/--ok 等）、1–2px 圆角、无阴影、mono 标签、网格背景；`globals.css`/`agent-chat.css` 颜色统一改为令牌变量 |
| 壳层布局 | 已实现 | 64px 顶栏、264px 侧栏、250px 会话列、`max-w-4xl` 896px 转录、四栏/条件 rail（继承阶段 2）；Playwright 断言：topbar 64、sidebar 264、session 250、transcriptInner 896 |
| 浅/深/系统主题 | 已实现 | `src/lib/theme.ts`（light/dark/system + 持久化 + 系统主题监听）；`index.html` 首屏防闪脚本；Playwright 在设置页切 dark/light 并校验 `html.dark` |
| 聊天表面一致性 | 已实现 | 会话列/主区/转录/Composer/textarea 统一 `var(--agent-card)`；Playwright 计算样式：浅色均 `rgb(248,249,246)`、深色均 `rgb(20,29,32)` |
| Cobble 开机动画 | 已实现 | `BootSplash.tsx`：2s、Esc/点击跳过、reduced-motion 600ms、硬加载/登录成功/登出重播、SPA 路由不重播；Cobble 自有几何标记，无 PRTS 元素 |
| 更新提示 | 已实现 | BFF `auth/status` 返回 `version`/`build_id`（`COBBLE_BUILD_ID` 或前端 dist index 元数据哈希）；前端 30s/focus/visibility 比对并显示横幅；刷新加载新版（草稿 localStorage 保留）；不实现自动更新 |
| 关于/源码/许可/条款 | 已实现 | `SettingsView` 关于分区 + `LegalDialog`（`/api/v1/legal/terms`、`/manifest` 读取 `TERMS_OF_USE.md`、LICENSE、NOTICE、THIRD_PARTY_NOTICES、provenance、品牌规则）；登录/初始化也展示条款与源码入口 |
| 响应式/可访问性 | 已实现 | 1440/1024/390 无横向溢出断言；移动端侧栏抽屉、会话列/rail 下移、控件/输入 16px、发送按钮 44px、safe-area；focus-visible/reduced-motion/aria；`WorkbenchShell` 顶栏页面标题与账号菜单 |
| 视觉回归 | 部分（环境限制） | `var/evidence/frontend/playwright-agent-phase4/` 26 张实机截图 + 计算样式/布局断言；未生成 prtseek 实机参考截图（`var/ref/prtseek/web` 无 `node_modules`/`.next`，不下载/不分发第三方素材），内部说明见 `var/evidence/prtseek-reference/NOTE.md`（忽略目录） |

### C. 对话工作台补齐

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 既有对话/研究/派发/outcome/工具/审批/子 Agent rail/文件弹窗 | 已保留/打磨 | 阶段 1–3 构建器与事件流保持不变并回归通过；`theme.css` 统一表面/令牌；`agent-chat.css` 颜色令牌化；子 Agent rail 保留 |
| Composer 题库选择 | 已实现 | `agent-library-button` 打开题库选择器，按题目追加题面到草稿并排队附件；已有会话选择时立即 attach，草稿在发送时 attach；不自动发送；`agent-library-chip-*`、清空与错误处理 |
| 附件/Drag-drop/芯片 | 已保留 | 既有上传/拖拽/芯片；失败保留输入/附件（send catch 不清空）；新增题库附件与本地附件合并发送 |
| 草稿持久化与刷新恢复 | 已实现 | `cobble.composer.draft.<session|draft>`；切换会话先恢复对应草稿，避免串写；Playwright 输入草稿→reload→恢复 |
| 发送快捷键可配置 | 已实现 | `lib/prefs.ts` Enter/Shift+Enter 与 Ctrl/⌘+Enter；设置页可切换并持久化，聊天页即时监听；IME 误发保护保留 |
| 停止/打断/审批详情/错误折叠/Markdown/表格/代码块/截图 artifact | 已保留 | 阶段 1–3 能力；发送按钮 title/aria 在运行中为“打断当前回复并发送”；错误统一 code→中文 + 技术详情折叠（`ErrorNotice`） |
| `/btw` 旁路提问、会话置顶/删除 UI | 未实现（阶段 5） | 未放空壳/假按钮；会话删除的后端清理能力已在 core（`DeleteSession` 清理目录），仅 UI 未加；记录于 §7/§8 |
| 移动端/键盘/复制等细节 | 部分 | 关键移动端/无溢出/控件尺寸已断言；完整 03a 逐项像素打磨（如全部键盘快捷键、更多动画）未逐条实现，记录偏差 |

### D. Agents 深度编辑器 + 角色编辑写接口

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 角色写接口/校验 | 已实现 | `internal/agent/phase4_roles.go`：`PUT/PATCH /api/v1/agent/roles/{key}`；仅 4 内置 key、key 不可变；name 1–80、description≤600、prompt≤64KiB UTF-8、run_seconds 60..86400、max_turns 1..2000、默认模型 profile 校验、enabled；角色行 + 版本同事务 |
| 版本历史/恢复/默认 | 已实现 | `agent_v20.go` `agent_role_versions`（append-only）；`GET versions`、`GET version`、`POST version/restore`、`POST restore-default`；恢复/默认都以新版本追加；`GET /roles` 扩展 prompt/version/内置默认元数据 |
| 提示词预览 | 已实现 | `POST /roles/{key}/prompt/preview`：返回有效提示词（候选 DB 提示词 + runtime 固定追加的方法卡/证据优先级/协作/研究协议 + 示例会话路径）；`variables_supported=false`；不修改数据库 |
| 写入/恢复审计 | 已实现 | `role.updated`/`role.restored`/`role.default_restored`/`role.visibility_changed` 入 hash-chain 审计，仅记录字段名/长度/prompt SHA-256/note；`/audit/verify` 通过；Go 测试覆盖 |
| 角色修改生效时机 | 已实现并文档化 | run 启动时 `roleFor` 读取角色；运行中的 run 不热改；角色页/状态报告明示 |
| 可见性 | 已实现 | `GET/POST /roles/{key}/visibility`：MCP/技能/自定义工具勾选即保存到既有绑定表；内置/worker 工具矩阵只读派生；最后一个允许角色不可移除；`hidden` 技能显示为不可勾选 |
| Agents 页面 | 已实现 | `RolesView.tsx`：4 张角色卡（search/key/name/desc/version/预算/模型/启停/默认）、Sheet 三 Tab（配置与提示词/可见性/版本历史）、预览、保存版本+备注、版本查看/LCS diff/加载到编辑器/恢复版本/恢复默认、未保存离开确认（beforeunload + close confirm）、错误/Toast |
| 旧 BFF AgentProfile | 已实现降级 | `legacy-agents` 隐藏路由 + 设置/角色页链接 + 明确标注；旧 API/数据保留供旧任务/报告；不与 core 4 角色混淆 |

### E. Workspace

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| core 文件 API | 已实现 | `internal/agent/phase4_workspace.go`：会话 list/read/write/mkdir/rename/delete/upload/download；`root=workspace|uploads|artifacts`；全局 `/api/v1/agent/workspace`（`root=global`）；`POST /sessions/{id}/uploads/from-library` |
| 安全边界 | 已实现 | 仅相对路径；拒绝 `..`/绝对/反斜杠/NUL/`.research`/`.git`/`.ssh`/`.cobble`；任何组件为 symlink 即拒绝（含 `EvalSymlinks` 根校验）；单文件 16MiB/总量 32MiB/20 文件；文本读写 1MiB；二进制不返回内容；大文件 truncated；非空目录删除需 `recursive=1`；只读根写入 403；DB/traffic/secrets/其他会话/transcript 不在根内不可达；所有变更审计 |
| 页面 | 已实现 | `WorkspaceView.tsx`：会话/全局范围、会话选择、根选择、面包屑/上级、新建目录、上传、文本预览/编辑保存、重命名、删除确认（区分目录递归）、下载、只读/二进制/截断/符号链接提示、空/加载/错误 |
| 互通 | 已实现 | Composer 文件弹窗仍走会话 files API；题库 attach 进入 uploads；Playwright 覆盖会话 CRUD + 全局范围切换；Go 测试覆盖路径穿越/符号链接/跨会话/只读/大小/二进制/删除/上传/审计 |

### F. Contest Import / 题库

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| core-owned 题库 | 已实现 | `internal/agent/phase4_library.go` + `agent_library_challenges`；`GET /library?q=`、`POST /library/import`（multipart 或 JSON/bundle base64，≤32 文件/≤64MiB）、`GET /library/{id}`、`DELETE`（同时删目录）、`GET /library/{id}/files/{name}`（inline/download）；导入/删除/附加审计；拒绝路径分隔符/保留名/重复名 |
| 语义关系 | 已实现并文档化 | 题库=材料/草稿来源（core 权威）；题目页=比赛题/flag/提交账本；不双写；页面明示 |
| 前端页面 | 已实现 | `ContestImportView.tsx`：本地题面/文件/题包 JSON 导入、列表/搜索/删除确认、详情/材料预览/下载、目标会话选择、“加入对话草稿”；支持核心材料与标签 |
| Composer 联动 | 已实现 | 题库选择器 + 草稿桥（`chat-draft-bridge.ts`）；加入草稿不自动发送；已有会话立即 attach；草稿发送时 attach 并作为消息附件；切换会话清空队列；Playwright 覆盖导入→加入草稿→发送→附件进入 uploads/转录 |
| 书签/CTFd 抓取 | 未实现（阶段 5 边界） | 页面与文档明示；未做空壳，替代流程为本地题面/题包导入 |

### G. 认证、条款、安全网关

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| 认证后端/迁移 | 已实现 | `0032_auth.sql`（auth_users/auth_sessions/auth_login_attempts/auth_gateway_config，可回滚）；`cobble/storage/auth.py`、`cobble/auth/passwords.py`、`cobble/auth/service.py`；密码≥8/强度/常见口令拒绝；用户名默认 admin（`COBBLE_AUTH_USERNAME`）；未知用户等价 scrypt 消耗 |
| 端点 | 已实现 | `GET /auth/status`、`POST /auth/init`（仅未初始化、BEGIN IMMEDIATE 竞态防护、409、要求条款同意）、`POST /auth/login`、`POST /auth/logout`、`POST /auth/change-password`、`GET /auth/sessions`、`DELETE /auth/sessions/{id}`、`GET/PUT /auth/basic`、`GET /legal/terms`、`GET /legal/manifest` |
| 会话安全 | 已实现 | 随机 32 字节 token 仅存 SHA-256；HttpOnly/SameSite=Lax/Secure(HTTPS)；空闲 12h/绝对 7d；登出撤销；改密撤销全部旧会话并为当前请求发新会话；会话 TTL 单元测试 |
| 网关/CSRF/限速/头 | 已实现 | `cobble/auth/middleware.py` 保护 `/api/**`（含 `/api/v1/agent/**` SSE）；白名单仅 health/auth(status/init/login/logout)/legal；写请求 Origin 同源 + CSRF；限速 5 次/15 分钟、IP 30 次；安全头 CSP/XFO/Referrer/Permissions/COOP/No-store；无 CORS |
| Basic Auth 可选网关 | 已实现 | 覆盖静态与 API 401 质询；启用后所有路径需 Basic；与会话叠加，写仍需 CSRF；关闭后恢复；pytest 覆盖未认证/认证/关闭/弱密码/CSRF；Playwright 未启用（避免自锁，UI 有提示） |
| 前端登录/初始化/改密/登出 | 已实现 | `AuthView.tsx` 双栏 Cobble 身份卡（登录/初始化/条款弹窗/源码入口/错误统一/加载）；`auth.ts` 全局 fetch 包装（CSRF、401 回登录事件）；设置内改密 Dialog、会话列表/撤销、登出、Basic Auth 卡片、认证禁用提示；已登录访问 login/setup 回对话 |
| `COBBLE_AUTH_DISABLED=1` | 已实现（仅显式） | 默认启用；仅显式 env 才禁用并启动 WARN；控制面旧测试用 autouse fixture 显式设置；阶段 4 新 Playwright 要求真实认证（env 置位则 SKIP） |
| 条款/品牌/合规 | 已实现（法务 pending） | `docs/legal/TERMS_OF_USE.md` 工程定稿（2026-12-phase4；授权 CTF/合法研究、禁止未授权、AGPL 源码/第三方、责任限制、隐私/本地数据；**PENDING 待法务/负责人签核**）；`BRAND_AND_ASSETS.md` 复核；`provenance.md` 阶段 4 表；`check_licenses.sh` 增加 final terms 检查；未引入 PRTS/PRTSEEK/第三方截图/原须知 |

### H. LLM/Models、Tools/MCP/Skills、Settings 像素化 + 旧 BFF 统一/迁移

| 项 | 状态 | 说明 / 证据 |
|---|---|---|
| Models 页 | 已实现/保留 | 现有 profile 编辑/测试/发现/健康/默认/分层解析/覆盖保留；新增 `models-two-stacks` 明确 BFF ModelProfile 与 core Agent 模型两套现状；阶段 5 桥接不做、不造假入口；无默认模型时前端本地显示 `model.default_missing` 状态而不发失败请求 |
| Tools/MCP/Skills | 已实现 | 工具页合并 Agent/旧任务兼容分区；MCP 仅 core 权威页；Skills 与自定义工具保留阶段 3 功能；页面套用新令牌/主题；关键 data-testid 保留 |
| 旧 BFF MCP 迁移 | 已实现 | `control-plane/src/cobble/legacy_mcp_migrate.py` + `tests/test_legacy_mcp_migrate.py`：只读读取旧 `configuration_resources(kind=mcp_server)`；stdio command→command+args；http/sse URL/timeout/enabled；env/headers secret 引用→`secret:<name>`；名称规范化/冲突后缀；默认 dry-run；幂等 skip；missing_secret/unsupported_transport 失败清单；report 不含 secret 值/名称；`--rollback-report --apply` 仅删本次创建；不写明文到日志/事件 |
| 旧 BFF MCP/AgentProfile API | 已实现兼容标注 | 保留旧路由供旧任务/报告；中间件加 `Deprecation: true`、`Sunset: Wed, 30 Jun 2027 00:00:00 GMT`、`Warning: 299`；旧 API 写端点仍在（兼容，不用于新 UI/新流程，最终移除阶段 5）；MCP 页面不再写入旧配置 |
| 旧 BFF 工具 API/IA | 已实现分区 | 旧 ToolBroker/工具定义/MCP 评审执行在工具页“旧任务工具（兼容）”，明确不双写；旧任务/报告依赖保留 |
| Settings 统一 | 已实现 | 单一 `settings` 入口分组；旧 `agent-settings` 深链定位 Agent 分组；仅展示真实可写字段（工作区 retention 写操作仍走原 API/修订/幂等键）；theme/send-key/认证/Basic/关于入口 |

### I. 测试、门禁、文档与合规

见 §4–§6 与 §9；状态文档（本文）、ADR-0037、provenance、TERMS_OF_USE、BRAND、README、AGENTS、docs/README、decisions/README、ARCHITECTURE_REALIGNMENT 已更新。

---

## 3. Schema / API / 事件 / 路由摘要

### 3.1 Schema v20（core，增量）

- `internal/blackboard/agent_v20.go`：新增 `agent_role_versions`（`role_key, version` 唯一；name/description/system_prompt/run_seconds/max_turns/default_model_profile_id/enabled/note/source/created_at）与 `agent_library_challenges`（id/title/description/source/category/flag_format/tags_json/files_json/created_at/updated_at）；`currentSchemaVersion="20"`；`migrateV20()` 在 v19 后执行，为 4 角色 seed 版本 1（已有版本则不重复）；旧 v17–v19 自动升级；回滚需备份 `var/data/cobble.db`，旧版本忽略新表（ADR-0037）。
- 文件存储：题库材料 `var/data/library/<id>/files/`（core 受治理 API，不暴露给 workspace）。

### 3.2 Core API（新增/扩展；BFF `/api/v1/agent/**` 同源代理）

- 角色：`GET /agent/roles`（扩展 `system_prompt`/`version`/`default_*`/`is_default`/`created_at`/`updated_at`）；`PUT|PATCH /agent/roles/{key}`；`GET /agent/roles/{key}/versions`；`GET /agent/roles/{key}/versions/{v}`；`POST /agent/roles/{key}/versions/{v}/restore`；`POST /agent/roles/{key}/restore-default`；`POST /agent/roles/{key}/prompt/preview`；`GET|POST /agent/roles/{key}/visibility`。
- Workspace：`GET|DELETE /agent/sessions/{id}/workspace`；`GET|PUT /agent/sessions/{id}/workspace/file`；`POST .../mkdir`、`POST .../rename`、`POST .../upload`；`GET .../download`；全局对称 `/agent/workspace*`（`root=global`）；`POST /agent/sessions/{id}/uploads/from-library`。
- 题库：`GET /agent/library?q=`；`POST /agent/library/import`；`GET|DELETE /agent/library/{id}`；`GET /agent/library/{id}/files/{name}`。
- 审计：上述写操作入既有 `agent_audit` 哈希链；`/audit/verify` 通过。
- 健康：`GET /agent/health`、`GET /agent/settings` 的 `schema_version` 更新为 `"20"`。

### 3.3 BFF 认证/网关（control-plane）

- 迁移 `0032_auth.sql` + `0032_auth.down.sql`：`auth_users`、`auth_sessions`、`auth_login_attempts`、`auth_gateway_config`。
- 路由：`/api/v1/auth/{status,init,login,logout,change-password,sessions,sessions/{id},basic}`；公开只读 `/api/v1/legal/{terms,manifest}`。
- 中间件：Basic Auth → Origin 同源 → 会话解析（白名单除外）→ CSRF（写请求）→ 旧 BFF API 弃用头 → 安全响应头；`create_app` 中在错误处理之前安装网关。
- 配置 env：`COBBLE_AUTH_DISABLED`（仅显式）、`COBBLE_AUTH_USERNAME`、`COBBLE_AUTH_IDLE_SECONDS`、`COBBLE_AUTH_ABSOLUTE_SECONDS`、`COBBLE_AUTH_MAX_FAILURES`、`COBBLE_AUTH_FAILURE_WINDOW_SECONDS`、`COBBLE_AUTH_MAX_IP_FAILURES`、`COBBLE_VERSION`、`COBBLE_BUILD_ID`、`COBBLE_SOURCE_URL`。
- 前端路由：`#overview`（默认对话 `#conversations`，`#chat` 别名）、`#tasks`、`#challenges`、`#contest-import`、`#graph`、`#reports`、`#evidence`、`#workspace`、`#tools`、`#skills`、`#mcp`、`#models`、`#agents`、`#settings`、`#audit`；隐藏/兼容：`#legacy-agents`、`#agent-tools`、`#agent-settings`；认证：`#login`/`#setup`（未登录渲染，不显示主侧栏）；`#login`/`#setup` 已登录时回对话。

### 3.4 事件/前端增量

- 复用既有 core 事件；新增库选题相关无新事件（前端桥接 localStorage + 自定义事件）。
- 前端新增 `lib/auth.ts`、`lib/theme.ts`、`lib/prefs.ts`、`lib/diff.ts`、`lib/chat-draft-bridge.ts`；组件 `BootSplash`、`LegalDialog`、`AuthView`、`RolesView`、`WorkspaceView`、`ContestImportView`、`ToolsHubView`、`LegacyAgentsView`；`SettingsView` 统一重构；`AgentChatView` 题目库/草稿/快捷键/切会话清理 + 新会话自动选择竞态修复。
- 既有 `data-testid`（phase 1–3 Playwright 使用）保留；新关键控件有 `data-testid`。

---

## 4. 测试命令与真实结果（2026-12-20）

> 环境：`/home/kali/Desktop/Cobble`，`feat/prtseek-phase4`；离线工具链；Chromium `/usr/bin/chromium`；日志留存 `var/evidence/frontend/`（忽略）。

| 命令 | 结果 |
|---|---|
| `tools/bin/go vet ./...` | exit 0 |
| `tools/bin/go test -count=1 ./...` | 全部包 ok（`internal/agent` 42.6s、`internal/blackboard` 22.3s；含 `TestPhase4*`、`TestMigrateV19ToV20*`；日志 `var/evidence/frontend/gate-go.log`） |
| `python3 -m pytest -q worker/tests` | 8 passed（未改 worker；回归） |
| `tools/bin/python -m compileall -q worker` | exit 0 |
| `cd control-plane && .venv/bin/python -m pytest -q` | 全部通过（401 项；新 `test_auth.py` 11 项、`test_legacy_mcp_migrate.py` 6 项；旧测试由 autouse 显式设置 `COBBLE_AUTH_DISABLED=1`；日志 `gate-control-plane.log`） |
| `cd control-plane && .venv/bin/python -m mypy` | `Success: no issues found in 174 source files` |
| `cd frontend && node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | exit 0 |
| `cd frontend && node node_modules/vitest/vitest.mjs run` | 14 files / 70 tests passed（既有断言） |
| `cd frontend && node node_modules/vite/bin/vite.js build` | exit 0，产出 `frontend/dist/`（chunk >500kB 警告，既有） |
| `bash scripts/check_i18n.sh` | `i18n gate: OK` |
| `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（两者 exit 0；阶段 4 增加 final terms 检查后复跑通过） |
| `bash ./start.sh build` / `zsh ./start.sh build` | exit 0（两者，产出 `bin/cobble`） |
| `bash ./start.sh status` / `zsh ./start.sh status` | exit 0；两者输出一致（心跳秒数因运行间隔 1s 差异，既有） |
| `bash scripts/m0_test.sh` | `M0_OK`（日志 `gate-start-m0.log`） |
| 全新认证库 + `COBBLE_AGENT_ENABLE_FAKE=1` 启动 `./start.sh workbench --no-build --port 18766`（`COBBLE_STORAGE_DATA_ROOT/SQLITE_PATH`、`COBBLE_DB`、会话/工作区/题库/skills 均在 `var/pw4*`） + `CHROME_PATH=/usr/bin/chromium node frontend/playwright-agent-phase4.mjs` | `ok: true`；checks: authSetupLogin/gatewayProtection/legalSourceEntry/themeAndShortcuts/chatFlow/refreshAndDraftPersistence/roleEditorSavePreview/roleVersionsDiff/roleRestoreDefault/workspaceCrud/workspaceGlobalScope/libraryImportList/libraryQueuedToDraft/libraryDraftSend/pagesRendered/legacyAgentsReachable/noOverflow1024/noOverflow390/mobileDrawer/passwordChanged/logout/loginWithNewPassword/sessionPersisted；`pageErrors=[]`、`failingResponses=[]`；26 张截图（`var/evidence/frontend/playwright-agent-phase4/`）；日志 `var/evidence/frontend/pw4-final.log`（另有前次通过日志 `pw4-last.log`） |
| 同启动改为 `COBBLE_AUTH_DISABLED=1` + `node frontend/playwright-agent-phase{1,2,3}.mjs` | 三者 `ok: true`、无 pageerror/失败 API（日志 `var/evidence/frontend/pw-phase{1,2,3}-last.log`）；旧测试显式测试配置绕过认证并记录 |
| `tools/cobble-toolcheck` | 未在本轮改动 `tools/`；阶段 1–2 已知非 TTY JDK 环境限制，沿用记录（未作为阶段 4 硬门） |

### 4.1 关键新增测试覆盖

- Go `internal/agent/phase4_core_test.go`：
  - `TestPhase4RoleEditingVersionsPreviewAndAudit`：角色投影/字段校验/保存版本/版本列表与详情/恢复/恢复默认/预览固定段不被覆盖/哈希链审计；
  - `TestPhase4RoleVisibilityTogglesExistingBindings`：MCP/技能/自定义工具可见性写入既有绑定、空列表语义、最后角色不可移除、未知资源/kind；
  - `TestPhase4WorkspaceAPIAndConfinement`：CRUD/上传/下载/路径穿越/保留组件/符号链接/跨会话/只读根/大小/二进制/截断/递归删除/全局根/审计；
  - `TestPhase4LibraryImportAttachDeleteAndAudit`：multipart/JSON 导入、搜索/详情/文件、非法名/重复名/缺标题、attach/重复 attach 唯一名、删除清理、审计。
- Go `internal/blackboard/agent_v20_test.go`：v20 表/版本 seed/角色版本追加/库 CRUD/旧库模拟迁移/idempotent migrateV20。
- Python `control-plane/tests/test_auth.py`：默认启用/未认证 401（API 与 core 代理）/静态壳可达/legal 公开/初始化条款与弱密码/重复初始化 409/Cookie 标志（HttpOnly/SameSite/Secure 经 https 转发）/CSRF 与 Origin/改密撤销全部旧会话/登录限速/ Basic Auth 启用-质询-认证-禁用-静态保护/显式 auth disabled/空闲与绝对过期/密码哈希与策略/迁移可逆。
- Python `control-plane/tests/test_legacy_mcp_migrate.py`：dry-run/传输与 secret 引用映射/幂等与已存在跳过/缺 secret 与非法传输清单/名称规范化与环境冲突/回滚报告只删本次创建/报告不泄露 secret 值。
- 前端：`tsc` + 既有 70 vitest（新增 UI 由 Playwright 覆盖）；Playwright phase4 覆盖真实 setup/login/条款/源码入口、网关未认证拦截、聊天/草稿/主题/快捷键、角色编辑/预览/版本/diff/恢复、工作区 CRUD、题库导入/草稿/附件发送、16 路由渲染、旧 Agents 兼容页、浅深/1024/390/移动抽屉/44px 与 16px、改密/登出/新密码登录/会话刷新保持。

---

## 5. 视觉 / 移动端 / 认证测试结果摘要

- 聊天表面：浅色 5 个表面均 `rgb(248,249,246)`；深色均 `rgb(20,29,32)`；布局 topbar 64px、sidebar 264px、session 250px、transcriptInner 896px（Playwright `visual.chatDark/chatLight`）。
- 视口：1440×900（截图与布局）、1024×768、390×844（overview/conversations/settings 均无横向溢出）；移动端 composer 输入 16px、发送按钮 44px、抽屉可开并导航。26 张截图见 `var/evidence/frontend/playwright-agent-phase4/`（auth-terms/auth-setup/auth-login、chat/overview/workspace/contest-import/tools/agents/settings/models/overview/tasks/challenges 等浅深、mobile-390、auth-login-light）。
- 真实认证：未认证上下文 `/api/v1/cases`、`/api/v1/agent/health`、`/api/v1/agent/roles` 均 401；setup（条款接受+校验）→ chat；改密后旧密码登录 401、新密码登录成功；登出后回登录页并重播开机动画；刷新保持会话。
- 认证库全新启动参数示例（已执行）：`env -u COBBLE_AUTH_DISABLED COBBLE_AGENT_ENABLE_FAKE=1 COBBLE_STORAGE_DATA_ROOT=$PWD/var/pw4 COBBLE_STORAGE_SQLITE_PATH=$PWD/var/pw4/control-plane.sqlite3 COBBLE_DB=$PWD/var/pw4/cobble.db COBBLE_AGENT_SESSIONS_DIR=$PWD/var/pw4/sessions COBBLE_AGENT_WORKSPACE_DIR=$PWD/var/pw4/workspace COBBLE_AGENT_LIBRARY_DIR=$PWD/var/pw4/library COBBLE_SKILLS_DIR=$PWD/var/pw4-skills ./start.sh workbench --no-build --port 18766`。

---

## 6. 安全与合规检查

- **core 单写者**：角色/版本/可见性绑定/题库/工作区文件/审计/审计哈希链均在 core 表/API；BFF 仅认证、同源代理与旧任务兼容；BFF 认证表属于 BFF 安全域，不写 Agent 事实。未通过 BFF 直写文件系统。
- **ToolBroker 无绕过**：阶段 1–3 工具/审批/证据/研究/派发/outcome 未改动语义；新增可见性仅调整既有绑定表并受执行时 `roleCanUseTool` 二次校验约束。
- **认证/会话安全**：scrypt 加盐、常量时间比较、未知用户等价消耗；token 哈希存储、HttpOnly/SameSite/Secure(HTTPS)、服务端撤销、空闲/绝对 TTL、改密全撤销、登录限速、CSRF+Origin、安全响应头、无 CORS 通配、无密码/令牌日志；旧 BFF MCP/Agent 配置 API 弃用头。
- **工作区/题库边界**：路径规范化/根检查/符号链接拒绝/保留组件拒绝/大小与数量上限/只读根/跨会话隔离/审计；不暴露 DB/traffic/secrets/transcript/内部状态。
- **旧 BFF MCP 迁移**：只读旧库、仅 secret 引用映射、不写明文到日志/事件/报告、幂等 skip/失败清单/可回滚。
- **条款/品牌/许可**：`TERMS_OF_USE.md` 工程定稿（法务 pending）；`BRAND_AND_ASSETS.md` 复核；provenance 阶段 4 表逐项登记参考与修改；`check_licenses.sh` 通过（含 final terms 检查）；未复制 PRTS/Rhodes Island/Arknights/`prtseek.ico`/截图/原须知/pentest 域；CTF-only。
- **已知环境限制**：宿主 Chromium 策略、代理流式/SSE、Frida 子集、Traffic LIKE、MCP 一次性连接、LLM 裁判真实模型质量、测试 DB 累积等阶段 3 限制沿用，未在本轮修复。

---

## 7. 已知限制、偏差与未完成项（如实记录）

1. **prtseek 实机参考截图未生成**：`var/ref/prtseek/web` 无 `node_modules`/`.next`（无法离线启动参考应用），且不下载/分发第三方素材；按 03a 源码规格 + Playwright 计算样式/布局断言 + Cobble 实机截图（26 张）作为视觉证据；未做与参考截图的逐像素 diff。内部说明在 `var/evidence/prtseek-reference/NOTE.md`（ignored）。
2. **法务签核 pending**：`docs/legal/TERMS_OF_USE.md` 为工程定稿，登录/初始化/设置/关于入口与弹窗已接入并展示；未宣称法务批准，待法务/负责人签核日期。
3. **`/btw` 旁路提问未实现**：阶段 5；未放空壳/假按钮。
4. **会话置顶/删除 UI 未实现**：core 已有会话删除（含目录清理），但前端会话列表未新增置顶/删除按钮；阶段 5。
5. **提示词变量/收尾提示词/触发器未实现**：角色预览明确 `variables_supported=false`；不造假入口；阶段 5。
6. **Contest Import 浏览器书签/CTFd 抓取未实现**：仅本地题面/文件/题包 JSON；页面与状态文档明示阶段 5 边界。
7. **视觉细节进度**：统一令牌/主题/布局/核心页面/移动端关键断言已实现；03a 的每一项逐条像素/动效（如完整快捷键、更多状态动画、所有弹窗微交互）未逐条验收；允许字体渲染差异，关键布局/令牌/交互已对齐。
8. **Basic Auth 的 Playwright 未覆盖**：pytest 已覆盖启用/401 质询/认证/关闭/CSRF；Playwright 未启用以免测试浏览器被质询自锁；UI 有明确提示与保存反馈。
9. **旧 BFF MCP/AgentProfile API 仍可写**：为兼容旧任务/报告保留旧 API（带 Deprecation/Sunset/Warning 头）；旧 MCP 页面/前端不再写入，迁移命令与文档引导 core；最终移除留阶段 5，未双写。
10. **Models 页两套模型配置未桥接**：BFF ModelProfile 与 core `COBBLE_MODEL_*`/Agent profile 仍分离；阶段 5 做自动桥接/Agent profile CRUD/池/重试/思考验证；本阶段只在 UI 如实标注并避免无默认模型的失败请求。
11. **更新提示为构建 ID 比对**：`build_id` 来自 `COBBLE_BUILD_ID` 或前端 `dist/index.html` 元数据哈希；需要部署时更新该值/重建 dist 才会触发；不实现自动更新/自更新伪称。
12. **认证默认启用对旧测试的影响**：控制面旧 pytest 使用 autouse `COBBLE_AUTH_DISABLED=1`（显式测试配置）；阶段 1–3 Playwright 回归以 `COBBLE_AUTH_DISABLED=1` 运行；阶段 4 新 Playwright 使用真实认证并会在 env 禁用时 SKIP。生产/默认未禁用认证。
13. **会话/草稿/测试数据累积**：`var/pw4*`、Playwright 产生会话/角色版本/审计行；`var/` 忽略不入库；本轮未清理开发库。角色版本/题库删改会在审计中累积（预期 append-only）。
14. **`tools/cobble-toolcheck` 未重跑**：本轮未修改 `tools/`，`tools/cobble-toolcheck` 既有非 TTY JDK 环境限制未重跑；未作为阶段 4 硬阻塞。`start.sh status` bash/zsh 心跳秒数差 1s 属运行间隔。

---

## 8. 阶段 5 交接（模型/运维长尾 + Tier 1 收口，本轮未实现）

1. **ModelProfile ↔ core Agent 桥接**：BFF ModelProfile 到 core AgentModelProfile/`COBBLE_MODEL_*`；Agent profile CRUD、模型池、故障转移、熔断、重试策略、前缀缓存、思考能力验证、Flash 适配；Models 页接入真实 Agent 模型配置（当前仅如实展示两套）。
2. **对话工作台后续**：`/btw` 旁路提问（真实无工具/独立预算/SSE/轮询）、会话置顶/删除 UI（复用 core DeleteSession 清理）、草稿持久化附件、提示词变量/收尾/触发器（需真实接入 runtime，否则继续不做）、更多 03a 像素/动效细节、完整键盘与 a11y 审计。
3. **题库后续**：浏览器书签/CTFd/当前题面安全抓取（同源/登录态/CORS 说明）；跨端同步/导入导出；与 Challenges 的可选互链文档。
4. **认证后续**：Basic Auth UI 端到端验证（注意自锁）、多端会话管理增强/记住设备、HTTPS 反向代理部署文档、真实 TLS 验证；多用户/RBAC/SSO 仍不做。
5. **旧 BFF/DSH 清理**：移除旧 BFF MCP/AgentProfile 写 API 与兼容测试、旧工具 API 清理；`legacy_mcp_migrate` 运行指引集成到部署流程；`agent-tools`/`agent-settings` 深链别名最终处置。
6. **阶段 3 遗留**：浏览器代理流式录制/宿主 Chromium 策略下验证、Frida 会话统一、Traffic FTS5、MCP 长驻连接、LLM 裁判真实模型评估、`accepted` 外部回执增强、自动 ZIP/归档恢复、compaction+研究记忆长程测试；真实模型 4h 基准/完整 CI/发布。
7. **合规**：法务/负责人 TERMS 签核（签核后更新版本/日期并重跑 licenses）；prtseek 实机参考环境（如提供）补拍内部参考与像素 diff；发布前品牌/依赖/AGPL 源码链接复核。
8. **扩展点**：`docs/decisions/0037` 的 BFF 安全域、`phase4_*` core 模块、`agent_v20.go` 表、`chat-draft-bridge.ts`、`lib/auth.ts`、`lib/theme.ts` 均为清晰接入点。

---

## 9. 本轮主要变更文件

**Core / schema**
- `internal/blackboard/agent_v20.go`、`agent_v20_test.go`（新增）；`internal/blackboard/secrets.go`（currentSchemaVersion=20）、`blackboard.go`（migrateV20）、`agent_v19_test.go`（版本期望）
- `internal/agent/phase4_roles.go`、`phase4_workspace.go`、`phase4_library.go`、`phase4_server.go`、`phase4_core_test.go`（新增）
- `internal/agent/server.go`（`GET /roles` 扩展/`phase4Routes`/health schema 20）、`phase3_server.go`（settings schema 20）、`config.go`（WorkspaceDir/LibraryDir）

**Control-plane / BFF 安全域**
- `migrations/0032_auth.sql`、`0032_auth.down.sql`
- `src/cobble/auth/{__init__,passwords,service,middleware}.py`、`src/cobble/storage/auth.py`、`src/cobble/api/routers/auth.py`
- `src/cobble/app.py`（auth service/gateway/legal/版本构建 ID）、`src/cobble/errors.py`（ErrorCategory.auth）
- `src/cobble/legacy_mcp_migrate.py`
- `tests/test_auth.py`、`tests/test_legacy_mcp_migrate.py`、`tests/conftest.py`（显式 auth disabled 夹具有）、`tests/test_migrations.py`（v32 回滚数量）
- `src/cobble/auth/middleware.py` 旧 BFF API 弃用头

**前端**
- `src/App.tsx`（认证守卫/路由/主题/splash/更新/新页面）、`src/app/WorkbenchShell.tsx`（最终 IA/用户菜单/主题切换）
- `src/lib/{auth,theme,prefs,diff,chat-draft-bridge,workbench-types,agent-admin-api,format}.ts`（新增/扩展）
- `src/components/workbench/{BootSplash,LegalDialog}.tsx`（新增）
- `src/views/auth/AuthView.tsx`（新增）
- `src/views/workbench/{RolesView,WorkspaceView,ContestImportView,ToolsHubView,LegacyAgentsView}.tsx`（新增）
- `src/views/workbench/{SettingsView,AgentChatView,ConfigurationViews,AgentAdminViews}.tsx`（重构/嵌入式/扩展）
- `src/styles/{theme.css（新增）, globals.css, agent-chat.css}`、`index.html`、`src/main.tsx`、`src/i18n/zh.ts`
- `frontend/playwright-agent-phase4.mjs`（新增）；`playwright-agent-phase3.mjs`（新 IA 导航适配）

**文档/合规**
- `docs/prtseek-replication/status/phase-4.md`（本文）、`docs/decisions/0037-phase4-auth-ia-role-versions-workspace-library.md`（新增）
- `docs/legal/TERMS_OF_USE.md`（新增，pending signoff）、`docs/legal/BRAND_AND_ASSETS.md`、`docs/licensing/provenance.md`
- `scripts/check_licenses.sh`（final terms 检查）
- `README.md`、`AGENTS.md`、`docs/README.md`、`docs/decisions/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`

**保留未提交/未跟踪**
- `route-audit.md`（既有未跟踪，按要求保留）
- `docs/prtseek-replication/prompts/phase-3.md`、`phase-4.md`、`prompts/README.md`、`docs/prtseek-replication/README.md` 的既有修改（沿用阶段 2/3 口径：任务提示词资料未纳入代码提交；本轮不改动其内容）。

---

## 10. Git 与运行期产物

- 分支：`feat/prtseek-phase4`（基于 `feat/prtseek-phase3`）；未 push、未改远端。
- 不提交：`var/`、`frontend/dist/`、`bin/`、`control-plane/data/`、`var/pw4*`、构建产物、凭据、截图/参考素材；结束前核对 `git status --porcelain`。
- 运行期证据（不入库）：`var/evidence/frontend/playwright-agent-phase4/`（26 张截图 + `pw4-last.log`）、`var/evidence/frontend/gate-*.log`、`var/evidence/frontend/pw-phase{1,2,3}-last.log`、`var/evidence/prtseek-reference/NOTE.md`。
- 测试数据库：`var/pw4/`、`var/pw4-skills/`（阶段 4 E2E）与默认 `var/data/` 可能累积会话/角色版本/审计行；如需重现请用全新 `COBBLE_STORAGE_DATA_ROOT/COBBLE_STORAGE_SQLITE_PATH/COBBLE_DB`（示例见 §5）。
