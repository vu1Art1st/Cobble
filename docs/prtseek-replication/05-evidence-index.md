# 05 · 证据索引与复现口径

> 本文件记录拆解/对照所用的基线、统计口径、核心证据入口与待验证项，供复核与后续迭代。所有结论以 2026-12-20 的本地快照为准。

## 1. 基线与版本

| 对象 | 基线 | 证据 |
|---|---|---|
| prtseek | commit `5871f19acb6a7a29b98c03dc81fbfaefc58f517c`（2026-12-12），`VERSION=prtseek-v2.1.0` | `var/ref/prtseek`；`git log -1` |
| prtseek 依赖 `norma` | `github.com/Autumn-27/norma v0.4.3`，commit `320ae32989da97dd91469bb89164cbfe87d83d5d` | `var/ref/prtseek/go.mod`；`var/ref/norma` |
| Cobble | branch `codex/frontend-phase5`，HEAD `f2c1e3d`（`feat(frontend): close phase 5 frontend items`）；工作树基线仅 `route-audit.md` 未跟踪（该文件已于 2026-12 清理归档，见 `docs/migration/2026-12-docs-cleanup/README.md`） | `git log -1`、`git status --porcelain` |
| 对照时间 | 2026-12-20（Asia/Shanghai） | 本会话 |

> 说明：`var/ref/prtseek`、`var/ref/norma`、`var/analysis/*.md` 均位于被 `.gitignore` 忽略的 `var/` 下，是可重建的本地参考与原始草稿，不属于提交物。

## 2. 规模与结构统计（只读命令口径）

### 2.1 prtseek（v2.1.0）

| 指标 | 数值 | 口径 |
|---|---:|---|
| 非测试 Go | 83,385 行 / 244 文件 | `find . -name '*.go' ! -name '*_test.go'` |
| 测试 Go | 45,107 行 / 230 文件 / 1,017 个 `func Test*` | `wc -l`；`grep '^func Test'` |
| Go 总量 | 128,492 行 | 上述两者之和 |
| 前端源码 | 17,081 行 TS/TSX（不含 mock）+ 6,931 行 mock，合计 `web/src` 124 文件约 20k 行 | `wc -l` |
| HTTP 路由 | 295 条字面量 method+path 注册（另有 finding traffic 7 条动态、side questions 12 条动态） | `grep 'HandleFunc' server/*.go`；平台草稿 §13 |
| 主 SQLite 表 | 60（schema.sql）+ 9（运行期建表）= 69 | `db/schema.sql`；`grep 'CREATE TABLE IF NOT EXISTS'` |
| 独立流量库 | `traffic/_index/index.sqlite` 3 表 + FTS5 | 平台草稿 §6；`traffic/traffic.go` |
| 活跃 CTF 角色 | 4（`triage`/`command`/`solver`/`writeup`） | `server/agent_workflows.go:12-19,47-89`；`server/server_mgmt.go:221-248` |
| 前端页面路由 | 10 个页面 + `/` 重定向 + 404；侧边栏 8 项 | `web/src/app/**/page.tsx`；`sidebar-items.ts` |
| 技能 | 3 个目录（`api-recon`、`playwright-cli`、`scopesentry`），含 `SKILL.md`/references/scripts 共 21 文件 | `var/ref/prtseek/skills/` |
| 运行时 | 单 Go 二进制（`-tags embedui` 内嵌静态前端）+ MITM 代理 + SQLite | `Dockerfile`、`server/webui_embed.go`、`cmd/prtseek/main.go` |
| 构建 | Go 1.26.10；Next 16.2.9 / React 19.2.7 / Tailwind 4.1.5 | `go.mod`、`web/package.json` |

### 2.2 Cobble（HEAD f2c1e3d）

| 指标 | 数值 | 口径 |
|---|---:|---|
| Go core 非测试 | 19,881 行；测试 7,695 行 / 36 文件 / 239 个 `func Test*` | `cmd/` + `internal/` |
| Python worker | 1,560 行（非测试）；15 个 unittest | `worker/` |
| control-plane | 37,351 行；58 个测试文件 / 13,621 行 / ≥313 个顶层 `def test_` | `control-plane/src`、`control-plane/tests` |
| 前端 | 8,641 行；12 个测试文件（约 65 个用例）+ 6 份 Playwright 脚本 | `frontend/src`、`frontend/` |
| 工具链 | `tools/manifest.json` 22 工具 / 5 个有工具 namespace（case 8、reverse 7、network 3、evidence 3、web 1） | `tools/manifest.json` |
| profiles | 3（contest/mini/full），文件后缀 `.yaml` 实为 JSON；full 声明的 `device/frida/shell/subagent` 无 core 工具 | `profiles/*.yaml`、`internal/profiles/profile.go` |
| 技能 | 51 张卡片（合计 40,867 B）+ 712 个 references 文件；运行期只注入标题/标签 | `skills/`、`internal/skills/skills.go` |
| 持久化 | Go core 原生 SQLite v16（32 表）；BFF 独立 SQLite；DSH 另有 session 文件 | `internal/blackboard/*`、`control-plane/data` |
| 工作台 API | 12 个 hash 路由（overview/conversations/tasks/challenges/graph/reports/evidence/tools/models/mcp/agents/settings）；FastAPI 142 个路由装饰器 | `frontend/src/App.tsx:24`、`control-plane/src/cobble/api/routers` |
| 运行时 | `./bin/cobble` CLI（run/selfheal/wb-*）+ FastAPI `:8765` + 静态前端；DSH 可选（`harness.enabled=false` 默认） | `start.sh`、`control-plane/config/app.yaml` |
| 构建 | Go 1.26.0；Vite 6 / React 18.3 / Tailwind 4；control-plane Python ≥3.14；工具链 Python 3.12 | `go.mod`、`frontend/package.json`、`control-plane/pyproject.toml` |

### 2.3 复现统计的命令

```bash
# prtseek
cd var/ref/prtseek
find . -path ./.git -prune -o -name '*.go' ! -name '*_test.go' -print | xargs wc -l | tail -1
find . -name '*_test.go' | wc -l
grep -rhoE '^func Test[A-Za-z0-9_]+' --include='*_test.go' . | wc -l
find web/src -type f \( -name '*.ts' -o -name '*.tsx' \) ! -path '*/lib/mock/*' -print0 | xargs -0 wc -l | tail -1
grep -rhoE 'HandleFunc\("[A-Z]+ /api/' server/*.go | wc -l
grep -cE '^CREATE TABLE' db/schema.sql

# Cobble
cd /home/kali/Desktop/Cobble
find cmd internal -name '*.go' ! -name '*_test.go' -print0 | xargs -0 wc -l | tail -1
find cmd internal -name '*_test.go' -print0 | xargs -0 wc -l | tail -1
find control-plane/src -name '*.py' -print0 | xargs -0 wc -l | tail -1
find control-plane/tests -name '*.py' -print0 | xargs -0 wc -l | tail -1
find frontend/src -type f -print0 | xargs -0 wc -l | tail -1
```

## 3. prtseek 关键证据入口

| 主题 | 文件 / 行 |
|---|---|
| README 战绩/定位/角色/研究协议摘要 | `var/ref/prtseek/README.md:7,11-17,72-82` |
| 排名截图 | `var/ref/prtseek/docs/images/hhb-2026-ranking.jpg`（2026-07-25，排名 1，攻克 11，得分 5481） |
| 四角色与 4h/30min 默认预算 | `var/ref/prtseek/server/agent_workflows.go:12-106` |
| CTF 消息处理/中断/并发/运行入口 | `var/ref/prtseek/server/conversations.go:473-568,573-608,635-790` |
| 派发树/预算/容量/深度/wait/cancel/子任务收尾 | `var/ref/prtseek/server/ctf_execution.go:20-35,81-145,147-254,256-491` |
| 研究控制器/续研/停滞/证据门禁/状态工具 | `var/ref/prtseek/agent/ctf_research.go:25-128,132-252,254-336,338-403,405-495` |
| 研究记忆/证据哈希/脱敏/容量限制 | `var/ref/prtseek/agent/research_memory.go:29-37,346-430,513-774,785-934,1044-1123` |
| 停滞复核/失败重试/实验隔离 | `var/ref/prtseek/agent/research_runtime.go:187-360`；`agent/research_progress.go:24-110` |
| report_outcome 校验与验证等级 | `var/ref/prtseek/server/ctf_outcome.go:19-322` |
| 角色 prompt 与固定方法卡 | `var/ref/prtseek/agent/ctf.go:3-45`；`agent/chat.go:125-138` |
| 前缀稳定 Now/NowTurn | `var/ref/prtseek/agent/prompt.go:19-70`；`agent/prompt_prefix_test.go` |
| 工具装配（base/host/skills/MCP/deferred） | `var/ref/prtseek/agent/chat.go:163-303`；`server/assembly.go:26-202,245-368` |
| 守卫/拦截/审批/模型裁判/脚本快照 | `var/ref/prtseek/guard/guard.go:48-197`；`intercept/intercept.go:135-705`；`intercept/prompt.go:10-205` |
| 自定义工具（command/script/http/shell） | `var/ref/prtseek/server/customtool.go:27-120,304-556` |
| 技能加载/元工具/MCP 门控/可见性/使用 | `var/ref/prtseek/server/assembly.go:34-147`；`server/server_mgmt.go:1020-1780`；`skills/*/SKILL.md` |
| 流量代理/索引/FTS/blob/证据快照 | `var/ref/prtseek/traffic/traffic.go:40-135,436-630,1897-2120`；`evidence/store.go`；`db/finding_traffic.go` |
| LLM profiles/池/熔断/重试/用量 | `var/ref/prtseek/db/config.go`；`llmpool/`；`server/task_llm.go`；`agent/provider.go`；`llmrec/` |
| 认证/初始化/Basic Auth | `var/ref/prtseek/server/auth.go`；`server/basic_auth.go` |
| 工作区/附件/会话文件/归档 | `var/ref/prtseek/server/workspace.go`；`server/chatupload.go`；`server/ctf_overview.go:103-260`；`server/conversation_archive.go` |
| 调度/通知/任务归档 | `var/ref/prtseek/server/scheduler.go`；`server/notifier.go`；`notify/`；`server/task_archives.go` |
| 前端路由/侧栏/主题/登录/差异 | `var/ref/prtseek/web/src/app/**`；`navigation/sidebar/sidebar-items.ts:41-55`；`styles/prtsseek.css:3-84`；`app/(auth)/login/page.tsx:139-297`；`var/analysis/prtseek-web.md`（1110 行，含 AC-01..AC-63） |
| 依赖 SDK 内核 | `var/ref/norma/agentcore`、`harness`、`tool`、`compaction`、`llm`、`hook`、`permission`（详见 `var/analysis/norma-core.md`） |
| 原文登录《使用须知》与合规冲突 | `var/ref/prtseek/web/src/app/(auth)/login/page.tsx:139-297`；`README.md:13-17,68-70` |

## 4. Cobble 关键证据入口

| 主题 | 文件 / 行 |
|---|---|
| 主链路：拉题→bootstrap→plan→intent→worker→grounding→submit | `cmd/cobble/main.go:241-539`；`internal/state/machine.go:115-369`；`internal/state/orchestrator.go:89-417,513-556`；`internal/worker/executor.go` |
| 严格 JSON plan / 无原生 tool-calling | `internal/state/orchestrator.go:513-556`；`internal/gateway/protocol.go`；`internal/gateway/schema.go:45-119` |
| 22 工具/5 namespace/worker 实现 | `tools/manifest.json`；`worker/handlers/run_tool.py:365-795,1050-1144` |
| 资源封印/进程组/输出截断 | `internal/worker/shim.go`；`internal/worker/runner.go:80-110`；`worker/handlers/run_tool.py:302-362,827-840` |
| 证据/FTS/grounding/replay/循环证据/提交 | `internal/worker/executor.go:558-781,881-943`；`internal/grounding/*`；`internal/state/machine.go:988-1181`；`internal/state/flag_verification.go` |
| 技能只注入标题/正文未加载 | `internal/skills/skills.go:69-122`；`internal/state/orchestrator.go:669-677` |
| 预算 soft 限额/Recovery 不可达 | `cmd/cobble/main.go:281-291`；`internal/state/machine.go:747-760,928-955`；`internal/gateway/budget.go:77-194` |
| 交互式 agent 现状：DSH model-only | `harness/patches/cobble-model-only.yml`；`control-plane/src/cobble/settings.py:322-329`；`harness/dsh_runtime.py:458-471` |
| 前端对话仅文本、附件禁用 | `frontend/src/lib/workbench/sessions.ts:23`；`frontend/src/views/workbench/ConversationsView.tsx:203-212,375-387` |
| API 级 orchestrate（未接 UI） | `control-plane/src/cobble/components/agent_orchestrator.py:57-260`；`api/routers/orchestration.py:19-76`；`control-plane/tests/test_agent_turns.py:760-1000` |
| AgentProfile/模型/MCP/工具管理面 | `control-plane/src/cobble/api/routers/configuration.py`；`frontend/src/views/workbench/ConfigurationViews.tsx` |
| 无认证/无登录页 | `control-plane/src/cobble/app.py:470-560`（无 auth 中间件）；`frontend/src/App.tsx:24-25`（无 login 路由） |
| 12 个前端路由与导航 | `frontend/src/App.tsx:24`；`frontend/src/app/WorkbenchShell.tsx:10-22` |
| 设置页仅 retention 可写 | `frontend/src/views/workbench/SettingsView.tsx:9-30` |
| 平台自动拉题/提交/flag ledger | `internal/platform/*`；`frontend/src/views/workbench/ChallengesView.tsx:78-150,202-270` |
| selfheal/审计哈希链/密钥库 | `internal/selfheal/*`；`internal/harness/harness.go:20-160`；`internal/secretstore/*` |
| 测试分布 / e2e skip | `cmd/internal/**/*_test.go`；`control-plane/tests/`；`scripts/m{0,3,4,5,6}_test.sh`；旧 `docs/PHASE5_STATUS.md`（已归档） |
| 文档 vs 实现漂移（14 项） | `var/analysis/cobble-core.md` §8；旧 `docs/PHASE5_STATUS.md:70-73`（已归档） |
| BFF/DSH/图谱现状 | `var/analysis/cobble-workbench.md`（403 行，含 143 路由、单写者实测、DSH/前端逐页、差距矩阵） |

## 5. 证据等级与限制

- 本次拆解/对照为**静态代码阅读 + 只读命令**；未运行 prtseek/Cobble 的构建、服务、真实模型调用与真实比赛平台。
- 标注 `已验证`：有代码/DDL/测试/脚本直接证据；`推断`：由控制流/结构推导；`未验证`：依赖运行期、外部模型、平台或浏览器。
- 规模数字为当前快照的 `wc -l`/`grep` 统计，会随代码变化；行号以基线 commit 为准。
- 文档/CHANGELOG/README 只作为线索；例如 Cobble 旧 `docs/PHASE5_STATUS.md`（已归档）的全绿门禁未在本轮复核，prtseek 的竞赛战绩仅由仓库 README 与截图佐证，无法独立核验赛事原始平台。
- 未做浏览器实机截图对比（本机未启动 prtseek）；UI 尺寸/视觉结论来自 CSS/组件源码，属于静态推导，后续需以实机截图与 Playwright 视觉回归复核。

## 6. 待验证 / 开放问题

1. **真实模型下的实际战力**：prtseek 的 4h 续研、停滞检测、多 Agent 在真实 DeepSeek v4.1 flash 上的成功率/成本；其测试使用模拟时钟与协议替身，不等于真实比赛表现。
2. **prtseek 前端实机视觉**：主题预设/响应式/移动端风险（tools Sheet min-width、skills 左树固定宽）仅静态推断；需跑起 prtseek 后截图复核。
3. **DSH 路线可行性**：若选择“保留 DSH 作为运行时 + ToolBroker 桥接”，需验证 DSH 插件/工具协议、审批/证据/研究协议注入点、流式事件与取消；本阶段未做原型。
4. **Cobble 当前 HEAD 的可运行性**：未跑 `go test ./...`、`pytest`、`start.sh`、`m*_test.sh`；旧 `docs/PHASE5_STATUS.md`（已归档）声称通过，但需独立复跑。
5. **Cobble BFF/DSH 细节**：`cobble-workbench` 草稿仍在收尾；关键结论（DSH model-only、orchestrate 未接 UI、无认证）已由本文件与源码直接核验，细节待其报告合并。
6. **许可与合规（2026-12-20 最终）**：接受 AGPL-3.0；Cobble 按 AGPL-3.0 合规复用 prtseek 原创代码/提示词/UI 并履行源码义务；`norma v0.4.3` 按用户明确确认可在 AGPL 下使用（M0 归档授权依据/来源/许可）；品牌/PRTS/登录须知/第三方截图按合规替换/重写/隔离；落地见 `07-final-p0-p5-m0-m5-plan.md` §5。
7. **“全部能力”的边界（2026-12-20 最终）**：首期只做 Tier 1（含 Tier1.5 最小使能页）；Tier 2 改为 **CTF-only** 深化/运维/平台化（通知、审计/归档、Writeup/EXP/基准/导出、多平台/团队/跨平台、更深 CTF 工具），不再包含 findings/cases/retests/资产/公司/情报等渗透测试管理项；旧 ARTEX 不复活。见 `07` §1/§6。
