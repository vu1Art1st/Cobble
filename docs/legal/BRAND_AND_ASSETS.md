# Cobble 品牌与素材规则

> 状态：阶段 5 复核（2026-12-20）。适用于仓库、前端构建产物、文档、发布包与运行期页面。

## 1. 唯一品牌

- 产品名称、Logo、图标、启动元素与界面文案统一使用 **Cobble**。
- 允许使用中性几何图形作为品牌标记（例如阶段 1 的斜切方块 + 三柱标记）；不得使用第三方图形。
- 界面语言为中文；产品口号/标签使用 Cobble 自有文案。

## 2. 禁止带入的第三方品牌/素材

以下内容**不得**出现在仓库、前端、文档配图、构建产物或发布包中：

- PRTS、Rhodes Island、Arknights 的名称/字样/徽标/装饰元素；
- `prtseek` / `PRTSEEK` 字标、`prtseek.ico`、`prtsseek-mark.svg`、`prtsseek.css` 品牌视觉；
- `PRTS / INITIALIZING` 等开机/状态文案与第三方开机动画素材；
- prtseek 登录页《使用须知》/免责声明原文（Cobble 自有条款见 `docs/legal/TERMS_OF_USE.md`，草案历史留档于 `TERMS_OF_USE_DRAFT.md`）；
- 第三方活动/排名截图（如 `prtseek-login.png`、`hhb-2026-ranking.jpg`）、登录背景图、宣传图片；
- 第三方赛事/组织标识或暗示第三方背书的内容。

## 3. 内部参考隔离

- 参考仓库（`var/ref/prtseek/`、`var/ref/norma/`）与参考截图（`var/evidence/`、`var/analysis/`）只能留在
  `var/` 下的被忽略目录，**不进入 git、前端 public、构建产物、文档配图或发布包**。
- 开发时如需查看参考截图，使用本地忽略目录；不得把截图复制进 `docs/` 或 `frontend/`。
- 发布用截图必须来自 Cobble 实机运行（`var/evidence/screenshots/` 等忽略目录），不得使用第三方截图。

## 4. 复用许可代码的边界

- AGPL 允许复用 prtseek 的原创代码/提示词/UI 实现（阶段 2–4 按选择性移植清单执行），但必须：
  1) 保留来源/版权/许可记录（`docs/licensing/provenance.md`、`NOTICE`）；
  2) 替换品牌图形/文案/须知为 Cobble 自有；
  3) 不复制 pentest/ARTEX 域与已知安全缺陷；
  4) 在修改文件头部或来源清单说明修改。
- 阶段 1 的聊天工作台为 Cobble 自写实现，仅借鉴布局参数/信息架构（见 `03a-ui-ux-parity.md`），没有复制
  prtseek 的图形/文案/截图/法律文本。

## 5. 法律条款

- 用户条款工程定稿见 `docs/legal/TERMS_OF_USE.md`（2026-12-phase4；**法务/负责人签核 pending**，不得宣称已获法务批准）。
- 历史草案保留在 `docs/legal/TERMS_OF_USE_DRAFT.md`，仅供审阅记录。
- 阶段 4 复核：登录/初始化/设置/关于页面展示条款、AGPL 源码/许可与第三方声明入口（`/api/v1/legal/terms`、`/api/v1/legal/manifest`）；未引入 PRTS/PRTSEEK 名称、图形、`prtseek.ico`、第三方截图或原《使用须知》。
- 阶段 5 复核：未复制 prtseek Flash/Provider/侧问/归档源码或 UI 组件；`provenance.md` 记录改写来源；未新增第三方品牌/图形/截图；条款仍为工程定稿、法务/负责人签核 **pending**；`check_licenses.sh`（bash+zsh）与 `check_i18n.sh` 通过。
- 如需新增法律文本，必须为 Cobble 自写，不得从 prtseek/ARTEX 复制。

## 6. 检查

`scripts/check_licenses.sh` 执行品牌/素材隔离检查：扫描 runtime 源码与前端是否存在被禁品牌字样，并检查
仓库/前端公共目录是否存在第三方图片/图标文件。
