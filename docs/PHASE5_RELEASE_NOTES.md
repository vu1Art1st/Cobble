# 第五阶段前置专项发布说明

> 日期：2026-12-18。范围：按 `docs/PHASE5_PREP_PLAN.md` 与 ADR-0031/0032/0033 实施的可交付部分。
> 本说明区分**已交付**与**明确未完成**；未完成项不视为已验收。

## 已交付

### 1. 架构决策（ADR-0031/0032/0033）

- ADR-0031：双图边界与单写者。图事实只由 core `internal/blackboard` 写；BFF/frontend 只读；BFF `task_intents` 不是图事实；hint 是图 API 的唯一写入口。
- ADR-0032：Cairn→Cobble 命名统一与兼容窗口（一个发布周期，旧名回退并 WARN）。
- ADR-0033：不迁 DSH 基座、不 fork、只做模型运行时 + ACP/SDK + 只读会话镜像。

### 2. 命名统一（P1–P8）

- 控制面：`CairnError`→`CobbleError`，`CairnApiError`→`CobbleApiError`；环境变量改为 `COBBLE_<GROUP>_<KEY>` 并保留旧 `CAIRNRE_*` 回退 + WARN；配置文件名 `COBBLE_CONFIG_FILE`。
- 控制面默认数据库改为 `control-plane/data/cobble.sqlite3`。仅存在旧库时回退并 WARN；`scripts/migrate_control_plane_db.sh` 先备份到 `var/backup/` 再复制并校验哈希，不删旧库。
- Harness：profile/patch/plugin/provider/model 改为 `cobble-*`；npm 包名同步；旧 `CAIRN_*` harness 环境变量与旧 profile 目录回退并 WARN，diagnostics 给出迁移提示。
- 前端：`VITE_COBBLE_*`、`X-Cobble-Artifact-SHA256`（旧头兼容）、localStorage 旧键迁移读取。
- 提示词：common 发布 `1.0.1`（产品名 Cobble），旧 `1.0.0` 保持不可变；lock 与 golden 同步。
- 测试哨兵 `COBBLE_*_OK`/`*_MARKER`、Frida `cobble.java_smoke` 与模板锁同步。

### 3. 全中文界面（P0–P4、P5 部分、P6）

- 新增 `frontend/src/i18n/{index,zh,errors}.ts` typed 字典、约 180 条错误码中文映射 + 前缀回退；日期/数字统一 `Intl` zh-CN。
- 在线 11 个路由（含新增“图谱”）及 Shell/Primitives/Dialog/App 全部接入字典，CJK 字体与 `:lang(zh)` 排版覆盖，修复分隔符乱码。
- 删除 21 个不可达遗留视图/组件；遗留 helper 接入字典；`scripts/check_i18n.sh` 门禁通过。
- Playwright 5 个脚本的主要文本选择器已同步中文；`data-testid` 批量添加与旧 `playwright-workbench.mjs` 重写尚未完成。
- 已知遗留：错误的技术详情折叠目前只在 Workspace ErrorState 完整呈现；多数页面的 `message/hint/request_id` 仍随中文错误文本字符串展示，完整折叠区留待后续批次。

### 4. 双图（M1 全部 + M2 部分）

- 核心迁移 v16：`hints`、`graph_edges`、`challenge_assets`、`asset_anchors`、只读 `v_graph_nodes`。
- Go API：`AddEdge`（关系矩阵/端点存在/同题/自环校验）、`ListEdges`、`AddHint`、`ListHints`、`UpsertAsset`、`AnchorAsset`、`GraphSnapshot`/`ExportGraph`。
- 自动边：intent 创建写 `spawns`（及其来源 fact 的 `derived_from`）；fact 来源 `intent#id` 写 `yields`；candidate flag 依来源 fact 的 `yields` 写 `proves`。
- CLI：`cobble graph export --challenge <id> --format json`、`cobble graph hint-add`、`wb-graph`/`wb-hint-add`。
- BFF：`GET /api/v1/workbench/graph`（只读，按环境校验）、`POST /api/v1/workbench/hints`（唯一写入口）。
- 前端“图谱”页：分层 SVG、节点检视器、锚定资产、人工提示表单；中文界面。
- Prompt 注入：reason/recovery/bootstrap 的 system 侧 `## Hints`，user 侧 `## Graph` 摘要。
- M2 部分：artifact 链接自动 upsert `artifact` 资产并锚定 fact；challenge 导入附件自动 upsert `attachment` 资产；finding 节点接入图投影与 `proves` 边。

### 5. 配置（P0 全部 + P1 部分）

- 模型/MCP 健康四档（unknown/healthy/degraded/failing）、`last_error`、`checked_at`、`latency_ms`、`cooldown_until`（60s/5min/30min 退避）及 health 路由。
- 模型 probe 回显 `latency_ms`、`reply`、`effective` 参数；密钥占位语义按已配置/未配置区分。
- 任务详情 Tab（概览/对话/意图/证据/报告）+ `can_*` 门控；对话 Markdown 渲染与工具调用卡片。
- ModelProfile P1 字段：`format`、`thinking_type`、`request_timeout_seconds`、`rate_per_second`、`proxy`、`scope/project_id`、`is_default`；迁移 0030 加 `is_default` 唯一部分索引；默认模型切换/删除/清除保护；前端表单与模型发现按钮；report 执行路径使用 thinking_type 与请求超时。

## 明确未完成 / 后续

- 双图 M2 剩余：通用工具产出自动提取（非 artifact 的 file/endpoint/service/credential）、reopen 语义（solved→active 的显式外部反馈路径）、图视图游标分页与交互增强；M3（覆盖度、冷压缩、多目标、新 hint 唤醒）按方案后置评估。
- 配置 P1 剩余：`format` 在 core gateway 与 harness 两条执行路径的协议映射、Agent/任务级分层覆盖解析与“生效值来自哪一层”UI、工具参数 JSON Schema 表格、对话滚动三件套。
- 中文 P5 剩余：批量 `data-testid`；旧 `playwright-workbench.mjs` 按当前工作台重写；完整错误技术详情折叠区。
- 命名别名移除：等弃用窗口（约 4–6 周）结束后单独变更。

## 升级步骤

1. 备份现有 `control-plane/data/` 与 `var/dsh-home/`。
2. 旧控制面数据库可直接启动（回退 + WARN）；确认无误后执行 `scripts/migrate_control_plane_db.sh` 复制到 `cobble.sqlite3`。
3. 把 `harness/profiles/cobble-sdk` 复制到 `$DSH_HOME/profiles/cobble-sdk` 并安装依赖；暂不迁移时旧 `cairn-sdk` 仍可回退启动。
4. 更新 `cobble.env` 中控制面变量为 `COBBLE_*`（旧名仍会回退并 WARN），harness 变量为 `COBBLE_MOCK_*` 等。
5. 重新构建 `./start.sh build`，运行门禁（见 `docs/PHASE5_STATUS.md`）。
