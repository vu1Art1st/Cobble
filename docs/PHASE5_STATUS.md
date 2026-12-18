# 第五阶段实施状态

> 更新：2026-12-18（后端第五阶段 2A–2E 收口 + 前端第五阶段 2A–2E 收口）。实现状态与目标状态分开记录；
> 未完成项明确保留，不把过渡实现写成终态。
> 依据：[`docs/PHASE5_PREP_PLAN.md`](PHASE5_PREP_PLAN.md)、ADR-0031/0032/0033
> 与 [`docs/WORKBENCH_API_CONTRACT.md`](WORKBENCH_API_CONTRACT.md) §16–§17。

## 已拍板的决策（按方案建议）

1. 中文先做中文单语，保留 `en.ts` 的字典结构；运行时切换不做。
2. 遗留中文树按方案建议删除（已确认 main 不可达，删除前已核对 import 图）。
3. 数据库文件名迁移采用“复制 + 旧库保留 + WARN”，不 rename、不删旧库（P7 已实施，旧库保留）。
4. 双图按 Challenge 建图，Case 通过 scope 关联，不建跨题边（M1、M2 已实施；M3 后置）。
5. 图只认 core intents；BFF `task_intents` 不是图事实（ADR-0031）。
6. 已立三份 ADR：0031、0032、0033。
7. 命名弃用窗口：一个发布周期（约 4–6 周），旧 env/旧头/旧 localStorage 可用并 WARN。

## W1 实现状态

| 项 | 目标 | 当前实现 | 证据 / 未完成部分 |
|---|---|---|---|
| ADR | 0031/0032/0033 正文 | **已实现** | `docs/decisions/0031-*.md`、`0032-*.md`、`0033-*.md`，索引已登记 |
| 命名 P1 | `CairnError` → `CobbleError`、handler、内部注释 | **已实现** | control-plane 全量替换，Go/worker 无命中 |
| 命名 P2 | `CairnApiError`、`VITE_CAIRN_*`、前端符号 | **已实现** | `CobbleApiError`；`VITE_COBBLE_*` 优先、旧变量回退并 WARN；`X-Cobble-Artifact-SHA256` 双写、前端新旧头都能读 |
| 命名 P3 | `CAIRN_*_OK`/`*_MARKER` 测试哨兵、mock provider、selftest、Frida 测试标记 | **已实现** | 测试、mock provider、selftest、`cobble.java_smoke` 与 Frida 模板锁同步 |
| 中文 P0 | i18n 骨架、`index.html`、字体/`:lang(zh)`、修乱码分隔符 | **已实现** | `frontend/src/i18n/{index,zh,errors}.ts`；CJK 字体栈；`:lang(zh)` 覆盖大写/字距；全部在线分隔符改为 `·` |
| 中文 P1–P2 | Shell/Primitives/NewConversationDialog/http/contracts + 概览/对话/任务/证据/设置/报告 | **已实现** | 所有在线视图接入 `t()`；日期/数字统一 `Intl` zh-CN；在线路径无裸英文 UI 文案（mock 夹具与测试除外） |
| 中文 P3 | 题目页、配置页（Models/MCP/Agents/Tools） | **已实现** | 同步修复了表单选项与状态枚举映射 |
| 中文 P4 | errors 码表、`turn.status/finish_reason` 枚举、`Intl` 收敛 | **已实现（前端 Phase 5）** | 错误码表补齐 Phase 5 后端 delta（graph/challenge reopen/model resolution/tool/device/web 等）并保留前缀与“操作失败”回落；统一 `ErrorNotice` 覆盖 App 级与所有在线页面/弹窗/编辑器，主体只显示 `code → 中文`，`message/hint/request_id/code` 进入“技术详情”折叠；测试 `frontend/src/lib/workbench/error.test.tsx` |
| 中文 P5 | `data-testid`、Playwright 文本选择器替换 | **已实现（前端 Phase 5）** | 12 路由关键元素批量 `data-testid`（导航、页面根、表单、写按钮、错误折叠、对话消息/工具卡/审批卡、图谱节点/边/资产/检视器/hint 表单、模型/MCP/Agent 编辑表单、分页/筛选）；phase2/3/4/5/remote/workbench Playwright 脚本改用稳定选择器；新增 `frontend/playwright-phase5-integration.mjs` 并验证 12 路由 × 3 视口无溢出/无 pageerror/无失败 `/api/`；旧 demo 脚本已重写；环境依赖 skip 在结果 JSON 与 `docs/WORKBENCH_FRONTEND.md` 明示 |
| 中文 P6 | 遗留树处置 | **已实现（删除）** | 删除 21 个不可达遗留视图/组件（含 2 个间接依赖）；`format.ts`/`tool-config.ts` 接入字典；中文 grep 门禁 `scripts/check_i18n.sh` |
| 中文验收 grep 门禁 | 裸汉字只在字典与测试夹具 | **已实现** | `./scripts/check_i18n.sh` 输出 `i18n gate: OK` |
| 配置 P0 · 健康徽章 | 模型/MCP 健康四档 | **已实现** | 后端新增 `status`（unknown/healthy/degraded/failing）、`last_error`、`checked_at`、`latency_ms` 与 `/model-profiles/{id}/health`、`/mcp-servers/{id}/health`；前端列表与编辑器显示 |
| 配置 P0 · 测试回显 | 返回并显示 latency + reply + 实际参数 | **已实现** | 后端 model probe 详情含 `reply`、`effective`，validation 详情含 `latency_ms`；前端 Models 页展示 |
| 配置 P0 · 密钥语义 | 只写、只回脱敏、不回填 | **已实现** | 前端按已配置/未配置区分占位符并提示尾号；后端仍不返回密钥 |
| 配置 P0 · 任务详情 Tab | 概览/对话/意图/证据/报告 + `can_*` 门控 | **已实现** | 任务列表可打开详情面板；控制按钮复用后端 `can_*` 标志；意图页显式标注“非双图事实源” |
| 配置 P0 · 对话 Markdown + 工具卡 | Markdown 渲染、工具调用卡片 | **已实现** | 无依赖安全 Markdown 组件；对话消息按 Markdown 渲染；按 `toolRunIds` 展示工具卡并可跳转到工具页 |
| 双图 M1 | v16 schema、Go API、BFF 图路由、hint 写入口、前端图视图 | **已实现** | `internal/blackboard/graph.go`（v16、边校验、hint/asset/anchor、`GraphSnapshot`）、`cobble graph export`/`wb-graph`/`wb-hint-add`；BFF `GET /api/v1/workbench/graph` 与 `POST /api/v1/workbench/hints`；前端“图谱”路由；reason/recovery/bootstrap prompt 注入 Hints/Graph |
| 双图 M2 · 资产与锚点自动提取 | 从工具结果/产物元数据/证据文本提取 file/binary/endpoint/service/credential 并自动锚定 | **已实现（后端）** | `internal/blackboard/graph_extract.go`；身份由程序计算（sha256 / 规范化 URL / host:port/proto / kind+account）；凭据仅存 kind/account/ref/mask；事务写入并复用 `nodeExists` 校验；`UpsertAsset` 合并 label 与 payload 并集；接入 `recordFact`、`LinkFactToArtifacts`；测试 `graph_extract_test.go`。前端/worker 不写图库 |
| 双图 M2 · 显式 reopen | solved→active 仅经由外部反馈 fact | **已实现（core + BFF）** | core `ReopenChallenge`、`challenge.reopen` 写协议与 `wb-apply`；BFF `POST /api/v1/workbench/challenges/{id}/reopen`（`Idempotency-Key` + `If-Match`，`extra="forbid"`）；普通 `MarkChallenge` 仍拒绝 solved→active；重复调用幂等不追加重复 fact；旧 submission/candidate/fact 不改不删；错误码 `challenge.not_found` / `challenge.not_solved` / `challenge.archived` / `resource.revision_conflict`；测试 `reopen_test.go`、`test_phase5_reopen.py` |
| 双图 M2 · 游标分页 | 图读 API 可选 limit/cursor、稳定排序、revision 语义 | **已实现（后端 + 前端 Phase 5）** | core `GraphSnapshotPage`（nodes 按 kind+node_id、edges/assets 按 id、anchors 按三元组；每集合独立分页）；`next_cursor`/`has_more`；cursor 绑定 challenge+整图 revision，非法 `400 graph.invalid_cursor`、过期 `409 graph.cursor_stale`；BFF 与 CLI 参数；无参数向后兼容；测试 `graph_test.go`、`test_phase5_graph_paging.py`。前端 `GraphView` 接入 `limit=200` 游标分页/加载更多、按身份去重合并、保留整图 `revision`，`graph.cursor_stale` 时重新加载并提示；`getGraph` 保留无参数完整快照兼容路径；测试 `frontend/src/lib/workbench/graph.test.ts` |
| 配置 P1 · 模型字段（前置） | 模型字段补齐（format/thinking/request timeout/限速/代理/is_default/scope）、模型发现、迁移 0030 | **已实现** | `format`/`thinking_type`/`rate_per_second`/`is_default`/`scope` 字段与 migration `0030`；健康 `cooldown_until`；`/api/v1/models/discover` 与别名路由；默认保护 |
| 配置 P1 · `format` 执行映射 | openai/anthropic/openai-responses 在 DSH 与 core gateway 两条路径生效 | **已实现（DSH + core gateway 映射）；core 进程注入未完成** | `components/model_resolution.py` 一次解析为显式模型文档与 transport mapping；`DshReporterRunner` 显式传 provider/model/format/base_url/api_key/env/reasoning_effort/max_tokens/timeout；三个 shipped patch 提供 `cobble-openai`/`cobble-anthropic`/`cobble-openai-responses` provider；probe 按 format 选择路径/头/请求/解析；core gateway `Config.Format` + `COBBLE_MODEL_FORMAT`（`start.sh` 默认 openai）实现三种格式的请求头、路径、非流式与 SSE 解析，未知格式显式报错；测试 `formats_test.go`、`test_phase5_model_resolution.py`。**未完成**：BFF ModelProfile 不会自动注入独立的 `cobble run` 进程（进程由 `start.sh` 拥有），需人工/编排层设置 `COBBLE_MODEL_*` 环境变量，见未完成项 |
| 配置 P1 · 分层覆盖解析 | 任务/会话 > Agent > 项目 > 全局；逐字段回落；单次解析服务 | **已实现（后端 + 前端 Phase 5）** | migration `0031_model_scope_overrides`（`.down.sql` 可回滚，`test_migrations.py` 覆盖回滚/重放）；`ModelResolutionService` 解析顺序与稳定错误码；`GET /api/v1/workbench/model-resolution` 返回 `effective/source/mapping/layers`；`PUT/DELETE /api/v1/workbench/{tasks,sessions}/{id}/model-override`（`extra="forbid"`，不接受密钥）；report 执行路径使用同一解析结果；既有默认保护不变；测试 `test_phase5_model_resolution_api.py`。前端 Models 页展示逐字段 `effective/source`、各层覆盖与 mapping，支持项目默认（`PATCH /projects/{id}` + `If-Match`）、任务/会话部分覆盖编辑/清除及空默认入口；会话上下文也提供会话级覆盖；Agent 字段级 `agent_override` 只读展示（AgentProfile API 未暴露 `model_overrides` 写面，见未完成项）；测试 `frontend/src/lib/workbench/phase5.test.ts` |
| 配置 P1 · 工具 Schema 读取面 | 前端可由 JSON Schema 构建参数表格 | **已实现（后端 + 前端 Phase 5）** | `GET /api/v1/tool-definitions` 的 native 定义输出 `arguments_model` 生成的 `input_schema`（类型/属性/默认值/required/enum/arrays），MCP 定义输出已存 `input_schema` 原文；只读元数据、无执行旁路；测试 `test_tool_definitions_api.py::test_tool_definitions_expose_json_schema_for_schema_to_table_rendering`。前端 `frontend/src/lib/json-schema.ts` 实现 Schema→参数表格与 typed JSON 回转，Tools 执行表单支持表格模式与原始 JSON 高级入口，非法/未知 schema 明确提示且不发送无效请求；测试 `json-schema.test.ts` |
| 前端 Phase 5 · 2A | 统一错误展示与错误码补齐 | **已实现** | `ErrorNotice`/`error.ts`；所有在线页面/弹窗/App 级错误统一 code→中文 + 技术详情折叠；`errors.ts` 覆盖 Phase 5 delta；`error.test.tsx` |
| 前端 Phase 5 · 2B | `data-testid`、Playwright、Phase 5 验收脚本 | **已实现（含环境 skip 说明）** | 批量 `data-testid`；phase2/3/4/workbench/remote 选择器替换为稳定 id；新增 `frontend/playwright-phase5-integration.mjs`；phase3/4/5/workbench/remote 本机通过；结果 JSON 与文档明示 DSH runtime/图资产/边的环境 skip |
| 前端 Phase 5 · 2C | 模型分层覆盖、JSON Schema 表格、MCP 健康/Schema、对话 P1 | **已实现** | Models 解析面板/项目默认/任务会话覆盖；`json-schema.ts` + Tools 表格/原始 JSON 双入口；MCP 健康字段与 Schema 预览；会话滚动三件套、Token 明细、会话模型覆盖；附件上传声明 blocked |
| 前端 Phase 5 · 2D | 双图 M2 前端收尾 | **已实现** | GraphView 游标分页/加载更多/过期重载、图例与 kind/rel/关联筛选、节点/资产/锚点检视、finding 跳转、hint 幂等重试保留选中；Challenges 页 solved 题目 explicit reopen 表单（Idempotency-Key + If-Match）；单元与 Playwright 覆盖 |
| 命名 P4 | harness 目录、patch、插件名、provider id | **已实现** | 目录/文件已 `git mv` 为 `cobble-*`；插件 `@cobble/dsh-prompt`；provider/model `cobble-mock`；旧 `CAIRN_*` harness 环境变量在 `start.sh` 与 patch 中回退并 WARN |
| 命名 P5 | npm scope/包名 + lockfile | **已实现** | `cobble-frontend`、`cobble-harness`、`dsh-profile-cobble-*`、`@cobble/dsh-prompt` 与 2 份 profile lockfile 原子切换 |
| 命名 P6 | control-plane env 别名层、`start.sh` 双前缀反查 | **已实现** | `COBBLE_<GROUP>_<KEY>` 为主、`CAIRNRE_*` 回退并 WARN；`COBBLE_CONFIG_FILE`；`/proc/<pid>/environ` 读两种端口前缀；测试见 `tests/test_settings.py` |
| 命名 P7 | DB 文件名复制迁移、prompt state 目录、迁移记录 | **已实现** | 默认 `control-plane/data/cobble.sqlite3`，旧库回退并 WARN；`scripts/migrate_control_plane_db.sh` 先备份到 `var/backup/` 再复制并校验哈希、不删旧库；prompt state 新默认 `cobble-prompt/` 且旧路径回退；旧 DSH profile `cairn-sdk` 运行时回退并 diagnostics 提示；记录见 `docs/migration/2026-12-phase5-naming/` |
| 命名 P8 | 提示词模板、操作文档、发布说明 | **已实现** | `prompts/templates/common/1.0.1.yaml` 产品名改为 Cobble（common 发布新版本 1.0.1，避免覆盖不可变旧版本），`prompts.lock.json` 与 prompt golden 哈希同步；相关文档更新 |
| DSH 基座 | 不迁基座、不 fork、只读镜像 | **决策已落** | ADR-0033；无代码变更 |
| 滚动三件套 | 对话页滚动保持锚点/贴底/预取 | **已实现（前端 Phase 5；按现有有界读）** | `ConversationsView` 记录每会话阅读锚点、60px 内自动贴底、IntersectionObserver + 按钮分块加载更早的已返回轮次；因 `GET /sessions/{id}/turns` 仅支持有界 `limit≤200` 且无游标，超过 200 轮的会话不可取回更早轮次（依赖后端游标分页，见未完成项）；对话上下文补充真实 Token 明细（缺失显示未提供）与会话级模型覆盖；附件上传无后端路由而在 Settings 声明为不可用 |

## 本轮（后端第五阶段）门禁结果

- `tools/bin/go vet ./...`：exit 0。
- `tools/bin/go test -count=1 ./...`：全部包 ok（含新增 graph extract / reopen / pagination / gateway format 测试）。
- `cd control-plane && .venv/bin/python -m pytest -q`：全量通过（约 370+ 项，含 `test_phase5_*` 与 `test_tool_definitions_api.py` 新增项）。
- `cd control-plane && .venv/bin/python -m mypy --strict src`：Success。
- `cd control-plane && .venv/bin/ruff check`（改动文件）与 `ruff format --check`（改动文件）：clean；`compileall` exit 0。
- `./scripts/check_i18n.sh`：`i18n gate: OK`。
- 构建/启动/脚本门禁在交付前按 `docs/PHASE5_BACKEND_GATE_LOG.md` 口径复核（`./start.sh build` bash+zsh、`status`、`workbench --port 18766` + `/api/v1/health`）。

## 明确未完成项（含原因与责任方）

1. **前端消费新后端契约**：已在 `codex/frontend-phase5` 完成（图谱游标分页加载、reopen 按钮与反馈输入、模型“生效值来自哪一层”展示、任务/会话覆盖编辑、工具 JSON Schema→参数表格、“滚动三件套”、批量 `data-testid`、Playwright 脚本重写与 phase5 验收脚本）。**前端仍 blocked 的子项**：(a) 会话附件上传无后端路由，已在 Settings 的“未提供的能力”声明并在对话 composer 禁用/说明，需后端上传契约与幂等语义；(b) Agent 字段级 `agent_override` 写面未由 AgentProfile API 暴露（仅能读 resolution 结果、编辑 `model_profile_id`），需后端扩展 AgentProfile 读写字段或提供覆盖路由；(c) 轮次/消息读取 `limit≤200` 无游标，超过 200 轮的会话无法取回更早轮次，需后端轮次游标分页；(d) 本机 DSH harness overlay 解析失败（`cobble-sdk-fake-provider.yml` 的 `!js` tag），因此 Markdown 助手回复、对话工具卡、图谱边与资产/锚点 live 验证在 phase5 脚本中显式 skip（代码与单测已覆盖，结果 JSON 记录 skip），需可用的 DSH runtime/profile 版本。责任方：后端（a–c）+ 环境/用户（d）。
2. **BFF ModelProfile → core gateway 进程的自动注入**：core `cobble run` 当前由 `start.sh` 以独立进程启动，BFF 不拥有其生命周期；模型解析服务只输出映射，`COBBLE_MODEL_FORMAT/BASE_URL/MODEL/API_KEY` 仍需通过 `cobble.env`/启动环境提供。原因：需要进程编排/生命周期归属决策，不能把 core 执行内核改成 BFF 权威；责任方：后端 + 用户确认（Phase 5 P2 或后续编排任务）。
3. **M3 可选规模优化**：覆盖度（分母=攻击面清单）、冷节点压缩、多目标、reason 新 hint 唤醒未实现。原因：方案明确“按方案后置评估，未承诺实现”；责任方：用户确认是否立项。
4. **命名弃用窗口**：`CAIRN*` 兼容别名、旧 DB、旧 profile、旧 prompt state 继续保留，移除需等一个发布周期结束并单独确认；责任方：用户确认。
5. **核心 0031 之后的旧库升级验证**：旧库升级路径由迁移 runner 逐版本回滚/重放覆盖；更老的生产库快照未在本机复核。原因：本机仅有局部历史库；责任方：运维/用户提供旧库样本后可补一次升级演练。
