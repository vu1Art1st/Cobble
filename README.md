# Cobble

Cobble 是面向 CTF 与授权安全研究的本地优先分析平台，提供 full、contest、mini 三种 profile。它把任务拆成安全、可恢复、可审计的执行流水线：

```text
平台拉题 → 模型规划 → 白名单工具执行 → 原始证据落盘 → 模型再规划 → flag grounding → 平台提交
```

设计目标是：在严格限制 CPU、内存、路径和网络访问的前提下，让模型能够持续分析赛题、保留原始证据，并且只在有字面证据时提交 flag。

> **当前纠偏基线（2026-10-31）**：Cobble Go core 是唯一执行与业务事实源。现有 Python control-plane 和 DSH 工作台属于过渡实现，不得独立持有任务、工具、证据或报告事实。当前实现与目标状态见 [`docs/ARCHITECTURE_REALIGNMENT.md`](docs/ARCHITECTURE_REALIGNMENT.md)，交互规格见 [`docs/WORKBENCH_UX_SPEC.md`](docs/WORKBENCH_UX_SPEC.md)。

> **阶段 1 更新（2026-12-20，ADR-0034）**：Cobble 整体按 **AGPL-3.0** 提供/发布（见 `LICENSE`、`NOTICE`、`docs/licensing/`、`docs/legal/`）。对话工作台改为 **core 内原生 Agent Runtime（in-process norma v0.4.3）**：所有工具通过 Cobble ToolBroker（审批/租约/幂等/审计哈希链/证据/产物）；core 是会话、回合、运行、事件、工具、证据、审批的唯一写入者；BFF 只做同源代理；新对话不依赖 DSH。
>
> **阶段 2 更新（2026-12-20，ADR-0035）**：新增 CTF 研究协议（`research_record/recall/experiment/status`、`t.../r...` 证据编号与哈希、续研/停滞/同参失败阻断、`.research` 研究记忆）、四角色（`triage`/`command`/`solver`/`writeup`，4h/30min）、多 Agent 派发（`delegate_agent(s)`/`wait_agents`/`cancel_agent`、子会话树、共享调用预算、容量/深度限制、根结束 drain）、`report_outcome` 四态四级校验与 `WRITEUP.md`/EXP 产物发现；schema v18 增量迁移。实现状态与交接见 [`docs/prtseek-replication/status/phase-2.md`](docs/prtseek-replication/status/phase-2.md)。

> **阶段 3 更新（2026-12-20，ADR-0036）**：CTF 工具生态与安全治理接入 core（schema v19）：22 个 worker 工具、核心流量录制代理与 `traffic_search/get/blob`、自定义工具（command/script/http/shell）、SKILL.md 技能库（按需加载/MCP 门控/zip 上传/可见性与 usage）、MCP stdio/http/sse、WebSearch、受治理 Chromium 浏览器、交互式 PTY、device/frida/jadx 受治理适配（子集）；统一风险分级/策略规则/审批详情/静态脚本快照/可选 LLM 裁判/SSRF 与网络策略/密钥只写；Tier 1.5 管理面（Agent 工具、技能、MCP、Agent 设置/规则/密钥、只读审计/用量/流量）。实现状态、测试证据、偏差与阶段 4 交接见 [`docs/prtseek-replication/status/phase-3.md`](docs/prtseek-replication/status/phase-3.md)。

> **阶段 4 更新（2026-12-20，ADR-0037）**：BFF 安全域默认启用本地登录（首次 setup → 登录、可撤销服务端会话 Cookie、HttpOnly/SameSite/Secure、CSRF/Origin、登录限速、改密撤销旧会话、可选 HTTP Basic Auth 网关；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发）。统一 IA 与视觉系统（graphite/signal-yellow/cyan 浅深主题、Cobble 开机动画、更新提示、响应式/可访问性），Agents 页改为 core 四角色深度编辑器（提示词追加式版本/预览/恢复/可见性 + 哈希链审计），新增 Workspace（core 受治理文件 API）与题库/取题（core-owned materials + Composer 草稿联动），工具/设置入口合并、Models 如实区分两套模型配置、旧 BFF AgentProfile/MCP/工具降级到兼容分区并提供旧 MCP → core 的幂等迁移命令。schema v20（`agent_role_versions`、`agent_library_challenges`）。条款工程定稿见 `docs/legal/TERMS_OF_USE.md`（后续 2026-12-21 RC2 所有者决定见 [`TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`](docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md)）。实现状态、测试证据、偏差与阶段 5 交接见 [`docs/prtseek-replication/status/phase-4.md`](docs/prtseek-replication/status/phase-4.md)。

> **Tier 1 收口补强（2026-12-20，ADR-0039，Conditional Release RC2）**：所有者已明确接受 **conditional release**（2026-12-21 所有者决定本轮 RC2 不要求法务签核；记录见 [`TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`](docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md)；不宣称法务批准/不构成法律意见）。在阶段 5 基础上完成：**Frida 会话统一到 core**（真实设备 pending）、**LLM 裁判真实评估**（14 题 baseline 11/14 → prompt-v2 14/14）、**`accepted` 宿主平台回执**（`platform_acceptance`；真实在线平台 pending）、**浏览器 CDP 拦截/录制**（不依赖宿主代理；WS/worker/大 body 受限）、**v2 归档恢复**（新会话 + 安全解包 + UI 恢复按钮）、**03a 像素/动效/A11y 收尾**（UI parity 20 项 + 29 截图；非目标/仍缺项见矩阵）；**移除旧 BFF ModelProfile 写 API 与旧 sessions/turns/DSH 诊断/agent_turns HTTP**（旧任务/报告内部读与只读兼容保留）；**AGENTS §7 docs/var 规范与旧文档清理**；阶段提示词入库。**GitHub**：仓库 [`vu1Art1st/Cobble`](https://github.com/vu1Art1st/Cobble)（`main`；条件发布公开），远端 Actions 全绿（Go/worker/control-plane/frontend/compliance；Playwright self-hosted optional skipped，本地 phase1–5 + UI parity 通过）。**验证**：真实模型 6 题最终代码复跑 5/5 正向、负对照不伪造、0 false completion、83 工具调用/11 失败、916,539 tokens、185.2s（首轮 198.3s/1.07M）；全量工作台包由最终提交构建并解包验证。**登记后续**：50 题模拟替代基准（拟议/待执行，Tier 2 Gate）、真实 4h/多 Agent/取消恢复/真实成本基准、Docker/systemd、真实 Frida（Windows 模拟器配置见 [`docs/FRIDA_WINDOWS_EMULATOR.md`](docs/FRIDA_WINDOWS_EMULATOR.md)）/在线平台 accepted、prtseek 实拍、03a 非目标；详见 [`docs/prtseek-replication/status/phase-5-final-review.md`](docs/prtseek-replication/status/phase-5-final-review.md) §8、[`ADR-0039`](docs/decisions/0039-tier1-closeout-addendum.md)、[`PHASE5_TIER1_RELEASE_NOTES.md`](docs/PHASE5_TIER1_RELEASE_NOTES.md)。

当前功能路线与后续计划见 [`docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`](docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md)（Tier 1 已按阶段 1–5 交付；Tier 2 按 Gate 立项）；阶段 5 收口状态见 [`docs/prtseek-replication/status/phase-5.md`](docs/prtseek-replication/status/phase-5.md) 与 [`phase-5-final-review.md`](docs/prtseek-replication/status/phase-5-final-review.md)；文档总索引见 [`docs/README.md`](docs/README.md)；早期设计、harness 演进和 CairnRE 吸收记录已统一整理到 [`docs/PROJECT_HISTORY.md`](docs/PROJECT_HISTORY.md)。

## 目录

- [架构总览](#架构总览)
- [架构与产品纠偏](#架构与产品纠偏)
- [快速开始](#快速开始)
- [构建与测试](#构建与测试)
- [运行方式](#运行方式)
- [环境变量](#环境变量)
- [状态机与数据流](#状态机与数据流)
- [工具沙箱与白名单](#工具沙箱与白名单)
- [Flag 判断与提交策略](#flag-判断与提交策略)
- [模型会话记录](#模型会话记录)
- [运行数据与排查](#运行数据与排查)
- [模拟环境测试](#模拟环境测试)
- [常见问题排查](#常见问题排查)
- [安全边界](#安全边界)
- [目录结构](#目录结构)

## 架构总览

以下五层构成 Cobble core 的权威执行链。任何 Web、control-plane、DSH 或外部 Agent 都只能调用这些能力，不得复制其任务、工具、证据、用量或提交事实。

Cobble 由五层组成：

1. **Platform Adapter**
   - 登录比赛平台；
   - 拉取题目列表和详情；
   - 下载附件；
   - 提交 flag；
   - 只把平台 `accepted/rejected` 视为最终权威。

2. **Orchestrator**
   - 将题目、技能摘要、已知 facts、工具目录组织成模型上下文；
   - 要求模型返回严格 JSON plan；
   - 生成新的 tool intents 或候选 flag；
   - 管理 token 预算和题目级预算；
   - 如果当前 plan 已经排入多个 intent，则先执行完整批次，等队列清空后再进入下一轮 reason，减少模型往返和超时重试风险；
   - 队列清空后会继续重规划未完成题目，避免某一道题的空 plan 让其他题目失去调度机会；
   - `continue` 但没有给出下一步 intent 会被记录为 abandon，不允许状态机空转等待。

3. **Worker Executor**
   - 一次只执行一个 intent；
   - 通过 Go self-shim 设置 `RLIMIT_AS` / `RLIMIT_CPU`；
   - 杀掉整个进程组；
   - 限制 stdout/stderr 大小；
   - 将原始输出写入文件。

4. **Evidence Store**
   - SQLite 保存 challenges、intents、facts、tool_runs、submissions；
   - 工具 stdout/stderr 保存为原始文件；
   - facts 中保存 raw evidence 路径和结构化摘要；
   - grounding 阶段读取原始 stdout 作为权威证据。

5. **Verifier / Submitter**
   - 只接受模型显式提出的 candidate flag；
   - candidate 必须字面出现在 facts 或原始工具输出中；
   - 还必须符合赛题说明中的显式格式；
   - 同一 flag 不重复提交；
   - 全部可提交题目 accepted 后自动早停。

## 架构与产品纠偏

当前工作台的方向、已有实现偏差、目标领域模型、Cobble/DSH 边界和迁移顺序以 [`docs/ARCHITECTURE_REALIGNMENT.md`](docs/ARCHITECTURE_REALIGNMENT.md) 为准。任何与“Cobble core 是唯一后端”冲突的 control-plane 功能都不得继续扩展。

工作台页面和交互以 [`docs/WORKBENCH_UX_SPEC.md`](docs/WORKBENCH_UX_SPEC.md) 为准，参考 DSH Web UI、ARTEX 和 CyberStrikeAI 的信息架构，但不复制其领域事实源。

## 快速开始

> 构建、运行、测试和排查都必须在远程 Linux 服务器执行。Windows 本地目录仅用于 `git fetch` / `git pull` 和只读查看，禁止在本地修改、构建、运行或测试，也禁止用本地文件覆盖远程工作副本。以下命令默认在远程 Linux 项目根目录运行。

### 1. 准备依赖

需要：

- Go 1.26+；
- Python 3.12；
- SQLite；
- 比赛环境可用的分析工具（见 `tools/manifest.json`）。

项目远端开发环境通常已内置以下工具链，`start.sh` 会优先使用它们：

```text
tools/bin/go
tools/bin/python
```

Python 3.12 的完整离线包清单见 [`tools/python-requirements.txt`](tools/python-requirements.txt)，精确锁定结果见 [`tools/python-freeze.txt`](tools/python-freeze.txt)。安装后的运行时位于 `tools/python`，包含 PWN/REV、Crypto、Web、Forensics/Stego 和 Python 字节码分析库。

静态 Linux CLI 工具包位于 `tools/opt/static-cli`，包括 `busybox`、`rg`、
`fd/fdfind`、`jq/yq`、`sqlite3`、`bsdtar`、`strace`、`lsof` 等，使用说明见
[`tools/STATIC_CLI.md`](tools/STATIC_CLI.md)。`python_script` 会自动把这些目录加入
`PATH`，不需要拼接 shell 命令。

### 2. 配置环境变量

私密配置保存为项目根目录下的 `cobble.env`，该文件已被 `.gitignore` 忽略：

```bash
cp deploy/cobble.env.example cobble.env
chmod 600 cobble.env
vi cobble.env
```

必须配置：

```bash
COBBLE_PLATFORM_URL=https://contest.example.com
COBBLE_UID=your-uid
COBBLE_PASSWORD=your-password

COBBLE_MODEL_BASE_URL=https://api.deepseek.com
COBBLE_MODEL_API_KEY=your-api-key
COBBLE_MODEL=deepseek-v4.1-flash
```

`start.sh` 会自动补齐工作目录、数据库、状态文件、日志、cookie、审计文件和 Python/Go 解释器路径；只有部署目录或运行参数与默认值不同时才需要覆盖。

配置文件中的相对路径统一由 `start.sh` 以项目根目录为基准解析。推荐显式使用项目内相对路径：

```bash
COBBLE_WORKDIR=var
COBBLE_COOKIE_PATH=var/data/cookies.json
```

不要写入 `/home/<user>/...`、`C:\...` 或其他机器专属路径。`cobble.env` 是运行时私密配置，不纳入 Git，也不要从 Windows 本地覆盖远程文件；应直接在远程工作副本中编辑。只有明确部署到项目目录外时，才使用 `/var/lib/cobble` 这类绝对路径。

### 3. 检查配置和平台连通性

```bash
./start.sh check
```

该命令会校验必填变量、worker/工具/技能文件、Python 和 Go 工具链，按需构建 `bin/cobble`，然后调用 `platform-check` 验证平台登录和题目列表。

### 4. 启动、重启与比赛运行

正式比赛和最终部署统一使用后台 self-heal。每次更新代码或配置后，推荐按顺序执行 `./start.sh check`、`./start.sh restart`、`./start.sh status` 和 `./start.sh logs`。`restart` 会先停止旧实例，再以后台 self-heal 模式重新启动，适合作为比赛开始的最终操作。

```bash
./start.sh
```

前台默认行为（仅调试或观察）：

- 按需构建 `bin/cobble`；
- 以前台方式启动 `selfheal run`；
- 正式运行数据写入 `var/data/`；
- Ctrl+C 可停止前台进程。

后台管理命令：

```bash
./start.sh --daemon
./start.sh status
./start.sh logs
./start.sh stop
```

调试时直接运行一轮普通 agent，不启用 self-heal：

```bash
./start.sh run
```

不要使用 `nohup ./start.sh run >/dev/null 2>&1 &`。`start.sh` 的后台模式已经负责 `nohup`、PID 文件和日志写入；重定向到 `/dev/null` 会丢失关键排障信息，`run` 模式也不会提供 self-heal。

常用命令：

| 命令 | 作用 |
|---|---|
| `./start.sh` / `./start.sh start` | 前台启动 self-heal 自治运行 |
| `./start.sh --daemon` | 无旧实例时后台启动 self-heal |
| `./start.sh run` / `./start.sh debug` | 前台直接运行一轮 `run`，仅调试使用 |
| `./start.sh workbench` / `ui` | 启动工作台（控制面 BFF + 前端页面），默认后台 |
| `./start.sh workbench --dev` | 工作台改用 Vite 开发服务器（:5173，热更新） |
| `./start.sh start --with-workbench` | core 与工作台一起启动（前后端同时起） |
| `./start.sh check` | 配置检查 + 构建 + 平台连通性检查 |
| `./start.sh build` | 仅构建 `bin/cobble` |
| `./start.sh status` | 查看 core 与工作台的进程、心跳、数据库、日志状态 |
| `./start.sh logs` / `./start.sh log` | 查看 supervisor、agent 与控制面日志 |
| `./start.sh stop` | 停止由 start、workbench 或 `--daemon` 启动的全部进程 |
| `./start.sh restart` | 停止旧实例并后台重启 self-heal，正式运行推荐 |

工作台说明：

- `./start.sh workbench` 只起控制面（页面由控制面托管 `frontend/dist`），**不需要平台凭据**，因此没有 `cobble.env` 也能用来看页面；需要 core 时加 `--with-core`，或直接用 `start --with-workbench`。

### 对话工作台（阶段 1 原生 Agent）

`./start.sh workbench` 现在还会启动本地 **核心 Agent API**（`bin/cobble -db var/data/cobble.db serve -addr 127.0.0.1:8766`，PID/日志在 `var/data/agent-core.pid`、`var/data/logs/agent-core.log`）。控制面把同源请求 `/api/v1/agent/**` 代理到 `COBBLE_AGENT_CORE_URL`（默认 `http://127.0.0.1:8766`）；`./start.sh stop` 会一并停止它。页面默认进入“对话”：

- 新建/搜索/重命名会话，恢复 URL 中的 `#conversations/<sessionId>` 或最近会话；
- Composer 支持 Enter 发送 / Shift+Enter 换行、多文件附件（落 `var/data/sessions/<id>/uploads/`，发送时带绝对路径）与模型选择；
- 工具调用（文件/Shell/WebFetch）显示为配对卡片，详情懒加载；Shell 默认需要**审批**（允许/拒绝），审批状态实时更新；
- 概览条显示状态、模型、回合、工具调用、Token/缓存、耗时、待审批；支持“会话文件”查看/下载/预览；
- 运行中可停止；刷新/重启后从 core transcript 与事件恢复；取消/失败/超时/中断都有明确状态。

模型配置复用 `cobble.env` 的 `COBBLE_MODEL_BASE_URL` / `COBBLE_MODEL_API_KEY` / `COBBLE_MODEL` / `COBBLE_MODEL_FORMAT`；Agent 运行时相关可选变量：`COBBLE_AGENT_ADDR`（默认 `127.0.0.1:8766`）、`COBBLE_AGENT_MAX_TURNS`、`COBBLE_AGENT_MAX_DURATION`（可选上限；默认使用角色预算：triage/command/solver 4h、writeup 30min）、`COBBLE_AGENT_CALL_BUDGET`（根委派树共享逻辑模型调用预算，默认 200，1–100000）、`COBBLE_AGENT_SHELL_TIMEOUT`、`COBBLE_AGENT_AUTO_APPROVE_SHELL=1`（仅本机测试）、`COBBLE_AGENT_ENABLE_FAKE=1`（确定性伪模型，自动化测试用）、`COBBLE_AGENT_ALLOW_LOCAL_FETCH=1`（仅本地 WebFetch 测试）。API 密钥只从环境/secret store 读取，不写库、不回显、不写日志。

自动化门禁：`bash scripts/ci_gate.sh`（本地一键：Go vet/test、worker、control-plane pytest/mypy、frontend tsc/vitest/build、i18n、licenses bash+zsh、start.sh build/status；`COBBLE_CI_PLAYWRIGHT=1` 追加 Playwright）；`bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh`（AGPL/来源/依赖清单/品牌隔离）与 `bash scripts/check_i18n.sh`。阶段状态与交接：[阶段 1](docs/prtseek-replication/status/phase-1.md)、[阶段 2](docs/prtseek-replication/status/phase-2.md)、[阶段 3](docs/prtseek-replication/status/phase-3.md)、[阶段 4](docs/prtseek-replication/status/phase-4.md)、**[阶段 5 / Tier 1 收口](docs/prtseek-replication/status/phase-5.md)**、[最终复核与补记](docs/prtseek-replication/status/phase-5-final-review.md)；基准见 [`phase-5-benchmark.md`](docs/prtseek-replication/status/phase-5-benchmark.md)，安全审计见 [`docs/SECURITY_AUDIT_PHASE5.md`](docs/SECURITY_AUDIT_PHASE5.md)，发布说明见 [`docs/PHASE5_TIER1_RELEASE_NOTES.md`](docs/PHASE5_TIER1_RELEASE_NOTES.md)，部署/升级/回滚见 [`deploy/README.md`](deploy/README.md)。
- 页面是 hash 路由：`/#overview`、`/#conversations`、`/#tools`、`/#settings` 等；接口在 `/api/v1/`。
- 端口默认取 `control-plane/config/app.yaml`（`127.0.0.1:8765`），可用 `--port` 或 `COBBLE_CP_PORT` 覆盖；`--dev` 下 `COBBLE_FE_PORT` 覆盖 Vite 端口，代理会自动指向实际控制面端口。
- PID 与日志同样落在 `var/`：`var/data/control-plane.pid`、`var/data/frontend.pid`、`var/data/logs/{control-plane,frontend}.log`。
- `stop` 会校验 PID 身份后再发信号：PID 被其他进程复用时只清理 PID 文件，不会误杀。

默认运行文件：

```text
var/data/cobble.db
var/data/state.json
var/data/logs/cobble.log
var/data/model-calls/model-calls.jsonl
var/data/selfheal/
var/data/solution-notes/<challenge_pid>.md
var/data/tool-logs/
```

### 5. 手动执行（排查时）

`start.sh` 最终执行的 Go 命令等价于：

```bash
bin/cobble \
  -db var/data/cobble.db \
  -state var/data/state.json \
  -worker worker/main.py \
  -tools tools/manifest.json \
  -skills skills/manifest.json \
  -python tools/bin/python \
  selfheal run
```

普通调试单轮：

```bash
bin/cobble \
  -db var/data/cobble.db \
  -state var/data/state.json \
  -worker worker/main.py \
  -tools tools/manifest.json \
  -skills skills/manifest.json \
  -python tools/bin/python \
  run
```

## 构建与测试

以下命令只在远程 Linux 开发环境执行。

### Go 测试

```bash
tools/bin/go test ./...
```

### 静态检查

```bash
tools/bin/go vet ./...
```

### Python worker 语法检查

```bash
tools/bin/python -m compileall -q worker
```

### 离线工具自检

```bash
source tools/env.sh
tools/bin/cobble-toolcheck
```

该检查会验证 Python 包清单、核心 CTF 模块、原生 `libzbar`、Go 工具链和 Go 离线测试。

### 里程碑测试

```bash
./scripts/m0_test.sh
./scripts/m3_test.sh
./scripts/m4_test.sh
./scripts/m5_test.sh
```

注意：`m5_test.sh` 会启动本地 mock 平台和模型，用于验证多轮运行、崩溃恢复、提交去重和资源上限。

## 运行方式

推荐统一通过 `start.sh` 管理运行。脚本会加载 `cobble.env`、补齐默认路径、按需构建，并保留完整运行数据。

### 前台 Supervisor 运行

```bash
./start.sh
```

默认进入 `selfheal run`。特点：

- 进程异常退出、心跳停滞、连续工具失败、error/warning 洪水和模型调用异常会创建 incident；
- 收集 agent/session/model audit、SQLite 错误记录和相关源码，发送给现有模型通道诊断；
- 模型只能返回受限 unified diff，不能执行 shell 命令；
- patch 在远程经过路径白名单、dry-run、targeted test、`go vet`、worker 编译、全量测试和 candidate smoke 后才会原子替换二进制；
- 单 incident 最多 3 轮补丁，失败自动回滚并保守重启；
- 重启复用同一个 SQLite 状态和 `COBBLE_ROUND_DEADLINE`，不会重置 90 分钟；
- 已 accepted 的 flag 不会重复提交。

正常修复记录位于 `var/data/selfheal/`，incident 和 patch 验证结果同时写入 SQLite 的 `selfheal_incidents` 与 `selfheal_repairs` 表。

监控只读取 bounded 日志尾部，不把全量日志常驻内存。m5 压测中 self-heal supervisor RSS 约 13MB；代码修复前会先停止 agent/worker，candidate build 额外限制为 512MB，可用内存低于 200MB 时只执行保守重启。

### 后台运行

```bash
./start.sh --daemon
./start.sh status
./start.sh logs
./start.sh restart
./start.sh stop
```

前台和后台启动都会把 PID 写入 `var/data/cobble-supervisor.pid`。后台标准输出和错误日志写入 `var/data/logs/cobble.log`；self-heal agent 日志写入 `var/data/selfheal/rounds/*/agent-*.log`。`./start.sh logs` 会同时展示这两类可用日志。

### 调试单轮

调试普通 agent 或定位自愈行为时，不启用 supervisor：

```bash
./start.sh run
```

该模式仍是完整的一轮自治解题流程，只是进程退出后不会自动诊断和修复。

### 手动运行与兼容入口

原来的一键入口：

```bash
./deploy/run-native.sh
```

现在只是 `./start.sh` 的兼容包装，参数会原样转发。

完全手动运行：

```bash
bin/cobble \
  -db var/data/cobble.db \
  -state var/data/state.json \
  -worker worker/main.py \
  -tools tools/manifest.json \
  -skills skills/manifest.json \
  -python tools/bin/python \
  selfheal run
```

### systemd 运行

如果使用 systemd，不要再手动执行 `./start.sh --daemon` 或 `./start.sh restart`，统一通过 systemd 管理，避免两个入口争用同一个 PID。

参考 [`deploy/cobble.service`](deploy/cobble.service)。生产部署建议设置：

```ini
Environment=COBBLE_ENV_FILE=/etc/cobble/env
ExecStart=/opt/cobble/start.sh --no-build
Restart=on-failure
RestartSec=5
```

需要根据实际目录调整 `User`、`WorkingDirectory`、`EnvironmentFile`、`ExecStart` 和可写数据目录，然后执行：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now cobble
sudo systemctl status cobble
journalctl -u cobble -f
```

职责边界：Cobble self-heal 负责 agent 子进程异常，systemd 负责 supervisor 或主程序异常以及服务器重启后的恢复。

## 环境变量

### 启动脚本配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_ENV_FILE` | `./cobble.env` | 环境文件路径；也可用 `./start.sh --env FILE` |
| `COBBLE_BIN` | `bin/cobble` | Go 二进制路径 |
| `COBBLE_WORKDIR` | `<repo>/var` | 可写运行时工作目录 |
| `COBBLE_DB` | `$COBBLE_WORKDIR/data/cobble.db` | SQLite 数据库 |
| `COBBLE_STATE` | `$COBBLE_WORKDIR/data/state.json` | 心跳状态文件 |
| `COBBLE_WORKER` | `worker/main.py` | Python worker 入口 |
| `COBBLE_TOOLS_MANIFEST` | `tools/manifest.json` | 工具白名单；不要使用 `COBBLE_TOOLS`，该变量由 `tools/env.sh` 用作离线工具根目录 |
| `COBBLE_SKILLS` | `skills/manifest.json` | 技能卡片 |
| `COBBLE_PYTHON` | 自动探测 | 优先 `tools/bin/python` |
| `COBBLE_GO` | 自动探测 | 优先 `tools/bin/go` |
| `COBBLE_PID_FILE` | `$COBBLE_WORKDIR/data/cobble-supervisor.pid` | 后台进程 PID |
| `COBBLE_LOG_FILE` | `$COBBLE_WORKDIR/data/logs/cobble.log` | 后台标准输出日志 |
| `COBBLE_TAIL_LINES` | `100` | `./start.sh logs` 显示行数 |

### 平台配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_PLATFORM_URL` | 必填 | 比赛平台 base URL |
| `COBBLE_UID` | 必填 | 平台用户名 |
| `COBBLE_PASSWORD` | 必填 | 平台密码 |
| `COBBLE_PLATFORM_PROBLEM_TYPE` | `CTF` | 平台题目类型 |
| `COBBLE_PLATFORM_LOGIN_PATH` | `/api/login` | 登录接口路径 |
| `COBBLE_PLATFORM_LIST_PATH` | `/api/challenge/list` | 题目列表接口 |
| `COBBLE_PLATFORM_QUERY_PATH` | `/api/challenge/query` | 题目详情接口 |
| `COBBLE_PLATFORM_SUBMIT_PATH` | `/api/challenge/submit_flag` | flag 提交接口 |
| `COBBLE_COOKIE_PATH` | `$COBBLE_WORKDIR/data/cookies.json` | 登录 cookie 持久化路径 |
| `COBBLE_ALLOW_HOSTS` | 空 | 附件下载额外允许的 host 白名单 |
| `COBBLE_FLAG_FORMAT` | empty | Competition-wide fallback format when a challenge omits its own wrapper, for example `poa::xxxx` |

### 模型配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_MODEL_BASE_URL` | `https://api.deepseek.com` | OpenAI-compatible API base URL |
| `COBBLE_MODEL_API_KEY` | 必填 | 模型 API key |
| `COBBLE_MODEL` | `deepseek-v4.1-flash` | 模型名 |
| `COBBLE_MODEL_STREAM` | `true` | 使用 SSE 流式 chat completions；设为 `false` 可回退非流式 |
| `COBBLE_MODEL_CONTEXT_TOKENS` | `1048576` | 模型可用上下文窗口；prompt 与输出共同受此约束 |
| `COBBLE_MODEL_TIMEOUT` | `30m` | 单次模型调用的绝对安全上限；正常长推理由活动超时而不是总时长判断 |
| `COBBLE_MODEL_RESPONSE_HEADER_TIMEOUT` | `30s` | 等待模型服务响应头的上限 |
| `COBBLE_MODEL_STREAM_IDLE_TIMEOUT` | `2m` | SSE 连续无事件时判定调用失去活动 |
| `COBBLE_MODEL_MAX_RETRIES` | `3` | 429、5xx、连接类错误的重试次数 |
| `COBBLE_MODEL_BACKOFF` | `1s` | 模型请求重试的基础退避时间 |
| `COBBLE_MAX_OUTPUT_TOKENS` | `131072` | 全局输出 token 硬上限（不作为每次请求默认值） |
| `COBBLE_BOOTSTRAP_MAX_OUTPUT_TOKENS` | `32768` | bootstrap 阶段输出预算 |
| `COBBLE_REASON_MAX_OUTPUT_TOKENS` | `65536` | reason 阶段输出预算；多候选复杂状态使用更高推理预算 |
| `COBBLE_RECOVERY_MAX_OUTPUT_TOKENS` | `32768` | recovery 阶段输出预算 |
| `COBBLE_DEEP_REASONING` | `true` | 在矛盾候选、无产出停滞或长证据链时先生成持久化深度分析 checkpoint |
| `COBBLE_DEEP_REASONING_MAX_OUTPUT_TOKENS` | `65536` | 深度分析 checkpoint 的输出预算 |
| `COBBLE_CONTEXT_FACTS_TOKENS` | 动态，至少 `32000` | 注入 facts 的 token 预算；1M 窗口默认约为窗口的 1/4 |
| `COBBLE_FACT_LOAD_LIMIT` | `1000` | 每次 reason 从数据库加载的最近 fact 数 |
| `COBBLE_RECENT_OBSERVATIONS` | `12` | 注入 prompt 的近期工具观察数 |
| `COBBLE_RECENT_OBSERVATION_CHARS` | `4096` | 单条近期工具观察注入字符上限 |
| `COBBLE_BOOTSTRAP_CONCURRENCY` | `6` | bootstrap 阶段并发题目数 |
| `COBBLE_PARALLEL_REASONS` | `4` | 题目级并行 reason 数；配置宽上下文时自动降为 3 或 2 |
| `COBBLE_PARALLEL_TOOLS` | `1` | 并行 worker 数；1 vCPU 环境建议保持 1 |
| `COBBLE_STEPWISE_TOOLS` | `true` | 每次模型响应至多执行一个动作，并把工具结果回传后再规划；设为 `false` 回退批量计划模式 |
| `COBBLE_STEPWISE_MAX_ACTIONS` | `1` | stepwise 模式下单个响应允许的独立动作数；存在依赖时仍强制为 1 |
| `COBBLE_TOKEN_BUDGET` | `0` | 可选软成本监控阈值，达到后只提示，不触发 abandon |
| `COBBLE_TOTAL_TOKEN_HARD_LIMIT` | 空 | 可选全局硬上限，仅在成本保护需要时设置 |
| `COBBLE_MODEL_AUDIT_PATH` | `$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl` | 模型完整会话审计日志 |
| `COBBLE_FLAG_REPLAY_MODE` | `fallback` | flag 推导重放模式；`off`、`fallback` 或 `strict` |
| `COBBLE_FLAG_REPLAY_TIMEOUT` | `30s` | 派生脚本单次重放上限；直接证据快速路径不会重放 |
| `COBBLE_AUDIT_ASYNC` | `true` | 平台提交后异步生成完整 solution note；关闭后恢复同步写入 |

Reason 会按证据复杂度分层使用上下文：无复杂证据时从配置窗口的 `1/8`（最低 128K）开始；facts 达到 20 条时升到至少 256K 并最多使用半窗；出现矛盾候选、80 条以上证据或连续无产出时使用完整窗口。深度分析 checkpoint 会持久化为 fact，在后续规划中复用，并保持 system prompt 和题目前缀稳定以利用 provider prompt cache。

**真实模型基准/联调**：`benchmarks/agent/run_bench.py` 的 `real` 模式直接读取进程环境里的 `COBBLE_MODEL_*`，**不会自动加载 `cobble.env`**；无凭据时明确 exit 2、不伪造结果。配置好 `cobble.env` 后：

```bash
cd /home/kali/Desktop/Cobble
./start.sh build
set -a; . ./cobble.env; set +a
python3 benchmarks/agent/run_bench.py --mode real \
  --timeout 300 --out var/evidence/agent-benchmark/bench-real.json
```

6 个合成/本地 fixture（5 正向 + 1 负对照）在隔离临时目录/端口启动 core 与本地 Web 靶场，不访问外部目标（仅访问你配置的模型端点）；不要用 `--core-url` 跑这 6 题（脚本只在自起 core 时复制 fixtures）。真实模型结果与限制见 [`phase-5-benchmark.md`](docs/prtseek-replication/status/phase-5-benchmark.md)。工作台侧也可在 `Models` 页管理 core Agent 模型 profile（API Key 只写存 secret store；`cobble.env` 为 fallback）。

### 轮次配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_ROUND_MINUTES` | `90` | 一轮时长 |
| `COBBLE_ROUND_SECONDS` | 空 | 如果设置，则覆盖分钟配置，便于测试 |
| `COBBLE_ROUND_DEADLINE` | 空 | RFC3339 时间；重启时复用原 deadline |
| `COBBLE_WAIT_FOR_CHALLENGES` | `1` | 调试期启动时等待平台发布赛题；设为 `0` 恢复空列表立即结束的旧行为 |
| `COBBLE_CHALLENGE_POLL_INTERVAL` | `10s` | 等待赛题发布时的拉题间隔 |
| `COBBLE_CHALLENGE_WAIT_TIMEOUT` | `2h` | 未设置显式 deadline 时，等待首个赛题的最长时间 |
| `COBBLE_CHALLENGE_REFRESH_INTERVAL` | `60s` | 正式轮次中发现后发布赛题的刷新间隔 |
| `COBBLE_EXPECTED_CHALLENGES` | `4` | 一轮预期赛题数，用于判断是否可以停止赛题刷新 |
| `COBBLE_CHALLENGE_CONFIRM_POLLS` | `2` | 连续成功确认赛题详情和附件完整所需的轮询次数 |
| `COBBLE_CHALLENGE_MAX_POLLS` | `720` | 快速等待轮询次数上限；达到后降为冷却轮询，不退出 |
| `COBBLE_CHALLENGE_COOLDOWN_INTERVAL` | `5m` | 快速轮询预算耗尽后的题目列表轮询间隔 |
| `COBBLE_CHALLENGE_ARM_POLICY` | `auto` | 启动题目集合确认策略：`auto` 稳定列表后启动；`on_change` 必须相对首个列表发生变化；`first_nonempty` 恢复旧的非空即启动 |

### Self-Heal 配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_SELFHEAL_LOG_DIR` | `$COBBLE_WORKDIR/data/selfheal` | 自愈记录目录 |
| `COBBLE_HEARTBEAT_TIMEOUT` | `5m` | 心跳过期时间；流式模型活动会持续刷新 |
| `COBBLE_SELFHEAL_STALL_TIMEOUT` | `10m` | 有工作量但持续无进展的停滞阈值 |
| `COBBLE_SELFHEAL_POLL_INTERVAL` | `2s` | supervisor 轮询间隔 |
| `COBBLE_SELFHEAL_ERROR_WINDOW` | `10m` | 错误统计窗口 |
| `COBBLE_SELFHEAL_DEDUPE_WINDOW` | `10m` | incident 去重窗口 |
| `COBBLE_SELFHEAL_ERROR_THRESHOLD` | `20` | 去重后的 error/warning 洪水阈值 |
| `COBBLE_SELFHEAL_CONSECUTIVE_FAILURES` | `5` | 连续失败 intent 阈值 |
| `COBBLE_SELFHEAL_MAX_INCIDENTS` | `6` | 单轮最多 incident 数 |
| `COBBLE_SELFHEAL_MAX_PATCH_ROUNDS` | `3` | 单 incident 最多补丁轮次 |
| `COBBLE_SELFHEAL_TOKEN_BUDGET` | `120000` | 自修复软 token 预算 |
| `COBBLE_SELFHEAL_TOKEN_HARD_LIMIT` | `150000` | 自修复硬 token 上限 |
| `COBBLE_SELFHEAL_INCIDENT_TOKEN_LIMIT` | `32000` | 单 incident token 上限 |
| `COBBLE_SELFHEAL_MAX_OUTPUT_TOKENS` | `8192` | 单次诊断最大输出 token |
| `COBBLE_SELFHEAL_CONTEXT_BYTES` | `16384` | 诊断上下文上限 |
| `COBBLE_SELFHEAL_BUILD_MEMORY_KB` | `524288` | candidate build 内存上限 |
| `COBBLE_SELFHEAL_DIAGNOSE` | `1` | 是否启用模型诊断和代码修复 |

> `deploy/cobble.env.example` 中显式设置了 `COBBLE_HEARTBEAT_TIMEOUT=120s` 和 `COBBLE_SELFHEAL_STALL_TIMEOUT=180s`，这是更激进的比赛覆盖值；如果 `cobble.env` 未配置这两项，运行时使用上表的 `5m` 和 `10m`。

## 状态机与数据流

每一轮按以下状态执行：

```text
FETCH ROUND
   ↓
DETAIL + ATTACHMENTS
   ↓
TRIAGE / BOOTSTRAP
   ↓
EXECUTE PLANNED BATCH
   ↓
REASON WHEN QUEUE DRAINS
   ↓
SUBMIT
   ↓
ROUND END / EARLY STOP
```

### SQLite 表

默认数据库路径由 `-db` 指定。

| 表 | 内容 |
|---|---|
| `challenges` | 题目 ID、标题、类型、分数、状态 |
| `intents` | 模型生成的工具调用意图和执行结果 |
| `facts` | 附件路径、工具摘要、模型推理、候选 flag |
| `tool_runs` | 工具审计记录：exit code、耗时、stdout/stderr 大小、RSS |
| `submissions` | flag 提交台账和平台结果 |

### 常用查询

查看题目状态：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select pid,title,status,score from challenges order by pid;"
```

查看提交结果：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select challenge_id,flag,status,score,datetime(created_at,'unixepoch') as time
   from submissions order by id;"
```

查看工具调用：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select id,challenge_id,tool,exit_code,duration_ms
   from tool_runs order by id;"
```

查看意图时间线：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select id,challenge_id,status,
          datetime(created_at,'unixepoch') as created,
          datetime(updated_at,'unixepoch') as updated,
          json_extract(payload,'$.tool') as tool
   from intents order by id;"
```

## 工具沙箱与白名单

工具配置的唯一来源是：

```text
tools/manifest.json
```

每个工具包含：

- name；
- category；
- command；
- timeout；
- memory；
- input schema；
- risk；
- tags。

执行时有多层限制：

1. Go executor 拒绝未在 manifest 中登记的工具；
2. Python handler 使用固定 argv builder，不接受自由 shell 字符串；
3. 文件参数必须解析后位于 `COBBLE_WORKDIR` 内；
4. 子进程继承 `RLIMIT_AS` / `RLIMIT_CPU`；
5. 超时后杀掉整个进程组；
6. stdout/stderr 最多保留 256 KB；
7. 原始输出写入 `var/data/tool-logs/`；
8. 模型只收到摘要和 raw evidence 路径。

## Flag 判断与提交策略

Cobble 的 flag 策略分为三层。

### 1. 赛题显式说明最高优先

如果题目 description 明确说明格式，例如：

```text
flag format is flag{...}
答案格式：poa::xxxx
提交格式：poa::xxxx
submission format: poa::xxxx
```

则只有符合该格式的 candidate 才能进入提交。

如果赛题要求 `poa::...`，模型即使找到了 `flag{...}`，也会被 grounding gate 拒绝。

### 2. 无显式说明时的默认格式

无显式说明时，Cobble 认可以下常见格式：

```text
flag{...}
ctf{...}
poa::...
poa：：...
```

### 3. 字面 grounding 是硬闸

candidate 必须：

- 长度和字符合法；
- 无控制字符；
- 无空白；
- 字面出现在 facts 或原始工具输出中；
- 未在同一个 challenge 中提交过。

平台返回 `accepted` 后，challenge 才会被标记为 `solved`。模型的 `solved` verdict 只是候选，不是最终状态。

每次执行 flag 提交并拿到平台结果后，Cobble 默认在后台刷新 `$COBBLE_WORKDIR/data/solution-notes/<challenge_pid>.md`，记录候选 flag、推导验证、关键事实、执行时间线、工具审计、原始证据和提交台账。平台提交前只同步写入最小候选与推导台账；关闭 `COBBLE_AUDIT_ASYNC` 可恢复同步写文档。

## 模型会话记录

Cobble 会把每一次模型调用写入 JSONL 审计日志，便于完整复盘模型看到了什么、返回了什么、耗时多少、是否重试。

默认路径：

```text
$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl
```

可用环境变量覆盖：

```bash
export COBBLE_MODEL_AUDIT_PATH=/path/to/model-calls.jsonl
```

每行是一条完整 JSON 记录：

```json
{
  "call_id": "1792670400000000000-1",
  "timestamp": "2026-10-22T12:00:00Z",
  "model": "deepseek-v4.1-flash",
  "system": "完整 system prompt",
  "user": "完整 user prompt",
  "max_tokens": 512,
  "response": "模型原始 JSON 输出",
  "usage": {
    "prompt_tokens": 1234,
    "completion_tokens": 56,
    "total_tokens": 1290,
    "cache_observed": true,
    "cache_read_tokens": 896,
    "cache_write_tokens": 0,
    "cache_hit_tokens": 896,
    "cache_miss_tokens": 338
  },
  "duration_ms": 82123,
  "attempts": 2,
  "error": ""
}
```

审计日志不包含 API key。

### 查看缓存 token 与命中率

缓存字段会按 OpenAI、DeepSeek、Anthropic 兼容格式统一落盘；`cache_observed` 为
`false` 表示当前响应没有返回可用的缓存统计，此时不应把命中率当作 0%。

```bash
jq -r 'select(.usage.cache_observed) | [.timestamp,.usage.prompt_tokens,.usage.cache_read_tokens,.usage.cache_write_tokens,.usage.cache_hit_tokens,.usage.cache_miss_tokens] | @tsv' \
  var/data/model-calls/model-calls.jsonl

cobble metrics | jq '{model_calls, cache_observed_calls, cache_hit_tokens, cache_miss_tokens, cache_hit_rate}'
```

`cobble metrics` 的 `cache_hit_rate` 仅在缓存分母大于 0 时输出 JSON number；
没有可观测缓存数据时输出 `null`。

### 查看调用耗时和重试次数

```bash
jq -r '[.timestamp,.duration_ms,.attempts,.usage.total_tokens] | @tsv' \
  var/data/model-calls/model-calls.jsonl
```

### 找出慢调用

```bash
jq 'select(.duration_ms > 10000)' \
  var/data/model-calls/model-calls.jsonl
```

### 查看完整 system prompt

```bash
jq -r '.system' var/data/model-calls/model-calls.jsonl | less
```

### 查看完整 user prompt

```bash
jq -r '.user' var/data/model-calls/model-calls.jsonl | less
```

### 查看某次模型返回的 plan

```bash
jq -r '.response' var/data/model-calls/model-calls.jsonl | jq .
```

### 判断是否发生了超时重试

重点关注：

```text
duration_ms
attempts
error
```

典型特征：

```text
duration_ms ≈ 75000–85000
attempts = 2
error = ""
```

这通常表示第一次请求耗时达到 75 秒超时，随后重试成功。Cobble 默认：

```text
单次请求超时：75 秒
最大重试次数：3
基础 backoff：1 秒 + jitter
```

## 运行数据与排查

一次完整运行的产物通常包括：

```text
var/data/cobble.db
var/data/state.json
var/data/cookies.json
var/data/
  model-calls/model-calls.jsonl
  solution-notes/<challenge_pid>.md
  tool-logs/*.stdout
  tool-logs/*.stderr
var/data/logs/cobble.log
```

### 优先查看顺序

1. `var/data/logs/cobble.log`
   - worker 是否成功；
   - flag 是否 accepted；
   - 是否触发早停；
   - 是否出现 warn/error。

2. `var/data/model-calls/model-calls.jsonl`
   - 每次模型调用耗时；
   - attempts；
   - 完整 prompt；
   - 完整 response；
   - token 使用。

3. SQLite `intents` 和 `tool_runs`
   - 工具执行时间线；
   - 每个工具真实耗时；
   - exit code。

4. `var/data/tool-logs/`
   - 原始 stdout/stderr；
   - grounding 使用的原始证据。

### 判断耗时来源

如果总运行时间变长，先拆分：

```text
总耗时 = 模型调用耗时 + 工具执行耗时 + 平台请求耗时 + 轮询/启动开销
```

快速判断：

```bash
# 工具总耗时，单位毫秒
sqlite3 var/data/cobble.db "select sum(duration_ms) from tool_runs;"

# 模型调用总耗时，单位毫秒
jq -s 'map(.duration_ms) | add' var/data/model-calls/model-calls.jsonl

# 模型调用次数
jq -s 'length' var/data/model-calls/model-calls.jsonl
```

工具耗时通常应该是毫秒级。如果总耗时明显大于工具总耗时，大概率是模型调用或模型重试导致。

Cobble 会按批执行模型已经排队的 intent。只有当 pending intent 队列清空后，才会再次调用模型 reason。这可以避免“模型一次规划了多个工具，但每执行一个工具都再等一次模型”的额外耗时。

## 模拟环境测试

### 本地 mock 平台

启动 mock：

```bash
tools/bin/python scripts/mock_contest_platform.py \
  --host 127.0.0.1 \
  --port 18080 \
  --base-url http://127.0.0.1:18080 \
  --uid cobble \
  --password pw \
  --fixture scripts/fixtures/contest/challenges.json \
  --stats-file mock_stats.json \
  --verbose
```

配置 Cobble 指向 mock：

```bash
export COBBLE_PLATFORM_URL=http://127.0.0.1:18080
export COBBLE_UID=cobble
export COBBLE_PASSWORD=pw
```

然后运行 `./start.sh run`，或按需手工调用 `bin/cobble ... run`。

### 自动化端到端

```bash
./scripts/m4_test.sh
./scripts/m5_test.sh
```

### 建议每次代码优化后验证

- `tools/bin/go test ./...`
- `tools/bin/go vet ./...`
- `tools/bin/python -m compileall -q worker`
- fixture 全部题目 mock 全部 accepted
- 全部 accepted 后触发早停
- `model-calls.jsonl` 中能看到完整 prompt/response/耗时/attempts

## 常见问题排查

### 1. 运行时间明显变长

先确认工具数量和工具耗时：

```bash
sqlite3 var/data/cobble.db \
  "select count(*), sum(duration_ms) from tool_runs;"
```

再查看模型慢调用：

```bash
jq 'select(.duration_ms > 10000)' \
  var/data/model-calls/model-calls.jsonl
```

如果看到 `attempts > 1`，说明发生过网络错误、429 或 5xx 重试。如果 `duration_ms` 接近 75 秒，通常是单次请求超时后重试。

### 2. 找不到模型会话记录

确认文件：

```bash
find "$COBBLE_WORKDIR" -path '*model-calls*' -type f
```

如果不存在，检查：

```bash
echo "$COBBLE_MODEL_AUDIT_PATH"
ls -l "$COBBLE_WORKDIR/data/model-calls/"
```

旧版本 Cobble 没有模型审计日志。如果需要完整会话记录，请使用包含 gateway audit 功能的新版本运行。

### 3. Candidate flag 被 grounding 拒绝

检查：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select challenge_id,content,source
   from facts
   where content like 'candidate flag:%'
   order by id;"
```

再检查原始工具输出：

```bash
find var/data/tool-logs -type f -maxdepth 1 -print
```

candidate 必须与原始输出字面一致，大小写也不能不同。

### 4. 平台 rejected

查看提交台账：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select challenge_id,flag,status,score
   from submissions order by id;"
```

平台 rejected 后，Cobble 不会把该 challenge 标记为 solved，模型仍可继续探索其他证据。

### 5. 运行很快结束

如果日志中出现：

```text
all submittable challenges accepted; stopping round early
round ended
```

这是正常早停，表示当前平台题目都已经被 `accepted`，不会继续消耗模型和工具预算。使用以下命令查看详细过程：

```bash
./start.sh logs
```

也可以直接查看最新 agent 日志：

```bash
find var/data/selfheal/rounds -name 'agent-*.log' -type f | sort | tail -1
```

如果并非全部 accepted，再检查：

```text
challenges.status = solved
submissions.status = accepted
```

### 6. Worker 超时或 OOM

`python_script` 和 `tshark` 的单项超时为 300 秒；长工具运行期间 executor 每 30 秒续租 intent，避免 5 分钟初始 lease 到期。工具声明的 `max_output_bytes` 会实际限制 stdout/stderr 捕获，而不是只作为 catalog 元数据。

查看：

```bash
sqlite3 -header -column var/data/cobble.db \
  "select * from tool_runs order by id desc;"
```

再查看 stderr：

```bash
find var/data/tool-logs -name '*.stderr' -type f -print
```

必要时调整 `tools/manifest.json` 中该工具的 `timeout_s` 或 `max_memory_mb`。

### 7. 启动时报 `/home/<user>` 权限错误或找不到 `tools/bin/unzip`

典型现象：

```text
mkdir: cannot create directory '/home/xue': Permission denied
```

```text
load tool manifest
err: tools: read manifest: open tools/manifest.json: no such file or directory
```

```text
[Errno 2] No such file or directory: 'tools/bin/unzip'
```

这通常不是文件缺失，而是配置中残留了旧机器路径，或者 supervisor 子进程切换工作目录后仍按旧的当前目录解释相对路径。

排查和修复：

```bash
cd /home/xue/Cobble
grep -n '^COBBLE_COOKIE_PATH=' cobble.env
./start.sh check
./start.sh restart
./start.sh logs
```

`cobble.env` 中应使用：

```bash
COBBLE_COOKIE_PATH=var/data/cookies.json
```

不要在配置中写 `/home/<user>/...` 或其他机器专属绝对路径。当前版本会由 `start.sh` 将 worker、tools、skills、数据库、状态文件和日志路径统一锚定到项目根目录；工具 manifest 仍保留 `tools/bin/*` 相对形式，由 worker 在加载时解析。不要手工把 manifest 命令改成某台机器上的绝对路径。

## 安全边界

- 不执行自由 shell 命令；
- 工具名和 argv 均受白名单限制；
- 文件访问限制在工作目录内；
- 附件下载限制平台来源和显式允许 host；
- worker 有内存和 CPU 上限；
- 超时杀整个进程组；
- 模型输出使用严格 JSON schema；
- API key 不写入模型审计日志；
- flag 提交前必须通过字面 grounding。

## 目录结构

顶层目录按"是否入库"分三类。完整的归属规则、运行期产物写入约束、禁止提交清单和
构建门禁见 [`AGENTS.md`](AGENTS.md)。

**源码与配置（入库）**

```text
cmd/cobble/              Go CLI 和入口
internal/                Go core：blackboard、platform、gateway、state、worker
worker/                  Python one-shot worker 与 handlers/runtime
skills/                  技能卡片与参考资料（manifest.json 为索引）
tools/                   离线工具链：manifest.json、env.sh、wrappers、python、rootfs、opt
control-plane/           FastAPI 控制面：src、config、migrations、prompts、tests
frontend/                React/Vite 工作台前端
harness/                 DSH 运行时适配：patches、plugins、profiles、scripts
testing/                 模拟比赛平台（testing.mockplatform）
scripts/                 模拟平台、验收（m0/m3/m4/m5/m6）、打包与运维脚本
deploy/                  native/systemd/Docker 部署；Caddy/nginx HTTPS 示例与运维文档
profiles/                打包用的 profile 定义
benchmarks/              harness 基准与 agent/ 合成 CTF 基准（fake/real 模式）
.github/                 GitHub Actions CI（Go/worker/control-plane/frontend/合规）
docs/                    架构与决策文档（docs/README.md 为索引，docs/decisions/ 为 ADR）
start.sh                 一键启动、检查、后台管理和日志入口
tools-install.sh         重建离线工具链
```

**运行期（不入库，统一写入 `var/`）**

```text
var/data/                核心运行期状态：cobble.db、state.json、sessions、logs、selfheal、model-calls、题目目录、archives/workspace/library
var/cache/               Go 构建缓存与 GOPATH、uv 缓存等
var/dsh-home/            DSH 运行时主目录
var/analysis/            只读复核、调研草稿、临时分析（不入库、不作产品文档引用）
var/ref/                 只读上游参考 checkout（prtseek/norma 等，可重建）
var/evidence/            运行证据：screenshots、frontend（Playwright）、gates（门禁日志）、agent-benchmark、archive-verify、prtseek-reference
var/scenarios/           模拟场景输入
var/runs/                整轮运行快照（tar.gz）
var/archive/             历史归档（tar.gz 与 docs/<yyyy-mm>/ 归档文档）
var/backup/              迁移与回滚快照
```

**构建产物与本地依赖（不入库）**

```text
bin/cobble               start.sh build 的产物
frontend/dist/           Vite 构建产物
*/node_modules/、control-plane/.venv/            本地依赖
tools/{python,rootfs,opt,downloads,logs,run}     离线工具链内容
```

运行期产物只允许写入上述位置；禁止在仓库根新增运行期目录或散落日志、截图、工具留痕（如 `route-audit*.md`）与凭据。`docs/` 只存需入库的产品/架构/ADR/合规/开发文档、阶段提示词、阶段报告与最终状态/复核；临时分析/草稿/截图/日志放 `var/`，详细落点见 [`AGENTS.md`](AGENTS.md) §7。

## 开发约定

所有修改、格式化、编译、测试和排查都必须在远程 Linux 服务器执行。Windows 本地只允许 `git fetch` / `git pull` 和只读检索，禁止本地修改或向远程回传覆盖。修改代码后建议执行：

```bash
tools/bin/gofmt -w <changed .go files>
tools/bin/go test ./...
tools/bin/go vet ./...
tools/bin/python -m compileall -q worker
```

涉及 flag、grounding、模型调用、平台提交时，必须增加或更新对应测试，并至少跑一次 fixture 全部题目的 mock 端到端测试。

## Harness 增强

Cobble core 内部的 evidence-first harness 不依赖 Node/DSH 常驻进程。full workbench 可以额外安装 DSH 作为模型与 Agent turn 适配层，但 DSH 不得直接执行产品工具或成为任务/证据事实源：

- `var/data/sessions/<session_id>/events.jsonl` 追加式会话事件；
- 对原始 stdout/stderr 建立不可变 artifact/chunk 索引；
- `read_evidence` 精确读取原始证据切片；
- `tool_schema` 按需查询工具 schema；
- prompt 中使用 token 估算、context folding 和 evidence handle；
- 重复 action 抑制、no-yield tracking、stagnation warning；
- SQLite schema v4 记录 model-call 和 tool-yield 指标。

详见：

- [`docs/PROJECT_HISTORY.md`](docs/PROJECT_HISTORY.md)
- [`docs/README.md`](docs/README.md)
