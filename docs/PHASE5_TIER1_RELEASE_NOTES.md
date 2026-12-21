# 阶段 5 / Tier 1 收口发布说明（Conditional Release）

> 版本：Cobble 0.1.0（Tier 1 RC2，阶段 5 + Tier 1 收口补强）
> 构建标识：`build_id` 取自当前 Git commit；发布归档名 `Cobble-<rev>-linux-<arch>.tar.gz`（`<rev>` 为最终提交 short rev）
> 日期：2026-12-20（Asia/Shanghai）
> 仓库：[`vu1Art1st/Cobble`](https://github.com/vu1Art1st/Cobble)（条件发布时公开；`main` 为默认分支）
> 范围：Tier 1 收口（非 Tier 2/渗透测试域）；全量工作台发布包；关账见 [`phase-5.md`](prtseek-replication/status/phase-5.md)、[`phase-5-final-review.md`](prtseek-replication/status/phase-5-final-review.md)、[`phase-5-benchmark.md`](prtseek-replication/status/phase-5-benchmark.md)、[`SECURITY_AUDIT_PHASE5.md`](SECURITY_AUDIT_PHASE5.md)、[`ADR-0039`](decisions/0039-tier1-closeout-addendum.md)。

## 收口口径与条件（先读）

- **所有者已于 2026-12-20 明确接受 conditional release**：本 RC 作为 Tier 1 条件发布候选，不宣称“全绿无条件发布”。
- **已闭合**：独立复核未发现 P0、P1-1/2/3 修复；真实模型 6 题基准；全量工作台发布包 + 远端 GitHub Actions CI；Tier 1 收口补强（Frida 会话统一到 core、LLM 裁判真实评估、`accepted` 宿主平台回执、浏览器 CDP 拦截/录制、v2 归档与恢复、03a 像素/动效/A11y 收尾）；旧 BFF ModelProfile 写 API 与旧 sessions/turns/DSH 诊断/agent_turns HTTP 移除；docs/var 规范与文档清理；本地 Playwright phase1–5 + UI parity 回归。
- **条件/仍 pending（所有者接受/登记，不宣称完成）**：**法务/外部律师签核：所有者于 2026-12-21 决定本轮 RC2 不要求法务签核**（记录见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；不宣称法务批准/不构成法律意见）；Docker 镜像/systemd 实机不验证；真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准**登记为后续实现**（Tier 2 Gate 补强）；真实 Android/Frida 设备（Windows 模拟器配置见 `docs/FRIDA_WINDOWS_EMULATOR.md`，待实测）、真实在线平台 `accepted` 闭环、真实模型 LLM 裁判长期质量评估、prtseek 实机参考截图（不下载第三方素材）仍为条件项。
- **条件项接受记录**：`docs/decisions/0039-tier1-closeout-addendum.md`、`docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`。Tier 2 Gate 拟以 **50 题模拟基准**（≥50 题、多类别/难度分层、真实模型、固定预算、负对照、可复现）替代“真实比赛≥2 次”；真实比赛/长跑/多 Agent/取消/成本继续作为后续验证；执行/验收标准见 `docs/prtseek-replication/status/phase-5-final-review.md` §8.5。

## Tier 1 收口补强（本轮新增）

- **Frida 会话统一**：core 内 `fridaManager` 实现 `frida_start/spawn/spawn_template/attach/stop/session/java_smoke`，全部经 ToolBroker（审批/策略/审计/证据/t 观察/角色/清理）；复用模板锁；fake runner/CLI 测试覆盖生命周期/冲突/超时/清理/审批；**真实设备验证 pending**（Windows 宿主机模拟器连接/配置步骤见 `docs/FRIDA_WINDOWS_EMULATOR.md`，待实测）。
- **LLM 裁判真实评估**：共享产品 judge prompt/解析/快照/超时路径；`scripts/eval_llm_judge.go` 14 条真实用例：baseline 11/14（78.6%）→ prompt-v2 14/14（100%），ask 率 14.3%，0 errors，tokens 6394/356，wall 4.9s；默认仍关闭；评估不进 `go test`。
- **`accepted` 平台回执**：新增受治理只读 `platform_acceptance`（仅平台已配置时可见；从不 SubmitFlag）；宿主结合 `submissions` accepted 台账 + `platform.ChallengeDetail(pid).already_solved` 生成 `acc-<tool_run_id>` 回执；`report_outcome(accepted)` 仅接受该宿主回执并逐项复核；普通证据/伪造/篡改/非 accepted/失败/拒绝/祖先或跨树均拒绝；平台未配置/不可达 fail-closed。**限制**：未绑定“本会话目标题”；真实在线平台未验证（fake platform + mock + 台账测试）。
- **浏览器 CDP 拦截/录制**：CDP `Fetch` 拦截全部 HTTP(S) 子请求（含 JS 私网/元数据，策略不允许即 abort）、`Network` 捕获请求/响应/重定向/错误/body；core 仅 loopback + per-session token 私有 bridge；统一 EgressPolicy（DNS+逐 IP）；捕获走统一 traffic 脱敏/截断/blob，`traffic_search/get/blob` 可查；不依赖宿主 `--proxy-server`。**限制**：仅 page HTTP(S)（WS/Service Worker/图片解码 body/超大 body 受限）；SSE 在 loadingFinished 落库。
- **完整归档恢复**：新归档 `cobble-agent-archive-v2`（manifest/SUMMARY/transcript messages+events+tool-runs+turns+usage/outcome/research/文件）；`POST /api/v1/agent/archives/{id}/restore` 安全校验/解包（路径/符号链接/zip bomb/数量/大小/凭据/未知根→整包拒绝）恢复为**新会话**（文件、只读历史、Outcome、可验证研究记忆；不重放 turns/tool-runs/model-usage，不覆盖源会话）；v1 仍可下载/部分恢复；AgentChatView 归档面板新增“恢复为新会话”。**限制**：内部 transcript 私有状态/历史模型上下文不恢复；v1 无 transcript。
- **03a 像素/动效/A11y 收尾**：状态字典（执行 15/目标 4/验证 4/结束原因 28 等）、missionBar、概览顺序/最近动态、转录分组（轮次/答案分段/含推理）、工具块命令预览与详情、审批卡详情/只读/过期、rail 计数/折叠/最近活动、Composer IME/拖拽/发送模式/停止、加载更早 80/页+锚点、文件/归档、`/btw` 桌面 38%+移动 85svh、skip link、Ctrl/Cmd+B 折叠、焦点圈定/Esc/恢复、对比度 ink 令牌、移动 390 44px/16px/safe-area、reduced-motion；`playwright-ui-parity.mjs` 20 项全绿 + 29 截图。**非目标/仍缺**：收尾提示词/超时收尾/触发器/自定义 Agent/触发行/Contest 书签、聊天内思考强度与“配置模型”弹窗、rail 最近 8 条与递归后代（后端仅直属+单条 last_activity）、审批 audit/model_input/correlation 字段、后端反向分页游标、WorkbenchShell/RolesView/Settings 内部分弹窗焦点圈定（off-limits，未改）；prtseek 已知缺陷按 03a 不照抄。
- **旧 BFF 兼容面移除**：ModelProfile 写 API（POST/PATCH/DELETE/rollback/test）→ 410 `legacy.api_removed`；移除 `sessions`/`turns`/`harness`/`harness_diagnostics`/`agent_turns`/`model_aliases` 路由与 schemas、旧组件、旧前端调用与死页（`ConversationsView`/`ConfigurationViews`/`LegacyAgentsView`）、`legacy-agents` 路由、`models-legacy-bff` 分区、`agent-tools`/`agent-settings` 别名；删除 6 个历史 Playwright 集成脚本；`playwright-agent-phase1..5` 按新行为更新。**保留兼容**：旧任务/旧报告/证据/Contest Auto 所需内部读取、旧 ModelProfile/AgentProfile/MCP GET（带 Deprecation/Sunset）、`/orchestrate`/reports runner/旧任务控制；旧 BFF Frida 只读检查/旧 ToolBroker 旧任务工具仅 legacy 兼容（新 Agent 一律走 core）；旧任务页会话列部分字段退化为“未上报”（无 500/死链）。
- **Agent 目录规范与文档清理**：`AGENTS.md` §2/§3/§4/§7/§9 明确 `docs/`（入库产品/ADR/提示词/报告/复核）与 `var/`（运行期/临时：`var/analysis`、`var/evidence`、`var/archive/docs`）及根目录禁令；归档旧状态/旧计划/旧发布说明到 `var/archive/docs/2026-12-docs-cleanup/`，`docs/migration/2026-12-docs-cleanup/README.md` 留映射；`docs/README.md` 重排权威顺序；阶段提示词 `phase-3/4/5` 纳入版本控制并随 docs 进入发布包；`route-audit.md` 清理。
- **GitHub 仓库与远端 CI**：`gh` 创建 [`vu1Art1st/Cobble`](https://github.com/vu1Art1st/Cobble)，`main` 默认分支；跟踪完整 `vendor/`（修复本地 exclude 导致的 CI 缺 `modernc.org/sqlite`）；control-plane job 构建 `bin/cobble`；Go/worker/control-plane/frontend/compliance jobs 在最终提交上全绿；Playwright job 为 self-hosted 可选（远端 skipped；本地 Chromium 回归记录在 `var/evidence/`）。

## 验证结果（真实运行）

| 项 | 结果 |
|---|---|
| 远端 GitHub Actions（最终提交） | **全绿**（Go vet/test、worker、control-plane pytest/mypy、frontend tsc/vitest/build、license/i18n；Playwright self-hosted job skipped by design） |
| 本地 `scripts/ci_gate.sh` | `CI_GATE_OK`（最终提交；日志 `var/evidence/frontend/ci-gate-final.log`） |
| 真实模型 6 题基准 | 最终代码复跑：正向 **5/5**、负对照不伪造、0 false completion、83 工具调用/11 探索性失败、916,539 tokens/cache_read 190,592、185.2s；首轮：5/5、98 工具调用/16 失败、1.07M tokens、198.3s（`deepseek-v4.1-flash`）；4h/真实比赛/多 Agent/取消/成本登记后续 |
| LLM 裁判真实评估 | baseline 11/14 → prompt-v2 14/14（0 errors，ask 14.3%，4.9s）；原始结果 `var/evidence/llm-judge/` |
| Playwright | **phase1–5 全部通过**（本轮实跑 phase2/phase4 于全新临时 workbench；UI 组实跑 phase1/3/5 + `playwright-ui-parity.mjs` 20 项）；`pageErrors=[]`、`failingResponses=[]`、`legacyRequests=[]` |
| 前端 | tsc 0；vitest 16 files/82 tests；vite build 0；i18n OK |
| Go | `go vet ./...` 0；`go test -count=1 ./...` 全包通过（CI 与本地）；含 Frida/judge/accepted/CDP/archive 新测试 |
| Control-plane | pytest 372 通过（旧 DSH/sessions/turns/harness 测试按移除更新/删除）；mypy 162 files 0 issues |
| 发布包 | 全量工作台包由最终提交构建；解包后 `start.sh check`、工具链、mock/worker、全量工作台启动（health/页面 200/未认证 401/auth status/stop）通过；sha256 见 `dist/<archive>.sha256` |

## 全量工作台发布包

- 产出：`dist/Cobble-<rev>-linux-<arch>.tar.gz` + `.sha256`（构建提交 = 最终 HEAD；哈希为发布附件，不写入 Git，避免构建后 docs-only 提交造成失配）。
- 内容：core/Contest Auto、worker/工具链、`control-plane/` 源码/配置/迁移/`uv.lock`/测试、`frontend/` 源码 + 预构建 `frontend/dist/`、docs（含阶段提示词与 ADR）；**不含** `.venv`/`data`/`node_modules`/`var`/`cobble.env`/cookies/数据库/凭据/第三方素材。
- 运行：解包后 `./start.sh build && ./start.sh check && ./start.sh workbench --no-build`；控制面需 `uv` + Python 3.14（`uv run --locked --no-dev cobble-api` 自动安装锁定依赖；首次需网络或 uv 缓存）；前端已预构建；core/Contest Auto 不依赖 `uv`/node。
- Docker 仍只构建 Contest Auto core 镜像（不含 BFF/前端），本轮不验证；systemd 未实机重跑；native 全量工作台包已验证。

## 升级/兼容/回滚

- 升级：备份 `var/data/cobble.db`、`control-plane/data/cobble.sqlite3`、sessions/workspace/library/archives、master key、`cobble.env`；构建/门禁；首次启动自动 schema v17–v20→v21；旧配置迁移 `cobble.legacy_mcp_migrate` / `legacy_model_migrate`（dry-run/apply/report/rollback，不迁明文）；验证登录/对话/工具审批/模型/旧任务报告/证据/Contest Auto。
- 回滚：恢复升级前备份并回退旧二进制；旧版本忽略新增表/列。
- 兼容/移除：旧 BFF MCP/AgentProfile/评审写与 ModelProfile 写均 410；旧 `sessions`/`turns`/`harness`/`agent_turns`/`model_aliases` HTTP 已移除；旧 ModelProfile/AgentProfile/MCP GET 只读保留（Deprecation/Sunset）；Report 创建使用内部 runner；旧任务页会话列部分字段降级显示；旧 Frida 控制台/旧工具仅 legacy；新 Agent Frida/Models/工具/归档全部 core-owned。
- 部署：BFF 仅在 TLS 反代后暴露；core 只绑本机/受信网络；认证默认启用；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发；详见 `deploy/README.md`。

## 已知限制/条件/后续登记（不宣称完成）

1. 法务/外部律师签核：所有者决定本轮 RC2 不要求（2026-12-21；见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`）；未宣称法务批准，不构成法律意见；未来商业化/对外托管服务/受监管场景可另行安排。
2. 真实 4h/真实比赛/多 Agent/取消恢复/真实成本基准：登记为后续实现；Tier 2 Gate 前补真实长跑/≥10 题或 2 次比赛数据。
3. Docker 镜像/systemd 实机不验证；prtseek 实机参考截图未生成（不下载/分发第三方素材）；03a 全部非目标/仍缺项见上（不假实现）。
4. 真实 Android/Frida 设备、真实在线平台 `accepted` 闭环、LLM 裁判长期质量评估、真实模型 Flash Responses 分支、CDP WS/worker/大 body、archive v1 transcript/内部上下文、旧 BFF 只读兼容/旧 Frida/旧任务页字段、CDP bridge 安全边界、模型池等原 P2 项均为后续/条件项。
5. 旧 BFF 只读 ModelProfile/AgentProfile/MCP 仍是 BFF 侧旧数据；写入口已封死；迁移命令继续负责搬 core。

## 合规与源码

- 许可：AGPL-3.0（`LICENSE`、`NOTICE`、`docs/licensing/provenance.md`、`docs/THIRD_PARTY_NOTICES.md`）；移植的 prtseek 研究/派发/outcome/流量/拦截/自定义/技能/MCP/UI/Flash 等逐文件登记并去品牌/去 pentest/去 ARTEX。
- 品牌/素材：`docs/legal/BRAND_AND_ASSETS.md`；未包含 PRTS/prtseek 品牌、第三方截图或原《使用须知》。
- 条款：`docs/legal/TERMS_OF_USE.md`（工程定稿；所有者决定本轮 RC2 不要求法务签核，见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`；不构成法务批准/法律意见）；页面/API 提供条款与源码入口。
- 源码提供：公开 GitHub 仓库 + 全量发布包含 core/worker/control-plane/frontend 源码/构建材料（不含依赖缓存）；工作台“关于/源码与许可”提供入口（`COBBLE_SOURCE_URL` 可配置）。
- 报告/证据索引：`docs/README.md`、`docs/prtseek-replication/status/*`、`docs/SECURITY_AUDIT_PHASE5.md`、`deploy/README.md`；内部证据在 `var/evidence/`（忽略）。
