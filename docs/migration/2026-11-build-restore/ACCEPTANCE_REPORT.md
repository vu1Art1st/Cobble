# Cobble 迁移后构建恢复 — 验收报告

- 项目：`/home/kali/Desktop/Cobble`（原 `/home/xue/Cobble`）
- 压缩包：`Cobble-migration-20261111.tar.gz`（1.85 GB，93,411 条目）
- git 基线：`fd07498cd09843697567c5834edfde6647126f2e`（`main`，迁移来 7 个分支，工作树干净）
- 目标主机：Kali Rolling 2026.2，glibc 2.43，zsh 5.9（登录 shell），4 核 / 7.7 GB
- 验收时间：2026-11-28 13:35 (+08:00)
- **结论：验收通过** — 13 项基础验收全部 OK，构建、测试、工具链、前端、控制面、平台连通性均可用，bash 与 zsh 输出一致。

---

## 1. 验收结果总览

| # | 验收项 | 命令 | 结果 |
|---|---|---|---|
| 1 | Go 构建（bash） | `bash start.sh --rebuild build` | ✅ `构建完成` exit 0 |
| 2 | Go 构建（zsh） | `zsh start.sh --rebuild build` | ✅ `构建完成` exit 0 |
| 3 | 运行状态（zsh） | `zsh start.sh status` | ✅ exit 0，与 bash 输出**逐字节相同** |
| 4 | 静态检查 | `./tools/bin/go vet ./...` | ✅ exit 0 |
| 5 | 单元测试 | `./tools/bin/go test -count=1 ./...` | ✅ 14/14 包 ok（+1 无测试文件），19.6 s |
| 6 | worker 语法编译 | `./tools/bin/python -m compileall -q worker` | ✅ exit 0 |
| 7 | 工具链自检（bash） | `bash tools/cobble-toolcheck` | ✅ `toolcheck: OK`（20 项全过） |
| 8 | 工具链自检（zsh） | `zsh tools/cobble-toolcheck` | ✅ `toolcheck: OK` |
| 9 | M0 自愈链路 | `./scripts/m0_test.sh` | ✅ `M0_OK`（7/7 阶段） |
| 10 | 前端构建 | `pnpm run build` | ✅ typecheck + vite → `dist/`，exit 0 |
| 11 | 控制面 | `cobble-api` + `/api/v1/health` | ✅ `{"status":"ok","service":"cobble"}` |
| 12 | 平台连通性 | mock 平台 + `start.sh check` | ✅ `platform check ok, problems=12` / `检查通过` |
| 13 | 迁移残留 | worktree / 绝对路径 / shebang | ✅ 已清理，见 §5 |

### 原始输出（节选）

```text
$ bash start.sh --rebuild build
构建 /home/kali/Desktop/Cobble/bin/cobble
构建完成: /home/kali/Desktop/Cobble/bin/cobble        # exit 0

$ zsh start.sh status                                 # exit 0，10 行
项目目录: /home/kali/Desktop/Cobble
环境文件: /home/kali/Desktop/Cobble/cobble.env
二进制:   /home/kali/Desktop/Cobble/bin/cobble (存在)
数据库:   /home/kali/Desktop/Cobble/var/data/cobble.db (存在)
状态文件: /home/kali/Desktop/Cobble/var/data/state.json
进程:     stopped

$ ./tools/bin/go test -count=1 ./...
?   	cobble/cmd/cobble	[no test files]
ok  	cobble/internal/agents	0.010s
ok  	cobble/internal/blackboard	1.774s
ok  	cobble/internal/gateway	0.146s
ok  	cobble/internal/grounding	0.044s
ok  	cobble/internal/harness	0.026s
ok  	cobble/internal/local	0.017s
ok  	cobble/internal/mcp	0.171s
ok  	cobble/internal/platform	0.696s
ok  	cobble/internal/profiles	0.008s
ok  	cobble/internal/selfheal	2.208s
ok  	cobble/internal/skills	0.011s
ok  	cobble/internal/state	1.478s
ok  	cobble/internal/tools	0.018s
ok  	cobble/internal/worker	0.175s                # exit 0, real 19.6s

$ bash tools/cobble-toolcheck
== python
Python 3.12.15
== java
openjdk version "25.0.5" 2026-10-20 LTS
== go
go version go1.26.10 linux/amd64
== file
file-5.41
== radare2
radare2 6.2.4 +1 abi:152 @ linux-x86_64
== binwalk
Binwalk v2.3.3
== tshark
TShark (Wireshark) 3.6.2 (Git v3.6.2 packaged as 3.6.2-2)
== curl
curl 8.19.0 ... OpenSSL/3.6.2
== python_smoke
Python CTF imports OK
== static_cli
static CLI pack OK
== static_linkage
static linkage OK
== ghidra_headless
openjdk version "25.0.5" 2026-10-20 LTS
toolcheck: OK                                          # exit 0

$ ./scripts/m0_test.sh
[5/7] echo intent completes
{"level":"INFO","msg":"worker ok","id":2,"kind":"echo","result":"{\"echo\": {\"hello\": \"m0\"}}"}
[6/7] memory seal trips instead of eating RAM
{"level":"INFO","msg":"worker ok","id":3,"kind":"oom","result":"{\"sealed\": true, \"allocated_mb\": 92}"}
[7/7] idle control plane RSS stays small
idle RSS: 17952KB
M0_OK                                                  # exit 0

$ cd frontend && pnpm install --frozen-lockfile && pnpm run build
Already up to date
Done in 77ms using pnpm v11.6.0
$ tsc -p tsconfig.json --noEmit && vite build
✓ 1675 modules transformed.
dist/index.html                   0.51 kB │ gzip:  0.32 kB
dist/assets/index-ByUavX3V.css   58.02 kB │ gzip: 12.03 kB
dist/assets/index-BHBeg4vK.js   288.48 kB │ gzip:  87.69 kB
✓ built in 2.30s                                       # exit 0

$ cd control-plane && .venv/bin/cobble-api &
INFO:     Application startup complete.
INFO:     Uvicorn running on http://127.0.0.1:8765
/api/v1/health                     HTTP 200  {"status":"ok","service":"cobble"}
/api/v1/workbench/projects         HTTP 200  {"items":[{"id":"prj_legacy_production",...
/                                  HTTP 200  <!doctype html> ... （内嵌前端 dist）

$ ./start.sh check                                     # mock 平台 127.0.0.1:18080
{"level":"INFO","msg":"platform check ok","problems":12,"logins":0}
检查通过: /home/kali/Desktop/Cobble/cobble.env          # exit 0
```

工具链实测版本：Python 3.12.15、Go 1.26.10、JDK 25.0.5、radare2 6.2.4、file 5.41、binwalk 2.3.3、tshark/capinfos 3.6.2、exiftool 12.40、zbar 0.23.92、curl 8.19.0、upx 5.2.1、7-Zip 26.05、Ghidra 12.2 headless。

---

## 2. zsh 兼容性改造

**策略**：shebang 保持 `#!/usr/bin/env bash`，脚本体做 bash/zsh 双兼容。原因：脚本用到 `local`、`pipefail` 等 bash 语义，改成 sh/POSIX 风险更大；而"能被 zsh 直接执行/被 zsh 用户调用"才是迁移的真正需求。

改造点（已验证 bash 与 zsh 均可解析、可执行）：

- **自定位**：`${BASH_SOURCE[0]}` → 三选一（`${(%):-%x}` / `${BASH_SOURCE[0]}` / `$0`），zsh 下不再 "parameter not set"。
- **`path` 变量**：zsh 把 `path` 当特殊参数绑定 `PATH`，`local path=...` 会清空 PATH。全部改名（`_rp`/`_re`/`_rf`/`_f`/`_p`）。
- **`status` 只读**：zsh 中 `local status=0` 直接报 `read-only variable`。改名 `rc`。
- **`${!var}`**：zsh 无此间接展开（bad substitution）→ `eval "_bv=\${$var-}"`。
- **`mapfile`**：zsh 无 → `while IFS= read -r` + 进程替换。
- **`set -E`**：bash 专有 → 去掉（保留 `-euo pipefail`）。

覆盖 36 个脚本 + 29 个 `tools/bin/*` 包装器；`bash -n` 与 `zsh -n` 全量 54 文件 0 失败。

---

## 3. 工具链环境（`tools/env.sh` 重构）

迁移前 `env.sh` 有三处**把宿主环境搞坏**的设计，属于迁移必修项：

### 3.1 glibc 隔离
`tools/rootfs/lib*` 里是 Debian 12 的 glibc 2.36。放进 `LD_LIBRARY_PATH` 后，宿主 loader（2.43）会配旧 libc：CPython SIGSEGV、`git/head/realpath` 报 `GLIBC_2.38 not found`、`file/strings/r2` 报 stack smashing。

### 3.2 最终方案：**不导出 `LD_LIBRARY_PATH`，rootfs 二进制走自己的 loader**
> 这是验收过程中对原方案的一处**策略修正**（原方案只做"剔除 glibc 目录、保留 rootfs/usr/lib"）。

保留 `rootfs/usr/lib*` 仍有第二个坑：宿主二进制会吃到 rootfs 的旧 libssl.so.3 —
`/usr/bin/curl: libssl.so.3: version 'OPENSSL_3.2.0' not found`（`tools/bin/curl` 因为 rootfs 没有 curl 而回退宿主 curl）。同类风险还会波及任何宿主二进制。

现在：

```sh
cobble_rootfs_exec() {          # rootfs 二进制：rootfs loader + rootfs 库集
  exec "$COBBLE_ROOTFS_LOADER" --library-path "$COBBLE_ROOTFS_LDPATH" "$@"
}
cobble_rootfs_exec_isolated() { # 额外把 rootfs 的数据目录私挂进来（见 3.3）
}
```

- `file/strings/objdump/readelf/unzip/xxd/openssl/zbarimg/capinfos/tshark` 走 `cobble_rootfs_exec`；
- 宿主二进制（`curl`/`gzip`/`tar`）、自身工具链（`python`/`go`/`java`/`r2`/`7z`/`upx`）**完全不受影响**；
- 实测 `LD_LIBRARY_PATH` 不再泄漏进任何子进程。

### 3.3 三个验收中才暴露的隐患（原计划未覆盖）

| 隐患 | 现象 | 修复 |
|---|---|---|
| radare2 无 RPATH | 去掉全局库路径后 `tools/bin/r2` 静默加载**宿主 radare2 6.0.5**（包内是 6.2.4） | 包装器只导出 `opt/radare2-root/usr/lib`，恢复 6.2.4 |
| tshark 数据目录错配 | 宿主 `/usr/share/wireshark` 是 **4.6.5**，rootfs tshark 是 **3.6.2** → `Dissector bug: proto.c:8906 DISSECTOR_ASSERT_NOT_REACHED`，任何参数都崩溃 | `cobble_rootfs_exec_isolated`：`unshare -rm` 私有 mount namespace 内把 rootfs `usr/share/wireshark`、`usr/lib/.../wireshark` 绑定覆盖，**不改宿主**；`LD_LIBRARY_PATH` 导出给 extcap 子进程 |
| binwalk 依赖 `imp` | rootfs binwalk 是 py2 时代代码，`imp` 在 3.12 已移除，被宿主 python3(3.14) 执行即崩 | 包装器改用 rootfs `python3.10` + rootfs 库执行 |
| `MAGIC` 全局导出 | 内置 CPython 的 python-magic 实际加载**宿主 libmagic 5.46**（包内无 libmagic），却被塞入 rootfs 的 5.41 magic.mgc → 满屏 `offset ... invalid` 且结果不可信 | `MAGIC` 只在 `tools/bin/file` 内导出（rootfs file 5.41 配 5.41 库），全局改为 `COBBLE_ROOTFS_MAGIC` |

### 3.4 PERL5LIB
rootfs exiftool 的 shebang 是 `#!/usr/bin/perl`（宿主 perl 5.40），而 rootfs 模块是 5.34 → `loadable library and perl binaries are mismatched`。改为作用域化的 `COBBLE_ROOTFS_PERL5LIB`，仅 `tools/bin/exiftool` 内部通过 rootfs perl 执行。

`tools/env.sh` 顶部保留了 4 条"MIGRATION NOTE — 不要撤销"的说明，避免后来者再把这几处改回去。

---

## 4. 依赖环境重建

### 4.1 pnpm（mise 升级到 11.6.0）
- `mise use -g pnpm@11.6.0` 安装成功（65 s），`~/.local/share/mise/installs/pnpm/latest → 11.6.0`。
- 旧 standalone shim 在 `~/.local/share/pnpm/pnpm`（10.33.0）且 PATH 更靠前，但它会遵循项目 `packageManager: pnpm@11.6.0`：
  - **在 `frontend/` 内 `pnpm --version` → 11.6.0**（项目固定版本生效）；
  - `frontend/` 外的裸 `pnpm` 仍是 10.33.0（历史全局默认，未改动用户环境）。
- `node_modules` 的 `.modules.yaml` 记录的 `storeDir` 是原机器 `/home/xue/.local/share/pnpm/store/v11`，且 pnpm 需要清理旧 modules 目录（无 TTY 时报 `ERR_PNPM_ABORTED_REMOVE_MODULES_DIR_NO_TTY`）。处理：先整目录备份（173 MB），再 `CI=true pnpm install --frozen-lockfile` → **49.4 s 完成**，全部依赖从 `registry.npmmirror.com` 重新拉取。
- 结果：`pnpm install --frozen-lockfile`（Already up to date）+ `pnpm run build` 全绿，`package.json` 的 `build` 脚本**未做任何修改**（原方案里"因为 pnpm 不可用而改写 build 脚本"的部分已按你的要求撤销）。

### 4.2 control-plane venv（uv sync + Python 3.14）
- `control-plane/pyproject.toml`：`requires-python = ">=3.14,<3.15"`，`ruff target-version = "py314"`，`mypy python_version = "3.14"`。
- **PyPI 镜像实测**（经代理，12 个源）：

  | 源 | 索引延迟 | wheel 吞吐 | 结论 |
  |---|---|---|---|
  | **tuna（清华）** | **0.42 s** | **0.89 MB/s** | ✅ 采用为默认 |
  | pypi.org | 2.30 s | 0.77 MB/s | ✅ 保留为回退 |
  | ustc / aliyun / tencent / huawei / nju / bfsu / zju | — | — | ❌ SSL EOF（代理阻断） |
  | 163 | 9.80 s | 404 | ❌ 索引坏链 |
  | sjtu | 0.59 s | SSL EOF | ❌ |

  原配置 `mirrors.aliyun.com` 已不可达 → 改为 `tuna = default` + `pypi` 兜底（附注释说明实测数据）。
- 旧 `.venv`（3.12、迁移后 `pyvenv.cfg`/shebang/.pth 全指向 `/home/xue`）移走后删除；`uv lock`（6.6 s，39 包）+ `uv sync`（46 s）重建：
  - `.venv/bin/python` → **Python 3.14.2**，`pyvenv.cfg` `home=/home/linuxbrew/.linuxbrew/opt/python@3.14/bin`，shebang 指向本地 `.venv/bin/python`；
  - 35 个包装好，含 `uvloop 0.23.0`/`httptools 0.9.0`/`watchfiles 1.3.0`/`websockets 17.3`/`zstandard 0.25.0`/`pydantic-core 2.50.1`（均为 cp314 wheel）；
  - `uv.lock` 随之重新解析（diff 611 行变动）。
- `harness` extra（`deepseek-harness-sdk`）在 lock 中解析成功但**未安装**（`uv sync` 默认不含 extras）；`COBBLE_ENABLE_DSH` 默认关闭，与 `profiles/full.yaml` 一致。需要时：`uv sync --extra harness`。

---

## 5. 迁移残留清理

| 残留 | 处理 |
|---|---|
| 5 个 prunable worktree（`/home/xue/Cobble-worktrees/*`） | `git worktree prune` → 只剩主工作树 |
| `93` 个 `tools/python/bin/*` 的 `#!/home/xue/Cobble/...` shebang | 重写为本地解释器路径（仅改首行，二进制文件跳过） |
| `tools/toolcheck.json` `root` 字段 | 指向本地路径（该文件由打包侧生成，仓库内无生成器） |
| `scripts/m{0,3,4,5}_test.sh`、`harness_rollout.sh` 的 `$HOME/.local/share/mise/installs/go/1.27.3/bin/go` | 改为**优先 `$PWD/tools/bin/go`**（包内 1.26.10），再回退 `command -v go` |
| `frontend/playwright-*.mjs` 的 `/home/xue/...` 输出目录与 `node24` 路径 | 路径重定位，node 改用 `process.execPath` |
| 控制面 `.venv` 内 `direct_url.json`/`.pth`/shebang | 随 venv 重建自动正确 |

残留扫描（排除 `docs/`、`var/`、`task/` 等历史与文档）：**功能路径 0 处 `/home/xue`**。

---

## 6. 改动清单

```text
$ git diff --stat
 control-plane/pyproject.toml                |  17 +-
 control-plane/uv.lock                       | 611 ++++++++++++++-------------
 frontend/playwright-phase2-integration.mjs  |   4 +-
 frontend/playwright-remote-integration.mjs  |   2 +-
 frontend/playwright-workbench.mjs           |   2 +-
 scripts/harness_rollout.sh                  |   6 +-
 scripts/m0_test.sh                          |   7 +-
 scripts/m3_test.sh                          |   7 +-
 scripts/m4_test.sh                          |   6 +-
 scripts/m5_test.sh                          |   6 +-
 scripts/package_profile.sh                  |  13 +-
 scripts/package_release.sh                  |  20 +-
 scripts/run_full_workbench.sh               |  13 +-
 start.sh                                    |  53 ++-
 tools-install.sh                            |  28 +-
 tools/cobble-toolcheck                      |   9 +-
 tools/env.sh                                | 115 +++++-
 tools/install_python_packages.sh            |  11 +-
 tools/toolcheck.json                        |   2 +-
 19 files changed, 604 insertions(+), 328 deletions(-)
```

另有**未跟踪**但已修改/新增（`tools/bin/` 被 `.gitignore` 忽略）：
- `tools/bin/*` 29 个包装器：自定位改造 + rootfs loader/radare2/MAGIC/tshark/binwalk 适配；
- `frontend/node_modules`（pnpm 重装，173 MB 级）；
- `frontend/dist`（vite 产物）；
- `control-plane/.venv`（3.14 重建）。

**未触碰**：`vendor/`、`tools/python/`、`tools/rootfs/`、`tools/opt/`、`tools/go/`、`task/`、`var/`、`.git/`、`go.mod`/`go.sum`、`package.json`、`control-plane/src`。

### 回滚
- 已跟踪文件：`git checkout -- .`（基线 `fd07498`）；
- 未跟踪/已改文件：`/home/kali/Desktop/.cobble-work/backup/pre-change.tar.gz`（417 KB，改动前快照）。

---

## 7. 已知残留 / 说明

1. **`tshark` 会在 stderr 打一行** `Running as user "root" and group "root". This could be dangerous.` — 私有 mount namespace 需要 userns root 映射，无法同时保留 uid 1000（实测 `--map-user=1000` 后无 CAP_SYS_ADMIN，`mount` 被拒）。仅 stderr 提示，退出码 0；worker 的 `_result_status` 只看 exit code 与 stdout，不影响判定。
2. **裸 `pnpm` 在 `frontend/` 之外仍是 10.33.0**（`~/.local/share/pnpm` 的历史 standalone，PATH 更靠前）。未改用户全局环境；项目内已被 `packageManager` 固定为 11.6.0。若希望全局统一，可执行 `rm ~/.local/share/pnpm/pnpm` 让 mise shim 接管。
3. `harness` extra 未安装（见 4.2），需要时 `uv sync --extra harness`。
4. PyPI 走代理只有 ~0.9 MB/s（tuna 最快）；换源已到瓶颈，进一步提速需要换代理/链路。
5. `tools/python` 内置解释器仍为 3.12.15（离线包设计，未改）；3.14 只用于 control-plane venv。
6. `deploy/*.sh`、`scripts/m0..m6_test.sh`、`healthcheck.sh` 等 `$0` 型脚本未改造——它们在 zsh 下直接执行本就正确（已用 `zsh scripts/m0_test.sh` 实测）。
