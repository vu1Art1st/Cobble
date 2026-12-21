# 阶段 5 安全与可靠性审计（Tier 1 收口）

> 日期：2026-12-20；范围：认证/会话、旧 BFF 清理、模型配置/密钥、工具治理、网络/SSRF、工作区/题库/归档、
> 流量/MCP/代理、日志/审计脱敏、资源/取消/重启/并发。结论：**未发现未解决的已知高危阻断项**；环境/条件项见 §5。

## 1. 认证与网关

| 检查 | 结果 / 证据 |
|---|---|
| 默认启用认证，禁用仅显式开关且 WARN | 通过；`AuthService(disabled=...)` 默认 false；`COBBLE_AUTH_DISABLED=1` 启动 WARN（测试日志可见） |
| Cookie 属性（HttpOnly/SameSite=Lax/Secure on HTTPS） | 通过；`SET` 逻辑由 pytest 验证 `X-Forwarded-Proto: https` 时 Secure |
| 服务端可撤销会话、空闲/绝对 TTL、改密撤销全部 | 通过；pytest `test_auth.py`；新增 revoke-others/revoke-all 测试 |
| CSRF/Origin 同源 | 通过；写请求需会话 CSRF；新增端点测试缺 CSRF→403；跨源 Origin→403 |
| 登录限速（用户名+IP、IP 总量） | 通过；pytest 5 次/15 分钟与 IP 30 次逻辑 |
| Basic Auth 启用/401 质询/凭据/关闭/CSRF | 通过；独立 HTTP 客户端 pytest（`TTL`/静态与 API 401、启用后 CSRF 仍需）；Playwright 未启用以避免自锁，UI 有明确提示 |
| 密码策略/哈希/未知用户等价消耗/日志不含凭据 | 通过；scrypt 加盐/常量时间比较/无明文日志断言 |
| 安全响应头/CSP/无 CORS 通配/请求体上限 | 通过；CSP/XFO/Referrer/Permissions/COOP 保留；修复幂等响应回放丢失安全头问题；BFF 132MiB 体积上限 413 测试 |
| 路径穿越/越权/会话固定 | 工作区/题库路径拒绝 `..`/绝对/反斜杠/NUL/保留组件/符号链接；会话固定通过服务端新 token/CSRF 轮换；旧 BFF 会话/AgentProfile 无跨用户越权路径 |
| 错误不泄密/密钥不落日志 | 模型/CTFd/旧迁移错误经截断+脱敏；测试断言响应/审计/DB 不含 `sk-`/token/cookie；密钥只写 secret store |

## 2. 旧 BFF/工具治理清理

- `/api/v1/workbench/{mcp-servers,agent-profiles,mcp-tools}` 与 `/mcp-tool-calls` 的非 GET 请求在认证/CSRF 之后、
  路由校验之前统一返回 410 `legacy.api_removed`；旧 MCP/AgentProfile 兼容写测试已移除或改为清理断言。
- 旧 BFF ModelProfile 写接口保留兼容窗口并带 `Deprecation/Sunset/Warning`（可工作但不再被新 Agent UI 使用）；
  `legacy_model_migrate` 幂等导入 core、只映射 secret 引用。**已知偏差**：尚未改为只读，计划后续移除。
- 旧工具页的分区与评审/调用 UI 已移除；旧任务/报告/证据读取与 `legacy-agents` 只读页保留。Contest Auto
  不经过这些 BFF 写面。
- core ToolBroker 仍是唯一治理点：模型/工具调用均经策略/审批/角色二次校验/审计/证据；新 `/btw` 不注入工具；
  judge 走 ProviderPoolFor 但独立于共享预算。

## 3. 模型/Provider 安全

- 密钥只写：`api_key` 写 core secret store（AES-GCM/scope model），响应只含 `credential_ref`/`has_api_key`；
  日志/事件/审计测试扫描无明文。`secret:`/`env:` 引用只解析不持久化明文。
- 熔断/重试/转移安全窗口：已输出/已执行工具后不重放；确定性 4xx/协议/流中断不重试；无可用 profile 显式错误。
- 用量/健康/转移记录含 profile/attempt/transfer/错误分类（脱敏），可选 raw 记录默认关闭，开启时脱敏/限大小/保留 500 条。
- Flash 协议校验对未配对/截断/缺 finish_reason/重复 ID/非法工具参数拒绝，且不执行缓冲工具。
- 思考强度未验证不发送；探测结果按 key hash 缓存（hash 不泄露密钥）。

## 4. 代理/流量/MCP/归档/工作区

- 代理响应流式 Tee：有界捕获 ≤ `max_body_bytes+1`，记录实际字节数；head/504/错误/策略阻断仍记录；SSE 逐块转发。
- Traffic FTS5 查询对用户输入进行安全引用化（≤16 token），异常回退 LIKE；不引入 SQL 注入（参数化）；会话/根/全局
  隔离与 blob scope 校验保持。
- MCP 池：连接按 session+配置哈希复用；取消/会话结束/配置变更/重启清理；工具调用不自动重试副作用；发现/读取
  重试一次；TLS/SSRF 仍走统一 governed client。
- 归档：排除凭据/密钥/隐藏目录/`.research`/`.git`/node_modules/transcript/符号链接；限制项数/单文件/总量；
  内容级凭据检测；下载/删除限定 archive root；升级/回滚依赖备份。
- 工作区/题库：无新增绕过；CTFd 拉取受 EgressPolicy/大小/凭据只写约束；导出 JSON 只含授权题库内容并做 base64/大小限制。
- 资源/并发：每会话 `/btw` 并发 2；主 run 单会话租约；工具/会话取消清理；Engine Close 关 MCP/PTY/browser/proxy；
  修复 active run 在终态 DB 之后才移除的竞态（`detachActive`），避免停止/恢复测试 flake。

## 5. 条件/未验证项（不冒充通过）

- 真实模型/真实网络凭据下的基准、4h 实跑与真实成本：环境无凭据，pending。
- Frida 会话统一：core 仅受治理子集 `frida_preflight/frida_ps`，其余 legacy 会话动作明确不可用；未伪造。
- LLM 裁判真实模型质量、`accepted` 平台回执关联：未做真实模型/平台回执评估；保持“不替代 flag grounding/平台提交”边界。
- 浏览器 CDP 拦截/宿主 Chromium 企业策略：未在本轮统一，沿用阶段 3 记录。
- 完整归档恢复：未实现（Tier 2 后续）。
- Docker 镜像构建/容器 smoke：本机 Docker 可用但本轮未验证镜像构建成功，发布说明标记未验证。
- 法务/负责人条款签核：所有者 2026-12-21 决定本轮 RC2 不要求法务签核（见 `docs/legal/TIER1_CONDITIONAL_RELEASE_ACCEPTANCE.md`）；不得宣称已获法务批准/不构成法律意见。

## 6. P5 后最终复核补记（2026-12-20）

- 独立只读复核（`var/analysis/final-tier1-audit.md`）未发现 P0；P1 三项已修复并重新验证：
  - 发布包改为全量工作台包并实测解包启动；`workbench_check` 缺前置返回非 0；由最终提交构建、sha 在 `dist/*.sha256`；
  - Models 页保留 `env:`/`secret:` 引用、`default`/`fake` 只读、`max_retries=0` 不再被静默改为 3（新增 Go + 前端测试）；
  - `run.finished` 先于 run 终态可见、订阅者在终态后唤醒；新增终态不变量测试与有界重试（`internal/agent` 多次全量通过）。
- 真实模型 6 题基准已完成（5/5 正向、负对照不伪造、0 false completion、0 自动审批记录因 Shell 由 env 自动放行）；不是 4h/真实比赛/多 Agent/取消基准。
- 未修复的 P2/条件项（旧 BFF ModelProfile 双权威窗口、模型缺失静默回退、归档/去重/上限测试缺口、FTS 混合检索、MCP 池 key/竞态、132MiB 分块、CSP `unsafe-inline`、Basic Auth 找回、CI Playwright 范围、基准证据语义、Docker/systemd、Frida/LLM 裁判/accepted/CDP 等）已在 [`prtseek-replication/status/phase-5-final-review.md`](prtseek-replication/status/phase-5-final-review.md) §4/§5 登记，不冒充已解决。
- 收口口径：Tier 1 条件收口（Conditional Release RC2）；法务签核已由所有者决定本轮不要求（非“已批准”）；其余条件项（真实长跑/50 题模拟/Frida/在线平台 accepted/Docker/systemd/视觉回归等）按 acceptance record 与 final review §8 登记。
