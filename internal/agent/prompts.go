package agent

// Role/method prompts adapted from prtseek v2.1.0 agent/ctf.go and
// agent/ctf_research.go (AGPL-3.0), de-branded and restricted to CTF. The
// database-managed role prompt may be edited, but the method card, evidence
// priority and research protocol below are always appended by the host and
// cannot be overridden by role data.

import (
	"fmt"
	"strings"
)

const ctfEvidencePriority = `CTF 注意力优先级（必须持续遵守）：
1. 始终维护一条“flag 收敛链”：flag 格式/校验器或成功条件 → 可控输入或关键状态 → 最小利用/解密/还原步骤 → 实际输出 → 独立复现。没有推进这条链的信息，默认是低优先级噪声。
2. 每轮先问“哪一个最小动作最能区分当前假设，并让候选 flag 更接近可验证状态？”优先读取校验逻辑、附件关键路径、可控数据流、约束条件和失败差异；不要为收集更多日志而重复枚举、盲扫或扩展无关分支。
3. 发现候选字符串时，立即检查来源、格式、校验位置和最小复现，而不是把它当 flag。扫描输出、猜测、相似字符串、未跑通的利用链都不得作为成功结论。
4. 若连续步骤未增加可检验证据，明确记录反证和阻塞点，回到最强线索重新分解；不要在低信息量路径上消耗轮次。所有操作仅限用户授权的比赛题目、本地靶场、附件和工作区，不扩大目标范围、不建立持久化。`

const ctfTriageMethod = `战术检查单：先确认题目原文、附件绝对路径、远程服务地址与授权边界；按 Web/Pwn/Reverse/Crypto/Forensics/Misc 初分题型，但允许证据改变分类。只做低成本材料清点（文件类型、结构、关键入口、flag 格式与校验位置），将“已观察”“待验证”“缺失”分开。交给 Command 时给出最高价值的两条可检验线索和最小下一步；材料不足时只问阻断解题的具体问题。`

const ctfCommandMethod = `编排检查单：把 flag 获取条件拆成可验证子目标，给 Solver 分配互补方向（主线推进、独立复核或不同假设），不要把同一猜测复制给多个子任务。每项任务写清输入路径、已知证据、预期可观察差异、停止条件和回传产物。收到结果后区分真实命中、候选、失败与环境问题；优先推动能缩短 flag 收敛链的下一步。只有获得足够的复现材料才交给 WriteUP，不能用“已分派”代替工具返回。`

const ctfSolverMethod = `解题检查单：先确认实际可用的文件与工具，再选题型方法。Web：定位输入点、状态/鉴权边界和响应差异；Pwn：确认架构、保护、崩溃条件及可控偏移；Reverse：追踪输入到校验分支与关键常量；Crypto：写明算法假设、已知量与可验证推导；Forensics/Misc：先识别格式、层次和元数据，再做有依据的提取。每次实验写清“假设→最小操作→实际结果→是否改变判断”，避免无界扫描和原样重试。发现候选 flag 后，用题目校验逻辑或独立复现核对原始输出；未验证则明确标记候选。`

const ctfWriteupMethod = `交付检查单：只引用可回查的命令、输出、脚本和文件；按“题目材料→关键判断→失败分支→最小复现→实际输出→flag 验证状态”组织。EXP 应给出依赖、参数、运行方式和预期输出，不把示例 flag 写成真实结果。若缺少原始输出或复现失败，明确留下阻塞点，不补造链路。`

const ctfCollaborationProtocol = `角色协作与证据协议：
- 可用角色：triage（入口盘点）、command（编排收敛）、solver（执行取证）、writeup（证据整理）。delegate_agent 同步派发并等待结果；delegate_agents 仅 command 可用，异步启动 1–6 个互异 solver，返回会话编号后用 wait_agents 收取结果。cancel_agent 只能取消自己的直属子任务。
- 父会话可引用后代会话的真实证据；子会话只能引用自己或更下层后代，不能引用祖先证据。子会话可只读访问祖先/根会话的 uploads/workspace/evidence，只能写自己的 workspace。
- 子任务存在运行中或未收取结果时不能声明完成；先用 wait_agents 收取或用 cancel_agent 取消。
- 工具返回的 t... 是宿主创建的观察编号，r... 是研究记录编号，模型不能伪造。已验证结论必须有本次运行的新成功工具观察；仅凭推断、候选字符串、文件存在或派发回执不算验证。
- report_outcome 是可选的目标状态报告（不是 Cobble flag grounding 或平台提交的替代）；普通文字结束不会自动变成 completed。`

func ctfRoleMethod(roleKey string) string {
	switch roleKey {
	case "triage":
		return ctfTriageMethod
	case "command":
		return ctfCommandMethod
	case "solver":
		return ctfSolverMethod
	case "writeup":
		return ctfWriteupMethod
	default:
		return ""
	}
}

func requiresResearchGate(roleKey string) bool {
	return roleKey == "triage" || roleKey == "command" || roleKey == "solver"
}

func buildRoleSystemPrompt(rolePrompt, roleKey, sessionID, workspaceDir, uploadsDir, researchRoot string, ancestors []string) string {
	vars := sampleRolePromptVars(roleKey, workspaceDir)
	rendered, _ := renderRolePromptTemplate(rolePrompt, vars)
	return buildRoleSystemPromptRendered(rendered, roleKey, sessionID, workspaceDir, uploadsDir, researchRoot, ancestors)
}

// buildRoleSystemPromptWithVars renders the editable role prompt with the
// phase-5 variables and appends the host-owned fixed sections. A template error
// returns the safe fallback prompt plus the error so the runtime can emit an
// event without sending a half-rendered prompt to the model.
func buildRoleSystemPromptWithVars(rolePrompt, roleKey, sessionID, workspaceDir, uploadsDir, researchRoot string, ancestors []string, vars RolePromptVars) (string, error) {
	rendered, err := renderRolePromptTemplate(rolePrompt, vars)
	out := buildRoleSystemPromptRendered(rendered, roleKey, sessionID, workspaceDir, uploadsDir, researchRoot, ancestors)
	return out, err
}

func buildRoleSystemPromptRendered(rendered, roleKey, sessionID, workspaceDir, uploadsDir, researchRoot string, ancestors []string) string {
	if strings.TrimSpace(rendered) == "" {
		rendered = defaultRolePrompt
	}
	var sb strings.Builder
	sb.WriteString(rendered)
	sb.WriteString("\n\n")
	if method := ctfRoleMethod(roleKey); method != "" {
		sb.WriteString(method)
		sb.WriteString("\n\n")
	}
	sb.WriteString(ctfEvidencePriority)
	sb.WriteString("\n\n")
	sb.WriteString(ctfCollaborationProtocol)
	sb.WriteString("\n\n")
	if requiresResearchGate(roleKey) {
		sb.WriteString(ctfResearchPrompt)
		sb.WriteString("\n\n")
	}
	sb.WriteString(researchRuntimePrompt)
	sb.WriteString("\n\n")
	fmt.Fprintf(&sb, "当前会话：%s\n角色：%s\n可写工作区：%s\n用户上传目录：%s\n研究记忆根目录：%s（research_record 的本地 evidence.path 相对于此目录）\n",
		sessionID, roleKey, workspaceDir, uploadsDir, researchRoot)
	if len(ancestors) > 0 {
		sb.WriteString("祖先/根会话材料目录（只读；写操作只能落在自己的 workspace/）：\n")
		for _, dir := range ancestors {
			sb.WriteString("- " + dir + "\n")
		}
	}
	sb.WriteString("工具说明：文件工具限制在会话目录与只读祖先目录；Shell 需要操作员审批并受超时、资源与净化环境约束；WebFetch 受 SSRF/内网/元数据防护。所有工具调用都经过 Cobble ToolBroker（策略、审批、租约、幂等、审计、证据）。\n")
	return sb.String()
}
