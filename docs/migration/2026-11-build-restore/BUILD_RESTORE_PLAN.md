# Cobble 构建恢复方案（bash → zsh 兼容改造）

生成时间：2026-11-28
目标机：Kali Rolling 2026.2 / glibc 2.43 / zsh 5.9 / Go 1.26.4 / node 26.13.0
工作副本：`/home/kali/Desktop/Cobble`（来自 `Cobble-migration-20261111.tar.gz`，4.7 GB / 80854 文件）

---

## 1. 现状盘点

### 1.1 项目构成

| 组件 | 路径 | 技术栈 | 构建产物 |
|---|---|---|---|
| Cobble core | `cmd/`, `internal/`, `worker/` | Go 1.26（vendor） + Python 3.12 | `bin/cobble` |
| control-plane BFF | `control-plane/` | FastAPI + uv/.venv（Python 3.12） | venv 内 `cobble-api` |
| Workbench 前端 | `frontend/` | React + Vite + TS（pnpm） | `frontend/dist/` |
| 离线工具链 | `tools/`（70123 文件） | Python 3.12.15 / Go 1.26.10 / JDK 25 / Ghidra 12.2 / radare2 / static-cli / Debian12 rootfs | `tools/bin/*` 包装器 |
| DSH harness（可选） | `harness/` | Node + @deepseek-ai/dsh 0.2.1-rc.2 | node_modules |
| 启动/测试脚本 | `start.sh`, `tools-install.sh`, `scripts/*.sh`, `deploy/*.sh` | bash | — |

git：`main` + 6 个分支，工作区干净；5 个 worktree 处于 prunable 状态且指向 `/home/xue/Cobble-worktrees/*`。

### 1.2 已验证可用的部分（绕过环境缺陷后）

- `go build ./cmd/cobble` 成功（51 s，11.9 MB）
- `go vet ./...` 通过
- `go test ./...` 全部包通过（72 s）
- `worker/` `compileall` 通过
- 前端 `tsc --noEmit` + `vite build` 成功（4 s）
- control-plane 业务代码用本地 Python + venv site-packages 导入成功（fastapi 0.162.0 / cobble 可导入）

**结论：源码本身健康，问题全部在"迁移后的机器环境层"。**

### 1.3 阻塞点（按严重度）

#### P0-1 `tools/env.sh` 把 Debian12 的 glibc 塞进 `LD_LIBRARY_PATH`

```sh
export COBBLE_VENDOR_LIB="$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu:$COBBLE_ROOTFS/usr/lib:$COBBLE_ROOTFS/lib/x86_64-linux-gnu:$COBBLE_ROOTFS/lib:..."
export LD_LIBRARY_PATH="$COBBLE_VENDOR_LIB..."
```

`tools/rootfs/lib/x86_64-linux-gnu/` 内含整套 glibc 2.36（`libc.so.6`、`ld-linux-x86-64.so.2`、`libm`、`libpthread`、`libnss_*`…）+ 一批旧库（libz 1.2.11、libncursesw 6.3、libreadline 8.1、libexpat 1.8.7…）。
把它放在 `LD_LIBRARY_PATH` 上后：

- 系统 `/lib64/ld-linux-x86-64.so.2`（2.43）配 rootfs `libc.so.6`（2.36）→ **py 解释器 SIGSEGV**
- 系统二进制（`git`、`head`、`realpath`…）缺 `GLIBC_2.38` 符号 → `version 'GLIBC_2.38' not found`
- 新旧库混合 → `*** stack smashing detected ***`（`file`/`strings`/`objdump`/`r2`…）

实测后果：

```
$ bash start.sh --rebuild build
构建 /home/kali/Desktop/Cobble/bin/cobble
error obtaining VCS status: exit status 1     ← git 被 glibc 打挂
	Use -buildvcs=false to disable VCS stamping.

$ tools/bin/python --version
Segmentation fault (exit 139)

$ bash tools/cobble-toolcheck
== python       Segmentation fault
== java         Segmentation fault
== go           head: .../libc.so.6: version `GLIBC_2.38' not found
== file         *** stack smashing detected ***
```

**定位实验**（`rootfs/usr/bin/file`）：
| LD_LIBRARY_PATH | 结果 |
|---|---|
| 空 | OK（file-5.41） |
| `rootfs/lib`（glibc） | FAIL `GLIBC_2.38 not found`（系统 libmagic 要 2.38） |
| `rootfs/usr/lib` | OK |
| `rootfs/lib` + `rootfs/usr/lib`（现状） | FAIL stack smashing |
| rootfs loader `--library-path` 全量 | OK |

**结论：只需从 `LD_LIBRARY_PATH` 移除两个 rootfs `lib` 目录（glibc 那套），保留 `usr/lib`。**
用该策略实测通过：python 3.12.15 / go 1.26.10 / java 25 / file / strings / objdump / readelf / unzip / zbarimg / capinfos / exiftool / rg / jq / sqlite3 / `import z3,pwn,pyzbar`。

> 注意：`tools/bin/*` 是"source env.sh 再 exec"的包装器，所以**必须改 env.sh**，无法从外部覆盖。

#### P0-2 所有 shell 脚本是纯 bash，在 zsh 下静默出错

zsh 5.9 实测：

| 写法 | 位置 | zsh 行为 |
|---|---|---|
| `${BASH_SOURCE[0]}` | start.sh:15、tools/env.sh:4、tools/bin/* ×25、cobble-toolcheck | 空串（`set -u` 下直接报 parameter not set）→ ROOT_DIR 变成当前目录 |
| `${!var}` | start.sh:197 | `bad substitution` 硬失败 |
| `local path="$1"` | start.sh:108 | **zsh 中 `path` 是绑定 PATH 的特殊参数** → 函数内 PATH 被改成 `/tmp/x`，`realpath`/`cd`/`command -v` 全部 command not found |
| `for path in ...` | start.sh:180 | 同上，循环内 PATH 被逐个覆盖 |
| `local status=0` | start.sh:284 | `read-only variable: status`（zsh 的 `status` 绑定 `$?`）→ 函数直接中断 |
| `set -Eeuo pipefail` | 各脚本 | `-E`(errtrace) 是 bash 专有；建议统一改 `set -euo pipefail` |

实测：
```
$ zsh start.sh status
start.sh:15: BASH_SOURCE[0]: parameter not set
resolve_root_path:6: command not found: realpath
resolve_root_path:6: command not found: realpath
（无任何输出，exit 0 —— 静默失败，最危险）
```

受影响文件（33 个，均为仓库自有脚本，不含 vendor/node_modules）：

| 文件 | bashism 命中行数 |
|---|---|
| `start.sh` | 5 |
| `tools-install.sh` | 10 |
| `tools/env.sh` | 1 |
| `tools/cobble-toolcheck`、`tools/bin/cobble-toolcheck` | 2 / 1 |
| `tools/bin/*`（25 个包装器） | 各 1（BASH_SOURCE） |
| `scripts/package_release.sh` / `package_profile.sh` / `run_full_workbench.sh` | 9 / 6 / 4 |
| `deploy/*.sh`、`scripts/m*_test.sh`、`healthcheck.sh`、`harness_rollout.sh` | 0（但含 `$0` 定位，顺带统一） |

#### P0-3 `control-plane/.venv` 被换机打断

```
pyvenv.cfg:  home = /home/xue/Cobble/tools/python/bin
bin/python -> /home/xue/Cobble/tools/python/bin/python3.12   (悬空)
site-packages/_editable_impl_cobble_control_plane.pth: /home/xue/Cobble/control-plane/src
bin/* shebang: #!/home/xue/Cobble/control-plane/.venv/bin/python3
```
`site-packages` 本身完整（fastapi/uvicorn/pydantic/httpx/zstandard/deepseek_harness_sdk…）。
→ 可**离线原地修复**：改 `pyvenv.cfg`、重建 `bin/python*` 相对软链、重写 shebang、修 `.pth`。无需联网 `uv sync`。

#### P1-1 pnpm 包装器不可用

```
$ pnpm --version
ERROR ENOENT: no such file or directory, mkdir '/home/kali/.local/share/pnpm/.tools/@pnpm+exe/11.6.0_tmp_9_0'
```
pnpm 需要下载 `packageManager: pnpm@11.6.0` 到 HOME，当前环境写不了 / 需联网。
但 `frontend/node_modules` 完整，`node_modules/.bin/{tsc,vite}` 直接可用，前端构建无需 pnpm。
`package.json` 的 `"build": "pnpm run typecheck && vite build"` 会递归调用 pnpm → 需改为 `tsc ... && vite build`。

#### P1-2 迁移残留的机器路径

| 位置 | 内容 |
|---|---|
| `.git/worktrees/{5 个}` | 指向 `/home/xue/Cobble-worktrees/*`，全部 prunable |
| `tools/toolcheck.json:4` | `"root": "/home/xue/Cobble/tools"` |
| `tools/python/bin/{rpyc_registry.py,read_zbar.py,EXIF.py,readelf.py,rpyc_classic.py}` | shebang `#!/home/xue/Cobble/tools/python/bin/python3` |
| `scripts/m*_test.sh` | Go 回退路径 `$HOME/.local/share/mise/installs/go/1.27.3/bin/go`（本机不存在，实际走 `command -v go`） |
| `control-plane/.venv/.../direct_url.json` | `file:///home/xue/Cobble/control-plane`（仅元数据） |
| `frontend/WORKBENCH_FRONTEND.md`、`tools/OFFLINE_INVENTORY.md`、`README.md` 示例 | 文档示例路径，非功能性问题 |

---

## 2. 改造原则

1. **双 shell 兼容**：脚本在 `bash`（shebang）与 `zsh script.sh` 下都必须正确；不把 shebang 改成 zsh（否则无 zsh 的机器/bare 容器会挂）。
2. **不碰业务语义**：只改脚本定位/变量名/环境变量拼装，不改工具白名单、flag 策略、self-heal 逻辑。
3. **离线优先**：venv 原地修复、前端用 `node_modules/.bin`，不依赖网络下载。
4. **可回滚**：改动只涉及 git 跟踪的脚本（`git diff` 可回滚）+ 少量未跟踪文件（先备份）。

---

## 3. 实施步骤

### Step 0 — 备份（1 min）

```bash
mkdir -p .cobble-migration/backup
tar czf .cobble-migration/backup/pre-change.tar.gz \
  start.sh tools-install.sh tools/env.sh tools/cobble-toolcheck tools/bin \
  scripts deploy control-plane/pyvenv.cfg control-plane/.venv/bin
```
记录 `git status` / `git rev-parse HEAD` 作为基线。

### Step 1 — 修 `tools/env.sh`（P0-1 + P0-2 定位片段）（10 min）

```sh
# 1) 双 shell 定位（bash / zsh / 被 source）
if [ -n "${ZSH_VERSION:-}" ]; then
  _cobble_src="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _cobble_src="${BASH_SOURCE[0]}"
else
  _cobble_src="$0"
fi

# 2) LD_LIBRARY_PATH 去掉 rootfs/lib（glibc 2.36），只保留 rootfs/usr/lib
#    radare2 / static-cli 目录不存在时跳过
_ld_dirs=""
for _d in "$COBBLE_ROOTFS/usr/lib/x86_64-linux-gnu" "$COBBLE_ROOTFS/usr/lib" \
          "$TOOLS_ROOT/opt/radare2-root/usr/lib/x86_64-linux-gnu" "$TOOLS_ROOT/opt/radare2-root/usr/lib"; do
  [ -d "$_d" ] && _ld_dirs="${_ld_dirs:+$_ld_dirs:}$_d"
done
export COBBLE_VENDOR_LIB="$_ld_dirs"
export LD_LIBRARY_PATH="$_ld_dirs${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export PATH="..."   # 原有逻辑保留
```
并在文件头注释说明"禁止把 rootfs/lib 加进 LD_LIBRARY_PATH（会引入 glibc 2.36）"。

验收：
```bash
bash -c '. tools/env.sh; python -V; go version; file --version; git status --porcelain'
zsh  -c '. tools/env.sh; python -V; go version; file --version; git status --porcelain'
```

### Step 2 — 33 个脚本的 zsh 兼容改造（25 min）

统一替换模板：

```sh
# before
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# after
_cobble_self="${ZSH_VERSION:+${(%):-%x}}"; [ -n "$_cobble_self" ] || _cobble_self="${BASH_SOURCE[0]:-$0}"
ROOT_DIR="$(cd "$(dirname "$_cobble_self")" && pwd)"
```

具体改动清单：

| 文件 | 改动 |
|---|---|
| `start.sh` | 定位片段；`resolve_root_path()` 的 `local path` → `local _rp`（3 处）；`required_files()` 的 `for path` → `for _f`；`validate_env()` 的 `${!var}` → `eval "_v=\${$var-}"`；`run_foreground()` 的 `local status` → `local rc`；`set -Eeuo` → `set -euo` |
| `tools-install.sh` | 定位片段；`-E`；其余 `[[ ]]`/数组保留（两 shell 通用），逐条核对 |
| `tools/env.sh` | 见 Step 1 |
| `tools/cobble-toolcheck`、`tools/bin/cobble-toolcheck` | 定位片段（含 symlink 解析循环） |
| `tools/bin/*`（25 个） | 三行样板统一替换为定位片段 |
| `scripts/package_release.sh`、`package_profile.sh`、`run_full_workbench.sh` | 定位片段；`-E`；`[[ ]]` 保留；数组 `+=` 保留 |
| `scripts/m0..m6_test.sh`、`healthcheck.sh`、`harness_rollout.sh`、`deploy/*.sh` | `$0` 定位统一改用片段；`-E` 去掉 |
| `scripts/m*_test.sh` | Go 回退路径优先 `tools/bin/go`，删掉 `/home/xue` 时代的 mise 路径 |

附：`package.json` 的 `"build": "pnpm run typecheck && vite build"` → `"build": "tsc -p tsconfig.json --noEmit && vite build"`（去掉对 pnpm 的自我依赖）。

### Step 3 — 修 control-plane venv（10 min，离线）

```bash
P=/home/kali/Desktop/Cobble
sed -i "s#^home = .*#home = $P/tools/python/bin#" control-plane/.venv/pyvenv.cfg
ln -sfn ../../../tools/python/bin/python3.12 control-plane/.venv/bin/python
ln -sfn python control-plane/.venv/bin/python3
ln -sfn python control-plane/.venv/bin/python3.12
# 重写 bin/* 中 /home/xue 的 shebang → $P/control-plane/.venv/bin/python
printf '%s' "$P/control-plane/src" > control-plane/.venv/lib/python3.12/site-packages/_editable_impl_cobble_control_plane.pth
```
验收：`control-plane/.venv/bin/python -c 'import cobble,fastapi;print(cobble.__version__ if hasattr(cobble,"__version__") else "ok")'`、`.venv/bin/cobble-api --help`。
（若后续网络可用，可再用 `uv sync --locked --no-dev` 复核一致性。）

### Step 4 — 残留路径清理（5 min）

```bash
git worktree prune                                  # 清 5 个 /home/xue worktree 元数据（分支保留）
# tools/toolcheck.json 的 root 字段：
#   "root": "<repo>/tools"
# tools/python/bin/*.py 的 5 个 shebang → <repo>/tools/python/bin/python3
# control-plane/.venv/.../direct_url.json 的 url → 本地路径
```

### Step 5 — 全量构建与验收（20 min）

| # | 命令 | 期望 |
|---|---|---|
| 1 | `./start.sh --rebuild build`（bash） | `构建完成: .../bin/cobble` |
| 2 | `zsh ./start.sh --rebuild build` | 同上（zsh 下不再静默失败） |
| 3 | `zsh ./start.sh status` | 输出项目/二进制/数据库/进程/心跳 |
| 4 | `./tools/bin/go vet ./...` | 无输出 |
| 5 | `./tools/bin/go test ./...` | 全 ok（~72 s） |
| 6 | `./tools/bin/python -m compileall -q worker` | 无输出 |
| 7 | `bash tools/cobble-toolcheck` | python/java/go/ghidra/radare2/static-cli 全过，`toolcheck: OK` |
| 8 | `zsh tools/cobble-toolcheck` | 同上 |
| 9 | `./scripts/m0_test.sh` | `M0_OK` |
| 10 | 前端 `tsc --noEmit && vite build` | `dist/` 重新产出 |
| 11 | control-plane `cobble-api` 起服务 + `GET /health` | 200 |
| 12 | mock 平台 + `./start.sh check` | 平台连通性检查通过 |
| 13 | `./scripts/m4_test.sh`（可选，端到端） | fixture 全 accepted |

---

## 4. 风险与处置

| 风险 | 处置 |
|---|---|
| 改 `env.sh` 影响所有工具 | 先跑 `cobble-toolcheck` 全量回归；单测 5 组 LD_LIBRARY_PATH 组合定位 |
| 33 个脚本批量替换引入笔误 | 每个脚本改完 `bash -n` + `zsh -n` 语法检查；`git diff` 逐文件复核 |
| zsh 下 `local -a`/`${arr[*]}` 语义差异 | 已实测两 shell 一致；保守起见不引入关联数组 |
| venv 修完与 `uv.lock` 不一致 | `uv sync --locked --no-dev` 可作二次校验（需网络）；不影响本地运行 |
| `go test ./...` 与 `m*_test.sh` 耗时/内存 | 串行执行；本机 4 核 7.7 G，`go test` 峰值可接受 |
| 磁盘 | 剩 32 G；构建缓存约 350 MB，可 `go clean -cache` 回收 |

---

## 5. 交付物

1. `tools/env.sh` 修复（glibc 隔离 + 双 shell）
2. 33 个脚本的 zsh 兼容版本
3. 可用的 `control-plane/.venv`
4. `frontend/dist` 重新构建
5. 验收报告：13 项检查的原始输出 + 变更清单（`git diff --stat`）

---

## 6. 前瞻验证补充（Step 1 实施前的零接触实验）

在 `.cobble-work/trial/` 用 symlink 镜像 `tools/{rootfs,python,go,opt}` + 复制 `tools/bin/*`，
套用**草案版 `env.sh`**（仅移除 rootfs `lib`，其余逻辑不变）实测：

| 检查 | 修复前 | 修复后（草案 env.sh） |
|---|---|---|
| `python --version` | SIGSEGV | `Python 3.12.15` |
| `go version` | VCS 报错 | `go1.26.10` |
| `git/head/realpath` | GLIBC_2.38 not found | `git 2.53.0` / `coreutils 9.10` |
| `file --version` | stack smashing | `file-5.41` |
| `strings/objdump/readelf` | stack smashing | `GNU binutils 2.38` |
| `r2 -v` | stack smashing | `radare2 6.2.4` |
| `unzip/zbarimg/capinfos` | stack smashing | OK |
| `java -version` | SIGSEGV | `Temurin 25.0.5` |
| `python` 全量 CTF import（toolcheck 的 smoke 行，31 个包） | — | `Python CTF imports OK` |
| `ghidra analyzeHeadless` | — | 存在且 java 前置可用 |
| `zsh -c '. env.sh; ./bin/python ...'` | — | 与 bash 一致 |

**新增发现 P1-3：`PERL5LIB` 是第二处同类投毒。**
`env.sh` 把 `PERL5LIB` 固定到 rootfs 的 perl 5.34 目录，而 `rootfs/usr/bin/exiftool` 的
shebang 是 `#!/usr/bin/perl`（绝对路径 → 宿主 perl 5.40.1），两者混用报
`Glob.c: loadable library and perl binaries are mismatched`。
处置（已实测）：
- 全局 `PERL5LIB` → 改为 `COBBLE_ROOTFS_PERL5LIB`（仅声明，不注入宿主 perl）；
- `tools/bin/exiftool` 改为显式用 rootfs perl 执行：
  `exec env PERL5LIB="$COBBLE_ROOTFS_PERL5LIB" "$COBBLE_ROOTFS/usr/bin/perl" "$COBBLE_ROOTFS/usr/bin/exiftool" "$@"`
  → 实测 `exiftool -ver` 输出干净的 `12.40`（修复前为 mismatch 报错）。
- 注意：`PERL5LIB` 全局存在时宿主 perl 本身仍可运行，但任何混合加载都会炸，故必须作用域化。

**另注（设计如此，不改）**：source `env.sh` 后 `PATH` 会优先命中
`tools/opt/static-cli/applets` 里的 busybox 版本 `find/grep/sed/awk` 等，
这是离线工具包的有意行为；`tools/cobble-toolcheck` 的 static-cli 检查依赖它。

### 修订后的 Step 1 内容

1. 移除 `$COBBLE_ROOTFS/lib*`（glibc 2.36）→ 保留 `rootfs/usr/lib*`，并做目录存在性判断；
2. `BASH_SOURCE` → 双 shell 定位片段；
3. `PERL5LIB` 作用域化 + `tools/bin/exiftool` 改用 rootfs perl；
4. 文件头写明两条"禁止回退"约束（glibc、PERL5LIB）。

---

## 7. 前瞻验证补充二：`start.sh` 草案在双 shell 下端到端跑通

用 `.cobble-work/trial-repo/`（对真实仓库逐项 symlink 的镜像布局）放入**改写后的 `start.sh` 草案**
（9 处定点改写，diff 51 行；`bash -n` / `zsh -n` 均通过）：

| 检查 | 原脚本 | 草案 |
|---|---|---|
| `bash start.sh status` | 正常 | 正常（输出一致） |
| `zsh start.sh status` | 空输出 + `BASH_SOURCE[0]: parameter not set` + `command not found: realpath` | **与 bash 完全一致**（项目目录/二进制/数据库/心跳/Agent日志） |
| `zsh start.sh --help` | 失败 | 正常 |
| `zsh start.sh check`（mock 平台在 127.0.0.1:18080） | 失败 | `platform check ok, problems=12` → `检查通过`，exit 0 |
| `bash start.sh check`（同上） | 正常 | 同样通过（parity） |

改写点：`set -Eeuo`→`set -euo`；线程定位片段；`resolve_root_path` 的 `local path`→`local _rp`；
`resolve_executable_path` 的 `local path`→`local _re`；`required_files` 的 `for path`→`for _rf`；
`validate_env` 的 `${!var}`→`eval`；`run_foreground` 的 `local status`→`local rc`（含 `$status` 两处引用）。

### 运行期影响的补充证据

`start.sh` 把 `COBBLE_PYTHON` 指向 `tools/bin/python`，而该包装器会激活被投毒的 `LD_LIBRARY_PATH`：

```
$ ./tools/bin/python scripts/mock_contest_platform.py ...
Segmentation fault (exit 139)
$ env -u LD_LIBRARY_PATH ./tools/python/bin/python3.12 scripts/mock_contest_platform.py ...
（正常启动并监听 18080）
```

即**当前状态下 worker（`worker/main.py`）每次 intent 都会 SIGSEGV**，不只是构建问题。
这独立佐证 P0-1 必须优先修复。

### 已就绪的改动草案（等批准后落盘）

- `.cobble-work/trial/env.sh` —— 修复后的 `tools/env.sh`
- `.cobble-work/trial-repo/start.sh` —— 修复后的 `start.sh`（其余 32 个脚本按同一模板套用）
- `.cobble-work/transform_start.py` —— 定点改写脚本（含 "必须命中且仅命中一次" 断言，可复用于其他文件）
