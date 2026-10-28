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
