# 阶段 4 提示词（P4 / M4）：像素级 UX + 管理面 + 认证 + 品牌/条款合规 + 保留 Cobble 页面

> 使用方式：将下面代码块中的全部内容作为本轮开发任务发给编码 Agent。本轮只做“阶段 4 / 共 5 阶段”。
> 基线：阶段 1–3 已完成（`docs/prtseek-replication/status/phase-1.md`、`phase-2.md`、`phase-3.md`，分支 `feat/prtseek-phase3`）；本阶段从该分支继续，在 `feat/prtseek-phase4` 分支开发。

```text
【阶段 4 / 共 5 阶段】Cobble × prtseek 复刻：像素级 UX + 管理面 + 认证 + 品牌/条款合规 + 保留 Cobble 页面
（对应最终计划 P4 / M4；本轮只做阶段 4，不要提前做阶段 5）

你是本轮（阶段 4）的 lead engineer / 全栈开发负责人。工作目录：/home/kali/Desktop/Cobble。
阶段 1–3 已完成：原生 Agent Runtime、四角色/研究协议/多 Agent/outcome/WriteUP、工具生态（worker/流量/自定义/技能/MCP/浏览器/PTY/设备适配）、安全治理、Tier1.5 最小管理页、对话工作台垂直切片。
本阶段目标：把 Cobble 工作台提升为**像素级、可认证、可管理、符合品牌/条款合规**的完整产品：统一 IA 与视觉系统、完成 Agents 深度编辑器/角色写接口、Workspace、Contest Import/题库、Login/Setup/改密/Basic Auth、主题/开机/更新、旧 BFF MCP/工具 IA 统一与数据迁移，并保留 Cobble 既有页面与阶段 1–3 能力不回归。

一、开工前必读
1. `AGENTS.md`、`docs/README.md`、`docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`（阶段 4 = P4/M4）、`03-gap-matrix.md`、`03a-ui-ux-parity.md`、`03b-acceptance-checklist.md`；`docs/legal/*`、`docs/licensing/provenance.md`、`LICENSE`/`NOTICE`。
2. **阶段 3 交接**：`docs/prtseek-replication/status/phase-3.md`（尤其 §7 已知限制/偏差、§8 阶段 4 交接、§9 变更文件）；`docs/decisions/0034-*.md`、`0035-*.md`、`0036-*.md`。
3. 现有代码：`frontend/src/App.tsx`、`frontend/src/app/WorkbenchShell.tsx`、`frontend/src/views/workbench/AgentChatView.tsx`、`AgentAdminViews.tsx`、`ConfigurationViews.tsx`、`SettingsView.tsx`、`ChallengesView.tsx` 等；`frontend/src/lib/agent-api.ts`、`agent-admin-api.ts`、`workbench-api.ts`、`i18n/{zh,errors}.ts`、`styles/*`；`control-plane/src/cobble/`（`app.py`、`api/routers/*`、`storage/*`、`migrations/`、`settings.py`）；`internal/agent/server.go`、`phase3_server.go`、`internal/blackboard/agent*.go`。
4. 参考实现（只读，AGPL 可复用/改写）：`var/ref/prtseek/web/src/`（`app/(main)/chat/page.tsx`、`components/{transcript,conversation-list,conversation-overview,agent-editor,model-settings,approval-records,side-question-workspace}.tsx`、`app/(main)/system/{agents,llm,tools,skills}/page.tsx`、`app/(main)/function/workspace/page.tsx`、`app/(main)/contest-import/page.tsx`、`lib/contest-library.ts`、`app/(auth)/{login,setup}/page.tsx`、`styles/prtsseek.css`、`chat-workspace.module.css`、`navigation/sidebar/sidebar-items.ts`）。
   AGPL 复用允许，但必须：去品牌（不得复制 PRTS/Rhodes Island/Arknights 图形、`prtseek.ico`、登录/排名截图、原《使用须知》文本）；按 Cobble 品牌/路由/状态/后端重构；逐文件登记 `docs/licensing/provenance.md` 并保留 AGPL/版权/修改声明。
5. **用户给出的阶段 4 交接要点**（必须利用）：
   - 可复用管理 API/客户端：`agent-admin-api.ts`、`AgentAdminViews.tsx`；路由/导航在 `App.tsx`/`WorkbenchShell.tsx`；事件/审批扩展点在 `internal/agent/server.go`、`AgentChatView.tsx`、`agent-api.ts`。
   - 待阶段 4/5：角色编辑写接口、Agents 深度编辑器、LLM/ModelProfile 桥接、Workspace/Contest Import、Login/Auth、主题/更新、旧 BFF MCP/工具 API 统一与数据迁移、像素/移动端/视觉回归；浏览器代理与流式录制、Frida 会话统一留后续。
   - 阶段 3 已接受限制（本轮不要求修复）：浏览器流量经 core 代理录制受宿主 Chromium 策略限制（浏览器本身可用）；录制代理整包缓冲、不支持经代理 SSE/长连接；Frida 会话动作未接入；流量 LIKE 非 FTS5；LLM 裁判无真实模型质量验证；MCP 一次性连接；旧 BFF MCP API 只读兼容；测试 DB 累积在 `var/`、Playwright 用 `COBBLE_SKILLS_DIR` 等按状态报告记录。
6. **本轮归属约定**：
   - **阶段 4 做**：角色编辑写接口 + Agents 深度编辑器；Workspace；Contest Import/题库；Login/Setup/改密/Basic Auth；主题/开机/更新；旧 BFF MCP/工具 IA 统一 + MCP 数据迁移；像素/移动端/视觉回归；统一设置/工具/模型入口与旧页面兼容。
   - **阶段 5 做**（本阶段不做）：BFF ModelProfile 与 core Agent 的自动桥接/Agent profile CRUD/模型池/故障转移/熔断/重试策略/前缀缓存/Flash 适配；自动 ZIP/归档恢复；compaction+研究记忆长程测试；浏览器代理/流式录制；Frida 会话统一；流量 FTS5；MCP 长驻连接；LLM 裁判真实模型评估；`accepted` 外部回执增强；旧 BFF/DSH 旧测试与旧 API 最终清理；真实模型 4h 基准/完整 CI/发布。

二、前提与边界（不可擅改）
- AGPL-3.0；core 单写者；所有 Agent 工具/配置/证据/审批/审计继续 core 权威，BFF 只代理/投影/配置；新增认证/用户/会话属于 BFF 安全域，但不得写 Agent 事实；core 仅绑定本机/受信网络（若对外暴露需经 BFF 认证网关并写清威胁模型）。
- 仅 CTF-only Tier 1；不做渗透测试/ARTEX 遗产、Tier 2、多用户/RBAC/SSO、DSH 作为内核、fork prtseek；不复制 pentest/品牌/PRTS/须知/第三方截图；不把 prtseek 的已知缺陷（无 token 流、无消息复制/重试、工作区暴露 DB、密钥明文、JWT 不可撤销、CORS 通配、Docker root 等）照抄。
- 保留阶段 1–3 的全部能力与测试：对话/审批/文件/研究/派发/outcome/WriteUP/工具生态/安全治理；不因 UI/认证/IA 重构造成后端语义回退；既有 Contest Auto（`cobble run`、platform/grounding/flag/selfheal/worker）不回归。
- 新增架构（认证模型/用户会话/角色版本/工作区 API/IA 重大调整/数据迁移）新增 ADR-0037（或扩展既有 ADR）并同步 `AGENTS.md`/`docs/ARCHITECTURE_REALIGNMENT.md`/`docs/decisions/README.md`/`docs/README.md`；schema 变更走 `migrateV20`（保持 v17–v19 兼容/回滚说明）。

三、阶段 4 交付物（必须真实实现/测试/证据；未完成项显式记录，不得假实现）

A. 信息架构、路由与导航统一（IA）
1. 统一最终 IA（可按 03a/现有路由实现，但必须一个入口、无重复/死链；更新 `workbench-types.ts` Route、`App.tsx`、`WorkbenchShell.tsx`、所有导航与 Playwright）：
   - 工作：概览、对话（默认入口）、任务、题目/赛事、题库/取题、图谱、报告、证据、工作区；
   - 能力：工具（统一 Agent 工具/自定义/目录 + 旧任务工具兼容分区）、技能、MCP、模型/LLM、Agents；
   - 系统：设置（统一分组，含通用/外观/快捷键/认证与 Basic Auth/Agent 设置/工作区设置/关于与源码许可）、审计（只读）；用户/登录菜单。
2. 路由/入口收敛：`/chat` 或 `conversations` 为默认对话（不双入口）；`tools` 与 `agent-tools` 合并为一个“工具”入口（旧 BFF 任务 ToolBroker 若保留，明确“旧任务/兼容”分区，不与 Agent 工具混为同一权威）；`settings` 与 `agent-settings` 合并/分组（旧深链可重定向/兼容）；`agents` 路由改为 core 4 角色深度编辑器（旧 BFF AgentProfile/CRUD 移到旧任务/兼容区或隐藏于导航，保留旧 API 供旧任务/报告使用并标注）；`mcp` 只保留 core 权威页；`models` 为 LLM/模型页；`skills`/`audit` 保留；新增 `workspace`、`contest-import`、`login`/`setup`（不显示主侧栏）。
3. 现有页面保留并按 Cobble 视觉统一：Overview/Tasks/Challenges/Graph/Reports/Evidence/Models/Agents/Settings/Audit 等不得丢失业务能力；旧页面与新版导航/主题/响应式一致；无死链/重复入口。

B. 视觉系统、主题、品牌、开机/更新（像素级）
1. 落地 03a 设计令牌与布局：石墨/信号黄/青（浅/深）、1–2px 圆角、无阴影、切角按钮/侧栏、mono 标签、64px 顶栏、264px 侧栏、250px 会话列、`max-w-4xl` 转录、四栏对话（含条件子 Agent rail）、网格背景、登录双栏身份卡；Cobble 品牌/Logo/图标/文案/启动元素，**不得复制 PRTS/PrtsMark/Arknights/Rhodes Island/`prtseek.ico`/截图/原《使用须知》**。
2. 主题：light/dark/system，持久化、无闪烁、全站令牌一致；聊天工作区各表面统一 card 色（对照 prtseek `check-ui.cjs` 强断言）；所有新老页面/弹窗/表格/表单适配。
3. 开机动画：Cobble 自有品牌 2s 开机（可跳过/Esc、reduced-motion 600ms、硬加载/登录成功/退出重播、SPA 不重播）；不复制 PRTS 动画/标记。
4. 更新/关于：显示版本/构建信息；若有构建 ID 比对则实现更新提示（保留未发送输入、主动刷新）；不实现自动更新；提供“源码与许可/第三方声明/使用条款”入口；不得伪称自更新。
5. 响应式/可访问性：1440×900 / 1024×768 / 390×844；侧栏/会话列/rail 移动端抽屉/下移；触控≥44px、输入 16px、safe-area；键盘/焦点/aria/对比度/reduced-motion；无横向溢出。
6. 视觉回归：在受控环境取 prtseek 当前实机参考截图（仅内部 `var/evidence/prtseek-reference/`，不入库/不分发），建立 03a/03b 的像素检查（布局/间距/颜色/圆角/字号/组件状态）；用 Playwright 对 Cobble 10 个核心页面 + 管理/认证/移动端/浅深主题截图对比；允许字体渲染差异但关键布局/令牌/交互须对齐；结果落 `var/evidence/frontend/` 并在状态报告记录。

C. 对话工作台像素级补齐
1. 对话页按 03a 打磨：missionBar、概览条（角色/状态/目标/耗时/Token/缓存/共享预算/子任务/待审批/结束原因）、转录（用户/thinking 折叠/assistant 文本/工具配对+命令预览+懒详情/结果/错误/审批卡/研究/outcome/实验/派发卡）、子 Agent rail、会话列表（搜索/新建/重命名/角色/状态/token；置顶/删除（含工作区清理）如时间允许，否则明确后置）、Composer（Enter/Shift+Enter 可配置、附件/drag-drop/题库选择/芯片、停止/打断、失败保留输入/附件）、模型/角色选择、会话文件弹窗（聚合后代、WriteUP/EXP/截图/artifact 预览/下载）、空/加载/错误/重试/离线/取消/超时/仅文字等状态字典。
2. 审批详情视觉/交互：风险、规则、来源、脚本快照（命令/heredoc/引用文件）、输入 SHA、超时/过期、允许/拒绝/备注；子会话审批从 rail 直达；拒绝/取消不误导成功。
3. 技能/工具/研究/outcome/派发卡、浏览器截图 artifact 链接、Markdown、表格横向滚动、代码块、错误 code→中文+技术详情折叠、Toast/确认弹窗；移动端/键盘/复制等 03a 清单。
4. 旁路提问（`/btw`，审批详情内）如时间允许实现（真实无工具、SSE/轮询、独立预算/超时、无假按钮）；否则在状态文档列为阶段 5，不得放空壳。

D. Agents 深度编辑器 + 角色编辑写接口（core）
1. 角色写接口与版本：`PUT/PATCH /api/v1/agent/roles/{key}`（key 为 `triage/command/solver/writeup` 内置不可变；可编辑 name/description/system_prompt/run_seconds/max_turns/default_model_profile_id/enabled 等，字段校验/边界）；**提示词版本历史**（append-only 版本表/或等价；保存版本/备注、查看、与当前 diff、加载到编辑器、恢复默认）；所有写操作/版本/恢复入哈希链审计；`GET /roles` 扩展版本/默认信息；`POST /roles/{key}/prompt/preview`（有效提示词预览，包含固定追加方法卡/研究协议的说明；如实现变量则用示例值替换）；固定方法卡/证据优先级/研究协议仍由 runtime 固定追加，DB prompt 不能覆盖。
2. 若新增角色版本表/列/工作区等需要 schema 变更，走 `agent_v20.go`/`migrateV20`，保持 v17–v19 旧数据兼容/迁移测试/回滚说明；角色修改从下一个 run 起生效（当前运行中不热改，文档说明）；不要改坏阶段 2 研究/派发/outcome。
3. Agents 页面（像素级，参考 03a）：4 张角色卡（phase/key/名称/描述/预算/模型/启用/搜索），点击开 Sheet/编辑：配置与提示词（模型、最大轮次、运行时长、提示词编辑、预览/保存版本/恢复默认/版本历史/查看/与当前 diff/加载到编辑器；变量如实现）、可见性（MCP/Skill/工具：勾选即保存，调用已有 core 绑定 API；worker 默认矩阵只读/链接）、必要时收尾/触发不放假 UI；未保存离开提示；保存/恢复/toast/错误处理；不复制 prtseek 品牌/文案。
4. 旧 BFF AgentProfile/AgentsView：保留旧 API/数据供旧任务/报告；UI 从主导航移出/并入“旧任务/兼容”或设置区并明确标注；不能与 core 4 角色混淆，不再让用户编辑两套“Agents”却不知哪套生效。

E. Workspace 工作区（新增页面 + core API）
1. 新 `workspace` 路由：按会话浏览会话工作区（默认选择会话）并支持全局工作区 `var/data/workspace/`（如实现；明确用途）；可查看/预览/编辑文本/新建目录/重命名/删除/上传/下载；与对话文件弹窗/子会话/WriteUP/截图产物互通；空/加载/错误/截断/二进制/大文件提示；确认删除。
2. 后端：core-owned 文件 API（可扩展 `internal/agent/server.go` 或新增 phase4 workspace 模块）——列表/读/写（大小/文本校验）/mkdir/rename/delete/upload/download；严格根限制/符号链接防护/大小限制/审计；**禁止暴露 DB、`var/data/traffic`、密钥/secret、其他会话、`.research`/transcript/内部状态**（uploads/artifacts 可按只读/既有 API 查看）；BFF 同源代理；不通过 BFF 直写文件系统。
3. 测试：路径穿越/符号链接/越权会话/删除确认/上传大小/二进制/审计；Playwright 工作区 CRUD 与对话文件联动。

F. Contest Import / 题库（新增页面 + 草稿联动）
1. 新 `contest-import` 路由（参考/可移植 prtseek `contest-import`/题库/取题书签，去品牌，AGPL 登记）：支持本地题目包/无题库导入（可复用现有 bundle 导入语义）、题目列表/搜索/删除、材料预览；支持 CTFd/当前题面取题书签（如实现，需安全/同源/登录态说明；不能复制第三方素材/文案）或明确记录阶段 5 边界；不要空壳。
2. 题库与对话联动：在 Composer 提供“题库”选择（参考 `contest-picker`）：选择题目→题面加入当前草稿、附件排队上传（草稿/已有会话）；不自动发送；发送后题面+附件进入会话 uploads；与现有 `ChallengesView` bootstrap/flag 账本的关系明确（题库=材料/草稿；Challenges=比赛题/flag/提交；或复用同一模型避免双题库），文档说明。
3. 存储：题库材料允许浏览器本地（IndexedDB，说明不跨端/不可审计）或 core-owned（推荐用于审计/多端；必须单一来源、路径安全）；不得两份同时写；若移植 prtseek 题库组件，逐文件登记 provenance；测试导入/列表/选择/草稿/上传/无死链。

G. 认证、条款、安全网关（BFF 安全域）
1. 认证后端（control-plane，FastAPI）：新增用户/会话/登录限速等迁移与路由（可 stdlib scrypt/PBKDF2，避免新增不必要依赖）：首次 `/api/v1/auth/status` 判断是否初始化；`POST /auth/init`（仅未初始化、竞态防护、密码≥8/强度、冲突拒绝）、`POST /auth/login`、`POST /auth/logout`、`POST /auth/change-password`、`GET /auth/me/status`；用户名可配置/默认 `admin` 或 `cobble`；登录失败统一文案、限速/锁定退避；密码 hash 加盐；**HttpOnly + SameSite + Secure（https）+ 服务端可撤销会话**（不用 localStorage token，不照搬 prtseek JWT 缺陷）；改密/登出使旧会话失效；会话 TTL/空闲；所有日志/错误不泄露密码/会话。
2. 网关保护：BFF 中间件/依赖保护所有页面/API/Agent 同源代理/SSE（静态壳可返回登录页；数据/API 未认证 401/统一错误）；`auth/status/init/login` 与健康检查等白名单最小化；CSRF（SameSite + Origin/CSRF token 对写请求）；CORS 默认同源/不得通配；安全响应头（CSP 可行范围/Referrer/Frame 等）；Basic Auth 可选网关（配置/启用/用户名/密码/401 挑战，覆盖静态与 API；与登录会话可叠加/说明关系）；若启用 Basic Auth 设置后要验证未认证/认证/关闭；不改 core 认证（core 只绑 localhost，文档威胁模型/部署建议）。
3. 前端：`login`/`setup` 页面（独立全屏，双栏身份卡+表单，Cobble 品牌；首次 setup；密码≥8/确认；登录错误统一；首次/登录条款弹窗；未认证路由守卫/401 统一跳转；已登录访问 login/setup 跳回；会话过期/退出；改密 Dialog；加载/错误/重试；不丢草稿尽量处理或提示）；Settings 中 Basic Auth 卡片/账号/改密/登出/会话信息/源码与许可链接；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发用（默认启用；生产/默认不得禁用），既有 Playwright/测试需登录或显式测试配置并回归。
4. 条款/品牌/合规：把 `docs/legal/TERMS_OF_USE_DRAFT.md` 升级为 Cobble 自有最终 `TERMS_OF_USE.md`（法务/负责人审阅签核；授权 CTF/合法安全研究、禁止未授权攻击、AGPL/源码/第三方声明、责任限制、隐私/本地数据；不抄 prtseek；解决其条款与 CTF 用途冲突）；`BRAND_AND_ASSETS.md` 复核；登录/关于/设置展示条款、源码/许可、第三方声明；确认仓库/构建/发布无 PRTS/PRTSEEK/第三方截图/原须知；`check_licenses.sh` 通过；法务未签核时在状态文档标注 pending，不阻塞工程实现但不得声称已法务批准。

H. LLM/Models、Tools/MCP/Skills、Settings 页面像素化 + 旧 BFF 统一/迁移
1. LLM/Models 页：按 03a 视觉/IA 重构（profiles 列表/编辑/测试/发现/健康/默认/分层解析/覆盖），保留既有能力；如实展示“旧任务/模型解析”与“Agent 模型来源（core/COBBLE_MODEL_*）”两套现状（阶段 3 已提示），不显示误导文案；**BFF ModelProfile 自动桥接/Agent profile CRUD/池/故障转移/重试/思考能力验证留阶段 5**；本阶段不做假“Agent 模型配置”。
2. Tools/MCP/Skills：阶段 3 页面按 03a 像素/IA 统一；工具页合并 `tools`+`agent-tools`（Agent 工具/自定义/目录 + 旧任务工具兼容分区）；MCP 只保留 core 页，旧 BFF MCP API/数据迁移；Skills 页/自定义工具/设置页视觉/交互/移动端打磨；保留 data-testid 与现有功能。
3. 旧 BFF MCP 数据迁移：实现一次性/幂等迁移脚本或管理命令：读取 control-plane 旧 MCP 配置（http/sse/stdio 支持范围）→ 转换为核心 `agent_mcp_servers`（headers/env 敏感值转 secret 引用，需操作员确认/报告；不迁移明文到日志/事件；重复运行幂等；失败清单/回滚说明）；旧 BFF MCP API 保留只读/兼容并标注 deprecated（最终移除留阶段 5）；文档/测试。
4. 旧 BFF 工具（ToolBroker/任务工具）API：保留旧任务/证据/报告依赖，不破坏；IA 中放“旧任务/兼容”分区并标注；不把旧工具配置伪装成 Agent 工具；在状态文档列出遗留/阶段 5 清理项；不得双写。
5. Settings 统一：一个设置入口，分通用/外观/快捷键/认证与 Basic Auth/Agent 设置（复用 AgentSettingsView 的分段表单）/工作区设置/关于与源码许可；旧 `agent-settings`/`settings` 深链兼容或重定向；只展示真实可写字段，写操作审计/版本语义保持。

I. 测试、门禁、文档与合规
1. 后端测试：Go（角色写接口/版本/恢复/预览/审计/固定段不被覆盖；workspace API 权限/路径/符号链接/大小/删除；session 删除清理如做；v20 迁移；阶段 1–3 全回归）；BFF pytest（auth setup/login/logout/change-password/限速/CSRF/会话撤销/Basic Auth/401/SSE/代理保护/旧 MCP 读取兼容/迁移脚本；mypy 严格）；worker compileall。
2. 前端测试/E2E：vitest（新组件/权限/草稿/主题/工具函数）；Playwright `playwright-agent-phase4.mjs`（setup/login/条款/源码入口→对话/角色→Agents 编辑/版本/diff/恢复→Workspace CRUD→Contest Import/题库→加入草稿/上传→主题/移动端/刷新/改密/登出；管理页/旧页面无 pageerror、失败 API、死链）；视觉截图/对比；阶段 1–3 Playwright 回归（按认证/路由变化更新登录或显式测试配置，不能长期绕过认证）。
3. 门禁：`tools/bin/go vet ./...`、`tools/bin/go test -count=1 ./...`、worker pytest/compileall、`control-plane` pytest/mypy、前端 typecheck/vitest/build、`bash scripts/check_i18n.sh`、`bash scripts/check_licenses.sh`（bash+zsh）、`./start.sh build`（bash+zsh）、`./start.sh status`、`scripts/m0_test.sh`/既有回归、阶段 1–3 Playwright（真实输出；环境限制逐项说明）。
4. 文档：`docs/prtseek-replication/status/phase-4.md`（实现/部分/未实现、IA/路由、auth/BFF 表/API、角色版本/workspace/contest import、旧 BFF 迁移、视觉/移动端/认证测试结果、合法合规/品牌、偏差、阶段 5 交接）；新增/更新 ADR-0037、`docs/licensing/provenance.md`（prtseek UI/CSS/题库等移植来源与修改）、`docs/legal/TERMS_OF_USE.md`/`BRAND_AND_ASSETS.md`、`README.md`、`AGENTS.md`、`docs/README.md`、`docs/decisions/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`。
5. Git：从 `feat/prtseek-phase3` 切 `feat/prtseek-phase4`；小步提交，不 push/不改远端；保留未跟踪 `route-audit.md`；不提交 `var/`、构建产物、凭据、第三方截图/品牌素材；结束前 `git status --porcelain` 核对。

四、优先级（如单轮时间受限；不得跳过硬门）
- 必须优先：认证/条款/网关（含测试）→ IA/路由/导航统一与主题/设计令牌/视觉系统 → 对话页像素级主链路（总览/转录/工具/审批/rail/文件/Composer/移动端）→ Agents 角色写接口+版本+深度编辑器 → Workspace（core API+页面）→ Contest Import/题库+草稿联动 → 统一 Settings/Tools/MCP 入口 + 旧 BFF MCP 迁移/只读兼容 → 旧 BFF Agents/工具页降级标注 → 视觉/Playwright 回归/状态报告。
- 次优先：旁路提问（审批 `/btw`）、会话置顶/删除（含工作区清理）/草稿持久化、提示词变量/收尾提示词/触发器（如做必须真实接入 runtime，否则列阶段 5）、更新提示、更多视觉细节/动画、Contest 书签/CTFd 全量、LLM 页更细的 Agent 模型展示、旧 BFF 工具数据整理；未完成项显式写入 `phase-4.md`，不得假实现。
- 不可跳过：认证默认启用且可撤销（不照抄 JWT 缺陷）、条款/品牌合规、core 单写者/ToolBroker 无绕过、既有 Contest Auto/研究/派发/outcome/工具能力不回归、Workspace 不暴露 DB/密钥/跨会话、旧 BFF MCP 不双写、视觉/A11y/移动端关键断言、测试真实输出。

五、本轮明确不做（Non-Goals）
- 阶段 5：BFF ModelProfile↔core Agent 自动桥接、Agent profile CRUD、模型池/故障转移/熔断/重试策略/前缀缓存/思考能力验证/Flash 适配、自动 ZIP/归档恢复、compaction+研究记忆长程测试、真实模型 4h 基准、旧 BFF/DSH 旧 API/测试最终清理、完整 CI/发布。
- 阶段 3 已知限制本轮不修（交接留后续）：浏览器流量经 core 代理录制/宿主 Chromium 策略、录制代理流式 SSE/长连接、Frida 会话动作统一、Traffic FTS5、LLM 裁判真实模型质量、MCP 长驻连接、`accepted` 外部回执增强。
- Tier 2/渗透测试域/旧 ARTEX 任务、findings/cases/retests、资产/公司/情报、通知、调度、个人后台、Repeater/ScopeSentry；多用户/RBAC/SSO；`research_guide`/`noa`；DSH 作为内核；fork prtseek；品牌/PRTS/须知/第三方截图复制。
- 不得把未实现的 prtseek 功能（变量/收尾/触发器/旁路提问/书签等）做成空壳/假按钮；不得用“默认禁用认证”冒充已认证；不得用本地假数据冒充团队/多端能力。

六、完成定义（DoD）与验收
- 认证/安全：默认首次 setup→login，未认证访问受保护页面/API/Agent 代理/SSE 被拒；登出/改密使旧会话失效；登录限速/CSRF/HttpOnly/Secure/SameSite；Basic Auth 可启停并可保护静态/API；无明文密码/会话泄露；条款/源码/许可入口可用；Cobble 品牌/合规通过。
- IA/视觉：统一导航无重复/死链；主题浅/深/系统、Cobble 开机动画、响应式 1440/1024/390；对话/管理/认证/工作区/题库/旧页面视觉与 03a/03b 清单对齐（核心页面截图/视觉回归记录）；聊天区表面颜色一致；无溢出/pageerror/失败 API。
- 管理：`agents` 为 4 角色深度编辑器（提示词/版本/diff/恢复/预览/模型/预算/角色可见性/启停/审计），旧 BFF AgentProfile 不混淆；Workspace 会话/全局文件 CRUD 安全；Contest Import/题库可导入并加入草稿/附件；Tools/MCP/Skills/Settings 统一入口；旧 BFF MCP 迁移/只读兼容，旧工具/旧任务分区清晰；`models` 如实区分两套配置（桥接留阶段 5）。
- 对话：角色/模型/附件/题库/研究/outcome/子 Agent rail/审批详情/文件聚合/WriteUP/截图/停止/打断/刷新恢复/错误/移动端等阶段 1–3 能力不回归并像素级打磨；无死按钮。
- 测试/门禁真实通过；`phase-4.md` 完整；provenance/AGPL/品牌/条款记录完整；Git 干净可审计。

七、交付后的交接
- 本轮只交付阶段 4。完成后把 `docs/prtseek-replication/status/phase-4.md`、主要 diff/文件、schema v20/迁移、API/路由/认证/角色编辑/工作区/题库/旧 BFF 迁移摘要、测试/视觉/移动端结果、未完成项/偏差、阶段 5 接入点（ModelProfile 桥接/Agent profile、模型池/重试、自动 ZIP、浏览器代理/流式、Frida、Traffic FTS、MCP 长驻、CI/发布）整理在最终答复中。
- 阶段 5 提示词将在本轮交付后另行生成（Tier 1 收口/CTF 基准/安全/CI/发布 + 模型/运维长尾）；本阶段只留扩展点，不提前实现阶段 5。
```
