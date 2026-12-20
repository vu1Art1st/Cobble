---
name: playwright-cli
description: 用受治理浏览器工具完成需要 JS 渲染、前端会话或截图的 CTF Web 题分析，并保留截图/页面证据。
allowed-tools:
  - browser
  - WebFetch
  - traffic_search
  - traffic_get
  - Shell
mcps: []
---

# Playwright / 浏览器分析（CTF Web）

Cobble 的 `browser` 工具绑定当前 Agent 会话，通过受治理的 Playwright helper 驱动真实 Chromium；每次动作都经 ToolBroker 策略/审批/审计并生成工具证据。浏览器不可用时会明确报错，不会伪造页面内容。

## 常用动作

1. `browser action=open url=<url>`：打开页面，返回最终 URL 与标题。
2. `browser action=snapshot`：返回页面文本、链接和表单摘要（适合先看结构）。
3. `browser action=text selector=<css>` 或 `html`：读取局部文本/源码。
4. `browser action=click selector=<css>` / `type selector=... text=...` / `press key=...`：交互动作需要审批。
5. `browser action=eval js="<表达式>"`：执行页面 JS，需要审批；用于读取 `localStorage`/`document.cookie` 等。
6. `browser action=screenshot`：保存截图到 `workspace/browser/` 并登记 artifact，可作为 WriteUP 证据。
7. `browser action=close`：关闭会话浏览器；会话结束时也会自动清理。

## 工作方式

- 先 `snapshot` 再决定是否 `click`/`eval`，避免盲操作。
- 需要观察网络请求时开启 System Settings 的流量捕获，再用 `traffic_search`/`traffic_get` 查看浏览器经代理发出的请求。
- 截图路径是相对会话目录的 `workspace/browser/shot-*.png`；在 `research_record`/`report_outcome` 中引用 artifacts 时使用工作区相对路径。
- 组合脚本可放在 `workspace/` 并用受治理 `Shell` 执行；不要绕过审批。

## 依赖

- runtime 需要 Node.js、`frontend/node_modules/playwright-core` 与对应 Chromium；缺失时 `browser` 返回明确错误。
