# ADR-0037：阶段 4 认证网关、统一 IA、角色版本/工作区/题库与 schema v20

- 状态：已接受（阶段 4，2026-12-20）
- 关联：ADR-0029（BFF 边界）、ADR-0032（命名兼容）、ADR-0034/0035/0036（core 原生 Agent / 研究协议 / 工具平台）
- 实现状态：已实现并通过阶段 4 门禁；详见 [`docs/prtseek-replication/status/phase-4.md`](../prtseek-replication/status/phase-4.md)

## 1. 背景

阶段 1–3 已把原生 Agent runtime、四角色/研究/派发/outcome、工具生态与安全治理落在 Cobble core（schema v19），
工作台仍是本地无认证的演示式入口：缺登录/会话、IA 路由重复（`tools`/`agent-tools`、`settings`/`agent-settings`）、
Agents 仍是旧 BFF AgentProfile、没有工作区/题库页面、角色提示词不可编辑且无版本。阶段 4 需要在不破坏
core 单写者、工具授权与既有 Contest Auto 的前提下，完成认证、像素级视觉/IA、管理面、Workspace、Contest Import、
旧 BFF MCP 迁移与品牌/条款合规。

## 2. 决策

### 2.1 BFF 安全域（默认启用、可撤销）

- **用户/会话/认证属于 control-plane BFF 安全域**，不写入 Agent 事实表，也不改变 core 的任何权威。
  core 仍只绑定本机/受信网络；对外暴露必须经 BFF 认证网关。
- 迁移 `control-plane/migrations/0032_auth.sql` 新增：
  - `auth_users`（用户名唯一、加盐 scrypt 哈希/参数、`terms_accepted_at`）；
  - `auth_sessions`（不透明随机 token 仅存 SHA-256、CSRF token、空闲/绝对过期、撤销时间、IP/UA）；
  - `auth_login_attempts`（失败/成功计数，限速窗口，保留 1 天）；
  - `auth_gateway_config`（可选 HTTP Basic Auth 的启用标志、用户名、哈希）。
- 算法只使用 Python 标准库（`hashlib.scrypt`，n=16384/r=8/p=1，随机 16 字节盐，常量时间比较），不新增依赖。
  密码策略：8–256 位、不含空白、非常见口令、至少两类字符。用户名默认 `admin`（`COBBLE_AUTH_USERNAME` 可覆盖）。
- 会话：
  - `HttpOnly` + `SameSite=Lax` + `Path=/` Cookie；HTTPS（`request.url.scheme` 或 `X-Forwarded-Proto: https`）时加 `Secure`；
  - 服务端 TTL：空闲默认 12h（30s 节流续期），绝对默认 7d；登出撤销当前会话；改密撤销该用户全部会话并为当前请求签发新会话；
  - `COBBLE_AUTH_DISABLED=1` 仅显式测试/开发开关（启动时 WARN），默认启用，生产默认不得禁用。
- 网关（`cobble/auth/middleware.py`，注册在错误处理之前，错误 envelope 仍在外层）：
  - 保护全部 `/api/**`（含 `/api/v1/agent/**` 代理与 SSE），白名单最小化：`/api/v1/health`、
    `/api/v1/auth/{status,init,login,logout}`、`/api/v1/legal/*`；静态壳允许未认证加载以渲染登录页。
  - 写请求校验 `Origin` 与 `Host` 同源；已登录会话的写请求还须 `X-CSRF-Token` 等于会话中的令牌
    （`init/login` 无会话时豁免）；前端全局 fetch 包装统一加 CSRF 头并在 401 `auth.unauthenticated` 时回登录页。
  - 所有响应加 `X-Content-Type-Options`/`X-Frame-Options`/`Referrer-Policy`/`Permissions-Policy`/`COOP` 与
    CSP（`'self'` + 所需 `unsafe-inline` 样式/首屏主题脚本，`connect-src 'self'`，`frame-ancestors 'none'`）；
    API 响应 `Cache-Control: no-store`。无 CORS 通配。
  - 可选 Basic Auth 在会话之前质询（覆盖静态与 API），启用后所有路径需 Basic 凭据；与会话叠加，写请求仍需 CSRF。
    配置通过 `GET/PUT /api/v1/auth/basic`（需已登录会话）。
  - 登录失败统一文案 `auth.invalid_credentials`，未知用户也执行等价 scrypt 消耗；5 次失败/15 分钟或单 IP 30 次触发
    `auth.rate_limited`（429）；密码/令牌/凭据不写日志。
- 端点：`GET /api/v1/auth/status`（初始化/认证/Basic 状态、版本、构建 ID、条款版本、CSRF 与会话摘要）、
  `POST /api/v1/auth/init`（仅未初始化；`BEGIN IMMEDIATE` 内检查，冲突 409；要求 `terms_accepted=true`）、
  `POST /api/v1/auth/login`、`POST /api/v1/auth/logout`、`POST /api/v1/auth/change-password`、
  `GET /api/v1/auth/sessions`、`DELETE /api/v1/auth/sessions/{id}`、`GET/PUT /api/v1/auth/basic`。
  另有公开只读 `GET /api/v1/legal/terms`、`GET /api/v1/legal/manifest`（读取仓库条款/许可/第三方/来源/品牌文档）。
- **威胁模型**：BFF 是唯一认证边界；core 端口只面向本机/受信网络，不应直接暴露。Basic Auth 提供浏览器级
  第二道质询，不替代登录会话与 CSRF；默认部署为本机 HTTP，TLS 终止由部署方负责。多用户/RBAC/SSO 明确不做。
- 兼容：既有控制面测试通过 `autouse` 夹具显式设置 `COBBLE_AUTH_DISABLED=1`；认证测试显式移除该变量。
  阶段 4 新 Playwright 使用真实 setup/login，旧 Playwright 仅在显式测试配置下绕过并记录。

### 2.2 统一信息架构与路由

- 最终 IA 一个入口、无重复导航：
  - 工作：概览、对话（默认）、任务、题目、题库/取题、图谱、报告、证据、工作区；
  - 能力：工具（合并 Agent 工具/自定义/目录 + “旧任务工具（兼容）”分区）、技能、MCP、模型、Agents；
  - 系统：设置（通用/外观/快捷键/认证与 Basic Auth/Agent 设置/工作区设置/关于与源码许可/能力说明）、审计。
- 路由：`chat` 别名 → `conversations`；`agent-tools` 深链保留为工具页别名（隐藏于导航）；
  `agent-settings` 深链保留为设置页别名并定位 Agent 分区；`agents` 改为 core 4 角色深度编辑器；
  旧 BFF AgentProfile 降级到 `legacy-agents`（隐藏路由，仅从设置/角色页链接进入）；`mcp` 只保留 core 权威页；
  `models` 如实标注 BFF ModelProfile 与 core Agent 模型两套配置。
- 旧 Cobble 页面（overview/tasks/challenges/graph/reports/evidence/models/skills/audit）全部保留并共享新令牌/主题/响应式。

### 2.3 角色提示词版本与可见性（core，schema v20）

- `agent_v20.go` 新增 `agent_role_versions`（append-only，`UNIQUE(role_key, version)`，记录 note/source）与
  `agent_library_challenges`；`currentSchemaVersion="20"`，`migrateV20()` 在 v19 之后执行，为既有 4 角色种子版本 1；
  旧 v17–v19 数据保持可读（旧库升级到 v20；回滚需备份 `var/data/cobble.db`，旧版本忽略新表）。
- 写路径：`PUT/PATCH /api/v1/agent/roles/{key}`（key 仅 `triage/command/solver/writeup`，不可变；
  校验 name/description/system_prompt/run_seconds(60..86400)/max_turns(1..2000)/default_model_profile_id/enabled；
  版本与角色行同一事务追加；写/版本/恢复入哈希链审计，审计只记录字段名/长度/提示词哈希，不落完整提示词）。
- 版本 API：`GET /roles/{key}/versions`、`GET /roles/{key}/versions/{v}`、
  `POST /roles/{key}/versions/{v}/restore`（以新版本追加）、`POST /roles/{key}/restore-default`（内置默认，新版本）、
  `POST /roles/{key}/prompt/preview`（返回有效提示词，包含 runtime 固定追加的方法卡/证据优先级/协作/研究协议及示例路径；
  明确 `variables_supported=false`）。`GET /roles` 扩展返回 `system_prompt`/`version`/内置默认元数据。
- 固定段不可覆盖：`buildRoleSystemPrompt` 仍在每次 run 由宿主追加；DB 提示词只作为其前缀。
  角色修改从下一次 run 生效，运行中的 run 不热改（`roleFor`/`GetAgentRole` 在 run 启动时读取）。
- 可见性：`GET /roles/{key}/visibility` 返回 MCP/技能/自定义工具当前绑定与只读派生的内置/worker 工具矩阵；
  `POST /roles/{key}/visibility` 只改现有绑定表（MCP `role_keys_json`、技能 `roles_json`、自定义工具 `role_keys_json`），
  空列表语义（全部角色；自定义工具默认 command,solver）保持兼容；不允许把最后一个允许角色移除。
- 前端 Agents 页（`RolesView`）实现角色卡、Sheet 编辑器、预览、保存版本、版本历史/查看/与编辑器 LCS diff/加载/恢复、
  恢复默认、模型/预算/启停/可见性勾选即保存、未保存离开提示。

### 2.4 Workspace（core API + 页面）

- core 受治理文件 API（`internal/agent/phase4_workspace.go`）：
  - 根：会话 `workspace`（读写）、`uploads`/`artifacts`（只读）、全局 `var/data/workspace`（`root=global`，读写）；
  - 端点（会话）：`GET/DELETE /sessions/{id}/workspace`、`GET/PUT /sessions/{id}/workspace/file`、
    `POST .../mkdir|rename|upload`、`GET .../download`；全局对称位于 `/api/v1/agent/workspace`；
    `POST /sessions/{id}/uploads/from-library` 将题库材料复制进会话 uploads（唯一命名，避免覆盖）。
  - 安全：仅允许相对路径、拒绝 `..`/绝对路径/反斜杠/NUL/保留组件（`.research`/`.git`/`.ssh`/`.cobble`）；
    任何已有组件为符号链接即拒绝；基于 `EvalSymlinks` 的根内校验；上传单文件 16MiB/总量 32MiB/20 个文件；
    文本读写 1MiB 上限；二进制不返回内容；大文件标记 truncated；删除非空目录需 `recursive=1`；
    所有变更写哈希链审计（路径/大小/SHA-256）；DB/traffic/secrets/其他会话/transcript/内部状态不在根内且不可达。
  - 前端 `WorkspaceView`：会话/全局范围、提交会话、根选择、面包屑、新建目录、上传、文本预览/编辑、重命名、删除确认、
    下载、二进制/截断/只读/符号链接提示。
- 不通过 BFF 直写文件系统；BFF 仅同源代理并受认证网关保护。

### 2.5 Contest Import / 题库

- core 权威题库（`agent_library_challenges` + `var/data/library/<id>/files`）：
  `GET /library?q=`、`POST /library/import`（multipart 或 JSON/题包 base64 文件列表，≤32 文件/≤64MiB）、
  `GET /library/{id}`、`DELETE /library/{id}`（同时移除材料目录）、`GET /library/{id}/files/{name}`（inline/下载）、
  `POST /sessions/{id}/uploads/from-library`。导入/删除/附加均入审计；文件名拒绝路径分隔符与保留名。
- 语义：题库=材料/草稿来源（core 权威）；题目页（Challenges）=比赛题/flag grounding/提交账本；不双写、不合并模型。
- 前端 `ContestImportView`：本地题面粘贴/文件上传/题包 JSON 导入、列表/搜索/删除确认、材料预览/下载、
  “加入对话草稿”（有目标会话则立即 attach；无会话则通过 `chat-draft-bridge` 排队，进入新草稿并在发送时 attach）。
  Composer 提供“题库”选择器。**浏览器书签/CTFd 抓取不实现**（阶段 5 边界，页面明示）。
- 草稿/附件联动：不自动发送；发送后题面文本与附件进入会话 uploads 并作为消息附件；切换会话时清空队列避免串会话。

### 2.6 旧 BFF MCP 迁移与兼容

- `control-plane/src/cobble/legacy_mcp_migrate.py`：只读读取 `configuration_resources(kind='mcp_server')` 的
  `config_json`/`secret_refs_json`（不读明文；旧 BFF 密钥已在 core secret store 中，引用转为 `secret:<name>`），
  将 stdio 命令列表映射为 core `command`+`args`、http/sse URL/timeout/enabled 保留，名称规范化为 core 契约并解决冲突；
  - 默认 dry-run 输出计划；`--apply` 调 core `/api/v1/agent/mcp/servers` 创建；已存在则跳过（幂等）；
  - 缺失 secret/不支持传输等进入 failures（不泄露值）；`--report` 写 JSON（不含 secret 值）；`--rollback-report --apply`
    只删除该次创建的核心服务器；不向日志/事件写明文。
- 旧 BFF MCP/AgentProfile API 保留供旧任务/报告兼容，中间件对 `/api/v1/workbench/{mcp-servers,mcp-tools,agent-profiles}`
  响应加 `Deprecation`/`Sunset`/`Warning` 头；前端不再写入旧 MCP，`mcp` 页为 core 权威。最终移除留阶段 5。
- 旧 BFF ToolBroker/工具页保留在“工具”页的“旧任务工具（兼容）”分区，明确不双写、不作为新 Agent 工具权威。

### 2.7 视觉/主题/认证 UI/更新

- `frontend/src/styles/theme.css` 定义浅/深令牌（graphite/signal yellow/cyan、1–2px 圆角、无阴影、mono 标签）、
  64px 顶栏、264px 侧栏、250px 会话列、896px 转录、四栏对话布局（条件子 Agent rail 已有）与移动端断点；
  `agent-chat.css`/`globals.css` 颜色统一改为令牌变量；聊天工作区会话列/主区/转录/Composer/textarea 共享 card 表面
  （由 Playwright 计算样式断言验证）。
- 主题 light/dark/system 持久化于 localStorage，`index.html` 首屏脚本防闪烁；全站令牌一致，旧页面/弹窗/表单适配。
- Cobble 自有开机动画（2s，Esc/点击跳过，reduced-motion 600ms；硬加载、登录成功、登出重播；SPA 路由不重播）。
- 更新提示：BFF `auth/status` 暴露 `version`/`build_id`（`COBBLE_BUILD_ID` 或前端 dist index 元数据哈希）；
  前端每 30s/focus/visibility 比对并显示横幅；草稿已持久化，刷新加载新版；不实现自动更新、不伪称自更新。
- 登录/Setup 双栏身份卡（Cobble 品牌/自有条款），首次 Setup 强制条款同意；登录条款弹窗按 localStorage 版本记录；
  401 统一回登录；设置内改密 Dialog、会话列表/撤销、登出、Basic Auth 卡片、源码/许可/条款入口。
- 响应式/可访问性：1440/1024/390 无横向溢出；触控≥44px、移动端输入 16px、safe-area；焦点/aria/reduced-motion。
- 视觉回归：受控环境未能安装/运行 prtseek 参考应用（参考仓库无 `node_modules`/`.next` 构建产物且不依赖外网），
  未生成内部参考截图；以 `03a` 源码规格 + Playwright 计算样式/布局/视口断言 + Cobble 实机截图（`var/evidence/frontend/`）
  作为本阶段证据，偏差见阶段 4 报告。

### 2.8 其他

- 修改密码 Dialog、发送快捷键偏好（Enter/Shift+Enter 与 Ctrl/⌘+Enter）、草稿 localStorage 持久化。
- 不实现：`/btw` 旁路提问、会话置顶/删除 UI、提示词变量/收尾/触发器、自动 ZIP、ModelProfile↔core Agent 桥接、
  模型池/故障转移/熔断/重试策略/前缀缓存/Flash 适配、浏览器代理流式录制、Frida 统一、流量 FTS5、MCP 长驻、CI/发布
  （阶段 5；阶段 4 只留扩展点）。

## 3. 被拒绝的备选

- 使用 JWT/localStorage 令牌：不可撤销、易受 XSS；改为服务端不透明会话 + HttpOnly Cookie + CSRF。
- 认证放在 core：会混淆 core 执行权威与 BFF 安全域，且 core 应只绑本机；拒绝。
- 在 BFF 再建第二套角色/题库/工作区权威：违反单一写者；拒绝。
- 把题库放浏览器 IndexedDB：不可审计、不跨端/多标签一致性差；改为 core-owned。
- 复制 prtseek 工作区（根=数据目录）或 UI 资产：安全/合规缺陷；拒绝。

## 4. 后果与风险

- 新增 BFF 认证表/迁移 0032 与 core schema v20；旧库自动升级，回滚需备份并忽略新表/列。
- 默认启用认证改变了本地开发/旧测试调用方式：需登录或显式 `COBBLE_AUTH_DISABLED=1`（仅测试/开发）。
- Basic Auth 启用后覆盖静态/API 与登录页，浏览器会质询；需运营者在设置页自行启用/关闭并理解与 TLS 的关系。
- 角色编辑从下一 run 生效；当前 run 不热改（明确写入 UI 与文档）。
- 视觉未与 prtseek 实机截图逐像素 diff（环境限制），已用令牌/布局/样式断言与截图证据替代。
- 法务签核仍 pending；工程已实现条款展示与入口，但不得宣称已获法务批准。
