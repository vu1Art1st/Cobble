# Cobble 项目历史与架构演进

> 状态：历史记录
> 更新：2026-10-29
> 说明：本文整合已经过期的项目计划、harness 里程碑和 CairnRE 吸收记录。当前实现要求以 `docs/ARCHITECTURE_REALIGNMENT.md`、`docs/WORKBENCH_UX_SPEC.md`、`docs/PLATFORM_CONTRACT.md`、现行 ADR 与 `docs/prtseek-replication/status/phase-5.md` 等现行阶段状态为准。

## 1. 文档边界

Cobble 曾同时保留多份阶段性计划和已实现里程碑说明，内容存在重复：

- 根级 `Agent_Dev_Plan.md` 描述 1 vCPU / 1 GB 比赛环境下的早期全自动 Agent 设计。
- P0、P1/P2 和 P0-P5 harness 文档记录连续三轮运行时增强。
- `CAIRNRE_INTEGRATION_DECISION.md` 和 `migration/cairnre/` 记录 CairnRE 吸收决策、映射和验收。

这些内容已完成使命，现统一归档到本文。当前有效文档只保留：

- `README.md`：安装、运行和使用说明。
- `docs/README.md`：文档总索引（产品/架构/ADR/合规/阶段状态/专题分析/迁移记录）。
- `docs/PLATFORM_CONTRACT.md`：Cobble 与比赛平台的稳定边界。
- `docs/decisions/`：架构决策记录。

## 2. 早期 Cobble 设计

早期 Cobble 面向 1 vCPU / 1 GB 内存 / 40 GB 磁盘的单机比赛环境，核心目标是用 Go 控制面、SQLite 和 Python 一次性 Worker 完成全自动 CTF：

```text
平台拉题 -> 模型规划 -> 白名单工具执行 -> 原始证据落盘 -> 模型再规划 -> flag grounding -> 平台提交
```

当时确定并延续至今的关键约束：

- Go 控制面保持轻量，SQLite 是运行状态和提交台账事实源。
- Python Worker 一次性执行，使用资源上限、超时和取消信号。
- 工具只通过白名单 manifest、结构化参数和受控进程边界运行。
- 原始 stdout/stderr 先进入不可变 Artifact，再生成有界事实和摘要。
- 模型输出不能直接执行 Shell，也不能绕过审批、预算和审计。
- flag 必须通过 literal grounding 才能自动提交。
- 平台协议与 Cobble 内部实现解耦，mock 平台不得进入业务分支。
- 比赛轮次、题目失效和提交去重必须支持崩溃恢复。

早期 M0-M5 里程碑依次覆盖骨架、平台接入、模型网关、Worker 工具生态、端到端恢复以及打包压测，最终形成了当前的 Cobble 自治执行内核。

## 3. Harness 演进

### 3.1 P0 evidence-first 基线

2026-10-22 完成的 P0 增强建立了 evidence-first harness：

- 追加式 session log 具备单调序号和哈希链字段。
- SQLite schema v4 增加 Artifact、Artifact Chunk、model call 和 tool metric。
- Worker 原始输出落盘后建立不可变 Artifact 和可检索 Chunk。
- 新增 `read_evidence` 和 `tool_schema` 动作，避免把完整证据和全部 schema 放入 Prompt。
- Prompt 使用 token 估算、context folding 和 evidence handle。
- Action signature、no-yield streak 和 stagnation warning 用于抑制重复计划。

### 3.2 P1/P2 检索与协作基线

后续 P1/P2 增强包括：

- SQLite schema v5 增加 `artifact_chunks_fts` FTS5 检索。
- `read_evidence` 支持 query、tag、artifact、offset、limit 和 context lines。
- Context compaction 按来源记录摘要，避免无证据的上下文重写。
- Intent 支持稳定 ID 和 `depends_on`，形成多步执行图。
- Metrics 覆盖模型、工具、Token 和证据产出。
- Memory 基线支持 `remember` / `recall`。
- MCP stdio 客户端支持 initialize、tools/list 和 tools/call。
- Planner、Worker 和 Verifier 使用有界消息协议，不引入自由形式 Agent 互聊。

### 3.3 P0-P5 工具链路优化

2026-10-23 完成的 harness 优化继续强化工具链路：

- Worker 注入固定工具根和可控 PATH，支持回滚开关。
- tshark、unzip、seven_zip 和 python_script 使用规范化 schema。
- 工具结果区分 `ok`、`empty_output` 和 `tool_error`，并提供有界 stderr diagnostic。
- Plan JSON 解析失败和模型截断进入一次紧凑修复调用，修复成本进入预算和审计。
- 基准覆盖 pcap、archive、logs、crypto、binary 和 mixed。
- canary、active 和 rollback 流程用于受控启用优化路径。

## 4. CairnRE 吸收结果

### 4.1 完成状态

- 吸收状态：完成。
- 完成基线：`155f231 Merge CairnRE integration into main`。
- 源 checkpoint：`572f3c991c05727e82c3f6bc181ac5b613bd9f26`。
- 历史源码归档 SHA256：`422fbccc1023f891d96c97a82059394e15dcc5295d2e99076ae151e929c857e6`。
- 历史 Git bundle SHA256：`905d831cf3ac2f4d99c6ca58aad80be92e61c01937b645e730aae79a23b18b42`。
- CairnRE 原工作树、恢复验证工作树和迁移备份已在吸收完成后清理。
- 后续产品能力属于功能迭代，按 `docs/README.md` 索引的现行计划与阶段报告推进（Tier 2 见 `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md` §6），不重新打开迁移任务。

### 4.2 源码覆盖

吸收时逐项核对的文件覆盖：

- 后端 Python：101 个源文件全部进入 `control-plane/src/cobble/`。
- 后端测试：26 个测试文件全部进入 `control-plane/tests/`。
- 前端源码：41 个文件全部进入 `frontend/src/`。
- ADR：27 个历史 ADR 全部保留，并新增 Cobble 原生运行时和自动化能力 ADR。
- Cobble 在迁移中额外增加了 Case 投影、可选 DSH、原生 Shell/Web/SubAgent 等文件与测试。

### 4.3 路径映射

| CairnRE 来源 | Cobble 去向 | 处理方式 |
| --- | --- | --- |
| `backend/src/cairn/` | `control-plane/src/cobble/` | 包名改为 Cobble，保留领域、存储、API、证据、审批、审计、设备、Frida 和 JADX 代码 |
| `backend/migrations/` | `control-plane/migrations/` | 保留为版本化迁移 |
| `backend/config/` | `control-plane/config/` | 改名并适配跨平台，默认关闭 DSH |
| `backend/tests/` | `control-plane/tests/` | 保留原测试并增加 Cobble 契约测试 |
| `frontend/` | `frontend/` | 保留并扩展 Cobble 工作台 |
| `harness/` | `harness/` | 作为可选外部 DSH 适配资产，不进入默认启动路径 |
| `docs/decisions/` | `docs/decisions/` | 保留并扩展 |

### 4.4 吸收验收

吸收基线记录的有效验证包括：

- Go：`go test ./...` 和 `go vet ./...`。
- Python：控制面完整 pytest、Ruff、格式检查和 mypy strict。
- Frontend：TypeScript strict、Vitest 和 Vite production build。
- full 工作台静态页面和 health endpoint smoke。
- Shell 请求停在审批门并返回 approval ID。
- 无 DSH extra 时控制面可导入和启动，DSH 保持惰性可选。

吸收时未覆盖的范围已经转为功能迭代：真实 Android/Frida 验收、持久交互式 Shell、完整浏览器自动化、统一状态投影、完整 CLI、profile 打包隔离和 1 GB mini 实测。

## 5. 2026-10-31 工作台偏移与纠偏

2026-10-29 后，full workbench 的实现逐步把 Python control-plane 和 DSH 放到了主执行路径，偏离了 ADR-0026 与 ADR-0027 的原生边界。

实测发现：

- 同一道 PCAP 题产生 39 次 DSH 内部工具调用，Cobble ToolBroker 记录为 0。
- 工作台路径总 Token 为 418,572，自动解题基线为 66,907。
- DSH provider 流错误出现后，上层仍把调用和会话记录为 `completed`。
- 控制面用量账本为 0，准确数据只能从 DSH Session 日志反算。
- 工作台缺少 Session 主对话、LLM/MCP/Agent 配置和独立报告子代理。

纠偏结论已写入 `docs/ARCHITECTURE_REALIGNMENT.md`、`docs/WORKBENCH_UX_SPEC.md` 和 ADR-0029。该事件不代表 CairnRE 吸收失败，而是后续 full workbench 未遵守已接受的 Cobble-native runtime boundary。

## 6. 后续信息

CairnRE 源码和备份清理后，不再保留独立 CairnRE 开发入口。所有新功能、修复、发布和迁移记录都进入 Cobble。

当前任务、优先级和验收口径以 `docs/ARCHITECTURE_REALIGNMENT.md`、`docs/WORKBENCH_UX_SPEC.md`、`docs/prtseek-replication/status/phase-5.md` 与 `docs/PHASE5_TIER1_RELEASE_NOTES.md` 为准；架构决策历史仍以 `docs/decisions/` 为准。
