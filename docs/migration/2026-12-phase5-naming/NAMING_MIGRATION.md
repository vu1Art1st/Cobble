# 2026-12 第五阶段 Cairn→Cobble 命名迁移记录

> 一次性迁移记录；长期规则见 ADR-0032 与 `AGENTS.md`。状态：已实施，别名层保留一个发布周期（约 4–6 周），移除别名是后续单独变更。

## 1. 已切换的名称

| 面 | 旧 | 新 |
|---|---|---|
| 控制面环境变量 | `CAIRNRE_<GROUP>_<KEY>` | `COBBLE_<GROUP>_<KEY>` |
| 控制面配置文件 | `CAIRNRE_CONFIG_FILE` | `COBBLE_CONFIG_FILE` |
| 控制面默认数据库 | `control-plane/data/cairnre.sqlite3` | `control-plane/data/cobble.sqlite3` |
| DSH profile | `cairn-sdk` / `cairn-headless` | `cobble-sdk` / `cobble-headless` |
| DSH patch | `harness/patches/cairn-*.yml` | `harness/patches/cobble-*.yml` |
| 提示插件 | `harness/plugins/cairn-prompt`（`@cairnre/dsh-prompt`） | `harness/plugins/cobble-prompt`（`@cobble/dsh-prompt`） |
| provider / model id | `cairn-mock` | `cobble-mock` |
| harness 环境变量 | `CAIRN_MOCK_*` / `CAIRN_STRATA_*` / `CAIRN_PROMPT_STATE_PATH` | `COBBLE_MOCK_*` / `COBBLE_STRATA_*` / `COBBLE_PROMPT_STATE_PATH` |
| prompt state 目录 | `$DSH_HOME/cairn-prompt/` | `$DSH_HOME/cobble-prompt/` |
| npm 包 | `cairnre-frontend`、`cairnre-harness`、`dsh-profile-cairn-*` | `cobble-frontend`、`cobble-harness`、`dsh-profile-cobble-*` |
| 前端构建变量 | `VITE_CAIRN_PROXY_TARGET` / `VITE_CAIRN_API_BASE` | `VITE_COBBLE_PROXY_TARGET` / `VITE_COBBLE_API_BASE` |
| 前端符号 | `CairnApiError` | `CobbleApiError` |
| 响应头 | `X-Cairn-Artifact-SHA256` | `X-Cobble-Artifact-SHA256`（双写、双读） |
| localStorage | `cairnre-workspace` / `cairnre-tool-config-draft` | `cobble-workspace` / `cobble-tool-config-draft`（读旧写新） |
| 提示词产品名 | `CairnRE` | `Cobble`（`prompts.lock.json` 与 golden 哈希同步更新） |

Go core、worker、`scripts/` 的业务命名没有 Cairn 残留；core 只通过控制面/CLI 名称变化被间接影响。

## 2. 兼容与回滚

- **环境变量**：`COBBLE_*` 优先；只设旧名时仍生效并记录 WARN；新旧同时设置且值不同时以新名为准并 WARN。`start.sh` 的 `/proc/<pid>/environ` 端口反查同时读两个前缀。
- **数据库**：新默认文件不存在且旧文件存在时，回退使用旧库并 WARN；显式迁移用 `scripts/migrate_control_plane_db.sh`：先复制到 `var/backup/`，再复制到新名并校验哈希，**不删除旧库**。
- **DSH profile**：新目录缺失但旧目录存在时运行时回退到旧 profile 并 WARN；`/api/v1/harness/diagnostics` 返回 warning 迁移提示，不报错。旧目录保留一版。
- **provider id**：历史 `model_calls`/usage 行不改写，只在新调用使用 `cobble-mock`。
- **Harness 环境变量**：`start.sh` 把旧 `CAIRN_MOCK_*` 等映射到新变量并 WARN；patch 内部也先读新名再读旧名。
- **前端**：`VITE_COBBLE_*` 优先；旧 localStorage 键初始化时迁移到新键；`X-Cobble` 与 `X-Cairn` SHA256 头都接受。
- 回滚 P1–P5 可直接 `git revert`；别名层与旧数据文件是回滚保险；移除别名需另行确认。

## 3. 验证

- `rg -i cairn`：剩余命中只应为历史文档（`PROJECT_HISTORY.md`、ADR-0001–0030、`docs/migration/`）、本方案/状态文档，以及上述兼容别名代码与测试。
- 旧 env：只设 `CAIRNRE_SERVER_PORT` 启动，WARN 且端口生效；新旧同时设置以 `COBBLE_SERVER_PORT` 为准（`tests/test_settings.py`）。
- 旧库：仅存在 `cairnre.sqlite3` 时回退并 WARN；新库存在时走新库（`tests/test_settings.py`）。
- 旧 profile：仅存在 `profiles/cairn-sdk` 时 diagnostics 给出 warning + 迁移提示（`tests/test_harness_diagnostics.py`）。
- 前端：`tsc`、`vitest`、`vite build`；控制面全量 pytest；Go vet/test；`start.sh build/status`（bash+zsh）；`scripts/check_i18n.sh`；harness 插件 selftest。
