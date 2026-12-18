# 第五阶段前置专项实施状态

> 更新：2026-12-18。实现状态与目标状态分开记录；未完成项明确保留，不把过渡实现写成终态。
> 依据：[`docs/PHASE5_PREP_PLAN.md`](PHASE5_PREP_PLAN.md) 与 ADR-0031/0032/0033。

## 已拍板的决策（按方案建议）

1. 中文先做中文单语，保留 `en.ts` 的字典结构；运行时切换不做。
2. 遗留中文树按方案建议删除（已确认 main 不可达，删除前已核对 import 图）。
3. 数据库文件名迁移采用“复制 + 旧库保留 + WARN”，不 rename、不删旧库（P7 已实施，旧库保留）。
4. 双图按 Challenge 建图，Case 通过 scope 关联，不建跨题边（M1 已实施；M2 部分实施）。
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
| 中文 P4 | errors 码表、`turn.status/finish_reason` 枚举、`Intl` 收敛 | **部分实现** | 错误码表约 180 条 + 前缀回退；枚举字典已覆盖状态/角色/关系；`Workspace ApiError` 与 ErrorState 有“技术详情”折叠，其余页面的 `message/hint/request_id` 仍随错误文本字符串展示，需在后续批次补全折叠区 |
| 中文 P5 | `data-testid`、Playwright 文本选择器替换 | **部分实现** | 5 个 Playwright 脚本的主要文本选择器/断言已改为中文（phase2/3/4/remote/workbench）；`data-testid` 尚未批量添加，`playwright-workbench.mjs` 的旧 demo 断言仍需按当前页面重写 |
| 中文 P6 | 遗留树处置 | **已实现（删除）** | 删除 21 个不可达遗留视图/组件（含 2 个间接依赖）；`format.ts`/`tool-config.ts` 接入字典；中文 grep 门禁 `scripts/check_i18n.sh` |
| 中文验收 grep 门禁 | 裸汉字只在字典与测试夹具 | **已实现** | `./scripts/check_i18n.sh` 输出 `i18n gate: OK` |
| 配置 P0 · 健康徽章 | 模型/MCP 健康四档 | **已实现** | 后端新增 `status`（unknown/healthy/degraded/failing）、`last_error`、`checked_at`、`latency_ms` 与 `/model-profiles/{id}/health`、`/mcp-servers/{id}/health`；前端列表与编辑器显示 |
| 配置 P0 · 测试回显 | 返回并显示 latency + reply + 实际参数 | **已实现** | 后端 model probe 详情含 `reply`、`effective`，validation 详情含 `latency_ms`；前端 Models 页展示 |
| 配置 P0 · 密钥语义 | 只写、只回脱敏、不回填 | **已实现** | 前端按已配置/未配置区分占位符并提示尾号；后端仍不返回密钥 |
| 配置 P0 · 任务详情 Tab | 概览/对话/意图/证据/报告 + `can_*` 门控 | **已实现** | 任务列表可打开详情面板；控制按钮复用后端 `can_*` 标志；意图页显式标注“非双图事实源” |
| 配置 P0 · 对话 Markdown + 工具卡 | Markdown 渲染、工具调用卡片 | **已实现** | 无依赖安全 Markdown 组件；对话消息按 Markdown 渲染；按 `toolRunIds` 展示工具卡并可跳转到工具页 |
| 双图 M1 | v16 schema、Go API、BFF 图路由、hint 写入口、前端图视图 | **已实现** | `internal/blackboard/graph.go`（v16、边校验、hint/asset/anchor、`GraphSnapshot`）、`cobble graph export`/`wb-graph`/`wb-hint-add`；BFF `GET /api/v1/workbench/graph` 与 `POST /api/v1/workbench/hints`；前端“图谱”路由（分层 SVG + 检视器 + 提示表单）；reason/recovery/bootstrap prompt 注入 Hints/Graph；测试见 `internal/blackboard/graph_test.go`、`control-plane/tests/test_workbench_graph.py`、`internal/state/orchestrator_test.go` |
| 配置 P1（部分） | 模型字段补齐（format/thinking/request timeout/限速/代理/is_default/scope）、模型发现、分层覆盖、工具 Schema 表格、滚动三件套 | **部分实现** | 已实现后端 `format`/`thinking_type`/`rate_per_second`/`is_default`/`scope` 字段与 migration `0030`（默认唯一部分索引、默认配置删除/取消需先指定新默认）、模型健康 `cooldown_until`（60s/5min/30min 退避，按最近检查推算）、前端口径补齐与模型发现按钮；新增 `/api/v1/models/discover`（按已保存 profile 或 base_url 探测）、`/api/v1/models/{id}/{models,test,health}` 别名路由；report 执行路径已使用 `thinking_type` 与请求超时。**未完成**：`format` 在 core gateway/harness 两条路径的协议映射、Agent/任务级分层覆盖解析、工具参数 JSON Schema 表格、滚动三件套与 project/Agent 覆盖 UI |
| 命名 P4 | harness 目录、patch、插件名、provider id | **已实现** | 目录/文件已 `git mv` 为 `cobble-*`；插件 `@cobble/dsh-prompt`；provider/model `cobble-mock`；旧 `CAIRN_*` harness 环境变量在 `start.sh` 与 patch 中回退并 WARN |
| 命名 P5 | npm scope/包名 + lockfile | **已实现** | `cobble-frontend`、`cobble-harness`、`dsh-profile-cobble-*`、`@cobble/dsh-prompt` 与 2 份 profile lockfile 原子切换 |
| 命名 P6 | control-plane env 别名层、`start.sh` 双前缀反查 | **已实现** | `COBBLE_<GROUP>_<KEY>` 为主、`CAIRNRE_*` 回退并 WARN；`COBBLE_CONFIG_FILE`；`/proc/<pid>/environ` 读两种端口前缀；测试见 `tests/test_settings.py` |
| 命名 P7 | DB 文件名复制迁移、prompt state 目录、迁移记录 | **已实现** | 默认 `control-plane/data/cobble.sqlite3`，旧库回退并 WARN；`scripts/migrate_control_plane_db.sh` 先备份到 `var/backup/` 再复制并校验哈希、不删旧库；prompt state 新默认 `cobble-prompt/` 且旧路径回退；旧 DSH profile `cairn-sdk` 运行时回退并 diagnostics 提示；记录见 `docs/migration/2026-12-phase5-naming/` |
| 命名 P8 | 提示词模板、操作文档、发布说明 | **已实现** | `prompts/templates/common/1.0.1.yaml` 产品名改为 Cobble（common 发布新版本 1.0.1，避免覆盖不可变旧版本），`prompts.lock.json` 与 prompt golden 哈希同步；`WORKBENCH_FRONTEND.md`、`WORKBENCH_API_CONTRACT.md`、`ARCHITECTURE_REALIGNMENT.md`、`AGENTS.md` 更新 |
| DSH 基座 | 不迁基座、不 fork、只读镜像 | **决策已落** | ADR-0033；无代码变更 |

## 本轮门禁结果

- `tools/bin/go vet ./...`、`tools/bin/go test -count=1 ./...`：通过。
- `cd control-plane && .venv/bin/python -m pytest -q`：全量通过。
- `cd frontend && tsc -p tsconfig.json --noEmit`：通过。
- `cd frontend && vitest run`：7 文件 / 41 测试通过。
- `cd frontend && vite build`：通过，产出 `frontend/dist`。
- `./scripts/check_i18n.sh`：`i18n gate: OK`。

## 明确未做 / 风险

- 命名别名层按 ADR-0032 保留一个发布周期；`rg -i cairn` 剩余命中集中在历史文档、方案/状态文档以及别名兼容代码与测试（见 `docs/migration/2026-12-phase5-naming/`）。移除别名需等弃用窗口结束并单独确认。
- Playwright 5 个脚本的主要文本选择器已同步中文；批量 `data-testid` 与旧 `playwright-workbench.mjs` 的当前页重写仍待完成（P5）。
- 双图 M2（部分）：已实现 artifact 链接时自动 upsert `artifact` 资产并锚定 fact、challenge 导入附件自动 upsert `attachment` 资产；finding 节点来自 `flag_candidates`，并按其 `source_fact_id` 对应的 `yields` 边自动补 `proves` 边。**未完成**：通用工具产出自动提取（非 artifact 文件/端点/服务/凭据）、reopen 语义（solved→active 的显式外部反馈路径）、游标分页与图交互增强。M3（覆盖度/冷压缩/多目标/新 hint 唤醒）按方案后置评估，未承诺实现。BFF `task_intents` 仍作为执行日志保留，未接入图视图。
- 模型 P1 的分层覆盖（任务/会话 > Agent > 项目 > 全局）与 `format` 执行映射尚未实现；`is_default` 目前是每环境一个全局默认，项目默认仍由 `projects.default_model_id` 单独保存。
- 旧 DB、旧 profile、旧 env 的兼容层已实施；当前不主动删除任何历史数据，别名层待发布窗口结束后单独移除。
