# AGENTS.md — Cobble 开发与运行期约定

本文件规定**目录归属、运行期产物写入位置、禁止提交清单、工具链约定和构建门禁**。
架构与产品边界不在本文件重复，见 [`docs/README.md`](docs/README.md) 的权威顺序
（基线为 `docs/ARCHITECTURE_REALIGNMENT.md` 与 ADR-0029）。

新增目录、依赖、工具或脚本前，先读 §3、§6、§9。

---

## 1. 架构边界（不可违反）

| 层 | 位置 | 职责 | 不得做的事 |
|---|---|---|---|
| **Cobble core** | `cmd/cobble/`、`internal/` | 执行与事实源：模型网关、预算与审计、轮次状态机、ToolBroker、证据、grounding、提交、原生 SQLite | — |
| Python worker | `worker/` | 单次工具执行的 one-shot 进程 | 不持有跨轮状态、不直连比赛平台、不写库 |
| control-plane | `control-plane/` | 工作台 BFF / HTTP API（FastAPI） | 不得成为独立的任务、工具、证据或用量权威（ADR-0029） |
| frontend | `frontend/` | 工作台 UI（React/Vite） | 不得自行合成业务事实，只能读 API |
| CI | `.github/workflows/` | GitHub Actions 门禁（Go/worker/control-plane/frontend/合规；Playwright 需 self-hosted runner 变量） | 不得在 CI 中内嵌生产凭据或运行真实外部目标；远端 CI 未运行不得声称通过 |
| Agent Runtime（阶段 1–5 + Tier 1 收口补强，ADR-0034/0035/0036/0037/0038/0039） | `internal/agent/`、`internal/blackboard/agent*.go`、`internal/platform/` | core 内原生 Agent（in-process norma v0.4.3）+ ToolBroker 统一执行 + 会话/事件/证据/审批/审计 + CTF 研究协议/四角色/委派树/共享预算/outcome（schema v18）+ 工具生态（worker 22/流量/自定义/技能/MCP/浏览器/PTY/设备适配）、安全治理与 Tier 1.5 管理面（schema v19）+ 角色提示词版本/可见性、受治理 Workspace 文件 API、core-owned 题库（schema v20）+ 模型 profile/池/熔断/重试/限流/健康/用量/思考/前缀/Flash、`/btw`、会话置顶删除、提示词变量、CTFd 取题/导出、自动 ZIP、Traffic FTS5、MCP 池、代理流式（schema v21）+ 收口补强：core Frida 会话统一（`phase6_frida.go`，真实设备 pending）、共享 LLM 裁判 prompt/真实评估、`platform_acceptance` 宿主回执 + `accepted` 严格校验、浏览器 CDP 网络拦截/录制 + core loopback token bridge、v2 归档与安全恢复、旧 BFF sessions/turns/harness/DSH 诊断/agent_turns 写读 HTTP 移除（只留旧任务/报告所需只读兼容） | 不得绕过 ToolBroker；不得两套写者；不得把 DSH 作为新对话内核；研究记忆 `.research/` 只由 core 写入；模型 profile/健康/用量/归档/题库/工作区事实不得写入 BFF 形成第二权威；密钥不得明文落库/日志/事件；旧 BFF 写面不得写入 core 事实；accepted 不得由模型伪造/自动提交；CDP bridge 仅 loopback+per-session token 且不暴露给 BFF/外部 |
| BFF 安全域（阶段 4，ADR-0037） | `control-plane/src/cobble/auth/`、`control-plane/src/cobble/storage/auth.py`、`control-plane/src/cobble/api/routers/auth.py`、`control-plane/migrations/0032_auth.sql` | 本地账号/加盐 scrypt 密码、服务端可撤销不透明会话 Cookie、CSRF/Origin、登录限速、可选 Basic Auth 网关、条款/许可只读 API；仅门禁 BFF 自身 API 与 core 同源代理 | 不得成为 Agent/工具/证据/权限事实权威；不得写 core 事实；`COBBLE_AUTH_DISABLED=1` 仅显式测试/开发；core 仍只绑本机/受信网络；不得引入 JWT 不可撤销/CORS 通配等缺陷 |
| harness + DSH | `harness/`、`control-plane/src/cobble/harness/` | 可选的模型 / Agent 运行时适配层（仅旧路径兼容/诊断） | 不得成为独立执行内核、任务事实源或工具旁路；新对话不依赖 DSH |
| DSH Session 镜像 | `control-plane/src/cobble/harness/` | 只读镜像 DSH 会话事件 | 不得回写 core 事实 |

判据：**同一事实只允许有一个写入者。** 若 Web、control-plane 或 DSH 与 core 冲突，以 core 为准。

---

## 2. 目录归属表

| 目录 / 文件 | 类别 | 入库 | 说明 |
|---|---|---|---|
| `cmd/`、`internal/` | 源码 | 是 | Go core |
| `worker/` | 源码 | 是 | Python worker（`worker/handlers/`、`worker/runtime/`） |
| `control-plane/src/` | 源码 | 是 | 控制面实现 |
| `control-plane/config/`、`migrations/`、`prompts/` | 配置 | 是 | **相对路径按 `control-plane/config/` 解析**，不是仓库根 |
| `control-plane/tests/` | 测试 | 是 | 控制面 pytest |
| `frontend/src/`、`public/` 等 | 源码 | 是 | 工作台前端 |
| `harness/{patches,plugins,profiles,scripts}/` | 配置/脚本 | 是 | DSH 适配资产 |
| `skills/` | 数据 | 是 | 技能卡片与参考资料（`skills/manifest.json` 为索引）；阶段 3 起同时包含 `skills/<name>/SKILL.md` 技能包（frontmatter/scripts/references/assets），由 core API 管理 |
| `tools/{manifest.json,env.sh,wrappers,cobble-toolcheck,toolcheck.json}` | 源码/配置 | 是 | 离线工具链定义 |
| `scripts/` | 脚本 | 是 | 模拟平台、验收、打包、运维 |
| `testing/` | 源码 | 是 | 模拟比赛平台 `testing.mockplatform`（**是被测对象，不是测试集合**） |
| `deploy/` | 配置 | 是 | native / systemd / Docker |
| `profiles/` | 配置 | 是 | 打包 profile 定义 |
| `benchmarks/` | 数据 | 是 | harness 基准与 `agent/` 合成 CTF 基准（`cases.json`/本地 fixture/`run_bench.py`，fake/real 模式；不访问外部目标） |
| `var/` | 运行期/临时 | 否 | 运行期与临时产物唯一根（`.gitignore` 已忽略）；子目录见 §3 与 §7；不得作为产品文档引用来源 |
| `docs/` | 文档 | 是 | 仅存需入库的产品/架构/ADR/合规/开发文档、阶段提示词、阶段报告与最终状态/复核；`docs/README.md` 为索引，`docs/decisions/` 为 ADR，`docs/migration/` 为一次性迁移记录；临时分析/截图/日志/草稿/第三方素材不入 `docs/`（见 §7） |
| `LICENSE`、`NOTICE`、`docs/licensing/`、`docs/legal/` | 合规/法律 | 是 | AGPL-3.0、来源与复用记录、品牌规则、使用条款（`TERMS_OF_USE.md` 工程定稿；所有者决定本轮 RC2 不要求法务签核，见 `TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`，不构成法务批准/法律意见；草案留档）；修改后跑 `scripts/check_licenses.sh` |
| `start.sh`、`tools-install.sh` | 脚本 | 是 | 启动入口 / 工具链重建 |
| `go.mod`、`go.sum`、`vendor/` | 依赖 | 是 | 离线构建（`GOFLAGS=-mod=vendor`、`GOPROXY=off`） |
| 根 `pyproject.toml` | 配置 | 是 | **`cobble-worker`** 构建期依赖，与 `control-plane/pyproject.toml` 是两个独立的 Python 项目 |

### 同名不同层（易误读）

| 名称 | 含义 A | 含义 B |
|---|---|---|
| `worker/` | Python one-shot worker | `internal/worker/` = Go worker executor |
| `skills/` | 技能知识包与卡片 | `internal/skills/` = Go 加载器 |
| `pyproject.toml` | 根：`cobble-worker` 构建期依赖 | `control-plane/pyproject.toml`：控制面（Python ≥3.14） |
| `control-plane/` | 工作台 BFF | `harness/` = DSH 适配资产 |

### 测试分布（5 处，职责不同）

| 位置 | 类型 | 运行方式 |
|---|---|---|
| `internal/**/*_test.go`、`cmd/**` | Go 单元测试 | `tools/bin/go test -count=1 ./...` |
| `control-plane/tests/` | 控制面 pytest | `cd control-plane && .venv/bin/python -m pytest -q` |
| `worker/tests/` | worker pytest | 由 `scripts/package_release.sh` 在发布包内运行 |
| `scripts/m{0,3,4,5,6}*_test.sh` | 里程碑端到端验收 | 直接执行，如 `scripts/m0_test.sh` |
| `testing/` | 模拟比赛平台 | 不是测试集合，被上述脚本调用 |

---

## 3. 运行期产物写入规则

**`var/` 是唯一运行期根。** 产物只允许写入下表位置：

| 位置 | 内容 | 归属 |
|---|---|---|
| `var/data/` | `cobble.db`、`state.json`、`sessions/<id>/`（Agent 工作区/上传/产物/证据/transcript/`.research/` 研究记忆与实验目录）、`archives/`（自动/显式 ZIP）、`workspace/`、`library/`、`logs/`、`selfheal/`、`model-calls/`、`*<challenge_id>/`（题目附件） | core |
| `var/cache/` | `go-build/`（GOCACHE）、`gopath/`（GOPATH/GOMODCACHE） | 工具链 |
| `var/dsh-home/` | DSH 运行时主目录 | harness |
| `var/analysis/` | 只读复核、调研草稿、临时分析（含 Agent 只读评审输出；可重建，不作为产品文档引用） | 分析/复核 |
| `var/ref/` | 只读上游参考 checkout（如 `prtseek/`、`norma/`；可重建，不入库） | 参考 |
| `var/evidence/` | `screenshots/`、`frontend/`（Playwright/门禁日志）、`gates/`（门禁日志）、`agent-benchmark/`（基准结果）、`archive-verify/`（归档验证）、`prtseek-reference/`（内部参考 NOTE，不入库） | 运行证据 |
| `var/scenarios/` | 模拟场景输入（与 `var/sim/<同名>` 的产物配对） | 模拟 |
| `var/sim/` | 模拟运行 scratch 与报告 | 模拟 |
| `var/runs/` | 整轮运行快照（`.tar.gz`） | 归档 |
| `var/archive/` | 历史归档（`.tar.gz` 与 `docs/<yyyy-mm>/` 归档文档） | 归档 |
| `var/backup/` | 迁移与回滚快照 | 运维 |
| `control-plane/data/` | 控制面数据（`cobble.sqlite3`，旧库 `cairnre.sqlite3` 回退并 WARN；`artifacts/`；阶段 4 起另有认证表/会话表） | control-plane |
| `var/data/sessions/<id>/{workspace,uploads,artifacts}`、`var/data/workspace/`、`var/data/library/<id>/files/` | 会话/全局工作区与题库材料（core 受治理文件 API 根；DB/traffic/secrets 等不在这些根内） | core |
| `bin/`、`frontend/dist/` | 构建产物 | 构建 |
| `*node_modules/`、`control-plane/.venv/` | 本地依赖 | 依赖 |
| `tools/{python,rootfs,opt,static-cli,downloads,.build,logs,run}/` | 工具链内容与缓存 | 工具链 |

规则：

1. **禁止在仓库根新增运行期目录**，也禁止在仓库根散落日志、截图、凭据、数据库、临时文件或工具留痕（如 `route-audit*.md`）；工具留痕落 `var/analysis/` 或 `var/evidence/`。
2. 新增任何顶层目录或忽略规则时，**必须同步三处**：`.gitignore`、本文件 §2/§3、`docs/README.md`。
3. 临时文件用 `mktemp`（`/tmp`）；需要保留供复核的分析/证据分别落 `var/analysis/` / `var/evidence/`，不要落在仓库根或 `docs/`。
4. 归档遵循：小体积可复用内容（截图、场景、旧文档）直接落位；大件（整轮快照、历史仓库快照）先 `tar.gz` 到 `var/{runs,archive}/` 再删除原目录；**删除前必须 `gzip -t` 校验并比对条目数**。清理 `docs/` 根下的旧状态/旧计划/旧发布说明时，先移到 `var/archive/docs/<yyyy-mm>/`，再在 `docs/migration/<yyyy-mm-topic>/README.md` 留一次记录（见 §7）。
5. 脚本内不要用 `path` 作为变量名（zsh 中 `path` 绑定 `PATH`），也不要用 `status`（zsh 只读）。

---

## 4. 禁止提交清单

以下路径一律不入库（`.gitignore` 已覆盖），提交前用 `git status --porcelain` 核对：

| 路径 | 原因 | 重建方式 |
|---|---|---|
| `bin/`、`dist/`、`frontend/dist/` | 构建产物 | `./start.sh build`、`cd frontend && pnpm run build` |
| `var/` | 运行期状态与归档 | 运行 `start.sh` 时自动创建 |
| `control-plane/data/` | 控制面数据库与 artifacts | 运行时创建 |
| `data/` | 历史运行期根（兼容保留） | — |
| `*.db`、`*.db-wal`、`*.db-shm`、`state.json` | 状态存储 | 运行时创建 |
| `*.log` | 日志 | 运行时创建 |
| `cobble.env`、`.env`、`cookies.json` | 本机配置与凭据 | 由 `deploy/cobble.env.example` 生成 |
| `node_modules/`、`.venv/` | 本地依赖 | `CI=true pnpm install --frozen-lockfile`；`uv sync` |
| `tools/{python,rootfs,opt,static-cli}/` | 大体积运行时包，随发布包单独分发 | `./tools-install.sh` |
| `tools/{downloads,.build,logs,run/}` | 工具链缓存与生成状态 | `./tools-install.sh` 重建 |
| `scripts/fixtures/` | 本地测试夹具（题目附件） | 从比赛平台重新下载 |
| `route-audit*.md` 等工具自动留痕 | 自动生成的运行记录，不是产品文档 | 写入 `var/analysis/` 或 `var/evidence/`；已在 `var/archive/` 的保留 |
| `docs/` 中的临时分析/截图/日志/草稿/第三方参考素材 | 非产品文档 | 移到 `var/analysis/` 或 `var/evidence/`；不要提交 |
| `__pycache__/`、`*.pyc` | 字节码 | — |

---

## 5. 工具链与 shell 约定

### 5.1 只用离线工具链

- 取证、分析、编译、测试一律用 `tools/bin/*`，并通过 `source tools/env.sh` 获得环境。
- 不要用宿主同名工具代替：宿主与 pack 版本不一致会得出错误结论。

### 5.2 包装器只有一个实现

- `tools/wrappers/cobble-dispatch` 是**所有工具名的唯一实现**；`tools/bin/*` 是与它**同一 inode 的硬链接**
  （另有 `cobble-toolcheck`、`ghidra-headless-capped` 同样为硬链接，共 60 个条目）。
- **必须用硬链接，不能用符号链接**：dispatcher 依据 `${0##*/}` 分派，而 `start.sh` 会用 `realpath -m`
  规范化工具路径。符号链接会被解析成 `tools/wrappers/cobble-dispatch`，工具名丢失，构建直接
  报 `unknown Cobble command`（exit 127）。硬链接保留 `$0` 且能通过规范化，同时仍共享一份实现。
- **禁止直接修改 `tools/bin/*`**（重装即丢失），改动一律落在 `tools/wrappers/`。
- `tools-install.sh` 的 `install_wrappers()` 负责生成链接；链接名单与 `tools/bin` 必须保持一致。
  **只链接** dispatcher 显式处理的名字 + `opt/static-cli/bin` 中的实体二进制；
  `opt/static-cli/applets` 中的 applet-only 名字（`grep`/`sed`/`awk`/`find`/`ps` 等）**不链接**，
  否则会遮蔽 applet 实体路径，使 `command -v`、`file` 和基于 readlink 的工具报出脚本而非静态二进制。

### 5.3 迁移不变量（2026-11-28，禁止撤销）

1. **禁止全局导出 `LD_LIBRARY_PATH`**。宿主程序必须继续使用宿主 glibc/OpenSSL；rootfs 程序通过
   `cobble_rootfs_exec()`（rootfs loader）启动。
2. **禁止全局导出 `MAGIC`**：只允许在 `file` 调用内生效，否则会破坏 python-magic 使用的宿主 libmagic。
3. **禁止全局导出 `PERL5LIB`**：rootfs 模块为 perl 5.34，宿主 perl 为 5.40；只在 `exiftool` 内生效。
4. `tshark` 必须走 `cobble_rootfs_exec_isolated()`（mount namespace 隔离数据文件），否则每个参数都会触发
   `DISSECTOR_ASSERT_NOT_REACHED`。
5. `r2`/`rabin2`/`radare2` 必须带上 `$COBBLE_RADARE2_LIB`，否则静默加载宿主 6.0.5 而非 pack 的 6.2.4。
6. `binwalk` 必须用 rootfs `python3.10` 运行（其代码 import 了 Python 3.12 已移除的 `imp`）。

### 5.4 bash / zsh 双兼容

- shebang 统一 `#!/usr/bin/env bash`；**正文必须同时能被 bash 与 zsh 执行**（本机登录 shell 为 zsh）。
- 脚本自身定位用双 shell 模板（不可用 `${BASH_SOURCE[0]}` 单独判断）：

```sh
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_self="${BASH_SOURCE[0]}"
else
  _cobble_self="$0"
fi
```

- zsh 陷阱：`path` 是绑定 `PATH` 的特殊参数；`status` 只读；`${!var}` 间接展开不被支持；
  没有 `mapfile`；`set -E` 是 bash 专有；`[ $# -lt 1 ]` 优于 `[ $# -lt 1 ] && ...`（`set -e` 下 `&&` 失败会退出）。
- 用 `head` 截断长输出的命令会因 SIGPIPE 出现误导性退出码；判断退出码时重定向到文件。

---

## 6. 构建与验收门禁

改动后至少通过下表中的**基础门禁**；涉及工具链、打包、shell 兼容性时追加对应项。

| # | 命令 | 期望 |
|---|---|---|
| 1 | `bash -n <改动的脚本>` / `zsh -n <改动的脚本>` | 无输出 |
| 2 | `./start.sh build`（bash 与 zsh 各一次） | exit 0，产出 `bin/cobble` |
| 3 | `./start.sh status` | exit 0；bash 与 zsh 输出一致 |
| 4 | `tools/bin/go vet ./...` | exit 0 |
| 5 | `tools/bin/go test -count=1 ./...` | 全部包 ok |
| 6 | `tools/bin/python -m compileall -q worker` | exit 0 |
| 7 | `cd control-plane && .venv/bin/python -m pytest -q` | 全部通过 |
| 8 | `tools/cobble-toolcheck`（bash 与 zsh 各一次） | `toolcheck: OK`（20 项） |
| 9 | `scripts/m0_test.sh` | `M0_OK` |
| 10 | `scripts/m3_test.sh` / `m4_test.sh` / `m5_test.sh` / `m6_harness_test.sh` | 各自 `M*_OK`；夹具缺失时打印 skip 而非失败 |
| 11 | `cd frontend && pnpm run build` | 产出 `frontend/dist/` |
| 12 | 启动控制面后 `GET /api/v1/health` | `{"status":"ok","service":"cobble"}` |
| 13 | `python3 -m json.tool benchmarks/harness_cases.json` | JSON 合法 |
| 14 | `scripts/mock_e2e.py 18080` + `./start.sh --no-build check` | exit 0，`platform check ok` + `检查通过`（验完关闭 mock） |
| 15 | `./start.sh workbench --no-build`（bash 与 zsh 各一次）后 `curl -s http://127.0.0.1:8765/`，再 `./start.sh stop` | 页面 `HTTP=200`（控制面托管 `frontend/dist`）；`stop` 后端口释放且无残留 PID 文件 |
| 16 | `bash scripts/check_licenses.sh` / `zsh scripts/check_licenses.sh` | `license gate: OK`（AGPL/NOTICE/来源/依赖清单/品牌隔离） |
| 17 | `bash scripts/check_i18n.sh` | `i18n gate: OK`（前端中文只在 i18n 目录） |
| 18 | `bash scripts/ci_gate.sh` | `CI_GATE_OK`（本地全量；`COBBLE_CI_PLAYWRIGHT=1` 需 Chromium） |
| 19 | `python3 benchmarks/agent/run_bench.py --mode fake` | exit 0；报告中 fake 正向解出、负对照 false completion 被识别（不访问外部目标；真实模型需凭据） |

注意：`cd frontend` 后 `pnpm` 依 `packageManager` 解析为 11.6.0；在 `frontend/` 之外调用裸 `pnpm` 会落到
10.33.0 legacy，`pnpm install` 需 `CI=true pnpm install --frozen-lockfile`。

---

## 7. 文档规则与 Agent 工作目录约定

**`docs/` 只存需要入库的文档；`var/` 是运行期/临时产物唯一根（已忽略）；仓库根不放临时文件或工具留痕。**
新增、删除或归档文档后，必须同步 `docs/README.md` 索引。

### 7.1 落点速查

| 内容 | 落点 | 入库 |
|---|---|---|
| 产品/架构/ADR/合规/开发文档（`ARCHITECTURE_REALIGNMENT.md`、`decisions/`、`legal/`、`licensing/`、`WORKBENCH_*`、`PLATFORM_CONTRACT.md` 等） | `docs/` | 是 |
| 阶段提示词、阶段报告、最终状态与复核 | `docs/prtseek-replication/prompts/`、`docs/prtseek-replication/status/` 及 `docs/` 根下对应报告 | 是 |
| 一次性迁移记录 | `docs/migration/<yyyy-mm-topic>/`（登记到 `docs/README.md`） | 是 |
| 只读复核、调研草稿、临时分析 | `var/analysis/` | 否 |
| 截图、Playwright、门禁日志、基准结果、归档验证 | `var/evidence/`（`screenshots/`、`frontend/`、`gates/`、`agent-benchmark/`、`archive-verify/` 等） | 否 |
| 运行期状态、缓存、备份、归档 | `var/{data,cache,dsh-home,sim,scenarios,runs,backup,archive}/`（见 §3） | 否 |
| 工具自动留痕（如 `route-audit*.md`） | `var/analysis/` 或 `var/evidence/` | 否 |

### 7.2 规则

- **`docs/`**：只放需入库的产品/架构/ADR/合规/开发文档、阶段提示词、阶段报告与最终状态/复核；不得放临时分析、截图、日志、草稿、第三方参考素材。新增、删除或归档后同步 `docs/README.md`。已经结束且不再指导实现的旧状态、重复发布说明、旧计划不保留在 `docs/` 根下；有历史价值者归档到 `var/archive/docs/<yyyy-mm>/`，并在 `docs/migration/<yyyy-mm-topic>/README.md` 留一次迁移记录（现行阶段的 `status/phase-*`、最终复核与发布说明保留在 `docs/`）。
- **`var/`**：运行期/临时产物唯一根，被 `.gitignore` 忽略；按 §3 与上表落位，支持后续清理/归档。不得把 `var/` 下的分析、草稿、证据或参考 checkout 引用为产品文档；产品文档必须落在 `docs/`。
- **其他**：禁止在仓库根新增运行期目录、临时文件或工具留痕；提示词/阶段报告落 `docs/`；一次性迁移记录放 `docs/migration/`；清理无用文档并把删除/移动/引用修正记入迁移记录。提交前用 `git status --porcelain` 核对 tracked/untracked 与秘密，不提交 `cobble.env`、`.env`、`var/`、`dist/`、`node_modules/`、`.venv/` 等（完整清单见 §4）。
- 文档索引与权威顺序见 `docs/README.md`；架构级决策走 `docs/decisions/` 的 ADR；已接受的 ADR 不改写，用新 ADR 取代。
- **实现状态与目标状态必须分别标注**，不得把过渡实现写成产品终态。
- 文档中出现的历史绝对路径（如 `/home/xue/...`）属于当时的记录，不要照抄进新文档或代码。

---

## 8. 已知陷阱与待办

| 项 | 现状 | 处理 |
|---|---|---|
| **P0：`cobble run` 无法启动（已修复，2026-11-28）** | 原缺陷：`profiles/*.yaml` 的 `tools` 是能力命名空间（`case`/`reverse`/`network`/`evidence`…），而 `manifest.Filter` 按**工具名**（`file`/`tshark`/`rabin2`…）匹配，交集恒为空 → `profile exposes no tools`。`dd160c3` 引入时即如此，导致 `m4`/`m5` 从未通过 | **已按"namespace→工具名映射"方案修复**：`tools/manifest.json` 每个工具新增 `namespace` 字段（22 工具，取值见下），`Filter` 改按 `Tool.Namespace` 展开并**返回未匹配命名空间**；`cobble profile-check` + `start.sh check` 预检；回归测试 `internal/profiles/profile_wiring_test.go`。**profile 语义未改**（仍表达能力命名空间） |
| 命名空间契约（不可回退） | `profiles` 的 `tools` 是**能力命名空间**（`control-plane/src/cobble/tools/contracts.py` 的 `ToolName` 枚举，`internal/profiles/profile.go:Namespaces()` 为权威），`tools/manifest.json` 的 `namespace` 是**该工具所属能力**，二者必须同一词表；`Filter` **只按 `Namespace` 匹配，绝不按 `Name`** | 新增工具必须补 `namespace`（`LoadManifest` 会拒绝缺失）；新增命名空间须同时改 `allowedTools`/`Namespaces()` 与 manifest。无 worker 工具的命名空间（`device`/`frida`/`shell`/`subagent`）在 `full` 中只产生 WARN，不得静默吞掉 |
| selfheal 快速失败（2026-11-28） | 子进程**未写心跳即退出**且发生在 `COBBLE_SELFHEAL_STARTUP_GRACE`（默认 5s）内 → 判为 `startup_failure`，打印子进程日志尾部并立即终止，不再退避重启；同签名连续 `COBBLE_SELFHEAL_SIGNATURE_REPEAT_LIMIT`（默认 3）次 → 终止。`COBBLE_SELFHEAL_FAIL_FAST=0` 可回退旧行为 | 旧行为会把一条 0.1 秒的配置错误拖成 62 秒崩溃循环，最后只报 `incident budget exhausted`；**不要把这两条改回"重试到预算耗尽"** |
| 发布包验证（阶段 5 修复） | `scripts/package_release.sh` 需包含 `profiles/`；`tools/cobble-toolcheck` 现在同时支持 `tools/` 与 `tools/bin/` 根解析；Ghidra headless 将 XDG 配置/缓存写入临时项目目录以适配只读 HOME | 不要回退这些修复，否则发布包解包/工具检查会失败 |
| 题目附件不入库 | `scripts/fixtures/`、`var/data/<challenge_id>/` 均被忽略 | 相关验收脚本与 benchmark 必须显式 skip，缺失时打印原因 |
| `m6_harness_test.sh` 的 Modbus 用例 | 原夹具 `task/…/02.pcapng` 已随迁移归档 | 找到候选才执行，否则 `pcap fixture not present; skipped` |
| `deploy/ghidra-headless-capped` | 与 `scripts/ghidra-headless-capped` 逻辑相同但面向镜像（`GHIDRA_INSTALL_DIR`，默认 `/opt/ghidra`） | 刻意保留两份；`tools/wrappers/ghidra-headless-capped` 已委派给 `scripts/` 版 |
| `tshark` 在 `unshare -rm` 下以 userns root 运行 | stderr 有 `Running as user "root" …` 提示 | 外观问题，可忽略 |
| `harness` extra | 已安装（`uv sync --extra harness`，2026-11-28）；未装时 `tests/test_{agent_turns,dsh_runtime,harness_api}.py` 会在收集阶段报 `ModuleNotFoundError: deepseek_harness` | 重装环境后补跑 `uv sync --extra harness` |
| 两套 Python 版本 | `tools/python` 为 3.12.15；控制面 venv 为 3.14.2 | 两者互不替代，勿混用 |
| `task/` 旧运行期根 | 已归档到 `var/{runs,archive}/` 并删除 | **禁止重建**；`package_release.sh` 仍会拒绝含 `task/` 的归档 |
| `.cobble-work` 过程目录 | 已删除，保留项移入 `docs/migration/`、`var/backup/` | 不要在工作区重建过程目录 |

---

## 9. 变更流程

1. 改动前确认落点（§2）：源码、配置还是运行期产物。
2. 若新增目录/依赖/工具：同步 `.gitignore`、本文件、`docs/README.md`。
3. 实现改动。
4. 跑 §6 的对应门禁；工具链或脚本改动追加 `tools/cobble-toolcheck`（bash + zsh）。
5. `git status --porcelain` 核对，确认没有运行期产物、凭据或归档进入暂存区。
6. 更新文档（§7）并同步 `docs/README.md`；一次性记录放 `docs/migration/`，临时分析/证据只落 `var/`。
