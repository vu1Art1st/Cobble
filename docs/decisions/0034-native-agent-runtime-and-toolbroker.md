# 0034: Native Agent Runtime (in-process norma) and Unified ToolBroker

- Status: accepted
- Date: 2026-12-20
- Owners: Cobble core / architecture
- Supersedes: none (revises execution-path clauses of 0029/0033; reinforces 0031)
- Constrains: 0029, 0031, 0033

## Context

Cobble 的批处理解题引擎（Contest Auto）与治理/证据底座成熟，但工作台对话长期依赖 DSH 文本
路径：没有原生工具调用循环、执行轨迹、审批卡、会话恢复或证据落库。prtseek v2.1.0 的交互式
CTF 研究体验与 Cobble 的治理底座之间缺少一个“真正会调用受治理工具的原生 Agent Runtime”。

2026-12-20 项目决策：Cobble 整体按 **AGPL-3.0** 发布/提供，履行源码义务；`norma v0.4.3` 在
AGPL 下可用（见 `docs/licensing/norma.md`）；可选择性复用 prtseek 的 CTF 原创逻辑/提示词/UI，
但排除渗透测试/ARTEX 域、品牌资产、登录须知与第三方截图。

## Decision

1. **原生 Go core + in-process norma**：在 Cobble core（`internal/agent/`）内直接集成
   `norma v0.4.3`（vendor 固定、离线构建），使用其 `agentcore.Session` / `harness.Query`
   流式多步循环、`compaction`、`transcript`、`hook`、`llm` provider；不 fork prtseek 整体，
   不把 DSH 作为 Agent 内核。模型调用支持现有 `COBBLE_MODEL_*` OpenAI-compatible / Anthropic /
   Responses 配置与测试用确定性 fake provider。
2. **core 是唯一写入者（继续 0029/0031）**：Agent 会话、回合、运行、事件、工具运行、证据、
   产物、审批、租约、outcome、模型 profile、审计哈希链全部由 Go core 写入其 SQLite（schema
   v17+）。BFF 只做同源 REST/SSE 代理（`/api/v1/agent/**`），不建第二套事实、不双写。
3. **所有工具统一经过 Cobble ToolBroker，无绕过**：包括文件读写/编辑（Read/Write/Edit/
   MultiEdit/LS/Glob/Grep）、受治理 Shell、观测 WebFetch（及后续阶段新增工具）。norma
   `CoreTool.Call` 只包装 `ToolBroker.Execute`；ToolBroker 负责策略、审批、会话租约、幂等、
   路径约束（会话目录 + 符号链接防护）、资源限制（Shell 超时/CPU/内存/净化环境）、SSRF/内网/
   元数据防护（WebFetch）、错误分类、ToolRun/Artifact/Evidence 落库与哈希链审计。norma 内置的
   文件/Bash/WebFetch 执行路径不启用；norma 的权限管道设为 pass-through，仅因 ToolBroker 是
   唯一治理点。
4. **双模一体**：Contest Auto（`cobble run`、platform/grounding/flag ledger/selfheal/worker）
   保留不动；Research Workbench（新对话工作台）使用同一 core 数据库、模型配置、工具治理、证据与
   审计底座，但状态机独立（`agent_*` 表），不合并成单一循环。
5. **旧 BFF/DSH 对话路径处置**：前端对话主入口（`conversations`）切换为新的 Agent 工作台，
   不再调用 BFF 旧 sessions/turns/DSH 路径；旧 API 仅保留兼容/管理/诊断用途，不写新 Agent 表，
   也不被新 UI 使用。DSH 仍为可选模型/诊断适配层（0033 边界），新对话不依赖 DSH。
6. **数据/API/事件边界**：
   - 会话工作区：`var/data/sessions/<id>/`（`workspace/`、`uploads/`、`artifacts/`、`evidence/`、
     `transcript/`、`tmp/`、`home/`）；写操作限制在 `workspace/`。
   - 表：`agent_sessions`、`agent_turns`、`agent_runs`、`agent_messages`、`agent_events`、
     `agent_tool_runs`、`agent_evidence`、`agent_approvals`、`agent_leases`、`agent_outcomes`、
     `agent_audit`、`agent_model_profiles`；复用现有 `artifacts`（`artifact_id=agt-* / http-*`）。
   - Core API：`/api/v1/agent/{health,models,sessions,...,events,stream}`；事件按 `seq` 增量
     拉取，另提供 SSE 流（`/sessions/{id}/stream`）；所有敏感配置只写、不回显，不落日志。
   - BFF 同源代理：`control-plane` 转发到 `COBBLE_AGENT_CORE_URL`（默认
     `http://127.0.0.1:8766`），不修改响应语义；核心不可达返回 `agent.core_unavailable`。
7. **合规**：Cobble 整体 AGPL-3.0；`LICENSE`/`NOTICE`/`docs/licensing/*`/`docs/legal/*` 与
   依赖清单纳入源码；vendor norma 保留来源/许可记录，补丁策略见 `docs/licensing/norma.md`。
8. **CTF-only**：不引入 ARTEX/渗透测试域（tasks 探索图、findings/cases/retests、资产/公司/情报、
   Repeater/ScopeSentry）、不复制品牌/PRTS/登录须知/第三方截图。

## Alternatives considered

- **继续用 DSH 文本/工具路径作为对话主路径**：拒绝。无原生多步工具循环、无审批/证据闭环，且
  0029/0033 已确认 DSH 不得成为执行内核或事实源。
- **自研最小 Agent loop 替代 norma**：拒绝作为首选。norma 已提供流式工具调度、压缩、transcript、
  hooks、provider 与取消/结算语义；AGPL 可用后直接集成并隔离适配层，必要时保留自研最小 loop 备选。
- **直接 fork prtseek**：拒绝。会带回双执行模型、双库、pentest 遗产与架构冲突；只做选择性复用。
- **在 BFF 中实现 Agent loop/ToolBroker**：拒绝。违反 core 单写者与 ToolBroker 统一，导致双事实源。

## Consequences

### Positive

- 对话 Agent 真正执行受治理工具，轨迹（thinking/工具/结果/审批）、证据、用量、审计可追溯。
- core 单写者与 ToolBroker 唯一治理点保持；Contest Auto 与既有页面不回归。
- 模型/工具/证据/审计与 Contest Auto 共享底座，为阶段 2–5 的研究协议/多 Agent/宽工具面留出扩展点。

### Negative

- 增加 Go 依赖体积（vendor norma + pty/vt10x/x/net/yaml）。
- 需要维护 norma 版本与 AGPL 合规记录；升级需重跑 Go/端到端测试。
- 旧 BFF 对话/DSH 路径与新路径暂时并存（仅兼容/诊断，不双写），后续阶段清理。

### Security and privacy

- 文件工具路径限制在会话目录并防护符号链接越界；写仅允许 `workspace/`。
- Shell 必须审批（可显式测试开关自动审批），使用净化环境（不透传模型 API key 等凭据）、
  CPU/内存/超时限制、进程组清理；硬拒绝明显破坏性命令。
- WebFetch 阻断 loopback/私网/链路本地/元数据/共享地址空间，逐跳校验重定向，原始 body 存
  artifact，限制字节与大小。
- 审批绑定 `input_sha256`，决策原子且不可重复；会话租约防止并发运行；工具幂等避免恢复重放副作用。
- 审计使用哈希链（`agent_audit`），提供校验接口。

## Migration and compatibility

- Schema 从 v16 增量迁移到 **v17**（仅新增 `agent_*` 表与索引，不改旧表/旧列）；旧数据库启动时
  自动迁移，旧 Contest Auto/Workbench 数据保留。回滚方式：升级前备份 `var/data/cobble.db`，回退
  版本可从备份恢复（SQLite 单文件）。
- 既有 `start.sh` 的 Contest Auto/selfheal/worker 行为不变；`./start.sh workbench` 现在同时启动
  本地 core Agent API（`cobble serve`），由 `./start.sh stop` 一并停止。
- `cobble run` 与 worker/profile 语义不变；旧的 BFF/DSH 对话 API 保留但不被新 UI 调用。

## Verification

- `tools/bin/go test -count=1 ./...`：`internal/agent` 覆盖 fake provider 多步循环、文件/Shell/
  WebFetch 安全约束、ToolBroker 审批/审计/证据/幂等、取消/恢复、API/上传/消息/审批/会话。
- `control-plane` pytest 覆盖同源代理转发、SSE 与核心不可达错误；mypy 通过。
- 前端 typecheck/vitest/build、`check_i18n.sh` 与 `check_licenses.sh` 通过。
- 手工/Playwright：新建会话 → 上传附件 → 发送 → 工具调用 → 审批 → 工具结果 → 继续 → 最终回复 →
  停止/刷新恢复；工具卡/审批/证据/用量可在会话中查看。
