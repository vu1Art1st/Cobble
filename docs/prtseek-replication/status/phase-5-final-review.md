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

- 修复：`scripts/package_release.sh` 打包 `control-plane/` 与 `frontend/`（含预构建 `frontend/dist/`），排除 `.venv`/`data`/`var`/缓存/`node_modules`/`cobble.env`/未跟踪阶段提示词；manifest 增加工作台必需文件与敏感/依赖目录守卫；在解包目录实际执行 `start.sh workbench --no-build` 并验证 `/api/v1/health`、页面 HTTP 200、未认证 `/api/v1/agent/*` 401、`/api/v1/auth/status`，再 `stop` 清理；`workbench_check` 在前置缺失时返回非 0，不再把缺失当“检查通过”；`runtime_check` 如实说明经 `uv run` 启动。
- 构建/hash：发布包由**最终提交**构建；归档名含 `git rev-parse --short=12 HEAD`；sha256 写同目录 `.sha256`（发布附件，不提交；`phase-5.md`/发布说明不内嵌固定 hash）。阶段提示词 `docs/prtseek-replication/prompts/phase-{3,4,5}.md`（未跟踪内部资料）不进入包，保证包内容与提交对应。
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
| 法务/负责人《使用条款》签核 | **pending** | `TERMS_OF_USE.md` 工程定稿；未宣称批准；发布说明/UI 如实标注 |
| 本地全量门禁 | 见 §6 | 最终提交上运行 `scripts/ci_gate.sh`，日志 `var/evidence/frontend/ci-gate-final.log` |
| 远端 GitHub Actions CI | **未运行** | workflow 已就绪；本地通过不等于远端通过 |
| Docker 镜像/systemd 实机 | **未验证** | Dockerfile 仍只构建 Contest Auto core；native 全量工作台包已验证 |
| prtseek 实机参考截图 | **未生成** | 无构建/C 环境、不下载第三方素材；保留 `var/evidence/prtseek-reference/NOTE.md` + 03a/计算样式断言 + Cobble 实机截图 |
| 03a 全部像素/动效/键盘/A11y 细节 | **部分** | 关键主题/布局/响应式/触控/焦点/reduced-motion/认证/管理/工作区等回归通过；未逐条全量 |
| Frida 会话统一 / LLM 裁判真实评估 / `accepted` 平台回执 / 浏览器 CDP / 完整归档恢复 | **未完成/条件项** | 已如实记录；core 仅 Frida 子集、`accepted` 保持不替代 flag grounding/平台提交 |
| 旧 BFF ModelProfile 写 API 只读/移除 | **兼容窗口** | 已 deprecated，仍可写；新路径不使用；迁移命令提供 |

## 6. 最终验证记录

- 真实模型基准：`benchmarks/agent/run_bench.py --mode real`（source `cobble.env`）→ exit 0；5/5 正向、0 false completion、负对照不伪造；耗时 198.3s；98 工具调用/16 失败；约 1.07M tokens（cache_read 400k）。详见 benchmark 报告。
- P1 修复验证：Go `internal/agent`/`internal/blackboard` 通过；前端 `tsc`、`vitest` 15 files/74 tests、`i18n` 通过；目标事件测试 `-count=20` 通过。
- 最终 `ci_gate.sh`：见 `var/evidence/frontend/ci-gate-final.log` 末行 `CI_GATE_OK`（本次收口重跑；Go vet/test、worker、control-plane 381、mypy、frontend tsc/vitest/build、i18n、licenses bash+zsh、start.sh build/status、toolcheck、m0）。
- 全量工作台发布包：`scripts/package_release.sh` 从最终提交构建；解包后 `start.sh check`、mock/worker、全量工作台（health/页面 200/未认证 401/auth status/stop）验证通过；归档与 `.sha256` 见 `dist/`；构建提交/hash 以最终答复与 `dist/*.sha256` 为准（不写入 Git）。
- 说明：本次收口未重新跑全部 Playwright（阶段 5 报告记录 phase1–4 + phase5 通过；本次改动涉及 Models 页只读/选择逻辑与运行终态，建议发布前在目标环境补跑 `playwright-agent-phase5.mjs` 与视觉回归；`ci_gate.sh` 的 Playwright 为可选 self-hosted job）。

## 7. 收口结论（建议口径）

> **Tier 1 功能/代码收口完成，P1 复核项已修复，真实模型 6 题基准通过，全量工作台 RC 包已验证；可作为“条件 RC”交付。正式公开发布仍需：法务/负责人签核（或明确接受 conditional release）、负责人接受 §4/§5 的已登记条件项，并在目标环境完成远端 CI/Playwright/镜像等发布验证。**

后续：不再生成阶段 6 提示词；Tier 2 按 P6a–P6d 另立 ADR/提示词，并先过 Gate G6。
