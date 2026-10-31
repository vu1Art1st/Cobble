# Cobble 后续迭代规划

> 状态：架构纠偏后的功能迭代基线
> 更新：2026-10-31
> 权威入口：`docs/ARCHITECTURE_REALIGNMENT.md`
> UX 规格：`docs/WORKBENCH_UX_SPEC.md`
> 绑定决策：`docs/decisions/0029-cobble-native-backend-workbench.md`
> 边界：本文只能规划符合 Cobble-native backend 与 session-first workbench 边界的任务。

## 1. 背景

当前 Cobble 已经完成从平台 API 拉题、自动分析、flag grounding、到平台提交的完整闭环。随着比赛节奏和环境变化，后续迭代需要同时满足三类需求：

1. 赛事方不一定提供 API，需要支持本地导入附件和人工确认提交。
2. 题型从逆向、流量、日志，扩展到 Pwn、Misc、Crypto、Forensics、ICS、Web 等全类型 CTF。
3. 性能不再是唯一约束，但需要保留从完整平台快速裁剪出轻量版 `miniCobble` 的能力，以便未来再次遇到资源受限比赛时可以快速切换。

因此，Cobble 下一阶段的目标不是简单增加工具数量，而是从“比赛专用 Agent”演进为“可持续演化的 CTF 分析平台”。

## 2. 迭代方向

### 2.1 输入输出解耦

把平台边界拆成两个可替换模块：

- `ChallengeSource`
  - API 平台
  - 本地目录导入
  - 手动导入附件
- `SubmissionSink`
  - API 提交
  - 人工确认提交
  - 仅生成答案报告，不提交

这样 Cobble 可以同时覆盖：

- 提供完整 API 的比赛
- 只提供网页、不给 API 的比赛
- 完全线下、附件本地下载的比赛

### 2.2 本地题目导入

引入标准题目包格式：

```text
challenge-bundle/
  challenge.json
  attachments/
  notes.md
  expected-format.txt
```

`challenge.json` 示例：

```json
{
  "title": "dropbear",
  "category": "reverse",
  "score": 150,
  "description": "Recover the universal password.",
  "flag_format": "flag{...}",
  "attachments": ["attachments/binary.elf"]
}
```

新增命令：

```bash
cobble import ./challenge-bundle
cobble run --challenge <id>
cobble report --challenge <id>
cobble submit --manual --challenge <id> "flag{...}"
```

### 2.3 并行工具运行时

资源限制解除后，Cobble 应保留“白名单 + schema + 审计”的安全边界，同时放开执行并发：

- 多个 challenge 并行分析
- 多个 tool worker 并行执行
- 支持长任务后台执行
- 工具结果统一进入 evidence store

资源管理应从固定假设改为策略引擎：

```text
profile -> resource policy -> tool limits -> runtime scheduling
```

不同 profile 可以拥有不同的内存、CPU、超时、上下文和并发策略。

## 3. 工具矩阵

后续工具按 profile 管理，而不是全部塞进同一个环境。

| Profile | 用途 | 典型工具 |
| --- | --- | --- |
| `static` | 通用文件分析 | file, strings, binwalk, exiftool |
| `python` | 脚本、crypto、misc | Python, pycryptodome, z3 |
| `reverse` | 二进制逆向 | Ghidra, radare2, IDA 可选 |
| `pwn` | 漏洞利用与调试 | pwntools, gdb, ROPgadget |
| `forensics` | 取证 | Sleuth Kit, Volatility, Autopsy |
| `network` | 流量分析 | tshark, Wireshark, Zeek |
| `web` | Web 动态分析 | Playwright, Burp, ffuf, sqlmap |
| `mobile` | Android / iOS | apktool, jadx, Frida |
| `ics` | 工控协议 | pymodbus, snap7, OPC UA |

### 3.1 通用

- file
- strings
- xxd
- binwalk
- 7z
- exiftool
- ripgrep
- fd
- jq
- sqlite3
- ffmpeg
- imagemagick

### 3.2 Reverse

- Ghidra
- radare2
- rabin2
- rizin
- objdump
- readelf
- nm
- UPX
- strace
- ltrace
- retdec
- JADX
- apktool
- Frida

### 3.3 Pwn

- pwntools
- gdb
- pwndbg
- GEF
- ROPgadget
- ropper
- one_gadget
- seccomp-tools
- patchelf
- qemu-user
- libc-database
- checksec

### 3.4 Crypto

- SageMath
- PARI/GP
- pycryptodome
- gmpy2
- sympy
- z3-solver
- fpylll
- RsaCtfTool
- hashcat
- John the Ripper
- yafu
- openssl

### 3.5 Forensics

- The Sleuth Kit
- Autopsy
- Volatility 3
- foremost
- scalpel
- bulk_extractor
- TestDisk
- PhotoRec
- Registry Explorer
- RegRipper
- Plaso
- zbarimg
- steghide
- zsteg
- outguess
- stegsolve

### 3.6 Network

- Wireshark
- tshark
- capinfos
- tcpdump
- scapy
- Zeek
- pyshark
- nmap
- masscan
- netcat
- socat
- mitmproxy

### 3.7 Web

- Playwright
- Burp Suite
- ffuf
- feroxbuster
- dirsearch
- httpx
- nuclei
- sqlmap
- Nikto
- wappalyzer
- whatweb
- gobuster
- curl
- httpie

### 3.8 Mobile

- adb
- apktool
- jadx
- Frida
- Objection
- MobSF
- apkleaks
- dex2jar
- aapt
- apksigner

### 3.9 ICS

- Wireshark
- tshark
- pymodbus
- python-snap7
- python-opcua
- bacpypes
- opendnp3
- pyshark
- scapy

## 4. 前端与交互形态

### 4.1 决策

继续使用 React + TypeScript + Vite，但 UI 状态模型必须重建。目标是 DSH 式、会话优先的本地 Agent 工作台，并选择性吸收 ARTEX 的仪表盘、任务表、LLM Profile 和 Agent/MCP 管理，以及 CyberStrikeAI 的人机协同、角色、任务队列和配置治理。

这里的 B/S 不是远程 SaaS，而是：

```text
Cobble Workbench API
→ Cobble core / 唯一业务事实源
→ 托管 React 静态构建产物
→ 绑定 127.0.0.1
→ 用户使用系统浏览器访问
```

硬约束：

- React 只能通过稳定的 Workbench API 访问 Cobble 领域服务。
- Python control-plane 只能作为临时 BFF 或投影适配器，不得拥有第二套 Task/Tool/Evidence/Usage/Report 事实。
- DSH 只能提供模型与 Agent turn，不得直接执行 shell、文件、网络或 MCP 工具。
- 主入口是 Session/Conversation；题目详情和调试时间线不能继续承担主产品角色。
- LLM、MCP、Agent 必须有正式配置 API，不得要求用户手改 YAML 或环境变量。
- 生产模式不依赖 Vite Dev Server，不常驻 Node 进程。contest/mini profile 不启动、不打包前端。

### 4.2 框架比较

| 维度 | React | Vue | Svelte |
| --- | --- | --- | --- |
| 生态与社区 | 最丰富，长期维护确定性强 | 活跃稳定 | 活跃但专业组件相对少 |
| 复杂工作台 | 适合时间线、审批、调试器和证据联动 | 可以实现 | 更多能力需要自行整合 |
| 包体与资源 | 依赖 DOM、数据量和组件实现 | 与 React 接近 | 通常略优 |
| 当前基础 | 现有 React 组件可参考，状态模型需重建 | 需要重写 | 需要重写 |
| 决策 | 保留框架，重建信息架构 | 不迁移 | 不迁移 |

美观由设计系统、布局、排版和组件状态决定，不通过更换框架解决。

### 4.3 桌面 GUI 取舍

不采用 Electron，避免额外引入 Chromium 和 Node 常驻开销。不使用 Qt 重写工作台，避免形成第二套 UI。

如果后续明确需要单窗口、系统通知、桌面图标和离线安装包，可以增加 Tauri。Tauri 只复用 React 构建产物并启动或连接本地控制面，不复制业务逻辑，也不改变 REST/CLI 契约。

### 4.4 纯 CLI

CLI 是一等使用方式，覆盖无 GUI 服务器、miniCobble、CI、批量导入和人工本地分析。

```bash
cobble case create --title dropbear --category reverse
cobble case import ./challenge-bundle
cobble case list
cobble case show <case-id>
cobble run --case <case-id> --profile mini
cobble task status <task-id>
cobble task logs <task-id> --follow
cobble task cancel <task-id>
cobble evidence search --case <case-id> "flag|password"
cobble evidence show <evidence-id>
cobble artifact export <artifact-id> --output ./out
cobble approval list
cobble approval approve <approval-id>
cobble approval reject <approval-id>
cobble report --case <case-id> --format markdown
cobble submit --case <case-id> --manual "flag{...}"
cobble tools list --profile mini
cobble tools check
cobble package --profile mini
cobble ui serve
```

通用参数：

```text
--json
--no-color
--non-interactive
--profile full|contest|mini
```

CLI、UI 和 REST/SSE 必须调用同一套领域应用服务：

```text
                 ┌→ React UI
领域应用服务 ────┼→ REST / SSE
                 ├→ CLI
                 └→ 可选 Tauri
```

CLI 不得依赖 FastAPI 启动，不得通过直接修改 SQLite 或解析日志模拟领域操作。contest/mini 直接调用 Cobble 核心应用服务；full 模式下的 Workbench API 也只能是同一领域服务的适配层。Python control-plane 在迁移期内可保留为 BFF，但不得持有独立 Task、Tool、Evidence、Usage 或 Report 事实。DSH 只能作为可选模型运行时，不能成为工具执行入口。

### 4.5 资源控制

- 生产环境只托管静态 React 文件，不运行 Vite/Node。
- 不打包 Chromium，默认使用系统浏览器。
- 大日志、伪代码、反汇编使用虚拟滚动。
- 原始 Artifact 不进入前端全局状态。
- SSE 只传状态、摘要和 ID，正文按需读取。
- 长工具输出先落盘，避免通过浏览器反复传输。
- UI 未使用时只运行 CLI 和控制面。
- mini 不构建、不携带前端。

## 5. miniCobble 快速拆分

完整版和轻量版必须共享同一套核心代码，不允许通过代码分叉实现。目标是当再次遇到资源受限比赛时，可以在 30 分钟内从当前仓库产出一个可部署的 `miniCobble`。

### 5.1 拆分原则

1. 同仓库、同内核：保留 `internal/state`、`internal/worker`、`internal/blackboard`、`internal/gateway`、`internal/grounding`、`internal/harness`。
2. 差异只放在配置和产物层：tool profile、skill subset、resource policy、release packaging target。
3. 不做代码级分支：不允许复制独立仓库，不允许出现只属于 mini 的孤立内核实现。

### 5.2 建议实现

```text
COBBLE_PROFILE=full|contest|mini
```

使用 `profiles/full.yaml`、`profiles/contest.yaml`、`profiles/mini.yaml` 控制依赖、并发、上下文、工具集和发布内容。

### 5.3 发布目标

```bash
cobble package --profile mini
cobble package --profile full
```

mini 保留 SQLite、grounding、审计、CLI 和白名单执行，不包含 DSH、React、Playwright、Frida、Ghidra、Volatility、浏览器内核和设备运行时。

## 6. 里程碑

### 第一阶段：本地比赛模式

- 支持本地 challenge bundle 导入。
- 支持人工提交 flag 和生成完整解题报告。
- 保留 API 模式、evidence store 和 grounding gate。

### 第二阶段：统一 CLI 与工作台

- 建立 CLI、REST/SSE、React 共享的领域应用服务。
- 生产模式静态托管 React，取消 Node 常驻依赖。
- 补齐 CLI 的 Case、Task、Evidence、Approval、Report 和 Submit 工作流。

### 第三阶段：并行运行时

- 拆分 tool profile，引入并行 worker。
- 支持长任务后台执行，结果统一进入 evidence store。

### 第四阶段：题型扩展

建议顺序：Web、Pwn、Crypto、Forensics、Mobile、ICS、Stego/Misc。

### 第五阶段：miniCobble

- 建立 full/contest/mini profile 机制。
- 建立 mini 工具子集、发布流水线和验收测试。
- 三个 profile 使用同一套测试，mini 只允许因工具缺失而跳过，不允许行为不一致。

## 7. 吸收完成后的功能迭代

本节承接已完成的 CairnRE 代码吸收，按产品能力补齐剩余闭环。实施前仍需用户明确指示，不因本文存在清单而自动启动开发。

### 7.0 P0：架构归位与工作台重构

- 以 `docs/ARCHITECTURE_REALIGNMENT.md` 为唯一纠偏基线，停止扩展 control-plane 自有领域事实。
- 定义 Cobble Workbench API，使 React、CLI 和 REST/SSE 复用同一领域应用服务。
- 修复 DSH usage/error/completion 语义；所有工具请求回归 ToolBroker。
- 建立 Project/Challenge/Case/Session/Task/Turn/ToolRun/Evidence/CandidateFlag/Submission/Report 的稳定映射。
- 将工作台重构为“仪表盘 + 对话 + 任务 + 题目 + 报告 + 证据 + 工具 + 模型 + MCP + Agent + 设置”。
- LLM、MCP、Agent 配置进入正式后端资源模型，凭据只写不回显。
- Report 使用独立只读子代理并输出版本化 Markdown Artifact。

验收：同一道 PCAP 题从 UI 配置模型、导入附件、创建 Session、执行工具、物化证据、生成报告，刷新/重启后状态一致，且 DSH 内部工具调用数为 0。

### 7.1 P0：本地 Challenge 工作流

- 为 `CobbleProjection.import_bundle` 提供 REST、CLI 和工作台入口，三者复用同一领域应用服务。
- 保持 bundle 路径约束和幂等导入，补拒绝路径穿越、重复附件和重复导入测试。
- 打通“导入附件 -> 创建分析任务 -> 查看证据 -> 生成报告 -> 人工确认提交”。
- 人工提交必须留下可审计记录，并保留 Cobble literal flag grounding；平台 API 模式不得回归。

验收：不启动平台、不依赖公网，仅使用本地 bundle 即可完成一次完整人工分析闭环。

### 7.2 P0：统一 Cobble 与控制面状态

- 明确 Cobble 原生 SQLite 为单一写入事实源，通过事件投影为 full 工作台提供 Case、Task、Tool Run、Artifact、Evidence 和 Submission 视图。
- 建立 Challenge/Case、Round/Task、Candidate Flag/Verification 的稳定 ID 映射。
- 禁止控制面与 Cobble 内核双写同一业务事实；投影必须支持重放、幂等和按 Case 隔离。

验收：重启、重放同一事件流不会产生重复 Case 或证据；删除投影数据后可仅凭 Cobble 事实源重建。

### 7.3 P0：统一 CLI 与领域服务

- 补齐 `case`、`task`、`evidence`、`artifact`、`approval`、`report`、`submit`、`tools`、`package` 和 `ui` 命令组。
- CLI 不得直接修改 SQLite，不得通过解析日志模拟领域操作，也不得要求 FastAPI/Node 常驻。
- CLI、REST/SSE 和 React 必须调用相同的领域应用服务及错误契约。

验收：无 GUI 环境下可通过 CLI 完成本地导入、任务执行、证据检索、审批、报告和人工提交。

### 7.4 P1：Profile 构建与依赖隔离

- 打包流水线必须自行构建并校验 React 静态产物，不能依赖未跟踪的 `frontend/dist`。
- mini 不得携带 DSH、React、FastAPI、Frida、Ghidra、Volatility、Playwright 或浏览器/设备运行时。
- full、contest、mini 使用同一源码版本构建；打包清单、文件体积和启动内存进入自动化验收。

验收：从干净检出分别构建三个 profile；mini 不含上述重型组件，并能在 1 GB 内存环境启动核心任务。

### 7.5 P1：真实设备与动态分析验收

- 保留 fake provider/fake tool 作为确定性门禁。
- 增加真实 Android、ADB、Frida Server、JADX 的单次验收记录，覆盖审批、租约、超时、取消、Artifact 和审计链。
- 明确设备序列号、凭据、样本和日志不得进入 Git。

验收：真实设备闭环可重复执行，失败时产生 failed run 和错误 Artifact，不伪造成功。

### 7.6 P2：CairnRE 源仓库归档

- 在用户明确确认后，将 CairnRE 原仓库标记为只读归档并保留迁移说明。
- 不再在 CairnRE 增加新功能；新功能、修复和发布只进入 Cobble。

验收：任意开发者从 CairnRE 仓库首页即可找到 Cobble 入口、迁移映射和备份恢复说明。

## 8. 结论

Cobble 以 Cobble-native backend、会话优先的 React 本地工作台和纯 CLI 为三个出口，同时保持强证据、强审计、强 grounding。full、contest、mini 共享同一内核，通过 profile 组合依赖和工具，不通过框架重写或代码分叉解决交付形态问题。

DSH 是可选模型与 Agent 运行时；ARTEX 和 CyberStrikeAI 是产品与 UX 参考。任何实现都不能让这三者取代 Cobble core 的领域服务和事实源。
