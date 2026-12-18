# Cobble 第五阶段前置专项方案

> 状态：已批准并开始实施（2026-12-18）；决策项按方案建议执行，实施进度见 `docs/PHASE5_STATUS.md`。
> 依据：`var/sim/research/` 下六份只读调研报告（i18n / 命名 / Cairn / ARTEX 双图 / ARTEX·Ghoul·DSH 前端 / DSH 复用）+ 本轮现场核对。
> 证据等级：`[已验]` 直接读源码或运行结果确认；`[部分]` 有文档或局部代码支持；`[未验]` 推断，实施前必须补证。
> 边界：ADR-0029 与 `AGENTS.md §1`——Cobble core 是唯一事实源，control-plane 是 BFF，DSH 只能提供模型推理与 Agent turn。

---

## 目录

- [0. 一页结论](#0-一页结论)
- [1. 现状基线](#1-现状基线只列与本方案相关的事实)
- [2. 专项一：全中文界面](#2-专项一全中文界面)
- [3. 专项二：Cairn 命名统一](#3-专项二cairn-命名统一)
- [4. 专项三：双图架构](#4-专项三双图架构)
- [5. 专项四：LLM / 任务 / 对话 / 工具配置](#5-专项四llm--任务--对话--工具配置)
- [6. 专项五：是否转向 DSH 基座](#6-专项五是否转向-dsh-基座)
- [7. 组合路线图](#7-组合路线图)
- [8. 风险登记](#8-风险登记)
- [9. 待决策问题](#9-待决策问题需要用户确认)
- [10. 附录](#10-附录)

---

## 0. 一页结论

五个议题不是并列的五件事，而是四种性质：

- **表层与身份**（议题 1、2）：中文界面、Cairn 命名清理。改动面广但语义浅，适合先行，能立刻降低后续所有工作的阅读与维护成本。
- **内核增强**（议题 3）：双图架构。动 core 的 schema 与运行时，是本方案唯一有架构风险的部分，必须单独立项、分期落地。
- **配置与交互**（议题 4）：LLM / 任务 / 对话 / 工具。多数是 BFF 与前端补齐，少量需要 core 配合。
- **路线选择**（议题 5）：是否转向 DSH 基座。结论是**不转**，但要把 DSH 的可复用面吃干净。

| # | 议题 | 结论 | 量级（估算） | 需要先拍板 |
|---|---|---|---|---|
| 1 | 全中文界面 | 在线路径全量中文；自研 typed 字典，不引 i18n 库；后端保留英文 `code`，前端映射 | 8–11 人日 | 中文单语，还是中英可切换 |
| 2 | Cairn 命名统一 | 别名优先 + 硬切收尾，P1–P8 分八批；历史 ADR 不改 | 6–7 人日（并行可压到 4–5） | 弃用窗口长度、旧库处理方式 |
| 3 | 双图架构 | 探索图（题内）+ 题内资产图 + 锚点；**不建统一节点表**，用只读视图；core 独占写 | M1 5–7 / M2 5–7 / M3 3–5 人日 | 是否接受 ADR-0031 的边界 |
| 4 | 配置参考 | 以本仓 `WORKBENCH_UX_SPEC.md` 为准，借 ARTEX/DSH 的交互范式，不搬代码 | 6–8 人日 | 是否引入分层重试与默认模型 |
| 5 | DSH 基座 | 不迁基座；维持“模型运行时 + ACP/SDK + 只读会话镜像”，吸收 profile 机制 | 增量 1–2 人日 | 确认该结论 |

**总投入估算：35–50 人日**（含评审与回归余量）。按每周 5 人日算，单人约 7–8 周；两人并行（议题 1/2/4 与议题 3 分线）约 4–5 周。

**推荐推进顺序**：先做命名 P1–P3（纯内部与前端符号，0.5–1 天，为后续所有改动清场）→ 中文 P0–P2 → 双图 M1 设计与迁移 → 配置 P0 → 双图 M1 落地 → 其余按波次推进。命名 P7（数据库文件名）放最后，因为它需要备份与用户确认，且不影响其它工作。

**为什么不是“五件事一起上”**：议题 1 会重写全部在线视图的文案，议题 4 会重写配置页与任务/对话页，两者改同一批文件；议题 2 的前端符号又在这两条线上各改一次。所以必须先把命名 P2 做掉，再让 1 和 4 在各自的文件集上并行；议题 3 只动 core 与 BFF 新路由，与前端两条线基本不冲突。

---

## 1. 现状基线（只列与本方案相关的事实）

### 1.1 体量 `[已验]`

| 层 | 规模 | 测试 |
|---|---|---|
| Go core（`cmd/`、`internal/`） | 24,117 行 | 32 个 `_test.go` |
| Python control-plane | 35,277 行 | 52 个 pytest 文件 |
| 前端（`frontend/src`） | 5,562 行 / 42 个 `.tsx` | 7 个 vitest + 5 个 Playwright 脚本 |

两套 SQLite 并存：core 的 `var/data/cobble.db`（`internal/blackboard`，迁移 v1–v15）与 control-plane 的 `control-plane/data/cairnre.sqlite3`（29 个迁移）。**这是议题 3 最大的结构性约束**：同一类“意图”事实目前有两个实现（core `blackboard.intents` 与 BFF `task_intents`），图只能认一个。

### 1.2 与五个议题直接相关的事实

1. **前端只有一套在线路径，且全英文** `[已验]`。`App.tsx` 只挂 `app/WorkbenchShell.tsx` + `views/workbench/*`；从 `main.tsx` 做 import BFS，可达 31 个源文件，其中在线 24 个视图/组件文件共 552 处硬编码英文 UI 串（去重约 490），约 140–180 处是 `aria-label/placeholder/title/label`（口径差异，`[部分]`）。仓库里另有 38 个不可达源文件，其中 22 个含中文（约 370 个中文片段，`[部分]`），典型是 `views/{Cases,Tools,Evidence}View`、`app/LeftRail`、`components/{chat,layout}`，**没有任何 import 引用**。
2. **后端零中文** `[已验]`。control-plane 有 673 处 `raise`（精确计数），错误信封里数百条 `message`/`hint`（审计口径：约 368 条 `message`、55 条 `hint`），`code` 稳定且已成体系；但前端 `http.ts:38` / `workbench-api.ts:77` 原样透传 `message`，所以英文错误直接进界面。
3. **不存在中英混排** `[已验]`。在线路径没有中文，遗留树没有引用；所谓“混排”只是两代代码并存。因此中文化是“翻译在线路径 + 处置遗留树”，不是“清理混排”。
4. **命名遗留约 410 处 / 约 104 文件** `[部分]`（不同口径 405–477，量级可信）。Go core、Python worker、`scripts/`、`testing/`、`deploy/`、`benchmarks/`、`skills/` 均为 0 命中；遗留集中在 control-plane（约 190）、harness（约 80）、docs（约 100）、frontend（约 15）、`start.sh`（7）。
5. **core 有图的一半，没有另一半** `[已验]`。`internal/blackboard` 已有 `intents`（claim/lease/requeue/generation）、`facts`（`content/source/confidence` 三列）、`evidence_edges`（fact→artifact/chunk）、`artifacts`、`progress_state`、`memories`；**没有** hints、fact→fact 或 intent→fact 的推进血缘、资产锚点、图读 API。
6. **配置面字段已有大半，UI 只差几个口子** `[已验]`。`ModelProfileCreate` 已含 `context_window/max_tokens/reasoning_effort/request_timeout_seconds/idle_timeout_seconds/max_retries/rate_limit_per_minute/proxy/scope/environment`；前端表单已有 idle timeout（`ConfigurationViews.tsx:137` 绑 `draft.timeout` → `idle_timeout_seconds`），**缺的是 `request_timeout_seconds`、限速、代理、scope 的输入口**；没有“全局默认模型”（前端字段 `isDefault` 存在但硬编码 `false`）；`ModelProfile.status` 恒为 `"unknown"`。
7. **DSH 0.2.1-rc.2 是完整 Agent 宿主，不是可嵌入组件** `[已验]`。305 个包（301 MIT），API 是 Cordis/Typert RPC（`/api` + `/api/remote.mux`），无文档化 REST；Web 前端只发预构建 dist（5.4 MB，无源码，`window.__DSH_BOOT__` 由 Host 注入）；稳定对外边界是 `dsh-acp`（stdio JSON-RPC）与 SDK。

### 1.3 本轮边界

- 只产出本方案文档，并登记到 `docs/README.md`。
- 关于“第五阶段”的命名：本方案按本轮用户定义，指 Backend Phase 4 之后、以五项前置工作为门槛的阶段；`docs/NEXT_ITERATION_PLAN.md` §5 的 miniCobble 打包验收仍是其后的里程碑，本方案不替代它。
- 不创建 ADR 正文（在方案里给出 3 份 ADR 的提案要点，评审通过后再立）。
- 不删除任何文件。遗留中文树的处置在 §2.7 给出选项与影响，**删除需用户明确指示**。
- 不迁移数据库、不改 `cobble.env`、不重装 DSH profile。

---

## 2. 专项一：全中文界面

### 2.1 现状判断

在线路径 100% 英文，意味着“支持中文”不是补几处翻译，而是**给全部在线视图加一层消息目录**。好消息是范围清晰：在线视图/组件 24 个文件（`main.tsx` 起 BFS 可达 31 个源文件）、约 490 个唯一 key，且没有复数、没有 RTL、没有服务端渲染文案。

后端不应中文化。673 处 `raise` 的 `message` 是给开发者看的诊断信息，不是产品文案；`code` 才是稳定契约。正确做法是前端按 `code` 出中文，`message` 降级为技术详情。

### 2.2 “全面支持中文”的可判定定义

满足以下六条才算完成，避免“看起来中文了”：

1. 在线路径所有用户可见文本（含 `aria-label/placeholder/title`、空态、忙碌态、错误、确认框）都来自字典，源码中不再出现裸文案。
2. 后端错误按 `error.code` 显示中文；`message/hint/request_id` 收进“技术详情”折叠区，**不解析 message 文本**。
3. 日期、数字、相对时间统一走 `Intl`，显式指定 locale 与时区；在线两处实现（`Primitives.tsx` 的 `en-US` 紧凑数字、`workbench/contracts.ts` 的浏览器默认时间）收敛为一处。
4. `index.html` 的 `lang` 与实际语言一致（`zh-CN`），读屏断词正确。
5. 390 / 1024 / 1440 三档宽度下无横向溢出；关键表格的中文标题不被 `nowrap + ellipsis` 大面积截断。
6. CI 有一条 grep 门禁：`frontend/src` 中裸汉字只允许出现在 `src/i18n/zh.ts`（以及测试夹具）。

### 2.3 方案对比

| 方案 | 工作量 | 风险 | 体积 | 评价 |
|---|---|---|---|---|
| react-i18next | 大 | 中高：要改 `pnpm-lock`，离线构建（`AGENTS.md §5.1`）下加依赖成本高 | 14–20 KB gz | 能力过剩：中文无复数/ICU 需求 |
| **自研 typed 字典（推荐）** | 中 | 低：零依赖，`keyof` 编译期防错 | 约 9 KB gz | 与仓库离线约束一致 |
| 直接硬改中文 | 最小 | 中：无回退、未来加英文要重写、无 key 校验 | 0 | 不可取 |

选型理由：本项目只要求中文可用，不要求运行时切换；中文没有复数变形，i18next 的核心能力用不上；而“编译期发现漏 key”恰恰是自研方案能给的（`const zh = {...} as const` + `keyof`），i18next 需要额外类型生成。若未来确需英文，字典结构已经支持。

### 2.4 目录与 key 规范

```text
frontend/src/i18n/
  index.ts     // t(key, vars?)、formatDate/formatNumber、当前 locale
  zh.ts        // const zh = {...} as const; export type MessageKey = keyof typeof zh
  en.ts        // 可选；类型约束为 Record<MessageKey, string>，缺 key 编译报错
  errors.ts    // error.code -> 中文文案
```

- key 采用 `域.组件.键`：`nav.workspace.overview`、`task.table.col.goal`、`conversation.composer.placeholder`、`common.action.save`、`error.code.report.in_progress`。
- 插值只做 `{name}` 简单替换，不引入 ICU。
- 枚举值（状态、角色、严重度）走 `enum.*` 命名空间，避免在组件里写 `status === "solved" ? "已解决" : ...`。
- 日期/数字统一 `Intl.DateTimeFormat("zh-CN", { timeZone })`、`Intl.NumberFormat("zh-CN")`；时区取工作区设置，缺省用浏览器时区并显示时区标识，保证跨时区一致。

### 2.5 后端文案策略

- **不改** control-plane 的 673 处 `raise` 与错误信封里的 `message`（审计口径约 368 条）。
- 新增 `src/i18n/errors.ts`，以 `code` 为键；未覆盖的 code 回落到“操作失败”+ 折叠的技术详情。
- `WorkbenchApiError` 保留 `code/message/hint/request_id` 四元组，UI 只在折叠区展示后三者。
- SSE 已只带 code（如 `report.lease_taken_over`），天然适配；需要补的是对话页里 `turn.status/finish_reason` 的原始码，改成 `enum.*` 映射。
- 验收时统计：测试涉及的 error code 必须 100% 有中文。

### 2.6 排版与本地化细节（中文化前必须先修）

| 项 | 现状 | 处理 |
|---|---|---|
| 乱码 `·` | 11 处分隔符被写成 `?`，页面直显 “12 solved ? 3 projects” `[已验]`；三类形态：`<span>?</span>`、`} ? {`、模板串里的 `? ${`，分布于 `ChallengesView`/`ReportsView`/`ConversationsView`/`EvidenceBrowser`/`TasksView`/`Dashboard` | 先统一改回 `·` 或用 CSS 伪元素 |
| CJK 字体 | `globals.css` 字体栈只有 `Inter, "Segoe UI", system-ui`，无中文回退 | 补 `"PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif` |
| 大写/字距 | `.nav-label` 等对中文无意义的 `text-transform: uppercase` | 用 `:lang(zh)` 覆盖为 `none`，字距归零 |
| 表格宽度 | `.data-table { min-width: 1050px }`、`.table-primary/.table-secondary { max-width: 240px }`，其中 `.table-primary` 带 `nowrap + ellipsis` | 中文标题易截断：放宽到 320px、允许两行，或改列宽自适应 |
| 移动端 | `@media(max-width:767px)` 内 `.conversation-title h1 { max-width: 190px }` | 中文标题更短，可保持；回归时验证 |
| 数字缩写 | `Primitives.tsx` 固定 `en-US`（“10K”） | 改 `zh-CN`（“1万”）并统一入口 |

### 2.7 迁移批次与工作量

| 批次 | 内容 | 估算 |
|---|---|---|
| P0 | `i18n/{index,zh}.ts` 骨架、`index.html`、字体与 `:lang(zh)`、修 11 处乱码 | 0.5 天 |
| P1 | `WorkbenchShell`（导航/分组/品牌）、`Primitives`、`NewConversationDialog`、`http.ts`/`contracts.ts` | 1 天 |
| P2 | `Dashboard` / `Conversations` / `Tasks` / `EvidenceBrowser` / `Settings` / `Reports` | 2 天 |
| P3 | `Challenges`（100 串）、`ConfigurationViews`（185 串，最重） | 1.5 天 |
| P4 | `errors.ts` 码表、在线两处 `Intl` 收敛、`turn.status/finish_reason` 枚举化 | 1 天 |
| P5 | 加 40–60 个 `data-testid`，替换 Playwright 的约 143 处文本选择器（`getByRole` 61 / `getByLabel` 35 / `getByText` 58，5 个脚本）；`format.test.ts` 改断言 key | 1 天 |
| P6 | 遗留树处置（见下） | 0.5 天 |

合计 **8–11 人日**（实现 7.5–8.5，文案母语审校另算 1.5–2；含测试改造）。若允许暂时 skip 部分 Playwright，可压到 7–8 天。

**遗留中文树的三个选项**（需用户决策，本轮不执行任何删除）：

| 选项 | 影响 | 建议 |
|---|---|---|
| A. 删除 | 减少 22 个不可达文件、约 370 个中文片段与一批死代码，降低后续 grep 门禁噪声 | 需确认这些文件确无分支在用；删除前打 tag 或在提交说明中记录 |
| B. 保留不动 | 中文 grep 门禁需要白名单，长期误导 | 可接受但需在文档标注“legacy, unreferenced” |
| C. 移植中文化 | 把遗留树的文案并入新字典 | 不建议：视图本身已不在线，移植等于给死代码加维护成本 |

### 2.8 验收

1. `cd frontend && pnpm run build` 与 `tsc --noEmit` 通过。
2. `grep -rnP '[\x{4e00}-\x{9fff}]' frontend/src --include='*.tsx'` 仅命中 `src/i18n/zh.ts`（加测试夹具白名单）。
3. 在线路径 0 处 UI 字面量绕过 `t()`（CI 脚本兜底）。
4. 三档截图：`document.scrollWidth <= innerWidth`，导航与表头无 ellipsis 截断。
5. 测试涉及的 error code 100% 有中文。
6. 现有门禁全绿：`go vet/test`、`pytest`、`pnpm build`、`m6_harness_test.sh`、Playwright。

### 2.9 风险

| 风险 | 说明 | 缓解 |
|---|---|---|
| 测试耦合约 143 处 | 一次替换选择器容易漏，且 `playwright-workbench.mjs` 的断言文案在现码中已不存在（脚本本身已失效） | P5 单独一批，先修失效脚本再替换；允许临时 skip 并在验收记录注明 |
| 中文截断 | 表格/侧栏固定宽度 | 先修 §2.6 的样式，再截图验收 |
| 文案质量 | 490 个 key 靠机器直译会生硬 | 母语审校单独排 1.5–2 天，优先导航/按钮/错误 |
| 错误码覆盖不全 | 673 处 raise 的 code 可能多于测试覆盖 | 用 `errors.py` 的 `ErrorCategory` 与业务 code 清单生成待办，按出现频率补齐 |
| 未来英文需求 | 单语方案没有切换 UI | 字典结构已支持；加 `en.ts` 与语言开关是增量工作，不推翻结构 |

---

## 3. 专项二：Cairn 命名统一

### 3.1 清查结果总览 `[部分]`

约 410 处命中 / 约 104 个文件（口径：全仓 `rg -i cairn`，排除本方案与 ADR；不同口径实测 405–477，故总量标 `[部分]`，量级可信）。分布：control-plane 约 190、harness 约 80、docs 约 100、frontend 约 15、`start.sh` 7、`AGENTS.md` 1；涉及 17 个 git 跟踪文件名 + 3 个目录（17 为精确计数）。分类表是去重后的归类，与总命中数不可直接相加。

| 类 | 内容 | 数量 | 风险 |
|---|---|---|---|
| C1 环境变量 | `_ENV_BINDINGS`（`settings.py:19-103`）中的 `CAIRNRE_*` | 块内 55 个不同名 / 全文件 57 处（含块外 `CAIRNRE_CONFIG_FILE`） | **高**：改名即静默回落默认值 |
| C2 数据/持久化 | `config/app.yaml` 的 `../data/cairnre.sqlite3`；`cairn-prompt/state.json` | 11 处 | **最高**：空库启动 = 历史数据“消失” |
| C3 npm 包 | `cairnre-frontend`、`cairnre-harness`、`@cairnre/dsh-prompt`、`dsh-profile-cairn-*` | 11 处（+lockfile） | 中高，但无根 workspace，爆炸半径可控 |
| C4 harness 资产 | 3 个目录、4 个 patch、provider id `cairn-mock`（38 处）、插件名与错误串 | 76 处 | **高**：profile 目录名是 DSH 发现键 |
| C5 前端标识 | `CairnApiError`、`X-Cairn-Artifact-SHA256`、`VITE_CAIRN_*`、2 个 localStorage 键 | 约 15 处 | 中；UI 品牌残留为 0；多数在不可达代码里 |
| C6 产品/文档 | 提示词模板里的 “CairnRE is a local…”、操作文档 | 约 100 处 | 低；但提示词是唯一真实产品面残留 |
| C7 测试/fixture | `CAIRN_*_OK` 双向哨兵、`*_MARKER` 哈希素材 | 72 处 | 低–中；只改一侧会“假绿” |
| C8 其它 | `CairnError` 39 处/8 模块、`cairn.java_smoke`、`start.sh` 的 sed 反查端口 | — | 内部符号可直接切 |

已干净的边界值得强调：`internal/`、`cmd/`、`worker/`、`scripts/`、`testing/`、`deploy/`、`benchmarks/`、`skills/` 全部 0 命中。**Go core 与 Python worker 不需要任何改动**，这让 P1 之后的工作都落在可控范围内。

### 3.2 影响矩阵

| 面 | 改名后的直接后果 | 若不同步 | 策略 |
|---|---|---|---|
| 环境变量 | 用户 `cobble.env` 里的旧键失效 | 端口/DB 路径静默变回默认 | `COBBLE_*` 优先、`CAIRNRE_*` 回退 + 一次性 WARN |
| DB 文件名 | 新库为空，历史 case/evidence/审计链不可见 | 等于数据丢失（实际仍在旧文件） | 新默认名 + 旧库存在时回退 + WARN；或显式迁移（先备份，**不删旧库**） |
| DSH profile 目录 | `$DSH_HOME/profiles/cairn-sdk` 找不到 | 启动失败或 diagnostics 报错 | 新目录 + 旧目录保留一版，缺失时回退并提示 |
| provider id | 历史 `model_calls`/usage 出现两套 id | 报表口径分裂 | 新 id 上线；旧 id 只读，不改写历史行 |
| npm 包名 | lockfile 与 patch 引用断裂 | 安装失败 | 单 PR 原子切（包名 + 2 份 lockfile + patch） |
| HTTP 头 | 服务端与前端各改一半 | 证据 SHA256 校验失败 | 过渡期双写双读，一个发布周期后移除旧头 |
| localStorage | 键名变更 | 视图/主题/选中 case 静默重置 | 初始化时读旧键、写新键；或延后到 P7 |
| 提示词 | system prompt 里的产品名 | 模型自称 CairnRE | 与 C4 同批改，低成本 |

### 3.3 目标命名规范

| 面 | 现状 → 目标 |
|---|---|
| 环境变量 | `CAIRNRE_<GROUP>_<KEY>` → `COBBLE_<GROUP>_<KEY>`（沿用 settings 分组；与既有 7 个 `COBBLE_AUTOMATION_*` 一致） |
| 测试/运行标记 | `CAIRN_*` → `COBBLE_*` |
| 前端注入 | `VITE_CAIRN_*` → `VITE_COBBLE_*` |
| npm | `@cairnre/*`、`cairnre-frontend` → `@cobble/*`、`cobble-frontend` |
| DSH profile | `cairn-sdk`、`dsh-profile-cairn-sdk` → `cobble-sdk`、`dsh-profile-cobble-sdk` |
| provider id | `cairn-mock`、`cairn-strata` → `cobble-mock`、`cobble-strata`（旧 id 只读） |
| DB/状态目录 | `cairnre.sqlite3`、`cairn-prompt/` → `cobble.sqlite3`、`cobble-prompt/` |
| 符号 | `CairnError`、`CairnApiError` → `CobbleError`、`CobbleApiError` |
| HTTP 头 | `X-Cairn-Artifact-SHA256` → `X-Cobble-Artifact-SHA256`（过渡双写） |
| Git 资产 | `harness/*/cairn-*` → `harness/*/cobble-*` |
| 历史文档 | `CairnRE` **保留**（历史叙述，不改写） |

### 3.4 兼容策略：按“有没有外部持久化面”分三档

- **A 类·有外部持久化面**（env、DB 文件名、profile 名、localStorage、provider id、HTTP 头）：双读/双写 + 弃用 WARN，保留至少一个发布周期。原则是“新名优先、旧名可用、冲突时以新名为准并告警”。
- **B 类·跨端原子面**（`@cairnre/dsh-prompt` 的包名 + 2 份 lockfile + patch；`X-Cairn` 头的前后端）：单 PR 原子切，**不设别名**。别名会让 lockfile 分叉，比改名本身更危险。
- **C 类·纯内部**（`CairnError`、注释、日志前缀、docstring）：直接硬切，一次全仓替换。

**不变量**：任何时刻不允许同一事实双写；双前缀并存时一律 `COBBLE_*` 为准并 WARN；历史 ADR 与 `PROJECT_HISTORY.md` 不改写。

### 3.5 迁移顺序与工作量

| 阶段 | 内容 | 风险 | 估算 |
|---|---|---|---|
| P1 | `CairnError` → `CobbleError`、handler、注释 | 极低 | 0.5 天 |
| P2 | `CairnApiError`、`VITE_CAIRN_*`，重建 dist（真实活面只有 `VITE_CAIRN_PROXY_TARGET` 与构建变量；符号多在不可达代码里） | 低 | 0.2–0.5 天 |
| P3 | 测试哨兵（`CAIRN_*_OK`、`*_MARKER`），同步 mock provider 与 selftest | 低–中 | 1 天 |
| P4 | harness 目录/patch/插件名/provider id；重装 profile | 中 | 1 天 |
| P5 | npm scope/包名 + 2 份 lockfile + patch 原子切 | 中 | 1 天 |
| P6 | env 别名层（`COBBLE_*` 并列）、`start.sh` sed 双模式、`deploy/cobble.env.example` | 中 | 1 天 |
| P7 | DB 文件名 + prompt state 目录 + `docs/migration/` 记录 | **高** | 1 天 |
| P8 | 提示词模板、操作文档、发布说明（**别名移除不在本阶段**，等弃用窗口结束后单独做） | 低 | 0.5 天 |

逐项合计约 6.2–6.5 人日。P1–P3 很快，P6/P7 需实测；按 6–7 人日排期（含验证余量），若两条线并行可压到 4–5 人日。

**回滚**：P1–P5 均可通过 git revert 回滚；P6 的别名层本身是回滚保险；P7 只做“复制到新文件 + 旧文件保留”，不做 rename，回滚 = 改回配置。**任何阶段都不删除旧数据库或旧 profile 目录。**

### 3.6 验收

1. `rg -i cairn` 复扫，剩余命中白名单仅允许 `docs/PROJECT_HISTORY.md`、`docs/decisions/0001-0030`（历史 ADR 不改写）、`docs/migration/`。
2. 旧 env 实测：只设 `CAIRNRE_SERVER_PORT` 启动，有 WARN 且端口实际生效（`/proc/<pid>/environ` + `/api/v1/health` 双证）；新旧同时设置时以 `COBBLE_*` 为准。
3. 旧库实测：不建新库启动，能读到原有 case/evidence 数；建新库则走新库。
4. 旧 `$DSH_HOME`：仅有 `profiles/cairn-sdk` 时，diagnostics 给出明确迁移提示而非报错。
5. 前端：带旧 localStorage 键加载，视图/主题/选中 case 不丢；响应头同时可解析新旧两种 SHA256 头。
6. 门禁全套：`start.sh build/status`（bash + zsh）、`go vet/test`、`pytest`、`pnpm build`、`m6_harness_test.sh`、3 个 Playwright。

### 3.7 风险

- **P7 是唯一可能造成“数据看起来丢了”的步骤**。必须默认“旧库回退 + WARN”，把迁移做成显式 `--migrate-db` 或脚本，迁移前备份到 `var/backup/`。
- **P4 依赖本机 DSH 环境**：profile 目录名是 DSH 发现键，改完要重装并跑 `m6_harness_test.sh`，否则线上仍加载旧 profile。
- **P6 的 sed 隐式协议**：`start.sh:470` 从 `/proc/<pid>/environ` 反查端口，前缀改了 sed 必须同批改，否则 `status` 静默读不到端口。
- **测试哨兵假绿**：`CAIRN_*_OK` 是“把标记发给假模型再比对回显”，提示串与断言行必须同改。

---

## 4. 专项三：双图架构

### 4.1 两家参考的解剖

| 维度 | Cairn（oritera） | ARTEX / Ghoul |
|---|---|---|
| 存储 | SQLite，8 表（settings/projects/facts/intents/intent_sources/hints/counters/scoped_counters） | PostgreSQL 共 49 表；双图核心 8 张（companies/assets/company_scope/explorations/nodes/edges/anchors/activity） |
| 图节点 | `facts`（仅 id+description）、`intents`（`to_fact_id` 为结论边）、`hints` | `exploration_nodes`，7 种 kind（begin/goal/intent/fact/finding/hint/digest），state 按 kind 分段 |
| 图边 | `intent_sources`（多对多来源，超边）+ `to_fact_id` | `exploration_edges`，5 种 rel（spawns/derived_from/yields/proves/covers），From 恒为上游 |
| 资产 | 无 | 全局 `assets`（单宽表多态，6 type），按类型分别建部分唯一索引；身份由程序推导 |
| 双图连接 | 无 | `exploration_anchors(node_id, asset_id)`，唯一物理桥 |
| 写入者 | Dispatcher 是唯一协议写入者，Agent 不调 API | engine 调度，planner 唯一意图生产者，worker 按意图执行 |
| 主要优点 | 协议极简、append-only、hint 通道、complete/reopen 语义清晰 | 双图分工明确、写入时校验锚点、资产去重由程序保证、只读导出与 UI 投影成熟 |
| 主要代价 | 无资产维度；无血缘边；“增长的正确性”全压给提示词 | 为大规模网络资产设计，容器/准入/冷压缩对单题过重 |

**两家共同的、最值得抄的一条**：ARTEX 在写入时强制“意图只能锚在 fact/finding 上，锚 intent/goal 直接拒绝；顶层新方向必须留空并自动连 origin fact”。这不是约定，是写入校验。它保证图不会退化成聊天记录。Cobble 采纳这条，作为 `graph_edges` 的写入规则。

### 4.2 抄什么、不抄什么

先回答“为什么值得做”。Cobble 现在的事实是一条条独立记录：`facts` 知道内容却不知道“从哪来、支撑了哪条方向”，`intents` 知道要做什么却不知道“凭什么提出”，附件与文件只存在于证据链里、不是图上的节点。结果是 UI 只能展示日志，不能展示推理链；人想补一句判断，也没有地方可写。双图要补的正是这四件事：

- **可追溯**：每条结论能沿 `yields/derived_from` 回溯到方向与来源事实。
- **可干预**：`hints` 给操作者一个正式写入口，而不是改提示词或塞 fact。
- **资源一等公民**：附件、二进制、端点、凭据成为节点，可被引用、可去重、可锚定。
- **可展示**：只读图投影让 UI 能画推理链，而不是继续渲染平铺列表。

**采纳**：

- Cairn 的 hint 通道（人类判断有位置、完成态仍可写）。
- Cairn 的“来源多对多”（一个结论可以基于多条事实），但用边表表达，不新建超边表。
- Cairn 的 complete/reopen 语义（完成是显式动作，可被外部反馈重开）——Cobble 用 `Challenge.status` + 一条外部反馈 fact 表达即可，M2 再议。
- ARTEX 的节点 kind / 边 rel 词表（裁剪后）、写入时锚点校验、资产身份由程序计算、锚点桥、frontier 的 priority + CAS。
- ARTEX 的只读投影思路：图真值只有一份，UI 读的是投影。

**不抄**：

- 容器化、`max_running_projects` 全局准入、6 相 driver、worker 健康窗口、mock 概率矩阵。
- 全局资产库与 `companies/company_scope`：CTF 单题隔离，跨题共享资产会泄漏题目证据，也违反 Cobble 现有 `challenge_id` 作用域。
- 覆盖度分母 = 资产数：单题资产少且不稳定，分母应改用“题面分解出的攻击面清单”（M3 再议）。
- cold-digest：为大规模图设计（R=6 轮防抖 + 连通分量），单题小图收益递减，**Phase 5 直接 defer**。
- `planner_handoffs`（todo 落库）：Cobble 目前单进程 planner，等真要多进程再议。

### 4.3 Cobble 现状与差距

| 能力 | 现状 | 差距 |
|---|---|---|
| 节点类型 | 只有 facts / intents 两张表，无 kind/state/priority | 缺 goal/hint/finding 的类型化表达 |
| 推进血缘 | 只有 intent 的 `depends_on_json` | 缺 intent→fact（yields）、fact→intent（derived_from）、fact→fact（supports/contradicts） |
| 证据边 | `evidence_edges` 是 fact→artifact/chunk | **不同轴，不能合并**；证据边保留原义 |
| 资产 | 无；附件在 `workbench_challenge_attachments`/artifacts | 缺题内资源图与锚点 |
| 调度 | `ClaimPendingWithLease` 严格 `ORDER BY id` | 缺 priority；CAS 已有 lease，可复用 |
| 读 API | core 无 HTTP server；BFF 已有 `GET /api/v1/tasks/{id}/intents`（`routers/orchestration.py:38`，读 **`task_intents`**），没有 facts 路由 | 缺面向 UI 的只读图投影；且该路由正说明 BFF intent 已对外可见 |
| 意图事实源 | core `blackboard.intents` 与 BFF `task_intents` 并存，且 BFF 已对外暴露 `tasks/{id}/intents` 与 `intents/{id}/resume` | **双写者风险已实际存在**（不只是潜在），图必须只认 core |

### 4.4 目标模型：Cobble 双图 v1

#### 4.4.1 探索图（每题一图）

图的边界是 `challenge_id`（`workbench_challenges.id`）。一个 Challenge 一张探索图，Case 通过现有 `workbench_case_scopes` 关联，不引入跨题边。

节点不新建表，直接用现有实体，再用只读视图统一：

| 逻辑节点 | 物理来源 | 说明 |
|---|---|---|
| `goal` | `workbench_challenges` 一行（`description` 即目标） | 一题一目标；多目标留到 M3 |
| `intent` | `intents` | 保留 claim/lease/status |
| `fact` | `facts` | append-only，保留 source/confidence |
| `hint` | 新表 `hints` | 人类提示，随时可写（含 solved 后） |
| `finding` | `flag_candidates`（候选 flag） | 语义是“结果断言”，与 ARTEX 的“已触发漏洞”不同，UI 文案要区分 |

边用新表 `graph_edges`，方向统一“From = 上游”：

| rel | 语义 | 合法端点 |
|---|---|---|
| `spawns` | 目标分解出方向 | goal → intent |
| `derived_from` | 方向由事实推导而来 | intent ← fact（写入时 src=fact, dst=intent） |
| `yields` | 方向产出结论 | intent → fact |
| `proves` | 方向证明目标/候选 | intent → goal / intent → finding |
| `supports` | 事实互证 | fact → fact |
| `contradicts` | 事实冲突 | fact → fact |
| `depends_on` | 方向依赖方向 | intent → intent（与现有 JSON 双写，M2 再迁） |

写入规则（Go 侧强制，不是提示词约定）：

1. `derived_from` 的 src 必须是 fact，dst 必须是 intent；`yields` 反之。
2. 新 intent 若无来源 fact，自动连到本图的 goal（对应 ARTEX 的 origin 规则）。
3. 不允许跨 `challenge_id` 的边（表上带 `challenge_id`，写入校验两端一致）。
4. `supports/contradicts` 只允许 fact→fact，禁止自环。
5. 任何边写入前校验两端节点存在且未被删除。

#### 4.4.2 资产图（题内资源）

与 ARTEX 的全局资产库不同，Cobble 的资产图**按题隔离**：`challenge_assets` 带 `challenge_id`，同一文件出现在两道题里是两条记录（各自的证据链独立）。

| 资产 kind | 身份（程序计算） | 来源 |
|---|---|---|
| `attachment` | 平台下发的附件 id / 文件名 + size | 导入时 |
| `file` / `binary` | `sha256` | 工具产出或解包 |
| `endpoint` | 规范化 URL（scheme+host+path，去 query 顺序） | 流量/Web 分析 |
| `service` | `host:port/proto` | 扫描/连接 |
| `credential` | `kind + 账号`（值不入库，只存引用/掩码） | 提取类工具 |
| `artifact` | 现有 `artifacts.sha256` | 证据链 |

去重键：`UNIQUE(challenge_id, kind, identity_key)`；合并时只更新 `last_seen` 与并集字段，**不改身份**。身份永远由程序算，agent 只提交原始信息——这是 ARTEX 图不膨胀的根本原因，必须继承。

#### 4.4.3 锚点

`asset_anchors(asset_id, node_kind, node_id)`：把 fact/intent/finding 挂到资产上。例如“这个 fact 是关于 `/login` 端点的”“这个 intent 要分析附件 A”。锚点是双图唯一的物理连接，也是 UI 上“从图跳到证据/附件”的入口。

#### 4.4.4 不变量

1. facts 只增不改；纠错靠新 fact + `contradicts`。
2. 同一事实只有一个写入者：**core `internal/blackboard`**。BFF 与前端只读。
3. 边的两端必须同题、存在、类型合法（写入时校验）。
4. 资产身份由程序计算，agent 不能指定。
5. hint 随时可写，包括题目 solved 之后（人类补充判断）。
6. artifact 不可变；资产可合并但不可改身份。
7. 图拓扑接口只读，不提供 POST/PUT；**唯一例外是 hint 写入**（人工输入通道，`POST /api/v1/workbench/hints`），它只写 `hints` 表、不造边。

### 4.5 存储与迁移（v16 草案）

```sql
-- 1) 人类提示
CREATE TABLE IF NOT EXISTS hints (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL,
    content      TEXT NOT NULL,
    author       TEXT NOT NULL DEFAULT 'operator',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hints_challenge ON hints(challenge_id, id);

-- 2) 推进血缘边（端点用 kind+id，避免统一节点表的第二事实源）
CREATE TABLE IF NOT EXISTS graph_edges (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL,
    src_kind     TEXT NOT NULL CHECK (src_kind IN ('goal','intent','fact','hint','finding')),
    src_id       TEXT NOT NULL,
    rel          TEXT NOT NULL CHECK (rel IN
                   ('spawns','derived_from','yields','proves','supports','contradicts','depends_on')),
    dst_kind     TEXT NOT NULL CHECK (dst_kind IN ('goal','intent','fact','hint','finding')),
    dst_id       TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    UNIQUE (challenge_id, src_kind, src_id, rel, dst_kind, dst_id)
);
CREATE INDEX IF NOT EXISTS idx_graph_edges_src ON graph_edges(challenge_id, src_kind, src_id);
CREATE INDEX IF NOT EXISTS idx_graph_edges_dst ON graph_edges(challenge_id, dst_kind, dst_id);

-- 3) 题内资产
CREATE TABLE IF NOT EXISTS challenge_assets (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    challenge_id TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN
                   ('attachment','file','binary','endpoint','service','credential','artifact')),
    identity_key TEXT NOT NULL,
    label        TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(payload_json)),
    first_seen   INTEGER NOT NULL,
    last_seen    INTEGER NOT NULL,
    UNIQUE (challenge_id, kind, identity_key)
);
CREATE INDEX IF NOT EXISTS idx_challenge_assets_kind ON challenge_assets(challenge_id, kind);

-- 4) 锚点
CREATE TABLE IF NOT EXISTS asset_anchors (
    asset_id  INTEGER NOT NULL REFERENCES challenge_assets(id) ON DELETE CASCADE,
    node_kind TEXT NOT NULL,
    node_id   TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (asset_id, node_kind, node_id)
);
CREATE INDEX IF NOT EXISTS idx_asset_anchors_node ON asset_anchors(node_kind, node_id);

-- 5) 只读统一视图（写不进去，天然单写者）；带 environment 便于按环境过滤
CREATE VIEW IF NOT EXISTS v_graph_nodes AS
SELECT 'goal' AS kind, c.id AS node_id, c.id AS challenge_id, c.environment,
       c.title, c.description AS content, c.status AS state, '' AS source,
       1.0 AS confidence, c.created_at, c.updated_at
  FROM workbench_challenges c
UNION ALL
SELECT 'intent', CAST(i.id AS TEXT), i.challenge_id, c.environment,
       i.direction, i.payload, i.status, 'orchestrator', 1.0, i.created_at, i.updated_at
  FROM intents i JOIN workbench_challenges c ON c.id = i.challenge_id
UNION ALL
SELECT 'fact', CAST(f.id AS TEXT), f.challenge_id, c.environment,
       substr(f.content,1,120), f.content, 'open', f.source, f.confidence, f.created_at, f.created_at
  FROM facts f JOIN workbench_challenges c ON c.id = f.challenge_id
UNION ALL
SELECT 'hint', CAST(h.id AS TEXT), h.challenge_id, c.environment,
       substr(h.content,1,120), h.content, 'active', h.author, 1.0, h.created_at, h.created_at
  FROM hints h JOIN workbench_challenges c ON c.id = h.challenge_id
UNION ALL
SELECT 'finding', CAST(g.id AS TEXT), g.challenge_id, c.environment,
       substr(g.flag,1,120), g.body, g.status, 'flag_candidate', 1.0, g.created_at, g.updated_at
  FROM flag_candidates g JOIN workbench_challenges c ON c.id = g.challenge_id;
```

迁移注意：

- 采用现有 `migrateV1..V15` 模式新增 v16；旧库用默认值与空表兜底，不要求回填历史边。
- `v_graph_nodes` 的列名/类型以实际表结构为准：上面的 `created_at` 在 `intents/facts` 是 `INTEGER`、在 `workbench_challenges` 是 `TEXT`，视图里统一 `CAST`；`environment` 由 join `workbench_challenges` 得到，BFF 图路由按它过滤，避免跨环境串面。
- 不给 `facts/intents` 加 `kind` 列：节点类型由表名决定，视图里写死字面量，避免同一行有歧义。
- `finding` 端点的存在性校验查 `flag_candidates`（另加 `workbench_challenges` 归属校验），不走 `v_graph_nodes`；这样边表 CHECK 允许 finding，而写规则 #5 仍可执行。
- `SetMaxOpenConns(1)` 下所有图写入走短事务；批量锚点用单事务。

### 4.6 写入与读取路径

**写入（唯一）**：

- `internal/blackboard` 新增：`AddEdge`（含合法性校验）、`ListEdges`、`AddHint`、`ListHints`、`UpsertAsset`、`AnchorAsset`、`GraphSnapshot`、`ExportGraph`。
- `internal/state/orchestrator.go`：intent 创建时写 `spawns`/`derived_from`；intent 完成落 fact 时写 `yields`；blocked/duplicate 产生的 fact 不强行造边。
- worker/工具层：新增资产时调 `UpsertAsset`；fact 落库后按 payload 里的资产引用写锚点（先做显式引用，M2 再做自动提取）。
- BFF 的 `task_intents` **不作为图来源**：它继续作为执行日志存在，但图读接口只从 core 取。M1 在文档与代码注释里标注“BFF intent 不是图事实”；BFF 现有的 `GET /tasks/{id}/intents` 保留（前端任务详情在用），但图视图不消费它。M2 再评估是否合并（需单独 ADR）。
- **hint 写入**：M1 必须新增 `POST /api/v1/workbench/hints`（BFF → core `AddHint`），否则“hint 注入”无法验收。这是图接口“只读”的唯一例外：它只追加 `hints` 行，不写 `graph_edges`。

**读取（只读投影）**：

- core 新增 CLI 子命令 `cobble graph export --challenge <id> --format json`（或由 BFF 通过现有 core 调用通道取）。
- BFF 新增 `GET /api/v1/workbench/graph?challenge_id=&environment=`，返回 `{nodes, edges, assets, anchors, revision}`；分页用 cursor，避免大图一次拉全。
- 前端新增“图谱”视图（可先并入题目详情 Tab）：左图右检视器；节点按 kind 着色，边按 rel 着色；点击节点显示详情与锚定资产。M1 先用分层列表 + 简单 SVG，不做力导向大图。
- 除 `POST /workbench/hints` 外，图接口只读、不提供其它 POST/PUT；拓扑写入仍走既有 intent/fact 路径（由 core 内部产生）。

### 4.7 运行时接入

- **上下文块**：`orchestrator` 的 reason/execute prompt 增加两段——`## Hints`（最近 N 条，标注作者与时间）与 `## Graph`（目标、开放方向数、最近事实、题内资产摘要）。hints 放 system 侧，图摘要放 user 侧（对应 ARTEX 的“意图原文进 system、态势进 user”经验）。
- **hint 注入**：hint 写入后在下一次 reason/execute 时生效，不要求立即打断当前轮。
- **reason 触发**：现状是空闲且无 pending intent 时触发（`machine.go:772-800`），已有节流；**不采纳**“每次落 fact 就 reason”的说法（见附录 D 的更正）。M3 可评估“新 hint 时提前唤醒”这一条，作为可选优化。
- **完成语义**：M1 保持 `Challenge.status='solved'`；M2 增加“外部反馈 fact + reopen”的显式路径，避免直接改状态。
- **提示词边界**：worker 不给全局覆盖度、不给跨题资产；planner 才看全局图。工具面裁剪比提示词更可靠（ARTEX 的经验），M2 落实。

### 4.8 分期与工作量

| 阶段 | 交付 | 估算 |
|---|---|---|
| **M1 图骨架** | v16 迁移、`graph_edges`/`hints`/`challenge_assets`/`asset_anchors`/`v_graph_nodes`、Go API 与校验、只读 export、BFF 图路由 + `POST /workbench/hints`、前端最小图视图与 hint 输入、hint 注入 | 5–7 人日 |
| **M2 资产与 UI** | 工具产出自动 upsert 资产、锚点自动提取、图视图交互完善、finding 与候选 flag 打通、reopen 语义 | 5–7 人日 |
| **M3 成本与规模** | 覆盖度（分母=题面攻击面清单）、冷节点压缩（可选）、多目标、reason 新 hint 唤醒（可选） | 3–5 人日 |

M1 的验收标准：给定一道题，能通过 `GET /workbench/graph` 看到 goal/intent/fact/hint 节点与至少 `spawns`/`yields`/`derived_from` 三类边；hint 注入后下一次 reason 的 prompt 里可见；图视图能点开节点看到内容与锚定资产；旧库升级后既有数据仍可读。

### 4.9 风险

| 风险 | 说明 | 缓解 |
|---|---|---|
| **双写者** | BFF `task_intents` 与 core `intents` 并存；若图读 BFF，立刻出现第二事实源 | 图只读 core；文档与代码注释标注；M2 单独立项评估合并 |
| **SQLite 并发** | `SetMaxOpenConns(1)`，N worker 并发写会串行化 | 图写入收敛到短事务；必要时单写 goroutine；不为图单独加连接池 |
| **工程量被低估** | ARTEX `db/`+`agent/` 实测约 27,000 行 Go，其中 `agent/tools.go` 2,054 行大半是工具面裁剪与提示词，不是 schema | M1 只做骨架与读路径，工具面裁剪放 M2；不追求 ARTEX 的功能对等 |
| **图膨胀** | 每条 fact 都造边会让图变成噪声 | 只允许语义明确的边；derived_from 由 intent 创建时写一次，不按 fact 批量写 |
| **迁移** | v16 加表容易，回填历史边没有意义 | 不回填；旧题从当前时刻开始生长 |
| **UI 性能** | 大图一次性渲染卡顿 | 分页 + 默认只显示最近 N 层；力导向布局 M2 再说 |

---

## 5. 专项四：LLM / 任务 / 对话 / 工具配置

### 5.1 三家横向对比

| 维度 | Cobble 现状 | ARTEX / Ghoul | DSH 0.2.1-rc.2 |
|---|---|---|---|
| 模型配置 | 单表单：provider/baseURL/model/context/max tokens/reasoning/idle timeout/retries；request timeout、限速、代理 UI 未暴露 | 单页 + 卡片网格 + 右侧 Sheet；字段最全（format 三格式、thinking 与 effort 解耦、rps/rpm、priority/pool、streaming、五层重试） | Provider 行 + 编辑器；密钥只写、模型目录可发现、支持自定义路由；重试/超时**不在 UI** |
| 默认模型 | 无 | `is_default` 星标，激活配置不可删 | 每个 provider 有启用状态；模型在 composer 选 |
| 覆盖层级 | 只有 scope=global/project | 全局 → Agent → 任务链（`llm_profile_ids[]` + active） | Provider → 模型；会话级选择 |
| 健康 | `status` 恒 `"unknown"` | 四档徽章 + 熔断冷却（60s→5min→30min） | 凭据状态点（绿/红），不做延迟 |
| 连接测试 | probe 返回 valid/healthy/errors | 返回 latency + model + 回复全文 | 模型发现 + 凭据检测，不测延迟 |
| 密钥 | `credential_hint`，不回填 | password + 尾号占位 + 永不回填 | `credentials.set` 只写、`describe` 只回脱敏 |
| 任务页 | 列表 + 详情若干操作 | 10 列 + 批量 + 10 Tab + 门控按钮 | 无任务域 |
| 对话页 | 消息 `<pre>`、审批框、上下文面板 | 分组 transcript、工具卡、附件、@提及、滚动三件套 | 最成熟：事件溯源会话、工具卡、审批、Markdown |
| 工具/MCP | 工具 JSON 文本框；MCP 发现 | Schema→参数表格；MCP 三 transport、Agent 可见性矩阵 | 有工具卡渲染；**Web 无 MCP 配置面** |

结论：**字段模型参考 ARTEX，交互范式参考 DSH，接口契约以本仓 spec 为准**。特别要抵制两件事：不要把 ARTEX 的手写轮询搬进来（Cobble 已有 react-query + SSE），不要照抄 ARTEX 的 `{error: string}` 信封（Cobble 的 `code/message/hint/request_id` 更强）。

DSH 有两处可以直接借鉴、且不需要换协议：一是 settings 以“路径级 path ops + revision”提交、冲突返回 `settings/conflict`——Cobble 已有 `revision + If-Match`，语义等价；二是字段级诊断（如 `modelContextInvalid`、`modelIdDuplicate`）与“密钥只写、只回脱敏描述”，Cobble 有 `credential_hint` 基础，补齐字段级错误文案即可。

### 5.2 ModelProfile 字段差距

| 字段/能力 | 后端 | 前端 | 建议 |
|---|---|---|---|
| `format`（openai / anthropic / openai-responses） | 无 | 无 | 新增；执行侧映射到 core gateway 与 harness 两条路径 |
| `context_window` / `max_tokens` | 有 | 有 | 保持 |
| `reasoning_effort` | 有（单字段） | 有 | 拆分 `thinking_type`（disabled/enabled）+ `reasoning_effort`，避免“关闭思考”与“低强度”互相覆盖 |
| `request_timeout_seconds` | 有 | **无** | 暴露；这是当前真正缺的字段 |
| `idle_timeout_seconds` | 有 | 有（`ConfigurationViews.tsx:137`） | 保持 |
| `max_retries` | 有（单层） | 有 | 分层重试是 P2（需 core 支持，Phase 5 不做）；先不改语义 |
| `rate_limit_per_minute` | 有 | 无 | 暴露；补 `rate_per_second`（可选） |
| `proxy` | 有 | 无 | 暴露，支持 http/https/socks5 |
| `is_default` | 无 | 类型有、硬编码 `false`（`workbench-api.ts:197`），mock 有 `true`；UI 文案“Global default is not provided by the backend.” | 后端新增字段与唯一索引；前端三处（类型/映射/mock）同步 |
| `scope` / `project_id` | 有 | 部分 | 表单显式选择；补 Agent/任务级覆盖（P1） |
| 模型列表发现 | 无 | 无 | 新增 `GET /models/discover`（按 base_url + key 拉 `/models`），失败降级为手填 |
| 健康/熔断 | 无 | 无 | P1：`status` 四档 + `lastError` + `cooldownUntil`；先内存态，后落库 |
| 连接测试 | 有 probe | 有，但只显示 valid/errors | 回显 `latency_ms` + 模型回复片段 + 实际使用的思考参数 |
| `session_header_key` | 无 | 无 | P2（网关粘性路由场景才需要） |

**实现要点**：`ModelProfile` 是 BFF 配置，执行有两条路径（core gateway 与 DSH harness）。新增字段必须同时落两处，否则会出现“界面配了、执行没生效”。默认模型的解析必须在 BFF 的 model resolution 层做**一次**，把结果显式传给两条路径，不能让两边各自取默认。

### 5.3 分层覆盖模型（P1）

建议顺序：`任务/会话覆盖 > Agent 覆盖 > 项目默认 > 全局默认`。每一层只存“覆盖了哪些字段”，未覆盖的字段回落到上一层，避免复制整份配置。UI 上在模型页显示“当前生效值来自哪一层”。

### 5.4 任务页（P0/P1）

- P0：详情 Tab 化（概览/对话/意图/证据/报告），操作按钮复用已有的 `can_pause/can_resume/can_cancel/can_retry` 做门控（字段已在契约里，缺的是按钮态一致性）；归档前必须先暂停（借 ARTEX 的约束）。
- P1：列表列补齐（目标、状态、进度、token、运行中 worker）、状态/分类/搜索筛选、批量暂停/继续（逐条汇总成败）。
- 不引入 10s 轮询：沿用现有 SSE + react-query 的 `refetchInterval`。

### 5.5 对话页（P0/P1）

- P0：消息 Markdown 渲染（当前是 `<pre>`）、工具调用卡片（工具名/参数/结果/耗时）、审批卡片内嵌、错误按 code 显示。
- P1：附件上传（先上传再随消息发）、停止按钮、会话级模型切换、滚动三件套（翻页保锚点、贴底 60px、IntersectionObserver 预取）、上下文面板的 token 明细。
- 流式：已有 SSE，保持；不要改成 ARTEX 的 seq 游标轮询。

### 5.6 工具与 MCP（P1/P2）

- 工具参数：从 JSON textarea 升级为“JSON Schema → 参数表格”，支持默认值与类型转换（借 ARTEX 的 `toRows/applyRows` 思路，自己实现）。
- MCP：健康状态（最近失败、调用量、熔断）、工具 schema 预览、按 Agent 的可见性/allowlist 矩阵（spec §6.8/§6.9 已要求，ARTEX 只做到一部分）。
- 工具的全局审计与 allowlist 已有，保持。

### 5.7 接口与迁移

- `ModelProfileCreate/Update/Response` 增字段（`format`、`thinking_type`、`is_default`、`rate_per_second`、`session_header_key`）；DB 迁移加列，默认值保证旧配置行为不变。
- 新增 `GET /api/v1/models/discover`、`POST /api/v1/models/{id}/test`（返回 latency/reply/effective params）、`GET /api/v1/models/{id}/health`。
- 默认模型唯一性用部分唯一索引（`WHERE is_default`），与 ARTEX 一致；删除默认配置前必须先指定新默认。
- 前端 `ConfigurationViews` 拆成 Models / MCP / Agents / Tools 四个文件（当前 166 行压缩在一处，185 个串），配合 i18n 一起改。

### 5.8 优先级与工作量

| 优先级 | 内容 | 估算 |
|---|---|---|
| P0 | 健康四档徽章、测试回显 latency+reply、密钥占位语义、任务详情 Tab + 门控、对话 Markdown + 工具卡 | 2–3 天 |
| P1 | 模型字段补齐（format/thinking/request timeout/限速/代理/is_default）、模型发现、分层覆盖、工具 Schema 表格、滚动三件套 | 4–5 天 |
| P2 | 分层重试（需 core）、Agent 可见性矩阵、session header、主题 preset | 3–4 天（不含 core 改造；**不计入 Phase 5 的 6–8 天**） |

---

## 6. 专项五：是否转向 DSH 基座

### 6.1 DSH 的能力面

| 面 | 事实 `[已验]` | 对 Cobble 的意义 |
|---|---|---|
| 模型层 | `dsh-llm` 适配器、`dsh-llm-pi-ai`、mock/replay | 可直接复用（现状已用） |
| 会话 | 事件溯源 + JSONL 持久化 + 查询 + SQLite FTS5 派生索引 | 只读镜像可用（现状已用） |
| API | Cordis/Typert RPC，无文档化 REST | 不适合作为对外 API |
| Web UI | 预构建 dist，无源码，需 Host 注入 boot | 无法独立托管，复用=部署整个 Host 树 |
| 配置 UI | Models 页成熟（密钥只写、模型发现、字段级诊断） | 可借交互，不借代码 |
| 双语 | `dsh-client-locale` 支持 en/zh，偏好存 `locale.preference` | 证明“命名空间字典”路线可行 |
| 缺口 | 无任务/赛题/证据/报告/提交/MCP 配置页 | CTF 工作台必须自建 |

### 6.2 四条路线

| 路线 | 复用什么 | 代价 | 与 ADR-0029 | 判断 |
|---|---|---|---|---|
| **(a) 仅模型运行时（现状）** | LLM 适配器、ACP/SDK turn 协议、JSONL 镜像、token 口径 | 增量最小 | 无冲突 | **维持** |
| (b) DSH Web UI + API 作外壳 | 全套 client-ui + api 控制器 | 任务/证据/报告页全部要写成 DSH 插件；5.5k 行 React 作废；引入第二写入者 | **硬冲突**（session/settings 控制器会成为第二写入者） | 否决 |
| (c) 做成 DSH 插件/Profile | profile patch 分层、plugin manager、把 Cobble 能力暴露为工具 | 长期跟随 0.2.x 插件契约；两套界面并存 | 可控 | 部分吸收（只借 profile 机制） |
| (d) fork DSH | 全部 | 自维护 305 包依赖树，失去上游升级 | 可解冲突但长期负债 | 否决 |

### 6.3 判定

**不转向 DSH 基座。** 理由按权重排序：

1. **架构冲突不可调和**：DSH 的 session/settings 控制器一旦接管，就成为会话事实与凭据面的第二写入者，直接违反 ADR-0029 与 `AGENTS.md §1`。这不是工程量问题，是边界问题。
2. **前端不可独立托管**：只发 dist、无源码、boot 由 Host 注入；复用 UI 等于把 Cobble 变成 Cordis Host 的一个插件树，Cobble 的 5.5k 行前端与 CTF 领域页面全部作废。
3. **领域缺口大**：DSH 没有任务/赛题/证据/报告/提交/MCP 配置页，这些恰恰是 Cobble 的核心工作面。
4. **上游是 rc**：0.2.1-rc.2，305 包 peerDeps 锁死同版本，无测试随包发布；把它当基座等于把发布节奏交给上游。
5. **收益已在吃**：真正高价值的复用面（模型适配、turn 协议、会话日志、token 口径）Cobble 已经接入，且是单向依赖，升级风险可控。

### 6.4 保留并加固的复用面

- `harness/patches/cobble-model-only.yml` 已禁用全部 tool 插件，保留 ToolBroker 的唯一执行权；这条要继续守住，新增插件必须显式 disabled。
- `session_mirror.py` 只读镜像 JSONL，不回写；DSH 升级时优先验证 JSONL 格式版本。
- `dsh-acp`/SDK 作为 turn 边界，不直接依赖 `ctx.remote` 内部协议。
- 借 DSH 的交互范式（密钥只写、字段级诊断、模型发现、命名空间字典），不借代码。

### 6.5 重新评估的触发条件

出现以下任一情况，再启动一次评估（而不是现在）：

1. DSH 发布文档化的公共 REST/嵌入 API，且明确多用户/多租户能力。
2. DSH 前端开源并可独立托管，或提供官方的“宿主页面嵌入”契约。
3. Cobble 的工作台需求增长到远超现有前端维护能力，且 DSH 已覆盖任务/证据类页面。
4. 上游进入 1.0 稳定版并给出插件契约的兼容承诺。

### 6.6 风险

- **rc 升级破坏面**：`/api/remote.mux`、JSONL 格式、Typert 描述符都可能变；每次升级跑 `m6_harness_test.sh` + smoke。
- **单进程假设**：DSH session 存储是单进程 owner；Cobble 若做多用户，需要重新评估。
- **镜像漂移**：镜像只读，但字段缺失会导致 UI 显示不全；升级时对比 `session_mirror.py` 的字段映射。

---

## 7. 组合路线图

### 7.1 波次

| 波次 | 内容 | 依赖 | 出口门禁 |
|---|---|---|---|
| **W1（第 1 周）** | 命名 P1–P3；中文 P0–P2；配置 P0 的健康徽章/测试回显/密钥语义 | 命名 P2 必须先于中文 P1（同改 `api.ts/http.ts`） | 现有门禁全绿；中文 grep 门禁上线；命名 rg 白名单生效 |
| **W2（第 2–3 周）** | 双图 M1（schema + Go API + 只读 export + BFF 路由 + 最小图视图）；中文 P3–P4；命名 P4–P5 | ADR-0031 通过；v16 迁移评审 | 图 API 契约测试；旧库升级可读；Playwright 图视图用例 |
| **W3（第 3–4 周）** | 双图 M2（资产自动入库 + 锚点 + 图交互）；配置 P1（字段补齐/模型发现/分层覆盖）；中文 P5 | M1 稳定 | 资产去重测试；模型发现 mock 测试；约 143 处选择器替换完成 |
| **W4（第 5 周）** | 命名 P6–P8（env 别名 + DB 文件名迁移 + 提示词/文档收尾）；中文 P6（遗留树处置）；配置 P2 评估；双图 M3 评估 | 用户确认旧库与遗留树处置 | 旧 env/旧库/旧 localStorage 三项实测；迁移记录落 `docs/migration/` |
| **W5（第 6–7 周，含缓冲）** | 全量回归、文档收尾、发布说明 | 全部 | §2.8/§3.6/§4.8/§5 的验收项逐条勾选 |

### 7.2 关键依赖

- 中文 P1 与命名 P2 都改 `frontend/src/lib/api.ts`：**先命名，后中文**。
- 双图 M1 与配置 P1 都改 BFF 路由层，但文件不同（`routers/workbench.py` vs `routers/configuration.py`），可并行。
- 命名 P4（harness 目录）会触发 DSH profile 重装，建议在 W2 结束前完成，避免与 M1 的回归混在一起。
- 命名 P7（DB 文件名）必须最后做，且需要用户明确同意“复制不删除”。

### 7.3 不做的事（明确排除）

- 不引入 i18n 依赖、不改后端 `message`。
- 不做 DSH 基座迁移、不 fork DSH 前端。
- 不做全局资产库、不做 cold-digest、不做覆盖度（Phase 5 内）。
- 不做分层重试的 core 改造（只出任务书，P2 另议）。
- 不删除遗留中文树、不删除旧库、不删除旧 profile 目录（均需单独确认）。

---

## 8. 风险登记

| # | 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|---|
| R1 | 中文改造与配置页改造互相踩文件 | 高 | 中 | 先命名 P2；W1 的配置 P0 只动模型卡片区块，`ConfigurationViews` 的全量中文翻译放 W2（中文 P3），两者错开 |
| R2 | Playwright 约 143 处文本耦合导致回归红 | 高 | 中 | P5 单独一批；先修已失效脚本；允许临时 skip 并记录 |
| R3 | 命名 P7 造成“历史数据消失” | 中 | **高** | 旧库回退 + WARN；复制不删除；`var/backup/` 备份；显式迁移命令 |
| R4 | 双图引入第二写入者 | **高** | **高** | 图只读 core；BFF intent 明确排除；M2 合并需单独立项 |
| R5 | SQLite 单连接下的并发写退化 | 中 | 中 | 短事务；必要时单写 goroutine；压测 before/after |
| R6 | 双图工作量被低估（工具面/提示词） | 中 | 中 | M1 只做骨架与读路径；工具面裁剪放 M2 |
| R7 | DSH rc 升级破坏镜像/SDK | 中 | 中 | 锁版本；升级跑 m6 + smoke；只依赖 ACP/SDK 边界 |
| R8 | 中文文案质量不达产品级 | 中 | 低 | 母语审校 1.5–2 天；优先导航/按钮/错误 |
| R9 | 模型新字段只落 BFF、未落执行路径 | 中 | 中 | 字段清单双端核对；集成测试断言“配置生效” |

---

## 9. 待决策问题（需要用户确认）

1. **中文是单语还是可切换？** 建议先做中文单语 + 保留 `en.ts` 结构；运行时切换 UI 不做。若要求可切换，加 1–2 天。
2. **遗留中文树怎么处置？** 建议删除（需确认无分支在用）；保留则需在 grep 门禁加白名单。本轮不执行删除。
3. **数据库文件名迁移是否接受“复制 + 旧库保留”？** 建议接受，并保留一个发布周期；不做 rename，不删旧库。
4. **双图是否按 Challenge 建图？** 建议是；Case 通过现有 scope 关联，不建跨题边。
5. **是否同意“图只认 core intents、BFF `task_intents` 不是图事实”？** 这是 ADR-0031 的核心；同意后 M2 再评估两套 intent 的合并。
6. **是否现在立三份 ADR？** 建议：ADR-0031（双图边界与单写者）、ADR-0032（命名统一与兼容窗口）、ADR-0033（DSH 复用边界与不迁基座）。本轮只提案，不写正文。
7. **命名弃用窗口多长？** 建议一个发布周期（约 4–6 周）；期间旧 env/旧头/旧 localStorage 可用并 WARN。

---

## 10. 附录

### A. 证据索引

调研报告（均在 `var/sim/research/`，`var/` 已被 gitignore）：

| 文件 | 内容 | 关键结论 |
|---|---|---|
| `i18n-audit.md` | 前端文案与 i18n 就绪度 | 在线 552 串/约 490 key；遗留树无引用（本方案按 import BFS 复核后修了文件口径） |
| `naming-audit.md` | Cairn 命名清查 | 约 410 处/104 文件（口径 405–477）；8 类；A/B/C 兼容策略；P1–P8 |
| `cairn-reference.md` | Cairn 协议与 Dispatcher | hint、intent_sources、complete/reopen、两道不该抄的过度设计 |
| `artex-dual-graph.md` | ARTEX 双图 | 8 张表（含锚点桥）；写入时锚点校验；`db/`+`agent/` 约 27,000 行 Go；双写者与 SQLite 并发风险 |
| `artex-ghoul-frontend.md` | ARTEX/Ghoul/DSH 前端 | 模型/任务/对话/工具四类 UX；Cobble 接口层更强，不可反向照抄 |
| `dsh-reuse.md` | DSH 复用评估 | 305 包/301 MIT；无 REST；dist 不可独立托管；四路线与判定 |

本轮现场核对的关键文件：

- `frontend/src/App.tsx`、`app/WorkbenchShell.tsx`、`views/workbench/*`、`lib/workbench/http.ts`
- `frontend/index.html`、`frontend/package.json`
- `control-plane/src/cobble/settings.py`（`_ENV_BINDINGS`）、`api/schemas/configuration.py`、`errors.py`
- `internal/blackboard/blackboard.go`、`workbench_projects.go`、`internal/state/orchestrator.go`、`machine.go`
- `harness/patches/cobble-model-only.yml`、`harness/node_modules/@deepseek-ai/*`
- DSH：`dsh-client-ui-settings-models/README.md`、`dsh-api-gateway/README.md`、`dsh-web-frontend/dist`
- ARTEX：`db/schema.sql`（assets/explorations/nodes/edges/anchors/llm_profiles）、`web/src/.../system/llm/page.tsx`
- Cairn：`server/db.py`、`server/routers/*.py`、`server/services.py`、`dispatcher/*`

### B. 与调研报告的差异（现场核对后的更正）

1. **ARTEX README 行号**：任务书里写的 `README.md:580-720` 不存在（ARTEX README 仅 510 行）；双图章节在 `README.md:354-360`（ARTEX）与 Ghoul `README.md:624-660`。方案以 DDL 与代码为准，文档只作旁证。
2. **“Cobble 每次落 fact 就 reason”不成立**：`machine.go:772-800` 的 `tryIdleReason` 是在空闲且无 pending intent 时触发，已有节流。因此双图不把“reason checkpoint”列为 M1 必做项，只在 M3 作为可选优化（新 hint 提前唤醒）。
3. **ARTEX 双图代码量 ≠ schema 工作量**：`db/`+`agent/` 约 27,000 行里 `agent/tools.go` 占 2,054 行，大半是工具面裁剪与边界提示词；方案据此把 M1 限定为骨架与读路径。

### C. 三份 ADR 的提案要点（本轮不写正文）

- **ADR-0031 双图边界**：图事实只由 core `internal/blackboard` 写；BFF/frontend 只读；`task_intents` 不是图事实；边写入的合法性矩阵；不建统一节点表，用只读视图。
- **ADR-0032 命名统一**：目标命名表；A/B/C 三档兼容策略；弃用窗口；历史 ADR 不改写；DB 迁移“复制不删除”。
- **ADR-0033 DSH 边界**：维持模型运行时 + ACP/SDK + 只读镜像；不迁基座、不 fork、不接管 UI；重新评估的触发条件。

### D. 工作量汇总

| 专项 | 低 | 高 |
|---|---|---|
| 中文界面 | 8 | 11 |
| 命名统一 | 6 | 7 |
| 双图 M1+M2 | 10 | 14 |
| 配置补齐（P0+P1） | 6 | 8 |
| DSH 加固 | 1 | 2 |
| **合计** | **31** | **42** |
| 含评审/回归/文案余量 | **35** | **50** |

以上为单人熟手的粗估，不含等待决策与外部依赖的时间；实际排期建议按 1.3 倍缓冲。双图 M3（3–5 人日）是可选后置项，未计入上表合计。
