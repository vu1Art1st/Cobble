# Cobble 吸收 CairnRE 的整合决策

> 状态：代码吸收已完成
> 日期：2026-10-29
> 完成基线：`155f231 Merge CairnRE integration into main`
> 关联文档：`NEXT_ITERATION_PLAN.md`、`Agent_Dev_Plan.md`

## 1. 决策

Cobble 正式吸收 CairnRE。后续以 Cobble 作为统一项目名称和平台入口，CairnRE 不再作为独立的通用 CTF Agent 项目平行开发。

本决策不是用 CairnRE 替换 Cobble，也不是把两个运行时简单拼接，而是把 CairnRE 已有的工作台、人工审批、工具治理、移动逆向、会话管理和审计能力，迁移到 Cobble 的全功能平台形态中。

整合后的 Cobble 同时保留三种产品 profile：

```text
full    完整本地 CTF 分析平台
contest 自动比赛执行模式
mini    面向资源受限赛事的轻量模式
```

其中 `miniCobble` 始终由 Cobble 自治执行内核裁剪，不依赖 CairnRE 的 DSH、React、FastAPI、Frida、设备管理或浏览器运行时。

## 2. 背景与原因

Cobble 已具备赛事自治执行所需的轮次调度、平台适配、工具白名单、原始证据、flag grounding、提交去重和自包含部署能力，但缺少持续人工分析所需的工作台、审批和设备工作流。

CairnRE 已实现或规划了以下与 Cobble 后续方向高度重合的能力：

- Case、Task、Evidence、Artifact 和任务恢复；
- React + FastAPI + REST/SSE 工作台；
- ToolBroker、schema、审批、租约和外部进程边界；
- 内容寻址 Artifact、FTS5 和证据置信度；
- Prompt Registry、Context Policy、Session Mirror 和审计导出；
- ADB、Frida、JADX 和移动逆向能力；
- 通用 Reverse、Pwn、Emulation、Debugger 二期设计。

继续平行开发会产生两套控制面、证据模型、工具治理和任务恢复逻辑。因此选择以 Cobble 为统一平台承接 CairnRE 的成果。

CairnRE 当前存在大量未提交改动，主要因为其主要在本地开发、尚未持续进行版本控制。该状态是迁移需要保护的工程事实，不构成本次吸收决策的否决条件。

## 3. 目标架构

```text
Cobble Full Platform
├── Workspace / Control Plane
│   ├── React 工作台
│   ├── FastAPI、REST、SSE
│   ├── Case、Task、Approval、Audit
│   └── Prompt、Context、设备与会话管理
├── Unified Domain
│   ├── Case / Challenge
│   ├── Intent / Tool Run
│   ├── Artifact / Evidence / Finding
│   └── Verification / Submission
├── Tool Governance
│   ├── ToolBroker、schema、risk、approval、lease
│   └── reverse、pwn、mobile、web、crypto、forensics、ics
└── Autonomous Cobble Core
    ├── Go orchestrator、round scheduler
    ├── platform adapter、grounding、submission ledger
    └── Python worker、offline tool runtime
```

明确分工：

- CairnRE 来源的控制面和交互能力，成为全功能 Cobble 的工作台与人工协作层。
- Cobble 原有内核继续负责自治比赛执行、轮次边界、flag 提交和资源受限运行。
- DSH/pi-ai 是全功能 profile 的可选 harness，不得成为 Cobble 自治内核或 mini profile 的硬依赖。
- 工具治理长期统一为一个契约和一套 adapter；迁移期间允许 Cobble Executor 与 CairnRE ToolBroker 并存，但禁止两个 Broker 重复执行同一 intent。

## 4. CairnRE 成果保护

迁移必须保留 CairnRE 当前工作区的全部有效成果，不能要求先丢弃未提交改动。

开始迁移前：

1. 对 CairnRE 当前目录制作完整、可校验的只读备份，包含 Git 历史、已提交内容、未提交修改和未跟踪源文件。
2. 生成文件清单、SHA256、依赖 lock 清单和测试清单。
3. 对 CairnRE 未提交内容建立独立 checkpoint 分支或独立保存仓库；不要求为保留成果立即改写 main 历史。
4. 运行并记录当前可用的后端、前端、ToolBroker、Frida fake-provider 测试。
5. 排除凭据、`.env`、真实证据、设备私有数据、`.venv`、`.cache`、`.runtime`、`node_modules` 和大型样本，不以忽略敏感文件为由删除源文件。

验收口径是“可恢复”，不是“Git 工作区必须干净”。

## 5. 迁移基线与目录

Cobble 使用单仓库承接整合，建议目录如下：

```text
Cobble/
├── cmd/cobble/                 Go 自治内核入口
├── internal/                   Go 调度、grounding、executor、存储
├── worker/                     Python one-shot worker
├── control-plane/              CairnRE FastAPI 控制面
├── frontend/                   CairnRE React 工作台
├── harness/                    可选 DSH 插件和 profile
├── tools/                      统一工具与 profile 清单
├── skills/                     统一技能和方法论
├── profiles/
│   ├── full.yaml
│   ├── contest.yaml
│   └── mini.yaml
├── docs/decisions/             Cobble 与 CairnRE ADR 合并归档
└── migration/cairnre/          迁移清单、映射、验收记录
```

迁移采用可审计的增量方式：

- 保留源文件路径到目标路径的映射。
- 每个领域包迁入后立即运行其测试。
- 先迁移控制面和只读能力，再迁移有状态和高风险能力。
- 不整体复制虚拟环境、本地依赖、运行数据或凭据。
- 不把 CairnRE 的全部文档视为已实现能力，逐项以代码、测试和实测结果确认。

## 6. 领域契约

迁移期间按以下规则映射：

| Cobble 原模型 | CairnRE 来源模型 | 统一语义 |
| --- | --- | --- |
| Challenge | Case | 一次独立分析对象 |
| Round | Task / Run | 有边界的执行过程 |
| Intent | Intent | 可持久化、可恢复的动作 |
| Tool Run | Tool Run | 一次实际工具执行及结果 |
| Fact | Evidence / Finding | 事实、证据引用或推导结论 |
| Artifact | Artifact | 内容寻址的原始或派生产物 |
| Candidate Flag | Verification Candidate | 待验证的答案 |
| Submission | Verification Result | API 或人工验证结果 |

规则：

1. Case 是人工分析和本地比赛模式的稳定主键；赛事 Challenge ID 保留为 external identity。
2. 原始输出先进入 Artifact，再生成有界摘要和证据引用。
3. observed、inferred、assumed 不得混淆；模型结论不能自动升级为 observed。
4. Cobble 的 literal flag grounding 继续作为自动提交硬闸。
5. 平台 accepted 是自动比赛的最终权威；本地模式由人工验证或明确 verifier 决定。
6. 证据检索、审计和 Artifact 访问始终按 Case 隔离。
7. 迁移期间通过 ID 映射和事件投影关联两套存储，禁止双写无事务保证。

## 7. Agent 与工具治理

### 7.1 Agent 运行时

- Cobble Go Orchestrator 继续拥有自动轮次、时间盒、reason/recovery 和提交策略。
- CairnRE 的 Prompt Registry、Context Policy、审批、人工 checkpoint 和会话查看能力迁入工作台。
- DSH 仅服务于 full profile 的交互式 Agent；自动比赛内核继续使用可独立启动的 Cobble runtime。
- 不复制厂商 Provider 适配器，不在业务代码里按模型名做 wire 分支。

### 7.2 工具运行时

统一后的工具契约至少包含：

```text
tool/action、schema、profile、risk、lane、idempotency、
timeout、resource limit、approval、artifact binding
```

- ToolBroker 作为 full profile 的人工审批、租约和长会话入口。
- Cobble Executor 作为 contest/mini profile 的受限执行入口。
- 同一底层 adapter 可以被两个入口复用；两个入口不共享正在执行的进程。
- 高风险设备、调试、容器、exploit 和网络操作必须审批。
- mini 不包含 DSH、React、Playwright、Frida、Ghidra、Volatility、浏览器内核和设备运行时。

## 8. 实施阶段

### 阶段 A：成果封存与基线

- 完成 CairnRE 工作区备份、checkpoint、清单和测试记录。
- 建立 `migration/cairnre/`。
- 为 Cobble 创建整合分支，暂不改写已有发布产物。

### 阶段 B：控制面迁入

- 迁入 FastAPI、React、Case/Task/Artifact/Evidence/Approval/Audit。
- 保留原有测试和 ADR。
- 以 Cobble Case 视图展示本地题目、运行时间线和证据。

### 阶段 C：本地比赛模式

- 实现本地 challenge bundle、人工提交、报告生成。
- 将 Cobble Challenge 投影为 CairnRE Case。
- 打通“导入附件 -> Cobble 分析 -> 工作台查看 -> 人工验证”。

### 阶段 D：工具与领域合并

- 按 reverse、pwn、mobile、web、crypto、forensics、ics 逐 profile 迁移。
- 迁移 Frida、DeviceLane、JADX 和固定模板。
- 每项能力先 fake adapter 测试，再真实样本或设备验收。

### 阶段 E：统一 full/contest/mini

- 通过 profile 控制依赖、并发、上下文和工具集。
- 用同一套契约测试覆盖三个 profile。
- mini 仍由 Cobble Go + SQLite + 最小 Python/CLI 工具集构成。

### 阶段 F：停止平行开发

- CairnRE 原仓库只保留归档和迁移记录。
- Cobble 成为唯一新功能入口。
- 原 CairnRE 路径保留迁移说明，不继续产生新功能。

## 9. 验收标准

吸收完成必须同时满足：

- CairnRE 未提交成果可从备份恢复，迁移映射可追溯。
- 本地导入、人工分析、人工审批和报告导出闭环通过。
- 原有 Cobble API 拉题、自动分析、grounding、提交去重无回归。
- Frida、ADB、JADX fake 测试通过，真实设备能力有独立验收记录。
- Artifact、Evidence、Audit 均按 Case 隔离，原始证据可回放。
- full 模式关闭 Cobble 自动轮次后仍可作为人工工作台使用。
- contest 模式不启动 React、FastAPI 或 DSH。
- mini 模式不依赖 CairnRE 重型组件，能在 1 GB 内存环境启动并执行核心工具。
- full、contest、mini 从同一仓库和同一版本构建，不出现代码分叉。

## 10. 风险与控制

| 风险 | 控制措施 |
| --- | --- |
| 未提交 CairnRE 代码在迁移中丢失 | 先完整备份、建立 checkpoint、逐项迁移 |
| 两套控制面长期并存 | 明确阶段出口，统一领域契约和工具 adapter |
| 两套数据库双写不一致 | 单一写入者、事务边界、事件投影和 ID 映射 |
| DSH 成为所有模式硬依赖 | DSH 限定 full profile |
| 迁移破坏 Cobble 自动提交 | 保留 grounding、提交台账和既有回归测试 |
| 范围一次性过大 | 按控制面、Case、工具、profile 分阶段验收 |

## 11. 后续动作

首个实施任务“CairnRE 成果封存与迁移清单”已经完成，源码、测试、前端、ADR 和备份均已纳入可追溯记录。

CairnRE 原工作区继续保留用于审计和恢复，但不再作为新功能开发入口。

后续开发均以本文和 `NEXT_ITERATION_PLAN.md` 为准：Cobble 吸收 CairnRE，形成全功能 CTF 分析平台，同时保留可独立运行的 contest 和 mini 形态。
