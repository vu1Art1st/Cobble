# Tier 1 Conditional Release RC2 — 所有者验收与法务审阅处置记录

> 记录类型：**所有者发布决策记录（owner release decision）**，不是法律意见、不是法务签核、不构成对《使用条款》法律效力的保证。  
> 适用发布：Cobble 0.1.0 · Tier 1 Conditional Release RC2（阶段 5 + Tier 1 收口补强）  
> 对应提交：`c726a541e539`（RC2 构建提交；后续 docs-only 提交不改变二进制/包内容基线）  
> 记录日期：2026-12-21（Asia/Shanghai）  
> 关联：[`TERMS_OF_USE.md`](TERMS_OF_USE.md)、[`ADR-0039`](../decisions/0039-tier1-closeout-addendum.md)、[`phase-5-final-review.md`](../prtseek-replication/status/phase-5-final-review.md) §8、[`PHASE5_TIER1_RELEASE_NOTES.md`](../PHASE5_TIER1_RELEASE_NOTES.md)

## 1. 背景

- 阶段 5 与 Tier 1 收口补强已完成，所有者于 2026-12-20 **明确接受 conditional release**；此前《使用条款》为工程定稿、法务/负责人签核记为 pending。
- 2026-12-21，所有者说明本项目按个人/内部项目处理、不要求外部法务签核，并要求生成一份记录留档；同时提出以 **50 道题模拟**作为 Tier 2 Gate 的替代基准，以及 Windows 宿主机模拟器上的 Frida 连接问题。
- 本记录据此明确：① 所有者接受 RC2 条件发布；② 本轮不要求法务签核（记录为所有者决定/不要求，而非“法务已批准”）；③ 对仍待验证的条件项作透明登记。

## 2. 所有者决定

1. **接受条件发布**：接受 Cobble 0.1.0 Tier 1 Conditional Release RC2 作为当前发布候选；条件项按本记录与发布说明登记，不宣称“全绿/无条件发布”。
2. **法务审阅处置**：所有者决定 **本轮 RC2 不要求法务/外部律师签核**；《使用条款》作为工程定稿随产品展示；法务审阅不作为本轮条件发布的阻塞项。
3. **不宣称法律批准**：本决定不表示《使用条款》已经法务批准、不构成法律意见；页面/API 继续如实展示工程定稿与源码许可信息；AGPL-3.0 及第三方许可义务不因本记录改变。
4. **后续可选**：如未来进入商业化、对外托管服务、融资、受监管场景或所有者认为需要时，可另行安排法务审阅并更新本记录与条款版本；无需追溯改变本轮 RC2 的发布事实。
5. **Tier 2 Gate 方案**：所有者拟以 **50 题模拟基准**（50 题、多类别/难度分层、真实模型、固定预算、负对照、可复现）作为 Tier 2 Gate G6“真实比赛/训练≥2 次或 ≥10 题基准”的替代证据；真实比赛/4h 长跑/多 Agent/取消恢复/成本等继续作为后续验证项（详见 `phase-5-final-review.md` §8.4–§8.5）。
6. **平台 accepted 与 Frida**：真实在线平台 `accepted` 闭环、真实 Frida 设备验证仍为条件项；Windows 宿主模拟器的 Frida 配置步骤记录在 [`docs/FRIDA_WINDOWS_EMULATOR.md`](../FRIDA_WINDOWS_EMULATOR.md)，实际连接结果待实测后补记录。

## 3. 登记的条件/后续项（不宣称完成）

- 50 题模拟基准：**拟议，待执行/验收**；验收标准与数据设计见 `phase-5-final-review.md` §8.5；执行后须保留原始结果（`var/evidence/`，不入库）并更新 Gate 记录。
- 真实 4h/真实比赛/多 Agent/取消恢复/真实成本：登记后续；50 题模拟不能完全等同真实比赛。
- 真实在线平台 `accepted`：仅 fake platform + mock + 预置台账测试；真实平台在线闭环未验证；离线/无平台场景下 `accepted` 不适用，使用 `observed/reproduced/verified`。
- 真实 Android/Frida 设备：core 统一实现与 fake/CLI 测试通过；Windows 模拟器连接配置待实测；`frida_start` 需可 root 的设备/镜像与匹配 ABI 的 `frida-server`。
- Docker 镜像/systemd：本轮不验证；如发布范围包含需另行补验。
- 03a 非目标/仍缺项、CDP 限制（WS/worker/图片或超大 body）、归档限制（内部 transcript 不恢复/v1 无 transcript）、旧 BFF Frida/旧 ModelProfile 只读兼容、P2 项：见 `phase-5-final-review.md` §8 与 `PHASE5_TIER1_RELEASE_NOTES.md`。

## 4. 确认与留档

| 角色 | 姓名/标识 | 决定 | 日期 |
|---|---|---|---|
| 项目所有者 | 项目所有者（GitHub `vu1Art1st`） | 接受 Conditional Release RC2；本轮不要求法务签核；按上述条件项登记 | 2026-12-21 |
| 法务审阅 | 不适用（所有者决定本轮不要求） | 未进行；不构成法务批准/法律意见 | 2026-12-21 |

- 确认方式：所有者在 2026-12-21 会话中明确指示“生成一份记录”，本记录据其决定起草并留档；如需正式签字版，可打印本页由所有者手签后归档 `var/archive/`。
- 本记录为仓库内可审计的发布决策记录；与 `docs/legal/TERMS_OF_USE.md`、`docs/legal/TERMS_OF_USE_DRAFT.md`、`docs/decisions/0039-tier1-closeout-addendum.md` 一并生效。
- 记录起草：AI 助手（依据所有者指示）；记录不代表律师意见。
