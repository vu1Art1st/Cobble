# 阶段 5 / Tier 1 收口发布说明

> 版本：Cobble 0.1.0（Tier 1 RC，phase-5）  
> 构建标识：`build_id` 取自当前 Git commit（工作台 About/健康/条款 API 展示）；发布归档名 `Cobble-<rev>-linux-<arch>.tar.gz`  
> 日期：2026-12-20（Asia/Shanghai）  
> 范围：Tier 1 收口（非 Tier 2/渗透测试域）。完整关账见 `docs/prtseek-replication/status/phase-5.md`。

## 亮点

- **Core 权威模型与韧性**：统一 Agent model profile（密钥只写/secret 引用）、有序池/故障转移、硬/软熔断+
  冷却（1/5/30min）、429 配额归一化、安全窗口重试/流后不重放、共享滚速限速、健康四档、逐 attempt 用量、
  思考强度探测、稳定提示词前缀、DeepSeek Flash Chat/Responses 协议完整性适配（协议替身测试）。
- **对话/题库长尾**：审批旁路无工具问答 `/btw`（独立预算/超时/并发/取消/面板）；会话置顶/级联删除
  （运行拒绝/工作区清理/隔离）；提示词变量（Now/NowTurn/AgentKey/Workspace）+校验/预览/runtime 渲染；
  CTFd 安全拉题+题库 JSON 导出/导入；安全自动 ZIP 归档（4h/timeout/显式，排除 `.research`/隐藏/凭据/
  符号链接，数量/大小上限）。
- **可靠性**：Traffic FTS5（v21+回填/触发器/LIKE 回退）；MCP 连接池（stdio/http/sse 复用+TTL+清理）；
  代理流式 Tee（SSE 逐块，HTTPS 流式 chunked）；compaction+研究记忆长程测试。
- **安全/清理**：认证默认启用、会话撤销其他/全部、CSRF/Origin/限速/Basic Auth、132MiB 请求体上限；
  修复幂等回放安全头；旧 BFF MCP/AgentProfile/评审写 API 410；legacy-agents 只读；旧工具页兼容分区移除。
- **基准/CI/发布**：6 个合成/本地 fixture 的 CTF Agent 基准（fake 正向 5/5 + 负对照识别伪完成；真实模型 pending）；
  GitHub Actions CI + 本地 `scripts/ci_gate.sh`；发布包构建/解包验证通过；AGPL/来源/条款入口。

## 升级步骤（简版）

1. 备份 `var/data/cobble.db`、`control-plane/data/cobble.sqlite3`、`var/data/sessions`、`var/data/workspace`、
   `var/data/library`、`var/data/archives`、`var/data/master.key`、`cobble.env`（详见 `deploy/README.md`）。
2. 更新源码/二进制，执行 `./start.sh build` 与 `./scripts/ci_gate.sh`（或 CI）。
3. 启动后 core 自动执行 schema v17–v20 → v21（增量）；旧数据可读。
4. 迁移旧 BFF 配置（默认 dry-run，确认后 `--apply`）：
   - `cd control-plane && .venv/bin/python -m cobble.legacy_mcp_migrate --control-plane-db data/cobble.sqlite3 --core-url http://127.0.0.1:8766`
   - `cd control-plane && .venv/bin/python -m cobble.legacy_model_migrate --control-plane-db data/cobble.sqlite3 --core-url http://127.0.0.1:8766`
5. 验证登录/Agent 对话/工具审批/模型页/旧任务报告/证据页/Contest Auto；按需配置 HTTPS 反代与认证
   （`deploy/README.md`, `deploy/Caddyfile.example`, `deploy/nginx.conf.example`）。
6. 回滚：恢复升级前备份并回退旧二进制；旧版本忽略新增表/列。

## 兼容/移除声明

- 旧 BFF **MCP/AgentProfile 写 API** 与 MCP 工具评审/调用写接口已返回 **410 `legacy.api_removed`**；
  读接口仅保留旧任务/报告/证据兼容解析。旧工具页兼容分区从导航移除，`legacy-agents` 只读；
  `agent-tools`/`agent-settings` 深链别名保留并指向合并页。
- 旧 BFF **ModelProfile 写 API** 保留兼容窗口，响应带 `Deprecation/Sunset/Warning`；新 Agent/Models 页面
  不使用它。**计划兼容窗口后移除；当前并非只读**（偏差已记录）。请用 `legacy_model_migrate` 迁移到 core。
- 新模型配置请使用 core `/api/v1/agent/model-profiles`；新角色编辑 core `/api/v1/agent/roles`。

## 已知限制/待条件项（不宣称完成）

- 真实模型联调、真实模型 CTF 基准、真实 4h 实跑/成本：无凭据/网络条件，**pending**；`run_bench.py --mode real`
  无凭据时明确 exit 2，不伪造。
- 法务/负责人《使用条款》签核 **pending**（工程定稿；不得宣称已批准）。
- prtseek 实机参考截图未生成（无构建/C 环境，不下载第三方素材）；保留 `var/evidence/prtseek-reference/NOTE.md`。
- Frida legacy 会话统一未完成（core 仅 frida_preflight/frida_ps；其余明确不可用）；LLM 裁判真实模型质量/
  `accepted` 平台回执关联未做真实评估；浏览器 CDP 拦截未统一；完整归档恢复未实现（Tier 2）。
- Docker 镜像未在本轮构建验证（Dockerfile 已更新 Go 1.26/vendor）；systemd 文件保留未实机重跑；
  native 发布包/解包验证通过。
- 03a 全部像素/动效/键盘/A11y 细节未逐条完成；关键主题/布局/响应式/焦点/触控回归已通过。

## 合规与源码

- 许可：AGPL-3.0（`LICENSE`、`NOTICE`、`docs/licensing/provenance.md`、`docs/THIRD_PARTY_NOTICES.md`）。
- 品牌/素材：`docs/legal/BRAND_AND_ASSETS.md`；未包含 PRTS/prtseek 品牌、第三方截图或原《使用须知》。
- 条款：`docs/legal/TERMS_OF_USE.md`（工程定稿，**法务/负责人签核 pending**）；页面/API 提供条款与源码入口。
- 源码提供：发布包包含源码与构建材料；工作台“关于/源码与许可”提供入口（`COBBLE_SOURCE_URL` 可配置）。
- 报告/证据索引：`docs/README.md`、`docs/prtseek-replication/status/phase-5.md`、`phase-5-benchmark.md`、
  `docs/SECURITY_AUDIT_PHASE5.md`、`deploy/README.md`。
