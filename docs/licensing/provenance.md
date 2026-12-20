# 来源与复用记录（provenance）

> 状态：阶段 1（2026-12-20）与阶段 2（2026-12-20）实现记录。Cobble 整体按 AGPL-3.0 发布/提供；
> 本文件记录与 prtseek、ARTEX、norma 相关的来源、版本、复用范围、修改说明与源码提供方式，
> 供合规审计使用。本文件是工程合规记录，不替代法律意见。

## 1. Cobble 自身的许可

- 仓库根 `LICENSE`：GNU Affero General Public License v3.0 全文（661 行，与 AGPL-3.0 标准文本一致）。
- 仓库根 `NOTICE`：Cobble 版权与第三方组件、源码提供说明。
- 网络服务义务：Cobble 作为网络服务运行时，页面/设置与本文档应提供对应源码获取方式（阶段 1 提供仓库内
  完整源码与 `docs/licensing/` 说明；发布期的源码链接/About 入口在阶段 4–5 补齐）。
- 源码提供方式：Git 仓库（含 `vendor/` 中实际参与构建的 norma 源码）+ 发布包；任何修改均随源码公开。

## 2. prtseek（只读参考 + 后续阶段的选择性 AGPL 复用）

| 项 | 记录 |
|---|---|
| 项目 | prtseek（上游仓库模块名 `github.com/Autumn-27/artex`，产品版本 `prtseek-v2.1.0`） |
| 参考位置 | `var/ref/prtseek/`（**被 .gitignore 忽略的内部参考目录，不进入仓库交付/构建/发布包**） |
| 版本/commit | v2.1.0，commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`（2026-12-12） |
| 许可 | AGPL-3.0（上游 `LICENSE`，与 Cobble 整体许可兼容） |
| 作者授权/使用依据 | 项目负责人明确确认：Cobble 整体 AGPL-3.0，可复用 prtseek 的 CTF 原创逻辑/提示词/UI；同时明确禁止复制品牌/PRTS 资产/登录《使用须知》原文/第三方截图。记录见最终计划 `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md` §1、§5。 |

### 阶段 1 实际复用情况

阶段 1 **没有把 prtseek 源码、提示词或 UI 文件复制进仓库**。Cobble 的 Agent Runtime 直接集成
`norma v0.4.3`（prtseek 也使用同一 SDK），CTF 系统提示词与聊天工作台为 Cobble 自写（只借鉴交互形态/布局参数，
见 `docs/prtseek-replication/03a-ui-ux-parity.md`）。阶段 2–4 如需复用 prtseek 的 CTF 研究协议/派发/outcome/UI
组件，必须在合并时逐文件登记以下信息：源文件路径与 commit、复制/修改方式、修改说明、保留的版权/许可头；
并继续排除 ARTEX/渗透测试域、品牌资产、登录须知和第三方截图。

### 阶段 2 实际复用情况（2026-12-20，feat/prtseek-phase2）

阶段 2 开始移植/改写 prtseek v2.1.0（commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`，
AGPL-3.0）的 CTF 研究协议、四角色提示词、多 Agent 派发与 outcome 校验逻辑。所有移植文件均按
Cobble core 单写者 / ToolBroker 统一 / 事件模型重构，去品牌、去 ARTEX/渗透测试域；文件头保留
来源、AGPL-3.0 与修改说明。未复制任何 prtseek 前端组件/品牌素材/截图/《使用须知》文本。

| prtseek 源文件（v2.1.0） | Cobble 目标文件 | 方式 | 主要修改 |
|---|---|---|---|
| `agent/ctf.go`（四角色 prompt + 方法卡 + 证据优先级） | `internal/blackboard/agent_v18.go`（seed 角色 prompt）、`internal/agent/prompts.go`（方法卡/证据优先级/协作协议） | adapt | 去品牌、去渗透/外部设备措辞、CTF-only；角色 prompt 存 `agent_roles`，方法卡/证据优先级/研究协议由宿主固定追加，不能被 DB prompt 覆盖 |
| `agent/ctf_research.go`（研究状态/续研/停滞/sealed reply/上下文注入） | `internal/agent/research_run.go`、`internal/agent/run_control.go`、`internal/agent/runtime.go` | adapt | 改为 Cobble `.research/run.json` + Engine 会话循环；run deadline/budget 接入共享 workflow；状态工具经 ToolBroker；continuation 注入同一 norma Session |
| `agent/research_memory.go`（研究记忆/证据/脱敏/锁/上下文摘要） | `internal/agent/research_memory.go`、`internal/agent/research_memory_lock_unix.go`、`internal/agent/research_memory_lock_windows.go` | adapt | 根目录改为 core 会话目录；去掉直接注册 norma tool 的方式（改由 BuildTools/ToolBroker 执行）；observation 增加 tool_run/evidence/artifact 关联；保留脱敏、限额、原子写、文件锁、严格 JSON、SHA256 |
| `agent/research_runtime.go`（工具观察包装、同参失败阻断、受控解锁、进度提示） | `internal/agent/research_run.go`、`internal/agent/broker.go`、`internal/agent/research_tools.go` | adapt | 观察挂到 ToolBroker 真实执行结果；去掉 personal/ARTEX/task 逻辑；decision 解锁基于持久化记录；不额外调模型 |
| `agent/research_progress.go`（实验工具、阶段复核提示） | `internal/agent/research_run.go`、`internal/agent/research_tools.go` | adapt | `research_experiment` 经 ToolBroker 执行并创建 `.research/experiments/exp-*`；移除自动写 hypothesis 记录，仅保留提示 |
| `agent/run_budget.go`（共享 RunBudget） | `internal/agent/run_control.go`、`internal/agent/delegation.go`、`internal/agent/runtime.go` | adapt | 预算挂在根 workflow，覆盖根与全部后代及 compaction/续研请求；计数镜像到 `agent_workflow_runs`；`COBBLE_AGENT_CALL_BUDGET` 替代原环境变量 |
| `server/ctf_execution.go`（delegate/wait/cancel/子会话/容量/深度/共享预算） | `internal/agent/delegation.go`、`internal/agent/tools.go`、`internal/agent/server.go` | adapt | 子会话为真实 `agent_sessions`（parent/root/depth/role）；使用 session id 字符串；子会话独立 workspace/research/approvals；新增父 rail children API 与 cancel-child 接口；根结束/取消 drain 全部后代；重启标记 interrupted |
| `server/ctf_outcome.go`（report_outcome 四态四级/证据树/实验/产物校验） | `internal/agent/research_tools.go`、`internal/blackboard/agent_v18.go` | adapt | 证据会话由 integer conversation id 改为 session id；子树校验基于 `agent_sessions.parent_session_id`；证据字节/SHA 校验；artifacts 限定当前会话 workspace 真实普通文件；写入 `agent_outcomes` v18 扩展列并保留旧字段兼容 |
| `web/src/components/{transcript,conversation-overview}.tsx`、`web/src/app/(main)/chat/page.tsx` | 未复制；`frontend/src/views/workbench/AgentChatView.tsx` 为 Cobble 自写 | behavior reference | 仅参考研究/子 Agent/outcome 交互信息需求；布局、样式、文案、组件为 Cobble 自有，不复制 prtseek Next/组件源码或素材 |

阶段 2 明确未移植：`noa`、`research_guide`、ARTEX/渗透测试/资产/发现/情报域、旧任务归档/个人后台、
品牌/PRTS 资产/登录须知/第三方截图。

### 明确不复用（drop）

- 渗透测试 / ARTEX 遗产：tasks 探索图、findings/cases/retests、资产/公司/情报、Repeater、ScopeSentry、
  旧任务归档、个人后台、调度/通知等（Non-Goals）。
- 品牌与法律文本：PRTS / Rhodes Island / Arknights 图形、`prtseek.ico`、`prtsseek-mark.svg`、
  `prtseek-login.png`、活动/排名截图（`hhb-2026-ranking.jpg` 等）、登录《使用须知》原文。
- prtseek 已知安全缺陷：工作区可读删 DB/密钥明文/JWT 不可撤销/CORS 通配等。
- 直接 fork prtseek 或把 DSH 作为 Agent 内核。

## 3. norma（实际 vendor 复用）

| 项 | 记录 |
|---|---|
| 模块 | `github.com/Autumn-27/norma` |
| 版本 | `v0.4.3` |
| 参考位置 | `var/ref/norma/`（内部只读参考，已忽略，不入库） |
| 上游 commit | `320ae32989da97dd91469bb89164cbfe87d83d5d`（2026-09-29，v0.4.3 工作树） |
| 许可 | 上游仓库未附 `LICENSE` 文件；项目负责人已明确确认 norma v0.4.3 可在 AGPL-3.0 下使用，授权/确认依据见 `docs/licensing/norma.md`。 |

### vendor 内容与修改说明

- 位置：`vendor/github.com/Autumn-27/norma/`，随源码提交，离线构建（`GOFLAGS=-mod=vendor`、`GOPROXY=off`）。
- 复制方式：从 `var/ref/norma` 复制以下包（**删除上游 `*_test.go`，不复制 `cmd/`、`examples/`、`noa/`、
  `noaadapter/`、`go.mod`、`go.sum`**）：`agentcore`、`compaction`、`coordinator`、`harness`、`hook`、
  `llm`、`mcp`、`memory`、`permission`、`plan`、`skill`、`subagent`、`tool`、`transcript`。
- 修改：**阶段 1 未修改 norma 任何 Go 源码**（无补丁）。Cobble 的适配全部在 `internal/agent/`：
  - 自研 `brokerTool` 实现 norma `tool.CoreTool`，所有 `Call` 进入 Cobble `ToolBroker`（不直接使用
    norma 默认 Bash/Read/WebFetch 执行路径）；
  - `PermissionMode=bypassPermissions` 仅用于把审批/拒绝权交给 Cobble ToolBroker（ToolBroker 仍是唯一治理点）；
  - 自研 SSRF 防护的 `WebFetch` 与受治理 `Shell`，未启用 norma 自带网络/PTY 工具；
  - 使用 norma `agentcore.Session` + `harness.Query` 的流式多步循环、`compaction.Config` 自动压缩、
    `transcript.Store` JSONL 持久化/恢复、`hook.Registry` 生命周期钩子、`llm.NewProvider` 双格式 provider。
- 依赖（随 vendor 提供）：`github.com/creack/pty`（MIT）、`github.com/hinshun/vt10x`（MIT）、
  `golang.org/x/net`（BSD-3-Clause）、`gopkg.in/yaml.v3`（MIT/Apache-2.0）。
- 补丁策略：如果后续阶段需要修改 norma，必须在本文件与 `docs/licensing/norma.md` 记录补丁（文件/行/原因），
  补丁随源码公开；能通过适配层解决的不改 vendor。

## 4. ARTEX

prtseek 上游模块仍使用 `github.com/Autumn-27/artex` 名称；Cobble **没有**复用 ARTEX 的渗透任务/探索图/
发现/案例/资产/情报代码、数据模型或 UI。本仓库不包含 ARTEX 源码。

## 5. 内部参考隔离

- `var/ref/norma/`、`var/ref/prtseek/`、`var/analysis/` 等参考目录都在 `var/` 下，被 `.gitignore` 忽略，
  不进入 git 仓库、前端构建产物或发布包。
- 第三方截图（如 prtseek 登录页/排名截图）只允许留在被忽略的内部参考目录；仓库 `docs/`、`frontend/`、
  `frontend/public/` 不得新增此类图片。品牌审计脚本见 `scripts/check_licenses.sh`。

## 6. 第三方依赖

完整清单与许可见 `docs/THIRD_PARTY_NOTICES.md`；检查脚本 `scripts/check_licenses.sh` 验证清单覆盖
`vendor/modules.txt` 中的 Go 模块与 `frontend/package.json` 中的 npm 依赖，并执行品牌/素材隔离检查。
