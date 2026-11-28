# Cobble 第二阶段：目录治理与运行期规范 — 治理报告

> 状态：已完成（含 1 项需产品决策的遗留发现）
> 日期：2026-11-28
> 基线：`fd07498cd09843697567c5834edfde6647126f2e`（阶段一完成后为同一基线 + 19 个文件改动）
> 前置记录：同目录 `BUILD_RESTORE_PLAN.md`、`ACCEPTANCE_REPORT.md`（阶段一构建恢复）
> 产出规范文件：[`AGENTS.md`](../../../AGENTS.md)

---

## 1. 验收结果总览

| # | 项目 | 命令 | 结果 |
|---|---|---|---|
| 1 | 脚本语法 | `bash -n` / `zsh -n`（15 个改动脚本） | ✅ 全部无输出 |
| 2 | 构建（bash） | `bash start.sh --rebuild build` | ✅ exit 0 |
| 3 | 构建（zsh） | `zsh start.sh --rebuild build` | ✅ exit 0 |
| 4 | 状态输出一致性 | `start.sh status`（两 shell） | ✅ 逐字节一致（468 B） |
| 5 | Go 静态检查 | `tools/bin/go vet ./...` | ✅ exit 0 |
| 6 | Go 单元测试 | `tools/bin/go test -count=1 ./...` | ✅ 14 个包全 ok |
| 7 | worker 字节码 | `tools/bin/python -m compileall -q worker` | ✅ exit 0 |
| 8 | 控制面测试 | `cd control-plane && .venv/bin/python -m pytest -q` | ✅ **180 passed** |
| 9 | 工具链自检 | `tools/cobble-toolcheck`（bash/zsh） | ✅ `toolcheck: OK` ×2 |
| 10 | 分发器逐分支验证 | `verify_dispatcher.sh`（bash/zsh） | ✅ **69 项 ok / 0 失败** ×2 |
| 11 | M0 自愈链路 | `scripts/m0_test.sh` | ✅ `M0_OK`（7/7） |
| 12 | M3 工具生态 | `scripts/m3_test.sh` | ✅ `M3_OK`（修复失效路径后） |
| 13 | M4 单轮端到端 | `scripts/m4_test.sh` | ❌ **预先存在缺陷**，见 §4 |
| 14 | M5 10 轮稳定 | `scripts/m5_test.sh` | ❌ 同一根因，见 §4 |
| 15 | M6 harness 契约 | `scripts/m6_harness_test.sh` | ✅ `M6_OK`，pcap 夹具缺失按设计 skip |
| 16 | 前端构建 | `cd frontend && pnpm run build` | ✅ typecheck + 1675 模块 → `dist/` |
| 17 | 控制面健康 | 启动 `cobble-api` | ✅ `/api/v1/health` 200 `{"status":"ok","service":"cobble"}`；`/api/v1/workbench/projects` 200；`/` 200 内嵌前端 |
| 18 | 基准用例 JSON | `python3 -m json.tool benchmarks/harness_cases.json` | ✅ 6 个用例合法 |
| 19 | 打包往返（硬链接） | `tar` 打包 `tools/{bin,wrappers,...}` 后抽取执行 | ✅ 65 条目/8 KB，60 条硬链接，抽取后 inode 一致、`realpath` 不变 |
| 20 | 平台连通性 | `scripts/mock_e2e.py 18080` + `bash start.sh --no-build check` | ✅ exit 0，`platform check ok, problems=1, logins=1`，`检查通过` |

**结论：20 项中 18 项通过；2 项（M4/M5）由一个与本次治理无关的历史缺陷阻塞，已定位到根因并记录。**

---

## 2. 治理内容（7 项）

### 2.1 过程目录 `.cobble-work`：确认无用并清除

`.cobble-work/`（13 MB）是阶段一的手工过程目录，内含 `backup/`、`logs/`、验收脚本草稿与临时 diff。处置：

| 内容 | 处置 |
|---|---|
| `BUILD_RESTORE_PLAN.md`、`ACCEPTANCE_REPORT.md` | 移入 `docs/migration/2026-11-build-restore/`（入库） |
| `backup/pre-change.tar.gz`、`git-head.txt` | 移入 `var/backup/2026-11-build-restore/` |
| 其余（日志、草稿、中间产物） | 删除 |

目录本身已删除；工作区根不再存在过程目录。（阶段一的 `verify_dispatcher.sh` 保留为 `var/backup/2026-11-28-phase2/`，可重跑。）

### 2.2 `task/`：归档后清理

`task/` 是旧运行期根（191 MB / 4421 文件），与 `var/data/` 职责重叠；`.gitignore` 也已整目录忽略，因此长期处于"不入库但持续增长"的状态。处置为**分类落位 + 大件压缩**，全部先归档、校验、再删除：

| 原路径 | 归档 / 落位 | 条目数 |
|---|---|---|
| `task/release-validation-20261025-232148/` | `var/runs/release-validation-20261025-232148.tar.gz`（2.9 MB） | 288 |
| `task/cobble-live-20261031-1410/` | `var/runs/cobble-live-20261031-1410.tar.gz`（1.1 MB） | 160 |
| `task/archive/20261025-2326/`（旧仓库快照） | `var/archive/task-archive-20261025-2326.tar.gz`（29 MB） | 4460 |
| `task/{*.mjs,codex-*.py,frontend-vite.log,cobble-live-current}` | `var/archive/task-loose-20261128.tar.gz`（8 KB） | 10 |
| `task/*.png`（12 张） | `var/evidence/screenshots/` | — |
| `task/{poa-format-test-20261026,dropbear-poa-test-20261027,dsh-profile-inspect}/` | `var/scenarios/` | — |

删除前逐项执行：`gzip -t` 全通过；归档条目数与源目录条目数逐一相等（4460/4460、288/288、160/160、10/10）。净释放约 156 MB。

### 2.3 运行期根统一到 `var/`

| 旧位置 | 新位置 | 涉及改动 |
|---|---|---|
| `.runtime/dsh-home` | `var/dsh-home` | `control-plane/config/app.yaml:74`；ADR-0007 增补说明；`BACKEND_PHASE2_STATUS.md` |
| `.cache/go-build`、`.gopath` | `var/cache/go-build`、`var/cache/gopath` | `tools/env.sh`（`GOCACHE`/`GOPATH`/`GOMODCACHE`） |
| 根目录 `cookies.json`（陈旧凭据） | `var/backup/cookies-root-20261025.json` | 已从工作区根移除 |
| `task/<场景>` | `var/scenarios/<场景>` | §2.2 |
| 根目录散落的 `auth.log`、`proxy.log`、`hs_err_pid*.log` | 删除（非本项目文件） | — |

`var/` 最终结构（372 MB，其中 332 MB 为 Go 构建缓存）：

```text
var/cache 332M · var/archive 29M · var/sim 4.6M · var/runs 3.9M
var/data 1.7M · var/evidence 1.2M · var/backup 668K · var/scenarios 96K · var/dsh-home 4K
```

新增 `var/README.md` 记录各子目录职责与归档来源（含解包示例），避免下次再靠猜。

### 2.4 `tools/bin` 包装器收敛为单一实现

治理前：`tools/bin/` 有 28 个**普通文件**（逐个复制的包装逻辑）+ 15 个 applet 名字的遮蔽项，而 `tools/wrappers/cobble-dispatch` 是另一份实现 → 三份真相，改一处漏两处。

治理后：

- `tools/wrappers/cobble-dispatch` 成为**唯一实现**（双 shell 定位器 + 显式分支 + 5 条不可撤销不变量注释）。
- `tools/bin/` 的 **60 个条目全部是与该实现同一 inode 的硬链接**（`tools/bin/go` 与 `tools/wrappers/cobble-dispatch` inode 相同）。
- 删除 15 个 applet-only 名字（`grep/sed/awk/find/ps/free/top/watch/nc/wget/less/diff/bzip2/cpio/xargs`）：它们遮蔽了 `tools/opt/static-cli/applets/` 的真实路径，使 `command -v`、`file` 与基于 readlink 的工具报出脚本而非静态二进制。现在这些名字统一解析到 `opt/static-cli/applets/`。
- `tools-install.sh::install_wrappers()` 同步为同一份名单（58 + 2）并改用 `ln -f`，消除"重装即回滚"的根因。

> **为什么必须是硬链接而不是符号链接**：`cobble-dispatch` 依据 `${0##*/}` 分派，而 `start.sh` 会用 `realpath -m` 规范化工具路径。符号链接会被解析成 `tools/wrappers/cobble-dispatch`，工具名丢失，构建直接 `unknown Cobble command`（exit 127）。详见 §3 的 R1。

### 2.5 文档归位与索引

| 动作 | 说明 |
|---|---|
| `frontend/WORKBENCH_FRONTEND.md` → `docs/WORKBENCH_FRONTEND.md` | 前端验证文档不属于前端源码目录；同时把其中失效的 `/home/xue/...` 验证步骤改为 `cd frontend && pnpm run typecheck/test/build` |
| `README.md`「目录结构」重写 | 原 14 条已被 `control-plane/`、`frontend/`、`harness/`、`testing/` 等大量目录绕过；改为按"入库 / 运行期 / 构建产物"三分类的完整清单，并指向 `AGENTS.md` |
| `docs/README.md` 索引补齐 | 新增 `AGENTS.md` 为权威第 0 项、`WORKBENCH_FRONTEND.md`、`docs/migration/`；维护规则增加"新增顶层目录必须同步本索引" |
| ADR-0007 增补说明 | 保留历史决策原文，追加 2026-11-28 修订：`scripts/dsh.ps1` 与 `.runtime/dsh-home` 均已不存在，现为 `var/dsh-home` |
| `docs/BACKEND_PHASE2_STATUS.md` 路径修正 | `.runtime/dsh-home` → `var/dsh-home`，并标注迁移来源 |

### 2.6 失效路径引用修复

| 位置 | 问题 | 修复 |
|---|---|---|
| `scripts/m3_test.sh:43` | 断言读 `data/tool-logs/*.stdout`（仓库根），实际写入 `$COBBLE_WORKDIR/data/tool-logs` | 改用 `"$COBBLE_WORKDIR"/data/tool-logs` |
| `scripts/m6_harness_test.sh:41-48` | 硬编码 `task/…/02.pcapng` | 改为候选循环（历史路径 + `var/data/*/ex/`、`var/data/*/题目/`），缺失时打印 skip |
| `benchmarks/harness_cases.json` | 4 个用例引用已不存在的 `task/…`、`data/…` pcap | 改为 `var/data/<challenge_id>/…`，并加 `var/data/6ad85d1aeb498d3d53b0d356/t4.pcap` 作为兜底候选 |
| `scripts/harness_rollout.sh:50` | `--db data/cobble.db --out data/tests/…`（旧运行期根） | 改为 `var/data/cobble.db`、`var/data/tests/…`，与 `harness_bench.py` 自身默认值一致 |
| `scripts/package_profile.sh` | 打包暂存漏 `tools/env.sh`、`tools/cobble-toolcheck`、`tools/wrappers/`，产出的包内 `tools/bin` 直接不可用 | 补齐三项，并加入 `--manifest-only` 清单 |
| `harness/scripts/{strata,python-sdk}-smoke.py` | `.runtime/dsh-home` | `var/dsh-home` |
| `frontend/playwright-{phase2,remote}-integration.mjs` | 产物路径指向已不存在的目录 | 改为 `var/evidence/frontend/…`（用 `import.meta.url` 解析，不依赖 CWD） |
| `tools/STATIC_CLI.md:41` | 示例用 `data/cobble.db` | `var/data/cobble.db` |

### 2.7 新建 `AGENTS.md` 与 `.gitignore` 重写

`AGENTS.md`（9 节）：架构边界与"同一事实只有一个写入者"判据；目录归属表（含"同名不同层"与 5 处测试的职责区分）；运行期写入白名单；禁止提交清单；工具链三条不变量 + 硬链接约束 + bash/zsh 双兼容模板；13 项构建门禁；文档规则；已知陷阱；变更流程。

`.gitignore` 重写为带注释的分区结构，删除 11 条失效规则（`__debug/data/`、`.gopath/`、`.cache/`、`m2-sync.tar.gz`、`task/`、`.gocache/`、`runs/`、`data/selfheal/`、`work/`、`work_logs/`、`dns_exfil.pcap`），保留并补齐 `var/`、`data/`、`dist/`、`bin/`、`scripts/fixtures/`、`tools/{python,rootfs,opt/static-cli,downloads,.build,logs}` 等实质规则。已验证没有覆盖率回退。

---

## 3. 验收中发现并修复的两个回归

### R1 — 符号链接 + `realpath` 导致 `start.sh build` 失败（本次治理引入，验收中当场捕获）

```text
$ bash start.sh --rebuild build        # 硬链接修复前的状态
构建 /home/kali/Desktop/Cobble/bin/cobble
tools/bin/cobble-dispatch: unknown Cobble command
exit=127
```

根因链：`start.sh:127 resolve_executable_path` → `resolve_root_path` → `realpath -m tools/bin/go`，把符号链接解析成 `tools/wrappers/cobble-dispatch`，于是 `${0##*/}` 变成 `cobble-dispatch`，dispatcher 无分支可匹配。阶段一之所以没暴露，是因为当时 `tools/bin/*` 是普通文件。

修复：`tools/bin` 全部改为硬链接（同一 inode，`$0` 恒为调用名，`realpath` 不再改变路径）。复验 `bash`/`zsh --rebuild build` 均 exit 0。

> 教训：`tools/bin/*` 的形态（普通文件 / 符号链接 / 硬链接）与 `start.sh` 的路径规范化耦合。已写入 `AGENTS.md` §5.2 与 `install_wrappers()` 注释。

### R2 — M3 断言指向旧运行期根（历史遗留）

`6e4f5fb` 引入独立 `COBBLE_WORKDIR` 时漏改 `m3_test.sh` 的日志断言，导致 M3 自那时起无法通过。修复后 `M3_OK`。已按 §2.6 排查同类写法并全部处理。

---

## 4. 未修复的发现：`cobble run` 无法启动（需产品决策）

> **后续状态（2026-11-28）：已修复。** 本节是该次迁移当时的记录，保留原文不改。
> 决策与实施见 [`docs/decisions/0030-profile-namespace-tool-mapping.md`](../../decisions/0030-profile-namespace-tool-mapping.md)：
> 采用下文"处理建议"中的方案 ①（manifest 增 `namespace` 字段 + `Filter` 按命名空间展开），
> 并追加 `cobble profile-check` 预检与接线回归测试。profile 语义未改。

**现象**：`scripts/m4_test.sh` 在 `[3/5]`、`scripts/m5_test.sh` 在 `[4/6]` 首轮即失败：

```json
{"level":"ERROR","msg":"profile exposes no tools","profile":"contest"}
```

**根因**（三方不一致，且与本次治理无关）：

| 环节 | 事实 |
|---|---|
| `profiles/contest.yaml` 等三个 profile | `"tools": ["case","reverse","network","evidence"]`（**能力命名空间**） |
| `internal/profiles/profile.go:23` | `allowedTools` 白名单校验的正是这 9 个命名空间 → profile 本身能加载成功 |
| `internal/tools/manifest.go:96 Filter()` | 只按 **`tool.Name`** 匹配；`tools/manifest.json` 的 21 个工具名是 `file/tshark/rabin2/python_crypto/...` |
| 结果 | 交集恒为空 → `cmd/cobble/main.go:243` 报 `profile exposes no tools` 并 `os.Exit(1)` |

**预先存在的证明**：

1. `git diff HEAD -- internal/profiles/profile.go internal/tools/manifest.go cmd/cobble/main.go profiles/ tools/manifest.json` 为空 → 涉及文件与 HEAD 完全一致。
2. `git log -S'allowed[tool.Name]' -- internal/tools/manifest.go` → 该 `Filter` 由 `dd160c3`（CairnRE 收敛）引入。
3. `git show dd160c3:tools/manifest.json` → 当时 manifest 已是同样的 21 个原生工具名，**没有任何一个是 case/reverse/network/evidence**。
4. `tools/manifest.json` 中 `tags` 字段出现次数为 **0**，因此也不存在"按 tag 匹配"的隐含通路。

即：`cobble run` 自 `dd160c3` 起在三个 profile 下都无法启动，`m4`/`m5` 因此从未能通过。

**为什么不擅自修复**：三种修法都改变产品语义（① `Filter` 增加 namespace→工具名映射；② 改写 `profiles/*.yaml` 与 `allowedTools` 让 `tools` 直接列工具名；③ 给 manifest 增加 `namespace` 字段）。按 ADR-0029 与本次"先计划后实施"的约定，这属于需要你决策的架构改动，不在"目录治理"授权范围内。处理建议：

- 若 profile 的语义应是"能力命名空间"，选 ①，并在 `tools/manifest.json` 为每个工具补 `namespace` 字段（`file/strings/rabin2/...` → `reverse`；`tshark/capinfos/scapy` → `network`；`log_analysis`/`python_script` → `evidence`；`binwalk/exiftool/zbar/upx/seven_zip` → `case`），改动集中在 `Filter` 与 manifest，profile 不动。
- 若 profile 的语义应是"工具清单"，选 ②，同时把 `allowedTools` 校验改成对 manifest 实际工具名校验，profile 变长但语义最直白。

在此之前，`AGENTS.md` §8 已把该项标为 P0 并注明"不要擅自改 profile 语义"。

---

## 5. 改动清单

相对 `fd07498` 共 **35 项**变化（32 修改 + 1 重命名 + 2 新增），`git diff --shortstat` = **33 files changed, 900 insertions(+), 478 deletions(-)**。

| 类别 | 文件 |
|---|---|
| 新增 | `AGENTS.md`；`docs/migration/2026-11-build-restore/{BUILD_RESTORE_PLAN,ACCEPTANCE_REPORT}.md` |
| 文档 | `README.md`、`docs/README.md`、`docs/WORKBENCH_FRONTEND.md`(重命名)、`docs/BACKEND_PHASE2_STATUS.md`、`docs/decisions/0007-*.md`、`tools/STATIC_CLI.md` |
| 工具链 | `tools/wrappers/cobble-dispatch`、`tools/wrappers/ghidra-headless-capped`、`tools/env.sh`、`tools/cobble-toolcheck`、`tools/toolcheck.json`、`tools/install_python_packages.sh`、`tools-install.sh`（`tools/bin/` 为生成物，不入库） |
| 脚本 | `start.sh`、`scripts/{m0,m3,m4,m5,m6_harness}_test.sh`、`scripts/{harness_rollout,package_profile,package_release,run_full_workbench}.sh` |
| 配置/数据 | `.gitignore`、`benchmarks/harness_cases.json`、`control-plane/{config/app.yaml,pyproject.toml,uv.lock}` |
| harness / 前端 | `harness/scripts/{python-sdk-smoke,strata-smoke}.py`、`frontend/playwright-{phase2,remote}-integration.mjs`、`frontend/playwright-workbench.mjs` |

已验证的删除（均先校验绝对路径，归档项先 `gzip -t` + 条目数比对）：

- `.cobble-work/`（13 MB）、`task/`（191 MB / 4421 文件）
- `auth.log`、`proxy.log`、`hs_err_pid526702.log`（非本项目文件）
- 根目录陈旧 `cookies.json`（移入 `var/backup/`）
- `dist/Cobble-contest-fd07498cd098-linux-amd64.tar.gz` + `.sha256`（615 MB）——**该归档内嵌的是硬链接修复前的符号链接布局，包内 `start.sh` 会复现 R1 的 exit 127**，故删除；需要时用 `bash scripts/package_profile.sh contest` 重新生成。

---

## 6. 回滚

```bash
# 1) 代码回到基线
cd /home/kali/Desktop/Cobble && git checkout -- .

# 2) 运行期与快照
tar -xzf var/backup/2026-11-28-build-restore/pre-change.tar.gz -C .
tar -xzf var/backup/2026-11-28-phase2/pre-phase2-files.tar.gz -C .
tar -xzf var/backup/2026-11-28-phase2/tools-bin-per-tool-wrappers.tar.gz -C tools/bin   # 恢复旧的独立包装器

# 3) 已删除内容的恢复
tar -xzf var/archive/task-archive-20261025-2326.tar.gz -C /tmp/restore   # 旧仓库快照
tar -xzf var/runs/cobble-live-20261031-1410.tar.gz -C /tmp/restore
```

回滚后需重跑 §1 的门禁；注意 `tools/bin` 若恢复为旧普通文件，`tools-install.sh` 会再次按新名单重建为硬链接。

---

## 7. 残留与建议

| 项 | 现状 | 建议 |
|---|---|---|
| `cobble run` / M4 / M5 | 被 §4 的 P0 阻塞 | 先决策 namespace 语义，再修 `Filter` 或 profile |
| `var/cache` 332 MB | Go 构建缓存，会持续增长 | 定期 `rm -rf var/cache/go-build` 可安全回收 |
| `docs/BACKEND_PHASE2_STATUS.md` | 未在 `docs/README.md` 索引中，属阶段性状态文档 | 后续并入 `docs/PROJECT_HISTORY.md` 后删除 |
| `scripts/fixtures/` + `var/data/<id>/` | 题目附件不入库，M6/benchmark 依赖它们 | 已改为显式 skip；如需常态化回归，应提供可下载的夹具清单 |
| `var/sim/**/report.json` | 内含历史 `/home/xue/Cobble/task/…` 绝对路径 | 属历史证据，保留原样（已在 `var/README.md` 说明） |
| 发布包 | `dist/` 已清空 | 发布前执行 `bash scripts/package_profile.sh contest`，并按 §1 #19 的方式抽验 `tools/bin/*` 可执行 |
