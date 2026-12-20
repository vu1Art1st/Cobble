# 03a · UI/UX 像素级复刻清单（prtseek v2.1.0 基准）

> 目标：把 prtseek 当前用户可感知的工作台体验拆成可验收的页面/组件/交互/视觉条目，作为 P4 的实施与验收清单。
> 基线：`var/ref/prtseek/web`（Next 16.2.9 + React 19.2.7 + Tailwind 4.1.5 + shadcn/radix + Zustand；10 页面）；证据主要来自 `var/analysis/prtseek-web.md` 与对 `web/src` 的只读核对。
> 范围说明：**“像素级”指信息架构、布局尺寸、组件形态、状态表达、交互流程与视觉语言的对等**；不复制品牌/Logo（PRTS 风格）、登录《使用须知》法律文本与既有缺陷（无 token 流、无消息级操作等）。若要连缺陷也逐像素复刻，需另行声明。

---

## 0. 复刻边界与总判断

| 项 | 结论 |
|---|---|
| prtseek 当前 UI 的实际范围 | **10 个页面**：`/login`、`/setup`、`/chat`、`/contest-import`、`/function/workspace`、`/settings`、`/system/{agents,llm,tools,skills}`；`/`→`/chat`；404。侧边栏 8 项。**没有** MCP/通知/调度/任务/发现/证据/报告/审计/日志/更新页面。 |
| 与 Cobble 当前 UI 的关系 | Cobble 有 12 路由（overview/conversations/tasks/challenges/graph/reports/evidence/tools/models/mcp/agents/settings）与更完整的治理页；**缺**：prtseek 风格的对话工作台、Agents 深度编辑、LLM 池/重试/思考验证、Skills 页、Workspace 页、Contest Import 页、Login/Setup/Auth、更新提示/开机动画/主题系统。 |
| Cobble 应保留的页面 | `overview/tasks/challenges/graph/reports/evidence` 是 Cobble 的比赛/治理优势，不应为了“像 prtseek”删除；应作为“Cobble 侧栏分组”与 prtseek 风格页面并存。 |
| 建议的最终 IA | **工作**：概览、对话、任务、题目、题库/取题、图谱；**产出**：报告、证据、文件工作区；**能力**：工具、技能、模型、MCP、Agent；**系统**：设置、审计/日志、更新。对话为默认入口。具体分组可由产品定，但对话/会话必须是一等公民。 |
| 建议的技术策略 | 保留 Cobble Vite/React 18 + React Query 底座以减少迁移风险；以 prtseek 的**信息架构 + 交互状态机 + 视觉令牌 + 组件形态**为规格重写/扩建页面，不必切换到 Next.js。若追求 DOM/CSS 级复刻，优先统一 Tailwind 4 + Radix/shadcn 组件层与设计令牌。 |

---

## 1. 视觉系统与布局基线（必须对齐的“像素参数”）

> **参考基线提醒**：`docs/images/prtseek-login.png` 为旧版/不同主题截图（浅色身份卡、建筑线稿、PRTS 徽标），与当前代码（深色渐变身份卡、PrtsMark 菱形、48px 网格、琥珀切角按钮）不一致；**像素基准应来自当前源码 + 实机运行截图（`scripts/check-ui.cjs` 的 `.dev/ui-check/` 或自行实机截取），不要拿 README 截图当基线**（`var/analysis/prtseek-web.md` §6.5）。

### 1.1 设计令牌（来自 `web/src/styles/prtsseek.css:3-84`、`chat-workspace.module.css:1-12`）

| Token | 浅色 | 深色 | 用途 |
|---|---|---|---|
| `--background` | `#edf0ed` | `#0e1416` | 页面底色 |
| `--card` / `--sidebar` | `#f8f9f6` | `#141d20` | 卡片/侧栏/聊天工作区统一表面 |
| `--foreground` | `#20272a` | `#e5ece8` | 正文 |
| `--muted-foreground` | `#627176` | `#98aaa6` | 次要文本 |
| `--primary` / `--prts-signal` | `#d89b27` | `#e3a62d` | 信号黄：主操作、顶边线、激活、live 状态 |
| `--ring` / `--prts-cyan` | `#359c9b` | `#4bb6b1` | 青色：焦点/链接/辅助 |
| `--border` | `#bdc7c4` | `#314145` | 1px 边 |
| `--input` | `#aab9b6` | `#3a4a4e` | 输入边 |
| `--destructive` | `#dc2626` 附近 | `#f87171` | 错误/危险/失败 |
| 圆角 | `1–2px`（全局覆盖 `[data-slot]`） | 同 | 战术终端硬边；无阴影 |
| 阴影 | 全部 `none` | 同 | 不做浮层阴影；用边线/底色区分 |
| 字体 | Geist 系（离线占位）；body 13px/1.65；聊天正文 17px/1.85；输入 17px/1.75 | 同 | 标题/标签/代码大量 mono；大写+`.08em` 字距 |

### 1.2 全局壳层尺寸

| 元素 | 规格 | 备注 |
|---|---|---|
| 顶栏 | 高 64px；sticky top 0；`border-top: 2px solid signal`；背景 card；右侧 mono 小字 `TACTICAL // CTF`；左侧 SidebarTrigger + 页面标题/一键拉题 | `main-content.tsx`；`prtsseek.css:328-342,829-850,956-959` |
| 应用侧栏 | 宽 264px，折叠 56px；移动端 288px Sheet；Ctrl/Cmd+B 折叠；顶部品牌、8 项导航、底部用户菜单 | `layout.tsx:26-29`；`sidebar-items.ts:41-55` |
| 页面内容 | 默认 padding 24px；<768px 16px；chat/skills 用 `data-content-padding=false` 全高 | `prtsseek.css:397-407,1067-1068` |
| 会话列 | 250px；头部（会话管理+刷新/新对话/搜索）+ 滚动列表 | `prtsseek.css:976-994` |
| 聊天主区 | `calc(100dvh - 64px)`；missionBar（≥42px）→概览条→转录 `max-w-4xl`（896px）+px-4→Composer/模型条 `max-w-4xl` | `chat-workspace.module.css` |
| 子 Agent 右栏 | `minmax(260px, 320px)`；仅 `delegations.length>0` 出现；左侧分隔线+顶边 2px signal | `chat-workspace.module.css:177-197` |
| 移动端断点 | 768px；侧栏变 Sheet；会话列互斥显示；子 Agent 栏落到正文下方 `max-height:42dvh`；按钮最小高 44px；输入/选择 16px 防 iOS 缩放 | `prtsseek.css:1013-1033`；`chat-workspace.module.css:952-1082` |
| 聊天背景一致性 | 会话列、工作区、主区、Composer、textarea 必须同为 card 色 | prtseek `check-ui.cjs:93-112` 强断言；Cobble 应纳入视觉回归 |

### 1.3 主题、动效与全局反馈

- 主题：`light → dark → system` 循环（cookie/本地持久化，首屏防闪烁脚本）；预设/字体切换在 prtseek 无入口，不建议复刻其“假入口”。
- 开机动画：2s（PRTS 标记描边 → wordmark/进度条；可跳过/Esc；reduced-motion 600ms；每次硬加载/登录成功/退出重播；SPA 不重播）。Cobble 可保留 Cobble 品牌做等价动画，不复制 PRTS 标记。
- 构建更新提示：每 30s/focus/visibility 比对 `/api/health.build_id`；fixed top 居中；文案提示保存输入 + “刷新加载新版”；保留草稿。
- 错误/空/加载：统一 inline 错误（code→中文 + 技术详情折叠）、EmptyState、loading 文案、toast（sonner）、二次确认（AlertDialog/confirm）。

---

## 2. 页面/路由映射（prtseek ↔ Cobble）

| prtseek 页面 | 关键内容 | Cobble 对应 | 现状 | 复刻动作 |
|---|---|---|---|---|
| `/login` | 双栏身份卡+登录表单；用户名固定；《使用须知》弹窗；错误；版本号 | 无 | **缺失** | 新增登录；用 Cobble 品牌/自有合规文本；实现首次初始化/锁定/重试 |
| `/setup` | 首次初始化密码（≥8 位；失败关闭入口防覆盖） | 无 | **缺失** | 新增初始化流；与后端认证一起做 |
| `/chat` | 会话列表+对话+概览+子 Agent 栏+Composer+模型/思考条+审批/旁路 | `conversations` | **部分**（仅文本壳） | 重做为 prtseek 交互模型；补工具/流式/附件/Agent 选择/子任务/审批详情 |
| `/contest-import` | 取题书签/CTFd/当前题面、题库本机列表、导入 | `challenges` 的 bundle 导入 | **部分/缺失** | 新增题库页/导入闭环；可先做服务端导入，后做书签 |
| `/function/workspace` | 文件列表/面包屑/编辑/上传/下载/删除/新建目录 | 无（只有 evidence 下载） | **缺失** | 复用 BFF workspace API，新增页面；扩展重命名/搜索/预览 |
| `/settings` | 主题、发送键位、Basic Auth | `settings` | **部分**（仅 retention） | 扩建设置分组；补主题/发送键位/认证/更新/日志等 |
| `/system/agents` | 4 角色卡+Sheet 深度编辑器 | `agents` | **部分**（基础表单） | 扩为角色卡+Tab 编辑器（提示词/版本/变量/预览/对比/收尾/可见性/模型/运行） |
| `/system/llm` | profile 列表/编辑器/测试并保存/模型发现 | `models` | **领先/部分**（配置与解析更强；无池/重试/思考验证） | 保留现有；补池/健康/重试/用量/思考强度验证；按 prtseek 表单布局重排 |
| `/system/tools` | 系统/自定义两 Tab、卡片、编辑器、测试运行 | `tools` | **部分**（定义/审批/执行，无自定义工具） | 保留治理；补自定义工具、Agent 绑定、测试、流量门控；与 ToolBroker 统一 |
| `/system/skills` | 总览/文件树/编辑/上传/visibility/MCP 关联/使用 | 无 | **缺失** | 新增 Skills 页；先接浅层卡片，再升级 SKILL.md/脚本 |
| Cobble 专属 | overview/tasks/challenges/graph/reports/evidence/mcp | 保留 | **已有/部分** | 保留并接入新 Agent 数据；MCP 补 stdio UI；报告补证据选择 |

---

## 3. `/chat` 对话工作台验收清单

**图例**：`[有]` Cobble 已有可复用；`[缺]` 无；`[改]` 有但需重构；`[后]` 依赖后端先做。

### 3.1 整体布局与状态机

| ID | 验收项 | 现状 | 说明/证据 |
|---|---|---|---|
| UX-CHAT-01 | 最多四栏：264px 应用侧栏 + 250px 会话列 + 主区 + 条件子 Agent 栏（260–320px） | [改] | `chat-workspace.module.css`；Cobble 当前三栏且无子 Agent 栏 |
| UX-CHAT-02 | 默认入口 `/chat`（无会话时为草稿态；有会话时恢复最近/URL `?c=`/localStorage） | [改] | 草稿态居中 max-w-3xl；`/chat?c=<id>` 恢复；子会话同列表 |
| UX-CHAT-03 | 运行态/空闲态/错误态/加载态/空态齐全；默认未发送时无欢迎语但 composer 有提示 | [缺] | 草稿/恢复/错误；Cobble 台账 |
| UX-CHAT-04 | 轮询：运行 1s / 空闲 3s / 隐藏 10s；每 tick 并行拉 messages(增量)/overview/delegations；失败保留 error 条并自动重试 | [后] | 若保留 SSE，可改为事件驱动，但“步骤级/断线补偿”必须等价；prtseek 是 3 请求轮询 |
| UX-CHAT-05 | 首屏历史 200 条 + `loadOlder` 向前分页 + `hasMore`；滚动跟随（80px 阈值）+ 加载旧消息不被拉底 | [改] | Cobble 有类似滚动锚点/IntersectionObserver；需补游标与真实分页 |
| UX-CHAT-06 | 刷新/断线后恢复会话、消息、概览、子任务、模型覆盖 | [改] | 依赖后端持久化与 URL 恢复 |

### 3.2 会话列表

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-10 | 头部“会话管理”+刷新 + 全宽“新对话”+搜索（标题/Agent） | [改] | Cobble 搜索/新建已有；补刷新/布局 |
| UX-CHAT-11 | 条目：标题（空回退）/agent_key·运行中或已保存/更新时间/token；激活左 2px 主色边 | [改] | 补 token/agent/状态徽标 |
| UX-CHAT-12 | 置顶（★）、重命名（prompt 或行内）、删除（confirm 警告含工作区） | [缺] | Cobble 只有重命名（行内） |
| UX-CHAT-13 | 服务端排序：pinned desc、updated desc、id desc；无归档/分组/未读 | [缺] | 需 API 支持 pin/delete/排序列 |
| UX-CHAT-14 | 移动端“会话管理/返回对话”切换单列 | [改] | Cobble 已有 mobile drawer，交互对齐 |

### 3.3 Composer 与附件

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-20 | 多行 textarea 自适应（min 46px）；Enter/Shift+Enter 或 Ctrl+Enter 两种模式（设置可切，IME 不误发） | [改] | Cobble 已有 Enter/Shift+Enter；补设置项/IME/按钮状态 |
| UX-CHAT-21 | 回形针多选 + 拖拽（高亮态）+ 芯片/删除；按 name:size:lastModified 去重 | [缺] | Cobble 回形针 disabled |
| UX-CHAT-22 | 附件上传到会话 `uploads/`、发送时带绝对路径；失败重试复用已上传回执 | [缺] | 依赖后端会话附件 API |
| UX-CHAT-23 | “题库”按钮：选择题目→题面拼到输入、附件加入草稿 | [缺] | 依赖题库功能 |
| UX-CHAT-24 | 输入框 focus 信号黄边+光环；drag-over 高亮；发送按钮反色；运行中显示“停止当前回复”+提示行 | [改] | 视觉令牌对齐 |
| UX-CHAT-25 | 运行中发送=打断并发送；title/aria 切“打断当前回复并发送”；等待旧轮释放（≤15s）失败给出提示 | [后] | 依赖后端 interrupt 语义 |
| UX-CHAT-26 | 发送失败不清空输入/附件；刷新丢失草稿（prtseek 现状）→ Cobble 可改进为草稿持久化，但需产品确认 | [改] | 至少保证失败不丢输入 |

### 3.4 Agent/模型/思考强度

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-30 | 草稿态 AgentPicker（4 角色，名称/key/描述）；已有会话不可换角色 | [缺] | 依赖四角色 |
| UX-CHAT-31 | 底部模型条：显示实际模型；菜单列默认+profiles+“添加模型配置…”；会话内可切并持久化 | [改] | Cobble 会话模型覆盖在 inspector；提到输入区下方 |
| UX-CHAT-32 | 思考强度选择：模型默认 + 已确认 efforts；选择非默认前验证；下一轮生效；失败 toast | [缺] | 依赖能力探测 API |
| UX-CHAT-33 | 无配置时发送触发“配置模型”弹窗并中止发送；首个配置自动默认 | [缺] | 依赖模型配置 |
| UX-CHAT-34 | 模型配置变化后聊天页即时刷新（事件/Query invalidation） | [改] | Cobble React Query 可 invalidation |

### 3.5 概览、目标报告、文件与归档

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-40 | missionBar：`CTF CONTROL / SESSION #id` + agent_key + 运行中/待命 | [缺] | 新增 |
| UX-CHAT-41 | 概览条：执行态/目标态/本轮耗时/累计 Token/缓存读取/结束原因/调用 x/limit/活动子任务/最近动态 | [缺] | 依赖概览 API/运行账本 |
| UX-CHAT-42 | 目标报告 details：验收条件/验证等级/验证记录/证据 #conv/id；artifacts 也展示（可改进） | [缺] | 依赖 report_outcome |
| UX-CHAT-43 | “会话文件”弹窗：树内附件/产物/证据、预览/下载、打开工作区、刷新、truncated 提示、空态 | [缺] | 依赖会话文件 API；可复用 BFF evidence/workspace |
| UX-CHAT-44 | 单轮≥4h/timed_out 自动 ZIP 留档并出现“本轮已留档”活动；可在会话文件下载 | [缺] | 依赖自动归档 |
| UX-CHAT-45 | 状态字典：执行 11 态/目标 4 态/验证 4 级/结束原因 24 项的文案与颜色 | [缺] | 统一 i18n 字典；避免 enum 裸露 |

### 3.6 Transcript 执行轨迹（核心）

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-50 | 活动按 seq 增量合并/去重；同 worker 连续文本/thinking 合并；`round` 分隔线 | [缺] | 需活动事件模型 |
| UX-CHAT-51 | 用户消息：`OPERATOR / 你` + 时间 + 全文（懒取 detail）+ 附件芯片（文件名/大小/title 路径） | [改] | Cobble 有 user turn；补附件/懒详情/样式 |
| UX-CHAT-52 | Answer：`RESULT` + Markdown（GFM、表格横向滚动、代码块、新窗口链接）；错误态红色纯文本；**不可折叠**；摘要→全文懒加载 | [改] | Cobble Markdown 已有；补懒详情/结果标签 |
| UX-CHAT-53 | ToolBlock：单行命令预览（Bash 提取 command）；状态 执行中/✓/✕；展开拉取 use+result 详情，`【命令】/【输出】`，40dvh 滚动，空输出/加载失败占位；并行工具按 tool_use_id 配对 | [缺] | 核心差距；需活动子类型与详情 API |
| UX-CHAT-54 | MessageBlock：执行流中 thinking/text 合并折叠行；含推理标记；展开显示 `【推理】/【说明】/【总结】` | [缺] | 同上 |
| UX-CHAT-55 | 审批卡：amber 左边、工具名/#id、允许/拒绝、已决/超时/只读历史；展开审批详情；pending 状态二次确认防重复 | [改] | Cobble 有审批卡（简单版）；需展开详情与状态刷新 |
| UX-CHAT-56 | 实时标识 `RECEIVING / 实时接收中`（reduced-motion 关闭动画）；新消息无“思考中”占位（prtseek 缺陷，可选改进） | [缺] | 建议改进而非照抄空白 |
| UX-CHAT-57 | 顶部 `加载更早记录`；无虚拟列表（可改进）；长内容按需加载 | [改] | Cobble 有加载更早；需真实分页 |
| UX-CHAT-58 | 审批详情：脚本快照/模型审查输入/执行结果/指纹/correlation；pending 时 5s 轮询 | [缺] | 依赖后端审批详情字段 |

### 3.7 子 Agent 侧栏与旁路提问

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-60 | 条件侧栏：标题/活动计数；卡片运行中默认展开、已结束折叠；状态点/agent_key/state/标题/目标/最近 8 条动态/查看子会话新标签 | [缺] | 依赖派发树 + 子会话活动 API |
| UX-CHAT-61 | 递归后代平铺；`running` 实时覆盖；无手动折叠整栏（可改进） | [缺] | 同上 |
| UX-CHAT-62 | 审批旁路提问 `/btw`：桌面 38% 可拖拽面板 / 移动 Drawer 85svh；SSE+2s 轮询；历史分页 20；清空确认；独立无工具 | [缺] | P2；prtseek 仅在审批详情入口 |
| UX-CHAT-63 | 主输入框无 `/btw` 入口（prtseek 现状）；Cobble 可做成全局旁路问答（改进项） | [缺] | 产品决策 |

### 3.8 停止/继续/降级/错误

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CHAT-70 | 停止是异步的：请求后不改 running，等轮询/事件确认；无运行时提示 idle | [改] | Cobble cancel 已有；对齐交互 |
| UX-CHAT-71 | 无“继续”按钮：停止/失败后再发消息即新一轮；不自动重放工具；研究记忆自动重载 | [后] | 前端无需专门按钮；需后端行为 |
| UX-CHAT-72 | 仅文字问答：自动降级、概览/状态显示、x/1、提示/失败/超时/停止文案 | [缺] | 降级链路 |
| UX-CHAT-73 | 错误/重试矩阵：轮询错误自动重试、发送/停止/改模型 toast、审批/详情重试、会话文件内联 | [改] | 统一 ErrorNotice/Toast |

---

## 4. 管理页验收清单

### 4.1 Agents 管理

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-AG-01 | 4 张角色卡（phase/key/name/desc；未初始化/已停用提示；搜索无结果；配置 Sheet） | [改] | 从简单表单改为角色卡+Sheet |
| UX-AG-02 | 编辑器 Tabs：配置与提示词 / 收尾提示词 / MCP / Skill / Tools（+触发展示条件同 prtseek 或按 Cobble 需要） | [缺] | Cobble 当前单页表单 |
| UX-AG-03 | 运行配置：默认模型（follow/profile）、最大循环次数、运行时长；保存配置即时生效 | [改] | 字段已有；对齐 UI 分组 |
| UX-AG-04 | 变量芯片 + 提示词 textarea + 预览渲染（后端替换）+ 保存新版本 + 恢复默认 | [缺] | 需模板变量/预览/版本 API |
| UX-AG-05 | 版本历史（当前标记、查看、与当前 LCS diff、加载到编辑器）；保存/重置无二次确认 | [缺] | 可补确认（改进） |
| UX-AG-06 | 收尾提示词：per-run + task-timeout 两套（正文/轮数/保存/恢复/内置默认只读） | [缺] | Cobble 无 wrapup |
| UX-AG-07 | 可见性：MCP/Skill/Tools 勾选即时保存；CTF 角色仅显示流量+自定义工具；流量门控提示 | [缺] | 依赖后端可见性/绑定 + 工具 |
| UX-AG-08 | 网络搜索/交互式 Shell 开关及门控提示（Cobble 可改为实际可配置入口，避免 prtseek“系统配置”死链） | [缺] | 依赖后端能力 |
| UX-AG-09 | 自定义 Agent 入口/触发 Tab：prtseek 当前不可达；Cobble 若要“全部能力”需决定是否恢复 | [休眠] | 首期可不做；若做，与四角色并存 |
| UX-AG-10 | 未保存离开提示：prtseek 无；Cobble 应补 dirty 确认（改进） | [改] | 体验/防丢 |

### 4.2 LLM 管理

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-LLM-01 | 列表：名称/默认 Badge/model·format/压缩工作窗口/设为默认/编辑/删除（确认） | [改] | Cobble 模型页已有，需对齐信息/布局 |
| UX-LLM-02 | 编辑器：接口类型 3 种、Base URL、API Key（已保存 hint）、模型+“获取模型”+浏览/搜索/选择、配置名、设为默认 | [改] | Cobble 已有大部分 |
| UX-LLM-03 | 高级折叠：流式/代理/会话头/默认思考强度/思考模式/上下文容量 K/输出上限/字段选择 | [改] | Cobble 字段已有；UI 重排 |
| UX-LLM-04 | “测试并保存”：必须通过真实连接 + 工具调用往返（nonce）；展示延迟；失败阻断保存 | [改] | Cobble probe 真实；需补工具往返（可选） |
| UX-LLM-05 | 池/健康/重试/限流/用量：prtseek 后端有但无 UI；Cobble 已有 health；建议补池/重试/用量页 | [改/可选] | 优于 prtseek 的增强项 |
| UX-LLM-06 | 删除默认保护/最后一个配置保护；关闭弹窗不丢内容提示（改进） | [改] | 防误操作 |

### 4.3 工具管理

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-TOOL-01 | 两 Tab：系统工具/自定义工具；网格卡片（key/来源/deferred/停用/调用数/描述/Agent 徽标）；搜索；空态 | [改] | Cobble Tools 页是表格+执行表单；可兼容保留治理表 |
| UX-TOOL-02 | 系统工具编辑：绑定 Agent、启用、描述、参数（只读 name/type/required；可改 desc/default）、保存/恢复默认；流量门控 | [缺] | 需工具覆盖/绑定 API（core 已有 DB tools；BFF 需暴露） |
| UX-TOOL-03 | 自定义工具编辑器：key/描述/类型（shell/command/script/http）/模板/参数 schema/deferred/绑定/启用/测试运行/保存/删除 | [缺] | 依赖 ToolBroker 自定义工具 |
| UX-TOOL-04 | 测试运行使用当前未保存表单，输出/错误展示；不保存 | [缺] | 依赖执行 API |
| UX-TOOL-05 | 删除二次确认（prtseek 缺；Cobble 应补）；保存后刷新；schema 校验提示 | [改] | 质量改进 |
| UX-TOOL-06 | 保留 Cobble 的 allowlist 审批/执行/审计链/运行记录（prtseek 无）；与页面整合，不丢失 | [有] | 这是 Cobble 优势 |

### 4.4 技能库

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-SKILL-01 | 左侧 256px 文件树：新建 Skill/上传 zip/展开/新建文件/目录/删除/调用次数；右侧总览或详情 | [缺] | 新增页面；依赖技能文件 API |
| UX-SKILL-02 | 总览：总数/累计调用/未使用/未命中；调用排行/最近调用/未使用列表 | [缺] | 依赖使用统计/miss |
| UX-SKILL-03 | 详情：描述/License/Compat；调用统计/Agent；关联 MCP（加载时解锁）；按 Agent 可见性 | [缺] | 依赖技能模型 |
| UX-SKILL-04 | 文件编辑：面包屑+保存；切换丢未保存（建议加提示）；新建 Skill Sheet（name/desc/license/compat/正文/MCP/可见性） | [缺] | 依赖技能文件 API |
| UX-SKILL-05 | 删除确认（Skill/目录/文件）；上传 cover 确认；缺页提示修正（prtseek “MCP 页”死链） | [缺] | 质量改进 |

### 4.5 设置

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-SET-01 | 主题（light/dark/system） | [缺] | 与设计系统一起做 |
| UX-SET-02 | 发送快捷键（两种模式；即时生效） | [缺] | 与 composer 一起 |
| UX-SET-03 | HTTP Basic Auth 卡片（启用/用户名/密码/说明/保存/重新加载） | [缺] | 可后置；若做认证必须做 |
| UX-SET-04 | Cobble 额外：运行环境/数据/日志/并发/保留/安全/更新/上下文策略；建议补齐 prtseek 缺失的“系统配置”页 | [改] | 避免 prtseek 死链；作为增强 |
| UX-SET-05 | 账号/改密/登出/会话管理/审计/日志/通知/更新（prtseek 大多缺；Cobble 可按需补） | [缺] | 优先级 P2/P3 |

### 4.6 文件工作区

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-WS-01 | 头部面包屑（工作空间→各级）+ 新建文件夹 + 上传 + 刷新 | [缺] | 新增页面；BFF workspace API 已有类似（需确认） |
| UX-WS-02 | 表格：名称/大小/修改时间/操作；目录进入；文件下载/删除（confirm）；空/加载 | [缺] | 同上 |
| UX-WS-03 | 文件编辑 Sheet：二进制/过大提示+下载；文本 textarea（mono）+ 未保存/已同步 + 保存/下载；关闭丢未保存（建议提示） | [缺] | 同上 |
| UX-WS-04 | 上传多文件；路径/刷新语义改进：URL 同步、重命名/移动/搜索/Markdown 预览 | [缺] | 优于 prtseek 的增强项 |
| UX-WS-05 | 安全：根目录排除 DB/traffic/evidence/归档；路径校验；只读根/配额提示 | [决策] | **不要复制 prtseek 的“工作区=数据根”缺陷** |

### 4.7 一键拉题/题库

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-CI-01 | 入口：侧栏 + 聊天顶栏“一键拉题”+ Composer“题库” | [缺] | 新增 |
| UX-CI-02 | 取题页：赛事 URL/打开官网、书签拖拽/复制、CTFd/当前题面模式、连接状态、题目列表/全选、导入进度/失败汇总、本机题目/移除 | [缺] | 可先做“服务端导入/本地目录/CTFd API”，书签后置 |
| UX-CI-03 | 题包校验：≤32 附件/≤64MiB/标题/描述/来源/文件名；浏览器 IndexedDB 或服务端存储 | [缺] | 明确本地 vs 服务端语义（prtseek 纯本地）；建议 Cobble 存服务端以便多端/审计 |
| UX-CI-04 | 选择题目→题面插入输入+附件加入草稿 | [缺] | 与 Composer 附件打通 |
| UX-CI-05 | 风险：弹窗拦截/第三方 CORS/页面结构变化；提供回退说明 | [缺] | 产品文案 |

### 4.8 登录/初始化/认证

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-AUTH-01 | `/setup` 首次初始化：密码≥8+确认；已初始化重定向；后端不可用关闭入口防覆盖 | [缺] | 与后端 auth 一起做 |
| UX-AUTH-02 | `/login` 双栏身份卡+表单：用户名（固定/可配）、密码、错误统一、已登录跳转 | [缺] | 用 Cobble 品牌；不复制 PRTS 视觉资产/须知 |
| UX-AUTH-03 | 登录后拦截器/401 清 token 跳登录；路由守卫；退出清 token | [缺] | 前端路由/HTTP 层统一 |
| UX-AUTH-04 | 改密 Dialog（当前/新/确认；字段校验；改密后旧 token 处理——Cobble 应可撤销） | [缺] | 优于 prtseek 的“旧 token 仍有效” |
| UX-AUTH-05 | Basic Auth 卡片（设置页）；网关 401 挑战；开发代理提示 | [缺] | 可后置 |
| UX-AUTH-06 | 合规文本：Cobble 自有《使用须知》/免责声明（不要复制 prtseek 冲突条款）；勾选/滚动逻辑可参考但需法务审阅 | [决策] | 法务 |

---

## 5. 视觉/动效/响应式/可访问性验收

| ID | 验收项 | 现状 | 说明 |
|---|---|---|---|
| UX-VIS-01 | 浅/深主题全站令牌一致；聊天工作区内部统一 card 表面；无硬编码色 | [改] | 对齐 §1.1；用 CSS 变量 |
| UX-VIS-02 | 1–2px 圆角、无阴影、切角按钮/侧栏、网格背景、mono 标签、信号黄顶线/激活、青色焦点 | [改] | 设计系统层统一；不复制 PRTS 标志/图形 |
| UX-VIS-03 | 顶栏/侧栏/会话列/子 Agent 栏尺寸与断点（1440/1024/390）无溢出 | [改] | Playwright 三视口 + 截图对比 |
| UX-VIS-04 | 移动端：侧栏 Sheet、会话列互斥、子 Agent 栏下移、按钮≥44px、输入 16px、safe-area | [改] | 对齐 `prtsseek.css:1013-1033` 等 |
| UX-VIS-05 | 开机动画（品牌化，2s，可跳过/Esc，reduced-motion 600ms，硬加载重播） | [缺] | 可选；不影响功能验收 |
| UX-VIS-06 | 更新提示（build id 比对，保留草稿，刷新） | [缺] | 与构建/health 打通 |
| UX-VIS-07 | 动效克制：live 脉冲、切角/边框、toast；reduced-motion 关闭 | [改] |  |
| UX-VIS-08 | 可访问性：aria-label/title、键盘可达、focus 可见、IME、对比度、空态/错误可读；data-testid 覆盖 | [有/改] | Cobble 已有较好基础；补齐新组件 |
| UX-VIS-09 | 无“死链提示”（如 prtseek 的“系统配置/MCP 页”不存在）；所有提示指向真实入口 | [改] | 质量改进 |
| UX-VIS-10 | 文案：中文单语（Cobble 现为中文）；错误 code→中文+技术详情；状态枚举统一；不混英文（除技术标识） | [有/改] | 扩展 i18n 字典；新增 prtseek 状态词 |

---

## 6. “像素级”实施与验收方法（建议）

1. **先取参考基线**：在受控环境运行 prtseek v2.1.0（Docker/发行包），按 1440×900、1024×768、390×844 三视口、浅/深主题，为 10 个页面 + 关键状态（草稿/运行中/子 Agent/审批/空/错误/移动端）截取参考图，保存到 `var/evidence/prtseek-reference/`（不入库）。
2. **建立组件映射表**：prtseek 组件（`chat-workspace.module.css`、`transcript.tsx`、`conversation-list.tsx`、`conversation-overview.tsx`、`approval-records.tsx`、`side-question-workspace.tsx`、`agent-editor.tsx`、`model-settings.tsx`、`tools/page.tsx`、`skills/page.tsx`、`workspace/page.tsx`、`contest-import/page.tsx`）→ Cobble 组件/新增组件；每个组件写清 props/事件/状态/可访问性。
3. **视觉回归**：Cobble 用 Playwright 对 12+ 页面逐页截图，按视口/主题与参考图做像素 diff（允许字体/系统渲染差异；关键布局/颜色/间距阈值另定）；对 prtseek `check-ui.cjs` 的强断言（聊天区各表面同底色）逐条复刻。
4. **交互行为测试**：每个清单 ID 至少一个 `data-testid` 与 Playwright 用例；重点：草稿→创建→发送→运行→子 Agent→wait/cancel→审批→停止→继续；附件上传/重试；模型/思考切换；历史分页；移动端抽屉。
5. **“功能未就绪不放假按钮”**：prtseek 自身有多处死链/不可达（MCP 页、系统配置）；Cobble 新增按钮必须接真实后端或显式禁用并说明，不能用 mock 冒充。
6. **品牌与合规**：以 Cobble 品牌/文案替换 PRTS/“研究终端”等；不复制 logo/图标/《使用须知》；法务确认后再定文案。
7. **分期**：先完成“对话主壳 + 轨迹 + 概览/文件 + Agents 深度编辑 + Skills/Workspace/登录”的 P4a；再补 LLM 池/思考验证、Tool 自定义、Contest Import、旁路提问、开机/更新等 P4b；Cobble 专属页面与新 Agent 数据接续在 P4c。

---

## 7. 明确不照抄的 prtseek UI 缺陷/资产

> 逐项可勾选的 AC-01..AC-63 清单及 Cobble 增量验收见 [`03b-acceptance-checklist.md`](03b-acceptance-checklist.md)。
> 品牌/PRTS 图形/《使用须知》/第三方截图的具体合规处理见 [`07-final-p0-p5-m0-m5-plan.md`](07-final-p0-p5-m0-m5-plan.md) §5。

- **无 token 流/无“思考中”占位**：新消息后可能空白 ≤1s+步骤落库时间；Cobble 可改为流式/占位，但需保持“步骤级/可回放”语义。
- **无消息级操作**：复制/重试/编辑/分支/引用都没有；可改进。
- **首条消息后左侧会话标题可能不刷新**；**草稿不持久化**；**子会话无层级标识**；**审批 pendingId 靠 summary 正则**；**目标报告不展示 artifacts**；**文件列表 kind 排序与注释不一致**；**移动端工具 Sheet 30vw/技能左树 256px 可能溢出**；**删除无确认（自定义工具）**；**死链“系统配置/MCP 页”**。
- **安全缺陷**：工作区根=数据目录；登录须知与真实用途冲突；品牌/截图第三方 IP；JWT 不可撤销/非 HttpOnly；CORS 通配；无速率限制。
- **无独立页面但后台存在**：MCP 管理、toolpacks、通知、调度、findings/报告/证据/任务/审计/日志/更新——若用户要“全部能力”，建议把这些做成**可用的正式页面**，而不是复刻 prtseek 的缺失。
