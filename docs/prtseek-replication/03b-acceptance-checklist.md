# 03b · 像素级复刻验收清单（AC-01..AC-63）

> 本清单从 prtseek v2.1.0 的实际 UI/交互基线抽取，用于 P4 的逐项验收；原始来源 `var/analysis/prtseek-web.md` §10。
> 标记：★ = prtseek `scripts/check-ui.cjs` 已自动覆盖的强断言；◆ = 可由人工/API/脚本直接验证的硬指标；◇ = 视觉/体验项，建议截图对比。
> 重要：清单中部分条目描述的是 **prtseek 当前实现（包括已知缺陷）**，如“无消息复制/重试/编辑”“无 token 打字机”“自定义工具删除无确认”“加载中可能误报未初始化”“URL 不随工作区导航更新”等。Cobble 复刻时应逐项标记为：**照抄（像素级）** 或 **改进（修复缺陷）**，不要默认把缺陷当需求。
> 本清单未覆盖 Cobble 专属页面（overview/tasks/challenges/graph/reports/evidence/mcp）与认证/RBAC 增强；见文末“Cobble 增量验收”。

---

## 1. prtseek 基线验收清单（AC-01..AC-63）

### 1.1 基线清单（原 prtseek-web §10）

> 建议按编号作为差距矩阵/验收单条目。★ = `check-ui.cjs` 已自动覆盖；◆ = 可由人工/API 直接验证的硬指标；◇ = 视觉/体验主观项（建议截图对比）。

### A. 壳层 / 登录 / 主题 / 动画 / 更新

- [ ] AC-01 ◆ 访问 `/` 落到 `/chat`；未登录访问 `/chat` 最终到 `/login`；已登录访问 `/login` 到 `/chat`。
- [ ] AC-02 ★ 首次打开 `/login` 时 `.prts-boot[data-playing="true"]` 以 `:modal` 出现并播放动画；2s（reduced-motion 600ms）内自动卸载；登录成功（硬跳转）与退出登录后再次播放；站内 Link 导航（settings↔chat）不重播（`check-ui.cjs:67-90,127-139`）。
- [ ] AC-03 ★ 开机动画可由 Esc 或点击"跳过 / SKIP"关闭；reduced-motion 下动画名为 none 且 <1.5s 结束（`check-ui.cjs:154-165`）。
- [ ] AC-04 ◆ 登录页用户名只读 `prtseek`；密码空或未勾选《使用须知》时提交按钮禁用；勾选可直接生效；点《使用须知》滚动到底部才可点"我已阅读并同意全部条款"；登录失败显示"用户名或密码错误"。
- [ ] AC-05 ◆ 未初始化实例的 `/login` 自动跳 `/setup`；setup 两次不一致/少于 8 位有中文错误；初始化成功进入 `/chat`；已初始化访问 `/setup` 跳 `/login`；后端不可用时关闭表单并可重试。
- [ ] AC-06 ★ 浅色桌面（1440×960）下 `.conversation-sidebar`、`.prts-chat-workspace`、`.conversation-main`、`[class*="_composer"]`、`textarea`、`[data-slot="sidebar-inner"]` 有效背景色全部一致（当前应为 `#f8f9f6`）；无横向溢出（`check-ui.cjs:93-112`）。
- [ ] AC-07 ★ 深色桌面与浅色移动端（390×844）同组背景一致（深色 `#141d20`）；移动端侧栏 Sheet 打开时 `[data-slot="sidebar"][data-mobile="true"]` 背景亦一致；全程无 pageerror/≥400 响应（`check-ui.cjs:140-149,166`）。
- [ ] AC-08 ★ 主题切换循环 light→dark→system，写 `theme_mode` cookie；刷新无闪白（ThemeBootScript 先于 hydration 设置 dark 与 data-*）；system 跟随 `prefers-color-scheme`。
- [ ] AC-09 ★ 输入草稿存在时服务端 `/api/health` 的 `build_id` 变化 → 30s 内/focus 后出现 `[data-testid="build-update-notice"]`，草稿保留；点"刷新加载新版"后提示消失且加载当前构建（`check-ui.cjs:113-126`）。
- [ ] AC-10 ◆ 顶栏：`/chat` 显示"一键拉题"按钮（新标签 `/contest-import/`），其他页显示 sectionFor 标题；右侧主题按钮；移动端隐藏 `TACTICAL // CTF`。
- [ ] AC-11 ◆ 侧栏 8 项顺序/图标/路由与 §2.4 一致；当前路由高亮（`aria-current="page"` + 左 2px 琥珀边）；品牌链接回 `/chat`；折叠为 icon 时隐藏品牌文字；移动端点击后关闭 Sheet；用户菜单仅"修改密码/退出登录"。
- [ ] AC-12 ◆ 修改密码弹窗三字段；本地不一致提示；服务端错误 toast"修改失败：当前密码错误"；成功清空并关闭。
- [ ] AC-13 ◆ 设置页：主题切换、发送快捷键两项（切换即时影响输入框，无需刷新）、Basic Auth 表单（开关/用户名/密码/保存/重新加载）；无其它设置项（与当前代码一致）。

### B. 对话主界面

- [ ] AC-14 ◆ DraftChat：默认角色 `triage`；Agent 菜单显示名称/key/description；模型菜单显示"默认（<默认配置>）"与全部 profile；无配置/无 key 时打开"配置模型"弹窗且不发送；居中 max-w-3xl 输入区 + 角色/模型条，无概览/任务条。
- [ ] AC-15 ◆ 发送首条消息后：`POST /conversations`（mode ctf）→ `POST /chat/upload?scope=session&id=conv-<id>`（有附件）→ `POST /conversations/{id}/messages`；地址栏变 `/chat?c=<id>`；左侧列表出现并选中；随后切到 ChatView。
- [ ] AC-16 ◆ 会话标题自动取首行 ≤40 字（无文字取"附件消息"）；若标题仍为"新对话"，刷新列表/重连后更新（当前实现不即时，见 CHAT-R1）。
- [ ] AC-17 ◆ 附件：回形针/拖拽到输入容器均可添加；同名同大小同 mtime 去重；可移除；发送中禁用；失败后重发不重复上传（回执复用）；成功后出现在用户消息卡片（回形针+名称+大小）。
- [ ] AC-18 ◆ 题库：输入框"题库"打开弹窗，空/加载/错误/列表/选择插入文本与附件与 §4.7 一致；"取题与管理"新标签打开 `/contest-import/`。
- [ ] AC-19 ◆ 键位偏好：默认 Enter 发送、Shift/Ctrl+Enter 换行；切到 ctrl-enter 后 Ctrl/Cmd+Enter 发送、Enter 换行；IME 组合中 Enter 不发送；刷新后保留（localStorage `artex_chat_send_mode`）。
- [ ] AC-20 ◆ 运行中：出现"仅停止当前回复"按钮、发送按钮 aria-label/title 变"打断当前回复并发送"、底部提示语出现；点停止 → `POST /stop`，轮询后状态"待命"、概览显示"已取消"（或相应结束原因）且 RECEIVING 消失。
- [ ] AC-21 ◆ 运行中直接发送：`POST /messages` 带 `interrupt:true`；旧轮停止后新用户消息出现；若 15s 未释放返回 409 时仅 toast、不丢输入。
- [ ] AC-22 ◆ 轮询：运行中约 1s、空闲约 3s、hidden 约 10s；每 tick 同时请求 messages/overview/delegations；历史与增量按 seq 去重不重复、不乱序；"加载更早记录"在 hasMore 时出现且合并后不跳底。
- [ ] AC-23 ◆ 切换会话/刷新：localStorage 记住 `prtseek.active-conversation:<username>`；`?c=<id>` 优先；无效 id 落回 DraftChat；popstate 恢复。
- [ ] AC-24 ◆ 会话列表：搜索标题/agent_key；置顶显示 ★ 且排前；重命名 prompt；删除 confirm 含工作区/运行中警告；移动端"会话管理/返回对话"切换；"新对话"回草稿。
- [ ] AC-25 ◆ 模型/思考强度：ChatView 可切换 profile（`PATCH /conversations/{id}/profile`）与思考强度（先验证再 PATCH）；运行中/busy 禁用模型条；草稿态切 profile 清空 effort；强度选项来自 model-capabilities，不支持时显示"待确认"或"模型默认"。
- [ ] AC-26 ◆ missionBar：显示 `CTF CONTROL / SESSION #<id>`、agent_key、运行中/待命（运行中为信号色）；无标题/无模型控件。
- [ ] AC-27 ◆ 概览条按 §3.6 顺序显示 执行/目标/本轮耗时/累计 Token/缓存读取(非0)/结束原因(有)/调用 x/limit/活动子任务(>0)/会话文件按钮；最新动态行；目标报告 details 四行；`overview` 为 null 时不崩。
- [ ] AC-28 ◆ 会话文件弹窗：打开即拉取；空态/截断/加载中；点击预览（内容/过大/二进制文案）；下载 blob；"打开会话工作区"跳工作区对应目录（硬跳转，重播开机）；刷新；关闭清空预览。
- [ ] AC-29 ◆ 草稿恢复：DraftChat 发送失败且会话已建 → ChatView 恢复输入/附件/上传回执；ChatView 发送失败 → 输入与附件仍在。
- [ ] AC-30 ◆ 目标/结束态：`chat_only` 时概览"仅文字问答"且调用 x/1；budget_exhausted/stalled/blocked/timed_out/failed/cancelled/completed 显示正确中文；结束原因 `research_memory_unavailable` 显示"研究记录暂不可读"；验证等级四档中文正确。

### C. 转录 / 审批 / 子任务 / 旁路

- [ ] AC-31 ◆ 用户消息："OPERATOR / 你" + 时间 `MM/DD HH:mm` + 正文（多行保留）+ 附件卡片（名称/大小/路径 title）；intent 时"INTENT / 任务指令"。
- [ ] AC-32 ◆ 答案：result 与聊天模式 text 全宽 Markdown 渲染（标题/列表/表格/代码块/链接/引用）；is_error 显示"prtseek / 执行反馈"红色纯文本；时间正确；无复制按钮。
- [ ] AC-33 ◆ 工具：tool_use 与 tool_result 按 id 配对成行；Bash 行展示提取后的命令（容忍截断 JSON）；状态"执行中…/✓/✕ 失败"；展开显示【命令】+【输出】，含空/失败兜底；懒加载只在展开/接近视口触发；并行工具不错配。
- [ ] AC-34 ◆ 非答案步骤：thinking 等合并为可展开消息行，折叠行显示首行摘要+"· 含推理"；展开按【推理】/【说明】/【总结】分段；错误行 Flag 红色。
- [ ] AC-35 ◆ 实时标识：running=true 且尾部显示"RECEIVING / 实时接收中"；running=false 消失；reduced-motion 无脉冲动画。
- [ ] AC-36 ◆ 审批卡：intercept_request 渲染 amber 左边框卡、工具名、#pendingId、input 摘要；待审批允许/拒绝；决定后"已允许/已拒绝/已超时"；inherited 显示"历史记录 · 只读"且不能操作；刷新后已决不重复给按钮；展开详情提供审批上下文/审查状态/执行结果/模型审查输入/审计片段/指纹；错误可"重试详情"。
- [ ] AC-37 ◆ 旁路提问：仅审批详情内出现"旁路提问"；桌面分栏（主 35%+ / 侧默认 38% / min 280px / max 65%，可拖拽），移动端底部 Drawer 85svh；快照条、空态、历史分页、每条状态/模型/上下文信息/答案 Markdown、准备阶段文案、错误 Alert；Enter 发送/Shift+Enter 换行（不受聊天键位影响）、maxLength 4000、独立问答无工具提示；清空 AlertDialog；SSE snapshot/cleared 与 2s 兜底轮询正常；停止可取消；清空后历史为空。
- [ ] AC-38 ◆ 子 Agent 侧栏：仅 delegations 非空时出现（桌面 260–320px 右栏）；标题/计数（N 执行中 / N 已记录）、每卡 agent_key、状态、目标、最近 8 条动态、错误行红、空动态提示、`查看完整子会话 ↗` 新标签开 `/chat?c=<childId>`；运行卡默认展开、结束卡折叠；服务端 12 条只展示后 8 条。
- [ ] AC-39 ◆ 子会话：出现在会话列表；点开后展示自己的转录/概览/子任务栏；agent_key=solver；标题为任务首行。
- [ ] AC-40 ◆ 自动归档（≥4h 或 timed_out 轮次）：转录出现"本轮已留档：turn-archive-<id>-<nonce>.zip"（失败红字），会话文件列表出现该 zip（artifact）且可下载；zip 内 summary.json + files/，不含凭据/隐藏/大文件。
- [ ] AC-41 ◆ 审批异常：pending 状态加载失败显示错误与重试；无 pendingId 时按钮禁用且不出现展开；审批详情无 audit/无 model_input 时显示对应 Alert 文案。
- [ ] AC-42 ◆ "不出现的东西"：无消息复制/重试/编辑/删除；无 token 打字机；无报告导出按钮；ChatView 内无角色切换；与代码一致即通过。

### D. 管理页

- [ ] AC-43 ◆ Agents：固定 4 张卡（顺序/phase/名称/描述）；搜索过滤；缺失/停用提示；"配置 Agent"打开 Sheet；无新建/删除/启停入口；加载中不应误报"已停用"（当前实现不满足——按原样复刻需记录此差异）。
- [ ] AC-44 ◆ AgentEditor 配置：模型"跟随/各 profile"下拉、最大循环次数、运行时长、保存配置；web_search/interactive_shell 开关及门控提示；CTF 角色字段保存后 GET 回读一致；失败 toast。
- [ ] AC-45 ◆ 提示词：变量芯片（来源 Badge+Tooltip）点击插入 `{{.Var}}`；预览弹窗 Markdown + 示例替换/错误文案；保存新版本 toast vN；恢复默认 toast；版本列表"当前"标记、查看、与当前 diff（红删绿增）、加载到编辑器；保存版本备注为空（当前实现）。
- [ ] AC-46 ◆ 收尾提示词 Tab：每轮收尾（正文/轮数/保存/恢复/默认只读）与"任务超时收尾"分区的显示条件正确；自定义/内置默认 Badge 随内容变化。
- [ ] AC-47 ◆ 可见性：MCP/Skill Tab 勾选即生效并 toast；失败回滚；Tools Tab 对 CTF 角色仅显示自定义+三个流量工具，流量工具在 capture 关闭时禁用并显示"需开启流量捕获"；绑定/解绑调用 `PUT /tools/{key}` 且不丢描述/schema；切换后 Agents 列表计数刷新。
- [ ] AC-48 ◆ LLM：列表/默认 Badge/工作窗口/设为默认/编辑/删除（confirm）；空态；添加/编辑字段齐全（含折叠高级区）；"获取模型"→ 浏览/搜索/选择；"测试并保存"必须先通过连接+工具往返，失败不保存并显示错误；成功后 toast/事件刷新聊天页；新建配置 `pool_exclude=true` 行为与代码一致。
- [ ] AC-49 ◆ Tools：两 Tab 网格卡（来源/调用数/绑定 Agents/描述）；系统工具 Sheet 编辑描述/参数默认值/绑定/启用/保存/恢复默认；自定义工具新建/编辑 4 种 kind 字段、校验（key 正则/schema/headers/http properties）、测试运行（当前表单）、保存/删除（无确认）、deferred（仅非 shell）、shell 隐藏字段；错误提示与后端一致。
- [ ] AC-50 ◆ Skills：总览四指标+排行+最近+未使用；树展开/折叠、hover 动作、内联新建（Enter/Esc/blur）、选中编辑保存、删除 AlertDialog；新建 Sheet 三 Tab 校验/创建后可见性生效；上传 zip 同名覆盖确认；详情统计/关联 MCP/可见性；未命中 Popover；切换文件 dirty 丢弃（当前实现）。
- [ ] AC-51 ◆ Settings：三项内容与 §4.5 一致；Basic Auth 读取/保存/错误重试/未加载禁用；保存后无痕窗口出现浏览器 Basic 挑战；关闭后保留账号密码；当前登录会话不中断。
- [ ] AC-52 ◆ Workspace：面包屑导航/刷新旋转/上传/新建文件夹（Enter）/打开文本编辑（dirty、保存、下载）/二进制与大文件提示/删除 confirm/空目录/加载中；会话文件弹窗"打开会话工作区"定位到 `sessions/conv-<id>`；URL 不随导航更新（当前实现）。
- [ ] AC-53 ◆ Contest-import：赛事 URL 校验与打开；书签生成（`prtseekContestReader("<origin>")`）、拖拽/复制提示；赛事页书签弹出带 `#origin` 窗口并完成 MessageChannel 握手；CTFd/当前题面两种读取；题单全选/单选/导入进度/部分失败汇总/本机题目列表/移除；刷新后题包仍在（IndexedDB）；不合法材料提示"题面或附件格式无效。"。
- [ ] AC-54 ◆ 题库选择器：空态/读取中/错误/列表/选择后插入草稿（题面+附件）；已移除题目错误；禁用态；"取题与管理"链接。

### E. 工程 / 构建 / 可访问性 / 边界

- [ ] AC-55 ◆ `npm test` 全部通过（7 个 node:test 文件）；`npm run build:static` 成功产出 `web/out`（各路由 index.html、build-info.json、_next/static）。
- [ ] AC-56 ◆ `go build -tags embedui` 后 `TestEmbeddedWorkbenchRoutes` 通过；`/chat/` 等 200 且 HTML no-store；`/_next/static/*` immutable；`/build-info.json` 的 source_id 与 `/api/health.build_id` 相等；未知路由 404。
- [ ] AC-57 ◆ `check-ui.cjs <binary>` 全绿（开机/登录/主题/更新/移动端/导航/无 pageerror/无 network error）；`.dev/ui-check/result.json` 中 passed=true。
- [ ] AC-58 ◆ 生产嵌入下未登录请求 `/chat/` HTML 的行为与当前实现一致（HTML 可得，数据接口 401）；Basic Auth 开启后任意路径（含静态）先 401 挑战；关闭恢复。
- [ ] AC-59 ◆ 键盘：Tab 焦点可见；Dialog/Sheet/AlertDialog Esc 关闭、焦点圈定；Ctrl/Cmd+B 折叠侧栏；开机 Esc/SKIP；表单 Enter 提交；无键盘陷阱。
- [ ] AC-60 ◆ 移动端 390×844：无横向溢出（聊天/设置/登录至少通过 check-ui 断言）；会话历史切换；侧栏 Sheet；ops rail 移到下方 ≤42dvh；按钮触控 ≥44px（composer 34px 冲突需决策）。
- [ ] AC-61 ◇ 主题/尺寸令牌与 §6.1/§6.3 一致：截图对比 DOM 计算样式（颜色、圆角、按钮切角、标题、侧栏项 40px/12px mono、聊天正文 17px/1.85、代码 15px）；深浅色均成立。
- [ ] AC-62 ◆ 空/错误/确认路径逐项走查 §8.1–8.3，确认文案、按钮、回滚、焦点与不丢数据行为（尤其：无确认删自定义工具、无未保存提示关闭 Sheet、401 硬跳登录丢草稿、登录失败统一文案）。
- [ ] AC-63 ◆ 性能/请求：空闲每 3s 3 请求、运行中每 1s 3 请求；不发 SSE（除旁路运行中）；生产无 console 输出；无未处理 Promise/页面报错。


---

## 2. Cobble 增量验收（在 AC 之外必须补的）

- [ ] **C-01 真实 Agent 能力**：`/chat` 中可调用受治理工具（至少文件/Shell/WebFetch）并看到步骤级轨迹；不是只返回文本（对应 `03-gap-matrix` AR/TL P0）。
- [ ] **C-02 研究协议**：`research_status`/record/recall/实验/停滞/续研/outcome；证据篡改、未收子任务、伪报完成均被拒绝；4h/共享预算/子任务 deadline 生效。
- [ ] **C-03 四角色/多 Agent**：triage/command/solver/writeup 可选择；command 派 1–6 solver；wait 提前返回、cancel 收起；子 Agent 侧栏与子会话链接真实可用。
- [ ] **C-04 技能/MCP/自定义工具**：技能正文/脚本按需加载；MCP http/sse/stdio 跨传输可执行；自定义 command/python/HTTP 可建/测/绑/跑；均经审批/审计/证据。
- [ ] **C-05 管理闭环**：Project 创建/编辑/归档；空白 Challenge；附件上传；题库/取题；Workspace 文件管理；Skills 页；MCP 独立页；审计/日志/用量页（按 Tier 选择）。
- [ ] **C-06 认证/安全**：首次初始化/登录/改密/登出/会话撤销/限速/HttpOnly/Basic Auth（若开放非本机）；工作区根不暴露 DB/traffic/evidence/归档；密钥只写；证据/日志脱敏。
- [ ] **C-07 不丢 Cobble 领先项**：平台自动拉题/提交/早停仍可用；grounding/replay/循环证据/提交去重仍生效；ToolBroker 审批/租约/幂等/哈希链审计仍生效；离线工具链/资源隔离/selfheal 回归。
- [ ] **C-08 单写者/数据一致**：会话/轮次/工具/证据/outcome 只由 core 写；BFF/前端为投影；`graph_edges/assets`、Project/Challenge/Case/附件、报告证据引用在真实链路一致；无“双库漂移/图资产 0/报告 failed”。
- [ ] **C-09 无死按钮/死链**：所有新页面提示指向真实入口；未实现能力显式禁用并说明；不使用 mock 冒充；Playwright 检查 0 失败 `/api/`、0 pageerror。
- [ ] **C-10 模式回归**：Contest Auto（`cobble run`）与新 Research Workbench 可同时/分别运行；新模型/工具/证据改动不破坏旧批处理与平台提交；模拟平台 e2e 通过。
- [ ] **C-11 基准与真实模型**：合成题集 + 模拟时钟 + 至少一个真实模型跑完；记录 solve rate/时间/token/证据正确性；不接受只用协议替身/单元测试宣称“能打比赛”。
- [ ] **C-12 视觉/响应式**：1440×900、1024×768、390×844 × 浅/深主题逐页截图回归；聊天区各表面同底色；无横向溢出；reduced-motion；焦点/键盘/aria。

---

## 3. 执行方式

1. 每项加 `data-testid`；Playwright 至少覆盖 A/B/C/D 关键路径；AC-01..AC-63 中 ★ 项与 `check-ui.cjs` 等价断言优先自动化。
2. 对 prtseek 缺陷项（AC-42/43/49/50/52 等）先建“照抄/改进”决策表，再写测试；改进项需同步更新 `03a` 与产品文档。
3. 验收记录建议落到 `var/evidence/prtseek-replication/`（截图、Playwright 结果 JSON、人工走查表），不入库；最终结论写回 `docs/` 状态文档。
4. 每阶段结束时对照本清单 + `03-gap-matrix` P0/P1 勾选，未通过项不得标记为“已复刻”。
