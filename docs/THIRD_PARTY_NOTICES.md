# Third-Party Notices

> 状态：阶段 1（2026-12-20）依赖许可清单与扫描基线。完整许可文本随各依赖源码/包分发：
> Go 依赖的许可文件位于 `vendor/` 对应模块目录；npm 依赖见 `frontend/node_modules/<pkg>/LICENSE`；
> Python 依赖见 `control-plane/.venv` 的 `*.dist-info`。检查脚本：`scripts/check_licenses.sh`。

## 1. Go（`go.mod` / `vendor/modules.txt`）

| 模块 | 版本 | 许可 | 用途 / 备注 |
|---|---|---|---|
| github.com/Autumn-27/norma | v0.4.3 | AGPL-3.0（项目负责人确认，见 docs/licensing/norma.md） | agentcore / harness / llm / tool / compaction / transcript / hook；vendored，未修改源码 |
| github.com/creack/pty | v1.1.24 | MIT | norma 依赖（vendored） |
| github.com/hinshun/vt10x | v0.0.0-20220301184237-5011da428d02 | MIT | norma 依赖（vendored） |
| golang.org/x/net | v0.58.0 | BSD-3-Clause | norma html 解析（vendored） |
| gopkg.in/yaml.v3 | v3.0.1 | MIT / Apache-2.0（双许可） | norma 依赖（vendored） |
| modernc.org/sqlite | v1.61.0 | BSD-3-Clause | 纯 Go SQLite |
| modernc.org/libc | v1.79.0 | BSD-3-Clause | sqlite 依赖 |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause | sqlite 依赖 |
| modernc.org/memory | v1.12.1 | BSD-3-Clause | sqlite 依赖 |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | 现有依赖 |
| github.com/dustin/go-humanize | v1.1.0 | MIT | 现有依赖 |
| github.com/mattn/go-isatty | v0.0.24 | MIT | 现有依赖 |
| github.com/ncruces/go-strftime | v1.1.0 | MIT | 现有依赖 |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause | 现有依赖 |
| golang.org/x/sys | v0.49.0 | BSD-3-Clause | 现有依赖 |

## 2. Python（`control-plane/pyproject.toml`）

| 依赖 | 许可 | 备注 |
|---|---|---|
| fastapi | MIT | 控制面 BFF |
| httpx | BSD-3-Clause | 控制面 HTTP 客户端 & 核心 Agent 同源代理 |
| pydantic / pydantic-settings | MIT | 配置/模型 |
| pyyaml | MIT | 配置解析 |
| uvicorn | BSD-3-Clause | ASGI 服务器 |
| zstandard | BSD-3-Clause | 归档压缩 |
| pytest | MIT | 开发/测试 |
| mypy | MIT | 开发/类型检查 |
| ruff | MIT | 开发/lint |
| deepseek-harness-sdk（可选 extra `harness`） | MIT（含第三方声明） | 仅旧 DSH 兼容/诊断路径可选；阶段 1 原生 Agent 不依赖 |

## 3. npm（`frontend/package.json`）

| 包 | 许可 | 备注 |
|---|---|---|
| react / react-dom | MIT | UI 框架 |
| @tanstack/react-query | MIT | 数据请求 |
| zustand | MIT | 状态 |
| @radix-ui/react-accordion / @radix-ui/react-dialog / @radix-ui/react-dropdown-menu / @radix-ui/react-switch / @radix-ui/react-tabs / @radix-ui/react-tooltip | MIT | 控件 |
| class-variance-authority | Apache-2.0 | 组件变体 |
| clsx | MIT | 类名工具 |
| tailwind-merge | MIT | 样式合并 |
| lucide-react | ISC | 图标（Cobble 通用图标，非第三方品牌资产） |
| tailwindcss / @tailwindcss/vite | MIT | 样式 |
| vite | MIT | 构建 |
| vitest | MIT | 测试 |
| typescript | Apache-2.0 | 类型检查 |
| @vitejs/plugin-react | MIT | Vite 插件 |
| playwright-core | Apache-2.0 | 端到端测试 |
| @types/react / @types/react-dom | MIT | 类型声明 |

## 4. 许可兼容性结论与门禁

- 现有依赖均为 MIT / BSD-3-Clause / Apache-2.0 / ISC / AGPL-3.0，与 Cobble 整体 AGPL-3.0 兼容。
- 未引入 GPL-2.0-only、SSPL、商业专有或“无许可”的新依赖。
- norma 上游缺少 LICENSE 文件，已按项目负责人确认以 AGPL-3.0 使用并在 `docs/licensing/norma.md` 留档；
  发布前建议补充作者公开确认。
- 运行 `scripts/check_licenses.sh` 验证：LICENSE/NOTICE/来源文档存在；`vendor/modules.txt` 模块与
  `frontend/package.json` 依赖均在清单中；无第三方品牌字样/素材进入 runtime 源码与公共目录。
