# Cobble 文档索引

> 文档与目录使用约定见 [`AGENTS.md`](../AGENTS.md) §7：`docs/` 只存需要入库的文档；只读复核/临时分析放 `var/analysis/`，截图、Playwright、门禁日志、基准结果、归档验证放 `var/evidence/`；工具自动留痕不入库。

## 权威顺序

0. `AGENTS.md`：目录归属、运行期产物写入位置、禁止提交清单、文档规则和构建门禁。
1. `docs/ARCHITECTURE_REALIGNMENT.md`：当前架构与产品纠偏基线。
2. `docs/decisions/0029-cobble-native-backend-workbench.md`：不可违反的后端与工作台边界。
3. `docs/WORKBENCH_UX_SPEC.md`：工作台页面、交互和验收规格。
4. `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`：最终 P0–P5 / M0–M5 开发计划与 CTF-only Tier 2 路线（Tier 1 已按阶段 1–5 交付）。
5. `docs/prtseek-replication/status/phase-5.md`、`docs/prtseek-replication/status/phase-5-final-review.md`、`docs/PHASE5_TIER1_RELEASE_NOTES.md`：当前阶段状态、最终复核与 Tier 1 发布口径。
6. `docs/PLATFORM_CONTRACT.md`：比赛平台适配契约。

## 当前文档

### 架构、产品与契约

- `docs/ARCHITECTURE_REALIGNMENT.md`：Cobble core、DSH、control-plane 与工作台的职责和迁移顺序。
- `docs/WORKBENCH_UX_SPEC.md`：仪表盘、对话、任务、题目、报告、LLM、MCP、Agent 和设置的产品规格。
- `docs/WORKBENCH_FRONTEND.md`：前端工作台的本地验证步骤与已验收结论。
- `docs/WORKBENCH_API_CONTRACT.md`：工作台 HTTP/SSE 契约（含 Phase 2/3/4/5 增量与验收测试索引）。
- `docs/PLATFORM_CONTRACT.md`：Cobble 与比赛平台之间的稳定契约。
- `docs/FRIDA_WINDOWS_EMULATOR.md`：Windows 宿主机 Android 模拟器 + Linux/Cobble 的 Frida 连接配置指南（ADB 端口暴露、root/ABI、`COBBLE_FRIDA_*`、手动兜底与排障；真实环境待实测）。
- `docs/decisions/README.md`：架构决策记录索引（ADR-0000..0039；已接受的 ADR 不改写，新决策走新 ADR）。
- `docs/decisions/0031-dual-graph-boundary-and-single-writer.md`：双图边界与单写者（图事实只由 core 写，BFF `task_intents` 不是图事实）。
- `docs/decisions/0032-naming-unification-and-compat-window.md`：Cairn→Cobble 命名统一与兼容窗口（旧 env/旧库/旧 profile 保留并告警）。
- `docs/decisions/0033-dsh-reuse-boundary.md`：DSH 复用边界（不迁基座、不 fork、只读会话镜像）。
- `docs/decisions/0034-native-agent-runtime-and-toolbroker.md`：原生 Agent Runtime（in-process norma v0.4.3）+ core 单写者 + ToolBroker 统一 + 双模一体 + 旧 DSH 对话路径处置。
- `docs/decisions/0035-ctf-research-protocol-and-delegation.md`：阶段 2 CTF 研究协议 + 四角色 + 委派树/共享预算 + outcome schema（schema v18）。
- `docs/decisions/0036-ctf-tool-platform-and-policy.md`：阶段 3 工具平台/流量/自定义/技能/MCP/浏览器/PTY/设备适配、统一策略与审批（schema v19）。
- `docs/decisions/0037-phase4-auth-ia-role-versions-workspace-library.md`：阶段 4 BFF 安全域/认证、统一 IA、core 角色版本/Workspace/题库（schema v20）。
- `docs/decisions/0038-phase5-model-resilience-tier1-closeout.md`：阶段 5 模型韧性、schema v21 与 Tier 1 收口。
- `docs/decisions/0039-tier1-closeout-addendum.md`：Tier 1 收口补强——conditional release、旧 BFF 兼容面移除、Frida 会话统一、LLM 裁判真实评估、`accepted` 平台回执、浏览器 CDP 拦截/录制、v2 归档恢复、03a 细节、docs/var 规范与 GitHub CI。

### 阶段提示词、状态与最终复核

- `docs/prtseek-replication/status/phase-1.md`：阶段 1（P0+P1 / M0+M1）实现状态、测试证据、已知限制与阶段 2 交接。
- `docs/prtseek-replication/status/phase-2.md`：阶段 2（P2 / M2）实现状态：研究协议/四角色/多 Agent/outcome/writeup、schema v18/API/事件/工具、测试结果、偏差与阶段 3 交接。
- `docs/prtseek-replication/status/phase-3.md`：阶段 3（P3 / M3）实现状态：worker 22/流量/自定义/技能/MCP/浏览器/PTY/设备适配、安全治理、schema v19/API/事件/工具矩阵、Tier 1.5 管理页、测试真实结果、偏差与阶段 4 交接。
- `docs/prtseek-replication/status/phase-4.md`：阶段 4（P4 / M4）实现状态：像素 IA/视觉、BFF 认证/网关、Agents 角色版本编辑器、Workspace、Contest Import/题库、旧 BFF 部分统一与阶段 5 交接。
- `docs/prtseek-replication/status/phase-5.md`：阶段 5（P5 / M5）完成报告 / Tier 1 收口逐项关账（含 P5 后最终复核补记）。
- `docs/prtseek-replication/status/phase-5-final-review.md`：P5 后最终复核与 Tier 1 收口补记（独立 P0/P1/P2、P1-1/2/3 修复、真实模型基准、全量工作台包、G5/发布条件）。
- `docs/prtseek-replication/status/phase-5-benchmark.md`：CTF Agent 基准（fake 5/5 + 负对照；真实模型 5/5 正向、负对照不伪造；4h/多 Agent/取消 pending）。
- `docs/PHASE5_TIER1_RELEASE_NOTES.md`：Tier 1 RC 发布说明（全量工作台包、收口口径、未闭合条件）。
- `docs/SECURITY_AUDIT_PHASE5.md`：阶段 5 安全与可靠性审计。
- `docs/prtseek-replication/prompts/README.md`：五阶段开发提示词索引（阶段 1–5 均已完成，仅留档）。
- `docs/prtseek-replication/prompts/phase-1.md` … `phase-5.md`：五阶段提示词原文（与 `status/phase-1.md` … `phase-5.md` 一一对应；`phase-3/4/5.md` 由 `scripts/package_release.sh` 排除在发布包外）。

### 合规与许可

- `docs/licensing/provenance.md`：AGPL 来源与复用记录（prtseek/ARTEX/norma、版本/commit、复用/排除项、源码提供方式）。
- `docs/licensing/norma.md`：norma v0.4.3 授权依据、license、vendor 范围与补丁记录。
- `docs/legal/BRAND_AND_ASSETS.md`：Cobble 品牌/素材规则与内部参考隔离。
- `docs/legal/TERMS_OF_USE.md`：Cobble 自有使用条款工程定稿（2026-12-phase4；所有者决定本轮 RC2 不要求法务签核，不构成法务批准/法律意见）。
- `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`：Tier 1 RC2 所有者验收与法务审阅处置记录（2026-12-21；所有者接受 conditional release、本轮不要求法务签核、登记条件项）。
- `docs/legal/TERMS_OF_USE_DRAFT.md`：Cobble 自有使用条款草案历史留档（法务审阅记录）。
- `docs/THIRD_PARTY_NOTICES.md`：第三方依赖许可清单（Go/npm/Python）。

### 仓库与部署入口

- `README.md`：项目安装、运行和使用说明。
- `AGENTS.md`：目录归属、运行期产物写入位置、禁止提交清单、文档规则和构建门禁。
- `deploy/README.md`：部署/HTTPS 反代/认证初始化/备份恢复/升级回滚/旧 BFF 迁移/发布包说明。
- `.github/workflows/ci.yml`：GitHub Actions 门禁（Go/worker/control-plane/frontend/license/i18n；Playwright 为需 runner 变量启用的 self-hosted job）。

## 专题分析

- `docs/prtseek-replication/README.md`：prtseek v2.1.0 对标拆解与像素级复刻路线（`01` prtseek 拆解、`02` Cobble 基线、`03` 差距矩阵、`03a` UI/UX 像素级清单、`03b` AC 验收清单、`04` 复刻路线、`05` 证据索引、`06` Tier 1 初版/AGPL 清单、**`07` 最终版 P0–P5 与 M0–M5 开发计划**）。

## 迁移记录

- `docs/migration/2026-11-build-restore/`：2026-11-28 构建恢复与目录治理的实施方案与验收报告（一次性记录，不再指导实现）。
- `docs/migration/2026-12-phase5-naming/`：第五阶段 Cairn→Cobble 命名迁移记录、兼容别名与验证结果（一次性记录）。
- `docs/migration/2026-12-docs-cleanup/README.md`：2026-12 文档清理与目录规范迁移记录（旧后端阶段状态、旧计划、旧发布说明、门禁日志与 `route-audit` 的归档/删除/引用修正；一次性记录）。
- 阶段 5 的旧 BFF ModelProfile/MCP 数据迁移不是数据库迁移目录内容，使用 `control-plane/src/cobble/legacy_*_migrate.py` 一次性命令（见 `deploy/README.md`）。

## 历史文档

- `docs/PROJECT_HISTORY.md`：早期 Cobble 设计、harness 演进、CairnRE 吸收和 2026-10-31 工作台偏移记录。

## 维护规则

- 当前实现和后续计划只写入“当前文档”；已经结束且不再指导实现的旧状态、重复发布说明、旧计划不保留在 `docs/` 根下。
- 有历史价值的旧文档归档到 `var/archive/docs/<yyyy-mm>/`，并在 `docs/migration/<yyyy-mm-topic>/README.md` 留一次记录；现行阶段的 `status/phase-*`、最终复核与发布说明保留在 `docs/`。
- 新增、删除或归档文档后同步本索引；新增顶层目录或忽略规则时同步 `AGENTS.md` 与本索引。
- 架构级决策继续使用 ADR，不把新的决策只写进历史文档；已接受的 ADR 不改写，用新 ADR 取代。
- 实现状态与目标状态必须分别标注；不得把过渡实现写成产品终态。
- 临时分析/复核草稿放 `var/analysis/`，截图/Playwright/门禁日志/基准结果/归档验证放 `var/evidence/`；不得写入 `docs/`，也不得从 `var/` 引用为产品文档。
- 提示词与阶段报告落 `docs/prtseek-replication/prompts/` 与 `docs/prtseek-replication/status/`；工具自动留痕（如 `route-audit*.md`）不入库；提交前核对 `git status --porcelain`。
- 删除 CairnRE 或其他已吸收项目后，Cobble 保持唯一开发和发布入口。
- DSH、ARTEX、CyberStrikeAI 只能作为受约束的参考或适配层，不得形成第二套业务事实源。
