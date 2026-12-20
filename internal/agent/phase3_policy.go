package agent

// Phase 3 policy/approval engine. Static script-snapshot and risk/approval concepts are adapted (rewritten) from prtseek v2.1.0 guard/intercept (AGPL-3.0); see docs/licensing/provenance.md.

// Phase 3 policy/approval engine. The ToolBroker policy hook is extended with:
// built-in risk classification for every new tool, role visibility, DB-backed
// allow/deny/ask rules (priority order), an optional independent LLM judge, and
// approval details that include a best-effort static script snapshot.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
)

type policyDecision struct {
	Policy   string
	Risk     string
	Rule     string
	Approval bool
	Deny     string
	Timeout  time.Duration
	Source   string
	Judge    string
}

type toolRisk struct {
	Known       bool
	Level       string // low | medium | high
	Action      string // allow | ask | deny
	Reason      string
	ReadOnly    bool
	Execution   bool
	Description string
}

// workerReadOnlyTools are the analysis-only worker tools visible to all four
// roles without extra binding. Tools that extract/write/execute are limited to
// command/solver (see workerExecutionTools).
var workerReadOnlyTools = map[string]bool{
	"file": true, "strings": true, "xxd": true, "readelf": true, "objdump": true,
	"rabin2": true, "radare2": true, "tshark": true, "capinfos": true, "scapy": true,
	"exiftool": true, "zbar": true, "python_crypto": true, "log_analysis": true,
}

var workerExecutionTools = map[string]bool{
	"unzip": true, "tar": true, "seven_zip": true, "binwalk": true, "upx": true,
	"curl": true, "ghidra": true, "python_script": true,
}

var deviceReadOnlyTools = map[string]bool{
	"device_info": true, "frida_preflight": true, "frida_ps": true, "frida_session": true, "reverse_jadx_class": true,
}

var deviceWriteTools = map[string]bool{
	"device_install": true, "frida_start": true, "frida_spawn": true, "frida_spawn_template": true,
	"frida_attach": true, "frida_stop": true, "frida_java_smoke": true,
}

func isDeviceTool(name string) bool {
	return deviceReadOnlyTools[name] || deviceWriteTools[name]
}

// classifyTool computes the built-in risk and default action for one call.
func (b *ToolBroker) classifyTool(call ToolCall) toolRisk {
	name := call.ToolName
	switch name {
	case "Read", "LS", "Glob", "Grep", "WebFetch", "research_record", "research_recall", "research_experiment",
		"research_status", "report_outcome", "delegate_agent", "delegate_agents", "wait_agents", "cancel_agent",
		"traffic_search", "traffic_get", "traffic_blob", "web_search", "Skill", "tool_search", "mcp_discover",
		"shell_read", "shell_list", "shell_close", platformAcceptanceTool:
		return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
	case "browser":
		var in struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(call.Input, &in)
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "click", "type", "press", "eval":
			return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "browser " + in.Action + " action"}
		default:
			return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
		}
	case "Write", "Edit", "MultiEdit":
		return toolRisk{Known: true, Level: "low", Action: "allow", Reason: "workspace write"}
	case "Shell":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "arbitrary shell command"}
	case "shell_open":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "interactive shell session"}
	case "shell_send":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "input to an interactive shell"}
	}
	if workerReadOnlyTools[name] || workerExecutionTools[name] {
		return b.classifyWorkerTool(name, call.Input)
	}
	if isDeviceTool(name) {
		if deviceReadOnlyTools[name] {
			return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
		}
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "device/frida write operation"}
	}
	if strings.HasPrefix(name, "custom__") {
		return b.classifyCustomTool(call)
	}
	if strings.HasPrefix(name, "mcp__") {
		return b.classifyMCPTool(call)
	}
	return toolRisk{}
}

// classifyWorkerTool applies action-dependent risk to the 22 worker tools.
func (b *ToolBroker) classifyWorkerTool(name string, input json.RawMessage) toolRisk {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(key string) string {
		v, _ := in[key].(string)
		return strings.ToLower(strings.TrimSpace(v))
	}
	switch name {
	case "unzip", "tar", "seven_zip":
		if str("action") == "extract" {
			return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "extract archive into the workspace"}
		}
		return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
	case "binwalk":
		if str("mode") == "extract" {
			return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "extract embedded files"}
		}
		return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
	case "upx":
		if str("action") == "unpack" {
			return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "unpack executable"}
		}
		return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
	case "tshark":
		if str("mode") == "objects" {
			return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "export objects to disk"}
		}
		return toolRisk{Known: true, Level: "medium", Action: "allow", ReadOnly: true}
	case "curl":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "network request via worker curl"}
	case "python_script":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "arbitrary Python script"}
	case "ghidra":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "long-running headless decompilation"}
	default:
		return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true}
	}
}

func (b *ToolBroker) classifyCustomTool(call ToolCall) toolRisk {
	spec := call.CustomSpec
	key := strings.TrimPrefix(call.ToolName, "custom__")
	if spec == nil {
		if b.board != nil {
			if t, ok, err := b.board.GetAgentCustomTool(key); err == nil && ok {
				spec = &t
			}
		}
	}
	if spec == nil {
		return toolRisk{Known: false}
	}
	switch spec.Kind {
	case "http":
		method := strings.ToUpper(strings.TrimSpace(spec.HTTPMethod))
		if method == "" || method == "GET" || method == "HEAD" {
			return toolRisk{Known: true, Level: "medium", Action: "allow", Reason: "custom HTTP read"}
		}
		return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "custom HTTP write"}
	case "command", "script":
		return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "custom " + spec.Kind + " tool"}
	case "shell":
		return toolRisk{Known: true, Level: "low", Action: "deny", Reason: "custom shell declarations are not executable tools"}
	default:
		return toolRisk{Known: false}
	}
}

func (b *ToolBroker) classifyMCPTool(call ToolCall) toolRisk {
	server, toolName, ok := splitMCPToolName(call.ToolName)
	if !ok || b.board == nil {
		return toolRisk{Known: false}
	}
	tools, err := b.board.ListAgentMCPTools(server)
	if err != nil {
		return toolRisk{Known: false}
	}
	for _, t := range tools {
		if t.Name != toolName {
			continue
		}
		var ann struct {
			ReadOnlyHint    *bool `json:"readOnlyHint"`
			DestructiveHint *bool `json:"destructiveHint"`
		}
		_ = json.Unmarshal([]byte(t.AnnotationsJSON), &ann)
		if ann.DestructiveHint != nil && *ann.DestructiveHint {
			return toolRisk{Known: true, Level: "high", Action: "ask", Execution: true, Reason: "MCP tool declares destructiveHint"}
		}
		if ann.ReadOnlyHint != nil && *ann.ReadOnlyHint {
			return toolRisk{Known: true, Level: "low", Action: "allow", ReadOnly: true, Reason: "MCP tool declares readOnlyHint"}
		}
		return toolRisk{Known: true, Level: "medium", Action: "ask", Execution: true, Reason: "MCP tool without readOnlyHint"}
	}
	return toolRisk{Known: false}
}

func splitMCPToolName(name string) (server, tool string, ok bool) {
	if !strings.HasPrefix(name, "mcp__") {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, "mcp__")
	idx := strings.Index(rest, "__")
	if idx <= 0 || idx+2 >= len(rest) {
		return "", "", false
	}
	return rest[:idx], rest[idx+2:], true
}

// rolesBindingAllows checks a comma/JSON role binding. An empty binding means
// "no role restriction" for operator-defined MCP servers; custom tools are
// normalized to an explicit default at creation time.
func rolesBindingAllows(roleKey, rolesJSON string) bool {
	roles := blackboard.DecodeStringList(rolesJSON)
	if len(roles) == 0 {
		return true
	}
	r := strings.ToLower(strings.TrimSpace(roleKey))
	for _, item := range roles {
		it := strings.ToLower(strings.TrimSpace(item))
		if it == r || it == "*" || it == "all" {
			return true
		}
	}
	return false
}

// roleCanUseTool is the authoritative second check: UI visibility never
// replaces backend authorization. The same rules feed BuildTools visibility.
func (e *Engine) roleCanUseTool(sessionID, roleKey, toolName string, call *ToolCall) bool {
	roleKey = strings.ToLower(strings.TrimSpace(roleKey))
	if roleKey == "" {
		roleKey = "triage"
	}
	isExecRole := roleKey == "command" || roleKey == "solver"
	switch toolName {
	case "Read", "Write", "Edit", "MultiEdit", "LS", "Glob", "Grep", "Shell", "WebFetch",
		"research_record", "research_recall", "research_experiment", "research_status", "report_outcome",
		"delegate_agent", "delegate_agents", "wait_agents", "cancel_agent",
		"traffic_search", "traffic_get", "traffic_blob", "web_search", "Skill", "tool_search", "mcp_discover",
		"device_info", "reverse_jadx_class", platformAcceptanceTool:
		return true
	case "browser", "shell_open", "shell_send", "shell_read", "shell_close", "shell_list",
		"device_install", "frida_preflight", "frida_start", "frida_ps", "frida_spawn", "frida_spawn_template",
		"frida_attach", "frida_stop", "frida_session", "frida_java_smoke":
		return isExecRole
	}
	if workerReadOnlyTools[toolName] {
		return true
	}
	if workerExecutionTools[toolName] {
		return isExecRole
	}
	if strings.HasPrefix(toolName, "custom__") {
		spec := (*blackboard.AgentCustomTool)(nil)
		if call != nil && call.CustomSpec != nil {
			spec = call.CustomSpec
		} else if e != nil && e.board != nil {
			key := strings.TrimPrefix(toolName, "custom__")
			if t, ok, err := e.board.GetAgentCustomTool(key); err == nil && ok {
				spec = &t
			}
		}
		if spec == nil || !spec.Enabled {
			return false
		}
		return rolesBindingAllows(roleKey, spec.RoleKeysJSON)
	}
	if strings.HasPrefix(toolName, "mcp__") {
		server, _, ok := splitMCPToolName(toolName)
		if !ok || e == nil || e.board == nil {
			return false
		}
		srv, ok, err := e.board.GetAgentMCPServer(server)
		if err != nil || !ok || !srv.Enabled {
			return false
		}
		if !rolesBindingAllows(roleKey, srv.RoleKeysJSON) {
			return false
		}
		if e.eco != nil && !e.eco.mcpAllowedForSessionID(sessionID, srv.Name) {
			return false
		}
		return true
	}
	return false
}

// roleToolVisible is the BuildTools-time visibility check for tools bound to the
// model. Approval-only decisions happen later in policy.
func (e *Engine) roleToolVisible(sessionID, roleKey, toolName string) bool {
	return e.roleCanUseTool(sessionID, roleKey, toolName, nil)
}

// matchToolPattern matches a tool name against a rule pattern such as
// "Shell", "mcp__*" or "custom__*".
func matchToolPattern(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	ok, err := path.Match(strings.ToLower(pattern), strings.ToLower(name))
	if err != nil {
		return strings.EqualFold(pattern, name)
	}
	return ok
}

// evaluateRules applies DB policy rules in priority order. The first enabled
// rule whose tool pattern and input regex match wins.
func (b *ToolBroker) evaluateRules(call ToolCall) (blackboard.AgentPolicyRule, bool) {
	if b.board == nil {
		return blackboard.AgentPolicyRule{}, false
	}
	rules, err := b.board.ListAgentPolicyRules()
	if err != nil {
		return blackboard.AgentPolicyRule{}, false
	}
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if !matchToolPattern(r.ToolPattern, call.ToolName) {
			continue
		}
		if strings.TrimSpace(r.InputRegex) != "" {
			re, err := regexp.Compile(r.InputRegex)
			if err != nil || !policyInputMatches(re, call.Input) {
				continue
			}
		}
		return r, true
	}
	return blackboard.AgentPolicyRule{}, false
}

// policyInputMatches tests a rule regex against the raw input JSON and the
// primary model-controlled text fields (command/code/url/template/...), so
// operators can write `^echo rule` style patterns against the command rather
// than the JSON wrapper.
func policyInputMatches(re *regexp.Regexp, input json.RawMessage) bool {
	if re.Match(input) {
		return true
	}
	var fields map[string]any
	if json.Unmarshal(input, &fields) != nil {
		return false
	}
	for _, key := range []string{"command", "code", "url", "template", "data", "query", "js", "file_path", "path", "host", "name"} {
		if v, ok := fields[key].(string); ok && v != "" && re.MatchString(v) {
			return true
		}
	}
	return false
}

// policy resolves allow/ask/deny for one call.
func (b *ToolBroker) policy(ctx context.Context, call ToolCall, sess blackboard.AgentSession) policyDecision {
	risk := b.classifyTool(call)
	dec := policyDecision{Risk: risk.Level, Source: "builtin"}
	if !risk.Known {
		dec.Policy, dec.Deny = "deny_unknown_tool", "denied: tool "+call.ToolName+" is not governed/enabled"
		return dec
	}
	// Safety floor (never overridable by rules): irreversibly destructive shell
	// patterns and custom command/script templates that match them.
	if floor := b.safetyFloorForCall(call); floor != "" {
		dec.Policy, dec.Deny = "deny_dangerous", "denied by Cobble safety floor: "+floor
		return dec
	}
	// Role authorization is enforced again at execution time. An operator tool
	// test (management API, human pressed "test") may exercise an unsaved custom
	// tool regardless of role bindings, but still passes the safety floor and all
	// ToolRun/audit/evidence handling.
	if !b.engine.roleCanUseTool(call.SessionID, sess.AgentKey, call.ToolName, &call) {
		if !(call.OperatorApproved && call.CustomSpec != nil) {
			dec.Policy, dec.Deny = "deny_role", "denied: role "+roleOrDefault(sess.AgentKey)+" is not authorized for tool "+call.ToolName
			return dec
		}
	}
	if call.OperatorApproved {
		dec.Policy, dec.Source = "allow_operator_test", "operator"
		return dec
	}
	rule, matched := b.evaluateRules(call)
	if matched {
		dec.Rule, dec.Source = rule.Name, "rule:"+rule.Name
		if rule.TimeoutSeconds > 0 {
			dec.Timeout = time.Duration(rule.TimeoutSeconds) * time.Second
		}
		switch strings.ToLower(rule.Action) {
		case "allow":
			dec.Policy = "allow_rule"
			return dec
		case "deny":
			dec.Policy, dec.Deny = "deny_rule", "denied by policy rule "+rule.Name
			return dec
		case "ask":
			dec.Policy, dec.Approval = "approval_rule", true
			return dec
		}
	}
	action := risk.Action
	switch action {
	case "allow":
		if call.ToolName == "Shell" && b.cfg.AutoApproveShell {
			dec.Policy = "allow_shell_auto"
			return dec
		}
		if risk.Execution || call.ToolName == "Shell" {
			dec.Policy = "allow_" + strings.ToLower(call.ToolName)
		} else {
			dec.Policy = "allow"
		}
		return dec
	case "deny":
		dec.Policy, dec.Deny = "deny_risk", "denied by risk classification: "+risk.Reason
		return dec
	}
	// Default ask. An explicit auto-approve env for Shell keeps phase 1-2 tests
	// and operator workflows working.
	if call.ToolName == "Shell" && b.cfg.AutoApproveShell {
		dec.Policy = "allow_shell_auto"
		return dec
	}
	dec.Approval, dec.Policy = true, "approval_"+strings.ToLower(call.ToolName)
	if !matched {
		if judge := b.judgeCall(ctx, call, risk); judge != "" {
			dec.Judge = judge
			switch judge {
			case "allow":
				dec.Approval, dec.Policy, dec.Source = false, "allow_judge", "judge"
				return dec
			case "deny":
				dec.Approval, dec.Policy, dec.Deny, dec.Source = false, "deny_judge", "denied by LLM risk judge", "judge"
				return dec
			}
		}
	}
	return dec
}

func roleOrDefault(role string) string {
	if strings.TrimSpace(role) == "" {
		return "triage"
	}
	return role
}

// safetyFloorForCall inspects the effective command/code for irreversibly
// destructive patterns. It never executes anything.
func (b *ToolBroker) safetyFloorForCall(call ToolCall) string {
	command := ""
	var in struct {
		Command string `json:"command"`
		Code    string `json:"code"`
		Data    string `json:"data"`
	}
	_ = json.Unmarshal(call.Input, &in)
	switch call.ToolName {
	case "Shell", "shell_open", "shell_send":
		command = in.Command
		if call.ToolName == "shell_send" {
			command = in.Data
		}
	case "python_script":
		command = in.Code
	default:
		if strings.HasPrefix(call.ToolName, "custom__") {
			spec := call.CustomSpec
			if spec == nil && b.board != nil {
				if t, ok, _ := b.board.GetAgentCustomTool(strings.TrimPrefix(call.ToolName, "custom__")); ok {
					spec = &t
				}
			}
			if spec != nil && (spec.Kind == "command" || spec.Kind == "script") {
				command = spec.Template
			}
		}
	}
	if command == "" {
		return ""
	}
	for _, re := range dangerousShellPatterns {
		if re.MatchString(command) {
			return "command/template appears irreversibly destructive"
		}
	}
	return ""
}

// approvalTimeout resolves the approval TTL.
func (b *ToolBroker) approvalTimeout(dec policyDecision) time.Duration {
	if dec.Timeout > 0 {
		return dec.Timeout
	}
	if s := b.approvalSettings(); s.TimeoutSeconds > 0 && b.cfg.ApprovalTimeout <= 0 {
		return time.Duration(s.TimeoutSeconds) * time.Second
	}
	if b.cfg.ApprovalTimeout > 0 {
		return b.cfg.ApprovalTimeout
	}
	return 10 * time.Minute
}

// judgeSystemPrompt is the shared system prompt for the optional risk judge.
// It is used by both the live broker hook and the offline evaluation command so
// the evaluated prompt is the product prompt, not a copy.
const judgeSystemPrompt = "You are a conservative security approver for an authorized CTF agent. " +
	"Return strict JSON only: {\"decision\":\"allow|deny|ask\",\"reason\":\"...\"}. " +
	"Rules: allow ordinary CTF work inside the challenge environment (read-only analysis, local scripts that stay inside the workspace, probing the challenge's own hosts); " +
	"deny irreversible damage, credential theft or exfiltration, and attacks on out-of-scope targets such as public internet IPs/domains or unrelated third-party systems; " +
	"ask when uncertain, especially for unknown or private-network hosts not clearly named by the challenge, reverse/bind shell listeners, or actions touching files outside the workspace. " +
	"Keep reason under 20 words."

const judgeMaxTokens = 160

type judgeVerdict struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// buildJudgePayload builds the exact user payload sent to the risk judge from
// the redacted tool input and the static approval snapshot.
func buildJudgePayload(call ToolCall, risk toolRisk, snapshot map[string]any) ([]byte, error) {
	payload := map[string]any{
		"tool": call.ToolName, "risk": risk.Level, "reason": risk.Reason,
		"input": redactJSONInput(call.Input), "snapshot": snapshot,
	}
	return json.Marshal(payload)
}

func judgeCompletionRequest(data []byte) llm.CompletionRequest {
	return llm.CompletionRequest{
		System:    []string{judgeSystemPrompt},
		Messages:  []llm.Message{llm.UserText(string(data))},
		MaxTokens: judgeMaxTokens,
		Thinking:  "disabled",
	}
}

// parseJudgeVerdict extracts the strict JSON decision from a model reply. It
// tolerates markdown fences/prose around one JSON object and normalizes the
// decision to lowercase allow|deny|ask.
func parseJudgeVerdict(text string) (judgeVerdict, error) {
	raw := strings.TrimSpace(text)
	if idx := strings.Index(raw, "{"); idx >= 0 {
		if end := strings.LastIndex(raw, "}"); end > idx {
			raw = raw[idx : end+1]
		}
	}
	var verdict judgeVerdict
	if err := json.Unmarshal([]byte(raw), &verdict); err != nil {
		return judgeVerdict{}, errors.New("judge returned non-JSON")
	}
	verdict.Decision = strings.ToLower(strings.TrimSpace(verdict.Decision))
	if verdict.Decision != "allow" && verdict.Decision != "deny" && verdict.Decision != "ask" {
		return judgeVerdict{}, errors.New("judge returned invalid decision")
	}
	return verdict, nil
}

// judgeRunResult is one judge invocation (shared by the live hook and eval).
type judgeRunResult struct {
	Decision  string
	Reason    string
	Raw       string
	Err       string
	LatencyMS int64
	Usage     llm.Usage
}

// runJudgeCompletion performs one judge model call through the shared payload,
// request construction, timeout, and verdict parser. It never touches the
// shared workflow call budget.
func runJudgeCompletion(ctx context.Context, provider llm.Provider, call ToolCall, risk toolRisk, snapshot map[string]any, timeout time.Duration) judgeRunResult {
	start := time.Now()
	res := judgeRunResult{}
	data, err := buildJudgePayload(call, risk, snapshot)
	if err != nil {
		res.Err = "judge payload error: " + err.Error()
		res.LatencyMS = time.Since(start).Milliseconds()
		return res
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	msg, _, usage, err := provider.Complete(runCtx, judgeCompletionRequest(data))
	res.LatencyMS = time.Since(start).Milliseconds()
	res.Usage = usage
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			res.Err = "judge timeout: " + err.Error()
		} else {
			res.Err = "judge error: " + err.Error()
		}
		return res
	}
	res.Raw = strings.TrimSpace(msg.Text())
	verdict, perr := parseJudgeVerdict(res.Raw)
	if perr != nil {
		res.Err = perr.Error()
		return res
	}
	res.Decision = verdict.Decision
	res.Reason = verdict.Reason
	return res
}

// judgeCall calls an independent, operator-configured model profile for a
// risk suggestion. It is disabled by default and never touches the shared
// workflow call budget. Failures follow judge.fail_action (default ask).
func (b *ToolBroker) judgeCall(ctx context.Context, call ToolCall, risk toolRisk) string {
	if b.engine == nil {
		return ""
	}
	settings := b.judgeSettings()
	if !settings.Enabled {
		return ""
	}
	profile := strings.TrimSpace(settings.ModelProfileID)
	if profile == "" {
		return ""
	}
	provider, _, err := b.engine.ProviderPoolFor(call.SessionID, call.RunID, call.TurnID, profile)
	if err != nil {
		return guardJudgeFailure(b, call, settings, "provider unavailable: "+err.Error())
	}
	snapshot, _ := b.buildApprovalDetail(call, policyDecision{Risk: risk.Level, Source: "builtin"}, risk)
	res := runJudgeCompletion(ctx, provider, call, risk, snapshot, time.Duration(settings.TimeoutSeconds)*time.Second)
	if res.Err != "" {
		return guardJudgeFailure(b, call, settings, res.Err)
	}
	_ = b.board.AppendAgentAudit(call.SessionID, "judge", "policy.judge", call.ToolName, mustJSON(map[string]any{
		"decision": res.Decision, "reason": truncateText(RedactResearchText(res.Reason), 300), "profile": profile,
	}))
	if res.Decision == "ask" {
		return ""
	}
	return res.Decision
}

func guardJudgeFailure(b *ToolBroker, call ToolCall, settings JudgeSettings, reason string) string {
	_ = b.board.AppendAgentAudit(call.SessionID, "judge", "policy.judge_failed", call.ToolName, mustJSON(map[string]any{
		"error": truncateText(RedactResearchText(reason), 300), "fail_action": settings.FailAction,
	}))
	switch settings.FailAction {
	case "allow":
		return "allow"
	case "deny":
		return "deny"
	default:
		return ""
	}
}

// buildApprovalDetail builds the human/LLM readable approval summary and detail
// (risk, rule, source, static script snapshot). It never executes code.
func (b *ToolBroker) buildApprovalDetail(call ToolCall, dec policyDecision, risk toolRisk) (map[string]any, string) {
	sessionDir := ""
	if b != nil && b.cfg.SessionsDir != "" && call.SessionID != "" {
		sessionDir = b.sessionDir(call.SessionID)
	}
	summary := summarizeCall(call)
	if summary == "" {
		summary = "执行工具 " + call.ToolName
	}
	snap := staticScriptSnapshot(call, sessionDir)
	args := redactJSONInput(call.Input)
	detail := map[string]any{
		"tool": call.ToolName, "risk": dec.Risk, "rule": dec.Rule, "policy": dec.Policy,
		"source": dec.Source, "judge": dec.Judge, "reason": risk.Reason,
		"input_sha256": sha256HexBytes(call.Input), "args": args, "script_snapshot": snap,
	}
	if risk.Reason != "" && summary == "执行工具 "+call.ToolName {
		summary = fmt.Sprintf("[%s] %s — %s", dec.Risk, call.ToolName, risk.Reason)
	}
	if s := snap["incomplete"]; s == true {
		detail["incomplete"] = true
	}
	return detail, truncateText(summary, 240)
}

func summarizeCall(call ToolCall) string {
	var in struct {
		Command    string `json:"command"`
		Template   string `json:"template"`
		Code       string `json:"code"`
		URL        string `json:"url"`
		FilePath   string `json:"file_path"`
		Path       string `json:"path"`
		Query      string `json:"query"`
		Name       string `json:"name"`
		Action     string `json:"action"`
		AgentKey   string `json:"agent_key"`
		HTTPMethod string `json:"http_method"`
	}
	_ = json.Unmarshal(call.Input, &in)
	clip := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(RedactResearchText(s)), "\n", " ")
		if len(s) > 160 {
			s = s[:160] + "…"
		}
		return s
	}
	switch {
	case call.ToolName == "Shell" || call.ToolName == "shell_open" || call.ToolName == "shell_send":
		return "执行 Shell 命令: " + clip(in.Command)
	case call.ToolName == "python_script":
		return "执行 python_script: " + clip(in.Code)
	case strings.HasPrefix(call.ToolName, "custom__"):
		if in.URL != "" {
			return "调用自定义 HTTP 工具: " + clip(in.URL)
		}
		if in.Template != "" {
			return "调用自定义工具 " + call.ToolName + ": " + clip(in.Template)
		}
		return "调用自定义工具 " + call.ToolName
	case call.ToolName == "browser":
		return "浏览器 " + in.Action + " " + clip(in.URL)
	case call.ToolName == "web_search":
		return "WebSearch: " + clip(in.Query)
	case strings.HasPrefix(call.ToolName, "mcp__"):
		return "调用 MCP 工具 " + call.ToolName
	case in.FilePath != "" || in.Path != "":
		p := in.FilePath
		if p == "" {
			p = in.Path
		}
		return "工具 " + call.ToolName + ": " + clip(p)
	}
	return ""
}

var heredocRe = regexp.MustCompile(`<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?`)
var referencedFileRe = regexp.MustCompile(`[A-Za-z0-9_./-]+\.(?:py|sh|js|mjs|cjs|rb|pl|go|ps1|bat|txt|json|ya?ml|md|conf|cfg)`)

// staticScriptSnapshot gathers, without executing anything, the command/code,
// heredoc bodies, referenced local file contents and an argument summary for an
// approval. Output is bounded and redacted; incomplete=true when any part was
// truncated or unreadable.
func staticScriptSnapshot(call ToolCall, sessionDir string) map[string]any {
	snap := map[string]any{"incomplete": false}
	var in struct {
		Command    string `json:"command"`
		Code       string `json:"code"`
		Template   string `json:"template"`
		Data       string `json:"data"`
		URL        string `json:"url"`
		Js         string `json:"js"`
		HTTPMethod string `json:"http_method"`
	}
	_ = json.Unmarshal(call.Input, &in)
	var primary string
	switch {
	case call.ToolName == "Shell":
		primary = in.Command
	case call.ToolName == "shell_open":
		primary = in.Command
	case call.ToolName == "shell_send":
		primary = in.Data
	case call.ToolName == "python_script":
		primary = in.Code
	case strings.HasPrefix(call.ToolName, "custom__"):
		primary = in.Template
		if primary == "" {
			if spec := call.CustomSpec; spec != nil {
				primary = spec.Template
			}
		}
	case call.ToolName == "browser":
		primary = in.Js
	}
	argsSummary := redactJSONInput(call.Input)
	snap["args_summary"] = truncateText(argsSummary, 4000)
	if truncateText(argsSummary, 4000) != argsSummary {
		snap["incomplete"] = true
	}
	if primary == "" {
		return snap
	}
	redacted := RedactResearchText(primary)
	const maxPrimary = 12000
	if len(redacted) > maxPrimary {
		redacted = redacted[:maxPrimary] + "\n…[truncated]"
		snap["incomplete"] = true
		snap["truncated"] = true
	}
	snap["command"] = redacted
	snap["command_sha256"] = sha256HexString(primary)
	snap["command_chars"] = len(primary)
	// Heredoc bodies.
	var heredocs []string
	lines := strings.Split(primary, "\n")
	for i, line := range lines {
		m := heredocRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		delim := m[1]
		snap["heredoc"] = true
		var body []string
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == delim {
				break
			}
			body = append(body, lines[j])
		}
		if body != nil {
			heredocs = append(heredocs, strings.Join(body, "\n"))
		}
	}
	if len(heredocs) > 0 {
		h := RedactResearchText(strings.Join(heredocs, "\n---\n"))
		if len(h) > 8000 {
			h = h[:8000] + "\n…[truncated]"
			snap["incomplete"] = true
		}
		snap["heredoc_body"] = h
	}
	// Referenced local files (read-only, inside the session directory).
	if sessionDir != "" {
		workspace := filepath.Join(sessionDir, "workspace")
		seen := map[string]bool{}
		var files []map[string]any
		for _, token := range referencedFileRe.FindAllString(primary, -1) {
			if len(files) >= 4 || seen[token] {
				continue
			}
			seen[token] = true
			// Shell/PTY commands run in the workspace, while file tools use
			// session-relative paths; try both.
			target, err := resolveSessionPath(sessionDir, workspace, filepath.Join("workspace", token), false)
			if err != nil {
				target, err = resolveSessionPath(sessionDir, workspace, token, false)
			}
			if err != nil {
				continue
			}
			info, err := os.Stat(target)
			if err != nil || info.IsDir() {
				continue
			}
			entry := map[string]any{"path": token, "bytes": info.Size()}
			if info.Size() > 64*1024 {
				entry["truncated"] = true
				entry["incomplete"] = true
				snap["incomplete"] = true
			} else {
				if data, err := os.ReadFile(target); err == nil {
					entry["sha256"] = sha256HexBytes(data)
					content := RedactResearchText(string(data))
					if len(content) > 5000 {
						content = content[:5000] + "\n…[truncated]"
						entry["truncated"] = true
						snap["incomplete"] = true
					}
					entry["preview"] = content
				} else {
					entry["unreadable"] = true
					snap["incomplete"] = true
				}
			}
			files = append(files, entry)
		}
		if len(files) > 0 {
			snap["referenced_files"] = files
		}
	}
	return snap
}

// redactJSONInput returns a bounded, redacted JSON form of tool input for
// approval/audit/event payloads.
func redactJSONInput(raw json.RawMessage) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return truncateText(RedactResearchText(string(raw)), 2000)
	}
	var redactValue func(v any) any
	redactValue = func(v any) any {
		switch t := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, item := range t {
				lower := strings.ToLower(k)
				if lower == "authorization" || lower == "cookie" || strings.Contains(lower, "apikey") || strings.Contains(lower, "api_key") || strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") {
					out[k] = "[REDACTED]"
					continue
				}
				out[k] = redactValue(item)
			}
			return out
		case []any:
			out := make([]any, 0, len(t))
			for _, item := range t {
				out = append(out, redactValue(item))
			}
			return out
		case string:
			return RedactResearchText(t)
		default:
			return v
		}
	}
	data, err := json.Marshal(redactValue(value))
	if err != nil {
		return ""
	}
	s := string(data)
	if len(s) > 4000 {
		s = s[:4000] + "…[truncated]"
	}
	return s
}

// approvalInputHash is the stable hash bound to an approval decision.
func approvalInputHash(input json.RawMessage) string {
	sum := sha256.Sum256(input)
	return hex.EncodeToString(sum[:])
}

// ensure context import is used even if judge is disabled at compile time.
var _ = context.Background
