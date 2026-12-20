# 阶段 5 / Tier 1 收口发布说明

> 版本：Cobble 0.1.0（Tier 1 RC，phase-5 + 最终复核 P1 修复）
> 构建标识：`build_id` 取自当前 Git commit（工作台 About/健康/条款 API 展示）；发布归档名 `Cobble-<rev>-linux-<arch>.tar.gz`（`<rev>` 为最终提交 short rev）
> 日期：2026-12-20（Asia/Shanghai）
> 范围：Tier 1 收口（非 Tier 2/渗透测试域）；全量工作台发布包；完整关账见 [`docs/prtseek-replication/status/phase-5.md`](prtseek-replication/status/phase-5.md)、最终复核与补记 [`phase-5-final-review.md`](prtseek-replication/status/phase-5-final-review.md)、基准 [`phase-5-benchmark.md`](prtseek-replication/status/phase-5-benchmark.md)、安全审计 [`SECURITY_AUDIT_PHASE5.md`](SECURITY_AUDIT_PHASE5.md)。

## 收口口径与未闭合条件（先读）

**本版本为“Tier 1 功能/代码收口 + 条件 RC”**，不是无条件全绿发布：
- 已完成：P1 复核项修复（全量工作台发布包/工作台检查/hash；Models 凭据引用与 `max_retries=0`；`run.finished` 终态事件顺序）；真实模型 6 题基准（5/5 正向、负对照不伪造、0 false completion）；全量工作台包构建/解包/实际启动验证；本地全量门禁；CI 配置。
- 仍 pending/条件（不宣称完成）：法务/负责人《使用条款》签核；远端 GitHub Actions CI 实跑；Docker 镜像构建/systemd 实机；真实模型 4h 长跑/真实比赛/多 Agent/取消恢复基准与真实成本；prtseek 实机参考截图；03a 全部像素/动效/键盘/A11y 细节；Frida 会话统一、LLM 裁判真实模型评估、`accepted` 平台回执关联、浏览器 CDP 拦截、完整归档恢复。
- 兼容窗口：旧 BFF ModelProfile 写 API 仍可用（已 deprecated，新 Agent/Models 不使用；不双写旧 BFF 事实）；旧 BFF sessions/turns/DSH 诊断 API 保留兼容面。建议在明确窗口后只读/移除或保持文档标注。
- 发布前建议在目标环境补跑：`playwright-agent-phase5.mjs`（本次未重跑全部 Playwright）、远端 CI、Docker/systemd（如发布范围包含）。

## 亮点

- **Core 权威模型与韧性**：统一 Agent model profile（密钥只写/secret 引用）、有序池/故障转移、硬/软熔断+冷却（1/5/30min）、429 配额归一化、安全窗口重试/流后不重放、共享滚动限速、健康四档、逐 attempt 用量、思考强度探测、稳定提示词前缀、DeepSeek Flash Chat/Responses 协议完整性适配（协议替身测试）。Models 页已接入 core（CRUD/测试/发现/健康/默认/池/用量/角色绑定/legacy 分区）；旧 BFF ModelProfile 提供一次性迁移命令。
- **对话/题库长尾**：审批旁路无工具问答 `/btw`（独立预算/超时/并发/取消/面板）；会话置顶/级联删除（运行拒绝/工作区清理/隔离）；提示词变量（Now/NowTurn/AgentKey/Workspace）+校验/预览/runtime 渲染；CTFd 安全拉题 + 题库 JSON 导出/导入；安全自动 ZIP 归档（4h/timeout/显式，排除 `.research`/隐藏/凭据/符号链接，数量/大小上限）。
- **可靠性**：Traffic FTS5（v21+回填/触发器/LIKE 回退）；MCP 连接池（stdio/http/sse 复用+TTL+清理）；代理流式 Tee（SSE 逐块，HTTPS 流式 chunked）；compaction+研究记忆长程测试。
- **安全/清理**：认证默认启用、会话撤销其他/全部、CSRF/Origin/限速/Basic Auth、132MiB 请求体上限；修复幂等回放安全头；旧 BFF MCP/AgentProfile/评审写 API 410；legacy-agents 只读；旧工具页兼容分区移除。
- **最终复核 P1 修复**：① 发布包改为全量工作台包并实测解包启动；`workbench_check` 缺失不再当通过；由最终提交构建、sha 在 `dist/*.sha256`；② Models 页保留 `env:`/`secret:` 引用；内置 `default`/`fake` 只读；`max_retries=0` 不再被改成 3；③ `run.finished` 先于终态 run 可见，订阅者在终态后唤醒；补终态不变量测试与有界重试。
- **基准/CI/发布**：6 个合成/本地 fixture 的 CTF Agent 基准；fake 5/5 + 负对照识别；**真实模型 5/5 正向、负对照不伪造、0 false completion、98 工具调用（16 探索性失败）、约 1.07M tokens/cache_read 400k、198.3s**；真实模式自动放行隔离 fixture 的审批（不改变产品审批策略）；GitHub Actions CI + 本地 `scripts/ci_gate.sh`；**全量工作台**发布包构建/解包/工具链/平台/worker/工作台（health、页面 200、未认证 401、auth status、stop）验证通过。

## 全量工作台发布包

- 产出：`dist/Cobble-<rev>-linux-<arch>.tar.gz` + `.sha256`（构建提交 = 最终 HEAD；归档名含短 rev；sha 为发布附件，不写入 Git，避免构建后 docs-only 提交导致 hash/HEAD 再次失配）。
- 内容：core/Contest Auto、worker 22 工具链、`control-plane/`（BFF 源码/配置/迁移/`uv.lock`/测试）、`frontend/`（源码 + 预构建 `frontend/dist/`）；**不含** `.venv`/`data`/`node_modules`/`var`/`cobble.env`/cookies/数据库/凭据/第三方素材；未跟踪阶段提示词资料不进入包。
- 运行：解包后 `./start.sh build && ./start.sh check && ./start.sh workbench --no-build`；控制面需要 `uv` + Python 3.14（`uv run --locked --no-dev cobble-api` 自动创建 `.venv` 并装锁定依赖，首次需网络或 uv 缓存）；前端已预构建；core/Contest Auto 不依赖 `uv`/node。
- 发布前自检：`COBBLE_RELEASE_CHECK_PORT=18085 bash scripts/package_release.sh`；脚本现在会验证解包后的全量工作台与未认证 401；`./start.sh check` 在缺工作台前置时返回非 0。
- Docker 仍只构建 Contest Auto core 镜像（不包含 BFF/前端）；本环境未构建验证。

## 升级步骤（简版）

1. 备份 `var/data/cobble.db`、`control-plane/data/cobble.sqlite3`、`var/data/sessions`、`var/data/workspace`、`var/data/library`、`var/data/archives`、`var/data/master.key`、`cobble.env`（详见 `deploy/README.md`）。
2. 更新源码/二进制，执行 `./start.sh build` 与 `./scripts/ci_gate.sh`（或 CI）。
3. 启动后 core 自动执行 schema v17–v20 → v21（增量）；旧数据可读。
4. 迁移旧 BFF 配置（默认 dry-run，确认后 `--apply`）：`cobble.legacy_mcp_migrate` / `cobble.legacy_model_migrate`（详见 `deploy/README.md` §5）。
5. 验证登录/Agent 对话/工具审批/模型页/旧任务报告/证据页/Contest Auto；按需配置 HTTPS 反代与认证（`deploy/README.md`、`Caddyfile.example`、`nginx.conf.example`）。
6. 回滚：恢复升级前备份并回退旧二进制；旧版本忽略新增表/列。

## 兼容/移除声明

- 旧 BFF **MCP/AgentProfile 写 API** 与 MCP 工具评审/调用写接口已返回 **410 `legacy.api_removed`**；读接口仅保留旧任务/报告/证据兼容解析。旧工具页兼容分区从导航移除，`legacy-agents` 只读；`agent-tools`/`agent-settings` 深链别名保留并指向合并页。
- 旧 BFF **ModelProfile 写 API** 保留兼容窗口，响应带 `Deprecation/Sunset/Warning`；新 Agent/Models 页面不使用它。**计划兼容窗口后移除；当前并非只读**（偏差已记录）；请用 `legacy_model_migrate` 迁移到 core。
- 新模型配置使用 core `/api/v1/agent/model-profiles`；新角色编辑 core `/api/v1/agent/roles`。

## 已知限制/待条件项（不宣称完成）

- 真实模型 4h 实跑/真实比赛/多 Agent/取消恢复基准/真实成本：仍 pending；本次只完成 6 题单次真实模型基准（5/5 正向、负对照不伪造）。
- 法务/负责人《使用条款》签核 **pending**（工程定稿；不得宣称已批准）。
- prtseek 实机参考截图未生成（无构建/C 环境，不下载第三方素材）；保留 `var/evidence/prtseek-reference/NOTE.md`。
- Frida legacy 会话统一未完成（core 仅 frida_preflight/frida_ps；其余明确不可用）；LLM 裁判真实模型质量、`accepted` 平台回执关联未做真实评估；浏览器 CDP 拦截未统一；完整归档恢复未实现（Tier 2）。
- Docker 镜像未构建验证；systemd 文件保留未实机重跑；全量 native 发布包/解包工作台验证通过。
- 03a 全部像素/动效/键盘/A11y 细节未逐条完成；关键主题/布局/响应式/焦点/触控回归已通过。
- 独立复核 P2 项未全部修复（旧 BFF ModelProfile 双权威窗口、有效模型缺失静默回退、归档/分页/去重/超时等测试缺口、FTS 混合检索、MCP 池 key/竞态、132MiB 分块、CSP unsafe-inline、Basic Auth 找回、CI Playwright 范围、基准证据语义等）；详见 `phase-5-final-review.md` §4。

## 合规与源码

- 许可：AGPL-3.0（`LICENSE`、`NOTICE`、`docs/licensing/provenance.md`、`docs/THIRD_PARTY_NOTICES.md`）。
- 品牌/素材：`docs/legal/BRAND_AND_ASSETS.md`；未包含 PRTS/prtseek 品牌、第三方截图或原《使用须知》。
- 条款：`docs/legal/TERMS_OF_USE.md`（工程定稿，**法务/负责人签核 pending**）；页面/API 提供条款与源码入口。
- 源码提供：发布包包含 core/worker/control-plane/frontend 源码与构建材料（不含 `.venv`/`node_modules`/预装依赖）；工作台“关于/源码与许可”提供入口（`COBBLE_SOURCE_URL` 可配置）。
- 报告/证据索引：`docs/README.md`、`docs/prtseek-replication/status/{phase-1..5,phase-5-final-review,phase-5-benchmark}.md`、`docs/SECURITY_AUDIT_PHASE5.md`、`deploy/README.md`。
