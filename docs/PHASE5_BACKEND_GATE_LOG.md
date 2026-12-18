# 第五阶段后端门禁记录（2026-12-18）

工作区：`/home/kali/Desktop/Cobble`；分支：`codex/backend-phase5`。
以下命令均在本次交付前实际执行，退出码以命令自身为准（未用管道尾部掩盖）。

| # | 命令 | 结果 |
|---|---|---|
| 1 | `tools/bin/go vet ./...` | exit 0 |
| 2 | `tools/bin/go test -count=1 ./...` | exit 0，全部包 ok（含新增 graph extract / reopen / pagination / gateway format 测试） |
| 3 | `cd control-plane && .venv/bin/python -m pytest -q` | exit 0，全量通过（含 `test_phase5_reopen.py`、`test_phase5_graph_paging.py`、`test_phase5_model_resolution.py`、`test_phase5_model_resolution_api.py`、`test_tool_definitions_api.py` 新增项） |
| 4 | `cd control-plane && .venv/bin/python -m mypy --strict src` | `Success: no issues found in 166 source files` |
| 5 | `cd control-plane && .venv/bin/ruff check . && .venv/bin/ruff format --check .` | `All checks passed!`；`227 files already formatted` |
| 6 | `cd control-plane && .venv/bin/python -m compileall -q src/cobble` | exit 0 |
| 7 | `./scripts/check_i18n.sh` | `i18n gate: OK` |
| 8 | `bash -c './start.sh build'` / `zsh -c './start.sh build'` | 两次 exit 0，产出 `bin/cobble` |
| 9 | `bash -c './start.sh status'` / `zsh -c './start.sh status'` | 两次 exit 0，输出一致 |
| 10 | `./start.sh workbench --no-build --port 18766` → `GET /api/v1/health` → `./start.sh stop` | `HTTP=200`，body `{"status":"ok","service":"cobble"}`；`stop` 后端口释放 |
| 11 | `bash scripts/m0_test.sh` | `M0_OK` |
| 12 | `bash scripts/m3_test.sh` | `M3_OK` |
| 13 | `bash scripts/m4_test.sh` | `M4_OK` |
| 14 | `unshare -rn bash -c 'ip link set lo up; bash scripts/m5_test.sh'` | `M5_OK`（本机 18091 被先前遗留的 mock 占用，m5 在隔离网络命名空间内用同一脚本、同一端口通过） |
| 15 | `bash scripts/m6_harness_test.sh` | `M6_OK`（Modbus pcap 夹具缺失时打印 skip，未失败） |
| 16 | 前端等价构建：`./node_modules/.bin/tsc -p tsconfig.json --noEmit`、`./node_modules/.bin/vite build`、`./node_modules/.bin/vitest run` | 全部 exit 0；vitest 7 文件 / 41 测试通过 |

前端备注：`pnpm run build` 因本机 pnpm 12.29.0 无法向只读的包管理器存储写入 project `packageManager: pnpm@11.6.0` 解析锁而失败
（`ERR_PNPM_LOCKFILE_WRITE_FILE: Read-only file system`），属环境工具链问题；未修改 `frontend/`，改用仓库既有
`node_modules/.bin` 直接执行相同的 `tsc` 与 `vite build` 与 `vitest` 并全部通过。

新增测试清单：

- Go：`internal/blackboard/graph_extract_test.go`（4）、`internal/blackboard/graph_test.go`（2 个分页）、
  `internal/blackboard/reopen_test.go`（4）、`internal/gateway/formats_test.go`（4）。
- Python：`control-plane/tests/test_phase5_reopen.py`（2）、
  `control-plane/tests/test_phase5_graph_paging.py`（2）、
  `control-plane/tests/test_phase5_model_resolution.py`（3）、
  `control-plane/tests/test_phase5_model_resolution_api.py`（2）、
  `control-plane/tests/test_tool_definitions_api.py`（新增 1）。
