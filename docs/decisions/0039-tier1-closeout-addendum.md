# ADR-0039 · Tier 1 收口补强、条件发布与旧 BFF 兼容面移除

> 状态：**已接受（2026-12-20，所有者明确接受 conditional release）**  
> 范围：阶段 5 收口后（P5 后补强 / Tier 1 final closeout）；不进入 Tier 2。  
> 关联：ADR-0034/0035/0036/0037/0038、[`phase-5-final-review.md`](../prtseek-replication/status/phase-5-final-review.md)、[`PHASE5_TIER1_RELEASE_NOTES.md`](../PHASE5_TIER1_RELEASE_NOTES.md)、[`AGENTS.md`](../../AGENTS.md)。

## 1. 背景

- 阶段 5 独立复核未发现 P0，P1-1/2/3 已修复；真实模型 6 题基准、全量工作台发布包与本地/远端 CI 已通过。
- 所有者（用户）于 2026-12-20 **明确接受 conditional release**；法务/负责人《使用条款》签核当时为 pending。2026-12-21 所有者决定本轮 RC2 **不要求法务/外部律师签核**并生成记录（`docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`）；不宣称法务批准/不构成法律意见。
- 用户要求继续完成：Frida 会话统一、LLM 裁判真实评估、`accepted` 平台回执、浏览器 CDP 拦截、完整归档恢复、03a 像素/动效/A11y 细节；移除旧 BFF `ModelProfile` 写 API 与旧 BFF `sessions`/`turns`/DSH 诊断 API 支持；规范 Agent 对 `docs`/`var` 等目录的使用并清理无用文档；使用 `gh` 创建 GitHub 仓库并实测远端 Actions；Docker 镜像/systemd 暂不验证；真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准登记为后续实现。
- 上述事项构成本 ADR；不改写既有 ADR。

## 2. 决策

### 2.1 条件发布（conditional release）与范围

- **接受条件发布**：以本轮最终提交/RC 包作为 Tier 1 条件发布候选；不宣称法务已签核/批准、Docker/systemd 已验证或“全绿无条件发布”；法务审阅按所有者 2026-12-21 决定记录为“本轮不要求”（见 acceptance record）。
- **不阻断本轮的条件项**（所有者接受/登记）：法务签核按所有者决定本轮不要求（非“已批准”）；Docker 镜像/systemd 实机未验证；真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准登记为后续实现；真实 Frida 设备（Windows 模拟器配置指南见 `docs/FRIDA_WINDOWS_EMULATOR.md`）、真实在线平台接受闭环、真实模型 LLM 裁判质量评估之外的模型/成本评估为条件项；03a 中明确列为 non-goal/改进的 prtseek 缺陷与未实现后端功能不做假 UI。

### 2.2 移除旧 BFF 兼容面（Agent 路径不再依赖）

- `ModelProfile`：**移除旧 BFF 写 API**（非 GET 统一 410 `legacy.api_removed`）；保留 GET/内部解析仅用于旧任务/旧报告/`legacy_model_migrate` 兼容；新 Agent/Models 一律使用 core API。
- 移除 BFF HTTP 支持：`sessions`、`turns`、`harness`、`harness_diagnostics`、`agent_turns`（旧 DSH 任务 turn 执行/查询/取消）、`model_aliases` 路由及对应 schemas；`workbench_sessions`/`task_recovery` 旧组件、旧 `Compatibility` 路径与前端调用移除。
- 保留：旧任务/旧报告/证据/Contest Auto 所需的内部读取、旧 ModelProfile/AgentProfile/MCP 的只读兼容（带弃用头）、`Reports` 内部 reporter runner、旧任务读取接口；不再保留旧 DSH turn 的公开 HTTP API。旧 `ConversationsView`/`ConfigurationViews`/`LegacyAgentsView`、`legacy-agents` 路由、`models-legacy-bff` 分区、`agent-tools`/`agent-settings` 别名移除；旧历史 Playwright 集成脚本删除，`playwright-agent-phase1..5` 更新。
- 旧 BFF `frida.py` 只读检查/会话管理器与旧 ToolBroker 旧任务工具作为 legacy 兼容保留（不在新 Agent 路径；新 Agent Frida 一律走 core）；若后续完全下线旧任务控制面，再随旧 BFF 一并移除。

### 2.3 Frida 会话统一（core 受治理）

- 在 `internal/agent/phase6_frida.go` 实现 core 内 `fridaManager`，覆盖 `frida_start`/`frida_spawn`/`frida_spawn_template`/`frida_attach`/`frida_stop`/`frida_session`/`frida_java_smoke`；全部经 ToolBroker（审批/策略/审计/证据/t 观察/角色/会话清理）。
- 复用/兼容 legacy 语义与模板锁（`control-plane/config/frida-templates.lock.json`）；可注入 runner/时钟/临时目录；进程组清理、有界输出、会话隔离、Engine Close/根 drain 清理；依赖缺失/设备不可用明确失败；不伪造成功。
- **真实设备/adb/frida/frida-server 验证 pending**（本机无）；测试用 fake runner/fake CLI 脚本覆盖真实 exec 路径、生命周期、冲突、超时、清理与审批拒绝；Windows 宿主机模拟器的连接/配置步骤见 `docs/FRIDA_WINDOWS_EMULATOR.md`（待实测）。

### 2.4 LLM 裁判真实评估

- 抽取共享 `judgeSystemPrompt`/`buildJudgePayload`/`judgeCompletionRequest`/`parseJudgeVerdict`/`runJudgeCompletion`，产品 `judgeCall` 与离线评估走同一路径；新增 `scripts/eval_llm_judge.go` + 14 条用例（en/zh、allow/deny/ask、命令/heredoc/引用文件/python/curl 快照）。
- 真实模型（`deepseek-v4.1-flash`，`max_tokens=160`，thinking disabled）两次运行：baseline 11/14=78.6% → prompt-v2 14/14=100%（ask 率 14.3%，0 errors，tokens in/out 6394/356，wall 4.9s；原始结果 `var/evidence/llm-judge/`，不入库）。
- 更新 prompt 明确：允许挑战环境内普通 CTF 工作；拒绝不可逆破坏/凭据窃取外传/未授权第三方目标；未知/私网主机、reverse/bind listener、工作区外文件等不确定时 ask；reason ≤20 词。judge 默认仍关闭；真实评估不进入 `go test`；CI 仅 fake provider 测试。

### 2.5 `accepted` 平台回执（host-attested）

- 新增受治理只读工具 `platform_acceptance({challenge_id})`（仅平台已配置时可见；低风险 allow/全角色；经 ToolBroker 审计+证据+t 观察；严格输入；**从不调用 SubmitFlag**）。
- 发回执条件：平台已配置；`submissions` 台账存在 `status=accepted` 行（workbench id / platform pid）；`platform.ChallengeDetail(pid).already_solved=true`；三者一致才由宿主生成 `acc-<tool_run_id>` 回执（challenge/platform/submission/flag_sha256/score/status/accepted_at 等）。
- `report_outcome(accepted)` 仅接受该宿主回执：accepted 下每条 evidence 都必须是 `platform_acceptance` 成功回执；报告时按 tool run、observation 文件、submissions 台账、平台状态重新核验；普通工具证据、伪造/篡改 t、非 accepted、失败/deny、祖先/跨树均拒绝；父引用后代回执允许；平台未配置/不可达 fail-closed。
- 不改变 flag grounding/平台提交语义；不自动替 Agent 提交。**限制**：core 会话尚无 challenge 绑定，回执绑定 challenge/台账/平台而非“本会话目标题”；真实在线平台闭环未验证（仅 fake platform + mock HTTP + 预置台账测试）。

### 2.6 浏览器 CDP 网络拦截/录制

- `scripts/agent_browser.mjs`：CDP `Fetch` 拦截全部 HTTP(S) 子请求 + `Network` 捕获（请求/响应/重定向/错误/body 有界、脱敏、二进制 blob）；`Fetch.failRequest` 阻断不允许目标（含 JS 发起的私网/元数据；allow_private 仅开私网/loopback，元数据始终阻断）。
- core：`EgressPolicy.checkBrowserURL`（CheckURL+DNS+逐 IP fail-closed）；browser helper 与 core 间仅 loopback + 32 字节 per-session token 的私有 bridge（不注册到 core API mux/BFF，token 从 Chromium 子进程 env 剔除）；捕获经统一 traffic 脱敏/截断/blob/retention 写入 traffic store，`traffic_search/get/blob` 可查；ToolBroker 审批/审计/证据/t 观察不变。
- 不依赖宿主 `--proxy-server`；在宿主 Chromium 管理策略强制代理/绕过私网的环境下仍可拦截/记录 JS 子请求（本地真实 Chromium 测试通过）。**限制**：只拦截 page target HTTP(S)；WebSocket 帧、Service Worker/独立 worker、图片解码 body 可能无 body；超大 body 被 inspector evict；SSE 在 loadingFinished 时落库；blocked redirect 的 open 返回 `Status: denied`。

### 2.7 完整归档恢复

- 新归档格式 `cobble-agent-archive-v2`：manifest/SUMMARY/transcript（messages/events/tool-runs/turns/usage）/outcome/research/文件；排除/脱敏/上限/凭据规则沿用并加固；v1 仍可下载/尽力恢复。
- `POST /api/v1/agent/archives/{id}/restore`（+ `GET /sessions/{id}/restore`）：校验 DB 记录、文件名、archive root、大小/SHA-256/manifest；zip 安全解包（路径穿越/绝对路径/符号链接/重复/zip bomb/条目/大小/未知根/凭据→整包拒绝）；忙碌/并发 409；恢复为**新会话**（`[restored]` 标题、role、root=self、`restored_from`/`restore.json`、audit/event），文件写 workspace/uploads/artifacts（不覆盖/不设可执行位），messages/events 只读历史、outcome、按可验证本地证据重建 research；不重放 turns/tool-runs/model-usage，继续对话仅新增用量；源会话不变。**限制**：内部 transcript 私有状态不恢复、历史模型上下文不携带（`transcript_internal_restored=false` 明示）；v1 无 transcript；文档/笔记明确。
- 前端 `agent-api.ts` 类型/方法已加；lead 在 `AgentChatView` 文件/归档面板接入“恢复为新会话”（恢复后切新会话并提示统计）。

### 2.8 03a 像素/动效/A11y 细节

- 对照 `03a`/`03b` 补齐：状态字典（执行/结束原因/目标/验证等级/chat_only）、missionBar、概览、用户/助手消息时间/附件、工具块命令预览/展开/错误、thinking/text 折叠与“含推理”、RECEIVING/reduced-motion、审批卡详情/状态、子 Agent rail 计数/动态/折叠、Composer focus/拖拽/IME/发送模式、文件弹窗/归档恢复、键盘/A11y（aria/焦点圈定/Esc/Ctrl+Cmd+B/skip/对比度/触控/移动端/safe-area）、主题令牌/卡片表面/响应式；真实 Chromium 截图与计算样式/对比度/键盘断言。
- 不做/不照抄：收尾提示词/任务超时/触发器/自定义 Agent/触发行（后端非目标，列 03a 矩阵 non-goal/Tier2）；prtseek 已知缺陷（无消息复制/重试/编辑、无 token 打字机、删除无确认等）按改进或不做记录；未实现项不放假 UI。详见 `phase-5-final-review.md` 补记与 `03a` 关账矩阵（lead 汇总）。

### 2.9 Agent 目录规范与文档清理

- `AGENTS.md` §2/§3/§4/§7/§9：`docs/` 只存需入库产品/架构/ADR/合规/开发文档、阶段提示词/报告/最终状态复核；`var/` 为运行期/临时唯一根（`var/analysis` 只读复核/草稿；`var/evidence` 截图/门禁/基准/归档验证；`var/archive/docs/<yyyy-mm>` 旧文档归档）；禁止根目录工具留痕（`route-audit*.md`）；提交前核对 tracked/untracked/秘密。
- 清理旧文档：`BACKEND_PHASE{2,3,4}_STATUS.md`、`NEXT_ITERATION_PLAN.md`、`PHASE5_{STATUS,RELEASE_NOTES,PREP_PLAN,BACKEND_GATE_LOG}.md` 归档到 `var/archive/docs/2026-12-docs-cleanup/`（`PHASE5_BACKEND_GATE_LOG` 移 `var/evidence/gates/`），`route-audit.md` 归档；`docs/migration/2026-12-docs-cleanup/README.md` 记录映射；修正 `docs/`/README 引用；阶段提示词 `phase-3/4/5` 纳入版本控制（并随 docs 进入发布包）；`docs/README.md` 重排权威顺序与索引。

### 2.10 GitHub 仓库与远端 CI

- 使用 `gh` 创建仓库 [`vu1Art1st/Cobble`](https://github.com/vu1Art1st/Cobble)（最终条件发布时公开；初始为 Private 以便验证后开放）；`main` 为默认分支，本地 `feat/prtseek-phase5` 跟踪 `origin/main`；不推送 `var/`、`cobble.env`、`dist/`、`node_modules`、`.venv/`、凭据。
- 修复远端 CI：跟踪完整 `vendor/`（约 140MB；本地 `.git/info/exclude` 之前误排除）；control-plane job 构建 `bin/cobble`；`.github/workflows/ci.yml` 的 Go/worker/control-plane/frontend/compliance jobs 在最终提交上全绿；Playwright job 仅 self-hosted 且 `vars.CI_ENABLE_PLAYWRIGHT=true` 时启用（本轮远端 skipped，本地 Chromium 验证记录在 `var/evidence/`）。
- Docker 镜像/systemd 本轮不验证（所有者在 conditional release 中接受；`deploy/Dockerfile` 仍仅 Contest Auto core）；真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准登记为后续实现（见 §3）。

## 3. 后续登记（不阻断本轮条件收口）

1. **真实长跑与规模基准**：真实 4h、真实比赛/训练、真实模型多 Agent、取消/恢复、真实成本；Tier 2 Gate G6 前至少补真实长跑/≥10 题或 2 次真实比赛数据。
2. **环境/外部条件**：法务审阅——所有者 2026-12-21 决定本轮 RC2 不要求，记录见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`（未来商业化/对外托管/受监管场景可另行安排）；Docker 镜像构建/容器 smoke、systemd 实机；真实 Android/Frida 设备（Windows 模拟器见 `docs/FRIDA_WINDOWS_EMULATOR.md`）、真实在线平台 accepted 闭环；prtseek 实机参考截图（不下载第三方素材）。
3. **已知实现限制**：CDP 仅 page HTTP(S)（WS/worker/图片 body/超大 body 限制）；accepted 未绑定“本会话目标题”；归档不恢复内部 transcript/模型上下文/用量计数；Frida `frida_start` 需 `COBBLE_FRIDA_SERVER`；旧 BFF Frida/旧 ModelProfile 只读/旧任务内部 reporter 仍为 legacy 兼容；03a 的 wrapup/trigger/自定义 Agent/触发行/Contest 书签等保持 non-goal/Tier2。
4. **Tier 2 建议**：Tier 1 条件收口后，Tier 2（CTF-only P6a–P6d）**可启动规划与低风险基础设施**；所有者拟以 **50 题模拟基准**替代“真实比赛≥2 次”（≥10 题基准要求升级为 50 题多类别/难度/负对照/真实模型/固定预算，详见 `phase-5-final-review.md` §8.5），并补真实 4h/多 Agent/取消/成本与目标环境 Playwright/视觉回归，再规模化 P6c 自动化/多用户；不在无真实长跑数据前直接扩张。

## 4. 后果

- 旧 BFF 的 DSH/session/turn HTTP 能力不再对外；依赖它们的旧测试/脚本被删除或改为内部/新路径；旧任务/报告/证据/Contest Auto 的读取与生成路径保留并回归。
- Agent 的 Frida、browser 子请求治理/录制、accepted 平台回执统一由 core 负责；所有工具仍经 ToolBroker，BFF 不成为第二权威。
- 条件发布与后续登记的透明记录在 `phase-5-final-review.md`、`PHASE5_TIER1_RELEASE_NOTES.md`、`phase-5.md` 与 README；`docs/README.md` 为文档权威索引。
