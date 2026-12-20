# Architecture Decision Records

Use an ADR when a change affects architecture, a public contract, data schema, Prompt structure, permissions, concurrency, or a pinned upstream.

## Process

1. Copy `0000-template.md` to the next four-digit identifier.
2. Record context, alternatives, decision, consequences, migration, and verification.
3. Link the ADR from the affected plan or specification.
4. Do not rewrite an accepted ADR; supersede it with a new one.

## Status values

- `proposed`
- `accepted`
- `rejected`
- `superseded`
- `deprecated`

## Current Harness Decisions

- `0007-local-dsh-pi-ai-runtime.md`
- `0008-dsh-python-runtime-client.md`
- `0010-harness-runtime-api.md`
- `0011-dsh-session-mirror.md`
- `0012-dsh-session-mirror-verify.md`
- `0013-strata-local-runtime.md`
- `0014-prompt-context-registry.md`
- `0015-context-planning-and-summaries.md`
- `0016-dsh-prompt-state-bridge.md`
- `0017-agent-turn-coordinator.md`
- `0018-task-state-checkpoints-recovery.md`
- `0019-intent-loop-and-usage-ledger.md`
- `0020-adb-frida-device-handlers.md`
- `0021-managed-frida-sessions.md`
- `0022-apk-ingest-tool-calls-jadx.md`
- `0023-frontend-lockfile-isolation.md`
- `0024-tool-evidence-materialization.md`
- `0025-frida-session-inspection-api.md`

- `0026-cobble-native-runtime-boundary.md`
- `0027-native-subagent-shell-web.md`
- `0028-harness-diagnostics-tool-readiness.md`
- `0029-cobble-native-backend-workbench.md`
- `0030-profile-namespace-tool-mapping.md`
- `0031-dual-graph-boundary-and-single-writer.md`
- `0032-naming-unification-and-compat-window.md`
- `0033-dsh-reuse-boundary.md`
- `0034-native-agent-runtime-and-toolbroker.md`（原生 Go core + in-process norma + core 单写者 + ToolBroker 统一 + 双模一体 + 旧 DSH 对话路径处置；见 `docs/prtseek-replication/status/phase-1.md`）
- `0035-ctf-research-protocol-and-delegation.md`（阶段 2：schema v18、四角色、研究记忆/续研/停滞门禁、委派树、共享预算、provenance 扩展 outcome schema；见 `docs/prtseek-replication/status/phase-2.md`）
- `0036-ctf-tool-platform-and-policy.md`（阶段 3：schema v19、工具平台/流量/自定义/技能/MCP/浏览器/PTY/设备适配、统一策略与审批/脚本快照/裁判/网络 SSRF、Tier 1.5 管理面；见 `docs/prtseek-replication/status/phase-3.md`）
- `0037-phase4-auth-ia-role-versions-workspace-library.md`（阶段 4：BFF 安全域/会话/CSRF/Basic Auth、统一 IA/视觉、core 角色版本/可见性/Workspace/题库、schema v20、旧 BFF MCP 迁移；见 `docs/prtseek-replication/status/phase-4.md`）
- `0038-phase5-model-resilience-tier1-closeout.md`（阶段 5：schema v21、core 模型统一/profile 池/熔断/重试/限流/健康/用量/思考/前缀/Flash、`/btw`/置顶删除/变量/CTFd/ZIP/FTS5/MCP 池/代理流式、认证与旧 BFF 清理、CI/基准/发布合规；见 `docs/prtseek-replication/status/phase-5.md`）
- `0039-tier1-closeout-addendum.md`（Tier 1 收口补强：所有者接受 conditional release、旧 BFF ModelProfile 写/旧 sessions·turns·DSH 诊断 API 移除、Frida 会话统一到 core、LLM 裁判真实评估、`accepted` 平台回执、浏览器 CDP 拦截/录制、v2 归档恢复、03a 细节、docs/var 规范与清理、GitHub 仓库/远端 CI；见 `docs/prtseek-replication/status/phase-5-final-review.md` 补记）

## Binding Architecture Baseline

ADR-0029 is the binding decision for backend ownership and workbench scope. It is reinforced by ADR-0034 (native Go core + in-process norma runtime, core single writer, ToolBroker for every tool) and ADR-0035 (phase 2 research protocol, four roles, delegation tree, shared budget, outcome schema) ADR-0036 (phase 3 tool platform, schema v19 and unified policy/approval/network governance), ADR-0037 (phase 4 BFF security domain/auth, unified IA, core role versions/workspace/library and schema v20), ADR-0038 (phase 5 core model resilience, schema v21, Tier 1 close-out), and ADR-0039 (Tier 1 closeout addendum: conditional release, legacy BFF API removal, Frida/judge/accepted/CDP/archive restore, docs/var rules and GitHub CI). ADR-0031 (single writer / dual graph) and ADR-0033 (DSH is optional diagnostics, not the agent kernel) remain in force. Older ADRs remain valid only where they do not conflict with ADR-0029/0034/0035.
