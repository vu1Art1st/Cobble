/**
 * Single Chinese message catalog for the workbench.
 *
 * Keys use `domain.component.key`. Interpolation is a simple `{name}`
 * replacement; there is no plural or ICU logic because the UI is zh-CN only
 * (ADR-0032 keeps the door open for an en.ts implementing MessageKey).
 */
export const zh = {
  // Common
  "common.appName": "Cobble",
  "common.loading": "正在载入…",
  "common.notRecorded": "未记录",
  "common.none": "无",
  "common.notProjected": "后端未提供",
  "common.cancel": "取消",
  "common.save": "保存",
  "common.close": "关闭",
  "common.retry": "重试",
  "common.previous": "上一页",
  "common.next": "下一页",
  "common.dismiss": "关闭提示",
  "common.yes": "是",
  "common.no": "否",
  "common.unknown": "未知",
  "common.new": "新建",
  "common.current": "当前",
  "common.details": "技术详情",
  "common.failed": "操作失败",
  "common.revision": "修订 {revision}",
  "common.revisionNew": "修订 新建",
  "common.seconds": "{value} 秒",
  "common.milliseconds": "{value} 毫秒",

  // Navigation and shell
  "nav.overview": "概览",
  "nav.conversations": "对话",
  "nav.tasks": "任务",
  "nav.challenges": "题目",
  "nav.graph": "图谱",
  "nav.reports": "报告",
  "nav.evidence": "证据",
  "nav.tools": "工具",
  "nav.models": "模型",
  "nav.mcp": "MCP",
  "nav.agents": "Agent",
  "nav.settings": "设置",
  "nav.group.workspace": "工作区",
  "nav.group.capabilities": "能力",
  "nav.group.system": "系统",
  "shell.tagline": "智能体工作台",
  "shell.closeNavigation": "关闭导航",
  "shell.openNavigation": "打开导航",
  "shell.noProject": "未选择项目",
  "shell.localTestMode": "显式测试模式",
  "shell.remoteBackend": "远程后端",
  "shell.projectMeta": "{environment} · 修订 {revision}",
  "shell.selectProject": "选择项目",
  "shell.newConversation": "新建对话",
  "shell.mainNavigation": "主导航",
  "shell.remoteApiConnected": "远程 API 已连接",
  "shell.workerHealthNotProjected": "工作进程健康状态未提供",
  "shell.searchWorkspace": "搜索工作台",
  "shell.remoteApi": "远程 API",
  "shell.jumpPlaceholder": "跳转到页面…",
  "shell.closeSearch": "关闭搜索",
  "shell.notFoundTitle": "工作台不可用",
  "shell.workspaceUnavailable": "工作台不可用",
  "shell.loadingWorkspace": "正在载入工作台…",

  // Primitives
  "primitives.retry": "重试",
  "primitives.fieldRequired": "此项必填",

  // New conversation dialog
  "dialog.cancelNewConversation": "取消新建对话",
  "dialog.newConversation": "新建对话",
  "dialog.newConversationDescription": "对话是案例中的任务；首轮发送后才会创建会话。",
  "dialog.noCase": "当前项目没有案例，无法新建对话。案例通过导入题目包创建，可在“题目”页导入。",
  "dialog.case": "案例",
  "dialog.conversationCase": "对话案例",
  "dialog.goal": "目标",
  "dialog.goalHint": "目标会作为任务事实保存到 core；运行时据此规划第一轮。",
  "dialog.conversationGoal": "对话目标",
  "dialog.goalPlaceholder": "例如：从附件压缩包中还原 flag",
  "dialog.creating": "正在创建…",
  "dialog.createTask": "创建任务",
  "dialog.caseOption": "{name} · {challenge} · {project}",

  // App-level notices
  "app.streamUnavailable": "实时事件流不可用，正在每 15 秒从后端刷新。",
  "app.taskNotFound": "当前后端投影中找不到该任务。",

  // Dashboard
  "dashboard.title": "工作台概览",
  "dashboard.description": "当前后端投影与执行状态。",
  "dashboard.noAggregation": "后端未返回当前环境的概览聚合数据。",
  "dashboard.activeTasks": "活跃任务",
  "dashboard.failedCount": "{count} 个失败",
  "dashboard.pendingApprovals": "待审批",
  "dashboard.humanDecisionRequired": "需要人工决定",
  "dashboard.challenges": "题目",
  "dashboard.solvedProjects": "{solved} 个已解决 · {projects} 个项目",
  "dashboard.projectionUnavailable": "投影不可用",
  "dashboard.tokenUsage": "Token 用量",
  "dashboard.authoritativeUsage": "权威用量投影",
  "dashboard.cacheReadTokens": "缓存读取 Token",
  "dashboard.hitRateNotProvided": "未提供命中率",
  "dashboard.toolRuns": "工具运行",
  "dashboard.successRateNotProjected": "未提供成功率",
  "dashboard.recentTasks": "最近任务",
  "dashboard.recentTasksSubtitle": "工作台执行投影",
  "dashboard.viewAll": "查看全部",
  "dashboard.noTasks": "暂无任务",
  "dashboard.noTasksDetail": "当前环境还没有后端任务。",
  "dashboard.recentOutput": "最近产出",
  "dashboard.recentOutputSubtitle": "已持久化的后端资源",
  "dashboard.noRecentReports": "暂无最近报告",
  "dashboard.noRecentReportsDetail": "生成的报告会显示在这里。",
  "dashboard.reportMeta": "{id} · {status}",

  // Tasks
  "tasks.title": "任务",
  "tasks.description": "任务状态来自后端；每个控制按钮都由后端返回的能力标志决定是否可用。",
  "tasks.controlBlocked": "任务控制被阻止：{reason} 端点：{endpoint}",
  "tasks.controlBlockedRequest": "{base} | request_id：{requestId}",
  "tasks.searchAria": "搜索任务",
  "tasks.searchPlaceholder": "搜索任务或 ID",
  "tasks.filterAria": "按任务状态筛选",
  "tasks.allStatuses": "全部状态",
  "tasks.count": "{count} 个任务",
  "tasks.col.task": "任务",
  "tasks.col.case": "案例",
  "tasks.col.status": "状态",
  "tasks.col.model": "模型",
  "tasks.col.turns": "轮次",
  "tasks.col.tokens": "Token",
  "tasks.col.elapsed": "耗时",
  "tasks.col.updated": "更新",
  "tasks.col.control": "控制",
  "tasks.noSessionBound": "未绑定会话",
  "tasks.lastTurn": "最近轮次：{status}",
  "tasks.noSessionBoundShort": "未绑定会话",
  "tasks.turnCount": "{count} 轮",
  "tasks.noUsageReported": "未上报",
  "tasks.pause": "暂停",
  "tasks.resume": "继续",
  "tasks.cancel": "取消",
  "tasks.retry": "重试",
  "tasks.controlAria": "{label} {id}",
  "tasks.notPermitted": "任务处于 {status} 状态时不允许{label}",
  "tasks.flagsMissing": "后端未返回该任务的控制标志",
  "tasks.noMatch": "没有匹配的任务",
  "tasks.noMatchDetail": "清空搜索词或选择其它状态。",
  "tasks.showing": "显示 {visible} / {total}",
  "tasks.duration.notEnoughTimestamps": "时间戳不足",
  "tasks.duration.seconds": "{seconds}秒",
  "tasks.duration.minutes": "{minutes}分 {seconds}秒",
  "tasks.duration.hours": "{hours}时 {minutes}分",
  "tasks.modelNotReported": "未上报任务模型",
  "tasks.detail.title": "任务详情",
  "tasks.detail.open": "打开任务详情：{goal}",
  "tasks.detail.close": "关闭任务详情",
  "tasks.detail.tab.overview": "概览",
  "tasks.detail.tab.conversation": "对话",
  "tasks.detail.tab.intents": "意图",
  "tasks.detail.tab.evidence": "证据",
  "tasks.detail.tab.reports": "报告",
  "tasks.detail.goal": "目标",
  "tasks.detail.caseId": "案例 ID",
  "tasks.detail.taskId": "任务 ID",
  "tasks.detail.model": "模型",
  "tasks.detail.tokens": "Token",
  "tasks.detail.updated": "更新时间",
  "tasks.detail.controls": "操作",
  "tasks.detail.noSession": "该任务尚未绑定会话。",
  "tasks.detail.openConversation": "打开对话",
  "tasks.detail.noIntents": "该任务没有意图记录。",
  "tasks.detail.intentsNote": "意图列表来自执行日志；按 ADR-0031，双图事实只认 core。",
  "tasks.detail.noEvidence": "该案例没有证据。",
  "tasks.detail.noReports": "该任务没有报告。",
  "tasks.detail.col.sequence": "序号",
  "tasks.detail.col.tool": "工具",
  "tasks.detail.col.action": "动作",
  "tasks.detail.col.status": "状态",
  "tasks.detail.col.reason": "原因",
  "tasks.detail.col.summary": "摘要",

  // Evidence
  "evidence.title": "证据",
  "evidence.description": "读取案例范围内的证据与原始产物内容。",
  "evidence.searchAria": "搜索证据",
  "evidence.searchPlaceholder": "搜索证据",
  "evidence.filterAria": "按证据类型筛选",
  "evidence.allTypes": "全部类型",
  "evidence.type.observation": "观测",
  "evidence.type.artifact": "产物",
  "evidence.type.candidate": "候选",
  "evidence.noMatch": "没有匹配的证据",
  "evidence.noMatchDetail": "调整搜索词或证据类型。",
  "evidence.itemMeta": "{source} · {time}",
  "evidence.detailMeta": "{id} · {type}",
  "evidence.downloadAria": "下载原始产物",
  "evidence.derivedSummary": "派生摘要",
  "evidence.originalContent": "原始内容",
  "evidence.readOnly": "只读",
  "evidence.artifact": "产物：",
  "evidence.case": "案例：",
  "evidence.relationsNotProjected": "当前证据投影未返回 ToolRun/Turn/Session 关系。",
  "evidence.select": "请选择证据",
  "evidence.selectDetail": "选择一项以查看原始内容与引用。",
  "evidence.sourceNotProjected": "来源链接未提供",

  // Settings
  "settings.title": "设置",
  "settings.description": "工作区设置从后端读取。",
  "settings.descriptionEnvironment": "{environment} 环境的工作区设置。修订 {revision}，更新时间 {updatedAt}。",
  "settings.timeZone": "时区：{zone}",
  "settings.readFailed": "无法读取工作区设置：{error}",
  "settings.missing": "后端未返回当前环境的工作区设置。",
  "settings.enforcedByBackend": "由此后端强制执行",
  "settings.noWritable": "此后端没有可写的工作区设置。",
  "settings.field.retentionDays": "数据保留天数",
  "settings.retentionHint": "作用于每个新写入的 Idempotency-Key 预留窗口。",
  "settings.save": "保存",
  "settings.saving": "保存中…",
  "settings.retentionInvalid": "保留天数必须是整数。",
  "settings.savedRevision": "已保存为修订 {revision}。",
  "settings.writeFailed": "设置写入失败。",
  "settings.notWritableHere": "此处不可写",
  "settings.notWritableExplanation": "以下各项由其它界面负责。后端会拒绝写入这些字段，而不是接受一个不会生效的值。",
  "settings.col.field": "字段",
  "settings.col.status": "状态",
  "settings.col.owner": "归属 / 原因",
  "settings.refusedByBackend": "后端拒绝写入",
  "settings.writable": "可写",
  "settings.capabilities": "后端能力",
  "settings.col.capability": "能力",
  "settings.col.state": "状态",
  "settings.col.endpoint": "端点",
  "settings.col.detail": "详情",
  "settings.notExercised": "尚未验证",
  "settings.available": "可用",
  "settings.blocked": "受阻",
  "settings.capability.detail": "{reason}{requestId}",
  "settings.capability.requestId": " | request_id：{requestId}",
  "settings.capability.notExercised": "尚未验证：{reason}",

  // Reports
  "reports.title": "报告",
  "reports.description": "后端持久化的、带版本的 Markdown 产物。",
  "reports.generate": "生成报告",
  "reports.generateTaskRequired": "需要后端任务",
  "reports.generateReporterRequired": "需要一个已启用的只读 reporter AgentProfile",
  "reports.allReports": "全部报告",
  "reports.reportMeta": "版本 {version} · 第 {attempt} 次 · {updatedAt}",
  "reports.noReports": "暂无报告",
  "reports.noReportsDetail": "从后端任务和已启用的只读 reporter 配置生成报告。",
  "reports.documentMeta": "{id} · 版本 {version} · {mode} · 第 {attempt} 次",
  "reports.versionNone": "无",
  "reports.pendingMode": "待定模式",
  "reports.openSourceSession": "打开来源会话",
  "reports.queued": "报告已排队。",
  "reports.running": "报告正在生成。",
  "reports.liveNotice": "持久事件流会随后端进度刷新此视图。第二次生成请求会被 report.in_progress 拒绝；本页不会另起一次运行。",
  "reports.lease.title": "租约与尝试",
  "reports.lease.description": "一次报告尝试在多个 control-plane 进程之间只有一个持有者。下方持有者来自持久事件流；后端没有租约读取路由，因此过期时间只能引用冲突运行提示中的值。",
  "reports.lease.status": "状态",
  "reports.lease.attempts": "尝试次数",
  "reports.lease.holder": "租约持有者",
  "reports.lease.expiry": "租约到期",
  "reports.lease.transition": "最近观察到的转换",
  "reports.lease.holderObserved": "未观测到：尚未看到租约转换或冲突运行",
  "reports.lease.holderNotProjected": "未提供：没有租约读取路由",
  "reports.lease.expiryHint": "未提供：没有租约读取路由；冲突运行会在提示中引用它",
  "reports.lease.noneOnStream": "此流上没有记录",
  "reports.lease.inProgress": "租约状态：进行中。",
  "reports.failed": "生成失败",
  "reports.failedDetail": "后端未持久化失败详情。",
  "reports.retrying": "正在重试…",
  "reports.retry": "重试报告",
  "reports.previousArtifact": "上一次成功的产物仍然可用。",
  "reports.regenerate": "重新生成修订",
  "reports.groundedIn": "依据",
  "reports.exportMarkdown": "导出 Markdown",
  "reports.alreadyInProgress": "已有任务在进行：{hint}",
  "reports.retryQueued": "已排队重试，持久事件流会刷新报告。",
  "reports.regenerationQueued": "已排队重新生成，持久事件流会刷新新修订。",
  "reports.generationQueued": "报告已排队，持久 worker 与事件流会将其推进到终态。",
  "reports.noSelected": "未选择报告",
  "reports.noSelectedDetail": "选择一份报告，或从后端任务生成一份。",
  "reports.generateTitle": "生成报告",
  "reports.generateDialogDescription": "后端返回 202，异步运行 reporter，并持久化每个终态修订。",
  "reports.field.title": "标题",
  "reports.field.task": "任务",
  "reports.field.reporter": "报告器",
  "reports.generateSubmit": "生成",
  "reports.cancelGenerationAria": "取消生成报告",
  "reports.defaultTitle": "工作台报告",
  "reports.leaseTransition": "{kind} · {holder}{displaced} · {observedAt}",
  "reports.leaseTransitionDisplaced": " · 被替换尝试 {attempt}",

  // Conversations
  "conversations.title": "对话",
  "conversations.newAria": "新建对话",
  "conversations.newTitle": "创建任务；会话在首轮发送后出现",
  "conversations.searchAria": "搜索对话",
  "conversations.searchPlaceholder": "搜索对话",
  "conversations.noChallengeBound": "未绑定题目",
  "conversations.noUsageYet": "暂无用量",
  "conversations.noSessions": "还没有会话",
  "conversations.noSessionsDetail": "对话是一个任务。发送一条消息，会话会随首轮出现。",
  "conversations.closeSessions": "关闭会话列表",
  "conversations.showSessions": "显示会话列表",
  "conversations.sessionTitleAria": "会话标题",
  "conversations.saveTitle": "保存",
  "conversations.cancelRename": "取消",
  "conversations.renameAria": "重写会话标题",
  "conversations.newTask": "新任务",
  "conversations.sessionPending": "会话待创建：发送任务 {id} 的首轮后出现。",
  "conversations.sessionMeta": "{count} 轮 · 最近状态 {status}{finish}",
  "conversations.finishReason": " · {reason}",
  "conversations.detailsAria": "对话详情",
  "conversations.historyFailed": "无法读取轮次历史：{error}",
  "conversations.historyFailedFallback": "无法读取轮次历史。",
  "conversations.messageRejected": "消息未被接受。",
  "conversations.cancelFailed": "无法取消该轮次。",
  "conversations.titleSaveFailed": "无法保存标题。",
  "conversations.approvalRequired": "需要审批",
  "conversations.approve": "批准",
  "conversations.reject": "拒绝",
  "conversations.approvalBinding": "决定绑定到 arguments_sha256 {hash}",
  "conversations.turnMeta": "第 {no} 轮 · {role} · {time}",
  "conversations.started": "已开始",
  "conversations.truncated": " · 后端已截断",
  "conversations.finish": "结束原因：{reason}",
  "conversations.cancelRequested": "已请求取消",
  "conversations.usage": "{tokens} Token{model}{provider}",
  "conversations.usageModel": " · {model}",
  "conversations.usageProvider": " · {provider}",
  "conversations.usageNotProjected": "未提供用量",
  "conversations.toolRunCount": "{count} 次工具运行",
  "conversations.toolCard.open": "查看工具运行 {tool}",
  "conversations.toolCard.missing": "工具运行 {id}（不在当前投影中）",
  "conversations.toolCard.elapsed": "耗时 {value}",
  "conversations.toolCard.status": "状态",
  "conversations.toolCard.result": "结果",
  "conversations.stop": "停止",
  "conversations.readyFirstTurn": "可以开始第一轮",
  "conversations.noConversationSelected": "未选择对话",
  "conversations.readyDetail": "发送一条消息开始第一轮；会话会随首轮出现。",
  "conversations.selectDetail": "选择对话，或点击 + 新建对话。",
  "conversations.composerAria": "向 Cobble 发送消息",
  "conversations.composerPlaceholder": "描述该任务的下一步…",
  "conversations.composerNoTask": "没有绑定任务，无法提交轮次。",
  "conversations.attachAria": "附加文件",
  "conversations.attachTitle": "附件上传使用题目导入路由；行内消息附件暂未提供",
  "conversations.submitting": "提交中…",
  "conversations.sendTurn": "发送轮次",
  "conversations.idempotencyNote": "每个轮次请求都带一个 Idempotency-Key 提交到后端。",
  "conversations.firstTurnNote": "第一轮会创建绑定到该任务的会话。",
  "conversations.noTaskNote": "该对话没有绑定任务。",
  "conversations.sessionContext": "会话上下文",
  "conversations.currentTask": "当前任务",
  "conversations.noLinkedTask": "投影中没有关联任务。",
  "conversations.linkedOutput": "关联产出",
  "conversations.evidence": "证据",
  "conversations.evidenceSub": "案例范围浏览器",
  "conversations.reports": "报告",
  "conversations.reportsSub": "持久报告产物",
  "conversations.agentModel": "Agent 与模型",
  "conversations.agent": "Agent",
  "conversations.model": "模型",
  "conversations.usageLabel": "用量",
  "conversations.turns": "轮次",
  "conversations.notReported": "未上报",
  "conversations.noUsageRecorded": "未记录用量",
  "conversations.taskMeta": "{id} · {status} · {turns}",
  "conversations.turnsValue": "{count} 轮",
  "conversations.noTurns": "无轮次",
  "conversations.sessionTitleFallback": "会话 {id}",

  // Challenges
  "challenges.title": "题目",
  "challenges.description": "来自 core 的项目与题目事实、题目导入以及 core 的可写 flag 账本。",
  "challenges.import": "导入题目包",
  "challenges.notice": "项目、分类、分值、flag 格式、关联案例和附件均来自持久 Challenge DTO。下方账本是 core 自己的候选与提交记录；现已通过 Phase 4 路由可写。",
  "challenges.importTitle": "导入题目包",
  "challenges.importDescription": "文件在浏览器中读取并以 base64 提交到 POST /api/v1/workbench/challenges/import-bundle，由 core 创建案例、题目和附件。",
  "challenges.field.project": "项目",
  "challenges.importField.projectAria": "导入项目",
  "challenges.field.caseName": "案例名称",
  "challenges.field.title": "标题",
  "challenges.field.category": "分类",
  "challenges.field.score": "分值",
  "challenges.field.flagFormat": "Flag 格式",
  "challenges.field.attachments": "附件",
  "challenges.field.caseNamePlaceholder": "例如 web-01",
  "challenges.field.categoryPlaceholder": "例如 web",
  "challenges.field.flagFormatPlaceholder": "例如 flag{...}",
  "challenges.importing": "正在导入…",
  "challenges.importSubmit": "导入",
  "challenges.noProject": "当前环境没有项目投影，无法导入题目包。",
  "challenges.searchAria": "搜索题目",
  "challenges.searchPlaceholder": "搜索题目",
  "challenges.filterEnvironmentAria": "按环境筛选",
  "challenges.env.production": "生产环境",
  "challenges.env.test": "测试环境",
  "challenges.uncategorized": "未分类",
  "challenges.scoreNotProjected": "未提供分值",
  "challenges.points": "{points} 分",
  "challenges.noFlagFormat": "没有 flag 格式",
  "challenges.attachmentsCount": "{count} 个附件",
  "challenges.latestSubmission": "最近提交",
  "challenges.linkedCases": "{count} 个关联案例",
  "challenges.ledger": "账本",
  "challenges.submitFlagAria": "为 {title} 提交 flag",
  "challenges.submitOpenTitle": "打开账本提交一个已完成锚定的候选",
  "challenges.submitNoExternalId": "该题目没有 external_id，core 会以 submission.provider_unavailable 拒绝提交",
  "challenges.noChallenges": "此环境没有题目",
  "challenges.noChallengesDetail": "导入题目包，或切换到另一个环境。",
  "challenges.ledgerTitle": "Flag 账本",
  "challenges.requiredTitleCase": "标题和案例名称必填：core 会记录题目包导入到的案例。",
  "challenges.requiredProject": "题目必须属于一个项目，但当前没有可用项目。",
  "challenges.imported": "已导入 {challenge}，包含 {attachments} 个附件，案例 {caseId}。",
  "challenges.challengeMeta": "{source} · 题目 {id}",
  "challenges.ledgerPanelTitle": "Flag 账本 {id}",
  "challenges.readFileFailed": "无法读取文件 {name}",
  "challenges.submissionRecorded": "core 已记录提交 #{id}。",
  "challenges.submissionAnswered": "平台对 {flag} 的答案为 {status}，分值 {score}。此结果来自 core，而不是本页。",
  "challenges.noExternalIdNotice": "该题目没有 external_id，core 会以 submission.provider_unavailable 拒绝提交，而不是编造结论。",
  "challenges.recordCandidate": "记录候选",
  "challenges.recordCandidateHint": "候选必须指明其字面量来自哪条事实。source_fact_id 是该事实的正整数 ID；只有 core 的验证路径才能决定候选是否完成锚定。",
  "challenges.field.sourceFactId": "来源事实 ID",
  "challenges.field.flagLiteral": "Flag 字面量",
  "challenges.field.note": "备注",
  "challenges.field.notePlaceholder": "来源说明",
  "challenges.field.factIdPlaceholder": "事实 ID",
  "challenges.writing": "正在写入…",
  "challenges.recordCandidateSubmit": "记录候选",
  "challenges.candidates": "候选",
  "challenges.noCandidates": "core 尚未记录该题目的候选 flag。",
  "challenges.col.flag": "Flag",
  "challenges.col.status": "状态",
  "challenges.col.direct": "直接验证",
  "challenges.col.derivations": "推导",
  "challenges.col.sourceFact": "来源事实",
  "challenges.col.actions": "操作",
  "challenges.verifiedInCore": "已在 core 中验证",
  "challenges.notDirectlyVerified": "未直接验证",
  "challenges.ground": "锚定",
  "challenges.reject": "拒绝",
  "challenges.alreadyRejected": "core 已拒绝该候选",
  "challenges.groundTitle": "core 已拒绝该候选",
  "challenges.submit": "提交",
  "challenges.submitGroundedTitle": "将已锚定候选提交到平台",
  "challenges.groundFirstTitle": "core 只提交已锚定的候选；请先锚定",
  "challenges.rejectCandidateTitle": "拒绝候选 #{id}",
  "challenges.rejectExplanation": "原因会随候选保存；core 记录拒绝并拒绝之后的提交。",
  "challenges.field.rejectReason": "原因",
  "challenges.rejectReasonPlaceholder": "为何拒绝该字面量",
  "challenges.confirmReject": "确认拒绝",
  "challenges.submissions": "提交",
  "challenges.noSubmissions": "core 尚未记录该题目的提交。",
  "challenges.col.score": "分值",
  "challenges.sourceFactRequired": "source_fact_id 必须是来源事实的正整数 ID；core 拒绝没有来源的字面量。",
  "challenges.flagRequired": "必须提供 flag 字面量。",
  "challenges.candidateRecorded": "core 已记录候选 #{id}（状态 {status}）。",
  "challenges.groundResult": "core 回答：{status}（grounded={grounded}）。",
  "challenges.chooseRejectCandidate": "请选择要拒绝的候选。",
  "challenges.candidateRejected": "core 已拒绝候选 #{id}（状态 {status}）。",
  "challenges.platformAnswered": "平台对候选 #{id} 的回答：{status}，分值 {score}。",
  "challenges.importKey": "导入",
  "challenges.projectOption": "{name} · {environment}",
  "challenges.reopen": "重新打开题目",
  "challenges.reopenAria": "重新打开 {title}",
  "challenges.reopenTitle": "重新打开已解决题目",
  "challenges.reopenDescription": "通过 core 的显式反馈路径把 solved 转回 active；旧候选、提交与事实不会被删除或改写。",
  "challenges.field.reopenReason": "重新打开原因",
  "challenges.reopenReasonPlaceholder": "为何需要重新进入分析闭环",
  "challenges.field.reopenSource": "反馈来源",
  "challenges.reopenSourcePlaceholder": "operator",
  "challenges.reopenConfirm": "确认重新打开",
  "challenges.reopenDone": "题目已重新打开（reopened={reopened}，反馈事实 #{factId}）。",
  "challenges.reopenReasonRequired": "重新打开题目必须填写原因。",
  "graph.title": "图谱",
  "graph.description": "题目探索图与题内资产图的只读投影；提示是唯一的人工写入通道。",
  "graph.challenge": "题目",
  "graph.selectChallenge": "选择图谱题目",
  "graph.noChallenge": "当前环境没有题目，无法显示图谱。",
  "graph.noChallengeDetail": "先在题目页导入或创建一个题目。",
  "graph.revision": "修订 {revision}",
  "graph.nodeCount": "{count} 个节点",
  "graph.edgeCount": "{count} 条边",
  "graph.assetCount": "{count} 个资产",
  "graph.loading": "正在载入图谱…",
  "graph.loadFailed": "图谱读取失败。",
  "graph.empty": "该题目还没有图谱节点。",
  "graph.emptyDetail": "运行分析并产生意图或事实后，图谱会从当前时刻开始生长。",
  "graph.svgAria": "题目图谱",
  "graph.inspector.title": "节点详情",
  "graph.inspector.empty": "点击左侧节点查看内容与锚定资产。",
  "graph.inspector.kind": "类型",
  "graph.inspector.nodeId": "节点 ID",
  "graph.inspector.state": "状态",
  "graph.inspector.source": "来源",
  "graph.inspector.confidence": "置信度",
  "graph.inspector.content": "内容",
  "graph.inspector.assets": "锚定资产",
  "graph.inspector.noAssets": "该节点没有锚定资产。",
  "graph.inspector.assetKind": "资产类型",
  "graph.inspector.identity": "身份标识",
  "graph.inspector.assetLabel": "标签",
  "graph.inspector.notSelected": "未选择",
  "graph.hint.title": "人工提示",
  "graph.hint.description": "提示会在下一次规划/执行时注入，不会打断当前轮次；它只追加提示，不创建边。",
  "graph.hint.content": "提示内容",
  "graph.hint.contentAria": "提示内容",
  "graph.hint.author": "作者",
  "graph.hint.placeholder": "例如：检查提交按钮的校验逻辑",
  "graph.hint.submit": "发送提示",
  "graph.hint.submitting": "正在发送…",
  "graph.hint.sent": "提示已记录。",
  "graph.hint.failed": "提示写入失败。",
  "graph.hint.required": "提示内容不能为空。",

  // Models
  "models.title": "模型配置",
  "models.description": "服务商连接、生成限制与有界实时探测。",
  "models.new": "新建配置",
  "models.noProfiles": "暂无模型配置",
  "models.noProfilesDetail": "创建一个配置以连接服务商。",
  "models.create": "创建配置",
  "models.profiles": "配置",
  "models.newProfileName": "新配置",
  "models.credentialsWriteOnly": "凭据只写，不会包含在 GET 响应中。",
  "models.field.name": "配置名称",
  "models.field.provider": "服务商",
  "models.field.baseUrl": "基础 URL",
  "models.field.model": "模型",
  "models.field.apiKey": "API 密钥",
  "models.apiKeyPlaceholder": "留空以保留当前密钥",
  "models.apiKeyPlaceholderConfigured": "已配置密钥（{hint}），留空保留",
  "models.apiKeyPlaceholderEmpty": "未配置密钥，输入新密钥",
  "models.field.reasoning": "推理强度",
  "models.field.contextWindow": "上下文窗口",
  "models.field.maxTokens": "最大输出 Token",
  "models.field.idleTimeout": "空闲超时（秒）",
  "models.field.retries": "重试次数",
  "models.defaultBadge": "默认",
  "models.field.format": "协议格式",
  "models.format.openai": "OpenAI Chat",
  "models.format.anthropic": "Anthropic",
  "models.format.openaiResponses": "OpenAI Responses",
  "models.field.thinking": "思考模式",
  "models.thinking.disabled": "关闭",
  "models.thinking.enabled": "开启",
  "models.field.requestTimeout": "请求超时（秒）",
  "models.field.rateLimit": "每分钟限速",
  "models.field.ratePerSecond": "每秒限速",
  "models.field.proxy": "代理",
  "models.field.scope": "作用范围",
  "models.field.projectId": "项目 ID",
  "models.scope.global": "全局",
  "models.scope.project": "项目",
  "models.scopeLocked": "作用范围在创建后不可修改。",
  "models.optional": "留空表示不限制",
  "models.isDefault": "设为当前环境的全局默认模型",
  "models.discover": "发现模型",
  "models.discovering": "正在发现…",
  "models.discovered": "发现 {count} 个模型",
  "models.discoverFailed": "模型发现失败：{reason}",
  "models.useDiscovered": "选择发现的模型",
  "models.cooldown": "冷却到 {time}",
  "models.saved": "配置已保存，API 密钥输入框已清空。",
  "models.saveFailed": "保存失败，你的修改已保留。",
  "models.probeSucceeded": "服务商探测成功：模型列表接口已响应，单 Token 推理已完成。",
  "models.probeFailed": "服务商探测失败：{reason}",
  "models.probeDetails": "延迟 {latency} 毫秒 · 模型 {model} · 回复：{reply}",
  "models.probeDetailsNoReply": "延迟 {latency} 毫秒 · 模型 {model} · 回复为空",
  "models.probeEffective": "生效参数：{params}",
  "models.lastError": "最近错误：{error}",
  "models.healthUnknown": "尚未探测",
  "models.probing": "探测中…",
  "models.runProbe": "运行服务商探测",
  "models.saveProfile": "保存配置",
  "models.validationNote": "验证会发起真实的模型列表请求和单 Token 推理。后端未提供全局默认模型。",
  "models.credentialConfigured": "已配置凭据",
  "models.noCredential": "未配置凭据",
  "models.providerDefault": "openai-compatible",
  "models.status.unknown": "未知",

  // MCP
  "mcp.title": "MCP 服务器",
  "mcp.description": "通过 Cobble ToolBroker 治理连接外部工具。",
  "mcp.new": "新建服务器",
  "mcp.noServers": "暂无 MCP 服务器",
  "mcp.noServersDetail": "添加 HTTP、SSE 或 stdio 连接。",
  "mcp.create": "创建服务器",
  "mcp.servers": "服务器",
  "mcp.newServerName": "新建 MCP 服务器",
  "mcp.discoveryDescription": "发现会执行 JSON-RPC initialize 与 tools/list。列出的工具在通过白名单审批前不可执行。",
  "mcp.enabled": "已启用",
  "mcp.field.name": "服务器名称",
  "mcp.field.transport": "传输方式",
  "mcp.field.commandStatus": "命令状态",
  "mcp.field.endpoint": "端点 URL",
  "mcp.handshake": "握手",
  "mcp.notPerformed": "未执行",
  "mcp.governedCalls": "受治理调用",
  "mcp.failureRate": "失败率",
  "mcp.notProjected": "未提供",
  "mcp.saved": "服务器配置已保存。",
  "mcp.discovering": "正在发现…",
  "mcp.runDiscovery": "运行 MCP 发现",
  "mcp.saveServer": "保存服务器",
  "mcp.discoveredTools": "发现的工具",
  "mcp.discoveredSubtitle": "以 pending 状态持久化；均不可执行",
  "mcp.noDiscoveryResult": "尚无发现结果",
  "mcp.noDiscoveryResultDetail": "运行 MCP 发现以执行真实的 JSON-RPC 握手和 tools/list 请求。",
  "mcp.discoverySucceeded": "MCP 发现成功：{count} 个工具已规范化并保持待白名单审批。",
  "mcp.discoveryFailed": "MCP 发现失败：{reason}",
  "mcp.stdioRequiresCommand": "创建 stdio 服务器需要命令参数，当前编辑器无法采集。未保存任何内容。",
  "mcp.discoveryOutcome": "{count} 个工具",

  // Agents
  "agents.title": "Agent 配置",
  "agents.description": "角色、提示词、模型绑定与执行预算。",
  "agents.new": "新建 Agent",
  "agents.noAgents": "暂无 Agent 配置",
  "agents.noAgentsDetail": "创建一个角色以定义模型和工具策略。",
  "agents.create": "创建 Agent",
  "agents.list": "Agent",
  "agents.newName": "新 Agent",
  "agents.field.name": "Agent 名称",
  "agents.field.role": "角色",
  "agents.field.model": "模型配置",
  "agents.field.permission": "权限模式",
  "agents.permission.readOnly": "只读",
  "agents.permission.executable": "受治理执行",
  "agents.field.systemPrompt": "系统提示词",
  "agents.field.tokenBudget": "Token 预算",
  "agents.field.timeout": "超时（秒）",
  "agents.field.concurrency": "并发数",
  "agents.field.maxSubagents": "最大子 Agent 数",
  "agents.toolAllowlist": "工具白名单",
  "agents.noTools": "未允许任何工具",
  "agents.saved": "Agent 配置已保存为新修订。",
  "agents.saveRevision": "保存新修订",
  "agents.budgetPreview": "预算：{tokens} Token",
  "agents.defaultPrompt": "仅使用提供的证据。",
  "agents.readOnly": "只读",
  "agents.executable": "可执行",
  "agents.backendProfile": "后端 AgentProfile",

  // Tools
  "tools.title": "工具",
  "tools.description": "受治理的工具目录、其白名单状态机，以及 Cobble 记录的执行。",
  "tools.catalogReadFailed": "无法读取工具目录：{error}",
  "tools.catalogDefinitions": "目录定义",
  "tools.executionAllowed": "允许执行",
  "tools.awaitingReview": "等待白名单审批",
  "tools.observedRuns": "已观察运行",
  "tools.loading": "正在载入…",
  "tools.notice": "发现的 MCP 工具初始为 pending 且不可执行。审批是绑定到已审阅 schema_sha256 的决定；只有已批准的工具可运行，每次运行都会持久化并审计。",
  "tools.allSources": "全部来源",
  "tools.filterAria": "按白名单状态筛选",
  "tools.allAllowlistStates": "全部白名单状态",
  "tools.rejectReasonAria": "拒绝原因",
  "tools.rejectReasonPlaceholder": "原因（拒绝时必填）",
  "tools.definitionsCount": "{count} 个定义",
  "tools.col.tool": "工具",
  "tools.col.source": "来源",
  "tools.col.namespace": "命名空间",
  "tools.col.risk": "风险",
  "tools.col.allowlist": "白名单",
  "tools.col.execution": "执行",
  "tools.col.timeout": "超时",
  "tools.col.schema": "Schema",
  "tools.col.review": "审阅",
  "tools.coreAllows": "core 允许执行",
  "tools.notExecutable": "不可执行",
  "tools.writer": "写入者",
  "tools.notIdempotent": "非幂等",
  "tools.notDeclared": "未声明",
  "tools.noSchemaHash": "无 Schema 哈希",
  "tools.nativeAllowlist": "内置白名单",
  "tools.approve": "批准",
  "tools.reject": "拒绝",
  "tools.approvedBy": "已批准{by}；撤销需要重新发现",
  "tools.by": "，审阅者 {name}",
  "tools.rejectedReason": "已拒绝：{reason}；重新发现后可再次审阅",
  "tools.noReasonRecorded": "未记录原因",
  "tools.noDefinitions": "没有匹配的定义",
  "tools.noDefinitionsDetail": "清除来源或白名单筛选。",
  "tools.executeTitle": "执行已批准的 MCP 工具",
  "tools.executeDescription": "执行通过 ToolBroker 和 core 作为一次工具运行：持久化、审计并携带证据。pending 或 rejected 的工具列在上方但不可调用。",
  "tools.noExecutable": "没有可执行的 MCP 工具",
  "tools.noExecutableDetail": "先批准一个已发现的 MCP 工具；审批不是形式。",
  "tools.field.case": "案例",
  "tools.field.approvedTool": "已批准工具",
  "tools.field.arguments": "参数（JSON）",
  "tools.field.argumentsHint": "按已审阅工具 schema 原样发送；core 记录本次运行。",
  "tools.executing": "执行中…",
  "tools.execute": "执行工具",
  "tools.coreAnswered": "core 回答：{status}（ok={ok}）。运行 {runId}。",
  "tools.resultSize": "结果大小",
  "tools.bytes": "{count} 字节",
  "tools.truncated": "截断",
  "tools.truncatedYes": "是：core 截断了载荷",
  "tools.truncatedNo": "否",
  "tools.preview": "预览",
  "tools.noPreview": "无预览",
  "tools.usage": "用量",
  "tools.failure": "失败",
  "tools.arguments": "参数",
  "tools.globalAudit": "全局审计链",
  "tools.globalAuditDescription": "MCP 决定不属于任何案例，因此 core 将其记录到全局只追加链中。下方验证结果是 core 自己对这条链的回答。",
  "tools.chainVerified": "已校验 {count} 条事件；最后序号 {seq}。",
  "tools.chainFailed": "链校验在序号 {seq} 失败：{reason}",
  "tools.noReasonReported": "未报告原因",
  "tools.noGlobalEvents": "尚未记录全局事件。",
  "tools.col.seq": "序号",
  "tools.col.kind": "类型",
  "tools.col.actor": "执行者",
  "tools.col.recorded": "记录时间",
  "tools.col.hash": "哈希",
  "tools.observedRunsTitle": "已观察运行",
  "tools.observedDescription": "目录条目声明 Cobble 可调用的内容；这些行是实际执行结果，来自 ToolRun 投影。",
  "tools.focusedRun": "显示工具运行 {id}（{tool} · {status}）。",
  "tools.focusedRunMissing": "工具运行 {id} 不在当前后端投影中；它可能早于已载入的案例。",
  "tools.showAllRuns": "显示全部运行",
  "tools.noObservedRuns": "暂无已观察运行",
  "tools.noObservedRunsDetail": "已载入的案例没有受治理的工具运行投影。",
  "tools.col.run": "运行",
  "tools.col.tool2": "工具",
  "tools.col.action": "动作",
  "tools.col.status": "状态",
  "tools.col.elapsed": "耗时",
  "tools.col.request": "请求",
  "tools.col.summary": "摘要",
  "tools.noSummary": "未记录摘要",
  "tools.truncatedSuffix": " · 已截断",
  "tools.executionCaseAria": "执行案例",
  "tools.approvedToolAria": "已批准工具",
  "tools.argumentsAria": "工具参数",
  "tools.executionNeedsCase": "执行受治理工具需要案例；当前环境没有案例投影。",
  "tools.argumentsMustBeObject": "参数必须是 JSON 对象，未执行任何操作。",
  "tools.rejectionNeedsReason": "拒绝必须填写原因；没有原因时后端会拒绝。",
  "tools.decisionRecorded": "core 已记录对 {name} 的 {decision}（changed={changed}，etag {etag}）。",
  "tools.showingRun": "显示工具运行 {id}（{tool} · {status}）。",
  "tools.runMissing": "工具运行 {id} 不在当前后端投影中；它可能早于已载入的案例。",
  "tools.unnamedTool": "未命名工具",
  "tools.approvedByText": "已批准{by}；撤销需要重新发现",
  "tools.approvedBySuffix": "，审阅者 {name}",

  // Configuration lifecycle
  "config.lifecycle.title": "修订历史与生命周期",
  "config.lifecycle.description": "回滚会从已存储的修订写入新修订。资源仍在使用时删除会被拒绝。",
  "config.lifecycle.load": "载入修订",
  "config.lifecycle.col.revision": "修订",
  "config.lifecycle.col.created": "创建时间",
  "config.lifecycle.col.validated": "已验证",
  "config.lifecycle.current": "当前",
  "config.lifecycle.rollback": "回滚",
  "config.lifecycle.delete": "删除 {kind}",
  "config.lifecycle.rolledBack": "{kind} 已回滚到修订 {revision}。",
  "config.lifecycle.deleted": "已删除 {kind} {id}。",
  "config.lifecycle.deleteRefused": "删除被拒绝：{error}",
  "config.kind.model": "模型配置",
  "config.kind.mcp": "MCP 服务器",
  "config.kind.agent": "Agent 配置",

  // API fallback labels
  "api.source.local": "本地测试数据 · 显式测试适配器",
  "api.source.remote": "远程工作台 API",
  "api.capability.taskControl": "任务暂停、继续、取消与重试",
  "api.capability.taskControlReason": "未提供任务控制，无法操控任务",
  "api.capability.turnHistory": "轮次历史与消息",
  "api.capability.turnHistoryReason": "未提供对话历史，刷新无法恢复转录",
  "api.capability.settings": "工作区设置",
  "api.capability.settingsReason": "无法读取或修改保留策略",
  "api.capability.toolCatalog": "ToolDefinition 目录",
  "api.capability.toolCatalogReason": "工具页只能显示已观察的运行",
  "api.capability.notExercised": "尚未验证：{reason}",
  "api.challenge.submissionNotProjected": "提交结果未提供",
  "api.model.notReported": "未上报任务模型",
  "api.model.notReportedYet": "模型尚未上报",
  "api.sessionTitle": "会话 {id}",
  "api.agent.backendProfile": "后端 AgentProfile",
  "api.tool.observedOnly": "已观察的受治理 ToolRun；ToolDefinition 元数据不可用。",
  "api.evidence.sourceNotProjected": "来源链接未提供",
  "api.local.project": "显式测试项目",
  "api.local.challengeDescription": "显式测试题目",
  "api.local.sample": "本地测试样本",
  "api.workbenchBackendUnreachable": "无法连接工作台后端。",
  "api.workbenchRequestTimeout": "后端在请求超时前未响应。",
  "api.workbenchRequestFailed": "请求失败（{status}）",
  "api.workbenchRequestHint": "请检查服务或重试。未修改本地业务状态。",
  "api.errorNotReturned": "未返回",
  "api.unknownRequestFailure": "未知请求失败",
  "api.rootMissing": "找不到 Cobble 根元素",
  "api.sseBodyUnavailable": "SSE 响应体不可用",
  "api.mcp.commandConfigured": "已配置命令（参数不回显）",
  "api.mcp.noCommandConfigured": "未配置命令",
  "api.local.projectName": "本地测试项目",
  "api.approvalReason": "工作台{decision}；arguments_sha256={hash}",
  "api.local.now": "刚刚",
  "api.local.investigate": "调查 {title}",
  "api.local.newInvestigation": "新调查",
  "api.local.networkAnalyst": "网络分析师",
  "api.local.challengeNotFound": "找不到题目，请刷新后重试。",
  "api.local.submitted": "已提交 {flag}",
  "legacy.localReportContent": "# 固件验证笔记\n\n已从上一个检查点恢复生成。发布前请复核引用的证据。\n\n## 证据\nEV-203 包含静态比较例程。",
  "legacy.taskEventsFailed": "解题记录连接失败",
  "legacy.toolConfig.externalProcess": "external_process 必须配置 allowlist 内的可执行附件相对路径",
  "legacy.toolConfig.mcp": "mcp executor 必须声明 scoped capability",
  "legacy.toolConfig.timeout": "timeout_ms 必须在 100 到 {max} 之间",
  "legacy.toolConfig.maxOutput": "max_output_bytes 必须在 1KB 到 64MB 之间",
  "legacy.toolConfig.writerRisk": "writer action 必须是 R2/R3",
  "legacy.toolConfig.writerApproval": "writer action 必须进入确认队列",
  "legacy.toolConfig.pathTraversal": "路径不得包含父目录逃逸片段",
  "legacy.toolConfig.disabled": "启用动作不应使用 disabled executor",
  "api.validate.requestFailed": "{message}",
  "api.probeFailedWithoutCode": "探测失败，后端未返回稳定错误码。",
  "api.token": "Token",

  // Contract formatting
  "format.noResultRecorded": "未记录结果。",
  "format.noFailureDetails": "后端未提供失败详情。",
  "format.notAvailable": "尚无可展示结果",
  "format.noError": "无错误",
  "format.notRecorded": "未记录",
  "format.inProgress": "进行中",

  // Status / enum values
  "enum.created": "已创建",
  "enum.planning": "规划中",
  "enum.dispatching": "调度中",
  "enum.executing": "执行中",
  "enum.checkpointing": "检查点保存中",
  "enum.reporting": "报告生成中",
  "enum.waiting_approval": "等待审批",
  "enum.done": "已完成",
  "enum.paused": "已暂停",
  "enum.failed": "失败",
  "enum.cancelled": "已取消",
  "enum.interrupted": "已中断",
  "enum.pending": "待处理",
  "enum.running": "运行中",
  "enum.queued": "排队中",
  "enum.completed": "已完成",
  "enum.healthy": "正常",
  "enum.degraded": "降级",
  "enum.failing": "连接失败",
  "enum.offline": "离线",
  "enum.unknown": "未知",
  "enum.ready": "就绪",
  "enum.active": "活跃",
  "enum.archived": "已归档",
  "enum.accepted": "已接受",
  "enum.rejected": "已拒绝",
  "enum.approved": "已批准",
  "enum.persisted": "已保存",
  "enum.grounded_direct": "直接锚定",
  "enum.verified_replay": "重放验证",
  "enum.grounded_literal": "字面量锚定",
  "enum.observed": "已观测",
  "enum.inferred": "推断",
  "enum.assumed": "假定",
  "enum.low": "低",
  "enum.medium": "中",
  "enum.high": "高",
  "enum.read_only": "只读",
  "enum.executable": "可执行",
  "enum.native": "内置",
  "enum.mcp": "MCP",
  "enum.http": "HTTP",
  "enum.sse": "SSE",
  "enum.stdio": "stdio",
  "enum.production": "生产环境",
  "enum.test": "测试环境",
  "enum.planner": "规划器",
  "enum.reporter": "报告器",
  "enum.worker": "执行器",
  "enum.assistant": "助手",
  "enum.user": "用户",
  "enum.tool": "工具",
  "enum.system": "系统",
  "enum.orchestrator": "编排器",
  "enum.open": "开放",
  "enum.closed": "已关闭",
  "enum.stop": "正常停止",
  "enum.length": "达到长度上限",
  "enum.tool_calls": "工具调用",
  "enum.content_filter": "内容过滤",
  "enum.error": "错误",
  "enum.taken_over": "已接管",
  "enum.reclaimed": "已回收",
  "enum.lost": "已丢失",
  "enum.not performed": "未执行",
  "enum.review": "审阅",
  "enum.available": "可用",
  "enum.unavailable": "不可用",
  "enum.r0": "R0",
  "enum.r1": "R1",
  "enum.r2": "R2",
  "enum.r3": "R3",
  "enum.r4": "R4",
  "enum.none": "无",
  "enum.partial": "部分完成",
  "enum.timeout": "超时",
  "enum.denied": "已拒绝",
  "enum.waiting": "等待中",
  "enum.idle": "空闲",
  "enum.aborted": "已中止",
  "enum.skipped": "已跳过",
  "enum.unknown_status": "未知状态",
  "enum.mode.deterministic_fallback": "确定性回退",
  "enum.mode.agent": "Agent 生成",
  "enum.mode.reporter": "报告器生成",
  "enum.requested": "已请求",
  "enum.awaiting_approval": "等待确认",
  "enum.succeeded": "成功",
  "enum.expired": "已过期",
  "enum.spawns": "分解出",
  "enum.derived_from": "来源事实",
  "enum.yields": "产出结论",
  "enum.proves": "证明",
  "enum.supports": "支持",
  "enum.contradicts": "矛盾",
  "enum.depends_on": "依赖"
  ,"enum.goal": "目标"
  ,"enum.intent": "方向"
  ,"enum.fact": "事实"
  ,"enum.hint": "提示"
  ,"enum.finding": "结论候选"
  ,"enum.attachment": "附件"
  ,"enum.file": "文件"
  ,"enum.binary": "二进制"
  ,"enum.endpoint": "端点"
  ,"enum.service": "服务"
  ,"enum.credential": "凭据"
  ,"enum.artifact": "产物"
  ,"enum.openai": "OpenAI Chat"
  ,"enum.anthropic": "Anthropic Messages"
  ,"enum.openai-responses": "OpenAI Responses"
  ,"enum.enabled": "启用"
  ,"enum.disabled": "禁用"
  ,"mcp.health.lastChecked": "最近检查"
  ,"mcp.health.lastLatency": "最近延迟"
  ,"mcp.health.lastError": "最近错误"
  ,"mcp.health.cooldown": "冷却至"

  // Phase 5: unified error presentation
  ,"error.title": "操作失败"
  ,"error.code": "错误码"
  ,"error.message": "原始消息"
  ,"error.hint": "提示"
  ,"error.requestId": "请求 ID"
  ,"error.notReturned": "未返回"
  ,"error.noDetails": "没有更多技术详情。"
  ,"error.dismiss": "关闭错误"

  // Phase 5: tool argument JSON Schema table
  ,"tools.schema.title": "参数表格"
  ,"tools.schema.description": "根据工具声明的 JSON Schema 生成；提交前会按类型转换回 JSON。"
  ,"tools.schema.unavailable": "该工具未提供可解析的参数 Schema，请使用原始 JSON 输入。"
  ,"tools.schema.invalid": "参数 Schema 无效或不支持：{reason}。请使用原始 JSON 输入。"
  ,"tools.schema.raw": "原始 JSON（高级编辑）"
  ,"tools.schema.rawHint": "可随时切换到原始 JSON 预览或编辑。"
  ,"tools.schema.preview": "原始 Schema 预览"
  ,"tools.schema.column.name": "参数"
  ,"tools.schema.column.type": "类型"
  ,"tools.schema.column.required": "必填"
  ,"tools.schema.column.default": "默认值"
  ,"tools.schema.column.description": "说明"
  ,"tools.schema.column.value": "值"
  ,"tools.schema.type.string": "字符串"
  ,"tools.schema.type.number": "数字"
  ,"tools.schema.type.integer": "整数"
  ,"tools.schema.type.boolean": "布尔"
  ,"tools.schema.type.enum": "枚举"
  ,"tools.schema.type.array": "数组"
  ,"tools.schema.type.object": "对象"
  ,"tools.schema.required": "必填"
  ,"tools.schema.optional": "可选"
  ,"tools.schema.requiredMissing": "必填参数缺失：{field}"
  ,"tools.schema.invalidValue": "参数 {field} 的值无效（{type}）"
  ,"tools.schema.enumInvalid": "参数 {field} 必须取允许值之一"
  ,"tools.schema.arrayInvalid": "参数 {field} 必须是 JSON 数组"
  ,"tools.schema.notProvided": "未提供"
  ,"tools.schema.reason.missing": "缺少 input_schema"
  ,"tools.schema.reason.notObject": "Schema 不是对象"
  ,"tools.schema.reason.rootType": "根类型不是 object"
  ,"tools.schema.reason.properties": "properties 无效"
  ,"tools.schema.reason.required": "required 列表无效"
  ,"tools.schema.reason.property": "属性 {name} 定义无效"
  ,"tools.schema.reason.type": "属性 {name} 的类型不受支持"
  ,"tools.schema.reason.enum": "属性 {name} 的 enum 无效"
  ,"tools.schema.reason.items": "属性 {name} 的数组元素类型不受支持"
  ,"tools.schema.reason.nested": "属性 {name} 的嵌套对象定义无效"
  ,"tools.schema.summary": "{count} 个参数"
  ,"tools.schema.invalidSchema": "Schema 无效"

  // Phase 5: model layered resolution
  ,"models.resolution.title": "分层模型解析"
  ,"models.resolution.description": "按任务/会话覆盖 > Agent > 项目默认 > 全局默认解析生效模型；每一层只保存自己覆盖的字段。"
  ,"models.resolution.scope": "解析范围"
  ,"models.resolution.project": "项目"
  ,"models.resolution.task": "任务"
  ,"models.resolution.session": "会话"
  ,"models.resolution.agent": "Agent"
  ,"models.resolution.unbounded": "不限定"
  ,"models.resolution.load": "解析生效模型"
  ,"models.resolution.loading": "正在解析…"
  ,"models.resolution.effective": "最终生效模型"
  ,"models.resolution.profile": "模型配置"
  ,"models.resolution.profileSource": "配置来源"
  ,"models.resolution.field": "字段"
  ,"models.resolution.value": "生效值"
  ,"models.resolution.source": "来源层"
  ,"models.resolution.layers": "各层覆盖"
  ,"models.resolution.layer": "层"
  ,"models.resolution.overrides": "覆盖字段"
  ,"models.resolution.emptyLayer": "无覆盖"
  ,"models.resolution.mapping": "传输映射"
  ,"models.resolution.noDefault": "当前范围没有可用的默认模型。请设置全局默认（模型配置的“设为默认”），或为项目设置默认模型。"
  ,"models.resolution.createGlobal": "新建全局模型配置"
  ,"models.resolution.projectDefaultTitle": "项目默认模型"
  ,"models.resolution.projectDefaultHint": "项目默认与全局默认互相独立；这里只写入项目的默认模型引用。"
  ,"models.resolution.projectDefaultNone": "该项目尚未设置默认模型。"
  ,"models.resolution.projectDefaultSave": "保存项目默认"
  ,"models.resolution.projectDefaultSaved": "项目默认模型已保存。"
  ,"models.resolution.setGlobalDefaultHint": "全局默认通过模型配置的默认标记设置，与项目默认互相独立。"
  ,"models.resolution.overrideTitle": "任务/会话覆盖字段"
  ,"models.resolution.overrideHint": "只保存填写的字段，留空表示回落到下一层；覆盖不接受密钥。"
  ,"models.resolution.saveOverride": "保存覆盖"
  ,"models.resolution.clearOverride": "清除覆盖"
  ,"models.resolution.overrideSaved": "覆盖已保存。"
  ,"models.resolution.overrideCleared": "覆盖已清除。"
  ,"models.resolution.noScope": "先选择任务或会话才能编辑覆盖字段。"
  ,"models.resolution.layerNote": "Agent 字段级覆盖由 Agent 配置提供；当前读取面只暴露 Agent 的模型配置引用。"
  ,"models.resolution.source.session_override": "会话覆盖"
  ,"models.resolution.source.task_override": "任务覆盖"
  ,"models.resolution.source.agent_override": "Agent 覆盖"
  ,"models.resolution.source.agent_profile": "Agent 配置"
  ,"models.resolution.source.project_default": "项目默认"
  ,"models.resolution.source.global_default": "全局默认"
  ,"models.resolution.source.profile": "模型配置"
  ,"models.resolution.empty": "选择范围后解析生效模型。"
  ,"models.resolution.notResolved": "尚未解析"
  ,"models.resolution.noProject": "当前环境没有项目，无法展示项目默认层。"
  ,"models.resolution.noTask": "当前项目没有任务。"
  ,"models.resolution.noSession": "当前项目没有会话。"
  ,"models.resolution.noAgent": "当前环境没有 Agent。"
  ,"models.resolution.field.model_profile_id": "模型配置引用"
  ,"models.resolution.field.provider": "服务商"
  ,"models.resolution.field.format": "格式"
  ,"models.resolution.field.base_url": "基础 URL"
  ,"models.resolution.field.model": "模型"
  ,"models.resolution.field.context_window": "上下文窗口"
  ,"models.resolution.field.max_tokens": "最大输出 Token"
  ,"models.resolution.field.reasoning_effort": "推理强度"
  ,"models.resolution.field.thinking_type": "思考模式"
  ,"models.resolution.field.request_timeout_seconds": "请求超时（秒）"
  ,"models.resolution.field.idle_timeout_seconds": "空闲超时（秒）"
  ,"models.resolution.field.max_retries": "最大重试"
  ,"models.resolution.field.rate_limit_per_minute": "每分钟限速"
  ,"models.resolution.field.rate_per_second": "每秒限速"
  ,"models.resolution.field.proxy": "代理"
  ,"models.resolution.field.unknown": "字段 {field}"
  ,"models.resolution.invalidNumber": "字段 {field} 必须是数字。"
  ,"models.resolution.overrideEmpty": "至少填写一个覆盖字段。"
  ,"models.resolution.healthChecked": "最近检查：{time}"
  ,"models.resolution.healthLatency": "最近延迟：{latency} 毫秒"
  ,"models.resolution.healthNotProvided": "未提供"
  ,"models.resolution.healthNever": "尚未检查"
  ,"models.resolution.healthStatus": "健康状态：{status}"

  // Phase 5: conversation P1
  ,"conversations.loadMore": "加载更早内容"
  ,"conversations.loadingMore": "正在加载更早内容…"
  ,"conversations.loadedAll": "已显示全部轮次。"
  ,"conversations.messageListAria": "对话消息"
  ,"conversations.tokenDetail": "Token 明细"
  ,"conversations.inputTokens": "输入 Token"
  ,"conversations.outputTokens": "输出 Token"
  ,"conversations.totalTokens": "总计 Token"
  ,"conversations.modelCalls": "模型调用次数"
  ,"conversations.notProvided": "未提供"
  ,"conversations.turnUsage": "本轮 Token 明细"
  ,"conversations.sessionModelOverride": "会话级模型覆盖"
  ,"conversations.sessionModelOverrideHint": "只作用于当前会话；留空字段回落到任务/Agent/项目/全局层。"
  ,"conversations.sessionModelProfile": "模型配置"
  ,"conversations.sessionModelSave": "保存会话覆盖"
  ,"conversations.sessionModelClear": "清除会话覆盖"
  ,"conversations.sessionModelOverrideSaved": "会话模型覆盖已保存。"
  ,"conversations.sessionModelOverrideCleared": "会话模型覆盖已清除。"
  ,"conversations.sessionModelOverrideNone": "未设置会话级覆盖"
  ,"conversations.attachmentBlocked": "附件上传：后端未提供会话附件上传路由，当前不可用。"
  ,"conversations.attachmentBlockedTitle": "附件上传不可用：后端未提供该路由。"
  ,"conversations.scrollLoadingAria": "加载更早轮次"
  ,"conversations.turnsChunk": "已显示 {visible} / {total} 轮"

  // Phase 5: dual graph M2
  ,"graph.legend": "图例"
  ,"graph.legend.kind": "节点类型"
  ,"graph.legend.rel": "边关系"
  ,"graph.filter.kind": "按节点类型筛选"
  ,"graph.filter.rel": "按边关系筛选"
  ,"graph.filter.all": "全部"
  ,"graph.filter.focus": "仅看与选中节点关联"
  ,"graph.filter.clear": "清除筛选"
  ,"graph.filter.empty": "当前筛选条件下没有可显示的节点。"
  ,"graph.filter.related": "仅看关联"
  ,"graph.filter.active": "当前筛选：{summary}"
  ,"tools.noMatch": "没有匹配的工具"
  ,"tools.noMatchDetail": "调整来源或允许列表筛选。"
  ,"graph.inspector.assetDetail": "资产详情"
  ,"graph.inspector.assetAnchors": "锚定节点"
  ,"graph.inspector.payload": "资产负载"
  ,"graph.inspector.openChallenge": "打开题目与 Flag 账本"
  ,"graph.inspector.openEvidence": "打开证据"
  ,"graph.inspector.findingHint": "finding 节点来自 core 的候选 flag 账本，详情在题目页查看。"
  ,"graph.loadMore": "加载更多"
  ,"graph.loadingMore": "正在加载更多…"
  ,"graph.loadedAll": "已加载全部"
  ,"graph.reload": "重新加载图谱"
  ,"graph.cursorStale": "图谱游标已过期，已重新加载当前图谱。"
  ,"graph.partialNote": "为控制大图开销，图谱按游标分页加载；使用“加载更多”补齐。"
  ,"graph.hint.retry": "重试写入（复用幂等键）"
  ,"graph.hint.nodeMeta": "{kind} · {id}"
  ,"graph.inspector.anchoredTo": "锚定于节点"
  ,"graph.assetList": "资产列表"
  ,"graph.assetList.empty": "该题目没有资产。"
  ,"graph.assetList.select": "查看资产"

  // Phase 5: MCP health / schema preview
  ,"mcp.health": "健康状态"
  ,"mcp.health.checkedAt": "最近检查：{time}"
  ,"mcp.health.latency": "最近延迟：{latency} 毫秒"
  ,"mcp.health.neverChecked": "尚未检查"
  ,"mcp.schema.title": "工具 Schema 预览"
  ,"mcp.schema.description": "发现结果中的参数 Schema；缺失字段显示未提供。"
  ,"mcp.schema.missing": "未提供 Schema"
  ,"mcp.schema.fields": "{count} 个参数"
  ,"mcp.schema.invalid": "Schema 不可解析：{reason}"
  ,"mcp.noDescription": "未提供描述"

  // Phase 5: declared unavailable frontend capabilities
  ,"settings.unavailableTitle": "未提供的能力"
  ,"settings.unavailableDescription": "以下能力缺少后端契约或路由；前端没有用本地状态伪造。"
  ,"settings.unavailable.attachments": "会话附件上传"
  ,"settings.unavailable.attachmentsReason": "后端未提供任务/会话附件上传路由；题目附件仍通过题目包导入。"
  ,"settings.unavailable.col.capability": "能力"
  ,"settings.unavailable.col.reason": "原因"

  // Phase 1: native Cobble agent chat workspace
  ,"agent.title": "对话工作台"
  ,"agent.subtitle": "Cobble 原生 CTF Agent · 受治理工具"
  ,"agent.mission": "CTF CONTROL"
  ,"agent.sessionLabel": "会话 #{id}"
  ,"agent.status.running": "运行中"
  ,"agent.status.idle": "待命"
  ,"agent.status.error": "错误"
  ,"agent.status.waiting": "等待审批"
  ,"agent.session.manage": "会话管理"
  ,"agent.session.new": "新对话"
  ,"agent.session.searchPlaceholder": "搜索会话标题或模型"
  ,"agent.session.empty": "还没有会话"
  ,"agent.session.emptyDetail": "点击“新对话”开始一次受治理的 CTF 分析。"
  ,"agent.session.rename": "重命名"
  ,"agent.session.renamePlaceholder": "输入新的会话标题"
  ,"agent.session.save": "保存"
  ,"agent.session.titleFallback": "未命名会话"
  ,"agent.session.busy": "运行中"
  ,"agent.session.tokens": "{tokens} tokens"
  ,"agent.session.modelFallback": "默认模型"
  ,"agent.draft.title": "新对话"
  ,"agent.draft.hint": "描述题目或上传附件，Agent 会通过受治理的工具多步分析。"
  ,"agent.draft.placeholder": "例如：分析附件中的压缩包，找出隐藏的 flag…"
  ,"agent.composer.placeholder": "输入消息，Enter 发送，Shift+Enter 换行"
  ,"agent.composer.sending": "发送中…"
  ,"agent.composer.stop": "停止"
  ,"agent.composer.stopping": "正在停止…"
  ,"agent.composer.attach": "上传附件"
  ,"agent.composer.attachments": "附件"
  ,"agent.composer.removeAttachment": "移除附件"
  ,"agent.composer.runningHint": "正在运行中：直接发送会打断当前回复并开始新一轮，也可以点击“停止”。"
  ,"agent.composer.model": "模型"
  ,"agent.composer.disabled": "正在发送，请稍候…"
  ,"agent.composer.filesHint": "支持多文件，单个文件最大 64MiB"
  ,"agent.overview.status": "状态"
  ,"agent.overview.model": "模型"
  ,"agent.overview.turns": "回合"
  ,"agent.overview.tools": "工具调用"
  ,"agent.overview.tokens": "Token"
  ,"agent.overview.cache": "缓存读取"
  ,"agent.overview.duration": "耗时"
  ,"agent.overview.approvals": "待审批"
  ,"agent.overview.files": "会话文件"
  ,"agent.overview.refresh": "刷新"
  ,"agent.overview.noRun": "尚无运行记录"
  ,"agent.overview.latestRun": "最近运行"
  ,"agent.overview.terminal": "结束原因"
  ,"agent.transcript.empty": "发送第一条消息后，执行轨迹会出现在这里。"
  ,"agent.transcript.user": "OPERATOR / 你"
  ,"agent.transcript.assistant": "AGENT"
  ,"agent.transcript.thinking": "推理过程"
  ,"agent.transcript.thinkingSummary": "推理过程：{summary}"
  ,"agent.transcript.receiving": "RECEIVING / 实时接收中"
  ,"agent.transcript.tool": "工具"
  ,"agent.transcript.toolDetails": "查看详情"
  ,"agent.transcript.toolLoading": "正在加载工具详情…"
  ,"agent.transcript.toolError": "加载工具详情失败"
  ,"agent.transcript.toolRetry": "重试"
  ,"agent.transcript.toolEmptyOutput": "（空输出）"
  ,"agent.transcript.toolEvidence": "证据"
  ,"agent.transcript.toolArtifact": "产物"
  ,"agent.transcript.toolSha": "SHA256"
  ,"agent.transcript.toolExitCode": "退出码"
  ,"agent.transcript.toolDuration": "耗时"
  ,"agent.transcript.toolPending": "等待执行"
  ,"agent.transcript.toolAwaiting": "等待审批"
  ,"agent.transcript.toolRunning": "执行中…"
  ,"agent.transcript.toolCompleted": "完成"
  ,"agent.transcript.toolFailed": "失败"
  ,"agent.transcript.toolDenied": "已拒绝"
  ,"agent.transcript.toolCancelled": "已取消"
  ,"agent.transcript.attachment": "{name} · {size}"
  ,"agent.transcript.errorTitle": "运行失败"
  ,"agent.transcript.cancelledTitle": "运行已停止"
  ,"agent.transcript.interruptedTitle": "运行被中断"
  ,"agent.transcript.runStatusMaxTurns": "已达最大回合数"
  ,"agent.transcript.runStatusStopped": "已停止"
  ,"agent.transcript.runStatusTimeout": "已超时"
  ,"agent.approval.title": "工具审批"
  ,"agent.approval.pending": "待审批"
  ,"agent.approval.approved": "已允许"
  ,"agent.approval.rejected": "已拒绝"
  ,"agent.approval.expired": "已超时"
  ,"agent.approval.allow": "允许"
  ,"agent.approval.reject": "拒绝"
  ,"agent.approval.deciding": "处理中…"
  ,"agent.approval.note": "拒绝理由（可选）"
  ,"agent.approval.decidedBy": "决策人：{actor}"
  ,"agent.approval.summary": "请求摘要"
  ,"agent.approval.input": "输入参数"
  ,"agent.approval.history": "历史审批"
  ,"agent.approval.empty": "暂无审批记录"
  ,"agent.approval.approvedNotice": "已允许该工具调用，Agent 将继续执行。"
  ,"agent.approval.rejectedNotice": "已拒绝该工具调用。"
  ,"agent.files.title": "会话文件"
  ,"agent.files.empty": "会话目录中还没有文件。"
  ,"agent.files.path": "路径"
  ,"agent.files.size": "大小"
  ,"agent.files.kind": "类别"
  ,"agent.files.preview": "预览"
  ,"agent.files.download": "下载"
  ,"agent.files.refresh": "刷新"
  ,"agent.files.previewTitle": "文件预览"
  ,"agent.files.previewLoading": "加载预览中…"
  ,"agent.files.binary": "二进制文件，无法在页面中预览；请下载查看。"
  ,"agent.files.truncated": "文件过大，仅显示前 128 KiB。"
  ,"agent.files.close": "关闭"
  ,"agent.files.kind.uploads": "上传"
  ,"agent.files.kind.workspace": "工作区"
  ,"agent.files.kind.artifacts": "产物"
  ,"agent.files.kind.evidence": "证据"
  ,"agent.files.kind.other": "其他"
  ,"agent.errors.loadSessions": "加载会话列表失败"
  ,"agent.errors.loadSession": "加载会话失败"
  ,"agent.errors.loadEvents": "加载执行轨迹失败"
  ,"agent.errors.loadOverview": "加载概览失败"
  ,"agent.errors.loadFiles": "加载会话文件失败"
  ,"agent.errors.loadModels": "加载模型列表失败"
  ,"agent.errors.loadPreview": "加载文件预览失败"
  ,"agent.errors.createSession": "创建会话失败"
  ,"agent.errors.renameSession": "重命名会话失败"
  ,"agent.errors.upload": "上传附件失败"
  ,"agent.errors.send": "发送消息失败"
  ,"agent.errors.stop": "停止运行失败"
  ,"agent.errors.approval": "提交审批决定失败"
  ,"agent.errors.model": "切换模型失败"
  ,"agent.errors.unknown": "操作失败"
  ,"agent.models.none": "没有可用模型"
  ,"agent.models.unconfigured": "未配置模型"
  ,"agent.models.switch": "切换模型"
  ,"agent.models.fake": "测试模型"
  ,"agent.loading": "正在加载对话工作台…"
  ,"agent.retry": "重试"
  ,"agent.attachHint": "附件：{count} 个"
  ,"agent.thinking": "思考中…"
  ,"agent.stopHint": "停止后当前运行会以已取消结束，可继续发送新消息。"
  ,"agent.agentRail.title": "子 Agent"
  ,"agent.agentRail.placeholder": "阶段 2 将在此展示子 Agent 运行状态。"
  ,"agent.time.justNow": "刚刚"
  ,"agent.events.loading": "加载事件中…"
  ,"agent.files.openAria": "打开会话文件"
  ,"agent.draft.modelHint": "默认模型：{model}"
  ,"agent.transcript.toolInput": "输入"
  ,"agent.transcript.toolOutput": "输出"
  ,"agent.models.bridgeNote": "对话工作台使用核心模型配置（cobble.env 的 COBBLE_MODEL_*、core 的 agent_model_profiles 或测试 fake）；此页配置的模型供既有任务/诊断路径使用。两套模型配置目前尚未自动桥接，需分别配置（统一计划见阶段 2 状态报告与后续阶段）。"
  ,"agent.authorizationNote": "授权与证据：所有工具调用均经 Cobble ToolBroker 治理，审计与证据由 core 保存。"
  ,"agent.composer.role": "角色"
  ,"agent.role.fallback": "Triage（默认）"
  ,"agent.role.budgetHours": "{hours} 小时"
  ,"agent.role.budgetMinutes": "{minutes} 分钟"
  ,"agent.role.draftHint": "{name}：{description} 默认预算 {budget}；角色创建后不可修改。"
  ,"agent.role.chipTitle": "会话角色（创建后不可修改）"
  ,"agent.backParent": "返回父会话"
  ,"agent.session.child": "子会话"
  ,"agent.overview.role": "角色"
  ,"agent.overview.outcome": "目标状态"
  ,"agent.overview.outcomeNone": "未报告"
  ,"agent.overview.budget": "共享预算"
  ,"agent.overview.children": "子任务"
  ,"agent.research.title": "研究状态"
  ,"agent.research.statusLabel": "研究协议"
  ,"agent.research.records": "记录 {count}"
  ,"agent.research.objective": "目标"
  ,"agent.research.blocker": "阻塞"
  ,"agent.research.criteria": "验收条件"
  ,"agent.research.nextSteps": "下一步"
  ,"agent.research.entries": "研究记录"
  ,"agent.research.noEntries": "暂无研究记录；Agent 调用 research_record 后会出现在这里。"
  ,"agent.research.progress": "续研 {continuations} · 请求 {requests} · 无新证据检查 {idle}"
  ,"agent.research.continuationTitle": "宿主续研检查点"
  ,"agent.research.continuationDetail": "第 {count} 次续研注入 · 无新证据检查 {idle}/3"
  ,"agent.outcome.title": "目标报告"
  ,"agent.outcome.criterion": "验收条件"
  ,"agent.outcome.verification": "验证说明"
  ,"agent.outcome.evidence": "证据"
  ,"agent.outcome.artifacts": "产物"
  ,"agent.outcome.noEvidence": "未引用证据"
  ,"agent.outcome.baseline": "基线证据"
  ,"agent.outcome.result": "结果证据"
  ,"agent.outcome.acceptance": "验收证据"
  ,"agent.experiment.hypothesis": "假设"
  ,"agent.experiment.changedVariable": "改变变量"
  ,"agent.experiment.prediction": "预期观测"
  ,"agent.transcript.experimentTitle": "隔离实验"
  ,"agent.transcript.delegationTitle": "子任务派发"
  ,"agent.transcript.runStatusBlocked": "研究因外部阻塞收口"
  ,"agent.transcript.runStatusStalled": "研究停滞（检查点已保留）"
  ,"agent.transcript.runStatusBudget": "共享调用预算耗尽"
  ,"agent.transcript.runStatusChatOnly": "仅文字降级（研究记忆不可读）"
  ,"agent.rail.empty": "派发子任务后，这里会显示子 Agent 的状态、结果与待审批。"
  ,"agent.rail.outcome": "目标：{state} · {level}"
  ,"agent.rail.pendingApprovals": "待审批 {count} · 打开子会话处理"
  ,"agent.rail.lastActivity": "最近活动：{activity}"
  ,"agent.rail.open": "打开子会话"
  ,"agent.rail.cancel": "取消"
  ,"agent.rail.cancelling": "正在取消…"
  ,"agent.files.childSession": "子会话 {role} #{id}"
  ,"nav.agentTools": "Agent 工具"
  ,"nav.agentSettings": "Agent 设置"
  ,"nav.audit": "审计与用量"
  ,"nav.skills": "技能"
  ,"admin.saved": "已保存"
  ,"admin.created": "已创建"
  ,"admin.badJson": "JSON 格式无效"
  ,"admin.edit": "编辑"
  ,"admin.delete": "删除"
  ,"admin.confirmDelete": "确认删除"
  ,"admin.test": "测试"
  ,"admin.enabled": "启用"
  ,"admin.disabled": "已停用"
  ,"admin.deferred": "延迟披露"
  ,"admin.hidden": "已隐藏"
  ,"admin.refresh": "刷新"
  ,"admin.roles": "可见角色"
  ,"admin.tools.description": "管理 core 拥有的自定义工具（command/script/http/shell），全部经 ToolBroker 审批、审计并生成证据；下方为按角色可见的工具目录。"
  ,"admin.tools.customList": "自定义工具"
  ,"admin.tools.empty": "还没有自定义工具。"
  ,"admin.tools.createTitle": "新建自定义工具"
  ,"admin.tools.editTitle": "编辑自定义工具"
  ,"admin.tools.key": "Key"
  ,"admin.tools.name": "名称"
  ,"admin.tools.kind": "类型"
  ,"admin.tools.timeout": "超时（秒）"
  ,"admin.tools.descriptionLabel": "描述"
  ,"admin.tools.shellDeclaration": "Shell 声明片段"
  ,"admin.tools.template": "模板/脚本"
  ,"admin.tools.templateHint": "command：{param} 会被安全转义；script 通过 stdin JSON 与环境变量接收参数；http：URL/headers/body 支持 {param}。"
  ,"admin.tools.httpMethod": "HTTP 方法"
  ,"admin.tools.httpUrl": "HTTP URL"
  ,"admin.tools.httpHeaders": "HTTP Headers (JSON)"
  ,"admin.tools.httpBody": "HTTP Body"
  ,"admin.tools.secretHint": "敏感值请写 secret:名称 或 env:变量 引用"
  ,"admin.tools.inputSchema": "输入 JSON Schema"
  ,"admin.tools.schemaHint": "http 工具必须是非空 properties 的对象 schema"
  ,"admin.tools.defaultArgs": "默认参数 (JSON)"
  ,"admin.tools.testInput": "测试输入 (JSON)"
  ,"admin.tools.catalog": "Agent 工具目录（按角色）"
  ,"admin.tools.colName": "工具"
  ,"admin.tools.colSource": "来源"
  ,"admin.tools.colRisk": "风险"
  ,"admin.tools.colAction": "默认动作"
  ,"admin.tools.colDescription": "描述"
  ,"admin.skills.description": "浏览、编辑、上传并设置 SKILL.md 技能库；技能正文按需加载，调用统计与缺失记录可查。"
  ,"admin.skills.list": "技能库"
  ,"admin.skills.empty": "还没有 SKILL.md 技能。"
  ,"admin.skills.calls": "调用 {count}"
  ,"admin.skills.misses": "缺失 {count}"
  ,"admin.skills.newName": "技能名 (a-z0-9_-)"
  ,"admin.skills.uploadZip": "上传技能 ZIP"
  ,"admin.skills.uploadHint": "包含根级 SKILL.md；最大 8MiB，禁止路径穿越与符号链接"
  ,"admin.skills.overwrite": "覆盖已有技能"
  ,"admin.skills.upload": "上传"
  ,"admin.skills.uploaded": "上传成功"
  ,"admin.skills.saveVisibility": "保存可见性"
  ,"admin.skills.mcps": "关联 MCP"
  ,"admin.skills.rename": "重命名"
  ,"admin.mcp.description": "core 权威的 MCP 服务器管理（stdio/http/sse）：测试、发现工具、健康与角色可见性。"
  ,"admin.mcp.legacyNote": "旧 BFF MCP 配置仅作只读兼容，不再写入；Agent 的 MCP 配置只由这里（core）管理。"
  ,"admin.mcp.servers": "MCP 服务器"
  ,"admin.mcp.empty": "还没有 MCP 服务器。"
  ,"admin.mcp.createTitle": "新建 MCP 服务器"
  ,"admin.mcp.editTitle": "编辑 MCP 服务器"
  ,"admin.mcp.name": "名称"
  ,"admin.mcp.transport": "传输"
  ,"admin.mcp.timeout": "超时（秒）"
  ,"admin.mcp.command": "命令"
  ,"admin.mcp.args": "参数（每行一个）"
  ,"admin.mcp.argsHint": "JSON 数组按行拆分为 argv"
  ,"admin.mcp.env": "环境变量 (JSON)"
  ,"admin.mcp.secretHint": "敏感值请写 secret:名称 或 env:变量 引用"
  ,"admin.mcp.url": "URL"
  ,"admin.mcp.headers": "Headers (JSON)"
  ,"admin.mcp.gated": "技能门控"
  ,"admin.mcp.toolCount": "{count} 个工具"
  ,"admin.mcp.discover": "发现工具"
  ,"admin.mcp.testOk": "连接成功，发现 {count} 个工具"
  ,"admin.mcp.testFailed": "连接失败：{error}"
  ,"admin.mcp.discoverOk": "发现 {count} 个工具"
  ,"admin.rules.title": "审批策略规则"
  ,"admin.rules.hint": "按优先级从高到低匹配工具名（支持 * 通配）与输入正则；动作 allow/ask/deny。deny 优先级最高，安全底线不可覆盖。"
  ,"admin.rules.name": "名称"
  ,"admin.rules.tool": "工具模式"
  ,"admin.rules.regex": "输入正则"
  ,"admin.rules.priority": "优先级"
  ,"admin.rules.action": "动作"
  ,"admin.rules.timeout": "审批超时（秒，0=默认）"
  ,"admin.settings.description": "core 权威的系统设置：网络/SSRF、流量捕获、WebSearch、浏览器、PTY、审批与 LLM 裁判（密钥只写）。"
  ,"admin.settings.network": "网络与 SSRF 策略"
  ,"admin.settings.networkHint": "默认阻断 loopback/私网/链路本地/元数据/共享地址空间；CTF 本地或内网目标需显式允许。"
  ,"admin.settings.allowPrivate": "允许私网/回环目标"
  ,"admin.settings.allowedHosts": "额外允许的主机（每行一个，支持 *.example）"
  ,"admin.settings.allowedHostsHint": "CTF 本地/内网目标白名单"
  ,"admin.settings.traffic": "流量捕获代理"
  ,"admin.settings.trafficEnabled": "启用流量捕获（关闭时代理仍做网络策略但不落库）"
  ,"admin.settings.listen": "监听地址"
  ,"admin.settings.maxBody": "单 body 上限（字节）"
  ,"admin.settings.maxEntries": "最大条目"
  ,"admin.settings.quota": "配额（字节）"
  ,"admin.settings.retain": "保留秒数"
  ,"admin.settings.redact": "脱敏敏感头/正文"
  ,"admin.settings.redactHeaders": "脱敏头名称（逗号分隔）"
  ,"admin.settings.cleanup": "清理过期/超额"
  ,"admin.settings.purge": "清空流量"
  ,"admin.settings.proxyStatus": "代理：running={running} • listen={listen} • CA={ca} • 条目={entries}"
  ,"admin.settings.webSearch": "WebSearch"
  ,"admin.settings.backend": "后端"
  ,"admin.settings.endpoint": "端点 URL"
  ,"admin.settings.method": "方法"
  ,"admin.settings.apiKeySecret": "API Key 引用"
  ,"admin.settings.maxResults": "结果数"
  ,"admin.settings.timeout": "超时（秒）"
  ,"admin.settings.resultPath": "结果字段路径（如 results 或 data.items）"
  ,"admin.settings.headers": "Headers (JSON)"
  ,"admin.settings.browser": "浏览器 / Playwright"
  ,"admin.settings.headless": "无头模式"
  ,"admin.settings.ignoreHttps": "忽略目标 HTTPS 证书错误"
  ,"admin.settings.nodePath": "Node 路径"
  ,"admin.settings.scriptPath": "Helper 脚本路径"
  ,"admin.settings.executablePath": "Chromium 路径（可选）"
  ,"admin.settings.judge": "LLM 风险裁判（默认关闭）"
  ,"admin.settings.judgeHint": "仅在规则未命中时调用独立 profile；失败按 fail_action 保守处理；不计入共享调用预算。"
  ,"admin.settings.modelProfile": "模型 Profile ID"
  ,"admin.settings.failAction": "失败动作"
  ,"admin.settings.pty": "交互式 PTY"
  ,"admin.settings.ptyIdle": "空闲超时（秒）"
  ,"admin.settings.ptyWall": "墙钟超时（秒）"
  ,"admin.settings.ptySessions": "单会话最大 PTY 数"
  ,"admin.settings.defaultShell": "默认 Shell"
  ,"admin.settings.approval": "审批默认"
  ,"admin.settings.approvalTimeout": "默认审批超时（秒）"
  ,"admin.settings.approvalHint": "规则中的 timeout_seconds 优先于该默认值。"
  ,"admin.secrets.title": "密钥（只写）"
  ,"admin.secrets.unavailable": "密钥仓库未配置（需要 core master key）。"
  ,"admin.secrets.hint": "密钥值只写不读、不回显、不入审计/事件；在 MCP/自定义工具/搜索设置中用 secret:名称 引用。"
  ,"admin.secrets.name": "名称"
  ,"admin.secrets.hintLabel": "提示"
  ,"admin.secrets.value": "值"
  ,"admin.secrets.version": "版本"
  ,"admin.secrets.writeOnly": "写入后不可读取"
  ,"admin.audit.description": "只读审计哈希链（可 verify）、工具/审批/技能/流量用量与流量索引。"
  ,"admin.audit.chain": "审计哈希链"
  ,"admin.audit.verify": "校验哈希链"
  ,"admin.audit.valid": "哈希链完整"
  ,"admin.audit.broken": "链在 #{seq} 断开"
  ,"admin.audit.actor": "主体"
  ,"admin.audit.action": "动作"
  ,"admin.audit.subject": "对象"
  ,"admin.audit.session": "会话"
  ,"admin.audit.hash": "哈希"
  ,"admin.usage.title": "用量"
  ,"admin.usage.totals": "回合 {turns} • 工具调用 {tools} • 审批 {approvals} • Token {tokens}"
  ,"admin.usage.tool": "工具"
  ,"admin.usage.count": "调用数"
  ,"admin.usage.approvals": "审批状态"
  ,"admin.usage.traffic": "流量：{entries} 条 • blob {blobs} • {bytes} 字节"
  ,"admin.traffic.title": "流量索引（只读）"
  ,"admin.traffic.host": "Host"
  ,"admin.traffic.query": "URL/正文关键词"
  ,"admin.traffic.session": "会话 ID（留空=全局）"
  ,"admin.traffic.search": "检索"
  ,"admin.traffic.stats": "{entries} 条 • {blobs} 个 blob • {bytes} 字节"
  ,"admin.traffic.method": "方法"
  ,"admin.traffic.url": "URL"
  ,"admin.traffic.status": "状态"
  ,"admin.traffic.size": "请求/响应字节"
  ,"admin.traffic.empty": "没有匹配的流量记录（捕获可能未启用）。"
  ,"agent.transcript.eventSkill": "技能加载"
  ,"agent.transcript.eventBrowser": "浏览器动作"
  ,"agent.transcript.eventMcp": "MCP 发现"
  ,"agent.transcript.eventPty": "PTY 会话"
  ,"agent.approval.risk": "风险等级"
  ,"agent.approval.rule": "策略规则"
  ,"agent.approval.source": "判定来源"
  ,"agent.approval.script": "静态脚本快照"
  ,"agent.approval.incomplete": "快照不完整"
  ,"agent.approval.command": "命令/模板"
  ,"agent.approval.heredoc": "脚本片段 (heredoc)"
  ,"agent.approval.files": "引用文件"
  ,"nav.contestImport": "题库/取题"
  ,"nav.workspace": "工作区"
  ,"theme.label": "主题"
  ,"theme.light": "浅色"
  ,"theme.dark": "深色"
  ,"theme.system": "跟随系统"
  ,"shell.userMenu": "账号菜单"
  ,"shell.account": "账号与安全"
  ,"shell.about": "关于"
  ,"shell.logout": "退出登录"
  ,"shell.connectedAs": "已登录：{username}"
  ,"shell.updateAvailable": "发现新版本（构建 {build}）。当前草稿已保留，刷新后加载新版。"
  ,"shell.updateRefresh": "刷新加载新版"
  ,"shell.updateDismiss": "稍后"
  ,"shell.skipSplash": "按 Esc 或点击跳过"
  ,"splash.label": "COBBLE // 初始化"
  ,"auth.title": "Cobble 控制台"
  ,"auth.loginTitle": "登录"
  ,"auth.setupTitle": "初始化管理员"
  ,"auth.loginDescription": "使用本地账号进入工作台。会话由服务端签发，可随时撤销。"
  ,"auth.setupDescription": "首次启动需要创建管理员账号。密码至少 8 位，并混合至少两类字符。"
  ,"auth.username": "用户名"
  ,"auth.password": "密码"
  ,"auth.confirmPassword": "确认密码"
  ,"auth.newPassword": "新密码"
  ,"auth.currentPassword": "当前密码"
  ,"auth.login": "登录"
  ,"auth.setup": "创建管理员并进入"
  ,"auth.logout": "退出登录"
  ,"auth.loggingIn": "正在验证…"
  ,"auth.settingUp": "正在初始化…"
  ,"auth.passwordMismatch": "两次输入的密码不一致。"
  ,"auth.passwordHint": "至少 8 位，不含空白，并混合大小写/数字/符号中的至少两类。"
  ,"auth.invalidCredentials": "用户名或密码不正确。"
  ,"auth.networkError": "无法连接控制面服务，请确认服务已启动后重试。"
  ,"auth.secureNote": "会话 Cookie 为 HttpOnly、SameSite=Lax；通过 HTTPS 访问时自动启用 Secure。"
  ,"auth.brandTagline": "本地 CTF 研究与取证工作台"
  ,"auth.brandPoint1": "受治理的工具执行与审批"
  ,"auth.brandPoint2": "可撤销的本地登录会话"
  ,"auth.brandPoint3": "AGPL-3.0 源码与审计"
  ,"auth.terms": "使用条款"
  ,"auth.termsTitle": "使用条款与合规提示"
  ,"auth.termsAccept": "同意并继续"
  ,"auth.termsRequired": "首次使用前需要阅读并同意使用条款。"
  ,"auth.termsCheckbox": "我已阅读并同意使用条款"
  ,"auth.termsReadFailed": "条款载入失败。"
  ,"auth.source": "源码与许可"
  ,"auth.offlineHint": "首次初始化不可用时请检查控制面日志。"
  ,"auth.version": "版本 {version} · 构建 {build}"
  ,"auth.sessionExpired": "会话已过期，请重新登录。"
  ,"auth.manualLoginRequired": "请重新登录。"
  ,"auth.authDisabled": "认证当前被显式测试开关禁用（COBBLE_AUTH_DISABLED=1）。"
  ,"auth.basicNote": "启用了 HTTP Basic Auth 时，浏览器会先要求 Basic 凭据；登录会话仍然生效。"
  ,"auth.account": "账号"
  ,"auth.changePassword": "修改密码"
  ,"auth.changePasswordTitle": "修改密码"
  ,"auth.changePasswordDescription": "修改成功后，所有旧会话（包括其他浏览器）立即失效。"
  ,"auth.changePasswordSubmit": "更新密码"
  ,"auth.changePasswordDone": "密码已更新，其他会话已失效。"
  ,"auth.changePasswordFailed": "修改失败：{message}"
  ,"auth.logoutDone": "已退出登录。"
  ,"auth.sessions": "活动会话"
  ,"auth.sessionCurrent": "当前会话"
  ,"auth.sessionRevoked": "已撤销"
  ,"auth.sessionRevoke": "撤销"
  ,"auth.revokeOthers": "撤销其他会话"
  ,"auth.revokeAll": "全部登出"
  ,"auth.revokeOthersConfirm": "确定撤销除当前设备以外的所有登录会话？"
  ,"auth.revokeOthersDone": "已撤销其他设备会话"
  ,"auth.revokeAllConfirm": "确定撤销全部登录会话（包括当前设备）？"
  ,"auth.sessionExpires": "空闲过期 {time}"
  ,"auth.basicTitle": "HTTP Basic Auth 网关"
  ,"auth.basicDescription": "在登录会话之外为静态页面与 API 增加浏览器级 401 质询；覆盖登录页本身。"
  ,"auth.basicEnabled": "启用 Basic Auth"
  ,"auth.basicUsername": "Basic 用户名"
  ,"auth.basicPassword": "Basic 密码"
  ,"auth.basicPasswordKeep": "留空则保留已保存密码"
  ,"auth.basicSave": "保存网关设置"
  ,"auth.basicSaved": "Basic Auth 设置已保存。"
  ,"auth.basicEnableNote": "启用后，本页后续请求需要浏览器输入 Basic 凭据；可刷新页面触发质询。"
  ,"settings.unifiedTitle": "设置"
  ,"settings.unifiedDescription": "统一设置入口：通用、外观、快捷键、认证与 Basic Auth、Agent 设置、工作区设置、关于与源码许可。"
  ,"settings.section.general": "通用"
  ,"settings.section.appearance": "外观"
  ,"settings.section.shortcuts": "快捷键"
  ,"settings.section.auth": "认证与账号"
  ,"settings.section.basic": "Basic Auth 网关"
  ,"settings.section.agent": "Agent 设置"
  ,"settings.section.workspace": "工作区设置"
  ,"settings.section.about": "关于与源码许可"
  ,"settings.section.capabilities": "能力与不可用说明"
  ,"settings.sendKey": "发送快捷键"
  ,"settings.sendKeyEnter": "Enter 发送 / Shift+Enter 换行"
  ,"settings.sendKeyCtrl": "Ctrl/⌘+Enter 发送 / Enter 换行"
  ,"settings.sendKeyHint": "立即生效，并按浏览器持久化。"
  ,"settings.themeHint": "浅色、深色与跟随系统；选择会持久化并在首屏应用。"
  ,"settings.language": "界面语言"
  ,"settings.languageZh": "简体中文"
  ,"settings.shortcutsTitle": "快捷键"
  ,"settings.shortcutFocus": "聚焦输入框"
  ,"settings.shortcutJump": "打开全局搜索"
  ,"settings.shortcutSidebar": "折叠/展开侧栏"
  ,"settings.aboutVersion": "版本 {version} · 构建 {build}"
  ,"settings.aboutDescription": "Cobble 以 AGPL-3.0 提供；网络部署应按 AGPL 第 13 条提供对应源码。"
  ,"settings.openLegal": "查看使用条款 / 许可 / 第三方声明"
  ,"settings.sourceRepo": "源码获取"
  ,"settings.sourceUnset": "未配置 COBBLE_SOURCE_URL；源码位于本部署仓库及其发布包。"
  ,"settings.legacyAgents": "旧任务/兼容：旧版 AgentProfile（BFF，非核心 Agent 角色）"
  ,"settings.legacyAgentsHint": "旧 BFF AgentProfile 仅供旧任务与报告链路使用，不是当前对话的 4 角色。"
  ,"settings.authDisabled": "认证当前被显式测试开关禁用。"
  ,"roles.title": "Agent 角色"
  ,"roles.description": "Cobble core 的四角色定义：编辑提示词、运行预算与可见性；修改在下一轮 run 生效，运行中的会话不热改。"
  ,"roles.search": "搜索角色名称/键/描述"
  ,"roles.empty": "没有匹配的角色。"
  ,"roles.key": "角色键"
  ,"roles.version": "版本 {version}"
  ,"roles.enabled": "已启用"
  ,"roles.disabled": "已停用"
  ,"roles.defaultBadge": "默认"
  ,"roles.edit": "编辑"
  ,"roles.close": "关闭编辑"
  ,"roles.tab.config": "配置与提示词"
  ,"roles.tab.visibility": "可见性"
  ,"roles.tab.versions": "版本历史"
  ,"roles.name": "名称"
  ,"roles.descriptionField": "描述"
  ,"roles.model": "默认模型配置"
  ,"roles.modelDefault": "跟随全局默认（default）"
  ,"roles.modelFake": "fake（仅测试）"
  ,"roles.runSeconds": "运行时长（秒）"
  ,"roles.maxTurns": "最大轮次"
  ,"roles.systemPrompt": "系统提示词（数据库可编辑部分）"
  ,"roles.promptHint": "固定方法卡、证据优先级、协作协议与研究协议由 runtime 在每次 run 追加，不能由此处覆盖。"
  ,"roles.promptChars": "{count} 字符"
  ,"roles.preview": "预览有效提示词"
  ,"roles.previewTitle": "有效提示词预览（含宿主固定追加段）"
  ,"roles.previewNote": "预览使用示例会话路径；变量替换未实现。"
  ,"roles.save": "保存新版本"
  ,"roles.saveNote": "版本备注（可选）"
  ,"roles.saved": "已保存为版本 {version}。"
  ,"roles.saving": "正在保存…"
  ,"roles.restoreDefault": "恢复内置默认"
  ,"roles.restoreDefaultConfirm": "确认恢复内置默认？当前内容会保存为一个新版本。"
  ,"roles.unsaved": "存在未保存的修改，确定关闭？"
  ,"roles.dirty": "未保存"
  ,"roles.versionHistory": "版本历史"
  ,"roles.versionView": "查看"
  ,"roles.versionDiff": "与当前对比"
  ,"roles.versionLoad": "加载到编辑器"
  ,"roles.versionRestore": "恢复此版本"
  ,"roles.versionNote": "备注：{note}"
  ,"roles.versionSource": "来源：{source}"
  ,"roles.versionCurrent": "当前保存版本"
  ,"roles.versionEditorDiff": "编辑器对比"
  ,"roles.diffTitle": "差异（版本 v{v} → 当前编辑器）"
  ,"roles.diffEmpty": "内容一致。"
  ,"roles.diffCurrentEditor": "当前编辑器"
  ,"roles.visibilityTitle": "角色可见性"
  ,"roles.visibilityHint": "勾选即保存到现有 core 绑定（MCP 服务器/Skill/自定义工具）；内置与 worker 工具矩阵为只读派生结果。"
  ,"roles.visibilityMcp": "MCP 服务器"
  ,"roles.visibilitySkills": "技能"
  ,"roles.visibilityCustom": "自定义工具"
  ,"roles.visibilityBuiltin": "内置与 worker 工具（只读）"
  ,"roles.visibilityEmpty": "没有可配置的项。"
  ,"roles.visibilitySaved": "可见性已保存。"
  ,"roles.visibilityAtLeastOne": "至少保留一个角色。"
  ,"roles.legacyNote": "旧 BFF AgentProfile 不在此处："
  ,"roles.legacyLink": "打开旧任务/兼容的 AgentProfile"
  ,"roles.takeEffect": "修改仅对之后启动的 run 生效。"
  ,"roles.loading": "正在载入角色…"
  ,"roles.notCore": "core Agent API 不可用。"
  ,"roles.noPrompt": "（空提示词，runtime 将使用内置占位提示）"
  ,"roles.enabledField": "启用该角色"
  ,"roles.enabledHint": "停用后不能创建该角色的新会话。"
  ,"roles.versionCreated": "创建于 {time}"
  ,"workspace.title": "工作区"
  ,"workspace.description": "浏览会话工作区与全局工作区；uploads/artifacts 只读。受治理文件 API，不暴露数据库、流量、密钥或其他会话。"
  ,"workspace.scope": "范围"
  ,"workspace.scope.session": "会话：{id}"
  ,"workspace.scope.global": "全局工作区"
  ,"workspace.session": "选择会话"
  ,"workspace.root": "根目录"
  ,"workspace.root.workspace": "workspace（可写）"
  ,"workspace.root.uploads": "uploads（只读）"
  ,"workspace.root.artifacts": "artifacts（只读）"
  ,"workspace.root.global": "全局 workspace（可写）"
  ,"workspace.readonly": "只读"
  ,"workspace.refresh": "刷新"
  ,"workspace.newFolder": "新建目录"
  ,"workspace.newFolderPrompt": "目录名称"
  ,"workspace.upload": "上传文件"
  ,"workspace.uploaded": "已上传 {count} 个文件。"
  ,"workspace.name": "名称"
  ,"workspace.size": "大小"
  ,"workspace.modified": "修改时间"
  ,"workspace.actions": "操作"
  ,"workspace.empty": "此目录为空。"
  ,"workspace.loading": "正在载入目录…"
  ,"workspace.openFolder": "打开"
  ,"workspace.openFile": "预览/编辑"
  ,"workspace.download": "下载"
  ,"workspace.rename": "重命名"
  ,"workspace.renamePrompt": "新名称（仅文件名）"
  ,"workspace.delete": "删除"
  ,"workspace.deleteConfirm": "确认删除 {name}？目录将连同其内容递归删除。"
  ,"workspace.deleteDirConfirm": "确认递归删除目录 {name} 及其全部内容？"
  ,"workspace.saved": "已保存 {path}。"
  ,"workspace.save": "保存"
  ,"workspace.close": "关闭"
  ,"workspace.editorTitle": "编辑 {path}"
  ,"workspace.binary": "二进制文件不支持文本预览，请下载。"
  ,"workspace.truncated": "文件超过 {limit} 字节，仅显示前段内容；保存会覆盖整个文件，请下载原始文件后再编辑。"
  ,"workspace.largeWrite": "内容超过写入上限。"
  ,"workspace.rootReadonly": "当前根为只读视图。"
  ,"workspace.symlinkBlocked": "符号链接不跟随。"
  ,"workspace.unsaved": "存在未保存修改，确定关闭？"
  ,"workspace.nameInvalid": "名称不能包含 / 或 \\，也不能是 . / .."
  ,"workspace.sessionRequired": "请选择会话，或切换到全局工作区。"
  ,"workspace.parent": "上级目录"
  ,"workspace.path": "当前路径"
  ,"workspace.noSessions": "还没有会话。"
  ,"workspace.error": "工作区操作失败。"
  ,"workspace.fileDownload": "下载"
  ,"library.title": "题库 / 取题"
  ,"library.description": "core 权威的题目材料库：导入题面与附件、搜索/删除、材料预览；Composer 可选择题目将题面加入草稿并排队附件（不自动发送）。"
  ,"library.search": "搜索题目/分类/来源/标签"
  ,"library.importTitle": "导入题目材料"
  ,"library.formTitle": "标题"
  ,"library.formDescription": "题面描述"
  ,"library.formSource": "来源"
  ,"library.formCategory": "分类"
  ,"library.formFlagFormat": "Flag 格式"
  ,"library.formTags": "标签（逗号分隔）"
  ,"library.formFiles": "附件（最多 32 个，总大小 ≤ 64MiB）"
  ,"library.import": "导入到题库"
  ,"library.importing": "正在导入…"
  ,"library.imported": "已导入 {title}（{files} 个附件）。"
  ,"library.importJson": "导入题包 JSON（title/description/files[].filename + content_base64）"
  ,"library.importJsonHint": "实测用于本地题目包；不支持可执行书签抓取。"
  ,"library.titleRequired": "请填写标题。"
  ,"library.listTitle": "题库"
  ,"library.count": "{count} 道题目"
  ,"library.empty": "题库为空。导入一道本地题目开始。"
  ,"library.noMatch": "没有匹配的题目。"
  ,"library.materials": "材料"
  ,"library.filePreview": "预览"
  ,"library.fileDownload": "下载"
  ,"library.delete": "删除"
  ,"library.deleteConfirm": "确认删除题目“{title}”及其材料？"
  ,"library.deleted": "已删除 {title}。"
  ,"library.addToDraft": "加入对话草稿"
  ,"library.attached": "已把题面加入草稿，并排队 {files} 个附件（不会自动发送）。"
  ,"library.draftNoSession": "草稿会先保留题面与附件选择；创建会话后自动进入 uploads。"
  ,"library.relation": "题库=材料与草稿来源；题目页=比赛题/flag/提交账本（单一来源，不双写）。"
  ,"library.bookmarkBoundary": "浏览器书签/CTFd 抓取未在本阶段实现（阶段 5 边界）；请使用本地题面粘贴或题包 JSON 导入。"
  ,"library.attachSession": "目标会话（可选）"
  ,"library.draftHint": "加入草稿"
  ,"library.detail": "题目详情"
  ,"library.close": "关闭"
  ,"library.filesCount": "附件 {count}"
  ,"agent.composer.library": "题库"
  ,"agent.composer.libraryTitle": "从题库选择题面"
  ,"agent.composer.libraryEmpty": "题库为空，请先到题库/取题导入。"
  ,"agent.composer.librarySearch": "搜索题目"
  ,"agent.composer.libraryPicked": "已加入题面“{title}”，排队 {files} 个附件。"
  ,"agent.composer.libraryPick": "加入草稿"
  ,"agent.composer.draftRestored": "已恢复上次未发送的草稿。"
  ,"agent.composer.filesQueuedPending": "附件将在创建会话后上传。"
  ,"agent.composer.interruptSend": "打断当前回复并发送"
  ,"tools.tab.agent": "Agent 工具"
  ,"tools.tab.legacy": "旧任务工具（兼容）"
  ,"tools.mergeHint": "Agent 工具由 Cobble core ToolBroker 权威管理；旧任务工具（BFF ToolBroker）仅为旧任务/报告兼容保留，二者不双写。"
  ,"tools.legacyTitle": "旧任务/兼容"
  ,"tools.legacyHint": "以下为旧 BFF 工具定义与 MCP 评审/执行（兼容保留）；新对话不经过此链路。"
  ,"tools.legacyMcpDeprecated": "旧 BFF MCP API 已标记 deprecated；迁移使用 control-plane 的 legacy_mcp_migrate 命令。"
  ,"models.twoStacks.title": "两套模型配置"
  ,"models.twoStacks.description": "本页管理旧任务/模型解析的 BFF ModelProfile；原生 Agent 对话使用 core 的 COBBLE_MODEL_* 环境或 Agent profile（/api/v1/agent/models）。阶段 5 才做自动桥接，本阶段不伪造 Agent 模型配置入口。"
  ,"legacyAgents.title": "旧版 AgentProfile（旧任务/兼容）"
  ,"legacyAgents.description": "以下为 BFF AgentProfile，仅旧任务/报告链路使用；新对话的 4 角色编辑在 Agent 角色页。"
  ,"legacyAgents.openCore": "前往 Agent 角色编辑器"
  ,"auth.rateLimited": "登录失败次数过多，请稍后再试。"
  ,"auth.alreadyInitialized": "系统已完成初始化，请直接登录。"
  ,"auth.badRequest": "请求未通过校验，请检查输入。"
  ,"auth.tooManyAttempts": "请稍候重试。"
  ,"roles.hidden": "已隐藏"
  ,"roles.versionLoaded": "已加载版本 v{version} 到编辑器（尚未保存）。"
  ,"agent.composer.libraryChip": "题库：{title}（{count} 个附件）"
  ,"common.saving": "保存中…"
  ,"common.refresh": "刷新"
  ,"models.field.effort": "思考强度"
  ,"modelsCore.title": "模型与 LLM"
  ,"modelsCore.description": "由 Cobble core 统一管理 Agent 模型配置、健康、故障转移与用量。"
  ,"modelsCore.authorityNote": "本页读写 core 的 Agent 模型 profile；Agent 对话、角色默认、派发、研究、旁路提问与评测共用同一解析。旧 BFF ModelProfile 仅用于旧任务/报告，见页面底部兼容分区。"
  ,"modelsCore.newProfile": "新建 Agent 模型配置"
  ,"modelsCore.idPlaceholder": "留空自动生成"
  ,"modelsCore.field.id": "配置 ID"
  ,"modelsCore.field.secretRef": "凭据引用（env:/secret:）"
  ,"modelsCore.field.timeoutMs": "请求超时（毫秒）"
  ,"modelsCore.field.retryInterval": "重试间隔（毫秒）"
  ,"modelsCore.field.priority": "池优先级（越小越优先）"
  ,"modelsCore.field.sessionHeader": "会话粘性 Header"
  ,"modelsCore.field.enabled": "启用"
  ,"modelsCore.field.pool": "参与故障转移池"
  ,"modelsCore.field.cache": "启用前缀缓存配置"
  ,"modelsCore.field.ratePerSec": "每秒限速"
  ,"modelsCore.modelDefault": "模型默认"
  ,"modelsCore.poolHint": "优先级 {priority} · 健康 {state}"
  ,"modelsCore.unknown": "未知"
  ,"modelsCore.selectHint": "从左侧选择配置或新建。"
  ,"modelsCore.openRoles": "查看角色默认模型"
  ,"modelsCore.test": "测试连接"
  ,"modelsCore.testOk": "连接成功 · 回复：{reply} · 延迟 {latency}ms"
  ,"modelsCore.testFail": "连接失败：{reason}"
  ,"modelsCore.setDefault": "设为全局默认"
  ,"modelsCore.defaultSet": "已设为全局默认模型。"
  ,"modelsCore.delete": "删除配置"
  ,"modelsCore.deleteConfirm": "确定删除该模型配置？被角色或会话引用、或被列为默认时会被拒绝。"
  ,"modelsCore.deleted": "配置已删除。"
  ,"modelsCore.probeEffort": "探测思考强度"
  ,"modelsCore.verifiedEfforts": "已验证强度：{list}"
  ,"modelsCore.unverifiedEffort": "尚未验证的强度不会被发送给模型"
  ,"modelsCore.resetHealth": "重置健康"
  ,"modelsCore.healthReset": "健康状态已重置。"
  ,"modelsCore.healthLine": "健康：{state} · 连续失败 {failures} · 冷却到 {cooldown}"
  ,"modelsCore.roleBinding": "角色默认模型绑定"
  ,"modelsCore.roleBindingHint": "会话覆盖 > 角色默认 > 全局默认 > 环境默认；子会话继承父会话有效模型。"
  ,"modelsCore.role": "角色/来源"
  ,"modelsCore.roleModel": "模型配置"
  ,"modelsCore.usage": "模型用量与转移"
  ,"modelsCore.noUsage": "暂无模型调用记录。"
  ,"modelsCore.profile": "模型配置"
  ,"modelsCore.calls": "调用"
  ,"modelsCore.failures": "失败"
  ,"modelsCore.transfers": "故障转移"
  ,"modelsCore.tokens": "Token"
  ,"modelsCore.cacheTokens": "缓存读/写"
  ,"modelsCore.usageDetail": "最近调用明细"
  ,"modelsCore.time": "时间"
  ,"modelsCore.status": "状态"
  ,"modelsCore.errorClass": "错误分类"
  ,"modelsCore.transferredFrom": "转移自"
  ,"modelsCore.latency": "耗时"
  ,"modelsCore.legacyTitle": "旧 BFF ModelProfile（旧任务/报告兼容）"
  ,"modelsCore.legacyNote": "以下为旧任务/报告者读取的 BFF ModelProfile，不再作为新 Agent/Models 配置权威，写 API 已标 deprecated。请使用一次性幂等迁移命令导入 core："
  ,"modelsCore.legacyAgentsReadonly": "旧 BFF AgentProfile 写 API 已移除，本页仅只读展示旧任务/报告兼容数据；新对话使用 core 的原生角色。"
  ,"agent.session.deleteConfirm": "确定删除会话「{title}」？将清理该会话及子会话的工作区/上传/产物/研究记忆，且不可恢复。"
  ,"agent.session.pin": "置顶会话"
  ,"agent.session.unpin": "取消置顶"
  ,"agent.session.delete": "删除会话"
  ,"agent.session.pinned": "已置顶"
  ,"agent.archive.title": "会话归档"
  ,"agent.archive.create": "创建归档"
  ,"agent.archive.creating": "归档中…"
  ,"agent.archive.created": "已创建归档 {id}（{count} 个文件）。"
  ,"agent.archive.deleteConfirm": "确定删除该归档文件？"
  ,"agent.archive.empty": "暂无归档。达到阈值/超时会自动归档，也可手动创建。"
  ,"agent.btw.open": "旁路提问"
  ,"agent.btw.title": "审批旁路问答 /btw"
  ,"agent.btw.resize": "拖动调整宽度"
  ,"agent.btw.clear": "清空"
  ,"agent.btw.clearConfirm": "确定清空该会话的旁路问答历史？"
  ,"agent.btw.close": "关闭"
  ,"agent.btw.note": "独立无工具模型调用；不写主会话转录/研究记忆、不占主轮预算。最多保留最近 20 条作为上下文。"
  ,"agent.btw.empty": "还没有旁路问答。可以基于审批快照或当前轮摘要提问。"
  ,"agent.btw.cancel": "取消"
  ,"agent.btw.thinking": "思考中…"
  ,"agent.btw.placeholder": "输入问题（Enter 发送，Shift+Enter 换行）"
  ,"agent.btw.ask": "提问"
  ,"roles.variablesHint": "可用变量（点击插入）。Now 在同一会话内固定以保持前缀字节稳定；NowTurn 每轮刷新。固定方法卡/证据优先级/协作与研究协议由 runtime 自动追加，不可覆盖。"
  ,"roles.vars.Now": "会话首轮固定时间"
  ,"roles.vars.NowTurn": "每轮实时时间"
  ,"roles.vars.AgentKey": "当前角色 key"
  ,"roles.vars.Workspace": "会话工作区路径"
  ,"library.exportJson": "导出 JSON"
  ,"library.ctfdTitle": "从 CTFd 安全拉取"
  ,"library.ctfdHint": "通过 core 的 CTFd API 拉取题面与附件（遵循统一 SSRF/网络白名单与大小限制；Token/Cookie 只写且不落日志）。仅用于你有权访问的比赛题目。"
  ,"library.ctfdBaseUrl": "CTFd 基础 URL"
  ,"library.ctfdChallengeId": "题目 ID"
  ,"library.ctfdToken": "CTFd API Token（可选，只写）"
  ,"library.ctfdCookie": "CTFd 登录 Cookie（可选，只写）"
  ,"library.ctfdImport": "拉取并导入"
  ,"library.ctfdRequired": "请填写 CTFd 基础 URL 和题目 ID。"
  ,"agent.composer.send": "发送"

  // Phase 6 UI parity: unified Agent status dictionary (execution/outcome/verification/end reason).
  ,"agent.state.running": "执行中"
  ,"agent.state.chat_only": "仅文字问答"
  ,"agent.state.blocked": "等待条件"
  ,"agent.state.budget_exhausted": "预算用尽"
  ,"agent.state.stalled": "进展停滞"
  ,"agent.state.completed": "运行结束"
  ,"agent.state.cancelled": "已取消"
  ,"agent.state.interrupted": "已中断"
  ,"agent.state.timed_out": "已超时"
  ,"agent.state.failed": "执行失败"
  ,"agent.state.idle": "待命"
  ,"agent.state.stopped": "已停止"
  ,"agent.state.timeout": "已超时"
  ,"agent.state.max_turns": "达到步数上限"
  ,"agent.state.unknown": "状态未知"
  ,"agent.outcomeState.verified": "已验证 · Agent 报告"
  ,"agent.outcomeState.partial": "部分进展"
  ,"agent.outcomeState.blocked": "目标受阻"
  ,"agent.outcomeState.unverified": "目标待验证"
  ,"agent.outcomeState.unknown": "目标待验证"
  ,"agent.verificationLevel.inference": "推断"
  ,"agent.verificationLevel.observed": "实际观察"
  ,"agent.verificationLevel.reproduced": "隔离实验复现"
  ,"agent.verificationLevel.accepted": "平台接受"
  ,"agent.verificationLevel.unknown": "未分级"
  ,"agent.endReason.completed": "正常结束"
  ,"agent.endReason.incomplete_stream": "响应流中断"
  ,"agent.endReason.service_restart": "服务重启中断"
  ,"agent.endReason.server_restart": "服务重启中断"
  ,"agent.endReason.cancelled": "已取消"
  ,"agent.endReason.cancelled_by_operator": "已取消（操作员）"
  ,"agent.endReason.timeout": "达到时间上限"
  ,"agent.endReason.timed_out": "达到时间上限"
  ,"agent.endReason.max_turns": "达到步数上限"
  ,"agent.endReason.model_error": "模型请求失败"
  ,"agent.endReason.runner_error": "运行异常"
  ,"agent.endReason.aborted_streaming": "流式响应被中止"
  ,"agent.endReason.aborted_tools": "工具执行被中止"
  ,"agent.endReason.blocking_limit": "上下文达到上限"
  ,"agent.endReason.prompt_too_long": "上下文过长"
  ,"agent.endReason.image_error": "图片处理失败"
  ,"agent.endReason.stop_hook_prevented": "结束检查未通过"
  ,"agent.endReason.hook_stopped": "执行被检查规则停止"
  ,"agent.endReason.research_memory_unavailable": "研究记录暂不可读"
  ,"agent.endReason.budget_exhausted": "研究预算用尽"
  ,"agent.endReason.blocked": "等待外部条件"
  ,"agent.endReason.stalled": "连续检查没有新增证据"
  ,"agent.endReason.chat_only": "仅文字问答"
  ,"agent.endReason.research_checkpoint_failed": "研究检查点保存失败"
  ,"agent.endReason.research_incomplete": "研究尚未完成"
  ,"agent.endReason.max_duration": "达到时长上限"
  ,"agent.endReason.deadline": "达到时长上限"
  ,"agent.endReason.unknown": "未知原因"
  ,"agent.research.status.active": "研究进行中"
  ,"agent.research.status.completed": "研究完成"
  ,"agent.research.status.blocked": "研究受阻"
  ,"agent.research.status.stalled": "研究停滞"
  ,"agent.research.status.unknown": "研究状态未知"
  ,"agent.risk.high": "高"
  ,"agent.risk.medium": "中"
  ,"agent.risk.low": "低"
  // Phase 6 UI parity: activity / event labels.
  ,"agent.event.messageUser": "用户消息"
  ,"agent.event.runStarted": "开始运行"
  ,"agent.event.runFinished": "运行结束"
  ,"agent.event.runInterrupted": "运行被中断"
  ,"agent.event.assistantText": "生成回复"
  ,"agent.event.assistantThinking": "推理中"
  ,"agent.event.toolRequested": "请求工具"
  ,"agent.event.toolStarted": "工具开始执行"
  ,"agent.event.toolResult": "工具结果"
  ,"agent.event.toolProgress": "工具进度"
  ,"agent.event.approvalRequested": "等待审批"
  ,"agent.event.approvalResolved": "审批已处理"
  ,"agent.event.delegationCreated": "派发子任务"
  ,"agent.event.delegationUpdated": "子任务更新"
  ,"agent.event.researchState": "研究状态更新"
  ,"agent.event.researchRecorded": "研究记录"
  ,"agent.event.researchExperiment": "隔离实验"
  ,"agent.event.researchContinuation": "研究续研"
  ,"agent.event.outcomeUpdated": "目标报告更新"
  ,"agent.event.archiveCreated": "本轮已留档"
  ,"agent.event.archiveFailed": "留档失败"
  ,"agent.event.modelFallback": "模型回退"
  ,"agent.event.modelAttemptFailed": "模型请求失败"
  ,"agent.event.promptTemplateError": "提示词模板错误"
  ,"agent.event.sessionUpdated": "会话更新"
  ,"agent.event.skillLoaded": "技能加载"
  ,"agent.event.browserAction": "浏览器动作"
  ,"agent.event.mcpDiscovered": "MCP 发现"
  ,"agent.event.ptyOpened": "PTY 打开"
  ,"agent.event.ptyClosed": "PTY 关闭"
  ,"agent.event.other": "事件"
  // Phase 6 UI parity: chat workspace labels.
  ,"agent.mission.draftLabel": "DRAFT"
  ,"agent.overview.execution": "执行"
  ,"agent.overview.elapsed": "本轮耗时"
  ,"agent.overview.totalTokens": "累计 Token"
  ,"agent.overview.totalTokensTitle": "包含所有子会话；按接口报告的用量累计"
  ,"agent.overview.cacheTitle": "缓存读取单独展示；不展示缓存写入"
  ,"agent.overview.calls": "调用"
  ,"agent.overview.callsTitle": "本轮与子任务共享的逻辑模型请求预算；底层网络重试另计"
  ,"agent.overview.activeChildren": "{count} 个子任务执行中"
  ,"agent.overview.latestActivity": "最近动态"
  ,"agent.overview.latestActivityAria": "最近动态：{text}"
  ,"agent.overview.noActivity": "尚无运行动态"
  ,"agent.transcript.result": "RESULT / 结果"
  ,"agent.transcript.round": "第 {round} 轮"
  ,"agent.transcript.roundAria": "第 {round} 轮开始"
  ,"agent.transcript.step": "执行步骤"
  ,"agent.transcript.containsReasoning": "含推理"
  ,"agent.transcript.sectionThinking": "【推理】"
  ,"agent.transcript.sectionExplain": "【说明】"
  ,"agent.transcript.toolCommand": "【命令】"
  ,"agent.transcript.toolOutputLabel": "【输出】"
  ,"agent.transcript.toolErrorLabel": "执行错误"
  ,"agent.transcript.toolStatusAria": "工具 {name}：{status}"
  ,"agent.transcript.loadOlder": "加载更早记录"
  ,"agent.transcript.loadingOlder": "正在加载更早记录…"
  ,"agent.transcript.olderHint": "还有 {count} 条更早记录"
  ,"agent.transcript.allLoaded": "已加载全部 {count} 条记录"
  ,"agent.transcript.promptTemplateError": "提示词模板渲染失败，已回退默认角色提示词"
  ,"agent.transcript.modelFallback": "模型失败，已切换到备用配置：{from} → {to}"
  ,"agent.transcript.modelAttemptFailed": "模型请求失败（第 {attempt} 次）：{reason}"
  ,"agent.session.backToChat": "返回对话"
  ,"agent.session.updatedAt": "更新于 {time}"
  ,"agent.session.openAria": "打开会话 {title}"
  ,"agent.session.listAria": "会话列表"
  ,"agent.session.searchLabel": "搜索会话标题、角色或模型"
  ,"agent.composer.placeholderCtrl": "输入消息，Ctrl+Enter 发送，Enter 换行"
  ,"agent.composer.stopAria": "仅停止当前回复"
  ,"agent.composer.dragHint": "松开鼠标即可添加附件"
  ,"agent.composer.dropActive": "拖拽文件到此处上传"
  ,"agent.files.openWorkspace": "打开会话工作区"
  ,"agent.files.loading": "正在读取会话文件…"
  ,"agent.files.previewEmpty": "选择左侧文件以预览。"
  ,"agent.files.listAria": "会话文件列表"
  ,"agent.approval.readonly": "历史记录 · 只读"
  ,"agent.approval.cancelled": "已取消"
  ,"agent.approval.details": "审批详情"
  ,"agent.approval.context": "审批上下文"
  ,"agent.approval.review": "审查状态"
  ,"agent.approval.reviewJudge": "模型审查"
  ,"agent.approval.reviewSource": "判定来源"
  ,"agent.approval.reviewPolicy": "策略"
  ,"agent.approval.reviewReason": "判定理由"
  ,"agent.approval.modelInputMissing": "此记录未保存模型审查输入快照。"
  ,"agent.approval.audit": "审计片段"
  ,"agent.approval.auditMissing": "此记录未保存审计片段。"
  ,"agent.approval.execution": "执行结果"
  ,"agent.approval.executionPending": "尚未执行或等待审批。"
  ,"agent.approval.executionNone": "未关联到工具执行记录。"
  ,"agent.approval.fingerprint": "指纹"
  ,"agent.approval.inputSha": "参数 SHA-256"
  ,"agent.approval.expiresAt": "审批有效期至"
  ,"agent.approval.expiredHint": "审批已超时，无法再操作。"
  ,"agent.approval.noId": "缺少审批 ID，无法操作。"
  ,"agent.rail.runningCount": "{count} 执行中"
  ,"agent.rail.recordedCount": "{count} 已记录"
  ,"agent.rail.openNewTab": "查看完整子会话 ↗"
  ,"agent.rail.activities": "最近动态"
  ,"agent.rail.noActivity": "已分派，等待 Worker 回传第一条动态。"
  ,"agent.rail.detailsAria": "子任务 {role} 详情"
  ,"agent.btw.snapshot": "审批快照"
  ,"agent.btw.snapshotNone": "无审批快照，基于当前轮摘要作答。"
  ,"agent.btw.contextSnap": "上下文快照：{summary}"
  ,"agent.btw.loadOlder": "加载更早的旁路问答"
  ,"agent.btw.olderHint": "还有 {count} 条更早问答"
  ,"agent.btw.independent": "独立问答 · 无工具执行"
  ,"agent.btw.emptyAnswer": "（无回答）"
  ,"agent.btw.loading": "正在读取旁路问答…"
  ,"agent.btw.maxLengthHint": "最多 4000 字（{count}/4000）"
  ,"agent.btw.listAria": "旁路问答历史"
  ,"agent.btw.status.queued": "排队中"
  ,"agent.btw.status.running": "回答中"
  ,"agent.btw.status.completed": "已完成"
  ,"agent.btw.status.cancelled": "已停止"
  ,"agent.btw.status.timeout": "已超时"
  ,"agent.btw.status.failed": "失败"
  ,"agent.archive.transcriptCreated": "本轮已留档：{filename}"
  ,"agent.archive.transcriptFailed": "本轮留档失败：{error}"
  ,"agent.archive.deleteAria": "删除归档 {filename}"
  ,"agent.archive.restoreAria": "恢复归档 {filename} 为新会话"
  ,"agent.archive.restored": "已从归档恢复为新会话 {id}（消息 {messages} 条、文件 {files} 个）。"
  ,"auth.showPassword": "显示密码"
  ,"auth.hidePassword": "隐藏密码"
  ,"auth.termsDialogAria": "使用条款全文"
  ,"workspace.renameAria": "重命名 {name}"
  ,"workspace.deleteAria": "删除 {name}"
  ,"workspace.downloadAria": "下载 {name}"
  ,"workspace.tableAria": "工作区文件列表"
  ,"workspace.renameDialogAria": "重命名文件或目录"
  ,"workspace.deleteDialogAria": "确认删除"
  ,"library.listAria": "题库列表"
  ,"library.previewDialogAria": "预览题目文件 {name}"
  ,"library.deleteDialogAria": "确认删除题目"
  ,"library.deleteAria": "删除题目 {title}"
  ,"library.cardSelectAria": "查看题目 {title}"
  ,"admin.usage.col.completed": "完成"
  ,"admin.usage.col.failed": "失败"
  ,"admin.usage.col.denied": "拒绝"
  ,"admin.skills.newNameAria": "新技能名"
  ,"admin.skills.renameAria": "重命名技能"
  ,"admin.skills.listAria": "技能列表"
  ,"admin.mcp.listAria": "MCP 服务器列表"
  ,"admin.tools.catalogAria": "工具目录"
  ,"enum.unhealthy": "不健康"
  ,"shell.skipToContent": "跳到主要内容"
  ,"shell.sidebarCollapsed": "侧边栏已折叠"
  ,"shell.sidebarExpanded": "侧边栏已展开"
  ,"dialog.newConversationAria": "新建对话"
  ,"agent.overview.outcomeShort": "目标"
  ,"agent.outcome.verificationLevel": "验证等级"
  ,"agent.outcome.verificationRecord": "验证记录"
  ,"agent.transcript.logAria": "执行轨迹"
  ,"agent.rail.activityNote": "后端 children 接口仅提供最近一条事件类型；完整动态请打开子会话。"
  ,"agent.session.noMatch": "没有匹配的会话"
  ,"agent.session.noMatchDetail": "调整搜索关键词，或选择其他会话。"
} as const;

export type MessageKey = keyof typeof zh;
