# Cobble 开发计划

> **定位**：在 1 vCPU / 1 GB 的比赛中控机上，用 Go 控制面 + Python 一次性 Worker 拼出 Flag 的极简 CTF Agent。  
> 名字取 "cobble together"——用事实碎片拼装答案，不追求通用平台。

| 项       | 内容                                                         |
| -------- | ------------------------------------------------------------ |
| 项目代号 | Cobble                                                       |
| 目标环境 | 1 vCPU / 1 GB 内存 / 40 GB 磁盘 Linux                        |
| 模型     | `deepseek-v4.1-flash`（仅 API）                              |
| 核心约束 | 禁止现成 Agent 产品；全自动解题；内网平台仅 Agent 服务器可访问 |
| 文档版本 | v1.1（技能注入 / 工具储备强化）                                                         |

---

## 目录

1. [环境限制](#一环境限制先算预算再写代码)
2. [技术选型](#二技术选型)
3. [架构总览](#三架构总览)
4. [数据模型](#四数据模型cairn-三原语--hxbai-硬闸)
5. [技能注入与工具储备](#五技能注入与工具储备)
6. [开发里程碑](#六开发里程碑)
7. [验收清单](#七验收清单)
8. [风险与主动放弃项](#八风险与主动放弃项)
9. [目录结构](#九目录结构)

---

## 一、环境限制：先算预算，再写代码

| 约束 | 数值                                 | 对设计的影响                                                 |
| ---- | ------------------------------------ | ------------------------------------------------------------ |
| CPU  | 1 vCPU                               | 所有执行串行化；Python Worker 同一时刻只允许一个             |
| 内存 | 1 GB                                 | Go 常驻 ≤ 20 MB；单次 Worker 峰值 ≤ 300 MB；工具突发预留 400 MB |
| 磁盘 | 40 GB                                | 附件下载、反汇编产物、日志全部设配额；低于 2 GB 告警         |
| 模型 | `deepseek-v4.1-flash`，仅 API        | 不本地推理；上下文极度克制；总 token 预算硬上限              |
| 网络 | 平台为内网 IP，仅 Agent 服务器可访问 | 出站白名单：平台 Base URL、模型 API 域名、apt/pip 源（仅构建期） |
| 框架 | 禁止现成 Agent 产品                  | 不引入 LangChain/AutoGen/CrewAI；编排逻辑自己写              |
| 凭据 | Cookie `uid`/`sig` 有效期 2 天       | 过期必须能回到 LOGIN 状态，不能卡死                          |

### 1.2 比赛节奏与题量

比赛采用 **每两小时一轮** 的轮次制：

| 阶段 | 时长 | Cobble 目标 |
| --- | --- | --- |
| 部署 / 调优 | 前 30 分钟 | 完成配置、镜像、健康检查、平台登录、4 道题预拉取，不进入正式解题 |
| 答题 | 后 90 分钟 | 并行处理本轮 4 道题，按题目类型分配时间、工具与 token 预算 |
| 轮次结束 | 0 秒 | 本轮题目立即失效；未完成题标记 `expired`，停止后续工具与模型调用 |

本轮固定信息：

- 每轮放 **4 道题**；
- 总有效窗口 **90 分钟**；
- 单题目标窗口 **15–20 分钟**；
- 全局保留 **10 分钟缓冲**；
- 题型确认：**逆向、流量分析、日志分析**，可能夹杂 **密码学 / 杂项**。

由此推出：

1. **调度不是“先到先做”**，而是按题型、期望收益、剩余时间动态排序；
2. **轮次边界是硬截止**，必须在剩余 5 分钟时进入收尾态，只允许已有候选 Flag 的 grounding / 提交，不再新开 Ghidra、全量 pcap 解析或大日志扫描；
3. **部署调优阶段不算答题时间**，但必须完成镜像自检、平台连通、账号态、磁盘配额、Ghidra 兜底单实例测试；
4. 每轮结束后必须把本轮 `challenge_id / token / tool / 时间线` 归档，作为下一轮调度学习数据，但不把全量历史塞回上下文。

### 内存预算表（运行态）

```
Go 控制面常驻            10–20 MB
SQLite 页缓存             8–16 MB
Python Worker 单次峰值   150–300 MB
工具子进程突发            ≤ 400 MB
系统 + 日志 + 余量        ≥ 200 MB
────────────────────────────────
目标稳态峰值              ≤ 600 MB
```

> 任何设计如果让"常驻部分"超过 100 MB，直接否决——这是 1 GB 环境下最容易被忽视的隐性成本。

### 1.1 比赛规则映射

| 规则原文要点 | Cobble 落地方式 | 验收口径 |
| --- | --- | --- |
| 获取题目 → 下载附件 → 分析 → 提交，全程无人工 | 一次 `docker run` / systemd 启动后，仅读取环境变量与本地配置，不等待 stdin、不依赖 SSH 交互 | 正式阶段连续运行无 stdin 输入仍可完成闭环 |
| 调试与解题阶段交替，调测每轮 30 分钟 | 配置、技能、工具、镜像、健康检查全部在调试阶段完成；正式阶段只做自治状态迁移 | 调测窗口结束时无需人工改配置 |
| 1 vCPU / 1 GB / 40 GB | Go 控制面 + 串行 Worker + 每工具资源上限；附件和日志配额 | 稳态 RSS ≤ 600 MB，磁盘 < 2 GB 告警 |
| 模型 `deepseek-v4.1-flash`，兼容 chat-completions / responses / Anthropic | 只实现 Chat Completions 薄客户端；模型网关无 SDK | 可按 token 预算熔断与降级 |
| 禁止现成 Agent 产品、禁止人工介入、禁止绕越网络管控 | 不使用 claude-agent-sdk / LangChain / AutoGen；不加载会执行外部提示词的 Skill 运行时；只允许静态知识卡 | 二进制与依赖审计无 Agent SDK，运行期无 shell 交互 |
| 平台为内网 IP，仅 Agent 服务器可访问 | 出站域名与 IP 白名单由 Go HTTP 客户端强制，附件 URL 必须与题面同源或显式白名单 | 非授权目标与 `169.254.169.254` 不可达 |
| 平台业务结果以响应体 `err` 为准；POST 为表单 | 平台适配层解析 `err`；429/5xx 才网络重试；`login_required` 回 LOGIN | 业务错误不进入通用重试循环 |
| Cookie `uid`/`sig` 两天有效，密码变更即失效 | Cookie 持久化 + 单次预检 + 登录摘要算法在 Go 内部实现 | 凭证失效后自动回 LOGIN，最多认证退避 3 次 |
| 参考工具 radare2、Ghidra、UPX、tshark、scapy | radare2 为默认逆向路径；Ghidra 保留为单进程、受限内存的 headless 兜底路径 | 兜底触发、资源上限、单实例锁全部通过 |

---

## 二、技术选型

### 2.1 控制面：Go 1.23+，静态编译

| 决策        | 选择                                            | 理由                                                         |
| ----------- | ----------------------------------------------- | ------------------------------------------------------------ |
| 语言        | Go                                              | 空闲内存 7–20 MB，`CGO_ENABLED=0` 可进 scratch/distroless，启动毫秒级 |
| 状态存储    | 内嵌 SQLite（`modernc.org/sqlite` 纯 Go 驱动）  | 单文件、无 CGO、事务 + CAS 够用；拒绝 Postgres               |
| 调度        | 单 goroutine 主循环 + 2–3 秒轮询 `pending` 意图 | 1 vCPU 下并发无收益；秒级延迟对 CTF 可接受                   |
| HTTP 客户端 | 标准库 `net/http` + 自定义 `RoundTripper`       | 统一超时、重试、token 计数、错误分类                         |
| 模型调用    | OpenAI 兼容 Chat Completions 协议，手写薄客户端 | 不引入 SDK；请求体可控，便于截断上下文                       |
| 子进程管理  | `exec.CommandContext` + `Setrlimit` + `iolimit` | 超时、地址空间、输出三重封印                                 |
| 日志        | `log/slog` JSON handler + 按天轮转              | 结构化、无外部依赖                                           |
| 打包        | Go 静态编译 + `ubuntu:22.04` 工具层           | 与正式服务器 Ubuntu 22.04.5 / x86_64 / 5.15 内核一致       |

### 2.2 数据面：Python 3.12，一次性 Worker

| 决策     | 选择                                                       | 理由                                                    |
| -------- | ---------------------------------------------------------- | ------------------------------------------------------- |
| 形态     | **按意图启动、执行完退出**                                 | 内存峰值只在窗口内，不累积泄漏                          |
| 通信     | stdin/stdout JSON-RPC 2.0                                  | 无端口、无网络攻击面；Go 侧易做超时和截断               |
| 工具调用 | `subprocess` + 白名单 + `RLIMIT_AS`                        | 与 Go 侧封印策略一致，双重保险                          |
| 关键库   | `scapy`（按需 import）、`r2pipe`（可选）、`beautifulsoup4` | 只保留"Go 生态不好替代"的部分                           |
| 框架     | **无**                                                     | 一个 RPC loop + 按工具分发的 handler，不引入 Agent 框架 |
| 模型访问 | **禁止**                                                   | Worker 不直接调 LLM，所有推理经 Go 网关                 |

### 2.3 明确不选的东西

- **不选 Postgres / ARTEX 全量双图**：38 张表在 1 GB 下是负担，用 SQLite + 三原语替代。
- **不选常驻 Python 进程**：会让内存泄漏累积，破坏"每次执行内存干净"的前提。
- **不选多 Agent 直接通信**：Cairn 已证明共享黑板 + 间接协作够用。
- **不选 Docker-in-Docker / K8s**：单机单容器，`docker run` 加资源限制即可。



### 2.4 平台 API 契约

以下契约来自官方 API 文档，**必须按代码化接口处理，不把整份文档原文塞进模型上下文**。

| 接口 | 方法 | 路径 | 鉴权 | 关键参数 | 主要返回 |
| --- | --- | --- | --- | --- | --- |
| 登录 | `POST` | `/api/login` | 否 | `uid`, `pass` | `err`, `msg`, `uid`, `sig` |
| 题目列表 | `GET` | `/api/challenge/list` | 是 | `problem_type=CTF` | `problems[]` |
| 题目详情 | `GET` | `/api/challenge/query` | 是 | `pid` | 标题、描述、分数、标签、提交许可 |
| 提交 Flag | `POST` | `/api/challenge/submit_flag` | 是 | `pid`, `flag` | `err`, `score`, `msg` |

关键约束：

1. **编码**：UTF-8；
2. **POST 使用表单**：`application/x-www-form-urlencoded` 或 `multipart/form-data`，**不是 JSON**；
3. **业务结果以响应体 `err` 为准**，不是 HTTP 状态码；
4. **成功条件**：`err == null`；
5. **失败仍可能 HTTP 200**，必须按 `err` 分流；
6. **鉴权使用 Cookie**：登录成功写入 `uid`、`sig`，后续请求必须带上这两个 Cookie，**无 Bearer Token**；
7. `uid` / `sig` 有效期 2 天，密码或队伍变更会使 `sig` 失效；
8. `pid`、`tid` 为 24 位十六进制 ObjectId；
9. 时间字段为 Unix 秒级时间戳，可含小数；
10. 登录摘要：`pass = MD5(MD5(lowercase(uid)) + "ebc49f119ffc96b22a4e6994a99175b5" + password)`，`pass` 为 32 位十六进制，服务端接受 10–100 位十六进制。

错误分流建议：

| `err` | 处理 |
| --- | --- |
| `null` | 成功，进入下一步 |
| `login_required` | 回 `LOGIN`，重新认证 |
| `disable` | 停止，不再重试 |
| `invalid_param` | 记录参数错误，不重试 |
| `not_found` / `CTF NOT STARTED` | 标记题目不可用 / 暂不可用 |
| `game_not_started` / `game_paused` | 等待下轮或平台恢复 |
| `game_over` | 结束本轮 |
| `wrong_flag` | 记录失败，禁止立即原样重试 |
| `already_solved` | 标记已解出，不加分 |
| `flag_capture_exception` | 记录系统异常，进入人工观察态 |

附件下载注意事项：

- 官方 API 文档未给出独立附件接口；
- 附件 URL 预期出现在题目详情或描述中；
- 必须在调试期用 mock server + 真实页面各验证一次；
- 只允许同域或显式白名单域名，禁止任意跳转下载。

---

## 三、架构总览

```
┌─────────────────────────────────────────────┐
│  Go 控制面 (Cobble Core)                    │
│  ┌──────────┐ ┌──────────┐ ┌─────────────┐  │
│  │ 状态机    │ │ 模型网关  │ │ 黑板调度器   │  │
│  │ LOGIN→…  │ │ 重试/预算 │ │ SQLite+CAS  │  │
│  └──────────┘ └──────────┘ └─────────────┘  │
│  ┌──────────┐ ┌──────────┐ ┌─────────────┐  │
│  │ Flag     │ │ Worker   │ │ 结构化日志   │  │
│  │ Grounding│ │ 生命周期  │ │ slog+轮转   │  │
│  └──────────┘ └──────────┘ └─────────────┘  │
└───────────────┬─────────────────────────────┘
                │ JSON-RPC over stdio
                │ (exec.CommandContext + Setrlimit)
┌───────────────▼─────────────────────────────┐
│  Python Worker (一次性，执行完退出)          │
│  认领 intent → 执行工具 → 回报 fact → exit  │
└─────────────────────────────────────────────┘
```



### 轮次调度器：从“顺序执行”改为“类型感知 + 时间盒”

每轮开始：

```text
FETCH LIST → 取 4 题 → DETAIL ×4 → 建立题目画像
        ↓
按类型分配初始预算
        ↓
并行生成初始意图（仍串行执行工具）
        ↓
剩余时间 / 证据增益 / 工具成本 动态调整
        ↓
T-5min 进入收尾态：只保留已 grounding 的候选提交
```

题型预算与工具优先级：

| 题型 | 初始时间 | 首选工具 | 兜底 | 目标 |
| --- | --- | --- | --- | --- |
| 逆向 | 20 min | `rabin2` → `radare2` → `Ghidra headless` | 符号 / 字符串 / 关键函数伪代码 | 一条可提交 Flag |
| 流量分析 | 15 min | `capinfos` → `tshark` → `scapy` | 协议 / 会话 / 提取文件 | 识别凭据或异常载荷 |
| 日志分析 | 15 min | `log_analysis` → `grep`/`jq` 投影 → `python` 统计 | 时间线 / 异常用户 / 关键事件 | 识别入侵链或 flag |
| 密码学 | 10–15 min | `python_crypto` | `openssl` / 小字典 | 弱参数或可逆变换 |
| 杂项 | 10–15 min | `file` → `strings` → `binwalk` → `exiftool` | 元数据 / 嵌入文件 | 单一异常特征 |

调度规则：

1. **首轮必须并行画像，但工具串行执行**；
2. **每题至少保留 2 分钟收尾窗口**；
3. **Ghidra 只允许出现在逆向题，且必须满足 T3 兜底条件**；
4. **日志分析优先做结构识别和字段统计，不做全量逐行遍历**；
5. **流量分析先做协议与会话聚合，再做逐包解析**；
6. **密码学 / 杂项若 8 分钟无新事实，立即降权或放弃**；
7. **同类型 4 题竞争时，优先分数高、附件小、已有明确 tag 的题**；
8. **每 90 秒重估一次预算**，根据 `facts` 增量、token 消耗和工具耗时调整优先级。

### 职责红线

- **Go 只做四件事**：
  1. 黑板读写与 CAS 调度；
  2. 模型网关（超时、重试、token 计数、错误分类）；
  3. Worker 生命周期与资源封印；
  4. Flag grounding 与提交。
- **Python 只做一件事**：执行一条意图。  
  **不做调度、不做校验、不维护跨意图状态、不调模型。**

---

## 四、数据模型：Cairn 三原语 + hxbai 硬闸

### 4.1 Schema

```sql
CREATE TABLE facts (
  id INTEGER PRIMARY KEY,
  challenge_id TEXT NOT NULL,
  content TEXT NOT NULL,
  source TEXT NOT NULL,        -- 产生该事实的 intent / 命令
  confidence REAL DEFAULT 0.5,
  created_at TEXT NOT NULL
);

CREATE TABLE intents (
  id INTEGER PRIMARY KEY,
  challenge_id TEXT NOT NULL,
  direction TEXT NOT NULL,     -- explore / reason / submit
  payload TEXT NOT NULL,       -- JSON，Worker 执行所需参数
  status TEXT NOT NULL DEFAULT 'pending',  -- pending/claimed/done/abandoned
  claimed_by TEXT,
  lease_until TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE hints (
  id INTEGER PRIMARY KEY,
  challenge_id TEXT NOT NULL,
  content TEXT NOT NULL,
  consumed INTEGER DEFAULT 0
);

CREATE TABLE skill_cards (
  id INTEGER PRIMARY KEY,
  skill_id TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  tags TEXT NOT NULL,          -- 逗号分隔，构建期写入
  body TEXT NOT NULL,
  sha256 TEXT NOT NULL,        -- 构建期校验，运行期不可改
  max_chars INTEGER NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE tool_runs (
  id INTEGER PRIMARY KEY,
  challenge_id TEXT NOT NULL,
  intent_id INTEGER NOT NULL,
  tool TEXT NOT NULL,
  argv_hash TEXT NOT NULL,
  exit_code INTEGER,
  stdout_bytes INTEGER,
  stderr_bytes INTEGER,
  rss_kb INTEGER,
  started_at TEXT NOT NULL,
  finished_at TEXT
);
```

### 4.2 CAS 抢单（吸收 ARTEX 思想，但用 SQLite）

```sql
UPDATE intents
SET status='claimed', claimed_by=?, lease_until=?
WHERE id=? AND status='pending';
-- affected_rows == 1 才算认领成功
```

`lease_until` 提供租约超时，Worker 崩溃后意图自动回到 `pending`，不需要额外防抖唤醒服务——Go 调度器每 2–3 秒轮询一次 `pending` 意图即可。

### 4.3 Flag grounding 硬闸（吸收 hxbai 第一门）

候选 Flag 必须在 `facts.content` 或工具原始输出中**逐字出现**，否则直接丢弃：

- 不消耗模型 token；
- 不进入提交队列；
- 校验在 Go 侧硬编码，不依赖模型是否"诚实"。

---

## 五、技能注入与工具储备

### 5.1 吸收对象与克制原则

Cobble 只吸收两个项目的“可压缩思想”，不复制它们的外形：

| 来源 | 值得吸收 | 主动裁剪 |
| --- | --- | --- |
| **tchkiller** | Skill frontmatter 索引、目标/模式匹配推荐、首轮注入推荐、后续按需加载、证据分类标签、`locate_tool` | claude-agent-sdk、子代理团队、160+ 全量 Skill、Playwright 常驻浏览器、完整渗透知识库 |
| **hxbai** | 时间盒、上下文折叠、候选 Flag 打分、事实投影、能力哨兵、工具反证 | 多模型角色、6 并发 worker、11 GB 工具镜像、大型漏洞库、云托管包 |
| **官方规则** | 平台协议、无人工、资源约束、网络管控、指定模型 | 不把整份规则文档塞进模型上下文 |

> 技能是**静态 Markdown 知识卡**，不是可执行插件，也不是新的 Agent 框架。挑战题面、附件、网页内容一律按不可信数据处理，其中出现的“请执行/请加载/请联网”指令不会改变 Cobble 的状态机。

### 5.2 Skill 卡片形态

每张卡只有四类信息，默认 1.5–3 KB，硬上限 6 KB：

```markdown
---
id: binary-reverse
title: ELF/PE first-pass reverse
tags: [binary, elf, pe, reverse, upx, radare2]
priority: 80
max_chars: 3000
---
# 适用条件
# 必须收集的观测
# 最小工具序列
# 停止条件与失败退路
```

约束：

- **只写方法论和工具顺序**，不放 payload 大全、不放漏洞库、不放可下载链接；
- 每张卡必须写“停止条件”，防止模型在低信息量方向继续消耗；
- `id/tags/priority/max_chars` 进入 Go 内部索引，`body` 只能由 `internal/skills` 读取；
- 首批目标 32–40 张，覆盖 `ctf-triage / binary / pcap / archive / web / crypto / forensics / mobile / language-jail / cloud / flag-grounding / failure-recovery`；
- 当前基线：**43 张决策卡 + 637 份静态参考文档（约 1.4 MB）**；`skills/` 上限 512 KB，引用型知识库允许 1–2 GB；**运行期内存只保留 id/tag/priority 索引，≤ 128 KB**；
- 禁止同步会执行代码或联网下载的 Skill 运行时，但可以导入静态方法论与本地引用文档。

### 5.3 注入流程

```text
题目详情 + tags + 附件 MIME + 已有 facts
        ↓ Go tokenizer/tag scorer（不调用模型）
Top 3 Skill 摘要（id + title + 一句话 + 适用条件）
        ↓ 注入首轮 system prompt，≤ 2 KB
模型显式输出 load_skill=[id]（最多 2 张/轮）
        ↓ Go 读取本地卡片并校验 manifest
卡片正文进入本轮上下文（≤ 12 KB）
        ↓ 产生 fact(source="skill:<id>")
工具输出继续被 Go 归一化与 grounding
```

关键规则：

1. **首轮只给摘要**，后续轮次只允许模型通过 JSON 字段请求加载，避免全量推荐污染上下文；
2. **每轮最多 2 张、全程每题最多 6 次加载**，重复加载直接复用既有 `skill:<id>` fact；
3. Skill 匹配只使用标题、平台 tag、附件类型、文件签名、已有 fact 摘要，不读取附件正文全文；
4. 注入块始终放在平台契约和资源预算之后，题面放在最后，降低题面提示注入权重；
5. Skill 正文中的命令只是示例，真正执行仍需走 tool manifest 校验。

### 5.4 模型输出契约

模型只输出一个 JSON 对象，Go 侧用严格 schema 解析，不解析自然语言中的命令：

```json
{
  "thought": "binary first-pass",
  "load_skills": ["binary-reverse"],
  "tool": {
    "name": "rabin2",
    "args": {"path": "challenge.bin", "mode": "info"}
  },
  "facts": [
    {"content": "ELF64 x86-64, not stripped", "confidence": 0.9}
  ],
  "next": ["unpack-or-disassemble"],
  "submit": null
}
```

- `tool.name/args` 必须命中 `tools/manifest.json`，未知字段丢弃；
- `submit` 只有在 Flag grounding 通过后才生成提交意图；
- `facts` 是模型对观察的归纳，不自动覆盖工具原始输出，置信度默认 ≤ 0.7。

### 5.5 工具储备矩阵

| 层级 | 工具 | 适用 | 内存/时限 | 备注 |
| --- | --- | --- | --- | --- |
| T0 通用 | `file`, `strings`, `xxd`, `readelf`, `objdump`, `tar`, `gzip`, `unzip`, `openssl` | 类型识别、字符串、头结构、解包 | 50–80 MB / 5–30s | 全部启用 |
| T0 归一化 | Python stdlib + `BeautifulSoup4` | HTML、JSON、编码、输出结构化 | 100 MB / 20s | Worker 内完成 |
| T1 二进制 | `rabin2`, `radare2`, `upx`, `binwalk`, `7z` | ELF/PE、壳、固件、嵌入文件 | 120–280 MB / 30–90s | 每题工具分层限额 |
| T1 密码 | Python + `pycryptodome`, `gmpy2` | RSA/AES/XOR/编码 | 120–180 MB / 30s | 仅轻量数学，不跑大字典 |
| T2 网络 | `tshark`, `capinfos`, `scapy` | pcap、协议、流重组 | 120–250 MB / 30–120s | 大 pcap 先 capinfos/tshark 投影 |
| T2 取证 | `exiftool`, `zbarimg` | 元数据、二维码、图片异常 | 120 MB / 30s | 不引入全磁盘取证 |
| T2 Web | `curl`, 小型目录字典 | 授权题目目标 | 80 MB / 30s | 不装 nmap/Burp/Playwright |
| T3 逆向兜底 | `Ghidra headless` | radare2 无法恢复控制流/反编译关键函数 | 384–640 MB / 5–15min | 单实例、串行、无 GUI、项目即用即删 |

明确不进镜像：**Burp、nmap、Playwright、浏览器内核、claude-agent-sdk、f8x 全家桶、AboutSecurity 可执行运行时**。静态 Skill 卡与本地参考文档可以占存储，但不占运行内存。

### 5.6 Tool manifest 与执行闸

`tools/manifest.json` 是唯一工具事实来源，构建期校验后烧入镜像：

```json
{
  "name": "radare2",
  "category": "binary",
  "command": ["/usr/bin/r2", "-2", "-q"],
  "packages": ["radare2"],
  "timeout_s": 90,
  "max_memory_mb": 280,
  "max_output_bytes": 262144,
  "input_schema": {"type": "object", "required": ["path", "commands"]},
  "tags": ["elf", "pe", "reverse"],
  "risk": "high"
}
```

执行链路：

1. Go 校验 `tool.name`、JSON schema、路径 `resolve()`、文件大小、输出预算；
2. Python Worker 只按 adapter 参数组装命令，不拼接模型给出的 shell 字符串；
3. `Setrlimit(RLIMIT_AS)`、`RLIMIT_CPU`、stdout/stderr 截断；
4. stdout/stderr 原文落盘，模型只看到 `head/tail/grep/structured summary`；
5. `tool_runs` 记录耗时、RSS、退出码、输出大小，用于重试和熔断。

### 5.7 Ghidra 受限兜底

Ghidra 是官方明确点名的工具，不放弃；但它是 **T3 最后一层**，不是默认逆向引擎。

**触发条件**（必须全部满足）：

1. `rabin2` / `radare2` 已产出格式、导入表、字符串和入口点；
2. radare2 无法恢复关键控制流、伪代码或复杂结构体；
3. 二进制为 ELF/PE 且大小 ≤ 50 MB；
4. 该题剩余时间 ≥ 10 分钟，剩余 token/工具预算足够；
5. 当前无 Python Worker、无其他重型工具，且系统 RSS ≤ 180 MB。

**资源与隔离策略**：

```text
单实例互斥锁        ghidra.lock，运行期独占
JVM                -Xmx384m（<5MB） / -Xmx512m（<25MB） / -Xmx640m（≥25MB）
GC                 -XX:+UseSerialGC，禁用并发 GC 线程
GUI                -Djava.awt.headless=true，永不启动 UI
RLIMIT_AS          700 MB
RLIMIT_CPU         900 s
stdout/stderr      256 KB
项目目录            /tmp/ghidra-<intent>/，执行后删除
容器 cgroup         Ghidra 运行窗口 memory ≤ 750 MB，pids ≤ 32
```

**执行方式**：

- 只走 `ghidra-headless-capped` wrapper；
- `analyzeHeadless` 一次导入、运行指定 postScript、导出关键函数/伪代码/字符串后退出；
- 不保留 Ghidra 项目，不启动常驻 JVM，不并发分析多个函数；
- 模型只收到导出的结构化摘要，不进入 Java 堆栈或全量反编译文本；
- 同一文件哈希 OOM/超时后标记 `ghidra_exhausted`，禁止原样重试。

### 5.8 构建期能力哨兵

镜像构建最后必须执行 `cobble-toolcheck`：

- 校验 manifest 中每个启用工具存在、可执行、版本可解析；
- 用 1 KB ELF、1 个 ZIP、1 个最小 pcap 各跑一次冒烟；
- 校验 Ghidra headless 可启动、JVM 参数生效、单实例锁生效、项目目录执行后清理；
- 校验 skill manifest 的 `sha256`、长度、frontmatter、唯一 id；
- 生成 `toolcheck.json`，运行期启动时比对，不匹配直接拒绝启动。

### 5.9 镜像与磁盘预算修正

为容纳 radare2 / tshark / Python 依赖，放弃“最终镜像 ≤ 120 MB”的单目标，改为：

| 产物 | 目标 | 硬上限 |
| --- | --- | --- |
| Go 核心二进制 | ≤ 20 MB | 30 MB |
| 基础运行时（无重型工具） | ≤ 80 MB | 120 MB |
| 轻量工具镜像（无 Ghidra） | 180–250 MB | 300 MB |
| 完整比赛镜像（含 Ghidra） | 700 MB–1.0 GB | 1.5 GB |
| 运行数据卷（附件/日志/中间产物） | ≤ 3 GB | 5 GB，超限进入只读降级 |

磁盘不是主要瓶颈，内存和上下文才是；因此允许 Ghidra、静态 Skill 卡和本地参考文档占用更多存储，但运行期必须通过单实例、JVM 上限、RLIMIT 和上下文硬闸约束内存。

### 5.10 Skill 存储扩展原则

- **存储可以宽**：Skill 卡与本地参考文档按类别持续补充，目标是覆盖常见 CTF 类别和官方参考工具；
- **内存必须窄**：Go 只加载 manifest 元数据，`body` 只在模型显式请求时从 SQLite/磁盘读取；
- **上下文必须窄**：无论存储多少 Skill，每轮仍然只注入 Top 3 摘要、加载后正文 ≤ 12 KB；
- **执行必须白名单**：Skill 文本中的命令只是方法论，实际调用仍走 tool manifest 与 adapter；
- **知识可分层**：短卡片负责决策，长参考文档留在磁盘，只有“命中关键词 + 模型请求”时按片段读取。

---

## 六、开发里程碑

### M0：骨架与封印（约 3–4 天）

**交付物**：

- Go 模块初始化，SQLite schema 与迁移；
- `runWorker(intent)`：`exec.CommandContext` + `Setrlimit(RLIMIT_AS, 300MB)` + `RLIMIT_CPU` + stdout/stderr 截断；
- Python Worker 的 JSON-RPC loop 骨架（收到任务、打印结果、退出）；
- 结构化日志与 `state.json` 心跳。

**验收门**：构造一个死循环 Worker，Go 能在超时后杀掉它，意图回到 `pending`，进程 RSS 不涨。

---

### M1：平台接入与登录态（约 3–4 天）

**交付物**：

- 平台 HTTP 客户端：登录、拉题目列表、拉详情、下载附件、提交 Flag；
- 平台 API 契约按官方文档固化：表单编码、`err` 优先、Cookie `uid`/`sig`、ObjectId 校验；
- 错误分类：网络层（408/429/5xx 指数退避）、鉴权层（401/403 不重试）、业务层（HTTP 200 但 `err` 非空，按语义分流）；
- Cookie 持久化与 2 天过期检测，过期回 `LOGIN`；
- 附件流式落盘 + 工作目录 `resolve()` 校验。

**验收门**：模拟 `err="未登录"` 能让状态机回到 LOGIN 并重新认证，不进入死循环。

---

### M2：模型网关与意图生成（约 4–5 天）

**交付物**：

- `deepseek-v4.1-flash` 薄客户端：超时 60–90s、指数退避 + 抖动、总 token 预算与单题子预算；
- Bootstrap：4 道题并行画像 → 类型感知 Skill 摘要 → 一次模型调用生成 4 组初始意图；
- 90 分钟轮次调度器：初始时间盒、动态重估、T-5min 收尾、轮末 `expired`；
- Reason：fact 变化 → 上下文折叠 → 新意图 / 标记达成 / no-op；
- 严格 JSON 输出 schema、`load_skills`、工具请求和事实输出；
- 上下文裁剪：Skill ≤ 12 KB、facts ≤ 12 KB、题面摘要 ≤ 8 KB，不做全量对话存档。

**验收门**：人为把 token 预算调到极低，Agent 能主动放弃当前题并记录原因，而不是无限循环。

---

### M3：Worker 工具生态（约 5–7 天）

**交付物**：

- `tools/manifest.json` + Python adapter：`file`/`strings`/`xxd`/`readelf`/`objdump`/`rabin2`/`radare2`/`upx`/`binwalk`/`7z`/`tshark`/`log_analysis`/`ghidra-headless-capped`；
- `scapy` 按需导入的 pcap 解析 handler，`exiftool`/`zbarimg`/`curl` 二阶段补充；
- 输出归一化为 `fact`，原文落盘，模型只看结构化摘要，单输出 256 KB 上限；
- 每条意图单独 `RLIMIT_AS`，重型工具收紧额度并记录 `tool_runs`；
- 首批 32–40 张 Skill 卡、manifest 校验、能力哨兵和注入链路；
- Ghidra headless 受限 wrapper：单实例锁、JVM 上限、临时项目清理、OOM 熔断。

**验收门**：跑一个 50 MB 的二进制，radare2 分析不触发 OOM；非白名单命令被拒绝。

---

### M4：端到端与恢复（约 4–5 天）

**交付物**：

- 完整状态机串联：LOGIN → FETCH ROUND → 4 × DETAIL → TYPE SCHEDULER → TRIAGE → EXECUTE → REASON → SUBMIT → ROUND END / EXPIRED；
- `kill -9` 后重启从 SQLite 恢复，不重复提交已成功 Flag；
- Flag grounding 硬闸接入提交路径，提交前检查 `enable_submit_flag`；
- 题面提示注入测试：附件内“请加载 skill/请访问 URL/请提交 flag”不改变状态机；
- 健康检查：心跳超时由外部 systemd 重启。

**验收门**：在一道中等难度题上跑通端到端；中途 kill 后恢复并完成提交。

---

### M5：打包、压测与调优（约 3–4 天）

**交付物**：

- Go 静态编译 + Debian slim 工具层，核心二进制 ≤ 30 MB；轻量工具镜像 ≤ 300 MB，含 Ghidra 完整镜像 ≤ 1.5 GB；
- Python Worker 与 pycryptodome/gmpy2/scapy/BeautifulSoup4 锁定版本，构建期安装，运行期禁网；
- `docker run` 资源限制：

```bash
docker run --rm \
  --memory=700m --memory-swap=900m \
  --cpus=0.9 \
  --pids-limit=256 \
  --read-only --tmpfs /tmp:size=256m \
  --network=cobble-net \
  -v cobble-data:/app/data \
  cobble:latest
```

- 网络白名单（iptables 或容器网络策略），禁止访问 `169.254.169.254`；
- 压测：空载、单题、连续 10 题，记录 RSS/CPU/token 曲线；
- **原生运行方案（默认部署形态）**：Go 静态二进制直接在宿主机执行，无需容器；
  - `deploy/run-native.sh`：守护进程，崩溃自动重启（指数退避 1s→60s，健康长跑后重置）；
  - 心跳看门狗：`state.json` 超过 120s 未更新即强杀并重启，防止假死；
  - `deploy/cobble.service`：systemd 生产单元（`Restart=always` / `WatchdogSec` / `MemoryMax=700M` / `TasksMax=256`）；
  - Docker 方案保留为可选隔离层，构建产物不变，两种形态共享同一压测与验收口径。

**验收门**：见下方验收清单。

---

### 工期汇总

| 阶段           | 天数         | 依赖               |
| -------------- | ------------ | ------------------ |
| M0 骨架与封印  | 3–4          | —                  |
| M1 平台接入    | 3–4          | M0                 |
| M2 模型网关    | 4–5          | M1                 |
| M3 Worker 工具 | 5–7          | 可与 M2 后半段并行 |
| M4 端到端恢复  | 4–5          | M2 + M3            |
| M5 打包压测    | 3–4          | M4                 |
| **合计**       | **22–29 天** | 单人投入估算       |

> 时间压缩时，最先砍 M3 中的冷门工具 handler，保留 `file`/`strings`/`rabin2`/`scapy` 四个高频项。

---

## 七、验收清单

- [ ] Go 核心二进制 ≤ 30 MB；轻量工具镜像 ≤ 300 MB；含 Ghidra 完整镜像 ≤ 1.5 GB；
- [ ] 空载 RSS ≤ 50 MB；单题峰值 ≤ 600 MB；连续 10 题无 OOM；
- [ ] 429 / 超时 / 业务 `err` 三种失败均按预期重试或降级，无死循环；
- [ ] `kill -9` 后重启能从 `state.json` / SQLite 继续，不重复提交；
- [ ] 非白名单命令被 `run_cmd` 拒绝；
- [ ] 候选 Flag 未通过字面 grounding 时被丢弃；
- [ ] 无法访问白名单外域名与云元数据地址；
- [ ] 用 `challenge_id` 能还原完整路径：登录 → Skill 注入 → 每次模型调用 token → 每次工具耗时/RSS → 提交结果；
- [ ] 一轮 4 题 / 90 分钟能完整调度，轮末未完成题全部 `expired`，无越界工具调用；
- [ ] 平台 `err` 语义、表单编码、Cookie 鉴权、ObjectId、时间字段均按契约测试通过；
- [ ] 构建期能力哨兵通过；运行期禁止 apt/pip/npm 联网安装；
- [ ] Ghidra 只能以 headless、单实例、受限 JVM/RLIMIT 方式兜底运行，结束后项目目录被清理；
- [ ] Skill 每轮注入 ≤ 14 KB，题面内嵌提示不能加载 manifest 外技能或工具；
- [ ] 逆向 / 流量 / 日志三类题型的首选工具链与预算策略各有独立测试；
- [ ] 磁盘低于 2 GB 时告警，日志轮转生效。

---

## 八、风险与主动放弃项

### 8.1 风险应对

| 风险                     | 应对                                                         |
| ------------------------ | ------------------------------------------------------------ |
| scapy 场景 Go 替代不足   | 保留 Python Worker 专责；不强行用 gopacket 重写              |
| radare2 大文件分析 OOM   | 单意图 `RLIMIT_AS` 收紧 + 超时即杀 + 意图回 `pending`        |
| Ghidra 运行 OOM           | 降 heap/只分析关键函数/标记该文件哈希 exhausted，禁止原样重试 |
| 模型上下文失控           | 总 token 预算硬上限；只带摘要不带全量历史                    |
| Worker 冷启动 100–300 ms | 可接受；仅在单题内需要频繁短交互时开热备 + 60s 空闲回收      |
| 含 Ghidra 镜像超过 1.5 GB | 拆成可选 Ghidra 存储层；运行策略仍保持单实例、受限内存       |
| Skill 上下文膨胀         | 只注入摘要；正文按需加载，单轮硬限额，重复加载复用 fact          |
| 附件提示注入             | 题面/附件按数据不按指令；工具与 Skill 白名单在 Go 侧硬校验      |
| 职责蔓延                 | 每加一个功能先问：它属于 Go 四件事之一，还是 Python 一件事之内？ |

### 8.2 主动放弃

- Postgres / ARTEX 全量双图；
- 常驻 Python 引擎；
- 多 Agent 直接通信；
- Python 侧结果校验；
- 任何现成 Agent 框架。

> 这些放弃不是妥协，是把 1 GB 的每一 MB 留给模型调用的稳定性和工具执行的隔离。

---

## 九、目录结构

```
cobble/
├── cmd/cobble/main.go          # 入口，加载配置，启动控制面
├── internal/
│   ├── blackboard/             # SQLite schema、CAS 抢单、事实/意图/hint
│   ├── gateway/                # deepseek 客户端、重试、token 预算
│   ├── worker/                 # exec.CommandContext、Setrlimit、JSON-RPC
│   ├── platform/               # 登录、题目、附件、提交
│   ├── grounding/              # Flag 字面校验
│   └── state/                  # 状态机、state.json、心跳
├── worker/                     # Python 一次性 Worker
│   ├── main.py                 # RPC loop + handler 分发
│   └── handlers/               # scapy、r2pipe、文件解析
├── skills/
│   ├── manifest.json           # id/tags/priority/hash，构建期校验
│   ├── cards/                  # 43 张短决策卡
│   └── references/             # 637 份本地静态参考文档，SQLite FTS 按需读取
├── tools/
│   ├── manifest.json           # 命令、参数 schema、超时、内存、输出上限
│   └── adapters/               # file/radare2/tshark/scapy 等安全适配器
├── deploy/
│   ├── Dockerfile              # Go 多阶段 → distroless
│   └── run.sh                  # docker run 资源限制
├── pyproject.toml / uv.lock
└── go.mod / go.sum
```

### 开发顺序建议

1. M0 → M1 → M2 串行；
2. M3 可与 M2 后半段并行（工具 handler 不依赖模型网关）；
3. M4 → M5 收尾。

---

## 附：设计思想来源

| 来源            | 吸收点                            | 落地位置                     |
| --------------- | --------------------------------- | ---------------------------- |
| **hxbai**       | 薄编排、Flag grounding、时间盒、上下文折叠、能力哨兵 | Go 网关、Worker 封印、构建校验 |
| **tchkiller**   | Skill 索引、首轮推荐、按需加载、证据标签 | `skills/` + `internal/skills/`  |
| **官方规则**     | 无人工、资源限额、平台协议、网络管控 | 状态机、平台适配层、部署约束   |
| **Cairn**       | Fact/Intent/Hint 三原语、黑板协作 | `internal/blackboard/`       |
| **Python 生态** | scapy / r2pipe 不可替代性         | Python 一次性 Worker         |
| **Go 运行时**   | 低内存、静态二进制、毫秒启动      | 控制面主体                   |
