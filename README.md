# Cobble

Cobble 是一个面向 1 vCPU / 1 GB 内存比赛环境的自主 CTF Agent。它把任务拆成安全、可恢复、可审计的执行流水线：

```text
平台拉题 → 模型规划 → 白名单工具执行 → 原始证据落盘 → 模型再规划 → flag grounding → 平台提交
```

设计目标是：在严格限制 CPU、内存、路径和网络访问的前提下，让模型能够持续分析赛题、保留原始证据，并且只在有字面证据时提交 flag。

完整设计背景见 [`Agent_Dev_Plan.md`](Agent_Dev_Plan.md)，最近一次 harness 评估见 [`docs/COBBLE_HARNESS_CONTEXT_EVALUATION.md`](docs/COBBLE_HARNESS_CONTEXT_EVALUATION.md)。

## 目录

- [架构总览](#架构总览)
- [快速开始](#快速开始)
- [构建与测试](#构建与测试)
- [运行方式](#运行方式)
- [环境变量](#环境变量)
- [状态机与数据流](#状态机与数据流)
- [工具沙箱与白名单](#工具沙箱与白名单)
- [Flag 判断与提交策略](flag-判断与提交策略)
- [模型会话记录](#模型会话记录)
- [运行数据与排查](#运行数据与排查)
- [模拟环境测试](#模拟环境测试)
- [常见问题排查](#常见问题排查)
- [安全边界](#安全边界)
- [目录结构](#目录结构)

## 架构总览

Cobble 由五层组成：

1. **Platform Adapter**
   - 登录比赛平台；
   - 拉取题目列表和详情；
   - 下载附件；
   - 提交 flag；
   - 只把平台 `accepted/rejected` 视为最终权威。

2. **Orchestrator**
   - 将题目、技能摘要、已知 facts、工具目录组织成模型上下文；
   - 要求模型返回严格 JSON plan；
   - 生成新的 tool intents 或候选 flag；
   - 管理 token 预算和题目级预算；
   - 如果当前 plan 已经排入多个 intent，则先执行完整批次，等队列清空后再进入下一轮 reason，减少模型往返和超时重试风险；
   - 队列清空后会继续重规划未完成题目，避免某一道题的空 plan 让其他题目失去调度机会；
   - `continue` 但没有给出下一步 intent 会被记录为 abandon，不允许状态机空转等待。

3. **Worker Executor**
   - 一次只执行一个 intent；
   - 通过 Go self-shim 设置 `RLIMIT_AS` / `RLIMIT_CPU`；
   - 杀掉整个进程组；
   - 限制 stdout/stderr 大小；
   - 将原始输出写入文件。

4. **Evidence Store**
   - SQLite 保存 challenges、intents、facts、tool_runs、submissions；
   - 工具 stdout/stderr 保存为原始文件；
   - facts 中保存 raw evidence 路径和结构化摘要；
   - grounding 阶段读取原始 stdout 作为权威证据。

5. **Verifier / Submitter**
   - 只接受模型显式提出的 candidate flag；
   - candidate 必须字面出现在 facts 或原始工具输出中；
   - 还必须符合赛题说明中的显式格式；
   - 同一 flag 不重复提交；
   - 全部可提交题目 accepted 后自动早停。

## 快速开始

以下命令默认在 Linux 项目根目录执行。

### 1. 准备依赖

需要：

- Go 1.26+
- Python 3.12（离线包内置 `tools/python`）
- SQLite
- 比赛环境可用的分析工具（见 `tools/manifest.json`）

项目内置的远端开发环境工具链位于：

```bash
tools/bin/go
tools/bin/python
```

Python 3.12 的完整离线包清单见
[`tools/python-requirements.txt`](tools/python-requirements.txt)，精确锁定结果见
[`tools/python-freeze.txt`](tools/python-freeze.txt)。安装后的运行时位于
`tools/python`，包含 PWN/REV、Crypto、Web、Forensics/Stego 和 Python 字节码分析库。

### 2. 配置环境变量

建议将私密配置保存为 `cobble.env`。该文件已被 `.gitignore` 忽略。

```bash
cp deploy/cobble.env.example cobble.env
chmod 600 cobble.env
vi cobble.env
```

最小配置示例：

```bash
export COBBLE_PLATFORM_URL="https://contest.example.com"
export COBBLE_UID="your-uid"
export COBBLE_PASSWORD="your-password"

export COBBLE_MODEL_BASE_URL="https://model.example.com/v1"
export COBBLE_MODEL_API_KEY="your-api-key"
export COBBLE_MODEL="deepseek-v4.1-flash"

# Optional soft cost monitoring threshold; never abandons work.
export COBBLE_TOKEN_BUDGET=500000
export COBBLE_ROUND_MINUTES=90
```

### 3. 构建

```bash
tools/bin/go build -trimpath -ldflags="-s -w" -o bin/cobble ./cmd/cobble
```

产物：

```text
bin/cobble
```

### 4. 平台连通性检查

```bash
set -a
. ./cobble.env
set +a

bin/cobble \
  -db cobble.db \
  -state state.json \
  -worker worker/main.py \
  -tools tools/manifest.json \
  -skills skills/manifest.json \
  platform-check
```

成功时会输出题目 ID、分数和标题。

### 5. 启动一轮自主解题

```bash
set -a
. ./cobble.env
set +a

export COBBLE_WORKDIR="$PWD"

bin/cobble \
  -db cobble.db \
  -state state.json \
  -worker worker/main.py \
  -tools tools/manifest.json \
  -skills skills/manifest.json \
  run
```

一轮结束时，SQLite 中会保留完整状态，便于复盘和崩溃恢复。

## 构建与测试

### Go 测试

```bash
tools/bin/go test ./...
```

### 静态检查

```bash
tools/bin/go vet ./...
```

### Python worker 语法检查

```bash
tools/bin/python -m compileall -q worker
```

### 离线工具自检

```bash
source tools/env.sh
tools/bin/cobble-toolcheck
```

该检查会验证 Python 包清单、核心 CTF 模块、原生 `libzbar`、Go 工具链和 Go 离线测试。

### 里程碑测试

```bash
./scripts/m0_test.sh
./scripts/m3_test.sh
./scripts/m4_test.sh
./scripts/m5_test.sh
```

注意：`m5_test.sh` 会启动本地 mock 平台和模型，用于验证多轮运行、崩溃恢复、提交去重和资源上限。

## 运行方式

### 手动运行一轮

适用于调试：

```bash
bin/cobble ... run
```

### Supervisor 运行

调试阶段结束后，为当前比赛轮次启动全托管自修复模式：

```bash
./deploy/run-native.sh
```

特点：

- 进程异常退出、心跳停滞、连续工具失败、error/warning 洪水和模型调用异常会创建 incident；
- 收集 agent/session/model audit、SQLite 错误记录和相关源码，发送给现有模型通道诊断；
- 模型只能返回受限 unified diff，不能执行 shell 命令；
- patch 在远程经过路径白名单、dry-run、targeted test、`go vet`、worker 编译、全量测试和 candidate smoke 后才会原子替换二进制；
- 单 incident 最多 3 轮补丁，失败自动回滚并保守重启；
- 重启复用同一个 SQLite 状态和 `COBBLE_ROUND_DEADLINE`，不会重置 90 分钟；
- 已 accepted 的 flag 不会重复提交。

正常修复记录位于 `data/selfheal/`，incident 和 patch 验证结果同时写入 SQLite 的
`selfheal_incidents` 与 `selfheal_repairs` 表。

监控只读取 bounded 日志尾部，不把全量日志常驻内存。m5 压测中 self-heal
supervisor RSS 约 13MB；代码修复前会先停止 agent/worker，candidate build
额外限制为 512MB，可用内存低于 200MB 时只执行保守重启。

### systemd 运行

参考：

```text
deploy/cobble.service
```

可以根据部署路径修改 `WorkingDirectory`、`EnvironmentFile` 和 `ExecStart`。

## 环境变量

### 平台配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_PLATFORM_URL` | 必填 | 比赛平台 base URL |
| `COBBLE_UID` | 必填 | 平台用户名 |
| `COBBLE_PASSWORD` | 必填 | 平台密码 |
| `COBBLE_PLATFORM_PROBLEM_TYPE` | 空 | 平台题目类型 |
| `COBBLE_PLATFORM_LOGIN_PATH` | `/api/login` | 登录接口路径 |
| `COBBLE_PLATFORM_LIST_PATH` | `/api/challenge/list` | 题目列表接口 |
| `COBBLE_PLATFORM_QUERY_PATH` | `/api/challenge/query` | 题目详情接口 |
| `COBBLE_PLATFORM_SUBMIT_PATH` | `/api/challenge/submit_flag` | flag 提交接口 |
| `COBBLE_COOKIE_PATH` | `cookies.json` | 登录 cookie 持久化路径 |
| `COBBLE_ALLOW_HOSTS` | 空 | 附件下载额外允许的 host 白名单 |

### 模型配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_MODEL_BASE_URL` | `https://api.deepseek.com` | OpenAI-compatible API base URL |
| `COBBLE_MODEL_API_KEY` | 必填 | 模型 API key |
| `COBBLE_MODEL` | `deepseek-v4.1-flash` | 模型名 |
| `COBBLE_TOKEN_BUDGET` | `0` | 可选软成本监控阈值，达到后只提示，不触发 abandon |
| `COBBLE_TOTAL_TOKEN_HARD_LIMIT` | 空 | 可选全局硬上限，仅成本/速率保护需要时设置 |
| `COBBLE_MODEL_AUDIT_PATH` | `$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl` | 模型完整会话审计日志 |
| `COBBLE_MAX_OUTPUT_TOKENS` | `131072` | 解题规划模型的单次最大输出 token |

### 轮次配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_ROUND_MINUTES` | `90` | 一轮时长 |
| `COBBLE_ROUND_SECONDS` | 空 | 如果设置，则覆盖分钟配置，便于测试 |
| `COBBLE_WORKDIR` | 当前目录 | 附件、工具输出、审计日志的根目录 |
| `COBBLE_PYTHON` | `python3` | Worker Python 解释器 |

### Self-Heal 配置

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `COBBLE_HEARTBEAT_TIMEOUT` | `120s` | 心跳过期时间 |
| `COBBLE_SELFHEAL_STALL_TIMEOUT` | `180s` | 有工作量但无进展的停滞阈值 |
| `COBBLE_SELFHEAL_ERROR_WINDOW` | `10m` | 错误统计窗口 |
| `COBBLE_SELFHEAL_ERROR_THRESHOLD` | `20` | 去重后的 error/warning 洪水阈值 |
| `COBBLE_SELFHEAL_CONSECUTIVE_FAILURES` | `5` | 连续失败 intent 阈值 |
| `COBBLE_SELFHEAL_MAX_INCIDENTS` | `6` | 单轮最多 incident 数 |
| `COBBLE_SELFHEAL_MAX_PATCH_ROUNDS` | `3` | 单 incident 最多补丁轮次 |
| `COBBLE_SELFHEAL_TOKEN_BUDGET` | `120000` | 自修复软 token 预算 |
| `COBBLE_SELFHEAL_TOKEN_HARD_LIMIT` | `150000` | 自修复硬 token 上限 |
| `COBBLE_SELFHEAL_INCIDENT_TOKEN_LIMIT` | `32000` | 单 incident token 上限 |
| `COBBLE_SELFHEAL_CONTEXT_BYTES` | `16384` | 诊断上下文上限 |
| `COBBLE_SELFHEAL_BUILD_MEMORY_KB` | `524288` | candidate build 内存上限 |
| `COBBLE_SELFHEAL_DIAGNOSE` | `1` | 是否启用模型诊断和代码修复 |

## 状态机与数据流

每一轮按以下状态执行：

```text
FETCH ROUND
   ↓
DETAIL + ATTACHMENTS
   ↓
TRIAGE / BOOTSTRAP
   ↓
EXECUTE PLANNED BATCH
   ↓
REASON WHEN QUEUE DRAINS
   ↓
SUBMIT
   ↓
ROUND END / EARLY STOP
```

### SQLite 表

默认数据库路径由 `-db` 指定。

| 表 | 内容 |
|---|---|
| `challenges` | 题目 ID、标题、类型、分数、状态 |
| `intents` | 模型生成的工具调用意图和执行结果 |
| `facts` | 附件路径、工具摘要、模型推理、候选 flag |
| `tool_runs` | 工具审计记录：exit code、耗时、stdout/stderr 大小、RSS |
| `submissions` | flag 提交台账和平台结果 |

### 常用查询

查看题目状态：

```bash
sqlite3 -header -column cobble.db \
  "select pid,title,status,score from challenges order by pid;"
```

查看提交结果：

```bash
sqlite3 -header -column cobble.db \
  "select challenge_id,flag,status,score,datetime(created_at,'unixepoch') as time
   from submissions order by id;"
```

查看工具调用：

```bash
sqlite3 -header -column cobble.db \
  "select id,challenge_id,tool,exit_code,duration_ms
   from tool_runs order by id;"
```

查看意图时间线：

```bash
sqlite3 -header -column cobble.db \
  "select id,challenge_id,status,
          datetime(created_at,'unixepoch') as created,
          datetime(updated_at,'unixepoch') as updated,
          json_extract(payload,'$.tool') as tool
   from intents order by id;"
```

## 工具沙箱与白名单

工具配置的唯一来源是：

```text
tools/manifest.json
```

每个工具包含：

- name；
- category；
- command；
- timeout；
- memory；
- input schema；
- risk；
- tags。

执行时有多层限制：

1. Go executor 拒绝未在 manifest 中登记的工具；
2. Python handler 使用固定 argv builder，不接受自由 shell 字符串；
3. 文件参数必须解析后位于 `COBBLE_WORKDIR` 内；
4. 子进程继承 `RLIMIT_AS` / `RLIMIT_CPU`；
5. 超时后杀掉整个进程组；
6. stdout/stderr 最多保留 256 KB；
7. 原始输出写入 `data/tool-logs/`；
8. 模型只收到摘要和 raw evidence 路径。

## Flag 判断与提交策略

Cobble 的 flag 策略分为三层。

### 1. 赛题显式说明最高优先

如果题目 description 明确说明格式，例如：

```text
flag format is flag{...}
答案格式：poa::xxxx
提交格式：poa::xxxx
submission format: poa::xxxx
```

则只有符合该格式的 candidate 才能进入提交。

如果赛题要求 `poa::...`，模型即使找到了 `flag{...}`，也会被 grounding gate 拒绝。

### 2. 无显式说明时的默认格式

无显式说明时，Cobble 认可以下常见格式：

```text
flag{...}
ctf{...}
poa::...
poa：：...
```

### 3. 字面 grounding 是硬闸

candidate 必须：

- 长度和字符合法；
- 无控制字符；
- 无空白；
- 字面出现在 facts 或原始工具输出中；
- 未在同一个 challenge 中提交过。

平台返回 `accepted` 后，challenge 才会被标记为 `solved`。模型的 `solved` verdict 只是候选，不是最终状态。

## 模型会话记录

Cobble 会把每一次模型调用写入 JSONL 审计日志，便于完整复盘模型看到了什么、返回了什么、耗时多少、是否重试。

默认路径：

```text
$COBBLE_WORKDIR/data/model-calls/model-calls.jsonl
```

可用环境变量覆盖：

```bash
export COBBLE_MODEL_AUDIT_PATH=/path/to/model-calls.jsonl
```

每行是一条完整 JSON 记录：

```json
{
  "call_id": "1792670400000000000-1",
  "timestamp": "2026-10-22T12:00:00Z",
  "model": "deepseek-v4.1-flash",
  "system": "完整 system prompt",
  "user": "完整 user prompt",
  "max_tokens": 512,
  "response": "模型原始 JSON 输出",
  "usage": {
    "prompt_tokens": 1234,
    "completion_tokens": 56,
    "total_tokens": 1290,
    "cache_observed": true,
    "cache_read_tokens": 896,
    "cache_write_tokens": 0,
    "cache_hit_tokens": 896,
    "cache_miss_tokens": 338
  },
  "duration_ms": 82123,
  "attempts": 2,
  "error": ""
}
```

审计日志不包含 API key。

### 查看缓存 token 与命中率

缓存字段会按 OpenAI、DeepSeek、Anthropic 兼容格式统一落盘；`cache_observed` 为
`false` 表示当前响应没有返回可用的缓存统计，此时不应把命中率当作 0%。

```bash
jq -r 'select(.usage.cache_observed) | [.timestamp,.usage.prompt_tokens,.usage.cache_read_tokens,.usage.cache_write_tokens,.usage.cache_hit_tokens,.usage.cache_miss_tokens] | @tsv' \
  data/model-calls/model-calls.jsonl

cobble metrics | jq '{model_calls, cache_observed_calls, cache_hit_tokens, cache_miss_tokens, cache_hit_rate}'
```

`cobble metrics` 的 `cache_hit_rate` 仅在缓存分母大于 0 时输出 JSON number；
没有可观测缓存数据时输出 `null`。

### 查看调用耗时和重试次数

```bash
jq -r '[.timestamp,.duration_ms,.attempts,.usage.total_tokens] | @tsv' \
  data/model-calls/model-calls.jsonl
```

### 找出慢调用

```bash
jq 'select(.duration_ms > 10000)' \
  data/model-calls/model-calls.jsonl
```

### 查看完整 system prompt

```bash
jq -r '.system' data/model-calls/model-calls.jsonl | less
```

### 查看完整 user prompt

```bash
jq -r '.user' data/model-calls/model-calls.jsonl | less
```

### 查看某次模型返回的 plan

```bash
jq -r '.response' data/model-calls/model-calls.jsonl | jq .
```

### 判断是否发生了超时重试

重点关注：

```text
duration_ms
attempts
error
```

典型特征：

```text
duration_ms ≈ 75000–85000
attempts = 2
error = ""
```

这通常表示第一次请求耗时达到 75 秒超时，随后重试成功。Cobble 默认：

```text
单次请求超时：75 秒
最大重试次数：3
基础 backoff：1 秒 + jitter
```

## 运行数据与排查

一次完整运行的产物通常包括：

```text
cobble.db
state.json
cookies.json
data/
  model-calls/model-calls.jsonl
  tool-logs/*.stdout
  tool-logs/*.stderr
logs/cobble.log
```

### 优先查看顺序

1. `logs/cobble.log`
   - worker 是否成功；
   - flag 是否 accepted；
   - 是否触发早停；
   - 是否出现 warn/error。

2. `data/model-calls/model-calls.jsonl`
   - 每次模型调用耗时；
   - attempts；
   - 完整 prompt；
   - 完整 response；
   - token 使用。

3. SQLite `intents` 和 `tool_runs`
   - 工具执行时间线；
   - 每个工具真实耗时；
   - exit code。

4. `data/tool-logs/`
   - 原始 stdout/stderr；
   - grounding 使用的原始证据。

### 判断耗时来源

如果总运行时间变长，先拆分：

```text
总耗时 = 模型调用耗时 + 工具执行耗时 + 平台请求耗时 + 轮询/启动开销
```

快速判断：

```bash
# 工具总耗时，单位毫秒
sqlite3 cobble.db "select sum(duration_ms) from tool_runs;"

# 模型调用总耗时，单位毫秒
jq -s 'map(.duration_ms) | add' data/model-calls/model-calls.jsonl

# 模型调用次数
jq -s 'length' data/model-calls/model-calls.jsonl
```

工具耗时通常应该是毫秒级。如果总耗时明显大于工具总耗时，大概率是模型调用或模型重试导致。

Cobble 会按批执行模型已经排队的 intent。只有当 pending intent 队列清空后，才会再次调用模型 reason。这可以避免“模型一次规划了多个工具，但每执行一个工具都再等一次模型”的额外耗时。

## 模拟环境测试

### 本地 mock 平台

启动 mock：

```bash
python3 scripts/mock_contest_platform.py \
  --host 127.0.0.1 \
  --port 18080 \
  --base-url http://127.0.0.1:18080 \
  --uid cobble \
  --password pw \
  --fixture scripts/fixtures/contest/challenges.json \
  --stats-file mock_stats.json \
  --verbose
```

配置 Cobble 指向 mock：

```bash
export COBBLE_PLATFORM_URL=http://127.0.0.1:18080
export COBBLE_UID=cobble
export COBBLE_PASSWORD=pw
```

然后运行 `bin/cobble ... run`。

### 自动化端到端

```bash
./scripts/m4_test.sh
./scripts/m5_test.sh
```

### 建议每次代码优化后验证

- `go test ./...`
- `go vet ./...`
- `python3 -m compileall worker`
- 四题 mock 全部 accepted
- 全部 accepted 后触发早停
- `model-calls.jsonl` 中能看到完整 prompt/response/耗时/attempts

## 常见问题排查

### 1. 运行时间明显变长

先确认工具数量和工具耗时：

```bash
sqlite3 cobble.db \
  "select count(*), sum(duration_ms) from tool_runs;"
```

再查看模型慢调用：

```bash
jq 'select(.duration_ms > 10000)' \
  data/model-calls/model-calls.jsonl
```

如果看到 `attempts > 1`，说明发生过网络错误、429 或 5xx 重试。如果 `duration_ms` 接近 75 秒，通常是单次请求超时后重试。

### 2. 找不到模型会话记录

确认文件：

```bash
find "$COBBLE_WORKDIR" -path '*model-calls*' -type f
```

如果不存在，检查：

```bash
echo "$COBBLE_MODEL_AUDIT_PATH"
ls -l "$COBBLE_WORKDIR/data/model-calls/"
```

旧版本 Cobble 没有模型审计日志。如果需要完整会话记录，请使用包含 gateway audit 功能的新版本运行。

### 3. Candidate flag 被 grounding 拒绝

检查：

```bash
sqlite3 -header -column cobble.db \
  "select challenge_id,content,source
   from facts
   where content like 'candidate flag:%'
   order by id;"
```

再检查原始工具输出：

```bash
find data/tool-logs -type f -maxdepth 1 -print
```

candidate 必须与原始输出字面一致，大小写也不能不同。

### 4. 平台 rejected

查看提交台账：

```bash
sqlite3 -header -column cobble.db \
  "select challenge_id,flag,status,score
   from submissions order by id;"
```

平台 rejected 后，Cobble 不会把该 challenge 标记为 solved，模型仍可继续探索其他证据。

### 5. 全部 accepted 后仍在运行

确认日志中出现：

```text
all submittable challenges accepted; stopping round early
round ended
```

如果没有，检查是否所有题目都满足：

```text
enable_submit_flag = true
submissions.status = accepted
```

### 6. Worker 超时或 OOM

查看：

```bash
sqlite3 -header -column cobble.db \
  "select * from tool_runs order by id desc;"
```

再查看 stderr：

```bash
find data/tool-logs -name '*.stderr' -type f -print
```

必要时调整 `tools/manifest.json` 中该工具的 `timeout_s` 或 `max_memory_mb`。

## 安全边界

- 不执行自由 shell 命令；
- 工具名和 argv 均受白名单限制；
- 文件访问限制在工作目录内；
- 附件下载限制平台来源和显式允许 host；
- worker 有内存和 CPU 上限；
- 超时杀整个进程组；
- 模型输出使用严格 JSON schema；
- API key 不写入模型审计日志；
- flag 提交前必须通过字面 grounding。

## 目录结构

```text
cmd/cobble/              Go CLI 和入口
internal/blackboard/     SQLite 状态存储
internal/platform/       比赛平台 HTTP 适配
internal/gateway/         模型网关、预算、审计日志
internal/state/           轮次状态机、orchestrator、submitter
internal/worker/          Go worker executor 和 self-shim
worker/                   Python one-shot worker
worker/handlers/          具体工具 handler
tools/manifest.json       工具白名单和 schema
skills/manifest.json      技能卡片
scripts/                  mock、测试和运维脚本
deploy/                   native/systemd/Docker 部署
data/                     运行期附件、工具日志、模型审计日志
runs/                     本地测试运行目录，已忽略
```

## 开发约定

修改代码后建议执行：

```bash
tools/bin/gofmt -w <changed .go files>
tools/bin/go test ./...
tools/bin/go vet ./...
python3 -m compileall worker
```

涉及 flag、grounding、模型调用、平台提交时，必须增加或更新对应测试，并至少跑一次四题 mock 端到端测试。


## P0 Harness Enhancements

Cobble now includes DSH-inspired P0 harness patterns without adding a Node/DSH
runtime:

- append-only session events under `data/sessions/<session_id>/events.jsonl`;
- immutable artifact/chunk indexing for raw tool stdout/stderr;
- `read_evidence` action for exact raw evidence slices;
- `tool_schema` action for exact on-demand tool schema lookup;
- token-estimated context folding and evidence handles in prompts;
- duplicate action suppression, no-yield tracking, and stagnation warnings;
- model-call and tool-yield metrics in SQLite schema v4.

See `docs/P0_DSH_PATTERN_ENHANCEMENTS.md` for details.


## P1/P2 Advanced Harness

P1/P2 harness extensions are documented in `docs/P1_P2_ADVANCED_HARNESS.md`.
