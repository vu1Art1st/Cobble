# Cobble 部署、升级与回滚

> 适用版本：阶段 5 / Tier 1 收口（schema v21，2026-12）。工程说明，不替代法务意见。

## 1. 运行拓扑与威胁模型

- **Cobble core**（`cobble serve` / `./start.sh workbench` 启动）默认只监听
  `127.0.0.1:8766`，持有 Agent 会话、工具审批、证据、模型 profile/健康/用量、题库、工作区与
  审计的**唯一写权限**。不要把 core 端口直接暴露到公网或不可信局域网。
- **control-plane BFF**（`127.0.0.1:8765`）是浏览器唯一入口：认证（默认启用）、同源同站代理、
  CSRF/Origin、登录限速、安全响应头、可选 HTTP Basic Auth、旧任务/报告兼容读取面。BFF 不是
  Agent/模型/工具事实权威，不双写 core。
- `COBBLE_AUTH_DISABLED=1` 只允许显式测试/开发使用；启动时会 WARN，不得用于比赛/生产。
- 对外发布必须经 TLS 反向代理（Caddy/nginx 示例见同目录）。代理必须传递原始 `Host` 与
  `X-Forwarded-Proto: https`，避免 BFF 的 Origin 同源检查误判并让会话 Cookie 带 `Secure`。
  仅信任本机/受控反向代理写入的 `X-Forwarded-*`；不要允许公网客户端绕过代理直连 BFF。
- 多用户/RBAC/SSO 不是 Tier 1 目标；当前为单本地管理员账号 + 可撤销服务端会话。

## 2. 首次初始化与认证

1. 生成 `cobble.env`（`cp deploy/cobble.env.example cobble.env; chmod 600 cobble.env`），至少设置
   平台、模型与运行目录变量。不要把该文件提交 Git。
2. `./start.sh workbench --no-build`（或 systemd/`deploy/run-native.sh`）；打开工作台。
3. 首次进入 `#setup`，阅读并同意《使用条款》，设置管理员密码（≥8 位、非常见口令、至少两类字符）。
   API：`POST /api/v1/auth/init` 需要 `terms_accepted=true`；仅未初始化时可调用（并发冲突 409）。
4. 登录后可在“设置 → 认证与账号”查看/撤销其他会话或全部登出；改密会撤销所有旧会话。
5. 可选 Basic Auth 在“设置 → Basic Auth”启用；启用后浏览器会对静态和 API 都发起 Basic 质询，
   与会话认证叠加，写请求仍需会话 CSRF。务必在 TLS 下启用，并注意不要把浏览器自锁（先保存会话/凭据）。
6. 条款签核状态：`docs/legal/TERMS_OF_USE.md` 目前为**工程定稿、法务/负责人签核 pending**；
   页面展示不等于已获法务批准。

## 3. HTTPS 反向代理

- Caddy：参考 `deploy/Caddyfile.example`，把 `cobble.example.test` 与 TLS 证书换为真实域名。
- nginx：参考 `deploy/nginx.conf.example`；保持 `Host`、`X-Forwarded-Proto https`，
  `proxy_buffering off`（SSE/Agent 流式）、`client_max_body_size 132m`（BFF 会拒绝更大的请求体，
  且 core 对上传/题库有更小上限）。
- BFF 默认只绑本机：`COBBLE_SERVER_HOST=127.0.0.1`；core 只绑本机：
  `COBBLE_AGENT_ADDR=127.0.0.1:8766`。不要把两者直接发布。
- Cookie 在 HTTPS（含 `X-Forwarded-Proto: https`）下自动加 `Secure`；`HttpOnly`、`SameSite=Lax`
  始终启用；无 CORS 通配。

## 4. 备份与恢复

需要备份的持久状态：

- `control-plane/data/cobble.sqlite3`（BFF 安全域：账号/会话/旧任务与报告兼容数据）；
- `var/data/cobble.db`（core：Agent/工具/证据/模型 profile/健康/用量/题库/流量/审计）；
- `var/data/sessions/`（会话 workspace/uploads/artifacts/evidence/transcript/.research）；
- `var/data/workspace/`、`var/data/library/`、`var/data/archives/`（全局工作区、题库材料、自动 ZIP）；
- `var/data/master.key`（或显式 `COBBLE_MASTER_KEY`）与 `cobble.env`（权限 600）；
- 若使用 DSH 诊断，另备份 `var/dsh-home/`。

建议停服或用 SQLite 在线备份：

```bash
mkdir -p var/backup/$(date +%Y%m%d-%H%M%S)
sqlite3 var/data/cobble.db ".backup 'var/backup/<stamp>/cobble.db'"
sqlite3 control-plane/data/cobble.sqlite3 ".backup 'var/backup/<stamp>/control-plane.sqlite3'"
tar -czf "var/backup/<stamp>/files.tgz" var/data/sessions var/data/workspace var/data/library var/data/archives
```

恢复：停止服务，恢复数据库与文件，再启动并核对 `GET /api/v1/health`、登录、会话列表和审计链
（core `GET /api/v1/agent/audit/verify`）。密钥文件丢失会导致 core secret store 中模型凭据不可解密，
需重新写入凭据，不能恢复密文为明文。

## 5. 升级与回滚（schema v17–v20 → v21）

1. 备份（见 §4）。
2. 更新源码/二进制后运行 `./start.sh build`、`./scripts/ci_gate.sh`（或 CI）。
3. 首次启动自动迁移到 **v21**：新增模型 profile 元数据列、健康/用量/思考探测/可选原始记录、会话置顶、
   `/btw`、归档、流量 FTS5（含旧流量回填）等，**只做增量**；v17–v20 数据保持可读。
4. 验证：`schema_version=21`、登录、Agent 对话/工具/审批、旧任务/报告/证据页、Contest Auto
   （`cobble run` / mock e2e）不回归。
5. 回滚：用升级前备份恢复 `var/data/cobble.db` 并回退到旧二进制；旧版本会忽略新增表/列。
   若只需退回数据且保留新库，不要删除 FTS/新表，旧版本可继续读取原表。

### 旧 BFF 兼容迁移命令

- 旧 BFF MCP 配置 → core MCP：
  `cd control-plane && .venv/bin/python -m cobble.legacy_mcp_migrate --control-plane-db data/cobble.sqlite3 --core-url http://127.0.0.1:8766`（默认 dry-run，`--apply` 写入，`--report` 保存无密钥报告，`--rollback-report --apply` 回滚）。
- 旧 BFF ModelProfile → core Agent 模型 profile：
  `cd control-plane && .venv/bin/python -m cobble.legacy_model_migrate --control-plane-db data/cobble.sqlite3 --core-url http://127.0.0.1:8766`（默认 dry-run；密钥只映射为 `secret:<name>` 引用，不迁明文；失败清单/幂等/回滚同上）。
- 两个命令都只读旧库、不向日志/报告写密钥值；旧 BFF 的 MCP/AgentProfile **写 API 已返回 410**，读接口仅保留给旧任务/报告；旧 ModelProfile 写接口已标 deprecated（响应带 Deprecation/Sunset/Warning），新页面已切换到 core Agent profiles。
- 迁移后旧 BFF 写接口不再写入 core 事实；不要双写。

## 6. 发布包与自检

- **全量工作台发布包**：`scripts/package_release.sh`（需要已安装离线工具链 `tools/bin` 与 `tools/opt/static-cli`；产出
  `dist/Cobble-<rev>-linux-<arch>.tar.gz` 与同目录 `.sha256`）。包内包含 core/Contest Auto、worker 22 工具链、
  `control-plane/`（BFF 源码/配置/迁移/`uv.lock`/测试）与 `frontend/`（源码 + 预构建 `frontend/dist/`）；
  **不包含** `control-plane/.venv`、`control-plane/data/`、`frontend/node_modules/`、`var/`、`cobble.env`、cookies、
  数据库、第三方素材；`package_release.sh` 会校验 manifest 并拒绝这些运行期/依赖/密钥状态；提示词资料
  阶段提示词 `docs/prtseek-replication/prompts/phase-{1..5}.md` 已纳入版本控制并随 docs 进入发布包（内部开发资料）。
- 解包后直接运行：`./start.sh build && ./start.sh check && ./start.sh workbench --no-build`。控制面通过
  `uv run --locked --no-dev cobble-api` 启动（需安装 `uv` 与 Python 3.14；首次会创建 `control-plane/.venv` 并从
  PyPI/配置镜像装锁定依赖，需网络或 uv 缓存；也可提前在 `control-plane/` 执行 `uv sync --locked --no-dev`）。
  前端已含预构建 `dist/`；若要改前端再执行 `cd frontend && pnpm install && pnpm run build`。core Agent/Contest Auto
  不依赖 `uv`/node，仍可单独运行；`./start.sh check` 现在在工作台前置缺失时返回非 0（不再把缺失当通过）。
- 发布脚本验证（从解包产物实际运行）：core 构建、`tools/cobble-toolcheck`、mock 平台连通与 `./start.sh check`、
  worker 测试、**全量工作台**（`start.sh workbench --no-build` → `/api/v1/health`、页面 HTTP 200、未认证
  `/api/v1/agent/*` 401、`/api/v1/auth/status` 可读、`start.sh stop` 清理）。
- 构建提交/哈希：发布归档名含 `git rev-parse --short=12 HEAD`；由**最终提交**构建后 `sha256` 写入同目录
  `.sha256`（发布附件，不写入 Git，避免产生构建后 docs-only 提交导致 hash 与 HEAD 再次失配）；本文件/发布说明
  不内嵌固定 hash，以 `dist/Cobble-<rev>-linux-<arch>.tar.gz.sha256` 为准。
- 发布前禁止提交 `var/`、`bin/`、`frontend/dist/`、`control-plane/data/`、`*.db`、`cobble.env`、`cookies.json`、
  `node_modules/`、`tools/python` 等运行期/大件资产；`package_release.sh` 会校验并拒绝 `task/` 等。
- 源码与许可：`LICENSE`（AGPL-3.0）、`NOTICE`、`docs/licensing/provenance.md`、`docs/THIRD_PARTY_NOTICES.md`、
  `docs/legal/TERMS_OF_USE.md`、`docs/legal/BRAND_AND_ASSETS.md`；网络服务页面“关于/源码与许可”提供条款与源码入口。
- Docker：`deploy/Dockerfile` 只构建 Contest Auto 核心执行镜像（Go 1.26 build stage，非 root 运行）；它不包含
  workbench BFF/前端。Workbench 请用全量 native 发布包或源码部署 + native/systemd + TLS 反代；`package_release.sh`
  的 native 包包含工作台，但不包含 Docker 镜像。若环境没有 Docker/未验证镜像，在门禁/状态文档记录为未验证环境项。
- systemd：参考 `deploy/cobble.service`；生产建议设置记忆/CPU/进程限制，并把 `cobble.env` 权限设为 600。
