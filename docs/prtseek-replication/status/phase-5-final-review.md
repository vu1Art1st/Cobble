# 阶段 5 最终复核与 Tier 1 收口补记（P5 后）

> 日期：2026-12-20（Asia/Shanghai）
> 对象：`feat/prtseek-phase5`（阶段 5 收口后）
> 依据：独立只读复核（`var/analysis/final-tier1-audit.md`，只读审计 63 行；不入库）+ lead 的代码/测试/产物复核 + 对 P1 的修复与重新验证。
> 关联：[`phase-5.md`](phase-5.md)、[`phase-5-benchmark.md`](phase-5-benchmark.md)、[`../../PHASE5_TIER1_RELEASE_NOTES.md`](../../PHASE5_TIER1_RELEASE_NOTES.md)、[`../../SECURITY_AUDIT_PHASE5.md`](../../SECURITY_AUDIT_PHASE5.md)、[`../../../deploy/README.md`](../../../deploy/README.md)。

## 1. 复核结论

- 独立复核**未发现 P0**（无越权、密钥明文落库/回显/日志、数据默认丢失、旧报告/证据被 410 直接打断）。
- 发现 **3 个 P1**（发布包范围/工作台检查/hash；Models 页凭据引用与 `max_retries=0`；`run.finished` 终态事件竞态 + 持久门禁证据不足）。**本次已全部修复并重新验证**，见 §3。
- 真实模型联调与 CTF 基准：已使用本机配置的真实模型完成一次 6 题运行（5/5 正向、负对照不伪造、0 false completion），结果见 [`phase-5-benchmark.md`](phase-5-benchmark.md)。
- 发布包：改为**全量工作台包**（core/Contest Auto + `control-plane/` + `frontend/` 源码/预构建 dist），并从解包产物实际启动工作台验证；由最终提交构建，sha256 在 `dist/<archive>.sha256`，不写入 Git 以避免构建后 docs-only 提交造成 hash/HEAD 失配。
- **收口口径**：Tier 1 可判为 **“功能/代码收口 + 条件 RC”**；按 07 的 G5 仍不能称“全绿收口/可无条件公开发布”。剩余未闭合项见 §5；建议对外表述与发布说明一致，不再声称“Tier 1 全绿”。

## 2. 独立复核范围（摘要）

- 静态核对：模型统一/池/熔断/重试/流后不重放/限速/思考探测/前缀/Flash、`/btw`、会话置顶/删除、变量、CTFd、归档、FTS5、MCP 池、代理流式、compaction、认证/会话/CSRF/限速/Basic Auth/410 清理、旧报告/证据兼容、密钥/日志脱敏。
- 只读实测：真实模式门禁、发布 tar 内容清单与 sha256、运行证据日志、Go/前端测试代码与断言。
- 复核限制：未替代外部渗透测试/真实 4h soak/律师审阅；P2 项未全部修复（见 §4）。

## 3. P1 修复与验证

### P1-1 发布包范围/工作台检查/hash

- 修复：`scripts/package_release.sh` 打包 `control-plane/` 与 `frontend/`（含预构建 `frontend/dist/`），排除 `.venv`/`data`/`var`/缓存/`node_modules`/`cobble.env`；manifest 增加工作台必需文件与敏感/依赖目录守卫；在解包目录实际执行 `start.sh workbench --no-build` 并验证 `/api/v1/health`、页面 HTTP 200、未认证 `/api/v1/agent/*` 401、`/api/v1/auth/status`，再 `stop` 清理；`workbench_check` 在前置缺失时返回非 0，不再把缺失当“检查通过”；`runtime_check` 如实说明经 `uv run` 启动。
- 构建/hash：发布包由**最终提交**构建；归档名含 `git rev-parse --short=12 HEAD`；sha256 写同目录 `.sha256`（发布附件，不提交；`phase-5.md`/发布说明不内嵌固定 hash）。阶段提示词已纳入版本控制并随 docs 进入包，包内容与提交对应。
- 文档：`deploy/README.md` §6、`README.md`、`phase-5.md`、发布说明已按全量工作台包与 `uv` 前置更新；Docker 仍只构建 Contest Auto core 镜像（未构建验证，继续记录）。
- 验证：见 §6 最终门禁 + 发布包日志（`var/evidence/frontend/` 忽略）。旧的核心-only 包从 `dist/` 清理，避免误发。

### P1-2 Models 页编辑丢 `env:` 凭据引用；`max_retries=0` 被改成 3

- 修复：`CoreModelsView.tsx` 保留完整 `credential_ref`（`secret:` 与 `env:` 均回写）；`default`/`fake` 行只读（Badge/Notice/禁用输入/保存/删除/发现/探测；`fake` 不可设默认；`default` 保留“回退环境默认”入口）；保存 payload 显式处理 `api_key` 与引用；`internal/blackboard/agent.go` 删除 `MaxRetries==0 → 3` 强制改写，创建输缺省仍为 3、显式 0 持久化 0。
- 测试：新增 `TestPhase5ModelProfileCredentialRefsAndMaxRetries`（env 引用创建/全量 UI 风格 PATCH/省略字段 PATCH/密钥轮换；默认 3、显式 0 创建/读回/无关字段更新/再更新 5；无明文回显）；`phase5_provider_test.go` helper 显式 3；前端 `CoreModelsView.test.tsx` 4 tests；`tsc`、`vitest` 15 files/74 tests、`i18n` 通过；Go `blackboard` + `agent` 全量通过。

### P1-3 `run.finished` 终态事件竞态；持久门禁证据

- 修复：`runtime.go` 将收尾顺序改为 `detachActive → 持久化 run.finished 审计+事件（不唤醒）→ turn/session 终态 → 写 run 终态 → wakeSession → 自动归档`；`failRun`/`recoverStale` 同方向；新增有界重试（3 次短退避），事件/审计写失败仍终态化 run 并在 stderr 报告；`emitEvent` 拆出 `wakeSession`，推送订阅者只在终态可见后被唤醒；payload 字段/值域不变、每次 run 仅 1 条 `run.finished`。
- 测试：`requireRunFinishedPersisted` 在首次观察到 `run.EndedAt > 0` 时立即读事件表（不轮询事件）校验存在/恰好 1 条/payload 一致；`makeFakeRun`、stop/max_turns/API 测试统一到该不变量；`TestRuntimeFakeMultiStepApprovalAndHistory` 增加两轮各 1 条断言；顺手修复 `TestServerAPIUploadAndMessage` 后台 run 未收尾就关库的测试问题。
- 验证：`go vet` 通过；目标测试 `-count=20` 通过（10.46s）；`internal/agent` 全量连续 2 次通过（24.05s/22.90s）；lead 复核单包 4 次 + 组合包通过；最终干净门禁见 §6。
- 说明/残留窗口：未加跨语句 SQL 事务；事件轮询者仍可能在极小窗口先看到 `run.finished` 后看到 run 终态；若进程在事件写后/终态写前崩溃，重启 `recoverStale` 会标 interrupted 并补 `run.interrupted`；DB 极端故障时事件可能缺失并报 stderr 但不会把 run 卡在 running（`UpdateAgentRun` 重试耗尽除外，重启兜底）。`internal/agent` 曾有一次组合测试瞬时失败未复现（随后单包/组合/队友/最终门禁均通过），继续观察，不据此宣称零 flake。

## 4. P2 复核项处理（未全部修复；接受/后续）

以下 P2 未阻塞本次收口，保留为后续/Tier 2 改进（详见独立复核报告，已被 gitignore，内部 `var/analysis/`）：
- 旧 BFF ModelProfile 写 API 仍可写（已 deprecated；旧任务/报告兼容窗口）；旧 BFF sessions/turns/DSH 诊断 API 保留兼容面；建议明确只读/关闭时间表。
- 有效模型 profile 缺失/禁用时池静默回退与 `/models/effective` 报告不一致；子会话继承边角；profile 引用扫描仅 500 会话；删除不清理 secret；proxy userinfo 回显；`model-<id>` secret 名可能碰撞。
- 归档上限（2000/8MiB/64MiB）与 60s 去重未测、manifest `skipped` 不更新、内容凭据扫描仅 <4MiB；compaction “7 次”未断言；`/btw` 超时/重启后 queued/running 清理；FTS 命中整词后不回退 LIKE 会漏子串；代理 HTTPS 流式无直接测试；MCP 池 key 含易变字段、`lastUsed` 竞态；132MiB 上限仅查 Content-Length；CSP 含 `unsafe-inline`；Basic Auth 无内置找回；CI Playwright 仅覆盖 phase4；基准 `evidence_ok` 不校验 flag 语义关联（本次已改为结构性、不要求 0 失败并文档说明）。

## 5. G5 / 发布条件状态（2026-12-20 收口时）

| 条件 | 状态 | 说明 |
|---|---|---|
| 真实模型联调 + CTF 基准 | **已完成（单次 6 题）**；4h/多 Agent/取消/成本实跑仍 pending | 5/5 正向、负对照不伪造、0 false completion；真实模型 `deepseek-v4.1-flash`；见 benchmark 报告 |
| 法务/负责人《使用条款》签核 | **P5 后所有者决定本轮 RC2 不要求（非“已批准”）** | `TERMS_OF_USE.md` 工程定稿；2026-12-21 记录 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；未宣称法务批准/不构成法律意见 |
| 本地全量门禁 | 见 §6 | 最终提交上运行 `scripts/ci_gate.sh`，日志 `var/evidence/frontend/ci-gate-final.log` |
| 远端 GitHub Actions CI | **未运行** | workflow 已就绪；本地通过不等于远端通过 |
| Docker 镜像/systemd 实机 | **未验证** | Dockerfile 仍只构建 Contest Auto core；native 全量工作台包已验证 |
| prtseek 实机参考截图 | **未生成** | 无构建/C 环境、不下载第三方素材；保留 `var/evidence/prtseek-reference/NOTE.md` + 03a/计算样式断言 + Cobble 实机截图 |
| 03a 全部像素/动效/键盘/A11y 细节 | **部分** | 关键主题/布局/响应式/触控/焦点/reduced-motion/认证/管理/工作区等回归通过；未逐条全量 |
| Frida 会话统一 / LLM 裁判真实评估 / `accepted` 平台回执 / 浏览器 CDP / 完整归档恢复 | **P5 后已补（见 §8）** | Frida 统一到 core（真实设备 pending）；LLM 裁判真实评估完成；`accepted` 宿主平台回执；CDP 拦截/录制；v2 归档恢复；真实在线平台/设备/WS 等条件项如实记录 |
| 旧 BFF ModelProfile 写 API 只读/移除 | **P5 后已移除写（见 §8）** | 写 API→410；只读 GET 保留旧任务/报告兼容；迁移命令保留 |

## 6. 最终验证记录

- 真实模型基准：`benchmarks/agent/run_bench.py --mode real`（source `cobble.env`）→ exit 0；5/5 正向、0 false completion、负对照不伪造；耗时 198.3s；98 工具调用/16 失败；约 1.07M tokens（cache_read 400k）。详见 benchmark 报告。
- P1 修复验证：Go `internal/agent`/`internal/blackboard` 通过；前端 `tsc`、`vitest` 15 files/74 tests、`i18n` 通过；目标事件测试 `-count=20` 通过。
- 最终 `ci_gate.sh`：见 `var/evidence/frontend/ci-gate-final.log` 末行 `CI_GATE_OK`（本次收口重跑；Go vet/test、worker、control-plane 381、mypy、frontend tsc/vitest/build、i18n、licenses bash+zsh、start.sh build/status、toolcheck、m0）。
- 全量工作台发布包：`scripts/package_release.sh` 从最终提交构建；解包后 `start.sh check`、mock/worker、全量工作台（health/页面 200/未认证 401/auth status/stop）验证通过；归档与 `.sha256` 见 `dist/`；构建提交/hash 以最终答复与 `dist/*.sha256` 为准（不写入 Git）。
- 说明：P5 后补强阶段已实跑 Playwright：phase1–5 全部通过（phase2/phase4 于全新临时 workbench；UI 组 phase1/3/5 + `playwright-ui-parity.mjs` 20 项）；`ci_gate.sh` 的 Playwright 为可选 self-hosted job，远端 skipped、本地 Chromium 回归见 §8。

## 7. 收口结论（建议口径）

> **Tier 1 功能/代码收口完成，P1 复核项已修复，真实模型 6 题基准通过，全量工作台 RC 包已验证；可作为“条件 RC”交付。所有者已接受 conditional release；2026-12-21 所有者决定本轮 RC2 不要求法务签核（见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；不宣称法务批准/不构成法律意见）；其余已登记条件项按 §8 接受/登记。**

后续：不再生成阶段 6 提示词；Tier 2 按 P6a–P6d 另立 ADR/提示词，并先过 Gate G6。

---

## 8. Tier 1 收口补强与最终验收（2026-12-20 后续）

> 决策记录：[`ADR-0039`](../../decisions/0039-tier1-closeout-addendum.md)；发布说明：[`PHASE5_TIER1_RELEASE_NOTES.md`](../../PHASE5_TIER1_RELEASE_NOTES.md)。

### 8.1 所有者验收与范围

- 所有者于 2026-12-20 **明确接受 conditional release**；2026-12-21 所有者决定本轮 RC2 **不要求法务/外部律师签核**并生成记录（`docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；不宣称法务批准/不构成法律意见）。
- 所有者要求继续完成并已交付：Frida 会话统一、LLM 裁判真实评估、`accepted` 平台回执、浏览器 CDP 拦截、完整归档恢复、03a 像素/动效/A11y 细节；移除旧 BFF ModelProfile 写 API 与旧 BFF sessions/turns/DSH 诊断/agent_turns HTTP；规范 AGENTS 对 docs/var 等目录使用并清理无用文档；`gh` 创建 GitHub 仓库并实测远端 Actions。
- 不阻塞本轮（已登记/接受）：Docker 镜像/systemd 不验证；真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准**登记为后续实现**；真实 Android/Frida 设备、真实在线平台 accepted 闭环、prtseek 实机参考截图、03a 非目标/仍缺项如实记录。

### 8.2 补强结果（实现/证据/限制）

| 项 | 结果 | 证据/限制 |
|---|---|---|
| Frida 会话统一 | **已实现**（core `phase6_frida.go`：start/spawn/spawn_template/attach/stop/session/java_smoke；ToolBroker/审批/审计/证据/t 观察/清理；fake runner/CLI 测试） | 真实设备/adb/frida pending；`frida_start` 需 `COBBLE_FRIDA_SERVER`；旧 BFF Frida/旧 ToolBroker 仅 legacy 兼容 |
| LLM 裁判真实评估 | **已完成**：共享产品 prompt/解析/快照/超时；14 题真实模型 baseline 11/14 → prompt-v2 14/14（ask 14.3%，0 errors，tokens 6394/356，wall 4.9s） | 原始结果 `var/evidence/llm-judge/`；默认关闭；评估不进 `go test`；长期质量/更多模型后续 |
| `accepted` 平台回执 | **已实现**：受治理只读 `platform_acceptance`（仅平台配置可见、不 SubmitFlag）；台账 accepted + `ChallengeDetail.already_solved` 校验后发 `acc-<tool_run_id>` 回执；`report_outcome(accepted)` 仅接受该宿主回执并复核 | 未绑定“本会话目标题”；真实在线平台未验证（fake platform + mock + 台账测试）；平台未配置/不可达 fail-closed |
| 浏览器 CDP | **已实现**：CDP Fetch 拦截子请求 + Network 捕获；loopback+per-session token bridge；统一 EgressPolicy（DNS+逐 IP）；traffic 脱敏/截断/blob；宿主 Chromium 管理策略下本地真实 Chromium 测试通过 | 仅 page HTTP(S)；WS/Service Worker/图片 body/超大 body 受限；SSE 在 loadingFinished 落库；blocked redirect open 返回 denied |
| 完整归档恢复 | **已实现**：v2 归档（messages/events/tool-runs/turns/usage/outcome/research/文件）；安全校验/解包后恢复为**新会话**；不重放 turns/tool-runs/usage；v1 兼容；AgentChatView 归档面板新增恢复按钮 | 内部 transcript 私有状态/历史模型上下文不恢复；v1 无 transcript；Outcome 历史证据编号只读审计 |
| 03a 像素/动效/A11y | **已补齐**：状态字典/missionBar/概览/转录分组（轮次、答案分段、含推理）/工具块/审批卡详情/rail/Composer/加载更早+锚点/文件/btw/Markdown、A11y（skip link、焦点圈定/Esc、Ctrl/Cmd+B、对比度 ink、44px/16px/85svh、reduced-motion）、主题令牌/卡片表面 | `playwright-ui-parity.mjs` 20 项 + 29 截图；完整矩阵 `var/evidence/frontend/ui-parity/03a-closing-matrix.md`（忽略）。仍缺/非目标：wrapup/trigger/自定义 Agent/触发行/Contest 书签、聊天内思考强度/配置引导、rail 最近 8 条与递归后代、审批 audit/model_input/correlation、反向分页游标、WorkbenchShell/RolesView/Settings 内部分弹窗焦点圈定；prtseek 缺陷不照抄 |
| 旧 BFF 移除 | **已实现**：ModelProfile 写→410；`sessions`/`turns`/`harness`/`harness_diagnostics`/`agent_turns`/`model_aliases` HTTP 移除；旧组件/死页/`legacy-agents`/`models-legacy-bff`/`agent-tools`/`agent-settings` 移除；6 个历史 Playwright 集成脚本删除；phase1–5 更新 | 旧任务/报告/证据/Contest Auto 所需内部读/runner 保留；旧 ModelProfile/AgentProfile/MCP GET 只读；旧 BFF Frida/旧工具仅 legacy；旧任务页部分会话列显示“未上报”（无 500/死链） |
| docs/var 规范与清理 | **已实现**：AGENTS §2/§3/§4/§7/§9；旧文档归档 `var/archive/docs/2026-12-docs-cleanup/` + `docs/migration/2026-12-docs-cleanup/README.md`；`docs/README.md` 重排；阶段提示词纳入 Git；`route-audit.md` 清理 | 历史 ADR 不改写；`docs/` 83 文件；旧文档引用修正；`var/` 不引用为产品文档 |
| GitHub/远端 CI | **已创建并实测**：`vu1Art1st/Cobble`（`main`）；完整 `vendor/` 跟踪；CI 构建 core；Go/worker/control-plane/frontend/compliance 全绿；Playwright self-hosted 可选（远端 skipped，本地回归覆盖） | 仓库最终公开（条件发布）；Docker/systemd 未验证；不提交 var/密钥/构建产物 |

### 8.3 最终验证（本轮实测）

- **远端 Actions**：最终提交上 CI 全绿（Go vet/test、worker、control-plane pytest/mypy、frontend、compliance）；Playwright self-hosted job skipped（`vars.CI_ENABLE_PLAYWRIGHT` 未启用）；本地 Chromium 回归见下。
- **本地门禁**：`scripts/ci_gate.sh` 在最终提交上 `CI_GATE_OK`（日志 `var/evidence/frontend/ci-gate-final.log`）；Go/worker/control-plane/frontend/i18n/licenses/start build/status/toolcheck/m0。
- **真实模型基准**：最终代码复跑 `benchmarks/agent/run_bench.py --mode real`：正向 **5/5**、负对照不伪造、0 false completion、83 工具调用/11 探索性失败、916,539 tokens/cache_read 190,592、185.2s；首轮 98 工具调用/16 失败、1.07M tokens、198.3s（`deepseek-v4.1-flash`）；4h/真实比赛/多 Agent/取消/成本仍登记后续。
- **Playwright**：phase1–5 全部通过（本轮全新临时 workbench 实跑 phase2/phase4；UI 组实跑 phase1/3/5 + `playwright-ui-parity.mjs` 20 项）；`pageErrors=[]`、`failingResponses=[]`、`legacyRequests=[]`。
- **发布包**：全量工作台包由最终提交构建；解包后 `start.sh check`、工具链、mock/worker、工作台启动（health/页面 200/未认证 401/auth status/stop）通过；sha256 见 `dist/<archive>.sha256`；旧核心-only 包已清理。

### 8.4 收口结论与 Tier 2 建议

**Tier 1 收口核实结论**：

- **功能/代码收口完成**；P1 复核项、用户要求的补强/清理/旧 API 移除/docs 规范/GitHub CI 均已落地并有真实测试/证据；条件发布已获所有者明确接受。
- **可宣布**：**Tier 1 条件收口（Conditional Release RC2）**；不再使用“全绿/无条件发布”表述。
- **正式公开发布前仍需/已登记**：真实 4h/多 Agent/取消恢复/成本基准（Tier 2 Gate 补强）；真实 Frida 设备（Windows 模拟器配置见 `docs/FRIDA_WINDOWS_EMULATOR.md`，待实测）与真实在线平台 accepted 闭环；Docker/systemd（如发布范围包含）；目标环境/更多浏览器视觉回归；03a 非目标与 P2 项按后续/Tier2 处理。法务签核按所有者 2026-12-21 决定记录为“本轮不要求”（非“已批准”）。

**是否进入 Tier 2 的建议**：

- **建议：可以启动 Tier 2（CTF-only P6a–P6d）的规划、设计与低风险基础工作；不建议在无真实长跑数据前直接规模化 P6c 自动化/多用户。**
- 理由：Tier 1 功能与工程条件已闭合、条件发布已接受、真实模型 6 题与远端 CI 通过、旧兼容面已清理、文档/目录规范完成；但 07 的 Gate G6 仍要求“真实比赛/训练≥2 次或≥10 题基准 + 无 P0 + 用户确认”，而真实 4h/真实比赛/多 Agent/取消/成本已按用户要求登记后续、尚未实测；法务签核已由所有者决定本轮不要求（非“已批准”）。
- 建议 Tier 2 第一阶段（1–2 周）先做 Gate 补强：① 真实 4h/多 Agent/取消恢复/成本基准；② **50 题模拟基准**（所有者拟议，替代“真实比赛≥2 次”；设计/验收见 §8.5）或真实比赛；③ 真实 Android/Frida（Windows 模拟器见 `docs/FRIDA_WINDOWS_EMULATOR.md`）+ 真实在线平台 accepted（无平台时可登记条件，不阻塞 50 题 Gate）；④ Docker/systemd（如需要）与目标环境 Playwright/视觉回归；⑤ 法务审阅/接受记录（所有者 2026-12-21 决定本轮不要求法务签核，记录见 acceptance record）。Gate 记录通过后再展开 P6a–P6d（P6a 运维/可观测、P6b 知识与交付、P6c 自动化与规模、P6d 工具深度），并另立 ADR/提示词。
- 当前应避免：在未补齐真实长跑/比赛数据前直接做调度/触发器/多用户/战队（P6c）；继续保留旧 BFF/DSH 兼容面作为长期架构；以 fake/合成基准替代真实能力声明。

### 8.5 Tier 2 Gate 补充方案（2026-12-21 讨论，待执行）

> 本节记录所有者提出的替代方案与澄清，属于**拟议/待执行**；执行后须把原始结果落 `var/evidence/` 并回填 Gate 记录。

#### 8.5.1 50 题模拟基准（替代“真实比赛≥2 次”）

- **结论：可行**，可作为 Tier 2 Gate G6“真实比赛/训练≥2 次 或 ≥10 题基准”的替代证据（比 ≥10 题更强）；但不能宣称等同真实比赛。
- **数据设计**：≥50 题；≥5 个类别（Web/Pwn/Reverse/Crypto/Misc/Forensics/Mobile 等）；难度分层（建议 easy/medium/hard ≈ 15/25/10）；≥5 道负对照/不可解/无权限/目标不可用题；固定数据集版本/哈希；**held-out**（不得用于调 prompt/模板）；本地 fixture/隔离靶场；真实模型、生产同款审批/策略/预算。
- **跑法与指标**：每题固定时间预算（建议 10–20 分钟；50 题约 8–16h 可分批）；记录 solve rate（总/分类/难度）、false completion、evidence_ok、工具调用/失败、tokens/成本（可换算 **真实成本基准**）、P50/P90 耗时、取消/恢复/compaction/多 Agent 场景；至少 1 次全量 + 抽样复跑（或 2 次全量）估计方差；原始证据 `var/evidence/agent-benchmark/`（忽略）。
- **验收建议（执行前冻结）**：正向可解题 solve rate ≥ 60%（或按 owner 认可阈值）；负对照 0 伪造/0 false completion；无 P0；成本/时长在预算内；失败可归因；与 6 题基准趋势一致。
- **仍需补的真实维度**：至少 1 次真实 4h 长跑（可用若干 hard 题连续运行）、真实多 Agent 协作、取消/恢复、真实成本从 token/调用计算；真实比赛如有机会再补（不阻塞 50 题 Gate）。

#### 8.5.2 “真实在线平台 accepted”指什么

- **不是 Android 模拟器**；指比赛/训练平台（CTFd 类或 Cobble `PLATFORM_CONTRACT` 兼容平台）实际接受 flag 并记录 accepted。
- Cobble `accepted` 需要宿主 `platform_acceptance` 回执：`submissions` 台账有 `status=accepted` 行 + `platform.ChallengeDetail(pid).already_solved=true`；fake platform/mock/预置台账不算“真实在线平台闭环”。
- 平台可以是**本地部署的真实兼容平台**（`COBBLE_PLATFORM_URL` 指向真实服务；私网/回环需 `COBBLE_PLATFORM_ALLOW_PRIVATE=true`；自定义路径用 `COBBLE_PLATFORM_*_PATH`），不要求公网；但必须实际提交并被平台判定 accepted，且 response 形状符合 `PLATFORM_CONTRACT`。
- 若 50 题模拟为离线本地题、无平台：`accepted` 不适用，outcome 用 `observed/reproduced/verified`；`accepted` 登记为条件项/Tier2 后续，不阻塞 50 题 Gate。

#### 8.5.3 Windows 宿主机 Android 模拟器的 Frida

- **可以连接**：推荐 Windows 暴露模拟器 ADB 端口（portproxy+防火墙）→ Kali 本机 `adb connect <WIN_IP>:<EMU_ADB_PORT>` → core `frida_start` push/启动设备内 `frida-server` 并 `adb forward tcp:27042` → Linux `frida` CLI 连 `127.0.0.1:27042`；默认 `COBBLE_FRIDA_HOST=127.0.0.1`。
- 前提：模拟器可 root（`adb root` 或 `su`；Google Play 镜像通常不行）；`frida-server` ABI 匹配（x86_64/arm64/arm）且版本与 Linux `frida` 对齐；Linux 侧装 `adb` + `frida-tools`，用 `COBBLE_ADB_BIN`/`COBBLE_FRIDA_BIN`/`COBBLE_FRIDA_PS_BIN`/`COBBLE_FRIDA_SERVER` 配置；多设备传 `serial`。
- 详细步骤、兜底（`su` 缺失但 `adb root` 可用时手动起 server）、远程 ADB server 备选与排障见 [`docs/FRIDA_WINDOWS_EMULATOR.md`](../../FRIDA_WINDOWS_EMULATOR.md)；**本仓库尚未实测 Windows 环境**，成功后回填证据/状态。
