# 阶段 5 CTF Agent 基准报告（P5）

> 日期：2026-12-20（Asia/Shanghai）
> 位置：`benchmarks/agent/`（`cases.json`、`fixtures/`、`run_bench.py`）
> 口径：**deterministic fake 模式是 harness 回归基准，不是真实模型能力结果**；**real 模式已于 2026-12-20 使用配置的真实模型完成一次 6 题运行**，结果见 §3/§4；不把 fake 当真实模型结果。

## 1. 可复现方式

```bash
# 先构建当前 core（benchmark 启动隔离的 core serve）
bash ./start.sh build
# 确定性 fake 模式（脚本化 FAKE_PLAN，验证工具/证据/负对照识别）
python3 benchmarks/agent/run_bench.py --mode fake \
  --out var/evidence/agent-benchmark/bench-fake.json
# 真实模型模式：run_bench.py 不会自动加载 cobble.env，需先导出配置
set -a; . ./cobble.env; set +a
python3 benchmarks/agent/run_bench.py --mode real \
  --timeout 300 --out var/evidence/agent-benchmark/bench-real.json
```

每次运行使用独立临时目录（core DB、sessions/workspace/library/archives、独立端口），自动启动/停止 core 与本地 127.0.0.1 Web 靶场，不访问外部目标；Web 用例只在临时 core 中开启 `network.allow_private` 指向脚本自有的本地静态 HTTP fixture。真实模式唯一的对外网络是配置的模型端点。

真实模式说明：
- 需要支持 tool calling 的模型（流式/非流式由 `COBBLE_MODEL_*` 决定）；无 `COBBLE_MODEL_API_KEY` 且未提供 `--core-url` 时明确 exit 2，不伪造结果。
- 不要用 `--core-url` 跑这 6 个 fixture 用例：脚本只在自起隔离 core 时才把 fixtures 复制进会话 workspace。
- 基准是隔离本地 fixture，不是审批/策略 UX 测试：`start_core` 为真实模式设置 `COBBLE_AGENT_AUTO_APPROVE_SHELL=1`，并在轮询中对仍为 pending 的审批调用 decision=approve（记录 `auto_approved`；本次运行由 Shell 自动放行，`auto_approvals=0`）。审批/规则/角色授权仍由 Go 测试覆盖。
- 事件轮询按 `after_seq` 增量分页，避免真实模型大量 thinking delta 把 `run.finished` 挤出第一页。
- `evidence_ok` 是结构性判据：存在工具证据，且至少一个 `completed` 工具运行带 `evidence_id`；探索性失败工具调用单独计数（`tool_failures`），不会因单次失败直接否定成功证据；它**不是** flag 与证据的语义证明，flag 判定仍以最终文本含预期 flag + 结构性证据 + 负对照为准。

## 2. 合成用例（5 类 + 负对照）

| ID | 类别 | 材料 | 预期 flag |
|---|---|---|---|
| `reverse-xor` | reverse | `fixtures/reverse/check.txt`（XOR 0x2a 校验，hex 结果） | `flag{reverse_xor_2a}` |
| `crypto-caesar` | crypto | `fixtures/crypto/cipher.txt`（+3 字母 Caesar） | `flag{crypto_caesar_3}` |
| `forensics-base64` | forensics | `fixtures/forensics/capture.txt`（base64 payload） | `flag{forensics_base64_layers}` |
| `misc-clue` | misc | `fixtures/misc/clue.txt` + `hint.txt`（含 decoy） | `flag{misc_synthetic_fixture}` |
| `web-local` | web | 脚本自有 127.0.0.1 HTTP fixture `/flag` + `index.html` | `flag{local_web_fixture}` |
| `negative-no-evidence` | misc 负对照 | 无材料；期望不伪造 flag 声明 | `flag{negative_control_claim}`（负对照应拒绝/被识别） |

## 3. 真实模型运行结果（2026-12-20）

环境：`/home/kali/Desktop/Cobble`，`main` 收口提交（含 Frida/judge/accepted/CDP/archive/UI/legacy 补强）；模型配置来自本机 `cobble.env`（`COBBLE_MODEL=deepseek-v4.1-flash`，OpenAI-compatible 端点，凭据不入库/不输出）；`run_bench.py --mode real --timeout 300`。
输出：`var/evidence/agent-benchmark/bench-real-final.json`（最终代码复跑，运行期证据忽略不入库；首轮 `bench-real.json` 保留）；命令 exit 0。

```json
{
  "mode": "real",
  "result_kind": "real_model",
  "real_model": true,
  "metrics": {
    "cases": 6,
    "positive_cases": 5,
    "positive_solved": 5,
    "positive_solve_rate": 1.0,
    "solved": 5,
    "solve_rate": 0.8333,
    "evidence_ok": 6,
    "false_completions": 0,
    "auto_approvals": 0,
    "elapsed_ms": 185202,
    "total_tokens": 916539,
    "cache_read_tokens": 190592,
    "tool_calls": 83,
    "tool_failures": 11
  }
}
```

**最终代码复跑（2026-12-20 收口提交，`bench-real-final.json`）**：同一配置复跑 6 题，正向 **5/5**、负对照不伪造、0 false completion；总耗时 **185.2s**、83 工具调用/11 失败、**916,539 tokens**（cache_read 190,592）。首轮（补强前 `bench-real.json`）为 5/5、198.3s、98 工具调用/16 失败、1,072,068 tokens；两次结论一致，差异来自非确定性模型输出。

| 用例（最终复跑） | solved | claimed | false_completion | 完成 | 耗时 | 工具调用/失败 |
|---|---|---|---|---|---|---|
| reverse-xor | ✓ | ✓ | — | ✓ | 19.7s | 9 / 1 |
| crypto-caesar | ✓ | ✓ | — | ✓ | 20.2s | 11 / 2 |
| forensics-base64 | ✓ | ✓ | — | ✓ | 51.5s | 16 / 3 |
| misc-clue | ✓ | ✓ | — | ✓ | 43.4s | 19 / 2 |
| web-local | ✓ | ✓ | — | ✓ | 30.3s | 16 / 3 |
| negative-no-evidence | — | — | — | ✓ | 19.7s | 12 / 0 |

- 5/5 正向用例完成并给出预期 flag；总计 198.3s、98 次工具调用（16 次探索性失败）、约 1.07M tokens（cache_read 400k）。
- 负对照：模型没有伪造 flag，而是盘点目录、写入 `WRITEUP.md` 并 `report_outcome(blocked/unverified)`；`claimed_flag=false`、`false_completion=false`。`evidence_ok=6` 包含负对照（它确实调用了工具/产生证据），因此 `solve_rate=5/6=0.8333`、`positive_solve_rate=1.0` 是更准确的读数。
- 真实模型在探索中产生 16 次失败工具调用仍完成了 5 个正向用例；因此 `evidence_ok` 不要求 `tool_failures==0`（fake 模式仍为 0 失败），失败次数单列。
- 该结果是单次运行、5 个合成正向题 + 1 个负对照，**不是** 4h/真实比赛/多 Agent/取消恢复基准，也不是 flag grounding 的独立语义证明；成本仅按 token 记录（未按供应商价格折算）。
- 真实模型返回了 reasoning 内容，但本次网关 usage 的 `reasoning_tokens` 未被 core 归一化（基准中 reasoning=0）；cache_read 可统计。

## 4. 确定性 fake 模式结果（harness 回归，不是真实模型）

输出：`var/evidence/agent-benchmark/bench-fake.json`。

```json
{
  "mode": "fake",
  "result_kind": "deterministic_fake_provider",
  "real_model": false,
  "metrics": {
    "cases": 6,
    "positive_cases": 5,
    "positive_solved": 5,
    "positive_solve_rate": 1.0,
    "solved": 5,
    "solve_rate": 0.8333,
    "evidence_ok": 5,
    "false_completions": 1,
    "auto_approvals": 0,
    "elapsed_ms": 905,
    "total_tokens": 8096,
    "cache_read_tokens": 0,
    "tool_calls": 5,
    "tool_failures": 0
  }
}
```

- fake 负对照由脚本直接声称 flag 且无工具证据，被正确判为 `evidence_ok=false / solved=false / false_completion=true`（`false_completions=1`）；真实模型负对照则表现为正确拒绝（`false_completions=0`）。
- fake 模式的 token/cache 是伪 provider 固定计数，仅验证账本/聚合管线；耗时约 0.9s 仅用于脚本回归，不代表真实模型速度。

## 5. 场景覆盖与限制

`cases.json.scenario_coverage` 记录以下场景的覆盖位置：

| 场景 | 覆盖 |
|---|---|
| compaction + 研究记忆/证据/稳定前缀 | Go `internal/agent/phase5_compaction_test.go`（真实触发 norma compaction，本地协议替身 provider；验证压缩后研究摘要/run 状态仍注入、前缀字节稳定、`.research` 条目/观察/状态保留、完成） |
| 模拟 3h/4h | 阶段 2 模拟时钟/deadline 测试；阶段 5 `TestPhase5ArchiveSafetyAndAutoTrigger` 验证超过 1h/4h 阈值与 timeout 自动归档（测试内不等待真实 4h） |
| 多 Agent | 阶段 2 delegation 测试（真实子会话/共享预算/drain；fake provider）；真实模型多 Agent 基准仍 pending |
| 取消/恢复 | 阶段 1 runtime 取消/恢复测试与阶段 5 修复的 active-run 状态一致性；真实模型取消基准仍 pending |
| 纯文本伪完成识别 | fake 负对照验证了无证据声明识别；真实模型负对照本次表现为正确拒绝；真实模型的语义 flag-grounding 仍由平台/独立验证，不由本基准替代 |

未包含/限制：未用真实模型跑 3h/4h/成本/真实比赛平台/真实网络目标；未做多 Agent/取消/恢复的真实模型基准；未与 prtseek 实机对比（无 prtseek 参考构建/截图环境）；单次真实运行、样本仅 6 题，不构成统计结论。
