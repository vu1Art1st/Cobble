# Cobble 文档索引

## 权威顺序

0. `AGENTS.md`：目录归属、运行期产物写入位置、禁止提交清单和构建门禁。
1. `docs/ARCHITECTURE_REALIGNMENT.md`：当前架构与产品纠偏基线。
2. `docs/decisions/0029-cobble-native-backend-workbench.md`：不可违反的后端与工作台边界。
3. `docs/WORKBENCH_UX_SPEC.md`：工作台页面、交互和验收规格。
4. `docs/NEXT_ITERATION_PLAN.md`：在上述边界内的迭代顺序。
5. `docs/PLATFORM_CONTRACT.md`：比赛平台适配契约。

## 当前文档

- `docs/ARCHITECTURE_REALIGNMENT.md`：Cobble core、DSH、control-plane 与工作台的职责和迁移顺序。
- `docs/WORKBENCH_UX_SPEC.md`：仪表盘、对话、任务、题目、报告、LLM、MCP、Agent 和设置的产品规格。
- `docs/WORKBENCH_FRONTEND.md`：前端工作台的本地验证步骤与已验收结论。
- `docs/WORKBENCH_API_CONTRACT.md`：工作台 HTTP/SSE 契约（含 Phase 2/3/4 增量与验收测试索引）。
- `docs/BACKEND_PHASE4_STATUS.md`：Phase 4 后端实现状态与目标状态的分别标注、门禁结果与未达成项。
- `README.md`：项目安装、运行和使用说明。
- `docs/NEXT_ITERATION_PLAN.md`：当前功能基线、后续任务和验收标准。
- `docs/PLATFORM_CONTRACT.md`：Cobble 与比赛平台之间的稳定契约。
- `docs/decisions/README.md`：架构决策记录索引。

## 迁移记录

- `docs/migration/2026-11-build-restore/`：2026-11-28 构建恢复与目录治理的实施方案与验收报告（一次性记录，不再指导实现）。

## 历史文档

- `docs/PROJECT_HISTORY.md`：早期 Cobble 设计、harness 演进、CairnRE 吸收和 2026-10-31 工作台偏移记录。

## 维护规则

- 当前实现和后续计划只写入“当前文档”。
- 已完成且不再指导实现的阶段性文档合并到 `PROJECT_HISTORY.md`，不再保留独立副本。
- 架构级决策继续使用 ADR，不把新的决策只写进历史文档。
- 删除 CairnRE 或其他已吸收项目后，Cobble 保持唯一开发和发布入口。
- 实现状态与目标状态必须分别标注；不得把过渡实现写成产品终态。
- DSH、ARTEX、CyberStrikeAI 只能作为受约束的参考或适配层，不得形成第二套业务事实源。
- 新增顶层目录、运行期目录或忽略规则时，必须同步更新 `AGENTS.md` 与本索引。
