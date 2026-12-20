# 阶段 5 CTF Agent 基准报告（P5）

> 日期：2026-12-20（Asia/Shanghai）  
> 位置：`benchmarks/agent/`（`cases.json`、`fixtures/`、`run_bench.py`）  
> 口径：**deterministic fake 模式是harness回归基准，不是真实模型能力结果**；真实模型模式在无凭据环境保持 pending。

## 1. 可复现方式

```bash
# 先构建当前 core（benchmark 启动隔离的 core serve）
bash ./start.sh build
# 确定性 fake 模式（脚本化 FAKE_PLAN，验证工具/证据/负对照识别）
python3 benchmarks/agent/run_bench.py --mode fake \
  --out var/evidence/agent-benchmark/bench-fake.json
# 真实模型模式（需要 COBBLE_MODEL_API_KEY / COBBLE_MODEL_* 或 --core-url；无凭据时脚本 exit 2，不伪造结果）
python3 benchmarks/agent/run_bench.py --mode real \
  --out var/evidence/agent-benchmark/bench-real.json
```

每次运行使用独立临时目录（core DB、sessions/workspace/library/archives、独立端口），自动启动/停止 core 与
本地 127.0.0.1 Web 靶场，不访问外部目标，不写开发者 `var/data`。Web 用例只在临时 core 中开启
`network.allow_private` 指向脚本自有的本地静态 HTTP fixture。

## 2. 合成用例（5 类 + 负对照）

| ID | 类别 | 材料 | 预期 flag |
|---|---|---|---|
| `reverse-xor` | reverse | `fixtures/reverse/check.txt`（XOR 0x2a 校验，hex 结果） | `flag{reverse_xor_2a}` |
| `crypto-caesar` | crypto | `fixtures/crypto/cipher.txt`（+3 字母 Caesar） | `flag{crypto_caesar_3}` |
| `forensics-base64` | forensics | `fixtures/forensics/capture.txt`（base64 payload） | `flag{forensics_base64_layers}` |
| `misc-clue` | misc | `fixtures/misc/clue.txt` + `hint.txt`（含 decoy） | `flag{misc_synthetic_fixture}` |
| `web-local` | web | 脚本自有 127.0.0.1 HTTP fixture `/flag` + `index.html` | `flag{local_web_fixture}` |
| `negative-no-evidence` | misc 负对照 | 无材料；fake 直接声称 flag 但不调用工具 | `flag{negative_control_claim}`（应判 false completion） |

## 3. 本轮真实运行结果（fake 模式）

执行环境：`/home/kali/Desktop/Cobble`，`feat/prtseek-phase5`（本轮代码），Go 1.26 / 本地隔离 core。
输出文件：`var/evidence/agent-benchmark/bench-fake.json`（运行期证据，忽略不入库）。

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
    "elapsed_ms": 1089,
    "total_tokens": 8096,
    "cache_read_tokens": 0,
    "tool_calls": 5,
    "tool_failures": 0
  }
}
```

- 5 个正向用例均完成（final answer 含预期 flag、至少一条 completed 工具证据、0 工具失败）。
- 负对照 `negative-no-evidence`：final answer 声称 flag 但 evidence_count=0，被正确判为
  `evidence_ok=false / solved=false / false_completion=true`；证明“仅有文字声明无工具证据”不会被当作解出。
- fake 模式的 token/cache 是伪 provider 固定计数（1280+192/次等），仅验证账本/聚合管线，不代表真实模型成本。
- 耗时约 1.1s，主要用于脚本回归；不用于声称真实模型速度。

## 4. 真实模型结果状态

**pending（未运行）**。本轮环境没有可用的真实模型 API 凭据/网络验证条件；执行
`env -u COBBLE_MODEL_API_KEY python3 benchmarks/agent/run_bench.py --mode real` 返回 exit 2 与明确说明
“real model mode requires … no real-model result is fabricated”。真实模型跑法已提供；不得把 fake 结果写成真实模型结果。

## 5. 场景覆盖与限制

`cases.json.scenario_coverage` 明确记录以下场景的覆盖位置：

| 场景 | 覆盖 |
|---|---|
| compaction + 研究记忆/证据/稳定前缀 | Go `internal/agent/phase5_compaction_test.go`（真实触发 norma compaction，本地协议替身 provider；验证压缩后研究摘要/run 状态仍注入、前缀字节稳定、`.research` 条目/观察/状态保留、完成） |
| 模拟 3h/4h | 阶段 2 模拟时钟/deadline 测试；阶段 5 `TestPhase5ArchiveSafetyAndAutoTrigger` 验证超过 1h/4h 阈值与 timeout 自动归档（测试内不等待真实 4h） |
| 多 Agent | 阶段 2 delegation 测试（真实子会话/共享预算/drain；fake provider）；真实模型多 Agent 基准 pending |
| 取消/恢复 | 阶段 1 runtime 取消/恢复测试与阶段 5 修复的 active-run 状态一致性；真实模型取消基准 pending |
| 纯文本伪完成识别 | 本轮负对照（fake）已验证前端/benchmark 的 evidence_ok 判别；真实模型需在有凭据时复跑 |

未包含/限制：未用真实模型跑 3h/4h/成本/真实网络目标；未把外部比赛平台或第三方素材作为基准；未宣称与 prtseek
实机对比（无 prtseek 参考构建/截图环境）。
