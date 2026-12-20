# 2026-12 文档清理与目录规范迁移记录

> 日期：2026-12-20（Asia/Shanghai）
> 分支：`feat/prtseek-phase5`
> 性质：一次性清理记录（不指导后续实现）。后续文档落点与目录规则见 [`AGENTS.md`](../../../AGENTS.md) §3、§7 与 [`docs/README.md`](../../README.md)。

## 1. 背景与原则

- 清理 `docs/` 根下已被取代的后端阶段状态、旧计划、重复发布说明与工具自动留痕，使 `docs/` 只保留权威/现行文档。
- **不删除数据**：被清理文件移到 `var/archive/docs/2026-12-docs-cleanup/`（`var/` 已忽略，仅本机保留）；已入库文件同时仍可从 git 历史恢复。`route-audit.md` 从未入库，仅保留在本机归档中。
- 历史阶段报告（`docs/prtseek-replication/status/phase-1..5*.md`）、最终复核、Tier 1 发布说明、安全审计、ADR、合规/许可、`WORKBENCH_*`、`PLATFORM_CONTRACT` 保留。

## 2. 清理清单

### 2.1 移入 `var/archive/docs/2026-12-docs-cleanup/`（从 `docs/` 根移除）

| 原路径 | 内容 | 原因 | 现行替代/依据 |
|---|---|---|---|
| `docs/BACKEND_PHASE2_STATUS.md` | 后端 Phase 2 状态（2026-10-31） | 已被 Phase 3/4 与原生 Agent Runtime 取代；2026-11 迁移记录已标注“并入后删除” | `docs/prtseek-replication/status/phase-1.md`、`phase-2.md`、`phase-3.md` |
| `docs/BACKEND_PHASE3_STATUS.md` | 后端 Phase 3 状态（2026-11-28） | 历史阶段状态，已由后续阶段收口 | `docs/prtseek-replication/status/phase-3.md` |
| `docs/BACKEND_PHASE4_STATUS.md` | 后端 Phase 4 状态（2026-12-01） | 历史阶段状态，已由后续阶段收口 | `docs/prtseek-replication/status/phase-4.md` |
| `docs/PHASE5_PREP_PLAN.md` | 第五阶段前置专项方案（2026-12-18；中文/命名/双图/配置/DSH） | 规划已完成，决策已落入 ADR-0031/0032/0033 | `docs/decisions/0031-*.md`、`0032-*.md`、`0033-*.md`、`docs/migration/2026-12-phase5-naming/` |
| `docs/PHASE5_STATUS.md` | 后端/前端第五阶段状态（2026-12-18） | 历史阶段状态；与 prtseek 阶段 5 报告重名易混 | `docs/prtseek-replication/status/phase-5.md`、`phase-5-final-review.md` |
| `docs/PHASE5_RELEASE_NOTES.md` | 第五阶段前置专项发布说明（2026-12-18） | 旧发布说明，已被 Tier 1 发布说明取代 | `docs/PHASE5_TIER1_RELEASE_NOTES.md` |
| `docs/NEXT_ITERATION_PLAN.md` | 早期迭代规划（2026-10-31） | 早于 ADR-0034..0038 与五阶段计划，已被最终计划取代 | `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`、`docs/ARCHITECTURE_REALIGNMENT.md` |
| `route-audit.md`（仓库根，未跟踪） | route-boost 自动留痕（2026-12-02） | 工具自动留痕，无引用、不属于产品文档；从未入库 | 无；归档保留于本机 |

> `docs/PHASE5_BACKEND_GATE_LOG.md` 属门禁证据 → 移至 `var/evidence/gates/2026-12-18-phase5-backend-gate-log.md`（不随 `docs/` 入库）。

### 2.2 保留（核对后确认仍需入库）

- 权威与基线：`AGENTS.md`、`docs/README.md`、`docs/ARCHITECTURE_REALIGNMENT.md`、`docs/decisions/0001..0038`、`docs/PLATFORM_CONTRACT.md`、`docs/WORKBENCH_*`、`docs/PROJECT_HISTORY.md`。
- 阶段状态/复核：`docs/prtseek-replication/status/phase-1.md` … `phase-5.md`、`phase-5-final-review.md`、`phase-5-benchmark.md`、`docs/PHASE5_TIER1_RELEASE_NOTES.md`、`docs/SECURITY_AUDIT_PHASE5.md`、`docs/prtseek-replication/prompts/phase-1.md` … `phase-5.md` + `README.md`。
- 合规/许可：`docs/licensing/*`、`docs/legal/*`、`docs/THIRD_PARTY_NOTICES.md`。
- 专题分析：`docs/prtseek-replication/{README,01..07,03a,03b}.md`。
- 迁移记录：`docs/migration/2026-11-build-restore/`、`docs/migration/2026-12-phase5-naming/`、本目录。

## 3. 引用修正

- `docs/README.md`：重排权威顺序与索引；移除已归档条目；登记本迁移记录；维护规则与 `AGENTS.md` §7 对齐。
- `docs/PROJECT_HISTORY.md`：指向现行阶段状态/最终计划，不再指向 `NEXT_ITERATION_PLAN.md`。
- `docs/WORKBENCH_API_CONTRACT.md`、`docs/WORKBENCH_FRONTEND.md`：把对旧后端状态/门禁日志的引用改为归档说明或现行状态入口。
- `docs/prtseek-replication/README.md`、`02-cobble-baseline.md`、`03-gap-matrix.md`、`05-evidence-index.md`：`docs/PHASE5_STATUS.md` 引用标注为已归档并指向本记录；`route-audit.md` 基线说明标注已归档。
- `deploy/README.md`：阶段提示词说明由“未跟踪的内部文件”改为“内部提示词文件（不进入发布包）”，待阶段提示词纳入版本控制后仍成立。
- 根 `README.md`（不在本次修改范围）：第 23 行仍链接 `docs/NEXT_ITERATION_PLAN.md`，需由 lead 改指现行计划/索引；运行期目录树建议补 `var/analysis/` 并同步 `var/evidence/`、`var/archive/` 说明。

## 4. 保留的历史提及（非断链）

以下位置仍出现被清理文件名，属于历史记录/当时的工作树描述，不是 Markdown 链接；按“不改写历史阶段报告/提示词/受保护文档”的边界保留：

- `docs/prtseek-replication/status/phase-2.md`、`phase-3.md`、`phase-4.md`、`phase-5.md`：`route-audit.md` 为当时未跟踪文件。
- `docs/prtseek-replication/prompts/phase-1.md` … `phase-5.md`：当时要求保留未跟踪 `route-audit.md`。
- `docs/migration/2026-11-build-restore/PHASE2_DIRECTORY_GOVERNANCE.md`：历史治理记录提到 `docs/BACKEND_PHASE2_STATUS.md`。
- `docs/migration/2026-12-docs-cleanup/README.md`（本文件）：清理映射表。

## 5. 验证

- `bash scripts/check_licenses.sh` → `license gate: OK`（exit 0）。
- `bash scripts/check_i18n.sh` → `i18n gate: OK`（exit 0）。
- `git diff --check -- AGENTS.md deploy/README.md docs` → exit 0。全仓 `git diff --check` 当前另报 `internal/agent/phase3_policy.go` 的空白问题（并行改动，不在本次范围，需对应 owner 修复）。
- Markdown 相对链接检查（`docs/` + `README.md` + `AGENTS.md` + `deploy/README.md`）：除根 `README.md:23` 待 lead 修正的 `docs/NEXT_ITERATION_PLAN.md` 外，0 断链。
- 失效文件名 grep（README/AGENTS/docs/scripts/tests/.github/deploy/源码）：除本记录、上文 §4 历史提及与根 `README.md:23` 外，无对已清理文档的引用；脚本、测试、CI、license/i18n 门禁均不引用被清理文件。
- `git status --porcelain`：仅文档增删改 + 未跟踪的 `docs/prtseek-replication/prompts/phase-{3,4,5}.md`（保留待 lead 提交）；无 `var/`、凭据、构建产物进入 git 跟踪。
- 提示词 `docs/prtseek-replication/prompts/phase-3.md`、`phase-4.md`、`phase-5.md` 在清理前为未跟踪；保留原样，由 lead 纳入版本控制（`scripts/package_release.sh` 仍排除这三份提示词，不进入发布包）。
