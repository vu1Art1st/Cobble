# Cobble 后续迭代规划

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

继续使用 React + TypeScript + Vite，不重写为 Vue 或 Svelte。以本地 B/S 工作台作为主要 GUI 形态，纯 CLI 作为一等入口，Tauri 仅作为后续可选桌面壳。

这里的 B/S 不是远程 SaaS，而是：

```text
本地 Cobble 控制面
→ 托管 React 静态构建产物
→ 绑定 127.0.0.1
→ 用户使用系统浏览器访问
```

生产模式不依赖 Vite Dev Server，不常驻 Node 进程。contest/mini profile 不启动、不打包前端。

### 4.2 框架比较

| 维度 | React | Vue | Svelte |
| --- | --- | --- | --- |
| 生态与社区 | 最丰富，长期维护确定性强 | 活跃稳定 | 活跃但专业组件相对少 |
| 复杂工作台 | 适合时间线、审批、调试器和证据联动 | 可以实现 | 更多能力需要自行整合 |
| 包体与资源 | 依赖 DOM、数据量和组件实现 | 与 React 接近 | 通常略优 |
| 当前基础 | CairnRE 已有大量实现 | 需要重写 | 需要重写 |
| 决策 | 保留 | 不迁移 | 不迁移 |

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

CLI 不得依赖 FastAPI 启动，不得通过直接修改 SQLite 或解析日志模拟领域操作。contest/mini 直接调用 Cobble 核心应用服务；full 模式下再由控制面提供 REST/SSE。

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

## 7. 结论

Cobble 以 React 本地工作台和纯 CLI 双入口演进，同时保持强证据、强审计、强 grounding。full、contest、mini 共享同一内核，通过 profile 组合依赖和工具，不通过框架重写或代码分叉解决交付形态问题。
