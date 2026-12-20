# norma 许可与授权记录

> 状态：阶段 1 合规记录（2026-12-20）。工程记录，不替代法律意见。

## 1. 对象与版本

| 项 | 值 |
|---|---|
| 模块 | `github.com/Autumn-27/norma` |
| 版本 | `v0.4.3` |
| 上游 | https://github.com/Autumn-27/norma |
| 上游 commit | `320ae32989da97dd91469bb89164cbfe87d83d5d`（2026-09-29） |
| 内部参考路径 | `var/ref/norma/`（git 忽略） |
| 本仓库位置 | `vendor/github.com/Autumn-27/norma/`（已提交，离线构建） |
| 上游许可文件 | 上游仓库**未附 LICENSE 文件**（阶段 1 核对 `var/ref/norma/` 根目录确认） |
| 使用的许可 | GNU AGPL-3.0（与 Cobble 整体许可一致） |

## 2. 授权/确认依据

- 项目负责人于 2026-12-20 在本轮任务书与最终计划 `docs/prtseek-replication/07-final-p0-p5-m0-m5-plan.md`
  （§0、§5）中明确确认：`norma v0.4.3` 在 AGPL 下可用，Cobble 可按 AGPL-3.0 发布/提供并 vendor 固定版本。
- 上游代码同时被 prtseek v2.1.0 以 `github.com/Autumn-27/norma v0.4.3` 依赖使用（见 prtseek `go.mod`）。
- 建议后续归档作者公开声明/邮件确认（如可获得）；当前以项目负责人书面确认与本仓库记录为准。

## 3. 许可兼容性与义务履行

- AGPL-3.0 与 Cobble 整体 AGPL-3.0 兼容。
- 保留来源：`NOTICE`、`docs/licensing/provenance.md` 与本文件记录作者/版本/commit/许可依据。
- 源码提供：完整 norma 源码位于 `vendor/github.com/Autumn-27/norma/`，随仓库与发布源码提供；作为网络服务运行时
  源码获取方式见 `NOTICE` 与 `docs/legal/TERMS_OF_USE_DRAFT.md`。
- 修改声明：阶段 1 未修改 norma Go 源码；仅删除测试文件、未 vendored 的示例/CLI/noa 包。后续补丁记录在本文件。

## 4. 补丁记录

当前：无源码补丁。

后续若必须打补丁，请在此登记：补丁文件、原因、上游是否接受、对应的 `vendor/` 文件哈希/差异摘要。

## 5. 构建与锁定

- `go.mod` 固定 `github.com/Autumn-27/norma v0.4.3`。
- `vendor/modules.txt` 列出实际 vendored 的包；构建使用 `GOFLAGS=-mod=vendor`、`GOPROXY=off`，不访问网络。
- 未复制 `noa`/`noaadapter`（Cobble 阶段 1 明确不做 noa）。
