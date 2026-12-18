# 第五阶段前置专项实施状态

> 更新：2026-12-18。实现状态与目标状态分开记录；未完成项明确保留，不把过渡实现写成终态。
> 依据：[`docs/PHASE5_PREP_PLAN.md`](PHASE5_PREP_PLAN.md) 与 ADR-0031/0032/0033。

## 已拍板的决策（按方案建议）

1. 中文先做中文单语，保留 `en.ts` 的字典结构；运行时切换不做。
2. 遗留中文树按方案建议删除（已确认 main 不可达，删除前已核对 import 图）。
3. 数据库文件名迁移采用“复制 + 旧库保留 + WARN”，不 rename、不删旧库（P7 待实施）。
4. 双图按 Challenge 建图，Case 通过 scope 关联，不建跨题边（M1 待实施）。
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
| 中文 P5 | `data-testid`、Playwright 文本选择器替换 | **未开始** | 中文文案变更后现有 Playwright 脚本的文本选择器需要同步替换 |
| 中文 P6 | 遗留树处置 | **已实现（删除）** | 删除 21 个不可达遗留视图/组件（含 2 个间接依赖）；`format.ts`/`tool-config.ts` 接入字典；中文 grep 门禁 `scripts/check_i18n.sh` |
| 中文验收 grep 门禁 | 裸汉字只在字典与测试夹具 | **已实现** | `./scripts/check_i18n.sh` 输出 `i18n gate: OK` |
| 配置 P0 · 健康徽章 | 模型/MCP 健康四档 | **已实现** | 后端新增 `status`（unknown/healthy/degraded/failing）、`last_error`、`checked_at`、`latency_ms` 与 `/model-profiles/{id}/health`、`/mcp-servers/{id}/health`；前端列表与编辑器显示 |
| 配置 P0 · 测试回显 | 返回并显示 latency + reply + 实际参数 | **已实现** | 后端 model probe 详情含 `reply`、`effective`，validation 详情含 `latency_ms`；前端 Models 页展示 |
| 配置 P0 · 密钥语义 | 只写、只回脱敏、不回填 | **已实现** | 前端按已配置/未配置区分占位符并提示尾号；后端仍不返回密钥 |
| 配置 P0 · 任务详情 Tab | 概览/对话/意图/证据/报告 + `can_*` 门控 | **已实现** | 任务列表可打开详情面板；控制按钮复用后端 `can_*` 标志；意图页显式标注“非双图事实源” |
| 配置 P0 · 对话 Markdown + 工具卡 | Markdown 渲染、工具调用卡片 | **已实现** | 无依赖安全 Markdown 组件；对话消息按 Markdown 渲染；按 `toolRunIds` 展示工具卡并可跳转到工具页 |
| 双图 M1 | v16 schema、Go API、BFF 图路由、hint 写入口、前端图视图 | **已实现** | `internal/blackboard/graph.go`（v16、边校验、hint/asset/anchor、`GraphSnapshot`）、`cobble graph export`/`wb-graph`/`wb-hint-add`；BFF `GET /api/v1/workbench/graph` 与 `POST /api/v1/workbench/hints`；前端“图谱”路由（分层 SVG + 检视器 + 提示表单）；reason/recovery/bootstrap prompt 注入 Hints/Graph；测试见 `internal/blackboard/graph_test.go`、`control-plane/tests/test_workbench_graph.py`、`internal/state/orchestrator_test.go` |
| 配置 P1 | 模型字段补齐（format/thinking/request timeout/限速/代理/is_default/scope）、模型发现、分层覆盖、工具 Schema 表格、滚动三件套 | **未开始** | 下一波次（W3） |
| 命名 P4–P8 | harness 目录/profile、npm scope、env 别名、DB 复制迁移、提示词/文档收尾 | **未开始** | 按 W2–W4 推进；旧 DB 与旧 profile 不删除 |
| DSH 基座 | 不迁基座、不 fork、只读镜像 | **决策已落** | ADR-0033；无代码变更 |

## 本轮门禁结果

- `tools/bin/go vet ./...`、`tools/bin/go test -count=1 ./...`：通过。
- `cd control-plane && .venv/bin/python -m pytest -q`：全量通过。
- `cd frontend && tsc -p tsconfig.json --noEmit`：通过。
- `cd frontend && vitest run`：7 文件 / 41 测试通过。
- `cd frontend && vite build`：通过，产出 `frontend/dist`。
- `./scripts/check_i18n.sh`：`i18n gate: OK`。

## 明确未做 / 风险

- 命名 P4–P8 未做：harness 目录/profile/patch、npm scope 与 lockfile、control-plane env 别名层、DB 文件名复制迁移、提示词与操作文档仍在旧命名。当前 `rg -i cairn` 仍会命中这些未迁移面，最终白名单要到 P8 后才能生效。
- Playwright 5 个脚本尚未替换文本选择器，中文界面下旧断言会失效（P5）。
- 双图 M2/M3 未开始；BFF `task_intents` 仍作为执行日志保留，未接入图视图。M1 的图视图暂用分层 SVG 与全量快照，游标分页和交互增强属于 M2。
- 模型 P1 字段（format/thinking/is_default/限速/代理/scope 表单、模型发现、分层覆盖）未实现。
- 旧 DB、旧 profile、旧 env 的兼容迁移（P4/P6/P7）未实施；当前不主动删除任何历史数据。
